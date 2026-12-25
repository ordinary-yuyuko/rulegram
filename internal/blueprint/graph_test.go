package blueprint

import (
	"encoding/json"
	"reflect"

	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/nodes"
)

func TestGraphNodeSchemaCoversKinds(t *testing.T) {
	r := huma.NewMapRegistry(schemaRefPrefix, huma.DefaultSchemaNamer)
	s := GraphNode{}.Schema(r)
	if s.Discriminator == nil || s.Discriminator.PropertyName != "kind" {
		t.Fatalf("discriminator = %+v", s.Discriminator)
	}
	if len(s.OneOf) != len(nodes.All()) {
		t.Fatalf("oneOf has %d, kinds %d", len(s.OneOf), len(nodes.All()))
	}
	seen := map[string]bool{}
	for _, k := range nodes.All() {
		if nodeSchemaNames[k.Name()] == "" {
			t.Errorf("%s: no schema name", k.Name())
		}
		ref := s.Discriminator.Mapping[k.Name()]
		sub := r.SchemaFromRef(ref)
		if sub == nil {
			t.Fatalf("%s: no schema at %q", k.Name(), ref)
		}
		enum := sub.Properties["kind"].Enum
		if len(enum) != 1 || enum[0] != k.Name() {
			t.Errorf("%s: kind enum = %v", k.Name(), enum)
		}
		if sub.AdditionalProperties != false {
			t.Errorf("%s: additionalProperties = %v", k.Name(), sub.AdditionalProperties)
		}
		found := false
		for _, o := range s.OneOf {
			found = found || o.Ref == ref
		}
		if !found || seen[ref] {
			t.Errorf("%s: ref %q missing or shared", k.Name(), ref)
		}
		seen[ref] = true
		if sub.Properties["ref"] == nil {
			t.Errorf("%s: no ref property", k.Name())
		}
	}
	cond := r.SchemaFromRef(s.Discriminator.Mapping[nodes.KindCondition])
	if cfg := cond.Properties["config"]; cfg.Properties["expr"] == nil || len(cfg.Required) != 1 || cfg.Required[0] != "expr" {
		t.Errorf("condition config = %+v", cfg)
	}
}

