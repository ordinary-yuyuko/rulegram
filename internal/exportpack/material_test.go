package exportpack

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/material"
)

//go:fix inline
func sp(s string) *string { return new(s) }

func materialCases(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	bob := material.Person{ID: 11, Name: "Bob @w", Username: new("bob"), IsPremium: true}
	carol := material.Person{ID: 12, Name: "Carol"}
	msg := &material.Message{
		ID: 5, From: &bob,
		Text:     "hi @alice see https://t.me/dave now ＠wide",
		Entities: []material.Entity{{Type: "custom_emoji", Offset: 0, Length: 1, CustomEmojiID: "ce1"}},
		Caption:  "cap t.me/erin",
		Media: []material.Media{
			{Type: "photo", Files: []material.File{{Role: material.RoleOriginal, FileUniqueID: "u1"}}},
			{Type: "sticker", Emoji: "😀", SetName: "set", Format: material.StickerAnimated, Files: []material.File{{FileUniqueID: "u2"}}},
			{Type: "document", FileName: "a.pdf", MimeType: "application/pdf"},
			{Type: "audio", Title: "song @w", Performer: "band @w", Duration: 3},
			{Type: "document", FileName: "b @w.pdf"},
			{Type: "poll", Question: "why"},
		},
		Buttons:       [][]material.Button{{{Text: "go", URL: new("https://t.me/frank")}, {Text: "go", URL: new("https://t.me/frank")}}, {{Text: "plain @w"}}},
		ForwardOrigin: &material.Origin{Type: "user", Name: "Gina @w", Username: new("gina")},
		ViaBot:        &material.Person{ID: 13, Name: "Helper", Username: new("helperbot"), IsBot: true},
		Quote:         new("quoted"),
		Reply:         &material.Message{ID: 4, SenderChat: &material.Chat{ID: -1009, Type: "channel", Title: "Chan", Username: new("chan")}, Text: "old"},
	}
	ref := func(kind, name string) *material.RefProfile {
		return &material.RefProfile{Kind: kind, Name: name, About: name + " about", Audience: "1k",
			Links: []material.BioLink{{Text: "@x", Profile: &material.RefProfile{Kind: "user", Name: "X", About: "x bio"}}, {Text: "@gone"}}}
	}
	channel := &material.ChannelMaterial{Title: "My @w", Username: "mych", Subscribers: 9, Description: "desc @w",
		LatestPost: &material.ChannelPost{Date: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Text: "post @w"}}
	extra := material.Extra{
		SenderProfile: &material.Profile{Bio: new("my bio"), EmojiStatus: "st1"},
		References:    map[string]*material.RefProfile{"username:w": ref("channel", "W"), "username:wide": ref("channel", "Wide"), "username:alice": ref("user", "Alice"), "username:dave": ref("channel", "Dave"), "username:frank": ref("group", "Frank")},
		BioLinks:      map[string][]material.BioLink{material.BlockSender: {{Text: "@y", Profile: ref("user", "Y")}}, material.BlockMember: {{Text: "@z"}}},
		Channel:       map[string]*material.ChannelMaterial{material.BlockSender: channel, material.BlockMember: nil},
		StickerSets:   map[string]string{"set": "pack @w", "emo": "emo @w"},
		CustomEmoji:   map[string]string{"ce1": "emo", "st1": "emo"},
		Images: map[string]material.ImageRefs{
			material.ImageSenderAvatar: {Image: "i_av"}, material.ImageChannelAvatar: {Image: "i_cav"}, material.ImageChannelPost: {Image: "i_post"},
			"u1": {Image: "i1", Thumbnail: true}, "u2": {Image: "i2", Last: "i3", Frames: true},
		},
	}
	render := func(s material.Snapshot, blocks []string, e material.Extra) json.RawMessage {
		raw, err := material.Render(s, blocks, e)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	return map[string]json.RawMessage{
		"message": render(material.Snapshot{Event: material.EventMessage, Message: msg}, []string{material.BlockSender, material.BlockReply, material.BlockMessage}, extra),
		"no_reply": render(material.Snapshot{Event: material.EventMessage, Message: &material.Message{ID: 1, SenderChat: &material.Chat{ID: -1001, Title: "G"}}},
			[]string{material.BlockSender, material.BlockReply, material.BlockMessage}, material.Extra{SenderProfile: &material.Profile{Description: new("d")}}),
		"join_added": render(material.Snapshot{Event: material.EventMemberJoin, Join: &material.Join{Member: carol, Actor: bob}},
			[]string{material.BlockMember, material.BlockJoin}, extra),
		"join_link": render(material.Snapshot{Event: material.EventMemberJoin, Join: &material.Join{Member: carol, Actor: carol, InviteLink: &material.InviteLink{Name: "lnk", Creator: bob}}},
			[]string{material.BlockMember, material.BlockJoin}, material.Extra{}),
		"join_request": render(material.Snapshot{Event: material.EventJoinRequest, JoinRequest: &material.JoinRequest{Applicant: carol, Bio: "jr bio", InviteLink: &material.InviteLink{Name: "lnk2", Creator: bob}}},
			[]string{material.BlockMember, material.BlockJoinRequest}, extra),
	}
}

func asAny(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return v
}

func exportMaterial(t *testing.T, raw json.RawMessage) []byte {
	t.Helper()
	b, err := json.Marshal((&row{}).material(raw))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMaterialShape(t *testing.T) {
	for name, raw := range materialCases(t) {
		got := exportMaterial(t, raw)
		if !reflect.DeepEqual(asAny(t, got), asAny(t, raw)) {
			t.Errorf("%s:\n got %s\nwant %s", name, got, raw)
		}
	}
	all := string(materialCases(t)["message"])
	for _, s := range []string{`"profiles"`, `"profile"`, `"personal_channel"`, `"frames"`, `"image_source"`, `"forwarded_from"`, `"via_bot"`, `"quote"`, `"avatar"`, `"latest_post"`, `"links"`, `"description"`, `"set_title"`, `"set_title_links"`, `"name_links"`, `"emoji_status_pack"`, `"title_links"`, `"description_links"`, `"text_links"`, `"file_name_links"`, `"performer_links"`, `"via_bot_links"`, `"forwarded_from_links"`, `"emoji_packs"`} {
		if !strings.Contains(all, s) {
			t.Errorf("material case does not exercise %s", s)
		}
	}
}

func TestMaterialUnknownKeys(t *testing.T) {
	raw := json.RawMessage(`{"zz_top":1,"sender":{"name":"a","username":null,"is_bot":false,"is_premium":false,"zz_sender":"x"},` +
		`"message":[{"type":"text","text":"t","zz_seg":"y","media":[{"type":"photo","zz_media":1}]}],"join":{"method":"self","zz_join":2}}`)
	got := string(exportMaterial(t, raw))
	if strings.Contains(got, "zz_") {
		t.Fatalf("unknown keys kept: %s", got)
	}
	if !strings.Contains(got, `"text":"t"`) {
		t.Fatalf("known keys lost: %s", got)
	}
}

func TestMaterialUndecodable(t *testing.T) {
	for _, raw := range []string{``, `null`, `"oops"`, `[1]`, `{"message":5}`, `{"sender":"x"}`} {
		if got := string(exportMaterial(t, json.RawMessage(raw))); got != "null" {
			t.Errorf("%q -> %s", raw, got)
		}
	}
	fx := newFixture(t)
	fx.Trace.Steps[0].Decision.Material = json.RawMessage(`{"message":"broken"}`)
	_, m := buildLine(t, fx)
	dec := m["trace"].(map[string]any)["steps"].([]any)[0].(map[string]any)["decision"].(map[string]any)
	if v, ok := dec["material"]; !ok || v != nil {
		t.Fatalf("material = %v (present %v)", v, ok)
	}
}
