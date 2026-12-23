package groups

import (
	"context"
	"testing"

	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/store"
)

func (h *harness) bind(t *testing.T, g *store.Group, kind string, botID *int64, grant *bool) *store.Group {
	t.Helper()
	if err := h.db.Model(&store.Group{}).Where("id = ?", g.ID).UpdateColumns(map[string]any{
		"service_bot_kind": kind, "service_bot_id": botID, "instance_bot_grant": grant,
	}).Error; err != nil {
		t.Fatal(err)
	}
	return h.group(t, g.ChatID)
}

func TestServingGoMatchesSQL(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	type row struct {
		g           *store.Group
		allowlisted bool
	}
	var rows []row
	chat := int64(-1000)
	yes, no := true, false
	userBot := int64(7001)
	kinds := []string{"", store.ServiceBotKindInstance, store.ServiceBotKindUser, store.ServiceBotKindNone}
	for _, status := range []string{store.BotStatusPresent, store.BotStatusLeft} {
		for _, allowed := range []bool{false, true} {
			for _, kind := range kinds {
				for _, grant := range []*bool{nil, &yes, &no} {
					chat--
					g := h.seed(t, chat, status, -1)
					if allowed {
						h.allow(t, chat)
					}
					var id *int64
					if kind == store.ServiceBotKindUser {
						id = &userBot
					}
					rows = append(rows, row{h.bind(t, g, kind, id, grant), allowed})
				}
			}
		}
	}
	h.allow(t, -1) // an entry for a group that is not registered must not matter

	for _, mode := range []string{store.AccessModeOpen, store.AccessModeAllowlist} {
		t.Run(mode, func(t *testing.T) {
			var cols []struct {
				ID      int64
				Serving bool
			}
			if err := h.db.Table("groups").Select("groups.id, ? AS serving", ServingColumn(mode)).Order("groups.id").Scan(&cols).Error; err != nil {
				t.Fatal(err)
			}
			var ids []int64
			if err := h.db.Table("groups").Where(ServingSQL(mode)).Pluck("groups.id", &ids).Error; err != nil {
				t.Fatal(err)
			}
			inSQL := map[int64]bool{}
			for _, id := range ids {
				inSQL[id] = true
			}
			col := map[int64]bool{}
			for _, c := range cols {
				col[c.ID] = c.Serving
			}
			if len(cols) != len(rows) {
				t.Fatalf("got %d rows, want %d", len(cols), len(rows))
			}
			h.setMode(t, mode)
			served := 0
			for _, r := range rows {
				want := Serving(r.g, mode, r.allowlisted)
				if inSQL[r.g.ID] != want || col[r.g.ID] != want {
					t.Fatalf("group %d (%s, allowlisted=%v, kind=%q, grant=%v): Go=%v ServingSQL=%v ServingColumn=%v",
						r.g.ChatID, r.g.BotStatus, r.allowlisted, r.g.ServiceBotKind, r.g.InstanceBotGrant, want, inSQL[r.g.ID], col[r.g.ID])
				}
				st, err := h.svc.ServiceState(ctx, r.g)
				if err != nil || st.Serving != want {
					t.Fatalf("ServiceState(%d) = %+v, %v; want serving %v", r.g.ChatID, st, err, want)
				}
				if want {
					served++
				}
			}
			if served == 0 || served == len(rows) {
				t.Fatalf("batch does not separate the rules: %d of %d serving", served, len(rows))
			}
		})
	}
	if Serving(nil, store.AccessModeOpen, true) {
		t.Fatal("nil group serving")
	}
}

func TestModeAllows(t *testing.T) {
	cases := []struct {
		mode        string
		allowlisted bool
		want        bool
	}{
		{store.AccessModeOpen, false, true},
		{store.AccessModeOpen, true, true},
		{store.AccessModeAllowlist, false, false},
		{store.AccessModeAllowlist, true, true},
	}
	for _, c := range cases {
		if got := ModeAllows(c.mode, c.allowlisted); got != c.want {
			t.Errorf("ModeAllows(%s, %v) = %v", c.mode, c.allowlisted, got)
		}
	}
}

