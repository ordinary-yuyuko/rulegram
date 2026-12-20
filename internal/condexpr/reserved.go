package condexpr

import (
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/parser"
)

func Reserved(name string) bool {
	tree, err := parser.Parse(name)
	if err != nil {
		return true
	}
	id, ok := tree.Node.(*ast.IdentifierNode)
	if !ok || id.Value != name {
		return true
	}
	_, isBuiltin := builtin.Index[name]
	return isBuiltin
}
