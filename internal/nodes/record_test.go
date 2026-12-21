package nodes

import (
	"reflect"
	"testing"
)

func TestRecordSinkConfig(t *testing.T) {
	runParse(t, KindRecordSink, nil, []parseCase{
		{"metadata", `{"image_storage":"metadata"}`, nil},
		{"stored", `{"image_storage":"stored"}`, nil},
		{"missing", `{}`, []FieldError{{Path: "image_storage", Code: CodeRequired}}},
		{"null", `{"image_storage":null}`, []FieldError{{Path: "image_storage", Code: CodeRequired}}},
		{"other", `{"image_storage":"all"}`, []FieldError{{Path: "image_storage", Code: CodeUnknownValue}}},
		{"type", `{"image_storage":1}`, []FieldError{{Path: "image_storage", Code: CodeUnknownValue}}},
		{"label", `{"image_storage":"metadata","label":"ad"}`, []FieldError{{Path: "label", Code: CodeNotApplicable}}},
	})
	c, errs := mustKind(t, KindRecordSink).ParseConfig([]byte(`{"image_storage":"stored"}`), nil)
	if len(errs) > 0 || !reflect.DeepEqual(c, &RecordSinkConfig{ImageStorage: ImageStorageStored}) {
		t.Fatalf("config %+v errs %v", c, errs)
	}
}
