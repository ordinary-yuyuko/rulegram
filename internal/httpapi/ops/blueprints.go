package ops

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type BlueprintItem struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	Event          string     `json:"event" enum:"message,member_join,join_request"`
	Enabled        bool       `json:"enabled"`
	DebugUntil     *time.Time `json:"debug_until" nullable:"true" doc:"Debug mode is on while this is in the future"`
	OnFailure      string     `json:"on_failure" enum:"continue,stop"`
	CurrentVersion int        `json:"current_version"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type BlueprintFolder struct {
	ID         int64           `json:"id"`
	Name       string          `json:"name"`
	Enabled    bool            `json:"enabled"`
	IsDefault  bool            `json:"is_default"`
	Blueprints []BlueprintItem `json:"blueprints"`
}

type BlueprintLayout struct {
	Folders              []BlueprintFolder `json:"folders"`
	BlueprintCount       int               `json:"blueprint_count"`
	BlueprintLimit       int               `json:"blueprint_limit"`
	BlueprintLimitCustom bool              `json:"blueprint_limit_custom"`
	FolderCount          int               `json:"folder_count"`
	FolderLimit          int               `json:"folder_limit"`
}

type BlueprintProblem struct {
	Location string `json:"location"`
	Code     string `json:"code"`
	From     *int   `json:"from,omitempty" doc:"UTF-16 code unit offset in the condition expression"`
	To       *int   `json:"to,omitempty" doc:"Exclusive UTF-16 code unit offset in the condition expression"`
	Param    string `json:"param,omitempty"`
	Detail   string `json:"detail,omitempty" doc:"Original expr message, only for expr_other"`
}

type BlueprintVersionMeta struct {
	Version int       `json:"version"`
	SavedBy RootRef   `json:"saved_by"`
	SavedAt time.Time `json:"saved_at"`
}

type BlueprintDetail struct {
	BlueprintItem

	FolderID  int64                `json:"folder_id"`
	Version   BlueprintVersionMeta `json:"version"`
	Graph     blueprint.Graph      `json:"graph"`
	Warnings  []BlueprintProblem   `json:"warnings"`
	CreatedBy RootRef              `json:"created_by"`
	CreatedAt time.Time            `json:"created_at"`

	PendingSendNodes []string `json:"pending_send_nodes" doc:"IDs of the send nodes in this version that wait for the group owner to enable them"`
}

type CreatedBlueprint struct {
	BlueprintDetail

	TurnedOff []BlueprintTurnedOff `json:"turned_off" doc:"Switches turned off because the group is not granted them"`
}

type CreatedBlueprintOutput struct{ Body CreatedBlueprint }

type BlueprintVersion struct {
	BlueprintVersionMeta

	Graph            blueprint.Graph `json:"graph"`
	PendingSendNodes []string        `json:"pending_send_nodes" doc:"IDs of the send nodes in this version that wait for the group owner to enable them"`
}

type BlueprintTurnedOff struct {
	NodeID string `json:"node_id"`
	Field  string `json:"field" enum:"references,public_pages,images,personal_channel,image_storage"`
}

type SavedBlueprintVersion struct {
	Version   BlueprintVersionMeta `json:"version"`
	Warnings  []BlueprintProblem   `json:"warnings"`
	TurnedOff []BlueprintTurnedOff `json:"turned_off" doc:"Switches turned off on save because the group is not granted them"`

	PendingSendNodes []string `json:"pending_send_nodes" doc:"IDs of all send nodes in the new version that wait for the group owner to enable them"`
}

type BlueprintPort struct {
	Name     string `json:"name"`
	Kind     string `json:"kind" enum:"exec_in,exec_out,data_in,var"`
	Type     string `json:"type,omitempty" doc:"Only on data_in and var ports"`
	Required bool   `json:"required,omitempty"`
}

type BlueprintNodeKind struct {
	Kind      string          `json:"kind"`
	RefPrefix string          `json:"ref_prefix"`
	Ports     []BlueprintPort `json:"ports" doc:"Ports that do not depend on the node config"`
}

type BlueprintVar struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
}

type BlueprintEvent struct {
	Event         string         `json:"event" enum:"message,member_join,join_request"`
	Blocks        []string       `json:"blocks"`
	DefaultBlocks []string       `json:"default_blocks"`
	ConfigFields  []string       `json:"config_fields"`
	Vars          []BlueprintVar `json:"vars"`
}

type BlueprintPresetOption struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"display_name"`
}

