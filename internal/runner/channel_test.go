package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

type chTG struct {
	imgTG
	chats      map[int64]int64
	senderFail bool
	allFail    bool
	getChat    []int64
	posts      int
	postBytes  int
}

func (f *chTG) GetUserProfile(ctx context.Context, id int64) (telegram.Profile, string, error) {
	f.getChat = append(f.getChat, id)
	if f.senderFail {
		return telegram.Profile{}, telegram.ProfileFailed, nil
	}
	p, st, err := f.imgTG.GetUserProfile(ctx, id)
	p.Bio = "my bio"
	if ch, ok := f.chats[id]; ok {
		p.PersonalChat = telegram.PersonalChat{ID: ch, Title: "Chan", Username: "chan"}
	}
	return p, st, err
}

func (f *chTG) PersonalChannelPost(_ context.Context, user int64) (telegram.ChannelPost, string, error) {
	f.posts++
	if f.allFail {
		return telegram.ChannelPost{}, telegram.ProfileFailed, nil
	}
	return telegram.ChannelPost{ChatID: f.chats[user], ID: 3, Date: 100, Text: "hello",
		Photo: []telegram.PhotoSize{{FileID: "Fpost", FileUniqueID: "upost", Width: 800, Height: 600, FileSize: f.postBytes}}}, telegram.ProfileOK, nil
}

func (f *chTG) MemberCount(context.Context, int64) (int, string, error) {
	if f.allFail {
		return 0, telegram.ProfileFailed, nil
	}
	return 3, telegram.ProfileOK, nil
}

func (f *chTG) ChannelInfo(context.Context, int64) (telegram.ChannelDetails, string, error) {
	if f.allFail {
		return telegram.ChannelDetails{}, telegram.ProfileFailed, nil
	}
	return telegram.ChannelDetails{Description: "about", Photo: telegram.ProfilePhoto{BigFileID: "Fcav", BigFileUniqueID: "ucav"}}, telegram.ProfileOK, nil
}

type chFixture struct {
	r   *Runner
	tg  *chTG
	llm *acceptLLM
}

func newChFixture(t *testing.T) *chFixture {
	t.Helper()
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	tg := &chTG{imgTG: imgTG{files: map[string][]byte{"upost": testPNG(t, 800, 600, 10), "ucav": testPNG(t, 64, 64, 20), "uav": testPNG(t, 64, 64, 90)},
		status: map[string]telegram.FileStatus{}, avatars: map[int64]string{9: "uav"}},
		chats: map[int64]int64{9: -1009, 5: -1005, 201: -1201}}
	ps := profiles.New(profiles.Options{DB: testdb.Open(t), KV: kv.NewStore(rc), Fetchers: map[profiles.Kind]profiles.Fetcher{
		profiles.KindSender:          profiles.SenderFetcher{Bots: onlyBot[profiles.ProfileGetter]{7001, tg}},
		profiles.KindPersonalChannel: profiles.PersonalChannelFetcher{Bots: onlyBot[profiles.ChannelGetter]{7001, tg}},
	}})
	llm := &acceptLLM{allow: true}
	return &chFixture{r: New(Options{Enrich: enrich.New(enrich.Options{Profiles: ps, Bots: onlyBot[enrich.Downloader]{7001, tg}}), LLMUpstreams: llm}), tg: tg, llm: llm}
}

func (f *chFixture) env(set grants.Set, src nodes.EventSourceConfig) (*env, *records.Trace) {
	ts := newTaskState()
	ts.session = f.r.o.Enrich.Session(7001, enrich.Limit{})
	ts.grants = set
	return f.envIn(ts, src, 1)
}

func (f *chFixture) envIn(ts *taskState, src nodes.EventSourceConfig, id int64) (*env, *records.Trace) {
	tr := &records.Trace{ID: "t1", TaskID: "t1", BlueprintID: id}
	e := envFor(f.r, testGroup(), ts, tr)
	e.src = src
	e.snap = refSnap("")
	e.startEnrichment()
	return e, tr
}

var chSrc = nodes.EventSourceConfig{Event: nodes.EventMessage, PersonalChannel: true}

