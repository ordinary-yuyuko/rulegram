package nodes

import (
	"encoding/json"
	"reflect"
	"testing"
)

func rawFields(t *testing.T, raw json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	return m
}

func TestExportConfigCoversKinds(t *testing.T) {
	const (
		decIn  = `{"llm_upstream":{"kind":"platform","id":3},"model":{"preset_id":11},"blocks":["message","sender"],"questions":[{"name":"money","type":"yes_no","instructions":"<x> & y","options":[]}]}`
		dmIn   = `{"to":"selected","selected":[11,12],"text":"hi"}`
		sendIn = `{"text":"hi","mention_admins":true,"mentions":[{"id":1},{"username":"a"},{"id":2}],"delete_after":30}`
	)
	same := func(in string) func(t *testing.T, out json.RawMessage) {
		return func(t *testing.T, out json.RawMessage) {
			if string(out) != in {
				t.Errorf("out = %s, want unchanged %s", out, in)
			}
		}
	}
	table := map[string]struct {
		clears string
		in     string
		check  func(t *testing.T, out json.RawMessage)
	}{
		KindDecision: {"llm_upstream, model", decIn, func(t *testing.T, out json.RawMessage) {
			got, in := rawFields(t, out), rawFields(t, json.RawMessage(decIn))
			if _, ok := got["llm_upstream"]; ok {
				t.Errorf("llm_upstream kept: %s", out)
			}
			if _, ok := got["model"]; ok {
				t.Errorf("model kept: %s", out)
			}
			for _, k := range []string{"blocks", "questions"} {
				if string(got[k]) != string(in[k]) {
					t.Errorf("%s = %s, want %s", k, got[k], in[k])
				}
			}
			if len(got) != 2 {
				t.Errorf("keys = %v", got)
			}
		}},
		KindDMAdmins: {"selected -> []", dmIn, func(t *testing.T, out json.RawMessage) {
			got := rawFields(t, out)
			if string(got["selected"]) != `[]` || string(got["to"]) != `"selected"` || string(got["text"]) != `"hi"` || len(got) != 3 {
				t.Errorf("out = %s", out)
			}
		}},
		KindSendMessage: {"mentions with id", sendIn, func(t *testing.T, out json.RawMessage) {
			got, in := rawFields(t, out), rawFields(t, json.RawMessage(sendIn))
			var ms []map[string]any
			if err := json.Unmarshal(got["mentions"], &ms); err != nil || !reflect.DeepEqual(ms, []map[string]any{{"username": "a"}}) {
				t.Errorf("mentions = %s", got["mentions"])
			}
			for _, k := range []string{"text", "mention_admins", "delete_after"} {
				if string(got[k]) != string(in[k]) {
					t.Errorf("%s = %s", k, got[k])
				}
			}
			if len(got) != 4 {
				t.Errorf("keys = %v", got)
			}
		}},
		KindEventSource:        {"nothing", srcSample, same(srcSample)},
		KindCondition:          {"nothing", `{"expr":"src.message.text != \"\""}`, same(`{"expr":"src.message.text != \"\""}`)},
		KindAddLabels:          {"nothing", `{"labels":["a","b"]}`, same(`{"labels":["a","b"]}`)},
		KindRecordSink:         {"nothing", `{"image_storage":"stored"}`, same(`{"image_storage":"stored"}`)},
		KindStop:               {"nothing", `{}`, same(`{}`)},
		KindDeleteMessage:      {"nothing", `{}`, same(`{}`)},
		KindKick:               {"nothing", `{}`, same(`{}`)},
		KindBan:                {"nothing", `{}`, same(`{}`)},
		KindMute:               {"nothing", `{"seconds":60}`, same(`{"seconds":60}`)},
		KindApproveJoinRequest: {"nothing", `{}`, same(`{}`)},
		KindDeclineJoinRequest: {"nothing", `{}`, same(`{}`)},
		KindKVRead:             {"nothing", `{"op":"get","key":"warn:{{ src.sender.id }}","max_wait":10}`, same(`{"op":"get","key":"warn:{{ src.sender.id }}","max_wait":10}`)},
		KindKVWrite:            {"nothing", `{"op":"incr","key":"warn:{{ src.sender.id }}","max_wait":5}`, same(`{"op":"incr","key":"warn:{{ src.sender.id }}","max_wait":5}`)},
	}
	for _, k := range All() {
		c, ok := table[k.Name()]
		if !ok {
			t.Errorf("kind %s missing from export table: say what a download clears", k.Name())
			continue
		}
		out, err := ExportConfig(k.Name(), json.RawMessage(c.in))
		if err != nil {
			t.Fatalf("%s: %v", k.Name(), err)
		}
		t.Run(k.Name(), func(t *testing.T) { c.check(t, out) })
		notObj, err := ExportConfig(k.Name(), json.RawMessage(`[1]`))
		if err != nil || string(notObj) != `[1]` {
			t.Errorf("%s not object: %s %v", k.Name(), notObj, err)
		}
	}
	if out, err := ExportConfig("nope", json.RawMessage(`{"a":1}`)); err != nil || string(out) != `{"a":1}` {
		t.Errorf("unknown kind: %s %v", out, err)
	}
}

const srcSample = `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true}`

func TestDMAdminsExportToAdmins(t *testing.T) {
	in := `{"to":"admins","selected":[],"text":"hi"}`
	out, err := ExportConfig(KindDMAdmins, json.RawMessage(in))
	if err != nil || !reflect.DeepEqual(rawFields(t, out), rawFields(t, json.RawMessage(in))) {
		t.Fatalf("out = %s %v", out, err)
	}
}
