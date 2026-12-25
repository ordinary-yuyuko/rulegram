package access

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

var (
	ErrConflict = errors.New("conflict")
	ErrInvalid  = errors.New("invalid")
)

type Enforcer interface {
	EnforceRemoved(ctx context.Context, chatID int64)
}

type Options struct {
	DB       *gorm.DB
	Clock    func() time.Time
	Enforcer Enforcer
	// Background runs work that must outlive the request, such as leaving a group after it is removed.
	Background func(func())
}

type Service struct {
	o Options
}

func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.Background == nil {
		o.Background = func(f func()) { go f() }
	}
	return &Service{o: o}
}

// SetEnforcer breaks the construction cycle: groups is built after access but enforces its removals.
func (s *Service) SetEnforcer(e Enforcer) { s.o.Enforcer = e }

func (s *Service) now() time.Time { return s.o.Clock().UTC().Truncate(time.Microsecond) }

func (s *Service) Mode(ctx context.Context) (store.InstanceSetting, error) {
	return store.GetAccessMode(ctx, s.o.DB)
}

// SetMode switches 实例准入模式. Switching to allowlist mode adds every group the bot is in, so
// nothing already in use is cut off; it locks the mode row so no join can slip in between.
func (s *Service) SetMode(ctx context.Context, mode string, by int64) (added int, err error) {
	if mode != store.AccessModeOpen && mode != store.AccessModeAllowlist {
		return 0, ErrInvalid
	}
	now := s.now()
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		cur, err := store.LockAccessMode(ctx, tx)
		if err != nil {
			return err
		}
		if cur == mode {
			return nil
		}
		if err := store.SetAccessMode(ctx, tx, mode, by, now); err != nil {
			return err
		}
		if mode != store.AccessModeAllowlist {
			return nil
		}
		var present []store.Group
		if err := tx.Where("bot_status = ?", store.BotStatusPresent).Find(&present).Error; err != nil {
			return err
		}
		for _, g := range present {
			title := g.Title
			e := &store.GroupAllowlistEntry{ChatID: g.ChatID, Title: &title, Source: store.AllowlistSourceModeSwitch, CreatedBy: by, CreatedAt: now}
			err := store.CreateAllowlistEntry(ctx, tx, e)
			if errors.Is(err, store.ErrDuplicate) {
				continue
			}
			if err != nil {
				return err
			}
			added++
		}
		return nil
	})
	return added, err
}

type AllowlistItem struct {
	store.GroupAllowlistEntry

	GroupID        *int64
	GroupBotStatus *string
	CreatorName    *string
}

type TimeKey struct {
	At     time.Time `json:"t"`
	ChatID int64     `json:"c"`
}

func (s *Service) ListAllowlist(ctx context.Context, after *TimeKey, limit int) ([]AllowlistItem, bool, error) {
	q := s.o.DB.WithContext(ctx).Table("group_allowlist").
		Select("group_allowlist.*, groups.id AS group_id, groups.bot_status AS group_bot_status, users.display_name AS creator_name").
		Joins("LEFT JOIN groups ON groups.chat_id = group_allowlist.chat_id").
		Joins("LEFT JOIN users ON users.telegram_id = group_allowlist.created_by")
	if after != nil {
		q = q.Where("group_allowlist.created_at < ? OR (group_allowlist.created_at = ? AND group_allowlist.chat_id < ?)", after.At, after.At, after.ChatID)
	}
	var out []AllowlistItem
	if err := q.Order("group_allowlist.created_at DESC, group_allowlist.chat_id DESC").Limit(limit + 1).Scan(&out).Error; err != nil {
		return nil, false, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, nil
}

func (s *Service) AllowlistItem(ctx context.Context, chatID int64) (AllowlistItem, error) {
	var out []AllowlistItem
	err := s.o.DB.WithContext(ctx).Table("group_allowlist").
		Select("group_allowlist.*, groups.id AS group_id, groups.bot_status AS group_bot_status, users.display_name AS creator_name").
		Joins("LEFT JOIN groups ON groups.chat_id = group_allowlist.chat_id").
		Joins("LEFT JOIN users ON users.telegram_id = group_allowlist.created_by").
		Where("group_allowlist.chat_id = ?", chatID).Scan(&out).Error
	if err != nil {
		return AllowlistItem{}, err
	}
	if len(out) == 0 {
		return AllowlistItem{}, store.ErrNotFound
	}
	return out[0], nil
}

// AddAllowlist is 直接填群 ID. A pending or rejected request for the group is dropped with it.
func (s *Service) AddAllowlist(ctx context.Context, chatID, by int64) error {
	if chatID >= 0 {
		return ErrInvalid
	}
	now := s.now()
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var title *string
		if g, err := store.GetGroupByChatID(ctx, tx, chatID); err == nil {
			t := g.Title
			title = &t
		}
		if err := store.CreateAllowlistEntry(ctx, tx, &store.GroupAllowlistEntry{ChatID: chatID, Title: title, Source: store.AllowlistSourceManual, CreatedBy: by, CreatedAt: now}); err != nil {
			return err
		}
		if err := store.DeleteAdmissionRequest(ctx, tx, chatID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		return nil
	})
}

