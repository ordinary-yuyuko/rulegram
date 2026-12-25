package auth_test

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/clientinfo"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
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
	u, err := store.UpsertUserByTelegramID(context.Background(), db, store.Profile{TelegramID: 7, DisplayName: "Seven"}, time.Now())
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

func TestMySessions(t *testing.T) {
	ctx := context.Background()
	svc, db, clk, u := newTestService(t)
	other, err := store.UpsertUserByTelegramID(ctx, db, store.Profile{TelegramID: 8, DisplayName: "Eight"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListMySessions(ctx); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("no session: %v", err)
	}
	_, a, err := svc.IssueSession(ctx, nil, u.ID, testInfo)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Hour)
	tokB, b, err := svc.IssueSession(ctx, nil, u.ID, testInfo)
	if err != nil {
		t.Fatal(err)
	}
	_, o, err := svc.IssueSession(ctx, nil, other.ID, testInfo)
	if err != nil {
		t.Fatal(err)
	}
	actx := auth.WithCurrent(ctx, auth.Current{User: u, SessionID: a.ID})

	list, err := svc.ListMySessions(actx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != b.ID || list[0].Current || list[1].ID != a.ID || !list[1].Current {
		t.Fatalf("list %+v", list)
	}
	if list[1].IP != "203.0.113.7" || list[1].Browser != "Chrome · Windows" {
		t.Fatalf("view %+v", list[1])
	}

	if _, err := svc.RevokeMySession(actx, o.ID); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("other's session: %v", err)
	}
	if _, err := svc.RevokeMySession(actx, "missing"); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if was, err := svc.RevokeMySession(actx, b.ID); err != nil || was {
		t.Fatalf("revoke b: %v %v", was, err)
	}
	if _, _, err := svc.Authenticate(ctx, tokB); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("b after revoke: %v", err)
	}
	if was, err := svc.RevokeMySession(actx, a.ID); err != nil || !was {
		t.Fatalf("revoke current: %v %v", was, err)
	}

	_, c, _ := svc.IssueSession(ctx, nil, u.ID, testInfo)
	_, _, _ = svc.IssueSession(ctx, nil, u.ID, testInfo)
	cctx := auth.WithCurrent(ctx, auth.Current{User: u, SessionID: c.ID})
	if err := svc.RevokeAllMySessions(cctx); err != nil {
		t.Fatal(err)
	}
	if list, err := svc.ListMySessions(cctx); err != nil || len(list) != 0 {
		t.Fatalf("after revoke all: %+v %v", list, err)
	}
	loadSession(t, db, o.ID)
}
