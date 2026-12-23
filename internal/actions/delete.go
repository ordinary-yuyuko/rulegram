package actions

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/madousho-ai/rulegram/internal/queue"
	"github.com/madousho-ai/rulegram/internal/store"
)

func (s *Service) HandleDelete(ctx context.Context, t queue.Task) {
	var p queue.DeletePayload
	if err := json.Unmarshal(t.Payload, &p); err != nil {
		s.o.Log.Error("decode delete payload failed", "task_id", t.ID, "err", err)
		return
	}
	if p.BotID == 0 {
		s.o.Log.Debug("drop delete task: no bot", "task_id", t.ID, "group_id", p.GroupID)
		return
	}
	g, err := store.GetGroup(ctx, s.o.DB, p.GroupID)
	if errors.Is(err, store.ErrNotFound) {
		s.o.Log.Debug("drop delete task: group gone", "task_id", t.ID, "group_id", p.GroupID)
		return
	}
	if err != nil {
		s.o.Log.Error("read group for delete task failed", "task_id", t.ID, "group_id", p.GroupID, "err", err)
		return
	}
	st, err := s.o.Groups.ServiceState(ctx, g)
	if err != nil {
		s.o.Log.Error("check group serving for delete task failed", "task_id", t.ID, "group_id", p.GroupID, "err", err)
		return
	}
	if !st.Serving || st.BotID != p.BotID || st.Epoch != p.Epoch {
		s.o.Log.Debug("drop delete task: group not serving with this bot", "task_id", t.ID, "group_id", p.GroupID)
		return
	}
	src := Source{Kind: store.ActionSourceGroupSetting, ServiceKind: p.ServiceKind}
	if b := p.Blueprint; b != nil {
		src = Source{Kind: store.ActionSourceBlueprint, BlueprintID: b.ID, BlueprintName: b.Name, Version: b.Version,
			NodeID: b.NodeID, NodeName: b.NodeName, TaskID: b.TaskID}
	}
	s.Do(ctx, Request{
		Action:    p.Action,
		Group:     GroupInfo{ID: g.ID, ChatID: g.ChatID, Type: g.Type, Title: g.Title, MuteChannelAsBan: g.MuteChannelAsBan},
		BotID:     p.BotID,
		Epoch:     p.Epoch,
		Source:    src,
		MessageID: p.MessageID,
	})
}
