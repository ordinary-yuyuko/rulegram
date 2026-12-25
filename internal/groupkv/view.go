package groupkv

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

type kvType string

const (
	typeString kvType = "string"
	typeSet    kvType = "set"
	typeHash   kvType = "hash"
)

type keyState struct {
	Type    kvType
	Value   []byte
	Items   int64
	Expires time.Time
}

func (k *keyState) expired(now time.Time) bool {
	return !k.Expires.IsZero() && now.After(k.Expires)
}

type itemState struct {
	Value []byte
}

type view interface {
	Key(ctx context.Context, name []byte) (keyState, bool, error)
	Item(ctx context.Context, name, field []byte) (itemState, bool, error)
}

type changeOp int

const (
	opPutKey changeOp = iota
	opDelKey
	opPutItem
	opDelItem
)

type change struct {
	Op    changeOp
	Key   keyState
	Field []byte
	Value []byte
}

func load(ctx context.Context, v view, cmd Command, args [][]byte) (*keyState, *itemState, error) {
	k, ok, err := v.Key(ctx, args[0])
	if err != nil || !ok {
		return nil, nil, err
	}
	i := cmd.itemParam()
	if i < 0 {
		return &k, nil, nil
	}
	it, ok, err := v.Item(ctx, args[0], args[i])
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return &k, nil, nil
	}
	return &k, &it, nil
}

type memKey struct {
	state   keyState
	members map[string][]byte
}

type memory struct {
	keys map[string]*memKey
}

func newMemory() *memory {
	return &memory{keys: map[string]*memKey{}}
}

func (m *memory) Key(_ context.Context, name []byte) (keyState, bool, error) {
	k, ok := m.keys[string(name)]
	if !ok {
		return keyState{}, false, nil
	}
	s := k.state
	s.Value = append([]byte(nil), s.Value...)
	return s, true, nil
}

func (m *memory) Item(_ context.Context, name, field []byte) (itemState, bool, error) {
	k, ok := m.keys[string(name)]
	if !ok {
		return itemState{}, false, nil
	}
	v, ok := k.members[string(field)]
	if !ok {
		return itemState{}, false, nil
	}
	return itemState{Value: append([]byte(nil), v...)}, true, nil
}

func (m *memory) commit(name []byte, changes []change) {
	for _, c := range changes {
		switch c.Op {
		case opDelKey:
			delete(m.keys, string(name))
		case opPutKey:
			k, ok := m.keys[string(name)]
			if !ok {
				k = &memKey{members: map[string][]byte{}}
				m.keys[string(name)] = k
			}
			k.state = c.Key
		case opPutItem:
			m.keys[string(name)].members[string(c.Field)] = c.Value
		case opDelItem:
			delete(m.keys[string(name)].members, string(c.Field))
		}
	}
}

func (m *memory) exec(ctx context.Context, cmd Command, args [][]byte, now time.Time) (Result, int64, error) {
	k, it, err := load(ctx, m, cmd, args)
	if err != nil {
		return Result{}, 0, err
	}
	res, net, changes, err := apply(cmd, args, k, it, now)
	if err != nil {
		return Result{}, 0, err
	}
	m.commit(args[0], changes)
	return res, net, nil
}

func (m *memory) items(now time.Time) int64 {
	var n int64
	for _, k := range m.keys {
		if !k.state.expired(now) {
			n += k.state.Items
		}
	}
	return n
}

type dbView struct {
	db      *gorm.DB
	groupID int64
}

func (v dbView) Key(ctx context.Context, name []byte) (keyState, bool, error) {
	k, err := store.GetGroupKVKey(ctx, v.db, v.groupID, name)
	if err != nil || k == nil {
		return keyState{}, false, err
	}
	s := keyState{Type: kvType(k.Type), Value: k.Value, Items: k.Items}
	if k.ExpiresAt != nil {
		s.Expires = k.ExpiresAt.UTC()
	}
	return s, true, nil
}

func (v dbView) Item(ctx context.Context, name, field []byte) (itemState, bool, error) {
	it, err := store.GetGroupKVItem(ctx, v.db, v.groupID, name, field)
	if err != nil || it == nil {
		return itemState{}, false, err
	}
	return itemState{Value: it.Value}, true, nil
}

func (v dbView) commit(ctx context.Context, name []byte, changes []change) error {
	for _, c := range changes {
		var err error
		switch c.Op {
		case opDelKey:
			err = store.DeleteGroupKVKey(ctx, v.db, v.groupID, name)
		case opPutKey:
			k := store.GroupKVKey{Name: name, Type: string(c.Key.Type), Items: c.Key.Items}
			if c.Key.Type == typeString {
				k.Value = nonNil(c.Key.Value)
			}
			if !c.Key.Expires.IsZero() {
				at := c.Key.Expires
				k.ExpiresAt = &at
			}
			err = store.PutGroupKVKey(ctx, v.db, v.groupID, &k)
		case opPutItem:
			err = store.PutGroupKVItem(ctx, v.db, v.groupID, &store.GroupKVItem{Name: name, Field: c.Field, Value: c.Value})
		case opDelItem:
			err = store.DeleteGroupKVItem(ctx, v.db, v.groupID, name, c.Field)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func nonNil(b []byte) []byte {
	if b == nil {
		return []byte{}
	}
	return b
}
