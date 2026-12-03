//go:build integration

// Integration tests against real databases. Each dialect runs when its DSN is set:
//
//	TEST_PG_DSN="host=127.0.0.1 port=5432 user=booking dbname=booking_test sslmode=disable TimeZone=UTC"
//	TEST_MYSQL_DSN="booking:***@tcp(127.0.0.1:3306)/booking_test?parseTime=true&loc=UTC&charset=utf8mb4"
//
//	go test -race -tags=integration ./internal/adapter/repository/gormrepo/
package gormrepo_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"roombooking/internal/adapter/repository/gormrepo"
	"roombooking/internal/domain"
	"roombooking/internal/infrastructure/database"
	"roombooking/internal/usecase/booking"
	"roombooking/internal/usecase/room"
)

func dialects(t *testing.T) map[string]*gorm.DB {
	t.Helper()
	out := map[string]*gorm.DB{}
	for driver, env := range map[string]string{database.DriverPostgres: "TEST_PG_DSN", database.DriverMySQL: "TEST_MYSQL_DSN"} {
		dsn := os.Getenv(env)
		if dsn == "" {
			continue
		}
		db, err := database.Open(database.Config{Driver: driver, DSN: dsn, Logger: logger.Discard})
		if err != nil {
			t.Fatalf("%s: %v", driver, err)
		}
		if err := gormrepo.Migrate(db); err != nil {
			t.Fatalf("%s migrate: %v", driver, err)
		}
		t.Cleanup(func() {
			if sqlDB, err := db.DB(); err == nil {
				_ = sqlDB.Close()
			}
		})
		out[driver] = db
	}
	if len(out) == 0 {
		t.Skip("set TEST_PG_DSN and/or TEST_MYSQL_DSN")
	}
	return out
}

func reset(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, table := range []string{"bookings", "rooms"} {
		if err := db.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatal(err)
		}
	}
}

type env struct {
	db       *gorm.DB
	rooms    *room.Service
	bookings *booking.Service
}

func setup(t *testing.T, db *gorm.DB) env {
	t.Helper()
	reset(t, db)
	return env{
		db:       db,
		rooms:    room.NewService(gormrepo.NewRoomRepo(db)),
		bookings: booking.NewService(gormrepo.NewBookingRepo(db), time.Now, 90*24*time.Hour),
	}
}

// base is a slot start safely in the future, aligned to the hour.
func base() time.Time { return time.Now().UTC().Truncate(time.Hour).Add(48 * time.Hour) }

func TestIntegration(t *testing.T) {
	for name, db := range dialects(t) {
		t.Run(name, func(t *testing.T) {
			t.Run("rooms", func(t *testing.T) { testRooms(t, setup(t, db)) })
			t.Run("booking lifecycle", func(t *testing.T) { testBookingLifecycle(t, setup(t, db)) })
			t.Run("list by date", func(t *testing.T) { testListByDate(t, setup(t, db)) })
			t.Run("concurrent same slot", func(t *testing.T) { testConcurrentSameSlot(t, setup(t, db)) })
			t.Run("concurrent staggered slots", func(t *testing.T) { testConcurrentStaggered(t, setup(t, db)) })
			t.Run("concurrent different rooms", func(t *testing.T) { testConcurrentDifferentRooms(t, setup(t, db)) })
			t.Run("lock wait honours context deadline", func(t *testing.T) { testLockWaitTimeout(t, setup(t, db)) })
		})
	}
}

