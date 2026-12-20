package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/ordinary-yuyuko/rulegram/internal/actions"
	"github.com/ordinary-yuyuko/rulegram/internal/blueprint"

	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/profiles"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type taskState struct {
	deleted map[int]bool
}

func newTaskState() *taskState { return &taskState{deleted: map[int]bool{}} }

type env struct {
	r        *Runner
	snap     material.Snapshot
	src      nodes.EventSourceConfig
	taskID   string
	groupID  int64
	looked   map[int64]nodes.ProfileLookup
	profiles []records.ProfileUse
	stopped  bool
	group    *store.Group
	task     *taskState
	tr       *records.Trace
	node     *blueprint.GraphNode
	admins   []nodes.Admin
	adminsOK bool
}

var _ nodes.Env = (*env)(nil)

func (e *env) Snapshot() material.Snapshot { return e.snap }
func (e *env) TaskID() string              { return e.taskID }
func (e *env) GroupID() int64              { return e.groupID }
func (e *env) StopFolder()                 { e.stopped = true }

func (e *env) Group() nodes.GroupInfo {
	return nodes.GroupInfo{ID: e.group.ID, ChatID: e.group.ChatID, Type: e.group.Type, Title: e.group.Title}
}

func (e *env) Deleted(messageID int) bool { return e.task.deleted[messageID] }

func (e *env) RecordURL() string {
	if len(e.tr.Records) == 0 {
		return ""
	}
	return fmt.Sprintf("%s/groups/%d/records/by-trace/%s", strings.TrimRight(e.r.o.PublicURL, "/"), e.group.ID, e.tr.ID)
}

func (e *env) Act(ctx context.Context, req actions.Request) actions.Result {
	g := e.group
	req.Group = actions.GroupInfo{ID: g.ID, ChatID: g.ChatID, Type: g.Type, Title: g.Title, MuteChannelAsBan: g.MuteChannelAsBan}
	req.Source = actions.Source{Kind: store.ActionSourceBlueprint, BlueprintID: e.tr.BlueprintID, BlueprintName: e.tr.BlueprintName,
		Version: e.tr.Version, TaskID: e.tr.TaskID}
	if e.node != nil {
		req.Source.NodeID, req.Source.NodeName = e.node.ID, e.node.Name
	}
	if e.r.o.Actions == nil {
		return actions.Result{Result: actions.ResultFailed, Reason: ReasonInternal}
	}
	res := e.r.o.Actions.Do(ctx, req)
	if req.Action == actions.ActionDeleteMessage && res.Result == actions.ResultOK {
		e.task.deleted[req.MessageID] = true
	}
	return res
}

func (e *env) Admins(ctx context.Context) ([]nodes.Admin, error) {
	if e.adminsOK {
		return e.admins, nil
	}
	rows, err := store.ListGroupAdminsWithLanguage(ctx, e.r.o.DB, e.group.ID)
	if err != nil {
		return nil, err
	}
	out := make([]nodes.Admin, 0, len(rows))
	for _, a := range rows {
		ad := nodes.Admin{TgID: a.TelegramID, Name: a.DisplayName, Type: a.AdminType}
		if a.Username != nil {
			ad.Username = *a.Username
		}
		if a.LanguageCode != nil {
			ad.Language = *a.LanguageCode
		}
		out = append(out, ad)
	}
	e.admins, e.adminsOK = out, true
	return out, nil
}

func (e *env) Invoke(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	return e.r.o.LLMUpstreams.Invoke(ctx, req)
}

func (e *env) Profile(ctx context.Context, target int64) nodes.ProfileLookup {
	if !e.src.SenderProfile {
		return nodes.ProfileLookup{Status: nodes.ProfileSkipped}
	}
	if p, ok := e.looked[target]; ok {
		return p
	}
	p := e.lookup(ctx, target)
	e.looked[target] = p
	return p
}

func (e *env) lookup(ctx context.Context, target int64) nodes.ProfileLookup {
	if target == 0 {
		return nodes.ProfileLookup{Status: profiles.StatusFailed}
	}
	if e.r.o.Profiles == nil {
		return nodes.ProfileLookup{Status: profiles.StatusFailed}
	}
	t := strconv.FormatInt(target, 10)
	res := e.r.o.Profiles.Get(ctx, profiles.KindSender, t)
	out := nodes.ProfileLookup{Status: res.Status, FromCache: res.FromCache, FetchedAt: res.FetchedAt}
	if res.Status == profiles.StatusOK && len(res.Data) > 0 {
		var mp material.Profile
		if err := json.Unmarshal(res.Data, &mp); err != nil {
			out.Status = profiles.StatusFailed
		} else {
			out.Data = &mp
		}
	}
	src := records.SourceFetched
	if res.FromCache {
		src = records.SourceCache
	}
	e.profiles = append(e.profiles, records.ProfileUse{
		Kind: string(profiles.KindSender), Target: t, Source: src, FetchedAt: res.FetchedAt.UTC(), Status: out.Status,
	})
	return out
}
