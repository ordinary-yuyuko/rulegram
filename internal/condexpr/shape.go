package condexpr

import "github.com/expr-lang/expr/types"

type Kind string

const (
	KindStruct Kind = "struct"
	KindString Kind = "string"
	KindNumber Kind = "number"
	KindBool   Kind = "bool"
	KindList   Kind = "list"
	KindAny    Kind = "any"
)

type Shape struct {
	Kind     Kind             `json:"kind" enum:"struct,string,number,bool,list,any"`
	Fields   map[string]Shape `json:"fields,omitempty"`
	Values   []string         `json:"values,omitempty"`
	Nullable bool             `json:"nullable,omitempty"`
	Unit     bool             `json:"unit,omitempty"`
}

type Scope map[string]Shape

type Issue struct {
	Code   string `json:"code"`
	From   int    `json:"from"`
	To     int    `json:"to"`
	Param  string `json:"param"`
	Detail string `json:"detail"`
}

const (
	CodeSyntax          = "expr_syntax"
	CodeUnknownName     = "expr_unknown_name"
	CodeUnknownField    = "expr_unknown_field"
	CodeTypeMismatch    = "expr_type_mismatch"
	CodeNotBool         = "expr_not_bool"
	CodeValueNotAllowed = "expr_value_not_allowed"
	CodeRegex           = "expr_regex"
	CodeOptionalChain   = "expr_optional_chain"
	CodeTooLong         = "expr_too_long"
	CodeTooComplex      = "expr_too_complex"
	CodeOther           = "expr_other"

	CodeOutOfRange = "expr_out_of_range"
	CodeMaybeNil   = "expr_maybe_nil"
)

const (
	MaxLen   = 1000
	MaxNodes = 500
)

func (s Shape) exprType() types.Type {
	switch s.Kind {
	case KindStruct:
		m := types.Map{}
		for name, f := range s.Fields {
			m[name] = f.exprType()
		}
		return m
	case KindString:
		return types.String
	case KindNumber:
		return types.Float64
	case KindBool:
		return types.Bool
	case KindList:
		return types.Array(types.String)
	case KindAny:
		return types.Any
	default:
		return types.Any
	}
}

func (s Scope) env() types.Map {
	m := types.Map{}
	for name, sh := range s {
		m[name] = sh.exprType()
	}
	return m
}

func (s Scope) lookup(root string, segs []string) *Shape {
	sh, ok := s[root]
	if !ok {
		return nil
	}
	for _, seg := range segs {
		if sh.Kind != KindStruct {
			return nil
		}
		next, ok := sh.Fields[seg]
		if !ok {
			return nil
		}
		sh = next
	}
	return &sh
}
