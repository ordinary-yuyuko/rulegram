package recordexports_test

import (
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
)

func TestInWindow(t *testing.T) {
	at := func(loc *time.Location, h, m int) time.Time { return time.Date(2026, 12, 22, h, m, 0, 0, loc) }
	for _, c := range []struct {
		start, end string
		now        time.Time
		loc        *time.Location
		want       bool
	}{
		{"03:00", "06:00", at(time.UTC, 2, 59), time.UTC, false},
		{"03:00", "06:00", at(time.UTC, 3, 0), time.UTC, true},
		{"03:00", "06:00", at(time.UTC, 5, 59), time.UTC, true},
		{"03:00", "06:00", at(time.UTC, 6, 0), time.UTC, false},
		{"23:00", "05:00", at(time.UTC, 22, 59), time.UTC, false},
		{"23:00", "05:00", at(time.UTC, 23, 0), time.UTC, true},
		{"23:00", "05:00", at(time.UTC, 0, 30), time.UTC, true},
		{"23:00", "05:00", at(time.UTC, 4, 59), time.UTC, true},
		{"23:00", "05:00", at(time.UTC, 5, 0), time.UTC, false},
		{"23:00", "05:00", at(time.UTC, 12, 0), time.UTC, false},
		{"04:00", "04:00", at(time.UTC, 4, 0), time.UTC, true},
		{"04:00", "04:00", at(time.UTC, 3, 59), time.UTC, true},
		{"04:00", "04:00", at(time.UTC, 17, 0), time.UTC, true},
		{"03:00", "06:00", at(shanghai, 3, 30), shanghai, true},
		{"03:00", "06:00", at(time.UTC, 3, 30), shanghai, false},
		{"03:00", "06:00", at(time.UTC, 19, 30), shanghai, true},
	} {
		if got := recordexports.InWindow(c.now, c.start, c.end, c.loc); got != c.want {
			t.Errorf("%s–%s at %v in %v = %v, want %v", c.start, c.end, c.now, c.loc, got, c.want)
		}
	}
}

func TestNextOpen(t *testing.T) {
	ny := mustLoc("America/New_York")
	at := func(loc *time.Location, d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, loc) }
	for _, c := range []struct {
		name       string
		start, end string
		now        time.Time
		loc        *time.Location
		want       time.Time
	}{
		{"before", "03:00", "06:00", at(time.UTC, 22, 1, 0), time.UTC, at(time.UTC, 22, 3, 0)},
		{"inside", "03:00", "06:00", at(time.UTC, 22, 3, 0), time.UTC, at(time.UTC, 23, 3, 0)},
		{"after", "03:00", "06:00", at(time.UTC, 22, 7, 0), time.UTC, at(time.UTC, 23, 3, 0)},
		{"across midnight, after midnight", "23:00", "05:00", at(time.UTC, 22, 1, 0), time.UTC, at(time.UTC, 22, 23, 0)},
		{"across midnight, before start", "23:00", "05:00", at(time.UTC, 22, 12, 0), time.UTC, at(time.UTC, 22, 23, 0)},
		{"local time zone", "03:00", "06:00", at(time.UTC, 22, 20, 0), shanghai, time.Date(2026, 12, 24, 3, 0, 0, 0, shanghai)},
		{"start skipped by DST", "02:30", "04:00", time.Date(2027, 3, 14, 1, 0, 0, 0, ny), ny, time.Date(2027, 3, 14, 7, 0, 0, 0, time.UTC)},
		{"day after DST", "02:30", "04:00", time.Date(2027, 3, 14, 3, 10, 0, 0, ny), ny, time.Date(2027, 3, 15, 2, 30, 0, 0, ny)},
	} {
		got := recordexports.NextOpen(c.now, c.start, c.end, c.loc)
		if got == nil || !got.Equal(c.want) {
			t.Errorf("%s: next open = %v, want %v", c.name, got, c.want)
		}
	}
	if got := recordexports.NextOpen(at(time.UTC, 22, 1, 0), "04:00", "04:00", time.UTC); got != nil {
		t.Errorf("all day: next open = %v, want nil", got)
	}
	if !recordexports.InWindow(time.Date(2027, 3, 14, 3, 10, 0, 0, ny), "02:30", "04:00", ny) {
		t.Error("03:10 on the DST day is inside 02:30–04:00")
	}
}
