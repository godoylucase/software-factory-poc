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

// GitHubStatus is what the page says about GitHub.
type GitHubStatus struct {
	// ConfigErr is why factory.json cannot be used; empty if it can.
	ConfigErr string
	// Err is why the last query to GitHub failed; empty if it did not.
	Err string
	// Fetched is the time of the last data of GitHub; zero if there is none.
	Fetched time.Time
}

// githubView keeps the last data of GitHub of one kind, T, and asks for it
// again once a minute, or when forced. Its zero value is ready to use, once
// checkout and newGitHub are set.
type githubView[T any] struct {
	checkout  string
	newGitHub NewGitHub

	// mu serializes the queries: a request that arrives during one waits for
	// its result instead of asking again.
	mu     sync.Mutex
	asked  time.Time
	data   T
	status GitHubStatus
}

// fetcher reads from gh, the GitHub of the repository of cfg, the data of a
// githubView.
type fetcher[T any] func(ctx context.Context, gh GitHub, cfg driver.GitHubConfig) (T, error)

// read returns the last data of GitHub, asking for it first with fetch if it
// never did, if a minute went by since the last query, or if force.
func (v *githubView[T]) read(ctx context.Context, force bool, fetch fetcher[T]) (T, GitHubStatus) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := time.Now()
	if force || v.asked.IsZero() || now.Sub(v.asked) >= githubInterval {
		v.asked = now
		v.refresh(ctx, now, fetch)
	}
	return v.data, v.status
}

// refresh asks GitHub, keeping the last data if it fails. Without a valid
// factory.json it does not ask, and forgets what it had: it no longer knows
// which repository it is.
func (v *githubView[T]) refresh(ctx context.Context, now time.Time, fetch fetcher[T]) {
	cfg, err := driver.LoadConfig(filepath.Join(v.checkout, configFile))
	if err != nil {
		var zero T
		v.data, v.status = zero, GitHubStatus{ConfigErr: err.Error()}
		return
	}
	v.status.ConfigErr = ""
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), githubTimeout)
	defer cancel()
	data, err := fetch(ctx, v.newGitHub(cfg.GitHub), cfg.GitHub)
	if err != nil {
		v.status.Err = err.Error()
		return
	}
	v.data, v.status.Err, v.status.Fetched = data, "", now
}

// fetch reads from gh the issues with the labels of the factory, and the pull
// request and the sub-issues of the Run of every issue of runs.
func fetch(ctx context.Context, gh GitHub, base string, runs []Run) (*githubData, error) {
	needsInfo, err := gh.OpenIssuesWithLabel(ctx, needsInfoLabel)
	if err != nil {
		return nil, err
	}
	ready, err := gh.OpenIssuesWithLabel(ctx, readyLabel)
	if err != nil {
		return nil, err
	}
	data := newGitHubData()
	data.needsInfo, data.ready = needsInfo, ready
	for _, r := range runs {
		pr, ok, err := gh.PullRequest(ctx, workspace.RunBranch(r.Issue), base)
		if err != nil {
			return nil, err
		}
		if ok {
			data.prs[r.Issue] = pr
		}
		subs, err := gh.SubIssues(ctx, r.Issue)
		if err != nil {
			return nil, err
		}
		data.addTickets(r.Issue, subs)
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
