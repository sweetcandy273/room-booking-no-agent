package booking_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"roombooking/internal/domain"
	"roombooking/internal/usecase/booking"
)

var now = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

// fakeRepo is an in-memory Repository; one mutex plays the role of the room lock.
type fakeRepo struct {
	mu       sync.Mutex
	rooms    map[int64]bool
	bookings []domain.Booking
	err      error
}

func newFakeRepo(roomIDs ...int64) *fakeRepo {
	f := &fakeRepo{rooms: map[int64]bool{}}
	for _, id := range roomIDs {
		f.rooms[id] = true
	}
	return f
}

func (f *fakeRepo) WithRoomLock(ctx context.Context, roomID int64, fn func(context.Context, booking.LockedStore) error) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.rooms[roomID] {
		return domain.ErrRoomNotFound
	}
	return fn(ctx, lockedFake{f})
}

type lockedFake struct{ f *fakeRepo }

func (l lockedFake) HasActiveOverlap(_ context.Context, roomID int64, start, end time.Time) (bool, error) {
	for _, b := range l.f.bookings {
		if b.RoomID == roomID && b.Status == domain.BookingActive && b.StartAt.Before(end) && b.EndAt.After(start) {
			return true, nil
		}
	}
	return false, nil
}

func (l lockedFake) Create(_ context.Context, b *domain.Booking) error {
	b.ID = int64(len(l.f.bookings) + 1)
	b.CreatedAt = now
	l.f.bookings = append(l.f.bookings, *b)
	return nil
}

func (f *fakeRepo) RoomExists(_ context.Context, roomID int64) (bool, error) {
	return f.rooms[roomID], f.err
}

func (f *fakeRepo) GetByID(_ context.Context, id int64) (domain.Booking, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, b := range f.bookings {
		if b.ID == id {
			return b, nil
		}
	}
	return domain.Booking{}, domain.ErrBookingNotFound
}

func (f *fakeRepo) ListActiveInRange(_ context.Context, roomID int64, from, to time.Time) ([]domain.Booking, error) {
	var out []domain.Booking
	for _, b := range f.bookings {
		if b.RoomID == roomID && b.Status == domain.BookingActive && b.StartAt.Before(to) && b.EndAt.After(from) {
			out = append(out, b)
		}
	}
	return out, f.err
}

func (f *fakeRepo) Cancel(_ context.Context, id int64, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.bookings {
		if f.bookings[i].ID == id {
			if f.bookings[i].Status != domain.BookingActive {
				return domain.ErrBookingAlreadyCancelled
			}
			f.bookings[i].Status = domain.BookingCancelled
			f.bookings[i].CancelledAt = &at
			return nil
		}
	}
	return domain.ErrBookingNotFound
}

func newService(repo booking.Repository) *booking.Service {
	return booking.NewService(repo, func() time.Time { return now }, 30*24*time.Hour)
}

func TestService_Create(t *testing.T) {
	existing := domain.Booking{
		ID: 1, RoomID: 1, BookedBy: "x", Status: domain.BookingActive,
		StartAt: now.Add(2 * time.Hour), EndAt: now.Add(3 * time.Hour),
	}
	cancelled := existing
	cancelled.Status = domain.BookingCancelled

	in := func(start, end time.Duration) booking.CreateInput {
		return booking.CreateInput{RoomID: 1, BookedBy: "Somchai", Title: "Sync", StartAt: now.Add(start), EndAt: now.Add(end)}
	}
	tests := []struct {
		name    string
		seed    []domain.Booking
		in      booking.CreateInput
		wantErr error
	}{
		{"ok on empty room", nil, in(time.Hour, 2*time.Hour), nil},
		{"touching previous booking end", []domain.Booking{existing}, in(3*time.Hour, 4*time.Hour), nil},
		{"touching next booking start", []domain.Booking{existing}, in(time.Hour, 2*time.Hour), nil},
		{"overlap start", []domain.Booking{existing}, in(90*time.Minute, 150*time.Minute), domain.ErrBookingOverlap},
		{"overlap inside", []domain.Booking{existing}, in(130*time.Minute, 150*time.Minute), domain.ErrBookingOverlap},
		{"overlap covering", []domain.Booking{existing}, in(time.Hour, 4*time.Hour), domain.ErrBookingOverlap},
		{"cancelled does not block", []domain.Booking{cancelled}, in(2*time.Hour, 3*time.Hour), nil},
		{"too short", nil, in(time.Hour, time.Hour+10*time.Minute), domain.ErrInvalidInput},
		{"too long", nil, in(time.Hour, 6*time.Hour), domain.ErrInvalidInput},
		{"in the past", nil, in(-time.Hour, time.Hour), domain.ErrInvalidInput},
		{"beyond max advance", nil, in(31*24*time.Hour, 31*24*time.Hour+time.Hour), domain.ErrInvalidInput},
		{"missing booked_by", nil, booking.CreateInput{RoomID: 1, StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)}, domain.ErrInvalidInput},
		{"room not found", nil, booking.CreateInput{RoomID: 9, BookedBy: "a", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)}, domain.ErrRoomNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo(1)
			repo.bookings = append(repo.bookings, tt.seed...)
			got, err := newService(repo).Create(context.Background(), tt.in)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if got.ID == 0 || got.Status != domain.BookingActive || got.BookedBy != "Somchai" {
				t.Fatalf("unexpected booking %+v", got)
			}
			if got.StartAt.Location() != time.UTC {
				t.Fatalf("times must be stored in UTC, got %v", got.StartAt.Location())
			}
		})
	}
}

