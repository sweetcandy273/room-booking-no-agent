package http

import (
	"context"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"

	"roombooking/internal/domain"
	"roombooking/internal/usecase/booking"
)

// BookingUseCase is the input port the booking handler needs.
type BookingUseCase interface {
	Create(ctx context.Context, in booking.CreateInput) (domain.Booking, error)
	Get(ctx context.Context, id int64) (domain.Booking, error)
	ListByRoomOnDate(ctx context.Context, roomID int64, day time.Time) ([]domain.Booking, error)
	Cancel(ctx context.Context, id int64) error
}

// BookingHandler serves booking routes.
type BookingHandler struct {
	uc        BookingUseCase
	defaultTZ *time.Location
}

// NewBookingHandler creates a BookingHandler. defaultTZ is used to interpret
// ?date= when the client sends no ?tz=.
func NewBookingHandler(uc BookingUseCase, defaultTZ *time.Location) *BookingHandler {
	return &BookingHandler{uc: uc, defaultTZ: defaultTZ}
}

// Register mounts the booking routes.
func (h *BookingHandler) Register(r fiber.Router) {
	r.Post("/rooms/:id/bookings", h.create)
	r.Get("/rooms/:id/bookings", h.listByDate)
	r.Get("/bookings/:id", h.get)
	r.Delete("/bookings/:id", h.cancel)
}

func (h *BookingHandler) create(c *fiber.Ctx) error {
	roomID, err := pathID(c)
	if err != nil {
		return err
	}
	var req CreateBookingRequest
	if err := decodeJSON(c, &req); err != nil {
		return err
	}
	ve := &domain.ValidationError{}
	start := parseTime(ve, "start_at", req.StartAt)
	end := parseTime(ve, "end_at", req.EndAt)
	if err := ve.OrNil(); err != nil {
		return err
	}
	b, err := h.uc.Create(c.UserContext(), booking.CreateInput{
		RoomID: roomID, BookedBy: req.BookedBy, Title: req.Title, StartAt: start, EndAt: end,
	})
	if err != nil {
		return err
	}
	c.Location("/api/v1/bookings/" + strconv.FormatInt(b.ID, 10))
	return c.Status(fiber.StatusCreated).JSON(toBookingResponse(b))
}

func (h *BookingHandler) listByDate(c *fiber.Ctx) error {
	roomID, err := pathID(c)
	if err != nil {
		return err
	}
	ve := &domain.ValidationError{}
	loc := h.defaultTZ
	if tz := c.Query("tz"); tz != "" {
		l, err := time.LoadLocation(tz)
		if err != nil {
			ve.Add("tz", "must be an IANA time zone, e.g. Asia/Bangkok")
		} else {
			loc = l
		}
	}
	var day time.Time
	switch d := c.Query("date"); d {
	case "":
		ve.Add("date", "is required (YYYY-MM-DD)")
	default:
		day, err = time.ParseInLocation(time.DateOnly, d, loc)
		if err != nil {
			ve.Add("date", "must be YYYY-MM-DD")
		}
	}
	if err := ve.OrNil(); err != nil {
		return err
	}
	list, err := h.uc.ListByRoomOnDate(c.UserContext(), roomID, day)
	if err != nil {
		return err
	}
	out := BookingListResponse{Data: make([]BookingResponse, len(list))}
	for i, b := range list {
		out.Data[i] = toBookingResponse(b)
	}
	return c.JSON(out)
}

func (h *BookingHandler) get(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	b, err := h.uc.Get(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(toBookingResponse(b))
}

func (h *BookingHandler) cancel(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	if err := h.uc.Cancel(c.UserContext(), id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
