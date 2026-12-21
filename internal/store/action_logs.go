package store

import (
	"context"
	"sort"
	"time"

	"gorm.io/gorm"
)

const actionLogsTable = "action_logs"

func InsertActionLog(ctx context.Context, db *gorm.DB, l *ActionLog) error {
	if l.Detail == "" {
		l.Detail = "{}"
	}
	return db.WithContext(ctx).Create(l).Error
}

type ActionLogFilter struct {
	Action string
	Result string
}

func ListActionLogs(ctx context.Context, db *gorm.DB, groupID int64, f ActionLogFilter, offset, limit int) ([]ActionLog, int64, error) {
	q := db.WithContext(ctx).Model(&ActionLog{}).Where("group_id = ?", groupID)
	if f.Action != "" {
		q = q.Where("action = ?", f.Action)
	}
	if f.Result != "" {
		q = q.Where("result = ?", f.Result)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, translate(err)
	}
	var rows []ActionLog
	err := q.Order("id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, total, translate(err)
}

type PermissionFailure struct {
	Source        string
	BlueprintID   *int64
	BlueprintName *string
	Reason        string
	Count         int64
	LastAt        time.Time
}

func PermissionFailures(ctx context.Context, db *gorm.DB, groupID int64, since time.Time) ([]PermissionFailure, error) {
	var groups []struct {
		Count  int64
		LastID int64
	}
	err := db.WithContext(ctx).Model(&ActionLog{}).
		Select("COUNT(*) AS count, MAX(id) AS last_id").
		Where("group_id = ? AND permission = ? AND created_at >= ?", groupID, true, since).
		Group("source, blueprint_id, reason").Scan(&groups).Error
	if err != nil || len(groups) == 0 {
		return nil, translate(err)
	}
	ids := make([]int64, len(groups))
	counts := make(map[int64]int64, len(groups))
	for i, g := range groups {
		ids[i] = g.LastID
		counts[g.LastID] = g.Count
	}
	var rows []ActionLog
	if err := db.WithContext(ctx).Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, translate(err)
	}
	out := make([]PermissionFailure, 0, len(rows))
	for _, r := range rows {
		reason := ""
		if r.Reason != nil {
			reason = *r.Reason
		}
		out = append(out, PermissionFailure{Source: r.Source, BlueprintID: r.BlueprintID, BlueprintName: r.BlueprintName,
			Reason: reason, Count: counts[r.ID], LastAt: r.CreatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastAt.After(out[j].LastAt) })
	return out, nil
}
