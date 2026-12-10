package model

import (
	"time"
)

type ApiToken struct {
	ID         string `gorm:"primaryKey"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
	RevokedAt  *time.Time
	UserId     string
	Name       string
	TokenHash  string
	TokenHint  string
	ExpiresAt  time.Time
	LastUsedAt *time.Time
}
