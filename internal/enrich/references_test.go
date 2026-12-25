package enrich

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
	"github.com/madousho-ai/madoumaki/internal/tmepage"
)

type fakeLookup struct {
	calls     []string
	deadlines []time.Duration
	refs      map[string]telegram.Reference
	failed    map[string]bool
	sets      map[string]string
	setCalls  []string
	emoji     map[string]string
	emojiIDs  []string
}

func (f *fakeLookup) CustomEmojiSet(_ context.Context, id string) (string, string, error) {
	f.emojiIDs = append(f.emojiIDs, id)
	set, ok := f.emoji[id]
	if !ok {
		return "", telegram.ProfileNotFound, nil
	}
	return set, telegram.ProfileOK, nil
}

func (f *fakeLookup) StickerSet(_ context.Context, name string) (telegram.StickerSet, string, error) {
	f.setCalls = append(f.setCalls, name)
	title, ok := f.sets[name]
	if !ok {
		return telegram.StickerSet{}, telegram.ProfileNotFound, nil
	}
	return telegram.StickerSet{Name: name, Title: title}, telegram.ProfileOK, nil
}

func (f *fakeLookup) GetUserProfile(_ context.Context, id int64) (telegram.Profile, string, error) {
	return telegram.Profile{}, telegram.ProfileNotFound, nil
}

func (f *fakeLookup) LookupUsername(ctx context.Context, name string) (telegram.Reference, string, error) {
	f.calls = append(f.calls, name)
	if d, ok := ctx.Deadline(); ok {
		f.deadlines = append(f.deadlines, time.Until(d))
	} else {
		f.deadlines = append(f.deadlines, 0)
	}
	if f.failed[name] {
		return telegram.Reference{}, telegram.ProfileFailed, nil
	}
	r, ok := f.refs[name]
	if !ok {
		return telegram.Reference{}, telegram.ProfileNotFound, nil
	}
	return r, telegram.ProfileOK, nil
}

type fakePages struct {
	calls []string
	pages map[string]tmepage.Page
	fail  map[string]bool
}

func (f *fakePages) Fetch(_ context.Context, url string) (tmepage.Page, tmepage.Status) {
	f.calls = append(f.calls, url)
	if f.fail[url] {
		return tmepage.Page{}, tmepage.StatusFailed
	}
	p, ok := f.pages[url]
	if !ok {
		return tmepage.Page{}, tmepage.StatusNotFound
	}
	return p, tmepage.StatusOK
}

type refEnv struct {
	svc   *Service
	tg    *fakeLookup
	pages *fakePages
	clock *clock
}

func newRefEnv(t *testing.T) *refEnv {
	t.Helper()
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	c := newClock()
	tg := &fakeLookup{refs: map[string]telegram.Reference{}, failed: map[string]bool{}, sets: map[string]string{}, emoji: map[string]string{}}
	pg := &fakePages{pages: map[string]tmepage.Page{}, fail: map[string]bool{}}
	ps := profiles.New(profiles.Options{DB: testdb.Open(t), KV: kv.NewStore(rc), Clock: c.Now,
		Fetchers: map[profiles.Kind]profiles.Fetcher{
			profiles.KindReference:   profiles.ReferenceFetcher{Bots: only[profiles.UsernameLooker](tg)},
			profiles.KindPublicPage:  profiles.PublicPageFetcher{Pages: pg},
			profiles.KindStickerSet:  profiles.StickerSetFetcher{Bots: only[profiles.StickerSetGetter](tg)},
			profiles.KindCustomEmoji: profiles.CustomEmojiFetcher{Bots: only[profiles.CustomEmojiGetter](tg)},
		}})
	return &refEnv{svc: New(Options{Profiles: ps, Bots: downloads{tg}, Pages: pg, Clock: c.Now, Budget: budget8}), tg: tg, pages: pg, clock: c}
}

