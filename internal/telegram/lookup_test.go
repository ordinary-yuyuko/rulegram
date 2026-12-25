package telegram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/testutil/faketg"
)

func TestLookupUsername(t *testing.T) {
	fake := faketg.New(t)
	fake.NewGroup(-1001, "Group Title", models.ChatTypeSupergroup)
	fake.AddBotSilently(-1001, 1)
	fake.SetChatDescription(-1001, "group intro")
	fake.SetUsername(-1001, "MyGroup")
	fake.SetUserBio(7, "user bio")
	fake.SetUserName(7, "Ann", "Lee")
	fake.SetUsername(7, "ann")
	fake.SetUserBio(8, "bot bio")
	fake.SetUserName(8, "Helper", "")
	fake.SetUsername(8, "helper_bot")
	fake.SetChatDescription(-100777, "channel intro")
	fake.SetUsername(-100777, "chan")
	fake.SetUsernameAlias("renamed", "ann")
	c := newTestClient(t, fake)
	ctx := context.Background()

	cases := []struct {
		name, status, kind, title, bio string
		id                             int64
	}{
		{"MYGROUP", ProfileOK, ReferenceGroup, "Group Title", "group intro", -1001},
		{"ann", ProfileOK, ReferenceUser, "Ann Lee", "user bio", 7},
		{"helper_bot", ProfileOK, ReferenceBot, "Helper", "bot bio", 8},
		{"chan", ProfileOK, ReferenceChannel, "", "channel intro", -100777},
		{"renamed", ProfileNotFound, "", "", "", 0},
		{"nobody", ProfileNotFound, "", "", "", 0},
	}
	for _, tc := range cases {
		r, status, _ := c.LookupUsername(ctx, tc.name)
		if status != tc.status || r.Kind != tc.kind || r.Name != tc.title || r.Bio != tc.bio || r.ID != tc.id {
			t.Errorf("%s: %+v %s", tc.name, r, status)
		}
	}
	calls := fake.Calls("getChat")
	if calls[0].Params["chat_id"] != "@MYGROUP" {
		t.Errorf("chat_id = %q", calls[0].Params["chat_id"])
	}
	if r, _, _ := c.LookupUsername(ctx, "ann"); r.Username != "ann" {
		t.Errorf("username = %q", r.Username)
	}
}

func TestLookupUsernameZeroID(t *testing.T) {
	fake := faketg.New(t)
	fake.SetUsername(0, "ghost")
	c := newTestClient(t, fake)
	if _, status, _ := c.LookupUsername(context.Background(), "ghost"); status != ProfileNotFound {
		t.Errorf("status = %s", status)
	}
}

func TestLookupUsernameServerError(t *testing.T) {
	fake := faketg.New(t)
	fake.SetUserBio(7, "b")
	fake.SetUsername(7, "ann")
	fake.FailNext("getChat", 0, 1, 500, 0)
	c := newTestClient(t, fake)
	if _, status, err := c.LookupUsername(context.Background(), "ann"); status != ProfileFailed || err == nil {
		t.Errorf("status = %s err = %v", status, err)
	}
}

func TestPersonalChannelPost(t *testing.T) {
	fake := faketg.New(t)
	fake.SetPersonalPosts(7, []models.Message{
		{ID: 3, Date: 100, Chat: models.Chat{ID: -100500, Type: models.ChatTypeChannel}, Text: "t", Caption: "c",
			Photo: []models.PhotoSize{{FileID: "s", FileUniqueID: "su", Width: 90, Height: 90, FileSize: 10}, {FileID: "b", FileUniqueID: "bu", Width: 800, Height: 600, FileSize: 900}}},
	})
	c := newTestClient(t, fake)
	ctx := context.Background()
	p, st, err := c.PersonalChannelPost(ctx, 7)
	if st != ProfileOK || err != nil || p.ChatID != -100500 || p.ID != 3 || p.Date != 100 || p.Text != "t" || p.Caption != "c" || len(p.Photo) != 2 || p.Photo[1] != (PhotoSize{FileID: "b", FileUniqueID: "bu", Width: 800, Height: 600, FileSize: 900}) {
		t.Fatalf("%+v %s %v", p, st, err)
	}
	if calls := fake.Calls("getUserPersonalChatMessages"); calls[0].Params["limit"] != "1" || calls[0].Params["user_id"] != "7" {
		t.Fatalf("params = %v", calls[0].Params)
	}
	if _, st, _ := c.PersonalChannelPost(ctx, 8); st != ProfileNotFound {
		t.Fatalf("none: %s", st)
	}
	fake.FailNext("getUserPersonalChatMessages", 7, 1, 500, 0)
	if _, st, _ := c.PersonalChannelPost(ctx, 7); st != ProfileFailed {
		t.Fatalf("fail: %s", st)
	}
}