func testRooms(t *testing.T, e env) {
	ctx := context.Background()
	a, err := e.rooms.Create(ctx, room.CreateInput{Name: "Room A", Capacity: 8})
	if err != nil || a.ID == 0 || a.CreatedAt.IsZero() {
		t.Fatalf("create: %+v %v", a, err)
	}
	if _, err := e.rooms.Create(ctx, room.CreateInput{Name: "Room A", Capacity: 3}); !errors.Is(err, domain.ErrRoomNameTaken) {
		t.Fatalf("duplicate: err = %v, want ErrRoomNameTaken", err)
	}
	got, err := e.rooms.Get(ctx, a.ID)
	if err != nil || got.Name != "Room A" || got.Capacity != 8 {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := e.rooms.Get(ctx, a.ID+1000); !errors.Is(err, domain.ErrRoomNotFound) {
		t.Fatalf("get missing: %v", err)
	}
	for i := range 4 {
		if _, err := e.rooms.Create(ctx, room.CreateInput{Name: fmt.Sprintf("R%d", i), Capacity: 2}); err != nil {
			t.Fatal(err)
		}
	}
	p1, err := e.rooms.List(ctx, room.ListInput{Limit: 3})
	if err != nil || len(p1.Rooms) != 3 || p1.NextAfter == 0 {
		t.Fatalf("page1: %+v %v", p1, err)
	}
	p2, err := e.rooms.List(ctx, room.ListInput{Limit: 3, After: p1.NextAfter})
	if err != nil || len(p2.Rooms) != 2 || p2.NextAfter != 0 {
		t.Fatalf("page2: %+v %v", p2, err)
	}
	if p2.Rooms[0].ID <= p1.Rooms[2].ID {
		t.Fatal("pages overlap")
	}
}

func testBookingLifecycle(t *testing.T, e env) {
	ctx := context.Background()
	r, err := e.rooms.Create(ctx, room.CreateInput{Name: "Lifecycle", Capacity: 4})
	if err != nil {
		t.Fatal(err)
	}
	start := base()
	in := booking.CreateInput{RoomID: r.ID, BookedBy: "Somchai", Title: "Plan", StartAt: start, EndAt: start.Add(time.Hour)}

	b, err := e.bookings.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.bookings.Get(ctx, b.ID)
	if err != nil || !got.StartAt.Equal(start) || !got.EndAt.Equal(start.Add(time.Hour)) || got.Status != domain.BookingActive {
		t.Fatalf("get: %+v %v", got, err)
	}

	// overlap and back-to-back
	if _, err := e.bookings.Create(ctx, booking.CreateInput{RoomID: r.ID, BookedBy: "B", StartAt: start.Add(30 * time.Minute), EndAt: start.Add(90 * time.Minute)}); !errors.Is(err, domain.ErrBookingOverlap) {
		t.Fatalf("overlap: err = %v", err)
	}
	if _, err := e.bookings.Create(ctx, booking.CreateInput{RoomID: r.ID, BookedBy: "B", StartAt: start.Add(time.Hour), EndAt: start.Add(2 * time.Hour)}); err != nil {
		t.Fatalf("back-to-back: %v", err)
	}
	if _, err := e.bookings.Create(ctx, booking.CreateInput{RoomID: r.ID + 1000, BookedBy: "B", StartAt: start, EndAt: start.Add(time.Hour)}); !errors.Is(err, domain.ErrRoomNotFound) {
		t.Fatalf("missing room: err = %v", err)
	}

	// cancel frees the slot; second cancel conflicts
	if err := e.bookings.Cancel(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.bookings.Cancel(ctx, b.ID); !errors.Is(err, domain.ErrBookingAlreadyCancelled) {
		t.Fatalf("second cancel: err = %v", err)
	}
	if c, _ := e.bookings.Get(ctx, b.ID); c.Status != domain.BookingCancelled || c.CancelledAt == nil {
		t.Fatalf("cancelled booking: %+v", c)
	}
	if _, err := e.bookings.Create(ctx, in); err != nil {
		t.Fatalf("rebook after cancel: %v", err)
	}
	if err := e.bookings.Cancel(ctx, 999999); !errors.Is(err, domain.ErrBookingNotFound) {
		t.Fatalf("cancel missing: err = %v", err)
	}
}

func testListByDate(t *testing.T, e env) {
	ctx := context.Background()
	r, err := e.rooms.Create(ctx, room.CreateInput{Name: "Daily", Capacity: 4})
	if err != nil {
		t.Fatal(err)
	}
	day := base().Truncate(24 * time.Hour).Add(24 * time.Hour) // 00:00 UTC of a future day
	mk := func(start, end time.Time) domain.Booking {
		b, err := e.bookings.Create(ctx, booking.CreateInput{RoomID: r.ID, BookedBy: "x", StartAt: start, EndAt: end})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	cross := mk(day.Add(-time.Hour), day.Add(time.Hour)) // spans midnight
	late := mk(day.Add(15*time.Hour), day.Add(16*time.Hour))
	early := mk(day.Add(9*time.Hour), day.Add(10*time.Hour))
	cancelled := mk(day.Add(11*time.Hour), day.Add(12*time.Hour))
	mk(day.Add(24*time.Hour), day.Add(25*time.Hour)) // next day: excluded
	if err := e.bookings.Cancel(ctx, cancelled.ID); err != nil {
		t.Fatal(err)
	}

	list, err := e.bookings.ListByRoomOnDate(ctx, r.ID, day)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{cross.ID, early.ID, late.ID}
	if len(list) != len(want) {
		t.Fatalf("got %d bookings, want %d: %+v", len(list), len(want), list)
	}
	for i, id := range want {
		if list[i].ID != id {
			t.Fatalf("list[%d] = %d, want %d", i, list[i].ID, id)
		}
	}
	if _, err := e.bookings.ListByRoomOnDate(ctx, r.ID+1000, day); !errors.Is(err, domain.ErrRoomNotFound) {
		t.Fatalf("missing room: err = %v", err)
	}
}

// race runs fn(i) for i in [0,n) at the same moment and returns the errors.
func race(n int, fn func(i int) error) []error {
	var (
		wg    sync.WaitGroup
		ready sync.WaitGroup
		gate  = make(chan struct{})
		errs  = make([]error, n)
	)
	ready.Add(n)
	for i := range n {
		wg.Go(func() {
			ready.Done()
			<-gate
			errs[i] = fn(i)
		})
	}
	ready.Wait()
	close(gate)
	wg.Wait()
	return errs
}

func assertNoOverlapInDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	var n int64
	err := db.Raw(`SELECT COUNT(*) FROM bookings a JOIN bookings b
		ON a.room_id = b.room_id AND a.id < b.id
		AND a.start_at < b.end_at AND a.end_at > b.start_at
		WHERE a.status = 'active' AND b.status = 'active'`).Scan(&n).Error
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("found %d overlapping active booking pairs", n)
	}
}

func testConcurrentSameSlot(t *testing.T, e env) {
	ctx := context.Background()
	r, err := e.rooms.Create(ctx, room.CreateInput{Name: "Hot", Capacity: 4})
	if err != nil {
		t.Fatal(err)
	}
	start := base()
	const n = 40
	errs := race(n, func(i int) error {
		_, err := e.bookings.Create(ctx, booking.CreateInput{RoomID: r.ID, BookedBy: fmt.Sprintf("user%d", i), StartAt: start, EndAt: start.Add(time.Hour)})
		return err
	})
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, domain.ErrBookingOverlap):
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("successful bookings = %d, want exactly 1", ok)
	}
	assertNoOverlapInDB(t, e.db)
}

