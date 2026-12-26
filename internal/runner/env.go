package runner

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/madousho-ai/madoumaki/internal/imaging"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/groupkv"

	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/nodes"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type taskState struct {
	botID      int64
	epoch      int64
	ownerTgID  int64
	botChanged bool
	deleted    map[int]bool
	session    *enrich.Session
	grants     grants.Set
	exec       *execution
	overlay    *groupkv.Overlay
}

func newTaskState() *taskState { return &taskState{deleted: map[int]bool{}} }

type env struct {
	r        *Runner
	snap     material.Snapshot
	src      nodes.EventSourceConfig
	taskID   string
	groupID  int64
	profiles []records.ProfileUse
	stopped  bool
	group    *store.Group
	task     *taskState
	tr       *records.Trace
	node     *blueprint.GraphNode
	admins   []nodes.Admin
	adminsOK bool
	pngs     map[string]*imaging.Image
	pooled   map[string]bool
	dry      bool
	runAt    int64
}

var _ nodes.Env = (*env)(nil)

func (e *env) startEnrichment() {
	state := func(on, granted bool) string {
		switch {
		case !on:
			return records.EnrichmentOff
		case !granted:
			return records.EnrichmentNotGranted
		}
		return records.EnrichmentOn
	}
	g := e.task.grants
	e.tr.Enrichment = &records.Enrichment{
		References:      state(e.src.References, g.References),
		PublicPages:     state(e.src.PublicPages, g.PublicPages),
		Images:          state(e.src.Images, g.Images),
		PersonalChannel: state(e.src.PersonalChannel, g.PersonalChannel),
	}
}

func (e *env) startImageStorage(g *blueprint.Graph) {
	is := &records.ImageStorage{Wanted: records.ImageStorageMetadata, Actual: records.ImageStorageMetadata}
	for _, n := range g.Nodes {
		if n.Kind != nodes.KindRecordSink {
			continue
		}
		k, _ := nodes.Get(nodes.KindRecordSink)
		c, errs := k.ParseConfig(n.Config, nil)
		if rc, ok := c.(*nodes.RecordSinkConfig); ok && len(errs) == 0 && rc.ImageStorage == nodes.ImageStorageStored {
			is.Wanted = records.ImageStorageStored
			if e.task.grants.ImageStorage {
				is.Actual = records.ImageStorageStored
			} else {
				is.Downgraded = true
			}
		}
		break
	}
	e.tr.ImageStorage = is
}

func (e *env) on(it grants.Item) bool {
	en := e.tr.Enrichment
	if en == nil {
		return false
	}
	switch it {
	case grants.References:
		return en.References == records.EnrichmentOn
	case grants.PublicPages:
		return en.PublicPages == records.EnrichmentOn
	case grants.Images:
		return en.Images == records.EnrichmentOn
	case grants.PersonalChannel:
		return en.PersonalChannel == records.EnrichmentOn
	case grants.ImageStorage:
		return false
	}
	return false
}

func (e *env) Snapshot() material.Snapshot { return e.snap }
func (e *env) TaskID() string              { return e.taskID }
func (e *env) GroupID() int64              { return e.groupID }

func (e *env) StopFolder() {
	if !e.dry {
		e.stopped = true
	}
}

func (e *env) Group() nodes.GroupInfo {
	return nodes.GroupInfo{ID: e.group.ID, ChatID: e.group.ChatID, Type: e.group.Type, Title: e.group.Title}
}

func (e *env) Deleted(messageID int) bool { return e.task.deleted[messageID] }

