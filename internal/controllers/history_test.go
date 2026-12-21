package controllers

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"golang.org/x/crypto/bcrypt"

	"reflecta/internal/database"
	"reflecta/internal/models"
	"reflecta/internal/utils"
)

const testToken = "test-session-token"

// asUser stands in for the auth middleware: it signs every request in as uid.
func asUser(uid primitive.ObjectID) fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Locals("user_id", uid.Hex())
		c.Locals("token", testToken)
		return c.Next()
	}
}

func newHistoryApp(uid primitive.ObjectID) *fiber.App {
	app := fiber.New()
	app.Use(asUser(uid))
	app.Get("/reflections", ListReflections)
	app.Delete("/reflections", DeleteAllReflections)
	app.Get("/reflections/export", ExportReflections)
	app.Put("/reflections/:id", UpdateReflection)
	app.Delete("/reflections/:id", DeleteReflection)
	app.Delete("/user/me", DeleteAccount)
	return app
}

func insertUser(t *testing.T, name, email, password string) primitive.ObjectID {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	user := models.User{ID: primitive.NewObjectID(), Name: name, Email: email, Password: string(hash), CreatedAt: time.Now().Unix()}
	if _, err := database.DB.Collection("users").InsertOne(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	return user.ID
}

// insertReflections adds n reflections for uid, one per hour going back from base,
// and returns their IDs newest first.
func insertReflections(t *testing.T, uid primitive.ObjectID, n int, base time.Time) []primitive.ObjectID {
	t.Helper()
	ids := make([]primitive.ObjectID, n)
	for i := 0; i < n; i++ {
		at := base.Add(-time.Duration(i) * time.Hour)
		r := models.Reflection{ID: primitive.NewObjectID(), UserID: uid, Mood: 1 + i%5, Note: "note", Date: at, CreatedAt: at}
		if _, err := database.DB.Collection("reflections").InsertOne(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		ids[i] = r.ID
	}
	return ids
}

func send(t *testing.T, app *fiber.App, method, path, body string) (int, map[string]any, *httptestResponse) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, path, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, &httptestResponse{header: resp.Header.Get("Content-Disposition")}
}

type httptestResponse struct{ header string }

func countReflections(t *testing.T, uid primitive.ObjectID) int64 {
	t.Helper()
	n, err := database.DB.Collection("reflections").CountDocuments(context.Background(), bson.M{"user_id": uid})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func itemIDs(body map[string]any) []string {
	items, _ := body["items"].([]any)
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.(map[string]any)["id"].(string))
	}
	return ids
}

func TestListReflectionsPagesNewestFirstAndOnlyOwn(t *testing.T) {
	setupTestDB(t)
	me := insertUser(t, "Ada", "ada@example.com", "password-123")
	other := insertUser(t, "Bob", "bob@example.com", "password-123")
	now := time.Now().UTC().Truncate(time.Second)
	mine := insertReflections(t, me, 5, now)
	insertReflections(t, other, 3, now.Add(30*time.Minute))
	app := newHistoryApp(me)

	var got []string
	cursor := ""
	for page := 0; page < 5; page++ {
		path := "/reflections?limit=2"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		status, body, _ := send(t, app, "GET", path, "")
		if status != 200 {
			t.Fatalf("page %d: status %d, body %v", page, status, body)
		}
		ids := itemIDs(body)
		if len(ids) > 2 {
			t.Fatalf("page %d: got %d items, limit was 2", page, len(ids))
		}
		got = append(got, ids...)
		next, _ := body["nextCursor"].(string)
		if next == "" {
			break
		}
		cursor = next
	}

	if len(got) != len(mine) {
		t.Fatalf("got %d reflections across pages, want %d (%v)", len(got), len(mine), got)
	}
	for i, id := range mine {
		if got[i] != id.Hex() {
			t.Fatalf("item %d: got %s, want %s (newest first)", i, got[i], id.Hex())
		}
	}
}

