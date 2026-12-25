package blueprint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type Item struct {
	ID             int64
	Name           string
	Description    string
	Event          string
	Enabled        bool
	DebugUntil     *time.Time
	OnFailure      string
	CurrentVersion int
	UpdatedAt      time.Time
}

type FolderView struct {
	ID         int64
	Name       string
	Enabled    bool
	IsDefault  bool
	Blueprints []Item
}

type LayoutView struct {
	Folders              []FolderView
	BlueprintCount       int
	BlueprintLimit       int
	BlueprintLimitCustom bool
	FolderCount          int
	FolderLimit          int
}

type VersionMeta struct {
	Version int
	SavedBy Actor
	SavedAt time.Time
}

type Detail struct {
	Item

	FolderID  int64
	Version   VersionMeta
	Graph     Graph
	Warnings  []Warning
	CreatedBy Actor
	CreatedAt time.Time
	TurnedOff []TurnedOff

	PendingSendNodes []string
}

type Patch struct {
	Name        *string
	Description *string
	Enabled     *bool
	Debug       *bool
	OnFailure   *string
}

func item(b store.Blueprint) Item {
	return Item{
		ID: b.ID, Name: b.Name, Description: b.Description, Event: b.Event, Enabled: b.Enabled, DebugUntil: b.DebugUntil,
		OnFailure: b.OnFailure, CurrentVersion: b.CurrentVersion, UpdatedAt: b.UpdatedAt,
	}
}

func nameTaken(err error) error {
	if errors.Is(err, store.ErrDuplicate) {
		return &OpError{Reason: ReasonNameTaken}
	}
	return err
}

const sourceRef = "src"

func firstGraph(event, sourceName string) (Graph, string, error) {
	cfg, err := json.Marshal(nodes.DefaultSourceConfig(event))
	if err != nil {
		return Graph{}, "", err
	}
	return Graph{
		Schema: GraphSchemaVersion,
		Nodes: []GraphNode{{
			ID: "source", Kind: nodes.KindEventSource, Ref: sourceRef, Name: sourceName,
			Position: Position{}, Config: cfg,
		}},
		Edges: []Edge{},
	}, string(cfg), nil
}

func encodeGraph(g Graph) (string, error) {
	if g.Nodes == nil {
		g.Nodes = []GraphNode{}
	}
	if g.Edges == nil {
		g.Edges = []Edge{}
	}
	b, err := json.Marshal(g)
	return string(b), err
}

func DecodeGraph(s string) (Graph, error) {
	var g Graph
	if err := json.Unmarshal([]byte(s), &g); err != nil {
		return Graph{}, err
	}
	if g.Schema != 1 && g.Schema != GraphSchemaVersion {
		return Graph{}, fmt.Errorf("graph schema %d not supported", g.Schema)
	}
	if g.Nodes == nil {
		g.Nodes = []GraphNode{}
	}
	if g.Edges == nil {
		g.Edges = []Edge{}
	}
	if g.Schema == 1 {
		g = upgradeGraph(g)
	}
	return g, nil
}

type CreateInput struct {
	Name, Description string
	Event, SourceName string
	Graph             *Graph
	FolderID          *int64
	OnFailure         string
}

func checkCreateInput(in CreateInput) (onFailure, sourceName string, fe []FieldError) {
	if code := ValidName(in.Name); code != "" {
		fe = append(fe, FieldError{Field: "name", Code: code})
	}
	if code := ValidDescription(in.Description); code != "" {
		fe = append(fe, FieldError{Field: "description", Code: code})
	}
	onFailure = in.OnFailure
	switch onFailure {
	case "":
		onFailure = OnFailureContinue
	case OnFailureContinue, OnFailureStop:
	default:
		fe = append(fe, FieldError{Field: "on_failure", Code: nodes.CodeUnknownValue})
	}
	sourceName = in.SourceName
	if in.Graph == nil {
		switch {
		case in.Event == "":
			fe = append(fe, FieldError{Field: "event", Code: nodes.CodeRequired})
		case !slices.Contains(nodes.EventOrder, in.Event):
			fe = append(fe, FieldError{Field: "event", Code: nodes.CodeUnknownValue})
		}
		if sourceName == "" {
			sourceName = DefaultSourceName
		} else if !nodes.ValidNodeName(sourceName) {
			fe = append(fe, FieldError{Field: "source_name", Code: nodes.CodeInvalidChars})
		}
	} else if sourceName != "" {
		fe = append(fe, FieldError{Field: "source_name", Code: nodes.CodeNotApplicable})
	}
	return onFailure, sourceName, fe
}

