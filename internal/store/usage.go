package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

type UsageTotals struct {
	Calls    int64
	Tokens   int64
	NoTokens int64
}

func QuotaUsage(ctx context.Context, db *gorm.DB, groupID, llmUpstreamID int64, since time.Time) (UsageTotals, error) {
	var t UsageTotals
	err := db.WithContext(ctx).Model(&UsageRecord{}).
		Select("COUNT(*) AS calls, "+
			"COALESCE(SUM(COALESCE(input_tokens, 0) + COALESCE(output_tokens, 0)), 0) AS tokens, "+
			"COALESCE(SUM(CASE WHEN input_tokens IS NULL AND output_tokens IS NULL THEN 1 ELSE 0 END), 0) AS no_tokens").
		Where("group_id = ? AND llm_upstream_kind = ? AND llm_upstream_id = ? AND at >= ? AND outcome = ?",
			groupID, LLMUpstreamKindPlatform, llmUpstreamID, since.UTC(), OutcomeOK).
		Scan(&t).Error
	return t, translate(err)
}

// Bounds holds n+1 ascending instants for n days; day i is [Bounds[i], Bounds[i+1]).
