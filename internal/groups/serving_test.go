package groups

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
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

const (
	ubMissing = iota
	ubGood
	ubBlocked
	ubBanned
	ubTokenInvalid
	ubOccupied
	ubAbsent
	ubNotAllowed
	ubGrantUnset
)

var ubCases = []struct {
	fault int
	why   string
}{
	{ubMissing, WhyBotMissing},
	{ubGood, ""},
	{ubBlocked, WhyBotDisabled},
	{ubBanned, WhyRegistrantBanned},
	{ubTokenInvalid, WhyTokenInvalid},
	{ubOccupied, WhyOccupied},
	{ubAbsent, WhyBotAbsent},
	{ubNotAllowed, WhyNotAllowed},
	{ubGrantUnset, WhyNotAllowed},
}

func (h *harness) userBotFor(t *testing.T, g *store.Group, fault int, botID int64) int64 {
	t.Helper()
	if fault == ubMissing {
		return botID
	}
	ctx := context.Background()
	now := h.clock.Now()
	owner := botID + 100000
	b := store.UserBot{BotID: botID, OwnerTgID: owner, Username: "ub" + itoa(botID), Name: "UB", TokenRev: 1,
		TokenState: store.UserBotTokenOK, RegisteredAt: now}
	switch fault {
	case ubTokenInvalid:
		b.TokenState = store.UserBotTokenInvalid
		b.TokenInvalidAt = &now
	case ubOccupied:
		b.OccupiedSince = &now
	}
	if err := store.CreateUserBot(ctx, h.db, &b); err != nil {
		t.Fatal(err)
	}
	switch fault {
	case ubBlocked:
		if _, err := store.BlockUserBot(ctx, h.db, botID, 1, now); err != nil {
			t.Fatal(err)
		}
	case ubBanned:
		if _, err := store.SetRegistrantBanned(ctx, h.db, owner, true, 1, now); err != nil {
			t.Fatal(err)
		}
	}
	status := store.BotStatusPresent
	if fault == ubAbsent {
		status = store.BotStatusLeft
	}
	if err := store.UpsertUserBotChat(ctx, h.db, store.UserBotChat{BotID: botID, ChatID: g.ChatID, Status: status, Title: g.Title, Type: g.Type, SeenAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertUserBotChat(ctx, h.db, store.UserBotChat{BotID: botID, ChatID: -42, Status: store.BotStatusPresent, Title: "x", Type: "group", SeenAt: now}); err != nil {
		t.Fatal(err)
	}
	if fault != ubGrantUnset {
		if _, err := store.CreateUserBotGrantIfAbsent(ctx, h.db, store.UserBotGrant{BotID: botID, GroupID: g.ID, Allowed: fault != ubNotAllowed, ChangedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	return botID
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
					if kind != store.ServiceBotKindUser {
						g := h.seed(t, chat, status, -1)
						if allowed {
							h.allow(t, chat)
						}
						rows = append(rows, row{h.bind(t, g, kind, nil, grant), allowed})
						continue
					}
					for _, c := range ubCases {
						chat--
						g := h.seed(t, chat, status, -1)
						if allowed {
							h.allow(t, chat)
						}
						userBot++
						id := h.userBotFor(t, g, c.fault, userBot)
						rows = append(rows, row{h.bind(t, g, kind, &id, grant), allowed})
					}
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
			served, servedUser := 0, 0
			for _, r := range rows {
				st, err := h.svc.ServiceState(ctx, r.g)
				if err != nil {
					t.Fatal(err)
				}
				want := st.Serving
				if inSQL[r.g.ID] != want || col[r.g.ID] != want {
					t.Fatalf("group %d (%s, allowlisted=%v, kind=%q, bot=%v, grant=%v, why=%q): Go=%v ServingSQL=%v ServingColumn=%v",
						r.g.ChatID, r.g.BotStatus, r.allowlisted, r.g.ServiceBotKind, r.g.ServiceBotID, r.g.InstanceBotGrant, st.Why, want, inSQL[r.g.ID], col[r.g.ID])
				}
				if want {
					served++
					if r.g.ServiceBotKind == store.ServiceBotKindUser {
						servedUser++
					}
				}
			}
			if served == 0 || served == len(rows) || servedUser == 0 {
				t.Fatalf("batch does not separate the rules: %d of %d serving, %d by a user bot", served, len(rows), servedUser)
			}
		})
	}
	if st, err := h.svc.ServiceState(ctx, nil); err != nil || st.Serving {
		t.Fatalf("nil group: %+v, %v", st, err)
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

	userGroups := map[int]*store.Group{}
	for i, c := range ubCases {
		g := h.seed(t, int64(-520-i), store.BotStatusPresent, -1)
		id := h.userBotFor(t, g, c.fault, int64(7200+i))
		userGroups[c.fault] = h.bind(t, g, store.ServiceBotKindUser, &id, &no)
		setEpoch(userGroups[c.fault], int64(10+i))
	}
	for i, c := range ubCases {
		g := userGroups[c.fault]
		check(g, ServiceState{Admitted: true, BotID: int64(7200 + i), Epoch: int64(10 + i), Serving: c.why == "", Why: c.why})
	}

	order := h.seed(t, -540, store.BotStatusPresent, -1)
	orderBot := int64(7300)
	now := h.clock.Now()
	if err := store.CreateUserBot(ctx, h.db, &store.UserBot{BotID: orderBot, OwnerTgID: 77, Username: "o", Name: "O", TokenRev: 1,
		TokenState: store.UserBotTokenInvalid, OccupiedSince: &now, RegisteredAt: now}); err != nil {
		t.Fatal(err)
	}
	order = h.bind(t, order, store.ServiceBotKindUser, &orderBot, nil)
	steps := []struct {
		why string
		fix func()
	}{
		{WhyBotDisabled, func() { _, _ = store.UnblockUserBot(ctx, h.db, orderBot) }},
		{WhyRegistrantBanned, func() { _, _ = store.SetRegistrantBanned(ctx, h.db, 77, false, 1, now) }},
		{WhyTokenInvalid, func() {
			h.db.Model(&store.UserBot{}).Where("bot_id = ?", orderBot).UpdateColumn("token_state", store.UserBotTokenOK)
		}},
		{WhyOccupied, func() { h.db.Model(&store.UserBot{}).Where("bot_id = ?", orderBot).UpdateColumn("occupied_since", nil) }},
		{WhyBotAbsent, func() {
			_ = store.UpsertUserBotChat(ctx, h.db, store.UserBotChat{BotID: orderBot, ChatID: order.ChatID, Status: store.BotStatusPresent, Title: "o", Type: "supergroup", SeenAt: now})
		}},
		{WhyNotAllowed, func() {
			_ = store.SaveUserBotGrant(ctx, h.db, store.UserBotGrant{BotID: orderBot, GroupID: order.ID, Allowed: true, ChangedAt: now.Add(time.Second)})
		}},
		{"", nil},
	}
	if _, err := store.BlockUserBot(ctx, h.db, orderBot, 1, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetRegistrantBanned(ctx, h.db, 77, true, 1, now); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertUserBotChat(ctx, h.db, store.UserBotChat{BotID: orderBot, ChatID: order.ChatID, Status: store.BotStatusLeft, Title: "o", Type: "supergroup", SeenAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateUserBotGrantIfAbsent(ctx, h.db, store.UserBotGrant{BotID: orderBot, GroupID: order.ID, ChangedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		check(order, ServiceState{Admitted: true, BotID: orderBot, Serving: step.why == "", Why: step.why})
		if step.fix != nil {
			step.fix()
		}
	}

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
