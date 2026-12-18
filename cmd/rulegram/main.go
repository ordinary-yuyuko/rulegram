package main

import (
	"flag"
	"fmt"
	"os"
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
		return notImplemented("serve", args[1:])
	case "openapi":
		return notImplemented("openapi", args[1:])
	case "healthcheck":
		return notImplemented("healthcheck", args[1:])
	case "version":
		fmt.Println(version)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func notImplemented(name string, args []string) int {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fmt.Fprintf(os.Stderr, "%s: not implemented\n", name)
	return 1
}
