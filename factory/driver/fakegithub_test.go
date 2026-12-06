package driver_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/godoylucase/event-handlers/factory/driver"
)

// fakeGitHub is the in-memory GitHub of the tests: issues with labels,
// sub-issues, state, dependencies and comments, and pull requests. Every
// write is recorded in writes, so a test can verify that nothing was
// published.
type fakeGitHub struct {
	authErr   error
	upsertErr error
	// createErr and dependencyErr, if set, make CreateSubIssue and
	// AddDependency fail, to cut a publication half way.
	createErr     error
	dependencyErr error

	mu        sync.Mutex
	issues    map[int]*fakeIssue
	prs       []*driver.PullRequest
	writes    []string
	nextPRID  int
	nextIssue int
}

type fakeIssue struct {
	issue    driver.Issue
	comments []string
	// parent is the issue this one is a sub-issue of; 0 if none.
	parent    int
	state     string
	blockedBy []int
}

func newFakeGitHub() *fakeGitHub {
	return &fakeGitHub{issues: map[int]*fakeIssue{}, nextPRID: 1000, nextIssue: 100}
}

// addIssue stores issue, replacing any issue with the same number.
func (g *fakeGitHub) addIssue(issue driver.Issue) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.issues[issue.Number] = &fakeIssue{issue: issue, state: driver.StateOpen}
}

// addSubIssue stores sub as a sub-issue of the issue of the Run, as someone
// outside the Driver did.
func (g *fakeGitHub) addSubIssue(sub driver.SubIssue) {
	const parent = issueNumber
	g.mu.Lock()
	defer g.mu.Unlock()
	state := sub.State
	if state == "" {
		state = driver.StateOpen
	}
	g.issues[sub.Number] = &fakeIssue{
		issue:     driver.Issue{Number: sub.Number, Body: sub.Body, Labels: slices.Clone(sub.Labels)},
		parent:    parent,
		state:     state,
		blockedBy: slices.Clone(sub.BlockedBy),
	}
}

// editSubIssue changes a sub-issue as a person would on GitHub.
func (g *fakeGitHub) editSubIssue(number int, edit func(is *fakeIssue)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	edit(g.issues[number])
}

// deleteIssue deletes an issue, as a person would on GitHub.
func (g *fakeGitHub) deleteIssue(number int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.issues, number)
	for _, is := range g.issues {
		is.blockedBy = slices.DeleteFunc(is.blockedBy, func(n int) bool { return n == number })
	}
}

// title returns the title of an issue.
func (g *fakeGitHub) title(number int) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.issues[number].issue.Title
}

// published returns every write the Driver made, in order.
func (g *fakeGitHub) published() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.writes)
}

// comments returns the comments of the issue of the Run, in order.
func (g *fakeGitHub) comments() []string {
	return g.commentsOf(issueNumber)
}

// commentsOf returns the comments of the issue number, in order.
func (g *fakeGitHub) commentsOf(number int) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	is, ok := g.issues[number]
	if !ok {
		return nil
	}
	return slices.Clone(is.comments)
}

func (g *fakeGitHub) record(format string, args ...any) {
	g.writes = append(g.writes, fmt.Sprintf(format, args...))
}

func (g *fakeGitHub) issue(number int) (*fakeIssue, error) {
	is, ok := g.issues[number]
	if !ok {
		return nil, fmt.Errorf("issue #%d: %w", number, driver.ErrNotFound)
	}
	return is, nil
}

func (g *fakeGitHub) CheckAuth(context.Context) error {
	return g.authErr
}

func (g *fakeGitHub) Issue(_ context.Context, number int) (driver.Issue, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	is, err := g.issue(number)
	if err != nil {
		return driver.Issue{}, err
	}
	out := is.issue
	out.Labels = slices.Clone(out.Labels)
	out.State = is.state
	return out, nil
}

func (g *fakeGitHub) SubIssues(_ context.Context, issue int) ([]driver.SubIssue, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, err := g.issue(issue); err != nil {
		return nil, err
	}
	var out []driver.SubIssue
	for _, is := range g.issues {
		if is.parent != issue {
			continue
		}
		out = append(out, driver.SubIssue{
			Number:    is.issue.Number,
			Body:      is.issue.Body,
			Labels:    slices.Clone(is.issue.Labels),
			State:     is.state,
			BlockedBy: slices.Clone(is.blockedBy),
		})
	}
	slices.SortFunc(out, func(a, b driver.SubIssue) int { return a.Number - b.Number })
	return out, nil
}