func (s *Service) RemoveAllowlist(ctx context.Context, chatID, by int64) error {
	var mode string
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		st, err := store.GetAccessMode(ctx, tx)
		if err != nil {
			return err
		}
		mode = st.Value
		return store.DeleteAllowlistEntry(ctx, tx, chatID)
	})
	if err != nil {
		return err
	}
	if mode == store.AccessModeAllowlist && s.o.Enforcer != nil {
		e := s.o.Enforcer
		bg := context.WithoutCancel(ctx)
		s.o.Background(func() { e.EnforceRemoved(bg, chatID) })
	}
	return nil
}

func (s *Service) ListRequests(ctx context.Context, status string, after *TimeKey, limit int) ([]store.AdmissionRequest, bool, error) {
	if status != store.AdmissionPending && status != store.AdmissionRejected {
		return nil, false, ErrInvalid
	}
	q := s.o.DB.WithContext(ctx).Where("status = ?", status)
	if after != nil {
		q = q.Where("last_seen_at < ? OR (last_seen_at = ? AND chat_id < ?)", after.At, after.At, after.ChatID)
	}
	var out []store.AdmissionRequest
	if err := q.Order("last_seen_at DESC, chat_id DESC").Limit(limit + 1).Find(&out).Error; err != nil {
		return nil, false, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, nil
}

// Approve turns a pending request into an allowlist entry. A rejected one must be restored first,
// so a rejection is never undone by a stray click on an old list.
func (s *Service) Approve(ctx context.Context, chatID, by int64) error {
	now := s.now()
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := store.GetAdmissionRequest(ctx, tx, chatID)
		if err != nil {
			return err
		}
		if r.Status != store.AdmissionPending {
			return ErrConflict
		}
		if err := store.DeleteAdmissionRequest(ctx, tx, chatID); err != nil {
			return err
		}
		title := r.Title
		err = store.CreateAllowlistEntry(ctx, tx, &store.GroupAllowlistEntry{ChatID: chatID, Title: &title, Source: store.AllowlistSourceApproved, CreatedBy: by, CreatedAt: now})
		if errors.Is(err, store.ErrDuplicate) {
			return nil
		}
		return err
	})
}

func (s *Service) Reject(ctx context.Context, chatID, by int64) error {
	return s.decide(ctx, chatID, by, store.AdmissionPending, store.AdmissionRejected)
}

func (s *Service) Restore(ctx context.Context, chatID, by int64) error {
	return s.decide(ctx, chatID, by, store.AdmissionRejected, store.AdmissionPending)
}

func (s *Service) decide(ctx context.Context, chatID, by int64, from, to string) error {
	now := s.now()
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := store.GetAdmissionRequest(ctx, tx, chatID)
		if err != nil {
			return err
		}
		if r.Status == to {
			return nil
		}
		if r.Status != from {
			return ErrConflict
		}
		return tx.Model(&store.AdmissionRequest{}).Where("chat_id = ?", chatID).
			Select("Status", "DecidedBy", "DecidedAt").
			Updates(&store.AdmissionRequest{Status: to, DecidedBy: &by, DecidedAt: &now}).Error
	})
}

// DisplayName is the web display name of a Root, nil when that Root never logged in.
func (s *Service) DisplayName(ctx context.Context, telegramID int64) *string {
	var u store.User
	if err := s.o.DB.WithContext(ctx).Where("telegram_id = ?", telegramID).Take(&u).Error; err != nil {
		return nil
	}
	return &u.DisplayName
}

type ModePreview struct {
	AddedToAllowlist  int64
	InstanceBotGroups int64
}

func (s *Service) PreviewMode(ctx context.Context, mode string) (ModePreview, error) {
	if mode != store.AccessModeOpen && mode != store.AccessModeAllowlist {
		return ModePreview{}, ErrInvalid
	}
	cur, err := store.GetAccessMode(ctx, s.o.DB)
	if err != nil {
		return ModePreview{}, err
	}
	if mode != store.AccessModeAllowlist || cur.Value == mode {
		return ModePreview{}, nil
	}
	var p ModePreview
	err = s.o.DB.WithContext(ctx).Model(&store.Group{}).
		Where("bot_status = ? AND chat_id NOT IN (SELECT chat_id FROM group_allowlist)", store.BotStatusPresent).
		Count(&p.AddedToAllowlist).Error
	if err != nil {
		return ModePreview{}, err
	}
	p.InstanceBotGroups, err = store.CountImplicitInstanceBotGroups(ctx, s.o.DB)
	return p, err
}
