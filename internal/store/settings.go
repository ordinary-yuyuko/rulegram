package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func GetSetting(ctx context.Context, db *gorm.DB, key string) (*InstanceSetting, error) {
	var s InstanceSetting
	err := db.WithContext(ctx).Where("key = ?", key).Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil //nolint:nilnil // a missing row is a normal answer here, callers branch on nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func InsertSettingIfAbsent(ctx context.Context, tx *gorm.DB, key, value string) (bool, error) {
	res := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&InstanceSetting{Key: key, Value: value, UpdatedAt: time.Now().UTC()})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func PutSetting(ctx context.Context, tx *gorm.DB, key, value string, by int64, at time.Time) error {
	return tx.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_by", "updated_at"}),
	}).Create(&InstanceSetting{Key: key, Value: value, UpdatedBy: &by, UpdatedAt: at.UTC()}).Error
}

func DeleteSetting(ctx context.Context, tx *gorm.DB, key string) error {
	return tx.WithContext(ctx).Where("key = ?", key).Delete(&InstanceSetting{}).Error
}

func GetSettings(ctx context.Context, db *gorm.DB, keys ...string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	var rows []InstanceSetting
	if err := db.WithContext(ctx).Where("key IN ?", keys).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	return out, nil
}
