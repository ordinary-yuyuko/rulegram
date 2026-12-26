package blueprint_test

import (
	"testing"

	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/nodes"
)

func TestReferenceCoversEveryKindAndType(t *testing.T) {
	ref := blueprint.BuildReference()
	if len(ref.NodeKinds) != len(nodes.All()) {
		t.Errorf("node kinds = %d, want %d", len(ref.NodeKinds), len(nodes.All()))
	}
	if len(ref.Types) != len(nodes.FieldTable) {
		t.Errorf("types = %d, want %d", len(ref.Types), len(nodes.FieldTable))
	}
	if len(ref.Events) != len(nodes.EventOrder) {
		t.Errorf("events = %d, want %d", len(ref.Events), len(nodes.EventOrder))
	}
	if ref.Limits["expr"] == 0 || ref.Limits["nodes"] != nodes.MaxNodes {
		t.Errorf("limits = %v", ref.Limits)
	}
}
