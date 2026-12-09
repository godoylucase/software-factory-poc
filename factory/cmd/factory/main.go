// Command factory runs the Driver of the software factory on an issue. It is
// meant to be run with `make factory ISSUE=<n>` from the root of the repo.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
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

// runMark is the variable the Driver leaves in its environment, with the issue
// of the Run, so every process it launches inherits it. A Driver that finds it
// was launched from inside a Run, by its Gate or one of its Atomic Agents, and
// refuses to start.
const runMark = "FACTORY_RUN"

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
	// Before anything else: a Driver inside a Run would run its own Gate,
	// whose tests may launch another Driver, and so on.
	if mark := os.Getenv(runMark); mark != "" {
		fmt.Fprintf(os.Stderr, "factory: ya hay un Driver corriendo para el issue #%s (%s=%s en el entorno) y un Run no puede lanzar otro. "+
			"Si la variable quedó por error, borrala con `unset %s` y volvé a correr\n", mark, runMark, mark, runMark)
		return 1
	}

	fs := flag.NewFlagSet("factory", flag.ContinueOnError)
	issue := fs.Int("issue", 0, "número del issue del Run")
	repo := fs.String("repo", ".", "checkout del repo sobre el que corre el Run")
	config := fs.String("config", "factory.json", "config del Driver, versionada en la raíz del repo cliente")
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
	if err := os.Setenv(runMark, strconv.Itoa(*issue)); err != nil {
		fmt.Fprintf(os.Stderr, "factory: no se pudo poner %s en el entorno: %v\n", runMark, err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// From here on the issue is known: the Driver logs everything it says,
	// the cause of a Run that stops included, on Out and in driver.log.
	err := driver.Run(ctx, driver.Options{
		Issue:        *issue,
		Runtime:      driver.RuntimeName(os.Getenv("FACTORY_RUNTIME")),
		RepoDir:      *repo,
		ConfigPath:   *config,
		NewGitHub:    func(cfg driver.GitHubConfig) driver.GitHub { return ghcli.New(cfg) },
		NewRuntime:   newRuntime,
		CheckRuntime: claudecli.CheckRuntime,
		Out:          os.Stdout,
	})
	if err != nil {
		return 1
	}
	return 0
}
