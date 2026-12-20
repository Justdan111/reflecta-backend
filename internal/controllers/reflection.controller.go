package controllers

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/gofiber/fiber/v2"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/options"

	"reflecta/internal/database"
	"reflecta/internal/models"
	"reflecta/internal/utils"
)

func CreateReflection(c *fiber.Ctx) error {
	utils.ReflectionMutex.Lock()
	defer utils.ReflectionMutex.Unlock()

	userID := c.Locals("user_id").(string)

	var body struct {
		Mood int    `json:"mood"`
		Note string `json:"note"`
	}

	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Invalid input"})
	}

	// Validate mood (1-5)
	if err := utils.ValidateMood(body.Mood); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": err.Error()})
	}

	// Validate note length (max 500 chars)
	if len(body.Note) > 500 {
		return c.Status(400).JSON(fiber.Map{"message": "Note must be 500 characters or less"})
	}

	uid, _ := primitive.ObjectIDFromHex(userID)
	now := time.Now()

	collection := database.DB.Collection("reflections")

	reflection := models.Reflection{
		ID:        primitive.NewObjectID(),
		UserID:    uid,
		Mood:      body.Mood,
		Note:      body.Note,
		Date:      now,
		CreatedAt: now,
	}

	_, err := collection.InsertOne(context.Background(), reflection)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to save reflection"})
	}

	return c.JSON(fiber.Map{
		"id":        reflection.ID.Hex(),
		"mood":      reflection.Mood,
		"note":      reflection.Note,
		"createdAt": reflection.CreatedAt.Format(time.RFC3339),
		"userId":    userID,
	})
}

// weekStart returns Monday 00:00 of the week containing now.
func weekStart(now time.Time) time.Time {
	weekday := int(now.Weekday())
	if weekday == 0 {
		weekday = 7 // Sunday is 7
	}
	return now.AddDate(0, 0, -(weekday - 1)).Truncate(24 * time.Hour)
}

func WeeklySummary(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(string)
	uid, _ := primitive.ObjectIDFromHex(userID)

	startOfWeek := weekStart(time.Now())
	endOfWeek := startOfWeek.AddDate(0, 0, 7)

	collection := database.DB.Collection("reflections")

	cursor, err := collection.Find(context.Background(), bson.M{
		"user_id": uid,
		"created_at": bson.M{
			"$gte": startOfWeek,
			"$lt":  endOfWeek,
		},
	})
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load weekly summary"})
	}

	var reflections []models.Reflection
	if err := cursor.All(context.Background(), &reflections); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load weekly summary"})
	}

	return c.JSON(buildWeeklySummary(reflections, startOfWeek, calculateStreak(uid)))
}

var moodLabels = map[int]string{1: "Sad", 2: "Pensive", 3: "Neutral", 4: "Calm", 5: "Radiant"}

// dayIndex maps a time to 0 (Monday) … 6 (Sunday).
func dayIndex(t time.Time) int {
	i := int(t.Weekday()) - 1
	if i < 0 {
		i = 6
	}
	return i
}

func average(moods []int) float64 {
	sum := 0
	for _, m := range moods {
		sum += m
	}
	return float64(sum) / float64(len(moods))
}

func buildWeeklySummary(reflections []models.Reflection, startOfWeek time.Time, streak int) fiber.Map {
	days := []string{"MON", "TUE", "WED", "THU", "FRI", "SAT", "SUN"}
	var dayMoods [7][]int
	for _, r := range reflections {
		i := dayIndex(r.CreatedAt)
		dayMoods[i] = append(dayMoods[i], r.Mood)
	}

	weeklyData := make([]fiber.Map, 7)
	total, daysWithEntries := 0.0, 0
	for i := range days {
		// Days without entries are sent as null so the app can show a gap rather than a fake value
		var mood any
		if len(dayMoods[i]) > 0 {
			avg := math.Round(average(dayMoods[i])*10) / 10
			mood = avg
			total += avg
			daysWithEntries++
		}
		weeklyData[i] = fiber.Map{"day": days[i], "mood": mood}
	}

	avgMoodLabel := ""
	if daysWithEntries > 0 {
		avg := total / float64(daysWithEntries)
		switch {
		case avg >= 4:
			avgMoodLabel = "Positive"
		case avg >= 3:
			avgMoodLabel = "Neutral"
		default:
			avgMoodLabel = "Low"
		}
	}

	endDate := startOfWeek.AddDate(0, 0, 6)
	dateRange := fmt.Sprintf("%s — %s", startOfWeek.Format("Jan 2"), endDate.Format("Jan 2"))

	return fiber.Map{
		"weeklyData":  weeklyData,
		"dateRange":   dateRange,
		"avgMood":     avgMoodLabel,
		"topEmotion":  topEmotion(reflections),
		"reflections": fmt.Sprintf("%d Posts", len(reflections)),
		"streak":      fmt.Sprintf("%d Days", streak),
		"insight":     generateWeeklyInsight(reflections, avgMoodLabel),
	}
}

