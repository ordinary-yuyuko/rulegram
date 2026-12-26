package nodes

import (
	"reflect"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/material"
)

func sampleValue(typ string) Value {
	switch typ {
	case TypeParticipant:
		return ParticipantValue{ID: 7, Name: "A", Username: "a", IsBot: true, IsPremium: true, Bio: new("hi"),
			PersonalChannel: &PersonalChannel{ID: -100, Title: "t", Username: "c", Subscribers: 3, Description: "d"}, ChannelLooked: true}
	case TypeMessage:
		return MessageValue{Message: &material.Message{ID: 5, Text: "x"}}
	case TypeMemberJoin:
		return JoinValue{Join: &material.Join{Member: material.Person{ID: 1}, Actor: material.Person{ID: 1}}}
	case TypeJoinRequest:
		return JoinRequestValue{JoinRequest: &material.JoinRequest{Applicant: material.Person{ID: 1}, Bio: "b"}}
	}
	return nil
}

func TestFieldTableShapesMatchValues(t *testing.T) {
	for typ := range FieldTable {
		sh, val := ExprValue(sampleValue(typ), typ, material.Chat{})
		m, ok := val.(map[string]any)
		if !ok || sh.Kind != condexpr.KindStruct || len(m) != len(sh.Fields) {
			t.Fatalf("%s: shape %+v value %#v", typ, sh, val)
		}
		for name, fs := range sh.Fields {
			v, ok := m[name]
			if !ok {
				t.Errorf("%s.%s missing in value", typ, name)
				continue
			}
			var good bool
			switch fs.Kind {
			case condexpr.KindNumber:
				_, good = v.(int64)
			case condexpr.KindBool:
				_, good = v.(bool)
			case condexpr.KindList:
				_, good = v.([]string)
			case condexpr.KindString:
				_, good = v.(string)
			case condexpr.KindStruct:
				var nm map[string]any
				nm, good = v.(map[string]any)
				good = good && len(nm) == len(fs.Fields)
			case condexpr.KindAny:
			}
			if !good {
				t.Errorf("%s.%s = %#v for %s", typ, name, v, fs.Kind)
			}
		}
		nsh, nval := ExprValue(nil, typ, material.Chat{})
		if nval != nil || !reflect.DeepEqual(nsh, sh) {
			t.Errorf("%s nil: %+v %#v", typ, nsh, nval)
		}
	}
}

func msgFields(t *testing.T, m *material.Message, chat material.Chat) map[string]any {
	t.Helper()
	_, v := ExprValue(MessageValue{Message: m}, TypeMessage, chat)
	return v.(map[string]any)
}

func TestMessageFields(t *testing.T) {
	text := "😀https://a.b x t.me/q @spam bob"
	u16 := func(s string) int { return len([]rune(s)) + strings.Count(s, "😀") }
	urlAt := u16("😀")
	m := &material.Message{ID: 9, Date: 1700000000, Text: material.OptString(text), EditDate: 3,
		Entities: []material.Entity{
			{Type: "url", Offset: urlAt, Length: 11},
			{Type: "text_link", Offset: u16("😀https://a.b "), Length: 1, URL: "https://tl.example"},
			{Type: "url", Offset: u16("😀https://a.b x "), Length: 6},
			{Type: "mention", Offset: u16("😀https://a.b x t.me/q "), Length: 5},
			{Type: "text_mention", Offset: u16("😀https://a.b x t.me/q @spam "), Length: 3, User: &material.Person{ID: 3}},
		},
		Buttons: [][]material.Button{{{Text: "go", URL: new("https://btn.example")}}},
	}
	f := msgFields(t, m, material.Chat{ID: -1001234, Type: "supergroup", Username: new("pub")})
	if want := []string{"https://a.b", "https://tl.example", "t.me/q", "https://btn.example"}; !reflect.DeepEqual(f["links"], want) {
		t.Errorf("links %v", f["links"])
	}
	if want := []string{"@spam"}; !reflect.DeepEqual(f["mentions"], want) {
		t.Errorf("mentions %v", f["mentions"])
	}
	if f["id"] != int64(9) || f["date"] != int64(1700000000) || f["text"] != text || f["is_edited"] != true || f["is_forward"] != false || f["has_media"] != false {
		t.Errorf("fields %+v", f)
	}

	photo := &material.Message{ID: 2, Caption: "see t.me/x", CaptionEntities: []material.Entity{{Type: "url", Offset: 4, Length: 6}},
		Media: []material.Media{{Type: "photo"}}}
	f = msgFields(t, photo, material.Chat{})
	if f["text"] != "see t.me/x" || !reflect.DeepEqual(f["links"], []string{"t.me/x"}) || f["has_media"] != true {
		t.Errorf("caption %+v", f)
	}

	for _, tc := range []struct {
		chat material.Chat
		want string
	}{
		{material.Chat{ID: -1001234, Type: "supergroup", Username: new("pub")}, "https://t.me/pub/2"},
		{material.Chat{ID: -1001234, Type: "supergroup"}, "https://t.me/c/1234/2"},
		{material.Chat{ID: -55, Type: "group"}, ""},
	} {
		if got := msgFields(t, photo, tc.chat)["link"]; got != tc.want {
			t.Errorf("link %+v = %v", tc.chat, got)
		}
	}
}

