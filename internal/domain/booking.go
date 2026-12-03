package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Booking rules.
const (
	MinBookingDuration = 15 * time.Minute
	MaxBookingDuration = 4 * time.Hour
	MaxBookedByLen     = 100
	MaxTitleLen        = 200
)

// BookingStatus is the lifecycle state of a booking.
type BookingStatus string

// Booking statuses. Cancelled bookings are kept for history and never block a slot.
const (
	BookingActive    BookingStatus = "active"
	BookingCancelled BookingStatus = "cancelled"
)

// Booking reserves a room for the half-open interval [StartAt, EndAt).
type Booking struct {
	ID          int64
	RoomID      int64
	BookedBy    string
	Title       string
	StartAt     time.Time
	EndAt       time.Time
	Status      BookingStatus
	CreatedAt   time.Time
	CancelledAt *time.Time
}

// ValidateBookingSlot checks the time rules: start not in the past and at most
// maxAdvance ahead of now, end after start, duration between 15 minutes and 4 hours.
func ValidateBookingSlot(start, end, now time.Time, maxAdvance time.Duration) error {
	ve := &ValidationError{}
	CheckBookingSlot(ve, start, end, now, maxAdvance)
	return ve.OrNil()
}

// CheckBookingSlot adds the time-rule violations of [start, end) to ve.
func CheckBookingSlot(ve *ValidationError, start, end, now time.Time, maxAdvance time.Duration) {
	switch {
	case start.IsZero():
		ve.Add("start_at", "is required")
	case start.Before(now):
		ve.Add("start_at", "must not be in the past")
	case start.After(now.Add(maxAdvance)):
		ve.Add("start_at", fmt.Sprintf("must be at most %d days ahead", int(maxAdvance/(24*time.Hour))))
	}
	if end.IsZero() {
		ve.Add("end_at", "is required")
	} else if !start.IsZero() {
		switch d := end.Sub(start); {
		case d <= 0:
			ve.Add("end_at", "must be after start_at")
		case d < MinBookingDuration:
			ve.Add("end_at", "booking must be at least 15 minutes")
		case d > MaxBookingDuration:
			ve.Add("end_at", "booking must be at most 4 hours")
		}
	}
}

// ValidateBookedBy checks the name of the person booking.
func ValidateBookedBy(ve *ValidationError, bookedBy string) {
	switch n := utf8.RuneCountInString(strings.TrimSpace(bookedBy)); {
	case n == 0:
		ve.Add("booked_by", "is required")
	case n > MaxBookedByLen:
		ve.Add("booked_by", "must be at most 100 characters")
	}
}

// ValidateTitle checks the optional booking title.
func ValidateTitle(ve *ValidationError, title string) {
	if utf8.RuneCountInString(title) > MaxTitleLen {
		ve.Add("title", "must be at most 200 characters")
	}
}

// CanCancel reports whether the booking may be cancelled at now.
func (b Booking) CanCancel(now time.Time) error {
	if b.Status == BookingCancelled {
		return ErrBookingAlreadyCancelled
	}
	if !b.EndAt.After(now) {
		return ErrBookingEnded
	}
	return nil
}

// DayRange returns the [from, to) instants (UTC) of the calendar day that
// contains t, in t's location.
func DayRange(t time.Time) (from, to time.Time) {
	y, m, d := t.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	end := time.Date(y, m, d+1, 0, 0, 0, 0, t.Location())
	return start.UTC(), end.UTC()
}