func testConcurrentStaggered(t *testing.T, e env) {
	ctx := context.Background()
	r, err := e.rooms.Create(ctx, room.CreateInput{Name: "Staggered", Capacity: 4})
	if err != nil {
		t.Fatal(err)
	}
	start := base()
	// 1-hour slots starting every 15 minutes: many partial overlaps.
	errs := race(32, func(i int) error {
		s := start.Add(time.Duration(i) * 15 * time.Minute)
		_, err := e.bookings.Create(ctx, booking.CreateInput{RoomID: r.ID, BookedBy: "x", StartAt: s, EndAt: s.Add(time.Hour)})
		return err
	})
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, domain.ErrBookingOverlap):
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok == 0 {
		t.Fatal("no booking succeeded")
	}
	assertNoOverlapInDB(t, e.db)
}

func testConcurrentDifferentRooms(t *testing.T, e env) {
	ctx := context.Background()
	const n = 10
	ids := make([]int64, n)
	for i := range n {
		r, err := e.rooms.Create(ctx, room.CreateInput{Name: fmt.Sprintf("P%d", i), Capacity: 2})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = r.ID
	}
	start := base()
	for i, err := range race(n, func(i int) error {
		_, err := e.bookings.Create(ctx, booking.CreateInput{RoomID: ids[i], BookedBy: "x", StartAt: start, EndAt: start.Add(time.Hour)})
		return err
	}) {
		if err != nil {
			t.Fatalf("room %d: %v", ids[i], err)
		}
	}
}

// testLockWaitTimeout holds the room lock in another transaction and checks a
// booking request gives up at its context deadline instead of waiting forever,
// and that the pool is still usable afterwards.
func testLockWaitTimeout(t *testing.T, e env) {
	ctx := context.Background()
	r, err := e.rooms.Create(ctx, room.CreateInput{Name: "Locked", Capacity: 2})
	if err != nil {
		t.Fatal(err)
	}
	holder := e.db.Begin()
	if holder.Error != nil {
		t.Fatal(holder.Error)
	}
	defer holder.Rollback()
	var ids []int64
	if err := holder.Raw("SELECT id FROM rooms WHERE id = ? FOR UPDATE", r.ID).Scan(&ids).Error; err != nil || len(ids) != 1 {
		t.Fatalf("hold lock: %v %v", ids, err)
	}

	start := base()
	in := booking.CreateInput{RoomID: r.ID, BookedBy: "x", StartAt: start, EndAt: start.Add(time.Hour)}
	tctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, err = e.bookings.Create(tctx, in)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("gave up after %v, want about 300ms", took)
	}

	if err := holder.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	if _, err := e.bookings.Create(ctx, in); err != nil {
		t.Fatalf("booking after lock released: %v", err)
	}
}
