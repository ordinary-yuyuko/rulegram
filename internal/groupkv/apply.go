package groupkv

import (
	"math"
	"strconv"
	"time"
)

type Result struct {
	Fields map[string]any
	Full   bool
}

func clone(b []byte) []byte {
	return append([]byte{}, b...)
}

type applyOp struct {
	cmd     Command
	args    [][]byte
	k       *keyState
	it      *itemState
	now     time.Time
	changes []change
}

func (a *applyOp) res(vals map[string]any) Result { return newResult(a.cmd, vals) }

func (a *applyOp) num(n int64) Result { return a.res(map[string]any{"value": n}) }

func (a *applyOp) wrong(t kvType) bool { return a.k != nil && a.k.Type != t }

func apply(cmd Command, args [][]byte, k *keyState, it *itemState, now time.Time) (Result, int64, []change, error) {
	var changes []change
	if k != nil && k.expired(now) {
		if cmd.Write {
			changes = append(changes, change{Op: opDelKey})
		}
		k, it = nil, nil
	}
	if k == nil {
		it = nil
	}
	a := &applyOp{cmd: cmd, args: args, k: k, it: it, now: now, changes: changes}

	switch cmd.Name {
	case "GET", "HGET":
		return a.get()
	case "EXISTS":
		return a.res(map[string]any{"value": k != nil}), 0, nil, nil
	case "TTL":
		return a.ttl()
	case "SISMEMBER", "HEXISTS", "SCARD", "HLEN":
		return a.member()
	case "SET":
		return a.set()
	case "DEL":
		if k == nil {
			return a.num(0), 0, changes, nil
		}
		return a.num(1), -k.Items, append(changes, change{Op: opDelKey}), nil
	case "INCR", "DECR", "INCRBY", "DECRBY":
		return a.incr()
	case "EXPIRE":
		return a.expire()
	case "PERSIST":
		if k == nil || k.Expires.IsZero() {
			return a.num(0), 0, changes, nil
		}
		nk := *k
		nk.Expires = time.Time{}
		return a.num(1), 0, append(changes, change{Op: opPutKey, Key: nk}), nil
	case "SADD", "HSET", "HINCRBY":
		return a.putItem()
	case "SREM", "HDEL":
		return a.delItem()
	}
	return Result{}, 0, nil, fail(ReasonStorage)
}

func (a *applyOp) get() (Result, int64, []change, error) {
	t := typeString
	if a.cmd.Name == "HGET" {
		t = typeHash
	}
	if a.wrong(t) {
		return Result{}, 0, nil, fail(ReasonWrongType)
	}
	var v []byte
	exists := false
	if t == typeString && a.k != nil {
		v, exists = a.k.Value, true
	}
	if t == typeHash && a.it != nil {
		v, exists = a.it.Value, true
	}
	return a.res(map[string]any{"exists": exists, "value": string(v), "number": numberOf(v, exists), "bool": boolOf(v, exists)}), 0, nil, nil
}

func (a *applyOp) ttl() (Result, int64, []change, error) {
	switch {
	case a.k == nil:
		return a.num(-2), 0, nil, nil
	case a.k.Expires.IsZero():
		return a.num(-1), 0, nil, nil
	}
	ms := a.k.Expires.Sub(a.now).Milliseconds()
	return a.num((ms + 500) / 1000), 0, nil, nil
}

func (a *applyOp) member() (Result, int64, []change, error) {
	t := typeSet
	if a.cmd.Name == "HEXISTS" || a.cmd.Name == "HLEN" {
		t = typeHash
	}
	if a.wrong(t) {
		return Result{}, 0, nil, fail(ReasonWrongType)
	}
	if a.cmd.Name == "SISMEMBER" || a.cmd.Name == "HEXISTS" {
		return a.res(map[string]any{"value": a.it != nil}), 0, nil, nil
	}
	var n int64
	if a.k != nil {
		n = a.k.Items
	}
	return a.num(n), 0, nil, nil
}

func (a *applyOp) set() (Result, int64, []change, error) {
	k, changes := a.k, a.changes
	exists := k != nil
	if (a.cmd.NX && exists) || (a.cmd.XX && !exists) {
		return a.res(map[string]any{"ok": false}), 0, changes, nil
	}
	nk := keyState{Type: typeString, Value: clone(a.args[1]), Items: 1}
	if a.cmd.KeepTTL && exists {
		nk.Expires = k.Expires
	}
	if a.cmd.TTL > 0 {
		nk.Expires = a.now.Add(a.cmd.TTL)
	}
	var old int64
	if exists {
		old = k.Items
		if k.Type != typeString {
			changes = append(changes, change{Op: opDelKey})
		}
	}
	changes = append(changes, change{Op: opPutKey, Key: nk})
	return a.res(map[string]any{"ok": true}), 1 - old, changes, nil
}

func (a *applyOp) incrDelta() (int64, error) {
	switch a.cmd.Name {
	case "INCR":
		return 1, nil
	case "DECR":
		return -1, nil
	case "INCRBY", "DECRBY":
		n, ok := parseInt(a.args[1])
		if !ok {
			return 0, fail(ReasonNotInteger)
		}
		if a.cmd.Name == "DECRBY" {
			if n == math.MinInt64 {
				return 0, fail(ReasonOverflow)
			}
			return -n, nil
		}
		return n, nil
	}
	return 0, nil
}

