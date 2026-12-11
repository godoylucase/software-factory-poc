package stats_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/stats"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// gitIn runs git in dir and returns its trimmed output.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // the test chooses the git arguments
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	return strings.TrimSpace(string(out))
}

// newRepo is a repository with one commit on main, with a.txt.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "config", "user.name", "Test")
	gitIn(t, dir, "config", "user.email", "test@example.com")
	gitIn(t, dir, "config", "commit.gpgsign", "false")
	commitFile(t, dir, "a.txt", "uno\n", "base")
	return dir
}

// commitFile writes content in file of dir and commits it with message; it
// returns the commit.
func commitFile(t *testing.T, dir, file, content, message string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600))
	gitIn(t, dir, "add", file)
	gitIn(t, dir, "commit", "-q", "-m", message)
	return gitIn(t, dir, "rev-parse", "HEAD")
}

// commitOf is the commit sha of dir as GitHub lists it.
func commitOf(t *testing.T, dir, sha string) stats.Commit {
	t.Helper()
	parents := strings.Fields(gitIn(t, dir, "rev-list", "--parents", "-n", "1", sha))[1:]
	return stats.Commit{SHA: sha, Parents: parents, Message: gitIn(t, dir, "log", "-1", "--format=%B", sha)}
}

// prWithMerge builds in a new origin the PR 20 of the Run of issue 10: a
// commit of the Driver that writes runContent in runFile and a merge into the
// branch of the Run of main, which changes a.txt. resolve makes the merge
// after git merge main stops, with a conflict or not. The branch of the Run
// is deleted and only refs/pull/20/head keeps it, as in GitHub. It returns a
// clone of origin, without the commits of the PR, and the commits of the PR,
// as GitHub lists them.
func prWithMerge(t *testing.T, runFile, runContent string, resolve func(dir string)) (string, []stats.Commit) {
	t.Helper()
	origin := newRepo(t)
	branch := workspace.RunBranch(10)
	gitIn(t, origin, "checkout", "-q", "-b", branch)
	run := commitFile(t, origin, runFile, runContent, "Refs #10: lo hizo el Driver\n\n"+driver.TrailerRun+": 10")
	gitIn(t, origin, "checkout", "-q", "main")
	commitFile(t, origin, "a.txt", "uno\nmain\n", "otro PR")
	gitIn(t, origin, "checkout", "-q", branch)
	cmd := exec.CommandContext(t.Context(), "git", "merge", "-q", "--no-edit", "--no-commit", "main")
	cmd.Dir = origin
	_ = cmd.Run() // a conflict is what some cases want
	resolve(origin)
	merge := gitIn(t, origin, "rev-parse", "HEAD")
	commits := []stats.Commit{commitOf(t, origin, run), commitOf(t, origin, merge)}
	return publishPR(t, origin, branch, merge), commits
}

// publishPR keeps head of origin only in refs/pull/20/head, as GitHub does
// with the PR 20 once branch is deleted, and returns a clone of origin. The
// clone does not have the commits only refs/pull/20/head reaches.
func publishPR(t *testing.T, origin, branch, head string) string {
	t.Helper()
	gitIn(t, origin, "update-ref", "refs/pull/20/head", head)
	gitIn(t, origin, "checkout", "-q", "main")
	gitIn(t, origin, "branch", "-q", "-D", branch)

	client := t.TempDir()
	// --no-local copies only the objects the cloned refs reach, as a clone
	// from GitHub does.
	gitIn(t, client, "clone", "-q", "--no-local", origin, ".")
	cmd := exec.CommandContext(t.Context(), "git", "cat-file", "-e", head+"^{commit}") //nolint:gosec // the test chooses the git arguments
	cmd.Dir = client
	require.Error(t, cmd.Run(), "el clone no tiene los commits del PR")
	return client
}

// commitMerge commits the merge in progress in dir as it is.
func commitMerge(t *testing.T, dir string) {
	t.Helper()
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--no-edit")
}

