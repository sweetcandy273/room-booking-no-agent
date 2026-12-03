package gormrepo

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"roombooking/internal/domain"
	"roombooking/internal/usecase/room"
)

var _ room.Repository = (*RoomRepo)(nil)

// RoomRepo stores rooms.
type RoomRepo struct {
	db *gorm.DB
}

// NewRoomRepo creates a RoomRepo. db must be opened with TranslateError: true.
func NewRoomRepo(db *gorm.DB) *RoomRepo { return &RoomRepo{db: db} }

// Create inserts a room.
func (r *RoomRepo) Create(ctx context.Context, rm *domain.Room) error {
	m := roomModel{Name: rm.Name, Capacity: rm.Capacity}
	if err := r.db.WithContext(ctx).Create(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return domain.ErrRoomNameTaken
		}
		return fmt.Errorf("insert room: %w", err)
	}
	*rm = m.toDomain()
	return nil
}

// GetByID loads one room.
func (r *RoomRepo) GetByID(ctx context.Context, id int64) (domain.Room, error) {
	var m roomModel
	if err := r.db.WithContext(ctx).Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.Room{}, domain.ErrRoomNotFound
		}
		return domain.Room{}, fmt.Errorf("select room: %w", err)
	}
	return m.toDomain(), nil
}

// List returns up to limit rooms with id > afterID ordered by id (keyset).
func (r *RoomRepo) List(ctx context.Context, afterID int64, limit int) ([]domain.Room, error) {
	var ms []roomModel
	err := r.db.WithContext(ctx).
		Where("id > ?", afterID).
		Order("id").
		Limit(limit).
		Find(&ms).Error
	if err != nil {
		return nil, fmt.Errorf("list rooms: %w", err)
	}
	out := make([]domain.Room, len(ms))
	for i, m := range ms {
		out[i] = m.toDomain()
	}
	return out, nil
}
