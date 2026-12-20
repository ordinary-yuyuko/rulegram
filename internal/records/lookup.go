package records

import (
	"context"
	"strconv"
	"strings"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func SplitTraceID(traceID string) (string, int64, bool) {
	i := strings.LastIndexByte(traceID, '-')
	if i <= 0 {
		return "", 0, false
	}
	bp, err := strconv.ParseInt(traceID[i+1:], 10, 64)
	if err != nil || bp <= 0 {
		return "", 0, false
	}
	return traceID[:i], bp, true
}

func (s *Service) FindByTrace(ctx context.Context, groupID int64, traceID string) (int64, error) {
	task, bp, ok := SplitTraceID(traceID)
	if !ok {
		return 0, store.ErrNotFound
	}
	return store.LatestRecordByTask(ctx, s.o.DB, groupID, task, bp)
}
