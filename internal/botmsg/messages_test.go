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

func TestDMTexts(t *testing.T) {
	for _, k := range []MessageKind{KindDMHeader, KindDMAboutDeleted, KindDMRecordLink, KindDMMerged} {
		if zh[k] == "" || en[k] == "" {
			t.Errorf("kind %d missing a language", k)
		}
	}
	args := map[string]string{"group": "G", "blueprint": "B"}
	for _, lang := range []string{"zh-hans", "zh"} {
		if got := Text(lang, KindDMHeader, args); got != "来自群「G」的蓝图「B」" {
			t.Errorf("%s header = %q", lang, got)
		}
	}
	for _, lang := range []string{"en", "ja", ""} {
		if got := Text(lang, KindDMMerged, map[string]string{"n": "2"}); got != "2 more" {
			t.Errorf("%s merged = %q", lang, got)
		}
	}
	if got := Text("zh", KindDMRecordLink, map[string]string{"url": "u"}); got != "执行记录：u" {
		t.Errorf("record link = %q", got)
	}
}
