//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil"
)

const m7us3ThirdAdmin = int64(3301)

func m7us3Attempts(t *testing.T, l store.ActionLog) (int, bool) {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal([]byte(l.Detail), &d); err != nil {
		t.Fatal(err)
	}
	v, ok := d["attempts"]
	if !ok {
		return 0, false
	}
	return int(v.(float64)), true
}

func (e *plEnv) m7us3Sub(t *testing.T, chat int64, admins ...int64) *plEnv {
	t.Helper()
	gc := *e.gcEnv
	gc.chat = chat
	newGroupWithAdmins(e.AppEnv, chat, "US3 "+gcIDs(-chat), models.ChatTypeSupergroup, groupOwnerID, admins...)
	e.TG.AddBot(chat, groupOwnerID)
	gc.gid = waitRegistered(t, e.AppEnv, chat).ID
	e.TG.SetBotAdminSilently(chat, true)
	return &plEnv{gcEnv: &gc, log: e.log, jev: e.jev, jevPreset: e.jevPreset, seq: 2000}
}

func (e *plEnv) m7us3Logs(t *testing.T, since m5Mark, n int) []store.ActionLog {
	t.Helper()
	var logs []store.ActionLog
	testutil.Poll(plWait, 20*time.Millisecond, func() bool {
		logs = e.m5Logs(t, since)
		return len(logs) >= n
	})
	if len(logs) != n {
		t.Fatalf("action logs %+v, want %d", logs, n)
	}
	return logs
}

