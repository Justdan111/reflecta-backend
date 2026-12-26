package controllers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"reflecta/internal/database"
)

// setupTestDB points the controllers at a throwaway database and drops it afterwards.
// Set TEST_MONGO_URI to use a different server; the test is skipped if none is reachable.
func setupTestDB(t *testing.T) {
	t.Helper()
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err == nil {
		err = client.Ping(ctx, nil)
	}
	if err != nil {
		// CI sets REQUIRE_MONGO so a missing database fails the run instead of skipping it.
		if os.Getenv("REQUIRE_MONGO") != "" {
			t.Fatalf("MongoDB not reachable at %s: %v", uri, err)
		}
		t.Skipf("MongoDB not reachable at %s: %v", uri, err)
	}

	db := client.Database(fmt.Sprintf("reflecta_test_%d", time.Now().UnixNano()))
	database.DB = db
	t.Setenv("JWT_SECRET", "test-secret-test-secret-test-secret")

	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
}

func newAuthApp() *fiber.App {
	app := fiber.New()
	app.Post("/register", Register)
	app.Post("/login", Login)
	return app
}

func postJSON(t *testing.T, app *fiber.App, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 30 * time.Second, FailOnTimeout: true})
	if err != nil {
		t.Fatalf("request to %s failed: %v", path, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	setupTestDB(t)
	app := newAuthApp()

	status, _ := postJSON(t, app, "/register", `{"name":"Ada","email":"ada@example.com","password":"correct-horse-1"}`)
	if status != 200 {
		t.Fatalf("register: got status %d, want 200", status)
	}

	status, body := postJSON(t, app, "/login", `{"email":"ada@example.com","password":"totally-wrong"}`)
	if status == 200 {
		t.Fatalf("login with wrong password succeeded (token=%v)", body["token"])
	}
}

func TestLoginAcceptsCorrectPassword(t *testing.T) {
	setupTestDB(t)
	app := newAuthApp()

	postJSON(t, app, "/register", `{"name":"Ada","email":"ada@example.com","password":"correct-horse-1"}`)

	status, body := postJSON(t, app, "/login", `{"email":"ada@example.com","password":"correct-horse-1"}`)
	if status != 200 {
		t.Fatalf("login with correct password: got status %d (%v), want 200", status, body["message"])
	}
	if tok, _ := body["token"].(string); tok == "" {
		t.Fatal("login response has no token")
	}
}

func TestLoginEmailIsCaseInsensitive(t *testing.T) {
	setupTestDB(t)
	app := newAuthApp()

	postJSON(t, app, "/register", `{"name":"Ada","email":"Ada@Example.com","password":"correct-horse-1"}`)

	status, _ := postJSON(t, app, "/login", `{"email":"  ada@example.COM ","password":"correct-horse-1"}`)
	if status != 200 {
		t.Fatalf("login with differently-cased email: got status %d, want 200", status)
	}
}

func TestRegisterRejectsInvalidInput(t *testing.T) {
	setupTestDB(t)
	app := newAuthApp()

	cases := map[string]string{
		"missing password": `{"name":"Ada","email":"a1@example.com"}`,
		"short password":   `{"name":"Ada","email":"a2@example.com","password":"short"}`,
		"invalid email":    `{"name":"Ada","email":"not-an-email","password":"correct-horse-1"}`,
		"missing name":     `{"email":"a3@example.com","password":"correct-horse-1"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			status, _ := postJSON(t, app, "/register", body)
			if status != 400 {
				t.Fatalf("got status %d, want 400", status)
			}
		})
	}
}

func TestRegisterRejectsDuplicateEmail(t *testing.T) {
	setupTestDB(t)
	app := newAuthApp()

	postJSON(t, app, "/register", `{"name":"Ada","email":"ada@example.com","password":"correct-horse-1"}`)
	status, _ := postJSON(t, app, "/register", `{"name":"Eve","email":"ADA@example.com","password":"another-pass-2"}`)
	if status != 400 && status != 409 {
		t.Fatalf("duplicate email (different case): got status %d, want 400 or 409", status)
	}
}
