package driver_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// fakeGitHub is the in-memory GitHub of the tests: issues with labels,
// sub-issues, state, dependencies and comments, and pull requests with
// comments. Every write is recorded in writes, so a test can verify that
// nothing was published.
type fakeGitHub struct {
	authErr   error
	upsertErr error
	// findingsErr, if set, makes UpsertComment fail only for the comment of
	// the Findings of the Reviewer.
	findingsErr error
	// findingsUpdateErr, if set, makes UpsertComment fail only when it
	// updates a comment of the Findings that already exists: creating it
	// works.
	findingsUpdateErr error
	// findingsReadErr, if set, makes FindComment fail only for the comment
	// of the Findings of the Reviewer.
	findingsReadErr error
	// createErr and dependencyErr, if set, make CreateSubIssue and
	// AddDependency fail, to cut a publication half way.
	createErr     error
	dependencyErr error
	// blockedByErr, if set, makes Issue fail as a GitHub that cannot read the
	// blockers of the issue.
	blockedByErr error
	// commentsErr, if set, makes Comments fail for the issues it has.
	commentsErr map[int]error

	mu     sync.Mutex
	issues map[int]*fakeIssue
	prs    []*driver.PullRequest
	// prComments are the comments of each pull request, by its number.
	prComments map[int][]driver.Comment
	// prCommentWrites are the bodies of every comment written on each pull
	// request, by its number, in order, including the ones later replaced.
	prCommentWrites map[int][]string
	writes          []string
	nextPRID        int
	nextIssue       int
	// authChecks counts the calls to CheckAuth.
	authChecks int
	// commentReads counts the calls to Comments, by issue.
	commentReads map[int]int
	// missingLabels are the labels the repository lacks: HasLabel reports
	// every other label as present.
	missingLabels []string
}

type fakeIssue struct {
	issue    driver.Issue
	comments []driver.Comment
	// parent is the issue this one is a sub-issue of; 0 if none.
	parent    int
	state     string
	blockedBy []int
	// blockedByElsewhere are the blockers from other repos, which the fake
	// does not store as issues.
	blockedByElsewhere []driver.Blocker
}

// fakeRepo is the repo of the issues of the fake: the one of validConfig.
const fakeRepo = "owner/repo"

// fakeLogin is the account of the HumanEngineer, the owner of fakeRepo, which
// is also the one the Driver writes with.
const fakeLogin = "lucia"

func newFakeGitHub() *fakeGitHub {
	return &fakeGitHub{
		issues:          map[int]*fakeIssue{},
		prComments:      map[int][]driver.Comment{},
		prCommentWrites: map[int][]string{},
		commentReads:    map[int]int{},
		nextPRID:        1000,
		nextIssue:       100,
	}
}

// pullRequestComments returns the bodies of the comments of the pull request
// number, in order.
func (g *fakeGitHub) pullRequestComments(number int) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return bodies(g.prComments[number])
}

// pullRequestCommentWrites returns the body of every comment written on the
// pull request number, in order, including the ones later replaced.
func (g *fakeGitHub) pullRequestCommentWrites(number int) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.prCommentWrites[number])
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

// blockIssue makes the issue of the Run blocked by each of blockers, open
// issues it stores if they do not exist, as a person would on GitHub.
func (g *fakeGitHub) blockIssue(blockers ...int) {
	const number = issueNumber
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, b := range blockers {
		if _, ok := g.issues[b]; !ok {
			g.issues[b] = &fakeIssue{issue: driver.Issue{Number: b}, state: driver.StateOpen}
		}
		g.issues[number].blockedBy = append(g.issues[number].blockedBy, b)
	}
}

// blockIssueFrom makes the issue of the Run blocked by the issue number of
// repo, another repo, in state, as a person would on GitHub.
func (g *fakeGitHub) blockIssueFrom(repo string, number int, state string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	is := g.issues[issueNumber]
	is.blockedByElsewhere = append(is.blockedByElsewhere, driver.Blocker{Repo: repo, Number: number, State: state})
}

// closeIssue closes the issue number, as a person would on GitHub.
func (g *fakeGitHub) closeIssue(number int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.issues[number].state = driver.StateClosed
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

// commentsOf returns the bodies of the comments of the issue number, in
// order.
func (g *fakeGitHub) commentsOf(number int) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	is, ok := g.issues[number]
	if !ok {
		return nil
	}
	return bodies(is.comments)
}