func TestListReflectionsReturnsFields(t *testing.T) {
	setupTestDB(t)
	me := insertUser(t, "Ada", "ada@example.com", "password-123")
	insertReflections(t, me, 1, time.Now())
	app := newHistoryApp(me)

	_, body, _ := send(t, app, "GET", "/reflections", "")
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	item := items[0].(map[string]any)
	for _, key := range []string{"id", "mood", "note", "createdAt"} {
		if _, ok := item[key]; !ok {
			t.Errorf("item is missing %q: %v", key, item)
		}
	}
	if _, ok := item["user_id"]; ok {
		t.Errorf("item should not expose user_id: %v", item)
	}
}

func TestListReflectionsRejectsCursorFromAnotherUser(t *testing.T) {
	setupTestDB(t)
	me := insertUser(t, "Ada", "ada@example.com", "password-123")
	other := insertUser(t, "Bob", "bob@example.com", "password-123")
	theirs := insertReflections(t, other, 1, time.Now())
	app := newHistoryApp(me)

	status, _, _ := send(t, app, "GET", "/reflections?cursor="+theirs[0].Hex(), "")
	if status != 400 {
		t.Fatalf("status %d, want 400 for a cursor that is not one of my reflections", status)
	}
}

func TestParseLimit(t *testing.T) {
	cases := map[string]int{"": 20, "abc": 20, "0": 20, "-5": 20, "7": 7, "100": 100, "1000": 100}
	for in, want := range cases {
		if got := parseLimit(in); got != want {
			t.Errorf("parseLimit(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestUpdateReflection(t *testing.T) {
	setupTestDB(t)
	me := insertUser(t, "Ada", "ada@example.com", "password-123")
	other := insertUser(t, "Bob", "bob@example.com", "password-123")
	mine := insertReflections(t, me, 1, time.Now())[0]
	theirs := insertReflections(t, other, 1, time.Now())[0]
	app := newHistoryApp(me)

	status, body, _ := send(t, app, "PUT", "/reflections/"+mine.Hex(), `{"mood":4,"note":"Edited"}`)
	if status != 200 || body["note"] != "Edited" || body["mood"] != float64(4) {
		t.Fatalf("edit own: status %d, body %v", status, body)
	}
	var stored models.Reflection
	_ = database.DB.Collection("reflections").FindOne(context.Background(), bson.M{"_id": mine}).Decode(&stored)
	if stored.Note != "Edited" || stored.Mood != 4 {
		t.Fatalf("stored reflection not updated: %+v", stored)
	}

	if status, _, _ := send(t, app, "PUT", "/reflections/"+theirs.Hex(), `{"mood":4,"note":"Hijack"}`); status != 404 {
		t.Errorf("edit another user's reflection: status %d, want 404", status)
	}
	_ = database.DB.Collection("reflections").FindOne(context.Background(), bson.M{"_id": theirs}).Decode(&stored)
	if stored.Note == "Hijack" {
		t.Errorf("another user's reflection was changed")
	}

	if status, _, _ := send(t, app, "PUT", "/reflections/"+mine.Hex(), `{"mood":9,"note":"x"}`); status != 400 {
		t.Errorf("invalid mood: status %d, want 400", status)
	}
	if status, _, _ := send(t, app, "PUT", "/reflections/not-an-id", `{"mood":3,"note":"x"}`); status != 404 {
		t.Errorf("malformed id: status %d, want 404", status)
	}
}

func TestDeleteReflection(t *testing.T) {
	setupTestDB(t)
	me := insertUser(t, "Ada", "ada@example.com", "password-123")
	other := insertUser(t, "Bob", "bob@example.com", "password-123")
	mine := insertReflections(t, me, 2, time.Now())
	theirs := insertReflections(t, other, 1, time.Now())[0]
	app := newHistoryApp(me)

	if status, _, _ := send(t, app, "DELETE", "/reflections/"+mine[0].Hex(), ""); status != 200 {
		t.Fatalf("delete own: status %d, want 200", status)
	}
	if n := countReflections(t, me); n != 1 {
		t.Fatalf("after delete I have %d reflections, want 1", n)
	}
	if status, _, _ := send(t, app, "DELETE", "/reflections/"+theirs.Hex(), ""); status != 404 {
		t.Errorf("delete another user's reflection: status %d, want 404", status)
	}
	if n := countReflections(t, other); n != 1 {
		t.Errorf("another user's reflection was deleted")
	}
}

func TestDeleteAllReflectionsOnlyTouchesMine(t *testing.T) {
	setupTestDB(t)
	me := insertUser(t, "Ada", "ada@example.com", "password-123")
	other := insertUser(t, "Bob", "bob@example.com", "password-123")
	insertReflections(t, me, 3, time.Now())
	insertReflections(t, other, 2, time.Now())
	app := newHistoryApp(me)

	status, body, _ := send(t, app, "DELETE", "/reflections", "")
	if status != 200 || body["deleted"] != float64(3) {
		t.Fatalf("delete all: status %d, body %v", status, body)
	}
	if n := countReflections(t, me); n != 0 {
		t.Errorf("I still have %d reflections", n)
	}
	if n := countReflections(t, other); n != 2 {
		t.Errorf("another user now has %d reflections, want 2", n)
	}
}

func TestExportReflections(t *testing.T) {
	setupTestDB(t)
	me := insertUser(t, "Ada", "ada@example.com", "password-123")
	other := insertUser(t, "Bob", "bob@example.com", "password-123")
	insertReflections(t, me, 3, time.Now())
	insertReflections(t, other, 2, time.Now())
	app := newHistoryApp(me)

	status, body, resp := send(t, app, "GET", "/reflections/export", "")
	if status != 200 {
		t.Fatalf("export: status %d", status)
	}
	if !strings.Contains(resp.header, "attachment") {
		t.Errorf("Content-Disposition = %q, want an attachment", resp.header)
	}
	user, _ := body["user"].(map[string]any)
	if user["email"] != "ada@example.com" {
		t.Errorf("export user = %v", user)
	}
	if _, ok := user["password"]; ok {
		t.Errorf("export must not include the password hash")
	}
	if items, _ := body["reflections"].([]any); len(items) != 3 {
		t.Errorf("export has %d reflections, want 3", len(items))
	}
	if _, ok := body["exportedAt"]; !ok {
		t.Errorf("export is missing exportedAt")
	}
}

func TestDeleteAccountNeedsPassword(t *testing.T) {
	setupTestDB(t)
	me := insertUser(t, "Ada", "ada@example.com", "password-123")
	insertReflections(t, me, 2, time.Now())
	app := newHistoryApp(me)

	if status, _, _ := send(t, app, "DELETE", "/user/me", `{"password":"wrong-password"}`); status != 403 {
		t.Fatalf("wrong password: status %d, want 403", status)
	}
	if status, _, _ := send(t, app, "DELETE", "/user/me", `{}`); status != 403 {
		t.Fatalf("no password: status %d, want 403", status)
	}
	if n := countReflections(t, me); n != 2 {
		t.Fatalf("reflections were deleted without the right password")
	}
	if n, _ := database.DB.Collection("users").CountDocuments(context.Background(), bson.M{"_id": me}); n != 1 {
		t.Fatalf("account was deleted without the right password")
	}
}

func TestDeleteAccountRemovesEverythingAndRevokesToken(t *testing.T) {
	setupTestDB(t)
	me := insertUser(t, "Ada", "ada@example.com", "password-123")
	other := insertUser(t, "Bob", "bob@example.com", "password-123")
	insertReflections(t, me, 3, time.Now())
	insertReflections(t, other, 2, time.Now())
	app := newHistoryApp(me)

	if status, body, _ := send(t, app, "DELETE", "/user/me", `{"password":"password-123"}`); status != 200 {
		t.Fatalf("delete account: status %d, body %v", status, body)
	}
	users := database.DB.Collection("users")
	if n, _ := users.CountDocuments(context.Background(), bson.M{"_id": me}); n != 0 {
		t.Errorf("my account still exists")
	}
	if n := countReflections(t, me); n != 0 {
		t.Errorf("I still have %d reflections", n)
	}
	if n, _ := users.CountDocuments(context.Background(), bson.M{"_id": other}); n != 1 {
		t.Errorf("another user's account was deleted")
	}
	if n := countReflections(t, other); n != 2 {
		t.Errorf("another user's reflections were deleted")
	}
	revoked, _ := database.DB.Collection("revoked_tokens").CountDocuments(context.Background(), bson.M{"token_hash": utils.HashToken(testToken)})
	if revoked != 1 {
		t.Errorf("the session token was not revoked")
	}
}
