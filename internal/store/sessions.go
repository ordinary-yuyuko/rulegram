package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

func CreateSession(ctx context.Context, db *gorm.DB, s *Session) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Omit("User").Create(s).Error
	})
}

func FindActiveSessionByTokenHash(ctx context.Context, db *gorm.DB, tokenHash []byte, now time.Time) (Session, error) {
	var s Session
	err := db.WithContext(ctx).Preload("User").
		Where("token_hash = ? AND expires_at > ?", tokenHash, now.UTC()).
		Take(&s).Error
	return s, err
}

func TouchSession(ctx context.Context, db *gorm.DB, id string, lastUsedAt, expiresAt time.Time) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Model(&Session{}).Where("id = ?", id).
			Select("LastUsedAt", "ExpiresAt").
			Updates(&Session{LastUsedAt: lastUsedAt.UTC(), ExpiresAt: expiresAt.UTC()}).Error
	})
}

func ListSessionsByUser(ctx context.Context, db *gorm.DB, userID int64) ([]Session, error) {
	var out []Session
	err := db.WithContext(ctx).Where("user_id = ?", userID).Order("last_used_at DESC").Find(&out).Error
	return out, err
}

func DeleteSession(ctx context.Context, db *gorm.DB, id string, userID int64) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ? AND user_id = ?", id, userID).Delete(&Session{})
		n = res.RowsAffected
		return res.Error
	})
	return n, err
}

func DeleteSessionsByUser(ctx context.Context, db *gorm.DB, userID int64) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("user_id = ?", userID).Delete(&Session{})
		n = res.RowsAffected
		return res.Error
	})
	return n, err
}

func DeleteSessionsByTelegramID(ctx context.Context, db *gorm.DB, telegramID int64) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		users := tx.Model(&User{}).Select("id").Where("telegram_id = ?", telegramID)
		res := tx.Where("user_id IN (?)", users).Delete(&Session{})
		n = res.RowsAffected
		return res.Error
	})
	return n, err
}

func DeleteSessionByTokenHash(ctx context.Context, db *gorm.DB, tokenHash []byte) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("token_hash = ?", tokenHash).Delete(&Session{})
		n = res.RowsAffected
		return res.Error
	})
	return n, err
}

func DeleteExpiredSessions(ctx context.Context, db *gorm.DB, now time.Time) (int64, error) {
	var n int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("expires_at < ?", now.UTC()).Delete(&Session{})
		n = res.RowsAffected
		return res.Error
	})
	return n, err
}
