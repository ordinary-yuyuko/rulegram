package botmsg

import (
	"strings"
	"testing"
)

func TestAllKindsCovered(t *testing.T) {
	for _, k := range AllKinds {
		if zh[k] == "" {
			t.Errorf("zh missing kind %d", k)
		}
		if en[k] == "" {
			t.Errorf("en missing kind %d", k)
		}
	}
	if len(zh) != len(AllKinds) || len(en) != len(AllKinds) {
		t.Errorf("table sizes zh=%d en=%d kinds=%d", len(zh), len(en), len(AllKinds))
	}
}

func TestTextLangAndArgs(t *testing.T) {
	got := Text("zh-hans", KindConfirm, map[string]string{"ip": "1.2.3.4", "browser": "Safari · iOS"})
	if !strings.Contains(got, "IP：1.2.3.4") || !strings.Contains(got, "Safari · iOS") {
		t.Errorf("zh confirm = %q", got)
	}
	if got := Text("", KindNotMe, nil); got != en[KindNotMe] {
		t.Errorf("empty lang = %q", got)
	}
	if got := Text("de", KindNotMe, nil); got != en[KindNotMe] {
		t.Errorf("de = %q", got)
	}
}
