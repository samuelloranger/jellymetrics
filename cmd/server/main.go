// Command server runs the JellyMetrics API and provides the in-binary
// operational commands the distroless image needs.
//
//	go run ./cmd/server              # serve (default)
//	go run ./cmd/server serve        # serve
//	go run ./cmd/server healthcheck  # exit 0 when /healthz answers 200
//	go run ./cmd/server setup-code   # print the one-time bootstrap code
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "jellymetrics:", err)
		os.Exit(1)
	}
}

// run dispatches subcommands. Kept separate from main so tests can drive it.
func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return runServe(nil, stderr)
	}

	command, rest := args[0], args[1:]
	switch command {
	case "serve":
		return runServe(rest, stderr)
	case "healthcheck":
		return runHealthcheck(rest, stdout, stderr)
	case "setup-code":
		return runSetupCode(rest, stdout, stderr)
	case "import-jellyglance":
		return runImportJellyGlance(rest, os.Stdin, stdout, stderr)
	case "version", "-version", "--version":
		fmt.Fprintln(stdout, version)
		return nil
	case "help", "-h", "--help":
		printUsage(stdout)
		return nil
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown command %q", command)
	}
}

func printUsage(out io.Writer) {
	fmt.Fprint(out, `JellyMetrics

Usage:
  jellymetrics [serve]        run the HTTP server (default)
  jellymetrics healthcheck    exit 0 when /healthz answers 200
  jellymetrics setup-code     print the one-time bootstrap code
  jellymetrics setup-code -rotate
                              replace the bootstrap code
  jellymetrics import-jellyglance --file -
                              one-time import of JellyGlance watch time from
                              the JSON export on stdin (--dry-run to check)
  jellymetrics version        print the build version

Environment:
  JM_ADDR           listen address (default :8080)
  JM_DATA_DIR       persistent data directory (default /data)
  JM_ALLOWED_HOSTS  comma-separated Host allowlist (empty accepts any valid host)
  JM_LOG_LEVEL      debug, info, warn, error (default info)
  JM_HEALTH_URL     healthcheck URL (default derived from JM_ADDR)
`)
}

// newFlagSet returns a flag set that prints usage to stderr.
func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	return flags
}

// errUsage marks a malformed command line.
var errUsage = errors.New("invalid usage")
