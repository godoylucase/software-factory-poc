// Command stats prints the measurement of the Runs of a repository: which
// part of the finished Runs were Autonomous Runs, the Interventions of the
// others and the cost in tokens per merged pull request, by runtime and
// model. It only reads GitHub and the git checkout of the repo, and keeps the
// measurement of the Runs with their pull request merged in a cache in
// .factory/stats/ of the checkout, which can be deleted. It is meant
// to be run with `make factory-stats` from the root of the repo.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/ghcli"
	"github.com/godoylucase/software-factory-poc/factory/stats"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

const usage = "uso: make factory-stats [SINCE=<AAAA-MM-DD>]"

// sinceLayout is the format of SINCE.
const sinceLayout = "2006-01-02"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, func(cfg driver.GitHubConfig) stats.GitHub { return ghcli.New(cfg) })
	stop()
	os.Exit(code)
}

// run prints the measurement of the flags, reading GitHub with the GitHub
// newGitHub builds.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, newGitHub func(driver.GitHubConfig) stats.GitHub) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(stderr)
	config := fs.String("config", "factory.json", "config del Driver, con el repo de GitHub")
	dir := fs.String("dir", ".", "checkout de git del repo, donde se rehacen los merges de los PRs")
	since := fs.String("since", "", "solo los Runs que empezaron ese día o después (AAAA-MM-DD, en UTC)")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}
	opts := stats.Options{Dir: *dir, CacheDir: workspace.StatsDir(*dir), Warnings: stderr}
	if *since != "" {
		// In UTC, as the started_at of the Run Summary, so the Runs in do
		// not depend on the time zone of the machine.
		day, err := time.Parse(sinceLayout, *since)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "factory-stats: SINCE=%q no es una fecha AAAA-MM-DD\n%s\n", *since, usage)
			return 2
		}
		opts.Since = day
	}
	cfg, err := driver.LoadConfig(*config)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "factory-stats: %v (corré make factory-doctor)\n", err)
		return 1
	}
	if err := stats.Report(ctx, newGitHub(cfg.GitHub), opts, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "factory-stats: %v\n", err)
		return 1
	}
	return 0
}
