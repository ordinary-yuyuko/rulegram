package groupkv

import (
	"context"
	"sync"
	"time"
)

type overlayName struct {
	groupID int64
	name    string
}

type overlayKey struct {
	base     *keyState
	replaced bool
	present  bool
	state    keyState
	members  map[string][]byte
	removed  map[string]bool
}

type Overlay struct {
	mu   sync.Mutex
	keys map[overlayName]*overlayKey
}

func NewOverlay() *Overlay {
	return &Overlay{keys: map[overlayName]*overlayKey{}}
}

func (o *Overlay) entry(groupID int64, name []byte) *overlayKey {
	if o.keys == nil {
		o.keys = map[overlayName]*overlayKey{}
	}
	return o.keys[overlayName{groupID, string(name)}]
}

func live(k *keyState, now time.Time) int64 {
	if k == nil || k.expired(now) {
		return 0
	}
	return k.Items
}

func (o *Overlay) net(groupID int64, now time.Time) int64 {
	var n int64
	for id, e := range o.keys {
		if id.groupID != groupID {
			continue
		}
		if e.present {
			n += live(&e.state, now)
		}
		n -= live(e.base, now)
	}
	return n
}

func (o *Overlay) record(groupID int64, name []byte, base *keyState, changes []change) {
	e := o.entry(groupID, name)
	if e == nil {
		e = &overlayKey{members: map[string][]byte{}, removed: map[string]bool{}}
		if base != nil {
			b := *base
			e.base = &b
			e.present = true
			e.state = b
		}
		o.keys[overlayName{groupID, string(name)}] = e
	}
	for _, c := range changes {
		switch c.Op {
		case opDelKey:
			e.replaced, e.present = true, false
			e.members, e.removed = map[string][]byte{}, map[string]bool{}
		case opPutKey:
			if !e.present {
				e.replaced = true
			}
			e.present, e.state = true, c.Key
		case opPutItem:
			e.members[string(c.Field)] = clone(c.Value)
			delete(e.removed, string(c.Field))
		case opDelItem:
			delete(e.members, string(c.Field))
			e.removed[string(c.Field)] = true
		}
	}
}

type overlayView struct {
	o       *Overlay
	db      dbView
	groupID int64
}

func (v overlayView) Key(ctx context.Context, name []byte) (keyState, bool, error) {
	if e := v.o.entry(v.groupID, name); e != nil {
		if !e.present {
			return keyState{}, false, nil
		}
		s := e.state
		s.Value = clone(s.Value)
		return s, true, nil
	}
	return v.db.Key(ctx, name)
}

func (v overlayView) Item(ctx context.Context, name, field []byte) (itemState, bool, error) {
	e := v.o.entry(v.groupID, name)
	if e == nil {
		return v.db.Item(ctx, name, field)
	}
	if !e.present {
		return itemState{}, false, nil
	}
	if val, ok := e.members[string(field)]; ok {
		return itemState{Value: clone(val)}, true, nil
	}
	if e.replaced || e.removed[string(field)] {
		return itemState{}, false, nil
	}
	return v.db.Item(ctx, name, field)
}
