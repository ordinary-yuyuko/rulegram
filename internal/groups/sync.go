package groups

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"gorm.io/gorm/clause"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

var onConflictNothing = clause.OnConflict{Columns: []clause.Column{{Name: "chat_id"}}, DoNothing: true}

var (
	ErrBackedOff = errors.New("group recently failed, backing off")
	ErrTelegram  = errors.New("telegram request failed")
)

type SyncOptions struct {
	// WithChatInfo also fetches title and type with getChat; only 刷新群信息 asks for it.
	WithChatInfo bool
	// Title and Type seed the registration when a probe finds an unregistered group.
	Title string
	Type  string
}

type SyncResult struct {
	ChatID  int64
	Present bool
}

type inflight struct {
	done chan struct{}
	res  SyncResult
	err  error
}

type flights struct {
	mu sync.Mutex
	m  map[flightKey]*inflight
}

// flightKey keeps 刷新群信息 out of plain syncs: joining one would skip getChat. fresh marks
// EnsureFresh's flight, which may end without syncing, so plain syncs must not join it either.
type flightKey struct {
	id       int64
	withInfo bool
	fresh    bool
}

func (s *Service) Sync(ctx context.Context, g *store.Group, opts SyncOptions) (SyncResult, error) {
	return s.shared(ctx, flightKey{id: g.ID, withInfo: opts.WithChatInfo}, func(c context.Context) (SyncResult, error) { return s.syncChat(c, g.ChatID, opts) })
}

// SyncChat is Sync for a chat that may not be registered yet. An unregistered chat is keyed by its
// chat ID, which is negative and never collides with the positive internal IDs Sync uses.
func (s *Service) SyncChat(ctx context.Context, chatID int64, opts SyncOptions) (SyncResult, error) {
	if g, ok, err := s.GroupByChatID(ctx, chatID); err == nil && ok {
		return s.Sync(ctx, g, opts)
	}
	if opts.Type == "supergroup" {
		if g := s.findMigrated(ctx, chatID); g != nil {
			return s.Sync(ctx, g, opts)
		}
	}
	return s.shared(ctx, flightKey{id: chatID, withInfo: opts.WithChatInfo}, func(c context.Context) (SyncResult, error) { return s.syncChat(c, chatID, opts) })
}

// findMigrated looks for the basic group an unknown supergroup was upgraded from. Its migration
// messages are lost when the bot is down for more than a day, and until the sweep syncs the old ID
// the supergroup would be registered as a new group: in allowlist mode the bot would leave it, and
// its blueprints would not run. Only getChatAdministrators on the old ID tells where it went.
func (s *Service) findMigrated(ctx context.Context, chatID int64) *store.Group {
	var list []store.Group
	if err := s.o.DB.WithContext(ctx).Where("type = ? AND bot_status = ?", "group", store.BotStatusPresent).Find(&list).Error; err != nil {
		s.o.Log.WarnContext(ctx, "list basic groups failed", "chat_id", chatID, "err", err)
		return nil
	}
	for i := range list {
		if ctx.Err() != nil {
			return nil
		}
		if _, err := s.Sync(ctx, &list[i], SyncOptions{}); err != nil {
			continue
		}
		if g, ok, err := s.GroupByChatID(ctx, chatID); err == nil && ok {
			return g
		}
	}
	return nil
}

func (s *Service) shared(ctx context.Context, key flightKey, run func(context.Context) (SyncResult, error)) (SyncResult, error) {
	s.flights.mu.Lock()
	f, ok := s.flights.m[key]
	if !ok {
		f = &inflight{done: make(chan struct{})}
		s.flights.m[key] = f
		// The sync runs on the process lifetime, not on the caller's context: other callers may be
		// waiting on it, and the one who started it disconnecting must not fail them all.
		go func() {
			c, cancel := context.WithTimeout(s.o.Lifetime, s.o.SyncTimeout)
			defer cancel()
			f.res, f.err = run(c)
			s.flights.mu.Lock()
			delete(s.flights.m, key)
			s.flights.mu.Unlock()
			close(f.done)
		}()
	}
	s.flights.mu.Unlock()
	select {
	case <-f.done:
		return f.res, f.err
	case <-ctx.Done():
		return SyncResult{}, ctx.Err()
	}
}

