//go:build integration

package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

type m8bPair struct {
	Records *int `json:"records"`
	Days    *int `json:"days"`
}

type m8bGroupRetention struct {
	Effective m8bPair `json:"effective"`
	Cap       m8bPair `json:"cap"`
	CapCustom bool    `json:"cap_custom"`
	Own       m8bPair `json:"own"`
	Capped    struct {
		Records bool `json:"records"`
		Days    bool `json:"days"`
	} `json:"capped"`
}

type m8bSettings struct {
	Records   *int `json:"records"`
	Days      *int `json:"days"`
	UsageDays *int `json:"usage_days"`
}

type m8bDeleted struct {
	Deleted   int   `json:"deleted"`
	Remaining int64 `json:"remaining"`
}

//go:fix inline
func m8bP(n int) *int { return new(n) }

func m8bEq(p *int, n int) bool { return p != nil && *p == n }

type m8bEnv struct {
	*plEnv

	clk *testClock
}

func m8bStart(t *testing.T, chat int64, tune func(*testutil.AppOptions)) *m8bEnv {
	t.Helper()
	clk := newTestClock()
	e := plStart(t, chat, models.ChatTypeSupergroup, func(o *testutil.AppOptions) {
		o.TuneRetention = func(r *retention.Options) { r.Clock = clk.Now }
		o.TuneBlueprint = func(b *blueprint.Options) { b.GCGrace = time.Nanosecond }
		if tune != nil {
			tune(o)
		}
	})
	return &m8bEnv{plEnv: e, clk: clk}
}

func (e *m8bEnv) sweep(t *testing.T) {
	t.Helper()
	if err := e.Retention.Sweep(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
}

func (e *m8bEnv) newGroup(t *testing.T, chat int64) int64 {
	t.Helper()
	return e.addGroup(t, chat, models.ChatTypeSupergroup, groupOwnerID, groupAdminID)
}

func (e *m8bEnv) blueprintIn(t *testing.T, gid int64, name string) (bp, vid int64) {
	t.Helper()
	bp = e.createIn(t, gid, name)
	return bp, e.versionID(t, bp, 1)
}

func (e *m8bEnv) versionID(t *testing.T, bp int64, version int) int64 {
	t.Helper()
	var v store.BlueprintVersion
	if err := e.DB.Where("blueprint_id = ? AND version = ?", bp, version).Take(&v).Error; err != nil {
		t.Fatal(err)
	}
	return v.ID
}

var m8bKey = strings.Repeat("b", 64)

func (e *m8bEnv) records(t *testing.T, gid, bp, vid int64, n int, at time.Time, label string) []int64 {
	t.Helper()
	ctx := context.Background()
	rows := make([]store.ExecutionRecord, n)
	for i := range rows {
		rows[i] = store.ExecutionRecord{CreatedAt: at, GroupID: gid, BlueprintID: bp, BlueprintName: "bp", VersionID: vid,
			Event: store.EventMessage, Trigger: "auto", TaskID: "m8b", Summary: `{"excerpt":"x","answers":[]}`, Trace: "{}"}
	}
	if err := e.DB.Omit(clause.Associations).CreateInBatches(rows, 500).Error; err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, n)
	for i, r := range rows {
		ids[i] = r.ID
	}
	if label == "" {
		return ids
	}
	if err := store.PutPoolImage(ctx, e.DB, store.PoolImage{Key: m8bKey, Bytes: 1, Width: 1, Height: 1}, time.Now()); err != nil {
		t.Fatal(err)
	}
	labels := make([]store.ExecutionRecordLabel, n)
	refs := make([]store.ImageRef, n)
	for i, id := range ids {
		labels[i] = store.ExecutionRecordLabel{RecordID: id, GroupID: gid, Label: label}
		refs[i] = store.ImageRef{GroupID: gid, Key: m8bKey, Strong: true, RecordID: &ids[i]}
	}
	if err := e.DB.Omit(clause.Associations).CreateInBatches(labels, 500).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.DB.Omit(clause.Associations).CreateInBatches(refs, 500).Error; err != nil {
		t.Fatal(err)
	}
	return ids
}

func (e *m8bEnv) logs(t *testing.T, gid int64, n int, at time.Time) {
	t.Helper()
	rows := make([]store.ActionLog, n)
	for i := range rows {
		rows[i] = store.ActionLog{CreatedAt: at, GroupID: gid, Source: store.ActionSourceGroupSetting, Action: "delete_service_message",
			Result: store.ActionResultOK, Detail: "{}"}
	}
	if err := e.DB.Omit(clause.Associations).CreateInBatches(rows, 500).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *m8bEnv) count(t *testing.T, model any, where string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := e.DB.Model(model).Where(where, args...).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *m8bEnv) recordCount(t *testing.T, gid int64) int64 {
	t.Helper()
	return e.count(t, &store.ExecutionRecord{}, "group_id = ?", gid)
}

func (e *m8bEnv) groupRetention(t *testing.T, c *http.Client, gid int64) m8bGroupRetention {
	t.Helper()
	r := e.call(t, c, http.MethodGet, "/api/groups/"+gcIDs(gid)+"/retention", nil)
	r.want(t, "getGroupRetention", http.StatusOK)
	var out m8bGroupRetention
	mustJSON(t, r.body, &out)
	return out
}

func (e *m8bEnv) setOwn(t *testing.T, c *http.Client, gid int64, records, days *int) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPut, "/api/groups/"+gcIDs(gid)+"/retention", map[string]any{"records": records, "days": days})
}

func (e *m8bEnv) setCap(t *testing.T, gid int64, records, days *int) m8bGroupRetention {
	t.Helper()
	r := e.call(t, e.root, http.MethodPut, "/api/root/groups/"+gcIDs(gid)+"/retention-cap", map[string]any{"records": records, "days": days})
	r.want(t, "setGroupRetentionCap", http.StatusOK)
	var out m8bGroupRetention
	mustJSON(t, r.body, &out)
	return out
}

func (e *m8bEnv) setSettings(t *testing.T, records, days, usage *int) gcResp {
	t.Helper()
	return e.call(t, e.root, http.MethodPut, "/api/root/retention-settings", map[string]any{"records": records, "days": days, "usage_days": usage})
}

func (e *m8bEnv) deleteRecords(t *testing.T, c *http.Client, gid int64, body any) gcResp {
	t.Helper()
	return e.call(t, c, http.MethodPost, "/api/groups/"+gcIDs(gid)+"/records/delete", body)
}

func (e *m8bEnv) setCreatedAt(t *testing.T, model any, ids []int64, at time.Time) {
	t.Helper()
	if err := e.DB.Model(model).Where("id IN ?", ids).Update("created_at", at).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *m8bEnv) leftAt(t *testing.T, gid int64, at *time.Time) {
	t.Helper()
	if err := e.DB.Model(&store.Group{}).Where("id = ?", gid).Update("left_at", at).Error; err != nil {
		t.Fatal(err)
	}
}

func (e *m8bEnv) tx(t *testing.T, fn func(tx *gorm.DB) error) {
	t.Helper()
	if err := e.DB.Transaction(fn); err != nil {
		t.Fatal(err)
	}
}

func (e *m8bEnv) logHas(substr string) bool { return strings.Contains(e.log.String(), substr) }
