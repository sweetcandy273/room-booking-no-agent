package gormrepo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"roombooking/internal/domain"
	"roombooking/internal/usecase/booking"
)

var (
	_ booking.Repository  = (*BookingRepo)(nil)
	_ booking.LockedStore = lockedStore{}
)

// BookingRepo stores bookings.
type BookingRepo struct {
	db *gorm.DB
}

// NewBookingRepo creates a BookingRepo.
func NewBookingRepo(db *gorm.DB) *BookingRepo { return &BookingRepo{db: db} }

// WithRoomLock runs fn in a READ COMMITTED transaction that first takes
// SELECT ... FOR UPDATE on the room row. Every booking insert for a room goes
// through this lock, so overlap check + insert are serialized per room on both
// PostgreSQL and MySQL/InnoDB. READ COMMITTED makes the overlap query (run after
// the lock is granted) see bookings committed by the previous lock holder,
// also on MySQL whose default is REPEATABLE READ.
func (r *BookingRepo) WithRoomLock(ctx context.Context, roomID int64, fn func(context.Context, booking.LockedStore) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ids []int64
		err := tx.Model(&roomModel{}).
			Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Where("id = ?", roomID).
			Pluck("id", &ids).Error
		if err != nil {
			return fmt.Errorf("lock room: %w", err)
		}
		if len(ids) == 0 {
			return domain.ErrRoomNotFound
		}
		return fn(ctx, lockedStore{db: tx})
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

type lockedStore struct {
	db *gorm.DB
}

// HasActiveOverlap uses the half-open interval test start < :end AND end > :start,
// so back-to-back bookings (10:00-11:00 then 11:00-12:00) are allowed.
func (s lockedStore) HasActiveOverlap(ctx context.Context, roomID int64, start, end time.Time) (bool, error) {
	var ids []int64
	err := s.db.WithContext(ctx).Model(&bookingModel{}).
		Where("room_id = ? AND start_at < ? AND end_at > ? AND status = ?", roomID, end.UTC(), start.UTC(), string(domain.BookingActive)).
		Limit(1).
		Pluck("id", &ids).Error
	if err != nil {
		return false, fmt.Errorf("check overlap: %w", err)
	}
	return len(ids) > 0, nil
}

func (s lockedStore) Create(ctx context.Context, b *domain.Booking) error {
	m := bookingFromDomain(*b)
	if err := s.db.WithContext(ctx).Omit(clause.Associations).Create(&m).Error; err != nil {
		return fmt.Errorf("insert booking: %w", err)
	}
	*b = m.toDomain()
	return nil
}

// RoomExists reports whether the room exists.
func (r *BookingRepo) RoomExists(ctx context.Context, roomID int64) (bool, error) {
	var ids []int64
	err := r.db.WithContext(ctx).Model(&roomModel{}).Where("id = ?", roomID).Limit(1).Pluck("id", &ids).Error
	if err != nil {
		return false, fmt.Errorf("check room: %w", err)
	}
	return len(ids) > 0, nil
}

// GetByID loads one booking.
func (r *BookingRepo) GetByID(ctx context.Context, id int64) (domain.Booking, error) {
	var m bookingModel
	if err := r.db.WithContext(ctx).Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.Booking{}, domain.ErrBookingNotFound
		}
		return domain.Booking{}, fmt.Errorf("select booking: %w", err)
	}
	return m.toDomain(), nil
}

// ListActiveInRange returns active bookings overlapping [from, to) ordered by start.
func (r *BookingRepo) ListActiveInRange(ctx context.Context, roomID int64, from, to time.Time) ([]domain.Booking, error) {
	var ms []bookingModel
	err := r.db.WithContext(ctx).
		Where("room_id = ? AND start_at < ? AND end_at > ? AND status = ?", roomID, to.UTC(), from.UTC(), string(domain.BookingActive)).
		Order("start_at, id").
		Find(&ms).Error
	if err != nil {
		return nil, fmt.Errorf("list bookings: %w", err)
	}
	out := make([]domain.Booking, len(ms))
	for i, m := range ms {
		out[i] = m.toDomain()
	}
	return out, nil
}

// Cancel flips an active booking to cancelled with a conditional UPDATE, so
// two concurrent cancels cannot both succeed.
func (r *BookingRepo) Cancel(ctx context.Context, id int64, at time.Time) error {
	res := r.db.WithContext(ctx).Model(&bookingModel{}).
		Where("id = ? AND status = ?", id, string(domain.BookingActive)).
		Updates(map[string]any{"status": string(domain.BookingCancelled), "cancelled_at": at.UTC()})
	if res.Error != nil {
		return fmt.Errorf("cancel booking: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrBookingAlreadyCancelled
	}
	return nil
}
