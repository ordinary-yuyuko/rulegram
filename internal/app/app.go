package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/access"
	"github.com/madousho-ai/madoumaki/internal/actions"
	"github.com/madousho-ai/madoumaki/internal/auth"
	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/bot"
	"github.com/madousho-ai/madoumaki/internal/buildinfo"
	"github.com/madousho-ai/madoumaki/internal/clientinfo"
	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/dryrun"
	"github.com/madousho-ai/madoumaki/internal/enrich"
	"github.com/madousho-ai/madoumaki/internal/exportstore"
	"github.com/madousho-ai/madoumaki/internal/grants"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/groups"
	"github.com/madousho-ai/madoumaki/internal/httpapi"
	"github.com/madousho-ai/madoumaki/internal/imagestore"
	"github.com/madousho-ai/madoumaki/internal/intake"
	"github.com/madousho-ai/madoumaki/internal/jobs"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/llmclient"
	"github.com/madousho-ai/madoumaki/internal/llmupstreams"
	"github.com/madousho-ai/madoumaki/internal/logx"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/queue"
	"github.com/madousho-ai/madoumaki/internal/recordexports"
	"github.com/madousho-ai/madoumaki/internal/records"
	"github.com/madousho-ai/madoumaki/internal/retention"
	"github.com/madousho-ai/madoumaki/internal/runner"
	"github.com/madousho-ai/madoumaki/internal/secrets"
	"github.com/madousho-ai/madoumaki/internal/store"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/tmepage"
	"github.com/madousho-ai/madoumaki/internal/userbots"
	"github.com/madousho-ai/madoumaki/internal/worker"
)

type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

type Options struct {
	TelegramHTTPClient *http.Client
	Version            string
	Stderr             io.Writer
	Stdout             io.Writer
	// DB, when set, is used instead of opening cfg.Database, so integration tests can share testutil.OpenTestDB.
	DB *gorm.DB
	// Listener, when set, replaces listening on app.listen; tests use it to bind a random port.
	Listener net.Listener
	// TuneGroups lets tests inject a clock and shorten cooldowns; Valkey's clock cannot be moved.
	TuneGroups        func(*groups.Options)
	LLMTransport      http.RoundTripper
	TuneLLMUpstreams  func(*llmupstreams.Options)
	TuneBlueprint     func(*blueprint.Options)
	TuneIntake        func(*intake.Options)
	TuneRunner        func(*runner.Options)
	TuneRecords       func(*records.Options)
	TuneProfiles      func(*profiles.Options)
	TuneEnrich        func(*enrich.Options)
	TuneActions       func(*actions.Options)
	TuneImages        func(*imagestore.Options)
	TuneQueue         func(*queue.Options)
	TuneRetention     func(*retention.Options)
	TuneRecordExports func(*recordexports.Options)
	TuneGroupKV       func(*groupkv.Options)
	TuneUserBots      func(*userbots.Options)
	TuneAuth          func(*auth.Options)
	TuneBot           func(*bot.Config)
	TmeBaseURL        string
	// Started receives the services so tests can call them directly.
	Started func(Started)
}

type Started struct {
	Groups        *groups.Service
	LLMUpstreams  *llmupstreams.Service
	Blueprints    *blueprint.Service
	Records       *records.Service
	Images        *imagestore.Store
	Retention     *retention.Service
	RecordExports *recordexports.Service
	Runner        *runner.Runner
	GroupKV       *groupkv.Service
	UserBots      *userbots.Service
}

func startupErr(stderr io.Writer, format string, args ...any) error {
	err := fmt.Errorf("startup error: "+format, args...)
	fmt.Fprintln(stderr, err)
	return &ExitError{Code: 2, Err: err}
}

func checkExportDir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("exports dir %s cannot be created: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return fmt.Errorf("exports dir %s is not writable: %w", dir, err)
	}
	f.Close()
	if err := os.Remove(f.Name()); err != nil {
		return fmt.Errorf("exports dir %s is not writable: %w", dir, err)
	}
	return nil
}

