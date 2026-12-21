package dashboard

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// GitHub is what the Dashboard reads from GitHub. It only reads: the Dashboard
// never writes in GitHub.
type GitHub interface {
	// OpenIssuesWithLabel returns the numbers of the open issues that have
	// label.
	OpenIssuesWithLabel(ctx context.Context, label string) ([]int, error)
	// PullRequest returns the most recent pull request from head to base, in
	// any state, and whether there is one.
	PullRequest(ctx context.Context, head, base string) (PullRequest, bool, error)
	// Issue reads an issue: title, body, labels and state.
	Issue(ctx context.Context, number int) (driver.Issue, error)
	// SubIssues reads the sub-issues of an issue, open and closed, with their
	// dependencies, in the order GitHub lists them.
	SubIssues(ctx context.Context, issue int) ([]driver.SubIssue, error)
	// FindComment returns the body of the first comment of issue that
	// contains marker, and whether there is one.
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
	return &githubData{prs: map[int]PullRequest{}, asking: map[int]bool{}, tickets: map[int]bool{}}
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

// githubView keeps the last data of GitHub of one kind, T, and asks for it
// again in the background once a minute, or right away when forced. A
// request never waits for GitHub unless it forces the query. Its zero value
// is ready to use, once checkout and newGitHub are set.
type githubView[T any] struct {
	checkout  string
	newGitHub NewGitHub

	// queries serializes the queries: a forced one that arrives during
	// another waits for it, and asks again.
	queries sync.Mutex

	// mu guards the fields below.
	mu    sync.Mutex
	asked time.Time
	// pending are the queries started that did not end.
	pending int
	data    T
	status  GitHubStatus
}

// fetcher reads from gh, the GitHub of the repository of cfg, the data of a
// githubView.
type fetcher[T any] func(ctx context.Context, gh GitHub, cfg driver.GitHubConfig) (T, error)

// read returns the last data of GitHub. If it never asked, or a minute went
// by since the last query, it asks with fetch in the background, without
// waiting for the answer, unless a query is already going on. If force, it
// asks and waits for the answer.
func (v *githubView[T]) read(ctx context.Context, force bool, fetch fetcher[T]) (T, GitHubStatus) {
	if force {
		v.mu.Lock()
		cfg, ok := v.config()
		if ok {
			v.asked = time.Now()
			v.pending++
		}
		v.mu.Unlock()
		if ok {
			v.refresh(ctx, cfg, fetch)
		}
		return v.last()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pending == 0 && (v.asked.IsZero() || time.Since(v.asked) >= githubInterval) {
		if cfg, ok := v.config(); ok {
			v.asked = time.Now()
			v.pending++
			go v.refresh(context.WithoutCancel(ctx), cfg, fetch)
		}
	}
	return v.data, v.statusLocked()
}

// config is the config of GitHub of factory.json. Without a valid one it
// forgets what it had, as it no longer knows which repository it is, and
// it is false. v.mu is held.
func (v *githubView[T]) config() (driver.GitHubConfig, bool) {
	cfg, err := driver.LoadConfig(filepath.Join(v.checkout, configFile))
	if err != nil {
		var zero T
		v.data, v.status, v.asked = zero, GitHubStatus{ConfigErr: err.Error()}, time.Now()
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
	s.Asking = v.pending > 0
	return s
}

// refresh asks GitHub, the repository of cfg, keeping the last data if it
// fails, and ends one of the pending queries.
func (v *githubView[T]) refresh(ctx context.Context, cfg driver.GitHubConfig, fetch fetcher[T]) {
	v.queries.Lock()
	defer v.queries.Unlock()
	now := time.Now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), githubTimeout)
	defer cancel()
	data, err := fetch(ctx, v.newGitHub(cfg), cfg)
	v.mu.Lock()
	defer v.mu.Unlock()
	v.pending--
	if err != nil {
		v.status.Err = err.Error()
		return
	}
	v.data, v.status.Err, v.status.Fetched = data, "", now
}

// parallel runs every task, at most githubParallel at a time. The first one
// that fails cancels the context of the others, and its error is the one
// parallel returns.
func parallel(ctx context.Context, tasks ...func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		once  sync.Once
		first error
		wg    sync.WaitGroup
	)
	fail := func(err error) {
		once.Do(func() {
			first = err
			cancel()
		})
	}
	slots := make(chan struct{}, githubParallel)
	for _, task := range tasks {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			fail(ctx.Err())
		}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := task(ctx); err != nil {
				fail(err)
			}
		})
	}
	wg.Wait()
	return first
}

// fetch reads from gh the issues with the labels of the factory, and the pull
// request and the sub-issues of the Run of every issue of runs.
func fetch(ctx context.Context, gh GitHub, base string, runs []Run) (*githubData, error) {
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
