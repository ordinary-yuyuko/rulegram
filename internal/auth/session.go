package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/clientinfo"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	SessionTTL     = 30 * 24 * time.Hour
	touchInterval  = time.Minute
	tokenBytes     = 32
	sessionIDBytes = 16
)

var ErrUnauthenticated = errors.New("unauthenticated")

type Session = store.Session

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Service) IssueSession(ctx context.Context, tx *gorm.DB, userID int64, info clientinfo.Info) (string, Session, error) {
	if tx == nil {
		tx = s.db
	}
	token := base64.RawURLEncoding.EncodeToString(s.random.Bytes(tokenBytes))
	now := s.clock.Now().UTC()
	ip := ""
	if info.IP.IsValid() {
		ip = info.IP.String()
	}
	sess := Session{
		ID:         base64.RawURLEncoding.EncodeToString(s.random.Bytes(sessionIDBytes)),
		TokenHash:  hashToken(token),
		UserID:     userID,
		CreatedAt:  now,
		LastUsedAt: now,
		ExpiresAt:  now.Add(SessionTTL),
		IP:         ip,
		UserAgent:  clientinfo.TruncateUserAgent(info.UserAgent),
		Browser:    info.Browser,
	}
	if err := store.CreateSession(ctx, tx, &sess); err != nil {
		return "", Session{}, err
	}
	return token, sess, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (Current, bool, error) {
	if token == "" {
		return Current{}, false, ErrUnauthenticated
	}
	now := s.clock.Now().UTC()
	sess, err := store.FindActiveSessionByTokenHash(ctx, s.db, hashToken(token), now)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Current{}, false, ErrUnauthenticated
	}
	if err != nil {
		return Current{}, false, err
	}
	cur := Current{User: sess.User, SessionID: sess.ID}
	if now.Sub(sess.LastUsedAt) <= touchInterval {
		return cur, false, nil
	}
	if err := store.TouchSession(ctx, s.db, sess.ID, now, now.Add(SessionTTL)); err != nil {
		return Current{}, false, err
	}
	if err := store.TouchUserLastUsed(ctx, s.db, sess.UserID, now); err != nil {
		return Current{}, false, err
	}
	return cur, true, nil
}

func (s *Service) Logout(ctx context.Context) error {
	cur, ok := CurrentFrom(ctx)
	if !ok {
		return ErrUnauthenticated
	}
	_, err := store.DeleteSession(ctx, s.db, cur.SessionID, cur.User.ID)
	return err
}

var ErrNotFound = errors.New("not found")

type SessionView struct {
	ID         string
	Browser    string
	IP         string
	CreatedAt  time.Time
	LastUsedAt time.Time
	Current    bool
}

func (s *Service) ListMySessions(ctx context.Context) ([]SessionView, error) {
	cur, ok := CurrentFrom(ctx)
	if !ok {
		return nil, ErrUnauthenticated
	}
	rows, err := store.ListSessionsByUser(ctx, s.db, cur.User.ID)
	if err != nil {
		return nil, err
	}
	out := make([]SessionView, 0, len(rows))
	for _, r := range rows {
		out = append(out, SessionView{
			ID:         r.ID,
			Browser:    r.Browser,
			IP:         r.IP,
			CreatedAt:  r.CreatedAt.UTC(),
			LastUsedAt: r.LastUsedAt.UTC(),
			Current:    r.ID == cur.SessionID,
		})
	}
	return out, nil
}

func (s *Service) RevokeMySession(ctx context.Context, id string) (bool, error) {
	cur, ok := CurrentFrom(ctx)
	if !ok {
		return false, ErrUnauthenticated
	}
	n, err := store.DeleteSession(ctx, s.db, id, cur.User.ID)
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, ErrNotFound
	}
	return id == cur.SessionID, nil
}

func (s *Service) RevokeAllSessionsByTelegramID(ctx context.Context, telegramID int64) (int64, error) {
	return store.DeleteSessionsByTelegramID(ctx, s.db, telegramID)
}

func (s *Service) RevokeAllMySessions(ctx context.Context) error {
	cur, ok := CurrentFrom(ctx)
	if !ok {
		return ErrUnauthenticated
	}
	_, err := store.DeleteSessionsByUser(ctx, s.db, cur.User.ID)
	return err
}
