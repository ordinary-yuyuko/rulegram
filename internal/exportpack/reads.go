package exportpack

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
)

const (
	classKeep           = "keep"
	classText           = "text"
	classUserIDs        = "user_ids"
	classNames          = "names"
	classProfiles       = "profiles"
	classLinks          = "links"
	classContacts       = "contacts"
	classMessageID      = "message_id"
	classMessageLink    = "message_link"
	classInviteLinkName = "invite_link_name"
	classDecision       = "decision"
	classKV             = "kv"
)

var readFieldClass = map[string]map[string]string{
	nodes.TypeParticipant: {
		"id":               classUserIDs,
		"name":             classNames,
		"username":         classNames,
		"is_bot":           classKeep,
		"is_premium":       classKeep,
		"is_channel":       classKeep,
		"is_admin":         classKeep,
		"bio":              classProfiles,
		"personal_channel": classProfiles,
	},
	nodes.TypeMessage: {
		"id":         classMessageID,
		"text":       classText,
		"date":       classKeep,
		"link":       classMessageLink,
		"is_forward": classKeep,
		"is_edited":  classKeep,
		"has_media":  classKeep,
		"links":      classLinks,
		"mentions":   classContacts,
	},
	nodes.TypeMemberJoin: {
		"method":           classKeep,
		"invite_link_name": classInviteLinkName,
	},
	nodes.TypeJoinRequest: {
		"bio":              classProfiles,
		"invite_link_name": classInviteLinkName,
	},
}

func classifyRead(g *blueprint.Graph, path string) (string, bool) {
	if g == nil || path == "" {
		return "", false
	}
	segs := strings.Split(path, ".")
	var node *blueprint.GraphNode
	for i := range g.Nodes {
		if g.Nodes[i].Ref == segs[0] {
			node = &g.Nodes[i]
			break
		}
	}
	if node == nil {
		if segs[0] == nodes.RunRoot {
			return classKeep, true
		}
		return "", false
	}
	switch node.Kind {
	case nodes.KindDecision:
		return classDecision, true
	case nodes.KindKVRead, nodes.KindKVWrite:
		return classKV, true
	case nodes.KindEventSource:
	default:
		return "", false
	}
	if len(segs) < 3 {
		return "", false
	}
	var cfg struct {
		Event string `json:"event"`
	}
	if json.Unmarshal(node.Config, &cfg) != nil {
		return "", false
	}
	typ := ""
	for _, v := range nodes.Events[cfg.Event].Vars {
		if v.Name == segs[1] {
			typ = v.Type
		}
	}
	class, ok := readFieldClass[typ][segs[2]]
	if !ok {
		return "", false
	}
	if len(segs) > 3 && (typ != nodes.TypeParticipant || segs[2] != "personal_channel") {
		return "", false
	}
	return class, true
}

func readVar(path string) string {
	segs := strings.Split(path, ".")
	if len(segs) < 2 {
		return ""
	}
	return segs[1]
}

func (r *row) whoOf(v string) (ident, bool, bool) {
	snap := r.snap
	var p *material.Person
	switch v {
	case nodes.VarSender, nodes.VarReplySender:
		m := snap.Message
		if m != nil && v == nodes.VarReplySender {
			m = m.Reply
		}
		if m == nil {
			return ident{}, false, false
		}
		if c := m.SenderChat; c != nil {
			if r.isGroupChat(c.ID) {
				return ident{}, true, true
			}
			return chatIdent(*c), false, true
		}
		p = m.From
	case nodes.VarMember:
		if snap.Join != nil {
			p = &snap.Join.Member
		}
	case nodes.VarInviter:
		if snap.Join != nil {
			p = &snap.Join.Actor
		}
	case nodes.VarApplicant:
		if snap.JoinRequest != nil {
			p = &snap.JoinRequest.Applicant
		}
	}
	if p == nil {
		return ident{}, false, false
	}
	return personIdent(*p), false, true
}

func (r *row) varMessageID(v string) (int, bool) {
	m := r.snap.Message
	if v == nodes.VarReplyMessage && m != nil {
		m = m.Reply
	}
	if m == nil || (v != nodes.VarMessage && v != nodes.VarReplyMessage) {
		return 0, false
	}
	return m.ID, true
}

func (r *row) textValue(v any) any {
	switch x := v.(type) {
	case string:
		return r.text(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = r.textValue(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = r.textValue(e)
		}
		return out
	}
	return v
}

func (r *row) readValue(class, v string, val any) (any, bool) {
	s, isStr := val.(string)
	switch class {
	case classText, classDecision, classKV:
		return r.textValue(val), true
	case classProfiles:
		if r.on(optProfiles) {
			return nil, false
		}
		return r.textValue(val), true
	case classUserIDs:
		n, ok := val.(float64)
		if !ok || !r.on(optUserIDs) && !r.on(optGroup) {
			return val, true
		}
		who, isGroup, found := r.whoOf(v)
		switch {
		case isGroup || r.isGroupChat(int64(n)):
			return float64(r.groupID(int64(n))), true
		case !found:
			who = ident{}
		}
		who.id, who.hasID = int64(n), true
		return float64(r.idOf(who)), true
	case classNames:
		if !isStr {
			return val, true
		}
		who, isGroup, found := r.whoOf(v)
		switch {
		case isGroup:
			return r.groupName(s), true
		case !found:
			return r.text(s), true
		}
		return r.nameOf(who, s), true
	case classLinks:
		if list, ok := val.([]any); ok {
			out := make([]any, len(list))
			for i, e := range list {
				if es, ok := e.(string); ok {
					out[i] = r.link(es)
				} else {
					out[i] = e
				}
			}
			return out, true
		}
		if isStr {
			return r.link(s), true
		}
	case classContacts:
		list, ok := val.([]any)
		if !ok || !r.on(optContacts) {
			return r.textValue(val), true
		}
		out := make([]any, len(list))
		for i, e := range list {
			if u, ok := e.(string); ok && strings.HasPrefix(u, "@") {
				out[i] = "@" + r.mentionAlias(u[1:])
			} else {
				out[i] = r.textValue(e)
			}
		}
		return out, true
	case classMessageID:
		if n, ok := val.(float64); ok {
			return float64(r.messageID(int(n))), true
		}
	case classMessageLink:
		if !isStr || s == "" || !r.on(optGroup) {
			return val, true
		}
		if id, ok := r.varMessageID(v); ok {
			return "https://t.me/group_1/" + strconv.Itoa(r.messageID(id)), true
		}
		return r.text(s), true
	case classInviteLinkName:
		if isStr {
			return r.snapInviteName(s), true
		}
	}
	return val, true
}
