package nodes

import (
	"slices"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/material"
)

type Field struct {
	Name  string
	Shape condexpr.Shape
	value func(v Value, chat material.Chat) any
}

var (
	str   = condexpr.Shape{Kind: condexpr.KindString}
	num   = condexpr.Shape{Kind: condexpr.KindNumber}
	flag  = condexpr.Shape{Kind: condexpr.KindBool}
	slist = condexpr.Shape{Kind: condexpr.KindList}
)

var personalChannelShape = condexpr.Shape{Kind: condexpr.KindStruct, Nullable: true, Fields: map[string]condexpr.Shape{
	"id": num, "title": str, "username": str, "subscribers": num, "description": str,
}}

func personalChannelValue(c *PersonalChannel) any {
	if c == nil {
		return nil
	}
	return map[string]any{"id": c.ID, "title": c.Title, "username": c.Username, "subscribers": c.Subscribers, "description": c.Description}
}

func pv(v Value) ParticipantValue {
	p, _ := v.(ParticipantValue)
	return p
}

func mv(v Value) material.Message {
	if m, ok := v.(MessageValue); ok && m.Message != nil {
		return *m.Message
	}
	return material.Message{}
}

func jv(v Value) material.Join {
	if j, ok := v.(JoinValue); ok && j.Join != nil {
		return *j.Join
	}
	return material.Join{}
}

func rv(v Value) material.JoinRequest {
	if r, ok := v.(JoinRequestValue); ok && r.JoinRequest != nil {
		return *r.JoinRequest
	}
	return material.JoinRequest{}
}

func messageBody(m material.Message) (string, []material.Entity) {
	if m.Text != "" {
		return string(m.Text), m.Entities
	}
	return string(m.Caption), m.CaptionEntities
}

func inviteLinkName(l *material.InviteLink) string {
	if l == nil {
		return ""
	}
	return l.Name
}

var FieldTable = map[string][]Field{
	TypeParticipant: {
		{"id", num, func(v Value, _ material.Chat) any { return pv(v).ID }},
		{"name", str, func(v Value, _ material.Chat) any { return pv(v).Name }},
		{"username", str, func(v Value, _ material.Chat) any { return pv(v).Username }},
		{"is_bot", flag, func(v Value, _ material.Chat) any { return pv(v).IsBot }},
		{"is_premium", flag, func(v Value, _ material.Chat) any { return pv(v).IsPremium }},
		{"is_channel", flag, func(v Value, _ material.Chat) any { return pv(v).IsChannel }},
		{"is_admin", flag, func(v Value, _ material.Chat) any { return pv(v).IsAdmin }},
		{"bio", str, func(v Value, _ material.Chat) any { return deref(pv(v).Bio) }},
		{"personal_channel", personalChannelShape, func(v Value, _ material.Chat) any { return personalChannelValue(pv(v).PersonalChannel) }},
	},
	TypeMessage: {
		{"id", num, func(v Value, _ material.Chat) any { return int64(mv(v).ID) }},
		{"text", str, func(v Value, _ material.Chat) any { t, _ := messageBody(mv(v)); return t }},
		{"date", num, func(v Value, _ material.Chat) any { return int64(mv(v).Date) }},
		{"link", str, func(v Value, chat material.Chat) any { return material.MessageLink(chat, mv(v).ID) }},
		{"is_forward", flag, func(v Value, _ material.Chat) any { return mv(v).ForwardOrigin != nil }},
		{"is_edited", flag, func(v Value, _ material.Chat) any { return mv(v).EditDate != 0 }},
		{"has_media", flag, func(v Value, _ material.Chat) any { return len(mv(v).Media) > 0 }},
		{"links", slist, func(v Value, _ material.Chat) any {
			m := mv(v)
			t, es := messageBody(m)
			return material.EntityLinks(t, es, m.Buttons)
		}},
		{"mentions", slist, func(v Value, _ material.Chat) any { t, es := messageBody(mv(v)); return material.EntityMentions(t, es) }},
	},
	TypeMemberJoin: {
		{"method", condexpr.Shape{Kind: condexpr.KindString, Values: []string{material.JoinBySelf, material.JoinByInviteLink, material.JoinByRequest, material.JoinByAdded}},
			func(v Value, _ material.Chat) any { return material.JoinMethod(jv(v)) }},
		{"invite_link_name", str, func(v Value, _ material.Chat) any { return inviteLinkName(jv(v).InviteLink) }},
	},
	TypeJoinRequest: {
		{"bio", str, func(v Value, _ material.Chat) any { return rv(v).Bio }},
		{"invite_link_name", str, func(v Value, _ material.Chat) any { return inviteLinkName(rv(v).InviteLink) }},
	},
}

