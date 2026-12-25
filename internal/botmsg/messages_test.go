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

func TestUserBotTexts(t *testing.T) {
	kinds := []MessageKind{
		KindRegRateLimited, KindRegNoAccount, KindRegBanned, KindRegNotEligible, KindRegHiddenOrigin, KindRegNotBotFather,
		KindRegNoToken, KindRegMainBot, KindRegTokenInvalid, KindRegTryLater, KindRegOwnedByOther, KindRegAlreadyRegistered,
		KindRegTotalLimit, KindRegPerUserLimit, KindRegDailyLimit, KindRegRegistered, KindRegTokenReplaced, KindRegTransferred,
		KindUserBotTokenInvalid, KindUserBotUnboundRegistrant, KindUserBotUnboundOwner, KindUserBotRecycled, KindUserBotDisabled,
		KindUserBotAbout,
		KindUnboundGrantOff, KindUnboundLostAdmin, KindUnboundDisabled, KindUnboundRegistrantBanned, KindUnboundDeadBinding,
		KindUnboundTransferred, KindUnboundDeleted,
	}
	for _, k := range kinds {
		for lang, table := range map[string]map[MessageKind]string{"zh": zh, "en": en} {
			s := table[k]
			if s == "" {
				t.Errorf("%s missing kind %d", lang, k)
			}
			if strings.Contains(strings.ToLower(s), "{token}") || strings.Contains(s, "{text}") {
				t.Errorf("%s kind %d echoes the token or the forwarded text: %q", lang, k, s)
			}
		}
	}
	for _, k := range []MessageKind{KindRegRegistered, KindRegTokenReplaced, KindRegTransferred} {
		for _, lang := range []string{"zh", "en"} {
			got := Text(lang, k, map[string]string{"username": "guard_bot"})
			if !strings.Contains(got, "@guard_bot") || strings.Contains(got, "{") {
				t.Errorf("%s kind %d = %q", lang, k, got)
			}
		}
	}
	if got := Text("zh", KindRegRegistered, map[string]string{"username": "g"}); !strings.Contains(got, "删掉") {
		t.Errorf("success does not suggest deleting the forward: %q", got)
	}
	if got := Text("en", KindRegRegistered, map[string]string{"username": "g"}); !strings.Contains(got, "delete") {
		t.Errorf("success does not suggest deleting the forward: %q", got)
	}
	if got := Text("zh", KindUserBotAbout, nil); got != "本 bot 由群管理员通过 madoumaki 托管，用于群管理通知" {
		t.Errorf("about = %q", got)
	}
	args := map[string]string{"username": "g", "group": "甲群", "reason": Text("zh", KindUnboundLostAdmin, nil)}
	if got := Text("zh", KindUserBotUnboundOwner, args); !strings.Contains(got, "甲群") || !strings.Contains(got, "@g") || strings.Contains(got, "{") {
		t.Errorf("owner notice = %q", got)
	}
	for _, k := range []MessageKind{KindRegTotalLimit, KindRegPerUserLimit, KindRegDailyLimit} {
		if got := Text("en", k, map[string]string{"limit": "7"}); !strings.Contains(got, "7") {
			t.Errorf("kind %d = %q", k, got)
		}
	}
}