func TestReport_MergesOfTheBase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                string
		runFile, runContent string
		resolve             func(t *testing.T, dir string)
		// intervention says the merge is an Intervention.
		intervention bool
	}{
		{
			name:    "a merge of the base without conflicts is not an Intervention",
			runFile: "run.txt", runContent: "run\n",
			resolve: func(t *testing.T, dir string) { t.Helper(); commitMerge(t, dir) },
		},
		{
			name:    "a merge where a conflict was resolved is an Intervention",
			runFile: "a.txt", runContent: "uno\nrun\n",
			resolve: func(t *testing.T, dir string) {
				t.Helper()
				require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("uno\nrun\nmain\n"), 0o600))
				commitMerge(t, dir)
			},
			intervention: true,
		},
		{
			name:    "a merge without conflicts that changes something else is an Intervention",
			runFile: "run.txt", runContent: "run\n",
			resolve: func(t *testing.T, dir string) {
				t.Helper()
				require.NoError(t, os.WriteFile(filepath.Join(dir, "b.txt"), []byte("a mano\n"), 0o600))
				commitMerge(t, dir)
			},
			intervention: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client, commits := prWithMerge(t, tt.runFile, tt.runContent, func(dir string) { tt.resolve(t, dir) })
			gh := newFakeGitHub(t)
			gh.run(10, summary(day, 0, "pr_ready"), merged(20))
			gh.commits[20] = commits

			out := report(t, gh, stats.Options{Dir: client})

			require.NotContains(t, out, "sin verificar")
			if !tt.intervention {
				require.Contains(t, out, "Autonomous Runs: 1 de 1 Runs terminados (100%).")
				return
			}
			require.Contains(t, out, "Autonomous Runs: 0 de 1 Runs terminados (0%).")
			require.Contains(t, out, "Interventions por tipo:\n- commit propio: 1\n\n")
			require.Contains(t, out, "- #10 (PR #20): commit propio "+commits[1].SHA[:7]+"\n")
		})
	}
}

func TestReport_ACleanMergeOfABranchThatIsNotTheBaseIsAnIntervention(t *testing.T) {
	t.Parallel()
	origin := newRepo(t)
	branch := workspace.RunBranch(10)
	gitIn(t, origin, "checkout", "-q", "-b", "otra")
	other := commitFile(t, origin, "otra.txt", "otra\n", "Refs #11: otra rama\n\n"+driver.TrailerRun+": 11")
	gitIn(t, origin, "checkout", "-q", "main")
	gitIn(t, origin, "checkout", "-q", "-b", branch)
	run := commitFile(t, origin, "run.txt", "run\n", "Refs #10: lo hizo el Driver\n\n"+driver.TrailerRun+": 10")
	gitIn(t, origin, "merge", "-q", "--no-edit", "otra")
	merge := gitIn(t, origin, "rev-parse", "HEAD")
	commits := []stats.Commit{commitOf(t, origin, other), commitOf(t, origin, run), commitOf(t, origin, merge)}
	gitIn(t, origin, "branch", "-q", "-D", "otra")
	client := publishPR(t, origin, branch, merge)
	gh := newFakeGitHub(t)
	gh.run(10, summary(day, 0, "pr_ready"), merged(20))
	gh.commits[20] = commits

	out := report(t, gh, stats.Options{Dir: client})

	require.Contains(t, out, "Autonomous Runs: 0 de 1 Runs terminados (0%).")
	require.Contains(t, out, "- #10 (PR #20): commit propio "+merge[:7]+"\n")
}

func TestReport_AMergeWhoseCommitsGitDoesNotHaveIsUnverified(t *testing.T) {
	t.Parallel()
	dir := newRepo(t)
	gh := newFakeGitHub(t)
	gh.run(10, summary(day, 0, "pr_ready"), merged(20))
	gh.commits[20] = []stats.Commit{{
		SHA:     "1234567890abcdef1234567890abcdef12345678",
		Parents: []string{"abcdef1234567890abcdef1234567890abcdef12", "fedcba0987654321fedcba0987654321fedcba09"},
		Message: "Merge branch 'main' into " + workspace.RunBranch(10),
	}}

	out := report(t, gh, stats.Options{Dir: dir})

	require.Contains(t, out, "Autonomous Runs: 0 de 1 Runs terminados (0%).")
	require.Contains(t, out, "Interventions por tipo:\n- commit propio: 1\n\n")
	require.Contains(t, out, "- #10 (PR #20): commit propio 1234567 (sin verificar)\n")
	require.Contains(t, out, "Avisos:\n- #10: el merge 1234567 de su PR #20 queda sin verificar (")
}
