package web_test

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"roombooking/internal/adapter/web"
)

func newApp(t *testing.T) *fiber.App {
	t.Helper()
	app := fiber.New()
	if err := web.NewHandler().Register(app); err != nil {
		t.Fatal(err)
	}
	return app
}

func get(t *testing.T, app *fiber.App, path string) (int, map[string]string, string) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequestWithContext(t.Context(), "GET", path, nil), -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	h := map[string]string{}
	for _, k := range []string{"Content-Type", "Cache-Control", "Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy", "X-Frame-Options"} {
		h[k] = resp.Header.Get(k)
	}
	return resp.StatusCode, h, string(b)
}

func TestWeb(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		status      int
		contentType string
		bodyHas     string
	}{
		{"index", "/", 200, "text/html; charset=utf-8", "ระบบจองห้องประชุม"},
		{"script", "/static/app.js", 200, "text/javascript; charset=utf-8", `const API = "/api/v1"`},
		{"stylesheet", "/static/app.css", 200, "text/css; charset=utf-8", "body"},
		{"missing asset", "/static/nope.js", 404, "", ""},
		{"no directory listing", "/static/", 404, "", ""},
		{"no path traversal", "/static/..%2fhandler.go", 404, "", ""},
	}
	app := newApp(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, h, body := get(t, app, tt.path)
			if status != tt.status {
				t.Fatalf("status = %d, want %d", status, tt.status)
			}
			if tt.status != 200 {
				return
			}
			if h["Content-Type"] != tt.contentType {
				t.Fatalf("Content-Type = %q, want %q", h["Content-Type"], tt.contentType)
			}
			if !strings.Contains(body, tt.bodyHas) {
				t.Fatalf("body does not contain %q", tt.bodyHas)
			}
			if h["X-Content-Type-Options"] != "nosniff" || h["Referrer-Policy"] != "no-referrer" || h["X-Frame-Options"] != "DENY" {
				t.Fatalf("security headers missing: %v", h)
			}
			if h["Cache-Control"] == "" {
				t.Fatal("Cache-Control missing")
			}
		})
	}
}

func TestIndexContentSecurityPolicy(t *testing.T) {
	_, h, body := get(t, newApp(t), "/")
	csp := h["Content-Security-Policy"]
	for _, want := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "object-src 'none'"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP %q missing %q", csp, want)
		}
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
		t.Fatalf("CSP must not allow inline/eval: %q", csp)
	}
	// The CSP forbids inline code, so the page must not rely on it.
	if strings.Contains(body, "<script>") || strings.Contains(body, " onclick=") || strings.Contains(body, "<style>") {
		t.Fatal("index.html must not contain inline scripts, handlers or styles")
	}
}

// User data (room names, booker names, titles) is rendered by app.js. Using
// textContent only keeps it from being interpreted as HTML (stored XSS).
func TestScriptAvoidsHTMLInjectionSinks(t *testing.T) {
	_, _, js := get(t, newApp(t), "/static/app.js")
	for _, sink := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval("} {
		if strings.Contains(js, sink) {
			t.Fatalf("app.js must not use %s", sink)
		}
	}
}
