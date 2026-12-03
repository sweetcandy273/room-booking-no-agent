// Package gormrepo implements the persistence ports with GORM. The SQL used
// here is portable between PostgreSQL and MySQL/MariaDB.
package gormrepo

import (
	"time"

	"gorm.io/gorm"

	"roombooking/internal/domain"
)

type roomModel struct {
	ID        int64     `gorm:"primaryKey;autoIncrement"`
	Name      string    `gorm:"size:100;not null;uniqueIndex:uq_rooms_name"`
	Capacity  int       `gorm:"not null"`
	CreatedAt time.Time `gorm:"not null"`
}

func (roomModel) TableName() string { return "rooms" }

type bookingModel struct {
	ID       int64  `gorm:"primaryKey;autoIncrement"`
	RoomID   int64  `gorm:"not null;index:idx_bookings_room_start,priority:1"`
	BookedBy string `gorm:"size:100;not null"`
	Title    string `gorm:"size:200;not null;default:''"`
	// Overlap lookups filter on (room_id, start_at < ?) then end_at > ?.
	StartAt     time.Time `gorm:"not null;index:idx_bookings_room_start,priority:2"`
	EndAt       time.Time `gorm:"not null;check:chk_bookings_time,end_at > start_at"`
	Status      string    `gorm:"size:16;not null"`
	CreatedAt   time.Time `gorm:"not null"`
	CancelledAt *time.Time
	Room        roomModel `gorm:"foreignKey:RoomID;constraint:OnUpdate:RESTRICT,OnDelete:RESTRICT"`
}

func (bookingModel) TableName() string { return "bookings" }

// Migrate creates or updates the schema. It works on PostgreSQL and MySQL.
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&roomModel{}, &bookingModel{})
}

func (m roomModel) toDomain() domain.Room {
	return domain.Room{ID: m.ID, Name: m.Name, Capacity: m.Capacity, CreatedAt: m.CreatedAt.UTC()}
}

func (m bookingModel) toDomain() domain.Booking {
	b := domain.Booking{
		ID:        m.ID,
		RoomID:    m.RoomID,
		BookedBy:  m.BookedBy,
		Title:     m.Title,
		StartAt:   m.StartAt.UTC(),
		EndAt:     m.EndAt.UTC(),
		Status:    domain.BookingStatus(m.Status),
		CreatedAt: m.CreatedAt.UTC(),
	}
	if m.CancelledAt != nil {
		t := m.CancelledAt.UTC()
		b.CancelledAt = &t
	}
	return b
}

func bookingFromDomain(b domain.Booking) bookingModel {
	return bookingModel{
		ID:          b.ID,
		RoomID:      b.RoomID,
		BookedBy:    b.BookedBy,
		Title:       b.Title,
		StartAt:     b.StartAt.UTC(),
		EndAt:       b.EndAt.UTC(),
		Status:      string(b.Status),
		CreatedAt:   b.CreatedAt,
		CancelledAt: b.CancelledAt,
	}
}
