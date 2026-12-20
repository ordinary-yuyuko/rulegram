package condexpr

import (
	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"
)

func options(scope Scope, asBool bool) []expr.Option {
	opts := []expr.Option{expr.Env(scope.env()), expr.MaxNodes(MaxNodes)}
	if asBool {
		opts = append(opts, expr.AsBool())
	}
	// $env 不在内置函数表里，DisableAllBuiltins 关不掉它；不单独禁用，$env.d1… 就能绕过引用列表。
	for _, name := range disabledBuiltins {
		opts = append(opts, expr.DisableBuiltin(name))
	}
	return opts
}

func check(src string, scope Scope) (ast.Node, *vm.Program, *walker) {
	return checkWith(src, scope, true)
}

func checkWith(src string, scope Scope, asBool bool) (ast.Node, *vm.Program, *walker) {
	w := &walker{scope: scope}
	node, iss := parse(src)
	if iss != nil {
		w.errs = []Issue{*iss}
		return nil, nil, w
	}
	w.structural(node, nil, 0)
	if len(w.errs) > 0 {
		return nil, nil, w
	}
	program, err := expr.Compile(src, options(scope, asBool)...)
	if err != nil {
		w.errs = []Issue{classify(err, src)}
		return nil, nil, w
	}
	w.semantic(node, nil)
	if len(w.errs) > 0 {
		return nil, nil, w
	}
	w.maybeNil()
	return node, program, w
}

func Check(src string, scope Scope) (errs []Issue, warns []Issue, nilChecked []string) {
	_, _, w := check(src, scope)
	return toUTF16(src, w.errs), toUTF16(src, w.warns), w.nilChecked
}
