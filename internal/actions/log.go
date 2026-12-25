package actions

import (
	"context"
	"encoding/json"
	"time"

	"github.com/madousho-ai/madoumaki/internal/store"
)

type detail struct {
	Effective   string `json:"effective,omitempty"`
	Seconds     *int   `json:"seconds,omitempty"`
	ServiceKind string `json:"service_kind,omitempty"`
	DeleteAfter int    `json:"delete_after,omitempty"`
	Merged      int    `json:"merged,omitempty"`
	Raw         string `json:"raw,omitempty"`
	Attempts    int    `json:"attempts,omitempty"`
}

func strPtr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func buildLog(req Request, res Result, rc *RecipientResult, at time.Time) store.ActionLog {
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
	if req.BotID != 0 {
		id := req.BotID
		l.BotID = &id
	}
	if req.OwnerTgID != 0 {
		o := req.OwnerTgID
		l.BotOwnerTgID = &o
	}
	l.Action = req.Action
	switch req.Action {
	case ActionKick, ActionBan, ActionMute, ActionApproveJoinRequest, ActionDeclineJoinRequest:
		if req.Target != nil {
			id := req.Target.ID
			l.TargetTgID = &id
			l.TargetName = strPtr(req.Target.Name)
		}
	case ActionDMAdmins:
		if rc != nil {
			id := rc.TgID
			l.TargetTgID = &id
			l.TargetName = strPtr(rc.Name)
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
	d := detail{Effective: res.Effective, ServiceKind: req.Source.ServiceKind, Raw: res.Raw}
	attempts := len(res.Attempts)
	if rc != nil {
		l.Result, l.Reason, d.Raw, d.Merged = rc.Result, strPtr(rc.Reason), rc.Raw, rc.Merged
		attempts = len(rc.Attempts)
	}
	if attempts > 1 {
		d.Attempts = attempts
	}
	l.Permission = l.Reason != nil && IsPermission(*l.Reason)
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

func (s *Service) writeLog(ctx context.Context, req Request, res Result, rc *RecipientResult) {
	l := buildLog(req, res, rc, s.o.Clock().UTC())
	// A failed log write does not change the result: the action has already been done on Telegram,
	// so it must not be reported as failed just because the log row is missing.
	if err := store.InsertActionLog(context.WithoutCancel(ctx), s.o.DB, &l); err != nil {
		s.o.Log.ErrorContext(ctx, "write action log failed", "group_id", req.Group.ID, "action", req.Action, "result", res.Result, "err", err)
	}
}

type LogTarget struct {
	ID   int64
	Name string
}

type LogItem struct {
	ID            int64
	CreatedAt     time.Time
	Source        string
	BlueprintID   *int64
	BlueprintName *string
	Version       *int
	NodeID        *string
	NodeName      *string
	ServiceKind   *string
	Action        string
	Effective     *string
	Target        *LogTarget
	MessageID     *int64
	Seconds       *int
	DeleteAfter   *int
	Merged        *int
	Result        string
	Reason        *string
	Permission    bool
	Raw           *string
	RecordID      *int64
	BotID         *int64
	BotOwnerTgID  *int64
}

type LogFilter = store.ActionLogFilter

type PermissionFailure = store.PermissionFailure

func intPtr(v int) *int {
	if v == 0 {
		return nil
	}
	return &v
}

func toItem(l store.ActionLog) LogItem {
	it := LogItem{ID: l.ID, CreatedAt: l.CreatedAt, Source: l.Source, BlueprintID: l.BlueprintID, BlueprintName: l.BlueprintName,
		Version: l.Version, NodeID: l.NodeID, NodeName: l.NodeName, Action: l.Action, MessageID: l.TgMessageID,
		Result: l.Result, Reason: l.Reason, Permission: l.Permission, BotID: l.BotID, BotOwnerTgID: l.BotOwnerTgID}
	if l.TargetTgID != nil {
		it.Target = &LogTarget{ID: *l.TargetTgID}
		if l.TargetName != nil {
			it.Target.Name = *l.TargetName
		}
	}
	var d detail
	_ = json.Unmarshal([]byte(l.Detail), &d)
	it.Effective, it.ServiceKind, it.Raw = strPtr(d.Effective), strPtr(d.ServiceKind), strPtr(d.Raw)
	it.Seconds, it.DeleteAfter, it.Merged = d.Seconds, intPtr(d.DeleteAfter), intPtr(d.Merged)
	return it
}

func (s *Service) List(ctx context.Context, groupID int64, f LogFilter, offset, limit int) ([]LogItem, int64, error) {
	rows, total, err := store.ListActionLogs(ctx, s.o.DB, groupID, f, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	var tasks []string
	seen := map[string]bool{}
	for _, r := range rows {
		if r.TaskID != nil && !seen[*r.TaskID] {
			seen[*r.TaskID] = true
			tasks = append(tasks, *r.TaskID)
		}
	}
	refs, err := store.RecordsByTasks(ctx, s.o.DB, groupID, tasks)
	if err != nil {
		return nil, 0, err
	}
	type key struct {
		task string
		bp   int64
	}
	byKey := make(map[key]int64, len(refs))
	for _, r := range refs {
		byKey[key{r.TaskID, r.BlueprintID}] = r.ID
	}
	items := make([]LogItem, len(rows))
	for i, r := range rows {
		items[i] = toItem(r)
		if r.TaskID != nil && r.BlueprintID != nil {
			if id, ok := byKey[key{*r.TaskID, *r.BlueprintID}]; ok {
				items[i].RecordID = &id
			}
		}
	}
	return items, total, nil
}

func (s *Service) PermissionFailures(ctx context.Context, groupID int64) ([]PermissionFailure, error) {
	out, err := store.PermissionFailures(ctx, s.o.DB, groupID, s.o.Clock().UTC().Add(-24*time.Hour))
	if out == nil && err == nil {
		out = []PermissionFailure{}
	}
	return out, err
}
