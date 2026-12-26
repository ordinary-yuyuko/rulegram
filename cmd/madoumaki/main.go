package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/madousho-ai/madoumaki/internal/app"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/buildinfo"
	"github.com/madousho-ai/madoumaki/internal/config"
	"github.com/madousho-ai/madoumaki/internal/httpapi"
	"github.com/madousho-ai/madoumaki/internal/httpapi/ops"
)

var version = buildinfo.Get().Version()

const usage = `usage: madoumaki <command> [flags]

commands:
  serve        start the service
  openapi      export the OpenAPI document
  reference    export the blueprint reference data for the docs site
  static       export the server constants the web mock backend and tests read
  healthcheck  probe /healthz for Compose health checks
  secrets reset  clear all stored LLM upstream keys and user bot tokens (when secrets.key is lost)
  version      print the version (-v for details, --json for JSON)
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "serve":
		return serve(args[1:])
	case "openapi":
		return openapi(args[1:])
	case "reference":
		return reference(args[1:])
	case "static":
		return writeJSON("static", args[1:], ops.Static())
	case "healthcheck":
		return healthcheck(args[1:])
	case "secrets":
		return secretsCmd(args[1:])
	case "version":
		return versionCmd(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func versionCmd(args []string) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	verbose := fs.Bool("v", false, "print every build field")
	asJSON := fs.Bool("json", false, "print the build fields as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	bi := buildinfo.Get()
	switch {
	case *asJSON:
		_ = json.NewEncoder(os.Stdout).Encode(bi)
	case *verbose:
		fmt.Printf("version:     %s\ntag:         %s\ncommit:      %s\ncommit time: %s\ndirty:       %t\n",
			bi.Label(), bi.Tag, bi.Commit, bi.CommitTime, bi.Dirty)
	default:
		fmt.Println(bi.Label())
	}
	return 0
}

func healthcheck(args []string) int {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	u := fs.String("url", "http://127.0.0.1:8080/healthz", "health endpoint to probe")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	c := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, *u, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck: %v\n", err)
		return 1
	}
	resp, err := c.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck: %v\n", err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "healthcheck: %s returned %d\n", *u, resp.StatusCode)
		return 1
	}
	return 0
}

func serve(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	configPath := fs.String("config", "./madoumaki.toml", "config file path")
	rolesFlag := fs.String("roles", "", "comma-separated roles (http,bot,worker), overrides app.roles")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		return 2
	}
	var roles []string
	for r := range strings.SplitSeq(*rolesFlag, ",") {
		if r = strings.TrimSpace(r); r != "" {
			roles = append(roles, r)
		}
	}
	if err := app.Run(context.Background(), cfg, roles, app.Options{Version: version}); err != nil {
		if exit, ok := errors.AsType[*app.ExitError](err); ok {
			return exit.Code
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

//nolint:gosec // G101: usage text, not a credential
const secretsUsage = `usage: madoumaki secrets reset [--config <path>] [--yes]
`

func secretsCmd(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, secretsUsage)
		return 2
	}
	if args[0] != "reset" {
		fmt.Fprintf(os.Stderr, "unknown secrets command %q\n\n%s", args[0], secretsUsage)
		return 2
	}
	fs := flag.NewFlagSet("secrets reset", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), secretsUsage+`
Clears every stored LLM upstream key: platform LLM upstream keys are emptied, group LLM upstreams are deleted,
user bot tokens are cleared (their registrants must forward a new token from BotFather),
and the secrets check value is removed. Use it when secrets.key is lost.
Stop all madoumaki processes before running it: a process still running with the old
key would save keys that make the next startup fail.

flags:
`)
		fs.PrintDefaults()
	}
	configPath := fs.String("config", "./madoumaki.toml", "config file path")
	yes := fs.Bool("yes", false, "apply the reset instead of only printing what would be cleared")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		return 2
	}
	if err := app.ResetSecrets(context.Background(), cfg, *yes, app.Options{}); err != nil {
		if exit, ok := errors.AsType[*app.ExitError](err); ok {
			return exit.Code
		}
		fmt.Fprintf(os.Stderr, "secrets reset: %v\n", err)
		return 1
	}
	return 0
}

func reference(args []string) int {
	return writeJSON("reference", args, blueprint.BuildReference())
}

func writeJSON(name string, args []string, v any) int {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	out := fs.String("o", "", "output file (default stdout)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return 1
	}
	b = append(b, '\n')
	if *out == "" {
		_, err = os.Stdout.Write(b)
	} else {
		err = os.WriteFile(*out, b, 0o644) //nolint:gosec // G306: generated data is a public, committed artifact
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return 1
	}
	return 0
}

func openapi(args []string) int {
	fs := flag.NewFlagSet("openapi", flag.ContinueOnError)
	out := fs.String("o", "", "output file (default stdout)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	api := humachi.New(chi.NewMux(), httpapi.NewAPIConfig(version))
	httpapi.RegisterOperations(api, httpapi.Deps{})
	b, err := api.OpenAPI().YAML()
	if err != nil {
		fmt.Fprintf(os.Stderr, "openapi: %v\n", err)
		return 1
	}
	if *out == "" {
		_, err = os.Stdout.Write(b)
	} else {
		err = os.WriteFile(*out, b, 0o644) //nolint:gosec // G306: generated OpenAPI spec is a public, committed artifact
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "openapi: %v\n", err)
		return 1
	}
	return 0
}
