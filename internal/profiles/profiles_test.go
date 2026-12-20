package profiles

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/kv"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/testdb"
)

type stubFetcher struct {
	mu     sync.Mutex
	calls  int
	status string
}

func (f *stubFetcher) Fetch(ctx context.Context, target string) (json.RawMessage, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.status != StatusOK {
		return nil, f.status
	}
	return json.RawMessage(`{"v":2,"bio":"hi"}`), StatusOK
}

type env struct {
	s   *Service
	f   *stubFetcher
	mr  *miniredis.Miniredis
	db  *gorm.DB
	now time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	mr := miniredis.RunT(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	e := &env{f: &stubFetcher{status: StatusOK}, mr: mr, db: testdb.Open(t), now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	e.s = New(Options{DB: e.db, KV: kv.NewStore(c), Fetchers: map[Kind]Fetcher{KindSender: e.f}, Clock: func() time.Time { return e.now }})
	return e
}

func (e *env) advance(d time.Duration) {
	e.now = e.now.Add(d)
	e.mr.FastForward(d)
}

func (e *env) setTTL(t *testing.T, v string) {
	t.Helper()
	if err := store.PutSetting(context.Background(), e.db, store.SettingProfileTTLPrefix+"sender", v, 1, e.now); err != nil {
		t.Fatal(err)
	}
}

func TestReuseWithinTTL(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if ttl, err := e.s.TTL(ctx, KindSender); err != nil || ttl != 300*time.Second {
		t.Fatalf("default ttl = %v %v", ttl, err)
	}
	r := e.s.Get(ctx, KindSender, "42")
	if r.Status != StatusOK || r.FromCache || string(r.Data) != `{"v":2,"bio":"hi"}` {
		t.Fatalf("first = %+v", r)
	}
	e.advance(299 * time.Second)
	r = e.s.Get(ctx, KindSender, "42")
	if !r.FromCache || string(r.Data) != `{"v":2,"bio":"hi"}` || e.f.calls != 1 {
		t.Fatalf("second = %+v calls=%d", r, e.f.calls)
	}
	e.advance(2 * time.Second)
	if r = e.s.Get(ctx, KindSender, "42"); r.FromCache || e.f.calls != 2 {
		t.Fatalf("expired = %+v calls=%d", r, e.f.calls)
	}
}

func TestFailureCachedSixtySeconds(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.f.status = StatusNotFound
	e.s.Get(ctx, KindSender, "42")
	e.advance(59 * time.Second)
	if r := e.s.Get(ctx, KindSender, "42"); !r.FromCache || r.Status != StatusNotFound {
		t.Fatalf("cached failure = %+v", r)
	}
	e.advance(2 * time.Second)
	e.f.status = StatusOK
	if r := e.s.Get(ctx, KindSender, "42"); r.FromCache || r.Status != StatusOK || e.f.calls != 2 {
		t.Fatalf("after 60s = %+v calls=%d", r, e.f.calls)
	}
}

func TestZeroTTLNoCache(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.setTTL(t, "0")
	e.s.Get(ctx, KindSender, "42")
	if r := e.s.Get(ctx, KindSender, "42"); r.FromCache || e.f.calls != 2 {
		t.Fatalf("= %+v calls=%d", r, e.f.calls)
	}
	if keys := e.mr.Keys(); len(keys) != 0 {
		t.Fatalf("keys = %v", keys)
	}
}

func TestShortenedTTLAppliesImmediately(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.s.Get(ctx, KindSender, "42")
	e.advance(20 * time.Second)
	e.setTTL(t, "10")
	if r := e.s.Get(ctx, KindSender, "42"); r.FromCache || e.f.calls != 2 {
		t.Fatalf("= %+v calls=%d", r, e.f.calls)
	}
}

func TestValkeyDownFetchesDirectly(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.mr.Close()
	r := e.s.Get(ctx, KindSender, "42")
	if r.Status != StatusOK || r.FromCache || e.f.calls != 1 {
		t.Fatalf("= %+v calls=%d", r, e.f.calls)
	}
}

func TestSetTTLRange(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, bad := range []time.Duration{-time.Second, 3601 * time.Second} {
		var ie *InvalidInputError
		if err := e.s.SetTTL(ctx, KindSender, bad, 1); !errors.As(err, &ie) || ie.Code != CodeOutOfRange {
			t.Fatalf("SetTTL(%v) = %v", bad, err)
		}
	}
	var ie *InvalidInputError
	if err := e.s.SetTTL(ctx, "nope", time.Second, 1); !errors.As(err, &ie) || ie.Code != CodeUnknownKind {
		t.Fatalf("unknown kind = %v", err)
	}
	for _, ok := range []time.Duration{0, 3600 * time.Second, 60 * time.Second} {
		if err := e.s.SetTTL(ctx, KindSender, ok, 1); err != nil {
			t.Fatalf("SetTTL(%v) = %v", ok, err)
		}
	}
	ks, err := e.s.Kinds(ctx)
	if err != nil || len(ks) != 1 || ks[0] != (KindInfo{Kind: KindSender, TTL: 60 * time.Second, Default: 300 * time.Second, Max: 3600 * time.Second}) {
		t.Fatalf("Kinds = %+v %v", ks, err)
	}
}

func TestKindsDefault(t *testing.T) {
	e := newEnv(t)
	ks, err := e.s.Kinds(context.Background())
	if err != nil || len(ks) != 1 || ks[0].TTL != 300*time.Second {
		t.Fatalf("Kinds = %+v %v", ks, err)
	}
}

func TestClearForcesRefetch(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, kinds := range [][]Kind{{KindSender}, nil} {
		e.s.Get(ctx, KindSender, "9")
		before := e.f.calls
		if r := e.s.Get(ctx, KindSender, "9"); !r.FromCache {
			t.Fatal("expected cache hit")
		}
		if err := e.s.Clear(ctx, kinds...); err != nil {
			t.Fatal(err)
		}
		if r := e.s.Get(ctx, KindSender, "9"); r.FromCache || e.f.calls != before+1 {
			t.Fatalf("after clear %v: %+v calls=%d", kinds, r, e.f.calls)
		}
	}
	if g, _ := e.mr.Get(kv.ProfileGenKey("sender")); g != "2" {
		t.Fatalf("gen = %q", g)
	}
	var ie *InvalidInputError
	if err := e.s.Clear(ctx, "nope"); !errors.As(err, &ie) {
		t.Fatalf("unknown kind = %v", err)
	}
}

func TestSenderOldFormatIsMiss(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	key := kv.ProfileKey(0, string(KindSender), "42")
	b, _ := json.Marshal(entry{Status: StatusOK, FetchedAt: e.now, Data: json.RawMessage(`{"bio":"old"}`)})
	if err := e.mr.Set(key, string(b)); err != nil {
		t.Fatal(err)
	}
	r := e.s.Get(ctx, KindSender, "42")
	if r.FromCache || e.f.calls != 1 || string(r.Data) != `{"v":2,"bio":"hi"}` {
		t.Fatalf("old format = %+v calls=%d", r, e.f.calls)
	}
	if r = e.s.Get(ctx, KindSender, "42"); !r.FromCache || e.f.calls != 1 {
		t.Fatalf("after refetch = %+v calls=%d", r, e.f.calls)
	}
}

const fakeKind Kind = "test_no_failure_cache"

func TestKindWithoutFailureCache(t *testing.T) {
	defaultTTL[fakeKind] = time.Hour
	noFailureCache[fakeKind] = true
	t.Cleanup(func() {
		delete(defaultTTL, fakeKind)
		delete(noFailureCache, fakeKind)
	})
	ctx := context.Background()
	for _, st := range []string{StatusNotFound, StatusFailed} {
		e := newEnv(t)
		f := &stubFetcher{status: st}
		e.s.o.Fetchers[fakeKind] = f
		e.s.Get(ctx, fakeKind, "x")
		if r := e.s.Get(ctx, fakeKind, "x"); r.FromCache || f.calls != 2 {
			t.Fatalf("%s: %+v calls=%d", st, r, f.calls)
		}
		for _, k := range e.mr.Keys() {
			if k != kv.ProfileGenKey(string(fakeKind)) {
				t.Fatalf("%s: key written %q", st, k)
			}
		}
		f.status = StatusOK
		e.s.Get(ctx, fakeKind, "x")
		if r := e.s.Get(ctx, fakeKind, "x"); !r.FromCache || f.calls != 3 {
			t.Fatalf("%s ok: %+v calls=%d", st, r, f.calls)
		}
	}
}

func TestSenderFailureStillCached(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.f.status = StatusFailed
	e.s.Get(ctx, KindSender, "42")
	if r := e.s.Get(ctx, KindSender, "42"); !r.FromCache || r.Status != StatusFailed || e.f.calls != 1 {
		t.Fatalf("= %+v calls=%d", r, e.f.calls)
	}
}
