package exportpack

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type mark struct {
	Path  string
	Keys  []string
	Value string
	Num   bool
}

var (
	timeType = reflect.TypeFor[time.Time]()
	rawType  = reflect.TypeFor[json.RawMessage]()
)

func fieldKey(t reflect.Type, f reflect.StructField) (string, bool) {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "-" || !f.IsExported() {
		return "", false
	}
	if name == "" {
		name = f.Name
	}
	pkg := t.PkgPath()
	pkg = pkg[strings.LastIndex(pkg, "/")+1:]
	return pkg + "." + t.Name() + "." + name, true
}

type filler struct {
	n     int
	marks []mark
	stack map[reflect.Type]int
}

func (f *filler) next() int { f.n++; return f.n }

func (f *filler) str(path string, keys []string) string {
	s := fmt.Sprintf("mkx%05d", f.next())
	f.marks = append(f.marks, mark{Path: path, Keys: append([]string(nil), keys...), Value: s})
	return s
}

func (f *filler) fill(v reflect.Value, path string, keys []string) {
	t := v.Type()
	switch t {
	case timeType:
		v.Set(reflect.ValueOf(time.Date(2026, 12, 1, 0, 0, f.next(), 0, time.UTC)))
		return
	case rawType:
		b, _ := json.Marshal(f.str(path, keys))
		v.SetBytes(b)
		return
	}
	switch t.Kind() {
	case reflect.Interface:
		v.Set(reflect.ValueOf(f.str(path, keys)))
	case reflect.String:
		v.SetString(f.str(path, keys))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n := 910000000 + int64(f.next())
		v.SetInt(n)
		f.marks = append(f.marks, mark{Path: path, Keys: append([]string(nil), keys...), Value: strconv.FormatInt(n, 10), Num: true})
	case reflect.Float32, reflect.Float64:
		x := float64(910000+f.next()) / 1e6
		v.SetFloat(x)
		f.marks = append(f.marks, mark{Path: path, Keys: append([]string(nil), keys...), Value: strconv.FormatFloat(x, 'f', -1, 64), Num: true})
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Invalid, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Complex64, reflect.Complex128, reflect.Array, reflect.Chan, reflect.Func, reflect.UnsafePointer:
	case reflect.Pointer:
		if t.Elem().Kind() == reflect.Struct && f.stack[t.Elem()] >= 2 {
			return
		}
		p := reflect.New(t.Elem())
		f.fill(p.Elem(), path, keys)
		v.Set(p)
	case reflect.Slice:
		s := reflect.MakeSlice(t, 1, 1)
		f.fill(s.Index(0), path+"[0]", keys)
		v.Set(s)
	case reflect.Map:
		m := reflect.MakeMap(t)
		k := f.str(path+"{}", keys)
		e := reflect.New(t.Elem()).Elem()
		f.fill(e, path+"{"+k+"}", keys)
		m.SetMapIndex(reflect.ValueOf(k), e)
		v.Set(m)
	case reflect.Struct:
		f.stack[t]++
		defer func() { f.stack[t]-- }()
		for i := range t.NumField() {
			sf := t.Field(i)
			key, ok := fieldKey(t, sf)
			if !ok {
				continue
			}
			name := key[strings.LastIndex(key, ".")+1:]
			p := name
			if path != "" {
				p = path + "." + name
			}
			f.fill(v.Field(i), p, append(keys, key))
		}
	}
}

func (f *filler) drop(prefix string) {
	out := f.marks[:0]
	for _, m := range f.marks {
		if m.Path != prefix && !strings.HasPrefix(m.Path, prefix+".") && !strings.HasPrefix(m.Path, prefix+"[") && !strings.HasPrefix(m.Path, prefix+"{") {
			out = append(out, m)
		}
	}
	f.marks = out
}

var fixtureKinds = []string{"decision", "condition", "add_labels", "record_sink", "kick", "send_message", "dm_admins", "kv_read", "kv_write", "mystery_kind"}

const unknownStep = 9

const contactsKey = "contacts"

type fixture struct {
	Trace  records.Trace
	Record store.ExecutionRecord
	Marks  []mark
	Graph  blueprint.Graph
}

