package dashboard

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// GitHub is what the Dashboard reads from GitHub. It only reads: the Dashboard
// never writes in GitHub.
type GitHub interface {
	// OpenIssuesWithLabel returns the numbers of the open issues that have
	// label.
	OpenIssuesWithLabel(ctx context.Context, label string) ([]int, error)
	// PullRequest returns the most recent pull request from this repository
	// whose head is head and whose base is base, in any state, ignoring pull
	// requests from forks, and whether there is one.
	PullRequest(ctx context.Context, head, base string) (PullRequest, bool, error)
	// Issue reads an issue: title, body, labels and state.
	Issue(ctx context.Context, number int) (driver.Issue, error)
	// SubIssues reads the sub-issues of an issue, open and closed, with their
	// dependencies, in the order GitHub lists them.
	SubIssues(ctx context.Context, issue int) ([]driver.SubIssue, error)
	// FindComment returns the body of the first comment of issue that has
	// marker, as driver.Comment.HasMarker says, and whether there is one.
	FindComment(ctx context.Context, issue int, marker string) (string, bool, error)
}

// PullRequest is a pull request as the Dashboard reads it.
type PullRequest struct {
	URL string
	// State is PullRequestOpen, PullRequestMerged or PullRequestClosed.
	State string
	Draft bool
}

// The states of a pull request.
const (
	PullRequestOpen   = "open"
	PullRequestMerged = "merged"
	PullRequestClosed = "closed"
)

// NewGitHub builds the GitHub of the repository of factory.json.
type NewGitHub func(cfg driver.GitHubConfig) GitHub

// The labels of GitHub the Driver works with: an issue with one of them is of
// the factory even if no Run has a folder for it yet.
const (
	readyLabel     = "ready-for-agent"
	needsInfoLabel = "needs-info"
)

// configFile is the config of the Driver, at the root of the checkout. The
// Dashboard reads the repo and the base branch from it, as the Driver and
// factory-doctor do.
const configFile = "factory.json"

// githubInterval is how often the Dashboard asks GitHub, unless the
// HumanEngineer forces it with the button.
const githubInterval = time.Minute

// githubTimeout bounds one query to GitHub, so a gh that hangs does not hang
// the page.
const githubTimeout = 30 * time.Second

// githubData is what the Dashboard last read from GitHub.
type githubData struct {
	needsInfo []int
	ready     []int
	// prs are the pull requests of the Runs, by issue.
	prs map[int]PullRequest
	// asking are the issues of the Runs with a Breakdown that have an open
	// ticket in needs-info.
	asking map[int]bool
	// tickets are the sub-issues of the Runs with a Breakdown: they show in
	// the detail of their issue, not in rows of their own.
	tickets map[int]bool
	// titles are the titles of the issues, by number; one it could not read
	// is missing.
	titles map[int]string
}

// addTickets adds to d the sub-issues subs of issue.
func (d *githubData) addTickets(issue int, subs []driver.SubIssue) {
	for _, s := range subs {
		d.tickets[s.Number] = true
		if s.State != driver.StateClosed && slices.Contains(s.Labels, needsInfoLabel) {
			d.asking[issue] = true
		}
	}
}

func newGitHubData() *githubData {
	return &githubData{prs: map[int]PullRequest{}, asking: map[int]bool{}, tickets: map[int]bool{}, titles: map[int]string{}}
}

// githubParallel bounds the calls to GitHub of one query that go at the same
// time.
const githubParallel = 4

// GitHubStatus is what the page says about GitHub.
type GitHubStatus struct {
	// ConfigErr is why factory.json cannot be used; empty if it can.
	ConfigErr string
	// Err is why the last query to GitHub failed; empty if it did not.
	Err string
	// Fetched is the time of the last data of GitHub; zero if there is none.
	Fetched time.Time
	// Asking says that a query to GitHub is going on.
	Asking bool
}

// background runs the goroutines of a Handler until close, which stops them
// and waits for them.
type background struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// mu guards closed, so no goroutine starts once close began.
	mu     sync.Mutex
	closed bool
}

func newBackground() *background {
	ctx, cancel := context.WithCancel(context.Background())
	return &background{ctx: ctx, cancel: cancel}
}

// start runs f in a goroutine, with a context that ends on close. It is false,
// and does not run f, once close began.
func (b *background) start(f func(ctx context.Context)) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	b.wg.Go(func() { f(b.ctx) })
	return true
}

// close ends the context of the goroutines and waits for them to return.
func (b *background) close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	b.cancel()
	b.wg.Wait()
}

// githubView keeps the last data of GitHub of one kind, T. From the first
// request that reads it, a goroutine of its own asks GitHub with fetch once a
// minute, and right away when a request forces it. A request never waits for
// GitHub unless it forces the query.
type githubView[T any] struct {
	checkout  string
	newGitHub NewGitHub
	fetch     fetcher[T]
	bg        *background
	// changed is called after a query that changes what the page shows: the
	// data or the error of GitHub.
	changed func()
	// force asks the goroutine of the view for a query: it closes the
	// channel it receives once the query ends.
	force chan chan struct{}

	// mu guards the fields below.
	mu sync.Mutex
	// started says that the goroutine of the view runs.
	started bool
	// asking says that a query to GitHub is going on, or about to start.
	asking bool
	data   T
	status GitHubStatus
}

