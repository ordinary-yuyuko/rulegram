package groupkv

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
)

const (
	MaxKeyBytes   = 256
	MaxValueBytes = 4096
)

const (
	ReasonBusy       = "group_kv_busy"
	ReasonDisabled   = "group_kv_disabled"
	ReasonWrongType  = "kv_wrong_type"
	ReasonNotInteger = "kv_not_integer"
	ReasonOverflow   = "kv_overflow"
	ReasonKeyEmpty   = "kv_key_empty"
	ReasonKeyInvalid = "kv_key_invalid"
	ReasonTooLarge   = "kv_too_large"
	ReasonStorage    = "kv_storage"
)

var Reasons = []string{ReasonBusy, ReasonDisabled, ReasonWrongType, ReasonNotInteger, ReasonOverflow, ReasonKeyEmpty, ReasonKeyInvalid, ReasonTooLarge, ReasonStorage}

type Error struct {
	Reason string
}

func (e *Error) Error() string { return "group kv: " + e.Reason }

func fail(reason string) error { return &Error{Reason: reason} }

const (
	CodeKeyInvalid = ReasonKeyInvalid
	CodeNotInteger = ReasonNotInteger
	CodeTooLarge   = ReasonTooLarge
)

type param int

const (
	pKey param = iota
	pValue
	pMember
	pField
	pInt
)

type field struct {
	name     string
	kind     condexpr.Kind
	nullable bool
}

type Field struct {
	Name     string
	Kind     condexpr.Kind
	Nullable bool
}

var (
	fRead = []field{
		{"exists", condexpr.KindBool, false},
		{"value", condexpr.KindString, false},
		{"number", condexpr.KindNumber, true},
		{"bool", condexpr.KindBool, true},
		{"full", condexpr.KindBool, false},
	}
	fBool   = []field{{"value", condexpr.KindBool, false}, {"full", condexpr.KindBool, false}}
	fNumber = []field{{"value", condexpr.KindNumber, false}, {"full", condexpr.KindBool, false}}
	fSet    = []field{{"ok", condexpr.KindBool, false}, {"full", condexpr.KindBool, false}}
)

type spec struct {
	write  bool
	params []param
	fields []field
}

var table = map[string]spec{
	"GET":       {false, []param{pKey}, fRead},
	"EXISTS":    {false, []param{pKey}, fBool},
	"TTL":       {false, []param{pKey}, fNumber},
	"SISMEMBER": {false, []param{pKey, pMember}, fBool},
	"SCARD":     {false, []param{pKey}, fNumber},
	"HGET":      {false, []param{pKey, pField}, fRead},
	"HEXISTS":   {false, []param{pKey, pField}, fBool},
	"HLEN":      {false, []param{pKey}, fNumber},
	"SET":       {true, []param{pKey, pValue}, fSet},
	"DEL":       {true, []param{pKey}, fNumber},
	"INCR":      {true, []param{pKey}, fNumber},
	"DECR":      {true, []param{pKey}, fNumber},
	"INCRBY":    {true, []param{pKey, pInt}, fNumber},
	"DECRBY":    {true, []param{pKey, pInt}, fNumber},
	"EXPIRE":    {true, []param{pKey, pInt}, fNumber},
	"PERSIST":   {true, []param{pKey}, fNumber},
	"SADD":      {true, []param{pKey, pMember}, fNumber},
	"SREM":      {true, []param{pKey, pMember}, fNumber},
	"HSET":      {true, []param{pKey, pField, pValue}, fNumber},
	"HDEL":      {true, []param{pKey, pField}, fNumber},
	"HINCRBY":   {true, []param{pKey, pField, pInt}, fNumber},
}

