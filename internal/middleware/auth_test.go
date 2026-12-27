package middleware

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "test-secret-test-secret-test-secret"

func statusFor(t *testing.T, token string) int {
	t.Helper()
	t.Setenv("JWT_SECRET", testSecret)
	app := fiber.New()
	app.Get("/", AuthMiddleware, func(c fiber.Ctx) error { return c.SendString("ok") })
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 30 * time.Second, FailOnTimeout: true})
	if err != nil {
		t.Fatalf("request failed (handler crashed?): %v", err)
	}
	return resp.StatusCode
}

func sign(t *testing.T, method jwt.SigningMethod, claims jwt.MapClaims, key any) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return s
}

func TestAuthRejectsTokenWithoutUserID(t *testing.T) {
	tok := sign(t, jwt.SigningMethodHS256, jwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix()}, []byte(testSecret))
	if got := statusFor(t, tok); got != 401 {
		t.Fatalf("token without user_id: got %d, want 401", got)
	}
}

func TestAuthRejectsUnexpectedSigningMethod(t *testing.T) {
	tok := sign(t, jwt.SigningMethodHS512, jwt.MapClaims{"user_id": "abc", "exp": time.Now().Add(time.Hour).Unix()}, []byte(testSecret))
	if got := statusFor(t, tok); got != 401 {
		t.Fatalf("HS512 token: got %d, want 401", got)
	}
}

func TestAuthRejectsTokenWithoutExpiry(t *testing.T) {
	tok := sign(t, jwt.SigningMethodHS256, jwt.MapClaims{"user_id": "abc"}, []byte(testSecret))
	if got := statusFor(t, tok); got != 401 {
		t.Fatalf("token without exp: got %d, want 401", got)
	}
}
