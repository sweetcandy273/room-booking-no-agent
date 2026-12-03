package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Room limits.
const (
	MaxRoomNameLen  = 100
	MaxRoomCapacity = 10000
)

// Room is a bookable meeting room.
type Room struct {
	ID        int64
	Name      string
	Capacity  int
	CreatedAt time.Time
}

// NewRoom validates input and returns a new (unsaved) room.
func NewRoom(name string, capacity int) (Room, error) {
	name = strings.TrimSpace(name)
	ve := &ValidationError{}
	switch n := utf8.RuneCountInString(name); {
	case n == 0:
		ve.Add("name", "is required")
	case n > MaxRoomNameLen:
		ve.Add("name", "must be at most 100 characters")
	}
	if capacity < 1 || capacity > MaxRoomCapacity {
		ve.Add("capacity", "must be between 1 and 10000")
	}
	if err := ve.OrNil(); err != nil {
		return Room{}, err
	}
	return Room{Name: name, Capacity: capacity}, nil
}
