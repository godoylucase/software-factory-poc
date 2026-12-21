package stats_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/stats"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// fakeGitHub is a GitHub in memory for the tests of the measurement.
type fakeGitHub struct {
	// comments are the comments of the repository, in order.
	comments []stats.Comment
	// commentsErr, if set, is what CommentsWithMarker returns.
	commentsErr error
	// prs are the most recent pull request of every branch.
	prs map[string]stats.PullRequest
	// prErrs are the errors of LastPullRequest by branch.
	prErrs map[string]error
	// issues are the states of the issues, by number; an issue that is not
	// here is open.
	issues map[int]string
	// commits are the commits of every pull request, by number.
	commits map[int][]stats.Commit
	// commitErrs are the errors of PullRequestCommits by number.
	commitErrs map[int]error
	// calls counts every call.
	calls int
	t     *testing.T
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	return &fakeGitHub{
		t:   t,
		prs: map[string]stats.PullRequest{}, prErrs: map[string]error{}, issues: map[int]string{},
		commits: map[int][]stats.Commit{}, commitErrs: map[int]error{},
	}
}

func (f *fakeGitHub) PullRequestCommits(_ context.Context, number int) ([]stats.Commit, error) {
	f.calls++
	if err := f.commitErrs[number]; err != nil {
		return nil, err
	}
	return f.commits[number], nil
}

func (f *fakeGitHub) CommentsWithMarker(_ context.Context, marker string) ([]stats.Comment, error) {
	f.calls++
	if f.commentsErr != nil {
		return nil, f.commentsErr
	}
	var out []stats.Comment
	for _, c := range f.comments {
		if strings.Contains(c.Body, marker) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeGitHub) LastPullRequest(_ context.Context, branch string) (stats.PullRequest, bool, error) {
	f.calls++
	if err := f.prErrs[branch]; err != nil {
		return stats.PullRequest{}, false, err
	}
	pr, ok := f.prs[branch]
	return pr, ok, nil
}

func (f *fakeGitHub) Issue(_ context.Context, number int) (driver.Issue, error) {
	f.calls++
	state, ok := f.issues[number]
	if !ok {
		state = driver.StateOpen
	}
	return driver.Issue{Number: number, State: state}, nil
}

// run adds the Run of issue: its Run Summary comment, with s, and its pull
// request, if pr is not zero.
func (f *fakeGitHub) run(issue int, s driver.RunSummary, pr stats.PullRequest) {
	f.runBody(issue, f.comment(s), pr)
}

// runBody adds the Run of issue: its Run Summary comment, with body, and its
// pull request, if pr is not zero.
func (f *fakeGitHub) runBody(issue int, body string, pr stats.PullRequest) {
	f.comments = append(f.comments, stats.Comment{
		ID: int64(1000 + len(f.comments)), Issue: issue, Body: body, UpdatedAt: "2026-12-01T10:00:00Z",
	})
	if pr.Number != 0 {
		f.prs[workspace.RunBranch(issue)] = pr
	}
}

// edit changes the comments of issue to s, with updatedAt, as when the
// Driver updates its Run Summary.
func (f *fakeGitHub) edit(issue int, s driver.RunSummary, updatedAt string) {
	for i, c := range f.comments {
		if c.Issue == issue {
			f.comments[i].Body = f.comment(s)
			f.comments[i].UpdatedAt = updatedAt
		}
	}
}

// comment is the body of the Run Summary comment with s, as the Driver
// writes it.
func (f *fakeGitHub) comment(s driver.RunSummary) string {
	f.t.Helper()
	body, err := s.Comment()
	require.NoError(f.t, err)
	return body
}

var errGitHubDown = errors.New("gh: no hay conexión")

// summary is a Run Summary started at startedAt, with resumes Resumes and the
// exits of causes.
func summary(startedAt time.Time, resumes int, causes ...driver.ExitCause) driver.RunSummary {
	exits := make([]driver.RunExit, 0, len(causes))
	for _, c := range causes {
		exits = append(exits, driver.RunExit{Stage: driver.StageImplementation, Cause: c})
	}
	return driver.RunSummary{Mode: "direct", Issue: 1, StartedAt: startedAt, Resumes: resumes, Exits: exits}
}

// tokens is a row of tokens of a Run Summary: a nil count is null.
func tokens(role driver.Role, runtime driver.RuntimeName, model string, uncached, cacheWrite, cacheRead, output *int) driver.RunTokens {
	return driver.RunTokens{
		Role: role, Runtime: runtime, Model: model,
		TokenCounts: driver.TokenCounts{UncachedInput: uncached, CacheWrite: cacheWrite, CacheRead: cacheRead, Output: output},
	}
}

// oldSummary is the body of the Run Summary comment of a Driver before the
// split of the input, with one row with the whole input in input. The current
// Driver cannot write it, so it is written by hand, as the Driver's own tests
// do.
func oldSummary() string {
	return driver.SummaryMarker + "\n```json\n" +
		`{"mode":"direct","issue":1,"started_at":"2026-12-01T10:00:00Z","resumes":0,` +
		`"exits":[{"stage":"pr","cause":"pr_ready"}],` +
		`"tokens":[{"role":"implementer","runtime":"claude","model":"opus","input":5000,"output":70}]}` + "\n```\n"
}

// summaryWithTokens is a Run Summary that started on day, exited with the
// pull request ready and spent rows.
func summaryWithTokens(rows ...driver.RunTokens) driver.RunSummary {
	return driver.RunSummary{
		Mode: "direct", Issue: 1, StartedAt: day,
		Exits:  []driver.RunExit{{Stage: driver.StagePR, Cause: "pr_ready"}},
		Tokens: rows,
	}
}

func merged(number int) stats.PullRequest {
	return stats.PullRequest{Number: number, State: stats.PullRequestMerged}
}

func closed(number int) stats.PullRequest {
	return stats.PullRequest{Number: number, State: stats.PullRequestClosed}
}

func open(number int) stats.PullRequest {
	return stats.PullRequest{Number: number, State: stats.PullRequestOpen}
}

// driverCommit is a commit of the Driver for the Run of issue: it carries
// the trailer Factory-Run.
func driverCommit(sha string, issue int) stats.Commit {
	return stats.Commit{
		SHA: sha, Parents: []string{"0000000000"},
		Message: fmt.Sprintf("Refs #%d: lo hizo el Driver\n\n%s: %d\n", issue, driver.TrailerRun, issue),
	}
}

// ownCommit is a commit without the trailer Factory-Run, with one parent.
func ownCommit(sha, message string) stats.Commit {
	return stats.Commit{SHA: sha, Parents: []string{"0000000000"}, Message: message}
}

// noPR is a Run without pull request.
var noPR = stats.PullRequest{}

var day = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