func Commands() []string {
	names := make([]string, 0, len(table))
	for n := range table {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func ResultFields(name string) []Field {
	sp, ok := table[name]
	if !ok {
		return nil
	}
	out := make([]Field, len(sp.fields))
	for i, f := range sp.fields {
		out[i] = Field{Name: f.name, Kind: f.kind, Nullable: f.nullable}
	}
	return out
}

type Command struct {
	Name    string
	Write   bool
	NX      bool
	XX      bool
	KeepTTL bool
	TTL     time.Duration
}

func (c Command) spec() spec { return table[c.Name] }

func (c Command) Shape() condexpr.Shape {
	sh := condexpr.Shape{Kind: condexpr.KindStruct, Fields: map[string]condexpr.Shape{}}
	for _, f := range c.spec().fields {
		sh.Fields[f.name] = condexpr.Shape{Kind: f.kind, Nullable: f.nullable}
	}
	return sh
}

func (c Command) itemParam() int {
	for i, p := range c.spec().params {
		if p == pMember || p == pField {
			return i
		}
	}
	return -1
}

func newResult(c Command, vals map[string]any) Result {
	r := Result{Fields: make(map[string]any, len(c.spec().fields))}
	for _, f := range c.spec().fields {
		r.Fields[f.name] = vals[f.name]
	}
	r.Fields["full"] = false
	return r
}

func fullResult(c Command) Result {
	r := Result{Fields: map[string]any{}, Full: true}
	for _, f := range c.spec().fields {
		switch f.kind {
		case condexpr.KindNumber:
			r.Fields[f.name] = int64(0)
		case condexpr.KindBool:
			r.Fields[f.name] = false
		case condexpr.KindStruct, condexpr.KindString, condexpr.KindList, condexpr.KindAny:
		}
	}
	r.Fields["full"] = true
	return r
}

var opCommands = map[string]string{
	"get": "GET", "exists": "EXISTS", "ttl": "TTL", "set_has": "SISMEMBER", "set_size": "SCARD",
	"hash_get": "HGET", "hash_has": "HEXISTS", "hash_size": "HLEN",
	"set": "SET", "delete": "DEL", "incr": "INCRBY", "expire": "EXPIRE", "persist": "PERSIST",
	"set_add": "SADD", "set_remove": "SREM", "hash_set": "HSET", "hash_delete": "HDEL", "hash_incr": "HINCRBY",
}

var (
	ReadOps  = []string{"get", "exists", "ttl", "set_has", "set_size", "hash_get", "hash_has", "hash_size"}
	WriteOps = []string{"set", "delete", "incr", "expire", "persist", "set_add", "set_remove", "hash_set", "hash_delete", "hash_incr"}
)

func OpCommand(op string, write bool) (Command, bool) {
	name, ok := opCommands[op]
	if !ok || table[name].write != write {
		return Command{}, false
	}
	return Command{Name: name, Write: write}, true
}

func Lookup(name string) (Command, bool) {
	sp, ok := table[name]
	return Command{Name: name, Write: sp.write}, ok
}

func (c Command) Params() []string {
	params := c.spec().params
	out := make([]string, len(params))
	for i, p := range params {
		switch p {
		case pKey:
			out[i] = "key"
		case pValue:
			out[i] = "value"
		case pMember:
			out[i] = "member"
		case pField:
			out[i] = "field"
		case pInt:
			out[i] = "amount"
			if c.Name == "EXPIRE" {
				out[i] = "seconds"
			}
		}
	}
	return out
}

func CheckParam(c Command, i int, b []byte) string {
	params := c.spec().params
	if i < 0 || i >= len(params) {
		return ""
	}
	return checkParam(params[i], b)
}

func ParsePositive(b []byte, unit time.Duration) (time.Duration, bool) {
	n, ok := parseInt(b)
	if !ok || n <= 0 || n > int64(1<<62)/int64(unit) {
		return 0, false
	}
	return time.Duration(n) * unit, true
}

func checkParam(p param, b []byte) string {
	switch p {
	case pKey:
		if len(b) == 0 {
			return ReasonKeyEmpty
		}
		if len(b) > MaxKeyBytes {
			return ReasonTooLarge
		}
		if !utf8.Valid(b) {
			return ReasonKeyInvalid
		}
		for _, r := range string(b) {
			if unicode.IsSpace(r) || unicode.IsControl(r) {
				return ReasonKeyInvalid
			}
		}
	case pValue, pMember, pField:
		if len(b) > MaxValueBytes {
			return ReasonTooLarge
		}
	case pInt:
		if _, ok := parseInt(b); !ok {
			return ReasonNotInteger
		}
	}
	return ""
}

func CheckArgs(cmd Command, args [][]byte) error {
	params := cmd.spec().params
	if len(args) != len(params) {
		return fmt.Errorf("group kv: %s takes %d arguments, got %d", cmd.Name, len(params), len(args))
	}
	for _, phase := range [][]param{{pKey}, {pValue, pMember, pField}, {pInt}} {
		for i, p := range params {
			for _, want := range phase {
				if p == want {
					if reason := checkParam(p, args[i]); reason != "" {
						return fail(reason)
					}
				}
			}
		}
	}
	return nil
}

func parseInt(b []byte) (int64, bool) {
	s := string(b)
	if s == "" || s == "-" || s == "-0" || s[0] == '+' {
		return 0, false
	}
	digits := strings.TrimPrefix(s, "-")
	if len(digits) > 1 && digits[0] == '0' {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}
