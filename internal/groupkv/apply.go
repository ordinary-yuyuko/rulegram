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
	res := func(vals map[string]any) Result { return newResult(cmd, vals) }
	num := func(n int64) Result { return res(map[string]any{"value": n}) }
	wrong := func(t kvType) bool { return k != nil && k.Type != t }
	errWrong := fail(ReasonWrongType)

	switch cmd.Name {
	case "GET", "HGET":
		t := typeString
		if cmd.Name == "HGET" {
			t = typeHash
		}
		if wrong(t) {
			return Result{}, 0, nil, errWrong
		}
		var v []byte
		exists := false
		if t == typeString && k != nil {
			v, exists = k.Value, true
		}
		if t == typeHash && it != nil {
			v, exists = it.Value, true
		}
		return res(map[string]any{"exists": exists, "value": string(v), "number": numberOf(v, exists), "bool": boolOf(v, exists)}), 0, nil, nil

	case "EXISTS":
		return res(map[string]any{"value": k != nil}), 0, nil, nil

	case "TTL":
		switch {
		case k == nil:
			return num(-2), 0, nil, nil
		case k.Expires.IsZero():
			return num(-1), 0, nil, nil
		}
		ms := k.Expires.Sub(now).Milliseconds()
		return num((ms + 500) / 1000), 0, nil, nil

	case "SISMEMBER", "HEXISTS", "SCARD", "HLEN":
		t := typeSet
		if cmd.Name == "HEXISTS" || cmd.Name == "HLEN" {
			t = typeHash
		}
		if wrong(t) {
			return Result{}, 0, nil, errWrong
		}
		if cmd.Name == "SISMEMBER" || cmd.Name == "HEXISTS" {
			return res(map[string]any{"value": it != nil}), 0, nil, nil
		}
		var n int64
		if k != nil {
			n = k.Items
		}
		return num(n), 0, nil, nil

	case "SET":
		exists := k != nil
		if (cmd.NX && exists) || (cmd.XX && !exists) {
			return res(map[string]any{"ok": false}), 0, changes, nil
		}
		nk := keyState{Type: typeString, Value: clone(args[1]), Items: 1}
		if cmd.KeepTTL && exists {
			nk.Expires = k.Expires
		}
		if cmd.TTL > 0 {
			nk.Expires = now.Add(cmd.TTL)
		}
		var old int64
		if exists {
			old = k.Items
			if k.Type != typeString {
				changes = append(changes, change{Op: opDelKey})
			}
		}
		changes = append(changes, change{Op: opPutKey, Key: nk})
		return res(map[string]any{"ok": true}), 1 - old, changes, nil

	case "DEL":
		if k == nil {
			return num(0), 0, changes, nil
		}
		return num(1), -k.Items, append(changes, change{Op: opDelKey}), nil

	case "INCR", "DECR", "INCRBY", "DECRBY":
		if wrong(typeString) {
			return Result{}, 0, nil, errWrong
		}
		var delta int64
		switch cmd.Name {
		case "INCR":
			delta = 1
		case "DECR":
			delta = -1
		case "INCRBY", "DECRBY":
			n, ok := parseInt(args[1])
			if !ok {
				return Result{}, 0, nil, fail(ReasonNotInteger)
			}
			delta = n
			if cmd.Name == "DECRBY" {
				if n == math.MinInt64 {
					return Result{}, 0, nil, fail(ReasonOverflow)
				}
				delta = -n
			}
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
		return num(sum), net, append(changes, change{Op: opPutKey, Key: nk}), nil

	case "EXPIRE":
		secs, ok := parseInt(args[1])
		if !ok {
			return Result{}, 0, nil, fail(ReasonNotInteger)
		}
		if k == nil {
			return num(0), 0, changes, nil
		}
		if secs <= 0 {
			return num(1), -k.Items, append(changes, change{Op: opDelKey}), nil
		}
		if secs > maxExpireSeconds {
			return Result{}, 0, nil, fail(ReasonNotInteger)
		}
		nk := *k
		nk.Expires = now.Add(time.Duration(secs) * time.Second)
		return num(1), 0, append(changes, change{Op: opPutKey, Key: nk}), nil

	case "PERSIST":
		if k == nil || k.Expires.IsZero() {
			return num(0), 0, changes, nil
		}
		nk := *k
		nk.Expires = time.Time{}
		return num(1), 0, append(changes, change{Op: opPutKey, Key: nk}), nil

	case "SADD", "HSET", "HINCRBY":
		t := typeSet
		if cmd.Name != "SADD" {
			t = typeHash
		}
		if wrong(t) {
			return Result{}, 0, nil, errWrong
		}
		var value []byte
		var out int64
		switch cmd.Name {
		case "SADD":
			if it != nil {
				return num(0), 0, changes, nil
			}
			out = 1
		case "HSET":
			value = clone(args[2])
			if it == nil {
				out = 1
			}
		case "HINCRBY":
			delta, ok := parseInt(args[2])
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
		put := change{Op: opPutItem, Field: clone(args[1]), Value: value}
		if it != nil {
			return num(out), 0, append(changes, put), nil
		}
		nk := keyState{Type: t}
		if k != nil {
			nk = *k
		}
		nk.Items++
		return num(out), 1, append(changes, change{Op: opPutKey, Key: nk}, put), nil

	case "SREM", "HDEL":
		t := typeSet
		if cmd.Name == "HDEL" {
			t = typeHash
		}
		if wrong(t) {
			return Result{}, 0, nil, errWrong
		}
		if it == nil {
			return num(0), 0, changes, nil
		}
		if k.Items <= 1 {
			return num(1), -1, append(changes, change{Op: opDelKey}), nil
		}
		nk := *k
		nk.Items--
		return num(1), -1, append(changes, change{Op: opDelItem, Field: clone(args[1])}, change{Op: opPutKey, Key: nk}), nil
	}
	return Result{}, 0, nil, fail(ReasonStorage)
}

const maxExpireSeconds = int64(math.MaxInt64/int64(time.Second)) / 2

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
