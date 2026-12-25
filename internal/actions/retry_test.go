package actions_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
)

func banReq(e *env) actions.Request {
	return actions.Request{Action: actions.ActionBan, Group: e.info(), BotID: actBot, Epoch: actEpoch, Source: bpSource, Target: &actions.Target{ID: 201, Name: "u"}}
}

func logAttempts(t *testing.T, l store.ActionLog) (int, bool) {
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

func TestRetry429(t *testing.T) {
	ctx := context.Background()
	t.Run("once then ok", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.rateN, e.tg.rateAfter = 1, 3
		res := e.svc.Do(ctx, banReq(e))
		if res.Result != actions.ResultOK || len(e.tg.calls) != 2 {
			t.Fatalf("result %+v calls %v", res, e.tg.calls)
		}
		if !reflect.DeepEqual(e.sleeps, []time.Duration{3 * time.Second}) {
			t.Fatalf("sleeps %v", e.sleeps)
		}
		a := res.Attempts
		if len(a) != 2 || a[0].Outcome != telegram.ReasonTelegramRateLimited || a[0].RetryAfter != 3*time.Second || a[0].Stop != "" ||
			a[1].Outcome != "ok" || a[1].RetryAfter != 0 || a[0].StartedAt.IsZero() {
			t.Fatalf("attempts %+v", a)
		}
		ls := e.logs(t)
		if len(ls) != 1 || ls[0].Result != actions.ResultOK {
			t.Fatalf("logs %+v", ls)
		}
		if n, ok := logAttempts(t, ls[0]); !ok || n != 2 {
			t.Fatalf("detail %s", ls[0].Detail)
		}
	})
	t.Run("always 429", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.rateN, e.tg.rateAfter = 10, 1
		res := e.svc.Do(ctx, banReq(e))
		if res.Result != actions.ResultFailed || res.Reason != telegram.ReasonTelegramRateLimited || len(e.tg.calls) != 3 || len(e.sleeps) != 2 {
			t.Fatalf("result %+v calls %v sleeps %v", res, e.tg.calls, e.sleeps)
		}
		if len(res.Attempts) != 3 || res.Attempts[2].Stop != actions.StopRetriesExhausted || res.Attempts[1].Stop != "" {
			t.Fatalf("attempts %+v", res.Attempts)
		}
		if n, _ := logAttempts(t, e.logs(t)[0]); n != 3 {
			t.Fatalf("detail %s", e.logs(t)[0].Detail)
		}
	})
	t.Run("no retry_after", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.rateN = 1
		res := e.svc.Do(ctx, banReq(e))
		if res.Result != actions.ResultOK || !reflect.DeepEqual(e.sleeps, []time.Duration{time.Second}) {
			t.Fatalf("result %+v sleeps %v", res, e.sleeps)
		}
	})
	t.Run("wait exceeds deadline", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.rateN, e.tg.rateAfter = 10, 60
		dctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		start := time.Now()
		res := e.svc.Do(dctx, banReq(e))
		if time.Since(start) > time.Second {
			t.Fatalf("waited %s", time.Since(start))
		}
		if res.Result != actions.ResultFailed || res.Reason != telegram.ReasonTelegramRateLimited || len(e.tg.calls) != 1 {
			t.Fatalf("result %+v calls %v", res, e.tg.calls)
		}
		if len(res.Attempts) != 1 || res.Attempts[0].Stop != actions.StopWaitExceedsDeadline || res.Attempts[0].RetryAfter != time.Minute {
			t.Fatalf("attempts %+v", res.Attempts)
		}
		if _, ok := logAttempts(t, e.logs(t)[0]); ok {
			t.Fatalf("detail %s", e.logs(t)[0].Detail)
		}
	})
	t.Run("other errors not retried", func(t *testing.T) {
		for name, tune := range map[string]func(*fakeTG){
			"network": func(f *fakeTG) { f.err = errors.New("error do request for method banChatMember, connection refused") },
			"5xx": func(f *fakeTG) {
				f.err = errors.New("error response from telegram for method banChatMember, 502 Bad Gateway")
			},
			"timeout": func(f *fakeTG) { f.block = true },
			"no rights": func(f *fakeTG) {
				f.err = badRequest("Bad Request: not enough rights to restrict/unrestrict chat member")
			},
		} {
			t.Run(name, func(t *testing.T) {
				e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.CallTimeout = 50 * time.Millisecond })
				tune(e.tg)
				res := e.svc.Do(ctx, banReq(e))
				if res.Result != actions.ResultFailed || len(e.tg.calls) != 1 || len(e.sleeps) != 0 {
					t.Fatalf("result %+v calls %v", res, e.tg.calls)
				}
				if len(res.Attempts) != 1 || res.Attempts[0].Stop != "" || res.Attempts[0].Outcome != res.Reason {
					t.Fatalf("attempts %+v", res.Attempts)
				}
				if _, ok := logAttempts(t, e.logs(t)[0]); ok {
					t.Fatalf("detail %s", e.logs(t)[0].Detail)
				}
			})
		}
	})
	t.Run("send limit counted once", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.SendWindow = time.Hour })
		setSendLimit(t, e.db, 2)
		e.tg.rateN = 2
		res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi"}))
		if res.Result != actions.ResultOK || len(e.tg.calls) != 3 || len(res.Attempts) != 3 {
			t.Fatalf("result %+v calls %v", res, e.tg.calls)
		}
		if res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi"})); res.Result != actions.ResultOK {
			t.Fatalf("second %+v", res)
		}
		if res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi"})); res.Result != actions.ResultRateLimited {
			t.Fatalf("third %+v", res)
		}
	})
	t.Run("dm merge slot taken once", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.DMWindow = time.Hour })
		e.tg.rateTo = map[int64]int{1: 2}
		one := []actions.Recipient{{TgID: 1, Name: "A"}}
		res := e.svc.Do(ctx, dmReq(e, actions.DM{Recipients: one, Text: "x"}))
		r := res.Recipients[0]
		if r.Result != actions.ResultOK || r.Merged != 0 || len(r.Attempts) != 3 || len(e.tg.calls) != 3 || len(res.Attempts) != 0 {
			t.Fatalf("result %+v calls %v", res, e.tg.calls)
		}
		res = e.svc.Do(ctx, dmReq(e, actions.DM{Recipients: one, Text: "x"}))
		if r := res.Recipients[0]; r.Result != actions.ResultRateLimited || len(r.Attempts) != 0 || len(e.tg.calls) != 3 {
			t.Fatalf("second %+v", res)
		}
	})
	t.Run("each recipient retries alone", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.rateTo = map[int64]int{2: 2}
		three := []actions.Recipient{{TgID: 1, Name: "A"}, {TgID: 2, Name: "B"}, {TgID: 3, Name: "C"}}
		res := e.svc.Do(ctx, dmReq(e, actions.DM{Recipients: three, Text: "x"}))
		if !reflect.DeepEqual(e.tg.chats, []int64{1, 2, 2, 2, 3}) {
			t.Fatalf("chats %v", e.tg.chats)
		}
		for i, n := range []int{1, 3, 1} {
			if r := res.Recipients[i]; r.Result != actions.ResultOK || len(r.Attempts) != n {
				t.Fatalf("recipient %d %+v", i, r)
			}
		}
		ls := e.logs(t)
		if len(ls) != 3 {
			t.Fatalf("logs %+v", ls)
		}
		if n, ok := logAttempts(t, ls[1]); !ok || n != 3 {
			t.Fatalf("detail %s", ls[1].Detail)
		}
		for _, i := range []int{0, 2} {
			if _, ok := logAttempts(t, ls[i]); ok {
				t.Fatalf("detail %s", ls[i].Detail)
			}
		}
	})
	t.Run("each attempt has its own timeout", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) {
			o.CallTimeout = 100 * time.Millisecond
			o.Sleep = func(ctx context.Context, d time.Duration) error {
				select {
				case <-time.After(80 * time.Millisecond):
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		})
		e.tg.rateN, e.tg.block = 1, true
		res := e.svc.Do(ctx, banReq(e))
		if res.Reason != telegram.ReasonTelegramUnavailable || len(res.Attempts) != 2 {
			t.Fatalf("result %+v", res)
		}
		if d := res.Attempts[1].Duration; d < 90*time.Millisecond {
			t.Fatalf("second attempt %s, want its own timeout", d)
		}
	})
	t.Run("ended without calling", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, func(o *actions.Options) { o.SendWindow = time.Hour })
		setSendLimit(t, e.db, 1)
		e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi"}))
		if res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: "hi"})); res.Result != actions.ResultRateLimited || res.Attempts != nil {
			t.Fatalf("rate limited %+v", res)
		}
		if res := e.svc.Do(ctx, sendReq(e, actions.Message{Text: " "})); res.Reason != actions.ReasonEmptyContent || res.Attempts != nil {
			t.Fatalf("empty %+v", res)
		}
	})
	t.Run("plan", func(t *testing.T) {
		e := setup(t, actions.GroupTypeSupergroup, true, nil)
		e.tg.rateN = 10
		res := e.svc.Plan(ctx, banReq(e))
		if res.Attempts != nil || len(e.sleeps) != 0 || len(e.tg.calls) != 0 {
			t.Fatalf("plan %+v", res)
		}
		res = e.svc.Plan(ctx, dmReq(e, actions.DM{Recipients: []actions.Recipient{{TgID: 1}}, Text: "x"}))
		if res.Recipients[0].Attempts != nil {
			t.Fatalf("plan %+v", res)
		}
	})
}
