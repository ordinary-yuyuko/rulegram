package condexpr

import (
	"strings"

	"github.com/expr-lang/expr/ast"
)

type walker struct {
	scope      Scope
	errs       []Issue
	warns      []Issue
	nilChecked []string
	fieldReads []path
}

func (w *walker) shapeOf(n ast.Node, bound map[string]bool) (path, *Shape) {
	p, ok := staticPath(n)
	if !ok || bound[p.root] {
		return path{}, nil
	}
	return p, w.scope.lookup(p.root, p.names())
}

func bind(bound map[string]bool, name string) map[string]bool {
	inner := map[string]bool{name: true}
	for k := range bound {
		inner[k] = true
	}
	return inner
}

func isNilCompare(b *ast.BinaryNode, side ast.Node) bool {
	if b == nil || (b.Operator != "==" && b.Operator != "!=") {
		return false
	}
	other := b.Left
	if other == side {
		other = b.Right
	}
	_, ok := other.(*ast.NilNode)
	return ok
}

func (w *walker) structural(n ast.Node, bound map[string]bool, preds int) {
	switch v := n.(type) {
	case *ast.VariableDeclaratorNode:
		w.structural(v.Value, bound, preds)
		w.structural(v.Expr, bind(bound, v.Name), preds)
		return
	// d2?.ad?.answer == "yes" 在 d2 为空时不是 false，而是运行时错误。
	case *ast.ChainNode:
		from, to := span(v)
		w.errs = append(w.errs, Issue{Code: CodeOptionalChain, From: from, To: to})
		return
	case *ast.MemberNode:
		if v.Optional {
			from, to := span(v)
			w.errs = append(w.errs, Issue{Code: CodeOptionalChain, From: from, To: to})
			return
		}
	// expr 求值没有步数和时间上限，也不看 context：谓词套三层就能占住一个执行位几十秒，而进程内停不下来。
	case *ast.PredicateNode:
		if preds > 0 {
			from, to := span(v)
			w.errs = append(w.errs, Issue{Code: CodeTooComplex, From: from, To: to})
			return
		}
		preds++
	}
	if _, ok := staticPath(n); ok {
		return
	}
	for _, c := range children(n) {
		w.structural(c, bound, preds)
	}
}

func (w *walker) semantic(n ast.Node, bound map[string]bool) {
	switch v := n.(type) {
	case *ast.VariableDeclaratorNode:
		w.semantic(v.Value, bound)
		w.semantic(v.Expr, bind(bound, v.Name))
		return
	case *ast.BinaryNode:
		w.binary(v, bound)
	}
	if p, ok := staticPath(n); ok {
		if !bound[p.root] && len(p.segs) > 0 {
			w.fieldReads = append(w.fieldReads, p)
		}
		return
	}
	for _, c := range children(n) {
		w.semantic(c, bound)
	}
}

func (w *walker) maybeNil() {
	done := map[string]bool{}
	for _, nc := range w.nilChecked {
		done[nc] = true
	}
	for _, p := range w.fieldReads {
		for i := 0; i < len(p.segs); i++ {
			prefix := path{root: p.root, segs: p.segs[:i]}
			key := prefix.String()
			if done[key] {
				continue
			}
			if sh := w.scope.lookup(p.root, prefix.names()); sh != nil && sh.Kind == KindStruct && sh.Nullable {
				done[key] = true
				w.warns = append(w.warns, Issue{Code: CodeMaybeNil, From: p.from, To: p.to, Param: key})
			}
		}
	}
}

func (w *walker) binary(b *ast.BinaryNode, bound map[string]bool) {
	switch b.Operator {
	case "==", "!=":
		w.allowed(b.Left, b.Right, bound)
		w.allowed(b.Right, b.Left, bound)
		for _, side := range []ast.Node{b.Left, b.Right} {
			if p, ok := staticPath(side); ok && !bound[p.root] && isNilCompare(b, side) {
				w.markNil(p.String())
			}
		}
	case "in":
		if arr, ok := b.Right.(*ast.ArrayNode); ok {
			for _, el := range arr.Nodes {
				w.allowed(b.Left, el, bound)
			}
		}
	}
	switch b.Operator {
	case "==", "!=", "<", "<=", ">", ">=":
		w.outOfRange(b.Left, b.Right, bound)
		w.outOfRange(b.Right, b.Left, bound)
	}
}

func (w *walker) allowed(side, lit ast.Node, bound map[string]bool) {
	s, ok := lit.(*ast.StringNode)
	if !ok {
		return
	}
	_, sh := w.shapeOf(side, bound)
	if sh == nil || sh.Kind != KindString || len(sh.Values) == 0 {
		return
	}
	for _, v := range sh.Values {
		if v == s.Value {
			return
		}
	}
	w.errs = append(w.errs, Issue{Code: CodeValueNotAllowed, From: s.Location().From, To: s.Location().To, Param: s.Value, Detail: strings.Join(sh.Values, ",")})
}

func (w *walker) outOfRange(side, lit ast.Node, bound map[string]bool) {
	var num float64
	switch l := lit.(type) {
	case *ast.IntegerNode:
		num = float64(l.Value)
	case *ast.FloatNode:
		num = l.Value
	default:
		return
	}
	if _, sh := w.shapeOf(side, bound); sh == nil || sh.Kind != KindNumber || !sh.Unit || (num >= 0 && num <= 1) {
		return
	}
	w.warns = append(w.warns, Issue{Code: CodeOutOfRange, From: lit.Location().From, To: lit.Location().To})
}

func (w *walker) markNil(p string) {
	for _, r := range w.nilChecked {
		if r == p {
			return
		}
	}
	w.nilChecked = append(w.nilChecked, p)
}
