package material

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

//go:fix inline
func sp(s string) *string { return new(s) }

func mustRender(t *testing.T, s Snapshot, extra Extra, blocks ...string) string {
	t.Helper()
	raw, err := Render(s, blocks, extra)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	return string(raw)
}

func msgSnap(m Message) Snapshot {
	return Snapshot{V: SchemaVersion, Event: EventMessage, Chat: Chat{ID: -1001, Type: "supergroup"}, Message: &m}
}

func segJSON(t *testing.T, m Message) string {
	t.Helper()
	var out struct {
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal([]byte(mustRender(t, msgSnap(m), Extra{}, BlockMessage)), &out); err != nil {
		t.Fatal(err)
	}
	return string(out.Message)
}

func TestSegments(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  Message
		want string
	}{
		{"emoji surrogate pair before mention",
			Message{Text: "🙂 @firstbot x", Entities: []Entity{{Type: "mention", Offset: 3, Length: 9}}},
			`[{"type":"text","text":"🙂 "},{"type":"mention","text":"@firstbot"},{"type":"text","text":" x"}]`},
		{"combining character",
			Message{Text: "e\u0301 链接", Entities: []Entity{{Type: "text_link", Offset: 3, Length: 2, URL: "https://example.com"}}},
			`[{"type":"text","text":"e` + "\u0301" + ` "},{"type":"link","text":"链接","url":"https://example.com"}]`},
		{"url entity at end",
			Message{Text: "go https://example.com", Entities: []Entity{{Type: "url", Offset: 3, Length: 19}}},
			`[{"type":"text","text":"go "},{"type":"link","text":"https://example.com","url":"https://example.com"}]`},
		{"offset inside surrogate pair is dropped",
			Message{Text: "🙂abc", Entities: []Entity{{Type: "text_link", Offset: 1, Length: 2, URL: "https://x.test"}}},
			`[{"type":"text","text":"🙂abc"}]`},
		{"overlapping entity is dropped",
			Message{Text: "abcdef", Entities: []Entity{{Type: "text_link", Offset: 0, Length: 4, URL: "https://a.test"}, {Type: "text_link", Offset: 2, Length: 4, URL: "https://b.test"}}},
			`[{"type":"link","text":"abcd","url":"https://a.test"},{"type":"text","text":"ef"}]`},
		{"formatting entities are plain text",
			Message{Text: "bold", Entities: []Entity{{Type: "bold", Offset: 0, Length: 4}}},
			`[{"type":"text","text":"bold"}]`},
		{"hidden link",
			Message{Text: "看看 这个", Entities: []Entity{{Type: "text_link", Offset: 3, Length: 2, URL: "https://example.com"}}},
			`[{"type":"text","text":"看看 "},{"type":"link","text":"这个","url":"https://example.com"}]`},
		{"invalid mention entity is plain text",
			Message{Text: "@1bad", Entities: []Entity{{Type: "mention", Offset: 0, Length: 5}}},
			`[{"type":"text","text":"@1bad"}]`},
		{"text_mention",
			Message{Text: "Bob hi", Entities: []Entity{{Type: "text_mention", Offset: 0, Length: 3, User: &Person{ID: 5, Name: "Bob"}}}},
			`[{"type":"mention","text":"Bob"},{"type":"text","text":" hi"}]`},
		{"regex discovery skips email and trims punctuation",
			Message{Text: "mail@example.com 🙂 @adbot https://t.me/examplechannel.", Entities: []Entity{{Type: "mention", Offset: 18, Length: 1}}},
			`[{"type":"text","text":"mail@example.com 🙂 "},{"type":"mention","text":"@adbot"},{"type":"text","text":" "},{"type":"link","text":"https://t.me/examplechannel","url":"https://t.me/examplechannel"},{"type":"text","text":"."}]`},
		{"regex discovery of bare t.me link",
			Message{Text: "join t.me/SomeChannel now"},
			`[{"type":"text","text":"join "},{"type":"link","text":"t.me/SomeChannel","url":"t.me/SomeChannel"},{"type":"text","text":" now"}]`},
		{"lookalike host is not a link",
			Message{Text: "https://t.me.evil.test/x"},
			`[{"type":"text","text":"https://t.me.evil.test/x"}]`},
		{"caption after text with source",
			Message{Text: "hi", Caption: "打开频道", CaptionEntities: []Entity{{Type: "text_link", Offset: 0, Length: 4, URL: "https://t.me/examplechannel/12"}}},
			`[{"type":"text","text":"hi"},{"type":"link","text":"打开频道","url":"https://t.me/examplechannel/12","source":"caption"}]`},
		{"buttons merge same text and url",
			Message{Buttons: [][]Button{{{Text: "加入", URL: new("https://t.me/x")}}, {{Text: "加入", URL: new("https://t.me/x")}}}},
			`[{"type":"buttons","buttons":[{"text":"加入","link":"1","count":2}],"links":{"1":"https://t.me/x"}}]`},
		{"buttons same text different url not merged",
			Message{Buttons: [][]Button{{{Text: "加入", URL: new("https://t.me/a")}, {Text: "加入", URL: new("https://t.me/b")}}}},
			`[{"type":"buttons","buttons":[{"text":"加入","link":"1","count":1},{"text":"加入","link":"2","count":1}],"links":{"1":"https://t.me/a","2":"https://t.me/b"}}]`},
		{"web_app button url and button without url",
			Message{Buttons: [][]Button{{{Text: "打开", URL: new("https://app.test/web")}, {Text: "操作"}}}},
			`[{"type":"buttons","buttons":[{"text":"打开","link":"1","count":1},{"text":"操作","count":1}],"links":{"1":"https://app.test/web"}}]`},
		{"only buttons without url",
			Message{Buttons: [][]Button{{{Text: "操作"}}}},
			`[{"type":"buttons","buttons":[{"text":"操作","count":1}]}]`},
		{"source segment",
			Message{Text: "x", ViaBot: &Person{Name: "Helper", Username: new("helperbot")}, ForwardOrigin: &Origin{Type: "hidden_user", Name: "Ghost"}},
			`[{"type":"text","text":"x"},{"type":"source","via_bot":"Helper (@helperbot)","forwarded_from":"Ghost"}]`},
		{"empty message",
			Message{},
			`[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := segJSON(t, tc.msg); got != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestRenderMessageExample(t *testing.T) {
	m := Message{
		ID: 42, From: &Person{ID: 111, Name: "Alice", Username: new("alice")},
		Text:          "看看 这个",
		Entities:      []Entity{{Type: "text_link", Offset: 3, Length: 2, URL: "https://example.com"}},
		Media:         []Media{{Type: "document", FileName: "a.pdf", MimeType: "application/pdf"}},
		Buttons:       [][]Button{{{Text: "领取", URL: new("https://t.me/x")}}},
		ForwardOrigin: &Origin{Type: "channel", Name: "Some Channel", Username: new("somechan")},
	}
	got := mustRender(t, msgSnap(m), Extra{SenderProfile: &Profile{Bio: new("代购 / 低价")}}, BlockSender, BlockReply, BlockMessage)
	want := `{"sender":{"name":"Alice","username":"alice","is_bot":false,"is_premium":false,"bio":"代购 / 低价"},"reply":null,"message":[{"type":"text","text":"看看 "},{"type":"link","text":"这个","url":"https://example.com"},{"type":"media","media":[{"type":"document","file_name":"a.pdf","mime_type":"application/pdf"}]},{"type":"buttons","buttons":[{"text":"领取","link":"1","count":1}],"links":{"1":"https://t.me/x"}},{"type":"source","forwarded_from":"Some Channel (@somechan)"}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestRenderMessageBlocks(t *testing.T) {
	alice := &Person{ID: 111, Name: "Alice", Username: new("alice")}
	reply := &Message{ID: 7, From: &Person{ID: 9, Name: "Carol"}, Text: "原文"}
	for _, tc := range []struct {
		name   string
		msg    Message
		extra  Extra
		blocks []string
		want   string
	}{
		{"no reply is null", Message{From: alice, Text: "x"}, Extra{}, []string{BlockReply},
			`{"reply":null}`},
		{"reply with quote", Message{From: alice, Text: "x", Reply: reply, Quote: new("原")}, Extra{SenderProfile: &Profile{Bio: new("b")}}, []string{BlockReply},
			`{"reply":{"sender":{"name":"Carol","username":null,"is_bot":false,"is_premium":false},"message":[{"type":"text","text":"原文"}],"quote":"原"}}`},
		{"unchecked blocks absent", Message{From: alice, Text: "x", Reply: reply}, Extra{}, []string{BlockMessage},
			`{"message":[{"type":"text","text":"x"}]}`},
		{"no blocks", Message{From: alice}, Extra{}, nil, `{}`},
		{"no profile has no bio", Message{From: alice}, Extra{}, []string{BlockSender},
			`{"sender":{"name":"Alice","username":"alice","is_bot":false,"is_premium":false}}`},
		{"profile without bio has no bio", Message{From: alice}, Extra{SenderProfile: &Profile{}}, []string{BlockSender},
			`{"sender":{"name":"Alice","username":"alice","is_bot":false,"is_premium":false}}`},
		{"channel sender", Message{From: &Person{ID: 777000, Name: "Telegram"}, SenderChat: &Chat{ID: -100500, Type: "channel", Title: "Chan", Username: new("chan")}},
			Extra{SenderProfile: &Profile{Description: new("频道简介"), Bio: new("ignored")}}, []string{BlockSender},
			`{"sender":{"name":"Chan","username":"chan","is_bot":null,"is_premium":null,"description":"频道简介"}}`},
		{"anonymous admin", Message{From: &Person{ID: 1087968824, Name: "Group", Username: new("GroupAnonymousBot"), IsBot: true}, SenderChat: &Chat{ID: -1001, Type: "supergroup", Title: "本群"}},
			Extra{}, []string{BlockSender},
			`{"sender":{"name":"本群","username":null,"is_bot":null,"is_premium":null}}`},
		{"member blocks ignored for message", Message{From: alice}, Extra{}, []string{BlockMember, BlockJoin}, `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mustRender(t, msgSnap(tc.msg), tc.extra, tc.blocks...); got != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestRenderMemberJoin(t *testing.T) {
	bob := Person{ID: 222, Name: "Bob", IsPremium: true}
	alice := Person{ID: 111, Name: "Alice", Username: new("alice")}
	snap := func(j Join) Snapshot {
		return Snapshot{V: SchemaVersion, Event: EventMemberJoin, Chat: Chat{ID: -1001, Type: "supergroup"}, Join: &j}
	}
	for _, tc := range []struct {
		name  string
		join  Join
		extra Extra
		want  string
	}{
		{"invite link with name", Join{Member: bob, Actor: bob, InviteLink: &InviteLink{Name: "春季活动", Creator: alice}}, Extra{SenderProfile: &Profile{Bio: new("...")}},
			`{"member":{"name":"Bob","username":null,"is_bot":false,"is_premium":true,"bio":"..."},"join":{"method":"invite_link","invite_link_name":"春季活动"}}`},
		{"invite link without name", Join{Member: bob, Actor: bob, InviteLink: &InviteLink{Creator: alice}}, Extra{},
			`{"member":{"name":"Bob","username":null,"is_bot":false,"is_premium":true},"join":{"method":"invite_link"}}`},
		{"added", Join{Member: bob, Actor: alice}, Extra{},
			`{"member":{"name":"Bob","username":null,"is_bot":false,"is_premium":true},"join":{"method":"added","added_by":{"name":"Alice","username":"alice"}}}`},
		{"join request approved by admin", Join{Member: bob, Actor: alice, InviteLink: &InviteLink{Name: "x", Creator: alice}, ViaJoinRequest: true}, Extra{},
			`{"member":{"name":"Bob","username":null,"is_bot":false,"is_premium":true},"join":{"method":"join_request"}}`},
		{"self", Join{Member: bob, Actor: bob}, Extra{},
			`{"member":{"name":"Bob","username":null,"is_bot":false,"is_premium":true},"join":{"method":"self"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mustRender(t, snap(tc.join), tc.extra, BlockMember, BlockJoin); got != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
	if got := mustRender(t, snap(Join{Member: bob, Actor: bob}), Extra{}, BlockSender, BlockMessage); got != `{}` {
		t.Fatalf("message blocks on member_join = %s", got)
	}
}

func TestRenderUnknownBlock(t *testing.T) {
	if _, err := Render(msgSnap(Message{}), []string{"nope"}, Extra{}); err == nil {
		t.Fatal("want error")
	}
}

func TestRenderDeterministic(t *testing.T) {
	m := Message{
		From: &Person{ID: 1, Name: "A"}, Text: "@a t.me/b",
		Buttons: [][]Button{{{Text: "1", URL: new("https://t.me/1")}, {Text: "2", URL: new("https://t.me/2")}, {Text: "3", URL: new("https://t.me/3")}}},
		Reply:   &Message{From: &Person{ID: 2, Name: "B"}, Text: "r"},
	}
	blocks := []string{BlockMessage, BlockSender, BlockReply}
	a, err := Render(msgSnap(m), blocks, Extra{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(msgSnap(m), blocks, Extra{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatalf("not deterministic:\n%s\n%s", a, b)
	}
}

func TestSender(t *testing.T) {
	from := &Person{ID: 1}
	ch := &Chat{ID: -2}
	if p, c := msgSnap(Message{From: from, SenderChat: ch}).Sender(); p != nil || c != ch {
		t.Fatal("sender_chat must win over from")
	}
	if p, c := msgSnap(Message{From: from}).Sender(); p != from || c != nil {
		t.Fatal("from expected")
	}
}

func TestRenderJoinRequest(t *testing.T) {
	bob := Person{ID: 222, Name: "Bob"}
	snap := func(r JoinRequest) Snapshot {
		return Snapshot{V: SchemaVersion, Event: EventJoinRequest, Chat: Chat{ID: -1001, Type: "supergroup"}, JoinRequest: &r}
	}
	for _, tc := range []struct {
		name string
		req  JoinRequest
		want string
	}{
		{"bio and invite link", JoinRequest{Applicant: bob, Bio: "代发", InviteLink: &InviteLink{Name: "官网"}},
			`{"member":{"name":"Bob","username":null,"is_bot":false,"is_premium":false,"bio":"代发"},"join_request":{"invite_link_name":"官网"}}`},
		{"no bio no link", JoinRequest{Applicant: bob},
			`{"member":{"name":"Bob","username":null,"is_bot":false,"is_premium":false},"join_request":{}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mustRender(t, snap(tc.req), Extra{SenderProfile: &Profile{Bio: new("ignored")}}, BlockMember, BlockJoinRequest); got != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
	if got := mustRender(t, snap(JoinRequest{Applicant: bob}), Extra{}, BlockJoin, BlockSender); got != `{}` {
		t.Fatalf("other blocks on join_request = %s", got)
	}
}

func TestRenderReferences(t *testing.T) {
	btn := "https://t.me/btnchan"
	other := "https://example.com"
	m := Message{
		Text:     "@alice 和 @ghost 看 https://example.com",
		Entities: []Entity{{Type: "mention", Offset: 0, Length: 6}},
		Buttons:  [][]Button{{{Text: "进", URL: &btn}, {Text: "外", URL: &other}}},
		From:     &Person{Name: "S"},
	}
	refs := map[string]*RefProfile{
		"username:alice":   {Kind: "user", Name: "Alice", About: "hi", Links: []BioLink{{Text: "@x", Profile: &RefProfile{Kind: "user", Name: "X"}}}},
		"username:btnchan": {Kind: "channel", Name: "频道", About: "每日", Audience: "1 234 subscribers"},
	}
	got := mustRender(t, msgSnap(m), Extra{References: refs}, BlockMessage)
	want := `{"message":[` +
		`{"type":"mention","text":"@alice","profile":{"kind":"user","name":"Alice","bio":"hi","links":[{"text":"@x","profile":{"kind":"user","name":"X","bio":""}}]}},` +
		`{"type":"text","text":" 和 "},{"type":"mention","text":"@ghost","profile":null},` +
		`{"type":"text","text":" 看 https://example.com"},` +
		`{"type":"buttons","buttons":[{"text":"进","link":"1","count":1},{"text":"外","link":"2","count":1}],"links":{"1":"https://t.me/btnchan","2":"https://example.com"},"profiles":{"1":{"kind":"channel","name":"频道","description":"每日","audience":"1 234 subscribers"}}}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if plain := mustRender(t, msgSnap(m), Extra{}, BlockMessage); bytes.Contains([]byte(plain), []byte("profile")) {
		t.Fatalf("nil References: %s", plain)
	}
}

func TestRenderBioLinks(t *testing.T) {
	m := Message{From: &Person{Name: "S"}, Text: "hi"}
	links := map[string][]BioLink{BlockSender: {{Text: "@a", Profile: &RefProfile{Kind: "bot", Name: "A"}}, {Text: "t.me/+z"}}}
	got := mustRender(t, msgSnap(m), Extra{BioLinks: links}, BlockSender)
	want := `{"sender":{"name":"S","username":null,"is_bot":false,"is_premium":false,"links":[{"text":"@a","profile":{"kind":"bot","name":"A","bio":""}},{"text":"t.me/+z","profile":null}]}}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	j := Snapshot{V: SchemaVersion, Event: EventMemberJoin, Chat: Chat{ID: -1}, Join: &Join{Member: Person{Name: "M"}}}
	got = mustRender(t, j, Extra{BioLinks: map[string][]BioLink{BlockMember: {{Text: "@g", Profile: &RefProfile{Kind: "group", Name: "G"}}}}}, BlockMember)
	want = `{"member":{"name":"M","username":null,"is_bot":false,"is_premium":false,"links":[{"text":"@g","profile":{"kind":"group","name":"G","description":""}}]}}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestRenderImages(t *testing.T) {
	m := Message{
		From: &Person{Name: "S"},
		Text: "img_00000000",
		Media: []Media{
			{Type: "photo", Files: []File{orig("p1", 90, 60, 1), orig("p2", 800, 600, 1)}},
			{Type: "document", MimeType: "image/gif", Files: []File{orig("g", 400, 300, 1), thumb("gt")}},
			{Type: "document", MimeType: "image/gif", Files: []File{orig("h", 400, 300, 1)}},
			{Type: "document", MimeType: "image/gif", Files: []File{orig("k", 400, 300, 1), thumb("kt")}},
			{Type: "animation", MimeType: "video/mp4", Files: []File{orig("a", 400, 300, 1), thumb("at")}},
			{Type: "sticker", Files: []File{orig("missing", 512, 512, 1)}},
			{Type: "video"},
		},
		Reply: &Message{From: &Person{Name: "R"}, Media: []Media{{Type: "photo", Files: []File{orig("p2", 800, 600, 1)}}}},
	}
	images := map[string]ImageRefs{
		"up2":             {Image: "img_aaaaaaaa"},
		"ug":              {Image: "img_bbbbbbbb", Last: "img_cccccccc", Frames: true},
		"uh":              {Image: "img_dddddddd", Frames: true},
		"ukt":             {Image: "img_eeeeeeee", Thumbnail: true},
		"uat":             {Image: "img_ffffffff", Thumbnail: true},
		ImageSenderAvatar: {Image: "img_11111111"},
	}
	got := mustRender(t, msgSnap(m), Extra{Images: images}, BlockSender, BlockReply, BlockMessage)
	want := `{"sender":{"name":"S","username":null,"is_bot":false,"is_premium":false,"avatar":"img_11111111"},` +
		`"reply":{"sender":{"name":"R","username":null,"is_bot":false,"is_premium":false},"message":[{"type":"media","media":[{"type":"photo"}]}]},` +
		`"message":[{"type":"text","text":"img_00000000"},{"type":"media","media":[` +
		`{"type":"photo","image":"img_aaaaaaaa"},` +
		`{"type":"document","mime_type":"image/gif","frames":[{"position":"first","image":"img_bbbbbbbb"},{"position":"last","image":"img_cccccccc"}]},` +
		`{"type":"document","mime_type":"image/gif","frames":[{"position":"first","image":"img_dddddddd"}]},` +
		`{"type":"document","mime_type":"image/gif","image":"img_eeeeeeee","image_source":"thumbnail"},` +
		`{"type":"animation","mime_type":"video/mp4","image":"img_ffffffff","image_source":"thumbnail"},` +
		`{"type":"sticker"},{"type":"video"}]}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	plain := mustRender(t, msgSnap(m), Extra{}, BlockSender, BlockReply, BlockMessage)
	for _, s := range []string{"img_a", "img_1", "avatar", "frames", "image_source", "files", "file_id"} {
		if bytes.Contains([]byte(plain), []byte(s)) {
			t.Fatalf("nil Images has %q: %s", s, plain)
		}
	}
}

func TestRenderMediaHidesFilesAndFormat(t *testing.T) {
	m := Message{Media: []Media{{Type: "sticker", Emoji: "🙂", Format: StickerVideo, Files: []File{orig("o", 1, 1, 1)}}}}
	if got, want := segJSON(t, m), `[{"type":"media","media":[{"type":"sticker","emoji":"🙂"}]}]`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestRenderPersonalChannel(t *testing.T) {
	m := Message{From: &Person{Name: "S"}, Text: "hi"}
	ch := &ChannelMaterial{Title: "C", Username: "c", Subscribers: 12, Description: "d",
		LatestPost: &ChannelPost{Date: time.Date(2026, 12, 20, 8, 0, 0, 0, time.FixedZone("x", 3600)), Text: "post"}}
	images := map[string]ImageRefs{ImageChannelAvatar: {Image: "img_22222222"}, ImageChannelPost: {Image: "img_33333333"}}
	got := mustRender(t, msgSnap(m), Extra{Channel: map[string]*ChannelMaterial{BlockSender: ch}, Images: images}, BlockSender)
	want := `{"sender":{"name":"S","username":null,"is_bot":false,"is_premium":false,"personal_channel":{"title":"C","username":"c","subscribers":12,"description":"d",` +
		`"latest_post":{"date":"2026-12-20T07:00:00Z","text":"post","image":"img_33333333"},"avatar":"img_22222222"}}}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	got = mustRender(t, msgSnap(m), Extra{Channel: map[string]*ChannelMaterial{BlockSender: {Title: "C"}}}, BlockSender)
	want = `{"sender":{"name":"S","username":null,"is_bot":false,"is_premium":false,"personal_channel":{"title":"C","username":"","subscribers":0,"description":"","latest_post":null}}}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	got = mustRender(t, msgSnap(m), Extra{Channel: map[string]*ChannelMaterial{}}, BlockSender)
	want = `{"sender":{"name":"S","username":null,"is_bot":false,"is_premium":false,"personal_channel":null}}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	j := Snapshot{V: SchemaVersion, Event: EventMemberJoin, Chat: Chat{ID: -1}, Join: &Join{Member: Person{Name: "M"}}}
	got = mustRender(t, j, Extra{Channel: map[string]*ChannelMaterial{BlockMember: {Title: "C", LatestPost: &ChannelPost{Date: time.Unix(0, 0)}}}}, BlockMember)
	want = `{"member":{"name":"M","username":null,"is_bot":false,"is_premium":false,"personal_channel":{"title":"C","username":"","subscribers":0,"description":"","latest_post":{"date":"1970-01-01T00:00:00Z","text":""}}}}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if plain := mustRender(t, msgSnap(m), Extra{}, BlockSender); bytes.Contains([]byte(plain), []byte("personal_channel")) {
		t.Fatalf("nil Channel: %s", plain)
	}
}

func TestRenderStickerSetTitle(t *testing.T) {
	m := Message{From: &Person{ID: 1, Name: "A"}, Media: []Media{{Type: "sticker", Emoji: "🙂", SetName: "SpamPack"}}}
	ch := &RefProfile{Kind: "channel", Name: "Spam", About: "buy"}
	extra := Extra{References: map[string]*RefProfile{"username:spam": ch}, StickerSets: map[string]string{"SpamPack": "Join @spam"}}
	got := mustRender(t, msgSnap(m), extra, BlockMessage)
	want := `{"message":[{"type":"media","media":[{"type":"sticker","emoji":"🙂","set_name":"SpamPack","set_title":"Join @spam","set_title_links":[{"text":"@spam","profile":{"kind":"channel","name":"Spam","description":"buy"}}]}]}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if got := mustRender(t, msgSnap(m), Extra{}, BlockMessage); strings.Contains(got, "set_title") {
		t.Fatalf("off: %s", got)
	}
}
