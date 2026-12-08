package ghcli_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeGHScript is the fake gh of the contract tests. On its call number n it
// records its arguments (NUL-separated) in args.n and its standard input in
// stdin.n, writes stdout.n and stderr.n if they exist and exits with the code
// in exit.n (0 if absent).
const fakeGHScript = `#!/bin/sh
d=$(dirname "$0")
n=$(( $(cat "$d/count" 2>/dev/null || echo 0) + 1 ))
echo "$n" > "$d/count"
printf '%s\0' "$@" > "$d/args.$n"
cat > "$d/stdin.$n"
[ -f "$d/stdout.$n" ] && cat "$d/stdout.$n"
[ -f "$d/stderr.$n" ] && cat "$d/stderr.$n" >&2
exit "$(cat "$d/exit.$n" 2>/dev/null || echo 0)"
`

// fakeGH is a scripted gh executable in its own directory.
type fakeGH struct {
	dir  string
	path string
}

// ghCall is one invocation of the fake gh.
type ghCall struct {
	args  []string
	stdin string
}

func newFakeGH(t *testing.T) *fakeGH {
	t.Helper()
	dir := t.TempDir()
	f := &fakeGH{dir: dir, path: filepath.Join(dir, "gh")}
	require.NoError(t, writeExecutable(f.path, fakeGHScript))
	return f
}

// writeExecutable writes an executable script while no other test of the
// package can fork. A process forked during the write inherits the open file
// until its exec, and Linux refuses to run a file that is open for writing
// ("text file busy").
func writeExecutable(path, script string) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, []byte(script), 0o700) //nolint:gosec // the fake gh must be executable
}

// respond scripts the output of call number n (from 1).
func (f *fakeGH) respond(t *testing.T, n int, stdout string) {
	t.Helper()
	f.write(t, "stdout", n, stdout)
}

// fail scripts call number n (from 1) to exit with code and stderr.
func (f *fakeGH) fail(t *testing.T, n, code int, stderr string) {
	t.Helper()
	f.write(t, "stderr", n, stderr)
	f.write(t, "exit", n, strconv.Itoa(code))
}

func (f *fakeGH) write(t *testing.T, kind string, n int, content string) {
	t.Helper()
	path := filepath.Join(f.dir, kind+"."+strconv.Itoa(n))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// calls returns every invocation of the fake gh, in order.
func (f *fakeGH) calls(t *testing.T) []ghCall {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "count"))
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	count, err := strconv.Atoi(strings.TrimSpace(string(data)))
	require.NoError(t, err)

	calls := make([]ghCall, 0, count)
	for n := 1; n <= count; n++ {
		args, err := os.ReadFile(filepath.Join(f.dir, "args."+strconv.Itoa(n)))
		require.NoError(t, err)
		stdin, err := os.ReadFile(filepath.Join(f.dir, "stdin."+strconv.Itoa(n)))
		require.NoError(t, err)
		calls = append(calls, ghCall{
			args:  strings.Split(strings.TrimSuffix(string(args), "\x00"), "\x00"),
			stdin: string(stdin),
		})
	}
	return calls
}
