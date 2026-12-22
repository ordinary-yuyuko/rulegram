package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func PutPoolImage(ctx context.Context, db *gorm.DB, img PoolImage, now time.Time) error {
	img.PutAt = now
	return translate(db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "image_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"bytes", "width", "height", "paired", "put_at"}),
	}).Create(&img).Error)
}

func GetPoolImage(ctx context.Context, db *gorm.DB, key string) (PoolImage, error) {
	var img PoolImage
	err := db.WithContext(ctx).Where("image_key = ?", key).Take(&img).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return PoolImage{}, ErrNotFound
	}
	return img, translate(err)
}

func unheld(db *gorm.DB) *gorm.DB {
	return db.Where("NOT EXISTS (SELECT 1 FROM pool_image_refs WHERE pool_image_refs.image_key = pool_images.image_key AND pool_image_refs.strong)")
}

func UnheldImages(ctx context.Context, db *gorm.DB, before time.Time, limit int) ([]string, error) {
	var keys []string
	err := unheld(db.WithContext(ctx).Model(&PoolImage{}).Where("put_at < ?", before)).
		Order("put_at").Limit(limit).Pluck("image_key", &keys).Error
	return keys, translate(err)
}

func DeletePoolImage(ctx context.Context, db *gorm.DB, key string, before time.Time, unheldOnly bool) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Where("image_key = ? AND put_at < ?", key, before)
		if unheldOnly {
			q = unheld(q)
		}
		res := q.Delete(&PoolImage{})
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		n = res.RowsAffected
		return tx.Where("image_key = ? AND NOT strong", key).Delete(&ImageRef{}).Error
	})
	if err != nil {
		return 0, translate(err)
	}
	return n, nil
}

func FindImageRef(ctx context.Context, db *gorm.DB, groupID int64, key string, now time.Time) error {
	var ref ImageRef
	err := db.WithContext(ctx).Select("id").
		Where("group_id = ? AND image_key = ? AND (expires_at IS NULL OR expires_at > ?)", groupID, key, now).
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

func PutOversizeMark(ctx context.Context, db *gorm.DB, fileUniqueID string, expiresAt time.Time) error {
	return translate(db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "file_unique_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"expires_at"}),
	}).Create(&OversizeMark{FileUniqueID: fileUniqueID, ExpiresAt: expiresAt}).Error)
}

func HasOversizeMark(ctx context.Context, db *gorm.DB, fileUniqueID string, now time.Time) (bool, error) {
	var n int64
	err := db.WithContext(ctx).Model(&OversizeMark{}).Where("file_unique_id = ? AND expires_at > ?", fileUniqueID, now).Count(&n).Error
	return n > 0, translate(err)
}

func DeleteExpiredOversizeMarks(ctx context.Context, db *gorm.DB, now time.Time) (int64, error) {
	res := db.WithContext(ctx).Where("expires_at <= ?", now).Delete(&OversizeMark{})
	return res.RowsAffected, translate(res.Error)
}
