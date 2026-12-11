package workspace_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// The checkout and the issue of the layout table: the issue of a Direct Run,
// and 101 a ticket of its Breakdown.
const (
	checkout = "/repo"
	issue    = 42
	ticket   = 101
)

// TestLayout pins every path and name of what a Run leaves on disk and in
// git to its literal value: the rest of the tests ask the package for them,
// so this table is the one that catches a change of the layout.
func TestLayout(t *testing.T) {
	t.Parallel()
	ws := workspace.ForIssue(checkout, issue)
	issueDir := "/repo/.factory/issue-42"
	resume := issueDir + "/attempts/resume-2"
	tests := map[string]struct {
		got, want string
	}{
		"the root of the audit":            {workspace.Root(checkout), "/repo/.factory"},
		"the folder of the issue":          {ws.Dir(), issueDir},
		"the log":                          {ws.Log(), issueDir + "/driver.log"},
		"the lock":                         {ws.Lock(), issueDir + "/driver.lock"},
		"the local Breakdown":              {ws.Tickets(), issueDir + "/tickets.json"},
		"the branch of the Run":            {ws.Branch(), "factory/issue-42"},
		"the branch of the Run, by number": {workspace.RunBranch(issue), "factory/issue-42"},
		"the branch of a ticket":           {workspace.TicketBranch(ticket), "factory/ticket-101"},
		"the worktree of the Run":          {ws.RunWorktree(), issueDir + "/worktrees/run"},
		"the worktree of the preflight":    {ws.PreflightWorktree(), issueDir + "/worktrees/preflight"},
		"the worktree of a ticket":         {ws.TicketWorktree(ticket), issueDir + "/worktrees/ticket-101"},
		"the Gate of the preflight":        {ws.PreflightGateDir(3), issueDir + "/preflight/3"},
		"the folder of the Resumes":        {ws.AttemptsDir(), issueDir + "/attempts"},
		"the folder of a Resume":           {ws.ResumeDir(2), resume},
		"the first Resume":                 {ws.ResumeDir(0), issueDir + "/attempts/resume-0"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, filepath.FromSlash(tt.want), tt.got)
		})
	}
}

// attemptCase is an Attempt, or a Gate outside one, with the literal name of
// its folder under the folder of its Resume and the one of its Gate.
type attemptCase struct {
	attempt      workspace.Attempt
	folder, gate string
}

// attemptCases are every combination of Attempt the Driver audits, with the
// Stages and the Roles as the Driver logs them.
func attemptCases() map[string]attemptCase {
	impl, integ := string(driver.StageImplementation), string(driver.StageIntegration)
	review, pr := string(driver.StageReview), string(driver.StagePR)
	implementer, reviewer, writer := string(driver.RoleImplementer), string(driver.RoleReviewer), string(driver.RolePRWriter)
	return map[string]attemptCase{
		"the implementation of a Direct Run": {
			workspace.Attempt{Stage: impl, Role: implementer, Ticket: issue, N: 1, Resume: 2},
			"implementation-1", "implementation-1/gate",
		},
		"the implementation of a ticket of a Breakdown": {
			workspace.Attempt{Stage: impl, Role: implementer, Ticket: ticket, N: 2, Resume: 2},
			"ticket-101-2", "ticket-101-2/gate",
		},
		"the integration of a ticket": {
			workspace.Attempt{Stage: integ, Role: implementer, Ticket: ticket, N: 1, Resume: 2},
			"ticket-101-integration-1", "ticket-101-integration-1/gate",
		},
		"the Gate after the merge of a ticket": {
			workspace.Attempt{Stage: integ, Role: implementer, Ticket: ticket, Resume: 2},
			"ticket-101-merge", "ticket-101-merge/gate",
		},
		"the Reviewer": {
			workspace.Attempt{Stage: review, Role: reviewer, Ticket: issue, N: 1, Resume: 2},
			"review-reviewer-1", "review-reviewer-1/gate",
		},
		"the Implementer of the review": {
			workspace.Attempt{Stage: review, Role: implementer, Ticket: issue, N: 3, Resume: 2},
			"review-implementer-3", "review-implementer-3/gate",
		},
		"the PR Writer": {
			workspace.Attempt{Stage: pr, Role: writer, Ticket: issue, N: 1, Resume: 2},
			"pr-pr_writer-1", "pr-pr_writer-1/gate",
		},
		"the final Gate of the PR": {
			workspace.Attempt{Stage: pr, Role: writer, Ticket: issue, Resume: 2},
			"pr", "pr/gate",
		},
	}
}

