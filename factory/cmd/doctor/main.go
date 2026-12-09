// Command doctor checks the client contract of a client repo: in its
// checkout, make, the files and git; outside it, GitHub and the runtime. It
// lists every missing requirement with its fix, and every warning, and exits
// with an error if a requirement is missing. It is meant to be run with
// `make factory-doctor` from the root of the repo.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/godoylucase/event-handlers/factory/claudecli"
	"github.com/godoylucase/event-handlers/factory/driver"
	"github.com/godoylucase/event-handlers/factory/ghcli"
)

const usage = "uso: make factory-doctor"

func main() {
	os.Exit(run())
}

// run checks the client of the flags. Unlike the Driver, it does not look at
// FACTORY_RUN: it only reads.
func run() int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	dir := fs.String("dir", ".", "checkout del repo cliente que se comprueba")
	config := fs.String("config", "factory.json", "config del Driver")
	if err := fs.Parse(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	checkup := driver.CheckContract(ctx, *dir, *config, driver.EnvironmentAdapters{
		NewGitHub:    func(cfg driver.GitHubConfig) driver.GitHub { return ghcli.New(cfg) },
		CheckRuntime: claudecli.CheckRuntime,
	})

	if _, err := os.Stdout.WriteString(report(checkup)); err != nil {
		fmt.Fprintf(os.Stderr, "factory-doctor: no se pudo escribir el resultado: %v\n", err)
		return 1
	}
	if len(checkup.Problems) > 0 {
		return 1
	}
	return 0
}

// report is what factory-doctor says about checkup: every problem with its
// fix, or OK if there is none, and then every warning.
func report(checkup driver.Checkup) string {
	var b strings.Builder
	if len(checkup.Problems) == 0 {
		b.WriteString("factory-doctor: OK. El repo cumple el contrato del cliente: make, archivos, git, GitHub y el runtime.\n")
	} else {
		fmt.Fprintf(&b, "factory-doctor: %s:\n", driver.MissingRequirements(len(checkup.Problems)))
		b.WriteString(driver.FormatProblems(checkup.Problems))
	}
	for _, w := range checkup.Warnings {
		fmt.Fprintf(&b, "\nAviso: %s.\n", w)
	}
	return b.String()
}
