package exportpack

import (
	"encoding/json"
	"strings"

	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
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
		return "", false
	}
	switch node.Kind {
	case nodes.KindDecision:
		return classDecision, true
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
	if len(segs) > 3 && !(typ == nodes.TypeParticipant && segs[2] == "personal_channel") {
		return "", false
	}
	return class, true
}

func (r *row) readValue(class string, v any) any {
	if s, ok := v.(string); ok && (class == classText || class == classDecision) {
		return r.text(s)
	}
	return v
}
