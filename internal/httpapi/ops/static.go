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
	Shapes           StaticShapes     `json:"shapes"`
}

// StaticShapes lets the mock answer a graph check with the same expression scope the server builds.
type StaticShapes struct {
	Types    []blueprint.RefType           `json:"types"`
	Decision []blueprint.RefDecisionAnswer `json:"decision"`
	KVOps    []blueprint.RefKVOp           `json:"kv_ops"`
	Run      blueprint.RefRun              `json:"run"`
}

func Static() StaticData {
	ref := blueprint.BuildReference()
	return StaticData{
		BlueprintOptions: blueprintOptions(blueprint.StaticOptions()),
		GroupActions:     authz.GroupActions(),
		Shapes:           StaticShapes{Types: ref.Types, Decision: ref.Decision, KVOps: ref.KVOps, Run: ref.Run},
	}
}
