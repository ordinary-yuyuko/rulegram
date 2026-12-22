package ops

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/material"
)

func TestImageKeyPattern(t *testing.T) {
	f, ok := reflect.TypeFor[GroupImageInput]().FieldByName("Key")
	if !ok || f.Tag.Get("path") != "key" {
		t.Fatalf("field %+v", f)
	}
	re := regexp.MustCompile(f.Tag.Get("pattern"))
	for key, want := range map[string]bool{
		"AQADrqcxG22S7R0B":      true,
		"AQADrqcxG22S7R0B-last": true,
		"a_B-9":                 true,
		"ABC":                   true,
		strings.Repeat("a", 70): true,
		strings.Repeat("a", 71): false,
		"":                      false,
		"a.b":                   false,
		"a:b":                   false,
		"a/b":                   false,
		"a b":                   false,
		"a\n":                   false,
		"é":                     false,
	} {
		if got := re.MatchString(key); got != want {
			t.Errorf("pattern on %q = %v, want %v", key, got, want)
		}
		if got := material.ValidImageKey(key); got != want {
			t.Errorf("ValidImageKey(%q) = %v, want %v", key, got, want)
		}
	}
}