// fetcher reads from gh, the GitHub of the repository of cfg, the data of a
// githubView.
type fetcher[T any] func(ctx context.Context, gh GitHub, cfg driver.GitHubConfig) (T, error)

func newGitHubView[T any](checkout string, newGitHub NewGitHub, bg *background, fetch fetcher[T], changed func()) *githubView[T] {
	return &githubView[T]{checkout: checkout, newGitHub: newGitHub, fetch: fetch, bg: bg, changed: changed, force: make(chan chan struct{})}
}

// read returns the last data of GitHub, without waiting for it. The first
// read with a valid factory.json starts the goroutine of the view. If force,
// it asks that goroutine for a query and waits for its answer.
func (v *githubView[T]) read(ctx context.Context, force bool) (T, GitHubStatus) {
	v.mu.Lock()
	if !v.started {
		if _, ok := v.config(); ok {
			v.started = v.bg.start(v.run)
			v.asking = v.started
		}
	}
	started := v.started
	data, status := v.data, v.statusLocked()
	v.mu.Unlock()
	if !force || !started {
		return data, status
	}
	done := make(chan struct{})
	select {
	case v.force <- done:
	case <-ctx.Done():
		return v.last()
	case <-v.bg.ctx.Done():
		return v.last()
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
	return v.last()
}

// run asks GitHub right away, then once a minute and on every query forced,
// until ctx ends. A forced query starts the minute again.
func (v *githubView[T]) run(ctx context.Context) {
	ticker := time.NewTicker(githubInterval)
	defer ticker.Stop()
	v.refresh(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			v.refresh(ctx)
		case done := <-v.force:
			v.refresh(ctx)
			ticker.Reset(githubInterval)
			close(done)
		}
	}
}

// config is the config of GitHub of factory.json. Without a valid one it
// forgets what it had, as it no longer knows which repository it is, and
// it is false. v.mu is held.
func (v *githubView[T]) config() (driver.GitHubConfig, bool) {
	cfg, err := driver.LoadConfig(filepath.Join(v.checkout, configFile))
	if err != nil {
		var zero T
		v.data, v.status = zero, GitHubStatus{ConfigErr: err.Error()}
		return driver.GitHubConfig{}, false
	}
	v.status.ConfigErr = ""
	return cfg.GitHub, true
}

// last returns the last data of GitHub and what the page says about it.
func (v *githubView[T]) last() (T, GitHubStatus) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.data, v.statusLocked()
}

// statusLocked is what the page says about GitHub. v.mu is held.
func (v *githubView[T]) statusLocked() GitHubStatus {
	s := v.status
	s.Asking = v.asking
	return s
}

// refresh asks GitHub, the repository of factory.json, keeping the last data
// if it fails. If the data or the error changed, it calls changed.
func (v *githubView[T]) refresh(ctx context.Context) {
	v.mu.Lock()
	cfg, ok := v.config()
	v.asking = ok
	v.mu.Unlock()
	if !ok {
		return
	}
	now := time.Now()
	ctx, cancel := context.WithTimeout(ctx, githubTimeout)
	defer cancel()
	data, err := v.fetch(ctx, v.newGitHub(cfg), cfg)
	if v.store(data, err, now) && v.changed != nil {
		v.changed()
	}
}

// store keeps what a query to GitHub at now answered: data, or err if it
// failed, keeping the last data. It says whether the data or the error
// changed.
func (v *githubView[T]) store(data T, err error, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.asking = false
	before := v.status.Err
	if err != nil {
		v.status.Err = err.Error()
		return v.status.Err != before
	}
	changed := before != "" || v.status.Fetched.IsZero() || !reflect.DeepEqual(v.data, data)
	v.data, v.status.Err, v.status.Fetched = data, "", now
	return changed
}

// parallel runs every task, at most githubParallel at a time. The first one
// that fails cancels the context of the others, and its error is the one
// parallel returns. A task that would start once ctx ended does not run, and
// gives the error of ctx.
func parallel(ctx context.Context, tasks ...func(context.Context) error) error {
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(githubParallel)
	for _, task := range tasks {
		g.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return task(ctx)
		})
	}
	return g.Wait()
}

// titleCache keeps the titles of the issues, which almost never change, so
// every issue is asked for its title once. Only the goroutine of the view of
// the list uses it.
type titleCache map[int]string

