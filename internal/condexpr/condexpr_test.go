package condexpr

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func jevQuestion() Shape {
	return Shape{Kind: KindStruct, Fields: map[string]Shape{
		"answer": {Kind: KindString, Values: []string{"yes", "no"}},
		"prob":   {Kind: KindNumber, Unit: true},
	}}
}

func llmQuestion() Shape {
	return Shape{Kind: KindStruct, Fields: map[string]Shape{
		"answer": {Kind: KindString, Values: []string{"yes", "no", "uncertain"}},
	}}
}

func participantShape(nullable bool) Shape {
	return Shape{Kind: KindStruct, Nullable: nullable, Fields: map[string]Shape{
		"id":         {Kind: KindNumber},
		"name":       {Kind: KindString},
		"username":   {Kind: KindString},
		"bio":        {Kind: KindString},
		"is_bot":     {Kind: KindBool},
		"is_channel": {Kind: KindBool},
		"personal_channel": {Kind: KindStruct, Nullable: true, Fields: map[string]Shape{
			"id":          {Kind: KindNumber},
			"title":       {Kind: KindString},
			"username":    {Kind: KindString},
			"subscribers": {Kind: KindNumber},
			"description": {Kind: KindString},
		}},
	}}
}

func messageShape(nullable bool) Shape {
	return Shape{Kind: KindStruct, Nullable: nullable, Fields: map[string]Shape{
		"text":     {Kind: KindString},
		"links":    {Kind: KindList},
		"mentions": {Kind: KindList},
	}}
}

func sourceShape() Shape {
	return Shape{Kind: KindStruct, Fields: map[string]Shape{
		"message":       messageShape(false),
		"sender":        participantShape(false),
		"reply_message": messageShape(true),
		"reply_sender":  participantShape(true),
	}}
}

func testScope() Scope {
	d1 := map[string]Shape{
		"kind": {Kind: KindStruct, Fields: map[string]Shape{
			"answer":     {Kind: KindString, Values: []string{"ad", "scam", "other"}},
			"confidence": {Kind: KindNumber, Unit: true},
		}},
	}
	for _, q := range []string{"money", "ad", "a", "b", "c", "d", "e", "广告", "𠀀"} {
		d1[q] = jevQuestion()
	}
	return Scope{
		"d1":  {Kind: KindStruct, Fields: d1},
		"d2":  {Kind: KindStruct, Fields: map[string]Shape{"ad": llmQuestion()}},
		"src": sourceShape(),
	}
}

func jev(answer string, prob float64) map[string]any {
	return map[string]any{"answer": answer, "prob": prob}
}

func TestEvalAccepted(t *testing.T) {
	src := func(reply any) map[string]any {
		return map[string]any{"message": map[string]any{}, "sender": map[string]any{}, "reply_message": reply, "reply_sender": reply}
	}
	cases := []struct {
		expr   string
		values map[string]any
		want   bool
	}{
		{`d1.ad.prob >= 0.5`, map[string]any{"d1": map[string]any{"ad": jev("yes", 0.8)}}, true},
		{`d1.ad.prob >= 0.5`, map[string]any{"d1": map[string]any{"ad": jev("no", 0.2)}}, false},
		{`d1.kind.answer in ["ad", "scam"] and d1.kind.confidence >= 0.8`, map[string]any{"d1": map[string]any{"kind": map[string]any{"answer": "ad", "confidence": 0.9}}}, true},
		{`count([d1.a.answer == "yes", d1.b.answer == "yes", d1.c.answer == "yes", d1.d.answer == "yes", d1.e.answer == "yes"], #) >= 3`,
			map[string]any{"d1": map[string]any{"a": jev("yes", 0.9), "b": jev("yes", 0.9), "c": jev("no", 0.1), "d": jev("yes", 0.9), "e": jev("no", 0.1)}}, true},
		{`d2.ad.answer == "uncertain"`, map[string]any{"d2": map[string]any{"ad": map[string]any{"answer": "uncertain"}}}, true},
		{`src.reply_sender != nil`, map[string]any{"src": src(map[string]any{})}, true},
		{`src.reply_sender != nil`, map[string]any{"src": src(nil)}, false},
		{`true`, nil, true},
		{`false`, nil, false},
		{`d1.广告.prob >= 0.5`, map[string]any{"d1": map[string]any{"广告": jev("yes", 0.8)}}, true},
		{`d2 != nil and d2.ad.answer == "yes"`, map[string]any{"d2": nil}, false},
		{`d1.money.prob >= 0.5 && !(d1.money.answer == "no")`, map[string]any{"d1": map[string]any{"money": jev("yes", 0.7)}}, true},
		{`d1.money.prob >= 0.5 and not (d1.money.answer == "no")`, map[string]any{"d1": map[string]any{"money": jev("yes", 0.7)}}, true},
	}
	for _, c := range cases {
		errs, _, _ := Check(c.expr, testScope())
		if len(errs) != 0 {
			t.Errorf("Check(%q) = %+v", c.expr, errs)
			continue
		}
		res, iss := Eval(c.expr, testScope(), c.values)
		if iss != nil {
			t.Errorf("Eval(%q) issue %+v", c.expr, *iss)
			continue
		}
		if res.Value != c.want {
			t.Errorf("Eval(%q) = %v, want %v", c.expr, res.Value, c.want)
		}
	}
}

