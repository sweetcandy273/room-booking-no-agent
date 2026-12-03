// Package domain holds business rules: entities, validation and domain errors.
// It must not import any framework (Fiber, GORM, database drivers).
package domain

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel error kinds. Outer layers translate them (e.g. to HTTP status codes).
var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrInvalidInput = errors.New("invalid input")
)

// Error is a domain error with a message that is safe to show to API clients.
// errors.Is(err, Kind) is true for its kind (ErrNotFound, ErrConflict, ...).
type Error struct {
	Kind error
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// Unwrap exposes the error kind to errors.Is.
func (e *Error) Unwrap() error { return e.Kind }

// Specific domain errors.
var (
	ErrRoomNotFound            = &Error{Kind: ErrNotFound, Msg: "room not found"}
	ErrBookingNotFound         = &Error{Kind: ErrNotFound, Msg: "booking not found"}
	ErrRoomNameTaken           = &Error{Kind: ErrConflict, Msg: "room name already exists"}
	ErrBookingOverlap          = &Error{Kind: ErrConflict, Msg: "room is already booked for an overlapping time range"}
	ErrBookingAlreadyCancelled = &Error{Kind: ErrConflict, Msg: "booking is already cancelled"}
	ErrBookingEnded            = &Error{Kind: ErrConflict, Msg: "booking has already ended and cannot be cancelled"}
)

// FieldError describes one invalid field.
type FieldError struct {
	Field   string
	Message string
}

// ValidationError groups field errors. errors.Is(err, ErrInvalidInput) is true.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for _, f := range e.Fields {
		parts = append(parts, fmt.Sprintf("%s: %s", f.Field, f.Message))
	}
	return "invalid input: " + strings.Join(parts, "; ")
}

// Is makes errors.Is(err, ErrInvalidInput) work for *ValidationError.
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }

// Add records a field error.
func (e *ValidationError) Add(field, msg string) {
	e.Fields = append(e.Fields, FieldError{Field: field, Message: msg})
}

// OrNil returns nil when no field errors were recorded.
func (e *ValidationError) OrNil() error {
	if len(e.Fields) == 0 {
		return nil
	}
	return e
}
