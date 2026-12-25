package llmupstreams

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestAccept(t *testing.T) {
	const (
		plat  = store.LLMUpstreamKindPlatform
		grp   = store.LLMUpstreamKindGroup
		oai   = store.ProtocolOpenAI
		anth  = store.ProtocolAnthropic
		jev   = store.ProtocolJev
		chID  = int64(7)
		preID = int64(3)
	)
	preset := &store.LLMUpstreamPreset{ID: preID, LLMUpstreamID: chID, ModelID: "gpt-x", ExtraParams: `{"temperature":0.2,"top_p":1,"meta":{"a":1,"b":[1,2]}}`}
	other := &store.LLMUpstreamPreset{ID: preID, LLMUpstreamID: 99, ModelID: "gpt-x", ExtraParams: `{}`}
	big := `{"x":"` + strings.Repeat("a", 17*1024) + `"}`

	cases := []struct {
		name       string
		kind, prot string
		m          ModelChoice
		preset     *store.LLMUpstreamPreset
		reason     string
		params     []string
		model      string
		out        string
	}{
		{"platform no preset", plat, oai, ModelChoice{}, preset, ReasonPresetRequired, nil, "", ""},
		{"platform preset and model id", plat, oai, ModelChoice{PresetID: preID, ModelID: "m"}, preset, ReasonPresetRequired, nil, "", ""},
		{"platform no preset protected params", plat, oai, ModelChoice{ExtraParams: json.RawMessage(`{"model":"x"}`)}, preset, ReasonPresetRequired, nil, "", ""},
		{"platform preset missing", plat, oai, ModelChoice{PresetID: preID}, nil, ReasonPresetNotFound, nil, "", ""},
		{"platform preset other LLM upstream", plat, oai, ModelChoice{PresetID: preID}, other, ReasonPresetNotFound, nil, "", ""},
		{"platform preset id mismatch", plat, oai, ModelChoice{PresetID: 4}, preset, ReasonPresetNotFound, nil, "", ""},
		{"platform preset missing invalid params", plat, oai, ModelChoice{PresetID: preID, ExtraParams: json.RawMessage(`[]`)}, nil, ReasonPresetNotFound, nil, "", ""},
		{"group preset given", grp, oai, ModelChoice{PresetID: preID, ModelID: "m"}, nil, ReasonModelIDRequired, nil, "", ""},
		{"group empty model", grp, oai, ModelChoice{ModelID: "  "}, nil, ReasonModelIDRequired, nil, "", ""},
		{"group control char", grp, oai, ModelChoice{ModelID: "a\x01b"}, nil, ReasonModelIDRequired, nil, "", ""},
		{"group too long", grp, oai, ModelChoice{ModelID: strings.Repeat("m", 201)}, nil, ReasonModelIDRequired, nil, "", ""},
		{"group bad model and bad params", grp, oai, ModelChoice{ExtraParams: json.RawMessage(`1`)}, nil, ReasonModelIDRequired, nil, "", ""},
		{"params not object", grp, oai, ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`[1]`)}, nil, ReasonParamsInvalid, nil, "", ""},
		{"params invalid json", plat, oai, ModelChoice{PresetID: preID, ExtraParams: json.RawMessage(`{"a":`)}, preset, ReasonParamsInvalid, nil, "", ""},
		{"params too large", grp, oai, ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(big)}, nil, ReasonParamsInvalid, nil, "", ""},
		{"jev with params", grp, jev, ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`{"a":1}`)}, nil, ReasonParamsInvalid, nil, "", ""},
		{"openrouter decisions with params", grp, store.ProtocolOpenRouterDecisions, ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`{"a":1}`)}, nil, ReasonParamsInvalid, nil, "", ""},
		{"protected openrouter llm", grp, store.ProtocolOpenRouterLLM, ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`{"tools":[]}`)}, nil, ReasonParamsProtected, []string{"tools"}, "", ""},
		{"jev with protected-looking params", grp, jev, ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`{"model":1}`)}, nil, ReasonParamsInvalid, nil, "", ""},
		{"protected openai", grp, oai, ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`{"tools":[],"model":"x","temperature":1}`)}, nil, ReasonParamsProtected, []string{"model", "tools"}, "", ""},
		{"protected anthropic nested", grp, anth, ModelChoice{ModelID: "m", ExtraParams: json.RawMessage(`{"output_config":{"format":{}}}`)}, nil, ReasonParamsProtected, []string{"output_config.format"}, "", ""},
		{"protected before not in preset", plat, oai, ModelChoice{PresetID: preID, ExtraParams: json.RawMessage(`{"stream":true,"zzz":1}`)}, preset, ReasonParamsProtected, []string{"stream"}, "", ""},
		{"not in preset", plat, oai, ModelChoice{PresetID: preID, ExtraParams: json.RawMessage(`{"zzz":1,"temperature":0.3,"top_p":1.0,"aaa":null}`)}, preset, ReasonParamsNotInPreset, []string{"aaa", "temperature", "zzz"}, "", ""},
		{"platform ok sends preset", plat, oai, ModelChoice{PresetID: preID, ExtraParams: json.RawMessage(`{ "top_p": 1e0, "meta": {"b":[1,2.0],"a":1} }`)}, preset, "", nil, "gpt-x", preset.ExtraParams},
		{"platform ok no params", plat, oai, ModelChoice{PresetID: preID}, preset, "", nil, "gpt-x", preset.ExtraParams},
		{"group ok", grp, oai, ModelChoice{ModelID: " my-model ", ExtraParams: json.RawMessage(`{ "temperature": 1.50 }`)}, nil, "", nil, "my-model", `{"temperature":1.50}`},
		{"group ok empty params", grp, jev, ModelChoice{ModelID: "m"}, nil, "", nil, "m", `{}`},
		{"unknown kind", "x", oai, ModelChoice{ModelID: "m"}, nil, ReasonLLMUpstreamNotFound, nil, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			model, params, rej := Accept(c.kind, c.prot, c.m, c.preset, chID)
			if c.reason != "" {
				if rej == nil {
					t.Fatalf("want %s, got accept", c.reason)
				}
				if rej.Reason != c.reason || !reflect.DeepEqual(rej.Params, c.params) {
					t.Fatalf("got %+v, want %s %v", rej, c.reason, c.params)
				}
				return
			}
			if rej != nil {
				t.Fatalf("unexpected rejection %+v", rej)
			}
			if model != c.model || string(params) != c.out {
				t.Fatalf("got %q %s, want %q %s", model, params, c.model, c.out)
			}
		})
	}
}

