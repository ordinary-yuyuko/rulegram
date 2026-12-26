package condexpr

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/conf"
	"github.com/expr-lang/expr/parser"
)

type Ref struct {
	Root     string
	Field    string
	From, To int
	Paths    []string
}

var disabledBuiltins = []string{"now", "date", "duration", "timezone", "$env"}

func Functions() []string {
	out := []string{}
	for _, name := range builtin.Names {
		if !slices.Contains(disabledBuiltins, name) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func parse(src string) (ast.Node, *Issue) {
	if utf8.RuneCountInString(src) > MaxLen {
		return nil, &Issue{Code: CodeTooLong, From: 0, To: utf8.RuneCountInString(src)}
	}
	cfg := conf.CreateNew()
	cfg.MaxNodes = MaxNodes
	for _, name := range disabledBuiltins {
		cfg.Disabled[name] = true
	}
	tree, err := parser.ParseWithConfig(src, cfg)
	if err != nil {
		is := classifyParse(err, src)
		return nil, &is
	}
	return tree.Node, nil
}

type segment struct {
	name string
	to   int
}

type path struct {
	root  string
	from  int
	to    int
	segs  []segment
	ident *ast.IdentifierNode
}

func (p path) names() []string {
	out := make([]string, len(p.segs))
	for i, s := range p.segs {
		out[i] = s.name
	}
	return out
}

func (p path) String() string {
	return strings.Join(append([]string{p.root}, p.names()...), ".")
}

func staticPath(n ast.Node) (path, bool) {
	switch n := n.(type) {
	case *ast.IdentifierNode:
		loc := n.Location()
		return path{root: n.Value, from: loc.From, to: loc.To, ident: n}, true
	case *ast.MemberNode:
		prop, ok := n.Property.(*ast.StringNode)
		if !ok || n.Method {
			return path{}, false
		}
		p, ok := staticPath(n.Node)
		if !ok {
			return path{}, false
		}
		to := max(n.Location().To, prop.Location().To)
		p.segs = append(p.segs, segment{name: prop.Value, to: to})
		p.to = to
		return p, true
	}
	return path{}, false
}

func span(n ast.Node) (int, int) {
	from, to := n.Location().From, n.Location().To
	for _, c := range children(n) {
		f, t := span(c)
		from, to = min(from, f), max(to, t)
	}
	return from, to
}

func children(n ast.Node) []ast.Node {
	var out []ast.Node
	add := func(ns ...ast.Node) {
		for _, c := range ns {
			if c != nil {
				out = append(out, c)
			}
		}
	}
	switch n := n.(type) {
	case *ast.UnaryNode:
		add(n.Node)
	case *ast.BinaryNode:
		add(n.Left, n.Right)
	case *ast.ChainNode:
		add(n.Node)
	case *ast.MemberNode:
		add(n.Node, n.Property)
	case *ast.SliceNode:
		add(n.Node, n.From, n.To)
	case *ast.CallNode:
		add(n.Callee)
		add(n.Arguments...)
	case *ast.BuiltinNode:
		add(n.Arguments...)
	case *ast.PredicateNode:
		add(n.Node)
	case *ast.SequenceNode:
		add(n.Nodes...)
	case *ast.ConditionalNode:
		add(n.Cond, n.Exp1, n.Exp2)
	case *ast.ArrayNode:
		add(n.Nodes...)
	case *ast.MapNode:
		add(n.Pairs...)
	case *ast.PairNode:
		add(n.Key, n.Value)
	}
	return out
}

func eachPath(n ast.Node, bound map[string]bool, fn func(path)) {
	eachPathIn(n, nil, bound, func(p path, _ bool) { fn(p) })
}

func eachPathIn(n, parent ast.Node, bound map[string]bool, fn func(p path, nilOnly bool)) {
	if n == nil {
		return
	}
	if v, ok := n.(*ast.VariableDeclaratorNode); ok {
		eachPathIn(v.Value, n, bound, fn)
		eachPathIn(v.Expr, n, bind(bound, v.Name), fn)
		return
	}
	if p, ok := staticPath(n); ok {
		if !bound[p.root] {
			b, _ := parent.(*ast.BinaryNode)
			fn(p, isNilCompare(b, n))
		}
		return
	}
	for _, c := range children(n) {
		eachPathIn(c, n, bound, fn)
	}
}

func refKey(p path) [2]string {
	if len(p.segs) == 0 {
		return [2]string{p.root, ""}
	}
	return [2]string{p.root, p.segs[0].name}
}

func Refs(src string) ([]Ref, *Issue) {
	refs, iss := refsAt(src)
	if iss != nil {
		out := toUTF16(src, []Issue{*iss})
		return nil, &out[0]
	}
	for i := range refs {
		refs[i].From = utf16At(src, refs[i].From)
		refs[i].To = utf16At(src, refs[i].To)
	}
	return refs, nil
}

func refsAt(src string) ([]Ref, *Issue) {
	node, iss := parse(src)
	if iss != nil {
		return nil, iss
	}
	var refs []Ref
	seen := map[[2]string]bool{}
	type valueRead struct {
		key  [2]string
		path string
		from int
	}
	var reads []valueRead
	eachPathIn(node, nil, nil, func(p path, nilOnly bool) {
		// 和 nil 比较的若在参与者的字段下面（如 src.sender.personal_channel != nil），比较结果取决于查到的值，要算读到。
		if !nilOnly || len(p.segs) > 1 {
			reads = append(reads, valueRead{key: refKey(p), path: p.String(), from: p.from})
		}
	})
	sort.SliceStable(reads, func(i, j int) bool { return reads[i].from < reads[j].from })
	paths := map[[2]string][]string{}
	read := map[string]bool{}
	for _, r := range reads {
		if !read[r.path] {
			read[r.path] = true
			paths[r.key] = append(paths[r.key], r.path)
		}
	}
	eachPath(node, nil, func(p path) {
		r := Ref{Root: p.root, From: p.from, To: p.ident.Location().To}
		if len(p.segs) > 0 {
			r.Field = p.segs[0].name
			r.To = p.segs[0].to
		}
		key := [2]string{r.Root, r.Field}
		if seen[key] {
			return
		}
		seen[key] = true
		refs = append(refs, r)
	})
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].From < refs[j].From })
	for i := range refs {
		refs[i].Paths = paths[[2]string{refs[i].Root, refs[i].Field}]
	}
	return refs, nil
}