func (e *env) KV(ctx context.Context, req nodes.KVRequest) (nodes.KVOutcome, error) {
	svc := e.r.o.GroupKV
	if svc == nil {
		return nodes.KVOutcome{}, errors.New("runner: no group kv service")
	}
	if e.dry {
		return e.kvDry(ctx, svc, req)
	}
	eff, err := svc.Cached(ctx, e.group.ID)
	if err != nil {
		return nodes.KVOutcome{}, &groupkv.Error{Reason: groupkv.ReasonStorage}
	}
	if eff.Disabled {
		return nodes.KVOutcome{}, &groupkv.Error{Reason: groupkv.ReasonDisabled}
	}
	var waited time.Duration
	if eff.Rate != groupkv.Unlimited {
		leave, ok := e.r.admit(e.group.ID)
		if !ok {
			return nodes.KVOutcome{}, &groupkv.Error{Reason: groupkv.ReasonBusy}
		}
		defer leave()
		t, err := svc.Take(ctx, e.group.ID, req.MaxWait)
		if err != nil {
			return nodes.KVOutcome{}, err
		}
		if !t.Free && t.Wait > 0 {
			start := e.r.now()
			err := e.r.park(ctx, e.task.exec, func(ctx context.Context) error {
				defer leave()
				return svc.Await(ctx, t)
			})
			waited = e.r.now().Sub(start)
			if err != nil {
				return nodes.KVOutcome{Waited: waited}, err
			}
		}
		leave()
	}
	res, err := svc.Exec(ctx, groupkv.Request{GroupID: e.group.ID, Cmd: req.Cmd, Args: req.Args})
	if err != nil {
		return nodes.KVOutcome{Waited: waited}, err
	}
	return nodes.KVOutcome{Result: res, Waited: waited}, nil
}

func (e *env) kvDry(ctx context.Context, svc *groupkv.Service, req nodes.KVRequest) (nodes.KVOutcome, error) {
	eff, err := svc.Effective(ctx, e.group.ID)
	if err != nil {
		return nodes.KVOutcome{}, &groupkv.Error{Reason: groupkv.ReasonStorage}
	}
	if eff.Disabled {
		return nodes.KVOutcome{}, &groupkv.Error{Reason: groupkv.ReasonDisabled}
	}
	if e.task.overlay == nil {
		e.task.overlay = groupkv.NewOverlay()
	}
	res, err := svc.ExecOverlay(ctx, e.task.overlay, groupkv.Request{GroupID: e.group.ID, Cmd: req.Cmd, Args: req.Args})
	if err != nil {
		return nodes.KVOutcome{}, err
	}
	return nodes.KVOutcome{Result: res, DryRun: req.Cmd.Write}, nil
}

func (e *env) RunAt() int64 { return e.runAt }

func (e *env) RecordURL() string {
	if e.tr.Recorded == nil {
		return ""
	}
	return fmt.Sprintf("%s/groups/%d/records/by-trace/%s", strings.TrimRight(e.r.o.PublicURL, "/"), e.group.ID, e.tr.ID)
}

