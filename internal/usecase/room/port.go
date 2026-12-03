// Package room implements the room use cases: create, get and list.
package room

import (
	"context"

	"roombooking/internal/domain"
)

// Repository is the persistence port the room use cases need.
type Repository interface {
	// Create inserts r and sets its ID and CreatedAt. Duplicate name -> domain.ErrRoomNameTaken.
	Create(ctx context.Context, r *domain.Room) error
	// GetByID returns domain.ErrRoomNotFound when missing.
	GetByID(ctx context.Context, id int64) (domain.Room, error)
	// List returns up to limit rooms with ID > afterID ordered by ID.
	List(ctx context.Context, afterID int64, limit int) ([]domain.Room, error)
}
