package blueprint

import (
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/nodes"
)

func TestGraphNodeSchemaCoversKinds(t *testing.T) {
	r := huma.NewMapRegistry(schemaRefPrefix, huma.DefaultSchemaNamer)
	s := GraphNode{}.Schema(r)
	if s.Discriminator == nil || s.Discriminator.PropertyName != "kind" {
		t.Fatalf("discriminator = %+v", s.Discriminator)
	}
	if len(s.OneOf) != len(nodes.All()) {
		t.Fatalf("oneOf has %d, kinds %d", len(s.OneOf), len(nodes.All()))
	}
	seen := map[string]bool{}
	for _, k := range nodes.All() {
		ref := s.Discriminator.Mapping[k.Name()]
		sub := r.SchemaFromRef(ref)
		if sub == nil {
			t.Fatalf("%s: no schema at %q", k.Name(), ref)
		}
		enum := sub.Properties["kind"].Enum
		if len(enum) != 1 || enum[0] != k.Name() {
			t.Errorf("%s: kind enum = %v", k.Name(), enum)
		}
		if sub.AdditionalProperties != false {
			t.Errorf("%s: additionalProperties = %v", k.Name(), sub.AdditionalProperties)
		}
		found := false
		for _, o := range s.OneOf {
			found = found || o.Ref == ref
		}
		if !found || seen[ref] {
			t.Errorf("%s: ref %q missing or shared", k.Name(), ref)
		}
		seen[ref] = true
	}
}
