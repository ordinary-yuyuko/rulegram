package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

func InsertRecordExport(ctx context.Context, tx *gorm.DB, e *RecordExport) error {
	return translate(tx.WithContext(ctx).Create(e).Error)
}

func GetRecordExport(ctx context.Context, db *gorm.DB, groupID, id int64) (*RecordExport, error) {
	var e RecordExport
	err := db.WithContext(ctx).Where("id = ? AND group_id = ?", id, groupID).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func ListRecordExports(ctx context.Context, db *gorm.DB, groupID int64, offset, limit int) ([]RecordExport, int64, error) {
	q := func() *gorm.DB {
		return db.WithContext(ctx).Model(&RecordExport{}).Where("group_id = ? AND purge = ?", groupID, false)
	}
	var total int64
	if err := q().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var out []RecordExport
	if err := q().Order("id DESC").Offset(offset).Limit(limit).Find(&out).Error; err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func CountRecordExportsAhead(ctx context.Context, db *gorm.DB, id int64) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Model(&RecordExport{}).Where("status = ? AND id < ?", RecordExportQueued, id).Count(&n).Error
	return n, err
}

func CountRecordExportsSince(ctx context.Context, db *gorm.DB, groupID int64, since time.Time) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Model(&RecordExport{}).
		Where("group_id = ? AND purge = ? AND counts_toward_limit = ? AND submitted_at >= ?", groupID, false, true, since.UTC()).
		Count(&n).Error
	return n, err
}

func CancelRecordExport(ctx context.Context, tx *gorm.DB, groupID, id int64, at time.Time) (int64, error) {
	res := tx.WithContext(ctx).Model(&RecordExport{}).
		Where("id = ? AND group_id = ? AND status = ? AND purge = ?", id, groupID, RecordExportQueued, false).
		Updates(map[string]any{"status": RecordExportCanceled, "counts_toward_limit": false, "closed_at": at.UTC()})
	return res.RowsAffected, res.Error
}

func DeleteRecordExport(ctx context.Context, tx *gorm.DB, groupID, id int64, at time.Time) (int64, error) {
	res := tx.WithContext(ctx).Model(&RecordExport{}).
		Where("id = ? AND group_id = ? AND status = ? AND purge = ?", id, groupID, RecordExportReady, false).
		Updates(map[string]any{"status": RecordExportDeleted, "closed_at": at.UTC(), "cleanup_due_at": at.UTC()})
	return res.RowsAffected, res.Error
}

func TouchGroup(ctx context.Context, tx *gorm.DB, groupID int64) (int64, error) {
	res := tx.WithContext(ctx).Exec("UPDATE groups SET updated_at = updated_at WHERE id = ?", groupID)
	return res.RowsAffected, res.Error
}
