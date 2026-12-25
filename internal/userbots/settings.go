package userbots

import (
	"context"
	"strconv"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	SettingRegisterPerMinute = "user_bots.register_per_minute"
	SettingRegisterPerDay    = "user_bots.register_per_day"
	SettingTotalLimit        = "user_bots.total_limit"
	SettingPerUserLimit      = "user_bots.per_user_limit"
	SettingRecycleDays       = "user_bots.recycle_days"
)

type Settings struct {
	RegisterPerMinute int
	RegisterPerDay    int
	TotalLimit        int
	PerUserLimit      int
	RecycleDays       int
}

func DefaultSettings() Settings {
	return Settings{RegisterPerMinute: 2, RegisterPerDay: 10, TotalLimit: 200, PerUserLimit: 2, RecycleDays: 30}
}

type settingField struct {
	key      string
	field    string
	min, max int
	get      func(*Settings) *int
}

var settingFields = []settingField{
	{SettingRegisterPerMinute, "register_per_minute", 1, 60, func(s *Settings) *int { return &s.RegisterPerMinute }},
	{SettingRegisterPerDay, "register_per_day", 1, 1000, func(s *Settings) *int { return &s.RegisterPerDay }},
	{SettingTotalLimit, "total_limit", 1, 500, func(s *Settings) *int { return &s.TotalLimit }},
	{SettingPerUserLimit, "per_user_limit", 1, 100, func(s *Settings) *int { return &s.PerUserLimit }},
	{SettingRecycleDays, "recycle_days", 7, 365, func(s *Settings) *int { return &s.RecycleDays }},
}

func (f settingField) valid(v int) bool {
	return v >= f.min && v <= f.max || f.key == SettingRecycleDays && v == 0
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	return loadSettings(ctx, s.o.DB)
}

func loadSettings(ctx context.Context, db *gorm.DB) (Settings, error) {
	keys := make([]string, len(settingFields))
	for i, f := range settingFields {
		keys[i] = f.key
	}
	raw, err := store.GetSettings(ctx, db, keys...)
	if err != nil {
		return Settings{}, err
	}
	out := DefaultSettings()
	for _, f := range settingFields {
		if v, err := strconv.Atoi(raw[f.key]); err == nil && f.valid(v) {
			*f.get(&out) = v
		}
	}
	return out, nil
}

func (s *Service) SetSettings(ctx context.Context, by int64, v Settings) error {
	for _, f := range settingFields {
		if !f.valid(*f.get(&v)) {
			return &InputError{Field: f.field, Code: "out_of_range"}
		}
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, f := range settingFields {
			if err := store.PutSetting(ctx, tx, f.key, strconv.Itoa(*f.get(&v)), by, s.now()); err != nil {
				return err
			}
		}
		return nil
	})
}