func (a *applyOp) incr() (Result, int64, []change, error) {
	k := a.k
	if a.wrong(typeString) {
		return Result{}, 0, nil, fail(ReasonWrongType)
	}
	delta, err := a.incrDelta()
	if err != nil {
		return Result{}, 0, nil, err
	}
	var cur []byte
	if k != nil {
		cur = k.Value
	}
	sum, err := addTo(cur, k != nil, delta)
	if err != nil {
		return Result{}, 0, nil, err
	}
	nk := keyState{Type: typeString, Items: 1}
	var net int64 = 1
	if k != nil {
		nk, net = *k, 0
	}
	nk.Value = []byte(strconv.FormatInt(sum, 10))
	return a.num(sum), net, append(a.changes, change{Op: opPutKey, Key: nk}), nil
}

func (a *applyOp) expire() (Result, int64, []change, error) {
	k, changes := a.k, a.changes
	secs, ok := parseInt(a.args[1])
	if !ok {
		return Result{}, 0, nil, fail(ReasonNotInteger)
	}
	if k == nil {
		return a.num(0), 0, changes, nil
	}
	if secs <= 0 {
		return a.num(1), -k.Items, append(changes, change{Op: opDelKey}), nil
	}
	if secs > maxExpireSeconds {
		return Result{}, 0, nil, fail(ReasonNotInteger)
	}
	nk := *k
	nk.Expires = a.now.Add(time.Duration(secs) * time.Second)
	return a.num(1), 0, append(changes, change{Op: opPutKey, Key: nk}), nil
}

func (a *applyOp) putItem() (Result, int64, []change, error) {
	k, it, changes := a.k, a.it, a.changes
	t := typeSet
	if a.cmd.Name != "SADD" {
		t = typeHash
	}
	if a.wrong(t) {
		return Result{}, 0, nil, fail(ReasonWrongType)
	}
	var value []byte
	var out int64
	switch a.cmd.Name {
	case "SADD":
		if it != nil {
			return a.num(0), 0, changes, nil
		}
		out = 1
	case "HSET":
		value = clone(a.args[2])
		if it == nil {
			out = 1
		}
	case "HINCRBY":
		delta, ok := parseInt(a.args[2])
		if !ok {
			return Result{}, 0, nil, fail(ReasonNotInteger)
		}
		var cur []byte
		if it != nil {
			cur = it.Value
		}
		sum, err := addTo(cur, it != nil, delta)
		if err != nil {
			return Result{}, 0, nil, err
		}
		value = []byte(strconv.FormatInt(sum, 10))
		out = sum
	}
	put := change{Op: opPutItem, Field: clone(a.args[1]), Value: value}
	if it != nil {
		return a.num(out), 0, append(changes, put), nil
	}
	nk := keyState{Type: t}
	if k != nil {
		nk = *k
	}
	nk.Items++
	return a.num(out), 1, append(changes, change{Op: opPutKey, Key: nk}, put), nil
}

func (a *applyOp) delItem() (Result, int64, []change, error) {
	t := typeSet
	if a.cmd.Name == "HDEL" {
		t = typeHash
	}
	if a.wrong(t) {
		return Result{}, 0, nil, fail(ReasonWrongType)
	}
	if a.it == nil {
		return a.num(0), 0, a.changes, nil
	}
	if a.k.Items <= 1 {
		return a.num(1), -1, append(a.changes, change{Op: opDelKey}), nil
	}
	nk := *a.k
	nk.Items--
	return a.num(1), -1, append(a.changes, change{Op: opDelItem, Field: clone(a.args[1])}, change{Op: opPutKey, Key: nk}), nil
}

const maxExpireSeconds = math.MaxInt64 / int64(time.Second) / 2

// 整数运算在 Go 里做，不能挪进 SQL：两种数据库对不是整数的字符串处理不一样
// （强转、截断或报错各不相同），结果就和 Valkey 对不上。
func addTo(cur []byte, exists bool, delta int64) (int64, error) {
	var n int64
	if exists {
		v, ok := parseInt(cur)
		if !ok {
			return 0, fail(ReasonNotInteger)
		}
		n = v
	}
	if (delta > 0 && n > math.MaxInt64-delta) || (delta < 0 && n < math.MinInt64-delta) {
		return 0, fail(ReasonOverflow)
	}
	return n + delta, nil
}

func numberOf(v []byte, exists bool) any {
	if !exists || !isDecimal(v) {
		return nil
	}
	if n, err := strconv.ParseInt(string(v), 10, 64); err == nil {
		return n
	}
	f, err := strconv.ParseFloat(string(v), 64)
	if err != nil || math.IsInf(f, 0) {
		return nil
	}
	return f
}

func isDecimal(v []byte) bool {
	s := v
	if len(s) > 0 && s[0] == '-' {
		s = s[1:]
	}
	digits, dot := 0, -1
	for i, c := range s {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '.' && dot < 0:
			dot = i
		default:
			return false
		}
	}
	if digits == 0 {
		return false
	}
	return dot < 0 || (dot > 0 && dot < len(s)-1)
}

func boolOf(v []byte, exists bool) any {
	if !exists {
		return nil
	}
	switch string(v) {
	case "true", "1":
		return true
	case "false", "0":
		return false
	}
	return nil
}
