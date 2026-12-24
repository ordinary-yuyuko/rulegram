package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func LockAccessMode(ctx context.Context, tx *gorm.DB) (string, error) {
	var s InstanceSetting
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("key = ?", SettingAccessMode).Take(&s).Error
	return s.Value, err
}

func GetAccessMode(ctx context.Context, db *gorm.DB) (InstanceSetting, error) {
	var s InstanceSetting
	err := db.WithContext(ctx).Where("key = ?", SettingAccessMode).Take(&s).Error
	return s, err
}

func SetAccessMode(ctx context.Context, tx *gorm.DB, mode string, by int64, at time.Time) error {
	return tx.WithContext(ctx).Model(&InstanceSetting{}).Where("key = ?", SettingAccessMode).
		Select("Value", "UpdatedBy", "UpdatedAt").
		Updates(&InstanceSetting{Value: mode, UpdatedBy: &by, UpdatedAt: at.UTC()}).Error
}

func GetAllowlistEntry(ctx context.Context, db *gorm.DB, chatID int64) (*GroupAllowlistEntry, error) {
	var e GroupAllowlistEntry
	err := db.WithContext(ctx).Where("chat_id = ?", chatID).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func CreateAllowlistEntry(ctx context.Context, tx *gorm.DB, e *GroupAllowlistEntry) error {
	res := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(e)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrDuplicate
	}
	return nil
}

func DeleteAllowlistEntry(ctx context.Context, tx *gorm.DB, chatID int64) error {
	res := tx.WithContext(ctx).Where("chat_id = ?", chatID).Delete(&GroupAllowlistEntry{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func AllowlistContains(ctx context.Context, db *gorm.DB, chatID int64) (bool, error) {
	var n int64
	err := db.WithContext(ctx).Model(&GroupAllowlistEntry{}).Where("chat_id = ?", chatID).Count(&n).Error
	return n > 0, err
}

func GetAdmissionRequest(ctx context.Context, db *gorm.DB, chatID int64) (*AdmissionRequest, error) {
	var r AdmissionRequest
	err := db.WithContext(ctx).Where("chat_id = ?", chatID).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func SaveAdmissionRequest(ctx context.Context, tx *gorm.DB, r *AdmissionRequest) error {
	return tx.WithContext(ctx).Save(r).Error
}

func DeleteAdmissionRequest(ctx context.Context, tx *gorm.DB, chatID int64) error {
	res := tx.WithContext(ctx).Where("chat_id = ?", chatID).Delete(&AdmissionRequest{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ReKeyChat moves allowlist entries and admission requests from a migrated group's old chat ID.
// A row already under the new ID is dropped so the one carried over from the old ID wins.
func ReKeyChat(ctx context.Context, tx *gorm.DB, oldChatID, newChatID int64) error {
	tx = tx.WithContext(ctx)
	for _, model := range []any{&GroupAllowlistEntry{}, &AdmissionRequest{}} {
		var n int64
		if err := tx.Model(model).Where("chat_id = ?", oldChatID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		if err := tx.Where("chat_id = ?", newChatID).Delete(model).Error; err != nil {
			return err
		}
		if err := tx.Model(model).Where("chat_id = ?", oldChatID).Update("chat_id", newChatID).Error; err != nil {
			return err
		}
	}
	return reKeyUserBotChats(tx, oldChatID, newChatID)
}

func reKeyUserBotChats(tx *gorm.DB, oldChatID, newChatID int64) error {
	err := tx.Where("chat_id = ? AND EXISTS (SELECT 1 FROM user_bot_chats o WHERE o.bot_id = user_bot_chats.bot_id AND o.chat_id = ? AND o.seen_at > user_bot_chats.seen_at)", newChatID, oldChatID).
		Delete(&UserBotChat{}).Error
	if err != nil {
		return err
	}
	err = tx.Where("chat_id = ? AND EXISTS (SELECT 1 FROM user_bot_chats n WHERE n.bot_id = user_bot_chats.bot_id AND n.chat_id = ?)", oldChatID, newChatID).
		Delete(&UserBotChat{}).Error
	if err != nil {
		return err
	}
	return tx.Model(&UserBotChat{}).Where("chat_id = ?", oldChatID).Update("chat_id", newChatID).Error
}