// topEmotion returns the label of the most frequent mood; ties go to the most recently logged one.
// It returns "" when there are no reflections.
func topEmotion(reflections []models.Reflection) string {
	freq := map[int]int{}
	last := map[int]time.Time{}
	for _, r := range reflections {
		freq[r.Mood]++
		if r.CreatedAt.After(last[r.Mood]) {
			last[r.Mood] = r.CreatedAt
		}
	}

	best := 0
	for mood := 1; mood <= 5; mood++ {
		if freq[mood] == 0 {
			continue
		}
		if best == 0 || freq[mood] > freq[best] || (freq[mood] == freq[best] && last[mood].After(last[best])) {
			best = mood
		}
	}
	return moodLabels[best]
}

func calculateStreak(userID primitive.ObjectID) int {
	collection := database.DB.Collection("reflections")

	// Get reflections sorted by date descending
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cursor, err := collection.Find(context.Background(), bson.M{"user_id": userID}, opts)
	if err != nil {
		return 0
	}

	var reflections []models.Reflection
	if err := cursor.All(context.Background(), &reflections); err != nil {
		return 0
	}

	if len(reflections) == 0 {
		return 0
	}

	streak := 0
	today := time.Now().Truncate(24 * time.Hour)
	expectedDate := today

	// Create a map of dates with reflections
	dateMap := make(map[string]bool)
	for _, r := range reflections {
		dateStr := r.CreatedAt.Truncate(24 * time.Hour).Format("2006-01-02")
		dateMap[dateStr] = true
	}

	// Count consecutive days backwards from today
	for i := 0; i < 365; i++ {
		checkDate := expectedDate.AddDate(0, 0, -i).Format("2006-01-02")
		if dateMap[checkDate] {
			streak++
		} else if i > 0 {
			break
		}
	}

	return streak
}

func generateWeeklyInsight(reflections []models.Reflection, avgMood string) string {
	if len(reflections) == 0 {
		return "Start journaling to unlock personalized insights about your emotional patterns."
	}

	switch avgMood {
	case "Positive":
		return "You had a great week! Your reflections show a positive emotional trend. Keep up the good habits that contribute to your wellbeing."
	case "Neutral":
		return "Your week was balanced. Notice what activities or thoughts bring you closer to feeling calm and content."
	}
	return "This week had its challenges. Remember that acknowledging difficult emotions is the first step to understanding them. Consider what small changes might support your wellbeing."
}

func PersonalInsights(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(string)
	uid, _ := primitive.ObjectIDFromHex(userID)

	collection := database.DB.Collection("reflections")

	cursor, err := collection.Find(context.Background(), bson.M{
		"user_id": uid,
		"created_at": bson.M{
			"$gte": weekStart(time.Now()).AddDate(0, 0, -7*(insightsWindowWeeks-1)),
		},
	})
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load insights"})
	}

	var reflections []models.Reflection
	if err := cursor.All(context.Background(), &reflections); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load insights"})
	}

	return c.JSON(buildInsights(reflections, time.Now()))
}

// insightsWindowWeeks is how far back the weekday pattern looks: this week plus the 7 before it.
const insightsWindowWeeks = 8

