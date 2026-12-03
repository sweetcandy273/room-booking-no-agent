// Package web is the browser delivery adapter: a small Thai UI (HTML, CSS,
// vanilla JS) embedded in the binary and served from the same origin as the
// API, so it needs no CORS and no separate deployment.
package web

import (
	"embed"
	"fmt"
	"io/fs"
	"path"

	"github.com/gofiber/fiber/v2"
)

//go:embed static
var staticFS embed.FS

// The page loads only same-origin scripts, styles and API calls; inline code is
// not allowed, so injected markup cannot run.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
}

type asset struct {
	body        []byte
	contentType string
}

// Handler serves GET / and GET /static/{file}.
type Handler struct{}

// NewHandler creates a Handler.
func NewHandler() *Handler { return &Handler{} }

// Register loads the embedded files and mounts the routes. Only files known at
// start-up are served: unknown names (or "..") are a plain 404.
func (h *Handler) Register(r fiber.Router) error {
	assets := map[string]asset{}
	err := fs.WalkDir(staticFS, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ct, ok := contentTypes[path.Ext(p)]
		if !ok {
			return fmt.Errorf("web: no content type for %s", p)
		}
		b, err := staticFS.ReadFile(p)
		if err != nil {
			return err
		}
		assets[path.Base(p)] = asset{body: b, contentType: ct}
		return nil
	})
	if err != nil {
		return fmt.Errorf("load web assets: %w", err)
	}
	index, ok := assets["index.html"]
	if !ok {
		return fmt.Errorf("web: static/index.html missing")
	}

	r.Get("/", func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderContentSecurityPolicy, contentSecurityPolicy)
		return send(c, index, "no-cache")
	})
	r.Get("/static/:file", func(c *fiber.Ctx) error {
		a, ok := assets[c.Params("file")]
		if !ok || c.Params("file") == "index.html" {
			return fiber.ErrNotFound
		}
		return send(c, a, "public, max-age=300")
	})
	return nil
}

func send(c *fiber.Ctx, a asset, cacheControl string) error {
	c.Set(fiber.HeaderContentType, a.contentType)
	c.Set(fiber.HeaderCacheControl, cacheControl)
	c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
	c.Set(fiber.HeaderReferrerPolicy, "no-referrer")
	c.Set(fiber.HeaderXFrameOptions, "DENY")
	return c.Send(a.body)
}