func TestMS7US3(t *testing.T) {
	const chat = int64(-1007301)
	e := plStart(t, chat, models.ChatTypeSupergroup, nil)
	e.TG.SetBotAdminSilently(chat, true)
	if err := e.DB.Model(&store.Group{}).Where("id = ?", e.gid).Update("blueprint_limit", 200).Error; err != nil {
		t.Fatal(err)
	}
	e.m5SendPerMinute(t, 20)
	uid := int64(7300)
	sender := func(c int64) *models.User {
		uid++
		e.TG.AddMemberSilently(c, uid, models.ChatMemberTypeMember)
		return plFrom(uid, "S")
	}
	del := func() map[string]any {
		return m5Simple(m5Action("del1", "delete_message", "a1", nil), "message", "message")
	}
	deleted := func(t *testing.T, failCode, n, retryAfter int) (records.Step, []store.ActionLog, int) {
		t.Helper()
		id := e.m5Enable(t, "", del())[0]
		mark := e.m5Mark(t)
		e.TG.FailNext("deleteMessage", chat, n, failCode, retryAfter)
		e.push(models.Message{Text: "spam", From: sender(chat)})
		s := m5Step(t, e.msLastTrace(t, id, 1), "del1")
		e.WaitIdle(t)
		return s, e.m7us3Logs(t, mark, 1), len(e.TG.Calls("deleteMessage", chat)) - mark.calls["deleteMessage"]
	}

	t.Run("US3/1 one 429 then ok", func(t *testing.T) {
		s, logs, calls := deleted(t, http.StatusTooManyRequests, 1, 1)
		a := s.Action
		if calls != 2 || s.Status != records.StatusOK || a == nil || a.Result != "ok" || len(a.Attempts) != 2 {
			t.Fatalf("calls %d step %+v action %+v", calls, s, a)
		}
		if a.Attempts[0].Outcome != "telegram_rate_limited" || a.Attempts[0].RetryAfterMS == nil || *a.Attempts[0].RetryAfterMS != 1000 ||
			a.Attempts[1].Outcome != "ok" || a.Attempts[0].Requests != nil || a.Attempts[1].Stop != "" {
			t.Fatalf("attempts %+v", a.Attempts)
		}
		if n, ok := m7us3Attempts(t, logs[0]); logs[0].Result != "ok" || !ok || n != 2 {
			t.Fatalf("log %+v", logs[0])
		}
	})

	t.Run("US3/2 always 429", func(t *testing.T) {
		s, logs, calls := deleted(t, http.StatusTooManyRequests, 3, 1)
		a := s.Action
		if calls != 3 || s.Status != records.StatusFailed || a == nil || a.Reason != "telegram_rate_limited" || len(a.Attempts) != 3 ||
			a.Attempts[2].Stop != "retries_exhausted" {
			t.Fatalf("calls %d step %+v action %+v", calls, s, a)
		}
		if n, _ := m7us3Attempts(t, logs[0]); logs[0].Result != "failed" || n != 3 {
			t.Fatalf("log %+v", logs[0])
		}
	})

	t.Run("US3/3 retry_after beyond deadline", func(t *testing.T) {
		start := time.Now()
		s, logs, calls := deleted(t, http.StatusTooManyRequests, 1, 3600)
		a := s.Action
		if calls != 1 || a == nil || a.Reason != "telegram_rate_limited" || len(a.Attempts) != 1 || a.Attempts[0].Stop != "wait_exceeds_deadline" {
			t.Fatalf("calls %d action %+v", calls, a)
		}
		if _, ok := m7us3Attempts(t, logs[0]); ok || time.Since(start) > plWait {
			t.Fatalf("log %+v", logs[0])
		}
	})

	t.Run("US3/4 5xx not retried", func(t *testing.T) {
		for _, code := range []int{http.StatusInternalServerError, http.StatusBadGateway} {
			s, logs, calls := deleted(t, code, 1, 0)
			a := s.Action
			if calls != 1 || a == nil || a.Reason != "telegram_unavailable" || len(a.Attempts) != 1 || a.Attempts[0].Stop != "" {
				t.Fatalf("%d: calls %d action %+v", code, calls, a)
			}
			if _, ok := m7us3Attempts(t, logs[0]); ok {
				t.Fatalf("%d: log %+v", code, logs[0])
			}
		}
	})

	t.Run("US3/5 send retried takes one slot", func(t *testing.T) {
		b := e.m7us3Sub(t, -1007302, groupAdminID)
		e.m5SendPerMinute(t, 1)
		defer e.m5SendPerMinute(t, 20)
		id := b.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "提醒", nil)}))[0]
		mark := b.m5Mark(t)
		e.TG.FailNext("sendMessage", b.chat, 2, http.StatusTooManyRequests, 1)
		b.push(models.Message{Text: "spam", From: sender(b.chat)})
		a := m5Step(t, b.msLastTrace(t, id, 1), "sm1").Action
		if a == nil || a.Result != "ok" || len(a.Attempts) != 3 || len(e.TG.Calls("sendMessage", b.chat))-mark.calls["sendMessage"] != 3 {
			t.Fatalf("action %+v", a)
		}
		n, err := e.Valkey.Get(context.Background(), kv.SendRateKey(b.gid)).Int()
		if err != nil || n != 1 {
			t.Fatalf("send counter %d %v", n, err)
		}
		if logs := b.m7us3Logs(t, mark, 1); logs[0].Result != "ok" {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US3/6 dm one recipient retries alone", func(t *testing.T) {
		b := e.m7us3Sub(t, -1007303, groupAdminID, m7us3ThirdAdmin)
		e.m5ResetDM(t)
		id := b.m5Enable(t, "", m5Chain([]map[string]any{m5DM("dm1", "admins", nil, "有人发广告")}))[0]
		mark := b.m5Mark(t)
		before := map[int64]int{}
		for _, r := range []int64{groupOwnerID, groupAdminID, m7us3ThirdAdmin} {
			before[r] = len(e.TG.Calls("sendMessage", r))
		}
		e.TG.FailNext("sendMessage", groupAdminID, 1, http.StatusTooManyRequests, 1)
		b.push(models.Message{Text: "ad", From: sender(b.chat)})
		a := m5Step(t, b.msLastTrace(t, id, 1), "dm1").Action
		if a == nil || a.Result != "ok" || len(a.Recipients) != 3 || len(a.Attempts) != 0 {
			t.Fatalf("action %+v", a)
		}
		want := map[int64]int{groupOwnerID: 1, groupAdminID: 2, m7us3ThirdAdmin: 1}
		for _, r := range a.Recipients {
			if r.Result != "ok" || len(r.Attempts) != want[r.ID] || len(e.TG.Calls("sendMessage", r.ID))-before[r.ID] != want[r.ID] {
				t.Fatalf("recipient %+v", r)
			}
		}
		logs := b.m7us3Logs(t, mark, 3)
		for _, l := range logs {
			n, ok := m7us3Attempts(t, l)
			if l.TargetTgID == nil || (*l.TargetTgID == groupAdminID) != ok || ok && n != 2 {
				t.Fatalf("log %+v", l)
			}
		}
	})

	t.Run("US3/7 delete after retries", func(t *testing.T) {
		id := e.m5Enable(t, "", m5Chain([]map[string]any{m5Send("sm1", "提醒", map[string]any{"delete_after": 1})}))[0]
		mark := e.m5Mark(t)
		del0 := len(e.TG.Calls("deleteMessage"))
		e.TG.FailNext("deleteMessage", chat, 1, http.StatusTooManyRequests, 1)
		e.push(models.Message{Text: "hi", From: sender(chat)})
		a := m5Step(t, e.msLastTrace(t, id, 1), "sm1").Action
		if a == nil || a.MessageID == nil {
			t.Fatalf("send %+v", a)
		}
		e.TG.WaitFor("deleteMessage", del0+2, plWait)
		logs := e.m7us3Logs(t, mark, 2)
		l := logs[1]
		if n, ok := m7us3Attempts(t, l); l.Action != "delete_sent_message" || l.Result != "ok" || !ok || n != 2 || e.TG.HasMessage(chat, *a.MessageID) {
			t.Fatalf("logs %+v", logs)
		}
	})

	t.Run("US3/8 dry run has no attempts", func(t *testing.T) {
		g := m5Simple(m5Action("ban1", "ban", "a1", nil), "sender", "participant")
		id := e.m5Enable(t, "", g)[0]
		mark := e.m5Mark(t)
		tr := e.m55Dry(t, e.owner, id, g, m55FormMsg("广告", ""), nil).ok(t, "dry run")
		a := m5Step(t, tr, "ban1").Action
		if a == nil || a.Result != "dry_run" || a.Attempts != nil {
			t.Fatalf("action %+v", a)
		}
		for meth, n := range mark.calls {
			if len(e.TG.Calls(meth, chat)) != n {
				t.Fatalf("%s called in dry run", meth)
			}
		}
	})
}
