package groupkv

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
)

func cmdOf(t *testing.T, name string) Command {
	t.Helper()
	cmd, ok := Lookup(name)
	if !ok {
		t.Fatalf("no command %s", name)
	}
	return cmd
}

func TestOpCommand(t *testing.T) {
	for _, tc := range []struct {
		op     string
		write  bool
		name   string
		params []string
	}{
		{"get", false, "GET", []string{"key"}},
		{"exists", false, "EXISTS", []string{"key"}},
		{"ttl", false, "TTL", []string{"key"}},
		{"set_has", false, "SISMEMBER", []string{"key", "member"}},
		{"set_size", false, "SCARD", []string{"key"}},
		{"hash_get", false, "HGET", []string{"key", "field"}},
		{"hash_has", false, "HEXISTS", []string{"key", "field"}},
		{"hash_size", false, "HLEN", []string{"key"}},
		{"set", true, "SET", []string{"key", "value"}},
		{"delete", true, "DEL", []string{"key"}},
		{"incr", true, "INCRBY", []string{"key", "amount"}},
		{"expire", true, "EXPIRE", []string{"key", "seconds"}},
		{"persist", true, "PERSIST", []string{"key"}},
		{"set_add", true, "SADD", []string{"key", "member"}},
		{"set_remove", true, "SREM", []string{"key", "member"}},
		{"hash_set", true, "HSET", []string{"key", "field", "value"}},
		{"hash_delete", true, "HDEL", []string{"key", "field"}},
		{"hash_incr", true, "HINCRBY", []string{"key", "field", "amount"}},
	} {
		cmd, ok := OpCommand(tc.op, tc.write)
		if !ok || cmd.Name != tc.name || cmd.Write != tc.write || !reflect.DeepEqual(cmd.Params(), tc.params) {
			t.Errorf("%s: %+v %v %v", tc.op, cmd, ok, cmd.Params())
		}
		if _, ok := OpCommand(tc.op, !tc.write); ok {
			t.Errorf("%s accepted on the wrong node", tc.op)
		}
	}
	if len(ReadOps)+len(WriteOps) != 18 {
		t.Errorf("ops: %v %v", ReadOps, WriteOps)
	}
	for _, op := range []string{"", "GET", "keys", "flushall", "decr"} {
		if _, ok := OpCommand(op, false); ok {
			t.Errorf("%q accepted", op)
		}
		if _, ok := OpCommand(op, true); ok {
			t.Errorf("%q accepted", op)
		}
	}
	for _, tc := range []struct {
		in   string
		want time.Duration
		ok   bool
	}{{"600", 600 * time.Second, true}, {"0", 0, false}, {"-1", 0, false}, {"+1", 0, false}, {"1.5", 0, false}, {"9223372036854775807", 0, false}} {
		d, ok := ParsePositive([]byte(tc.in), time.Second)
		if d != tc.want || ok != tc.ok {
			t.Errorf("%q: %v %v", tc.in, d, ok)
		}
	}
}

func checkReason(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Reason
	}
	if err != nil {
		return "other:" + err.Error()
	}
	return ""
}