func (e *refEnv) user(name, display, bio string) {
	e.tg.refs[name] = telegram.Reference{ID: int64(len(e.tg.refs) + 100), Username: name, Name: display, Bio: bio, Kind: telegram.ReferenceUser}
}

func (e *refEnv) channel(name, display, bio string) {
	e.tg.refs[name] = telegram.Reference{ID: -int64(len(e.tg.refs) + 100), Username: name, Name: display, Bio: bio, Kind: telegram.ReferenceChannel}
}

func targets(texts ...string) []material.Target {
	out := make([]material.Target, 0, len(texts))
	for _, s := range texts {
		t, ok := material.ParseReference(s)
		if !ok {
			panic(s)
		}
		t.Layer = 1
		out = append(out, t)
	}
	return out
}

func TestReferencesBudget(t *testing.T) {
	e := newRefEnv(t)
	ctx := context.Background()
	var texts []string
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("name%02d", i)
		e.channel(name, name, "about")
		texts = append(texts, "@"+name)
	}
	e.svc.Session(7001, Limit{}).References(ctx, targets("@name00"), false)
	if len(e.tg.calls) != 1 {
		t.Fatalf("warm calls = %v", e.tg.calls)
	}
	e.tg.calls = nil

	s := e.svc.Session(7001, Limit{})
	got := s.References(ctx, targets(texts...), false)
	if len(e.tg.calls) != 8 {
		t.Fatalf("calls = %v", e.tg.calls)
	}
	if r := got["username:name00"]; r.Status != profiles.StatusOK || r.Source != SourceCache {
		t.Fatalf("cached = %+v", r)
	}
	for i := 1; i <= 8; i++ {
		if r := got[fmt.Sprintf("username:name%02d", i)]; r.Status != profiles.StatusOK || r.Source != SourceFetched || r.Profile == nil {
			t.Fatalf("%d = %+v", i, r)
		}
	}
	for i := 9; i < 12; i++ {
		if r := got[fmt.Sprintf("username:name%02d", i)]; r.Status != StatusOverBudget || r.Profile != nil {
			t.Fatalf("%d = %+v", i, r)
		}
	}
	again := s.References(ctx, targets("@name10"), false)
	if r := again["username:name10"]; r.Status != StatusOverBudget || len(e.tg.calls) != 8 {
		t.Fatalf("again = %+v calls=%d", r, len(e.tg.calls))
	}
	fresh := e.svc.Session(7001, Limit{}).References(ctx, targets("@name10"), false)
	if r := fresh["username:name10"]; r.Status != profiles.StatusOK || r.Source != SourceFetched {
		t.Fatalf("over_budget was cached: %+v", r)
	}
}

func TestReferencesBudgetTwelveFetched(t *testing.T) {
	e := newRefEnv(t)
	var texts []string
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("chan%02d", i)
		e.channel(name, name, "about")
		texts = append(texts, "@"+name)
	}
	got := e.svc.Session(7001, Limit{}).References(context.Background(), targets(texts...), false)
	if len(e.tg.calls) != 8 {
		t.Fatalf("calls = %v", e.tg.calls)
	}
	over := 0
	for _, r := range got {
		if r.Status == StatusOverBudget {
			over++
		}
	}
	if over != 4 || got["username:chan11"].Status != StatusOverBudget || got["username:chan07"].Status != profiles.StatusOK {
		t.Fatalf("over = %d got=%+v", over, got)
	}
}

func TestReferencesPerLookupTimeout(t *testing.T) {
	e := newRefEnv(t)
	e.channel("first", "first", "x")
	e.channel("second", "second", "x")
	s := e.svc.Session(7001, Limit{})
	s.References(context.Background(), targets("@first"), false)
	e.clock.advance(8 * time.Second)
	s.References(context.Background(), targets("@second"), false)
	if len(e.tg.deadlines) != 2 {
		t.Fatalf("deadlines = %v", e.tg.deadlines)
	}
	if d := e.tg.deadlines[0]; d <= 4*time.Second || d > 5*time.Second {
		t.Fatalf("first = %v", d)
	}
	if d := e.tg.deadlines[1]; d <= time.Second || d > 2*time.Second {
		t.Fatalf("second = %v", d)
	}
}

