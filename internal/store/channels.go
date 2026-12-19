package store

import (
	"context"

	"gorm.io/gorm"
)

func CountStoredSecrets(ctx context.Context, db *gorm.DB) (platformKeys, groupChannels int64, err error) {
	db = db.WithContext(ctx)
	if err = db.Model(&Channel{}).Where("key_ciphertext IS NOT NULL").Count(&platformKeys).Error; err != nil {
		return 0, 0, err
	}
	if err = db.Model(&GroupChannel{}).Count(&groupChannels).Error; err != nil {
		return 0, 0, err
	}
	return platformKeys, groupChannels, nil
}

func ResetSecrets(ctx context.Context, db *gorm.DB) (cleared, deleted int64, err error) {
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Channel{}).Where("key_ciphertext IS NOT NULL").
			Updates(map[string]any{"key_ciphertext": nil, "key_last4": nil, "rev": gorm.Expr("rev + 1")})
		if res.Error != nil {
			return res.Error
		}
		cleared = res.RowsAffected
		res = tx.Where("1 = 1").Delete(&GroupChannel{})
		if res.Error != nil {
			return res.Error
		}
		deleted = res.RowsAffected
		return DeleteSetting(ctx, tx, SettingSecretsCheck)
	})
	if err != nil {
		return 0, 0, err
	}
	return cleared, deleted, nil
}