type BlueprintPlatformLLMUpstream struct {
	ID          int64                   `json:"id"`
	Name        string                  `json:"name"`
	Protocol    string                  `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
	AllowImages bool                    `json:"allow_images"`
	Usable      bool                    `json:"usable"`
	Reason      *string                 `json:"reason" nullable:"true" doc:"llm_upstream_disabled, no_key, no_models or quota_zero; null when usable"`
	Presets     []BlueprintPresetOption `json:"presets"`
}

type BlueprintGroupLLMUpstream struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Protocol    string  `json:"protocol" enum:"jev,openai-compatible,anthropic-compatible,openrouter-llm,openrouter-decisions"`
	AllowImages bool    `json:"allow_images"`
	Usable      bool    `json:"usable"`
	Reason      *string `json:"reason" nullable:"true"`
}

type BlueprintLLMUpstreamOptions struct {
	Platform []BlueprintPlatformLLMUpstream `json:"platform"`
	Group    []BlueprintGroupLLMUpstream    `json:"group"`
}

type BlueprintLimits struct {
	Nodes           int `json:"nodes"`
	Questions       int `json:"questions"`
	Options         int `json:"options"`
	Instructions    int `json:"instructions"`
	Name            int `json:"name"`
	Description     int `json:"description" doc:"Max runes in a blueprint description"`
	Label           int `json:"label"`
	LabelsPerNode   int `json:"labels_per_node" doc:"Max labels in one add labels node"`
	LabelsPerRecord int `json:"labels_per_record" doc:"Max labels on one execution record"`
	Ref             int `json:"ref"`
	Expr            int `json:"expr"`
	MuteSeconds     int `json:"mute_seconds"`
	Template        int `json:"template" doc:"Max code points in a message template"`
	DeleteAfter     int `json:"delete_after" doc:"Max seconds before a sent message is deleted"`
	Mentions        int `json:"mentions"`
	DMRecipients    int `json:"dm_recipients"`
	NodeDescription int `json:"node_description" doc:"Max runes in a node description"`
	KVMaxWaitMin    int `json:"kv_max_wait_min" doc:"Min seconds a KV node may wait for its group KV store"`
	KVMaxWaitMax    int `json:"kv_max_wait_max" doc:"Max seconds a KV node may wait for its group KV store"`
}

type BlueprintOptions struct {
	NodeKinds    []BlueprintNodeKind         `json:"node_kinds"`
	Events       []BlueprintEvent            `json:"events"`
	TypeGroups   map[string][]string         `json:"type_groups"`
	LLMUpstreams BlueprintLLMUpstreamOptions `json:"llm_upstreams"`
	Limits       BlueprintLimits             `json:"limits"`
	ServiceKinds []string                    `json:"service_kinds" doc:"Service message kinds, in display order"`
	SendKinds    []string                    `json:"send_kinds" doc:"Node kinds that send messages and so may wait for the group owner to enable them"`
	Grants       GrantSet                    `json:"grants" doc:"What this group is granted"`
}

type BlueprintPathInput struct {
	GroupID     int64 `path:"group_id"`
	BlueprintID int64 `path:"blueprint_id"`
}

type CreateBlueprintInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		Name        string           `json:"name"`
		Description string           `json:"description,omitempty" doc:"Plain text, at most 200 runes, no control characters"`
		Event       string           `json:"event,omitempty" doc:"message, member_join or join_request; required without graph, and must match the graph's event source when both are given"`
		SourceName  string           `json:"source_name,omitempty" doc:"Name of the event source node in version 1; defaults to 消息源; not allowed with graph"`
		Graph       *blueprint.Graph `json:"graph,omitempty" required:"false" doc:"Version 1's graph; a blueprint created with a graph starts disabled"`
		FolderID    *int64           `json:"folder_id,omitempty" required:"false" doc:"Blueprint folder to put it in; defaults to the default folder"`
		OnFailure   string           `json:"on_failure,omitempty" enum:"continue,stop" doc:"Defaults to continue"`
	}
}

type UpdateBlueprintInput struct {
	GroupID     int64 `path:"group_id"`
	BlueprintID int64 `path:"blueprint_id"`
	Body        struct {
		Name        *string `json:"name,omitempty"`
		Description *string `json:"description,omitempty" doc:"Empty string clears it"`
		Enabled     *bool   `json:"enabled,omitempty"`
		Debug       *bool   `json:"debug,omitempty" doc:"true turns debug mode on for 24 hours from now; false turns it off"`
		OnFailure   *string `json:"on_failure,omitempty" doc:"continue or stop"`
	}
}

type SaveBlueprintVersionInput struct {
	GroupID     int64 `path:"group_id"`
	BlueprintID int64 `path:"blueprint_id"`
	Body        struct {
		BaseVersion int             `json:"base_version"`
		Graph       blueprint.Graph `json:"graph"`
	}
}

type EnableSendNodesInput struct {
	GroupID     int64 `path:"group_id"`
	BlueprintID int64 `path:"blueprint_id"`
	Body        struct {
		BaseVersion int      `json:"base_version"`
		NodeIDs     []string `json:"node_ids" doc:"Send nodes to enable; each must be waiting in the current version"`
	}
}

type CheckBlueprintGraphInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		Graph blueprint.Graph `json:"graph"`
	}
}

type BlueprintCheck struct {
	Errors    []BlueprintProblem             `json:"errors"`
	Warnings  []BlueprintProblem             `json:"warnings"`
	RefInputs map[string]blueprint.Condition `json:"ref_inputs" doc:"Ref inputs of each node that has them, keyed by node ID"`
	Scope     map[string]condexpr.Shape      `json:"scope" doc:"Blueprint ref name to the shape of what it refers to"`
	Graph     *blueprint.Graph               `json:"graph,omitempty" required:"false" doc:"The upgraded graph; present only when the graph sent was upgraded from an older schema"`
}

type BlueprintCheckOutput struct{ Body BlueprintCheck }

type ListBlueprintVersionsInput struct {
	GroupID     int64 `path:"group_id"`
	BlueprintID int64 `path:"blueprint_id"`
	PageInput         //nolint:embeddedstructfieldcheck // field order sets the OpenAPI parameter order
}

type BlueprintVersionPathInput struct {
	GroupID     int64 `path:"group_id"`
	BlueprintID int64 `path:"blueprint_id"`
	Version     int   `path:"version"`
}

type FolderPathInput struct {
	GroupID  int64 `path:"group_id"`
	FolderID int64 `path:"folder_id"`
}

type CreateBlueprintFolderInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		Name string `json:"name"`
	}
}

type UpdateBlueprintFolderInput struct {
	GroupID  int64 `path:"group_id"`
	FolderID int64 `path:"folder_id"`
	Body     struct {
		Name    *string `json:"name,omitempty"`
		Enabled *bool   `json:"enabled,omitempty"`
	}
}

type LayoutFolderInput struct {
	ID           int64   `json:"id"`
	BlueprintIDs []int64 `json:"blueprint_ids"`
}

type SetBlueprintLayoutInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		Folders []LayoutFolderInput `json:"folders"`
	}
}

type BlueprintTracePathInput struct {
	GroupID     int64  `path:"group_id"`
	BlueprintID int64  `path:"blueprint_id"`
	TraceID     string `path:"trace_id"`
}

type BlueprintTraceSummary struct {
	ID         string             `json:"id"`
	StartedAt  time.Time          `json:"started_at"`
	Outcome    string             `json:"outcome" enum:"ended,failed,expired"`
	KeptFor    string             `json:"kept_for" enum:"failed,debug,expired"`
	Edited     bool               `json:"edited"`
	Event      string             `json:"event" enum:"message,member_join,join_request"`
	Recorded   bool               `json:"recorded" doc:"true when the execution reached the record node"`
	FailedNode *string            `json:"failed_node" nullable:"true"`
	Error      *records.StepError `json:"error" required:"false" doc:"null unless the execution failed; the failed step's error, or the trace-level error when no step failed"`
	QueuedMS   *int64             `json:"queued_ms,omitempty" required:"false" doc:"How long the task waited in the queue; absent for dry runs and older logs"`
}

type BlueprintTraceList struct {
	Items []BlueprintTraceSummary `json:"items"`
	Total int64                   `json:"total" doc:"Number of temporary execution logs kept for this blueprint across all pages"`
}

type ListBlueprintTracesInput struct {
	BlueprintPathInput
	PageNumberInput

	Event string `query:"event" required:"false" enum:"message,member_join,join_request" doc:"Only temporary execution logs of this event; total counts the matching ones"`
}

type BlueprintTrace struct {
	Trace records.Trace    `json:"trace"`
	Graph *blueprint.Graph `json:"graph" required:"false" doc:"null when the version has been deleted"`
}

type BlueprintGCPreview struct {
	Versions int `json:"versions"`
}

type BlueprintGCRun struct {
	Deleted int `json:"deleted"`
}

type BlueprintFolderOutput struct{ Body BlueprintFolder }
type BlueprintTracesOutput struct{ Body BlueprintTraceList }
type BlueprintTraceOutput struct{ Body BlueprintTrace }
type BlueprintGCPreviewOutput struct{ Body BlueprintGCPreview }
type BlueprintGCRunOutput struct{ Body BlueprintGCRun }

type BlueprintLayoutOutput struct{ Body BlueprintLayout }
type BlueprintDetailOutput struct{ Body BlueprintDetail }
type SavedBlueprintVersionOutput struct{ Body SavedBlueprintVersion }
type BlueprintVersionsOutput struct{ Body Page[BlueprintVersionMeta] }
type BlueprintVersionOutput struct{ Body BlueprintVersion }
type BlueprintOptionsOutput struct{ Body BlueprintOptions }

type BlueprintFileFolder struct {
	Name string `json:"name"`
}

type BlueprintFileItem struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	OnFailure   string          `json:"on_failure" enum:"continue,stop"`
	Graph       blueprint.Graph `json:"graph"`
}

type BlueprintFile struct {
	Format     string               `json:"format" enum:"madoumaki.blueprints"`
	Version    int                  `json:"version" enum:"1"`
	Folder     *BlueprintFileFolder `json:"folder,omitempty" doc:"Present only in a blueprint folder's file"`
	Blueprints []BlueprintFileItem  `json:"blueprints"`
}

type BlueprintFileOutput struct{ Body BlueprintFile }

func blueprintFileOutput(f *blueprint.File, err error) (*BlueprintFileOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	out := BlueprintFile{Format: f.Format, Version: f.Version, Blueprints: make([]BlueprintFileItem, len(f.Blueprints))}
	if f.Folder != nil {
		out.Folder = &BlueprintFileFolder{Name: f.Folder.Name}
	}
	for i, it := range f.Blueprints {
		out.Blueprints[i] = BlueprintFileItem{Name: it.Name, Description: it.Description, OnFailure: it.OnFailure, Graph: it.Graph}
	}
	return &BlueprintFileOutput{Body: out}, nil
}

func actorRef(a blueprint.Actor) RootRef {
	return RootRef{TelegramID: a.TelegramID, DisplayName: a.DisplayName}
}

func blueprintItem(v blueprint.Item) BlueprintItem {
	return BlueprintItem{
		ID: v.ID, Name: v.Name, Description: v.Description, Event: v.Event, Enabled: v.Enabled, DebugUntil: v.DebugUntil,
		OnFailure: v.OnFailure, CurrentVersion: v.CurrentVersion, UpdatedAt: v.UpdatedAt,
	}
}

func versionMeta(v blueprint.VersionMeta) BlueprintVersionMeta {
	return BlueprintVersionMeta{Version: v.Version, SavedBy: actorRef(v.SavedBy), SavedAt: v.SavedAt}
}

func warnings(ws []blueprint.Warning) []BlueprintProblem {
	out := make([]BlueprintProblem, len(ws))
	for i, w := range ws {
		out[i] = BlueprintProblem{Location: w.Location, Code: w.Code, From: w.From, To: w.To, Param: w.Param, Detail: w.Detail}
	}
	return out
}

func problems(fs []blueprint.FieldError) []BlueprintProblem {
	out := make([]BlueprintProblem, len(fs))
	for i, f := range fs {
		out[i] = BlueprintProblem{Location: f.Field, Code: f.Code, From: f.From, To: f.To, Param: f.Param, Detail: f.Detail}
	}
	return out
}

func blueprintFolder(f blueprint.FolderView) BlueprintFolder {
	bs := make([]BlueprintItem, len(f.Blueprints))
	for j, b := range f.Blueprints {
		bs[j] = blueprintItem(b)
	}
	return BlueprintFolder{ID: f.ID, Name: f.Name, Enabled: f.Enabled, IsDefault: f.IsDefault, Blueprints: bs}
}

func blueprintFolderOutput(v *blueprint.FolderView, err error) (*BlueprintFolderOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &BlueprintFolderOutput{Body: blueprintFolder(*v)}, nil
}

func blueprintLayout(v *blueprint.LayoutView) BlueprintLayout {
	out := BlueprintLayout{
		Folders:        make([]BlueprintFolder, len(v.Folders)),
		BlueprintCount: v.BlueprintCount, BlueprintLimit: v.BlueprintLimit, BlueprintLimitCustom: v.BlueprintLimitCustom,
		FolderCount: v.FolderCount, FolderLimit: v.FolderLimit,
	}
	for i, f := range v.Folders {
		out.Folders[i] = blueprintFolder(f)
	}
	return out
}

func blueprintDetailOutput(v *blueprint.Detail, err error) (*BlueprintDetailOutput, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	return &BlueprintDetailOutput{Body: BlueprintDetail{
		BlueprintItem: blueprintItem(v.Item), FolderID: v.FolderID, Version: versionMeta(v.Version),
		Graph: v.Graph, Warnings: warnings(v.Warnings), CreatedBy: actorRef(v.CreatedBy), CreatedAt: v.CreatedAt,
		PendingSendNodes: pendingIDs(v.PendingSendNodes),
	}}, nil
}

func pendingIDs(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}

func savedVersion(v *blueprint.SaveResult) SavedBlueprintVersion {
	return SavedBlueprintVersion{Version: versionMeta(v.Version), Warnings: warnings(v.Warnings),
		TurnedOff: turnedOff(v.TurnedOff), PendingSendNodes: pendingIDs(v.PendingSendNodes)}
}

func turnedOff(ts []blueprint.TurnedOff) []BlueprintTurnedOff {
	out := make([]BlueprintTurnedOff, len(ts))
	for i, t := range ts {
		out[i] = BlueprintTurnedOff{NodeID: t.NodeID, Field: t.Field}
	}
	return out
}

func blueprintOptions(v *blueprint.EditorOptions) BlueprintOptions {
	out := BlueprintOptions{
		NodeKinds: make([]BlueprintNodeKind, len(v.NodeKinds)),
		Events:    make([]BlueprintEvent, len(v.Events)),
		LLMUpstreams: BlueprintLLMUpstreamOptions{
			Platform: make([]BlueprintPlatformLLMUpstream, len(v.PlatformUpstreams)),
			Group:    make([]BlueprintGroupLLMUpstream, len(v.GroupUpstreams)),
		},
		Limits: BlueprintLimits{
			Nodes: v.Limits.Nodes, Questions: v.Limits.Questions, Options: v.Limits.Options,
			Instructions: v.Limits.Instructions, Name: v.Limits.Name, Description: v.Limits.Description, Label: v.Limits.Label,
			LabelsPerNode: v.Limits.LabelsPerNode, LabelsPerRecord: v.Limits.LabelsPerRecord,
			Ref: v.Limits.Ref, Expr: v.Limits.Expr, MuteSeconds: v.Limits.MuteSeconds,
			Template: v.Limits.Template, DeleteAfter: v.Limits.DeleteAfter, Mentions: v.Limits.Mentions, DMRecipients: v.Limits.DMRecipients,
			NodeDescription: v.Limits.NodeDescription,
			KVMaxWaitMin:    v.Limits.KVMaxWaitMin, KVMaxWaitMax: v.Limits.KVMaxWaitMax,
		},
		TypeGroups:   v.TypeGroups,
		ServiceKinds: v.ServiceKinds,
		SendKinds:    v.SendKinds,
	}
	for i, k := range v.NodeKinds {
		ps := make([]BlueprintPort, len(k.Ports))
		for j, p := range k.Ports {
			ps[j] = BlueprintPort{Name: p.Name, Kind: p.Kind, Type: p.Type, Required: p.Required}
		}
		out.NodeKinds[i] = BlueprintNodeKind{Kind: k.Kind, RefPrefix: k.RefPrefix, Ports: ps}
	}
	out.Grants = grantSet(v.Grants)
	for i, e := range v.Events {
		vs := make([]BlueprintVar, len(e.Vars))
		for j, x := range e.Vars {
			vs[j] = BlueprintVar{Name: x.Name, Type: x.Type, Nullable: x.Nullable}
		}
		out.Events[i] = BlueprintEvent{Event: e.Event, Blocks: e.Blocks, DefaultBlocks: e.DefaultBlocks, ConfigFields: e.ConfigFields, Vars: vs}
	}
	for i, p := range v.PlatformUpstreams {
		ps := make([]BlueprintPresetOption, len(p.Presets))
		for j, m := range p.Presets {
			ps[j] = BlueprintPresetOption{ID: m.ID, DisplayName: m.DisplayName}
		}
		out.LLMUpstreams.Platform[i] = BlueprintPlatformLLMUpstream{ID: p.ID, Name: p.Name, Protocol: p.Protocol, AllowImages: p.AllowImages, Usable: p.Usable, Reason: p.Reason, Presets: ps}
	}
	for i, g := range v.GroupUpstreams {
		out.LLMUpstreams.Group[i] = BlueprintGroupLLMUpstream{ID: g.ID, Name: g.Name, Protocol: g.Protocol, AllowImages: g.AllowImages, Usable: g.Usable, Reason: g.Reason}
	}
	return out
}

type QuotaFailureLLMUpstream struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type QuotaFailureItem struct {
	BlueprintID   int64                   `json:"blueprint_id"`
	BlueprintName string                  `json:"blueprint_name"`
	At            time.Time               `json:"at"`
	NodeID        string                  `json:"node_id"`
	NodeName      string                  `json:"node_name"`
	LLMUpstream   QuotaFailureLLMUpstream `json:"llm_upstream"`
	ResetAt       time.Time               `json:"reset_at"`
}

type QuotaFailuresOutput struct {
	Body struct {
		Items []QuotaFailureItem `json:"items"`
	}
}

type FailedTracesItem struct {
	BlueprintID int64 `json:"blueprint_id"`
	Count       int   `json:"count" doc:"Failed executions still in the blueprint's temporary execution logs"`
}

type FailedTracesOutput struct {
	Body struct {
		Items []FailedTracesItem `json:"items" doc:"Only blueprints with at least one failed execution"`
	}
}

func failedTraces(ctx context.Context, svc *blueprint.Service, recs *records.Service, groupID, caller int64) (*FailedTracesOutput, error) {
	v, err := svc.Layout(ctx, groupID, caller)
	if err != nil {
		return nil, mapErr(err)
	}
	var ids []int64
	for _, f := range v.Folders {
		for _, b := range f.Blueprints {
			ids = append(ids, b.ID)
		}
	}
	counts, err := recs.FailedTraceCounts(ctx, ids)
	if err != nil {
		return nil, mapErr(err)
	}
	out := &FailedTracesOutput{}
	out.Body.Items = []FailedTracesItem{}
	for _, id := range ids {
		if n := counts[id]; n > 0 {
			out.Body.Items = append(out.Body.Items, FailedTracesItem{BlueprintID: id, Count: n})
		}
	}
	return out, nil
}

func clearTraces(ctx context.Context, svc *blueprint.Service, recs *records.Service, groupID, blueprintID int64) error {
	if _, err := svc.Get(ctx, groupID, blueprintID); err != nil {
		return mapErr(err)
	}
	return mapErr(recs.ClearTraces(ctx, blueprintID))
}

func saverInfo(ctx context.Context) blueprint.SaverInfo {
	c, _ := Caller(ctx)
	g, _ := Granted(ctx)
	return blueprint.SaverInfo{IsRoot: c.IsRoot, AdminType: g.AdminType}
}

func RegisterBlueprints(api huma.API, svc *blueprint.Service, recs *records.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string, status int, action string) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"blueprints"}, Errors: errs, DefaultStatus: status,
		}, action)
	}
	caller := func(ctx context.Context) int64 {
		c, _ := Caller(ctx)
		return c.TelegramID
	}
	const base = "/api/groups/{group_id}/blueprints"

	huma.Register(api, op("listBlueprints", http.MethodGet, base, "List a group's blueprint folders and blueprints", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *GroupPathInput) (*BlueprintLayoutOutput, error) {
			v, err := svc.Layout(ctx, grantedGroupID(ctx, in.GroupID), caller(ctx))
			if err != nil {
				return nil, mapErr(err)
			}
			return &BlueprintLayoutOutput{Body: blueprintLayout(v)}, nil
		})

	huma.Register(api, op("listQuotaFailures", http.MethodGet, "/api/groups/{group_id}/quota-failures", "List the blueprints whose decision node last failed because a platform LLM upstream's quota ran out, newest first", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *GroupPathInput) (*QuotaFailuresOutput, error) {
			fs, err := recs.GroupQuotaFailures(ctx, grantedGroupID(ctx, in.GroupID))
			if err != nil {
				return nil, mapErr(err)
			}
			out := &QuotaFailuresOutput{}
			out.Body.Items = make([]QuotaFailureItem, len(fs))
			for i, f := range fs {
				out.Body.Items[i] = QuotaFailureItem{
					BlueprintID: f.BlueprintID, BlueprintName: f.BlueprintName, At: f.At.UTC(), NodeID: f.NodeID, NodeName: f.NodeName,
					LLMUpstream: QuotaFailureLLMUpstream{ID: f.LLMUpstreamID, Name: f.LLMUpstreamName}, ResetAt: f.ResetAt.UTC(),
				}
			}
			return out, nil
		})

	huma.Register(api, op("listFailedTraces", http.MethodGet, "/api/groups/{group_id}/failed-traces", "Count each blueprint's failed executions in its temporary execution logs", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *GroupPathInput) (*FailedTracesOutput, error) {
			return failedTraces(ctx, svc, recs, grantedGroupID(ctx, in.GroupID), caller(ctx))
		})

	huma.Register(api, op("createBlueprint", http.MethodPost, base, "Create a blueprint", http.StatusCreated, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *CreateBlueprintInput) (*CreatedBlueprintOutput, error) {
			d, err := svc.Create(ctx, grantedGroupID(ctx, in.GroupID), caller(ctx), saverInfo(ctx), blueprint.CreateInput{
				Name: in.Body.Name, Description: in.Body.Description, Event: in.Body.Event, SourceName: in.Body.SourceName,
				Graph: in.Body.Graph, FolderID: in.Body.FolderID, OnFailure: in.Body.OnFailure,
			})
			out, err := blueprintDetailOutput(d, err)
			if err != nil {
				return nil, err
			}
			return &CreatedBlueprintOutput{Body: CreatedBlueprint{BlueprintDetail: out.Body, TurnedOff: turnedOff(d.TurnedOff)}}, nil
		})

	huma.Register(api, op("getBlueprint", http.MethodGet, base+"/{blueprint_id}", "Get a blueprint with its current version", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *BlueprintPathInput) (*BlueprintDetailOutput, error) {
			return blueprintDetailOutput(svc.Get(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID))
		})

	huma.Register(api, op("exportBlueprint", http.MethodGet, base+"/{blueprint_id}/file", "Download a blueprint as a file", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *BlueprintPathInput) (*BlueprintFileOutput, error) {
			return blueprintFileOutput(svc.Export(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID))
		})

	huma.Register(api, op("updateBlueprint", http.MethodPatch, base+"/{blueprint_id}", "Update a blueprint's settings without a new version", 0, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *UpdateBlueprintInput) (*BlueprintDetailOutput, error) {
			return blueprintDetailOutput(svc.Update(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID, blueprint.Patch{
				Name: in.Body.Name, Description: in.Body.Description, Enabled: in.Body.Enabled, Debug: in.Body.Debug, OnFailure: in.Body.OnFailure,
			}))
		})

	huma.Register(api, op("deleteBlueprint", http.MethodDelete, base+"/{blueprint_id}", "Delete a blueprint; its versions and records stay", http.StatusNoContent, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *BlueprintPathInput) (*struct{}, error) {
			return nil, mapErr(svc.Delete(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID))
		})

	huma.Register(api, op("saveBlueprintVersion", http.MethodPost, base+"/{blueprint_id}/versions", "Save a new version of a blueprint's graph", http.StatusCreated, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *SaveBlueprintVersionInput) (*SavedBlueprintVersionOutput, error) {
			v, err := svc.Save(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID, caller(ctx), saverInfo(ctx), in.Body.BaseVersion, in.Body.Graph)
			if err != nil {
				return nil, mapErr(err)
			}
			return &SavedBlueprintVersionOutput{Body: savedVersion(v)}, nil
		})

	huma.Register(api, op("enableSendNodes", http.MethodPost, base+"/{blueprint_id}/send-nodes/enable", "Enable send nodes waiting for the group owner by saving a new version with the same graph", http.StatusCreated, authz.ActionGroupSendNodesEnable),
		func(ctx context.Context, in *EnableSendNodesInput) (*SavedBlueprintVersionOutput, error) {
			v, err := svc.EnableSendNodes(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID, caller(ctx), in.Body.BaseVersion, in.Body.NodeIDs)
			if err != nil {
				return nil, mapErr(err)
			}
			return &SavedBlueprintVersionOutput{Body: savedVersion(v)}, nil
		})

	huma.Register(api, op("listBlueprintVersions", http.MethodGet, base+"/{blueprint_id}/versions", "List a blueprint's versions, newest first", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *ListBlueprintVersionsInput) (*BlueprintVersionsOutput, error) {
			var before int
			if _, err := DecodeCursor(in.Cursor, &before); err != nil {
				return nil, err
			}
			vs, err := svc.ListVersions(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID, before, in.Limit+1)
			if err != nil {
				return nil, mapErr(err)
			}
			page := Page[BlueprintVersionMeta]{Items: []BlueprintVersionMeta{}}
			if len(vs) > in.Limit {
				vs = vs[:in.Limit]
				if page.NextCursor, err = EncodeCursor(vs[len(vs)-1].Version); err != nil {
					return nil, mapErr(err)
				}
			}
			for _, v := range vs {
				page.Items = append(page.Items, versionMeta(v))
			}
			return &BlueprintVersionsOutput{Body: page}, nil
		})

	huma.Register(api, op("getBlueprintVersion", http.MethodGet, base+"/{blueprint_id}/versions/{version}", "Get one version of a blueprint", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *BlueprintVersionPathInput) (*BlueprintVersionOutput, error) {
			v, err := svc.GetVersion(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID, in.Version)
			if err != nil {
				return nil, mapErr(err)
			}
			return &BlueprintVersionOutput{Body: BlueprintVersion{BlueprintVersionMeta: versionMeta(v.VersionMeta), Graph: v.Graph, PendingSendNodes: pendingIDs(v.PendingSendNodes)}}, nil
		})

	huma.Register(api, op("getBlueprintOptions", http.MethodGet, "/api/groups/{group_id}/blueprint-options", "Options for the blueprint editor", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *GroupPathInput) (*BlueprintOptionsOutput, error) {
			v, err := svc.Options(ctx, grantedGroupID(ctx, in.GroupID))
			if err != nil {
				return nil, mapErr(err)
			}
			return &BlueprintOptionsOutput{Body: blueprintOptions(v)}, nil
		})

	huma.Register(api, op("checkBlueprintGraph", http.MethodPost, "/api/groups/{group_id}/blueprint-check", "Check a blueprint graph without saving it", 0, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *CheckBlueprintGraphInput) (*BlueprintCheckOutput, error) {
			v, err := svc.CheckGraph(ctx, grantedGroupID(ctx, in.GroupID), in.Body.Graph)
			if err != nil {
				return nil, mapErr(err)
			}
			return &BlueprintCheckOutput{Body: BlueprintCheck{
				Errors: problems(v.Errors), Warnings: warnings(v.Warnings), RefInputs: v.RefInputs, Scope: v.Scope, Graph: v.Graph,
			}}, nil
		})

	const folders = "/api/groups/{group_id}/blueprint-folders"

	huma.Register(api, op("createBlueprintFolder", http.MethodPost, folders, "Create a blueprint folder", http.StatusCreated, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *CreateBlueprintFolderInput) (*BlueprintFolderOutput, error) {
			return blueprintFolderOutput(svc.CreateFolder(ctx, grantedGroupID(ctx, in.GroupID), caller(ctx), in.Body.Name))
		})

	huma.Register(api, op("exportBlueprintFolder", http.MethodGet, folders+"/{folder_id}/file", "Download a blueprint folder as a file", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *FolderPathInput) (*BlueprintFileOutput, error) {
			return blueprintFileOutput(svc.ExportFolder(ctx, grantedGroupID(ctx, in.GroupID), in.FolderID))
		})

	huma.Register(api, op("updateBlueprintFolder", http.MethodPatch, folders+"/{folder_id}", "Rename, enable or disable a blueprint folder", 0, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *UpdateBlueprintFolderInput) (*BlueprintFolderOutput, error) {
			return blueprintFolderOutput(svc.UpdateFolder(ctx, grantedGroupID(ctx, in.GroupID), in.FolderID, blueprint.FolderPatch{
				Name: in.Body.Name, Enabled: in.Body.Enabled,
			}))
		})

	huma.Register(api, op("deleteBlueprintFolder", http.MethodDelete, folders+"/{folder_id}", "Delete a blueprint folder and the blueprints in it", http.StatusNoContent, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *FolderPathInput) (*struct{}, error) {
			return nil, mapErr(svc.DeleteFolder(ctx, grantedGroupID(ctx, in.GroupID), in.FolderID))
		})

	huma.Register(api, op("setBlueprintLayout", http.MethodPut, "/api/groups/{group_id}/blueprint-layout", "Set the order of all folders and blueprints at once", 0, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *SetBlueprintLayoutInput) (*BlueprintLayoutOutput, error) {
			layout := make([]blueprint.LayoutFolder, len(in.Body.Folders))
			for i, f := range in.Body.Folders {
				layout[i] = blueprint.LayoutFolder{ID: f.ID, BlueprintIDs: f.BlueprintIDs}
			}
			v, err := svc.SetLayout(ctx, grantedGroupID(ctx, in.GroupID), layout)
			if err != nil {
				return nil, mapErr(err)
			}
			return &BlueprintLayoutOutput{Body: blueprintLayout(v)}, nil
		})

	huma.Register(api, op("listBlueprintTraces", http.MethodGet, base+"/{blueprint_id}/traces", "List a blueprint's recent temporary execution logs, newest first", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *ListBlueprintTracesInput) (*BlueprintTracesOutput, error) {
			if _, err := svc.Get(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID); err != nil {
				return nil, mapErr(err)
			}
			ts, total, err := recs.ListTraces(ctx, in.BlueprintID, in.Event, in.Offset(), in.Limit)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &BlueprintTracesOutput{Body: BlueprintTraceList{Items: make([]BlueprintTraceSummary, len(ts)), Total: int64(total)}}
			for i, t := range ts {
				out.Body.Items[i] = BlueprintTraceSummary{
					ID: t.ID, StartedAt: t.StartedAt, Outcome: t.Outcome, KeptFor: t.KeptFor, Event: t.Event, Edited: t.Edited, Recorded: t.Recorded, FailedNode: t.FailedNode, Error: t.Error, QueuedMS: t.QueuedMS,
				}
			}
			return out, nil
		})

	huma.Register(api, op("clearBlueprintTraces", http.MethodDelete, base+"/{blueprint_id}/traces", "Delete all of a blueprint's temporary execution logs", http.StatusNoContent, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *BlueprintPathInput) (*struct{}, error) {
			return nil, clearTraces(ctx, svc, recs, grantedGroupID(ctx, in.GroupID), in.BlueprintID)
		})

	huma.Register(api, op("getBlueprintTrace", http.MethodGet, base+"/{blueprint_id}/traces/{trace_id}", "Get a temporary execution log with the graph it ran", 0, authz.ActionGroupBlueprintsView),
		func(ctx context.Context, in *BlueprintTracePathInput) (*BlueprintTraceOutput, error) {
			gid := grantedGroupID(ctx, in.GroupID)
			if _, err := svc.Get(ctx, gid, in.BlueprintID); err != nil {
				return nil, mapErr(err)
			}
			t, err := recs.GetTrace(ctx, in.BlueprintID, in.TraceID)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &BlueprintTraceOutput{Body: BlueprintTrace{Trace: *t}}
			g, err := svc.VersionGraph(ctx, gid, t.VersionID)
			switch {
			case err == nil:
				out.Body.Graph = &g
			case !errors.Is(err, store.ErrNotFound):
				return nil, mapErr(err)
			}
			return out, nil
		})

	const gc = "/api/groups/{group_id}/blueprint-gc"

	huma.Register(api, op("previewBlueprintGC", http.MethodGet, gc, "Count the group's old blueprint versions that can be deleted", 0, authz.ActionGroupBlueprintsGC),
		func(ctx context.Context, in *GroupPathInput) (*BlueprintGCPreviewOutput, error) {
			n, err := svc.PreviewGC(ctx, grantedGroupID(ctx, in.GroupID))
			if err != nil {
				return nil, mapErr(err)
			}
			return &BlueprintGCPreviewOutput{Body: BlueprintGCPreview{Versions: n}}, nil
		})

	huma.Register(api, op("runBlueprintGC", http.MethodPost, gc, "Delete the group's old blueprint versions", 0, authz.ActionGroupBlueprintsGC),
		func(ctx context.Context, in *GroupPathInput) (*BlueprintGCRunOutput, error) {
			n, err := svc.RunGC(ctx, grantedGroupID(ctx, in.GroupID))
			if err != nil {
				return nil, mapErr(err)
			}
			return &BlueprintGCRunOutput{Body: BlueprintGCRun{Deleted: n}}, nil
		})
}