func TestActionNodeSamplesMatchSchema(t *testing.T) {
	r := huma.NewMapRegistry(schemaRefPrefix, huma.DefaultSchemaNamer)
	s := GraphNode{}.Schema(r)
	for kind, cfg := range map[string]string{
		nodes.KindDeleteMessage: `{}`, nodes.KindKick: `{}`, nodes.KindBan: `{}`, nodes.KindMute: `{"seconds":3600}`,
		nodes.KindSendMessage:        `{"text":"{{ src.sender.name }} 的消息已删除","mention_admins":false,"mentions":[{"id":5001},{"username":"someone"}],"delete_after":60}`,
		nodes.KindDMAdmins:           `{"to":"selected","selected":[5001,5002],"text":"{{ src.sender.name }} 发了一条可疑消息"}`,
		nodes.KindApproveJoinRequest: `{}`, nodes.KindDeclineJoinRequest: `{}`,
		nodes.KindAddLabels:   `{"labels":["广告","链接"]}`,
		nodes.KindKVRead:      `{"op":"hash_get","key":"warn:{{ src.sender.id }}","field":"n","max_wait":10}`,
		nodes.KindKVWrite:     `{"op":"set","key":"cd:{{ src.sender.id }}","value":"1","if":"absent","expiry":"seconds","expires_in":"600","max_wait":60}`,
		nodes.KindRecordSink:  `{"image_storage":"stored"}`,
		nodes.KindEventSource: `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true,"references":true,"public_pages":true,"images":true,"personal_channel":true}`,
	} {
		k, _ := nodes.Get(kind)
		if _, errs := k.ParseConfig(json.RawMessage(cfg), &nodes.Source{Ref: "src", Config: &nodes.EventSourceConfig{Event: nodes.EventMessage}}); len(errs) != 0 {
			t.Errorf("%s: parse %+v", kind, errs)
		}
		var v any
		_ = json.Unmarshal([]byte(`{"id":"n1","kind":"`+kind+`","ref":"a1","name":"x","position":{"x":0,"y":0},"config":`+cfg+`}`), &v)
		res := &huma.ValidateResult{}
		huma.Validate(r, s, huma.NewPathBuffer([]byte{}, 0), huma.ModeWriteToServer, v, res)
		if len(res.Errors) != 0 {
			t.Errorf("%s: schema %v", kind, res.Errors)
		}
	}
	src := r.SchemaFromRef(s.Discriminator.Mapping[nodes.KindEventSource])
	if ev := src.Properties["config"].Properties["event"]; len(ev.Enum) != 3 || ev.Enum[2] != nodes.EventJoinRequest {
		t.Errorf("event enum %v", ev.Enum)
	}
	rec := r.SchemaFromRef(s.Discriminator.Mapping[nodes.KindRecordSink])
	if c := rec.Properties["config"]; c.Properties["label"] != nil || len(c.Properties["image_storage"].Enum) != 2 || len(c.Required) != 1 || c.Required[0] != "image_storage" {
		t.Errorf("record sink config %+v", c)
	}
	for _, bad := range []string{`{"label":"a"}`, `{}`} {
		var v any
		_ = json.Unmarshal([]byte(`{"id":"n1","kind":"record_sink","ref":"r1","name":"x","config":`+bad+`}`), &v)
		res := &huma.ValidateResult{}
		huma.Validate(r, s, huma.NewPathBuffer([]byte{}, 0), huma.ModeWriteToServer, v, res)
		if len(res.Errors) == 0 {
			t.Errorf("record sink %s accepted", bad)
		}
	}
	al := r.SchemaFromRef(s.Discriminator.Mapping[nodes.KindAddLabels])
	if l := al.Properties["config"].Properties["labels"]; l == nil || l.Type != huma.TypeArray || l.Items.Type != huma.TypeString {
		t.Errorf("add labels config %+v", al.Properties["config"])
	}
	for _, kind := range []string{nodes.KindKVRead, nodes.KindKVWrite} {
		c := r.SchemaFromRef(s.Discriminator.Mapping[kind]).Properties["config"]
		if mw := c.Properties["max_wait"]; mw == nil || *mw.Minimum != nodes.KVMaxWaitMin || *mw.Maximum != nodes.KVMaxWaitMax || !reflect.DeepEqual(c.Required, []string{"op", "key", "max_wait"}) {
			t.Errorf("%s config %+v", kind, c)
		}
	}
	rd := r.SchemaFromRef(s.Discriminator.Mapping[nodes.KindKVRead]).Properties["config"]
	if len(rd.Properties["op"].Enum) != 8 || rd.Properties["if"] != nil || rd.Properties["expires_in"] != nil {
		t.Errorf("kv_read config %+v", rd)
	}
	wr := r.SchemaFromRef(s.Discriminator.Mapping[nodes.KindKVWrite]).Properties["config"]
	if len(wr.Properties["op"].Enum) != 10 || len(wr.Properties["if"].Enum) != 3 || len(wr.Properties["expiry"].Enum) != 3 {
		t.Errorf("kv_write config %+v", wr)
	}
	mute := r.SchemaFromRef(s.Discriminator.Mapping[nodes.KindMute])
	if sec := mute.Properties["config"].Properties["seconds"]; sec == nil || *sec.Maximum != nodes.MaxMuteSeconds || *sec.Minimum != 0 {
		t.Errorf("mute seconds schema %+v", sec)
	}
}

func TestGraphNodeDescriptionJSON(t *testing.T) {
	g := Graph{Schema: 2, Nodes: []GraphNode{{ID: "a", Kind: nodes.KindStop, Ref: "a", Name: "停", Position: Position{X: 1, Y: 2}, Config: json.RawMessage(`{}`)}}, Edges: []Edge{}}
	got, err := encodeGraph(g)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"schema":2,"nodes":[{"id":"a","kind":"stop","ref":"a","name":"停","position":{"x":1,"y":2},"config":{}}],"edges":[]}`
	if got != want {
		t.Fatalf("encoded = %s", got)
	}

	old, err := DecodeGraph(want)
	if err != nil || len(old.Nodes) != 1 || old.Nodes[0].Description != "" {
		t.Fatalf("decode old: %+v %v", old, err)
	}

	g.Nodes[0].Description = "  一段简介  "
	enc, err := encodeGraph(g)
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeGraph(enc)
	if err != nil || back.Nodes[0].Description != "  一段简介  " {
		t.Fatalf("round trip: %+v %v", back, err)
	}
}

func TestNodeSchemaHasDescription(t *testing.T) {
	s := nodeSchema(nodes.KindStop)
	if p := s.Properties["description"]; p == nil || p.Type != huma.TypeString {
		t.Fatalf("description = %+v", p)
	}
}
