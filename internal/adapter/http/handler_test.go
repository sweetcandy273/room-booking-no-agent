package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	apphttp "roombooking/internal/adapter/http"
	"roombooking/internal/domain"
	"roombooking/internal/usecase/booking"
	"roombooking/internal/usecase/room"
)

var (
	t0     = time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC)
	errDB  = errors.New("db down: secret dsn details")
	errTO  = fmt.Errorf("create booking: lock room: %w", context.DeadlineExceeded)
	sample = domain.Booking{ID: 7, RoomID: 1, BookedBy: "Somchai", StartAt: t0, EndAt: t0.Add(time.Hour), Status: domain.BookingActive, CreatedAt: t0}
)

type fakeRoomUC struct {
	err      error
	gotList  room.ListInput
	listNext int64
}

func (f *fakeRoomUC) Create(_ context.Context, in room.CreateInput) (domain.Room, error) {
	if f.err != nil {
		return domain.Room{}, f.err
	}
	return domain.Room{ID: 1, Name: in.Name, Capacity: in.Capacity, CreatedAt: t0}, nil
}

func (f *fakeRoomUC) Get(_ context.Context, id int64) (domain.Room, error) {
	if f.err != nil {
		return domain.Room{}, f.err
	}
	return domain.Room{ID: id, Name: "A", Capacity: 4, CreatedAt: t0}, nil
}

func (f *fakeRoomUC) List(_ context.Context, in room.ListInput) (room.ListResult, error) {
	f.gotList = in
	if f.err != nil {
		return room.ListResult{}, f.err
	}
	return room.ListResult{Rooms: []domain.Room{{ID: 1, Name: "A", Capacity: 4}}, NextAfter: f.listNext}, nil
}

type fakeBookingUC struct {
	err     error
	gotIn   booking.CreateInput
	gotDay  time.Time
	gotRoom int64
}

func (f *fakeBookingUC) Create(_ context.Context, in booking.CreateInput) (domain.Booking, error) {
	f.gotIn = in
	return sample, f.err
}

func (f *fakeBookingUC) Get(_ context.Context, _ int64) (domain.Booking, error) { return sample, f.err }

func (f *fakeBookingUC) ListByRoomOnDate(_ context.Context, roomID int64, day time.Time) ([]domain.Booking, error) {
	f.gotRoom, f.gotDay = roomID, day
	return []domain.Booking{sample}, f.err
}

func (f *fakeBookingUC) Cancel(_ context.Context, _ int64) error { return f.err }

func newApp(t *testing.T, r apphttp.RoomUseCase, b apphttp.BookingUseCase) *fiber.App {
	t.Helper()
	bkk, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Fatal(err)
	}
	app := fiber.New(fiber.Config{ErrorHandler: apphttp.ErrorHandler(slog.New(slog.DiscardHandler))})
	v1 := app.Group("/api/v1")
	apphttp.NewRoomHandler(r).Register(v1)
	apphttp.NewBookingHandler(b, bkk).Register(v1)
	return app
}

type result struct {
	status int
	header map[string]string
	body   string
}

func do(t *testing.T, app *fiber.App, method, path, body, contentType string) result {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return result{
		status: resp.StatusCode,
		header: map[string]string{"Content-Type": resp.Header.Get("Content-Type"), "Location": resp.Header.Get("Location"), "Retry-After": resp.Header.Get("Retry-After")},
		body:   string(b),
	}
}

func assertProblem(t *testing.T, r result, status int) apphttp.Problem {
	t.Helper()
	if r.header["Content-Type"] != "application/problem+json" {
		t.Fatalf("content-type = %q, want problem+json (body %s)", r.header["Content-Type"], r.body)
	}
	var p apphttp.Problem
	if err := json.Unmarshal([]byte(r.body), &p); err != nil {
		t.Fatal(err)
	}
	if p.Status != status {
		t.Fatalf("problem.status = %d, want %d", p.Status, status)
	}
	return p
}

const jsonCT = "application/json"

