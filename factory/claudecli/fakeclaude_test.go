package claudecli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/claudecli"
)

// fakeClaudeScript is the fake claude of the contract tests. Called with
// `plugin list --json`, it records its working directory in plugincwd, writes
// plugins and pluginserr (on stderr) and exits with the code in pluginsexit
// (0 if absent), without touching the files of any other invocation.
// Otherwise it records its
// arguments (NUL-separated) in args, its standard input in stdin, its working
// directory in cwd and its PID in pid. It writes first if it exists. If await
// exists, it waits up to 10 seconds for go to exist, and exits with 1 without
// writing anything else if it does not. If hang exists, it starts a child that
// sleeps, records the PID of the child in childpid and its process group in
// childpgid, and waits for it. If ownpgrp exists, the child runs in a process
// group of its own, as claude runs the commands of its Bash tool: perl moves it
// there, not set -m, because dash (/bin/sh on Linux) turns job control off
// without a tty, as in CI. If signal holds ignore, the fake claude ignores
// SIGTERM, SIGINT and SIGHUP; if it holds exit, on SIGTERM or SIGINT it waits
// half a second, creates signaled, writes stdout and exits with 0 without
// waiting for its child. If leave exists, it starts a child that sleeps in the
// process group of the fake claude, records its PID in childpid and does not wait for it.
// Then it writes stdout and stderr if they exist and exits with the code in
// exit (0 if absent). Called with the single argument warm, it only exits.
//
// The wait of await uses the real clock: the fake claude is a separate
// process, which does not advance with the fake clock of synctest.
const fakeClaudeScript = `#!/bin/sh
[ "$*" = warm ] && exit 0
d=$(dirname "$0")
if [ "$*" = "plugin list --json" ]; then
  pwd -P > "$d/plugincwd"
  [ -f "$d/plugins" ] && cat "$d/plugins"
  [ -f "$d/pluginserr" ] && cat "$d/pluginserr" >&2
  exit "$(cat "$d/pluginsexit" 2>/dev/null || echo 0)"
fi
printf '%s\0' "$@" > "$d/args"
cat > "$d/stdin"
pwd -P > "$d/cwd"
echo $$ > "$d/pid"
[ -f "$d/first" ] && cat "$d/first"
if [ -f "$d/await" ]; then
  i=0
  while [ ! -f "$d/go" ] && [ $i -lt 100 ]; do
    sleep 0.1
    i=$((i + 1))
  done
  [ -f "$d/go" ] || exit 1
fi
if [ -f "$d/hang" ]; then
  case "$(cat "$d/signal" 2>/dev/null)" in
    ignore) trap '' TERM INT HUP ;;
    exit) trap 'sleep 0.5; touch "$d/signaled"; [ -f "$d/stdout" ] && cat "$d/stdout"; exit 0' TERM INT ;;
  esac
  if [ -f "$d/ownpgrp" ]; then
    perl -e 'setpgrp(0, 0); exec @ARGV' sleep 30 &
    while [ "$(ps -o pgid= -p $! | tr -d ' ')" = "$$" ]; do sleep 0.05; done
  else
    sleep 30 &
  fi
  ps -o pgid= -p $! > "$d/childpgid"
  echo $! > "$d/childpid"
  wait
fi
if [ -f "$d/leave" ]; then
  sleep 30 > /dev/null 2>&1 &
  echo $! > "$d/childpid"
fi
[ -f "$d/stdout" ] && cat "$d/stdout"
[ -f "$d/stderr" ] && cat "$d/stderr" >&2
exit "$(cat "$d/exit" 2>/dev/null || echo 0)"
`

// fakeClaude is a scripted claude executable in its own directory.
type fakeClaude struct {
	dir  string
	path string
}

// pluginInstallPath is where the plugin mattpocock-skills is installed in the
// fake claude unless a test lists other plugins.
const pluginInstallPath = "/plugins/mattpocock-skills/" + claudecli.TestedPluginVersion

// newFakeClaude returns a fake claude whose only plugin is mattpocock-skills,
// enabled at TestedPluginVersion in pluginInstallPath.
func newFakeClaude(t *testing.T) *fakeClaude {
	t.Helper()
	dir := t.TempDir()
	f := &fakeClaude{dir: dir, path: filepath.Join(dir, "claude")}
	require.NoError(t, writeExecutable(f.path, fakeClaudeScript))
	f.plugins(t, `[{"id":"mattpocock-skills@mattpocock","version":"`+claudecli.TestedPluginVersion+
		`","scope":"user","enabled":true,"installPath":"`+pluginInstallPath+`"}]`)
	return f
}