func TestCheckArgs(t *testing.T) {
	set := cmdOf(t, "SET")
	incr := cmdOf(t, "INCRBY")
	expire := cmdOf(t, "EXPIRE")
	sadd := cmdOf(t, "SADD")
	hset := cmdOf(t, "HSET")
	hincr := cmdOf(t, "HINCRBY")
	k257 := strings.Repeat("k", MaxKeyBytes+1)
	v4097 := strings.Repeat("v", MaxValueBytes+1)
	for _, tc := range []struct {
		name string
		cmd  Command
		args []string
		want string
	}{
		{"key empty", set, []string{"", "v"}, ReasonKeyEmpty},
		{"key space", set, []string{"a b", "v"}, ReasonKeyInvalid},
		{"key tab", set, []string{"a\tb", "v"}, ReasonKeyInvalid},
		{"key ideographic space", set, []string{"a\u3000b", "v"}, ReasonKeyInvalid},
		{"key control", set, []string{"a\x01b", "v"}, ReasonKeyInvalid},
		{"key not utf8", set, []string{"a\xffb", "v"}, ReasonKeyInvalid},
		{"key 257 bytes", set, []string{k257, "v"}, ReasonTooLarge},
		{"key size before name rule", set, []string{k257[:200] + " " + k257[:60], "v"}, ReasonTooLarge},
		{"key 256 bytes", set, []string{k257[:MaxKeyBytes], "v"}, ""},
		{"key 中文", set, []string{"警告:张三", "v"}, ""},
		{"value 4097 bytes", set, []string{"k", v4097}, ReasonTooLarge},
		{"value 4096 bytes", set, []string{"k", v4097[:MaxValueBytes]}, ""},
		{"key checked before value", set, []string{"", v4097}, ReasonKeyEmpty},
		{"value empty", set, []string{"k", ""}, ""},
		{"value with spaces", set, []string{"k", "x EX 1"}, ""},
		{"member empty", sadd, []string{"s", ""}, ""},
		{"member 4097 bytes", sadd, []string{"s", v4097}, ReasonTooLarge},
		{"field empty", hset, []string{"h", "", ""}, ""},
		{"field 4097 bytes", hset, []string{"h", v4097, "1"}, ReasonTooLarge},
		{"hash value 4097 bytes", hset, []string{"h", "f", v4097}, ReasonTooLarge},
		{"incr ok", incr, []string{"k", "-5"}, ""},
		{"incr min", incr, []string{"k", "-9223372036854775808"}, ""},
		{"incr leading space", incr, []string{"k", " 5"}, ReasonNotInteger},
		{"incr trailing space", incr, []string{"k", "5 "}, ReasonNotInteger},
		{"incr plus", incr, []string{"k", "+5"}, ReasonNotInteger},
		{"incr decimal", incr, []string{"k", "1.0"}, ReasonNotInteger},
		{"incr empty", incr, []string{"k", ""}, ReasonNotInteger},
		{"incr overflow", incr, []string{"k", "9223372036854775808"}, ReasonNotInteger},
		{"hincr", hincr, []string{"h", "f", "x"}, ReasonNotInteger},
		{"hincr field size first", hincr, []string{"h", v4097, "x"}, ReasonTooLarge},
		{"expire", expire, []string{"k", "1.5"}, ReasonNotInteger},
		{"expire negative", expire, []string{"k", "-1"}, ""},
		{"size before integer", incr, []string{k257, "x"}, ReasonTooLarge},
	} {
		args := make([][]byte, len(tc.args))
		for i, a := range tc.args {
			args[i] = []byte(a)
		}
		if got := checkReason(CheckArgs(tc.cmd, args)); got != tc.want {
			t.Errorf("%s: want %q got %q", tc.name, tc.want, got)
		}
	}
}

func TestErrorReasons(t *testing.T) {
	want := []string{"group_kv_busy", "group_kv_disabled", "kv_wrong_type", "kv_not_integer", "kv_overflow", "kv_key_empty", "kv_key_invalid", "kv_too_large", "kv_storage"}
	if !reflect.DeepEqual(Reasons, want) {
		t.Errorf("reasons: %v", Reasons)
	}
	err := error(&Error{Reason: ReasonOverflow})
	if checkReason(err) != "kv_overflow" || err.Error() == "" {
		t.Errorf("error: %v", err)
	}
	if MaxKeyBytes != 256 || MaxValueBytes != 4096 {
		t.Errorf("limits: %d %d", MaxKeyBytes, MaxValueBytes)
	}
}

func TestResultFields(t *testing.T) {
	str := condexpr.Shape{Kind: condexpr.KindString}
	num := condexpr.Shape{Kind: condexpr.KindNumber}
	flag := condexpr.Shape{Kind: condexpr.KindBool}
	full := flag
	read := map[string]condexpr.Shape{
		"exists": flag, "value": str, "full": full,
		"number": {Kind: condexpr.KindNumber, Nullable: true},
		"bool":   {Kind: condexpr.KindBool, Nullable: true},
	}
	boolean := map[string]condexpr.Shape{"value": flag, "full": full}
	number := map[string]condexpr.Shape{"value": num, "full": full}
	want := map[string]map[string]condexpr.Shape{
		"GET": read, "HGET": read,
		"EXISTS": boolean, "SISMEMBER": boolean, "HEXISTS": boolean,
		"TTL": number, "SCARD": number, "HLEN": number,
		"INCR": number, "INCRBY": number, "DECR": number, "DECRBY": number, "HINCRBY": number,
		"SET":  {"ok": flag, "full": full},
		"SADD": number, "HSET": number,
		"DEL": number, "SREM": number, "HDEL": number, "EXPIRE": number, "PERSIST": number,
	}
	if len(Commands()) != len(want) {
		t.Errorf("commands: %v", Commands())
	}
	for _, name := range Commands() {
		w, ok := want[name]
		if !ok {
			t.Errorf("unexpected command %s", name)
			continue
		}
		got := map[string]condexpr.Shape{}
		for _, f := range ResultFields(name) {
			got[f.Name] = condexpr.Shape{Kind: f.Kind, Nullable: f.Nullable}
		}
		if !reflect.DeepEqual(got, w) {
			t.Errorf("%s fields: %+v", name, got)
		}
	}
	sh := cmdOf(t, "GET").Shape()
	if sh.Kind != condexpr.KindStruct || !reflect.DeepEqual(sh.Fields, read) {
		t.Errorf("shape: %+v", sh)
	}
}
