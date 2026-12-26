package server

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
)

func TestServerRecoversFromPanics(t *testing.T) {
	app := New()
	app.Get("/boom", func(c fiber.Ctx) error { panic("boom") })

	resp, err := app.Test(httptest.NewRequest("GET", "/boom", nil), fiber.TestConfig{Timeout: 30 * time.Second, FailOnTimeout: true})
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
		resp, err := app.Test(req, fiber.TestConfig{Timeout: 30 * time.Second, FailOnTimeout: true})
		if err != nil {
			t.Fatal(err)
		}
		last = resp.StatusCode
	}
	if last != 429 {
		t.Fatalf("request %d to /api/auth/login: got %d, want 429", authRateLimit+1, last)
	}
}

// statusAfter sends n identical requests and returns the last status code.
func statusAfter(t *testing.T, app *fiber.App, n int, method, path string) int {
	t.Helper()
	last := 0
	for i := 0; i < n; i++ {
		resp, err := app.Test(httptest.NewRequest(method, path, nil), fiber.TestConfig{Timeout: 30 * time.Second, FailOnTimeout: true})
		if err != nil {
			t.Fatal(err)
		}
		last = resp.StatusCode
	}
	return last
}

// Account deletion re-checks the password, so it must not be a faster way to guess it than login.
func TestDeleteAccountIsRateLimitedPerIP(t *testing.T) {
	if got := statusAfter(t, New(), authRateLimit+1, "DELETE", "/api/user/me"); got != 429 {
		t.Fatalf("request %d to DELETE /api/user/me: got %d, want 429", authRateLimit+1, got)
	}
}

func TestReadingProfileIsNotAuthRateLimited(t *testing.T) {
	if got := statusAfter(t, New(), authRateLimit+1, "GET", "/api/user/me"); got == 429 {
		t.Fatalf("GET /api/user/me was throttled by the auth limiter")
	}
}
