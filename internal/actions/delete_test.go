package actions_test

import (
	"context"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

func TestHandleDeleteRetry429(t *testing.T) {
	task := func(e *env) queue.Task {
		return deleteTask(t, queue.DeletePayload{GroupID: e.g.ID, BotID: actBot, Epoch: actEpoch, MessageID: 9, Action: actions.ActionDeleteServiceMessage, ServiceKind: "join"})
	}
	t.Run("retried then deleted", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.rateN, e.tg.rateAfter = 1, 2
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		e.svc.HandleDelete(ctx, task(e))
		ls := e.logs(t)
		if len(e.tg.calls) != 2 || len(ls) != 1 || ls[0].Result != actions.ResultOK || len(e.sleeps) != 1 || e.sleeps[0] != 2*time.Second {
			t.Fatalf("calls %v logs %+v sleeps %v", e.tg.calls, ls, e.sleeps)
		}
		if n, ok := logAttempts(t, ls[0]); !ok || n != 2 {
			t.Fatalf("detail %s", ls[0].Detail)
		}
	})
	t.Run("retry_after beyond 30s", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.rateN, e.tg.rateAfter = 1, 45
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		e.svc.HandleDelete(ctx, task(e))
		ls := e.logs(t)
		if len(e.tg.calls) != 1 || len(ls) != 1 || ls[0].Result != actions.ResultFailed || *ls[0].Reason != telegram.ReasonTelegramRateLimited {
			t.Fatalf("calls %v logs %+v", e.tg.calls, ls)
		}
	})
	t.Run("gone counts as ok", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.rateN, e.tg.err = 1, badRequest("Bad Request: message to delete not found")
		res := e.svc.Do(context.Background(), actions.Request{Action: actions.ActionDeleteMessage, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, MessageID: 5})
		if res.Result != actions.ResultOK || len(res.Attempts) != 2 || res.Attempts[1].Outcome != "ok" {
			t.Fatalf("result %+v", res)
		}
	})
}