func TestReferencesOneLayer(t *testing.T) {
	e := newRefEnv(t)
	e.channel("toplevel", "顶层", "联系 @middle")
	e.user("middle", "客服", "去 @bottom")
	e.user("bottom", "底", "")
	got := e.svc.Session(7001, Limit{}).References(context.Background(), targets("@toplevel"), false)
	if strings.Join(e.tg.calls, ",") != "toplevel,middle" {
		t.Fatalf("calls = %v", e.tg.calls)
	}
	top := got["username:toplevel"]
	if top.Profile == nil || len(top.Profile.Links) != 1 || top.Profile.Links[0].Text != "@middle" ||
		top.Profile.Links[0].Profile == nil || top.Profile.Links[0].Profile.Name != "客服" {
		t.Fatalf("top = %+v", top.Profile)
	}
	mid := got["username:middle"]
	if mid.Target.Layer != 2 || mid.Profile == nil || mid.Profile.Links != nil {
		t.Fatalf("middle = %+v", mid)
	}
	if _, ok := got["username:bottom"]; ok {
		t.Fatal("followed the second layer")
	}
}

func TestReferencesPublicPageWhen(t *testing.T) {
	e := newRefEnv(t)
	e.user("nobio", "无简介", "")
	e.channel("hasbio", "有介绍", "介绍")
	e.tg.failed["broken"] = true
	ctx := context.Background()
	e.svc.Session(7001, Limit{}).References(ctx, targets("@nobio", "@hasbio", "@missing", "@broken", "https://t.me/+AbCd"), false)
	if len(e.pages.calls) != 0 {
		t.Fatalf("pages=false read = %v", e.pages.calls)
	}
	e.svc.Session(7001, Limit{}).References(ctx, targets("@nobio", "@hasbio", "@missing", "@broken", "https://t.me/+AbCd"), true)
	want := []string{"https://t.me/nobio", "https://t.me/missing", "https://t.me/broken", "https://t.me/+AbCd"}
	if strings.Join(e.pages.calls, " ") != strings.Join(want, " ") {
		t.Fatalf("pages = %v", e.pages.calls)
	}
}

func TestReferencesMerge(t *testing.T) {
	e := newRefEnv(t)
	e.user("same", "同名", "")
	e.user("other", "本名", "")
	e.pages.pages["https://t.me/same"] = tmepage.Page{Title: "同名", Description: "页上的介绍", Extra: "1 234 subscribers", Kind: "user"}
	e.pages.pages["https://t.me/other"] = tmepage.Page{Title: "别名", Description: "别的", Kind: "user"}
	e.pages.pages["https://t.me/onlypage"] = tmepage.Page{Title: "只有页", Description: "页", Extra: "5 members", Kind: "group"}
	e.pages.pages["https://t.me/+Inv1"] = tmepage.Page{Title: "邀请群", Description: "d", Extra: "9 members", Kind: "group"}
	got := e.svc.Session(7001, Limit{}).References(context.Background(),
		targets("@same", "@other", "@onlypage", "@nopage"), true)
	if p := got["username:same"].Profile; p == nil || p.Name != "同名" || p.About != "页上的介绍" || p.Audience != "1 234 subscribers" {
		t.Fatalf("same = %+v", p)
	}
	if p := got["username:other"].Profile; p == nil || p.Name != "本名" || p.About != "" || p.Audience != "" {
		t.Fatalf("other = %+v", p)
	}
	if r := got["username:onlypage"]; r.Status != profiles.StatusOK || r.Profile == nil || r.Profile.Kind != "group" ||
		r.Profile.Name != "只有页" || r.Profile.About != "页" || r.Profile.Audience != "5 members" {
		t.Fatalf("onlypage = %+v", r)
	}
	if r := got["username:nopage"]; r.Status != profiles.StatusNotFound || r.Profile != nil {
		t.Fatalf("nopage = %+v", r)
	}
	got = e.svc.Session(7001, Limit{}).References(context.Background(), targets("https://t.me/+Inv1"), true)
	if r := got["invite:Inv1"]; r.Status != profiles.StatusOK || r.Profile == nil || r.Profile.Name != "邀请群" {
		t.Fatalf("invite = %+v pages=%v", r, e.pages.calls)
	}
}