func (e *env) Act(ctx context.Context, req actions.Request) actions.Result {
	g := e.group
	req.Group = actions.GroupInfo{ID: g.ID, ChatID: g.ChatID, Type: g.Type, Title: g.Title, MuteChannelAsBan: g.MuteChannelAsBan}
	req.BotID, req.Epoch, req.OwnerTgID = e.task.botID, e.task.epoch, e.task.ownerTgID
	req.Source = actions.Source{Kind: store.ActionSourceBlueprint, BlueprintID: e.tr.BlueprintID, BlueprintName: e.tr.BlueprintName,
		Version: e.tr.Version, TaskID: e.tr.TaskID}
	if e.node != nil {
		req.Source.NodeID, req.Source.NodeName = e.node.ID, e.node.Name
	}
	if e.dry {
		if e.r.o.Plan == nil {
			return actions.Result{Result: actions.ResultFailed, Reason: ReasonInternal}
		}
		res := e.r.o.Plan.Plan(ctx, req)
		if req.Action == actions.ActionDeleteMessage && res.Result != actions.ResultFailed {
			e.task.deleted[req.MessageID] = true
		}
		return res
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
	switch {
	case e.dry:
		req.Source = llmupstreams.SourceDryRun
	case req.Source == "":
		req.Source = llmupstreams.SourceBlueprint
	}
	return e.r.o.LLMUpstreams.Invoke(ctx, req)
}

func (e *env) Profile(ctx context.Context, target int64) nodes.ProfileLookup {
	if !e.src.SenderProfile {
		return nodes.ProfileLookup{Status: nodes.ProfileSkipped}
	}
	if e.task.session == nil {
		return nodes.ProfileLookup{Status: profiles.StatusFailed}
	}
	res := e.task.session.Sender(ctx, target)
	out := nodes.ProfileLookup{Status: res.Status, FromCache: res.Source != enrich.SourceFetched, FetchedAt: res.FetchedAt}
	if res.Status == profiles.StatusOK {
		out.Data = &material.Profile{Bio: res.Bio, Description: res.Description, EmojiStatus: res.EmojiStatus}
	}
	t := strconv.FormatInt(target, 10)
	if res.Source != "" && !slices.ContainsFunc(e.profiles, func(u records.ProfileUse) bool { return u.Target == t }) {
		e.profiles = append(e.profiles, records.ProfileUse{
			Kind: string(profiles.KindSender), Target: t, Source: res.Source, FetchedAt: res.FetchedAt.UTC(), Status: out.Status,
		})
	}
	return out
}

func (e *env) PersonalChannel(ctx context.Context, p nodes.ParticipantValue) *nodes.PersonalChannel {
	r := e.channel(ctx, p.ID, p.IsChannel)
	if r == nil {
		return nil
	}
	out := &nodes.PersonalChannel{ID: r.ID, Title: r.Title, Username: r.Username}
	if r.Subscribers != nil {
		out.Subscribers = int64(*r.Subscribers)
	}
	if r.Description != nil {
		out.Description = *r.Description
	}
	return out
}

func (e *env) channel(ctx context.Context, user int64, isChannel bool) *enrich.ChannelResult {
	s := e.task.session
	if !e.on(grants.PersonalChannel) || isChannel || user == 0 || s == nil {
		return nil
	}
	n := len(s.Uses())
	defer func() {
		for _, u := range s.Uses()[n:] {
			e.recordUse(records.ProfileUse{Kind: u.Kind, Target: u.Target, Source: u.Source, FetchedAt: u.FetchedAt.UTC(), Status: u.Status})
		}
	}()
	sr := s.Sender(ctx, user)
	if sr.Status != profiles.StatusOK || sr.PersonalChat == nil || sr.PersonalChat.ID == 0 {
		return nil
	}
	r := s.PersonalChannel(ctx, user, sr.PersonalChat.ID)
	if r.Status != profiles.StatusOK {
		return nil
	}
	return &r
}

func (e *env) enrichChannels(ctx context.Context, snap material.Snapshot, blocks []string, extra *material.Extra) map[string]*enrich.ChannelResult {
	got := map[string]*enrich.ChannelResult{}
	for _, b := range []string{material.BlockSender, material.BlockMember} {
		if !slices.Contains(blocks, b) {
			continue
		}
		var user int64
		isChannel := false
		switch {
		case b == material.BlockSender && snap.Message != nil:
			if snap.Message.SenderChat != nil {
				isChannel = true
			} else if snap.Message.From != nil {
				user = snap.Message.From.ID
			}
		case b == material.BlockMember && snap.Join != nil:
			user = snap.Join.Member.ID
		case b == material.BlockMember && snap.JoinRequest != nil:
			user = snap.JoinRequest.Applicant.ID
		default:
			continue
		}
		if extra.Channel == nil {
			extra.Channel = map[string]*material.ChannelMaterial{}
		}
		r := e.channel(ctx, user, isChannel)
		extra.Channel[b] = nil
		if r == nil {
			continue
		}
		got[b] = r
		m := &material.ChannelMaterial{Title: r.Title, Username: r.Username}
		if r.Subscribers != nil {
			m.Subscribers = *r.Subscribers
		}
		if r.Description != nil {
			m.Description = *r.Description
		}
		if p := r.Post; p != nil {
			m.LatestPost = &material.ChannelPost{Date: time.Unix(int64(p.Date), 0).UTC(), Text: p.Text}
		}
		extra.Channel[b] = m
	}
	return got
}

func (e *env) Enrich(ctx context.Context, snap material.Snapshot, blocks []string, ref llmupstreams.LLMUpstreamRef) nodes.Enriched {
	var out nodes.Enriched
	out.Extra.SenderProfile, out.Missing = nodes.SenderProfile(ctx, e, snap, blocks)
	var channels map[string]*enrich.ChannelResult
	if e.on(grants.PersonalChannel) {
		channels = e.enrichChannels(ctx, snap, blocks, &out.Extra)
	}
	if e.on(grants.References) {
		e.enrichReferences(ctx, snap, blocks, &out.Extra)
	}
	if e.on(grants.Images) && snap.Event == material.EventMessage && snap.Message != nil {
		e.enrichImages(ctx, snap, blocks, ref, channels[material.BlockSender], &out)
	}
	return out
}

func (e *env) enrichReferences(ctx context.Context, snap material.Snapshot, blocks []string, extra *material.Extra) {
	bios := map[string][]material.Target{}
	if e.src.SenderProfile {
		for _, b := range []string{material.BlockSender, material.BlockMember} {
			if !slices.Contains(blocks, b) {
				continue
			}
			if bt := material.BioReferences(participantBio(snap, b, extra.SenderProfile)); len(bt) > 0 {
				bios[b] = bt
			}
		}
	}
	refs := map[string]*material.RefProfile{}
	extra.References = refs
	if len(bios) > 0 {
		extra.BioLinks = map[string][]material.BioLink{}
	}
	s := e.task.session
	if s == nil {
		return
	}
	n := len(s.Uses())
	res := map[string]enrich.RefResult{}
	resolve := func(ts []material.Target) {
		ts = slices.DeleteFunc(ts, func(t material.Target) bool { _, ok := res[t.Key]; return ok })
		if len(ts) == 0 {
			return
		}
		maps.Copy(res, s.References(ctx, ts, e.on(grants.PublicPages)))
	}
	// Message links are resolved before pack lookups and the other fields so that, with the
	// shared lookup budget, what the message itself links to is never starved by side fields.
	resolve(material.MessageTargets(snap, blocks))
	setNames, emojiIDs := material.PackSources(snap, blocks, extra.SenderProfile)
	if len(emojiIDs) > 0 {
		extra.CustomEmoji = s.CustomEmojiSets(ctx, emojiIDs)
		for _, id := range emojiIDs {
			if name := extra.CustomEmoji[id]; name != "" && !slices.Contains(setNames, name) {
				setNames = append(setNames, name)
			}
		}
	}
	if len(setNames) > 0 {
		extra.StickerSets = s.StickerSetTitles(ctx, setNames)
	}
	rest := material.FieldTargets(snap, blocks, *extra)
	for _, b := range []string{material.BlockSender, material.BlockMember} {
		rest = append(rest, bios[b]...)
	}
	resolve(rest)
	for _, u := range s.Uses()[n:] {
		e.recordUse(records.ProfileUse{Kind: u.Kind, Target: u.Target, Source: u.Source, FetchedAt: u.FetchedAt.UTC(), Status: u.Status})
	}
	for k, r := range res {
		refs[k] = r.Profile
	}
	for b, ts := range bios {
		for _, t := range ts {
			extra.BioLinks[b] = append(extra.BioLinks[b], material.BioLink{Text: t.Text, Profile: res[t.Key].Profile})
		}
	}
}

func participantBio(snap material.Snapshot, block string, p *material.Profile) string {
	if block == material.BlockMember && snap.JoinRequest != nil {
		return snap.JoinRequest.Bio
	}
	if block == material.BlockMember && snap.Join == nil || block == material.BlockSender && snap.Message == nil {
		return ""
	}
	if p == nil {
		return ""
	}
	if p.Bio != nil {
		return *p.Bio
	}
	if p.Description != nil {
		return *p.Description
	}
	return ""
}

func (e *env) recordUse(u records.ProfileUse) {
	if slices.ContainsFunc(e.profiles, func(x records.ProfileUse) bool { return x.Kind == u.Kind && x.Target == u.Target }) {
		return
	}
	e.profiles = append(e.profiles, u)
}