func TestService_Create_RepoError(t *testing.T) {
	repo := newFakeRepo(1)
	repo.err = errors.New("db down")
	_, err := newService(repo).Create(context.Background(), booking.CreateInput{
		RoomID: 1, BookedBy: "a", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
	})
	if !errors.Is(err, repo.err) {
		t.Fatalf("err = %v", err)
	}
}

func TestService_Create_Concurrent(t *testing.T) {
	repo := newFakeRepo(1)
	svc := newService(repo)
	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Go(func() {
			_, err := svc.Create(context.Background(), booking.CreateInput{
				RoomID: 1, BookedBy: "a", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
			})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	ok := 0
	for err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, domain.ErrBookingOverlap):
			t.Fatalf("unexpected error %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("successful bookings = %d, want 1", ok)
	}
}

func TestService_ListByRoomOnDate(t *testing.T) {
	repo := newFakeRepo(1)
	repo.bookings = []domain.Booking{
		{ID: 1, RoomID: 1, Status: domain.BookingActive, StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)},
		{ID: 2, RoomID: 1, Status: domain.BookingCancelled, StartAt: now.Add(3 * time.Hour), EndAt: now.Add(4 * time.Hour)},
		{ID: 3, RoomID: 1, Status: domain.BookingActive, StartAt: now.Add(48 * time.Hour), EndAt: now.Add(49 * time.Hour)},
	}
	svc := newService(repo)

	got, err := svc.ListByRoomOnDate(context.Background(), 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("got %+v, want only booking 1", got)
	}
	if _, err := svc.ListByRoomOnDate(context.Background(), 9, now); !errors.Is(err, domain.ErrRoomNotFound) {
		t.Fatalf("err = %v, want room not found", err)
	}
}

func TestService_Cancel(t *testing.T) {
	seed := []domain.Booking{
		{ID: 1, RoomID: 1, Status: domain.BookingActive, StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)},
		{ID: 2, RoomID: 1, Status: domain.BookingCancelled, StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)},
		{ID: 3, RoomID: 1, Status: domain.BookingActive, StartAt: now.Add(-2 * time.Hour), EndAt: now.Add(-time.Hour)},
		{ID: 4, RoomID: 1, Status: domain.BookingActive, StartAt: now.Add(-time.Hour), EndAt: now.Add(time.Hour)},
	}
	tests := []struct {
		name    string
		id      int64
		wantErr error
	}{
		{"future booking", 1, nil},
		{"in progress booking", 4, nil},
		{"already cancelled", 2, domain.ErrBookingAlreadyCancelled},
		{"already ended", 3, domain.ErrBookingEnded},
		{"not found", 99, domain.ErrBookingNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo(1)
			repo.bookings = append([]domain.Booking(nil), seed...)
			svc := newService(repo)
			if err := svc.Cancel(context.Background(), tt.id); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil {
				b, _ := svc.Get(context.Background(), tt.id)
				if b.Status != domain.BookingCancelled || b.CancelledAt == nil {
					t.Fatalf("booking not cancelled: %+v", b)
				}
			}
		})
	}
}