func Run(ctx context.Context, cfg *config.Config, roles []string, opts ...Options) error {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	if o.Stderr == nil {
		o.Stderr = os.Stderr
	}
	if len(roles) > 0 {
		cfg.App.Roles = roles
	}

	if errs := cfg.Validate(); len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(o.Stderr, e)
		}
		return &ExitError{Code: 2, Err: errors.Join(errs...)}
	}

	key, err := secrets.ParseKey(cfg.Secrets.Key)
	if err != nil {
		return startupErr(o.Stderr, "%v", err)
	}

	log := logx.New(cfg.Log.Level, o.Stderr)

	rdb, err := kv.New(cfg.Valkey.URL)
	if err != nil {
		return startupErr(o.Stderr, "cannot reach Valkey at %s: %v", cfg.Valkey.URL, err)
	}
	defer rdb.Close()
	if err := kv.Ping(ctx, rdb, 5*time.Second); err != nil {
		return startupErr(o.Stderr, "cannot reach Valkey at %s: %v", cfg.Valkey.URL, err)
	}

	db := o.DB
	if db == nil {
		db, err = store.Open(cfg.Database)
		if err != nil {
			return startupErr(o.Stderr, "cannot open %s database: %v", cfg.Database.Driver, err)
		}
		if sqlDB, err := db.DB(); err == nil {
			defer sqlDB.Close()
		}
	}

	if err := checkSecrets(ctx, db, key); err != nil {
		if errors.Is(err, errSecretsMismatch) {
			return startupErr(o.Stderr, "%v", err)
		}
		return startupErr(o.Stderr, "cannot open %s database: %v", cfg.Database.Driver, err)
	}

	grs := grants.New(db)
	iopts := imagestore.Options{Dir: cfg.Images.Dir, DB: db, Log: log}
	if o.TuneImages != nil {
		o.TuneImages(&iopts)
	}
	imgs := imagestore.New(iopts)
	switch {
	case slices.Contains(cfg.App.Roles, "worker"):
		if err := imagestore.CheckDir(iopts.Dir, true); err != nil {
			return startupErr(o.Stderr, "%v (images.dir, MADOUMAKI_IMAGES_DIR)", err)
		}
	case slices.Contains(cfg.App.Roles, "http"):
		if err := imagestore.CheckDir(iopts.Dir, false); err != nil {
			return startupErr(o.Stderr, "%v (images.dir, MADOUMAKI_IMAGES_DIR)", err)
		}
	}

	exportBackends, err := exportstore.Open(cfg.Exports)
	if err != nil {
		return startupErr(o.Stderr, "%v", err)
	}
	if slices.Contains(cfg.App.Roles, "worker") && len(cfg.Exports.Backends) > 0 {
		if err := checkExportDir(cfg.Exports.TempDir); err != nil {
			return startupErr(o.Stderr, "%v (exports.temp_dir, MADOUMAKI_EXPORTS_TEMP_DIR)", err)
		}
		ids := make([]string, 0, len(cfg.Exports.Backends))
		for id := range cfg.Exports.Backends {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			if b := cfg.Exports.Backends[id]; b.Type == "local" {
				if err := checkExportDir(b.Dir); err != nil {
					return startupErr(o.Stderr, "%v (exports.backends.%s.dir, MADOUMAKI_EXPORTS_BACKENDS_%s_DIR)", err, id, strings.ToUpper(strings.ReplaceAll(id, "-", "_")))
				}
			}
		}
	}

	tg, err := telegram.New(cfg.Telegram.Token, cfg.Telegram.APIEndpoint, o.TelegramHTTPClient)
	if err != nil {
		return startupErr(o.Stderr, "%v", err)
	}
	me, err := tg.GetMeWithRetry(ctx)
	if err != nil {
		return startupErr(o.Stderr, "%v", err)
	}
	if !me.CanReadAllGroupMessages {
		log.WarnContext(ctx, "bot privacy mode is on; turn it off in BotFather or make the bot a group admin", "bot", me.Username)
	}

	trusted := make([]netip.Prefix, 0, len(cfg.Net.TrustedProxies))
	for _, p := range cfg.Net.TrustedProxies {
		pfx, _ := config.ParsePrefix(p)
		trusted = append(trusted, pfx)
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	acc := access.New(access.Options{DB: db})
	gopts := groups.Options{
		DB:            db,
		KV:            kv.NewStore(rdb),
		TG:            tg,
		BotID:         me.ID,
		Log:           log,
		LeaveNotice:   cfg.Groups.LeaveNotice,
		AdminRefresh:  cfg.Groups.AdminRefresh,
		DefaultLocale: cfg.Groups.DefaultLocale,
		Lifetime:      ctx,
	}
	if o.TuneGroups != nil {
		o.TuneGroups(&gopts)
	}
	grp := groups.New(gopts)
	acc.SetEnforcer(grp)
	az := authz.New(authz.Options{
		DB:               db,
		Groups:           grp,
		RootIDs:          cfg.Auth.RootIDs,
		LoginConcurrency: cfg.Groups.AdminSweepConcurrency,
	})
	ubopts := userbots.Options{DB: db, Groups: grp, KV: kv.NewStore(rdb), TG: tg, Main: tg, MainBotID: me.ID, Endpoint: cfg.Telegram.APIEndpoint,
		HTTPClient: o.TelegramHTTPClient, Key: key, BotFatherID: cfg.Telegram.BotFatherID, RootIDs: cfg.Auth.RootIDs,
		Location: cfg.Quota.Location(), DefaultLocale: cfg.Groups.DefaultLocale, Eligibility: az, Log: log}
	if o.TuneUserBots != nil {
		o.TuneUserBots(&ubopts)
	}
	ubs := userbots.New(ubopts)
	grp.SetAdminsHook(ubs)
	authOpts := auth.Options{
		DB:          db,
		Redis:       rdb,
		Clock:       auth.SystemClock{},
		Notifier:    tg,
		Eligibility: loginEligibility{az},
		RootIDs:     cfg.Auth.RootIDs,
		PublicURL:   cfg.App.PublicURL,
		BotUsername: me.Username,
	}
	if o.TuneAuth != nil {
		o.TuneAuth(&authOpts)
	}
	svc := auth.NewService(authOpts)
	ropts := records.Options{DB: db, KV: kv.NewStore(rdb), Log: log}
	if o.TuneRecords != nil {
		o.TuneRecords(&ropts)
	}
	recs := records.New(ropts)
	pages := tmepage.New(tmepage.Options{BaseURL: o.TmeBaseURL})
	popts := profiles.Options{DB: db, KV: kv.NewStore(rdb), Fetchers: map[profiles.Kind]profiles.Fetcher{
		profiles.KindSender:          profiles.SenderFetcher{Bots: clientsFor[profiles.ProfileGetter]{ubs}},
		profiles.KindReference:       profiles.ReferenceFetcher{Bots: clientsFor[profiles.UsernameLooker]{ubs}},
		profiles.KindPublicPage:      profiles.PublicPageFetcher{Pages: pages},
		profiles.KindPersonalChannel: profiles.PersonalChannelFetcher{Bots: clientsFor[profiles.ChannelGetter]{ubs}},
		profiles.KindStickerSet:      profiles.StickerSetFetcher{Bots: clientsFor[profiles.StickerSetGetter]{ubs}},
		profiles.KindCustomEmoji:     profiles.CustomEmojiFetcher{Bots: clientsFor[profiles.CustomEmojiGetter]{ubs}},
	}, Log: log}
	if o.TuneProfiles != nil {
		o.TuneProfiles(&popts)
	}
	profs := profiles.New(popts)
	eopts := enrich.Options{Profiles: profs, Bots: clientsFor[enrich.Downloader]{ubs}, Pages: pages, Pool: imgs}
	if o.TuneEnrich != nil {
		o.TuneEnrich(&eopts)
	}
	enr := enrich.New(eopts)
	gkvopts := groupkv.Options{DB: db, KV: kv.NewStore(rdb), Logger: log}
	if o.TuneGroupKV != nil {
		o.TuneGroupKV(&gkvopts)
	}
	gkv := groupkv.New(gkvopts)
	rnopts := runner.Options{DB: db, KV: kv.NewStore(rdb), Bots: runnerBots{ubs}, Records: recs, QuotaMarks: recs, Enrich: enr, Grants: grs,
		PublicURL: cfg.App.PublicURL, Log: log, GroupKV: gkv}
	rnopts.MaxWait = cfg.Queue.MaxWait
	rnopts.Slots = cfg.Worker.Concurrency
	if slices.Contains(cfg.App.Roles, "worker") {
		rnopts.Images = imgs
	}
	if o.TuneRunner != nil {
		o.TuneRunner(&rnopts)
	}
	if rnopts.TaskTimeout == 0 {
		rnopts.TaskTimeout = 2 * time.Minute
	}
	if rnopts.SlotWait == 0 {
		rnopts.SlotWait = 30 * time.Second
	}
	up := llmclient.New(llmclient.Options{Transport: o.LLMTransport, Timeout: cfg.LLM.Timeout, Version: o.Version})
	usage := &lateNodeUsage{}
	copts := llmupstreams.Options{
		DB:          db,
		KV:          kv.NewStore(rdb),
		Upstream:    up,
		Key:         key,
		Log:         log,
		NodeUsage:   usage,
		Defaults:    llmupstreams.Effective{Timeout: cfg.LLM.Timeout, MaxRetries: cfg.LLM.MaxRetries, Backoff: cfg.LLM.RetryBackoff},
		TaskTimeout: rnopts.TaskTimeout,
		Location:    cfg.Quota.Location(),
	}
	if o.TuneLLMUpstreams != nil {
		o.TuneLLMUpstreams(&copts)
	}
	chs := llmupstreams.New(copts)
	bopts := blueprint.Options{DB: db, LLMUpstreams: chs, Grants: grs}
	if o.TuneBlueprint != nil {
		o.TuneBlueprint(&bopts)
	}
	bps := blueprint.New(bopts)
	usage.u = bps
	quotaLoc := cfg.Quota.Location()
	if d := cfg.Groups.RetentionAfterLeft; d > 0 && d < 48*time.Hour {
		log.WarnContext(ctx, "groups.retention_after_left is under 48h: a group whose main bot was removed by mistake may lose its data before an admin adds the bot back",
			"retention_after_left", d.String())
	}
	retopts := retention.Options{DB: db, KV: kv.NewStore(rdb), Log: log, AfterLeft: cfg.Groups.RetentionAfterLeft, GroupKV: gkv,
		GC: func(ctx context.Context, groupID int64) error {
			_, err := bps.RunGC(ctx, groupID)
			return err
		},
		DayBefore: func(now time.Time, days int) time.Time {
			y, m, d := now.In(quotaLoc).Date()
			return llmupstreams.DayStart(y, m, d-days, quotaLoc)
		},
	}
	if o.TuneRetention != nil {
		o.TuneRetention(&retopts)
	}
	ret := retention.New(retopts)
	rxopts := recordexports.Options{DB: db, Backends: exportBackends, Images: imgs, Location: quotaLoc, TempDir: cfg.Exports.TempDir, Log: log}
	if o.TuneRecordExports != nil {
		o.TuneRecordExports(&rxopts)
	}
	rxs := recordexports.New(rxopts)
	if rnopts.LLMUpstreams == nil {
		rnopts.LLMUpstreams = chs
	}
	taskQueue := queue.NewClient(rdb, rnopts.TaskTimeout, rnopts.SlotWait)
	aopts := actions.Options{DB: db, KV: kv.NewStore(rdb), Bots: actionBots{ubs}, Queue: taskQueue, DefaultLocale: cfg.Groups.DefaultLocale, Log: log}
	if o.TuneActions != nil {
		o.TuneActions(&aopts)
	}
	acts := actions.New(aopts)
	if rnopts.Actions == nil {
		rnopts.Actions = acts
	}
	if rnopts.Plan == nil {
		rnopts.Plan = acts
	}
	var run *runner.Runner
	if slices.Contains(cfg.App.Roles, "worker") {
		run = runner.New(rnopts)
	}
	if o.Started != nil {
		o.Started(Started{Groups: grp, LLMUpstreams: chs, Blueprints: bps, Records: recs, Images: imgs, Retention: ret, RecordExports: rxs, Runner: run, GroupKV: gkv, UserBots: ubs})
	}

	errc := make(chan error, 1)
	var srv *http.Server
	if slices.Contains(cfg.App.Roles, "http") {
		dopts := rnopts
		dopts.Images = nil
		dry := dryrun.New(dryrun.Options{DB: db, KV: kv.NewStore(rdb), Blueprints: bps, Records: recs, Images: imgs, Runner: runner.New(dopts), BotID: me.ID, Groups: grp})
		srv = &http.Server{
			Addr: cfg.App.Listen,
			Handler: httpapi.NewRouter(httpapi.Deps{
				Version:      o.Version,
				Log:          log,
				DB:           db,
				Redis:        rdb,
				Auth:         svc,
				Resolver:     clientinfo.NewResolver(trusted),
				PublicURL:    cfg.App.PublicURL,
				Secure:       isHTTPS(cfg.App.PublicURL),
				Authz:        az,
				Eligibility:  az,
				Groups:       grp,
				Access:       acc,
				LLMUpstreams: chs,
				Blueprints:   bps,
				Grants:       grs,
				Records:      recs,
				Profiles:     profs,
				Actions:      acts,
				Images:       imgs,
				DryRun:       dry,
				Retention:    ret,
				GroupKV:      gkv,
				UserBots:     ubs,
				BotStatus:    httpapi.BotStatus{ID: me.ID, Username: me.Username, CanReadAllGroupMessages: me.CanReadAllGroupMessages},

				RecordExports:       rxs,
				RecordExportBackend: exportBackend(cfg.Exports),
			}),
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			var err error
			if o.Listener != nil {
				err = srv.Serve(o.Listener)
			} else {
				err = srv.ListenAndServe()
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
		log.InfoContext(ctx, "http listening", "addr", cfg.App.Listen)
		httpJobs := jobs.Start(ctx, log, sessionCleanup(log, db))
		defer httpJobs()
	}
	var botDone chan struct{}
	if slices.Contains(cfg.App.Roles, "bot") {
		iopts := intake.Options{DB: db, KV: kv.NewStore(rdb), Queue: taskQueue, Groups: grp, Log: log}
		if o.TuneIntake != nil {
			o.TuneIntake(&iopts)
		}
		in := intake.New(iopts)
		botDone = make(chan struct{})
		go func() {
			defer close(botDone)
			host, _ := os.Hostname()
			bcfg := bot.Config{
				Token:      cfg.Telegram.Token,
				BotID:      me.ID,
				Endpoint:   cfg.Telegram.APIEndpoint,
				PublicURL:  cfg.App.PublicURL,
				HTTPClient: o.TelegramHTTPClient,
				Log:        log,
			}
			if o.TuneBot != nil {
				o.TuneBot(&bcfg)
			}
			err := bot.Start(ctx, bot.Deps{Auth: svc, TG: tg, Groups: grp, Intake: in, Queue: taskQueue, Lease: bot.NewLease(kv.NewStore(rdb), host),
				UserBots: ubs, KV: kv.NewStore(rdb)}, bcfg)
			if err != nil {
				select {
				case errc <- err:
				default:
				}
			}
		}()
	}
	var workerDone chan struct{}
	qopts := queue.Options{Concurrency: cfg.Worker.Concurrency, TaskTimeout: rnopts.TaskTimeout, SlotWait: rnopts.SlotWait, Log: log}
	if run != nil {
		if o.TuneQueue != nil {
			o.TuneQueue(&qopts)
		}
		qsrv := queue.NewServer(rdb, qopts)
		workerDone = make(chan struct{})
		go func() {
			defer close(workerDone)
			worker.Run(ctx, log, func(ctx context.Context) error {
				return qsrv.Serve(ctx, map[string]queue.Handler{queue.TaskTypeEvent: run.Handle, queue.TaskTypeDelete: acts.HandleDelete})
			}, append([]jobs.Job{{
				Name:  "group-sync-sweep",
				Every: cfg.Groups.AdminSweepInterval,
				Run:   func(ctx context.Context) error { return grp.SweepOnce(ctx, cfg.Groups.AdminSweepConcurrency) },
			}, imgs.Job(), ret.Job(), ubs.Job()}, rxs.Jobs()...)...)
		}()
	}
	bi := buildinfo.Get()
	log.InfoContext(ctx, "madoumaki started", "roles", strings.Join(cfg.App.Roles, ","), "bot", me.Username,
		"version", bi.Label(), "commit", bi.Commit, "commit_time", bi.CommitTime, "dirty", bi.Dirty)

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errc:
		log.ErrorContext(ctx, "role failed", "err", runErr)
	}
	shutdownAt := time.Now()
	stop()
	if botDone != nil {
		<-botDone
	}
	if workerDone != nil {
		<-workerDone
		run.Drain(shutdownAt.Add(qopts.ShutdownTimeout()))
	}
	if srv != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}
	log.InfoContext(ctx, "madoumaki stopped")
	return runErr
}

