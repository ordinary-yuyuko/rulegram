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
	Labels      []string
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
	Labels        []string `gorm:"-"`
	Summary       string
	BotID         *int64
	BotOwnerTgID  *int64
}

func InsertRecord(ctx context.Context, tx *gorm.DB, r *ExecutionRecord) error {
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(r).Error)
}

func InsertRecordLabels(ctx context.Context, tx *gorm.DB, recordID, groupID int64, labels []string) error {
	if len(labels) == 0 {
		return nil
	}
	rows := make([]ExecutionRecordLabel, len(labels))
	for i, l := range labels {
		rows[i] = ExecutionRecordLabel{RecordID: recordID, GroupID: groupID, Label: l, Position: int16(i)}
	}
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(&rows).Error)
}

func RecordLabels(ctx context.Context, db *gorm.DB, ids []int64) (map[int64][]string, error) {
	out := make(map[int64][]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []ExecutionRecordLabel
	err := db.WithContext(ctx).Select("record_id, label, position").Where("record_id IN ?", ids).
		Order("record_id, position").Find(&rows).Error
	if err != nil {
		return nil, translate(err)
	}
	for _, r := range rows {
		out[r.RecordID] = append(out[r.RecordID], r.Label)
	}
	return out, nil
}

func filterRecords(db *gorm.DB, groupID int64, f RecordFilter) *gorm.DB {
	q := db.Where("r.group_id = ?", groupID)
	if f.BlueprintID != nil {
		q = q.Where("r.blueprint_id = ?", *f.BlueprintID)
	}
	if f.Event != "" {
		q = q.Where("r.event = ?", f.Event)
	}
	if len(f.Labels) > 0 {
		q = q.Where("EXISTS (SELECT 1 FROM execution_record_labels l WHERE l.record_id = r.id AND l.label IN (?))", f.Labels)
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
		Select(`r.id, r.created_at, r.blueprint_id, r.blueprint_name, r.version_id, v.version, r.event, r."trigger", r.edited, r.summary, r.bot_id, r.bot_owner_tg_id`).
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

type Trimmable int

const (
	TrimRecords Trimmable = iota
	TrimActionLogs
)

func (t Trimmable) table() string {
	if t == TrimActionLogs {
		return actionLogsTable
	}
	return "execution_records"
}

func NthNewestID(ctx context.Context, db *gorm.DB, t Trimmable, groupID int64, n int) (int64, bool, error) {
	var ids []int64
	err := db.WithContext(ctx).Table(t.table()).Where("group_id = ?", groupID).
		Order("id DESC").Offset(n-1).Limit(1).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, false, translate(err)
	}
	return ids[0], true, nil
}

func DeleteOldest(ctx context.Context, tx *gorm.DB, t Trimmable, groupID, belowID int64, before time.Time, limit int) (int, bool, error) {
	var rows []struct {
		ID        int64
		CreatedAt time.Time
	}
	err := tx.WithContext(ctx).Table(t.table()).Select("id, created_at").Where("group_id = ?", groupID).
		Order("id").Limit(limit).Scan(&rows).Error
	if err != nil {
		return 0, false, translate(err)
	}
	// Stopping at the first row that fits neither rule relies on larger IDs being later; finding rows
	// by time instead would need an index on created_at.
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if (belowID == 0 || r.ID >= belowID) && (before.IsZero() || !r.CreatedAt.Before(before)) {
			break
		}
		ids = append(ids, r.ID)
	}
	if len(ids) == 0 {
		return 0, false, nil
	}
	res := tx.WithContext(ctx).Table(t.table()).Where("group_id = ? AND id IN ?", groupID, ids).Delete(nil)
	if res.Error != nil {
		return 0, false, translate(res.Error)
	}
	return int(res.RowsAffected), len(rows) == limit && len(ids) == len(rows), nil
}

func DeleteRecordsByIDs(ctx context.Context, tx *gorm.DB, groupID int64, ids []int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res := tx.WithContext(ctx).Where("group_id = ? AND id IN ?", groupID, ids).Delete(&ExecutionRecord{})
	return int(res.RowsAffected), translate(res.Error)
}

func DeleteRecordsByFilter(ctx context.Context, tx *gorm.DB, groupID int64, f RecordFilter, maxID int64, limit int) (int, error) {
	var ids []int64
	err := filterRecords(tx.WithContext(ctx).Table("execution_records AS r"), groupID, f).
		Where("r.id <= ?", maxID).Order("r.id").Limit(limit).Pluck("r.id", &ids).Error
	if err != nil {
		return 0, translate(err)
	}
	return DeleteRecordsByIDs(ctx, tx, groupID, ids)
}

func CountRecordsUpTo(ctx context.Context, db *gorm.DB, groupID int64, f RecordFilter, maxID int64) (int64, error) {
	var n int64
	err := filterRecords(db.WithContext(ctx).Table("execution_records AS r"), groupID, f).
		Where("r.id <= ?", maxID).Count(&n).Error
	return n, translate(err)
}

type ExportRecord struct {
	ExecutionRecord

	Labels []string
}

func RecordExportPage(ctx context.Context, db *gorm.DB, groupID int64, f RecordFilter, afterID, maxID int64, limit int) ([]ExportRecord, error) {
	var rs []ExecutionRecord
	err := filterRecords(db.WithContext(ctx).Table("execution_records AS r").Select("r.*"), groupID, f).
		Where("r.id > ? AND r.id <= ?", afterID, maxID).Order("r.id").Limit(limit).Find(&rs).Error
	if err != nil {
		return nil, translate(err)
	}
	ids := make([]int64, len(rs))
	for i, r := range rs {
		ids[i] = r.ID
	}
	labels, err := RecordLabels(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	out := make([]ExportRecord, len(rs))
	for i, r := range rs {
		out[i] = ExportRecord{ExecutionRecord: r, Labels: labels[r.ID]}
		if out[i].Labels == nil {
			out[i].Labels = []string{}
		}
	}
	return out, nil
}

func NthNewestMatching(ctx context.Context, db *gorm.DB, groupID int64, f RecordFilter, maxID int64, n int) (int64, bool, error) {
	var ids []int64
	err := filterRecords(db.WithContext(ctx).Table("execution_records AS r"), groupID, f).
		Where("r.id <= ?", maxID).Order("r.id DESC").Offset(n-1).Limit(1).Pluck("r.id", &ids).Error
	if err != nil {
		return 0, false, translate(err)
	}
	if len(ids) > 0 {
		return ids[0], true, nil
	}
	err = filterRecords(db.WithContext(ctx).Table("execution_records AS r"), groupID, f).
		Where("r.id <= ?", maxID).Order("r.id").Limit(1).Pluck("r.id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, false, translate(err)
	}
	return ids[0], true, nil
}

func MaxRecordID(ctx context.Context, db *gorm.DB, groupID int64) (int64, error) {
	var ids []int64
	err := db.WithContext(ctx).Model(&ExecutionRecord{}).Where("group_id = ?", groupID).Order("id DESC").Limit(1).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, translate(err)
	}
	return ids[0], nil
}
