package ops

import (
	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
)

// StaticData is what the frontend's mock backend and tests must not keep their own copy of.
// madoumaki static writes it as JSON in the same shape the API returns.
type StaticData struct {
	BlueprintOptions BlueprintOptions `json:"blueprint_options"`
	GroupActions     []string         `json:"group_actions"`
}

func Static() StaticData {
	return StaticData{
		BlueprintOptions: blueprintOptions(blueprint.StaticOptions()),
		GroupActions:     authz.GroupActions(),
	}
}