func TestCheckRejected(t *testing.T) {
	cases := []struct {
		expr string
		want Issue
	}{
		{`d1.money.prob >=`, Issue{Code: CodeSyntax, From: 15, To: 16}},
		{`d3.money.prob >= 0.5`, Issue{Code: CodeUnknownName, From: 0, To: 2, Param: "d3"}},
		{`now()`, Issue{Code: CodeUnknownName, From: 0, To: 3, Param: "now"}},
		{`d1.mony.prob >= 0.5`, Issue{Code: CodeUnknownField, From: 3, To: 7, Param: "mony"}},
		{`d2.ad.prob >= 0.5`, Issue{Code: CodeUnknownField, From: 6, To: 10, Param: "prob"}},
		{`d1.money.answer == 1`, Issue{Code: CodeTypeMismatch, From: 16, To: 18}},
		{`d1.money.prob`, Issue{Code: CodeNotBool, From: 0, To: 13}},
		{`d1.ad.answer == "yse"`, Issue{Code: CodeValueNotAllowed, From: 16, To: 21, Param: "yse", Detail: "yes,no"}},
		{`d1.ad.answer == "uncertain"`, Issue{Code: CodeValueNotAllowed, From: 16, To: 27, Param: "uncertain", Detail: "yes,no"}},
		{`src.sender == "x"`, Issue{Code: CodeTypeMismatch, From: 11, To: 13}},
		{`d2?.ad?.answer == "yes"`, Issue{Code: CodeOptionalChain, From: 0, To: 14}},
		{strings.Repeat("1", 1001), Issue{Code: CodeTooLong, From: 0, To: 1001}},
		{strings.Repeat("1+", 300) + "1 > 0", Issue{Code: CodeTooComplex, From: 501, To: 502}},
		{`count([1, 2], count([1, 2], # > 0) == 2) == 2`, Issue{Code: CodeTooComplex, From: 28, To: 33}},
		{`$env.d1.money.prob >= 0.5`, Issue{Code: CodeUnknownName, From: 0, To: 4, Param: "$env"}},
		{`d1.𠀀.prb >= 0.5`, Issue{Code: CodeUnknownField, From: 6, To: 9, Param: "prb"}},
		{`d1.kind.answer in ["ad", "scm"]`, Issue{Code: CodeValueNotAllowed, From: 25, To: 30, Param: "scm", Detail: "ad,scam,other"}},
	}
	for _, c := range cases {
		errs, _, _ := Check(c.expr, testScope())
		if len(errs) != 1 || errs[0] != c.want {
			t.Errorf("Check(%.40q) = %+v, want %+v", c.expr, errs, c.want)
		}
	}
}

func TestTooLongCountsCodePoints(t *testing.T) {
	src := `d1.广告.prob >= 0.5 or "` + strings.Repeat("广", 1000-29) + `" == ""`
	if errs, _, _ := Check(src, testScope()); len(errs) != 0 {
		t.Fatalf("1000 code points rejected: %+v", errs)
	}
}

