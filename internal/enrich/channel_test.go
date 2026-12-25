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

type fakeChannel struct {
	post                          telegram.ChannelPost
	failPost, failCount, failInfo bool
	calls                         int
}

var errFake = errors.New("fake")

func (f *fakeChannel) PersonalChannelPost(context.Context, int64) (telegram.ChannelPost, string, error) {
	f.calls++
	if f.failPost {
		return telegram.ChannelPost{}, telegram.ProfileFailed, errFake
	}
	return f.post, telegram.ProfileOK, nil
}

func (f *fakeChannel) MemberCount(context.Context, int64) (int, string, error) {
	f.calls++
	if f.failCount {
		return 0, telegram.ProfileFailed, errFake
	}
	return 7, telegram.ProfileOK, nil
}

func (f *fakeChannel) ChannelInfo(context.Context, int64) (telegram.ChannelDetails, string, error) {
	f.calls++
	if f.failInfo {
		return telegram.ChannelDetails{}, telegram.ProfileFailed, errFake
	}
	return telegram.ChannelDetails{Description: "desc", Photo: telegram.ProfilePhoto{BigFileID: "af", BigFileUniqueID: "au"}}, telegram.ProfileOK, nil
}

func newChannelService(t *testing.T, ch *fakeChannel) *Service {
	t.Helper()
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	c := newClock()
	tg := &fakeTG{p: map[int64]telegram.Profile{
		42: {ID: 42, Type: "private", PersonalChat: telegram.PersonalChat{ID: -1007, Title: "pc", Username: "pcname"}},
	}}
	ps := profiles.New(profiles.Options{DB: testdb.Open(t), KV: kv.NewStore(rc), Clock: c.Now,
		Fetchers: map[profiles.Kind]profiles.Fetcher{
			profiles.KindSender:          profiles.SenderFetcher{Bots: only[profiles.ProfileGetter](tg)},
			profiles.KindPersonalChannel: profiles.PersonalChannelFetcher{Bots: only[profiles.ChannelGetter](ch)},
		}})
	return New(Options{Profiles: ps, Bots: downloads{tg}, Clock: c.Now})
}

func goodPost() telegram.ChannelPost {
	return telegram.ChannelPost{ChatID: -1007, ID: 5, Date: 100, Caption: "cap",
		Photo: []telegram.PhotoSize{{FileID: "p1", FileUniqueID: "pu1", Width: 90, Height: 90}, {FileID: "p2", FileUniqueID: "pu2", Width: 800, Height: 800}}}
}

func TestPersonalChannelFull(t *testing.T) {
	ch := &fakeChannel{post: goodPost()}
	svc := newChannelService(t, ch)
	ctx := context.Background()
	s := svc.Session(7001, Limit{})
	s.Sender(ctx, 42)
	r := s.PersonalChannel(ctx, 42, -1007)
	if r.Status != profiles.StatusOK || r.Source != SourceFetched || r.ID != -1007 || r.Title != "pc" || r.Username != "pcname" ||
		r.Subscribers == nil || *r.Subscribers != 7 || r.Description == nil || *r.Description != "desc" ||
		r.Avatar == nil || r.Avatar.FileUniqueID != "au" || r.Post == nil || r.Post.Text != "cap" || r.Post.Date != 100 || len(r.Post.Photo) != 2 {
		t.Fatalf("= %+v", r)
	}
	r = s.PersonalChannel(ctx, 42, -1007)
	if r.Source != SourceTask || r.Status != profiles.StatusOK || ch.calls != 3 {
		t.Fatalf("second = %+v calls=%d", r, ch.calls)
	}
	if l, _ := s.Lookups().Take(); l == 0 || s.Lookups().used != 1 {
		t.Fatalf("lookup budget used by personal channel: %d", s.Lookups().used)
	}
	var n int
	for _, u := range s.Uses() {
		if u.Kind == string(profiles.KindPersonalChannel) {
			n++
			if u.Target != "42:-1007" {
				t.Fatalf("use = %+v", u)
			}
		}
	}
	if n != 2 {
		t.Fatalf("uses = %+v", s.Uses())
	}
}

func TestPersonalChannelPartial(t *testing.T) {
	ctx := context.Background()
	for name, ch := range map[string]*fakeChannel{
		"post":  {post: goodPost(), failPost: true},
		"count": {post: goodPost(), failCount: true},
		"info":  {post: goodPost(), failInfo: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newChannelService(t, ch).Session(7001, Limit{}).PersonalChannel(ctx, 42, -1007)
			if r.Status != profiles.StatusOK {
				t.Fatalf("= %+v", r)
			}
			if (r.Post == nil) != ch.failPost || (r.Subscribers == nil) != ch.failCount || (r.Description == nil) != ch.failInfo {
				t.Fatalf("= %+v", r)
			}
		})
	}
}

func TestPersonalChannelAllFailed(t *testing.T) {
	ch := &fakeChannel{failPost: true, failCount: true, failInfo: true}
	r := newChannelService(t, ch).Session(7001, Limit{}).PersonalChannel(context.Background(), 42, -1007)
	if r.Status != profiles.StatusFailed {
		t.Fatalf("= %+v", r)
	}
}

func TestPersonalChannelOtherChannelPost(t *testing.T) {
	p := goodPost()
	p.ChatID = -999
	r := newChannelService(t, &fakeChannel{post: p}).Session(7001, Limit{}).PersonalChannel(context.Background(), 42, -1007)
	if r.Status != profiles.StatusOK || r.Post != nil || r.Subscribers == nil {
		t.Fatalf("= %+v", r)
	}
}