func TestCreateRoom(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		ct     string
		ucErr  error
		status int
	}{
		{"201 created", `{"name":"A","capacity":4}`, jsonCT, nil, 201},
		{"400 malformed json", `{"name":`, jsonCT, nil, 400},
		{"400 unknown field", `{"name":"A","capacity":4,"x":1}`, jsonCT, nil, 400},
		{"400 trailing data", `{"name":"A","capacity":4}{}`, jsonCT, nil, 400},
		{"415 wrong content type", `{"name":"A"}`, "text/plain", nil, 415},
		{"409 duplicate", `{"name":"A","capacity":4}`, jsonCT, domain.ErrRoomNameTaken, 409},
		{"422 invalid", `{"name":"","capacity":0}`, jsonCT, &domain.ValidationError{Fields: []domain.FieldError{{Field: "name", Message: "is required"}}}, 422},
		{"500 hides internals", `{"name":"A","capacity":4}`, jsonCT, errDB, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newApp(t, &fakeRoomUC{err: tt.ucErr}, &fakeBookingUC{})
			r := do(t, app, "POST", "/api/v1/rooms", tt.body, tt.ct)
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d (body %s)", r.status, tt.status, r.body)
			}
			if tt.status == 201 {
				if r.header["Location"] != "/api/v1/rooms/1" {
					t.Fatalf("Location = %q", r.header["Location"])
				}
				var got apphttp.RoomResponse
				if err := json.Unmarshal([]byte(r.body), &got); err != nil || got.ID != 1 || got.Name != "A" || got.Capacity != 4 {
					t.Fatalf("body = %s", r.body)
				}
				return
			}
			p := assertProblem(t, r, tt.status)
			if tt.status == 422 && (len(p.Errors) != 1 || p.Errors[0].Field != "name") {
				t.Fatalf("errors = %+v", p.Errors)
			}
			if strings.Contains(r.body, "secret") {
				t.Fatalf("internal error leaked: %s", r.body)
			}
		})
	}
}

func TestGetRoom(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		ucErr  error
		status int
	}{
		{"200", "/api/v1/rooms/3", nil, 200},
		{"400 bad id", "/api/v1/rooms/abc", nil, 400},
		{"400 zero id", "/api/v1/rooms/0", nil, 400},
		{"404", "/api/v1/rooms/3", domain.ErrRoomNotFound, 404},
		{"500", "/api/v1/rooms/3", errDB, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := do(t, newApp(t, &fakeRoomUC{err: tt.ucErr}, &fakeBookingUC{}), "GET", tt.path, "", "")
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d (body %s)", r.status, tt.status, r.body)
			}
			if tt.status != 200 {
				assertProblem(t, r, tt.status)
				return
			}
			var got apphttp.RoomResponse
			if err := json.Unmarshal([]byte(r.body), &got); err != nil || got.ID != 3 {
				t.Fatalf("body = %s", r.body)
			}
		})
	}
}

func TestListRooms(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		next     int64
		ucErr    error
		status   int
		wantIn   room.ListInput
		wantNext string
	}{
		{"200 first page", "", 0, nil, 200, room.ListInput{}, ""},
		{"200 with cursor", "?limit=1&after=5", 6, nil, 200, room.ListInput{Limit: 1, After: 5}, "6"},
		{"422 bad limit", "?limit=x", 0, nil, 422, room.ListInput{}, ""},
		{"422 from use case", "?limit=500", 0, &domain.ValidationError{Fields: []domain.FieldError{{Field: "limit", Message: "x"}}}, 422, room.ListInput{Limit: 500}, ""},
		{"500", "", 0, errDB, 500, room.ListInput{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeRoomUC{err: tt.ucErr, listNext: tt.next}
			r := do(t, newApp(t, uc, &fakeBookingUC{}), "GET", "/api/v1/rooms"+tt.query, "", "")
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d (body %s)", r.status, tt.status, r.body)
			}
			if tt.status != 200 {
				assertProblem(t, r, tt.status)
				return
			}
			if uc.gotList != tt.wantIn {
				t.Fatalf("use case input = %+v, want %+v", uc.gotList, tt.wantIn)
			}
			var got apphttp.RoomListResponse
			if err := json.Unmarshal([]byte(r.body), &got); err != nil || len(got.Data) != 1 {
				t.Fatalf("body = %s", r.body)
			}
			if (got.NextCursor == nil) != (tt.wantNext == "") || (got.NextCursor != nil && *got.NextCursor != tt.wantNext) {
				t.Fatalf("next_cursor = %v, want %q", got.NextCursor, tt.wantNext)
			}
		})
	}
}

