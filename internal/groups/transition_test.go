package groups

import (
	"reflect"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

var (
	tNow    = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	tBefore = tNow.Add(-time.Hour)
)

func strPtr(s string) *string { return &s }
func i64Ptr(v int64) *int64   { return &v }

func registered(status string) *store.Group {
	return &store.Group{ID: 7, ChatID: -100, Title: "Old", Type: "supergroup", BotStatus: status, JoinedAt: tBefore, AddedByID: i64Ptr(1), AddedByName: strPtr("Ann")}
}

func pendingReq() *store.AdmissionRequest {
	return &store.AdmissionRequest{ChatID: -100, Title: "Old", AddedByID: i64Ptr(1), AddedByName: strPtr("Ann"), FirstSeenAt: tBefore, LastSeenAt: tBefore, Count: 2, Status: store.AdmissionRejected}
}

func joinObs(src Source) Observation {
	return Observation{ChatID: -100, Type: "supergroup", Title: strPtr("New"), Present: boolPtr(true), Source: src, AddedBy: &Person{ID: 2, Name: "Bob"}}
}

type transitionCase struct {
	name        string
	cur         *store.Group
	mode        string
	allowlisted bool
	req         *store.AdmissionRequest
	obs         Observation
	check       func(t *testing.T, r Result)
}

func effects(t *testing.T, r Result, want ...Effect) {
	t.Helper()
	if len(want) == 0 {
		want = nil
	}
	if !reflect.DeepEqual(r.Effects, want) {
		t.Fatalf("effects = %v, want %v", r.Effects, want)
	}
}

func unchangedGroup(t *testing.T, r Result, cur *store.Group) {
	t.Helper()
	if r.GroupDirty {
		t.Fatal("group marked dirty")
	}
	if cur == nil {
		if r.Group != nil {
			t.Fatalf("unregistered group got registered: %+v", r.Group)
		}
		return
	}
	if !reflect.DeepEqual(r.Group, cur) {
		t.Fatalf("group changed: %+v", r.Group)
	}
}

func transitionCases() []transitionCase {
	admins := []store.GroupAdmin{{TelegramID: 1, AdminType: store.AdminTypeOwner, DisplayName: "Ann"}}
	return []transitionCase{
		{
			name: "blocked join notification creates request", mode: store.AccessModeAllowlist, obs: joinObs(SourceUpdate),
			check: func(t *testing.T, r Result) {
				unchangedGroup(t, r, nil)
				q := r.Request
				if !r.RequestDirty || q == nil || q.Count != 1 || q.Status != store.AdmissionPending || q.Title != "New" ||
					*q.AddedByID != 2 || *q.AddedByName != "Bob" || !q.FirstSeenAt.Equal(tNow) || !q.LastSeenAt.Equal(tNow) {
					t.Fatalf("request = %+v", q)
				}
				effects(t, r, EffectLeaveWithNotice)
			},
		},
		{
			name: "blocked join notification on left group bumps request", cur: registered(store.BotStatusLeft), mode: store.AccessModeAllowlist, req: pendingReq(), obs: joinObs(SourceUpdate),
			check: func(t *testing.T, r Result) {
				unchangedGroup(t, r, registered(store.BotStatusLeft))
				q := r.Request
				if !r.RequestDirty || q.Count != 3 || q.Status != store.AdmissionRejected || q.Title != "New" || *q.AddedByID != 2 ||
					!q.FirstSeenAt.Equal(tBefore) || !q.LastSeenAt.Equal(tNow) {
					t.Fatalf("request = %+v", q)
				}
				effects(t, r, EffectLeaveWithNotice)
			},
		},
		{
			name: "blocked probe creates request with unknown adder and notices", mode: store.AccessModeAllowlist, obs: joinObs(SourceProbe),
			check: func(t *testing.T, r Result) {
				unchangedGroup(t, r, nil)
				q := r.Request
				if q == nil || q.Count != 1 || q.AddedByID != nil || q.AddedByName != nil || q.Status != store.AdmissionPending {
					t.Fatalf("request = %+v", q)
				}
				effects(t, r, EffectLeaveWithNotice)
			},
		},
		{
			name: "blocked probe with existing request only touches last_seen", cur: registered(store.BotStatusLeft), mode: store.AccessModeAllowlist, req: pendingReq(), obs: joinObs(SourceProbe),
			check: func(t *testing.T, r Result) {
				unchangedGroup(t, r, registered(store.BotStatusLeft))
				want := pendingReq()
				want.LastSeenAt = tNow
				if !r.RequestDirty || !reflect.DeepEqual(r.Request, want) {
					t.Fatalf("request = %+v", r.Request)
				}
				effects(t, r, EffectLeave)
			},
		},
		{
			name: "join in open mode registers", mode: store.AccessModeOpen, obs: joinObs(SourceUpdate),
			check: func(t *testing.T, r Result) {
				g := r.Group
				if !r.GroupDirty || g == nil || g.ChatID != -100 || g.BotStatus != store.BotStatusPresent || g.Title != "New" || g.Type != "supergroup" ||
					*g.AddedByID != 2 || *g.AddedByName != "Bob" || !g.JoinedAt.Equal(tNow) {
					t.Fatalf("group = %+v", g)
				}
				if r.Request != nil || r.RequestDirty {
					t.Fatal("open mode wrote a request")
				}
				effects(t, r, EffectSync)
			},
		},
		{
			name: "allowlisted rejoin reuses row", cur: registered(store.BotStatusLeft), mode: store.AccessModeAllowlist, allowlisted: true, obs: joinObs(SourceUpdate),
			check: func(t *testing.T, r Result) {
				g := r.Group
				if g.ID != 7 || g.BotStatus != store.BotStatusPresent || *g.AddedByID != 2 || !g.JoinedAt.Equal(tNow) {
					t.Fatalf("group = %+v", g)
				}
				effects(t, r, EffectSync)
			},
		},
		{
			name: "probe registration has unknown adder and carries its admin list", cur: registered(store.BotStatusLeft), mode: store.AccessModeOpen,
			obs: Observation{ChatID: -100, Present: boolPtr(true), Source: SourceProbe, AddedBy: &Person{ID: 2}, Admins: admins, HasAdmin: true, AdminsAt: tBefore},
			check: func(t *testing.T, r Result) {
				g := r.Group
				if g.BotStatus != store.BotStatusPresent || g.AddedByID != nil || g.AddedByName != nil || !g.JoinedAt.Equal(tNow) {
					t.Fatalf("group = %+v", g)
				}
				if !r.ReplaceAdmins || !reflect.DeepEqual(r.Admins, admins) || !g.AdminsSyncedAt.Equal(tBefore) {
					t.Fatalf("admins not replaced: %+v", r)
				}
				effects(t, r)
			},
		},
		{
			name: "leave", cur: registered(store.BotStatusPresent), mode: store.AccessModeOpen,
			obs: Observation{ChatID: -100, Present: boolPtr(false), Source: SourceUpdate},
			check: func(t *testing.T, r Result) {
				g := r.Group
				if !r.GroupDirty || g.BotStatus != store.BotStatusLeft || g.LeftAt == nil || !g.LeftAt.Equal(tNow) || !g.JoinedAt.Equal(tBefore) {
					t.Fatalf("group = %+v", g)
				}
				if r.ReplaceAdmins {
					t.Fatal("leave must keep the admin list")
				}
				effects(t, r)
			},
		},
		{
			name: "repeated join is unchanged", cur: registered(store.BotStatusPresent), mode: store.AccessModeOpen,
			obs: Observation{ChatID: -100, Present: boolPtr(true), Source: SourceUpdate, AddedBy: &Person{ID: 2}},
			check: func(t *testing.T, r Result) {
				unchangedGroup(t, r, registered(store.BotStatusPresent))
				effects(t, r)
			},
		},
		{
			name: "repeated leave is unchanged", cur: registered(store.BotStatusLeft), mode: store.AccessModeAllowlist,
			obs: Observation{ChatID: -100, Present: boolPtr(false), Source: SourceProbe},
			check: func(t *testing.T, r Result) {
				unchangedGroup(t, r, registered(store.BotStatusLeft))
				effects(t, r)
			},
		},
		{
			name: "leave of unregistered group is unchanged", mode: store.AccessModeOpen,
			obs:   Observation{ChatID: -100, Present: boolPtr(false), Source: SourceProbe},
			check: func(t *testing.T, r Result) { unchangedGroup(t, r, nil); effects(t, r) },
		},
		{
			name: "present group no longer allowed leaves without notice", cur: registered(store.BotStatusPresent), mode: store.AccessModeAllowlist,
			obs: Observation{ChatID: -100, Present: boolPtr(true), Source: SourceProbe},
			check: func(t *testing.T, r Result) {
				unchangedGroup(t, r, registered(store.BotStatusPresent))
				effects(t, r, EffectLeave)
			},
		},
		{
			name: "full admin list replaces and records fetch start", cur: registered(store.BotStatusPresent), mode: store.AccessModeOpen,
			obs: Observation{ChatID: -100, Admins: admins, HasAdmin: true, AdminsAt: tBefore},
			check: func(t *testing.T, r Result) {
				if !r.ReplaceAdmins || !reflect.DeepEqual(r.Admins, admins) || r.Group.AdminsSyncedAt == nil || !r.Group.AdminsSyncedAt.Equal(tBefore) {
					t.Fatalf("result = %+v", r)
				}
				effects(t, r)
			},
		},
		{
			name: "full admin list ignored on left group", cur: registered(store.BotStatusLeft), mode: store.AccessModeOpen,
			obs: Observation{ChatID: -100, Admins: admins, HasAdmin: true, AdminsAt: tBefore},
			check: func(t *testing.T, r Result) {
				unchangedGroup(t, r, registered(store.BotStatusLeft))
				if r.ReplaceAdmins {
					t.Fatal("replaced admins of a left group")
				}
			},
		},
		{
			name: "one member change keeps sync time", cur: registered(store.BotStatusPresent), mode: store.AccessModeOpen,
			obs: Observation{ChatID: -100, Member: &MemberChange{TelegramID: 3, AdminType: store.AdminTypeAdmin, DisplayName: "Cy"}},
			check: func(t *testing.T, r Result) {
				unchangedGroup(t, r, registered(store.BotStatusPresent))
				if r.ReplaceAdmins || r.Member == nil || r.Member.TelegramID != 3 {
					t.Fatalf("result = %+v", r)
				}
			},
		},
		{
			name: "member change ignored on left group", cur: registered(store.BotStatusLeft), mode: store.AccessModeOpen,
			obs: Observation{ChatID: -100, Member: &MemberChange{TelegramID: 3}},
			check: func(t *testing.T, r Result) {
				if r.Member != nil {
					t.Fatal("member change applied to a left group")
				}
			},
		},
		{
			name: "title and type update", cur: registered(store.BotStatusLeft), mode: store.AccessModeOpen,
			obs: Observation{ChatID: -100, Title: strPtr("Renamed"), Type: "group"},
			check: func(t *testing.T, r Result) {
				if !r.GroupDirty || r.Group.Title != "Renamed" || r.Group.Type != "group" || r.Group.BotStatus != store.BotStatusLeft {
					t.Fatalf("group = %+v", r.Group)
				}
			},
		},
		{
			name: "same title and type unchanged", cur: registered(store.BotStatusPresent), mode: store.AccessModeOpen,
			obs:   Observation{ChatID: -100, Title: strPtr("Old"), Type: "supergroup"},
			check: func(t *testing.T, r Result) { unchangedGroup(t, r, registered(store.BotStatusPresent)) },
		},
		{
			name: "title of unregistered group not registered", mode: store.AccessModeOpen,
			obs:   Observation{ChatID: -100, Title: strPtr("X")},
			check: func(t *testing.T, r Result) { unchangedGroup(t, r, nil) },
		},
	}
}

func clone[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func TestTransitionTable(t *testing.T) {
	for _, tc := range transitionCases() {
		t.Run(tc.name, func(t *testing.T) {
			cur, req := clone(tc.cur), clone(tc.req)
			r1 := Transition(cur, tc.mode, tc.allowlisted, req, tc.obs, tNow)
			tc.check(t, r1)
			if !reflect.DeepEqual(cur, tc.cur) || !reflect.DeepEqual(req, tc.req) {
				t.Fatal("Transition mutated its inputs")
			}
			r2 := Transition(cur, tc.mode, tc.allowlisted, req, tc.obs, tNow)
			if !reflect.DeepEqual(r1, r2) {
				t.Fatalf("same input gave different results:\n%+v\n%+v", r1, r2)
			}
		})
	}
}

// Feeding a result back in is what Observe does on a repeated update: registrations must settle.
func TestTransitionSettles(t *testing.T) {
	for _, tc := range transitionCases() {
		if len(tc.obs.Admins) > 0 || tc.obs.Member != nil || (tc.mode == store.AccessModeAllowlist && !tc.allowlisted) {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			r1 := Transition(clone(tc.cur), tc.mode, tc.allowlisted, clone(tc.req), tc.obs, tNow)
			r2 := Transition(r1.Group, tc.mode, tc.allowlisted, r1.Request, tc.obs, tNow.Add(time.Minute))
			if r2.GroupDirty || len(r2.Effects) > 0 {
				t.Fatalf("second pass changed again: %+v", r2)
			}
		})
	}
}

func TestPlanMigration(t *testing.T) {
	old := &store.Group{ID: 1, ChatID: -1, BotStatus: store.BotStatusLeft}
	cases := []struct {
		name string
		oldG *store.Group
		newG *store.Group
		want MigrationPlan
	}{
		{name: "old only", oldG: old, want: MigrationPlan{BotStatus: store.BotStatusLeft}},
		{name: "both, new present keeps present", oldG: old, newG: &store.Group{ID: 2, ChatID: -2, BotStatus: store.BotStatusPresent}, want: MigrationPlan{DeleteID: 2, BotStatus: store.BotStatusPresent}},
		{name: "both, new left keeps old status", oldG: &store.Group{ID: 1, BotStatus: store.BotStatusPresent}, newG: &store.Group{ID: 2, BotStatus: store.BotStatusLeft}, want: MigrationPlan{DeleteID: 2, BotStatus: store.BotStatusPresent}},
		{name: "no old, no new", want: MigrationPlan{Noop: true}},
		{name: "no old, new exists", newG: &store.Group{ID: 2}, want: MigrationPlan{Noop: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 {
				if got := PlanMigration(tc.oldG, tc.newG); got != tc.want {
					t.Fatalf("plan = %+v, want %+v", got, tc.want)
				}
			}
		})
	}
}

func TestTransitionLeftAt(t *testing.T) {
	left := func() *store.Group {
		g := registered(store.BotStatusLeft)
		g.LeftAt = &tBefore
		purged := tBefore.Add(time.Minute)
		g.PurgedAt = &purged
		return g
	}
	t.Run("#1 join update clears left_at", func(t *testing.T) {
		cur := left()
		r := Transition(cur, store.AccessModeOpen, false, nil, joinObs(SourceUpdate), tNow)
		g := r.Group
		if !r.GroupDirty || g.LeftAt != nil || g.BotStatus != store.BotStatusPresent || !g.JoinedAt.Equal(tNow) ||
			g.AddedByID == nil || *g.AddedByID != 2 || g.PurgedAt == nil || !g.PurgedAt.Equal(*cur.PurgedAt) {
			t.Fatalf("group = %+v", g)
		}
	})
	t.Run("#2 query finds bot present", func(t *testing.T) {
		obs := Observation{ChatID: -100, Type: "supergroup", Present: boolPtr(true), Source: SourceProbe}
		r := Transition(left(), store.AccessModeOpen, false, nil, obs, tNow)
		if r.Group.LeftAt != nil || r.Group.BotStatus != store.BotStatusPresent {
			t.Fatalf("group = %+v", r.Group)
		}
	})
	t.Run("#3 leave sets left_at", func(t *testing.T) {
		obs := Observation{ChatID: -100, Present: boolPtr(false), Source: SourceUpdate}
		r := Transition(registered(store.BotStatusPresent), store.AccessModeOpen, false, nil, obs, tNow)
		if r.Group.LeftAt == nil || !r.Group.LeftAt.Equal(tNow) {
			t.Fatalf("left_at = %v", r.Group.LeftAt)
		}
	})
}
