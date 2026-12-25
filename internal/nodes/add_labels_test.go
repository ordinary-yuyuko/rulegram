package nodes

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAddLabelsConfig(t *testing.T) {
	ten := make([]string, 10)
	for i := range ten {
		ten[i] = "l" + idx(i)
	}
	tenJSON, _ := json.Marshal(map[string]any{"labels": ten})
	eleven, _ := json.Marshal(map[string]any{"labels": append(slices.Clone(ten), "x")})
	runParse(t, KindAddLabels, nil, []parseCase{
		{"one", `{"labels":["广告"]}`, nil},
		{"ten", string(tenJSON), nil},
		{"case differs", `{"labels":["Ab","ab"]}`, nil},
		{"missing", `{}`, []FieldError{{Path: "labels", Code: CodeRequired}}},
		{"null", `{"labels":null}`, []FieldError{{Path: "labels", Code: CodeRequired}}},
		{"empty array", `{"labels":[]}`, []FieldError{{Path: "labels", Code: CodeRequired}}},
		{"eleven", string(eleven), []FieldError{{Path: "labels", Code: CodeTooMany}}},
		{"empty label", `{"labels":["a",""]}`, []FieldError{{Path: "labels/1", Code: CodeRequired}}},
		{"long", `{"labels":["` + strings.Repeat("a", 33) + `"]}`, []FieldError{{Path: "labels/0", Code: CodeTooLong}}},
		{"32 ok", `{"labels":["` + strings.Repeat("字", 32) + `"]}`, nil},
		{"control", `{"labels":["a\nb"]}`, []FieldError{{Path: "labels/0", Code: CodeInvalidChars}}},
		{"leading space", `{"labels":[" a"]}`, []FieldError{{Path: "labels/0", Code: CodeInvalidChars}}},
		{"trailing space", `{"labels":["a "]}`, []FieldError{{Path: "labels/0", Code: CodeInvalidChars}}},
		{"duplicate", `{"labels":["a","b","a"]}`, []FieldError{{Path: "labels/2", Code: CodeDuplicate}}},
		{"not string", `{"labels":[1]}`, []FieldError{{Path: "labels/0", Code: CodeUnknownValue}}},
		{"not array", `{"labels":"a"}`, []FieldError{{Path: "labels", Code: CodeUnknownValue}}},
		{"extra", `{"labels":["a"],"x":1}`, []FieldError{{Path: "x", Code: CodeUnknownValue}}},
	})
}

func TestAddLabelsKind(t *testing.T) {
	k := mustKind(t, KindAddLabels)
	if k.RefPrefix() != "l" || k.AcceptsNil() || k.RefVar("x") != "" {
		t.Fatalf("prefix %q acceptsNil %v", k.RefPrefix(), k.AcceptsNil())
	}
	if _, ok := k.Shape(nil, ""); ok {
		t.Fatal("has a shape")
	}
	c, errs := k.ParseConfig(json.RawMessage(`{"labels":["广告","Ab","ab"]}`), nil)
	if len(errs) > 0 {
		t.Fatalf("errs %v", errs)
	}
	want := []Port{{Name: PortIn, Kind: PortExecIn, Required: true}, {Name: PortOut, Kind: PortExecOut}}
	if got := k.Ports(c); !reflect.DeepEqual(got, want) {
		t.Fatalf("ports %+v", got)
	}
	if ws := k.Warnings(context.Background(), nil, 1, c); ws != nil {
		t.Fatalf("warnings %v", ws)
	}
	res, err := k.Run(context.Background(), nil, c, nil)
	if err != nil || res.Port != PortOut || res.Vars != nil || !reflect.DeepEqual(res.Step.Labels, []string{"广告", "Ab", "ab"}) {
		t.Fatalf("run %+v %v", res, err)
	}
}
