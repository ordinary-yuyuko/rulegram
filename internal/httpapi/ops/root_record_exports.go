package ops

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/authz"
	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
)

type RecordExportBackend struct {
	ID   string `json:"id"`
	Type string `json:"type" enum:"local,s3"`
}

type RecordExportSettingsInputBody struct {
	WindowStart     string `json:"window_start" doc:"HH:MM in the quota timezone"`
	WindowEnd       string `json:"window_end" doc:"HH:MM; the same as window_start is all day"`
	Concurrency     int    `json:"concurrency" doc:"1-8"`
	BatchGapMinutes int    `json:"batch_gap_minutes" doc:"0-120"`
	LimitCount      int    `json:"limit_count" doc:"0-100; -1 is unlimited; 0 turns exports off"`
	LimitPeriod     string `json:"limit_period" doc:"day or week"`
	TTLDays         int    `json:"ttl_days" doc:"1-30"`
	MaxBytes        int64  `json:"max_bytes" doc:"104857600-10737418240"`
}

type RecordExportSettingsBody struct {
	RecordExportSettingsInputBody
	Timezone string               `json:"timezone" readOnly:"true"`
	Backend  *RecordExportBackend `json:"backend" required:"false" readOnly:"true" doc:"null when no backend is configured"`
}

type SetRecordExportSettingsInput struct {
	Body RecordExportSettingsInputBody
}

type RecordExportSettingsOutput struct {
	Body RecordExportSettingsBody
}

func RegisterRootRecordExports(api huma.API, svc *recordexports.Service, backend *RecordExportBackend) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable}
	op := func(id, method, summary string) huma.Operation {
		return Action(huma.Operation{OperationID: id, Method: method, Path: "/api/root/record-export-settings", Summary: summary,
			Tags: []string{"root"}, Errors: errs}, authz.ActionInstanceRecordExports)
	}
	read := func(ctx context.Context) (*RecordExportSettingsOutput, error) {
		s, err := svc.Settings(ctx)
		if err != nil {
			return nil, mapErr(err)
		}
		return &RecordExportSettingsOutput{Body: RecordExportSettingsBody{
			RecordExportSettingsInputBody: RecordExportSettingsInputBody{
				WindowStart: s.WindowStart, WindowEnd: s.WindowEnd, Concurrency: s.Concurrency, BatchGapMinutes: s.BatchGapMinutes,
				LimitCount: s.LimitCount, LimitPeriod: s.LimitPeriod, TTLDays: s.TTLDays, MaxBytes: s.MaxBytes,
			},
			Timezone: svc.Timezone(), Backend: backend,
		}}, nil
	}

	huma.Register(api, op("getRecordExportSettings", http.MethodGet, "Get the record export settings"),
		func(ctx context.Context, _ *struct{}) (*RecordExportSettingsOutput, error) { return read(ctx) })

	huma.Register(api, op("setRecordExportSettings", http.MethodPut, "Replace the record export settings"),
		func(ctx context.Context, in *SetRecordExportSettingsInput) (*RecordExportSettingsOutput, error) {
			caller, _ := Caller(ctx)
			b := in.Body
			if err := svc.SetSettings(ctx, recordexports.Settings{
				WindowStart: b.WindowStart, WindowEnd: b.WindowEnd, Concurrency: b.Concurrency, BatchGapMinutes: b.BatchGapMinutes,
				LimitCount: b.LimitCount, LimitPeriod: b.LimitPeriod, TTLDays: b.TTLDays, MaxBytes: b.MaxBytes,
			}, caller.TelegramID); err != nil {
				return nil, recordExportFail(svc, err)
			}
			return read(ctx)
		})
}
