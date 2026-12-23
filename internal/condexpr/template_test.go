package condexpr

import (
	"reflect"
	"strings"
	"testing"
)

func tplScope() Scope {
	s := testScope()
	s["d9"] = Shape{Kind: KindAny}
	return s
}

func TestTemplateSplitAndPositions(t *testing.T) {
	refs, iss := TemplateRefs(`你好`)
	if iss != nil || len(refs) != 0 {
		t.Errorf("plain: %+v %+v", refs, iss)
	}

	refs, iss = TemplateRefs(`{{ src.sender.name }} 的消息已删除`)
	if iss != nil || len(refs) != 1 || refs[0].Root != "src" || refs[0].Field != "sender" || refs[0].From != 3 {
		t.Errorf("ref: %+v %+v", refs, iss)
	}

	refs, iss = TemplateRefs(`😀a {{ src.sender.name }} {{ d1.ad.prob }} {{ src.sender.id }}`)
	if iss != nil || len(refs) != 2 {
		t.Fatalf("multi: %+v %+v", refs, iss)
	}
	if refs[0].From != 7 || refs[0].To != 17 || refs[1].From != 29 {
		t.Errorf("utf16 positions: %+v", refs)
	}
	if strings.Join(refs[0].Paths, ",") != "src.sender.name,src.sender.id" {
		t.Errorf("merged paths: %+v", refs[0].Paths)
	}

	errs, _ := CheckTemplate(`😀{{ src.sender.nmae }}`, tplScope())
	if len(errs) != 1 || errs[0].Code != CodeUnknownField {
		t.Fatalf("unknown field: %+v", errs)
	}
	if errs[0].From < 4 || errs[0].To > 22 || errs[0].From >= errs[0].To {
		t.Errorf("unknown field position: %+v", errs[0])
	}

	_, iss = TemplateRefs(`a {{ d1.money.prob >= }} b`)
	if iss == nil || iss.Code != CodeSyntax || iss.From < 4 || iss.To > 22 {
		t.Errorf("syntax: %+v", iss)
	}
	_, iss = TemplateRefs(`a {{ src.sender.name`)
	if iss == nil || iss.Code != CodeTplUnclosed || iss.From != 2 || iss.To != 20 {
		t.Errorf("unclosed: %+v", iss)
	}
	_, iss = TemplateRefs(`{{ }}`)
	if iss == nil || iss.Code != CodeSyntax {
		t.Errorf("empty: %+v", iss)
	}
	_, iss = TemplateRefs(strings.Repeat("{{ 1 }}", 21))
	if iss == nil || iss.Code != CodeTplTooMany || iss.From != 140 || iss.To != 147 {
		t.Errorf("too many: %+v", iss)
	}
	if _, iss = TemplateRefs(strings.Repeat("{{ 1 }}", 20)); iss != nil {
		t.Errorf("20 segments: %+v", iss)
	}
	_, iss = TemplateRefs(strings.Repeat("字", 2001))
	if iss == nil || iss.Code != CodeTplTooLong || iss.From != 0 || iss.To != 2001 {
		t.Errorf("too long: %+v", iss)
	}
	if _, iss = TemplateRefs(strings.Repeat("字", 2000)); iss != nil {
		t.Errorf("2000: %+v", iss)
	}

	for _, tpl := range []string{`a }} b`, `{{ "{{" }}`} {
		if errs, _ := CheckTemplate(tpl, tplScope()); len(errs) != 0 {
			t.Errorf("%s: %+v", tpl, errs)
		}
	}

	for _, tc := range []struct{ tpl, param string }{
		{`{{ src.sender }}`, "src.sender"},
		{`{{ d1 }}`, "d1"},
		{`{{ {"a": 1} }}`, ""},
	} {
		errs, _ := CheckTemplate(tc.tpl, tplScope())
		if len(errs) != 1 || errs[0].Code != CodeTplNeedField || errs[0].Param != tc.param {
			t.Errorf("%s: %+v", tc.tpl, errs)
		}
	}

	for _, tc := range []struct{ tpl, code string }{
		{`{{ d2?.ad }}`, CodeOptionalChain},
		{`{{ now() }}`, CodeUnknownName},
		{`{{ any(src.message.links, any(src.message.links, # == "x")) }}`, CodeTooComplex},
	} {
		condErrs, _, _ := Check(strings.Trim(tc.tpl, "{} "), tplScope())
		errs, _ := CheckTemplate(tc.tpl, tplScope())
		if len(errs) != 1 || len(condErrs) != 1 || errs[0].Code != condErrs[0].Code {
			t.Errorf("%s: tpl %+v cond %+v", tc.tpl, errs, condErrs)
		}
	}

	for _, tpl := range []string{`{{ src.message.links }}`, `{{ [1, 2] }}`, `{{ d9 }}`} {
		if errs, _ := CheckTemplate(tpl, tplScope()); len(errs) != 0 {
			t.Errorf("%s: %+v", tpl, errs)
		}
	}

	for _, tpl := range []string{`{{ src.reply_sender.name }}`, `{{ d1.ad.prob >= 50 }}`} {
		errs, warns := CheckTemplate(tpl, tplScope())
		if len(errs) != 0 || len(warns) != 0 {
			t.Errorf("%s: errs %+v warns %+v", tpl, errs, warns)
		}
	}
}

