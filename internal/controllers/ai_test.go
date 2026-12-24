package controllers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"reflecta/internal/ai"
	"reflecta/internal/database"
	"reflecta/internal/models"
)

// fakeSummarizer records what it was sent instead of calling Claude.
type fakeSummarizer struct {
	mu    sync.Mutex
	calls int
	got   []ai.Entry
	err   error
}

func (f *fakeSummarizer) WeeklyReflection(_ context.Context, entries []ai.Entry, _ *time.Location) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.got = entries
	if f.err != nil {
		return "", f.err
	}
	return fmt.Sprintf("reflection #%d on %d entries", f.calls, len(entries)), nil
}

func newAIApp(t *testing.T, uid primitive.ObjectID, s ai.Summarizer) *fiber.App {
	t.Helper()
	previous := weeklyAI
	SetSummarizer(s)
	t.Cleanup(func() { SetSummarizer(previous) })

	app := fiber.New()
	app.Use(asUser(uid))
	app.Get("/user/me/ai", GetAISettings)
	app.Put("/user/me/ai", UpdateAISettings)
	app.Get("/reflections/weekly/reflection", WeeklyReflection)
	app.Put("/reflections/:id", UpdateReflection)
	app.Delete("/reflections", DeleteAllReflections)
	app.Delete("/user/me", DeleteAccount)
	return app
}

// insertThisWeek adds entries inside the current week (UTC), which is what the endpoint reads.
func insertThisWeek(t *testing.T, uid primitive.ObjectID, notes ...string) []primitive.ObjectID {
	t.Helper()
	start := weekStart(time.Now(), time.UTC)
	ids := make([]primitive.ObjectID, len(notes))
	for i, note := range notes {
		at := start.Add(time.Duration(i+1) * time.Hour)
		r := models.Reflection{ID: primitive.NewObjectID(), UserID: uid, Mood: 3, Note: note, Date: at, CreatedAt: at}
		if _, err := database.DB.Collection("reflections").InsertOne(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		ids[i] = r.ID
	}
	return ids
}

func countSummaries(t *testing.T, uid primitive.ObjectID) int64 {
	t.Helper()
	n, err := database.DB.Collection("ai_summaries").CountDocuments(context.Background(), bson.M{"user_id": uid})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func optIn(t *testing.T, app *fiber.App) {
	t.Helper()
	if code, body, _ := send(t, app, "PUT", "/user/me/ai", `{"enabled":true}`); code != 200 {
		t.Fatalf("opt in: %d %v", code, body)
	}
}

func TestAIIsOffUntilTheUserOptsIn(t *testing.T) {
	setupTestDB(t)
	uid := insertUser(t, "Ada", "ada@example.com", "password123")
	insertThisWeek(t, uid, "a private note")
	fake := &fakeSummarizer{}
	app := newAIApp(t, uid, fake)

	_, settings, _ := send(t, app, "GET", "/user/me/ai", "")
	if settings["enabled"] != false || settings["available"] != true {
		t.Errorf("settings = %v, want enabled=false available=true", settings)
	}
	if code, _, _ := send(t, app, "GET", "/reflections/weekly/reflection", ""); code != http.StatusForbidden {
		t.Errorf("status = %d, want 403 before opting in", code)
	}
	if fake.calls != 0 {
		t.Error("notes were sent to the AI without consent")
	}
}

func TestOptedInUserGetsAReflectionOnOnlyTheirOwnEntries(t *testing.T) {
	setupTestDB(t)
	uid := insertUser(t, "Ada", "ada@example.com", "password123")
	other := insertUser(t, "Bo", "bo@example.com", "password123")
	insertThisWeek(t, uid, "walked by the lagoon", "called my sister")
	insertThisWeek(t, other, "someone else's secret")
	// Last week's entry is not part of this week's reflection
	old := models.Reflection{ID: primitive.NewObjectID(), UserID: uid, Mood: 1, Note: "last week", CreatedAt: weekStart(time.Now(), time.UTC).Add(-time.Hour)}
	_, _ = database.DB.Collection("reflections").InsertOne(context.Background(), old)

	fake := &fakeSummarizer{}
	app := newAIApp(t, uid, fake)
	optIn(t, app)

	code, body, _ := send(t, app, "GET", "/reflections/weekly/reflection", "")
	if code != 200 || body["summary"] != "reflection #1 on 2 entries" {
		t.Fatalf("got %d %v", code, body)
	}
	if len(fake.got) != 2 || fake.got[0].Note != "walked by the lagoon" || fake.got[1].Note != "called my sister" {
		t.Errorf("sent %+v, want only this user's two entries from this week, oldest first", fake.got)
	}
}

func TestReflectionIsReusedUntilTheEntriesChange(t *testing.T) {
	setupTestDB(t)
	uid := insertUser(t, "Ada", "ada@example.com", "password123")
	ids := insertThisWeek(t, uid, "first", "second")
	fake := &fakeSummarizer{}
	app := newAIApp(t, uid, fake)
	optIn(t, app)

	send(t, app, "GET", "/reflections/weekly/reflection", "")
	_, again, _ := send(t, app, "GET", "/reflections/weekly/reflection", "")
	if fake.calls != 1 || again["summary"] != "reflection #1 on 2 entries" {
		t.Errorf("calls = %d, body = %v: an unchanged week should reuse the saved reflection", fake.calls, again)
	}

	send(t, app, "PUT", "/reflections/"+ids[0].Hex(), `{"mood":5,"note":"first, edited"}`)
	_, fresh, _ := send(t, app, "GET", "/reflections/weekly/reflection", "")
	if fake.calls != 2 || fresh["summary"] != "reflection #2 on 2 entries" {
		t.Errorf("calls = %d, body = %v: an edit should produce a new reflection", fake.calls, fresh)
	}
}

func TestEmptyWeekDoesNotCallTheAI(t *testing.T) {
	setupTestDB(t)
	uid := insertUser(t, "Ada", "ada@example.com", "password123")
	fake := &fakeSummarizer{}
	app := newAIApp(t, uid, fake)
	optIn(t, app)

	code, body, _ := send(t, app, "GET", "/reflections/weekly/reflection", "")
	if code != 200 || body["summary"] != nil || fake.calls != 0 {
		t.Errorf("got %d %v with %d calls, want a null summary and no call", code, body, fake.calls)
	}
}

func TestDailyLimitOnNewReflections(t *testing.T) {
	setupTestDB(t)
	uid := insertUser(t, "Ada", "ada@example.com", "password123")
	ids := insertThisWeek(t, uid, "note")
	fake := &fakeSummarizer{}
	app := newAIApp(t, uid, fake)
	optIn(t, app)

	for i := 0; i < aiDailyLimit; i++ {
		send(t, app, "PUT", "/reflections/"+ids[0].Hex(), fmt.Sprintf(`{"mood":3,"note":"edit %d"}`, i))
		if code, body, _ := send(t, app, "GET", "/reflections/weekly/reflection", ""); code != 200 {
			t.Fatalf("reflection %d: %d %v", i+1, code, body)
		}
	}
	send(t, app, "PUT", "/reflections/"+ids[0].Hex(), `{"mood":3,"note":"one more edit"}`)
	if code, _, _ := send(t, app, "GET", "/reflections/weekly/reflection", ""); code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429 after %d new reflections in a day", code, aiDailyLimit)
	}
	if fake.calls != aiDailyLimit {
		t.Errorf("calls = %d, want %d", fake.calls, aiDailyLimit)
	}
}

func TestFailedReflectionIsNotSaved(t *testing.T) {
	setupTestDB(t)
	uid := insertUser(t, "Ada", "ada@example.com", "password123")
	insertThisWeek(t, uid, "note")
	fake := &fakeSummarizer{err: errors.New("network down")}
	app := newAIApp(t, uid, fake)
	optIn(t, app)

	if code, _, _ := send(t, app, "GET", "/reflections/weekly/reflection", ""); code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", code)
	}
	if n := countSummaries(t, uid); n != 0 {
		t.Errorf("%d summaries saved after a failure", n)
	}

	fake.err = ai.ErrDeclined
	if code, body, _ := send(t, app, "GET", "/reflections/weekly/reflection", ""); code != http.StatusUnprocessableEntity {
		t.Errorf("declined: %d %v, want 422", code, body)
	}
}

