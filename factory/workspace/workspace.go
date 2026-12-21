// Package workspace names what a Run leaves on disk and in git: the folders
// and files of .factory/issue-<n>/, the worktrees and the branches. The
// Driver, which writes them, and the Dashboard, which reads them, both ask
// it, so a change of the layout is a change of this package and the compiler
// keeps the two in step.
//
// .factory/ also keeps, in stats/, the cache of make factory-stats: it is not
// audit, only cmd/stats writes and reads it, and it can be deleted at any
// time.
//
// It only names: it does not read nor write the disk, does not run git and
// has no state. What it names of a Run is audit: the Driver never reads it to
// decide.
//
//	.factory/
//	├── stats/                               # the cache of make factory-stats
//	└── issue-<n>/
//	    ├── driver.log, driver.lock, tickets.json
//	    ├── preflight/<k>/                   # the Gate of each preflight
//	    ├── attempts/resume-<r>/<attempt>/   # see AttemptDir
//	    └── worktrees/run, preflight, ticket-<t>
package workspace

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// factoryDir is the folder of the checkout with the audit of every Run and,
// in statsDir, the cache of make factory-stats, which is not audit.
const factoryDir = ".factory"

// issueDirPrefix starts the name of the folder of an issue: its number
// follows it.
const issueDirPrefix = "issue-"

// The files of the folder of an issue.
const (
	// LogFile is the log of the Driver: one per issue, appended to by every
	// start.
	LogFile = "driver.log"
	// LockFile is the lock of the Driver: the Driver holds it while it runs
	// and the operating system lets it go when the process dies, even if it
	// is killed. It only informs whoever watches .factory/ that the Run is
	// alive: it does not keep another Driver from running and the Driver
	// never reads it to decide.
	LockFile = "driver.lock"
	// TicketsFile is the local Breakdown of the issue.
	TicketsFile = "tickets.json"
)

// The files and folders of the folder of an Attempt.
const (
	BriefFile  = "brief.md"
	ReportFile = "report.json"
	TokensFile = "tokens.json"
	// TranscriptFile is where the runtime writes its events as they occur,
	// so the HumanEngineer can follow it with tail -f.
	TranscriptFile = "events.jsonl"
	// GateFolder holds the log of each target of the Gate.
	GateFolder = "gate"
)

// The Stages and the Roles whose Attempts the layout names apart, as the
// lines of the log write them.
const (
	stageImplementation = "implementation"
	stageIntegration    = "integration"
	stagePR             = "pr"
	roleImplementer     = "implementer"
	rolePRWriter        = "pr_writer"
)

// statsDir is the folder of Root with the cache of make factory-stats.
const statsDir = "stats"

// Root is the folder of the audit of every Run in checkout. It also holds
// StatsDir, the cache of make factory-stats, which is not audit and only
// cmd/stats uses.
func Root(checkout string) string {
	return filepath.Join(checkout, factoryDir)
}

// StatsDir is the folder of the cache of make factory-stats in checkout. It
// can be deleted at any time: the next measurement builds it again from
// GitHub.
func StatsDir(checkout string) string {
	return filepath.Join(Root(checkout), statsDir)
}

// Issue is what the Run of an issue leaves in a checkout.
type Issue struct {
	dir    string
	number int
}

// ForIssue is what the Run of issue leaves in checkout.
func ForIssue(checkout string, issue int) Issue {
	return Issue{dir: filepath.Join(Root(checkout), issueDirPrefix+strconv.Itoa(issue)), number: issue}
}

// IssueOf is the issue of the folder dirName of Root: "issue-12" is 12. It
// is false for any other name.
func IssueOf(dirName string) (int, bool) {
	n, ok := strings.CutPrefix(dirName, issueDirPrefix)
	if !ok {
		return 0, false
	}
	issue, err := strconv.Atoi(n)
	if err != nil || issue <= 0 || strconv.Itoa(issue) != n {
		return 0, false
	}
	return issue, true
}

// Dir is the folder of the audit of the issue.
func (w Issue) Dir() string { return w.dir }

// Log is the log of the Driver.
func (w Issue) Log() string { return filepath.Join(w.dir, LogFile) }

// Lock is the lock of the Driver.
func (w Issue) Lock() string { return filepath.Join(w.dir, LockFile) }

// Tickets is the local Breakdown of the issue.
func (w Issue) Tickets() string { return filepath.Join(w.dir, TicketsFile) }

// Branch is the branch of the Run.
func (w Issue) Branch() string { return RunBranch(w.number) }

// RunBranch is the branch of the Run of issue.
func RunBranch(issue int) string {
	return "factory/issue-" + strconv.Itoa(issue)
}

// TicketBranch is the local branch of ticket t.
func TicketBranch(t int) string {
	return "factory/ticket-" + strconv.Itoa(t)
}

// worktree is the worktree name of the Run.
func (w Issue) worktree(name string) string {
	return filepath.Join(w.dir, "worktrees", name)
}

// RunWorktree is the worktree of the Run, on its branch.
func (w Issue) RunWorktree() string { return w.worktree("run") }

// PreflightWorktree is the detached worktree where the preflight checks the
// base.
func (w Issue) PreflightWorktree() string { return w.worktree("preflight") }

// TicketWorktree is the worktree of ticket t, on its branch.
func (w Issue) TicketWorktree(t int) string { return w.worktree("ticket-" + strconv.Itoa(t)) }

