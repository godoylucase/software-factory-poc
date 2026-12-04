// Command factory runs the Driver of the software factory on an issue. It is
// meant to be run with `make factory ISSUE=<n>` from the root of the repo.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/godoylucase/event-handlers/factory/claudecli"
	"github.com/godoylucase/event-handlers/factory/driver"
	"github.com/godoylucase/event-handlers/factory/ghcli"
)

const usage = "uso: make factory ISSUE=<número de issue>"

// makeVars are the variables make passes to the commands of a recipe, ISSUE
// among them: make exports every variable set on its command line. The Driver
// removes them from its environment before it launches anything.
var makeVars = []string{"MAKEFLAGS", "MFLAGS", "MAKELEVEL", "MAKEOVERRIDES", "ISSUE"}

func main() {
	os.Exit(run())
}

// newRuntime builds the Runtime of the Atomic Agents: the adapter of claude -p
// for the claude runtime. The preflight only asks for runtimes the config
// declares, and the config only accepts claude.
func newRuntime(name driver.RuntimeName, cfg driver.RuntimeConfig) (driver.Runtime, error) {
	if name != driver.DefaultRuntime {
		return nil, fmt.Errorf("el runtime %q no tiene adapter", name)
	}
	return claudecli.New(cfg), nil
}

func run() int {
	fs := flag.NewFlagSet("factory", flag.ContinueOnError)
	issue := fs.Int("issue", 0, "número del issue del Run")
	repo := fs.String("repo", ".", "checkout del repo sobre el que corre el Run")
	config := fs.String("config", "factory/config.json", "config versionada del Driver")
	if err := fs.Parse(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	if *issue <= 0 {
		fmt.Fprintf(os.Stderr, "ISSUE debe ser un número de issue positivo\n%s\n", usage)
		return 2
	}

	// make factory ISSUE=<n> leaves the ISSUE of the Run in MAKEFLAGS and in
	// ISSUE itself. Every process the Driver launches would inherit it, so a
	// make inside the Gate or an Atomic Agent would run with that ISSUE:
	// `make factory` without ISSUE, which a test of the Gate runs, would start
	// a Driver on the issue of the Run, recursively.
	for _, name := range makeVars {
		if err := os.Unsetenv(name); err != nil {
			fmt.Fprintf(os.Stderr, "factory: no se pudo borrar %s del entorno: %v\n", name, err)
			return 1
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := driver.Run(ctx, driver.Options{
		Issue:      *issue,
		Runtime:    driver.RuntimeName(os.Getenv("FACTORY_RUNTIME")),
		RepoDir:    *repo,
		ConfigPath: *config,
		NewGitHub:  func(cfg driver.GitHubConfig) driver.GitHub { return ghcli.New(cfg) },
		NewRuntime: newRuntime,
		Out:        os.Stdout,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: el Run del issue #%d frenó: %v\n", *issue, err)
		return 1
	}
	return 0
}
