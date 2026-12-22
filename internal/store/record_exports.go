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

const MaxExportFailures = 3

type ExportLease struct {
	Generation       int64
	TookOver         bool
	LastBatchEndedAt *time.Time
}

func AcquireExportLease(ctx context.Context, tx *gorm.DB, owner string, now, until time.Time) (ExportLease, bool, error) {
	set := map[string]any{"generation": gorm.Expr("generation + 1"), "owner": owner, "lease_until": until.UTC()}
	// 必须是事务里的第一条语句，而且是一条真的写：先读再判断再写，两个进程会都以为自己抢到了。
	// SQLite 上第一条写拿到整个库的写锁，PostgreSQL 上拿到这一行的锁
	res := tx.WithContext(ctx).Model(&RecordExportScheduler{}).
		Where("id = 1 AND lease_until IS NOT NULL AND lease_until <= ?", now.UTC()).Updates(set)
	if res.Error != nil {
		return ExportLease{}, false, res.Error
	}
	took := res.RowsAffected > 0
	if !took {
		res = tx.WithContext(ctx).Model(&RecordExportScheduler{}).Where("id = 1 AND lease_until IS NULL").Updates(set)
		if res.Error != nil || res.RowsAffected == 0 {
			return ExportLease{}, false, res.Error
		}
	}
	var row RecordExportScheduler
	if err := tx.WithContext(ctx).Take(&row, 1).Error; err != nil {
		return ExportLease{}, false, err
	}
	return ExportLease{Generation: row.Generation, TookOver: took, LastBatchEndedAt: row.LastBatchEndedAt}, true, nil
}

func RenewExportLease(ctx context.Context, db *gorm.DB, owner string, gen int64, until time.Time) (int64, error) {
	res := db.WithContext(ctx).Model(&RecordExportScheduler{}).Where("id = 1 AND owner = ? AND generation = ?", owner, gen).
		Update("lease_until", until.UTC())
	return res.RowsAffected, res.Error
}

func ReleaseExportLease(ctx context.Context, db *gorm.DB, owner string, gen int64, batchEnded *time.Time) (int64, error) {
	set := map[string]any{"owner": "", "lease_until": nil}
	if batchEnded != nil {
		set["last_batch_ended_at"] = batchEnded.UTC()
	}
	res := db.WithContext(ctx).Model(&RecordExportScheduler{}).Where("id = 1 AND owner = ? AND generation = ?", owner, gen).Updates(set)
	return res.RowsAffected, res.Error
}

