package enrich

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/profiles"
)

func setUses(x *Session) [][2]string {
	var out [][2]string
	for _, u := range x.Uses() {
		if u.Kind == string(profiles.KindStickerSet) {
			out = append(out, [2]string{u.Target, u.Source + "/" + u.Status})
		}
	}
	return out
}

func TestStickerSetTitles(t *testing.T) {
	e := newRefEnv(t)
	e.tg.sets["SpamPack"] = "Join @spam now"
	ctx := context.Background()
	s := e.svc.Session(7001, Limit{})
	got := s.StickerSetTitles(ctx, []string{"SpamPack", "SpamPack", "nopack"})
	if !reflect.DeepEqual(got, map[string]string{"SpamPack": "Join @spam now"}) {
		t.Fatalf("titles %v", got)
	}
	if !reflect.DeepEqual(e.tg.setCalls, []string{"SpamPack", "nopack"}) {
		t.Fatalf("calls %v", e.tg.setCalls)
	}
	s.StickerSetTitles(ctx, []string{"SpamPack"})
	want := [][2]string{{"SpamPack", "fetched/ok"}, {"nopack", "fetched/not_found"}, {"SpamPack", "task/ok"}}
	if u := setUses(s); !reflect.DeepEqual(u, want) {
		t.Fatalf("uses %v", u)
	}

	s2 := e.svc.Session(7001, Limit{})
	if got := s2.StickerSetTitles(ctx, []string{"SpamPack"}); got["SpamPack"] != "Join @spam now" || len(e.tg.setCalls) != 2 {
		t.Fatalf("cached %v calls %v", got, e.tg.setCalls)
	}
	if u := setUses(s2); !reflect.DeepEqual(u, [][2]string{{"SpamPack", "cache/ok"}}) {
		t.Fatalf("uses %v", u)
	}
}

func TestStickerSetTitlesBudget(t *testing.T) {
	e := newRefEnv(t)
	e.svc.o.Budget = Budget{Lookups: 1, Window: 10 * time.Second, PerLookup: 5 * time.Second, Images: time.Second}
	e.tg.sets["a_pack"] = "A"
	e.tg.sets["b_pack"] = "B"
	s := e.svc.Session(7001, Limit{})
	got := s.StickerSetTitles(context.Background(), []string{"a_pack", "b_pack"})
	if !reflect.DeepEqual(got, map[string]string{"a_pack": "A"}) || len(e.tg.setCalls) != 1 {
		t.Fatalf("titles %v calls %v", got, e.tg.setCalls)
	}
	if u := setUses(s); !reflect.DeepEqual(u, [][2]string{{"a_pack", "fetched/ok"}, {"b_pack", "/over_budget"}}) {
		t.Fatalf("uses %v", u)
	}
}

func TestCustomEmojiSets(t *testing.T) {
	e := newRefEnv(t)
	e.tg.emoji["e1"] = "EmoA"
	ctx := context.Background()
	s := e.svc.Session(7001, Limit{})
	got := s.CustomEmojiSets(ctx, []string{"e1", "e1", "e9"})
	if !reflect.DeepEqual(got, map[string]string{"e1": "EmoA"}) || !reflect.DeepEqual(e.tg.emojiIDs, []string{"e1", "e9"}) {
		t.Fatalf("sets %v calls %v", got, e.tg.emojiIDs)
	}
	var kinds []string
	for _, u := range s.Uses() {
		kinds = append(kinds, u.Kind+":"+u.Target+":"+u.Status)
	}
	if !reflect.DeepEqual(kinds, []string{"custom_emoji:e1:ok", "custom_emoji:e9:not_found"}) {
		t.Fatalf("uses %v", kinds)
	}
	if got := e.svc.Session(7001, Limit{}).CustomEmojiSets(ctx, []string{"e1"}); got["e1"] != "EmoA" || len(e.tg.emojiIDs) != 2 {
		t.Fatalf("cache %v calls %v", got, e.tg.emojiIDs)
	}
}
