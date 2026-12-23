package groupkv

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/madousho-ai/rulegram/internal/condexpr"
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
	CodeRequired        = "required"
	CodeSyntax          = "kv_syntax"
	CodeUnknownCommand  = "kv_unknown_command"
	CodeWrongNode       = "kv_wrong_node"
	CodeArity           = "kv_arity"
	CodeNoInterpolation = "kv_no_interpolation"
	CodeKeyInvalid      = ReasonKeyInvalid
	CodeNotInteger      = ReasonNotInteger
	CodeTooLarge        = ReasonTooLarge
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
	Args    []condexpr.Arg
	Opts    []string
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
		}
	}
	r.Fields["full"] = true
	return r
}

func issueAt(code string, a condexpr.Arg, detail string) condexpr.Issue {
	return condexpr.Issue{Code: code, From: a.From, To: a.To, Detail: detail}
}

func Parse(line string, write bool) (Command, []condexpr.Issue) {
	args, iss := condexpr.SplitArgs(line)
	if iss != nil {
		if iss.Code == condexpr.CodeArgSyntax {
			iss.Code = CodeSyntax
		}
		return Command{}, []condexpr.Issue{*iss}
	}
	if len(args) == 0 {
		return Command{}, []condexpr.Issue{{Code: CodeRequired, From: 0, To: utf16Len(line)}}
	}
	head := args[0]
	if len(head.Interps) > 0 {
		return Command{}, []condexpr.Issue{issueAt(CodeNoInterpolation, head, "")}
	}
	name := strings.ToUpper(head.Text)
	sp, ok := table[name]
	if !ok {
		return Command{}, []condexpr.Issue{issueAt(CodeUnknownCommand, head, "")}
	}
	if sp.write != write {
		return Command{}, []condexpr.Issue{issueAt(CodeWrongNode, head, "")}
	}
	cmd := Command{Name: name, Write: write}
	rest := args[1:]
	whole := condexpr.Issue{Code: CodeArity, From: 0, To: utf16Len(line)}
	if len(rest) < len(sp.params) || (name != "SET" && len(rest) != len(sp.params)) {
		return Command{}, []condexpr.Issue{whole}
	}
	cmd.Args = rest[:len(sp.params)]
	if issue := parseOptions(&cmd, rest[len(sp.params):]); issue != nil {
		return Command{}, []condexpr.Issue{*issue}
	}
	var issues []condexpr.Issue
	for i, p := range sp.params {
		a := cmd.Args[i]
		if len(a.Interps) > 0 {
			continue
		}
		if reason := checkParam(p, []byte(a.Text)); reason != "" {
			if reason == ReasonKeyEmpty {
				reason = CodeKeyInvalid
			}
			issues = append(issues, issueAt(reason, a, ""))
		}
	}
	if len(issues) > 0 {
		return Command{}, issues
	}
	return cmd, nil
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}

func parseOptions(cmd *Command, opts []condexpr.Arg) *condexpr.Issue {
	ttlSet := false
	for i := 0; i < len(opts); i++ {
		a := opts[i]
		if len(a.Interps) > 0 {
			is := issueAt(CodeNoInterpolation, a, "")
			return &is
		}
		word := strings.ToUpper(a.Text)
		bad := func(detail string) *condexpr.Issue {
			is := issueAt(CodeSyntax, a, detail)
			return &is
		}
		switch word {
		case "NX", "XX":
			if cmd.NX || cmd.XX {
				return bad("NX and XX at most once")
			}
			cmd.NX = word == "NX"
			cmd.XX = word == "XX"
			cmd.Opts = append(cmd.Opts, word)
		case "KEEPTTL":
			if ttlSet {
				return bad("EX, PX and KEEPTTL at most once")
			}
			ttlSet = true
			cmd.KeepTTL = true
			cmd.Opts = append(cmd.Opts, word)
		case "EX", "PX":
			if ttlSet {
				return bad("EX, PX and KEEPTTL at most once")
			}
			ttlSet = true
			if i+1 >= len(opts) {
				return bad(word + " needs a positive integer")
			}
			i++
			v := opts[i]
			n, ok := parseInt([]byte(v.Text))
			if len(v.Interps) > 0 || !ok || n <= 0 {
				is := issueAt(CodeSyntax, v, word+" needs a positive integer")
				return &is
			}
			unit := time.Second
			if word == "PX" {
				unit = time.Millisecond
			}
			if n > int64(1<<62)/int64(unit) {
				is := issueAt(CodeSyntax, v, "expire time out of range")
				return &is
			}
			cmd.TTL = time.Duration(n) * unit
			cmd.Opts = append(cmd.Opts, word, v.Text)
		default:
			return bad("unknown option")
		}
	}
	return nil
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
