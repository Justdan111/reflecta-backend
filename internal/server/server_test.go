package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestServerRecoversFromPanics(t *testing.T) {
	app := New()
	app.Get("/boom", func(c *fiber.Ctx) error { panic("boom") })

	resp, err := app.Test(httptest.NewRequest("GET", "/boom", nil))
	if err != nil {
		t.Fatalf("panic took the request down: %v", err)
	}
	if resp.StatusCode != 500 {
		t.Fatalf("got %d, want 500", resp.StatusCode)
	}
}

func TestLoginIsRateLimitedPerIP(t *testing.T) {
	app := New()
	last := 0
	for i := 0; i < authRateLimit+1; i++ {
		// Malformed JSON is rejected before the database is touched
		req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader("{"))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		last = resp.StatusCode
	}
	if last != 429 {
		t.Fatalf("request %d to /api/auth/login: got %d, want 429", authRateLimit+1, last)
	}
}
