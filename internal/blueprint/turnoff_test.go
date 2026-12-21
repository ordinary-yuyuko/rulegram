package blueprint

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/grants"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
)

const srcAllOn = `{"event":"message","edits":false,"exclude":{"admins":true,"bots":true,"channel_forwards":true},"sender_profile":true,"references":true,"public_pages":true,"images":true,"personal_channel":true}`

func allGranted() grants.Set {
	return grants.Set{References: true, PublicPages: true, Images: true, PersonalChannel: true, ImageStorage: true}
}

func withGrant(s grants.Set, it grants.Item, v bool) grants.Set {
	switch it {
	case grants.References:
		s.References = v
	case grants.PublicPages:
		s.PublicPages = v
	case grants.Images:
		s.Images = v
	case grants.PersonalChannel:
		s.PersonalChannel = v
	case grants.ImageStorage:
		s.ImageStorage = v
	}
	return s
}

func sourceCfg(t *testing.T, g Graph, id string) map[string]any {
	t.Helper()
	for _, n := range g.Nodes {
		if n.ID == id {
			var m map[string]any
			if err := json.Unmarshal(n.Config, &m); err != nil {
				t.Fatal(err)
			}
			return m
		}
	}
	t.Fatalf("no node %s", id)
	return nil
}

func TestTurnOff(t *testing.T) {
	items := []grants.Item{grants.References, grants.PublicPages, grants.Images, grants.PersonalChannel}
	for _, it := range items {
		t.Run(string(it), func(t *testing.T) {
			g := baseGraph()
			g.Nodes[0] = node("src", nodes.KindEventSource, "消息源", srcAllOn)
			before, _ := json.Marshal(g)

			out, off := TurnOff(g, withGrant(allGranted(), it, false))
			if !reflect.DeepEqual(off, []TurnedOff{{NodeID: "src", Field: string(it)}}) {
				t.Fatalf("turned off %+v", off)
			}
			m := sourceCfg(t, out, "src")
			for _, other := range items {
				if want := other != it; m[string(other)] != want {
					t.Errorf("%s = %v, want %v", other, m[string(other)], want)
				}
			}
			if after, _ := json.Marshal(g); string(after) != string(before) {
				t.Errorf("input changed: %s", after)
			}
		})
	}

	t.Run("granted untouched", func(t *testing.T) {
		g := baseGraph()
		g.Nodes[0] = node("src", nodes.KindEventSource, "消息源", srcAllOn)
		out, off := TurnOff(g, allGranted())
		if len(off) != 0 || string(out.Nodes[0].Config) != srcAllOn {
			t.Errorf("%+v %s", off, out.Nodes[0].Config)
		}
	})

	t.Run("off untouched", func(t *testing.T) {
		g := baseGraph()
		out, off := TurnOff(g, grants.Set{})
		if len(off) != 0 || string(out.Nodes[0].Config) != srcMsg {
			t.Errorf("%+v %s", off, out.Nodes[0].Config)
		}
	})

	t.Run("order", func(t *testing.T) {
		g := baseGraph()
		g.Nodes = append([]GraphNode{node("a", nodes.KindEventSource, "源一", srcAllOn)}, g.Nodes...)
		g.Nodes[1] = node("src", nodes.KindEventSource, "消息源", srcAllOn)
		_, off := TurnOff(g, grants.Set{})
		want := []TurnedOff{
			{"a", "references"}, {"a", "public_pages"}, {"a", "images"}, {"a", "personal_channel"},
			{"src", "references"}, {"src", "public_pages"}, {"src", "images"}, {"src", "personal_channel"},
		}
		if !reflect.DeepEqual(off, want) {
			t.Errorf("%+v", off)
		}
	})
}

func TestTurnOffImageStorage(t *testing.T) {
	g := baseGraph()
	g.Nodes[0] = node("src", nodes.KindEventSource, "消息源", srcAllOn)
	g.Nodes[2] = node("r", nodes.KindRecordSink, "记录", `{"image_storage":"stored"}`)
	before, _ := json.Marshal(g)

	out, off := TurnOff(g, withGrant(withGrant(allGranted(), grants.ImageStorage, false), grants.Images, false))
	want := []TurnedOff{{"src", "images"}, {"r", "image_storage"}}
	if !reflect.DeepEqual(off, want) {
		t.Fatalf("turned off %+v", off)
	}
	if m := sourceCfg(t, out, "r"); m["image_storage"] != "metadata" {
		t.Errorf("record config %v", m)
	}
	if after, _ := json.Marshal(g); string(after) != string(before) {
		t.Errorf("input changed: %s", after)
	}

	out, off = TurnOff(g, allGranted())
	if len(off) != 0 || string(out.Nodes[2].Config) != `{"image_storage":"stored"}` {
		t.Errorf("granted: %+v %s", off, out.Nodes[2].Config)
	}
	g.Nodes[2] = node("r", nodes.KindRecordSink, "记录", `{"image_storage":"metadata"}`)
	if _, off = TurnOff(g, grants.Set{}); len(off) != 4 {
		t.Errorf("metadata: %+v", off)
	}
}