// PreflightGateDir is the folder of the logs of the Gate of the preflight
// number k.
func (w Issue) PreflightGateDir(k int) string {
	return filepath.Join(w.dir, "preflight", strconv.Itoa(k))
}

// AttemptsDir holds the folder of every Resume.
func (w Issue) AttemptsDir() string { return filepath.Join(w.dir, "attempts") }

// resumeDirPrefix starts the name of the folder of a Resume: its number
// follows it.
const resumeDirPrefix = "resume-"

// ResumeDir is the folder of the Attempts of the Resume resume, 0 the first
// start, and of the Gates that run outside an Attempt.
func (w Issue) ResumeDir(resume int) string {
	return filepath.Join(w.AttemptsDir(), resumeDirPrefix+strconv.Itoa(resume))
}

// ResumeOf is the Resume of the folder dirName of AttemptsDir: "resume-3" is
// 3. It is false for any other name.
func ResumeOf(dirName string) (int, bool) {
	n, ok := strings.CutPrefix(dirName, resumeDirPrefix)
	if !ok {
		return 0, false
	}
	resume, err := strconv.Atoi(n)
	if err != nil || resume < 0 || strconv.Itoa(resume) != n {
		return 0, false
	}
	return resume, true
}

// Attempt names an Attempt with the attributes of its lines of the log:
// stage, role, ticket, attempt and resume. N is 0 for a Gate that runs
// outside an Attempt: the one after the merge of a ticket and the final one
// of the PR.
type Attempt struct {
	Stage, Role string
	// Ticket is the ticket of a Breakdown, or the issue of the Run in a
	// Direct Run and in the review and the PR.
	Ticket int
	// N is the number of the Attempt within its Stage, from 1.
	N      int
	Resume int
}

// AttemptDir is the folder of the Attempt a, with its BriefFile,
// ReportFile, TokensFile, TranscriptFile and GateFolder. With N 0 it is the
// folder of a Gate outside an Attempt, which only has a GateFolder.
//
// The names are irregular: implementation-<n> in a Direct Run,
// ticket-<t>-<n> for a ticket of a Breakdown, ticket-<t>-integration-<n> in
// its integration and <stage>-<role>-<n> otherwise; ticket-<t>-merge and pr
// for the Gates outside an Attempt. AttemptOf undoes it.
func (w Issue) AttemptDir(a Attempt) string {
	return filepath.Join(w.ResumeDir(a.Resume), w.folder(a))
}

// GateDir is the folder of the logs of the Gate of the Attempt a or, with N
// 0, of the Gate outside an Attempt.
func (w Issue) GateDir(a Attempt) string {
	return filepath.Join(w.AttemptDir(a), GateFolder)
}

// folder is the name of the folder of a under its ResumeDir.
func (w Issue) folder(a Attempt) string {
	if a.N == 0 {
		if a.Stage == stageIntegration {
			return fmt.Sprintf("ticket-%d-merge", a.Ticket)
		}
		return stagePR
	}
	switch {
	case a.Stage == stageImplementation && a.Ticket == w.number:
		return fmt.Sprintf("%s-%d", stageImplementation, a.N)
	case a.Stage == stageImplementation:
		return fmt.Sprintf("ticket-%d-%d", a.Ticket, a.N)
	case a.Stage == stageIntegration:
		return fmt.Sprintf("ticket-%d-integration-%d", a.Ticket, a.N)
	default:
		return fmt.Sprintf("%s-%s-%d", a.Stage, a.Role, a.N)
	}
}

// attemptFolder matches the folder of an Attempt.
var attemptFolder = regexp.MustCompile(`^(?:(implementation)|ticket-([0-9]+)(-integration)?|(review|pr)-(implementer|reviewer|pr_writer))-([0-9]+)$`)

// mergeGateFolder matches the folder of the Gate after the merge of a ticket.
var mergeGateFolder = regexp.MustCompile(`^ticket-([0-9]+)-merge$`)

// AttemptOf is the Attempt of the folder name of a ResumeDir of the Run of
// issue, with Resume 0: the folder of a Gate outside an Attempt is its
// Attempt 0. It is false if name is not the folder of an Attempt.
func AttemptOf(name string, issue int) (Attempt, bool) {
	if name == stagePR {
		return Attempt{Stage: stagePR, Role: rolePRWriter, Ticket: issue}, true
	}
	if m := mergeGateFolder.FindStringSubmatch(name); m != nil {
		t, err := strconv.Atoi(m[1])
		if err != nil || strconv.Itoa(t) != m[1] {
			return Attempt{}, false
		}
		return Attempt{Stage: stageIntegration, Role: roleImplementer, Ticket: t}, true
	}
	m := attemptFolder.FindStringSubmatch(name)
	if m == nil {
		return Attempt{}, false
	}
	n, err := strconv.Atoi(m[6])
	if err != nil {
		return Attempt{}, false
	}
	a := Attempt{Stage: stageImplementation, Role: roleImplementer, Ticket: issue, N: n}
	switch {
	case m[2] != "":
		t, err := strconv.Atoi(m[2])
		if err != nil {
			return Attempt{}, false
		}
		a.Ticket = t
		if m[3] != "" {
			a.Stage = stageIntegration
		}
	case m[4] != "":
		a.Stage, a.Role = m[4], m[5]
	}
	return a, true
}
