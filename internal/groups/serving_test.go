package groups

import (
	"context"
	"testing"

	"github.com/madousho-ai/rulegram/internal/store"
)

func TestServingGoMatchesSQL(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	type row struct {
		g           *store.Group
		allowlisted bool
	}
	var rows []row
	chat := int64(-1000)
	for _, status := range []string{store.BotStatusPresent, store.BotStatusLeft} {
		for _, allowed := range []bool{false, true} {
			for range 2 {
				chat--
				g := h.seed(t, chat, status, -1)
				if allowed {
					h.allow(t, chat)
				}
				rows = append(rows, row{g, allowed})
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
					t.Fatalf("group %d (%s, allowlisted=%v): Go=%v ServingSQL=%v ServingColumn=%v", r.g.ChatID, r.g.BotStatus, r.allowlisted, want, inSQL[r.g.ID], col[r.g.ID])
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
				t.Fatalf("batch does not separate the modes: %d of %d serving", served, len(rows))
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

func TestServiceStateMainBotOnly(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	present := h.seed(t, -501, store.BotStatusPresent, -1)
	left := h.seed(t, -502, store.BotStatusLeft, -1)
	allowed := h.seed(t, -503, store.BotStatusPresent, -1)
	h.allow(t, -503)

	check := func(g *store.Group, want ServiceState) {
		t.Helper()
		got, err := h.svc.ServiceState(ctx, g)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("group %d: %+v, want %+v", g.ChatID, got, want)
		}
	}
	serving := ServiceState{Admitted: true, BotID: testBotID, Epoch: 0, Serving: true}
	check(present, serving)
	check(left, ServiceState{Why: "main_bot_absent"})
	h.setMode(t, store.AccessModeAllowlist)
	check(present, ServiceState{Why: "not_admitted"})
	check(left, ServiceState{Why: "not_admitted"})
	check(allowed, serving)
}
