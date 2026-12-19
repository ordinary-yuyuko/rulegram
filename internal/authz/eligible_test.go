package authz_test

import (
	"context"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/authz"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
)

const user = 50

func eligible(t *testing.T, e *env, id int64, atLogin bool) authz.Eligibility {
	t.Helper()
	r, err := e.authz.Eligible(context.Background(), id, atLogin)
	if err != nil {
		t.Fatalf("Eligible: %v", err)
	}
	return r
}

func userMember() telegram.ChatMember {
	return telegram.ChatMember{UserID: user, Status: "administrator", FirstName: "U"}
}

func TestEligibleOpenModeAndRoot(t *testing.T) {
	e := newEnv(t)
	if got := eligible(t, e, user, true); got != authz.Yes {
		t.Fatalf("open mode: %v", got)
	}
	e.setMode(t, store.AccessModeAllowlist)
	if got := eligible(t, e, rootID, false); got != authz.Yes {
		t.Fatalf("root: %v", got)
	}
	if got := eligible(t, e, user, false); got != authz.No {
		t.Fatalf("nobody's groups: %v", got)
	}
}

func TestEligibleFreshCandidate(t *testing.T) {
	e := newEnv(t)
	e.setMode(t, store.AccessModeAllowlist)
	e.seed(t, -1, store.BotStatusPresent, 2*refresh, adminOf(user))
	e.allow(t, -1)
	e.seed(t, -2, store.BotStatusPresent, time.Minute, adminOf(user))
	e.allow(t, -2)
	if got := eligible(t, e, user, false); got != authz.Yes {
		t.Fatalf("got %v", got)
	}
	if e.tg.count(-1) != 0 {
		t.Fatal("a fresh candidate is enough; nothing should be refreshed")
	}
}

func TestEligibleNotCandidates(t *testing.T) {
	e := newEnv(t)
	e.setMode(t, store.AccessModeAllowlist)
	e.seed(t, -1, store.BotStatusPresent, time.Minute, ownerOf(user)) // not allowlisted
	e.seed(t, -2, store.BotStatusLeft, time.Minute, ownerOf(user))
	e.allow(t, -2)
	if got := eligible(t, e, user, true); got != authz.No {
		t.Fatalf("got %v", got)
	}
}

func TestEligibleRefreshedCandidate(t *testing.T) {
	e := newEnv(t)
	e.setMode(t, store.AccessModeAllowlist)
	e.seed(t, -1, store.BotStatusPresent, refresh+time.Second, adminOf(user))
	e.allow(t, -1)
	e.tg.set(-1, nil, userMember())
	if got := eligible(t, e, user, false); got != authz.Yes || e.tg.count(-1) != 1 {
		t.Fatalf("still in list after refresh: %v", got)
	}

	e.seed(t, -2, store.BotStatusPresent, refresh+time.Second, adminOf(user+1))
	e.allow(t, -2)
	e.tg.set(-2, nil)
	if got := eligible(t, e, user+1, false); got != authz.No {
		t.Fatalf("removed by refresh: %v", got)
	}
}

func TestEligibleLoginRefresh(t *testing.T) {
	e := newEnv(t)
	e.setMode(t, store.AccessModeAllowlist)
	e.seed(t, -1, store.BotStatusPresent, refresh+time.Second, ownerOf(ownerA))
	e.allow(t, -1)
	e.tg.set(-1, nil, userMember())
	if got := eligible(t, e, user, false); got != authz.No || e.tg.count(-1) != 0 {
		t.Fatalf("per-request check must not refresh non-candidates: %v", got)
	}
	if got := eligible(t, e, user, true); got != authz.Yes || e.tg.count(-1) != 1 {
		t.Fatalf("login refresh: %v", got)
	}
}

func TestEligibleLoginBudget(t *testing.T) {
	e := newEnv(t, func(o *authz.Options) { o.LoginRefreshBudget = 50 * time.Millisecond })
	e.setMode(t, store.AccessModeAllowlist)
	e.seed(t, -1, store.BotStatusPresent, refresh+time.Second, ownerOf(ownerA))
	e.allow(t, -1)
	e.tg.set(-1, nil, userMember())
	block := make(chan struct{})
	e.tg.mu.Lock()
	e.tg.block = block
	e.tg.mu.Unlock()
	t.Cleanup(func() { close(block) })
	start := time.Now()
	if got := eligible(t, e, user, true); got != authz.No {
		t.Fatalf("budget exhausted must judge by the old lists: %v", got)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("login refresh ignored its budget: %v", d)
	}
}

func TestEligibleUnknown(t *testing.T) {
	e := newEnv(t)
	e.setMode(t, store.AccessModeAllowlist)
	e.seed(t, -1, store.BotStatusPresent, 3*refresh+time.Second, adminOf(user))
	e.allow(t, -1)
	e.tg.set(-1, errNetwork)
	for _, atLogin := range []bool{false, true} {
		if got := eligible(t, e, user, atLogin); got != authz.Unknown {
			t.Fatalf("atLogin=%v: %v", atLogin, got)
		}
	}

	e.seed(t, -2, store.BotStatusPresent, 2*refresh, adminOf(user+1))
	e.allow(t, -2)
	e.tg.set(-2, errNetwork)
	if got := eligible(t, e, user+1, false); got != authz.Yes {
		t.Fatalf("old list within 3 refresh intervals is usable: %v", got)
	}

	if got := eligible(t, e, user+2, false); got != authz.No {
		t.Fatalf("unrelated user per request: %v", got)
	}
	if got := eligible(t, e, user+2, true); got != authz.Unknown {
		t.Fatalf("unrelated user at login with an unavailable list: %v", got)
	}
}
