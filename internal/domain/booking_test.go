package domain_test

import (
	"errors"
	"testing"
	"time"

	"roombooking/internal/domain"
)

func TestValidateBookingSlot(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	const maxAdvance = 90 * 24 * time.Hour

	tests := []struct {
		name      string
		start     time.Time
		end       time.Time
		wantField string // empty = valid
	}{
		{"exactly 15 minutes", now.Add(time.Hour), now.Add(time.Hour + 15*time.Minute), ""},
		{"exactly 4 hours", now.Add(time.Hour), now.Add(5 * time.Hour), ""},
		{"starts right now", now, now.Add(30 * time.Minute), ""},
		{"shorter than 15 minutes", now.Add(time.Hour), now.Add(time.Hour + 14*time.Minute), "end_at"},
		{"longer than 4 hours", now.Add(time.Hour), now.Add(5*time.Hour + time.Minute), "end_at"},
		{"end before start", now.Add(2 * time.Hour), now.Add(time.Hour), "end_at"},
		{"end equals start", now.Add(time.Hour), now.Add(time.Hour), "end_at"},
		{"start in the past", now.Add(-time.Minute), now.Add(30 * time.Minute), "start_at"},
		{"zero start", time.Time{}, now.Add(time.Hour), "start_at"},
		{"zero end", now.Add(time.Hour), time.Time{}, "end_at"},
		{"start exactly at max advance", now.Add(maxAdvance), now.Add(maxAdvance + time.Hour), ""},
		{"start beyond max advance", now.Add(maxAdvance + time.Minute), now.Add(maxAdvance + time.Hour), "start_at"},
		{"far future year 9999", time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, 1, 1, 1, 0, 0, 0, time.UTC), "start_at"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := domain.ValidateBookingSlot(tt.start, tt.end, now, maxAdvance)
			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("want nil, got %v", err)
				}
				return
			}
			var ve *domain.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("want *ValidationError, got %v", err)
			}
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("errors.Is(ErrInvalidInput) = false")
			}
			if ve.Fields[0].Field != tt.wantField {
				t.Fatalf("field = %q, want %q", ve.Fields[0].Field, tt.wantField)
			}
		})
	}
}

func TestValidateBookedBy(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{"ok", "Somchai", false},
		{"thai name", "สมชาย ใจดี", false},
		{"empty", "", true},
		{"only spaces", "   ", true},
		{"too long", string(make([]rune, 101)), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ve := &domain.ValidationError{}
			domain.ValidateBookedBy(ve, tt.in)
			if got := ve.OrNil() != nil; got != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", ve.OrNil(), tt.wantErr)
			}
		})
	}
}

func TestBookingCanCancel(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	active := domain.Booking{Status: domain.BookingActive, StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)}
	ended := domain.Booking{Status: domain.BookingActive, StartAt: now.Add(-2 * time.Hour), EndAt: now.Add(-time.Hour)}
	cancelled := domain.Booking{Status: domain.BookingCancelled, StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)}

	tests := []struct {
		name string
		b    domain.Booking
		want error
	}{
		{"active future", active, nil},
		{"already ended", ended, domain.ErrBookingEnded},
		{"already cancelled", cancelled, domain.ErrBookingAlreadyCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.b.CanCancel(now); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
	if !errors.Is(domain.ErrBookingEnded, domain.ErrConflict) {
		t.Fatal("ErrBookingEnded must be a conflict")
	}
}

func TestDayRange(t *testing.T) {
	bkk, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Skip("tzdata not available")
	}
	from, to := domain.DayRange(time.Date(2026, 12, 3, 15, 0, 0, 0, bkk))
	if want := time.Date(2026, 12, 2, 17, 0, 0, 0, time.UTC); !from.Equal(want) {
		t.Fatalf("from = %v, want %v", from, want)
	}
	if to.Sub(from) != 24*time.Hour {
		t.Fatalf("range = %v, want 24h", to.Sub(from))
	}
}