func TestCreateBooking(t *testing.T) {
	valid := `{"booked_by":"Somchai","title":"Sync","start_at":"2026-12-03T10:00:00+07:00","end_at":"2026-12-03T11:00:00+07:00"}`
	tests := []struct {
		name      string
		path      string
		body      string
		ct        string
		ucErr     error
		status    int
		wantField string
	}{
		{"201 created", "/api/v1/rooms/1/bookings", valid, jsonCT, nil, 201, ""},
		{"400 bad room id", "/api/v1/rooms/x/bookings", valid, jsonCT, nil, 400, ""},
		{"400 malformed json", "/api/v1/rooms/1/bookings", `{`, jsonCT, nil, 400, ""},
		{"415", "/api/v1/rooms/1/bookings", valid, "text/plain", nil, 415, ""},
		{"422 bad timestamp", "/api/v1/rooms/1/bookings", `{"booked_by":"a","start_at":"tomorrow","end_at":"2026-12-03T11:00:00Z"}`, jsonCT, nil, 422, "start_at"},
		{"422 from use case", "/api/v1/rooms/1/bookings", valid, jsonCT, &domain.ValidationError{Fields: []domain.FieldError{{Field: "end_at", Message: "x"}}}, 422, "end_at"},
		{"404 room", "/api/v1/rooms/1/bookings", valid, jsonCT, domain.ErrRoomNotFound, 404, ""},
		{"409 overlap", "/api/v1/rooms/1/bookings", valid, jsonCT, domain.ErrBookingOverlap, 409, ""},
		{"503 timeout waiting for room lock", "/api/v1/rooms/1/bookings", valid, jsonCT, errTO, 503, ""},
		{"500", "/api/v1/rooms/1/bookings", valid, jsonCT, errDB, 500, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeBookingUC{err: tt.ucErr}
			r := do(t, newApp(t, &fakeRoomUC{}, uc), "POST", tt.path, tt.body, tt.ct)
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d (body %s)", r.status, tt.status, r.body)
			}
			if tt.status != 201 {
				p := assertProblem(t, r, tt.status)
				if tt.wantField != "" && (len(p.Errors) == 0 || p.Errors[0].Field != tt.wantField) {
					t.Fatalf("errors = %+v, want field %s", p.Errors, tt.wantField)
				}
				if tt.status == 409 && p.Detail != domain.ErrBookingOverlap.Msg {
					t.Fatalf("detail = %q", p.Detail)
				}
				if tt.status == 503 && r.header["Retry-After"] != "1" {
					t.Fatalf("Retry-After = %q, want 1", r.header["Retry-After"])
				}
				return
			}
			if r.header["Location"] != "/api/v1/bookings/7" {
				t.Fatalf("Location = %q", r.header["Location"])
			}
			if !uc.gotIn.StartAt.Equal(t0) || uc.gotIn.RoomID != 1 || uc.gotIn.BookedBy != "Somchai" {
				t.Fatalf("use case input = %+v", uc.gotIn)
			}
			var got apphttp.BookingResponse
			if err := json.Unmarshal([]byte(r.body), &got); err != nil || got.ID != 7 || got.Status != "active" {
				t.Fatalf("body = %s", r.body)
			}
		})
	}
}