func TestJoinFields(t *testing.T) {
	member := material.Person{ID: 1}
	for _, tc := range []struct {
		j    material.Join
		want string
	}{
		{material.Join{Member: member, Actor: member}, material.JoinBySelf},
		{material.Join{Member: member, Actor: member, InviteLink: &material.InviteLink{Name: "官网"}}, material.JoinByInviteLink},
		{material.Join{Member: member, Actor: member, ViaJoinRequest: true}, material.JoinByRequest},
		{material.Join{Member: member, Actor: material.Person{ID: 2}}, material.JoinByAdded},
	} {
		_, v := ExprValue(JoinValue{Join: &tc.j}, TypeMemberJoin, material.Chat{})
		f := v.(map[string]any)
		if f["method"] != tc.want || f["method"] != material.JoinMethod(tc.j) {
			t.Errorf("method %+v = %v", tc.j, f["method"])
		}
	}
	src := &EventSourceConfig{Event: EventMemberJoin}
	sh, _ := mustKind(t, KindEventSource).Shape(src, "")
	errs, _, _ := condexpr.Check(`src.member_join.method == "invite"`, condexpr.Scope{"src": sh})
	if len(errs) != 1 || errs[0].Code != condexpr.CodeValueNotAllowed {
		t.Errorf("method value: %+v", errs)
	}
}

func TestJoinRequestFields(t *testing.T) {
	for _, tc := range []struct {
		r         material.JoinRequest
		bio, link string
	}{
		{material.JoinRequest{Bio: "代发", InviteLink: &material.InviteLink{Name: "官网"}}, "代发", "官网"},
		{material.JoinRequest{}, "", ""},
		{material.JoinRequest{InviteLink: &material.InviteLink{}}, "", ""},
	} {
		_, v := ExprValue(JoinRequestValue{JoinRequest: &tc.r}, TypeJoinRequest, material.Chat{})
		f := v.(map[string]any)
		if f["bio"] != tc.bio || f["invite_link_name"] != tc.link {
			t.Errorf("%+v: %+v", tc.r, f)
		}
	}
	if !TypeAccepts(TypeEvent, TypeJoinRequest) || TypeAccepts(TypeParticipant, TypeJoinRequest) {
		t.Error("event group must include join_request")
	}
}

func TestPersonalChannelField(t *testing.T) {
	sh, _ := TypeShape(TypeParticipant)
	pc := sh.Fields["personal_channel"]
	if pc.Kind != condexpr.KindStruct || !pc.Nullable || len(pc.Fields) != 5 ||
		pc.Fields["id"].Kind != condexpr.KindNumber || pc.Fields["subscribers"].Kind != condexpr.KindNumber ||
		pc.Fields["title"].Kind != condexpr.KindString || pc.Fields["username"].Kind != condexpr.KindString ||
		pc.Fields["description"].Kind != condexpr.KindString {
		t.Fatalf("shape %+v", pc)
	}
	_, v := ExprValue(sampleValue(TypeParticipant), TypeParticipant, material.Chat{})
	want := map[string]any{"id": int64(-100), "title": "t", "username": "c", "subscribers": int64(3), "description": "d"}
	if got := v.(map[string]any)["personal_channel"]; !reflect.DeepEqual(got, want) {
		t.Errorf("value %#v", got)
	}
	_, v = ExprValue(ParticipantValue{ID: 1}, TypeParticipant, material.Chat{})
	if got, ok := v.(map[string]any)["personal_channel"]; !ok || got != nil {
		t.Errorf("empty %#v %v", got, ok)
	}
}