func (s *Service) Create(ctx context.Context, groupID, by int64, saver SaverInfo, in CreateInput) (*Detail, error) {
	onFailure, sourceName, fe := checkCreateInput(in)
	if len(fe) > 0 {
		return nil, &OpError{Reason: ReasonInvalidInput, Fields: fe}
	}

	var (
		g      Graph
		off    []TurnedOff
		warns  []Warning
		event  string
		srcCfg string
	)
	if in.Graph != nil {
		p, err := s.prepare(ctx, groupID, *in.Graph)
		if err != nil {
			return nil, err
		}
		if len(p.Validation.Errors) > 0 {
			return nil, &OpError{Reason: ReasonGraphInvalid, Fields: p.Validation.Errors}
		}
		if in.Event != "" && in.Event != p.Event {
			return nil, &OpError{Reason: ReasonInvalidInput, Fields: []FieldError{{Field: "event", Code: CodeMismatch}}}
		}
		g, off, warns, event, srcCfg = p.Graph, p.TurnedOff, p.Validation.Warnings, p.Event, p.SourceConfig
		if warns == nil {
			warns = []Warning{}
		}
	} else {
		var err error
		if g, _, err = firstGraph(in.Event, sourceName); err != nil {
			return nil, err
		}
		gs, err := s.grantsFor(ctx, groupID)
		if err != nil {
			return nil, err
		}
		g, off = TurnOff(g, gs)
		if event, srcCfg, err = sourceOf(g); err != nil {
			return nil, err
		}
	}
	doc, err := encodeGraph(g)
	if err != nil {
		return nil, err
	}
	var id int64
	err = s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		grp, err := store.LockGroupByID(ctx, tx, groupID)
		if err != nil {
			return err
		}
		folder, err := store.EnsureDefaultFolder(ctx, tx, groupID, by)
		if err != nil {
			return err
		}
		if in.FolderID != nil {
			f, err := store.GetFolder(ctx, tx, groupID, *in.FolderID)
			if errors.Is(err, store.ErrNotFound) {
				return &OpError{Reason: ReasonFolderNotFound}
			}
			if err != nil {
				return err
			}
			folder = f
		}
		limit, _, err := effectiveLimit(ctx, tx, grp)
		if err != nil {
			return err
		}
		n, err := store.CountBlueprints(ctx, tx, groupID)
		if err != nil {
			return err
		}
		if n >= int64(limit) {
			return &OpError{Reason: ReasonLimitReached, Msg: fmt.Sprintf("blueprint limit is %d", limit)}
		}
		pos, err := store.MaxPositionInFolder(ctx, tx, groupID, folder.ID)
		if err != nil {
			return err
		}
		now := s.now()
		b := store.Blueprint{
			GroupID: groupID, FolderID: folder.ID, Position: pos + 1, Name: in.Name, Description: in.Description, Event: event,
			// 带图建出来的蓝图一启用就开始处理消息，而它的LLM上游、管理员名单是刚填的，还没试跑过。
			Enabled:   in.Graph == nil,
			OnFailure: onFailure, CurrentVersion: 1, SourceConfig: srcCfg,
			CreatedBy: by, CreatedAt: now, UpdatedAt: now,
		}
		if err := store.InsertBlueprint(ctx, tx, &b); err != nil {
			return err
		}
		id = b.ID
		pendingDoc, _, err := s.pendingAfterSaveTx(ctx, tx, groupID, nil, g, saver)
		if err != nil {
			return err
		}
		return store.InsertVersion(ctx, tx, &store.BlueprintVersion{
			BlueprintID: b.ID, GroupID: groupID, Version: 1, Graph: doc, SavedBy: by, SavedAt: now,
			PendingSendNodes: pendingDoc,
		})
	})
	if err != nil {
		return nil, nameTaken(err)
	}
	d, err := s.Get(ctx, groupID, id)
	if err != nil {
		return nil, err
	}
	d.TurnedOff = off
	if in.Graph != nil {
		d.Warnings = warns
	}
	return d, nil
}

func (s *Service) Get(ctx context.Context, groupID, id int64) (*Detail, error) {
	b, err := store.GetBlueprint(ctx, s.o.DB, groupID, id)
	if err != nil {
		return nil, err
	}
	v, err := store.GetVersion(ctx, s.o.DB, groupID, id, b.CurrentVersion)
	if err != nil {
		return nil, err
	}
	g, err := DecodeGraph(v.Graph)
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
	actor, err := s.actors(ctx, b.CreatedBy, v.SavedBy)
	if err != nil {
		return nil, err
	}
	if warns == nil {
		warns = []Warning{}
	}
	pending, err := DecodePending(v.PendingSendNodes)
	if err != nil {
		return nil, err
	}
	return &Detail{
		Item:      item(*b),
		FolderID:  b.FolderID,
		Version:   VersionMeta{Version: v.Version, SavedBy: actor(v.SavedBy), SavedAt: v.SavedAt},
		Graph:     g,
		Warnings:  warns,
		CreatedBy: actor(b.CreatedBy),
		CreatedAt: b.CreatedAt,

		PendingSendNodes: pending,
	}, nil
}

