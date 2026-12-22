//go:build integration

package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/recordexports"
	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

func TestRecordExportUS6(t *testing.T) {
	e := rxStart(t, -1009300, m8bAfterLeft(time.Hour))

	t.Run("pipeline#32 离群清数据后导出都标了群已清，清理后对象没了", func(t *testing.T) {
		const chat = int64(-1009301)
		gid := e.newGroup(t, chat)
		bp, vid := e.blueprintIn(t, gid, "rx32")
		e.rxRecord(t, gid, bp, vid, false)
		ready := e.rxSubmit(t, gid, recordexports.SubmitInput{})
		e.rxRunBatch(t)
		queued := e.rxSubmit(t, gid, recordexports.SubmitInput{})
		r := e.rxExport(t, ready.ID)
		if r.Status != store.RecordExportReady || !slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatalf("not packed: %+v, files %v", r, e.rxFiles(t))
		}
		if err := e.DB.Model(&store.Group{}).Where("id = ?", gid).Update("record_export_delegation", true).Error; err != nil {
			t.Fatal(err)
		}

		e.kick(t, chat, gid, 2*time.Hour)
		e.sweep(t)
		for _, id := range []int64{ready.ID, queued.ID} {
			if r := e.rxExport(t, id); !r.Purge || r.CountsTowardLimit || r.Filter != "{}" || r.SubmittedBy != nil {
				t.Fatalf("export %d not revoked: %+v", id, r)
			}
		}
		if r := e.rxExport(t, ready.ID); r.Status != store.RecordExportDeleted {
			t.Fatalf("ready export = %s", r.Status)
		}
		if r := e.rxExport(t, queued.ID); r.Status != store.RecordExportCanceled {
			t.Fatalf("queued export = %s", r.Status)
		}
		if g := dbGroup(t, e.AppEnv, chat); g == nil || g.RecordExportDelegation {
			t.Fatalf("group row = %+v", g)
		}
		if l, err := e.RecordExports.List(context.Background(), gid, 1, 20); err != nil || l.Total != 0 {
			t.Fatalf("list after purge = %+v, %v", l, err)
		}
		e.rxClean(t)
		if slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatalf("object left after clean: %v", e.rxFiles(t))
		}
	})

	t.Run("pipeline#33 群迁移合并删掉的那行群名下可下载的导出，合并后行还在，清理后对象没了", func(t *testing.T) {
		const oldChat, newChat = int64(-1009310), int64(-1009311)
		e.newGroup(t, oldChat)
		gid := e.newGroup(t, newChat)
		bp, vid := e.blueprintIn(t, gid, "rx33")
		e.rxRecord(t, gid, bp, vid, false)
		ex := e.rxSubmit(t, gid, recordexports.SubmitInput{})
		e.rxRunBatch(t)
		r := e.rxExport(t, ex.ID)
		if r.Status != store.RecordExportReady || !slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatalf("not packed: %+v", r)
		}

		if err := e.Groups.ObserveMigration(context.Background(), oldChat, newChat); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, &store.Group{}, "id = ?", gid); n != 0 {
			t.Fatalf("merged group row still there")
		}
		r = e.rxExport(t, ex.ID)
		if r.Status != store.RecordExportDeleted || !r.Purge || r.GroupID != gid {
			t.Fatalf("export after migration = %+v", r)
		}
		e.clk.Advance(time.Minute)
		e.rxClean(t)
		if slices.Contains(e.rxFiles(t), e.rxObject(r, 1)) {
			t.Fatalf("object left after clean: %v", e.rxFiles(t))
		}
	})
}
