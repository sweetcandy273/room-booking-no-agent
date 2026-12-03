package http

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v2"
)

// RequestTimeout gives every request a context with deadline d. Fiber's
// default user context (context.Background) never expires, so without this a
// request waiting for a contended room lock would hold a DB connection
// indefinitely. Use cases and repositories pass this context to the database.
func RequestTimeout(d time.Duration) fiber.Handler {
	return func(c *fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.UserContext(), d)
		defer cancel()
		c.SetUserContext(ctx)
		return c.Next()
	}
}
