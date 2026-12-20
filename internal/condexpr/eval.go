package condexpr

import (
	"sort"

	"github.com/expr-lang/expr"
)

type Result struct {
	Value bool
	Reads []Read
}

type Read struct {
	Path  string
	Nil   bool
	NilAt string
	Value any
}

func Eval(src string, scope Scope, values map[string]any) (Result, *Issue) {
	node, program, w := check(src, scope)
	if len(w.errs) > 0 {
		errs := toUTF16(src, w.errs)
		return Result{}, &errs[0]
	}
	var res Result
	var paths []path
	seen := map[string]bool{}
	eachPath(node, nil, func(p path) {
		if key := p.String(); !seen[key] {
			seen[key] = true
			paths = append(paths, p)
		}
	})
	sort.SliceStable(paths, func(i, j int) bool { return paths[i].from < paths[j].from })
	for _, p := range paths {
		res.Reads = append(res.Reads, read(p, values))
	}
	out, err := expr.Run(program, values)
	if err != nil {
		errs := toUTF16(src, []Issue{classify(err, src)})
		return res, &errs[0]
	}
	res.Value, _ = out.(bool)
	return res, nil
}

func read(p path, values map[string]any) Read {
	r := Read{Path: p.String()}
	cur, ok := values[p.root]
	names := p.names()
	depth := 0
	for _, s := range names {
		if !ok || cur == nil {
			break
		}
		m, isMap := cur.(map[string]any)
		if !isMap {
			return r
		}
		cur, ok = m[s]
		depth++
	}
	switch v := cur.(type) {
	case nil:
		r.Nil = true
		r.NilAt = path{root: p.root, segs: p.segs[:depth]}.String()
	case string, bool, float64, float32, int, int64, []string:
		if ok {
			r.Value = v
		}
	}
	return r
}
