package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/access"
	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/clientinfo"
	"github.com/madousho-ai/madoumaki/internal/dryrun"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/httpapi/middleware"
	"github.com/madousho-ai/madoumaki/internal/httpapi/ops"
	"github.com/madousho-ai/madoumaki/internal/imagestore"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/recordexports"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/userbots"
	"github.com/madousho-ai/madoumaki/web"
)

const CookieAuth = ops.CookieAuth

type BotStatus = ops.BotStatus

type RecordExportBackend = ops.RecordExportBackend

type Deps struct {
	Version   string
	Log       *slog.Logger
	DB        *gorm.DB
	Redis     *redis.Client
	Auth      *auth.Service
	Resolver  *clientinfo.Resolver
	PublicURL string
	Secure    bool
	Static    fs.FS
	Authz     Authorizer
	// Eligibility 为 nil 时不复查登录权限
	Eligibility  Eligibility
	Groups       *groups.Service
	Access       *access.Service
	LLMUpstreams *llmupstreams.Service
	Blueprints   *blueprint.Service
	Grants       *grants.Service
	Records      *records.Service
	Profiles     *profiles.Service
	Actions      *actions.Service
	Images       *imagestore.Store
	DryRun       *dryrun.Service
	Retention    *retention.Service
	GroupKV      *groupkv.Service
	BotStatus    ops.BotStatus
	UserBots     *userbots.Service

	RecordExports       *recordexports.Service
	RecordExportBackend *ops.RecordExportBackend
}

type Authorizer interface {
	Authorize(ctx context.Context, caller authz.Caller, action, groupIDParam string) (authz.Grant, error)
}

type Eligibility interface {
	Eligible(ctx context.Context, telegramID int64, atLogin bool) (authz.Eligibility, error)
}

var wrapNewErrorOnce sync.Once

// huma echoes request values (whole request bodies, raw bytes of broken JSON, the field itself)
// into errors[].value of validation and parse errors, which would leak secrets such as LLM upstream
// keys; huma has no switch for this and every error goes through huma.NewError (research R14).
func wrapNewError() {
	wrapNewErrorOnce.Do(func() {
		orig := huma.NewError
		//nolint:reassign // wrapping huma's global error hook is the intended extension point
		huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
			se := orig(status, msg, errs...)
			if m, ok := se.(*huma.ErrorModel); ok {
				for _, d := range m.Errors {
					if d != nil {
						d.Value = nil
					}
				}
			}
			return se
		}
	})
}

func NewAPIConfig(version string) huma.Config {
	wrapNewError()
	cfg := huma.DefaultConfig("Madoumaki API", version)
	cfg.OpenAPIPath = ""
	cfg.DocsPath = ""
	cfg.SchemasPath = ""
	// DefaultConfig's only create hook adds the $schema link transformer, which would point at the disabled /schemas route.
	cfg.CreateHooks = nil
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		CookieAuth: {Type: "apiKey", In: "cookie", Name: middleware.SessionCookieName},
	}
	return cfg
}

func RegisterOperations(api huma.API, deps Deps) {
	ops.RegisterAuth(api, deps.Auth, deps.Secure)
	ops.RegisterMe(api, deps.Auth, deps.Secure)
	ops.RegisterSessions(api, deps.Auth, deps.Secure)
	ops.RegisterGroups(api, deps.Groups, deps.RecordExports, deps.BotStatus)
	ops.RegisterRootGroups(api, deps.Groups, deps.Blueprints, deps.Retention, deps.GroupKV, deps.BotStatus)
	ops.RegisterRootAccess(api, deps.Access)
	ops.RegisterServiceBot(api, deps.UserBots, deps.Groups, deps.BotStatus)
	ops.RegisterRootBots(api, deps.UserBots)
	ops.RegisterMyBots(api, deps.UserBots, deps.BotStatus)
	ops.RegisterRootLLMUpstreams(api, deps.LLMUpstreams)
	ops.RegisterGroupLLMUpstreams(api, deps.LLMUpstreams, deps.Groups)
	ops.RegisterUsage(api, deps.LLMUpstreams, deps.Retention)
	ops.RegisterRetention(api, deps.Retention)
	ops.RegisterBlueprints(api, deps.Blueprints, deps.Records)
	ops.RegisterRecords(api, deps.Records, deps.Blueprints, deps.UserBots, deps.BotStatus)
	ops.RegisterImages(api, deps.Images)
	ops.RegisterDryRun(api, deps.DryRun)
	ops.RegisterRootBlueprints(api, deps.Blueprints, deps.Groups, deps.BotStatus)
	ops.RegisterRootGrants(api, deps.Grants)
	ops.RegisterRootLookupBudget(api, deps.Grants)
	ops.RegisterRootProfiles(api, deps.Profiles)
	ops.RegisterActions(api, deps.Actions, deps.UserBots, deps.BotStatus)
	ops.RegisterRecordExports(api, deps.RecordExports, deps.Groups)
	ops.RegisterRootRecordExports(api, deps.RecordExports, deps.RecordExportBackend)
	ops.RegisterGroupKV(api, deps.GroupKV)
	ops.RegisterRootGroupKV(api, deps.GroupKV)
}

func NewRouter(deps Deps) http.Handler {
	h, _ := Build(deps)
	return h
}

