package booking

import (
	"context"
	"fmt"
	"strings"
	"time"

	"roombooking/internal/domain"
)

// CreateInput is the input for Create.
type CreateInput struct {
	RoomID   int64
	BookedBy string
	Title    string
	StartAt  time.Time
	EndAt    time.Time
}

// Service implements the booking use cases.
type Service struct {
	repo       Repository
	now        func() time.Time
	maxAdvance time.Duration
}

// NewService creates a booking Service. now is the clock (time.Now in
// production); maxAdvance is how far ahead a booking may start.
func NewService(repo Repository, now func() time.Time, maxAdvance time.Duration) *Service {
	return &Service{repo: repo, now: now, maxAdvance: maxAdvance}
}

// Create books a room for [StartAt, EndAt). The overlap check and the insert
// run under the room lock, so two concurrent requests for overlapping slots
// cannot both succeed.
func (s *Service) Create(ctx context.Context, in CreateInput) (domain.Booking, error) {
	ve := &domain.ValidationError{}
	domain.ValidateBookedBy(ve, in.BookedBy)
	domain.ValidateTitle(ve, in.Title)
	domain.CheckBookingSlot(ve, in.StartAt, in.EndAt, s.now(), s.maxAdvance)
	if err := ve.OrNil(); err != nil {
		return domain.Booking{}, err
	}

	b := domain.Booking{
		RoomID:   in.RoomID,
		BookedBy: strings.TrimSpace(in.BookedBy),
		Title:    strings.TrimSpace(in.Title),
		StartAt:  in.StartAt.UTC(),
		EndAt:    in.EndAt.UTC(),
		Status:   domain.BookingActive,
	}
	err := s.repo.WithRoomLock(ctx, in.RoomID, func(ctx context.Context, tx LockedStore) error {
		overlap, err := tx.HasActiveOverlap(ctx, b.RoomID, b.StartAt, b.EndAt)
		if err != nil {
			return err
		}
		if overlap {
			return domain.ErrBookingOverlap
		}
		return tx.Create(ctx, &b)
	})
	if err != nil {
		return domain.Booking{}, fmt.Errorf("create booking for room %d: %w", in.RoomID, err)
	}
	return b, nil
}

// Get returns one booking.
func (s *Service) Get(ctx context.Context, id int64) (domain.Booking, error) {
	b, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return domain.Booking{}, fmt.Errorf("get booking %d: %w", id, err)
	}
	return b, nil
}

// ListByRoomOnDate returns the room's active bookings that overlap the
// calendar day containing day (in day's location), ordered by start time.
func (s *Service) ListByRoomOnDate(ctx context.Context, roomID int64, day time.Time) ([]domain.Booking, error) {
	ok, err := s.repo.RoomExists(ctx, roomID)
	if err != nil {
		return nil, fmt.Errorf("check room %d: %w", roomID, err)
	}
	if !ok {
		return nil, domain.ErrRoomNotFound
	}
	from, to := domain.DayRange(day)
	list, err := s.repo.ListActiveInRange(ctx, roomID, from, to)
	if err != nil {
		return nil, fmt.Errorf("list bookings of room %d: %w", roomID, err)
	}
	return list, nil
}

// Cancel cancels an active booking that has not ended yet.
func (s *Service) Cancel(ctx context.Context, id int64) error {
	b, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get booking %d: %w", id, err)
	}
	now := s.now().UTC()
	if err := b.CanCancel(now); err != nil {
		return err
	}
	if err := s.repo.Cancel(ctx, id, now); err != nil {
		return fmt.Errorf("cancel booking %d: %w", id, err)
	}
	return nil
}