func TestServiceStateWhy(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	yes, no := true, false
	userBot := int64(7001)

	check := func(g *store.Group, want ServiceState) {
		t.Helper()
		got, err := h.svc.ServiceState(ctx, h.group(t, g.ChatID))
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("group %d: %+v, want %+v", g.ChatID, got, want)
		}
	}
	setEpoch := func(g *store.Group, epoch int64) {
		t.Helper()
		if err := h.db.Model(&store.Group{}).Where("id = ?", g.ID).UpdateColumn("service_bot_epoch", epoch).Error; err != nil {
			t.Fatal(err)
		}
	}

	unlisted := h.bind(t, h.seed(t, -501, store.BotStatusPresent, -1), store.ServiceBotKindInstance, nil, &yes)
	absent := h.bind(t, h.seed(t, -502, store.BotStatusLeft, -1), "", nil, nil)
	none := h.seed(t, -503, store.BotStatusPresent, -1)
	unbound := h.bind(t, h.seed(t, -504, store.BotStatusPresent, -1), store.ServiceBotKindNone, nil, &yes)
	notGranted := h.bind(t, h.seed(t, -505, store.BotStatusPresent, -1), store.ServiceBotKindInstance, nil, nil)
	granted := h.bind(t, h.seed(t, -506, store.BotStatusPresent, -1), store.ServiceBotKindInstance, nil, &yes)
	user := h.bind(t, h.seed(t, -507, store.BotStatusPresent, -1), store.ServiceBotKindUser, &userBot, &yes)
	denied := h.bind(t, h.seed(t, -508, store.BotStatusPresent, -1), store.ServiceBotKindInstance, nil, &no)
	setEpoch(granted, 7)
	setEpoch(unlisted, 3)

	check(unlisted, ServiceState{Admitted: true, BotID: testBotID, Epoch: 3, Serving: true})
	check(absent, ServiceState{Why: WhyMainBotAbsent})
	check(none, ServiceState{Admitted: true, Why: WhyNoneSelected})
	check(unbound, ServiceState{Admitted: true, Why: WhyUnbound})
	check(notGranted, ServiceState{Admitted: true, BotID: testBotID, Why: WhyInstanceNotGranted})
	check(granted, ServiceState{Admitted: true, BotID: testBotID, Epoch: 7, Serving: true})
	check(user, ServiceState{Admitted: true, BotID: userBot, Why: WhyBotMissing})
	check(denied, ServiceState{Admitted: true, BotID: testBotID, Why: WhyInstanceNotGranted})

	for _, g := range []*store.Group{absent, none, unbound, notGranted, granted, user, denied} {
		h.allow(t, g.ChatID)
	}
	h.setMode(t, store.AccessModeAllowlist)
	check(unlisted, ServiceState{Epoch: 3, Why: WhyNotAdmitted})
	check(absent, ServiceState{Why: WhyMainBotAbsent})
	check(none, ServiceState{Admitted: true, BotID: testBotID, Serving: true})
	check(unbound, ServiceState{Admitted: true, Why: WhyUnbound})
	check(notGranted, ServiceState{Admitted: true, BotID: testBotID, Serving: true})
	check(granted, ServiceState{Admitted: true, BotID: testBotID, Epoch: 7, Serving: true})
	check(user, ServiceState{Admitted: true, BotID: userBot, Why: WhyBotMissing})
	check(denied, ServiceState{Admitted: true, BotID: testBotID, Why: WhyInstanceNotGranted})
}

func TestAllowlistedNeverChosenUsesInstanceBot(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	g := h.seed(t, -601, store.BotStatusPresent, -1)
	h.allow(t, g.ChatID)
	h.setMode(t, store.AccessModeAllowlist)

	d, err := h.svc.Detail(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Serving || d.NotServingReason != "" || !d.ServiceBot.Implicit || d.ServiceBot.Kind != store.ServiceBotKindInstance {
		t.Fatalf("never chosen: %+v", d)
	}

	at := h.clock.Now()
	if err := h.db.Transaction(func(tx *gorm.DB) error {
		if err := store.SetServiceBot(ctx, tx, g.ID, store.ServiceBotKindInstance, 0, at); err != nil {
			return err
		}
		_, _, err := store.ClearServiceBot(ctx, tx, g.ID, "manual", at)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	st, err := h.svc.ServiceState(ctx, h.group(t, g.ChatID))
	if err != nil {
		t.Fatal(err)
	}
	if st.Serving || st.Why != WhyUnbound || st.Epoch != 2 {
		t.Fatalf("after unbind: %+v", st)
	}
	d, err = h.svc.Detail(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Serving || d.NotServingReason != WhyUnbound || d.ServiceBot.Implicit || d.ServiceBot.Kind != "" {
		t.Fatalf("detail after unbind: %+v", d)
	}
}
