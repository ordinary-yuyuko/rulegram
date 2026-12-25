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

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
	"github.com/madousho-ai/madoumaki/internal/tmepage"
)

type stubFetcher struct {
	mu     sync.Mutex
	calls  int
	status string
}

func (f *stubFetcher) Fetch(ctx context.Context, _ int64, target string) (json.RawMessage, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.status != StatusOK {
		return nil, f.status
	}
	return json.RawMessage(`{"v":3,"bio":"hi"}`), StatusOK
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
	if ttl, err := e.s.TTL(ctx, KindSender); err != nil || ttl != 1800*time.Second {
		t.Fatalf("default ttl = %v %v", ttl, err)
	}
	r := e.s.Get(ctx, KindSender, 7001, "42")
	if r.Status != StatusOK || r.FromCache || string(r.Data) != `{"v":3,"bio":"hi"}` {
		t.Fatalf("first = %+v", r)
	}
	e.advance(1799 * time.Second)
	r = e.s.Get(ctx, KindSender, 7001, "42")
	if !r.FromCache || string(r.Data) != `{"v":3,"bio":"hi"}` || e.f.calls != 1 {
		t.Fatalf("second = %+v calls=%d", r, e.f.calls)
	}
	e.advance(2 * time.Second)
	if r = e.s.Get(ctx, KindSender, 7001, "42"); r.FromCache || e.f.calls != 2 {
		t.Fatalf("expired = %+v calls=%d", r, e.f.calls)
	}
}

func TestFailureCachedSixtySeconds(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.f.status = StatusNotFound
	e.s.Get(ctx, KindSender, 7001, "42")
	e.advance(59 * time.Second)
	if r := e.s.Get(ctx, KindSender, 7001, "42"); !r.FromCache || r.Status != StatusNotFound {
		t.Fatalf("cached failure = %+v", r)
	}
	e.advance(2 * time.Second)
	e.f.status = StatusOK
	if r := e.s.Get(ctx, KindSender, 7001, "42"); r.FromCache || r.Status != StatusOK || e.f.calls != 2 {
		t.Fatalf("after 60s = %+v calls=%d", r, e.f.calls)
	}
}

func TestZeroTTLNoCache(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.setTTL(t, "0")
	e.s.Get(ctx, KindSender, 7001, "42")
	if r := e.s.Get(ctx, KindSender, 7001, "42"); r.FromCache || e.f.calls != 2 {
		t.Fatalf("= %+v calls=%d", r, e.f.calls)
	}
	if keys := e.mr.Keys(); len(keys) != 0 {
		t.Fatalf("keys = %v", keys)
	}
}

func TestShortenedTTLAppliesImmediately(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.s.Get(ctx, KindSender, 7001, "42")
	e.advance(20 * time.Second)
	e.setTTL(t, "10")
	if r := e.s.Get(ctx, KindSender, 7001, "42"); r.FromCache || e.f.calls != 2 {
		t.Fatalf("= %+v calls=%d", r, e.f.calls)
	}
}

func TestValkeyDownFetchesDirectly(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.mr.Close()
	r := e.s.Get(ctx, KindSender, 7001, "42")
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
	if err != nil || len(ks) != len(allKinds) || ks[0] != (KindInfo{Kind: KindSender, TTL: 60 * time.Second, Default: 1800 * time.Second, Max: 3600 * time.Second}) {
		t.Fatalf("Kinds = %+v %v", ks, err)
	}
}

func TestKindsDefault(t *testing.T) {
	e := newEnv(t)
	ks, err := e.s.Kinds(context.Background())
	want := []KindInfo{
		{Kind: KindSender, TTL: 1800 * time.Second, Default: 1800 * time.Second, Max: 3600 * time.Second},
		{Kind: KindReference, TTL: 1800 * time.Second, Default: 1800 * time.Second, Max: 3600 * time.Second},
		{Kind: KindPublicPage, TTL: 172800 * time.Second, Default: 172800 * time.Second, Max: 604800 * time.Second},
		{Kind: KindPersonalChannel, TTL: 43200 * time.Second, Default: 43200 * time.Second, Max: 86400 * time.Second},
		{Kind: KindStickerSet, TTL: 86400 * time.Second, Default: 86400 * time.Second, Max: 604800 * time.Second},
		{Kind: KindCustomEmoji, TTL: 604800 * time.Second, Default: 604800 * time.Second, Max: 2592000 * time.Second},
	}
	if err != nil || len(ks) != len(want) {
		t.Fatalf("Kinds = %+v %v", ks, err)
	}
	for i := range want {
		if ks[i] != want[i] {
			t.Fatalf("Kinds[%d] = %+v, want %+v", i, ks[i], want[i])
		}
	}
}

