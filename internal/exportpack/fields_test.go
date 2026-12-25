package exportpack

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/madousho-ai/madoumaki/internal/records"
)

func walkFields(root reflect.Type) map[string]bool {
	seen := map[reflect.Type]bool{}
	keys := map[string]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			if t == rawType {
				return
			}
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || t == timeType || seen[t] {
			return
		}
		seen[t] = true
		for i := range t.NumField() {
			sf := t.Field(i)
			if k, ok := fieldKey(t, sf); ok {
				keys[k] = true
				walk(sf.Type)
			}
		}
	}
	walk(root)
	return keys
}

func unregistered(root reflect.Type) []string {
	var out []string
	for k := range walkFields(root) {
		if _, ok := fieldTable[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func TestFieldTableCoversTrace(t *testing.T) {
	if missing := unregistered(reflect.TypeOf(records.Trace{})); len(missing) > 0 {
		t.Fatalf("fields not in fieldTable: %v", missing)
	}
	walked := walkFields(reflect.TypeOf(records.Trace{}))
	var extra []string
	for k := range fieldTable {
		if !walked[k] {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		slices.Sort(extra)
		t.Fatalf("fieldTable has fields records.Trace no longer has: %v", extra)
	}
	for _, k := range []string{"material.Snapshot.chat", "material.Message.reply", "material.File.file_unique_id", "records.Step.held", "records.Trace.bot", "records.TraceBot.id", "records.TraceBot.owner_tg_id"} {
		if !walked[k] {
			t.Fatalf("walk did not reach %s", k)
		}
	}
}

type traceWithExtra struct {
	Trace  records.Trace `json:"trace"`
	Secret string        `json:"secret"`
}

func TestFieldTableRejectsUnregistered(t *testing.T) {
	missing := unregistered(reflect.TypeOf(traceWithExtra{}))
	if !slices.ContainsFunc(missing, func(k string) bool { return strings.HasSuffix(k, "traceWithExtra.secret") }) {
		t.Fatalf("an unregistered field passed: %v", missing)
	}
}

func TestFieldTableValues(t *testing.T) {
	for k, h := range fieldTable {
		if !slices.Contains(handlings, h) {
			t.Errorf("%s: unknown handling %q", k, h)
		}
	}
}
