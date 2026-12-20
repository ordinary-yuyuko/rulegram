package condexpr

import (
	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"
)

func options(scope Scope) []expr.Option {
	opts := []expr.Option{expr.Env(scope.env()), expr.AsBool(), expr.MaxNodes(MaxNodes)}
	// $env 不在内置函数表里，DisableAllBuiltins 关不掉它；不单独禁用，$env.d1… 就能绕过引用列表。
	for _, name := range disabledBuiltins {
		opts = append(opts, expr.DisableBuiltin(name))
	}
	return opts
}

func check(src string, scope Scope) (ast.Node, *vm.Program, *walker) {
	w := &walker{scope: scope}
	node, iss := parse(src)
	if iss != nil {
		w.errs = []Issue{*iss}
		return nil, nil, w
	}
	// 自己的遍历必须排在 expr 编译之前：不透明的值交给 expr 只会报看不懂的类型错误，有的写法（src.sender == src.sender）expr 根本不报。
	w.structural(node, nil, nil, 0)
	if len(w.errs) > 0 {
		return nil, nil, w
	}
	program, err := expr.Compile(src, options(scope)...)
	if err != nil {
		w.errs = []Issue{classify(err, src)}
		return nil, nil, w
	}
	w.semantic(node, nil)
	if len(w.errs) > 0 {
		return nil, nil, w
	}
	return node, program, w
}

func Check(src string, scope Scope) (errs []Issue, warns []Issue, nilChecked []string) {
	_, _, w := check(src, scope)
	return toUTF16(src, w.errs), toUTF16(src, w.warns), w.nilChecked
}