// bodies returns the bodies of comments, in order.
func bodies(comments []driver.Comment) []string {
	out := make([]string, 0, len(comments))
	for _, c := range comments {
		out = append(out, c.Body)
	}
	return out
}

// commentAs publishes a comment of author, with association, on the issue
// number, as a person would on GitHub.
func (g *fakeGitHub) commentAs(number int, author, association, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	is := g.issues[number]
	is.comments = append(is.comments, driver.Comment{Author: author, Association: association, Body: body})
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
	g.mu.Lock()
	defer g.mu.Unlock()
	g.authChecks++
	return g.authErr
}

// authChecked returns how many times CheckAuth was called.
func (g *fakeGitHub) authChecked() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.authChecks
}

// HasLabel reports every label as present, except the ones in missingLabels.
func (g *fakeGitHub) HasLabel(_ context.Context, label string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !slices.Contains(g.missingLabels, label), nil
}

func (g *fakeGitHub) Issue(_ context.Context, number int) (driver.Issue, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.blockedByErr != nil {
		return driver.Issue{}, g.blockedByErr
	}
	is, err := g.issue(number)
	if err != nil {
		return driver.Issue{}, err
	}
	out := is.issue
	out.Labels = slices.Clone(out.Labels)
	out.State = is.state
	out.BlockedBy = nil
	for _, b := range is.blockedBy {
		if blocker, ok := g.issues[b]; ok {
			out.BlockedBy = append(out.BlockedBy, driver.Blocker{Repo: fakeRepo, Number: b, State: blocker.state})
		}
	}
	out.BlockedBy = append(out.BlockedBy, is.blockedByElsewhere...)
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
	is.comments = append(is.comments, ownComment(body))
	g.record("comment #%d", issue)
	return nil
}

// ownComment is a comment with body of the account of the HumanEngineer.
func ownComment(body string) driver.Comment {
	return driver.Comment{Author: fakeLogin, Association: driver.AssociationOwner, Body: body}
}

// commentsRead returns how many times Comments was called for issue.
func (g *fakeGitHub) commentsRead(issue int) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.commentReads[issue]
}

func (g *fakeGitHub) Comments(_ context.Context, issue int) ([]driver.Comment, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.commentReads[issue]++
	if err := g.commentsErr[issue]; err != nil {
		return nil, err
	}
	is, err := g.issue(issue)
	if err != nil {
		return nil, err
	}
	return slices.Clone(is.comments), nil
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
	if g.findingsReadErr != nil && strings.Contains(marker, "factory:review-findings") {
		return "", false, g.findingsReadErr
	}
	comments := g.prComments[issue]
	// An issue and a pull request share their numbers on GitHub.
	if _, err := g.pr(issue); err != nil {
		is, err := g.issue(issue)
		if err != nil {
			return "", false, err
		}
		comments = is.comments
	}
	if i := indexOf(comments, marker); i >= 0 {
		return comments[i].Body, true, nil
	}
	return "", false, nil
}

func (g *fakeGitHub) UpsertComment(_ context.Context, issue int, marker, body string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.upsertErr != nil {
		return g.upsertErr
	}
	if strings.Contains(marker, "factory:review-findings") {
		if g.findingsErr != nil {
			return g.findingsErr
		}
		if g.findingsUpdateErr != nil && indexOf(g.prComments[issue], marker) >= 0 {
			return g.findingsUpdateErr
		}
	}
	// An issue and a pull request share their numbers on GitHub.
	if _, err := g.pr(issue); err == nil {
		g.record("upsert comment PR #%d", issue)
		g.prComments[issue] = upsert(g.prComments[issue], marker, body)
		g.prCommentWrites[issue] = append(g.prCommentWrites[issue], body)
		return nil
	}
	is, err := g.issue(issue)
	if err != nil {
		return err
	}
	g.record("upsert comment #%d", issue)
	is.comments = upsert(is.comments, marker, body)
	return nil
}

// indexOf returns the index of the first of comments that contains marker; -1
// if there is none.
func indexOf(comments []driver.Comment, marker string) int {
	return slices.IndexFunc(comments, func(c driver.Comment) bool { return strings.Contains(c.Body, marker) })
}

// upsert replaces with body the one of the first of comments that contains
// marker, or appends a comment with body if there is none.
func upsert(comments []driver.Comment, marker, body string) []driver.Comment {
	if i := indexOf(comments, marker); i >= 0 {
		comments[i].Body = body
		return comments
	}
	return append(comments, ownComment(body))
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
