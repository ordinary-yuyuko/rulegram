package groups

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/store"
)

type recordedNotice struct {
	sent *[]string
	name string
}

func (n recordedNotice) Send(context.Context) { *n.sent = append(*n.sent, n.name) }

type fakeAdminsHook struct {
	calls   int
	admins  []store.GroupAdmin
	group   int64
	err     error
	write   func(tx *gorm.DB) error
	sent    []string
	inTx    []string
	notices []string
}

func (f *fakeAdminsHook) AdminsReplaced(ctx context.Context, tx *gorm.DB, g *store.Group, admins []store.GroupAdmin) ([]Notice, error) {
	f.calls++
	f.group = g.ID
	f.admins = admins
	f.inTx = append([]string(nil), f.sent...)
	if f.write != nil {
		if err := f.write(tx); err != nil {
			return nil, err
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	var out []Notice
	for _, n := range f.notices {
		out = append(out, recordedNotice{sent: &f.sent, name: n})
	}
	return out, nil
}

func TestAdminsHook(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	g := h.seed(t, -801, store.BotStatusPresent, 0)
	hook := &fakeAdminsHook{notices: []string{"a", "b"}}
	h.svc.SetAdminsHook(hook)

	admins := []store.GroupAdmin{{TelegramID: 42, AdminType: store.AdminTypeOwner, DisplayName: "o"}}
	obs := Observation{ChatID: g.ChatID, Source: SourceProbe, Admins: admins, HasAdmin: true, AdminsAt: h.clock.Now()}
	hook.write = func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&store.GroupAdmin{}).Where("group_id = ? AND telegram_id = ?", g.ID, 42).Count(&n).Error; err != nil {
			return err
		}
		if n != 1 {
			t.Errorf("hook ran before the admin list was replaced")
		}
		return tx.Model(&store.Group{}).Where("id = ?", g.ID).UpdateColumn("service_bot_kind", store.ServiceBotKindNone).Error
	}
	if err := h.svc.Observe(ctx, obs); err != nil {
		t.Fatal(err)
	}
	if hook.calls != 1 || hook.group != g.ID || len(hook.admins) != 1 || hook.admins[0].TelegramID != 42 {
		t.Fatalf("hook: %+v", hook)
	}
	if len(hook.inTx) != 0 || len(hook.sent) != 2 || hook.sent[0] != "a" || hook.sent[1] != "b" {
		t.Fatalf("notices: in tx %v, sent %v", hook.inTx, hook.sent)
	}
	if got := h.group(t, g.ChatID); got.ServiceBotKind != store.ServiceBotKindNone {
		t.Fatalf("hook write not committed: %+v", got)
	}

	title := "Renamed"
	if err := h.svc.Observe(ctx, Observation{ChatID: g.ChatID, Title: &title}); err != nil {
		t.Fatal(err)
	}
	if hook.calls != 1 {
		t.Fatalf("hook ran without an admin list: %d", hook.calls)
	}

	hook.sent, hook.err = nil, errors.New("boom")
	hook.write = func(tx *gorm.DB) error {
		return tx.Model(&store.Group{}).Where("id = ?", g.ID).UpdateColumn("service_bot_kind", store.ServiceBotKindInstance).Error
	}
	obs.Admins = nil
	if err := h.svc.Observe(ctx, obs); err == nil {
		t.Fatal("hook error not returned")
	}
	if len(hook.sent) != 0 {
		t.Fatalf("notices sent after a failed hook: %v", hook.sent)
	}
	got := h.group(t, g.ChatID)
	if got.ServiceBotKind != store.ServiceBotKindNone {
		t.Fatalf("failed hook's write committed: %+v", got)
	}
	if list, _ := store.ListGroupAdmins(ctx, h.db, g.ID); len(list) != 1 {
		t.Fatalf("failed hook did not roll back the admin list: %+v", list)
	}
}
