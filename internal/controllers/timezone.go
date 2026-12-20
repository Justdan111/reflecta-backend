package controllers

import (
	"time"
	// Embed the timezone database: the production image has no system copy
	_ "time/tzdata"

	"github.com/gofiber/fiber/v2"
)

// locationFrom loads an IANA timezone name such as "Africa/Lagos", falling back to UTC.
func locationFrom(name string) *time.Location {
	if name == "" || name == "Local" || name == "UTC" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

// requestLocation reads the user's timezone from the X-Timezone header (or ?tz=).
func requestLocation(c *fiber.Ctx) *time.Location {
	name := c.Get("X-Timezone")
	if name == "" {
		name = c.Query("tz")
	}
	return locationFrom(name)
}

// weekStart returns Monday 00:00, in loc, of the week containing now.
func weekStart(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	daysSinceMonday := (int(local.Weekday()) + 6) % 7
	y, m, d := local.Date()
	return time.Date(y, m, d-daysSinceMonday, 0, 0, 0, 0, loc)
}

// streakFrom counts consecutive local days with at least one entry, ending today
// or, if nothing has been logged yet today, yesterday.
func streakFrom(times []time.Time, now time.Time, loc *time.Location) int {
	days := make(map[string]bool, len(times))
	for _, t := range times {
		days[t.In(loc).Format(time.DateOnly)] = true
	}

	y, m, d := now.In(loc).Date()
	streak := 0
	for i := 0; i <= 366; i++ {
		if days[time.Date(y, m, d-i, 12, 0, 0, 0, loc).Format(time.DateOnly)] {
			streak++
		} else if i > 0 {
			break
		}
	}
	return streak
}
