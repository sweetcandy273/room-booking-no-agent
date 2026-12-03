package http

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"roombooking/internal/domain"
)

// CreateRoomRequest is the body of POST /rooms.
type CreateRoomRequest struct {
	Name     string `json:"name"`
	Capacity int    `json:"capacity"`
}

// RoomResponse is one room.
type RoomResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Capacity  int       `json:"capacity"`
	CreatedAt time.Time `json:"created_at"`
}

// RoomListResponse is one page of rooms. NextCursor is the value for ?after=.
type RoomListResponse struct {
	Data       []RoomResponse `json:"data"`
	NextCursor *string        `json:"next_cursor"`
}

// CreateBookingRequest is the body of POST /rooms/{id}/bookings. Times are RFC 3339.
type CreateBookingRequest struct {
	BookedBy string `json:"booked_by"`
	Title    string `json:"title"`
	StartAt  string `json:"start_at"`
	EndAt    string `json:"end_at"`
}

// BookingResponse is one booking.
type BookingResponse struct {
	ID          int64      `json:"id"`
	RoomID      int64      `json:"room_id"`
	BookedBy    string     `json:"booked_by"`
	Title       string     `json:"title"`
	StartAt     time.Time  `json:"start_at"`
	EndAt       time.Time  `json:"end_at"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	CancelledAt *time.Time `json:"cancelled_at"`
}

// BookingListResponse lists bookings.
type BookingListResponse struct {
	Data []BookingResponse `json:"data"`
}

func toRoomResponse(r domain.Room) RoomResponse {
	return RoomResponse{ID: r.ID, Name: r.Name, Capacity: r.Capacity, CreatedAt: r.CreatedAt}
}

func toBookingResponse(b domain.Booking) BookingResponse {
	return BookingResponse{
		ID: b.ID, RoomID: b.RoomID, BookedBy: b.BookedBy, Title: b.Title,
		StartAt: b.StartAt, EndAt: b.EndAt, Status: string(b.Status),
		CreatedAt: b.CreatedAt, CancelledAt: b.CancelledAt,
	}
}

// decodeJSON requires a JSON content type and rejects unknown fields.
func decodeJSON(c *fiber.Ctx, dst any) error {
	if !strings.HasPrefix(strings.ToLower(c.Get(fiber.HeaderContentType)), fiber.MIMEApplicationJSON) {
		return fiber.NewError(fiber.StatusUnsupportedMediaType, "content type must be application/json")
	}
	dec := json.NewDecoder(strings.NewReader(string(c.Body())))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "malformed JSON body")
	}
	if dec.More() {
		return fiber.NewError(fiber.StatusBadRequest, "body must contain a single JSON object")
	}
	return nil
}

// pathID parses the positive int64 path parameter :id.
func pathID(c *fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, fiber.NewError(fiber.StatusBadRequest, "id must be a positive integer")
	}
	return id, nil
}

// parseTime parses an RFC 3339 timestamp; an empty value returns the zero time
// so the domain reports it as required.
func parseTime(ve *domain.ValidationError, field, v string) time.Time {
	if v == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		ve.Add(field, "must be an RFC 3339 timestamp, e.g. 2026-12-03T10:00:00+07:00")
		return time.Time{}
	}
	return t
}