func (s *Service) syncChat(ctx context.Context, chatID int64, opts SyncOptions) (SyncResult, error) {
	for hop := 0; ; hop++ {
		res, migrateTo, err := s.syncOnce(ctx, chatID, opts)
		if migrateTo == 0 {
			return res, err
		}
		if hop > 0 {
			return SyncResult{}, fmt.Errorf("%w: chat %d migrated again to %d", ErrTelegram, chatID, migrateTo)
		}
		if err := s.ObserveMigration(ctx, chatID, migrateTo); err != nil {
			return SyncResult{}, err
		}
		chatID = migrateTo
	}
}

func (s *Service) syncOnce(ctx context.Context, chatID int64, opts SyncOptions) (SyncResult, int64, error) {
	if wait, err := s.o.KV.Remaining(ctx, kv.GroupBackoffKey(chatID)); err != nil {
		return SyncResult{}, 0, err
	} else if wait > 0 {
		return SyncResult{}, 0, ErrBackedOff
	}
	start := s.now()
	// getChatAdministrators must come first: it is the only request that answers an old basic-group
	// ID with migrate_to_chat_id; getChat on the old ID still succeeds.
	admins, err := s.o.TG.GetChatAdministrators(ctx, chatID)
	if err != nil {
		return s.syncFailed(ctx, chatID, err)
	}
	present := false
	list := make([]store.GroupAdmin, 0, len(admins))
	for _, a := range admins {
		if a.UserID == s.o.BotID {
			present = true
		}
		if a.IsBot {
			continue
		}
		t := store.AdminTypeAdmin
		if a.Status == "creator" {
			t = store.AdminTypeOwner
		}
		ga := store.GroupAdmin{TelegramID: a.UserID, AdminType: t, DisplayName: telegram.DisplayName(a.FirstName, a.LastName)}
		if a.Username != "" {
			u := a.Username
			ga.Username = &u
		}
		list = append(list, ga)
	}
	// A public supergroup still hands out its admin list after the bot was removed, so a list
	// without the bot does not prove the bot is a member: ask about the bot itself.
	if !present {
		present, err = s.o.TG.GetMyMembership(ctx, chatID, s.o.BotID)
		if err != nil {
			if kind, _, _ := telegram.Classify(err); kind != telegram.KindGone {
				return s.syncFailed(ctx, chatID, err)
			}
			present = false
		}
	}
	obs := Observation{ChatID: chatID, Present: new(present), Source: SourceProbe}
	if present {
		obs.Type = opts.Type
		if opts.Title != "" {
			obs.Title = &opts.Title
		}
		obs.Admins, obs.HasAdmin, obs.AdminsAt = list, true, start
	}
	if opts.WithChatInfo && present {
		info, err := s.o.TG.GetChat(ctx, chatID)
		if err != nil {
			return s.syncFailed(ctx, chatID, err)
		}
		obs.Title, obs.Type = &info.Title, info.Type
	}
	if err := s.Observe(ctx, obs); err != nil {
		return SyncResult{}, 0, err
	}
	return SyncResult{ChatID: chatID, Present: present}, 0, nil
}

