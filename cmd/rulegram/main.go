package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/ordinary-yuyuko/rulegram/internal/app"
	"github.com/ordinary-yuyuko/rulegram/internal/config"
	"github.com/ordinary-yuyuko/rulegram/internal/httpapi"
)

var version = "dev"

const usage = `usage: rulegram <command> [flags]

commands:
  serve        start the service
  openapi      export the OpenAPI document
  healthcheck  probe /healthz for Compose health checks
  version      print the version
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
	case "healthcheck":
		return healthcheck(args[1:])
	case "version":
		fmt.Println(version)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func healthcheck(args []string) int {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	u := fs.String("url", "http://127.0.0.1:8080/healthz", "health endpoint to probe")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get(*u)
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
	configPath := fs.String("config", "./rulegram.toml", "config file path")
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
	for _, r := range strings.Split(*rolesFlag, ",") {
		if r = strings.TrimSpace(r); r != "" {
			roles = append(roles, r)
		}
	}
	if err := app.Run(context.Background(), cfg, roles, app.Options{Version: version}); err != nil {
		var exit *app.ExitError
		if errors.As(err, &exit) {
			return exit.Code
		}
		fmt.Fprintln(os.Stderr, err)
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
		err = os.WriteFile(*out, b, 0o644)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "openapi: %v\n", err)
		return 1
	}
	return 0
}
