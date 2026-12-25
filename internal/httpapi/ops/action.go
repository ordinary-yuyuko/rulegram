package ops

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
)

// MetaAction names the 群操作 an operation needs; the router hook authorizes it before the handler runs.
const MetaAction = "mdm.action"

func Action(op huma.Operation, action string) huma.Operation {
	op.Security = secured
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata[MetaAction] = action
	return op
}

const (
	MetaScope = "mdm.scope"
	ScopeBots = "bots"
)

func BotsScope(op huma.Operation) huma.Operation {
	op.Security = secured
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata[MetaScope] = ScopeBots
	return op
}

type callerKey struct{}
type grantKey struct{}
type scopeKey struct{}

func WithScope(ctx huma.Context, scope string) huma.Context {
	return huma.WithValue(ctx, scopeKey{}, scope)
}

const ScopeFull = "full"

func Scope(ctx context.Context) string {
	if s, ok := ctx.Value(scopeKey{}).(string); ok {
		return s
	}
	return ScopeFull
}

func WithCaller(ctx huma.Context, c authz.Caller) huma.Context {
	return huma.WithValue(ctx, callerKey{}, c)
}

func WithGrant(ctx huma.Context, g authz.Grant) huma.Context {
	return huma.WithValue(ctx, grantKey{}, g)
}

func Caller(ctx context.Context) (authz.Caller, bool) {
	c, ok := ctx.Value(callerKey{}).(authz.Caller)
	return c, ok
}

func Granted(ctx context.Context) (authz.Grant, bool) {
	g, ok := ctx.Value(grantKey{}).(authz.Grant)
	return g, ok
}
