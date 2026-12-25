package condexpr

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"
)

const (
	CodeTplUnclosed  = "tpl_unclosed"
	CodeTplTooLong   = "tpl_too_long"
	CodeTplTooMany   = "tpl_too_many"
	CodeTplNeedField = "tpl_need_field"
)

const (
	MaxTemplateLen      = 2000
	MaxTemplateSegments = 20
)

type Rendered struct {
	Text  string
	Reads []Read
}

type tplPart struct {
	lit  string
	expr bool
	src  string
	off  int
}

func splitTemplate(tpl string) ([]tplPart, *Issue) {
	rs := []rune(tpl)
	if len(rs) > MaxTemplateLen {
		return nil, &Issue{Code: CodeTplTooLong, From: 0, To: len(rs)}
	}
	var parts []tplPart
	segs := 0
	lit := 0
	for i := 0; i+1 < len(rs); {
		if rs[i] != '{' || rs[i+1] != '{' {
			i++
			continue
		}
		end := -1
		for j := i + 2; j+1 < len(rs); j++ {
			if rs[j] == '}' && rs[j+1] == '}' {
				end = j
				break
			}
		}
		if end < 0 {
			return nil, &Issue{Code: CodeTplUnclosed, From: i, To: len(rs)}
		}
		segs++
		if segs > MaxTemplateSegments {
			return nil, &Issue{Code: CodeTplTooMany, From: i, To: end + 2}
		}
		if lit < i {
			parts = append(parts, tplPart{lit: string(rs[lit:i])})
		}
		parts = append(parts, tplPart{expr: true, src: string(rs[i+2 : end]), off: i + 2})
		i = end + 2
		lit = i
	}
	if lit < len(rs) {
		parts = append(parts, tplPart{lit: string(rs[lit:])})
	}
	return parts, nil
}

// expr 给的是这一段里的码点下标：先加上段在文案里的码点偏移，再对整段文案换算成 UTF-16。
// 对一段单独换算再相加，前面的字面文字里有基本平面之外的字时会错位。
func tplIssue(tpl string, off int, is Issue) Issue {
	is.From = utf16At(tpl, is.From+off)
	is.To = utf16At(tpl, is.To+off)
	return is
}

