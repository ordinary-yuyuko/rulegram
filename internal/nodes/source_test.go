package nodes

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

var sourceBase = map[string]string{
	EventMessage:     `"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true`,
	EventMemberJoin:  `"event":"member_join","exclude":{"bots":true,"added_by_admins":true},"sender_profile":true`,
	EventJoinRequest: `"event":"join_request"`,
}

func switchOf(c *EventSourceConfig, name string) bool {
	switch name {
	case "references":
		return c.References
	case "public_pages":
		return c.PublicPages
	case "images":
		return c.Images
	case "personal_channel":
		return c.PersonalChannel
	}
	panic(name)
}

func TestSourceSwitches(t *testing.T) {
	k := mustKind(t, KindEventSource)
	for _, ev := range EventOrder {
		fields := Events[ev].ConfigFields
		for _, sw := range []string{"references", "public_pages", "images", "personal_channel"} {
			t.Run(ev+"/"+sw, func(t *testing.T) {
				c, errs := k.ParseConfig(json.RawMessage(`{`+sourceBase[ev]+`,"`+sw+`":true}`), nil)
				if !contains(fields, sw) {
					if want := []FieldError{{Path: sw, Code: CodeNotApplicable}}; !reflect.DeepEqual(errs, want) {
						t.Fatalf("errs = %v, want %v", errs, want)
					}
					return
				}
				if errs != nil {
					t.Fatalf("errs = %v", errs)
				}
				sc := c.(*EventSourceConfig)
				for _, other := range []string{"references", "public_pages", "images", "personal_channel"} {
					if switchOf(sc, other) != (other == sw) {
						t.Errorf("%s = %v", other, switchOf(sc, other))
					}
				}
			})
		}
		t.Run(ev+"/missing", func(t *testing.T) {
			c, errs := k.ParseConfig(json.RawMessage(`{`+sourceBase[ev]+`}`), nil)
			if errs != nil {
				t.Fatalf("errs = %v", errs)
			}
			sc := c.(*EventSourceConfig)
			if sc.References || sc.PublicPages || sc.Images || sc.PersonalChannel {
				t.Errorf("missing switches not false: %+v", sc)
			}
		})
	}
}

func TestSourceRoundTrip(t *testing.T) {
	k := mustKind(t, KindEventSource)
	for _, raw := range []string{
		`{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true,"references":true,"public_pages":true,"images":true,"personal_channel":true}`,
		`{"event":"member_join","exclude":{"bots":true,"added_by_admins":true},"sender_profile":true,"references":true,"public_pages":false,"personal_channel":true}`,
		`{"event":"join_request","references":true,"public_pages":false,"personal_channel":false}`,
	} {
		c, errs := k.ParseConfig(json.RawMessage(raw), nil)
		if errs != nil {
			t.Fatalf("%s: %v", raw, errs)
		}
		b, err := json.Marshal(c)
		if err != nil || string(b) != raw {
			t.Errorf("round trip\n got %s\nwant %s (%v)", b, raw, err)
		}
	}
}

func TestSourceConfigFields(t *testing.T) {
	want := map[string]string{
		EventMessage:     "edits,exclude,sender_profile,references,public_pages,images,personal_channel",
		EventMemberJoin:  "exclude,sender_profile,references,public_pages,personal_channel",
		EventJoinRequest: "references,public_pages,personal_channel",
	}
	for ev, w := range want {
		if got := strings.Join(Events[ev].ConfigFields, ","); got != w {
			t.Errorf("%s: %s, want %s", ev, got, w)
		}
	}
}
