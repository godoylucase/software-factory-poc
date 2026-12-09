// Package dashboard is the Dashboard of the factory: a local page that shows
// the Runs of the .factory/ of every worktree of a repo and what GitHub says
// of them. It only reads: it never writes in .factory/, in GitHub nor anywhere
// else.
package dashboard

import (
	"bufio"
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/godoylucase/event-handlers/factory/driver"
)

// Status is the status of a Run as .factory/ tells it.
type Status int

// The statuses of a Run, in order of urgency: first what needs the
// HumanEngineer, then what runs and last what is finished.
const (
	// StatusNeedsInfo is an open issue in needs-info, as GitHub says.
	StatusNeedsInfo Status = iota
	// StatusStopped is a Run whose last start stopped.
	StatusStopped
	// StatusInterrupted is a Run whose last start has no exit and whose Driver
	// does not hold the lock.
	StatusInterrupted
	// StatusRunning is a Run whose Driver holds the lock.
	StatusRunning
	// StatusUnknown is a Run whose log is missing or cannot be read.
	StatusUnknown
	// StatusReady is an open issue in ready-for-agent that no Run took yet.
	StatusReady
	// StatusPRReady is a Run whose last start left its pull request ready, or
	// whose pull request GitHub says is ready.
	StatusPRReady
	// StatusMerged is a Run whose pull request GitHub says was merged.
	StatusMerged
)

// String is the text of the status, the one the page shows.
func (s Status) String() string {
	switch s {
	case StatusNeedsInfo:
		return "necesita respuesta"
	case StatusStopped:
		return "frenado"
	case StatusInterrupted:
		return "interrumpido"
	case StatusRunning:
		return "en curso"
	case StatusReady:
		return "listo"
	case StatusPRReady:
		return "PR listo"
	case StatusMerged:
		return "mergeado"
	default:
		return unknown
	}
}

// unknown is what the page shows for what it cannot read.
const unknown = "sin datos"

// Run is what the Dashboard knows of the Run of an issue from its folder of
// .factory/.
type Run struct {
	Issue int
	// Worktree is the worktree whose .factory/ has the folder of the issue.
	Worktree string
	Status   Status
	// LastActivity is the time of the last line of driver.log; zero if
	// unknown.
	LastActivity time.Time
	// LastEvent is the message of the last line of driver.log; empty if
	// unknown.
	LastEvent string
	// Others are the Runs of the same issue in the other worktrees, the
	// most recent first; empty if only one worktree has its folder.
	Others []Run
}

// ReadRuns reads the Runs of the .factory/ of every worktree of the repo of
// checkout, in order of urgency and, within a status, the most recent first.
// There is one Run per issue: of the worktrees with a folder of the issue,
// the one whose Driver holds the lock or, if none, the one with the most
// recent activity; the others go in Others. What it cannot read is unknown:
// a worktree without .factory/, one that no longer exists or a folder it
// cannot read never fails the list. ctx bounds the call to git.
func ReadRuns(ctx context.Context, checkout string) []Run {
	byIssue := map[int][]Run{}
	var issues []int
	for _, wt := range worktrees(ctx, checkout) {
		for _, r := range readWorktree(wt) {
			if _, ok := byIssue[r.Issue]; !ok {
				issues = append(issues, r.Issue)
			}
			byIssue[r.Issue] = append(byIssue[r.Issue], r)
		}
	}
	runs := make([]Run, 0, len(issues))
	for _, issue := range issues {
		candidates := byIssue[issue]
		slices.SortStableFunc(candidates, preferred)
		run := candidates[0]
		run.Others = candidates[1:]
		runs = append(runs, run)
	}
	sortRuns(runs)
	return runs
}

// sortRuns puts runs in order of urgency and, within a status, the most
// recent first.
func sortRuns(runs []Run) {
	slices.SortFunc(runs, func(a, b Run) int {
		return cmp.Or(
			cmp.Compare(a.Status, b.Status),
			b.LastActivity.Compare(a.LastActivity),
			cmp.Compare(a.Issue, b.Issue),
		)
	})
}

// preferred orders the Runs of one issue in different worktrees: first the
// one whose Driver holds the lock, then the most recent. Between equals, the
// order of `git worktree list` stays.
func preferred(a, b Run) int {
	return cmp.Or(
		cmp.Compare(rank(a), rank(b)),
		b.LastActivity.Compare(a.LastActivity),
	)
}

func rank(r Run) int {
	if r.Status == StatusRunning {
		return 0
	}
	return 1
}

