package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

type Profile struct {
	TelegramID   int64
	Username     *string
	DisplayName  string
	LanguageCode *string
}

func UpsertUserByTelegramID(ctx context.Context, db *gorm.DB, p Profile) (User, error) {
	// PostgreSQL 只存到微秒；不截断的话返回给调用方的时间和库里读回的不相等
	now := time.Now().UTC().Truncate(time.Microsecond)
	var u User
	err := db.WithContext(ctx).Where("telegram_id = ?", p.TelegramID).Take(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		u = User{
			TelegramID:   p.TelegramID,
			Username:     p.Username,
			DisplayName:  p.DisplayName,
			LanguageCode: p.LanguageCode,
			FirstLoginAt: now,
			LastLoginAt:  now,
		}
		if err := db.WithContext(ctx).Create(&u).Error; err != nil {
			return User{}, err
		}
		return u, nil
	}
	if err != nil {
		return User{}, err
	}
	u.Username = p.Username
	u.DisplayName = p.DisplayName
	u.LanguageCode = p.LanguageCode
	u.LastLoginAt = now
	err = db.WithContext(ctx).Model(&u).
		Select("Username", "DisplayName", "LanguageCode", "LastLoginAt").
		Updates(&u).Error
	if err != nil {
		return User{}, err
	}
	return u, nil
}