// fill asks gh for the titles of issues it does not have, and returns the
// ones of issues. A title is only for show: one that fails is asked for again
// in the next query and does not fail this one.
func (c titleCache) fill(ctx context.Context, gh GitHub, issues []int) map[int]string {
	var missing []int
	for _, n := range issues {
		if _, ok := c[n]; !ok && !slices.Contains(missing, n) {
			missing = append(missing, n)
		}
	}
	found := make([]string, len(missing))
	tasks := make([]func(context.Context) error, len(missing))
	for i, n := range missing {
		tasks[i] = func(ctx context.Context) error {
			if is, err := gh.Issue(ctx, n); err == nil {
				found[i] = is.Title
			}
			return nil
		}
	}
	_ = parallel(ctx, tasks...) // the tasks never fail; a query out of time leaves titles missing
	for i, n := range missing {
		if found[i] != "" {
			c[n] = found[i]
		}
	}
	out := make(map[int]string, len(issues))
	for _, n := range issues {
		if t, ok := c[n]; ok {
			out[n] = t
		}
	}
	return out
}

// fetch reads from gh the issues with the labels of the factory, and the pull
// request and the sub-issues of the Run of every issue of runs, and the titles
// of all of them that titles lacks.
func fetch(ctx context.Context, gh GitHub, base string, runs []Run, titles titleCache) (*githubData, error) {
	var needsInfo, ready []int
	prs := make([]PullRequest, len(runs))
	hasPR := make([]bool, len(runs))
	subs := make([][]driver.SubIssue, len(runs))
	tasks := make([]func(context.Context) error, 0, 2+2*len(runs))
	tasks = append(tasks,
		func(ctx context.Context) (err error) {
			needsInfo, err = gh.OpenIssuesWithLabel(ctx, needsInfoLabel)
			return err
		},
		func(ctx context.Context) (err error) {
			ready, err = gh.OpenIssuesWithLabel(ctx, readyLabel)
			return err
		},
	)
	for i, r := range runs {
		tasks = append(tasks,
			func(ctx context.Context) (err error) {
				prs[i], hasPR[i], err = gh.PullRequest(ctx, workspace.RunBranch(r.Issue), base)
				return err
			},
			func(ctx context.Context) (err error) {
				subs[i], err = gh.SubIssues(ctx, r.Issue)
				return err
			},
		)
	}
	if err := parallel(ctx, tasks...); err != nil {
		return nil, err
	}
	data := newGitHubData()
	data.needsInfo, data.ready = needsInfo, ready
	for i, r := range runs {
		if hasPR[i] {
			data.prs[r.Issue] = prs[i]
		}
		data.addTickets(r.Issue, subs[i])
	}
	issues := slices.Concat(needsInfo, ready)
	for _, r := range runs {
		issues = append(issues, r.Issue)
	}
	data.titles = titles.fill(ctx, gh, issues)
	return data, nil
}

// withGitHub adds what GitHub says to the Runs of .factory/: the issues with
// the labels of the factory without folder, except the tickets of a Run with
// a Breakdown, which show in its detail, and the statuses only GitHub knows.
// The result is in order of urgency.
func withGitHub(runs []Run, data *githubData) []Run {
	if data == nil {
		return runs
	}
	known := make(map[int]bool, len(runs)+len(data.tickets))
	for n := range data.tickets {
		known[n] = true
	}
	out := make([]Run, 0, len(runs)+len(data.needsInfo)+len(data.ready))
	for _, r := range runs {
		known[r.Issue] = true
		r.Status = statusWithGitHub(r, data)
		others := make([]Run, len(r.Others))
		for i, o := range r.Others {
			o.Status = statusWithGitHub(o, data)
			others[i] = o
		}
		r.Others = others
		out = append(out, r)
	}
	for _, issue := range data.needsInfo {
		if !known[issue] {
			known[issue] = true
			out = append(out, Run{Issue: issue, Status: StatusNeedsInfo})
		}
	}
	for _, issue := range data.ready {
		if !known[issue] {
			known[issue] = true
			out = append(out, Run{Issue: issue, Status: StatusReady})
		}
	}
	for i := range out {
		out[i].Title = data.titles[out[i].Issue]
		out[i].PR = data.prs[out[i].Issue].URL
	}
	sortRuns(out)
	return out
}

// statusWithGitHub is the status of a Run of .factory/ once GitHub is known.
// A running Driver wins over everything; then a merged pull request and an
// issue that needs an answer, itself or one of the tickets of its Breakdown.
// What the log says of the last start wins over
// the rest of GitHub, which only fills what the log does not know.
func statusWithGitHub(r Run, data *githubData) Status {
	pr, hasPR := data.prs[r.Issue]
	switch {
	case r.Status == StatusRunning:
		return StatusRunning
	case hasPR && pr.State == PullRequestMerged:
		return StatusMerged
	case slices.Contains(data.needsInfo, r.Issue), data.asking[r.Issue]:
		return StatusNeedsInfo
	case r.Status != StatusUnknown:
		return r.Status
	case hasPR && pr.State == PullRequestOpen && !pr.Draft:
		return StatusPRReady
	case slices.Contains(data.ready, r.Issue):
		return StatusReady
	default:
		return r.Status
	}
}
