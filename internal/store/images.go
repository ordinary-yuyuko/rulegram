package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func PutStoredImage(ctx context.Context, db *gorm.DB, img StoredImage, now time.Time) error {
	img.PutAt = now
	return translate(db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "hash"}},
		DoUpdates: clause.AssignmentColumns([]string{"bytes", "width", "height", "put_at"}),
	}).Create(&img).Error)
}

func unreferenced(db *gorm.DB) *gorm.DB {
	return db.Where("NOT EXISTS (SELECT 1 FROM image_refs WHERE image_refs.hash = stored_images.hash)")
}

func UnreferencedImages(ctx context.Context, db *gorm.DB, before time.Time, limit int) ([]string, error) {
	var hashes []string
	err := unreferenced(db.WithContext(ctx).Model(&StoredImage{}).Where("put_at < ?", before)).
		Order("put_at").Limit(limit).Pluck("hash", &hashes).Error
	return hashes, translate(err)
}

func DeleteUnreferencedImage(ctx context.Context, db *gorm.DB, hash string, before time.Time) (int64, error) {
	res := unreferenced(db.WithContext(ctx).Where("hash = ? AND put_at < ?", hash, before)).Delete(&StoredImage{})
	return res.RowsAffected, translate(res.Error)
}

func FindImageRef(ctx context.Context, db *gorm.DB, groupID int64, hash string, now time.Time) error {
	var ref ImageRef
	err := db.WithContext(ctx).Select("id").
		Where("group_id = ? AND hash = ? AND (expires_at IS NULL OR expires_at > ?)", groupID, hash, now).
		Take(&ref).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return translate(err)
}

func DeleteExpiredImageRefs(ctx context.Context, db *gorm.DB, now time.Time) (int64, error) {
	res := db.WithContext(ctx).Where("expires_at < ?", now).Delete(&ImageRef{})
	return res.RowsAffected, translate(res.Error)
}

func InsertImageRefs(ctx context.Context, tx *gorm.DB, refs []ImageRef) error {
	if len(refs) == 0 {
		return nil
	}
	return translate(tx.WithContext(ctx).Omit(clause.Associations).Create(&refs).Error)
}
