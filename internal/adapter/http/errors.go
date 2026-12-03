// Package http is the Fiber delivery adapter: DTOs, handlers and the single
// error-to-HTTP mapping.
package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gofiber/fiber/v2"

	"roombooking/internal/domain"
)

// Problem is an RFC 9457 problem details response (application/problem+json).
type Problem struct {
	Type   string         `json:"type"`
	Title  string         `json:"title"`
	Status int            `json:"status"`
	Detail string         `json:"detail,omitempty"`
	Errors []ProblemField `json:"errors,omitempty"`
}

// ProblemField is one invalid field.
type ProblemField struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

const problemContentType = "application/problem+json"

func writeProblem(c *fiber.Ctx, status int, detail string, fields []ProblemField) error {
	return c.Status(status).JSON(Problem{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
		Detail: detail,
		Errors: fields,
	}, problemContentType)
}

// ErrorHandler maps errors to HTTP. It is the ONLY place that knows the
// mapping, and it never exposes internal error text for 5xx.
func ErrorHandler(log *slog.Logger) fiber.ErrorHandler {
	return func(c *fiber.Ctx, err error) error {
		var (
			ve *domain.ValidationError
			de *domain.Error
			fe *fiber.Error
		)
		switch {
		case errors.As(err, &ve):
			fields := make([]ProblemField, len(ve.Fields))
			for i, f := range ve.Fields {
				fields[i] = ProblemField{Field: f.Field, Message: f.Message}
			}
			return writeProblem(c, http.StatusUnprocessableEntity, "request has invalid fields", fields)
		case errors.As(err, &de) && errors.Is(de, domain.ErrNotFound):
			return writeProblem(c, http.StatusNotFound, de.Msg, nil)
		case errors.As(err, &de) && errors.Is(de, domain.ErrConflict):
			return writeProblem(c, http.StatusConflict, de.Msg, nil)
		case errors.Is(err, context.DeadlineExceeded):
			// Usually: the room is busy with concurrent bookings. Safe to retry.
			log.WarnContext(c.UserContext(), "request timed out", "err", err, "method", c.Method(), "path", c.Path())
			c.Set(fiber.HeaderRetryAfter, "1")
			return writeProblem(c, http.StatusServiceUnavailable, "the server is busy, please retry", nil)
		case errors.As(err, &fe):
			return writeProblem(c, fe.Code, fe.Message, nil)
		default:
			log.ErrorContext(c.UserContext(), "unhandled error", "err", err, "method", c.Method(), "path", c.Path())
			return writeProblem(c, http.StatusInternalServerError, "", nil)
		}
	}
}