func TestEvalFailures(t *testing.T) {
	anyD2 := testScope()
	anyD2["d2"] = Shape{Kind: KindAny}
	_, iss := Eval(`d2.ad.answer == "yes"`, anyD2, map[string]any{"d2": nil})
	if iss == nil || iss.Code != CodeOther || iss.Detail != "cannot fetch ad from <nil>" {
		t.Errorf("nil fetch: %+v", iss)
	}

	changed := testScope()
	changed["d1"] = Shape{Kind: KindStruct, Fields: map[string]Shape{"ad": llmQuestion()}}
	_, iss = Eval(`d1.ad.prob >= 0.5`, changed, map[string]any{"d1": map[string]any{"ad": map[string]any{"answer": "yes"}}})
	if iss == nil || iss.Code != CodeUnknownField || iss.Param != "prob" {
		t.Errorf("changed protocol: %+v", iss)
	}

	_, iss = Eval(`count(1..1000000, # > 0) > 0`, testScope(), nil)
	if iss == nil || iss.Code != CodeTooComplex {
		t.Errorf("memory budget: %+v", iss)
	}
}

func TestEvalReads(t *testing.T) {
	res, iss := Eval(`d2 != nil and d2.ad.answer == "yes" or d1.ad.prob > 0.5 and d1.ad.prob < 0.9 and src.reply_sender != nil and d1["ad"].answer == "yes"`,
		testScope(), map[string]any{
			"d1":  map[string]any{"ad": jev("yes", 0.7)},
			"d2":  nil,
			"src": map[string]any{"reply_sender": map[string]any{}},
		})
	if iss != nil {
		t.Fatalf("issue %+v", *iss)
	}
	want := []Read{
		{Path: "d2", Nil: true, NilAt: "d2"},
		{Path: "d2.ad.answer", Nil: true, NilAt: "d2"},
		{Path: "d1.ad.prob", Value: 0.7},
		{Path: "src.reply_sender"},
		{Path: "d1.ad.answer", Value: "yes"},
	}
	if !res.Value || !reflect.DeepEqual(res.Reads, want) {
		t.Errorf("got %v %+v", res.Value, res.Reads)
	}
}

func TestWarningsAndNilChecked(t *testing.T) {
	_, warns, _ := Check(`d1.ad.prob >= 50`, testScope())
	if want := []Issue{{Code: CodeOutOfRange, From: 14, To: 16}}; !reflect.DeepEqual(warns, want) {
		t.Errorf("out of range: %+v", warns)
	}
	if _, warns, _ := Check(`d1.ad.prob >= 0.5`, testScope()); len(warns) != 0 {
		t.Errorf("in range: %+v", warns)
	}
	if _, _, nc := Check(`d2 != nil and d2.ad.answer == "yes"`, testScope()); !reflect.DeepEqual(nc, []string{"d2"}) {
		t.Errorf("nil checked: %v", nc)
	}
	if _, _, nc := Check(`d2.ad.answer == "yes"`, testScope()); len(nc) != 0 {
		t.Errorf("nil checked: %v", nc)
	}
}

func TestLetSkipsOwnChecks(t *testing.T) {
	if errs, _, _ := Check(`let x = d1.ad; x.answer == "yse"`, testScope()); len(errs) != 0 {
		t.Errorf("let: %+v", errs)
	}
}

func TestReserved(t *testing.T) {
	for _, n := range []string{"and", "or", "not", "in", "let", "nil", "true", "false", "count", "len", "now"} {
		if !Reserved(n) {
			t.Errorf("Reserved(%q) = false", n)
		}
	}
	for _, n := range []string{"d1", "src", "广告", "_x"} {
		if Reserved(n) {
			t.Errorf("Reserved(%q) = true", n)
		}
	}
}

func TestRefs(t *testing.T) {
	refs, iss := Refs(`let x = d1.ad; x.prob > 0.5 and d1["money"].prob > 0.5 and d1.money.answer == "yes" and src.reply_sender != nil and d2 != nil`)
	if iss != nil {
		t.Fatalf("issue %+v", *iss)
	}
	want := []Ref{
		{Root: "d1", Field: "ad", From: 8, To: 13, Paths: []string{"d1.ad"}},
		{Root: "d1", Field: "money", From: 32, To: 42, Paths: []string{"d1.money.prob", "d1.money.answer"}},
		{Root: "src", Field: "reply_sender", From: 88, To: 104},
		{Root: "d2", From: 116, To: 118},
	}
	if !reflect.DeepEqual(refs, want) {
		t.Errorf("got %+v", refs)
	}

	same1, _ := Refs(`d1["money"].prob > 0.5`)
	same2, _ := Refs(`d1.money.prob > 0.5`)
	if len(same1) != 1 || same1[0].Root != same2[0].Root || same1[0].Field != same2[0].Field {
		t.Errorf("bracket %+v dot %+v", same1, same2)
	}

	if _, iss := Refs(`d1.money.prob >=`); iss == nil || iss.Code != CodeSyntax {
		t.Errorf("syntax: %+v", iss)
	}
	if _, iss := Refs(strings.Repeat("1", 1001)); iss == nil || iss.Code != CodeTooLong {
		t.Errorf("too long: %+v", iss)
	}
}

