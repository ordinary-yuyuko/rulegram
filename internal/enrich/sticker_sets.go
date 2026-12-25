package enrich

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/madousho-ai/madoumaki/internal/profiles"
)

type packEntry struct {
	p     part
	value string
}

func (x *Session) StickerSetTitles(ctx context.Context, names []string) map[string]string {
	return x.packs(ctx, profiles.KindStickerSet, x.sets, names, func(data json.RawMessage, name string) (string, bool) {
		var s profiles.StickerSet
		if json.Unmarshal(data, &s) != nil || !strings.EqualFold(s.Name, name) {
			return "", false
		}
		return s.Title, true
	})
}

func (x *Session) CustomEmojiSets(ctx context.Context, ids []string) map[string]string {
	return x.packs(ctx, profiles.KindCustomEmoji, x.emoji, ids, func(data json.RawMessage, _ string) (string, bool) {
		var c profiles.CustomEmoji
		if json.Unmarshal(data, &c) != nil || c.SetName == "" {
			return "", false
		}
		return c.SetName, true
	})
}

func (x *Session) packs(ctx context.Context, kind profiles.Kind, cache map[string]*packEntry, targets []string, decode func(json.RawMessage, string) (string, bool)) map[string]string {
	out := map[string]string{}
	seen := map[string]bool{}
	for _, target := range targets {
		if target == "" || seen[target] {
			continue
		}
		seen[target] = true
		e, before := cache[target], true
		if e == nil {
			before = false
			e = &packEntry{}
			cache[target] = e
			x.fetchPack(ctx, kind, target, e, decode)
		}
		x.useOf(kind, e.p, before)
		if e.p.status == profiles.StatusOK {
			out[target] = e.value
		}
	}
	return out
}

func (x *Session) fetchPack(ctx context.Context, kind profiles.Kind, target string, e *packEntry, decode func(json.RawMessage, string) (string, bool)) {
	e.p.done, e.p.target = true, target
	if x.o.Profiles == nil {
		e.p.status = profiles.StatusFailed
		return
	}
	res, ran := x.o.Profiles.GetGated(ctx, kind, x.botID, target, x.lookups.Take)
	if !ran {
		e.p.status = StatusOverBudget
		return
	}
	e.p.status, e.p.fetchedAt, e.p.source = res.Status, res.FetchedAt.UTC(), sourceOf(res)
	if res.Status != profiles.StatusOK {
		return
	}
	v, ok := decode(res.Data, target)
	if !ok {
		e.p.status = profiles.StatusFailed
		return
	}
	e.value = v
}
