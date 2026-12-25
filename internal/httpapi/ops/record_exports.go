package ops

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"

	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/recordexports"
	"github.com/madousho-ai/madoumaki/internal/store"
)

type RecordExportLimit struct {
	Mode string `json:"mode" enum:"all,newest,oldest"`
	N    int    `json:"n,omitempty" required:"false" doc:"At least 1 unless mode is all"`
}

type RecordExportQueryBody struct {
	Filter DeleteExecutionRecordsFilter `json:"filter,omitzero" required:"false" doc:"Which records; {} is all"`
	Limit  RecordExportLimit            `json:"limit"`
}

type PreviewRecordExportInput struct {
	GroupID int64 `path:"group_id"`
	Body    RecordExportQueryBody
}

type RecordExportPreviewBody struct {
	Matched    int64 `json:"matched"`
	WillExport int64 `json:"will_export"`
}

type RecordExportPreviewOutput struct {
	Body RecordExportPreviewBody
}

type CreateRecordExportBody struct {
	Filter     DeleteExecutionRecordsFilter `json:"filter,omitzero" required:"false" doc:"Which records; {} is all"`
	Limit      RecordExportLimit            `json:"limit"`
	WithImages bool                         `json:"with_images,omitempty" required:"false"`
	Redaction  *[]string                    `json:"redaction,omitempty" required:"false" nullable:"true" doc:"null is no redaction"`
}

type CreateRecordExportInput struct {
	GroupID int64 `path:"group_id"`
	Body    CreateRecordExportBody
}

type RecordExportSubmitter struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type RecordExportBody struct {
	ID                int64                        `json:"id"`
	SubmittedAt       time.Time                    `json:"submitted_at"`
	SubmittedBy       *RecordExportSubmitter       `json:"submitted_by" required:"false" doc:"null when the submitter is unknown"`
	Filter            DeleteExecutionRecordsFilter `json:"filter"`
	Limit             RecordExportLimit            `json:"limit"`
	WithImages        bool                         `json:"with_images"`
	Redaction         *[]string                    `json:"redaction" nullable:"true"`
	Status            string                       `json:"status" enum:"queued,running,ready,expired,deleted,failed,canceled"`
	FailReason        *string                      `json:"fail_reason" nullable:"true" enum:"too_large,empty,unreadable,system"`
	CountsTowardLimit bool                         `json:"counts_toward_limit"`
	Ahead             *int64                       `json:"ahead" nullable:"true" doc:"Queued exports ahead of this one across the instance; only while queued"`
	Matched           int64                        `json:"matched"`
	Progress          int64                        `json:"progress" doc:"Records written so far while running"`
	Records           *int64                       `json:"records" nullable:"true"`
	SkippedRecords    *int64                       `json:"skipped_records" nullable:"true"`
	Images            *int64                       `json:"images" nullable:"true"`
	SkippedImages     *int64                       `json:"skipped_images" nullable:"true"`
	SizeBytes         *int64                       `json:"size_bytes" nullable:"true"`
	ExpiresAt         *time.Time                   `json:"expires_at" nullable:"true"`
}

func (RecordExportBody) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	if p := s.Properties["fail_reason"]; p != nil && !slices.Contains(p.Enum, nil) {
		p.Enum = append(p.Enum, nil)
	}
	return s
}

type RecordExportOutput struct {
	Body RecordExportBody
}

type ListRecordExportsInput struct {
	GroupID int64 `path:"group_id"`
	Page    int   `query:"page" default:"1" minimum:"1" maximum:"1000000" doc:"1-based page number"`
	Limit   int   `query:"limit" default:"20" minimum:"1" maximum:"100"`
}

type RecordExportQuota struct {
	Limit    int       `json:"limit" doc:"-1 is unlimited"`
	Period   string    `json:"period" enum:"day,week"`
	Used     int64     `json:"used"`
	ResetsAt time.Time `json:"resets_at"`
}

type RecordExportWindow struct {
	Start      string     `json:"start"`
	End        string     `json:"end"`
	Timezone   string     `json:"timezone"`
	Open       bool       `json:"open"`
	NextOpenAt *time.Time `json:"next_open_at" nullable:"true"`
}

type RecordExportListBody struct {
	Items    []RecordExportBody `json:"items"`
	Total    int64              `json:"total"`
	Page     int                `json:"page"`
	Limit    int                `json:"limit"`
	Quota    RecordExportQuota  `json:"quota"`
	Window   RecordExportWindow `json:"window"`
	MaxBytes int64              `json:"max_bytes"`
}

type RecordExportListOutput struct {
	Body RecordExportListBody
}

type RecordExportPathInput struct {
	GroupID  int64 `path:"group_id"`
	ExportID int64 `path:"export_id"`
}

type RecordExportDelegationBody struct {
	Enabled bool `json:"enabled"`
}

type SetRecordExportDelegationInput struct {
	GroupID int64 `path:"group_id"`
	Body    RecordExportDelegationBody
}