func TestMemberCount(t *testing.T) {
	fake := faketg.New(t)
	fake.SetMemberCount(-100500, 42)
	c := newTestClient(t, fake)
	ctx := context.Background()
	if n, st, _ := c.MemberCount(ctx, -100500); n != 42 || st != ProfileOK {
		t.Fatalf("%d %s", n, st)
	}
	if len(fake.Calls("getChatMemberCount")) != 1 {
		t.Fatal("no getChatMemberCount")
	}
	if _, st, _ := c.MemberCount(ctx, -100999); st != ProfileNotFound {
		t.Fatalf("missing: %s", st)
	}
	fake.FailNext("getChatMemberCount", 0, 1, 500, 0)
	if _, st, _ := c.MemberCount(ctx, -100500); st != ProfileFailed {
		t.Fatalf("fail: %s", st)
	}
}

func TestChannelInfo(t *testing.T) {
	fake := faketg.New(t)
	fake.SetChatDescription(-100500, "intro")
	fake.SetChatAvatar(-100500, "ava", "avau")
	c := newTestClient(t, fake)
	ctx := context.Background()
	info, st, _ := c.ChannelInfo(ctx, -100500)
	if st != ProfileOK || info.Description != "intro" || info.Photo != (ProfilePhoto{BigFileID: "ava", BigFileUniqueID: "avau"}) {
		t.Fatalf("%+v %s", info, st)
	}
	if _, st, _ := c.ChannelInfo(ctx, -100999); st != ProfileNotFound {
		t.Fatalf("missing: %s", st)
	}
	fake.FailNext("getChat", 0, 1, 500, 0)
	if _, st, _ := c.ChannelInfo(ctx, -100500); st != ProfileFailed {
		t.Fatalf("fail: %s", st)
	}
}

func TestChannelInfoIDMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"b","username":"b"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":-100600,"type":"channel","description":"other"}}`))
	}))
	t.Cleanup(srv.Close)
	c, err := New(faketg.Token, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.retry = []time.Duration{time.Millisecond}
	if _, st, _ := c.ChannelInfo(context.Background(), -100500); st != ProfileFailed {
		t.Fatalf("status = %s", st)
	}
}

func TestStickerSet(t *testing.T) {
	fake := faketg.New(t)
	fake.SetStickerSet("SpamPack", "Join @spam now")
	c := newTestClient(t, fake)
	ctx := context.Background()
	for _, tc := range []struct{ name, status, title string }{
		{"SpamPack", ProfileOK, "Join @spam now"},
		{"spampack", ProfileOK, "Join @spam now"},
		{"nopack", ProfileNotFound, ""},
	} {
		s, status, _ := c.StickerSet(ctx, tc.name)
		if status != tc.status || s.Title != tc.title {
			t.Errorf("%s: %+v %s", tc.name, s, status)
		}
	}
	if calls := fake.Calls("getStickerSet"); len(calls) != 3 || calls[0].Params["name"] != "SpamPack" {
		t.Errorf("calls %+v", calls)
	}
}

func TestCustomEmojiSet(t *testing.T) {
	fake := faketg.New(t)
	fake.SetCustomEmoji("e1", "EmoPack")
	fake.SetCustomEmoji("e2", "")
	c := newTestClient(t, fake)
	ctx := context.Background()
	for _, tc := range []struct{ id, status, set string }{
		{"e1", ProfileOK, "EmoPack"},
		{"e2", ProfileNotFound, ""},
		{"nope", ProfileNotFound, ""},
	} {
		set, status, _ := c.CustomEmojiSet(ctx, tc.id)
		if status != tc.status || set != tc.set {
			t.Errorf("%s: %q %s", tc.id, set, status)
		}
	}
	if calls := fake.Calls("getCustomEmojiStickers"); len(calls) != 3 || calls[0].Params["custom_emoji_ids"] != `["e1"]` {
		t.Errorf("calls %+v", calls)
	}
}

func TestUserProfileEmojiStatus(t *testing.T) {
	fake := faketg.New(t)
	fake.SetUserBio(7, "b")
	fake.SetEmojiStatus(7, "s1", 0)
	fake.SetUserBio(8, "b")
	fake.SetEmojiStatus(8, "s2", int(time.Now().Add(-time.Hour).Unix()))
	fake.SetUserBio(9, "b")
	fake.SetEmojiStatus(9, "s3", int(time.Now().Add(time.Hour).Unix()))
	c := newTestClient(t, fake)
	for id, want := range map[int64]string{7: "s1", 8: "", 9: "s3"} {
		p, status, _ := c.GetUserProfile(context.Background(), id)
		if status != ProfileOK || p.EmojiStatus != want {
			t.Errorf("%d: %+v %s", id, p, status)
		}
	}
}
