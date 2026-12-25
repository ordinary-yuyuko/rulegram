package blueprint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type VersionView struct {
	VersionMeta

	Graph            Graph
	PendingSendNodes []string
}

type SaveResult struct {
	Version          VersionMeta
	Warnings         []Warning
	TurnedOff        []TurnedOff
	PendingSendNodes []string
}

func DecodePending(s string) ([]string, error) {
	out := []string{}
	if s == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, fmt.Errorf("pending send nodes: %w", err)
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

func encodePending(ids []string) (string, error) {
	if ids == nil {
		ids = []string{}
	}
	b, err := json.Marshal(ids)
	return string(b), err
}

func (in SaverInfo) Saver(delegation bool) Saver {
	switch {
	case in.IsRoot || in.AdminType == store.AdminTypeOwner:
		return SaverOwner
	case delegation:
		return SaverAdminFree
	default:
		return SaverAdminHeld
	}
}

func (s *Service) pendingAfterSaveTx(ctx context.Context, tx *gorm.DB, groupID int64, prev *store.BlueprintVersion, next Graph, who SaverInfo) (string, []string, error) {
	// 群开关在事务里重读：事务外读到的（包括鉴权时看到的）可能已经被群主关了。
	grp, err := store.GetGroup(ctx, tx, groupID)
	if err != nil {
		return "", nil, err
	}
	var prevGraph *Graph
	var prevPending []string
	if prev != nil {
		g, err := DecodeGraph(prev.Graph)
		if err != nil {
			return "", nil, err
		}
		prevGraph = &g
		if prevPending, err = DecodePending(prev.PendingSendNodes); err != nil {
			return "", nil, err
		}
	}
	ids := PendingAfterSave(prevGraph, prevPending, next, who.Saver(grp.SendNodesDelegation))
	doc, err := encodePending(ids)
	return doc, ids, err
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
		src, ok := c.(*nodes.EventSourceConfig)
		if !ok {
			return "", "", fmt.Errorf("event source config parsed as %T", c)
		}
		b, err := json.Marshal(src)
		if err != nil {
			return "", "", err
		}
		return src.Event, string(b), nil
	}
	return "", "", errors.New("graph has no event source")
}

func (s *Service) Save(ctx context.Context, groupID, id, by int64, saver SaverInfo, baseVersion int, g Graph) (*SaveResult, error) {
	if _, err := store.GetBlueprint(ctx, s.o.DB, groupID, id); err != nil {
		return nil, err
	}
	p, err := s.prepare(ctx, groupID, g)
	if err != nil {
		return nil, err
	}
	if len(p.Validation.Errors) > 0 {
		return nil, &OpError{Reason: ReasonGraphInvalid, Fields: p.Validation.Errors}
	}
	warns, off, event, srcCfg := p.Validation.Warnings, p.TurnedOff, p.Event, p.SourceConfig
	doc, err := encodeGraph(p.Graph)
	if err != nil {
		return nil, err
	}
	var (
		version int
		pending []string
	)
	now := s.now()
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		b, err := store.LockBlueprint(ctx, tx, groupID, id)
		if err != nil {
			return err
		}
		if b.CurrentVersion != baseVersion {
			return &OpError{Reason: ReasonVersionConflict, Msg: fmt.Sprintf("current version is %d", b.CurrentVersion)}
		}
		prev, err := store.GetVersion(ctx, tx, groupID, id, b.CurrentVersion)
		if err != nil {
			return err
		}
		pendingDoc, ids, err := s.pendingAfterSaveTx(ctx, tx, groupID, prev, p.Graph, saver)
		if err != nil {
			return err
		}
		pending = ids
		version = b.CurrentVersion + 1
		if err := store.InsertVersion(ctx, tx, &store.BlueprintVersion{
			BlueprintID: id, GroupID: groupID, Version: version, Graph: doc, SavedBy: by, SavedAt: now,
			PendingSendNodes: pendingDoc,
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
	return &SaveResult{Version: VersionMeta{Version: version, SavedBy: actor(by), SavedAt: now}, Warnings: warns, TurnedOff: off, PendingSendNodes: pending}, nil
}

func (s *Service) EnableSendNodes(ctx context.Context, groupID, id, by int64, baseVersion int, nodeIDs []string) (*SaveResult, error) {
	var (
		version int
		pending []string
		graph   string
	)
	now := s.now()
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		b, err := store.LockBlueprint(ctx, tx, groupID, id)
		if err != nil {
			return err
		}
		if b.CurrentVersion != baseVersion {
			return &OpError{Reason: ReasonVersionConflict, Msg: fmt.Sprintf("current version is %d", b.CurrentVersion)}
		}
		cur, err := store.GetVersion(ctx, tx, groupID, id, b.CurrentVersion)
		if err != nil {
			return err
		}
		prevPending, err := DecodePending(cur.PendingSendNodes)
		if err != nil {
			return err
		}
		if len(nodeIDs) == 0 {
			return &OpError{Reason: ReasonInvalidInput, Fields: []FieldError{{Field: "node_ids", Code: nodes.CodeUnknownValue}}}
		}
		drop := map[string]bool{}
		for _, n := range nodeIDs {
			if !slices.Contains(prevPending, n) {
				return &OpError{Reason: ReasonInvalidInput, Fields: []FieldError{{Field: "node_ids", Code: nodes.CodeUnknownValue}}}
			}
			drop[n] = true
		}
		pending = []string{}
		for _, n := range prevPending {
			if !drop[n] {
				pending = append(pending, n)
			}
		}
		pendingDoc, err := encodePending(pending)
		if err != nil {
			return err
		}
		graph = cur.Graph
		version = b.CurrentVersion + 1
		if err := store.InsertVersion(ctx, tx, &store.BlueprintVersion{
			BlueprintID: id, GroupID: groupID, Version: version, Graph: cur.Graph, SavedBy: by, SavedAt: now,
			PendingSendNodes: pendingDoc,
		}); err != nil {
			return err
		}
		if err := store.MarkReplaced(ctx, tx, groupID, id, b.CurrentVersion, now); err != nil {
			return err
		}
		return store.UpdateBlueprintFields(ctx, tx, groupID, id, map[string]any{"current_version": version, "updated_at": now})
	})
	if err != nil {
		return nil, err
	}
	g, err := DecodeGraph(graph)
	if err != nil {
		return nil, err
	}
	gs, kvOff, err := s.groupState(ctx, groupID)
	if err != nil {
		return nil, err
	}
	val, err := ValidateGraph(ctx, g, groupID, s.checker(), gs, kvOff)
	if err != nil {
		return nil, err
	}
	warns := val.Warnings
	if warns == nil {
		warns = []Warning{}
	}
	actor, err := s.actors(ctx, by)
	if err != nil {
		return nil, err
	}
	return &SaveResult{Version: VersionMeta{Version: version, SavedBy: actor(by), SavedAt: now}, Warnings: warns, TurnedOff: []TurnedOff{}, PendingSendNodes: pending}, nil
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
	pending, err := DecodePending(v.PendingSendNodes)
	if err != nil {
		return nil, err
	}
	return &VersionView{Version: v.Version, SavedBy: actor(v.SavedBy), SavedAt: v.SavedAt, Graph: g, PendingSendNodes: pending}, nil
}

func (s *Service) VersionGraph(ctx context.Context, groupID, versionID int64) (Graph, error) {
	v, err := store.GetVersionByID(ctx, s.o.DB, groupID, versionID)
	if err != nil {
		return Graph{}, err
	}
	return DecodeGraph(v.Graph)
}
