package auth_test

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/auth"
	"github.com/ordinary-yuyuko/rulegram/internal/clientinfo"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

type fakeRandom struct{ seq byte }

func (r *fakeRandom) Bytes(n int) []byte {
	r.seq++
	return bytes.Repeat([]byte{r.seq}, n)
}

func (r *fakeRandom) Intn(n int) int { return 0 }

func newTestService(t *testing.T) (*auth.Service, *gorm.DB, *fakeClock, store.User) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	u, err := store.UpsertUserByTelegramID(context.Background(), db, store.Profile{TelegramID: 7, DisplayName: "Seven"})
	if err != nil {
		t.Fatal(err)
	}
	clk := &fakeClock{now: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)}
	svc := auth.NewService(auth.Options{DB: db, Clock: clk, Random: &fakeRandom{}, RootIDs: []int64{7}})
	return svc, db, clk, u
}

var testInfo = clientinfo.Info{IP: netip.MustParseAddr("203.0.113.7"), UserAgent: "ua", Browser: "Chrome · Windows"}

func TestIssueAndAuthenticate(t *testing.T) {
	ctx := context.Background()
	svc, _, _, u := newTestService(t)

	token, sess, err := svc.IssueSession(ctx, nil, u.ID, testInfo)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 43 || len(sess.ID) != 22 {
		t.Fatalf("token len %d, id len %d", len(token), len(sess.ID))
	}
	if bytes.Equal(sess.TokenHash, []byte(token)) || len(sess.TokenHash) != 32 {
		t.Fatalf("token hash must be sha256, not the token")
	}
	cur, refresh, err := svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if refresh || cur.SessionID != sess.ID || cur.User.TelegramID != 7 {
		t.Fatalf("got %+v refresh=%v", cur, refresh)
	}
	if _, _, err := svc.Authenticate(ctx, "bogus"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("bogus token: %v", err)
	}
	if !svc.IsRoot(7) || svc.IsRoot(8) {
		t.Fatal("IsRoot")
	}
}

func TestSessionExpiry(t *testing.T) {
	ctx := context.Background()
	svc, _, clk, u := newTestService(t)
	token, _, err := svc.IssueSession(ctx, nil, u.ID, testInfo)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(auth.SessionTTL + time.Second)
	if _, _, err := svc.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("expired session: %v", err)
	}
}

func TestSlidingRenewal(t *testing.T) {
	ctx := context.Background()
	svc, db, clk, u := newTestService(t)
	token, sess, err := svc.IssueSession(ctx, nil, u.ID, testInfo)
	if err != nil {
		t.Fatal(err)
	}

	clk.Advance(30 * time.Second)
	if _, refresh, err := svc.Authenticate(ctx, token); err != nil || refresh {
		t.Fatalf("within 1 minute: refresh=%v err=%v", refresh, err)
	}
	got := loadSession(t, db, sess.ID)
	if !got.LastUsedAt.Equal(sess.LastUsedAt) {
		t.Fatalf("throttled touch still wrote last_used_at")
	}

	clk.Advance(61 * time.Second)
	if _, refresh, err := svc.Authenticate(ctx, token); err != nil || !refresh {
		t.Fatalf("after 1 minute: refresh=%v err=%v", refresh, err)
	}
	got = loadSession(t, db, sess.ID)
	if !got.LastUsedAt.Equal(clk.now) || !got.ExpiresAt.Equal(clk.now.Add(auth.SessionTTL)) {
		t.Fatalf("not renewed: %+v", got)
	}

	clk.Advance(auth.SessionTTL - time.Hour)
	if _, refresh, err := svc.Authenticate(ctx, token); err != nil || !refresh {
		t.Fatalf("past original expiry: refresh=%v err=%v", refresh, err)
	}
}

func loadSession(t *testing.T, db *gorm.DB, id string) store.Session {
	t.Helper()
	var s store.Session
	if err := db.Where("id = ?", id).Take(&s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLogout(t *testing.T) {
	ctx := context.Background()
	svc, _, _, u := newTestService(t)
	if err := svc.Logout(ctx); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("no session: %v", err)
	}
	token, sess, err := svc.IssueSession(ctx, nil, u.ID, testInfo)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Logout(auth.WithCurrent(ctx, auth.Current{User: u, SessionID: sess.ID})); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("after logout: %v", err)
	}
}
