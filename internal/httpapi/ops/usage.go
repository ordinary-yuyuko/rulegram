package ops

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/retention"
)

type UsageQueryInput struct {
	From            string `query:"from" required:"true" doc:"First day, YYYY-MM-DD in quota.timezone, inclusive"`
	To              string `query:"to" required:"true" doc:"Last day, YYYY-MM-DD in quota.timezone, inclusive; at most 92 days after from"`
	LLMUpstreamKind string `query:"llm_upstream_kind" enum:"platform,group" doc:"Only this kind of LLM upstream; give together with llm_upstream_id"`
	LLMUpstreamID   int64  `query:"llm_upstream_id" doc:"Only this LLM upstream; give together with llm_upstream_kind"`
}

type RootUsageInput struct {
	UsageQueryInput

	GroupID int64 `query:"group_id" doc:"Only this group"`
}

type GroupUsageInput struct {
	GroupID         int64 `path:"group_id"`
	UsageQueryInput       //nolint:embeddedstructfieldcheck // field order sets the OpenAPI parameter order
}

type UsageLLMUpstreamRef struct {
	Kind string `json:"kind" enum:"platform,group"`
	ID   int64  `json:"id"`
}

type UsageRow struct {
	Day             string              `json:"day" doc:"YYYY-MM-DD in timezone"`
	GroupID         int64               `json:"group_id"`
	LLMUpstream     UsageLLMUpstreamRef `json:"llm_upstream"`
	QuotaUnit       *string             `json:"quota_unit" nullable:"true" enum:"calls,tokens" doc:"Unit of this group's effective quota on this platform LLM upstream; null when unlimited, zero, or a group LLM upstream"`
	Source          string              `json:"source" enum:"blueprint,dry_run"`
	Requests        int64               `json:"requests"`
	OK              int64               `json:"ok"`
	InputTokens     int64               `json:"input_tokens"`
	OutputTokens    int64               `json:"output_tokens"`
	CacheTokens     int64               `json:"cache_tokens" doc:"Cache-read tokens; not part of input_tokens"`
	NoTokenRequests int64               `json:"no_token_requests" doc:"Successful requests that reported no token counts"`
}

