package store

import "time"

type User struct {
	ID           int64     `gorm:"primaryKey;autoIncrement"`
	TelegramID   int64     `gorm:"not null;uniqueIndex"`
	Username     *string   `gorm:"size:64"`
	DisplayName  string    `gorm:"size:256;not null"`
	LanguageCode *string   `gorm:"size:16"`
	FirstLoginAt time.Time `gorm:"not null"`
	LastLoginAt  time.Time `gorm:"not null"`
	CreatedAt    time.Time `gorm:"not null"`
	UpdatedAt    time.Time `gorm:"not null"`
}

type Session struct {
	ID         string    `gorm:"primaryKey;size:22"`
	TokenHash  []byte    `gorm:"size:32;not null;uniqueIndex"`
	UserID     int64     `gorm:"not null;index"`
	User       User      `gorm:"constraint:OnDelete:CASCADE"`
	CreatedAt  time.Time `gorm:"not null"`
	LastUsedAt time.Time `gorm:"not null"`
	ExpiresAt  time.Time `gorm:"not null;index"`
	IP         string    `gorm:"size:45;not null"`
	UserAgent  string    `gorm:"size:512;not null"`
	Browser    string    `gorm:"size:64;not null"`
}
