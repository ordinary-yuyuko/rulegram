package material

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestScanReferences(t *testing.T) {
	for _, tc := range []struct {
		in   string
		keys []string
		text []string
	}{
		{"找我 @x 或者 t.me/+y", []string{"username:x", "invite:y"}, []string{"@x", "t.me/+y"}},
		{"加 ＠Spam_Ch 了解", []string{"username:spam_ch"}, []string{"@Spam_Ch"}},
		{"加 ﹫spamch", []string{"username:spamch"}, nil},
		{"看 ｔ．ｍｅ／ｓｐａｍｍｅｒ", []string{"username:spammer"}, []string{"t.me/spammer"}},
		{"私 @sp\u200bam\u200d_bot\ufeff 聊", []string{"username:spam_bot"}, []string{"@spam_bot"}},
		{"open tg://resolve?domain=FooBar&start=1 now", []string{"username:foobar"}, nil},
		{"tg://join?invite=AbC", []string{"invite:AbC"}, nil},
		{"tg://resolve?phone=123 tg://msg_url?url=x", nil, nil},
		{"see name_x.t.me now, or https://Other1.t.me/", []string{"username:name_x", "username:other1"}, nil},
		{"https://telegram.dog/foo telegram.dog/+inv telegram.dog/s/bar", []string{"username:foo", "invite:inv", "username:bar"}, nil},
		{"art.me/x t.me/c/1 a@bcd.com x@yy_z t.me/addstickers/p", nil, nil},
		{"@alice @Alice t.me/alice", []string{"username:alice"}, nil},
		{"", nil, nil},
	} {
		got := ScanReferences(tc.in)
		if k := keys(got); !reflect.DeepEqual(k, append([]string{}, tc.keys...)) {
			t.Errorf("ScanReferences(%q) = %v, want %v", tc.in, k, tc.keys)
			continue
		}
		for i, want := range tc.text {
			if got[i].Text != want || got[i].Layer != 1 {
				t.Errorf("ScanReferences(%q)[%d] = %+v, want text %q", tc.in, i, got[i], want)
			}
		}
	}
}

func TestParseExtended(t *testing.T) {
	for _, tc := range []struct {
		in, key string
		ok      bool
	}{
		{"https://t.me/x", "username:x", true},
		{"tg://resolve?domain=abc_d", "username:abc_d", true},
		{"TG://RESOLVE?domain=abc", "username:abc", true},
		{"tg://resolve?domain=1bad", "", false},
		{"tg://join?invite=k", "invite:k", true},
		{"tg://join", "", false},
		{"https://abcd.t.me", "username:abcd", true},
		{"abcd.t.me/anything", "username:abcd", true},
		{"https://a.b.t.me", "", false},
		{"https://telegram.dog/joinchat/k", "invite:k", true},
		{"https://telegram.dog/c/1", "", false},
		{"https://example.com", "", false},
	} {
		got, ok := ParseExtended(tc.in)
		if ok != tc.ok || got.Key != tc.key {
			t.Errorf("ParseExtended(%q) = %+v, %v; want %q, %v", tc.in, got, ok, tc.key, tc.ok)
		}
	}
}

func fieldMsg() Message {
	evil, tgx := "https://evil.example", "tg://resolve?domain=btnx"
	return Message{
		From: &Person{ID: 1, Name: "Alice @alice_ad"},
		Text: "@lbl0 加 ＠wide_ch 或 name_x.t.me contact @tm_user",
		Entities: []Entity{
			{Type: "text_link", Offset: 0, Length: 5, URL: evil},
			{Type: "text_mention", Offset: 31, Length: 16, User: &Person{ID: 9, Name: "Bob"}},
			{Type: "custom_emoji", Offset: 2, Length: 1, CustomEmojiID: "e1"},
		},
		Caption:         "pic",
		CaptionEntities: []Entity{{Type: "custom_emoji", Offset: 0, Length: 1, CustomEmojiID: "e2"}, {Type: "custom_emoji", Offset: 1, Length: 1, CustomEmojiID: "e1"}, {Type: "custom_emoji", Offset: 2, Length: 1, CustomEmojiID: "e3"}, {Type: "custom_emoji", Offset: 2, Length: 1, CustomEmojiID: "e4"}},
		Media: []Media{
			{Type: "sticker", Emoji: "🙂", SetName: "StickPack"},
			{Type: "document", FileName: "join @file_ch.pdf"},
			{Type: "audio", Title: "by @song_ch", Performer: "@perf_ch"},
		},
		Buttons:       [][]Button{{{Text: "@btn_lbl", URL: &tgx}}},
		ForwardOrigin: &Origin{Type: "channel", Name: "Fwd", Username: new("fwd_ch")},
		ViaBot:        &Person{ID: 13, Name: "Helper", Username: new("helperbot"), IsBot: true},
	}
}

func fieldExtra() Extra {
	p := func(name string) *RefProfile { return &RefProfile{Kind: "channel", Name: name, About: "a"} }
	refs := map[string]*RefProfile{}
	for _, k := range []string{"lbl0", "wide_ch", "name_x", "tm_user", "file_ch", "song_ch", "perf_ch", "btn_lbl", "btnx", "fwd_ch", "helperbot", "alice_ad", "pack_ch", "emo_ch", "stat_ch", "pc_title", "pc_desc", "pc_post"} {
		refs["username:"+k] = p(k)
	}
	return Extra{
		SenderProfile: &Profile{Bio: new("b"), EmojiStatus: "s1"},
		References:    refs,
		StickerSets:   map[string]string{"StickPack": "Stickers @pack_ch", "EmoA": "Emo @emo_ch", "EmoB": "Emo B", "StatPack": "St @stat_ch"},
		CustomEmoji:   map[string]string{"e1": "EmoA", "e2": "EmoA", "e3": "EmoB", "s1": "StatPack"},
		Channel: map[string]*ChannelMaterial{BlockSender: {Title: "PC @pc_title", Username: "pc", Description: "d @pc_desc",
			LatestPost: &ChannelPost{Date: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Text: "post @pc_post"}}},
	}
}