func allBlocks() []string {
	return []string{material.BlockSender, material.BlockReply, material.BlockMessage, material.BlockMember, material.BlockJoin, material.BlockJoinRequest}
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	f := &filler{stack: map[reflect.Type]int{}}
	var tr records.Trace
	f.fill(reflect.ValueOf(&tr).Elem(), "", nil)
	f.drop("steps")
	f.drop("event")
	f.drop("snapshot.event")
	for _, msg := range []*material.Message{tr.Snapshot.Message, tr.Snapshot.Message.Reply} {
		for _, es := range [][]material.Entity{msg.Entities, msg.CaptionEntities} {
			for i := range es {
				es[i].Offset, es[i].Length = 0, 3
			}
		}
	}
	marks := f.marks[:0]
	for _, m := range f.marks {
		if k := m.Keys[len(m.Keys)-1]; k != "material.Entity.offset" && k != "material.Entity.length" {
			marks = append(marks, m)
		}
	}
	f.marks = marks
	tr.Event = material.EventMessage
	tr.Snapshot.Event = material.EventMessage

	tr.Steps = make([]records.Step, len(fixtureKinds))
	for i, kind := range fixtureKinds {
		p := fmt.Sprintf("steps[%d]", i)
		f.fill(reflect.ValueOf(&tr.Steps[i]).Elem(), p, nil)
		s := &tr.Steps[i]
		f.drop(p + ".kind")
		s.Kind = kind
		keep := map[string]bool{}
		switch kind {
		case "decision":
			keep["decision"] = true
		case "condition":
			keep["condition"] = true
		case "add_labels":
			keep["labels"] = true
		case "record_sink":
			keep["record"] = true
		case "kick", "send_message", "dm_admins":
			keep["action"] = true
		case "kv_read", "kv_write":
			keep["kv"] = true
		default:
			keep = map[string]bool{"decision": true, "condition": true, "action": true, "labels": true, "record": true, "kv": true}
		}
		if !keep["kv"] {
			s.KV = nil
			f.drop(p + ".kv")
		}
		if !keep["decision"] {
			s.Decision = nil
			f.drop(p + ".decision")
		}
		if !keep["condition"] {
			s.Condition = nil
			f.drop(p + ".condition")
		}
		if !keep["action"] {
			s.Action = nil
			f.drop(p + ".action")
		}
		if !keep["labels"] {
			s.Labels = nil
			f.drop(p + ".labels")
		}
		if !keep["record"] {
			s.Record = nil
			f.drop(p + ".record")
		}
		if s.Condition != nil && i != unknownStep {
			f.drop(p + ".condition.reads[0].path")
			s.Condition.Reads[0].Path = "src.message.text"
		}
		if s.Action != nil && i != unknownStep {
			f.drop(p + ".action.reads[0].path")
			s.Action.Reads[0].Path = "d1.q.yes"
			f.drop(p + ".action.mentions[0].source")
			s.Action.Mentions[0].Source = "event"
		}
	}
	msg := tr.Snapshot.Message
	text := string(msg.Text) + " hi @ctmention and tmname call +15550001 or ct@mail.example"
	msg.Text = material.OptString(text)
	msg.Entities = append(msg.Entities,
		ent("mention", text, "@ctmention"),
		ent("phone_number", text, "+15550001"),
		ent("email", text, "ct@mail.example"))
	tm := ent("text_mention", text, "tmname")
	tm.User = &material.Person{ID: 919999001, Name: "Tm Person"}
	msg.Entities = append(msg.Entities, tm)
	for _, v := range []string{"@ctmention", "tmname", "+15550001", "ct@mail.example"} {
		f.marks = append(f.marks, mark{Path: "snapshot.message.text#" + v, Keys: []string{contactsKey}, Value: v})
	}
	dec := tr.Steps[0].Decision
	raw, err := material.Render(tr.Snapshot, allBlocks(), material.Extra{})
	if err != nil {
		t.Fatal(err)
	}
	f.drop("steps[0].decision.material")
	dec.Material = raw

	cfg, _ := json.Marshal(map[string]any{"questions": []map[string]any{{"name": "q", "type": "yes_no", "instructions": "qinstr", "yes": "qyes", "no": "qno", "options": []any{}}}})
	g := blueprint.Graph{Schema: blueprint.GraphSchemaVersion, Nodes: []blueprint.GraphNode{
		{ID: "src_node", Kind: "event_source", Ref: "src", Config: json.RawMessage(`{"event":"message"}`)},
		{ID: tr.Steps[0].NodeID, Kind: "decision", Ref: "d1", Config: cfg},
	}}
	rec := store.ExecutionRecord{ID: 1024, CreatedAt: time.Date(2026, 12, 15, 8, 30, 0, 0, time.UTC), GroupID: tr.GroupID,
		BlueprintID: tr.BlueprintID, BlueprintName: tr.BlueprintName, VersionID: tr.VersionID, Event: tr.Event, Edited: true}
	return fixture{Trace: tr, Record: rec, Marks: f.marks, Graph: g}
}

func fakeVersions(graphs map[int64]blueprint.Graph) versionGetter {
	return func(_ context.Context, groupID, id int64) (*store.BlueprintVersion, error) {
		g, ok := graphs[id]
		if !ok {
			return nil, store.ErrNotFound
		}
		b, _ := json.Marshal(g)
		return &store.BlueprintVersion{ID: id, GroupID: groupID, Graph: string(b)}, nil
	}
}
