package userbots

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

const (
	WhyNotServing        = "not_serving"
	WhyBotChanged        = "bot_changed"
	WhyEpochChanged      = "epoch_changed"
	WhyNoSource          = "no_source"
	WhyClientUnavailable = "client_unavailable"
)

const clientIdle = 10 * time.Minute

type Ref struct{ BotID, Epoch int64 }

type Resolved struct {
	Client    *telegram.Client
	OwnerTgID int64
}

type NotCurrentError struct{ Why string }

func (e *NotCurrentError) Error() string { return "service bot not current: " + e.Why }

type cachedClient struct {
	rev      int64
	client   *telegram.Client
	lastUsed time.Time
}

type clientCache struct {
	mu    sync.Mutex
	items map[int64]*cachedClient
}

func (s *Service) Resolve(ctx context.Context, groupID int64, ref Ref) (Resolved, error) {
	if ref.BotID == 0 {
		return Resolved{}, &NotCurrentError{Why: WhyNoSource}
	}
	g, err := s.o.Groups.Group(ctx, groupID)
	if errors.Is(err, store.ErrNotFound) {
		return Resolved{}, &NotCurrentError{Why: WhyNotServing}
	}
	if err != nil {
		return Resolved{}, err
	}
	st, err := s.o.Groups.ServiceState(ctx, g)
	if err != nil {
		return Resolved{}, err
	}
	switch {
	case !st.Serving:
		return Resolved{}, &NotCurrentError{Why: WhyNotServing}
	case st.BotID != ref.BotID:
		return Resolved{}, &NotCurrentError{Why: WhyBotChanged}
	case st.Epoch != ref.Epoch:
		return Resolved{}, &NotCurrentError{Why: WhyEpochChanged}
	}
	c, owner, err := s.client(ctx, ref.BotID)
	if err != nil {
		return Resolved{}, err
	}
	return Resolved{Client: c, OwnerTgID: owner}, nil
}

func (s *Service) ForBot(ctx context.Context, botID int64) (*telegram.Client, error) {
	c, _, err := s.client(ctx, botID)
	return c, err
}

func (s *Service) client(ctx context.Context, botID int64) (*telegram.Client, int64, error) {
	if botID == s.o.MainBotID {
		if s.o.Main == nil {
			return nil, 0, &NotCurrentError{Why: WhyClientUnavailable}
		}
		return s.o.Main, 0, nil
	}
	now := s.o.Clock()
	s.clients.mu.Lock()
	for id, c := range s.clients.items {
		if now.Sub(c.lastUsed) >= clientIdle {
			delete(s.clients.items, id)
		}
	}
	s.clients.mu.Unlock()

	b, err := store.GetUserBot(ctx, s.o.DB, botID)
	if errors.Is(err, store.ErrNotFound) {
		s.forget(botID)
		return nil, 0, &NotCurrentError{Why: WhyClientUnavailable}
	}
	if err != nil {
		return nil, 0, err
	}
	if b.TokenState != store.UserBotTokenOK || len(b.TokenCiphertext) == 0 {
		s.forget(botID)
		return nil, 0, &NotCurrentError{Why: WhyClientUnavailable}
	}

	s.clients.mu.Lock()
	if c := s.clients.items[botID]; c != nil && c.rev == b.TokenRev {
		c.lastUsed = now
		s.clients.mu.Unlock()
		return c.client, b.OwnerTgID, nil
	}
	s.clients.mu.Unlock()

	tok, err := s.o.Key.Open(secrets.UserBotOwner(botID), b.TokenCiphertext)
	if err != nil {
		s.o.Log.WarnContext(ctx, "open user bot token failed", "bot_id", botID, "err", err)
		return nil, 0, &NotCurrentError{Why: WhyClientUnavailable}
	}
	c, err := telegram.New(string(tok), s.o.Endpoint, s.o.HTTPClient)
	if err != nil {
		s.o.Log.WarnContext(ctx, "build user bot client failed", "bot_id", botID, "err", telegram.Redact(err.Error()))
		return nil, 0, &NotCurrentError{Why: WhyClientUnavailable}
	}
	rev := b.TokenRev
	c.OnUnauthorized(func() { s.MarkTokenInvalid(context.Background(), botID, rev) })

	s.clients.mu.Lock()
	defer s.clients.mu.Unlock()
	if cur := s.clients.items[botID]; cur != nil && cur.rev == rev {
		cur.lastUsed = now
		return cur.client, b.OwnerTgID, nil
	}
	s.clients.items[botID] = &cachedClient{rev: rev, client: c, lastUsed: now}
	return c, b.OwnerTgID, nil
}

func (s *Service) forget(botID int64) {
	s.clients.mu.Lock()
	delete(s.clients.items, botID)
	s.clients.mu.Unlock()
}