func TestPackSources(t *testing.T) {
	sets, emoji := PackSources(msgSnap(fieldMsg()), []string{BlockSender, BlockMessage}, fieldExtra().SenderProfile)
	if !reflect.DeepEqual(sets, []string{"StickPack"}) || !reflect.DeepEqual(emoji, []string{"e1", "e2", "e3", "s1"}) {
		t.Fatalf("sets %v emoji %v", sets, emoji)
	}
	sets, emoji = PackSources(msgSnap(fieldMsg()), []string{BlockSender}, fieldExtra().SenderProfile)
	if len(sets) != 0 || !reflect.DeepEqual(emoji, []string{"s1"}) {
		t.Fatalf("sender only: sets %v emoji %v", sets, emoji)
	}
}

func TestMessageTargets(t *testing.T) {
	got := MessageTargets(msgSnap(fieldMsg()), []string{BlockSender, BlockMessage})
	want := []string{"username:lbl0", "username:wide_ch", "username:name_x", "username:tm_user", "username:btnx", "username:btn_lbl"}
	if !reflect.DeepEqual(keys(got), want) {
		t.Fatalf("MessageTargets = %v, want %v", keys(got), want)
	}
	if r := MessageTargets(msgSnap(fieldMsg()), []string{BlockSender}); len(r) != 0 {
		t.Fatalf("no message block: %v", keys(r))
	}
}

func TestFieldTargets(t *testing.T) {
	got := FieldTargets(msgSnap(fieldMsg()), []string{BlockSender, BlockMessage}, fieldExtra())
	want := []string{"username:pack_ch", "username:emo_ch", "username:fwd_ch", "username:helperbot", "username:file_ch", "username:song_ch", "username:perf_ch",
		"username:alice_ad", "username:stat_ch", "username:pc_title", "username:pc_desc", "username:pc_post"}
	if !reflect.DeepEqual(keys(got), want) {
		t.Fatalf("FieldTargets = %v\nwant %v", keys(got), want)
	}
}

func TestRenderFieldLinks(t *testing.T) {
	m := fieldMsg()
	blocks := []string{BlockSender, BlockMessage}
	got := mustRender(t, msgSnap(m), fieldExtra(), blocks...)
	pj := func(name string) string { return `{"kind":"channel","name":"` + name + `","description":"a"}` }
	link := func(text, name string) string { return `{"text":"` + text + `","profile":` + pj(name) + `}` }
	for _, want := range []string{
		`"name_links":[` + link("@alice_ad", "alice_ad") + `]`,
		`"emoji_status_pack":{"set_name":"StatPack","set_title":"St @stat_ch","set_title_links":[` + link("@stat_ch", "stat_ch") + `]}`,
		`"title_links":[` + link("@pc_title", "pc_title") + `]`,
		`"description_links":[` + link("@pc_desc", "pc_desc") + `]`,
		`"text":"post @pc_post","text_links":[` + link("@pc_post", "pc_post") + `]`,
		`{"type":"link","text":"@lbl0","url":"https://evil.example","text_links":[` + link("@lbl0", "lbl0") + `]}`,
		`"text_links":[` + link("@wide_ch", "wide_ch") + `,` + link("name_x.t.me", "name_x") + `]`,
		`{"type":"mention","text":"contact @tm_user","text_links":[` + link("@tm_user", "tm_user") + `]}`,
		`"set_name":"StickPack","set_title":"Stickers @pack_ch","set_title_links":[` + link("@pack_ch", "pack_ch") + `]`,
		`"file_name":"join @file_ch.pdf","file_name_links":[` + link("@file_ch", "file_ch") + `]`,
		`"title":"by @song_ch","title_links":[` + link("@song_ch", "song_ch") + `]`,
		`"performer":"@perf_ch","performer_links":[` + link("@perf_ch", "perf_ch") + `]`,
		`{"text":"@btn_lbl","link":"1","count":1,"text_links":[` + link("@btn_lbl", "btn_lbl") + `]}`,
		`"profiles":{"1":` + pj("btnx") + `}`,
		`"via_bot":"Helper (@helperbot)","forwarded_from":"Fwd (@fwd_ch)","via_bot_links":[` + link("@helperbot", "helperbot") + `],"forwarded_from_links":[` + link("@fwd_ch", "fwd_ch") + `]`,
		`{"type":"emoji_packs","packs":[{"set_name":"EmoA","set_title":"Emo @emo_ch","set_title_links":[` + link("@emo_ch", "emo_ch") + `]},{"set_name":"EmoB","set_title":"Emo B"}]}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("material lacks %s\n%s", want, got)
		}
	}
	var v any
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatal(err)
	}

	off := Extra{SenderProfile: &Profile{Bio: new("b"), EmojiStatus: "s1"}}
	plain := mustRender(t, msgSnap(m), off, blocks...)
	for _, bad := range []string{"_links", "emoji_packs", "emoji_status_pack", "set_title", `"profile"`} {
		if strings.Contains(plain, bad) {
			t.Errorf("enrichment off material has %s: %s", bad, plain)
		}
	}
}