func TestListBookingsByDate(t *testing.T) {
	tests := []struct {
		name      string
		path      string
		ucErr     error
		status    int
		wantDay   time.Time
		wantField string
	}{
		{"200 default tz Bangkok", "/api/v1/rooms/1/bookings?date=2026-12-03", nil, 200, time.Date(2026, 12, 2, 17, 0, 0, 0, time.UTC), ""},
		{"200 explicit tz UTC", "/api/v1/rooms/1/bookings?date=2026-12-03&tz=UTC", nil, 200, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), ""},
		{"400 bad room id", "/api/v1/rooms/-1/bookings?date=2026-12-03", nil, 400, time.Time{}, ""},
		{"422 missing date", "/api/v1/rooms/1/bookings", nil, 422, time.Time{}, "date"},
		{"422 bad date", "/api/v1/rooms/1/bookings?date=03-12-2026", nil, 422, time.Time{}, "date"},
		{"422 bad tz", "/api/v1/rooms/1/bookings?date=2026-12-03&tz=Mars/Base", nil, 422, time.Time{}, "tz"},
		{"404 room", "/api/v1/rooms/1/bookings?date=2026-12-03", domain.ErrRoomNotFound, 404, time.Time{}, ""},
		{"500", "/api/v1/rooms/1/bookings?date=2026-12-03", errDB, 500, time.Time{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeBookingUC{err: tt.ucErr}
			r := do(t, newApp(t, &fakeRoomUC{}, uc), "GET", tt.path, "", "")
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d (body %s)", r.status, tt.status, r.body)
			}
			if tt.status != 200 {
				p := assertProblem(t, r, tt.status)
				if tt.wantField != "" && (len(p.Errors) == 0 || p.Errors[0].Field != tt.wantField) {
					t.Fatalf("errors = %+v, want field %s", p.Errors, tt.wantField)
				}
				return
			}
			if !uc.gotDay.Equal(tt.wantDay) || uc.gotRoom != 1 {
				t.Fatalf("day = %v room = %d, want %v", uc.gotDay.UTC(), uc.gotRoom, tt.wantDay)
			}
			var got apphttp.BookingListResponse
			if err := json.Unmarshal([]byte(r.body), &got); err != nil || len(got.Data) != 1 || got.Data[0].ID != 7 {
				t.Fatalf("body = %s", r.body)
			}
		})
	}
}

func TestGetBooking(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		ucErr  error
		status int
	}{
		{"200", "/api/v1/bookings/7", nil, 200},
		{"400", "/api/v1/bookings/x", nil, 400},
		{"404", "/api/v1/bookings/7", domain.ErrBookingNotFound, 404},
		{"500", "/api/v1/bookings/7", errDB, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := do(t, newApp(t, &fakeRoomUC{}, &fakeBookingUC{err: tt.ucErr}), "GET", tt.path, "", "")
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d (body %s)", r.status, tt.status, r.body)
			}
			if tt.status != 200 {
				assertProblem(t, r, tt.status)
			}
		})
	}
}

func TestCancelBooking(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		ucErr  error
		status int
	}{
		{"204", "/api/v1/bookings/7", nil, 204},
		{"400", "/api/v1/bookings/x", nil, 400},
		{"404", "/api/v1/bookings/7", domain.ErrBookingNotFound, 404},
		{"409 already cancelled", "/api/v1/bookings/7", domain.ErrBookingAlreadyCancelled, 409},
		{"409 ended", "/api/v1/bookings/7", domain.ErrBookingEnded, 409},
		{"500", "/api/v1/bookings/7", errDB, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := do(t, newApp(t, &fakeRoomUC{}, &fakeBookingUC{err: tt.ucErr}), "DELETE", tt.path, "", "")
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d (body %s)", r.status, tt.status, r.body)
			}
			if tt.status == 204 {
				if r.body != "" {
					t.Fatalf("204 must have empty body, got %q", r.body)
				}
				return
			}
			assertProblem(t, r, tt.status)
		})
	}
}

func TestRequestTimeout(t *testing.T) {
	app := fiber.New()
	app.Use(apphttp.RequestTimeout(2 * time.Second))
	app.Get("/", func(c *fiber.Ctx) error {
		dl, ok := c.UserContext().Deadline()
		if !ok {
			return c.SendString("no deadline")
		}
		if left := time.Until(dl); left <= 0 || left > 2*time.Second {
			return c.SendString("bad deadline")
		}
		return c.SendString("ok")
	})
	r := do(t, app, "GET", "/", "", "")
	if r.body != "ok" {
		t.Fatalf("body = %q", r.body)
	}
}