func (s *Service) Update(ctx context.Context, groupID, id int64, p Patch) (*Detail, error) {
	var fe []FieldError
	if p.Name != nil {
		if code := ValidName(*p.Name); code != "" {
			fe = append(fe, FieldError{Field: "name", Code: code})
		}
	}
	if p.Description != nil {
		if code := ValidDescription(*p.Description); code != "" {
			fe = append(fe, FieldError{Field: "description", Code: code})
		}
	}
	if p.OnFailure != nil && *p.OnFailure != OnFailureContinue && *p.OnFailure != OnFailureStop {
		fe = append(fe, FieldError{Field: "on_failure", Code: nodes.CodeUnknownValue})
	}
	if len(fe) > 0 {
		return nil, &OpError{Reason: ReasonInvalidInput, Fields: fe}
	}
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.LockBlueprint(ctx, tx, groupID, id); err != nil {
			return err
		}
		now := s.now()
		cols := map[string]any{"updated_at": now}
		if p.Name != nil {
			cols["name"] = *p.Name
		}
		if p.Description != nil {
			cols["description"] = *p.Description
		}
		if p.Enabled != nil {
			cols["enabled"] = *p.Enabled
		}
		if p.OnFailure != nil {
			cols["on_failure"] = *p.OnFailure
		}
		if p.Debug != nil {
			if *p.Debug {
				cols["debug_until"] = now.Add(s.o.DebugDuration)
			} else {
				cols["debug_until"] = nil
			}
		}
		return store.UpdateBlueprintFields(ctx, tx, groupID, id, cols)
	})
	if err != nil {
		return nil, nameTaken(err)
	}
	return s.Get(ctx, groupID, id)
}

func (s *Service) Delete(ctx context.Context, groupID, id int64) error {
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return s.deleteTx(ctx, tx, groupID, id)
	})
}

func (s *Service) deleteTx(ctx context.Context, tx *gorm.DB, groupID, id int64) error {
	b, err := store.LockBlueprint(ctx, tx, groupID, id)
	if err != nil {
		return err
	}
	if err := store.MarkReplaced(ctx, tx, groupID, id, b.CurrentVersion, s.now()); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return store.DeleteBlueprint(ctx, tx, groupID, id)
}

func (s *Service) ensureDefaultFolder(ctx context.Context, groupID, by int64) error {
	fs, err := store.ListFolders(ctx, s.o.DB, groupID)
	if err != nil {
		return err
	}
	for _, f := range fs {
		if f.IsDefault != nil && *f.IsDefault {
			return nil
		}
	}
	return s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.LockGroupByID(ctx, tx, groupID); err != nil {
			return err
		}
		_, err := store.EnsureDefaultFolder(ctx, tx, groupID, by)
		return err
	})
}

func (s *Service) Layout(ctx context.Context, groupID, by int64) (*LayoutView, error) {
	if err := s.ensureDefaultFolder(ctx, groupID, by); err != nil {
		return nil, err
	}
	grp, err := store.GetGroup(ctx, s.o.DB, groupID)
	if err != nil {
		return nil, err
	}
	fs, err := store.ListFolders(ctx, s.o.DB, groupID)
	if err != nil {
		return nil, err
	}
	bs, err := store.ListBlueprints(ctx, s.o.DB, groupID)
	if err != nil {
		return nil, err
	}
	limit, custom, err := effectiveLimit(ctx, s.o.DB, grp)
	if err != nil {
		return nil, err
	}
	out := &LayoutView{
		Folders:        make([]FolderView, 0, len(fs)),
		BlueprintCount: len(bs), BlueprintLimit: limit, BlueprintLimitCustom: custom,
		FolderCount: len(fs), FolderLimit: MaxFolders,
	}
	idx := map[int64]int{}
	for _, f := range fs {
		idx[f.ID] = len(out.Folders)
		out.Folders = append(out.Folders, FolderView{
			ID: f.ID, Name: f.Name, Enabled: f.Enabled, IsDefault: f.IsDefault != nil && *f.IsDefault, Blueprints: []Item{},
		})
	}
	for _, b := range bs {
		if i, ok := idx[b.FolderID]; ok {
			out.Folders[i].Blueprints = append(out.Folders[i].Blueprints, item(b))
		}
	}
	return out, nil
}
