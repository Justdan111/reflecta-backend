package controllers

import (
	"testing"
	"time"

	"reflecta/internal/models"
)

func mustLoad(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	return loc
}

func TestLocationFromFallsBackToUTC(t *testing.T) {
	for _, name := range []string{"", "Local", "Not/AZone", "../../etc/passwd"} {
		if got := locationFrom(name); got != time.UTC {
			t.Errorf("locationFrom(%q) = %v, want UTC", name, got)
		}
	}
	if got := locationFrom("Africa/Lagos"); got.String() != "Africa/Lagos" {
		t.Errorf("locationFrom(Africa/Lagos) = %v", got)
	}
}

func TestWeekStartUsesTheUsersTimezone(t *testing.T) {
	ny := mustLoad(t, "America/New_York")
	// Monday 15 Dec 2025, 02:00 UTC is still Sunday 14 Dec, 21:00 in New York
	now := time.Date(2025, 12, 15, 2, 0, 0, 0, time.UTC)
	got := weekStart(now, ny)
	want := time.Date(2025, 12, 8, 0, 0, 0, 0, ny)
	if !got.Equal(want) {
		t.Fatalf("weekStart = %v, want %v", got, want)
	}
}

func TestWeeklySummaryPlacesEntriesOnTheUsersLocalDay(t *testing.T) {
	ny := mustLoad(t, "America/New_York")
	now := time.Date(2025, 12, 17, 15, 0, 0, 0, ny)
	// Tuesday 16 Dec 01:00 UTC is Monday 15 Dec 20:00 in New York
	entry := models.Reflection{Mood: 4, CreatedAt: time.Date(2025, 12, 16, 1, 0, 0, 0, time.UTC)}

	res := toJSON[weeklyJSON](t, buildWeeklySummary([]models.Reflection{entry}, weekStart(now, ny), 0, ny))
	if m := res.WeeklyData[0].Mood; m == nil || *m != 4 {
		t.Fatalf("Monday mood = %v, want 4 (entry was Monday evening in New York)", m)
	}
	if m := res.WeeklyData[1].Mood; m != nil {
		t.Fatalf("Tuesday mood = %v, want null", *m)
	}
}

func TestStreakCountsConsecutiveLocalDays(t *testing.T) {
	lagos := mustLoad(t, "Africa/Lagos")
	now := time.Date(2025, 12, 17, 12, 0, 0, 0, lagos)
	day := func(d, hour int) time.Time { return time.Date(2025, 12, d, hour, 30, 0, 0, lagos) }

	cases := []struct {
		name  string
		times []time.Time
		want  int
	}{
		{"none", nil, 0},
		{"today and yesterday", []time.Time{day(17, 9), day(16, 9)}, 2},
		{"not yet today, but yesterday", []time.Time{day(16, 9), day(15, 9)}, 2},
		{"gap breaks the streak", []time.Time{day(17, 9), day(15, 9)}, 1},
		// 00:30 Lagos on the 16th is 23:30 UTC on the 15th; it must count as the 16th
		{"just after local midnight", []time.Time{day(17, 9), day(16, 0)}, 2},
		{"two entries one day", []time.Time{day(17, 9), day(17, 20)}, 1},
	}
	for _, tc := range cases {
		if got := streakFrom(tc.times, now, lagos); got != tc.want {
			t.Errorf("%s: streak = %d, want %d", tc.name, got, tc.want)
		}
	}
}