func buildInsights(reflections []models.Reflection, now time.Time) fiber.Map {
	thisWeek := weekStart(now)
	lastWeek := thisWeek.AddDate(0, 0, -7)

	var dayMoods [7][]int
	var thisWeekMoods, lastWeekMoods []int
	for _, r := range reflections {
		i := dayIndex(r.CreatedAt)
		dayMoods[i] = append(dayMoods[i], r.Mood)

		switch {
		case !r.CreatedAt.Before(thisWeek):
			thisWeekMoods = append(thisWeekMoods, r.Mood)
		case !r.CreatedAt.Before(lastWeek):
			lastWeekMoods = append(lastWeekMoods, r.Mood)
		}
	}

	// Average mood per weekday as a percentage (mood 5 = 100). Days without entries are null.
	days := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	moodDistribution := make([]fiber.Map, 7)
	for i := range days {
		var value any
		color := "#6D5D8B"
		if len(dayMoods[i]) > 0 {
			avg := average(dayMoods[i])
			value = int(math.Round(avg / 5 * 100))
			if avg <= 2.5 {
				color = "#C9A24D" // golden/amber for lower moods
			}
		}
		moodDistribution[i] = fiber.Map{"day": days[i], "value": value, "color": color}
	}

	return fiber.Map{
		"moodDistribution": moodDistribution,
		"moodChange":       buildMoodChange(thisWeekMoods, lastWeekMoods, len(reflections)),
		"prompt":           buildPrompt(thisWeekMoods, lastWeekMoods, len(reflections)),
	}
}

// weekChange returns the percentage change in average mood from last week to this week.
// ok is false when either week has no entries.
func weekChange(thisWeek, lastWeek []int) (pct int, ok bool) {
	if len(thisWeek) == 0 || len(lastWeek) == 0 {
		return 0, false
	}
	thisAvg, lastAvg := average(thisWeek), average(lastWeek)
	return int(math.Round((thisAvg - lastAvg) / lastAvg * 100)), true
}

func buildMoodChange(thisWeek, lastWeek []int, total int) fiber.Map {
	pct, ok := weekChange(thisWeek, lastWeek)
	if !ok {
		description := "Check in this week and last week to see how your average mood compares."
		if total == 0 {
			description = "Log a few reflections to see how your mood changes from week to week."
		}
		return fiber.Map{"value": "—", "title": "Not enough data yet", "description": description}
	}

	thisAvg, lastAvg := average(thisWeek), average(lastWeek)
	value := fmt.Sprintf("%+d%%", pct)
	switch {
	case pct >= 5:
		return fiber.Map{
			"value":       value,
			"title":       "Your mood is up on last week",
			"description": fmt.Sprintf("Your average mood this week is %.1f out of 5, up from %.1f last week.", thisAvg, lastAvg),
		}
	case pct <= -5:
		return fiber.Map{
			"value":       value,
			"title":       "Your mood is lower than last week",
			"description": fmt.Sprintf("Your average mood this week is %.1f out of 5, down from %.1f last week.", thisAvg, lastAvg),
		}
	default:
		return fiber.Map{
			"value":       value,
			"title":       "Your mood is steady",
			"description": fmt.Sprintf("Your average mood this week is %.1f out of 5, about the same as last week (%.1f).", thisAvg, lastAvg),
		}
	}
}

// buildPrompt picks a reflection question that fits the user's recent mood.
func buildPrompt(thisWeek, lastWeek []int, total int) string {
	if total == 0 {
		return "What would help you feel more balanced today?"
	}

	if pct, ok := weekChange(thisWeek, lastWeek); ok {
		switch {
		case pct >= 5:
			return "What helped you feel better this week?"
		case pct <= -5:
			return "What's been weighing on you this week, and what might help?"
		default:
			return "What's one thing that kept you steady this week?"
		}
	}

	if len(thisWeek) > 0 {
		switch avg := average(thisWeek); {
		case avg >= 4:
			return "What's been going well for you lately?"
		case avg <= 2.5:
			return "What's been hard lately, and what has helped, even a little?"
		}
	}
	return "What's one thing that shaped your mood today?"
}