func TestRender(t *testing.T) {
	sender := map[string]any{"id": int64(7234567890), "name": "张三", "username": "", "bio": "", "is_bot": false, "is_channel": false}
	reply := map[string]any{"id": int64(9), "name": "李四", "username": "", "bio": "", "is_bot": false, "is_channel": false}
	values := func(reply map[string]any) map[string]any {
		var rs any
		if reply != nil {
			rs = reply
		}
		return map[string]any{
			"d1": map[string]any{"ad": jev("yes", 0.91)},
			"d9": map[string]any{"x": 1},
			"src": map[string]any{
				"message":       map[string]any{"text": "*x* <b>", "links": []string{"t.me/spam", "https://a.b"}, "mentions": []string{}},
				"sender":        sender,
				"reply_sender":  rs,
				"reply_message": nil,
			},
		}
	}
	for _, tc := range []struct {
		tpl   string
		reply map[string]any
		want  string
	}{
		{`{{ src.sender.id }}`, nil, "7234567890"},
		{`{{ d1.ad.prob }}`, nil, "0.91"},
		{`{{ d1.ad.prob * 100 }}`, nil, "91"},
		{`{{ src.sender.is_bot }}`, nil, "false"},
		{`{{ src.message.links }}`, nil, "t.me/spam, https://a.b"},
		{`{{ src.message.text }}`, nil, "*x* <b>"},
		{`[{{ src.reply_sender.name }}]`, nil, "[]"},
		{`{{ src.reply_sender != nil ? src.reply_sender.name : "某人" }}`, nil, "某人"},
		{`{{ src.reply_sender != nil ? src.reply_sender.name : "某人" }}`, reply, "李四"},
		{`{{ src.reply_sender.name ?? "某人" }}`, nil, ""},
		{`{{ upper(src.reply_sender.name) }}`, nil, ""},
		{`{{ "{{" }}`, nil, "{{"},
		{`a }} b`, nil, "a }} b"},
		{`{{ [1, 2] }}`, nil, "1, 2"},
	} {
		got, iss := Render(tc.tpl, tplScope(), values(tc.reply))
		if iss != nil || got.Text != tc.want {
			t.Errorf("%s: got %q %+v", tc.tpl, got.Text, iss)
		}
	}

	got, _ := Render(`[{{ src.reply_sender.name }}]`, tplScope(), values(nil))
	if len(got.Reads) != 1 || got.Reads[0].Path != "src.reply_sender.name" || !got.Reads[0].Nil || got.Reads[0].NilAt != "src.reply_sender" {
		t.Errorf("reads: %+v", got.Reads)
	}

	for _, tc := range []struct {
		tpl   string
		scope Scope
		code  string
	}{
		{`{{ d9 }}`, tplScope(), CodeTplNeedField},
		{`x {{ 1 / 0 }}`, tplScope(), CodeOther},
		{`x {{ int("x") }}`, tplScope(), CodeTypeMismatch},
		{`{{ d1.ad.prob }}`, Scope{"d1": {Kind: KindStruct, Fields: map[string]Shape{"ad": llmQuestion()}}}, CodeUnknownField},
	} {
		_, iss := Render(tc.tpl, tc.scope, values(nil))
		if iss == nil || iss.Code != tc.code {
			t.Errorf("%s: %+v", tc.tpl, iss)
		}
	}
}

func argTexts(args []Arg) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = a.Text
	}
	return out
}

