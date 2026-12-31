package dashboard_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// fakeGitHub is a GitHub in memory for the tests of the Dashboard.
type fakeGitHub struct {
	mu sync.Mutex
	// labels are the open issues of every label.
	labels map[string][]int
	// prs are the pull requests of every pair head→base.
	prs map[[2]string]dashboard.PullRequest
	// issues are the issues of the repository, by number.
	issues map[int]driver.Issue
	// subs are the sub-issues of every issue.
	subs map[int][]driver.SubIssue
	// comments are the comments of every issue, in order.
	comments map[int][]string
	// err, if set, is what every call returns.
	err error
	// failing are the errors of the calls that fail one by one: what a call
	// of a method for an issue returns while err is not set.
	failing map[call]error
	// hold, if set, makes every call wait until it is closed or the context
	// of the call ends: a GitHub that does not answer.
	hold chan struct{}
	// inFlight are the calls going on; mostInFlight, the most at once.
	inFlight, mostInFlight int
	// calls counts the calls of OpenIssuesWithLabel, one per refresh and
	// label.
	calls int
	// config is the config the Dashboard built it with.
	config driver.GitHubConfig
}

func newFakeGitHub() *fakeGitHub {
	return &fakeGitHub{
		labels:   map[string][]int{},
		prs:      map[[2]string]dashboard.PullRequest{},
		issues:   map[int]driver.Issue{},
		subs:     map[int][]driver.SubIssue{},
		comments: map[int][]string{},
		failing:  map[call]error{},
	}
}

// call is a call of a method of the fakeGitHub for an issue.
type call struct {
	method string
	issue  int
}

// The methods of the fakeGitHub that can fail for one issue.
const (
	callPullRequest = "PullRequest"
	callSubIssues   = "SubIssues"
)

// failOn makes the calls of method for issue return err, while the rest
// still answers. A nil err makes them answer again.
func (f *fakeGitHub) failOn(method string, issue int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.failing, call{method, issue})
		return
	}
	f.failing[call{method, issue}] = err
}

// errOf is what a call of method for issue returns: the error of every call
// if there is one, else its own. f.mu is held.
func (f *fakeGitHub) errOf(method string, issue int) error {
	if f.err != nil {
		return f.err
	}
	return f.failing[call{method, issue}]
}

// issueOfBranch is the issue of the Run whose branch is head, among the ones
// whose PullRequest fails, or 0 if there is none. f.mu is held.
func (f *fakeGitHub) issueOfBranch(head string) int {
	for c := range f.failing {
		if c.method == callPullRequest && workspace.RunBranch(c.issue) == head {
			return c.issue
		}
	}
	return 0
}

// enter starts a call: it waits while the GitHub does not answer. Every call
// to enter has its call to leave.
func (f *fakeGitHub) enter(ctx context.Context) error {
	f.mu.Lock()
	f.inFlight++
	f.mostInFlight = max(f.mostInFlight, f.inFlight)
	hold := f.hold
	f.mu.Unlock()
	if hold == nil {
		return nil
	}
	select {
	case <-hold:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// leave ends a call.
func (f *fakeGitHub) leave() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inFlight--
}

// hang makes the GitHub stop answering until answer.
func (f *fakeGitHub) hang() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hold = make(chan struct{})
}

// answer makes the GitHub answer again, the calls that wait included.
func (f *fakeGitHub) answer() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hold != nil {
		close(f.hold)
		f.hold = nil
	}
}

// mostAtOnce is the most calls that went on at once.
func (f *fakeGitHub) mostAtOnce() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mostInFlight
}

func (f *fakeGitHub) FindComment(ctx context.Context, issue int, marker string) (string, bool, error) {
	err := f.enter(ctx)
	defer f.leave()
	if err != nil {
		return "", false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", false, f.err
	}
	for _, c := range f.comments[issue] {
		if strings.Contains(c, marker) {
			return c, true, nil
		}
	}
	return "", false, nil
}