func GetExportScheduler(ctx context.Context, db *gorm.DB) (*RecordExportScheduler, error) {
	var row RecordExportScheduler
	if err := db.WithContext(ctx).Take(&row, 1).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func HasExportWork(ctx context.Context, db *gorm.DB) (bool, error) {
	var ids []int64
	err := db.WithContext(ctx).Model(&RecordExport{}).Where("status IN ?", []string{RecordExportQueued, RecordExportRunning}).
		Limit(1).Pluck("id", &ids).Error
	return len(ids) > 0, err
}

func failSystem(at time.Time) map[string]any {
	return map[string]any{"status": RecordExportFailed, "fail_reason": RecordExportSystem, "counts_toward_limit": false,
		"failure_count": gorm.Expr("failure_count + 1"), "attempt_ended_at": at, "closed_at": at, "cleanup_due_at": at}
}

func requeue(at time.Time, countFailure bool) map[string]any {
	set := map[string]any{"status": RecordExportQueued, "attempt_ended_at": at, "cleanup_due_at": at}
	if countFailure {
		set["failure_count"] = gorm.Expr("failure_count + 1")
	}
	return set
}

func RequeueAbandonedExports(ctx context.Context, tx *gorm.DB, at time.Time) error {
	at = at.UTC()
	q := func() *gorm.DB {
		return tx.WithContext(ctx).Model(&RecordExport{}).Where("status = ?", RecordExportRunning)
	}
	if err := q().Where("failure_count >= ?", MaxExportFailures-1).Updates(failSystem(at)).Error; err != nil {
		return err
	}
	return q().Updates(requeue(at, true)).Error
}

func ListQueuedExports(ctx context.Context, tx *gorm.DB, limit int) ([]RecordExport, error) {
	var out []RecordExport
	err := tx.WithContext(ctx).Where("status = ?", RecordExportQueued).Order("id").Limit(limit).Find(&out).Error
	return out, err
}

func StartRecordExport(ctx context.Context, tx *gorm.DB, id, gen int64, at time.Time, backendID, token string) (int64, error) {
	res := tx.WithContext(ctx).Model(&RecordExport{}).Where("id = ? AND status = ?", id, RecordExportQueued).Updates(map[string]any{
		"status": RecordExportRunning, "generation": gen, "attempt_no": gorm.Expr("attempt_no + 1"), "started_at": at.UTC(),
		"progress_records": 0,
		"backend_id":       gorm.Expr("CASE WHEN backend_id = '' THEN ? ELSE backend_id END", backendID),
		"object_token":     gorm.Expr("CASE WHEN object_token = '' THEN ? ELSE object_token END", token),
	})
	return res.RowsAffected, res.Error
}

// 打包中的每次写都带 generation：去掉它，被接手的旧进程就能把半截结果写进去，甚至标成可下载
func running(ctx context.Context, db *gorm.DB, id, gen int64) *gorm.DB {
	return db.WithContext(ctx).Model(&RecordExport{}).Where("id = ? AND status = ? AND generation = ?", id, RecordExportRunning, gen)
}

func SetExportProgress(ctx context.Context, db *gorm.DB, id, gen, n int64) (int64, error) {
	res := running(ctx, db, id, gen).Update("progress_records", n)
	return res.RowsAffected, res.Error
}

type ExportResult struct {
	Attempt        int
	Records        int64
	SkippedRecords int64
	Images         int64
	SkippedImages  int64
	SizeBytes      int64
	ExpiresAt      time.Time
}

func MarkExportReady(ctx context.Context, db *gorm.DB, id, gen int64, r ExportResult, at time.Time) (int64, error) {
	at = at.UTC()
	res := running(ctx, db, id, gen).Updates(map[string]any{
		"status": RecordExportReady, "published_attempt": r.Attempt, "record_count": r.Records, "skipped_records": r.SkippedRecords,
		"progress_records": r.Records, "image_count": r.Images, "skipped_images": r.SkippedImages, "size_bytes": r.SizeBytes,
		"expires_at": r.ExpiresAt.UTC(), "attempt_ended_at": at, "cleanup_due_at": at,
	})
	return res.RowsAffected, res.Error
}

func MarkExportFailed(ctx context.Context, db *gorm.DB, id, gen int64, reason string, at time.Time) (int64, error) {
	at = at.UTC()
	res := running(ctx, db, id, gen).Updates(map[string]any{
		"status": RecordExportFailed, "fail_reason": reason, "counts_toward_limit": reason == RecordExportTooLarge,
		"attempt_ended_at": at, "closed_at": at, "cleanup_due_at": at,
	})
	return res.RowsAffected, res.Error
}

func RequeueExport(ctx context.Context, db *gorm.DB, id, gen int64, at time.Time, countFailure bool) (int64, error) {
	at = at.UTC()
	if countFailure {
		res := running(ctx, db, id, gen).Where("failure_count >= ?", MaxExportFailures-1).Updates(failSystem(at))
		if res.Error != nil || res.RowsAffected > 0 {
			return res.RowsAffected, res.Error
		}
	}
	res := running(ctx, db, id, gen).Updates(requeue(at, countFailure))
	return res.RowsAffected, res.Error
}

func revokeSet(at time.Time) map[string]any {
	return map[string]any{
		"status": gorm.Expr("CASE status WHEN ? THEN ? WHEN ? THEN ? WHEN ? THEN ? ELSE status END",
			RecordExportQueued, RecordExportCanceled, RecordExportRunning, RecordExportCanceled, RecordExportReady, RecordExportDeleted),
		"closed_at":           gorm.Expr("CASE WHEN closed_at IS NULL THEN ? ELSE closed_at END", at),
		"attempt_ended_at":    gorm.Expr("CASE WHEN status = ? THEN ? ELSE attempt_ended_at END", RecordExportRunning, at),
		"counts_toward_limit": false,
		"purge":               true,
		"filter":              "{}",
		"submitted_by":        nil,
		"submitted_by_name":   "",
		"cleanup_due_at":      at,
	}
}

func RevokeGroupExports(ctx context.Context, tx *gorm.DB, groupID int64, at time.Time) error {
	return tx.WithContext(ctx).Model(&RecordExport{}).Where("group_id = ?", groupID).Updates(revokeSet(at.UTC())).Error
}

func RevokeOrphanExports(ctx context.Context, db *gorm.DB, at time.Time) error {
	return db.WithContext(ctx).Model(&RecordExport{}).
		Where("purge = ? AND NOT EXISTS (SELECT 1 FROM groups WHERE groups.id = record_exports.group_id)", false).
		Updates(revokeSet(at.UTC())).Error
}

func ExpireRecordExports(ctx context.Context, db *gorm.DB, now time.Time, limit int) error {
	now = now.UTC()
	ids := db.Model(&RecordExport{}).Select("id").Where("status = ? AND expires_at <= ?", RecordExportReady, now).Order("id").Limit(limit)
	return db.WithContext(ctx).Model(&RecordExport{}).Where("id IN (?) AND status = ? AND expires_at <= ?", ids, RecordExportReady, now).
		Updates(map[string]any{"status": RecordExportExpired, "closed_at": now, "cleanup_due_at": now}).Error
}

func ListExportsToClean(ctx context.Context, db *gorm.DB, now time.Time, limit int) ([]RecordExport, error) {
	var out []RecordExport
	err := db.WithContext(ctx).Where("cleanup_due_at <= ? AND status <> ?", now.UTC(), RecordExportRunning).
		Order("cleanup_due_at, id").Limit(limit).Find(&out).Error
	return out, err
}

func SetExportCleanup(ctx context.Context, db *gorm.DB, id int64, attemptNo int, due *time.Time) (int64, error) {
	var v any
	if due != nil {
		v = due.UTC()
	}
	res := db.WithContext(ctx).Model(&RecordExport{}).Where("id = ? AND attempt_no = ? AND status <> ?", id, attemptNo, RecordExportRunning).
		Update("cleanup_due_at", v)
	return res.RowsAffected, res.Error
}

func DeleteClosedExports(ctx context.Context, db *gorm.DB, closedBefore time.Time, limit int) error {
	ids := db.Model(&RecordExport{}).Select("id").
		Where("status IN ? AND cleanup_due_at IS NULL AND (purge = ? OR closed_at <= ?)",
			[]string{RecordExportExpired, RecordExportDeleted, RecordExportFailed, RecordExportCanceled}, true, closedBefore.UTC()).
		Order("id").Limit(limit)
	return db.WithContext(ctx).Where("id IN (?)", ids).Delete(&RecordExport{}).Error
}
