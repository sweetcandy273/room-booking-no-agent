package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	apphttp "roombooking/internal/adapter/http"
)

type pingFunc func(ctx context.Context) error

func (f pingFunc) PingContext(ctx context.Context) error { return f(ctx) }

func TestHealth(t *testing.T) {
	tests := []struct {
		name   string
		ping   pingFunc
		status int
	}{
		{"200 database reachable", func(context.Context) error { return nil }, 200},
		{"503 ping error", func(context.Context) error { return errors.New("dial tcp 10.0.0.5:5432: secret host") }, 503},
		{"503 ping slower than timeout", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, 503},
		{"200 ping gets a deadline", func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok {
				return errors.New("no deadline")
			}
			return nil
		}, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := fiber.New(fiber.Config{ErrorHandler: apphttp.ErrorHandler(slog.New(slog.DiscardHandler))})
			apphttp.NewHealthHandler(tt.ping, 50*time.Millisecond, slog.New(slog.DiscardHandler)).Register(app)

			r := do(t, app, "GET", "/healthz", "", "")
			if r.status != tt.status {
				t.Fatalf("status = %d, want %d (body %s)", r.status, tt.status, r.body)
			}
			if tt.status == 503 {
				assertProblem(t, r, 503)
				if strings.Contains(r.body, "secret") {
					t.Fatalf("internal error leaked: %s", r.body)
				}
				return
			}
			var got map[string]string
			if err := json.Unmarshal([]byte(r.body), &got); err != nil || got["status"] != "ok" || got["database"] != "ok" {
				t.Fatalf("body = %s", r.body)
			}
		})
	}
}
