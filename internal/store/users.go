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

func UpsertUserByTelegramID(ctx context.Context, db *gorm.DB, p Profile, at time.Time) (User, error) {
	// PostgreSQL 只存到微秒；不截断的话返回给调用方的时间和库里读回的不相等
	now := at.UTC().Truncate(time.Microsecond)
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
			LastUsedAt:   &now,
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
	u.LastUsedAt = &now
	err = db.WithContext(ctx).Model(&u).
		Select("Username", "DisplayName", "LanguageCode", "LastLoginAt", "LastUsedAt").
		Updates(&u).Error
	if err != nil {
		return User{}, err
	}
	return u, nil
}

func TouchUserLastUsed(ctx context.Context, db *gorm.DB, userID int64, at time.Time) error {
	return db.WithContext(ctx).Model(&User{}).Where("id = ?", userID).UpdateColumn("last_used_at", at.UTC()).Error
}

func GetUserDisplayNames(ctx context.Context, db *gorm.DB, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var users []User
	if err := db.WithContext(ctx).Select("telegram_id", "display_name").Where("telegram_id IN ?", ids).Find(&users).Error; err != nil {
		return nil, translate(err)
	}
	for _, u := range users {
		out[u.TelegramID] = u.DisplayName
	}
	return out, nil
}