func (g *fakeGitHub) CreateSubIssue(_ context.Context, parent int, issue driver.NewIssue) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.createErr != nil {
		return 0, g.createErr
	}
	if _, err := g.issue(parent); err != nil {
		return 0, err
	}
	g.nextIssue++
	n := g.nextIssue
	g.issues[n] = &fakeIssue{
		issue:  driver.Issue{Number: n, Title: issue.Title, Body: issue.Body, Labels: slices.Clone(issue.Labels)},
		parent: parent,
		state:  driver.StateOpen,
	}
	g.record("create sub-issue #%d of #%d", n, parent)
	return n, nil
}

func (g *fakeGitHub) AddDependency(_ context.Context, issue, blocker int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.dependencyErr != nil {
		return g.dependencyErr
	}
	is, err := g.issue(issue)
	if err != nil {
		return err
	}
	if _, err := g.issue(blocker); err != nil {
		return err
	}
	if slices.Contains(is.blockedBy, blocker) {
		// GitHub answers a dependency that already exists with an error.
		return fmt.Errorf("#%d is already blocked by #%d", issue, blocker)
	}
	is.blockedBy = append(is.blockedBy, blocker)
	g.record("dependency #%d blocked by #%d", issue, blocker)
	return nil
}

func (g *fakeGitHub) Comment(_ context.Context, issue int, body string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	is, err := g.issue(issue)
	if err != nil {
		return err
	}
	is.comments = append(is.comments, body)
	g.record("comment #%d", issue)
	return nil
}

func (g *fakeGitHub) EditLabels(_ context.Context, issue int, add, remove []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	is, err := g.issue(issue)
	if err != nil {
		return err
	}
	labels := slices.DeleteFunc(is.issue.Labels, func(l string) bool { return slices.Contains(remove, l) })
	for _, l := range add {
		if !slices.Contains(labels, l) {
			labels = append(labels, l)
		}
	}
	is.issue.Labels = labels
	g.record("labels #%d +%v -%v", issue, add, remove)
	return nil
}

func (g *fakeGitHub) FindComment(_ context.Context, issue int, marker string) (string, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	is, err := g.issue(issue)
	if err != nil {
		return "", false, err
	}
	for _, c := range is.comments {
		if strings.Contains(c, marker) {
			return c, true, nil
		}
	}
	return "", false, nil
}

func (g *fakeGitHub) UpsertComment(_ context.Context, issue int, marker, body string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.upsertErr != nil {
		return g.upsertErr
	}
	is, err := g.issue(issue)
	if err != nil {
		return err
	}
	g.record("upsert comment #%d", issue)
	for i, c := range is.comments {
		if strings.Contains(c, marker) {
			is.comments[i] = body
			return nil
		}
	}
	is.comments = append(is.comments, body)
	return nil
}

func (g *fakeGitHub) FindPullRequest(_ context.Context, branch string) (driver.PullRequest, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, pr := range g.prs {
		if pr.Branch == branch {
			return *pr, true, nil
		}
	}
	return driver.PullRequest{}, false, nil
}

func (g *fakeGitHub) CreateDraftPullRequest(_ context.Context, pr driver.NewPullRequest) (driver.PullRequest, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, existing := range g.prs {
		if existing.Branch == pr.Branch {
			return driver.PullRequest{}, errors.New("a pull request for this branch already exists")
		}
	}
	g.nextPRID++
	created := &driver.PullRequest{
		Number: g.nextPRID,
		URL:    fmt.Sprintf("https://github.test/pull/%d", g.nextPRID),
		Branch: pr.Branch,
		Base:   pr.Base,
		Title:  pr.Title,
		Body:   pr.Body,
		Draft:  true,
	}
	g.prs = append(g.prs, created)
	g.record("create draft PR %s", pr.Branch)
	return *created, nil
}

func (g *fakeGitHub) pr(number int) (*driver.PullRequest, error) {
	for _, pr := range g.prs {
		if pr.Number == number {
			return pr, nil
		}
	}
	return nil, fmt.Errorf("pull request #%d: %w", number, driver.ErrNotFound)
}

func (g *fakeGitHub) EditPullRequest(_ context.Context, number int, title, body string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	pr, err := g.pr(number)
	if err != nil {
		return err
	}
	pr.Title, pr.Body = title, body
	g.record("edit PR #%d", number)
	return nil
}

func (g *fakeGitHub) MarkReady(_ context.Context, number int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	pr, err := g.pr(number)
	if err != nil {
		return err
	}
	pr.Draft = false
	g.record("ready PR #%d", number)
	return nil
}