func TestSplitArgs(t *testing.T) {
	for _, tc := range []struct {
		line string
		want []string
	}{
		{`SET k "a b" EX 600 NX`, []string{"SET", "k", "a b", "EX", "600", "NX"}},
		{`SET k {{ a == "x y" }}`, []string{"SET", "k", `{{ a == "x y" }}`}},
		{`SET k "a \"b\" \\"`, []string{"SET", "k", `a "b" \`}},
		{`SET note:{{ src.sender.id }} "{{ src.sender.name }} said \"hi\"" EX 600`, []string{"SET", "note:{{ src.sender.id }}", `{{ src.sender.name }} said "hi"`, "EX", "600"}},
		{"SET\tk\n\n v  ", []string{"SET", "k", "v"}},
		{`SET a\b it's`, []string{"SET", `a\b`, "it's"}},
		{`SET k ""`, []string{"SET", "k", ""}},
		{`SET k "{{ "\" }}"`, []string{"SET", "k", `{{ "\" }}`}},
		{`SET k "x y"`, []string{"SET", "k", "x y"}},
		{"   ", []string{}},
	} {
		args, iss := SplitArgs(tc.line)
		if iss != nil {
			t.Errorf("%q: %+v", tc.line, iss)
			continue
		}
		if got := argTexts(args); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %q want %q", tc.line, got, tc.want)
		}
	}

	args, iss := SplitArgs(`😀 "a {{ x }}" b{{ y }}{{ z }}`)
	if iss != nil || len(args) != 3 {
		t.Fatalf("positions: %+v %+v", args, iss)
	}
	if args[0].From != 0 || args[0].To != 2 || args[1].From != 3 || args[1].To != 14 || args[2].From != 15 || args[2].To != 30 {
		t.Errorf("arg positions: %+v", args)
	}
	if !reflect.DeepEqual(args[1].Interps, []Interp{{At: 2, From: 6, To: 13}}) {
		t.Errorf("quoted interp: %+v", args[1].Interps)
	}
	if !reflect.DeepEqual(args[2].Interps, []Interp{{At: 1, From: 16, To: 23}, {At: 8, From: 23, To: 30}}) {
		t.Errorf("bare interps: %+v", args[2].Interps)
	}
	if args[1].LinePos(5) != 9 || args[2].LinePos(10) != 25 {
		t.Errorf("line pos: %d %d", args[1].LinePos(5), args[2].LinePos(10))
	}

	for _, tc := range []struct {
		line     string
		code     string
		from, to int
	}{
		{`SET k "a b`, CodeArgSyntax, 6, 10},
		{`SET k "a\n"`, CodeArgSyntax, 8, 10},
		{`SET k "a"b`, CodeArgSyntax, 9, 10},
		{`SET k a"b"`, CodeArgSyntax, 7, 8},
		{`SET k {{ x`, CodeTplUnclosed, 6, 10},
		{`SET k "{{ x"`, CodeTplUnclosed, 7, 12},
		{"SET k " + strings.Repeat("字", 1995), CodeTplTooLong, 0, 2001},
		{"SET k " + strings.Repeat("{{ 1 }}", 21), CodeTplTooMany, 146, 153},
	} {
		_, iss := SplitArgs(tc.line)
		if iss == nil || iss.Code != tc.code || iss.From != tc.from || iss.To != tc.to {
			t.Errorf("%q: %+v", tc.line, iss)
		}
	}
	if _, iss := SplitArgs("SET k " + strings.Repeat("字", 1994)); iss != nil {
		t.Errorf("2000: %+v", iss)
	}
	if _, iss := SplitArgs("SET k " + strings.Repeat("{{ 1 }}", 20)); iss != nil {
		t.Errorf("20 interps: %+v", iss)
	}
}

func TestTemplateKinds(t *testing.T) {
	kinds, errs := TemplateKinds(`a{{ src.sender.id }}:{{ src.sender.is_bot }}:{{ src.sender.name }}`, tplScope())
	if len(errs) != 0 || !reflect.DeepEqual(kinds, []Kind{KindNumber, KindBool, KindString}) {
		t.Errorf("kinds: %v %+v", kinds, errs)
	}
	if kinds, errs := TemplateKinds(`plain`, tplScope()); len(errs) != 0 || len(kinds) != 0 {
		t.Errorf("plain: %v %+v", kinds, errs)
	}
	if _, errs := TemplateKinds(`{{ src.sender.nmae }}`, tplScope()); len(errs) != 1 || errs[0].Code != CodeUnknownField {
		t.Errorf("errs: %+v", errs)
	}
}
