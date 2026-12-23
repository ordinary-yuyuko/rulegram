package groupkv

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/rulegram/internal/condexpr"
)

func parseOK(t *testing.T, line string, write bool) Command {
	t.Helper()
	cmd, issues := Parse(line, write)
	if len(issues) != 0 {
		t.Fatalf("%q: %+v", line, issues)
	}
	return cmd
}

func firstCode(issues []condexpr.Issue) string {
	if len(issues) == 0 {
		return ""
	}
	return issues[0].Code
}

func TestParseCommands(t *testing.T) {
	cmd := parseOK(t, `SET k "a b" EX 600 NX`, true)
	if cmd.Name != "SET" || !cmd.Write || len(cmd.Args) != 2 || cmd.Args[1].Text != "a b" {
		t.Errorf("set: %+v", cmd)
	}
	if !cmd.NX || cmd.XX || cmd.KeepTTL || cmd.TTL != 600*time.Second || !reflect.DeepEqual(cmd.Opts, []string{"EX", "600", "NX"}) {
		t.Errorf("set options: %+v", cmd)
	}

	for _, tc := range []struct {
		line  string
		write bool
		name  string
	}{
		{`set k 1`, true, "SET"},
		{`Set k 1 nx ex 5`, true, "SET"},
		{`get k`, false, "GET"},
		{`hIncrBy h f 2`, true, "HINCRBY"},
		{`SET k v KEEPTTL XX`, true, "SET"},
		{`SET k v px 1500`, true, "SET"},
		{`SET {{ src.sender.id }} {{ src.sender.name }}`, true, "SET"},
		{`INCRBY k {{ d1.n }}`, true, "INCRBY"},
		{`EXPIRE k {{ d1.n }}`, true, "EXPIRE"},
		{`SET k ""`, true, "SET"},
		{`SADD s ""`, true, "SADD"},
		{`HSET h "" ""`, true, "HSET"},
		{`DECRBY k -9223372036854775808`, true, "DECRBY"},
	} {
		cmd := parseOK(t, tc.line, tc.write)
		if cmd.Name != tc.name {
			t.Errorf("%q: %s", tc.line, cmd.Name)
		}
	}
	lower := parseOK(t, `Set k 1 nx ex 5`, true)
	upper := parseOK(t, `SET k 1 NX EX 5`, true)
	if lower.NX != upper.NX || lower.TTL != upper.TTL || !reflect.DeepEqual(lower.Opts, upper.Opts) {
		t.Errorf("case: %+v %+v", lower, upper)
	}
	if px := parseOK(t, `SET k v PX 1500`, true); px.TTL != 1500*time.Millisecond {
		t.Errorf("px: %+v", px)
	}
	if kt := parseOK(t, `SET k v KEEPTTL`, true); !kt.KeepTTL || kt.TTL != 0 {
		t.Errorf("keepttl: %+v", kt)
	}

	for _, tc := range []struct {
		line  string
		write bool
		code  string
	}{
		{``, true, CodeRequired},
		{"  \n\t", false, CodeRequired},
		{"SET k " + strings.Repeat("v", 1995), true, condexpr.CodeTplTooLong},
		{"SET k " + strings.Repeat("{{ 1 }}", 21), true, condexpr.CodeTplTooMany},
		{`SET k {{ x`, true, condexpr.CodeTplUnclosed},
		{`SET k "a b`, true, CodeSyntax},
		{`SET k "a\n"`, true, CodeSyntax},
		{`{{ c }} k v`, true, CodeNoInterpolation},
		{`SET k v {{ o }}`, true, CodeNoInterpolation},
		{`SET k v EX {{ n }}`, true, CodeSyntax},
		{`KEYS *`, false, CodeUnknownCommand},
		{`FLUSHALL`, true, CodeUnknownCommand},
		{`MGET a b`, false, CodeUnknownCommand},
		{`SMEMBERS s`, false, CodeUnknownCommand},
		{`INCRBYFLOAT k 1`, true, CodeUnknownCommand},
		{`DEL a b`, true, CodeArity},
		{`SADD s a b`, true, CodeArity},
		{`GET`, false, CodeArity},
		{`SET k`, true, CodeArity},
		{`HSET h f`, true, CodeArity},
		{`SET k 1`, false, CodeWrongNode},
		{`GET k`, true, CodeWrongNode},
		{`SET k v NX XX`, true, CodeSyntax},
		{`SET k v EX 5 KEEPTTL`, true, CodeSyntax},
		{`SET k v EX 5 PX 5`, true, CodeSyntax},
		{`SET k v EX 0`, true, CodeSyntax},
		{`SET k v EX -1`, true, CodeSyntax},
		{`SET k v EX abc`, true, CodeSyntax},
		{`SET k v EX`, true, CodeSyntax},
		{`SET k v NX NX`, true, CodeSyntax},
		{`SET k v GET`, true, CodeSyntax},
		{`SET "a b" 1`, true, CodeKeyInvalid},
		{`SET "" 1`, true, CodeKeyInvalid},
		{`INCRBY k 1.5`, true, CodeNotInteger},
		{`INCRBY k +1`, true, CodeNotInteger},
		{`EXPIRE k abc`, true, CodeNotInteger},
		{`HINCRBY h f 99999999999999999999`, true, CodeNotInteger},
		{"SET " + strings.Repeat("k", 257) + " 1", true, CodeTooLarge},
		{"SET k " + strings.Repeat("v", 1995), true, condexpr.CodeTplTooLong},
	} {
		_, issues := Parse(tc.line, tc.write)
		if firstCode(issues) != tc.code {
			t.Errorf("%q: want %s got %+v", tc.line, tc.code, issues)
		}
	}

	_, issues := Parse(`SET k v {{ o }}`, true)
	if len(issues) != 1 || issues[0].From != 8 || issues[0].To != 15 {
		t.Errorf("option position: %+v", issues)
	}
	_, issues = Parse(`SET k "a b`, true)
	if len(issues) != 1 || issues[0].From != 6 || issues[0].To != 10 {
		t.Errorf("quote position: %+v", issues)
	}
	_, issues = Parse(`  KEYS *`, false)
	if len(issues) != 1 || issues[0].From != 2 || issues[0].To != 6 {
		t.Errorf("unknown position: %+v", issues)
	}
	_, issues = Parse(`SET k v EX 5 KEEPTTL`, true)
	if len(issues) != 1 || issues[0].From != 13 || issues[0].To != 20 {
		t.Errorf("conflict position: %+v", issues)
	}
	_, issues = Parse(`SET "a b" 1`, true)
	if len(issues) != 1 || issues[0].From != 4 || issues[0].To != 9 {
		t.Errorf("key position: %+v", issues)
	}
	_, issues = Parse(`SET k`, true)
	if len(issues) != 1 || issues[0].From != 0 || issues[0].To != 5 {
		t.Errorf("arity position: %+v", issues)
	}

	big := strings.Repeat("v", MaxValueBytes+1)
	if _, issues := Parse("SET k "+big, true); firstCode(issues) != condexpr.CodeTplTooLong {
		t.Errorf("4097-byte literal is over the line limit first: %+v", issues)
	}
	if _, issues := Parse("SET k "+strings.Repeat("字", 1366), true); firstCode(issues) != CodeTooLarge {
		t.Errorf("value over 4096 bytes: %+v", issues)
	}
}

func checkReason(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	if err != nil {
		return "other:" + err.Error()
	}
	return ""
}

func TestCheckArgs(t *testing.T) {
	set := parseOK(t, `SET {{ a }} {{ b }}`, true)
	incr := parseOK(t, `INCRBY {{ a }} {{ b }}`, true)
	expire := parseOK(t, `EXPIRE {{ a }} {{ b }}`, true)
	sadd := parseOK(t, `SADD {{ a }} {{ b }}`, true)
	hset := parseOK(t, `HSET {{ a }} {{ b }} {{ c }}`, true)
	hincr := parseOK(t, `HINCRBY {{ a }} {{ b }} {{ c }}`, true)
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
	sh := parseOK(t, `GET k`, false).Shape()
	if sh.Kind != condexpr.KindStruct || !reflect.DeepEqual(sh.Fields, read) {
		t.Errorf("shape: %+v", sh)
	}
}
