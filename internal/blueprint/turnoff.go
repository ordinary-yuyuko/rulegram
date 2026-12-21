package blueprint

import (
	"encoding/json"

	"github.com/ordinary-yuyuko/rulegram/internal/grants"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
)

type TurnedOff struct{ NodeID, Field string }

type sourceSwitch struct {
	item grants.Item
	on   func(*nodes.EventSourceConfig) *bool
}

var sourceSwitches = []sourceSwitch{
	{grants.References, func(c *nodes.EventSourceConfig) *bool { return &c.References }},
	{grants.PublicPages, func(c *nodes.EventSourceConfig) *bool { return &c.PublicPages }},
	{grants.Images, func(c *nodes.EventSourceConfig) *bool { return &c.Images }},
	{grants.PersonalChannel, func(c *nodes.EventSourceConfig) *bool { return &c.PersonalChannel }},
}

func granted(s grants.Set, it grants.Item) bool {
	switch it {
	case grants.References:
		return s.References
	case grants.PublicPages:
		return s.PublicPages
	case grants.Images:
		return s.Images
	case grants.PersonalChannel:
		return s.PersonalChannel
	case grants.ImageStorage:
		return s.ImageStorage
	}
	return false
}

func parsedSource(n GraphNode) (*nodes.EventSourceConfig, bool) {
	if n.Kind != nodes.KindEventSource {
		return nil, false
	}
	k, _ := nodes.Get(nodes.KindEventSource)
	c, errs := k.ParseConfig(n.Config, nil)
	if len(errs) > 0 {
		return nil, false
	}
	sc, ok := c.(*nodes.EventSourceConfig)
	return sc, ok
}

func TurnOff(g Graph, s grants.Set) (Graph, []TurnedOff) {
	out := g
	out.Nodes = append([]GraphNode(nil), g.Nodes...)
	off := []TurnedOff{}
	var records []TurnedOff
	for i, n := range out.Nodes {
		if rc, ok := parsedRecord(n); ok {
			if rc.ImageStorage == nodes.ImageStorageStored && !s.ImageStorage {
				records = append(records, TurnedOff{NodeID: n.ID, Field: string(grants.ImageStorage)})
				out.Nodes[i].Config = json.RawMessage(`{"image_storage":"` + nodes.ImageStorageMetadata + `"}`)
			}
			continue
		}
		sc, ok := parsedSource(n)
		if !ok {
			continue
		}
		changed := false
		for _, sw := range sourceSwitches {
			if p := sw.on(sc); *p && !granted(s, sw.item) {
				*p = false
				changed = true
				off = append(off, TurnedOff{NodeID: n.ID, Field: string(sw.item)})
			}
		}
		if !changed {
			continue
		}
		b, err := json.Marshal(sc)
		if err != nil {
			continue
		}
		out.Nodes[i].Config = b
	}
	return out, append(off, records...)
}

func parsedRecord(n GraphNode) (*nodes.RecordSinkConfig, bool) {
	if n.Kind != nodes.KindRecordSink {
		return nil, false
	}
	k, _ := nodes.Get(nodes.KindRecordSink)
	c, errs := k.ParseConfig(n.Config, nil)
	if len(errs) > 0 {
		return nil, false
	}
	rc, ok := c.(*nodes.RecordSinkConfig)
	return rc, ok
}
