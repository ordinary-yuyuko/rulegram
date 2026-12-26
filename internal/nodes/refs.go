package nodes

import (
	"context"
	"strings"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
)

const RunRoot = "run"

var RunShape = condexpr.Shape{Kind: condexpr.KindStruct, Fields: map[string]condexpr.Shape{"at": num}}

type RefInput struct {
	Port     string
	Root     string
	Field    string
	From, To int
	Paths    []string
	In       string
}

type RefText struct {
	Field    string
	Text     string
	Template bool
}

type RefConfig interface {
	RefInputs() []RefInput
	RefTexts() []RefText
}

type refSource struct {
	Ref   string
	Event string
}

func newRefSource(src *Source) refSource {
	var rs refSource
	if src != nil {
		rs.Ref = src.Ref
		if src.Config != nil {
			rs.Event = src.Config.Event
		}
	}
	return rs
}

func (s refSource) has(r RefInput) bool {
	return s.Ref != "" && r.Root == s.Ref
}

func (s refSource) varType(name string) string {
	for _, v := range Events[s.Event].Vars {
		if v.Name == name {
			return v.Type
		}
	}
	return ""
}

func refInputs(refs []condexpr.Ref, src refSource) []RefInput {
	var out []RefInput
	seen := map[string]bool{}
	for _, r := range refs {
		if r.Root == RunRoot && src.Ref != RunRoot {
			continue
		}
		ri := RefInput{Port: r.Root, Root: r.Root, Field: r.Field, From: r.From, To: r.To, Paths: r.Paths}
		if src.has(ri) {
			if r.Field == "" {
				continue
			}
			ri.Port = r.Root + "." + r.Field
		}
		if seen[ri.Port] {
			continue
		}
		seen[ri.Port] = true
		out = append(out, ri)
	}
	return out
}

const (
	lookupProfile = iota
	lookupPersonalChannel
	lookupAdmin
)

var participantLookups = map[string]int{
	"bio":              lookupProfile,
	"personal_channel": lookupPersonalChannel,
	"is_admin":         lookupAdmin,
}

// A failed admin lookup reads as "not an admin": admin-only commands then fail
// closed, and punishing an admin is still refused by the action itself.
func isGroupAdmin(ctx context.Context, env Env, p ParticipantValue) bool {
	if p.IsChannel {
		return false
	}
	admins, err := env.Admins(ctx)
	if err != nil {
		return false
	}
	for _, a := range admins {
		if a.TgID == p.ID {
			return true
		}
	}
	return false
}

func needsLookup(r RefInput, what int) bool {
	for _, p := range r.Paths {
		if p == r.Port {
			return true
		}
		rest, ok := strings.CutPrefix(p, r.Port+".")
		if !ok {
			continue
		}
		field, _, _ := strings.Cut(rest, ".")
		if l, ok := participantLookups[field]; ok && l == what {
			return true
		}
	}
	return false
}

func refValues(ctx context.Context, env Env, src refSource, refs []RefInput, in map[string]Value) (condexpr.Scope, map[string]any) {
	scope := condexpr.Scope{}
	values := map[string]any{}
	scope[RunRoot] = RunShape
	values[RunRoot] = map[string]any{"at": env.RunAt()}
	if src.Ref != "" {
		scope[src.Ref] = condexpr.Shape{Kind: condexpr.KindStruct, Fields: map[string]condexpr.Shape{}}
		values[src.Ref] = map[string]any{}
	}
	chat := env.Snapshot().Chat
	for _, r := range refs {
		v := in[r.Port]
		if p, ok := v.(ParticipantValue); ok {
			if p.Bio == nil {
				bio := ""
				if needsLookup(r, lookupProfile) {
					if lk := env.Profile(ctx, p.ID); lk.Data != nil && lk.Data.Bio != nil {
						bio = *lk.Data.Bio
					}
				}
				p.Bio = &bio
			}
			if !p.ChannelLooked && needsLookup(r, lookupPersonalChannel) {
				p.PersonalChannel = env.PersonalChannel(ctx, p)
				p.ChannelLooked = true
			}
			if !p.AdminLooked && needsLookup(r, lookupAdmin) {
				p.IsAdmin = isGroupAdmin(ctx, env, p)
				p.AdminLooked = true
			}
			v = p
		}
		typ := ""
		if src.has(r) {
			typ = src.varType(r.Field)
		}
		sh, val := ExprValue(v, typ, chat)
		if src.has(r) {
			scope[r.Root].Fields[r.Field] = sh
			values[r.Root].(map[string]any)[r.Field] = val
			continue
		}
		scope[r.Root] = sh
		values[r.Root] = val
	}
	return scope, values
}
