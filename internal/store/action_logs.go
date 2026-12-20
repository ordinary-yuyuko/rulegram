package store

import (
	"context"

	"gorm.io/gorm"
)

func InsertActionLog(ctx context.Context, db *gorm.DB, l *ActionLog) error {
	if l.Detail == "" {
		l.Detail = "{}"
	}
	return db.WithContext(ctx).Create(l).Error
}
