package http

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"
)

// Pinger checks the database connection; *sql.DB satisfies it.
type Pinger interface {
	PingContext(ctx context.Context) error
}

// HealthHandler serves GET /healthz: 200 when the database answers a ping
// within timeout, 503 otherwise (so load balancers stop routing to it).
type HealthHandler struct {
	db      Pinger
	timeout time.Duration
	log     *slog.Logger
}

// NewHealthHandler creates a HealthHandler.
func NewHealthHandler(db Pinger, timeout time.Duration, log *slog.Logger) *HealthHandler {
	return &HealthHandler{db: db, timeout: timeout, log: log}
}

// Register mounts /healthz on r.
func (h *HealthHandler) Register(r fiber.Router) {
	r.Get("/healthz", h.health)
}

func (h *HealthHandler) health(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	ctx, cancel := context.WithTimeout(c.UserContext(), h.timeout)
	defer cancel()
	if err := h.db.PingContext(ctx); err != nil {
		h.log.WarnContext(ctx, "health check failed", "err", err)
		return writeProblem(c, http.StatusServiceUnavailable, "database unavailable", nil)
	}
	return c.JSON(fiber.Map{"status": "ok", "database": "ok"})
}