// readWorktree reads the Runs of the .factory/ of the worktree wt. It is
// empty if wt has no .factory/ or cannot be read.
func readWorktree(wt string) []Run {
	root := filepath.Join(wt, driver.FactoryDir)
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var runs []Run
	for _, e := range entries {
		issue, ok := issueOf(e)
		if !ok {
			continue
		}
		run := readRun(filepath.Join(root, e.Name()), issue)
		run.Worktree = wt
		runs = append(runs, run)
	}
	return runs
}

// issueOf is the issue of a folder issue-<n> of .factory/.
func issueOf(e os.DirEntry) (int, bool) {
	if !e.IsDir() {
		return 0, false
	}
	n, ok := strings.CutPrefix(e.Name(), driver.IssueDirPrefix)
	if !ok {
		return 0, false
	}
	issue, err := strconv.Atoi(n)
	if err != nil || issue <= 0 || strconv.Itoa(issue) != n {
		return 0, false
	}
	return issue, true
}

// readRun reads the Run of issue from its folder dir.
func readRun(dir string, issue int) Run {
	run := Run{Issue: issue, Status: StatusUnknown}
	lines := readLog(filepath.Join(dir, driver.LogFile))
	if len(lines) > 0 {
		last := lines[len(lines)-1]
		run.LastActivity, run.LastEvent = last.time, last.msg
		run.Status = statusOf(last)
	}
	if lockHeld(filepath.Join(dir, driver.LockFile)) {
		run.Status = StatusRunning
	}
	return run
}

// statusOf is the status of a Run whose Driver does not hold the lock, from
// the last line of its log: an exit says how its last start ended, and any
// other line is a start without exit.
func statusOf(last logLine) Status {
	switch {
	case last.level == "ERROR" && strings.HasPrefix(last.msg, driver.MsgStoppedPrefix) && strings.Contains(last.msg, driver.MsgStopped):
		return StatusStopped
	case strings.HasPrefix(last.msg, driver.MsgPRReady),
		strings.HasPrefix(last.msg, driver.MsgPRAlreadyReady):
		return StatusPRReady
	default:
		return StatusInterrupted
	}
}

// logLine is a line of driver.log.
type logLine struct {
	time  time.Time
	level string
	msg   string
	// attrs are the attributes after msg, by key; nil if it has none.
	attrs map[string]string
}

// readLog reads the lines of driver.log at path it can parse. It is empty if
// the file is missing or cannot be read.
func readLog(path string) []logLine {
	f, err := os.Open(path) //nolint:gosec // a file of the .factory/ the Dashboard shows
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var lines []logLine
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		if l, ok := parseLine(sc.Text()); ok {
			lines = append(lines, l)
		}
	}
	if sc.Err() != nil {
		return nil
	}
	return lines
}

// parseLine parses a line of the text format of log/slog: time=, level= and
// msg=, in that order, and the attributes after msg. An attribute it cannot
// parse ends the attributes, not the line.
func parseLine(s string) (logLine, bool) {
	rawTime, rest, ok := field(s, "time")
	if !ok {
		return logLine{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, rawTime)
	if err != nil {
		return logLine{}, false
	}
	level, rest, ok := field(rest, "level")
	if !ok {
		return logLine{}, false
	}
	msg, rest, ok := field(rest, "msg")
	if !ok {
		return logLine{}, false
	}
	return logLine{time: t, level: level, msg: msg, attrs: parseAttrs(rest)}, true
}

// parseAttrs parses the attributes key=value of s, up to the first one it
// cannot parse.
func parseAttrs(s string) map[string]string {
	var attrs map[string]string
	for s != "" {
		key, _, ok := strings.Cut(s, "=")
		if !ok || key == "" || strings.ContainsAny(key, ` "`) {
			break
		}
		var value string
		value, s, ok = field(s, key)
		if !ok {
			break
		}
		if attrs == nil {
			attrs = map[string]string{}
		}
		attrs[key] = value
	}
	return attrs
}

// field reads key=value at the start of s, with value quoted or bare, and
// returns the value and what follows it.
func field(s, key string) (value, rest string, ok bool) {
	s, ok = strings.CutPrefix(s, key+"=")
	if !ok {
		return "", "", false
	}
	if strings.HasPrefix(s, `"`) {
		quoted, err := strconv.QuotedPrefix(s)
		if err != nil {
			return "", "", false
		}
		value, err = strconv.Unquote(quoted)
		if err != nil {
			return "", "", false
		}
		return value, strings.TrimPrefix(s[len(quoted):], " "), true
	}
	value, rest, _ = strings.Cut(s, " ")
	return value, rest, true
}