func TemplateRefs(tpl string) ([]Ref, *Issue) {
	parts, iss := splitTemplate(tpl)
	if iss != nil {
		out := tplIssue(tpl, 0, *iss)
		return nil, &out
	}
	var refs []Ref
	index := map[[2]string]int{}
	for _, p := range parts {
		if !p.expr {
			continue
		}
		rs, iss := refsAt(p.src)
		if iss != nil {
			out := tplIssue(tpl, p.off, *iss)
			return nil, &out
		}
		for _, r := range rs {
			key := [2]string{r.Root, r.Field}
			if i, ok := index[key]; ok {
				for _, path := range r.Paths {
					if !contains(refs[i].Paths, path) {
						refs[i].Paths = append(refs[i].Paths, path)
					}
				}
				continue
			}
			r.From = utf16At(tpl, r.From+p.off)
			r.To = utf16At(tpl, r.To+p.off)
			index[key] = len(refs)
			refs = append(refs, r)
		}
	}
	return refs, nil
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

func checkSegment(src string, scope Scope) (ast.Node, *vm.Program, *walker, *Issue) {
	node, program, w := checkWith(src, scope, false)
	if len(w.errs) > 0 {
		return nil, nil, w, &w.errs[0]
	}
	if t := program.Node().Type(); t != nil && t.Kind() == reflect.Map {
		return nil, nil, w, needField(node)
	}
	return node, program, w, nil
}

func needField(node ast.Node) *Issue {
	from, to := span(node)
	is := &Issue{Code: CodeTplNeedField, From: from, To: to}
	if p, ok := staticPath(node); ok {
		is.Param = p.String()
	}
	return is
}

func CheckTemplate(tpl string, scope Scope) (errs []Issue, warns []Issue) {
	parts, iss := splitTemplate(tpl)
	if iss != nil {
		return []Issue{tplIssue(tpl, 0, *iss)}, nil
	}
	for _, p := range parts {
		if !p.expr {
			continue
		}
		_, _, w, iss := checkSegment(p.src, scope)
		if iss == nil {
			continue
		}
		if iss.Code == CodeTplNeedField {
			errs = append(errs, tplIssue(tpl, p.off, *iss))
			continue
		}
		for _, e := range w.errs {
			errs = append(errs, tplIssue(tpl, p.off, e))
		}
	}
	return errs, nil
}

func Render(tpl string, scope Scope, values map[string]any) (Rendered, *Issue) {
	parts, iss := splitTemplate(tpl)
	if iss != nil {
		out := tplIssue(tpl, 0, *iss)
		return Rendered{}, &out
	}
	var out Rendered
	var b strings.Builder
	seen := map[string]bool{}
	for _, p := range parts {
		if !p.expr {
			b.WriteString(p.lit)
			continue
		}
		node, program, _, iss := checkSegment(p.src, scope)
		if iss != nil {
			e := tplIssue(tpl, p.off, *iss)
			return out, &e
		}
		reads := readsOf(node, values)
		midNil := false
		for _, r := range reads {
			if !seen[r.Path] {
				seen[r.Path] = true
				out.Reads = append(out.Reads, r)
			}
			if r.Nil && r.NilAt != r.Path {
				midNil = true
			}
		}
		v, err := expr.Run(program, values)
		if err != nil {
			if midNil {
				continue
			}
			e := tplIssue(tpl, p.off, classify(err, p.src))
			return out, &e
		}
		if f, isFloat := v.(float64); isFloat && (math.IsInf(f, 0) || math.IsNaN(f)) {
			from, to := span(node)
			e := tplIssue(tpl, p.off, Issue{Code: CodeOther, From: from, To: to, Detail: "result is not a finite number: " + formatFloat(f)})
			return out, &e
		}
		s, ok := toText(v)
		if !ok {
			e := tplIssue(tpl, p.off, *needField(node))
			return out, &e
		}
		b.WriteString(s)
	}
	out.Text = b.String()
	return out, nil
}

func readsOf(node ast.Node, values map[string]any) []Read {
	var paths []path
	seen := map[string]bool{}
	eachPath(node, nil, func(p path) {
		if key := p.String(); !seen[key] {
			seen[key] = true
			paths = append(paths, p)
		}
	})
	sort.SliceStable(paths, func(i, j int) bool { return paths[i].from < paths[j].from })
	var out []Read
	for _, p := range paths {
		out = append(out, read(p, values))
	}
	return out
}

func toText(v any) (string, bool) {
	switch v := v.(type) {
	case nil:
		return "", true
	case string:
		return v, true
	case bool:
		return strconv.FormatBool(v), true
	case int:
		return strconv.Itoa(v), true
	case int64:
		return strconv.FormatInt(v, 10), true
	case float64:
		return formatFloat(v), true
	case float32:
		return formatFloat(float64(v)), true
	case []string:
		return strings.Join(v, ", "), true
	case []any:
		items := make([]string, len(v))
		for i, x := range v {
			s, ok := toText(x)
			if !ok {
				return "", false
			}
			items[i] = s
		}
		return strings.Join(items, ", "), true
	}
	if reflect.ValueOf(v).Kind() == reflect.Map {
		return "", false
	}
	return fmt.Sprint(v), true
}

func formatFloat(f float64) string {
	short, err := strconv.ParseFloat(strconv.FormatFloat(f, 'g', 15, 64), 64)
	if err != nil {
		short = f
	}
	return strconv.FormatFloat(short, 'f', -1, 64)
}

const CodeArgSyntax = "arg_syntax"

type Interp struct {
	At   int
	From int
	To   int
}

type Arg struct {
	Text    string
	From    int
	To      int
	Interps []Interp
}

func (a Arg) LinePos(p int) int {
	for _, in := range a.Interps {
		if p >= in.At && p <= in.At+in.To-in.From {
			return in.From + p - in.At
		}
	}
	return a.From
}

func isArgSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r'
}

// SplitArgs 必须先切参数再插值，插值后的文字不再切：反过来的话，发送者把名字改成 `x EX 1`
// 就能改掉命令的意思。
func SplitArgs(line string) ([]Arg, *Issue) {
	rs := []rune(line)
	u16 := make([]int, len(rs)+1)
	for i, r := range rs {
		u16[i+1] = u16[i] + 1
		if r >= 0x10000 {
			u16[i+1]++
		}
	}
	n := len(rs)
	if n > MaxTemplateLen {
		return nil, &Issue{Code: CodeTplTooLong, From: 0, To: u16[n]}
	}
	sp := &argSplitter{rs: rs, u16: u16, n: n}
	args := []Arg{}
	for {
		for sp.i < n && isArgSpace(rs[sp.i]) {
			sp.i++
		}
		if sp.i >= n {
			return args, nil
		}
		a, iss := sp.arg()
		if iss != nil {
			return nil, iss
		}
		args = append(args, a)
	}
}

type argSplitter struct {
	rs   []rune
	u16  []int
	n    int
	i    int
	segs int

	a       Arg
	b       []rune
	textLen int
}