func (s *Service) syncFailed(ctx context.Context, chatID int64, err error) (SyncResult, int64, error) {
	kind, migrateTo, retry := telegram.Classify(err)
	switch kind {
	case telegram.KindMigrated:
		return SyncResult{}, migrateTo, nil
	case telegram.KindGone:
		if oerr := s.Observe(ctx, Observation{ChatID: chatID, Present: new(false), Source: SourceProbe}); oerr != nil {
			return SyncResult{}, 0, oerr
		}
		return SyncResult{ChatID: chatID}, 0, nil
	case telegram.KindTransient, telegram.KindRateLimited:
	}
	d := s.o.Backoff
	if kind == telegram.KindRateLimited && retry > 0 {
		d = retry
	}
	if berr := s.o.KV.SetBackoff(context.WithoutCancel(ctx), kv.GroupBackoffKey(chatID), d); berr != nil {
		s.o.Log.WarnContext(ctx, "set group backoff failed", "chat_id", chatID, "err", berr)
	}
	s.o.Log.InfoContext(ctx, "group sync failed", "chat_id", chatID, "kind", kind.String(), "err", err)
	return SyncResult{}, 0, errors.Join(ErrTelegram, err)
}

func (s *Service) Probe(ctx context.Context, chatID int64, title, typ string) {
	// Backoff is checked first so a probe that could not run anyway does not use up the 60s cooldown
	// and delay the next leave retry.
	if wait, err := s.o.KV.Remaining(ctx, kv.GroupBackoffKey(chatID)); err != nil || wait > 0 {
		return
	}
	ok, _, err := s.o.KV.TakeCooldown(ctx, kv.GroupProbeKey(chatID), s.o.ProbeCooldown)
	if err != nil {
		s.o.Log.WarnContext(ctx, "group probe cooldown failed", "chat_id", chatID, "err", err)
		return
	}
	if !ok {
		return
	}
	if _, err := s.SyncChat(ctx, chatID, SyncOptions{Title: title, Type: typ}); err != nil {
		s.o.Log.InfoContext(ctx, "group probe failed", "chat_id", chatID, "err", err)
	}
}

type Freshness struct {
	Group *store.Group
	Stale bool
	Gone  bool
}

var ErrAdminsUnavailable = errors.New("admin list unavailable")

func (s *Service) Stale(g *store.Group) bool {
	return g.AdminsSyncedAt == nil || s.now().Sub(*g.AdminsSyncedAt) > s.o.AdminRefresh
}

// EnsureFresh returns the group with an admin list no older than the refresh interval, syncing
// when needed. After a failed sync an old list stays usable up to three refresh intervals.
func (s *Service) EnsureFresh(ctx context.Context, g *store.Group) (Freshness, error) {
	if !s.Stale(g) {
		return Freshness{Group: g}, nil
	}
	_, err := s.refresh(ctx, g)
	if ctx.Err() != nil {
		return Freshness{}, ctx.Err()
	}
	if err == nil {
		ng, gerr := store.GetGroup(ctx, s.o.DB, g.ID)
		if gerr != nil {
			return Freshness{}, gerr
		}
		return Freshness{Group: ng, Gone: ng.BotStatus != store.BotStatusPresent}, nil
	}
	if g.AdminsSyncedAt != nil && s.now().Sub(*g.AdminsSyncedAt) <= 3*s.o.AdminRefresh {
		return Freshness{Group: g, Stale: true}, nil
	}
	return Freshness{}, errors.Join(ErrAdminsUnavailable, err)
}

// refresh re-reads the group inside the flight: a caller that read the stale row just before an
// earlier sync finished would otherwise start a second getChatAdministrators for the same list.
func (s *Service) refresh(ctx context.Context, g *store.Group) (SyncResult, error) {
	return s.shared(ctx, flightKey{id: g.ID, fresh: true}, func(c context.Context) (SyncResult, error) {
		ng, err := store.GetGroup(c, s.o.DB, g.ID)
		if err != nil {
			return SyncResult{}, err
		}
		if !s.Stale(ng) {
			return SyncResult{ChatID: ng.ChatID, Present: ng.BotStatus == store.BotStatusPresent}, nil
		}
		return s.Sync(c, ng, SyncOptions{})
	})
}