func TestAttemptLayout(t *testing.T) {
	t.Parallel()
	ws := workspace.ForIssue(checkout, issue)
	resume := filepath.FromSlash("/repo/.factory/issue-42/attempts/resume-2/")
	for name, tt := range attemptCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, resume+filepath.FromSlash(tt.folder), ws.AttemptDir(tt.attempt), "its folder")
			require.Equal(t, resume+filepath.FromSlash(tt.gate), ws.GateDir(tt.attempt), "the folder of its Gate")
		})
	}
}

func TestAttemptOf(t *testing.T) {
	t.Parallel()
	for name, tt := range attemptCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := tt.attempt
			want.Resume = 0
			got, ok := workspace.AttemptOf(tt.folder, issue)
			require.True(t, ok)
			require.Equal(t, want, got, "the Attempt of its folder, without the Resume")
		})
	}
	for _, folder := range []string{
		"", "gate", "implementation", "implementation-", "implementation-x", "ticket-101",
		"ticket-x-1", "ticket-101-merge-1", "review-pr_writer", "review-someone-1", "build-reviewer-1",
		"ticket-0101-merge", "prs",
	} {
		t.Run("rejects "+folder, func(t *testing.T) {
			t.Parallel()
			_, ok := workspace.AttemptOf(folder, issue)
			require.False(t, ok)
		})
	}
}

func TestIssueOf(t *testing.T) {
	t.Parallel()
	n, ok := workspace.IssueOf("issue-12")
	require.True(t, ok)
	require.Equal(t, 12, n)
	_, base := filepath.Split(workspace.ForIssue(checkout, issue).Dir())
	n, ok = workspace.IssueOf(base)
	require.True(t, ok, "the folder of an issue")
	require.Equal(t, issue, n)
	for _, name := range []string{"", "issue-", "issue-0", "issue--1", "issue-012", "issue-12a", "issue-+1", "Issue-12", "ticket-12", "12"} {
		t.Run("rejects "+name, func(t *testing.T) {
			t.Parallel()
			_, ok := workspace.IssueOf(name)
			require.False(t, ok)
		})
	}
}

func TestResumeOf(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{"resume-0": 0, "resume-12": 12} {
		got, ok := workspace.ResumeOf(name)
		require.True(t, ok, name)
		require.Equal(t, want, got, name)
	}
	_, base := filepath.Split(workspace.ForIssue(checkout, issue).ResumeDir(7))
	n, ok := workspace.ResumeOf(base)
	require.True(t, ok, "the folder of a Resume")
	require.Equal(t, 7, n)
	for _, name := range []string{"", "resume-", "resume-01", "resume--1", "resume-+1", "resume-x", "Resume-1", "1"} {
		t.Run("rejects "+name, func(t *testing.T) {
			t.Parallel()
			_, ok := workspace.ResumeOf(name)
			require.False(t, ok)
		})
	}
}

// TestFiles pins the names of the files of an Attempt.
func TestFiles(t *testing.T) {
	t.Parallel()
	require.Equal(t, "brief.md", workspace.BriefFile)
	require.Equal(t, "report.json", workspace.ReportFile)
	require.Equal(t, "tokens.json", workspace.TokensFile)
	require.Equal(t, "events.jsonl", workspace.TranscriptFile)
	require.Equal(t, "gate", workspace.GateFolder)
	require.Equal(t, "driver.log", workspace.LogFile)
	require.Equal(t, "driver.lock", workspace.LockFile)
	require.Equal(t, "tickets.json", workspace.TicketsFile)
}
