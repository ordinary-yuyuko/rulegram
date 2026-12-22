package actions_test

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/ordinary-yuyuko/rulegram/internal/actions"
	"github.com/ordinary-yuyuko/rulegram/internal/telegram"
)

func TestComposeGroup(t *testing.T) {
	zhang := actions.Mention{TgID: 1, Name: "张三", Username: "zhang"}
	cases := []struct {
		name      string
		mentions  []actions.Mention
		body      string
		text      string
		entities  []telegram.Entity
		truncated bool
	}{
		{"username", []actions.Mention{zhang}, "你好", "@zhang 你好", nil, false},
		{"text mention", []actions.Mention{{TgID: 1, Name: "张三"}}, "你好", "张三 你好",
			[]telegram.Entity{{Offset: 0, Length: 2, UserID: 1}}, false},
		{"astral offset", []actions.Mention{{TgID: 1, Name: "😀张"}, {TgID: 2, Name: "李四"}}, "x", "😀张 李四 x",
			[]telegram.Entity{{Offset: 0, Length: 3, UserID: 1}, {Offset: 4, Length: 2, UserID: 2}}, false},
		{"same id twice", []actions.Mention{{TgID: 1, Name: "张三"}, {TgID: 1, Name: "张三"}}, "", "张三",
			[]telegram.Entity{{Offset: 0, Length: 2, UserID: 1}}, false},
		{"username case", []actions.Mention{{Username: "Someone"}, {Username: "someone"}}, "", "@Someone", nil, false},
		{"id and username dedup", []actions.Mention{zhang, {TgID: 1, Name: "张三"}, {Username: "ZHANG"}}, "", "@zhang", nil, false},
		{"channel", []actions.Mention{{TgID: -1009, Name: "频道", IsChannel: true}}, "hi", "频道 hi", nil, false},
		{"empty name", []actions.Mention{{TgID: 42}}, "", "42", []telegram.Entity{{Offset: 0, Length: 2, UserID: 42}}, false},
		{"only mentions", []actions.Mention{zhang}, "", "@zhang", nil, false},
		{"only body", nil, "你好", "你好", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := actions.ComposeGroup(c.mentions, c.body)
			if got.Text != c.text || !reflect.DeepEqual(got.Entities, c.entities) || got.Truncated != c.truncated {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestComposeGroupIgnoresSource(t *testing.T) {
	plain := []actions.Mention{{TgID: 1, Name: "张三"}, {TgID: 1, Name: "张三"}, {TgID: 2, Name: "李四", Username: "li"}, {Username: "li"}}
	sourced := []actions.Mention{
		{TgID: 1, Name: "张三", Source: actions.MentionEvent},
		{TgID: 1, Name: "张三", Source: actions.MentionAdmins},
		{TgID: 2, Name: "李四", Username: "li", Source: actions.MentionAdmins},
		{Username: "li", Source: actions.MentionFixed},
	}
	want := actions.ComposeGroup(plain, "你好")
	got := actions.ComposeGroup(sourced, "你好")
	if got.Text != "张三 @li 你好" || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestComposeGroupTruncate(t *testing.T) {
	got := actions.ComposeGroup([]actions.Mention{{TgID: 1, Name: "张三"}}, strings.Repeat("字", 5000))
	units := utf16.Encode([]rune(got.Text))
	if len(units) != actions.MaxMessageLen || !strings.HasSuffix(got.Text, "…") || !got.Truncated || !strings.HasPrefix(got.Text, "张三 字") {
		t.Fatalf("len %d truncated %v", len(units), got.Truncated)
	}

	got = actions.ComposeGroup(nil, "ab"+strings.Repeat("😀", 3000))
	units = utf16.Encode([]rune(got.Text))
	if len(units) != actions.MaxMessageLen-1 || !strings.HasSuffix(got.Text, "😀…") || !got.Truncated {
		t.Fatalf("surrogate: len %d tail %q", len(units), got.Text[len(got.Text)-8:])
	}

	exact := strings.Repeat("a", actions.MaxMessageLen)
	if got := actions.ComposeGroup(nil, exact); got.Truncated || got.Text != exact {
		t.Fatal("exact 4096 truncated")
	}
}

func TestComposeDM(t *testing.T) {
	base := actions.DMParts{Lang: "zh-hans", GroupTitle: "G", BlueprintName: "B", Body: "正文"}
	cases := []struct {
		name string
		mod  func(p *actions.DMParts)
		text string
	}{
		{"zh body only", nil, "来自群「G」的蓝图「B」\n\n正文"},
		{"en", func(p *actions.DMParts) { p.Lang = "en" }, "From blueprint \"B\" in group \"G\"\n\n正文"},
		{"ja is english", func(p *actions.DMParts) { p.Lang = "ja" }, "From blueprint \"B\" in group \"G\"\n\n正文"},
		{"about link", func(p *actions.DMParts) { p.AboutURL = "https://t.me/c/1/7" }, "来自群「G」的蓝图「B」\n\n正文\n\nhttps://t.me/c/1/7"},
		{"about deleted", func(p *actions.DMParts) { p.AboutURL = "https://t.me/c/1/7"; p.AboutDeleted = true },
			"来自群「G」的蓝图「B」\n\n正文\n\n这条消息已删除，48 小时内可在群的「最近操作」里看到"},
		{"record and merged", func(p *actions.DMParts) { p.RecordURL = "https://x/r"; p.Merged = 2 },
			"来自群「G」的蓝图「B」\n\n正文\n\n执行记录：https://x/r\n另有 2 条"},
		{"all lines", func(p *actions.DMParts) { p.AboutURL = "L"; p.RecordURL = "R"; p.Merged = 2 },
			"来自群「G」的蓝图「B」\n\n正文\n\nL\n执行记录：R\n另有 2 条"},
		{"empty body", func(p *actions.DMParts) { p.Body = ""; p.AboutURL = "L" }, "来自群「G」的蓝图「B」\n\nL"},
		{"empty body only", func(p *actions.DMParts) { p.Body = "" }, "来自群「G」的蓝图「B」"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := base
			if c.mod != nil {
				c.mod(&p)
			}
			if got := actions.ComposeDM(p); got.Text != c.text || got.Truncated || got.Entities != nil {
				t.Fatalf("got %q", got.Text)
			}
		})
	}
	p := base
	p.Body, p.AboutURL, p.RecordURL, p.Merged = strings.Repeat("字", 5000), "https://t.me/c/1/7", "https://x/r", 2
	got := actions.ComposeDM(p)
	if n := len(utf16.Encode([]rune(got.Text))); n != actions.MaxMessageLen || !got.Truncated ||
		!strings.HasPrefix(got.Text, "来自群「G」的蓝图「B」\n\n字") || !strings.HasSuffix(got.Text, "…\n\nhttps://t.me/c/1/7\n执行记录：https://x/r\n另有 2 条") {
		t.Fatalf("truncated len %d", n)
	}
}
