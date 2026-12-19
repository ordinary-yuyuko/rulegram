package llmclient

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestProtectedFieldsLocked(t *testing.T) {
	want := map[string][]string{
		ProtocolOpenAI:    {"model", "messages", "response_format", "tools", "tool_choice", "parallel_tool_calls", "functions", "function_call", "stream", "stream_options"},
		ProtocolAnthropic: {"model", "messages", "system", "tools", "tool_choice", "stream", "output_format", "output_config.format"},
		ProtocolJev:       nil,
	}
	for p, w := range want {
		if got := ProtectedFields(p); !reflect.DeepEqual(got, w) {
			t.Errorf("ProtectedFields(%q) = %v", p, got)
		}
	}
}

func TestProtectedIn(t *testing.T) {
	got := ProtectedIn(ProtocolAnthropic, json.RawMessage(`{"output_config":{"effort":"high"},"temperature":1}`))
	if len(got) != 0 {
		t.Fatalf("effort flagged: %v", got)
	}
	got = ProtectedIn(ProtocolAnthropic, json.RawMessage(`{"output_config":{"format":{}},"system":"x"}`))
	if !reflect.DeepEqual(got, []string{"system", "output_config.format"}) {
		t.Fatalf("got %v", got)
	}
	got = ProtectedIn(ProtocolOpenAI, json.RawMessage(`{"model":"a","stream":true}`))
	if !reflect.DeepEqual(got, []string{"model", "stream"}) {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeParams(t *testing.T) {
	if c, code := NormalizeParams(""); c != "{}" || code != "" {
		t.Fatalf("empty: %q %q", c, code)
	}
	in := `{ "seed": 12345678901234567890, "a": 1.50, "b": 1E+2, "c": -0.0, "s": "<>&" }`
	c, code := NormalizeParams(in)
	if code != "" || c != `{"seed":12345678901234567890,"a":1.50,"b":1E+2,"c":-0.0,"s":"<>&"}` {
		t.Fatalf("got %q %q", c, code)
	}
	for _, bad := range []string{"null", "[1]", `"x"`, "{", "\xff{}", `{"a":1} {}`} {
		if _, code := NormalizeParams(bad); code != ParamsNotObject {
			t.Errorf("NormalizeParams(%q) code %q", bad, code)
		}
	}
	pad := MaxParamsBytes - len(`{"a":""}`)
	if _, code := NormalizeParams(`{"a":"` + strings.Repeat("x", pad) + `"}`); code != "" {
		t.Errorf("exactly 16 KiB rejected: %q", code)
	}
	if _, code := NormalizeParams(`{"a":"` + strings.Repeat("x", pad+1) + `"}`); code != ParamsTooLarge {
		t.Errorf("16 KiB + 1 code %q", code)
	}
}

func TestBuildBodyPreservesBytes(t *testing.T) {
	params := json.RawMessage(`{"seed":12345678901234567890,"a":1.50,"b":1E+2,"c":-0.0,"s":"<>&"}`)
	out, err := buildBody(params, ProtocolOpenAI, map[string]json.RawMessage{"model": json.RawMessage(`"m<1>"`)}, true)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"a":1.50,"b":1E+2,"c":-0.0,"model":"m<1>","s":"<>&","seed":12345678901234567890}`
	if string(out) != want {
		t.Fatalf("got %s", out)
	}
}

func TestBuildBodyOverridesProtected(t *testing.T) {
	params := json.RawMessage(`{"model":"evil","tool_choice":"required","stream":true,"temperature":0}`)
	gen := map[string]json.RawMessage{"model": json.RawMessage(`"good"`), "tool_choice": json.RawMessage(`"auto"`)}
	out, err := buildBody(params, ProtocolOpenAI, gen, false)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"model":"good","temperature":0,"tool_choice":"auto"}` {
		t.Fatalf("got %s", out)
	}
}

func TestBuildBodyAnthropic(t *testing.T) {
	format := json.RawMessage(`{"format":{"type":"json_schema"}}`)
	cases := []struct {
		params     string
		structured bool
		want       string
	}{
		{`{}`, true, `{"max_tokens":1024,"output_config":{"format":{"type":"json_schema"}}}`},
		{`{"max_tokens":2048,"output_config":{"effort":"high","format":"x"}}`, true, `{"max_tokens":2048,"output_config":{"effort":"high","format":{"type":"json_schema"}}}`},
		{`{"output_config":"nope"}`, true, `{"max_tokens":1024,"output_config":{"format":{"type":"json_schema"}}}`},
		{`{"output_config":{"effort":"high","format":"x"}}`, false, `{"max_tokens":1024,"output_config":{"effort":"high"}}`},
		{`{"output_config":"nope"}`, false, `{"max_tokens":1024}`},
		{`{"output_format":{},"system":"evil"}`, false, `{"max_tokens":1024}`},
	}
	for _, c := range cases {
		gen := map[string]json.RawMessage{}
		if c.structured {
			gen["output_config"] = format
		}
		out, err := buildBody(json.RawMessage(c.params), ProtocolAnthropic, gen, c.structured)
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != c.want {
			t.Errorf("buildBody(%s, %v) = %s; want %s", c.params, c.structured, out, c.want)
		}
	}
}

func TestDuplicateKeysConsistent(t *testing.T) {
	raw := `{"model":"a","model":"b","seed":1,"seed":2}`
	c, code := NormalizeParams(raw)
	if code != "" {
		t.Fatal(code)
	}
	if got := ProtectedIn(ProtocolOpenAI, json.RawMessage(c)); !reflect.DeepEqual(got, []string{"model"}) {
		t.Fatalf("ProtectedIn %v", got)
	}
	m, _ := decodeObject(json.RawMessage(c))
	out, err := buildBody(json.RawMessage(c), ProtocolOpenAI, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if string(m["seed"]) != "2" || string(out) != `{"seed":2}` {
		t.Fatalf("decoded %s, body %s", m["seed"], out)
	}
}
