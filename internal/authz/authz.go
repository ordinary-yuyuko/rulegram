package authz

import (
	"context"
	"errors"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("forbidden")
	ErrUnknown   = errors.New("admin list unavailable")
)

type Caller struct {
	TelegramID int64
	IsRoot     bool
}

type Grant struct {
	Group     *store.Group
	AdminType string
	SyncedAt  *time.Time
	Stale     bool
}

// RootOnly allows Root everything and hides every other operation; it stands in until the
// admin-list rules are wired.
type RootOnly struct{}

func (RootOnly) Authorize(_ context.Context, c Caller, _ string, _ string) (Grant, error) {
	if c.IsRoot {
		return Grant{}, nil
	}
	return Grant{}, ErrNotFound
}
