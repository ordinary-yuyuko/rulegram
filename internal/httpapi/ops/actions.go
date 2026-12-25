package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/userbots"
)

type ActionLogTarget struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type ActionLogItem struct {
	ID            int64            `json:"id"`
	CreatedAt     time.Time        `json:"created_at"`
	Source        string           `json:"source" enum:"blueprint,group_setting"`
	BlueprintID   *int64           `json:"blueprint_id" nullable:"true"`
	BlueprintName *string          `json:"blueprint_name" nullable:"true"`
	Version       *int             `json:"version" nullable:"true"`
	NodeID        *string          `json:"node_id" nullable:"true"`
	NodeName      *string          `json:"node_name" nullable:"true"`
	ServiceKind   *string          `json:"service_kind" enum:"join,leave,pin,chat_info,video_chat,auto_delete_timer" nullable:"true"`
	Action        string           `json:"action" enum:"delete_message,kick,ban,mute,send_message,dm_admins,approve_join_request,decline_join_request,delete_service_message,delete_sent_message"`
	Effective     *string          `json:"effective" nullable:"true"`
	Target        *ActionLogTarget `json:"target" required:"false" doc:"The participant or recipient; null when there is none"`
	MessageID     *int64           `json:"message_id" nullable:"true"`
	Seconds       *int             `json:"seconds" nullable:"true"`
	DeleteAfter   *int             `json:"delete_after" nullable:"true"`
	Merged        *int             `json:"merged" nullable:"true"`
	Result        string           `json:"result" enum:"ok,failed,undelivered,rate_limited"`
	Reason        *string          `json:"reason" nullable:"true"`
	Permission    bool             `json:"permission"`
	Raw           *string          `json:"raw" nullable:"true"`
	RecordID      *int64           `json:"record_id" nullable:"true"`
	Bot           *ExecBot         `json:"bot" doc:"The bot that acted"`
}

type ListActionLogsInput struct {
	GroupID         int64  `path:"group_id"`
	Action          string `query:"action" enum:"delete_message,kick,ban,mute,send_message,dm_admins,approve_join_request,decline_join_request,delete_service_message,delete_sent_message" doc:"Only rows of this action"`
	Result          string `query:"result" enum:"ok,failed,undelivered,rate_limited" doc:"Only rows with this result"`
	PageNumberInput        //nolint:embeddedstructfieldcheck // field order sets the OpenAPI parameter order
}

type ActionLogsOutput struct {
	Body NumberedPage[ActionLogItem]
}

type ActionFailureItem struct {
	Source        string    `json:"source" enum:"blueprint,group_setting"`
	BlueprintID   *int64    `json:"blueprint_id" nullable:"true"`
	BlueprintName *string   `json:"blueprint_name" nullable:"true"`
	Reason        string    `json:"reason"`
	Count         int64     `json:"count"`
	LastAt        time.Time `json:"last_at"`
}

type ActionFailuresOutput struct {
	Body struct {
		Items []ActionFailureItem `json:"items"`
	}
}

func actionLogItem(it actions.LogItem) ActionLogItem {
	out := ActionLogItem{
		ID: it.ID, CreatedAt: it.CreatedAt.UTC(), Source: it.Source, BlueprintID: it.BlueprintID, BlueprintName: it.BlueprintName,
		Version: it.Version, NodeID: it.NodeID, NodeName: it.NodeName, ServiceKind: it.ServiceKind, Action: it.Action,
		Effective: it.Effective, MessageID: it.MessageID, Seconds: it.Seconds, DeleteAfter: it.DeleteAfter, Merged: it.Merged,
		Result: it.Result, Reason: it.Reason, Permission: it.Permission, Raw: it.Raw, RecordID: it.RecordID,
	}
	if it.Target != nil {
		out.Target = &ActionLogTarget{ID: it.Target.ID, Name: it.Target.Name}
	}
	return out
}

func RegisterActions(api huma.API, svc *actions.Service, ubs *userbots.Service, bot BotStatus) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, path, summary string) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: http.MethodGet, Path: path, Summary: summary,
			Tags: []string{"actions"}, Errors: errs,
		}, authz.ActionGroupActionsView)
	}

	huma.Register(api, op("listActionLogs", "/api/groups/{group_id}/action-logs", "List a group's action logs, newest first"),
		func(ctx context.Context, in *ListActionLogsInput) (*ActionLogsOutput, error) {
			rows, total, err := svc.List(ctx, grantedGroupID(ctx, in.GroupID), actions.LogFilter{Action: in.Action, Result: in.Result}, in.Offset(), in.Limit)
			if err != nil {
				return nil, mapErr(err)
			}
			page := NumberedPage[ActionLogItem]{Items: make([]ActionLogItem, 0, len(rows)), Total: total}
			refs := make([]execRef, len(rows))
			for i, r := range rows {
				refs[i] = execRef{r.BotID, r.BotOwnerTgID}
			}
			bots, err := execBots(ctx, ubs, bot, refs)
			if err != nil {
				return nil, mapErr(err)
			}
			for i, r := range rows {
				it := actionLogItem(r)
				it.Bot = bots[i]
				page.Items = append(page.Items, it)
			}
			return &ActionLogsOutput{Body: page}, nil
		})

	huma.Register(api, op("listActionFailures", "/api/groups/{group_id}/action-failures", "List the last 24 hours of permission failures, grouped by source and missing right"),
		func(ctx context.Context, in *GroupPathInput) (*ActionFailuresOutput, error) {
			fs, err := svc.PermissionFailures(ctx, grantedGroupID(ctx, in.GroupID))
			if err != nil {
				return nil, mapErr(err)
			}
			out := &ActionFailuresOutput{}
			out.Body.Items = make([]ActionFailureItem, 0, len(fs))
			for _, f := range fs {
				out.Body.Items = append(out.Body.Items, ActionFailureItem{
					Source: f.Source, BlueprintID: f.BlueprintID, BlueprintName: f.BlueprintName, Reason: f.Reason, Count: f.Count, LastAt: f.LastAt.UTC(),
				})
			}
			return out, nil
		})
}