func TestPersonalChannelValue(t *testing.T) {
	ctx := context.Background()
	noGrant := allGrants()
	noGrant.PersonalChannel = false
	for _, tc := range []struct {
		name    string
		set     grants.Set
		src     nodes.EventSourceConfig
		p       nodes.ParticipantValue
		prep    func(*chTG)
		want    *nodes.PersonalChannel
		getChat int
	}{
		{"off", allGrants(), nodes.EventSourceConfig{Event: nodes.EventMessage}, nodes.ParticipantValue{ID: 9}, nil, nil, 0},
		{"not_granted", noGrant, chSrc, nodes.ParticipantValue{ID: 9}, nil, nil, 0},
		{"channel_identity", allGrants(), chSrc, nodes.ParticipantValue{ID: -1003, IsChannel: true}, nil, nil, 0},
		{"no_channel", allGrants(), chSrc, nodes.ParticipantValue{ID: 77}, nil, nil, 1},
		{"sender_failed", allGrants(), chSrc, nodes.ParticipantValue{ID: 9}, func(g *chTG) { g.senderFail = true }, nil, 1},
		{"all_failed", allGrants(), chSrc, nodes.ParticipantValue{ID: 9}, func(g *chTG) { g.allFail = true }, nil, 1},
		{"ok", allGrants(), chSrc, nodes.ParticipantValue{ID: 9}, nil,
			&nodes.PersonalChannel{ID: -1009, Title: "Chan", Username: "chan", Subscribers: 3, Description: "about"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChFixture(t)
			if tc.prep != nil {
				tc.prep(f.tg)
			}
			e, _ := f.env(tc.set, tc.src)
			got := e.PersonalChannel(ctx, tc.p)
			if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Fatalf("got %+v want %+v", got, tc.want)
			}
			if len(f.tg.getChat) != tc.getChat {
				t.Fatalf("getChat %v", f.tg.getChat)
			}
			if tc.want == nil && tc.name != "all_failed" && f.tg.posts != 0 {
				t.Fatalf("posts %d", f.tg.posts)
			}
		})
	}
}

func TestPersonalChannelBioOffAndOnce(t *testing.T) {
	ctx := context.Background()
	f := newChFixture(t)
	ts := newTaskState()
	ts.session = f.r.o.Enrich.Session(7001, enrich.Limit{})
	ts.grants = allGrants()
	e, tr := f.envIn(ts, chSrc, 1)
	if c := e.PersonalChannel(ctx, nodes.ParticipantValue{ID: 9}); c == nil {
		t.Fatal("no channel")
	}
	if lk := e.Profile(ctx, 9); lk.Status != nodes.ProfileSkipped || lk.Data != nil {
		t.Fatalf("bio off still gave %+v", lk)
	}
	got := e.Enrich(ctx, refSnap("x"), []string{"sender"}, llmupstreams.LLMUpstreamRef{})
	if got.Extra.SenderProfile != nil {
		t.Fatalf("bio in material %+v", got.Extra.SenderProfile)
	}
	if c := got.Extra.Channel["sender"]; c == nil || c.Subscribers != 3 || c.LatestPost == nil || c.LatestPost.Text != "hello" {
		t.Fatalf("channel %+v", got.Extra.Channel)
	}
	e.PersonalChannel(ctx, nodes.ParticipantValue{ID: 5})
	e2, _ := f.envIn(ts, chSrc, 2)
	e2.PersonalChannel(ctx, nodes.ParticipantValue{ID: 9})
	if len(f.tg.getChat) != 2 || f.tg.posts != 2 {
		t.Fatalf("getChat %v posts %d", f.tg.getChat, f.tg.posts)
	}
	_ = tr
	kinds := map[string]bool{}
	for _, u := range e.profiles {
		kinds[u.Kind+"|"+u.Target] = true
	}
	if !kinds["personal_channel|9:-1009"] || !kinds["personal_channel|5:-1005"] {
		t.Fatalf("profiles %+v", e.profiles)
	}
	if len(e2.profiles) == 0 || e2.profiles[len(e2.profiles)-1].Source != records.SourceTask {
		t.Fatalf("second blueprint %+v", e2.profiles)
	}
}