func isHTTPS(publicURL string) bool {
	u, err := url.Parse(publicURL)
	return err == nil && strings.EqualFold(u.Scheme, "https")
}

func sessionCleanup(log *slog.Logger, db *gorm.DB) jobs.Job {
	return jobs.Job{Name: "session-cleanup", Every: time.Hour, Run: func(ctx context.Context) error {
		n, err := store.DeleteExpiredSessions(ctx, db, time.Now())
		if err != nil {
			return err
		}
		if n > 0 {
			log.InfoContext(ctx, "deleted expired sessions", "count", n)
		}
		return nil
	}}
}

type loginEligibility struct{ az *authz.Service }

func (l loginEligibility) Eligible(ctx context.Context, telegramID int64, atLogin bool) (auth.EligibilityResult, error) {
	el, err := l.az.Eligible(ctx, telegramID, atLogin)
	switch el {
	case authz.Yes:
		return auth.EligibleYes, err
	case authz.No:
		return auth.EligibleNo, err
	case authz.BotsOnly:
		return auth.EligibleBotsOnly, err
	default:
		return auth.EligibleUnknown, err
	}
}

// llmupstreams and blueprint need each other: deleting a group LLM upstream asks blueprint who uses
// it, and blueprint checks nodes against llmupstreams. u is set once, before any request is served.
type lateNodeUsage struct{ u llmupstreams.NodeUsage }

func (l *lateNodeUsage) GroupLLMUpstreamUsers(ctx context.Context, groupID, id int64) ([]llmupstreams.NodeRef, error) {
	return l.u.GroupLLMUpstreamUsers(ctx, groupID, id)
}

func exportBackend(c config.Exports) *httpapi.RecordExportBackend {
	b, ok := c.Backends[c.Backend]
	if c.Backend == "" || !ok {
		return nil
	}
	return &httpapi.RecordExportBackend{ID: c.Backend, Type: b.Type}
}
