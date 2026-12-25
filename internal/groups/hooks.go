package groups

import (
	"context"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

type Notice interface {
	Send(ctx context.Context)
}

type AdminsHook interface {
	AdminsReplaced(ctx context.Context, tx *gorm.DB, g *store.Group, admins []store.GroupAdmin) ([]Notice, error)
}

func (s *Service) SetAdminsHook(h AdminsHook) { s.adminsHook = h }