func TestEnrichPersonalChannelBlocks(t *testing.T) {
	ctx := context.Background()
	f := newChFixture(t)
	e, _ := f.env(allGrants(), chSrc)
	snap := refSnap("x")
	snap.Message.Reply = &material.Message{ID: 2, From: &material.Person{ID: 5}}
	got := e.Enrich(ctx, snap, []string{"message", "reply"}, llmupstreams.LLMUpstreamRef{})
	if got.Extra.Channel != nil || len(f.tg.getChat) != 0 {
		t.Fatalf("no participant block: %+v %v", got.Extra.Channel, f.tg.getChat)
	}
	got = e.Enrich(ctx, snap, []string{"sender", "reply"}, llmupstreams.LLMUpstreamRef{})
	if len(got.Extra.Channel) != 1 || got.Extra.Channel["sender"] == nil {
		t.Fatalf("sender %+v", got.Extra.Channel)
	}

	chat := refSnap("x")
	chat.Message.SenderChat = &material.Chat{ID: -1003, Type: "channel"}
	f2 := newChFixture(t)
	e, _ = f2.env(allGrants(), chSrc)
	got = e.Enrich(ctx, chat, []string{"sender"}, llmupstreams.LLMUpstreamRef{})
	if c, ok := got.Extra.Channel["sender"]; c != nil || !ok || f2.tg.posts != 0 {
		t.Fatalf("channel identity %+v posts %d", got.Extra.Channel, f2.tg.posts)
	}

	join := material.Snapshot{V: material.SchemaVersion, Event: material.EventMemberJoin, Chat: material.Chat{ID: -1001},
		Join: &material.Join{Member: material.Person{ID: 5}, Actor: material.Person{ID: 5}}}
	e, _ = f.env(allGrants(), nodes.EventSourceConfig{Event: nodes.EventMemberJoin, PersonalChannel: true})
	if got = e.Enrich(ctx, join, []string{"member"}, llmupstreams.LLMUpstreamRef{}); got.Extra.Channel["member"] == nil {
		t.Fatalf("join %+v", got.Extra.Channel)
	}
	jr := material.Snapshot{V: material.SchemaVersion, Event: material.EventJoinRequest, Chat: material.Chat{ID: -1001},
		JoinRequest: &material.JoinRequest{Applicant: material.Person{ID: 201}}}
	e, _ = f.env(allGrants(), nodes.EventSourceConfig{Event: nodes.EventJoinRequest, PersonalChannel: true})
	if got = e.Enrich(ctx, jr, []string{"member"}, llmupstreams.LLMUpstreamRef{}); got.Extra.Channel["member"] == nil {
		t.Fatalf("join request %+v", got.Extra.Channel)
	}
}

func TestEnrichPersonalChannelImages(t *testing.T) {
	ctx := context.Background()
	f := newChFixture(t)
	src := chSrc
	src.Images = true
	e, tr := f.env(allGrants(), src)
	got := e.Enrich(ctx, refSnap("x"), []string{"sender"}, llmupstreams.LLMUpstreamRef{})
	kinds := map[string]string{}
	for _, it := range tr.Images {
		kinds[it.Kind] = it.Owner
	}
	if kinds[material.KindChannelAvatar] != records.ImageOwnerSender || kinds[material.KindChannelPost] != records.ImageOwnerSender || len(got.Images) != 3 {
		t.Fatalf("images %+v sent %d", tr.Images, len(got.Images))
	}
	mat, _ := material.Render(refSnap("x"), []string{"sender"}, got.Extra)
	for _, k := range []string{material.ImageChannelAvatar, material.ImageChannelPost} {
		if r := got.Extra.Images[k].Image; r == "" || !strings.Contains(string(mat), r) {
			t.Fatalf("%s missing in %s", k, mat)
		}
	}
}

func TestEnrichPersonalChannelPostTooLarge(t *testing.T) {
	f := newChFixture(t)
	f.tg.postBytes = 5 << 20
	src := chSrc
	src.Images = true
	e, tr := f.env(allGrants(), src)
	got := e.Enrich(context.Background(), refSnap("x"), []string{"sender"}, llmupstreams.LLMUpstreamRef{})
	var post *records.ImageEntry
	for i, it := range tr.Images {
		if it.Kind == material.KindChannelPost {
			post = &tr.Images[i]
		}
	}
	if post == nil || post.Status != string(telegram.FileTooLarge) || post.FileUniqueID != "upost" || post.Owner != records.ImageOwnerSender || len(got.Images) != 2 {
		t.Fatalf("images %+v sent %d", tr.Images, len(got.Images))
	}
	if _, ok := got.Extra.Images[material.ImageChannelPost]; ok {
		t.Fatalf("post sent %+v", got.Extra.Images)
	}
}
