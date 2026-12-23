package groupkv

import (
	"context"
	"time"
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