type RecordExportDelegationOutput struct {
	Body RecordExportDelegationBody
}

func recordExportFilterIn(f DeleteExecutionRecordsFilter) recordexports.Filter {
	return recordexports.Filter{BlueprintID: f.BlueprintID, Event: f.Event, Labels: f.Labels, Since: f.Since, Until: f.Until}
}

func recordExportQuery(f DeleteExecutionRecordsFilter, l RecordExportLimit) recordexports.Query {
	return recordexports.Query{Filter: recordExportFilterIn(f), Limit: recordexports.Limit{Mode: l.Mode, N: l.N}}
}

func recordExportBody(e recordexports.Export) RecordExportBody {
	b := RecordExportBody{
		ID: e.ID, SubmittedAt: e.SubmittedAt,
		Filter: DeleteExecutionRecordsFilter{BlueprintID: e.Filter.BlueprintID, Event: e.Filter.Event, Labels: e.Filter.Labels, Since: e.Filter.Since, Until: e.Filter.Until},
		Limit:  RecordExportLimit{Mode: e.Limit.Mode, N: e.Limit.N}, WithImages: e.WithImages, Redaction: e.Redaction,
		Status: e.Status, CountsTowardLimit: e.CountsTowardLimit, Ahead: e.Ahead, Matched: e.Matched, Progress: e.Progress,
		Records: e.Records, SkippedRecords: e.SkippedRecords, Images: e.Images, SkippedImages: e.SkippedImages,
		SizeBytes: e.SizeBytes, ExpiresAt: e.ExpiresAt,
	}
	if e.SubmittedBy != nil {
		b.SubmittedBy = &RecordExportSubmitter{ID: e.SubmittedBy.ID, Name: e.SubmittedBy.Name}
	}
	if e.FailReason != "" {
		r := e.FailReason
		b.FailReason = &r
	}
	return b
}

func recordExportErr(svc *recordexports.Service, e *recordexports.OpError) error {
	h := http.Header{"X-Madoumaki-Reason": {e.Reason}}
	switch e.Reason {
	case recordexports.ReasonInvalidInput:
		details := make([]error, 0, len(e.Fields))
		for _, f := range e.Fields {
			loc := "body"
			if f.Field != "" {
				loc = "body." + f.Field
			}
			details = append(details, &huma.ErrorDetail{Location: loc, Message: f.Code})
		}
		return huma.ErrorWithHeaders(huma.NewError(http.StatusUnprocessableEntity, "invalid input", details...), h)
	case recordexports.ReasonRateLimited:
		now := time.Now()
		if svc != nil {
			now = svc.Now()
		}
		return tooMany("export limit reached", e.ResetsAt.Sub(now), h)
	case recordexports.ReasonNothingToExport:
		return huma.ErrorWithHeaders(huma.NewError(http.StatusUnprocessableEntity, "no records match"), h)
	case recordexports.ReasonBackendUnavailable:
		return huma.ErrorWithHeaders(huma.Error503ServiceUnavailable("storage backend unavailable"), h)
	}
	return huma.ErrorWithHeaders(huma.Error409Conflict(e.Reason), h)
}

func recordExportFail(svc *recordexports.Service, err error) error {
	if oe, ok := errors.AsType[*recordexports.OpError](err); ok {
		return recordExportErr(svc, oe)
	}
	return mapErr(err)
}

