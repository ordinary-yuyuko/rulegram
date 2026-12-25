package ops

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

type ExecutionRecordItem struct {
	ID            int64     `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	BlueprintID   int64     `json:"blueprint_id"`
	BlueprintName string    `json:"blueprint_name"`
	Version       int       `json:"version"`
	Event         string    `json:"event" enum:"message,member_join,join_request"`
	Trigger       string    `json:"trigger"`
	Edited        bool      `json:"edited"`
	Labels        []string  `json:"labels" doc:"In the order they were added"`
	Summary       Summary   `json:"summary"`
	Bot           *ExecBot  `json:"bot" doc:"The bot that ran it"`
}

type Summary struct {
	Excerpt string                  `json:"excerpt"`
	Subject *records.Subject        `json:"subject"`
	Answers []records.AnswerSummary `json:"answers"`
	Link    *string                 `json:"link"`
	Failed  *records.FailedSummary  `json:"failed" required:"false" doc:"null unless the execution failed; the failed step's node name, category and reason"`
}

type ExecutionRecordDetail struct {
	ExecutionRecordItem

	Trace records.Trace   `json:"trace"`
	Graph blueprint.Graph `json:"graph"`
}

type ListExecutionRecordsInput struct {
	GroupID         int64     `path:"group_id"`
	BlueprintID     int64     `query:"blueprint_id" doc:"Only records of this blueprint"`
	Event           string    `query:"event" enum:"message,member_join,join_request" doc:"Only records of this event kind"`
	Label           []string  `query:"label,explode" maxItems:"10" doc:"Only records with any of these labels"`
	Since           time.Time `query:"since" doc:"Only records created at or after this time"`
	Until           time.Time `query:"until" doc:"Only records created at or before this time"`
	PageNumberInput           //nolint:embeddedstructfieldcheck // field order sets the OpenAPI parameter order
}

type ExecutionRecordPathInput struct {
	GroupID  int64 `path:"group_id"`
	RecordID int64 `path:"record_id"`
}

type ExecutionRecordByTraceInput struct {
	GroupID int64  `path:"group_id"`
	TraceID string `path:"trace_id" doc:"An execution ID, {task ID}-{blueprint ID}"`
}

type ExecutionRecordRef struct {
	RecordID int64 `json:"record_id"`
}

type ExecutionRecordRefOutput struct{ Body ExecutionRecordRef }

type DeleteExecutionRecordsFilter struct {
	BlueprintID int64      `json:"blueprint_id,omitempty" required:"false" doc:"Only records of this blueprint"`
	Event       string     `json:"event,omitempty" required:"false" enum:"message,member_join,join_request" doc:"Only records of this event kind"`
	Labels      []string   `json:"labels,omitempty" required:"false" maxItems:"10" doc:"Only records with any of these labels"`
	Since       *time.Time `json:"since,omitempty" required:"false" doc:"Only records created at or after this time"`
	Until       *time.Time `json:"until,omitempty" required:"false" doc:"Only records created at or before this time"`
}

type DeleteExecutionRecordsInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct {
		IDs    []int64                       `json:"ids,omitempty" required:"false" doc:"1 to 100 record IDs; give either ids or filter"`
		Filter *DeleteExecutionRecordsFilter `json:"filter,omitempty" required:"false" doc:"Same meaning as listExecutionRecords' query; {} is every record of the group"`
		MaxID  int64                         `json:"max_id,omitempty" required:"false" doc:"With filter: only records with an ID up to this one"`
	}
}

type DeletedExecutionRecords struct {
	Deleted   int   `json:"deleted"`
	Remaining int64 `json:"remaining" doc:"Records still matching the filter up to max_id; 0 when deleting by ids"`
}

type DeleteExecutionRecordsOutput struct{ Body DeletedExecutionRecords }

type ExecutionRecordsOutput struct {
	Body NumberedPage[ExecutionRecordItem]
}
type ExecutionRecordOutput struct{ Body ExecutionRecordDetail }

func recordFilter(in *ListExecutionRecordsInput) store.RecordFilter {
	var f store.RecordFilter
	if in.BlueprintID != 0 {
		f.BlueprintID = &in.BlueprintID
	}
	f.Event = in.Event
	f.Labels = in.Label
	if !in.Since.IsZero() {
		f.Since = &in.Since
	}
	if !in.Until.IsZero() {
		f.Until = &in.Until
	}
	return f
}

func recordItem(id int64, createdAt time.Time, blueprintID int64, blueprintName string, version int, event, trigger string, edited bool, labels []string, summary string) (ExecutionRecordItem, error) {
	it := ExecutionRecordItem{
		ID: id, CreatedAt: createdAt.UTC(), BlueprintID: blueprintID, BlueprintName: blueprintName, Version: version,
		Event: event, Trigger: trigger, Edited: edited, Labels: labels,
	}
	if err := json.Unmarshal([]byte(summary), &it.Summary); err != nil {
		return it, err
	}
	if it.Summary.Answers == nil {
		it.Summary.Answers = []records.AnswerSummary{}
	}
	return it, nil
}

func RegisterRecords(api huma.API, svc *records.Service, bps *blueprint.Service, ubs *userbots.Service, bot BotStatus) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, path, summary string) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: http.MethodGet, Path: path, Summary: summary,
			Tags: []string{"records"}, Errors: errs,
		}, authz.ActionGroupRecordsView)
	}
	const base = "/api/groups/{group_id}/records"

	huma.Register(api, op("listExecutionRecords", base, "List a group's execution records, newest first"),
		func(ctx context.Context, in *ListExecutionRecordsInput) (*ExecutionRecordsOutput, error) {
			rs, total, err := svc.ListRecords(ctx, grantedGroupID(ctx, in.GroupID), recordFilter(in), in.Offset(), in.Limit)
			if err != nil {
				return nil, mapErr(err)
			}
			page := NumberedPage[ExecutionRecordItem]{Items: []ExecutionRecordItem{}, Total: total}
			refs := make([]execRef, len(rs))
			for i, r := range rs {
				refs[i] = execRef{r.BotID, r.BotOwnerTgID}
			}
			bots, err := execBots(ctx, ubs, bot, refs)
			if err != nil {
				return nil, mapErr(err)
			}
			for i, r := range rs {
				it, err := recordItem(r.ID, r.CreatedAt, r.BlueprintID, r.BlueprintName, r.Version, r.Event, r.Trigger, r.Edited, r.Labels, r.Summary)
				if err != nil {
					return nil, mapErr(err)
				}
				it.Bot = bots[i]
				page.Items = append(page.Items, it)
			}
			return &ExecutionRecordsOutput{Body: page}, nil
		})

	huma.Register(api, op("getExecutionRecord", base+"/{record_id}", "Get an execution record with its trace and the graph it ran"),
		func(ctx context.Context, in *ExecutionRecordPathInput) (*ExecutionRecordOutput, error) {
			gid := grantedGroupID(ctx, in.GroupID)
			r, tr, err := svc.GetRecord(ctx, gid, in.RecordID)
			if err != nil {
				return nil, mapErr(err)
			}
			g, err := bps.VersionGraph(ctx, gid, r.VersionID)
			if err != nil {
				return nil, mapErr(err)
			}
			it, err := recordItem(r.ID, r.CreatedAt, r.BlueprintID, r.BlueprintName, tr.Version, r.Event, r.Trigger, r.Edited, tr.Labels, r.Summary)
			if err != nil {
				return nil, mapErr(err)
			}
			bots, err := execBots(ctx, ubs, bot, []execRef{{r.BotID, r.BotOwnerTgID}})
			if err != nil {
				return nil, mapErr(err)
			}
			it.Bot = bots[0]
			return &ExecutionRecordOutput{Body: ExecutionRecordDetail{ExecutionRecordItem: it, Trace: *tr, Graph: g}}, nil
		})

	huma.Register(api, Action(huma.Operation{
		OperationID: "deleteExecutionRecords", Method: http.MethodPost, Path: base + "/delete",
		Summary: "Delete a group's execution records by ID, or up to 500 matching a filter at a time",
		Tags:    []string{"records"}, Errors: errs,
	}, authz.ActionGroupRecordsDelete),
		func(ctx context.Context, in *DeleteExecutionRecordsInput) (*DeleteExecutionRecordsOutput, error) {
			q := records.DeleteQuery{IDs: in.Body.IDs, MaxID: in.Body.MaxID}
			if f := in.Body.Filter; f != nil {
				q.Filter = &store.RecordFilter{Event: f.Event, Labels: f.Labels, Since: f.Since, Until: f.Until}
				if f.BlueprintID != 0 {
					q.Filter.BlueprintID = &f.BlueprintID
				}
			}
			n, rem, err := svc.Delete(ctx, grantedGroupID(ctx, in.GroupID), q)
			if err != nil {
				return nil, mapErr(err)
			}
			return &DeleteExecutionRecordsOutput{Body: DeletedExecutionRecords{Deleted: n, Remaining: rem}}, nil
		})

	huma.Register(api, op("findExecutionRecordByTrace", base+"/by-trace/{trace_id}", "Find the newest execution record an execution left in this group"),
		func(ctx context.Context, in *ExecutionRecordByTraceInput) (*ExecutionRecordRefOutput, error) {
			id, err := svc.FindByTrace(ctx, grantedGroupID(ctx, in.GroupID), in.TraceID)
			if err != nil {
				return nil, mapErr(err)
			}
			return &ExecutionRecordRefOutput{Body: ExecutionRecordRef{RecordID: id}}, nil
		})
}