func srcValues(reply map[string]any) map[string]any {
	var rs any
	if reply != nil {
		rs = reply
	}
	return map[string]any{"src": map[string]any{
		"message": map[string]any{
			"text":     "see t.me/spam now",
			"links":    []string{"t.me/spam", "https://a.b"},
			"mentions": []string{"@spam"},
		},
		"sender":        map[string]any{"id": int64(7234567890), "name": "A", "username": "a", "bio": "代发", "is_bot": false, "is_channel": false},
		"reply_message": nil,
		"reply_sender":  rs,
	}}
}

func TestNewShapes(t *testing.T) {
	accepted := []struct {
		expr string
		want bool
	}{
		{`src.sender.is_bot`, false},
		{`not src.sender.is_bot`, true},
		{`len(src.message.links) > 0`, true},
		{`"@spam" in src.message.mentions`, true},
		{`src.message.mentions[0] == "@spam"`, true},
		{`any(src.message.links, # contains "t.me")`, true},
		{`src.message.text matches "t\\.me/"`, true},
		{`src.sender == src.sender`, true},
		{`"a" in src.sender`, false},
		{`src.sender.bio == "x"`, false},
		{`src.sender.id == 7234567890`, true},
	}
	for _, c := range accepted {
		errs, warns, _ := Check(c.expr, testScope())
		if len(errs) != 0 || len(warns) != 0 {
			t.Errorf("Check(%q) = %+v %+v", c.expr, errs, warns)
			continue
		}
		res, iss := Eval(c.expr, testScope(), srcValues(nil))
		if iss != nil || res.Value != c.want {
			t.Errorf("Eval(%q) = %v %+v, want %v", c.expr, res.Value, iss, c.want)
		}
	}
	rejected := []struct {
		expr string
		code string
	}{
		{`src.message.links contains "x"`, CodeTypeMismatch},
		{`src.sender.is_bot == 1`, CodeTypeMismatch},
		{`src.sender.nmae == "x"`, CodeUnknownField},
		{`src.sender.personal_channel.nmae == "x"`, CodeUnknownField},
		{`src.sender == "x"`, CodeTypeMismatch},
	}
	for _, c := range rejected {
		errs, _, _ := Check(c.expr, testScope())
		if len(errs) != 1 || errs[0].Code != c.code {
			t.Errorf("Check(%q) = %+v, want %s", c.expr, errs, c.code)
		}
	}
	errs, _, _ := Check(`src.message.text matches "("`, testScope())
	if len(errs) != 1 || errs[0].Code != CodeRegex || !strings.HasPrefix(errs[0].Detail, "error parsing regexp: ") {
		t.Errorf("regex: %+v", errs)
	}
	if _, warns, _ := Check(`d1.ad.prob >= 50`, testScope()); len(warns) != 1 || warns[0].Code != CodeOutOfRange {
		t.Errorf("unit: %+v", warns)
	}
	res, _ := Eval(`src.sender.id == 7234567890`, testScope(), srcValues(nil))
	if len(res.Reads) != 1 || res.Reads[0].Value != int64(7234567890) {
		t.Errorf("id read: %+v", res.Reads)
	}
}

func TestMaybeNil(t *testing.T) {
	cases := []struct {
		expr string
		want []Issue
	}{
		{`src.reply_sender.is_bot`, []Issue{{Code: CodeMaybeNil, From: 0, To: 23, Param: "src.reply_sender"}}},
		{`src.reply_sender != nil and src.reply_sender.is_bot`, nil},
		{`src.reply_sender != nil`, nil},
		{`src.sender.is_bot`, nil},
		{`src.reply_sender.is_bot or src.reply_sender.name == "x"`, []Issue{{Code: CodeMaybeNil, From: 0, To: 23, Param: "src.reply_sender"}}},
		{`let s = src.reply_sender; s.is_bot`, nil},
		{`src.sender.personal_channel.subscribers < 10`, []Issue{{Code: CodeMaybeNil, From: 0, To: 39, Param: "src.sender.personal_channel"}}},
		{`src.sender.personal_channel != nil and src.sender.personal_channel.subscribers < 10`, nil},
	}
	for _, c := range cases {
		errs, warns, _ := Check(c.expr, testScope())
		if len(errs) != 0 || !reflect.DeepEqual(warns, c.want) {
			t.Errorf("Check(%q) = %+v %+v, want %+v", c.expr, errs, warns, c.want)
		}
	}
}

