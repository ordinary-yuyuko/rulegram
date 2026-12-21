package store

import (
	"context"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

type UsageTotals struct {
	Calls        int64
	InputTokens  int64
	OutputTokens int64
	CacheTokens  int64
	NoTokens     int64
}

func QuotaUsage(ctx context.Context, db *gorm.DB, groupID, llmUpstreamID int64, since time.Time) (UsageTotals, error) {
	var t UsageTotals
	err := db.WithContext(ctx).Model(&UsageRecord{}).
		Select("COUNT(*) AS calls, "+
			"COALESCE(SUM(input_tokens), 0) AS input_tokens, "+
			"COALESCE(SUM(output_tokens), 0) AS output_tokens, "+
			"COALESCE(SUM(cache_tokens), 0) AS cache_tokens, "+
			"COALESCE(SUM(CASE WHEN input_tokens IS NULL AND output_tokens IS NULL THEN 1 ELSE 0 END), 0) AS no_tokens").
		Where("group_id = ? AND llm_upstream_kind = ? AND llm_upstream_id = ? AND at >= ? AND outcome = ?",
			groupID, LLMUpstreamKindPlatform, llmUpstreamID, since.UTC(), OutcomeOK).
		Scan(&t).Error
	return t, translate(err)
}

type UsageFilter struct {
	Bounds          []time.Time
	GroupID         *int64
	LLMUpstreamKind *string
	LLMUpstreamID   *int64
}

type UsageSummaryRow struct {
	Day             int
	GroupID         int64
	LLMUpstreamKind string
	LLMUpstreamID   int64
	Source          string
	Requests        int64
	OK              int64 `gorm:"column:ok"`
	InputTokens     int64
	OutputTokens    int64
	CacheTokens     int64
	NoTokens        int64
}

func UsageSummary(ctx context.Context, db *gorm.DB, f UsageFilter) ([]UsageSummaryRow, error) {
	if len(f.Bounds) < 2 {
		return nil, nil
	}
	n := len(f.Bounds) - 1
	var day strings.Builder
	args := make([]any, 0, n+6)
	day.WriteString("CASE")
	for i := 1; i < n; i++ {
		day.WriteString(" WHEN at < ? THEN " + strconv.Itoa(i-1))
		args = append(args, f.Bounds[i].UTC())
	}
	if n == 1 {
		day.Reset()
		day.WriteString("0")
	} else {
		day.WriteString(" ELSE " + strconv.Itoa(n-1) + " END")
	}
	args = append(args, OutcomeOK)

	where := []string{"at >= ?", "at < ?"}
	args = append(args, f.Bounds[0].UTC(), f.Bounds[n].UTC())
	if f.GroupID != nil {
		where = append(where, "group_id = ?")
		args = append(args, *f.GroupID)
	}
	if f.LLMUpstreamKind != nil {
		where = append(where, "llm_upstream_kind = ?")
		args = append(args, *f.LLMUpstreamKind)
	}
	if f.LLMUpstreamID != nil {
		where = append(where, "llm_upstream_id = ?")
		args = append(args, *f.LLMUpstreamID)
	}

	q := "SELECT day, group_id, llm_upstream_kind, llm_upstream_id, source, " +
		"COUNT(*) AS requests, " +
		"SUM(is_ok) AS ok, " +
		"COALESCE(SUM(input_tokens), 0) AS input_tokens, " +
		"COALESCE(SUM(output_tokens), 0) AS output_tokens, " +
		"COALESCE(SUM(cache_tokens), 0) AS cache_tokens, " +
		"SUM(CASE WHEN is_ok = 1 AND input_tokens IS NULL AND output_tokens IS NULL THEN 1 ELSE 0 END) AS no_tokens " +
		"FROM (SELECT " + day.String() + " AS day, group_id, llm_upstream_kind, llm_upstream_id, source, input_tokens, output_tokens, cache_tokens, " +
		"CASE WHEN outcome = ? THEN 1 ELSE 0 END AS is_ok " +
		"FROM usage_records WHERE " + strings.Join(where, " AND ") + ") t " +
		"GROUP BY day, group_id, llm_upstream_kind, llm_upstream_id, source " +
		"ORDER BY day, group_id, llm_upstream_kind, llm_upstream_id, source"
	var out []UsageSummaryRow
	err := db.WithContext(ctx).Raw(q, args...).Scan(&out).Error
	return out, translate(err)
}

func DeleteUsageBefore(ctx context.Context, tx *gorm.DB, before time.Time, limit int) (int, error) {
	var ids []int64
	err := tx.WithContext(ctx).Model(&UsageRecord{}).Where("at < ?", before.UTC()).Order("id").Limit(limit).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, translate(err)
	}
	res := tx.WithContext(ctx).Where("id IN ?", ids).Delete(&UsageRecord{})
	return int(res.RowsAffected), translate(res.Error)
}
