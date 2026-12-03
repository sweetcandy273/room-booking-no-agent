package domain_test

import (
	"strings"
	"testing"

	"roombooking/internal/domain"
)

func TestNewRoom(t *testing.T) {
	tests := []struct {
		name     string
		roomName string
		capacity int
		wantErr  bool
		wantName string
	}{
		{"ok", "Meeting A", 10, false, "Meeting A"},
		{"trims name", "  Meeting B  ", 1, false, "Meeting B"},
		{"max capacity", "Hall", domain.MaxRoomCapacity, false, "Hall"},
		{"empty name", "  ", 10, true, ""},
		{"name too long", strings.Repeat("a", 101), 10, true, ""},
		{"zero capacity", "Meeting A", 0, true, ""},
		{"negative capacity", "Meeting A", -1, true, ""},
		{"capacity too large", "Meeting A", domain.MaxRoomCapacity + 1, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := domain.NewRoom(tt.roomName, tt.capacity)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && r.Name != tt.wantName {
				t.Fatalf("name = %q, want %q", r.Name, tt.wantName)
			}
		})
	}
}
