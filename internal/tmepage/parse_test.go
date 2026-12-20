package tmepage

import (
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketme"
)

func mustParse(t *testing.T, p faketme.Page) (Page, bool) {
	t.Helper()
	page, found, err := parse(strings.NewReader(faketme.HTML(p)))
	if err != nil {
		t.Fatal(err)
	}
	return page, found
}

func TestParseKinds(t *testing.T) {
	for name, tc := range map[string]struct {
		in   faketme.Page
		want Page
	}{
		"user":    {faketme.User, Page{Title: "Alice", Description: faketme.User.Description, Kind: "user"}},
		"bot":     {faketme.Bot, Page{Title: "Group Help", Description: "日入5000 进群了解", Kind: "bot"}},
		"channel": {faketme.Channel, Page{Title: "Pavel Durov", Description: "Founder of Telegram.", Extra: "9 937 027 subscribers", Kind: "channel"}},
		"group":   {faketme.Group, Page{Title: "大秦帝国电子越共发情之⑨吧", Extra: "474 members, 12 online", Kind: "group"}},
		"invite":  {faketme.Invite, Page{Title: faketme.Invite.Title, Description: faketme.Invite.Description, Extra: "35 430 members, 609 online", Kind: "group"}},
		"join channel button": {
			faketme.Page{Title: "C", Button: "Join Channel"}, Page{Title: "C", Kind: "channel"},
		},
		"join group button": {
			faketme.Page{Title: "G", Button: "Join Group"}, Page{Title: "G", Kind: "group"},
		},
		"unknown": {
			faketme.Page{Title: "X", Extra: "@x", Button: "View in Telegram"}, Page{Title: "X"},
		},
	} {
		got, found := mustParse(t, tc.in)
		if !found || got != tc.want {
			t.Errorf("%s: found=%v got=%+v", name, found, got)
		}
	}
}

func TestParseMissing(t *testing.T) {
	if got, found := mustParse(t, faketme.Page{}); found || got != (Page{}) {
		t.Fatalf("missing page found: %+v", got)
	}
}

func TestParseDescriptionFallback(t *testing.T) {
	got, _ := mustParse(t, faketme.Page{Title: "A", OGDescription: "line one\tline two", Button: "Send Message"})
	if got.Description != "line one\nline two" {
		t.Fatalf("og fallback: %q", got.Description)
	}
	for _, generic := range []string{"You can contact @examplebot right away.", "You can view and join @Some_group right away."} {
		got, _ := mustParse(t, faketme.Page{Title: "A", OGDescription: generic, Button: "Start Bot"})
		if got.Description != "" {
			t.Errorf("generic %q kept", generic)
		}
		got, _ = mustParse(t, faketme.Page{Title: "A", Description: generic, Button: "Start Bot"})
		if got.Description != "" {
			t.Errorf("generic description %q kept", generic)
		}
	}
	if got, _ := mustParse(t, faketme.DefaultBot); got.Description != "" || got.Kind != "bot" {
		t.Fatalf("default bot: %+v", got)
	}
}

func TestParseLimits(t *testing.T) {
	got, _ := mustParse(t, faketme.Page{
		Title:       strings.Repeat("名", 300),
		Description: strings.Repeat("介", 3000),
		Extra:       strings.Repeat("9", 200) + " members",
		Button:      "Join Group",
	})
	if n := len([]rune(got.Title)); n != 256 {
		t.Errorf("title %d", n)
	}
	if n := len([]rune(got.Description)); n != 2048 {
		t.Errorf("description %d", n)
	}
	if n := len([]rune(got.Extra)); n != 128 {
		t.Errorf("extra %d", n)
	}
}
