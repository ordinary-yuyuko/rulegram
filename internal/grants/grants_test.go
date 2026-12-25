package grants_test

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/testutil/testdb"
)

//go:fix inline
func bp(b bool) *bool { return new(b) }

func setItem(s *grants.Set, it grants.Item, v bool) {
	switch it {
	case grants.References:
		s.References = v
	case grants.PublicPages:
		s.PublicPages = v
	case grants.Images:
		s.Images = v
	case grants.PersonalChannel:
		s.PersonalChannel = v
	case grants.ImageStorage:
		s.ImageStorage = v
	}
}

func setColumn(g *store.Group, it grants.Item, v *bool) {
	switch it {
	case grants.References:
		g.GrantReferences = v
	case grants.PublicPages:
		g.GrantPublicPages = v
	case grants.Images:
		g.GrantImages = v
	case grants.PersonalChannel:
		g.GrantPersonalChannel = v
	case grants.ImageStorage:
		g.GrantImageStorage = v
	}
}

var items = []grants.Item{grants.References, grants.PublicPages, grants.Images, grants.PersonalChannel, grants.ImageStorage}

func TestItemNames(t *testing.T) {
	want := []string{"references", "public_pages", "images", "personal_channel", "image_storage"}
	for i, it := range items {
		if string(it) != want[i] {
			t.Errorf("item %d = %q, want %q", i, it, want[i])
		}
	}
}

func TestEffective(t *testing.T) {
	for _, it := range items {
		for _, def := range []bool{false, true} {
			for _, exc := range []*bool{nil, new(false), new(true)} {
				var d grants.Set
				setItem(&d, it, def)
				g := &store.Group{}
				setColumn(g, it, exc)
				want := def
				if exc != nil {
					want = *exc
				}
				var w grants.Set
				setItem(&w, it, want)
				if got := grants.Effective(d, g); got != w {
					t.Errorf("%s default=%v exc=%v: got %+v, want %+v", it, def, exc, got, w)
				}
			}
		}
	}
}

func TestDefaultsUnsetMeansDenied(t *testing.T) {
	db := testdb.Open(t)
	got, err := grants.New(db).Defaults(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != (grants.Set{}) {
		t.Fatalf("defaults = %+v", got)
	}
}

func TestCustom(t *testing.T) {
	if grants.Custom(&store.Group{}) {
		t.Error("all null: custom = true")
	}
	for _, it := range items {
		for _, v := range []bool{false, true} {
			g := &store.Group{}
			setColumn(g, it, new(v))
			if !grants.Custom(g) {
				t.Errorf("%s=%v: custom = false", it, v)
			}
		}
	}
}

func TestForReadsSettingsOnce(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	svc := grants.New(db)
	if err := svc.SetDefaults(ctx, grants.Set{References: true, Images: true}, 1); err != nil {
		t.Fatal(err)
	}
	var queries int
	if err := db.Callback().Query().Before("gorm:query").Register("count", func(*gorm.DB) { queries++ }); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Raw().Before("gorm:raw").Register("count_raw", func(*gorm.DB) { queries++ }); err != nil {
		t.Fatal(err)
	}
	g := &store.Group{ID: 1, GrantImages: new(false), GrantImageStorage: new(true)}
	got, err := svc.For(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	if queries != 1 {
		t.Errorf("queries = %d, want 1", queries)
	}
	if want := (grants.Set{References: true, ImageStorage: true}); got != want {
		t.Errorf("For = %+v, want %+v", got, want)
	}
}

func TestSetDefaultsRoundTrip(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	svc := grants.New(db)
	want := grants.Set{References: true, PublicPages: false, Images: true, PersonalChannel: false, ImageStorage: true}
	if err := svc.SetDefaults(ctx, want, 7); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Defaults(ctx)
	if err != nil || got != want {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	keys := []string{"grants.references", "grants.public_pages", "grants.images", "grants.personal_channel", "grants.image_storage"}
	rows, err := store.GetSettings(ctx, db, keys...)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 || rows["grants.references"] != "true" || rows["grants.public_pages"] != "false" {
		t.Fatalf("rows = %v", rows)
	}
	if err := svc.SetDefaults(ctx, grants.Set{}, 7); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Defaults(ctx); got != (grants.Set{}) {
		t.Fatalf("after reset = %+v", got)
	}
}

func TestSetGroupReplaces(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	g := store.Group{ChatID: -1, Title: "g", Type: "supergroup", BotStatus: store.BotStatusPresent, JoinedAt: time.Now().UTC(),
		GrantReferences: new(true), GrantImages: new(false)}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	svc := grants.New(db)
	in := grants.Exceptions{PublicPages: new(true), ImageStorage: new(false)}
	out, err := svc.SetGroup(ctx, g.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if out.References != nil || out.Images != nil || out.PersonalChannel != nil ||
		out.PublicPages == nil || !*out.PublicPages || out.ImageStorage == nil || *out.ImageStorage {
		t.Fatalf("returned %+v", out)
	}
	var got store.Group
	if err := db.First(&got, g.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.GrantReferences != nil || got.GrantImages != nil || got.GrantPersonalChannel != nil ||
		got.GrantPublicPages == nil || !*got.GrantPublicPages || got.GrantImageStorage == nil || *got.GrantImageStorage {
		t.Fatalf("stored %+v", got)
	}
}
