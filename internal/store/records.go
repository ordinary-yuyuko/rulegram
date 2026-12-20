package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RecordFilter struct {
	BlueprintID *int64
	Event       string
	Label       *string
	Since       *time.Time
	Until       *time.Time
}

type RecordListItem struct {
	ID            int64
	CreatedAt     time.Time
	BlueprintID   int64
	BlueprintName string
	VersionID     int64
	Version       int
	Event         string
	Trigger       string
	Edited        bool
	Label         *string
	Summary       string
}

func InsertRecord(ctx context.Context, tx *gorm.DB, r *ExecutionRecord) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(r).Error)
}

func filterRecords(db *gorm.DB, groupID int64, f RecordFilter) *gorm.DB {
	q := db.Where("r.group_id = ?", groupID)
	if f.BlueprintID != nil {
		q = q.Where("r.blueprint_id = ?", *f.BlueprintID)
	}
	if f.Event != "" {
		q = q.Where("r.event = ?", f.Event)
	}
	if f.Label != nil {
		q = q.Where("r.label = ?", *f.Label)
	}
	if f.Since != nil {
		q = q.Where("r.created_at >= ?", *f.Since)
	}
	if f.Until != nil {
		q = q.Where("r.created_at <= ?", *f.Until)
	}
	return q
}

func ListRecords(ctx context.Context, db *gorm.DB, groupID int64, f RecordFilter, offset, limit int) ([]RecordListItem, error) {
	q := filterRecords(db.WithContext(ctx).Table("execution_records AS r").
		Select(`r.id, r.created_at, r.blueprint_id, r.blueprint_name, r.version_id, v.version, r.event, r."trigger", r.edited, r.label, r.summary`).
		Joins("JOIN blueprint_versions AS v ON v.id = r.version_id"), groupID, f)
	var items []RecordListItem
	err := q.Order("r.id DESC").Offset(offset).Limit(limit).Scan(&items).Error
	return items, translate(err)
}

func CountRecords(ctx context.Context, db *gorm.DB, groupID int64, f RecordFilter) (int64, error) {
	var n int64
	err := filterRecords(db.WithContext(ctx).Table("execution_records AS r"), groupID, f).Count(&n).Error
	return n, translate(err)
}

func GetRecord(ctx context.Context, db *gorm.DB, groupID, id int64) (*ExecutionRecord, error) {
	return takeOne[ExecutionRecord](ctx, db, false, "id = ? AND group_id = ?", id, groupID)
}

type RecordTaskRef struct {
	ID          int64
	TaskID      string
	BlueprintID int64
}

func RecordsByTasks(ctx context.Context, db *gorm.DB, groupID int64, taskIDs []string) ([]RecordTaskRef, error) {
	if len(taskIDs) == 0 {
		return nil, nil
	}
	var refs []RecordTaskRef
	err := db.WithContext(ctx).Model(&ExecutionRecord{}).Select("id, task_id, blueprint_id").
		Where("group_id = ? AND task_id IN ?", groupID, taskIDs).Scan(&refs).Error
	return refs, translate(err)
}

func LatestRecordByTask(ctx context.Context, db *gorm.DB, groupID int64, taskID string, blueprintID int64) (int64, error) {
	var ids []int64
	err := db.WithContext(ctx).Model(&ExecutionRecord{}).
		Where("group_id = ? AND task_id = ? AND blueprint_id = ?", groupID, taskID, blueprintID).
		Order("id DESC").Limit(1).Pluck("id", &ids).Error
	if err != nil {
		return 0, translate(err)
	}
	if len(ids) == 0 {
		return 0, ErrNotFound
	}
	return ids[0], nil
}
