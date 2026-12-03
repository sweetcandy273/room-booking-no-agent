// Package booking implements the booking use cases: create, get, list a
// room's bookings for a day and cancel.
package booking

import (
	"context"
	"time"

	"roombooking/internal/domain"
)

// Repository is the persistence port the booking use cases need.
type Repository interface {
	// WithRoomLock runs fn inside one transaction that holds an exclusive lock
	// on the room, so concurrent bookings of the same room are serialized.
	// Returns domain.ErrRoomNotFound when the room does not exist.
	WithRoomLock(ctx context.Context, roomID int64, fn func(ctx context.Context, tx LockedStore) error) error
	// RoomExists reports whether the room exists.
	RoomExists(ctx context.Context, roomID int64) (bool, error)
	// GetByID returns domain.ErrBookingNotFound when missing.
	GetByID(ctx context.Context, id int64) (domain.Booking, error)
	// ListActiveInRange returns active bookings of the room that overlap
	// [from, to), ordered by StartAt.
	ListActiveInRange(ctx context.Context, roomID int64, from, to time.Time) ([]domain.Booking, error)
	// Cancel marks an active booking cancelled. Returns
	// domain.ErrBookingAlreadyCancelled when it was not active anymore.
	Cancel(ctx context.Context, id int64, at time.Time) error
}

// LockedStore is the part of the repository usable while the room lock is held.
type LockedStore interface {
	// HasActiveOverlap reports whether an active booking of the room overlaps [start, end).
	HasActiveOverlap(ctx context.Context, roomID int64, start, end time.Time) (bool, error)
	// Create inserts b and sets its ID and CreatedAt.
	Create(ctx context.Context, b *domain.Booking) error
}
