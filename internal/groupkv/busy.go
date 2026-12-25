package groupkv

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type BusyFailure struct {
	BlueprintID   int64     `json:"-"`
	BlueprintName string    `json:"-"`
	At            time.Time `json:"at"`
	NodeID        string    `json:"node_id"`
	NodeName      string    `json:"node_name"`
}

const busyMarkTTL = 24 * time.Hour

func (s *Service) MarkBusy(ctx context.Context, blueprintID, groupID int64, nodeID, nodeName string, at time.Time) error {
	b, err := json.Marshal(BusyFailure{At: at, NodeID: nodeID, NodeName: nodeName})
	if err != nil {
		return fmt.Errorf("busy failure: %w", err)
	}
	if err := s.o.KV.SetJSON(ctx, kv.GroupKVBusyMarkKey(blueprintID), b, busyMarkTTL); err != nil {
		return err
	}
	return s.o.KV.AddGroupKVBusy(ctx, groupID, at)
}

func (s *Service) BusyFailures(ctx context.Context, groupID int64) ([]BusyFailure, error) {
	bs, err := store.ListBlueprints(ctx, s.o.DB, groupID)
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(bs))
	for i, b := range bs {
		keys[i] = kv.GroupKVBusyMarkKey(b.ID)
	}
	raws, err := s.o.KV.GetMany(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := []BusyFailure{}
	for i, raw := range raws {
		if raw == nil {
			continue
		}
		var f BusyFailure
		if err := json.Unmarshal(raw, &f); err != nil {
			s.o.Logger.WarnContext(ctx, "group kv busy failure decode failed", "blueprint_id", bs[i].ID, "err", err)
			continue
		}
		f.BlueprintID, f.BlueprintName = bs[i].ID, bs[i].Name
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

func (s *Service) BusyCounts(ctx context.Context, groupIDs []int64) (map[int64]int64, error) {
	return s.o.KV.GroupKVBusyCounts(ctx, groupIDs, s.o.Clock())
}