func TestClearForcesRefetch(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, kinds := range [][]Kind{{KindSender}, nil} {
		e.s.Get(ctx, KindSender, 7001, "9")
		before := e.f.calls
		if r := e.s.Get(ctx, KindSender, 7001, "9"); !r.FromCache {
			t.Fatal("expected cache hit")
		}
		if err := e.s.Clear(ctx, kinds...); err != nil {
			t.Fatal(err)
		}
		if r := e.s.Get(ctx, KindSender, 7001, "9"); r.FromCache || e.f.calls != before+1 {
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
	for _, old := range []string{`{"bio":"old"}`, `{"v":2,"bio":"old"}`} {
		testSenderOldFormat(t, old)
	}
}

func testSenderOldFormat(t *testing.T, old string) {
	e := newEnv(t)
	ctx := context.Background()
	key := kv.ProfileKey(0, string(KindSender), 7001, "42")
	b, _ := json.Marshal(entry{Status: StatusOK, FetchedAt: e.now, Data: json.RawMessage(old)})
	if err := e.mr.Set(key, string(b)); err != nil {
		t.Fatal(err)
	}
	r := e.s.Get(ctx, KindSender, 7001, "42")
	if r.FromCache || e.f.calls != 1 || string(r.Data) != `{"v":3,"bio":"hi"}` {
		t.Fatalf("old format = %+v calls=%d", r, e.f.calls)
	}
	if r = e.s.Get(ctx, KindSender, 7001, "42"); !r.FromCache || e.f.calls != 1 {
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
		e.s.Get(ctx, fakeKind, 0, "x")
		if r := e.s.Get(ctx, fakeKind, 0, "x"); r.FromCache || f.calls != 2 {
			t.Fatalf("%s: %+v calls=%d", st, r, f.calls)
		}
		for _, k := range e.mr.Keys() {
			if k != kv.ProfileGenKey(string(fakeKind)) {
				t.Fatalf("%s: key written %q", st, k)
			}
		}
		f.status = StatusOK
		e.s.Get(ctx, fakeKind, 0, "x")
		if r := e.s.Get(ctx, fakeKind, 0, "x"); !r.FromCache || f.calls != 3 {
			t.Fatalf("%s ok: %+v calls=%d", st, r, f.calls)
		}
	}
}

func TestSenderFailureStillCached(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.f.status = StatusFailed
	e.s.Get(ctx, KindSender, 7001, "42")
	if r := e.s.Get(ctx, KindSender, 7001, "42"); !r.FromCache || r.Status != StatusFailed || e.f.calls != 1 {
		t.Fatalf("= %+v calls=%d", r, e.f.calls)
	}
}

func TestNewKindSettingKeys(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for k, key := range map[Kind]string{KindReference: "profiles.ttl.reference", KindPublicPage: "profiles.ttl.public_page"} {
		if err := store.PutSetting(ctx, e.db, key, "7", 1, e.now); err != nil {
			t.Fatal(err)
		}
		if ttl, err := e.s.TTL(ctx, k); err != nil || ttl != 7*time.Second {
			t.Fatalf("%s ttl = %v %v", k, ttl, err)
		}
	}
	for k, limit := range map[Kind]time.Duration{KindReference: 3600 * time.Second, KindPublicPage: 604800 * time.Second} {
		if err := e.s.SetTTL(ctx, k, limit, 1); err != nil {
			t.Fatalf("%s SetTTL(max) = %v", k, err)
		}
		var ie *InvalidInputError
		if err := e.s.SetTTL(ctx, k, limit+time.Second, 1); !errors.As(err, &ie) || ie.Code != CodeOutOfRange {
			t.Fatalf("%s SetTTL(max+1) = %v", k, err)
		}
	}
}

func TestReferenceFailureCachedOneMinute(t *testing.T) {
	ctx := context.Background()
	for _, st := range []string{StatusNotFound, StatusFailed} {
		e := newEnv(t)
		f := &stubFetcher{status: st}
		e.s.o.Fetchers[KindReference] = f
		e.s.Get(ctx, KindReference, 0, "someone")
		e.advance(59 * time.Second)
		if r := e.s.Get(ctx, KindReference, 0, "someone"); !r.FromCache || r.Status != st || f.calls != 1 {
			t.Fatalf("%s: %+v calls=%d", st, r, f.calls)
		}
		e.advance(2 * time.Second)
		if r := e.s.Get(ctx, KindReference, 0, "someone"); r.FromCache || f.calls != 2 {
			t.Fatalf("%s after 60s: %+v calls=%d", st, r, f.calls)
		}
	}
}

func TestPublicPageFailureNotCached(t *testing.T) {
	ctx := context.Background()
	for _, st := range []string{StatusNotFound, StatusFailed} {
		e := newEnv(t)
		f := &stubFetcher{status: st}
		e.s.o.Fetchers[KindPublicPage] = f
		e.s.Get(ctx, KindPublicPage, 0, "https://t.me/x")
		if r := e.s.Get(ctx, KindPublicPage, 0, "https://t.me/x"); r.FromCache || f.calls != 2 {
			t.Fatalf("%s: %+v calls=%d", st, r, f.calls)
		}
		f.status = StatusOK
		e.s.Get(ctx, KindPublicPage, 0, "https://t.me/x")
		e.advance(86399 * time.Second)
		if r := e.s.Get(ctx, KindPublicPage, 0, "https://t.me/x"); !r.FromCache || f.calls != 3 {
			t.Fatalf("%s ok: %+v calls=%d", st, r, f.calls)
		}
	}
}

type fakeLookup struct {
	ref    telegram.Reference
	status string
	asked  string
}

func (f *fakeLookup) LookupUsername(ctx context.Context, name string) (telegram.Reference, string, error) {
	f.asked = name
	return f.ref, f.status, nil
}

func TestReferenceFetcher(t *testing.T) {
	l := &fakeLookup{ref: telegram.Reference{ID: 5, Username: "SomeOne", Name: "N", Bio: "b", Kind: telegram.ReferenceBot}, status: telegram.ProfileOK}
	b, st := ReferenceFetcher{Bots: only[UsernameLooker](l)}.Fetch(context.Background(), testBot, "someone")
	if st != StatusOK || l.asked != "someone" || string(b) != `{"id":5,"username":"SomeOne","name":"N","bio":"b","kind":"bot"}` {
		t.Fatalf("= %s %s asked=%q", b, st, l.asked)
	}
	l.status = telegram.ProfileNotFound
	if b, st := (ReferenceFetcher{Bots: only[UsernameLooker](l)}).Fetch(context.Background(), testBot, "x"); st != StatusNotFound || b != nil {
		t.Fatalf("not found = %s %s", b, st)
	}
}

type fakePage struct {
	page   tmepage.Page
	status tmepage.Status
	asked  string
}

func (f *fakePage) Fetch(ctx context.Context, url string) (tmepage.Page, tmepage.Status) {
	f.asked = url
	return f.page, f.status
}

func TestPublicPageFetcher(t *testing.T) {
	p := &fakePage{page: tmepage.Page{Title: "T", Description: "D", Extra: "3 members", Kind: "group"}, status: tmepage.StatusOK}
	b, st := PublicPageFetcher{Pages: p}.Fetch(context.Background(), testBot, "https://t.me/x")
	if st != StatusOK || p.asked != "https://t.me/x" || string(b) != `{"title":"T","description":"D","extra":"3 members","kind":"group"}` {
		t.Fatalf("= %s %s asked=%q", b, st, p.asked)
	}
	for _, s := range []tmepage.Status{tmepage.StatusNotFound, tmepage.StatusFailed} {
		p.status = s
		if b, st := (PublicPageFetcher{Pages: p}).Fetch(context.Background(), testBot, "u"); st != string(s) || b != nil {
			t.Fatalf("%s = %s %s", s, b, st)
		}
	}
}

func TestPersonalChannelCache(t *testing.T) {
	ctx := context.Background()
	for _, st := range []string{StatusNotFound, StatusFailed} {
		e := newEnv(t)
		f := &stubFetcher{status: st}
		e.s.o.Fetchers[KindPersonalChannel] = f
		e.s.Get(ctx, KindPersonalChannel, 7001, "7:-100500")
		e.advance(59 * time.Second)
		if r := e.s.Get(ctx, KindPersonalChannel, 7001, "7:-100500"); !r.FromCache || f.calls != 1 {
			t.Fatalf("%s: %+v calls=%d", st, r, f.calls)
		}
		e.advance(2 * time.Second)
		if r := e.s.Get(ctx, KindPersonalChannel, 7001, "7:-100500"); r.FromCache || f.calls != 2 {
			t.Fatalf("%s after 60s: %+v calls=%d", st, r, f.calls)
		}
	}
	e := newEnv(t)
	f := &stubFetcher{status: StatusOK}
	e.s.o.Fetchers[KindPersonalChannel] = f
	e.s.Get(ctx, KindPersonalChannel, 7001, "7:-100500")
	e.advance(3599 * time.Second)
	if r := e.s.Get(ctx, KindPersonalChannel, 7001, "7:-100500"); !r.FromCache || f.calls != 1 {
		t.Fatalf("ok: %+v calls=%d", r, f.calls)
	}
	if r := e.s.Get(ctx, KindPersonalChannel, 7001, "7:-100600"); r.FromCache || f.calls != 2 {
		t.Fatalf("other channel: %+v calls=%d", r, f.calls)
	}
}

type fakeChannelTG struct {
	post    telegram.ChannelPost
	postSt  string
	count   int
	countSt string
	info    telegram.ChannelDetails
	infoSt  string
	asked   []int64
}

func (f *fakeChannelTG) PersonalChannelPost(ctx context.Context, user int64) (telegram.ChannelPost, string, error) {
	f.asked = append(f.asked, user)
	return f.post, f.postSt, nil
}

func (f *fakeChannelTG) MemberCount(ctx context.Context, chat int64) (int, string, error) {
	f.asked = append(f.asked, chat)
	return f.count, f.countSt, nil
}

func (f *fakeChannelTG) ChannelInfo(ctx context.Context, chat int64) (telegram.ChannelDetails, string, error) {
	f.asked = append(f.asked, chat)
	return f.info, f.infoSt, nil
}

func TestPersonalChannelFetcher(t *testing.T) {
	ctx := context.Background()
	full := func() *fakeChannelTG {
		return &fakeChannelTG{
			post:   telegram.ChannelPost{ChatID: -100500, ID: 3, Date: 100, Caption: "c", Photo: []telegram.PhotoSize{{FileID: "b", FileUniqueID: "bu", Width: 8, Height: 6, FileSize: 9}}},
			postSt: telegram.ProfileOK, count: 42, countSt: telegram.ProfileOK,
			info: telegram.ChannelDetails{Description: "intro", Photo: telegram.ProfilePhoto{BigFileID: "a", BigFileUniqueID: "au"}}, infoSt: telegram.ProfileOK,
		}
	}
	tg := full()
	b, st := PersonalChannelFetcher{Bots: only[ChannelGetter](tg)}.Fetch(ctx, testBot, "7:-100500")
	want := `{"subscribers":42,"description":"intro","avatar":{"file_id":"a","file_unique_id":"au"},"post":{"id":3,"date":100,"text":"c","photo":[{"file_id":"b","file_unique_id":"bu","width":8,"height":6,"file_size":9}]}}`
	if st != StatusOK || string(b) != want || len(tg.asked) != 3 || tg.asked[0] != 7 || tg.asked[1] != -100500 {
		t.Fatalf("= %s %s asked=%v", b, st, tg.asked)
	}
	tg = full()
	tg.post.ChatID = -100600
	if b, st := (PersonalChannelFetcher{Bots: only[ChannelGetter](tg)}).Fetch(ctx, testBot, "7:-100500"); st != StatusOK || string(b) != `{"subscribers":42,"description":"intro","avatar":{"file_id":"a","file_unique_id":"au"}}` {
		t.Fatalf("other channel post = %s %s", b, st)
	}
	tg = full()
	tg.postSt, tg.countSt = telegram.ProfileFailed, telegram.ProfileFailed
	if b, st := (PersonalChannelFetcher{Bots: only[ChannelGetter](tg)}).Fetch(ctx, testBot, "7:-100500"); st != StatusOK || string(b) != `{"description":"intro","avatar":{"file_id":"a","file_unique_id":"au"}}` {
		t.Fatalf("partial = %s %s", b, st)
	}
	tg.infoSt = telegram.ProfileFailed
	if b, st := (PersonalChannelFetcher{Bots: only[ChannelGetter](tg)}).Fetch(ctx, testBot, "7:-100500"); st != StatusFailed || b != nil {
		t.Fatalf("all failed = %s %s", b, st)
	}
	if _, st := (PersonalChannelFetcher{Bots: only[ChannelGetter](full())}).Fetch(ctx, testBot, "bad"); st != StatusNotFound {
		t.Fatalf("bad target = %s", st)
	}
}

func TestSenderCacheSplitByBot(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.s.Get(ctx, KindSender, 7001, "42")
	if r := e.s.Get(ctx, KindSender, 7002, "42"); r.FromCache || e.f.calls != 2 {
		t.Fatalf("other bot reused cache: %+v calls=%d", r, e.f.calls)
	}
	if r := e.s.Get(ctx, KindSender, 7001, "42"); !r.FromCache {
		t.Fatalf("same bot missed cache: %+v", r)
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

func TestFetchWithoutClient(t *testing.T) {
	ctx := context.Background()
	if b, st := (SenderFetcher{Bots: only[ProfileGetter](nil)}).Fetch(ctx, testBot+1, "42"); st != StatusFailed || b != nil {
		t.Fatalf("sender %s", st)
	}
	if b, st := (ReferenceFetcher{Bots: only[UsernameLooker](nil)}).Fetch(ctx, testBot+1, "x"); st != StatusFailed || b != nil {
		t.Fatalf("reference %s", st)
	}
	if b, st := (PersonalChannelFetcher{Bots: only[ChannelGetter](nil)}).Fetch(ctx, testBot+1, "7:-1"); st != StatusFailed || b != nil {
		t.Fatalf("channel %s", st)
	}
}
