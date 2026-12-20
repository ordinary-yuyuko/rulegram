package blueprint

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type VersionView struct {
	VersionMeta
	Graph Graph
}

type SaveResult struct {
	Version   VersionMeta
	Warnings  []Warning
	TurnedOff []TurnedOff
}

func sourceOf(g Graph) (event, cfg string, err error) {
	kind, _ := nodes.Get(nodes.KindEventSource)
	for _, n := range g.Nodes {
		if n.Kind != nodes.KindEventSource {
			continue
		}
		c, errs := kind.ParseConfig(n.Config, nil)
		if len(errs) > 0 {
			return "", "", fmt.Errorf("event source config: %v", errs)
		}
		src := c.(*nodes.EventSourceConfig)
		b, err := json.Marshal(src)
		if err != nil {
			return "", "", err
		}
		return src.Event, string(b), nil
	}
	return "", "", fmt.Errorf("graph has no event source")
}

func (s *Service) Save(ctx context.Context, groupID, id, by int64, baseVersion int, g Graph) (*SaveResult, error) {
	if _, err := store.GetBlueprint(ctx, s.o.DB, groupID, id); err != nil {
		return nil, err
	}
	gs, err := s.grantsFor(ctx, groupID)
	if err != nil {
		return nil, err
	}
	g, off := TurnOff(g, gs)
	val, err := ValidateGraph(ctx, g, groupID, s.checker(), gs)
	if err != nil {
		return nil, err
	}
	errs, warns := val.Errors, val.Warnings
	if len(errs) > 0 {
		return nil, &OpError{Reason: ReasonGraphInvalid, Fields: errs}
	}
	event, srcCfg, err := sourceOf(g)
	if err != nil {
		return nil, err
	}
	doc, err := encodeGraph(g)
	if err != nil {
		return nil, err
	}
	var version int
	now := s.now()
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		b, err := store.LockBlueprint(ctx, tx, groupID, id)
		if err != nil {
			return err
		}
		if b.CurrentVersion != baseVersion {
			return &OpError{Reason: ReasonVersionConflict, Msg: fmt.Sprintf("current version is %d", b.CurrentVersion)}
		}
		version = b.CurrentVersion + 1
		if err := store.InsertVersion(ctx, tx, &store.BlueprintVersion{
			BlueprintID: id, GroupID: groupID, Version: version, Graph: doc, SavedBy: by, SavedAt: now,
		}); err != nil {
			return err
		}
		if err := store.MarkReplaced(ctx, tx, groupID, id, b.CurrentVersion, now); err != nil {
			return err
		}
		return store.UpdateBlueprintFields(ctx, tx, groupID, id, map[string]any{
			"current_version": version, "event": event, "source_config": srcCfg, "updated_at": now,
		})
	})
	if err != nil {
		return nil, err
	}
	actor, err := s.actors(ctx, by)
	if err != nil {
		return nil, err
	}
	if warns == nil {
		warns = []Warning{}
	}
	return &SaveResult{Version: VersionMeta{Version: version, SavedBy: actor(by), SavedAt: now}, Warnings: warns, TurnedOff: off}, nil
}

func (s *Service) ListVersions(ctx context.Context, groupID, id int64, beforeVersion, limit int) ([]VersionMeta, error) {
	if _, err := store.GetBlueprint(ctx, s.o.DB, groupID, id); err != nil {
		return nil, err
	}
	vs, err := store.ListVersions(ctx, s.o.DB, groupID, id, beforeVersion, limit)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(vs))
	for _, v := range vs {
		ids = append(ids, v.SavedBy)
	}
	actor, err := s.actors(ctx, ids...)
	if err != nil {
		return nil, err
	}
	out := make([]VersionMeta, 0, len(vs))
	for _, v := range vs {
		out = append(out, VersionMeta{Version: v.Version, SavedBy: actor(v.SavedBy), SavedAt: v.SavedAt})
	}
	return out, nil
}

func (s *Service) GetVersion(ctx context.Context, groupID, id int64, version int) (*VersionView, error) {
	if _, err := store.GetBlueprint(ctx, s.o.DB, groupID, id); err != nil {
		return nil, err
	}
	v, err := store.GetVersion(ctx, s.o.DB, groupID, id, version)
	if err != nil {
		return nil, err
	}
	g, err := DecodeGraph(v.Graph)
	if err != nil {
		return nil, err
	}
	actor, err := s.actors(ctx, v.SavedBy)
	if err != nil {
		return nil, err
	}
	return &VersionView{VersionMeta: VersionMeta{Version: v.Version, SavedBy: actor(v.SavedBy), SavedAt: v.SavedAt}, Graph: g}, nil
}

func (s *Service) VersionGraph(ctx context.Context, groupID, versionID int64) (Graph, error) {
	v, err := store.GetVersionByID(ctx, s.o.DB, groupID, versionID)
	if err != nil {
		return Graph{}, err
	}
	return DecodeGraph(v.Graph)
}