func Build(deps Deps) (http.Handler, huma.API) {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.Resolver == nil {
		deps.Resolver = clientinfo.NewResolver(nil)
	}
	if deps.Authz == nil {
		deps.Authz = authz.RootOnly{}
	}
	if deps.Static == nil {
		sub, err := fs.Sub(web.Dist, "dist")
		if err != nil {
			panic(err)
		}
		deps.Static = sub
	}

	r := chi.NewMux()
	r.Use(
		middleware.Recoverer(deps.Log),
		middleware.ClientInfo(deps.Resolver),
		middleware.Logger(deps.Log),
		middleware.OriginCheck(deps.PublicURL),
		middleware.LoadSession(deps.Auth, deps.Secure),
	)

	api := humachi.New(r, NewAPIConfig(deps.Version))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		op := ctx.Operation()
		if len(op.Security) == 0 {
			next(ctx)
			return
		}
		cur, ok := auth.CurrentFrom(ctx.Context())
		if !ok {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "login required")
			return
		}
		caller := authz.Caller{TelegramID: cur.User.TelegramID, IsRoot: deps.Auth != nil && deps.Auth.IsRoot(cur.User.TelegramID)}
		if deps.Eligibility != nil && !caller.IsRoot {
			el, ok := checkEligible(api, ctx, deps, caller.TelegramID)
			if !ok {
				return
			}
			if el == authz.BotsOnly {
				if !botsOnlyAllowed(op) {
					ctx.SetHeader("X-Madoumaki-Reason", "bots_only")
					_ = huma.WriteErr(api, ctx, http.StatusForbidden, "only my bots are available")
					return
				}
				ctx = ops.WithScope(ctx, ops.ScopeBots)
			}
		}
		ctx = ops.WithCaller(ctx, caller)
		action, _ := op.Metadata[ops.MetaAction].(string)
		if action == "" {
			next(ctx)
			return
		}
		grant, err := deps.Authz.Authorize(ctx.Context(), caller, action, ctx.Param("group_id"))
		if err != nil {
			writeAuthzErr(api, ctx, deps.Log, err)
			return
		}
		next(ops.WithGrant(ctx, grant))
	})
	RegisterOperations(api, deps)

	r.Get("/healthz", healthz(deps))
	r.NotFound(spa(deps.Static))
	return r, api
}

func checkEligible(api huma.API, ctx huma.Context, deps Deps, telegramID int64) (authz.Eligibility, bool) {
	el, err := deps.Eligibility.Eligible(ctx.Context(), telegramID, false)
	switch {
	case err != nil || el == authz.Unknown:
		if err != nil && !errors.Is(err, authz.ErrUnknown) {
			deps.Log.Warn("check login eligibility failed", "err", err)
		}
		_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "service unavailable")
		return el, false
	case el == authz.No:
		if err := deps.Auth.Logout(ctx.Context()); err != nil {
			deps.Log.Error("revoke ineligible session failed", "err", err)
			_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "service unavailable")
			return el, false
		}
		c := middleware.ClearSessionCookie(deps.Secure)
		ctx.AppendHeader("Set-Cookie", c.String())
		ctx.SetHeader("X-Madoumaki-Reason", "not_eligible")
		_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "login eligibility lost")
		return el, false
	}
	return el, true
}

var botsOnlyOperations = map[string]bool{
	"getMe": true, "logout": true, "listSessions": true, "deleteSession": true, "deleteAllSessions": true,
}

func botsOnlyAllowed(op *huma.Operation) bool {
	if scope, _ := op.Metadata[ops.MetaScope].(string); scope == ops.ScopeBots {
		return true
	}
	return botsOnlyOperations[op.OperationID]
}

func writeAuthzErr(api huma.API, ctx huma.Context, log *slog.Logger, err error) {
	switch {
	case errors.Is(err, authz.ErrNotFound):
		_ = huma.WriteErr(api, ctx, http.StatusNotFound, "not found")
	case errors.Is(err, authz.ErrForbidden):
		_ = huma.WriteErr(api, ctx, http.StatusForbidden, "forbidden")
	default:
		if !errors.Is(err, authz.ErrUnknown) {
			log.Warn("authorize failed", "err", err)
		}
		_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "service unavailable")
	}
}

func healthz(deps Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		failed := []string{}
		if deps.DB == nil || store.Ping(ctx, deps.DB) != nil {
			failed = append(failed, "database")
		}
		if deps.Redis == nil || kv.Ping(ctx, deps.Redis, 2*time.Second) != nil {
			failed = append(failed, "valkey")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if len(failed) == 0 {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "unavailable", "failed": failed})
	}
}

func spa(static fs.FS) http.HandlerFunc {
	files := http.FileServerFS(static)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			middleware.WriteProblem(w, http.StatusNotFound, "no such API route")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			middleware.WriteProblem(w, http.StatusMethodNotAllowed, "")
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if st, err := fs.Stat(static, name); err == nil && !st.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
		}
		serveIndex(w, r, static)
	}
}

func serveIndex(w http.ResponseWriter, r *http.Request, static fs.FS) {
	b, err := fs.ReadFile(static, "index.html")
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		middleware.WriteProblem(w, http.StatusInternalServerError, "")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(b)
}