type UsageGroup struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type UsageLLMUpstream struct {
	Kind string `json:"kind" enum:"platform,group"`
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type UsageBody struct {
	Timezone      string             `json:"timezone"`
	Rows          []UsageRow         `json:"rows"`
	Groups        []UsageGroup       `json:"groups" doc:"Groups seen in rows; a missing one was deleted"`
	LLMUpstreams  []UsageLLMUpstream `json:"llm_upstreams" doc:"LLM upstreams seen in rows; a missing one was deleted"`
	RetentionDays *int               `json:"retention_days" required:"false" nullable:"true" doc:"Days usage records are kept; null is unlimited"`
	RetainedFrom  *string            `json:"retained_from" required:"false" nullable:"true" doc:"Earliest day, YYYY-MM-DD in timezone, whose usage is still all there; null when unlimited"`
}

type UsageOutput struct {
	Body UsageBody
}

func usageInvalid(fields ...llmupstreams.FieldError) error {
	details := make([]error, 0, len(fields))
	for _, f := range fields {
		details = append(details, &huma.ErrorDetail{Location: "query." + f.Field, Message: f.Code})
	}
	return huma.ErrorWithHeaders(huma.NewError(http.StatusUnprocessableEntity, "", details...),
		http.Header{"X-Madoumaki-Reason": {llmupstreams.ReasonInvalidInput}})
}

func usageQuery(in UsageQueryInput) (llmupstreams.UsageQuery, error) {
	var q llmupstreams.UsageQuery
	var fe []llmupstreams.FieldError
	var err error
	if q.From, err = time.Parse(time.DateOnly, in.From); err != nil {
		fe = append(fe, llmupstreams.FieldError{Field: "from", Code: "invalid_date"})
	}
	if q.To, err = time.Parse(time.DateOnly, in.To); err != nil {
		fe = append(fe, llmupstreams.FieldError{Field: "to", Code: "invalid_date"})
	}
	switch {
	case in.LLMUpstreamKind != "" && in.LLMUpstreamID != 0:
		q.Upstream = &llmupstreams.LLMUpstreamRef{Kind: in.LLMUpstreamKind, ID: in.LLMUpstreamID}
	case in.LLMUpstreamKind != "":
		fe = append(fe, llmupstreams.FieldError{Field: "llm_upstream_id", Code: llmupstreams.CodeRequired})
	case in.LLMUpstreamID != 0:
		fe = append(fe, llmupstreams.FieldError{Field: "llm_upstream_kind", Code: llmupstreams.CodeRequired})
	}
	if len(fe) > 0 {
		return q, usageInvalid(fe...)
	}
	return q, nil
}

func withRetention(ctx context.Context, ret *retention.Service, out *UsageOutput, err error) (*UsageOutput, error) {
	if err != nil {
		return nil, err
	}
	days, from, err := ret.UsageRetention(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	if days != retention.Unlimited {
		out.Body.RetentionDays, out.Body.RetainedFrom = &days, &from
	}
	return out, nil
}

func usageOutput(v llmupstreams.UsageView, err error) (*UsageOutput, error) {
	var oe *llmupstreams.OpError
	if errors.As(err, &oe) && oe.Reason == llmupstreams.ReasonInvalidInput {
		return nil, usageInvalid(oe.Fields...)
	}
	if err != nil {
		return nil, mapErr(err)
	}
	b := UsageBody{Timezone: v.Timezone, Rows: make([]UsageRow, len(v.Rows)), Groups: make([]UsageGroup, len(v.Groups)), LLMUpstreams: make([]UsageLLMUpstream, len(v.Upstreams))}
	for i, r := range v.Rows {
		b.Rows[i] = UsageRow{
			Day: r.Day, GroupID: r.GroupID, LLMUpstream: UsageLLMUpstreamRef{Kind: r.Upstream.Kind, ID: r.Upstream.ID}, Source: r.Source,
			Requests: r.Requests, OK: r.OK, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CacheTokens: r.CacheTokens, NoTokenRequests: r.NoTokens,
		}
		if r.QuotaUnit != "" {
			u := r.QuotaUnit
			b.Rows[i].QuotaUnit = &u
		}
	}
	for i, g := range v.Groups {
		b.Groups[i] = UsageGroup{ID: g.ID, Title: g.Title}
	}
	for i, u := range v.Upstreams {
		b.LLMUpstreams[i] = UsageLLMUpstream{Kind: u.Kind, ID: u.ID, Name: u.Name}
	}
	return &UsageOutput{Body: b}, nil
}

func RegisterUsage(api huma.API, svc *llmupstreams.Service, ret *retention.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}

	huma.Register(api, Action(huma.Operation{
		OperationID: "getRootUsage", Method: http.MethodGet, Path: "/api/root/usage", Summary: "Summarize LLM usage by day, group, LLM upstream and source",
		Tags: []string{"root"}, Errors: errs,
	}, authz.ActionInstanceLLMUpstreams),
		func(ctx context.Context, in *RootUsageInput) (*UsageOutput, error) {
			q, err := usageQuery(in.UsageQueryInput)
			if err != nil {
				return nil, err
			}
			if in.GroupID != 0 {
				gid := in.GroupID
				q.GroupID = &gid
			}
			out, err := usageOutput(svc.Usage(ctx, q))
			return withRetention(ctx, ret, out, err)
		})

	huma.Register(api, Action(huma.Operation{
		OperationID: "getGroupUsage", Method: http.MethodGet, Path: "/api/groups/{group_id}/usage", Summary: "Summarize a group's LLM usage by day, LLM upstream and source",
		Tags: []string{"groups"}, Errors: errs,
	}, authz.ActionGroupLLMUpstreamsView),
		func(ctx context.Context, in *GroupUsageInput) (*UsageOutput, error) {
			q, err := usageQuery(in.UsageQueryInput)
			if err != nil {
				return nil, err
			}
			gid := grantedGroupID(ctx, in.GroupID)
			q.GroupID = &gid
			out, err := usageOutput(svc.Usage(ctx, q))
			return withRetention(ctx, ret, out, err)
		})
}