func TestPathsAndNilChecked(t *testing.T) {
	cases := []struct {
		expr  string
		ref   [2]string
		paths []string
		nc    []string
	}{
		{`src.sender != nil and src.sender.is_channel`, [2]string{"src", "sender"}, []string{"src.sender.is_channel"}, []string{"src.sender"}},
		{`src.sender.bio contains "代发"`, [2]string{"src", "sender"}, []string{"src.sender.bio"}, nil},
		{`let s = src.sender; s.bio contains "代发"`, [2]string{"src", "sender"}, []string{"src.sender"}, nil},
		{`src.sender["bio"] == ""`, [2]string{"src", "sender"}, []string{"src.sender.bio"}, nil},
		{`src.sender.personal_channel != nil`, [2]string{"src", "sender"}, []string{"src.sender.personal_channel"}, []string{"src.sender.personal_channel"}},
		{`d2 != nil and d2.ad.answer == "yes"`, [2]string{"d2", "ad"}, []string{"d2.ad.answer"}, []string{"d2"}},
	}
	for _, c := range cases {
		refs, iss := Refs(c.expr)
		if iss != nil {
			t.Fatalf("Refs(%q) issue %+v", c.expr, *iss)
		}
		var got []string
		found := false
		for _, r := range refs {
			if r.Root == c.ref[0] && r.Field == c.ref[1] {
				got, found = r.Paths, true
			}
		}
		if !found || !reflect.DeepEqual(got, c.paths) {
			t.Errorf("Refs(%q) = %+v, want %v", c.expr, refs, c.paths)
		}
		errs, _, nc := Check(c.expr, testScope())
		if len(errs) != 0 || !reflect.DeepEqual(nc, c.nc) {
			t.Errorf("Check(%q) = %+v nilChecked %v, want %v", c.expr, errs, nc, c.nc)
		}
	}
}

func TestReadNilAt(t *testing.T) {
	res, iss := Eval(`src.reply_sender != nil and src.reply_sender.is_bot`, testScope(), srcValues(nil))
	if iss != nil {
		t.Fatalf("issue %+v", *iss)
	}
	want := []Read{{Path: "src.reply_sender", Nil: true, NilAt: "src.reply_sender"}, {Path: "src.reply_sender.is_bot", Nil: true, NilAt: "src.reply_sender"}}
	if !reflect.DeepEqual(res.Reads, want) {
		t.Errorf("reply nil: %+v", res.Reads)
	}
	_, iss = Eval(`src.reply_sender.is_bot`, testScope(), srcValues(nil))
	if iss == nil || iss.Code != CodeOther {
		t.Errorf("nil fetch: %+v", iss)
	}
	vals := srcValues(map[string]any{"is_bot": nil})
	res, _ = Eval(`src.reply_sender != nil and src.reply_sender.is_bot == nil`, testScope(), vals)
	if r := res.Reads[1]; !r.Nil || r.NilAt != r.Path {
		t.Errorf("end nil: %+v", res.Reads)
	}
	res, _ = Eval(`len(src.message.links) > 0`, testScope(), srcValues(nil))
	if v, ok := res.Reads[0].Value.([]string); !ok || len(v) != 2 {
		t.Errorf("list read: %+v", res.Reads)
	}
}

func TestFunctionsLeaveOutDisabledBuiltins(t *testing.T) {
	fs := Functions()
	for _, name := range disabledBuiltins {
		if slices.Contains(fs, name) {
			t.Errorf("Functions() lists disabled builtin %q", name)
		}
	}
	for _, name := range []string{"len", "lower", "hasPrefix"} {
		if !slices.Contains(fs, name) {
			t.Errorf("Functions() lacks %q", name)
		}
	}
	for _, name := range fs {
		if _, _, w := check(name+" != nil", Scope{}); len(w.errs) > 0 && w.errs[0].Code == CodeUnknownName {
			t.Errorf("Functions() lists %q but expressions reject it", name)
		}
	}
}
