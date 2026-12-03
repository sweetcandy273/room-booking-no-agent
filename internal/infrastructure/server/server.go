// Package server builds the Fiber app: middleware, limits and route mounting.
package server

import (
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/fiber/v2/middleware/requestid"

	apphttp "roombooking/internal/adapter/http"
	"roombooking/internal/adapter/web"
)

// Options are the HTTP server limits (from config).
type Options struct {
	ReadTimeout    time.Duration
	WriteTimeout   time.Duration
	IdleTimeout    time.Duration
	BodyLimit      int
	RequestTimeout time.Duration // must be shorter than WriteTimeout so the client still receives the 503
}

// New creates the Fiber app and mounts the web UI (/, /static/*), /healthz and /api/v1.
func New(log *slog.Logger, opt Options, ui *web.Handler, health *apphttp.HealthHandler, rooms *apphttp.RoomHandler, bookings *apphttp.BookingHandler) (*fiber.App, error) {
	app := fiber.New(fiber.Config{
		AppName:      "room-booking",
		ErrorHandler: apphttp.ErrorHandler(log),
		BodyLimit:    opt.BodyLimit,
		ReadTimeout:  opt.ReadTimeout,
		WriteTimeout: opt.WriteTimeout,
		IdleTimeout:  opt.IdleTimeout,
	})
	app.Use(recover.New())
	app.Use(requestid.New())
	app.Use(apphttp.RequestTimeout(opt.RequestTimeout))

	if err := ui.Register(app); err != nil {
		return nil, err
	}
	health.Register(app)

	v1 := app.Group("/api/v1")
	rooms.Register(v1)
	bookings.Register(v1)
	return app, nil
}
