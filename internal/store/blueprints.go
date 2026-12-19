package store

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"
)

func GetBlueprintGroupLimit(ctx context.Context, db *gorm.DB) (int, error) {
	s, err := GetSetting(ctx, db, SettingBlueprintGroupLimit)
	if err != nil {
		return 0, translate(err)
	}
	if s == nil {
		return DefaultBlueprintGroupLimit, nil
	}
	n, err := strconv.Atoi(s.Value)
	if err != nil {
		return 0, fmt.Errorf("setting %s: %w", SettingBlueprintGroupLimit, err)
	}
	return n, nil
}

func SetBlueprintGroupLimit(ctx context.Context, tx *gorm.DB, n int, by int64, at time.Time) error {
	return translate(PutSetting(ctx, tx, SettingBlueprintGroupLimit, strconv.Itoa(n), by, at))
}
