package controllers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/gofiber/fiber/v2"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"reflecta/internal/ai"
	"reflecta/internal/database"
	"reflecta/internal/models"
)

// aiDailyLimit caps how many new reflections one person can generate in 24 hours.
// A reflection is only regenerated when that week's entries change, so this is rarely reached.
const aiDailyLimit = 6

// weeklyAI writes reflections; nil when no ANTHROPIC_API_KEY is configured.
var weeklyAI ai.Summarizer

// SetSummarizer chooses what writes weekly reflections (nil turns the feature off).
func SetSummarizer(s ai.Summarizer) { weeklyAI = s }

var errAIUnavailable = fiber.Map{"message": "AI reflections aren't available right now."}

// GetAISettings reports whether the person has opted in, and whether the server offers AI at all.
func GetAISettings(c *fiber.Ctx) error {
	uid, ok := currentUserID(c)
	if !ok {
		return c.Status(401).JSON(errSessionExpired)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var user models.User
	if err := database.DB.Collection("users").FindOne(ctx, bson.M{"_id": uid}).Decode(&user); err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "User not found"})
	}
	return c.JSON(fiber.Map{"enabled": user.AIEnabled, "available": weeklyAI != nil})
}

// UpdateAISettings opts in or out. Opting out deletes every saved reflection.
func UpdateAISettings(c *fiber.Ctx) error {
	uid, ok := currentUserID(c)
	if !ok {
		return c.Status(401).JSON(errSessionExpired)
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.BodyParser(&body); err != nil || body.Enabled == nil {
		return c.Status(400).JSON(fiber.Map{"message": "enabled must be true or false"})
	}
	if *body.Enabled && weeklyAI == nil {
		return c.Status(503).JSON(errAIUnavailable)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	update := bson.M{"$set": bson.M{"ai_enabled": true, "ai_consented_at": time.Now()}}
	if !*body.Enabled {
		update = bson.M{"$set": bson.M{"ai_enabled": false}, "$unset": bson.M{"ai_consented_at": ""}}
	}
	res, err := database.DB.Collection("users").UpdateOne(ctx, bson.M{"_id": uid}, update)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to update AI settings"})
	}
	if res.MatchedCount == 0 {
		return c.Status(404).JSON(fiber.Map{"message": "User not found"})
	}
	if !*body.Enabled {
		if err := deleteAISummaries(ctx, uid); err != nil {
			return c.Status(500).JSON(fiber.Map{"message": "Failed to delete saved reflections"})
		}
	}
	return c.JSON(fiber.Map{"enabled": *body.Enabled})
}

// WeeklyReflection returns an AI-written reflection on this week's entries, for people who opted in.
// It is saved and reused until the week's entries change.
func WeeklyReflection(c *fiber.Ctx) error {
	uid, ok := currentUserID(c)
	if !ok {
		return c.Status(401).JSON(errSessionExpired)
	}
	if weeklyAI == nil {
		return c.Status(503).JSON(errAIUnavailable)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var user models.User
	if err := database.DB.Collection("users").FindOne(ctx, bson.M{"_id": uid}).Decode(&user); err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "User not found"})
	}
	if !user.AIEnabled {
		return c.Status(403).JSON(fiber.Map{"message": "Turn on AI reflections in Settings first."})
	}

	loc := requestLocation(c)
	start := weekStart(time.Now(), loc)
	cursor, err := database.DB.Collection("reflections").Find(ctx,
		bson.M{"user_id": uid, "created_at": bson.M{"$gte": start, "$lt": start.AddDate(0, 0, 7)}},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}),
	)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load this week's reflections"})
	}
	var week []models.Reflection
	if err := cursor.All(ctx, &week); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load this week's reflections"})
	}
	if len(week) == 0 {
		return c.JSON(fiber.Map{"summary": nil, "entryCount": 0})
	}

	key := weekKey(start, week)
	summaries := database.DB.Collection("ai_summaries")
	var saved struct {
		Summary   string    `bson:"summary"`
		CreatedAt time.Time `bson:"created_at"`
	}
	err = summaries.FindOne(ctx, bson.M{"user_id": uid, "key": key}).Decode(&saved)
	if err == nil {
		return c.JSON(fiber.Map{"summary": saved.Summary, "generatedAt": saved.CreatedAt, "entryCount": len(week)})
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load your reflection"})
	}

	// Count attempts, not saved summaries: opting out deletes those, and must not reset the limit
	usage := database.DB.Collection("ai_usage")
	used, err := usage.CountDocuments(ctx, bson.M{"user_id": uid, "at": bson.M{"$gte": time.Now().Add(-24 * time.Hour)}})
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load your reflection"})
	}
	if used >= aiDailyLimit {
		return c.Status(429).JSON(fiber.Map{"message": "You've made several reflections today. Try again tomorrow."})
	}
	if _, err := usage.InsertOne(ctx, bson.M{"user_id": uid, "at": time.Now()}); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load your reflection"})
	}

	entries := make([]ai.Entry, len(week))
	for i, r := range week {
		entries[i] = ai.Entry{When: r.CreatedAt, Mood: r.Mood, Note: r.Note}
	}
	aiCtx, aiCancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer aiCancel()
	text, err := weeklyAI.WeeklyReflection(aiCtx, entries, loc)
	if errors.Is(err, ai.ErrDeclined) {
		return c.Status(422).JSON(fiber.Map{"message": "We couldn't write a reflection for this week."})
	}
	if err != nil {
		// Log the error only: it never contains the person's notes
		log.Println("⚠️ weekly reflection:", err)
		return c.Status(502).JSON(fiber.Map{"message": "Couldn't write your reflection. Please try again later."})
	}

	now := time.Now()
	saveCtx, saveCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer saveCancel()
	// Keep only the newest reflection per person, so old summaries of edited entries don't linger
	if _, err := summaries.DeleteMany(saveCtx, bson.M{"user_id": uid}); err == nil {
		_, _ = summaries.InsertOne(saveCtx, bson.M{"user_id": uid, "key": key, "summary": text, "created_at": now})
	}
	return c.JSON(fiber.Map{"summary": text, "generatedAt": now, "entryCount": len(week)})
}

// weekKey changes whenever an entry this week is added, edited or removed.
func weekKey(start time.Time, week []models.Reflection) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d\n", start.Unix())
	for _, r := range week {
		fmt.Fprintf(h, "%s\x00%d\x00%s\x00", r.ID.Hex(), r.Mood, r.Note)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func deleteAISummaries(ctx context.Context, uid primitive.ObjectID) error {
	_, err := database.DB.Collection("ai_summaries").DeleteMany(ctx, bson.M{"user_id": uid})
	return err
}
