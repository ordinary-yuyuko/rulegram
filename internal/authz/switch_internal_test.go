package authz

import (
	"testing"

	"github.com/madousho-ai/madoumaki/internal/store"
)

func TestTableSwitchesKnown(t *testing.T) {
	g := &store.Group{LLMUpstreamDelegation: true, RecordExportDelegation: true, ServiceBotDelegation: true, SendNodesDelegation: true}
	for action, e := range Table {
		if e.AdminSwitch != "" && !switchOn(g, e.AdminSwitch) {
			t.Fatalf("%s: switch %q not recognised", action, e.AdminSwitch)
		}
	}
	if switchOn(g, "nope") || switchOn(&store.Group{}, SwitchLLMUpstreamDelegation) || switchOn(&store.Group{}, "service_bot_delegation") {
		t.Fatal("switchOn")
	}
	if !switchOn(&store.Group{ServiceBotDelegation: true}, "service_bot_delegation") {
		t.Fatal("service_bot_delegation not recognised")
	}
	if switchOn(&store.Group{}, "send_nodes_delegation") || !switchOn(&store.Group{SendNodesDelegation: true}, "send_nodes_delegation") {
		t.Fatal("send_nodes_delegation not recognised")
	}
}