func TestReferencesSameTargetTwice(t *testing.T) {
	e := newRefEnv(t)
	e.user("solo", "独", "")
	e.pages.pages["https://t.me/solo"] = tmepage.Page{Title: "独", Description: "页介绍", Extra: "x", Kind: "user"}
	ctx := context.Background()
	s := e.svc.Session(7001, Limit{})
	first := s.References(ctx, targets("@solo"), true)
	second := s.References(ctx, targets("@solo"), false)
	third := s.References(ctx, targets("@solo"), true)
	if len(e.tg.calls) != 1 || len(e.pages.calls) != 1 {
		t.Fatalf("calls tg=%v pages=%v", e.tg.calls, e.pages.calls)
	}
	if p := first["username:solo"].Profile; p == nil || p.About != "页介绍" {
		t.Fatalf("first = %+v", p)
	}
	r := second["username:solo"]
	if r.Source != SourceTask || r.Profile == nil || r.Profile.About != "" || r.Profile.Audience != "" {
		t.Fatalf("second = %+v %+v", r, r.Profile)
	}
	if r := third["username:solo"]; r.Source != SourceTask || r.Profile == nil || r.Profile.About != "页介绍" {
		t.Fatalf("third = %+v", r)
	}
}

func TestReferencesShortUsername(t *testing.T) {
	e := newRefEnv(t)
	got := e.svc.Session(7001, Limit{}).References(context.Background(), targets("@all", "@me"), true)
	if r := got["username:all"]; r.Status != profiles.StatusNotFound {
		t.Fatalf("all = %+v", r)
	}
	if len(e.tg.calls) != 0 || len(e.pages.calls) != 0 {
		t.Fatalf("calls tg=%v pages=%v", e.tg.calls, e.pages.calls)
	}
}

func TestReferencesInviteUnsupported(t *testing.T) {
	e := newRefEnv(t)
	var texts []string
	for i := 0; i < 8; i++ {
		name := fmt.Sprintf("full%02d", i)
		e.channel(name, name, "x")
		texts = append(texts, "@"+name)
	}
	texts = append([]string{"https://t.me/+Zzz"}, texts...)
	got := e.svc.Session(7001, Limit{}).References(context.Background(), targets(texts...), false)
	if r := got["invite:Zzz"]; r.Status != StatusUnsupported || r.Source != "" {
		t.Fatalf("invite = %+v pages=%v", r, e.pages.calls)
	}
	if len(e.tg.calls) != 8 || got["username:full07"].Status != profiles.StatusOK {
		t.Fatalf("calls = %v full07=%+v", e.tg.calls, got["username:full07"])
	}
}

func TestReferencesInvitePageOverBudget(t *testing.T) {
	e := newRefEnv(t)
	var texts []string
	for i := 0; i < 8; i++ {
		name := fmt.Sprintf("full%02d", i)
		e.channel(name, name, "x")
		texts = append(texts, "@"+name)
	}
	texts = append(texts, "https://t.me/+Zzz")
	got := e.svc.Session(7001, Limit{}).References(context.Background(), targets(texts...), true)
	if r := got["invite:Zzz"]; r.Status != StatusOverBudget || r.Profile != nil {
		t.Fatalf("invite = %+v pages=%v", r, e.pages.calls)
	}
}
