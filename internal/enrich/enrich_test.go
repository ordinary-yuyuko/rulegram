package enrich

import (
	"context"
	"errors"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

type fakeTG struct {
	calls []int64
	p     map[int64]telegram.Profile
}

func (f *fakeTG) GetUserProfile(_ context.Context, id int64) (telegram.Profile, string, error) {
	f.calls = append(f.calls, id)
	p, ok := f.p[id]
	if !ok {
		return telegram.Profile{}, telegram.ProfileNotFound, nil
	}
	return p, telegram.ProfileOK, nil
}

func newService(t *testing.T) (*Service, *fakeTG, *clock) {
	t.Helper()
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	c := newClock()
	tg := &fakeTG{p: map[int64]telegram.Profile{
		42: {ID: 42, Type: "private", Bio: "hello",
			Photo:        telegram.ProfilePhoto{BigFileID: "f", BigFileUniqueID: "u"},
			PersonalChat: telegram.PersonalChat{ID: -1007, Title: "pc", Username: "pcname"}},
		43: {ID: 43, Type: "private", Bio: "other"},
	}}
	ps := profiles.New(profiles.Options{DB: testdb.Open(t), KV: kv.NewStore(rc), Clock: c.Now,
		Fetchers: map[profiles.Kind]profiles.Fetcher{profiles.KindSender: profiles.SenderFetcher{Bots: only[profiles.ProfileGetter](tg)}}})
	return New(Options{Profiles: ps, Bots: downloads{tg}, Clock: c.Now, Budget: budget8}), tg, c
}

func TestSenderTwiceInSession(t *testing.T) {
	svc, tg, _ := newService(t)
	ctx := context.Background()
	s := svc.Session(7001, Limit{})
	r := s.Sender(ctx, 42)
	if r.Status != profiles.StatusOK || r.Source != SourceFetched || r.Bio == nil || *r.Bio != "hello" ||
		r.Avatar == nil || r.Avatar.FileUniqueID != "u" || r.PersonalChat == nil || r.PersonalChat.ID != -1007 {
		t.Fatalf("first = %+v", r)
	}
	r = s.Sender(ctx, 42)
	if r.Status != profiles.StatusOK || r.Source != SourceTask || r.Bio == nil || *r.Bio != "hello" {
		t.Fatalf("second = %+v", r)
	}
	if len(tg.calls) != 1 {
		t.Fatalf("getChat calls = %v", tg.calls)
	}
	if r = svc.Session(7001, Limit{}).Sender(ctx, 42); r.Source != SourceCache || len(tg.calls) != 1 {
		t.Fatalf("new session = %+v calls=%v", r, tg.calls)
	}
}

func TestSenderZero(t *testing.T) {
	svc, tg, _ := newService(t)
	ctx := context.Background()
	if r := svc.Session(7001, Limit{}).Sender(ctx, 0); r.Status != profiles.StatusFailed || len(tg.calls) != 0 {
		t.Fatalf("= %+v calls=%v", r, tg.calls)
	}
	s := svc.Session(7001, Limit{})
	s.Seed(Seed{Bios: map[int64]string{0: "代发"}})
	r := s.Sender(ctx, 0)
	if r.Status != profiles.StatusOK || r.Source != SourceSample || r.Bio == nil || *r.Bio != "代发" ||
		r.Avatar != nil || r.PersonalChat != nil || len(tg.calls) != 0 {
		t.Fatalf("seeded = %+v calls=%v", r, tg.calls)
	}
}

func TestSenderIgnoresLookupBudget(t *testing.T) {
	svc, tg, _ := newService(t)
	s := svc.Session(7001, Limit{})
	for i := 0; i < 8; i++ {
		s.Lookups().Take()
	}
	if _, ok := s.Lookups().Take(); ok {
		t.Fatal("budget not used up")
	}
	if r := s.Sender(context.Background(), 42); r.Status != profiles.StatusOK || len(tg.calls) != 1 {
		t.Fatalf("= %+v calls=%v", r, tg.calls)
	}
}

func TestUsesInOrder(t *testing.T) {
	svc, _, c := newService(t)
	ctx := context.Background()
	s := svc.Session(7001, Limit{})
	s.Sender(ctx, 42)
	s.Sender(ctx, 43)
	s.Sender(ctx, 42)
	s.Sender(ctx, 99)
	want := []Use{
		{Kind: "sender", Target: "42", Source: SourceFetched, Status: profiles.StatusOK},
		{Kind: "sender", Target: "43", Source: SourceFetched, Status: profiles.StatusOK},
		{Kind: "sender", Target: "42", Source: SourceTask, Status: profiles.StatusOK},
		{Kind: "sender", Target: "99", Source: SourceFetched, Status: profiles.StatusNotFound},
	}
	got := s.Uses()
	if len(got) != len(want) {
		t.Fatalf("uses = %+v", got)
	}
	for i := range want {
		if !got[i].FetchedAt.Equal(c.now) {
			t.Errorf("%d fetched_at = %v", i, got[i].FetchedAt)
		}
		got[i].FetchedAt = want[i].FetchedAt
		if got[i] != want[i] {
			t.Errorf("%d = %+v want %+v", i, got[i], want[i])
		}
	}
}

const testBot = int64(7001)

type onlyBot[T any] struct{ c T }

func only[T any](c T) onlyBot[T] { return onlyBot[T]{c} }

func (b onlyBot[T]) ForBot(_ context.Context, botID int64) (T, error) {
	if botID != testBot {
		var zero T
		return zero, errors.New("no client")
	}
	return b.c, nil
}

type downloads struct{ c Downloader }

func (d downloads) ForBot(ctx context.Context, botID int64) (Downloader, error) {
	return only(d.c).ForBot(ctx, botID)
}
