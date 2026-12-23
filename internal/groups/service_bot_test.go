package groups

import (
	"context"
	"testing"

	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil/testdb"
)

func TestObserveWriteBackKeepsBinding(t *testing.T) {
	db1, db2 := testdb.OpenPair(t)
	h := newHarness(t, func(o *Options) { o.DB = db1 })
	h.db = db1
	ctx := context.Background()
	g := h.seed(t, -701, store.BotStatusPresent, 0)

	stale, err := store.GetGroup(ctx, db1, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	userBot := int64(7001)
	at := h.clock.Now()
	if err := db2.Transaction(func(tx *gorm.DB) error {
		return store.SetServiceBot(ctx, tx, g.ID, store.ServiceBotKindUser, userBot, at)
	}); err != nil {
		t.Fatal(err)
	}
	if err := db2.Model(&store.Group{}).Where("id = ?", g.ID).UpdateColumns(map[string]any{
		"service_bot_delegation": true, "send_nodes_delegation": true, "service_bot_down_since": at,
	}).Error; err != nil {
		t.Fatal(err)
	}

	title := "Renamed"
	res := Transition(stale, store.AccessModeOpen, false, nil, Observation{ChatID: g.ChatID, Title: &title}, at)
	if res.Group == nil || !res.GroupDirty {
		t.Fatalf("rename is not a write-back: %+v", res)
	}
	if err := db1.Transaction(func(tx *gorm.DB) error { return h.svc.apply(ctx, tx, stale, res) }); err != nil {
		t.Fatal(err)
	}

	var got store.Group
	if err := db2.Take(&got, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Title != title {
		t.Fatalf("write-back lost the title: %q", got.Title)
	}
	if got.ServiceBotKind != store.ServiceBotKindUser || got.ServiceBotID == nil || *got.ServiceBotID != userBot || got.ServiceBotEpoch != 1 ||
		!got.ServiceBotDelegation || !got.SendNodesDelegation || got.ServiceBotDownSince == nil {
		t.Fatalf("write-back overwrote the binding or switches: %+v", got)
	}

	if err := db2.Transaction(func(tx *gorm.DB) error {
		_, _, err := store.ClearServiceBot(ctx, tx, g.ID, "manual", at)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stale, err = store.GetGroup(ctx, db1, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db2.Transaction(func(tx *gorm.DB) error {
		return store.SetServiceBot(ctx, tx, g.ID, store.ServiceBotKindInstance, 0, at)
	}); err != nil {
		t.Fatal(err)
	}
	again := "Again"
	res = Transition(stale, store.AccessModeOpen, false, nil, Observation{ChatID: g.ChatID, Title: &again}, at)
	if err := db1.Transaction(func(tx *gorm.DB) error { return h.svc.apply(ctx, tx, stale, res) }); err != nil {
		t.Fatal(err)
	}
	if err := db2.Take(&got, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.ServiceBotKind != store.ServiceBotKindInstance || got.ServiceBotEpoch != 3 || got.UnboundReason != nil || got.UnboundAt != nil {
		t.Fatalf("write-back brought back the unbinding: %+v", got)
	}
}

func TestListsUseServiceState(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	yes, no := true, false
	const me = 42
	adm := store.GroupAdmin{TelegramID: me, AdminType: "owner", DisplayName: "Me"}
	none := h.seed(t, -801, store.BotStatusPresent, 0, adm)
	granted := h.bind(t, h.seed(t, -802, store.BotStatusPresent, 0, adm), store.ServiceBotKindInstance, nil, &yes)
	denied := h.bind(t, h.seed(t, -803, store.BotStatusPresent, 0, adm), store.ServiceBotKindInstance, nil, &no)
	userBot := int64(7001)
	user := h.bind(t, h.seed(t, -804, store.BotStatusPresent, 0, adm), store.ServiceBotKindUser, &userBot, nil)
	for _, g := range []*store.Group{none, granted, denied, user} {
		h.allow(t, g.ChatID)
	}

	for _, mode := range []string{store.AccessModeOpen, store.AccessModeAllowlist} {
		h.setMode(t, mode)
		all, _, err := h.svc.ListAll(ctx, AllFilter{}, 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		mine, err := h.svc.ListMine(ctx, me)
		if err != nil {
			t.Fatal(err)
		}
		views := map[int64]GroupView{}
		for _, v := range all {
			views[v.ID] = v
		}
		for _, v := range mine {
			if views[v.ID].Serving != v.Serving {
				t.Fatalf("%s: group %d lists disagree", mode, v.ID)
			}
		}
		if len(mine) != 4 || len(views) != 4 {
			t.Fatalf("%s: %d mine, %d all", mode, len(mine), len(views))
		}
		for _, g := range []*store.Group{none, granted, denied, user} {
			d, err := h.svc.Detail(ctx, g.ID)
			if err != nil {
				t.Fatal(err)
			}
			if views[g.ID].Serving != d.Serving {
				t.Fatalf("%s: group %d list serving %v, detail %v", mode, g.ChatID, views[g.ID].Serving, d.Serving)
			}
		}
		if !views[granted.ID].Serving || views[denied.ID].Serving || views[user.ID].Serving || views[none.ID].Serving != (mode == store.AccessModeAllowlist) {
			t.Fatalf("%s: serving %+v", mode, views)
		}
		if v := views[user.ID]; v.ServiceBotKind != store.ServiceBotKindUser || v.ServiceBotID == nil || *v.ServiceBotID != userBot {
			t.Fatalf("%s: user row %+v", mode, v)
		}
		if !views[granted.ID].InstanceBotGranted || views[denied.ID].InstanceBotGranted ||
			views[none.ID].InstanceBotGranted != (mode == store.AccessModeAllowlist) {
			t.Fatalf("%s: instance_bot_granted %+v", mode, views)
		}
	}
}
