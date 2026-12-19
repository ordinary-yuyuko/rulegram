package runner

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/ordinary-yuyuko/rulegram/internal/llmupstreams"
	"github.com/ordinary-yuyuko/rulegram/internal/material"
	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
	"github.com/ordinary-yuyuko/rulegram/internal/profiles"
	"github.com/ordinary-yuyuko/rulegram/internal/records"
)

type env struct {
	r        *Runner
	snap     material.Snapshot
	src      nodes.EventSourceConfig
	taskID   string
	groupID  int64
	outputs  map[string]nodes.StepOutput
	profile  *nodes.ProfileLookup
	profiles []records.ProfileUse
	stopped  bool
}

var _ nodes.Env = (*env)(nil)

func (e *env) Snapshot() material.Snapshot { return e.snap }
func (e *env) TaskID() string              { return e.taskID }
func (e *env) GroupID() int64              { return e.groupID }
func (e *env) StopFolder()                 { e.stopped = true }

func (e *env) Output(nodeID string) (nodes.StepOutput, bool) {
	o, ok := e.outputs[nodeID]
	return o, ok
}

func (e *env) Invoke(ctx context.Context, req llmupstreams.InvokeRequest) (llmupstreams.InvokeResult, error) {
	return e.r.o.LLMUpstreams.Invoke(ctx, req)
}

func (e *env) SenderProfile(ctx context.Context) nodes.ProfileLookup {
	if !e.src.SenderProfile {
		return nodes.ProfileLookup{Status: nodes.ProfileSkipped}
	}
	if e.profile != nil {
		return *e.profile
	}
	p := e.lookup(ctx)
	e.profile = &p
	return p
}

func (e *env) lookup(ctx context.Context) nodes.ProfileLookup {
	var target int64
	switch {
	case e.snap.Join != nil:
		target = e.snap.Join.Member.ID
	default:
		p, c := e.snap.Sender()
		switch {
		case c != nil:
			target = c.ID
		case p != nil:
			target = p.ID
		default:
			return nodes.ProfileLookup{Status: profiles.StatusFailed}
		}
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