// comment adds a comment to issue.
func (f *fakeGitHub) comment(issue int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.comments[issue] = append(f.comments[issue], body)
}

// adapter is the function the Dashboard builds its GitHub with.
func (f *fakeGitHub) adapter(cfg driver.GitHubConfig) dashboard.GitHub {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.config = cfg
	return f
}

func (f *fakeGitHub) OpenIssuesWithLabel(ctx context.Context, label string) ([]int, error) {
	err := f.enter(ctx)
	defer f.leave()
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.labels[label], nil
}

func (f *fakeGitHub) PullRequest(ctx context.Context, head, base string) (dashboard.PullRequest, bool, error) {
	err := f.enter(ctx)
	defer f.leave()
	if err != nil {
		return dashboard.PullRequest{}, false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.errOf(callPullRequest, f.issueOfBranch(head)); err != nil {
		return dashboard.PullRequest{}, false, err
	}
	pr, ok := f.prs[[2]string{head, base}]
	return pr, ok, nil
}

func (f *fakeGitHub) Issue(ctx context.Context, number int) (driver.Issue, error) {
	err := f.enter(ctx)
	defer f.leave()
	if err != nil {
		return driver.Issue{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return driver.Issue{}, f.err
	}
	is, ok := f.issues[number]
	if !ok {
		return driver.Issue{}, fmt.Errorf("issue #%d: %w", number, driver.ErrNotFound)
	}
	return is, nil
}

func (f *fakeGitHub) SubIssues(ctx context.Context, issue int) ([]driver.SubIssue, error) {
	err := f.enter(ctx)
	defer f.leave()
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.errOf(callSubIssues, issue); err != nil {
		return nil, err
	}
	return f.subs[issue], nil
}

// issue sets an issue of GitHub.
func (f *fakeGitHub) issue(is driver.Issue) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if is.State == "" {
		is.State = driver.StateOpen
	}
	f.issues[is.Number] = is
}

// subIssues sets the sub-issues of issue, in order, and sets every one of
// them as an issue too.
func (f *fakeGitHub) subIssues(issue int, subs ...driver.SubIssue) {
	for i, s := range subs {
		if s.State == "" {
			subs[i].State = driver.StateOpen
		}
		f.issue(driver.Issue{Number: s.Number, Body: s.Body, Labels: s.Labels, State: subs[i].State})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subs[issue] = subs
}

func (f *fakeGitHub) label(name string, issues ...int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labels[name] = issues
}

func (f *fakeGitHub) pullRequest(head, base string, pr dashboard.PullRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prs[[2]string{head, base}] = pr
}

func (f *fakeGitHub) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeGitHub) recover() {
	f.fail(nil)
}

func (f *fakeGitHub) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeGitHub) builtWith() driver.GitHubConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.config
}

var errGitHubDown = errors.New("gh: no hay conexión")

// sub is a sub-issue of the Run of issue 42 published by the Driver.
func sub(number int, id string, labels []string, blockedBy ...int) driver.SubIssue {
	return driver.SubIssue{
		Number:    number,
		Body:      "el ticket\n\n<!-- factory:ticket 42/" + id + " -->",
		Labels:    labels,
		BlockedBy: blockedBy,
	}
}

var ready = []string{"ready-for-agent"}

// validConfig is a factory.json the Driver accepts, for acme/app with base
// branch trunk.
const validConfig = `{
  "github": {"executable": "gh", "repo": "acme/app", "base_branch": "trunk"},
  "runtimes": {"claude": {"executable": "claude"}},
  "roles": {
    "implementer": {"claude": {"model": "m", "effort": "medium", "timeout": "60m"}},
    "reviewer": {"claude": {"model": "m", "effort": "high", "timeout": "45m"}},
    "pr_writer": {"claude": {"model": "m", "effort": "medium", "timeout": "15m"}}
  },
  "gate": {"failure_log_lines": 80}
}`

// writeConfig writes content as the factory.json of the checkout.
func writeConfig(t *testing.T, checkout, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(checkout, "factory.json"), []byte(content), 0o600))
}
