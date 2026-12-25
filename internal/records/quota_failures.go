package records

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type QuotaFailure struct {
	BlueprintID     int64     `json:"-"`
	BlueprintName   string    `json:"-"`
	At              time.Time `json:"at"`
	NodeID          string    `json:"node_id"`
	NodeName        string    `json:"node_name"`
	LLMUpstreamID   int64     `json:"llm_upstream_id"`
	LLMUpstreamName string    `json:"llm_upstream_name"`
	ResetAt         time.Time `json:"reset_at"`
}

const quotaFailMaxTTL = 24 * time.Hour

func (s *Service) MarkQuotaFailure(ctx context.Context, f QuotaFailure) error {
	ttl := min(quotaFailMaxTTL, f.ResetAt.Sub(s.o.Clock()))
	if ttl <= 0 {
		return nil
	}
	b, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("quota failure: %w", err)
	}
	return s.o.KV.SetJSON(ctx, kv.QuotaFailKey(f.BlueprintID), b, ttl)
}

func (s *Service) QuotaFailures(ctx context.Context, blueprintIDs []int64) ([]QuotaFailure, error) {
	keys := make([]string, len(blueprintIDs))
	for i, id := range blueprintIDs {
		keys[i] = kv.QuotaFailKey(id)
	}
	raws, err := s.o.KV.GetMany(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := []QuotaFailure{}
	for i, b := range raws {
		if b == nil {
			continue
		}
		var f QuotaFailure
		if err := json.Unmarshal(b, &f); err != nil {
			s.o.Log.WarnContext(ctx, "quota failure decode failed", "blueprint_id", blueprintIDs[i], "err", err)
			continue
		}
		f.BlueprintID = blueprintIDs[i]
		out = append(out, f)
	}
	return out, nil
}

func (s *Service) GroupQuotaFailures(ctx context.Context, groupID int64) ([]QuotaFailure, error) {
	bs, err := store.ListBlueprints(ctx, s.o.DB, groupID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(bs))
	names := make(map[int64]string, len(bs))
	for i, b := range bs {
		ids[i], names[b.ID] = b.ID, b.Name
	}
	fs, err := s.QuotaFailures(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range fs {
		fs[i].BlueprintName = names[fs[i].BlueprintID]
	}
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].At.After(fs[j].At) })
	return fs, nil
}