func (sp *argSplitter) bad(from, to int, detail string) *Issue {
	return &Issue{Code: CodeArgSyntax, From: sp.u16[from], To: sp.u16[to], Detail: detail}
}

func (sp *argSplitter) put(r ...rune) {
	for _, x := range r {
		sp.b = append(sp.b, x)
		sp.textLen++
		if x >= 0x10000 {
			sp.textLen++
		}
	}
}

func (sp *argSplitter) isOpen() bool {
	return sp.i+1 < sp.n && sp.rs[sp.i] == '{' && sp.rs[sp.i+1] == '{'
}

func (sp *argSplitter) interp() *Issue {
	rs, n, i := sp.rs, sp.n, sp.i
	end := -1
	for j := i + 2; j+1 < n; j++ {
		if rs[j] == '}' && rs[j+1] == '}' {
			end = j
			break
		}
	}
	if end < 0 {
		return &Issue{Code: CodeTplUnclosed, From: sp.u16[i], To: sp.u16[n]}
	}
	sp.segs++
	if sp.segs > MaxTemplateSegments {
		return &Issue{Code: CodeTplTooMany, From: sp.u16[i], To: sp.u16[end+2]}
	}
	sp.a.Interps = append(sp.a.Interps, Interp{At: sp.textLen, From: sp.u16[i], To: sp.u16[end+2]})
	sp.put(rs[i : end+2]...)
	sp.i = end + 2
	return nil
}

func (sp *argSplitter) arg() (Arg, *Issue) {
	sp.a = Arg{From: sp.u16[sp.i]}
	sp.b = nil
	sp.textLen = 0
	var iss *Issue
	if sp.rs[sp.i] == '"' {
		iss = sp.quoted()
	} else {
		iss = sp.bare()
	}
	if iss != nil {
		return Arg{}, iss
	}
	sp.a.Text = string(sp.b)
	sp.a.To = sp.u16[sp.i]
	return sp.a, nil
}

func (sp *argSplitter) quoted() *Issue {
	rs, n := sp.rs, sp.n
	start := sp.i
	sp.i++
	for {
		if sp.i >= n {
			return sp.bad(start, n, "unclosed quote")
		}
		if sp.isOpen() {
			if iss := sp.interp(); iss != nil {
				return iss
			}
			continue
		}
		i := sp.i
		if rs[i] == '\\' {
			if i+1 < n && (rs[i+1] == '"' || rs[i+1] == '\\') {
				sp.put(rs[i+1])
				sp.i += 2
				continue
			}
			return sp.bad(i, min(i+2, n), "unknown escape")
		}
		sp.i++
		if rs[i] == '"' {
			break
		}
		sp.put(rs[i])
	}
	if sp.i < n && !isArgSpace(rs[sp.i]) {
		return sp.bad(sp.i, sp.i+1, "text after closing quote")
	}
	return nil
}

func (sp *argSplitter) bare() *Issue {
	for sp.i < sp.n && !isArgSpace(sp.rs[sp.i]) {
		if sp.isOpen() {
			if iss := sp.interp(); iss != nil {
				return iss
			}
			continue
		}
		if sp.rs[sp.i] == '"' {
			return sp.bad(sp.i, sp.i+1, "quote inside argument")
		}
		sp.put(sp.rs[sp.i])
		sp.i++
	}
	return nil
}

func TemplateKinds(tpl string, scope Scope) ([]Kind, []Issue) {
	parts, iss := splitTemplate(tpl)
	if iss != nil {
		return nil, []Issue{tplIssue(tpl, 0, *iss)}
	}
	var kinds []Kind
	var errs []Issue
	for _, p := range parts {
		if !p.expr {
			continue
		}
		_, program, w, iss := checkSegment(p.src, scope)
		if iss != nil {
			if iss.Code == CodeTplNeedField {
				errs = append(errs, tplIssue(tpl, p.off, *iss))
			} else {
				for _, e := range w.errs {
					errs = append(errs, tplIssue(tpl, p.off, e))
				}
			}
			kinds = append(kinds, KindAny)
			continue
		}
		kinds = append(kinds, kindOf(program.Node().Type()))
	}
	return kinds, errs
}

func kindOf(t reflect.Type) Kind {
	if t == nil {
		return KindAny
	}
	switch t.Kind() {
	case reflect.String:
		return KindString
	case reflect.Bool:
		return KindBool
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return KindNumber
	case reflect.Slice, reflect.Array:
		return KindList
	case reflect.Invalid, reflect.Uintptr, reflect.Complex64, reflect.Complex128, reflect.Chan, reflect.Func,
		reflect.Interface, reflect.Map, reflect.Pointer, reflect.Struct, reflect.UnsafePointer:
		return KindAny
	}
	return KindAny
}
