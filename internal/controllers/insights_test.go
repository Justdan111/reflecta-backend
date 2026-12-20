package controllers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"reflecta/internal/models"
)

// Wednesday 17 Dec 2025, 15:00 UTC. The week starts Monday 15 Dec.
var testNow = time.Date(2025, 12, 17, 15, 0, 0, 0, time.UTC)

func at(daysFromNow int, mood int) models.Reflection {
	ts := testNow.AddDate(0, 0, daysFromNow)
	return models.Reflection{Mood: mood, CreatedAt: ts, Date: ts}
}

// toJSON round-trips a response through JSON so tests see exactly what the app receives.
func toJSON[T any](t *testing.T, v any) T {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	return out
}

type weeklyJSON struct {
	WeeklyData []struct {
		Day  string   `json:"day"`
		Mood *float64 `json:"mood"`
	} `json:"weeklyData"`
	AvgMood    string `json:"avgMood"`
	TopEmotion string `json:"topEmotion"`
}

type insightsJSON struct {
	MoodDistribution []struct {
		Day   string `json:"day"`
		Value *int   `json:"value"`
	} `json:"moodDistribution"`
	MoodChange struct {
		Value       string `json:"value"`
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"moodChange"`
	Prompt string `json:"prompt"`
}

func TestWeekStartIsMonday(t *testing.T) {
	got := weekStart(testNow, time.UTC)
	want := time.Date(2025, 12, 15, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("weekStart = %v, want %v", got, want)
	}
}

func TestWeeklySummaryLeavesDaysWithoutEntriesEmpty(t *testing.T) {
	// Monday (-2) and Wednesday (0) only
	res := toJSON[weeklyJSON](t, buildWeeklySummary([]models.Reflection{at(-2, 4), at(0, 2)}, weekStart(testNow, time.UTC), 0, time.UTC))

	if len(res.WeeklyData) != 7 {
		t.Fatalf("got %d days, want 7", len(res.WeeklyData))
	}
	if m := res.WeeklyData[0].Mood; m == nil || *m != 4 {
		t.Errorf("Monday mood = %v, want 4", m)
	}
	if m := res.WeeklyData[1].Mood; m != nil {
		t.Errorf("Tuesday had no entries but mood = %v, want null", *m)
	}
	if m := res.WeeklyData[2].Mood; m == nil || *m != 2 {
		t.Errorf("Wednesday mood = %v, want 2", m)
	}
}

func TestWeeklySummaryWithoutEntriesHasNoMoodLabels(t *testing.T) {
	res := toJSON[weeklyJSON](t, buildWeeklySummary(nil, weekStart(testNow, time.UTC), 0, time.UTC))
	if res.AvgMood != "" || res.TopEmotion != "" {
		t.Fatalf("with no entries got avgMood=%q topEmotion=%q, want both empty", res.AvgMood, res.TopEmotion)
	}
}

func TestWeeklySummaryTopEmotionTieIsDeterministic(t *testing.T) {
	refs := []models.Reflection{at(-2, 1), at(-1, 5)}
	for i := 0; i < 20; i++ {
		res := toJSON[weeklyJSON](t, buildWeeklySummary(refs, weekStart(testNow, time.UTC), 0, time.UTC))
		if res.TopEmotion != "Radiant" {
			t.Fatalf("run %d: tie between Sad and Radiant gave %q, want the most recent (Radiant)", i, res.TopEmotion)
		}
	}
}

func TestInsightsDistributionAveragesEachWeekdayAndLeavesGapsEmpty(t *testing.T) {
	// Two Mondays (moods 2 and 4 → avg 3 → 60%) and one Friday (mood 5 → 100%)
	refs := []models.Reflection{at(-2, 2), at(-9, 4), at(-12, 5)}
	res := toJSON[insightsJSON](t, buildInsights(refs, testNow, time.UTC))

	if len(res.MoodDistribution) != 7 {
		t.Fatalf("got %d days, want 7", len(res.MoodDistribution))
	}
	if v := res.MoodDistribution[0].Value; v == nil || *v != 60 {
		t.Errorf("Monday value = %v, want 60", v)
	}
	if v := res.MoodDistribution[4].Value; v == nil || *v != 100 {
		t.Errorf("Friday value = %v, want 100", v)
	}
	if v := res.MoodDistribution[1].Value; v != nil {
		t.Errorf("Tuesday had no entries but value = %d, want null", *v)
	}
}

func TestInsightsMoodChangeComparesWithLastWeek(t *testing.T) {
	// Last week averaged 2, this week averages 3
	refs := []models.Reflection{at(-8, 2), at(-9, 2), at(-1, 3), at(0, 3)}
	res := toJSON[insightsJSON](t, buildInsights(refs, testNow, time.UTC))

	if res.MoodChange.Value != "+50%" {
		t.Errorf("value = %q, want +50%%", res.MoodChange.Value)
	}
	if !strings.Contains(strings.ToLower(res.MoodChange.Title), "up") {
		t.Errorf("title = %q, want it to say mood is up", res.MoodChange.Title)
	}
}

func TestInsightsMoodChangeNeedsBothWeeks(t *testing.T) {
	res := toJSON[insightsJSON](t, buildInsights([]models.Reflection{at(0, 4)}, testNow, time.UTC))
	if res.MoodChange.Value != "—" {
		t.Errorf("with no entries last week, value = %q, want —", res.MoodChange.Value)
	}
}

func TestInsightsNeverClaimDataTheAppDoesNotCollect(t *testing.T) {
	inputs := [][]models.Reflection{
		nil,
		{at(0, 4)},
		{at(0, 5), at(-1, 5), at(-2, 5)},
		{at(0, 1), at(-1, 1), at(-2, 1), at(-8, 4)},
		{at(-8, 1), at(-1, 5)},
	}
	for i, refs := range inputs {
		raw, _ := json.Marshal(buildInsights(refs, testNow, time.UTC))
		text := strings.ToLower(string(raw))
		for _, word := range []string{"exercise", "activity", "physical"} {
			if strings.Contains(text, word) {
				t.Errorf("input %d: insights mention %q, which the app doesn't track: %s", i, word, raw)
			}
		}
	}
}

func TestInsightsPromptFollowsTheTrend(t *testing.T) {
	down := toJSON[insightsJSON](t, buildInsights([]models.Reflection{at(-8, 5), at(0, 2)}, testNow, time.UTC))
	up := toJSON[insightsJSON](t, buildInsights([]models.Reflection{at(-8, 2), at(0, 5)}, testNow, time.UTC))

	if down.Prompt == "" || up.Prompt == "" || down.Prompt == up.Prompt {
		t.Fatalf("prompts should differ by trend: down=%q up=%q", down.Prompt, up.Prompt)
	}
}
