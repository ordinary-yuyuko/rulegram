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
