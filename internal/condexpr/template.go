package condexpr

import (
	"fmt"
	"math"
	"reflect"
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
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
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
