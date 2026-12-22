package material

import (
	"strings"
	"testing"
)

func TestImageKey(t *testing.T) {
	long := strings.Repeat("a", MaxFileUniqueID)
	for _, c := range []struct {
		uid, kind, want string
		ok              bool
	}{
		{"AQADrqcxG22S7R0B", KindPhoto, "AQADrqcxG22S7R0B", true},
		{"a_B-9", KindSenderAvatar, "a_B-9", true},
		{"AgAD", KindThumbnail, "AgAD", true},
		{"AgAD", KindGIFFirst, "AgAD-first", true},
		{"AgAD", KindGIFLast, "AgAD-last", true},
		{long, KindPhoto, long, true},
		{long, KindGIFFirst, long + "-first", true},
		{long + "a", KindPhoto, "", false},
		{"", KindPhoto, "", false},
		{"", KindGIFFirst, "", false},
		{"upload:0", KindPhoto, "", false},
		{"a.b", KindPhoto, "", false},
		{"a/b", KindGIFLast, "", false},
		{"a b", KindPhoto, "", false},
	} {
		got, ok := ImageKey(c.uid, c.kind)
		if got != c.want || ok != c.ok {
			t.Errorf("ImageKey(%q, %s) = %q, %v, want %q, %v", c.uid, c.kind, got, ok, c.want, c.ok)
		}
		if ValidFileUniqueID(c.uid) != c.ok {
			t.Errorf("ValidFileUniqueID(%q) = %v", c.uid, !c.ok)
		}
		if ok && !ValidImageKey(got) {
			t.Errorf("ValidImageKey(%q) = false", got)
		}
	}
}

func TestValidImageKeyLength(t *testing.T) {
	for n, want := range map[int]bool{0: false, 1: true, MaxImageKey: true, MaxImageKey + 1: false} {
		if got := ValidImageKey(strings.Repeat("a", n)); got != want {
			t.Errorf("%d characters: %v, want %v", n, got, want)
		}
	}
	if MaxImageKey != 70 || MaxFileUniqueID != 64 {
		t.Errorf("limits %d %d", MaxImageKey, MaxFileUniqueID)
	}
}
