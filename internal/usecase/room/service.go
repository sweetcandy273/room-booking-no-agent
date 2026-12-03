package room

import (
	"context"
	"fmt"

	"roombooking/internal/domain"
)

// Pagination limits.
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// CreateInput is the input for Create.
type CreateInput struct {
	Name     string
	Capacity int
}

// ListInput is the input for List. After is the keyset cursor (last seen ID).
type ListInput struct {
	Limit int
	After int64
}

// ListResult is one page of rooms. NextAfter is 0 when there are no more pages.
type ListResult struct {
	Rooms     []domain.Room
	NextAfter int64
}

// Service implements the room use cases.
type Service struct {
	repo Repository
}

// NewService creates a room Service.
func NewService(repo Repository) *Service { return &Service{repo: repo} }

// Create validates and stores a new room.
func (s *Service) Create(ctx context.Context, in CreateInput) (domain.Room, error) {
	r, err := domain.NewRoom(in.Name, in.Capacity)
	if err != nil {
		return domain.Room{}, err
	}
	if err := s.repo.Create(ctx, &r); err != nil {
		return domain.Room{}, fmt.Errorf("create room: %w", err)
	}
	return r, nil
}

// Get returns one room.
func (s *Service) Get(ctx context.Context, id int64) (domain.Room, error) {
	r, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return domain.Room{}, fmt.Errorf("get room %d: %w", id, err)
	}
	return r, nil
}

// List returns a page of rooms ordered by ID (keyset pagination).
func (s *Service) List(ctx context.Context, in ListInput) (ListResult, error) {
	ve := &domain.ValidationError{}
	if in.Limit < 0 || in.Limit > MaxLimit {
		ve.Add("limit", "must be between 1 and 100")
	}
	if in.After < 0 {
		ve.Add("after", "must not be negative")
	}
	if err := ve.OrNil(); err != nil {
		return ListResult{}, err
	}
	limit := in.Limit
	if limit == 0 {
		limit = DefaultLimit
	}

	rooms, err := s.repo.List(ctx, in.After, limit+1) // one extra row tells us if there is a next page
	if err != nil {
		return ListResult{}, fmt.Errorf("list rooms: %w", err)
	}
	res := ListResult{Rooms: rooms}
	if len(rooms) > limit {
		res.Rooms = rooms[:limit]
		res.NextAfter = res.Rooms[limit-1].ID
	}
	return res, nil
}
