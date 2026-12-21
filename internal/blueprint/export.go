package blueprint

import (
	"context"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

const (
	FileFormat  = "rulegram.blueprints"
	FileVersion = 1
)

type File struct {
	Format     string
	Version    int
	Folder     *FileFolder
	Blueprints []FileItem
}

type FileFolder struct {
	Name string
}

type FileItem struct {
	Name        string
	Description string
	OnFailure   string
	Graph       Graph
}

type exporter struct {
	s         *Service
	groupID   int64
	protocols map[llmupstreams.LLMUpstreamRef]string
}

func (s *Service) newExporter(groupID int64) *exporter {
	return &exporter{s: s, groupID: groupID, protocols: map[llmupstreams.LLMUpstreamRef]string{}}
}

func (e *exporter) protocol(ctx context.Context, ref llmupstreams.LLMUpstreamRef) (string, error) {
	if p, ok := e.protocols[ref]; ok {
		return p, nil
	}
	p := ""
	if chk := e.s.checker(); chk != nil {
		c, err := chk.Check(ctx, e.groupID, ref, llmupstreams.ModelChoice{})
		if err != nil {
			return "", err
		}
		if c.Found {
			p = c.Protocol
		}
	}
	e.protocols[ref] = p
	return p, nil
}

type exportRow struct {
	b     store.Blueprint
	graph string
}

func loadRow(ctx context.Context, db *gorm.DB, groupID int64, b store.Blueprint) (exportRow, error) {
	v, err := store.GetVersion(ctx, db, groupID, b.ID, b.CurrentVersion)
	if err != nil {
		return exportRow{}, err
	}
	return exportRow{b: b, graph: v.Graph}, nil
}

func (e *exporter) item(ctx context.Context, r exportRow) (FileItem, error) {
	g, err := DecodeGraph(r.graph)
	if err != nil {
		return FileItem{}, err
	}
	out := g
	out.Nodes = make([]GraphNode, len(g.Nodes))
	for i, n := range g.Nodes {
		protocol := ""
		if n.Kind == nodes.KindDecision {
			if ref, ok := nodes.DecisionUpstream(n.Config); ok {
				if protocol, err = e.protocol(ctx, ref); err != nil {
					return FileItem{}, err
				}
			}
		}
		cfg, err := nodes.ExportConfig(n.Kind, n.Config)
		if err != nil {
			return FileItem{}, err
		}
		if protocol != "" {
			if cfg, err = nodes.WithDecisionProtocol(cfg, protocol); err != nil {
				return FileItem{}, err
			}
		}
		n.Config = cfg
		out.Nodes[i] = n
	}
	return FileItem{Name: r.b.Name, Description: r.b.Description, OnFailure: r.b.OnFailure, Graph: out}, nil
}

func (s *Service) Export(ctx context.Context, groupID, blueprintID int64) (*File, error) {
	b, err := store.GetBlueprint(ctx, s.o.DB, groupID, blueprintID)
	if err != nil {
		return nil, err
	}
	r, err := loadRow(ctx, s.o.DB, groupID, *b)
	if err != nil {
		return nil, err
	}
	it, err := s.newExporter(groupID).item(ctx, r)
	if err != nil {
		return nil, err
	}
	return &File{Format: FileFormat, Version: FileVersion, Blueprints: []FileItem{it}}, nil
}

func (s *Service) ExportFolder(ctx context.Context, groupID, folderID int64) (*File, error) {
	var name string
	var rows []exportRow
	err := s.o.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		f, err := store.GetFolder(ctx, tx, groupID, folderID)
		if err != nil {
			return err
		}
		name = f.Name
		bs, err := store.ListBlueprints(ctx, tx, groupID)
		if err != nil {
			return err
		}
		for _, b := range bs {
			if b.FolderID != f.ID {
				continue
			}
			r, err := loadRow(ctx, tx, groupID, b)
			if err != nil {
				return err
			}
			rows = append(rows, r)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, &OpError{Reason: ReasonFolderEmpty}
	}
	e := s.newExporter(groupID)
	file := &File{Format: FileFormat, Version: FileVersion, Folder: &FileFolder{Name: name}, Blueprints: make([]FileItem, len(rows))}
	for i, r := range rows {
		if file.Blueprints[i], err = e.item(ctx, r); err != nil {
			return nil, err
		}
	}
	return file, nil
}