var TypeGroups = map[string][]string{
	TypeEvent: {TypeMessage, TypeMemberJoin, TypeJoinRequest},
}

type EventVar struct {
	Name     string
	Type     string
	Nullable bool
}

type EventInfo struct {
	Vars          []EventVar
	Blocks        []string
	DefaultBlocks []string
	ConfigFields  []string
}

var EventOrder = []string{EventMessage, EventMemberJoin, EventJoinRequest}

var Events = map[string]EventInfo{
	EventMessage: {
		Vars: []EventVar{
			{Name: VarMessage, Type: TypeMessage},
			{Name: VarSender, Type: TypeParticipant},
			{Name: VarReplyMessage, Type: TypeMessage, Nullable: true},
			{Name: VarReplySender, Type: TypeParticipant, Nullable: true},
		},
		Blocks:        []string{material.BlockSender, material.BlockReply, material.BlockMessage},
		DefaultBlocks: []string{material.BlockMessage, material.BlockSender},
		ConfigFields:  []string{"edits", "exclude", "sender_profile", "references", "public_pages", "images", "personal_channel"},
	},
	EventMemberJoin: {
		Vars: []EventVar{
			{Name: VarMemberJoin, Type: TypeMemberJoin},
			{Name: VarMember, Type: TypeParticipant},
			{Name: VarInviter, Type: TypeParticipant, Nullable: true},
		},
		Blocks:        []string{material.BlockMember, material.BlockJoin},
		DefaultBlocks: []string{material.BlockMember, material.BlockJoin},
		ConfigFields:  []string{"exclude", "sender_profile", "references", "public_pages", "personal_channel"},
	},
	EventJoinRequest: {
		Vars: []EventVar{
			{Name: VarJoinRequest, Type: TypeJoinRequest},
			{Name: VarApplicant, Type: TypeParticipant},
		},
		Blocks:        []string{material.BlockMember, material.BlockJoinRequest},
		DefaultBlocks: []string{material.BlockMember, material.BlockJoinRequest},
		ConfigFields:  []string{"references", "public_pages", "personal_channel"},
	},
}

func TypeAccepts(in, out string) bool {
	if in == out {
		return true
	}
	return slices.Contains(TypeGroups[in], out)
}

func TypeShape(typ string) (condexpr.Shape, bool) {
	fs, ok := FieldTable[typ]
	if !ok {
		return condexpr.Shape{}, false
	}
	s := condexpr.Shape{Kind: condexpr.KindStruct, Fields: make(map[string]condexpr.Shape, len(fs))}
	for _, f := range fs {
		s.Fields[f.Name] = f.Shape
	}
	return s, true
}

func valueType(v Value) string {
	switch v.(type) {
	case ParticipantValue:
		return TypeParticipant
	case MessageValue:
		return TypeMessage
	case JoinValue:
		return TypeMemberJoin
	case JoinRequestValue:
		return TypeJoinRequest
	}
	return ""
}

func ExprValue(v Value, typ string, chat material.Chat) (condexpr.Shape, any) {
	if d, ok := v.(DecisionValue); ok {
		return d.Shape(), d.Map()
	}
	if kv, ok := v.(KVValue); ok {
		return kv.Cmd.Shape(), kv.Result.Fields
	}
	if t := valueType(v); t != "" {
		typ = t
	}
	sh, ok := TypeShape(typ)
	if !ok {
		return condexpr.Shape{Kind: condexpr.KindAny}, nil
	}
	if v == nil {
		return sh, nil
	}
	m := make(map[string]any, len(FieldTable[typ]))
	for _, f := range FieldTable[typ] {
		m[f.Name] = f.value(v, chat)
	}
	return sh, m
}
