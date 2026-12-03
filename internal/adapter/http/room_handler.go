package http

import (
	"context"
	"strconv"

	"github.com/gofiber/fiber/v2"

	"roombooking/internal/domain"
	"roombooking/internal/usecase/room"
)

// RoomUseCase is the input port the room handler needs.
type RoomUseCase interface {
	Create(ctx context.Context, in room.CreateInput) (domain.Room, error)
	Get(ctx context.Context, id int64) (domain.Room, error)
	List(ctx context.Context, in room.ListInput) (room.ListResult, error)
}

// RoomHandler serves /rooms.
type RoomHandler struct {
	uc RoomUseCase
}

// NewRoomHandler creates a RoomHandler.
func NewRoomHandler(uc RoomUseCase) *RoomHandler { return &RoomHandler{uc: uc} }

// Register mounts the room routes.
func (h *RoomHandler) Register(r fiber.Router) {
	r.Post("/rooms", h.create)
	r.Get("/rooms", h.list)
	r.Get("/rooms/:id", h.get)
}

func (h *RoomHandler) create(c *fiber.Ctx) error {
	var req CreateRoomRequest
	if err := decodeJSON(c, &req); err != nil {
		return err
	}
	rm, err := h.uc.Create(c.UserContext(), room.CreateInput{Name: req.Name, Capacity: req.Capacity})
	if err != nil {
		return err
	}
	c.Location("/api/v1/rooms/" + strconv.FormatInt(rm.ID, 10))
	return c.Status(fiber.StatusCreated).JSON(toRoomResponse(rm))
}

func (h *RoomHandler) get(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	rm, err := h.uc.Get(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(toRoomResponse(rm))
}

func (h *RoomHandler) list(c *fiber.Ctx) error {
	ve := &domain.ValidationError{}
	limit := queryInt(c, ve, "limit")
	after := queryInt(c, ve, "after")
	if err := ve.OrNil(); err != nil {
		return err
	}
	res, err := h.uc.List(c.UserContext(), room.ListInput{Limit: int(limit), After: after})
	if err != nil {
		return err
	}
	out := RoomListResponse{Data: make([]RoomResponse, len(res.Rooms))}
	for i, r := range res.Rooms {
		out.Data[i] = toRoomResponse(r)
	}
	if res.NextAfter > 0 {
		next := strconv.FormatInt(res.NextAfter, 10)
		out.NextCursor = &next
	}
	return c.JSON(out)
}

func queryInt(c *fiber.Ctx, ve *domain.ValidationError, name string) int64 {
	v := c.Query(name)
	if v == "" {
		return 0
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil {
		ve.Add(name, "must be an integer")
		return 0
	}
	return n
}
