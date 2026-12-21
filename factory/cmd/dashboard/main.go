// Command dashboard serves the Dashboard of a checkout: a local page with the
// Runs of the .factory/ of every worktree of its repo. It only listens on 127.0.0.1 and only reads. It is
// meant to be run with `make factory-dashboard` from the root of the repo.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/ghcli"
)

const usage = "uso: make factory-dashboard"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run serves the Dashboard of the flags until ctx ends.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dashboard", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "checkout cuyo repo muestra el Dashboard, con la .factory/ de cada worktree")
	port := fs.Int("port", 0, "puerto de 127.0.0.1 (0 elige uno libre)")
	open := fs.Bool("open", true, "abrir la página en el navegador")
	if err := fs.Parse(args); err != nil {
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}
	checkout, err := filepath.Abs(*dir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "factory-dashboard: %v\n", err)
		return 1
	}

	l, err := dashboard.Listen(ctx, *port)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "factory-dashboard: no se pudo escuchar en 127.0.0.1: %v\n", err)
		return 1
	}
	addr := l.Addr().String()
	url := "http://" + addr + "/"
	h := dashboard.NewHandler(checkout, addr, func(cfg driver.GitHubConfig) dashboard.GitHub { return ghcli.New(cfg) })
	// Once the server stops serving, the queries to GitHub stop too.
	defer h.Close()
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
	}
	// The streams of events of the pages never end on their own: closing the
	// Handler ends them, so the shutdown does not wait for them.
	srv.RegisterOnShutdown(h.Close)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	_, _ = fmt.Fprintf(stdout, "Dashboard de %s en %s (Ctrl+C para cerrarlo)\n", checkout, url)
	if *open {
		openBrowser(ctx, url)
	}
	if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		_, _ = fmt.Fprintf(stderr, "factory-dashboard: %v\n", err)
		return 1
	}
	return 0
}

// openBrowser opens url in the browser of the system, if it knows how. If it
// cannot, the URL is already on the terminal.
func openBrowser(ctx context.Context, url string) {
	var name string
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "linux", "freebsd", "openbsd", "netbsd":
		name = "xdg-open"
	default:
		return
	}
	cmd := exec.CommandContext(context.WithoutCancel(ctx), name, url) //nolint:gosec // url is the address of this server
	if err := cmd.Start(); err != nil {
		return
	}
	go func() { _ = cmd.Wait() }()
}
