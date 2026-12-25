package blueprint

import (
	"encoding/json"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/nodes"
)

const GraphSchemaVersion = 2

type Graph struct {
	Schema int         `json:"schema"`
	Nodes  []GraphNode `json:"nodes"`
	Edges  []Edge      `json:"edges"`
}

type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type GraphNode struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	Ref         string          `json:"ref"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Position    Position        `json:"position"`
	Config      json.RawMessage `json:"config"`
}

type PortRef struct {
	Node string `json:"node"`
	Port string `json:"port"`
}

type Edge struct {
	ID   string  `json:"id"`
	From PortRef `json:"from"`
	To   PortRef `json:"to"`
}

var nodeSchemaNames = map[string]string{
	nodes.KindEventSource:   "EventSourceNode",
	nodes.KindDecision:      "DecisionNode",
	nodes.KindCondition:     "ConditionNode",
	nodes.KindRecordSink:    "RecordSinkNode",
	nodes.KindAddLabels:     "AddLabelsNode",
	nodes.KindStop:          "StopNode",
	nodes.KindDeleteMessage: "DeleteMessageNode",
	nodes.KindKick:          "KickNode",
	nodes.KindBan:           "BanNode",
	nodes.KindMute:          "MuteNode",
	nodes.KindSendMessage:   "SendMessageNode",
	nodes.KindDMAdmins:      "DmAdminsNode",

	nodes.KindApproveJoinRequest: "ApproveJoinRequestNode",
	nodes.KindDeclineJoinRequest: "DeclineJoinRequestNode",
	nodes.KindKVRead:             "KvReadNode",
	nodes.KindKVWrite:            "KvWriteNode",
}

const schemaRefPrefix = "#/components/schemas/"

func closed(props map[string]*huma.Schema) *huma.Schema {
	return &huma.Schema{Type: huma.TypeObject, Properties: props, AdditionalProperties: false}
}

func boolS() *huma.Schema { return &huma.Schema{Type: huma.TypeBoolean} }
func strS() *huma.Schema  { return &huma.Schema{Type: huma.TypeString} }
func intS() *huma.Schema  { return &huma.Schema{Type: huma.TypeInteger, Format: "int64"} }
func numS() *huma.Schema  { return &huma.Schema{Type: huma.TypeNumber} }

//go:fix inline
func fp(f float64) *float64 { return new(f) }

//go:fix inline
func intP(n int) *int { return new(n) }
func enumS(v ...string) *huma.Schema {
	e := make([]any, len(v))
	for i, s := range v {
		e[i] = s
	}
	return &huma.Schema{Type: huma.TypeString, Enum: e}
}

// 新节点种类必须在这里登记：漏了会落到最后那个不收任何字段的空对象上，它的配置字段全部被拒。
func configSchema(kind string) *huma.Schema {
	switch kind {
	case nodes.KindEventSource:
		return closed(map[string]*huma.Schema{
			"event": enumS(nodes.EventOrder...),
			"edits": boolS(),
			"exclude": closed(map[string]*huma.Schema{
				"admins": boolS(), "bots": boolS(), "channel_forwards": boolS(), "added_by_admins": boolS(),
			}),
			"sender_profile":   boolS(),
			"references":       boolS(),
			"public_pages":     boolS(),
			"images":           boolS(),
			"personal_channel": boolS(),
		})
	case nodes.KindDecision:
		return closed(map[string]*huma.Schema{
			"protocol": strS(),
			"llm_upstream": closed(map[string]*huma.Schema{
				"kind": enumS(nodes.UpstreamPlatform, nodes.UpstreamGroup),
				"id":   intS(),
			}),
			"model": closed(map[string]*huma.Schema{
				"preset_id": intS(), "model_id": strS(), "extra_params": strS(),
			}),
			"blocks": {Type: huma.TypeArray, Items: strS()},
			"questions": {Type: huma.TypeArray, Items: closed(map[string]*huma.Schema{
				"name":         strS(),
				"type":         enumS("yes_no", "choice"),
				"instructions": strS(),
				"yes":          strS(),
				"no":           strS(),
				"options": {Type: huma.TypeArray, Items: closed(map[string]*huma.Schema{
					"name": strS(), "description": strS(),
				})},
			})},
		})
	case nodes.KindCondition:
		s := closed(map[string]*huma.Schema{"expr": strS()})
		s.Required = []string{"expr"}
		return s
	case nodes.KindMute:
		s := closed(map[string]*huma.Schema{"seconds": {Type: huma.TypeInteger, Format: "int64", Minimum: new(float64(0)), Maximum: new(float64(nodes.MaxMuteSeconds))}})
		s.Required = []string{"seconds"}
		return s
	case nodes.KindSendMessage:
		s := closed(map[string]*huma.Schema{
			"text":           strS(),
			"mention_admins": boolS(),
			"mentions": {Type: huma.TypeArray, MaxItems: new(nodes.MaxMentions), Items: closed(map[string]*huma.Schema{
				"id": intS(), "username": strS(),
			})},
			"delete_after": {Type: huma.TypeInteger, Format: "int64", Minimum: new(float64(0)), Maximum: new(float64(nodes.MaxDeleteAfter))},
		})
		s.Required = []string{"text", "mention_admins", "mentions", "delete_after"}
		return s
	case nodes.KindDMAdmins:
		s := closed(map[string]*huma.Schema{
			"to":       enumS(nodes.DMToOwner, nodes.DMToAdmins, nodes.DMToSelected),
			"selected": {Type: huma.TypeArray, MaxItems: new(nodes.MaxDMRecipients), Items: intS()},
			"text":     strS(),
		})
		s.Required = []string{"to", "selected", "text"}
		return s
	case nodes.KindRecordSink:
		s := closed(map[string]*huma.Schema{"image_storage": enumS(nodes.ImageStorageMetadata, nodes.ImageStorageStored)})
		s.Required = []string{"image_storage"}
		return s
	case nodes.KindAddLabels:
		s := closed(map[string]*huma.Schema{
			"labels": {Type: huma.TypeArray, Items: strS()},
		})
		s.Required = []string{"labels"}
		return s
	case nodes.KindKVRead, nodes.KindKVWrite:
		ops := groupkv.ReadOps
		if kind == nodes.KindKVWrite {
			ops = groupkv.WriteOps
		}
		props := map[string]*huma.Schema{
			"op":       enumS(ops...),
			"key":      strS(),
			"member":   strS(),
			"field":    strS(),
			"max_wait": {Type: huma.TypeInteger, Format: "int64", Minimum: new(float64(nodes.KVMaxWaitMin)), Maximum: new(float64(nodes.KVMaxWaitMax))},
		}
		if kind == nodes.KindKVWrite {
			props["value"], props["amount"], props["seconds"] = strS(), strS(), strS()
			props["if"] = enumS(nodes.KVIfAlways, nodes.KVIfAbsent, nodes.KVIfPresent)
			props["expiry"] = enumS(nodes.KVExpiryClear, nodes.KVExpiryKeep, nodes.KVExpirySeconds)
			props["expires_in"] = strS()
		}
		s := closed(props)
		s.Required = []string{"op", "key", "max_wait"}
		return s
	}
	return closed(map[string]*huma.Schema{})
}

func nodeSchema(kind string) *huma.Schema {
	s := closed(map[string]*huma.Schema{
		"id":          strS(),
		"kind":        enumS(kind),
		"ref":         strS(),
		"name":        strS(),
		"description": strS(),
		"position":    closed(map[string]*huma.Schema{"x": numS(), "y": numS()}),
		"config":      configSchema(kind),
	})
	s.Required = []string{"kind"}
	return s
}

func (GraphNode) Schema(r huma.Registry) *huma.Schema {
	out := &huma.Schema{
		Discriminator: &huma.Discriminator{PropertyName: "kind", Mapping: map[string]string{}},
	}
	for _, k := range nodes.All() {
		name := nodeSchemaNames[k.Name()]
		if _, ok := r.Map()[name]; !ok {
			s := nodeSchema(k.Name())
			s.PrecomputeMessages()
			r.Map()[name] = s
		}
		ref := schemaRefPrefix + name
		out.OneOf = append(out.OneOf, &huma.Schema{Ref: ref})
		out.Discriminator.Mapping[k.Name()] = ref
	}
	return out
}
