package blueprint

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/nodes"
)

type Candidate struct {
	BlueprintID  int64
	SourceConfig nodes.EventSourceConfig
}

func Candidates(ctx context.Context, db *gorm.DB, groupID int64, event string) ([]Candidate, error) {
	var rows []struct {
		ID           int64
		SourceConfig string
	}
	err := db.WithContext(ctx).Table("blueprints").
		Select("blueprints.id, blueprints.source_config").
		Joins("JOIN blueprint_folders ON blueprint_folders.id = blueprints.folder_id").
		Where("blueprints.group_id = ? AND blueprints.event = ? AND blueprints.enabled = ? AND blueprint_folders.enabled = ?", groupID, event, true, true).
		Order("blueprint_folders.position, blueprints.position, blueprints.id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	kind, _ := nodes.Get(nodes.KindEventSource)
	out := make([]Candidate, 0, len(rows))
	for _, r := range rows {
		c, errs := kind.ParseConfig(json.RawMessage(r.SourceConfig), nil)
		if len(errs) > 0 {
			return nil, fmt.Errorf("blueprint %d: bad source_config: %v", r.ID, errs)
		}
		sc, ok := c.(*nodes.EventSourceConfig)
		if !ok {
			return nil, fmt.Errorf("blueprint %d: source_config parsed as %T", r.ID, c)
		}
		out = append(out, Candidate{BlueprintID: r.ID, SourceConfig: *sc})
	}
	return out, nil
}

func Excluded(src nodes.EventSourceConfig, f nodes.Facts, edited bool) bool {
	if src.Event == nodes.EventJoinRequest {
		return false
	}
	if src.Event == nodes.EventMemberJoin {
		j := f.Join
		if j == nil {
			return false
		}
		return src.Exclude.Bots && j.MemberIsBot || src.Exclude.AddedByAdmins && j.AddedByAdmin
	}
	if edited && !src.Edits {
		return true
	}
	m := f.Message
	if m == nil {
		return false
	}
	return src.Exclude.Admins && m.SenderIsAdmin ||
		src.Exclude.Bots && m.SenderIsBot ||
		src.Exclude.ChannelForwards && m.AutomaticForward
}
