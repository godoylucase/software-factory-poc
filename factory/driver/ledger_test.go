package driver

import (
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// Internal test: the Run Ledger round trip, written with record and read with
// ReadLedger on a real git repo, without running a Run.

// ledgerBase is the base ref of the repos of these tests.
const ledgerBase = "origin/main"

// ledgerRun is the issue of the Run of these tests.
const ledgerRun = 42

// newLedgerRepo creates a git repo whose base ref is ledgerBase and whose
// HEAD is the branch of the Run, one commit after it.
func newLedgerRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ledgerGit(t, dir, "init", "--quiet", "--initial-branch=main")
	// record runs git with the config of the machine: the identity and the
	// absence of signing come from the config of the repo.
	ledgerGit(t, dir, "config", "user.name", "Driver")
	ledgerGit(t, dir, "config", "user.email", "driver@example.com")
	ledgerGit(t, dir, "config", "commit.gpgsign", "false")
	humanCommit(t, dir, "chore: la base")
	ledgerGit(t, dir, "update-ref", "refs/remotes/"+ledgerBase, "HEAD")
	ledgerGit(t, dir, "checkout", "--quiet", "-b", workspace.RunBranch(ledgerRun))
	return dir
}

// ledgerGit runs git in dir without the global or system config of the
// machine, and returns its trimmed output.
func ledgerGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // the tests choose the git arguments
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

// humanCommit commits message, with whatever trailers it carries, as someone
// other than the Driver.
func humanCommit(t *testing.T, dir, message string) {
	t.Helper()
	ledgerGit(t, dir, "-c", "user.name=Human", "-c", "user.email=human@example.com",
		"commit", "--quiet", "--allow-empty", "-m", message)
}

// recordEntry records entry with the Driver of the Run of ledgerRun and
// returns the short SHA of its commit.
func recordEntry(t *testing.T, dir string, entry ledgerEntry) string {
	t.Helper()
	r := &run{}
	r.issue = Issue{Number: ledgerRun}
	r.summary = &summary{log: slog.New(slog.DiscardHandler)}
	require.NoError(t, r.record(t.Context(), dir, entry))
	return ledgerGit(t, dir, "rev-parse", "--short", "HEAD")
}

func readLedger(t *testing.T, dir string) Ledger {
	t.Helper()
	l, err := ReadLedger(t.Context(), dir, ledgerBase, ledgerRun, "HEAD")
	require.NoError(t, err)
	return l
}

func TestLedger_TheImplementationOfTheIssueIsImplementedAndNotReviewed(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	recordEntry(t, dir, ledgerEntry{ref: ledgerRun, subject: "El issue", body: "Lo hizo."})

	l := readLedger(t, dir)

	require.True(t, l.Implemented)
	require.False(t, l.Reviewed)
}

func TestLedger_TheReviewIsReviewedAndCarriesFactoryReviewDone(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	recordEntry(t, dir, ledgerEntry{ref: ledgerRun, subject: "review del issue", review: true})

	l := readLedger(t, dir)

	require.True(t, l.Reviewed)
	require.False(t, l.Implemented, "the review alone is not the implementation")
	require.Equal(t, "done", ledgerGit(t, dir, "log", "-1", "--format=%(trailers:key=Factory-Review,valueonly)"))
}

func TestLedger_EveryRecordCarriesTheFactoryRunOfTheIssue(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	recordEntry(t, dir, ledgerEntry{ref: 101, subject: "Ticket a"})

	require.Equal(t, "42", ledgerGit(t, dir, "log", "-1", "--format=%(trailers:key=Factory-Run,valueonly)"))
	require.Equal(t, "Refs #101: Ticket a", ledgerGit(t, dir, "log", "-1", "--format=%s"))
}

