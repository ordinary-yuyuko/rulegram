package recordexports_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func defaults() recordexports.Settings {
	return recordexports.Settings{WindowStart: "03:00", WindowEnd: "06:00", Concurrency: 1, BatchGapMinutes: 5,
		LimitCount: 1, LimitPeriod: "day", TTLDays: 7, MaxBytes: 2147483648}
}

func TestSettingsDefaults(t *testing.T) {
	e := newEnv(t)
	got, err := e.svc.Settings(context.Background())
	if err != nil || got != defaults() {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
}

func TestSetSettingsRoundTrip(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	in := recordexports.Settings{WindowStart: "23:00", WindowEnd: "05:30", Concurrency: 8, BatchGapMinutes: 0,
		LimitCount: -1, LimitPeriod: "week", TTLDays: 30, MaxBytes: 104857600}
	if err := e.svc.SetSettings(ctx, in, 9); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.Settings(ctx)
	if err != nil || got != in {
		t.Fatalf("settings = %+v, %v", got, err)
	}
	row, err := store.GetSetting(ctx, e.db, "record_exports.window_start")
	if err != nil || row == nil || row.Value != "23:00" || row.UpdatedBy == nil || *row.UpdatedBy != 9 {
		t.Fatalf("stored row = %+v, %v", row, err)
	}
}

func TestSetSettingsRanges(t *testing.T) {
	ok := func(f func(*recordexports.Settings)) recordexports.Settings { s := defaults(); f(&s); return s }
	for _, s := range []recordexports.Settings{
		ok(func(s *recordexports.Settings) { s.WindowStart, s.WindowEnd = "00:00", "23:59" }),
		ok(func(s *recordexports.Settings) { s.WindowStart, s.WindowEnd = "04:00", "04:00" }),
		ok(func(s *recordexports.Settings) { s.Concurrency = 1 }),
		ok(func(s *recordexports.Settings) { s.Concurrency = 8 }),
		ok(func(s *recordexports.Settings) { s.BatchGapMinutes = 0 }),
		ok(func(s *recordexports.Settings) { s.BatchGapMinutes = 120 }),
		ok(func(s *recordexports.Settings) { s.LimitCount = -1 }),
		ok(func(s *recordexports.Settings) { s.LimitCount = 0 }),
		ok(func(s *recordexports.Settings) { s.LimitCount = 100 }),
		ok(func(s *recordexports.Settings) { s.LimitPeriod = "week" }),
		ok(func(s *recordexports.Settings) { s.TTLDays = 1 }),
		ok(func(s *recordexports.Settings) { s.TTLDays = 30 }),
		ok(func(s *recordexports.Settings) { s.MaxBytes = 104857600 }),
		ok(func(s *recordexports.Settings) { s.MaxBytes = 10737418240 }),
	} {
		if err := newEnv(t).svc.SetSettings(context.Background(), s, 1); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}

	type fe = recordexports.FieldError
	for _, c := range []struct {
		s    recordexports.Settings
		want []fe
	}{
		{ok(func(s *recordexports.Settings) { s.WindowStart = "3:00" }), []fe{{Field: "window_start", Code: "invalid_format"}}},
		{ok(func(s *recordexports.Settings) { s.WindowEnd = "24:00" }), []fe{{Field: "window_end", Code: "invalid_format"}}},
		{ok(func(s *recordexports.Settings) { s.WindowEnd = "06:60" }), []fe{{Field: "window_end", Code: "invalid_format"}}},
		{ok(func(s *recordexports.Settings) { s.Concurrency = 0 }), []fe{{Field: "concurrency", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.Concurrency = 9 }), []fe{{Field: "concurrency", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.BatchGapMinutes = -1 }), []fe{{Field: "batch_gap_minutes", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.BatchGapMinutes = 121 }), []fe{{Field: "batch_gap_minutes", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.LimitCount = -2 }), []fe{{Field: "limit_count", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.LimitCount = 101 }), []fe{{Field: "limit_count", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.LimitPeriod = "month" }), []fe{{Field: "limit_period", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.TTLDays = 0 }), []fe{{Field: "ttl_days", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.TTLDays = 31 }), []fe{{Field: "ttl_days", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.MaxBytes = 104857599 }), []fe{{Field: "max_bytes", Code: "out_of_range"}}},
		{ok(func(s *recordexports.Settings) { s.MaxBytes = 10737418241 }), []fe{{Field: "max_bytes", Code: "out_of_range"}}},
		{recordexports.Settings{WindowStart: "x", WindowEnd: "y", LimitCount: -5, LimitPeriod: "", MaxBytes: 1}, []fe{
			{Field: "window_start", Code: "invalid_format"}, {Field: "window_end", Code: "invalid_format"},
			{Field: "concurrency", Code: "out_of_range"}, {Field: "limit_count", Code: "out_of_range"},
			{Field: "limit_period", Code: "out_of_range"}, {Field: "ttl_days", Code: "out_of_range"}, {Field: "max_bytes", Code: "out_of_range"},
		}},
	} {
		e := newEnv(t)
		err := e.svc.SetSettings(context.Background(), c.s, 1)
		var oe *recordexports.OpError
		if !errors.As(err, &oe) || oe.Reason != recordexports.ReasonInvalidInput || !slices.Equal(oe.Fields, c.want) {
			t.Errorf("%+v: %v, want %v", c.s, err, c.want)
			continue
		}
		if got, _ := e.svc.Settings(context.Background()); got != defaults() {
			t.Errorf("rejected settings were written: %+v", got)
		}
	}
}

func TestSetSettingsIsOneTransaction(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	err := e.db.Callback().Create().Before("gorm:create").Register("fail_ttl", func(d *gorm.DB) {
		if row, ok := d.Statement.Dest.(*store.InstanceSetting); ok && row.Key == "record_exports.ttl_days" {
			_ = d.AddError(errors.New("boom"))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	s := defaults()
	s.Concurrency = 4
	if err := e.svc.SetSettings(ctx, s, 1); err == nil {
		t.Fatal("want error from trigger")
	}
	if got, _ := e.svc.Settings(ctx); got != defaults() {
		t.Fatalf("partial write: %+v", got)
	}
}