// plugins scripts what the fake claude prints for `plugin list --json`.
func (f *fakeClaude) plugins(t *testing.T, list string) {
	t.Helper()
	f.write(t, "plugins", list)
}

// failPlugins scripts `plugin list --json` to exit with code and stderr,
// without output.
func (f *fakeClaude) failPlugins(t *testing.T, code int, stderr string) {
	t.Helper()
	f.plugins(t, "")
	f.write(t, "pluginserr", stderr)
	f.write(t, "pluginsexit", strconv.Itoa(code))
}

// pluginCwd returns the working directory of `plugin list --json`, symlinks
// resolved.
func (f *fakeClaude) pluginCwd(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(f.read(t, "plugincwd"))
}

// writeExecutable writes an executable script while no other test of the
// package can fork. A process forked during the write inherits the open file
// until its exec, and Linux refuses to run a file that is open for writing
// ("text file busy").
func writeExecutable(path, script string) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, []byte(script), 0o700) //nolint:gosec // the fake claude must be executable
}

// respond scripts the standard output of the fake claude.
func (f *fakeClaude) respond(t *testing.T, stdout string) {
	t.Helper()
	f.write(t, "stdout", stdout)
}

// fail scripts the fake claude to exit with code and stderr.
func (f *fakeClaude) fail(t *testing.T, code int, stderr string) {
	t.Helper()
	f.write(t, "stderr", stderr)
	f.write(t, "exit", strconv.Itoa(code))
}

// hang scripts the fake claude to wait for a child that sleeps 30 seconds. It
// runs the fake claude once first, because the first run of a new executable
// can be slow (macOS scans it) and a short timeout could expire before the
// fake claude starts its child.
func (f *fakeClaude) hang(t *testing.T) {
	t.Helper()
	require.NoError(t, exec.CommandContext(t.Context(), f.path, "warm").Run()) //nolint:gosec // the test runs its own fake claude
	f.write(t, "hang", "")
}

// detach scripts the child of hang to run in a process group of its own.
func (f *fakeClaude) detach(t *testing.T) {
	t.Helper()
	f.write(t, "ownpgrp", "")
}

// onSignal scripts what the fake claude does with the signal that cuts it:
// ignore or exit.
func (f *fakeClaude) onSignal(t *testing.T, action string) {
	t.Helper()
	f.write(t, "signal", action)
}

// leave scripts the fake claude to exit without waiting for a child that
// sleeps 30 seconds.
func (f *fakeClaude) leave(t *testing.T) {
	t.Helper()
	f.write(t, "leave", "")
}

// signaled reports whether the fake claude handled the signal that cuts it.
func (f *fakeClaude) signaled() bool {
	_, err := os.Stat(filepath.Join(f.dir, "signaled"))
	return err == nil
}

// started reports whether the fake claude already started its child.
func (f *fakeClaude) started() bool {
	_, err := os.Stat(filepath.Join(f.dir, "childpid"))
	return err == nil
}

func (f *fakeClaude) write(t *testing.T, name, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o600))
}

// called reports whether the fake claude ran.
func (f *fakeClaude) called() bool {
	_, err := os.Stat(filepath.Join(f.dir, "args"))
	return err == nil
}

// args returns the arguments of the invocation.
func (f *fakeClaude) args(t *testing.T) []string {
	t.Helper()
	return strings.Split(strings.TrimSuffix(f.read(t, "args"), "\x00"), "\x00")
}

// stdin returns the standard input of the invocation.
func (f *fakeClaude) stdin(t *testing.T) string {
	t.Helper()
	return f.read(t, "stdin")
}

// cwd returns the working directory of the invocation, symlinks resolved.
func (f *fakeClaude) cwd(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(f.read(t, "cwd"))
}

// pid returns the PID recorded in name (pid, childpid or childpgid).
func (f *fakeClaude) pid(t *testing.T, name string) int {
	t.Helper()
	pid, err := strconv.Atoi(strings.TrimSpace(f.read(t, name)))
	require.NoError(t, err)
	return pid
}

func (f *fakeClaude) read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, name)) //nolint:gosec // the test reads the files of its own fake claude
	require.NoError(t, err)
	return string(data)
}
