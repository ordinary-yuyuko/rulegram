package kv_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
)

func newStore(t *testing.T) (*kv.Store, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	return kv.NewStore(c), mr
}

const (
	reqID  = "req1"
	link   = "linkhash"
	bhash  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	userA  = int64(100)
	userB  = int64(200)
	chatA  = int64(1000)
	chatB  = int64(2000)
	digits = "47"
)

func create(t *testing.T, s *kv.Store) {
	t.Helper()
	err := s.CreateLogin(context.Background(), kv.NewLogin{
		ID: reqID, LinkHash: link, BrowserHash: bhash, Digits: 47, Decoys: [2]int{12, 88},
		IP: "203.0.113.7", Browser: "Chrome · Windows", UserAgent: "ua", CreatedAt: time.Unix(1, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, s *kv.Store, tg, chat int64) kv.OpenOutcome {
	t.Helper()
	out, err := s.OpenLogin(context.Background(), reqID, tg, chat, "zh")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func choose(t *testing.T, s *kv.Store, tg int64, choice string) (kv.ChooseStatus, string) {
	t.Helper()
	st, cur, err := s.ChooseLogin(context.Background(), reqID, kv.Confirmer{TelegramID: tg, Username: "a", DisplayName: "A", Lang: "zh"}, choice, true)
	if err != nil {
		t.Fatal(err)
	}
	return st, cur
}

func poll(t *testing.T, s *kv.Store, h string) (kv.PollStatus, kv.Snapshot) {
	t.Helper()
	st, snap, err := s.PollLogin(context.Background(), reqID, h)
	if err != nil {
		t.Fatal(err)
	}
	return st, snap
}

func TestLoginHappyPath(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	create(t, s)

	if !mr.Exists(kv.LoginKey(reqID)) || !mr.Exists(kv.LoginLinkKey(link)) {
		t.Fatal("hash or link index missing")
	}
	if ttl := mr.TTL(kv.LoginKey(reqID)); ttl != 300*time.Second {
		t.Fatalf("hash ttl %v", ttl)
	}
	if ttl := mr.TTL(kv.LoginLinkKey(link)); ttl != 300*time.Second {
		t.Fatalf("link ttl %v", ttl)
	}
	if id, err := s.LookupLink(ctx, link); err != nil || id != reqID {
		t.Fatalf("lookup %q %v", id, err)
	}
	if id, err := s.LookupLink(ctx, "nope"); err != nil || id != "" {
		t.Fatalf("lookup unknown %q %v", id, err)
	}

	out := open(t, s, userA, chatA)
	if out.Status != kv.OpenNew || out.Digits != 47 || out.Decoys != [2]int{12, 88} || out.IP != "203.0.113.7" {
		t.Fatalf("open: %+v", out)
	}
	if got := mr.HGet(kv.LoginKey(reqID), "locked_tg_id"); got != "100" {
		t.Fatalf("not locked: %q", got)
	}
	if err := s.SetLoginMessage(ctx, reqID, chatA, 55, "zh"); err != nil {
		t.Fatal(err)
	}
	if out := open(t, s, userA, chatA); out.Status != kv.OpenSame || out.Prev != (kv.MessageRef{ChatID: chatA, MessageID: 55, Lang: "zh"}) {
		t.Fatalf("reopen: %+v", out)
	}

	if st, _ := poll(t, s, bhash); st != kv.PollPending {
		t.Fatalf("poll pending: %v", st)
	}
	if st, _ := choose(t, s, userA, digits); st != kv.ChooseConfirmed {
		t.Fatalf("choose: %v", st)
	}
	st, snap := poll(t, s, bhash)
	if st != kv.PollConfirmed || snap.TelegramID != userA || snap.DisplayName != "A" || snap.IP != "203.0.113.7" || snap.UserAgent != "ua" {
		t.Fatalf("poll confirmed: %v %+v", st, snap)
	}
	if st, _ := poll(t, s, bhash); st != kv.PollExpired {
		t.Fatalf("second poll: %v", st)
	}
	if err := s.RevertLogin(ctx, reqID); err != nil {
		t.Fatal(err)
	}
	if got := mr.HGet(kv.LoginKey(reqID), "status"); got != "confirmed" {
		t.Fatalf("revert: %q", got)
	}
	if st, _ := poll(t, s, bhash); st != kv.PollConfirmed {
		t.Fatalf("poll after revert: %v", st)
	}
}

func TestLoginConflict(t *testing.T) {
	s, mr := newStore(t)
	create(t, s)
	open(t, s, userA, chatA)
	_ = s.SetLoginMessage(context.Background(), reqID, chatA, 55, "en")
	out := open(t, s, userB, chatB)
	if out.Status != kv.OpenConflict || out.Prev != (kv.MessageRef{ChatID: chatA, MessageID: 55, Lang: "en"}) {
		t.Fatalf("conflict: %+v", out)
	}
	if mr.HGet(kv.LoginKey(reqID), "status") != "cancelled" {
		t.Fatal("not cancelled")
	}
	if st, _ := choose(t, s, userA, digits); st != kv.ChooseInvalid {
		t.Fatalf("A after conflict: %v", st)
	}
	if out := open(t, s, userA, chatA); out.Status != kv.OpenInvalid {
		t.Fatalf("open cancelled: %v", out.Status)
	}
	if st, _ := poll(t, s, bhash); st != kv.PollCancelled {
		t.Fatalf("poll: %v", st)
	}
}

func TestLoginNotOwner(t *testing.T) {
	s, _ := newStore(t)
	create(t, s)
	if st, _ := choose(t, s, userA, digits); st != kv.ChooseNotOwner {
		t.Fatalf("unlocked: %v", st)
	}
	open(t, s, userA, chatA)
	if st, _ := choose(t, s, userB, digits); st != kv.ChooseNotOwner {
		t.Fatalf("other account: %v", st)
	}
	if st, _ := choose(t, s, userA, digits); st != kv.ChooseConfirmed {
		t.Fatalf("owner still can confirm: %v", st)
	}
}

func TestLoginCancelChoices(t *testing.T) {
	for _, c := range []string{"12", "x"} {
		t.Run(c, func(t *testing.T) {
			s, _ := newStore(t)
			create(t, s)
			open(t, s, userA, chatA)
			if st, _ := choose(t, s, userA, c); st != kv.ChooseCancelled {
				t.Fatalf("choose %s: %v", c, st)
			}
			if st, cur := choose(t, s, userA, digits); st != kv.ChooseInvalid || cur != "cancelled" {
				t.Fatalf("after cancel: %v %q", st, cur)
			}
			if st, _ := poll(t, s, bhash); st != kv.PollCancelled {
				t.Fatalf("poll: %v", st)
			}
		})
	}
}

func TestLoginMissing(t *testing.T) {
	s, _ := newStore(t)
	if st, cur := choose(t, s, userA, digits); st != kv.ChooseInvalid || cur != "" {
		t.Fatalf("missing: %v %q", st, cur)
	}
	if st, _ := poll(t, s, bhash); st != kv.PollExpired {
		t.Fatalf("poll missing: %v", st)
	}
	if out := open(t, s, userA, chatA); out.Status != kv.OpenInvalid {
		t.Fatalf("open missing: %v", out.Status)
	}
}

func TestLoginBrowserMismatch(t *testing.T) {
	s, _ := newStore(t)
	create(t, s)
	open(t, s, userA, chatA)
	choose(t, s, userA, digits)
	other := "b" + bhash[1:]
	for _, h := range []string{other, "", "short"} {
		if st, _ := poll(t, s, h); st != kv.PollExpired {
			t.Fatalf("poll %q: %v", h, st)
		}
	}
	if st, _ := poll(t, s, bhash); st != kv.PollConfirmed {
		t.Fatalf("right browser still confirmed: %v", st)
	}
}

func TestLoginCancelByBrowser(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	create(t, s)
	open(t, s, userA, chatA)
	_ = s.SetLoginMessage(ctx, reqID, chatA, 55, "zh")
	if _, ok, err := s.CancelLogin(ctx, reqID, "wrong"); err != nil || ok {
		t.Fatalf("wrong browser cancelled: %v %v", ok, err)
	}
	ref, ok, err := s.CancelLogin(ctx, reqID, bhash)
	if err != nil || !ok || ref.MessageID != 55 {
		t.Fatalf("cancel: %+v %v %v", ref, ok, err)
	}
	if mr.HGet(kv.LoginKey(reqID), "status") != "cancelled" {
		t.Fatal("not cancelled")
	}
}

func TestLoginConcurrentChoose(t *testing.T) {
	s, _ := newStore(t)
	create(t, s)
	open(t, s, userA, chatA)
	var wg sync.WaitGroup
	results := make([]kv.ChooseStatus, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, _, err := s.ChooseLogin(context.Background(), reqID, kv.Confirmer{TelegramID: userA}, digits, true)
			if err != nil {
				t.Error(err)
			}
			results[i] = st
		}()
	}
	wg.Wait()
	n := 0
	for _, r := range results {
		if r == kv.ChooseConfirmed {
			n++
		} else if r != kv.ChooseInvalid {
			t.Fatalf("unexpected %v", r)
		}
	}
	if n != 1 {
		t.Fatalf("confirmed %d times", n)
	}
}

func check(t *testing.T, s *kv.Store, tg int64, choice string) (kv.ChooseStatus, string) {
	t.Helper()
	st, cur, err := s.CheckLogin(context.Background(), reqID, tg, choice)
	if err != nil {
		t.Fatal(err)
	}
	return st, cur
}

func TestLoginCheckReadOnly(t *testing.T) {
	s, mr := newStore(t)
	create(t, s)
	if st, _ := check(t, s, userA, digits); st != kv.ChooseNotOwner {
		t.Fatalf("unlocked: %v", st)
	}
	open(t, s, userA, chatA)
	cases := []struct {
		tg     int64
		choice string
		want   kv.ChooseStatus
	}{
		{userB, digits, kv.ChooseNotOwner},
		{userA, "12", kv.ChooseCancelled},
		{userA, "x", kv.ChooseCancelled},
		{userA, digits, kv.ChooseOK},
	}
	for _, c := range cases {
		if st, _ := check(t, s, c.tg, c.choice); st != c.want {
			t.Fatalf("check(%d,%q) = %v, want %v", c.tg, c.choice, st, c.want)
		}
		if got := mr.HGet(kv.LoginKey(reqID), "status"); got != "pending" {
			t.Fatalf("check changed status to %q", got)
		}
	}
	mr.HSet(kv.LoginKey(reqID), "status", "cancelled")
	if st, cur := check(t, s, userA, digits); st != kv.ChooseInvalid || cur != "cancelled" {
		t.Fatalf("not pending: %v %q", st, cur)
	}
}

func TestLoginNotEligible(t *testing.T) {
	ctx := context.Background()
	s, mr := newStore(t)
	create(t, s)
	open(t, s, userA, chatA)
	st, _, err := s.ChooseLogin(ctx, reqID, kv.Confirmer{TelegramID: userA}, digits, false)
	if err != nil || st != kv.ChooseNotEligible {
		t.Fatalf("choose: %v %v", st, err)
	}
	if got := mr.HGet(kv.LoginKey(reqID), "confirmed_tg_id"); got != "" {
		t.Fatalf("not_eligible recorded confirmer %q", got)
	}
	for range 2 {
		if st, _ := poll(t, s, bhash); st != kv.PollNotEligible {
			t.Fatalf("poll: %v", st)
		}
	}
}

func TestLoginInvalidatedBetweenCheckAndChoose(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	create(t, s)
	open(t, s, userA, chatA)
	if st, _ := check(t, s, userA, digits); st != kv.ChooseOK {
		t.Fatalf("check: %v", st)
	}
	if _, ok, err := s.CancelLogin(ctx, reqID, bhash); err != nil || !ok {
		t.Fatalf("cancel: %v %v", ok, err)
	}
	for _, eligible := range []bool{true, false} {
		st, cur, err := s.ChooseLogin(ctx, reqID, kv.Confirmer{TelegramID: userA}, digits, eligible)
		if err != nil || st != kv.ChooseInvalid || cur != "cancelled" {
			t.Fatalf("choose(eligible=%v): %v %q %v", eligible, st, cur, err)
		}
	}
}
