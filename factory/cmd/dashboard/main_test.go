package main_test

import (
	"bufio"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

func TestDashboard_ServesThePageOfTheCheckoutOnLoopback(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "dashboard")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".") //nolint:gosec // the test chooses the output path
	out, err := build.CombinedOutput()
	require.NoError(t, err, "go build: %s", out)
	checkout := t.TempDir()
	ws := workspace.ForIssue(checkout, 42)
	require.NoError(t, os.MkdirAll(ws.Dir(), 0o750))
	require.NoError(t, os.WriteFile(ws.Log(),
		[]byte(`time=2026-12-09T10:00:00.000-03:00 level=INFO msg="PR listo para review: https://github.com/acme/app/pull/7"`+"\n"), 0o600))

	cmd := exec.CommandContext(t.Context(), bin, "-dir", checkout, "-open=false") //nolint:gosec // the test chooses the arguments
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)

	m := regexp.MustCompile(`en (http://127\.0\.0\.1:\d+/) `).FindStringSubmatch(line)
	require.NotNil(t, m, "it says where it listens, on 127.0.0.1: %s", line)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, m[1], http.NoBody)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Contains(t, string(body), ">#42<")
	require.Contains(t, string(body), ">PR listo<")
}