func TestLedger_RecordCommitsEverythingInTheWorktree(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "nuevo.txt"), []byte("x"), 0o600))

	recordEntry(t, dir, ledgerEntry{ref: 101, subject: "Ticket a"})

	require.Equal(t, "nuevo.txt", ledgerGit(t, dir, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD"))
	require.Empty(t, ledgerGit(t, dir, "status", "--porcelain"))
}

func TestLedger_AReviewOtherThanDoneIsNeitherImplementedNorReviewed(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	humanCommit(t, dir, "Refs #42: a medias\n\nFactory-Run: 42\nFactory-Review: pending")

	l := readLedger(t, dir)

	require.False(t, l.Implemented)
	require.False(t, l.Reviewed)
}

func TestLedger_TheCommitsOfEveryTicketNewestFirst(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	a1 := recordEntry(t, dir, ledgerEntry{ref: 101, subject: "Ticket a"})
	b1 := recordEntry(t, dir, ledgerEntry{ref: 102, subject: "Ticket b"})
	a2 := recordEntry(t, dir, ledgerEntry{ref: 101, subject: "integra la rama en el ticket"})

	l := readLedger(t, dir)

	require.Equal(t, map[int][]LedgerCommit{
		101: {{SHA: a2, Subject: "Refs #101: integra la rama en el ticket"}, {SHA: a1, Subject: "Refs #101: Ticket a"}},
		102: {{SHA: b1, Subject: "Refs #102: Ticket b"}},
	}, l.Commits)
	require.False(t, l.Implemented, "the commits of the tickets are not the implementation of the issue")
}

func TestLedger_CommitsThatDoNotCount(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"Refs #101 without Factory-Run":  "Refs #101: sin trailer",
		"Refs #101 of another Run":       "Refs #101: de otro Run\n\nFactory-Run: 7",
		"a subject that is not Refs #x":  "feat: algo\n\nFactory-Run: 42",
		"Refs #42 of another Run":        "Refs #42: de otro Run\n\nFactory-Run: 7",
		"Refs #42 without Factory-Run":   "Refs #42: sin trailer\n\nFactory-Review: done",
		"Refs #<x> not at the beginning": "fix: Refs #101\n\nFactory-Run: 42",
	}
	for name, message := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := newLedgerRepo(t)
			humanCommit(t, dir, message)

			l := readLedger(t, dir)

			require.Empty(t, l.Commits)
			require.False(t, l.Implemented)
			require.False(t, l.Reviewed)
		})
	}
}

func TestLedger_RefsIsMatchedOnTheWholeNumber(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	humanCommit(t, dir, "Refs #1010: otro ticket\n\nFactory-Run: 42")

	l := readLedger(t, dir)

	require.Contains(t, l.Commits, 1010)
	require.NotContains(t, l.Commits, 101)
}

func TestLedger_ATicketIsDoneOnlyWithTheFactoryRunOfTheIssue(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	humanCommit(t, dir, "Refs #101: sin trailer")
	humanCommit(t, dir, "Refs #101: de otro Run\n\nFactory-Run: 7")

	require.NotContains(t, readLedger(t, dir).Commits, 101)

	recordEntry(t, dir, ledgerEntry{ref: 101, subject: "Ticket a"})

	require.Len(t, readLedger(t, dir).Commits[101], 1)
}

func TestLedger_BehaviorChangesInOneLineAndOnlyFromTheDriver(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	recordEntry(t, dir, ledgerEntry{ref: 101, subject: "Ticket a", changes: []behaviorChange{
		{Description: "Run devuelve\n  un error   nuevo"},
		{Description: "Stage cambia"},
	}})
	humanCommit(t, dir, "Refs #101: humano\n\nBehavior-Change: del humano")
	humanCommit(t, dir, "Refs #101: de otro Run\n\nFactory-Run: 7\nBehavior-Change: de otro Run")
	recordEntry(t, dir, ledgerEntry{
		ref: ledgerRun, subject: "review", review: true,
		changes: []behaviorChange{{Description: "el review corrige"}},
	})

	l := readLedger(t, dir)

	require.Equal(t, []string{"el review corrige", "Run devuelve un error nuevo", "Stage cambia"}, l.BehaviorChanges)
}

// trickyDecision is an Autonomous Decision whose text carries quotes, colons,
// line breaks and the end of an HTML comment.
var trickyDecision = autonomousDecision{
	Decision:  `Qué devuelve "Run" sin issue: ¿un error?`,
	Chosen:    "un error  -->  ErrNoIssue",
	Discarded: "devolver cero\ny seguir",
	Reason:    `el spec dice: "frena" <!-- nota -->`,
}