func TestSameValue(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{`1`, `1.0`, true},
		{`1`, `1e0`, true},
		{`100`, `1E+2`, true},
		{`0.1`, `0.10`, true},
		{`9007199254740993`, `9007199254740992`, false},
		{`"A"`, `"\u0041"`, true},
		{`1`, `"1"`, false},
		{`{"a":1,"b":2}`, `{"b":2,"a":1}`, true},
		{`{"a":1}`, `{"a":1,"b":2}`, false},
		{`[1,2]`, `[2,1]`, false},
		{`[1,2]`, `[1,2.0]`, true},
		{`1e999999999`, `1`, false},
		{`1e999999999`, `1e999999999`, true},
		{`1e999999999`, `2e999999999`, false},
		{`null`, `null`, true},
		{`null`, `false`, false},
		{`true`, `true`, true},
		{`true`, `false`, false},
	}
	for _, c := range cases {
		if got := sameValue(json.RawMessage(c.a), json.RawMessage(c.b)); got != c.want {
			t.Errorf("sameValue(%s, %s) = %v, want %v", c.a, c.b, got, c.want)
		}
		if got := sameValue(json.RawMessage(c.b), json.RawMessage(c.a)); got != c.want {
			t.Errorf("sameValue(%s, %s) = %v, want %v", c.b, c.a, got, c.want)
		}
	}
}