func RegisterRecordExports(api huma.API, svc *recordexports.Service, grp *groups.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusTooManyRequests, http.StatusServiceUnavailable}
	op := func(id, method, path, summary string, status int, action string) huma.Operation {
		return Action(huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary,
			Tags: []string{"record-exports"}, Errors: errs, DefaultStatus: status,
		}, action)
	}
	fail := func(err error) error { return recordExportFail(svc, err) }
	const base = "/api/groups/{group_id}/record-exports"

	huma.Register(api, op("previewRecordExport", http.MethodPost, base+"/preview", "Count the records an export would contain", 0, authz.ActionGroupRecordsExport),
		func(ctx context.Context, in *PreviewRecordExportInput) (*RecordExportPreviewOutput, error) {
			p, err := svc.Preview(ctx, grantedGroupID(ctx, in.GroupID), recordExportQuery(in.Body.Filter, in.Body.Limit))
			if err != nil {
				return nil, fail(err)
			}
			return &RecordExportPreviewOutput{Body: RecordExportPreviewBody{Matched: p.Matched, WillExport: p.WillExport}}, nil
		})

	huma.Register(api, op("createRecordExport", http.MethodPost, base, "Submit a record export", http.StatusCreated, authz.ActionGroupRecordsExport),
		func(ctx context.Context, in *CreateRecordExportInput) (*RecordExportOutput, error) {
			caller, _ := Caller(ctx)
			grant, _ := Granted(ctx)
			by := recordexports.Submitter{ID: caller.TelegramID}
			if cur, ok := auth.CurrentFrom(ctx); ok {
				by.Name = cur.User.DisplayName
			}
			recheck := func(g *store.Group) error {
				if caller.IsRoot || slices.Contains(authz.AllowedActions(caller, grant.AdminType, g), authz.ActionGroupRecordsExport) {
					return nil
				}
				return huma.Error403Forbidden("forbidden")
			}
			ex, err := svc.Submit(ctx, grantedGroupID(ctx, in.GroupID), by, recordexports.SubmitInput{
				Query: recordExportQuery(in.Body.Filter, in.Body.Limit), WithImages: in.Body.WithImages, Redaction: in.Body.Redaction,
			}, recheck)
			if err != nil {
				return nil, fail(err)
			}
			return &RecordExportOutput{Body: recordExportBody(ex)}, nil
		})

	huma.Register(api, op("listRecordExports", http.MethodGet, base, "List a group's record exports, newest first", 0, authz.ActionGroupRecordsExport),
		func(ctx context.Context, in *ListRecordExportsInput) (*RecordExportListOutput, error) {
			l, err := svc.List(ctx, grantedGroupID(ctx, in.GroupID), in.Page, in.Limit)
			if err != nil {
				return nil, fail(err)
			}
			out := &RecordExportListOutput{Body: RecordExportListBody{
				Items: make([]RecordExportBody, 0, len(l.Items)), Total: l.Total, Page: l.Page, Limit: l.Limit,
				Quota:    RecordExportQuota{Limit: l.Quota.Limit, Period: l.Quota.Period, Used: l.Quota.Used, ResetsAt: l.Quota.ResetsAt},
				Window:   RecordExportWindow{Start: l.Window.Start, End: l.Window.End, Timezone: l.Window.Timezone, Open: l.Window.Open, NextOpenAt: l.Window.NextOpenAt},
				MaxBytes: l.MaxBytes,
			}}
			for _, e := range l.Items {
				out.Body.Items = append(out.Body.Items, recordExportBody(e))
			}
			return out, nil
		})

	huma.Register(api, op("cancelRecordExport", http.MethodPost, base+"/{export_id}/cancel", "Cancel a queued record export", http.StatusNoContent, authz.ActionGroupRecordsExport),
		func(ctx context.Context, in *RecordExportPathInput) (*struct{}, error) {
			if err := svc.Cancel(ctx, grantedGroupID(ctx, in.GroupID), in.ExportID); err != nil {
				return nil, fail(err)
			}
			return nil, nil //nolint:nilnil // huma handler: nil output means an empty response
		})

	huma.Register(api, op("deleteRecordExport", http.MethodDelete, base+"/{export_id}", "Delete a ready record export before it expires", http.StatusNoContent, authz.ActionGroupRecordsExport),
		func(ctx context.Context, in *RecordExportPathInput) (*struct{}, error) {
			if err := svc.Delete(ctx, grantedGroupID(ctx, in.GroupID), in.ExportID); err != nil {
				return nil, fail(err)
			}
			return nil, nil //nolint:nilnil // huma handler: nil output means an empty response
		})

	dl := op("downloadRecordExport", http.MethodGet, base+"/{export_id}/download", "Download a ready record export", http.StatusOK, authz.ActionGroupRecordsExport)
	dl.Responses = map[string]*huma.Response{
		"200": {Description: "The zip file; Range is supported", Content: map[string]*huma.MediaType{
			"application/zip": {Schema: &huma.Schema{Type: "string", Format: "binary"}},
		}},
		"302": {Description: "Redirect to a short-lived link", Headers: map[string]*huma.Param{
			"Location": {Description: "Short-lived download link", Schema: &huma.Schema{Type: "string"}},
		}},
	}
	huma.Register(api, dl, func(ctx context.Context, in *RecordExportPathInput) (*huma.StreamResponse, error) {
		d, err := svc.Download(ctx, grantedGroupID(ctx, in.GroupID), in.ExportID)
		if err != nil {
			return nil, fail(err)
		}
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			r, w := humachi.Unwrap(hctx)
			w.Header().Set("Cache-Control", "no-store")
			if d.File == nil {
				w.Header().Set("Location", d.URL)
				w.WriteHeader(http.StatusFound)
				return
			}
			defer d.File.Close()
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": d.Name}))
			http.ServeContent(w, r, "", time.Time{}, d.File)
		}}, nil
	})

	huma.Register(api, Action(huma.Operation{
		OperationID: "setRecordExportDelegation", Method: http.MethodPut, Path: "/api/groups/{group_id}/record-export-delegation",
		Summary: "Allow or forbid a group's admins to export records", Tags: []string{"record-exports"},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable},
	}, authz.ActionGroupRecordsExportDelegate),
		func(ctx context.Context, in *SetRecordExportDelegationInput) (*RecordExportDelegationOutput, error) {
			if err := grp.SetRecordExportDelegation(ctx, grantedGroupID(ctx, in.GroupID), in.Body.Enabled); err != nil {
				return nil, mapErr(err)
			}
			return &RecordExportDelegationOutput{Body: RecordExportDelegationBody{Enabled: in.Body.Enabled}}, nil
		})
}
