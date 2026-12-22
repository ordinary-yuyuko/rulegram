package recordexports

import (
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
)

func periodBounds(now time.Time, period string, loc *time.Location) (start, next time.Time) {
	if period == PeriodWeek {
		return llmupstreams.PeriodBounds(now, llmupstreams.QuotaPeriodWeek, loc)
	}
	y, m, d := now.In(loc).Date()
	return llmupstreams.DayStart(y, m, d, loc), llmupstreams.DayStart(y, m, d+1, loc)
}

func clockMinutes(s string) int {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0
	}
	return t.Hour()*60 + t.Minute()
}

func inWindow(now time.Time, start, end string, loc *time.Location) bool {
	s, e := clockMinutes(start), clockMinutes(end)
	if s == e {
		return true
	}
	l := now.In(loc)
	m := l.Hour()*60 + l.Minute()
	if s < e {
		return m >= s && m < e
	}
	return m >= s || m < e
}

func nextOpen(now time.Time, start, end string, loc *time.Location) *time.Time {
	s := clockMinutes(start)
	if s == clockMinutes(end) {
		return nil
	}
	y, mo, d := now.In(loc).Date()
	for k := 0; ; k++ {
		c := time.Date(y, mo, d+k, s/60, s%60, 0, 0, loc)
		if w := c.Hour()*60 + c.Minute(); w != s {
			zs, ze := c.ZoneBounds()
			c = zs
			if w < s {
				c = ze
			}
		}
		if c.After(now) {
			return &c
		}
	}
}