func TestLedger_EachAutonomousDecisionInOneTrailerAndItsFourDataBack(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	simple := autonomousDecision{Decision: "el nombre", Chosen: "Foo", Discarded: "Bar", Reason: "es más corto"}
	recordEntry(t, dir, ledgerEntry{
		ref: 101, subject: "Ticket a", origin: StageImplementation,
		decisions: []autonomousDecision{trickyDecision, simple},
	})
	recordEntry(t, dir, ledgerEntry{ref: 101, subject: "integra la rama en el ticket", origin: StageIntegration})
	recordEntry(t, dir, ledgerEntry{
		ref: ledgerRun, subject: "review", review: true, origin: StageReview,
		decisions: []autonomousDecision{{Decision: "el log", Chosen: "slog", Discarded: "log", Reason: "es el estándar"}},
	})

	l := readLedger(t, dir)

	require.Equal(t, []RecordedDecision{
		{
			Ticket: 101, Origin: StageImplementation,
			Decision:  `Qué devuelve "Run" sin issue: ¿un error?`,
			Chosen:    "un error  -->  ErrNoIssue",
			Discarded: "devolver cero y seguir",
			Reason:    `el spec dice: "frena" <!-- nota -->`,
		},
		{Ticket: 101, Origin: StageImplementation, Decision: "el nombre", Chosen: "Foo", Discarded: "Bar", Reason: "es más corto"},
		{Ticket: ledgerRun, Origin: StageReview, Decision: "el log", Chosen: "slog", Discarded: "log", Reason: "es el estándar"},
	}, l.Decisions, "the oldest first, each with its ticket and its origin")
	require.False(t, l.Unrecorded)

	trailers := ledgerGit(t, dir, "log", "-1", "--format=%(trailers:key="+trailerDecision+",valueonly)", "HEAD~2")
	require.Len(t, strings.Split(trailers, "\n"), 2, "one line per decision:\n%s", trailers)
	require.Equal(t, "2", ledgerGit(t, dir, "log", "-1", "--format=%(trailers:key="+trailerDecisionCount+",valueonly)", "HEAD~2"))
	require.Equal(t, "0", ledgerGit(t, dir, "log", "-1", "--format=%(trailers:key="+trailerDecisionCount+",valueonly)", "HEAD~1"),
		"a commit without decisions carries the record, empty")
}

func TestLedger_ACommitOfAPreviousDriverIsUnrecorded(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	humanCommit(t, dir, "Refs #101: de otro Run\n\nFactory-Run: 7")
	recordEntry(t, dir, ledgerEntry{ref: 101, subject: "Ticket a"})

	require.False(t, readLedger(t, dir).Unrecorded, "a commit of another Run does not count")

	humanCommit(t, dir, "Refs #42: de un Driver anterior\n\nFactory-Run: 42")

	l := readLedger(t, dir)
	require.True(t, l.Unrecorded, "a commit of the Driver without the record")
	require.Empty(t, l.Decisions)
}

func TestLedger_HeadOnTheBaseIsEmpty(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	recordEntry(t, dir, ledgerEntry{ref: ledgerRun, subject: "El issue"})

	// A base that does not exist: without the rule, git log of it fails.
	l, err := ReadLedger(t.Context(), dir, "origin/no-existe", ledgerRun, "origin/no-existe")

	require.NoError(t, err)
	require.Equal(t, Ledger{}, l)
}

func TestLedger_ReadsOnlyTheCommitsAfterTheBase(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	recordEntry(t, dir, ledgerEntry{ref: ledgerRun, subject: "El issue"})
	ledgerGit(t, dir, "update-ref", "refs/remotes/"+ledgerBase, "HEAD")
	recordEntry(t, dir, ledgerEntry{ref: 101, subject: "Ticket a"})

	l := readLedger(t, dir)

	require.False(t, l.Implemented, "the implementation is on the base")
	require.Contains(t, l.Commits, 101)
}

func TestLedger_WithoutTheBaseRefItReadsAllOfHead(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)
	recordEntry(t, dir, ledgerEntry{ref: ledgerRun, subject: "El issue"})

	l, err := ReadLedger(t.Context(), dir, "origin/no-existe", ledgerRun, "HEAD")

	require.NoError(t, err)
	require.True(t, l.Implemented)
}

func TestLedger_AnUnreadableHeadIsAnError(t *testing.T) {
	t.Parallel()
	dir := newLedgerRepo(t)

	_, err := ReadLedger(t.Context(), dir, ledgerBase, ledgerRun, "refs/heads/no-existe")

	require.Error(t, err)
}
