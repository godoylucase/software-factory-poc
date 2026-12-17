package factory_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/claudecli"
)

// fakeDoctorGHScript is the fake gh of factory-doctor. It appends every call
// to calls, one per line. `gh auth status` fails if noauth exists. A GraphQL
// query with label=<name> prints an id if <name> is a line of labels and null
// if not, as `--jq .data.repository.label.id` does. `gh label list` prints
// only the first 30 lines of labels, the default limit of gh. Anything else
// fails.
const fakeDoctorGHScript = `#!/bin/sh
d=$(dirname "$0")
printf '%s\n' "$*" >> "$d/calls"
case "$1 $2" in
"auth status")
  if [ -f "$d/noauth" ]; then echo "You are not logged into any GitHub hosts." >&2; exit 1; fi
  exit 0 ;;
"label list")
  head -n 30 "$d/labels"
  exit 0 ;;
"api graphql")
  want=
  for a in "$@"; do
    case "$a" in label=*) want=${a#label=} ;; esac
  done
  if [ -n "$want" ] && grep -qxF "$want" "$d/labels"; then echo "LA_$want"; else echo null; fi
  exit 0 ;;
esac
echo "fake gh: llamada inesperada: $*" >&2
exit 1
`

// fakeDoctorClaudeScript is the fake claude of factory-doctor: `claude plugin
// list --json` prints plugins.json; anything else fails.
const fakeDoctorClaudeScript = `#!/bin/sh
d=$(dirname "$0")
if [ "$*" = "plugin list --json" ]; then cat "$d/plugins.json"; exit 0; fi
echo "fake claude: llamada inesperada: $*" >&2
exit 1
`

// requiredLabels are the labels of GitHub the client contract requires.
var requiredLabels = []string{"ready-for-agent", "needs-info"}

// externals are the fake gh and claude of a client, each in its own
// directory, scripted through the files next to it.
type externals struct {
	ghDir     string
	claudeDir string
}

// gh is the path of the fake gh.
func (e externals) gh() string { return filepath.Join(e.ghDir, "gh") }

// claude is the path of the fake claude.
func (e externals) claude() string { return filepath.Join(e.claudeDir, "claude") }

// newExternals returns a fake gh, authenticated, in a repo with more labels
// than gh lists by default and the required ones last; and a fake claude with
// mattpocock-skills enabled in the version the factory was tested with.
func newExternals(t *testing.T) externals {
	t.Helper()
	e := externals{ghDir: t.TempDir(), claudeDir: t.TempDir()}
	require.NoError(t, writeExecutable(e.gh(), fakeDoctorGHScript))
	require.NoError(t, writeExecutable(e.claude(), fakeDoctorClaudeScript))
	labels := make([]string, 0, 40)
	for i := range 38 {
		labels = append(labels, fmt.Sprintf("area-%02d", i))
	}
	e.setLabels(t, append(labels, requiredLabels...)...)
	e.setPlugin(t, claudecli.TestedPluginVersion, true)
	return e
}

// setLabels replaces the labels of the repo of the fake gh.
func (e externals) setLabels(t *testing.T, labels ...string) {
	t.Helper()
	writeFile(t, e.ghDir, "labels", strings.Join(labels, "\n")+"\n")
}

// setPlugin makes the fake claude list mattpocock-skills at version, enabled
// or not, after another plugin.
func (e externals) setPlugin(t *testing.T, version string, enabled bool) {
	t.Helper()
	writeFile(t, e.claudeDir, "plugins.json", fmt.Sprintf(
		`[{"id":"other@market","version":"1.0.0","scope":"user","enabled":true},`+
			`{"id":"mattpocock-skills@mattpocock","version":%q,"scope":"user","enabled":%t,"installPath":"/plugins/mattpocock-skills"}]`, version, enabled))
}

// ghCalls returns every call of the fake gh, one per line.
func (e externals) ghCalls(t *testing.T) string {
	t.Helper()
	calls, err := os.ReadFile(filepath.Join(e.ghDir, "calls"))
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(calls)
}

// writeExecutable writes an executable script while no other test of the
// package can fork. A process forked during the write inherits the open file
// until its exec, and Linux refuses to run a file that is open for writing
// ("text file busy").
func writeExecutable(path, script string) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, []byte(script), 0o700) //nolint:gosec // the fake must be executable
}
