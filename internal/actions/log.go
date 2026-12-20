package actions

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type detail struct {
	Effective   string `json:"effective,omitempty"`
	Seconds     *int   `json:"seconds,omitempty"`
	ServiceKind string `json:"service_kind,omitempty"`
	DeleteAfter int    `json:"delete_after,omitempty"`
	Merged      int    `json:"merged,omitempty"`
	Raw         string `json:"raw,omitempty"`
}

func strPtr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func buildLog(req Request, res Result, at time.Time) store.ActionLog {
	l := store.ActionLog{CreatedAt: at}
	l.GroupID = req.Group.ID
	l.Source = req.Source.Kind
	if l.Source == "" {
		l.Source = store.ActionSourceBlueprint
	}
	if l.Source == store.ActionSourceBlueprint {
		id, ver := req.Source.BlueprintID, req.Source.Version
		l.BlueprintID, l.Version = &id, &ver
		l.BlueprintName = strPtr(req.Source.BlueprintName)
		l.NodeID = strPtr(req.Source.NodeID)
		l.NodeName = strPtr(req.Source.NodeName)
		l.TaskID = strPtr(req.Source.TaskID)
	}
	l.Action = req.Action
	switch req.Action {
	case ActionKick, ActionBan, ActionMute, ActionApproveJoinRequest, ActionDeclineJoinRequest:
		if req.Target != nil {
			id := req.Target.ID
			l.TargetTgID = &id
			l.TargetName = strPtr(req.Target.Name)
		}
	}
	switch req.Action {
	case ActionDeleteMessage, ActionDeleteServiceMessage, ActionDeleteSentMessage:
		m := int64(req.MessageID)
		l.TgMessageID = &m
	case ActionSendMessage:
		if res.SentMessageID != 0 {
			m := int64(res.SentMessageID)
			l.TgMessageID = &m
		}
	}
	l.Result = res.Result
	l.Reason = strPtr(res.Reason)
	l.Permission = IsPermission(res.Reason)
	d := detail{Effective: res.Effective, ServiceKind: req.Source.ServiceKind, Raw: res.Raw}
	if req.Action == ActionMute {
		sec := req.Seconds
		d.Seconds = &sec
	}
	if req.Action == ActionSendMessage && req.Message != nil {
		d.DeleteAfter = req.Message.DeleteAfter
	}
	b, _ := json.Marshal(d)
	l.Detail = string(b)
	return l
}

func (s *Service) writeLog(ctx context.Context, req Request, res Result) {
	l := buildLog(req, res, s.o.Clock().UTC())
	// A failed log write does not change the result: the action has already been done on Telegram,
	// so it must not be reported as failed just because the log row is missing.
	if err := store.InsertActionLog(context.WithoutCancel(ctx), s.o.DB, &l); err != nil {
		s.o.Log.Error("write action log failed", "group_id", req.Group.ID, "action", req.Action, "result", res.Result, "err", err)
	}
}