func TestOptingOutDeletesSavedReflections(t *testing.T) {
	setupTestDB(t)
	uid := insertUser(t, "Ada", "ada@example.com", "password123")
	insertThisWeek(t, uid, "note")
	app := newAIApp(t, uid, &fakeSummarizer{})
	optIn(t, app)
	send(t, app, "GET", "/reflections/weekly/reflection", "")

	send(t, app, "PUT", "/user/me/ai", `{"enabled":false}`)
	if n := countSummaries(t, uid); n != 0 {
		t.Errorf("%d summaries kept after opting out", n)
	}
	if code, _, _ := send(t, app, "GET", "/reflections/weekly/reflection", ""); code != http.StatusForbidden {
		t.Errorf("status = %d, want 403 after opting out", code)
	}
}

func TestClearingAndDeletingAlsoRemoveReflections(t *testing.T) {
	setupTestDB(t)
	uid := insertUser(t, "Ada", "ada@example.com", "password123")
	insertThisWeek(t, uid, "note")
	app := newAIApp(t, uid, &fakeSummarizer{})
	optIn(t, app)
	send(t, app, "GET", "/reflections/weekly/reflection", "")

	send(t, app, "DELETE", "/reflections", "")
	if n := countSummaries(t, uid); n != 0 {
		t.Errorf("%d summaries kept after Clear All", n)
	}

	insertThisWeek(t, uid, "note")
	send(t, app, "GET", "/reflections/weekly/reflection", "")
	send(t, app, "DELETE", "/user/me", `{"password":"password123"}`)
	if n := countSummaries(t, uid); n != 0 {
		t.Errorf("%d summaries kept after deleting the account", n)
	}
}

func TestWithoutAnAPIKeyAIIsUnavailable(t *testing.T) {
	setupTestDB(t)
	uid := insertUser(t, "Ada", "ada@example.com", "password123")
	app := newAIApp(t, uid, nil)

	_, settings, _ := send(t, app, "GET", "/user/me/ai", "")
	if settings["available"] != false {
		t.Errorf("settings = %v, want available=false", settings)
	}
	if code, _, _ := send(t, app, "PUT", "/user/me/ai", `{"enabled":true}`); code != http.StatusServiceUnavailable {
		t.Errorf("opt in status = %d, want 503", code)
	}
}
