package driver

import (
	"fmt"
	"path/filepath"
	"strconv"
)

// What the Driver leaves for whoever watches a Run from outside, as the
// Dashboard does (ADR 0004): the folders and files of .factory/, the branch
// of the Run and the messages of the lines of driver.log. The Dashboard reads
// them through these names, so the compiler keeps the two in step: a change
// here changes what the Dashboard reads too.

// FactoryDir is the folder of the checkout with the audit of every Run.
const FactoryDir = ".factory"

// IssueDirPrefix is the start of the name of the folder of the audit of an
// issue under FactoryDir: the number of the issue follows it.
const IssueDirPrefix = "issue-"

// The files and folders of the audit of an issue, under IssueDir.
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
	// AttemptsDir holds a folder per Resume (ResumeDir), and in it a folder
	// per Attempt and per Gate that runs outside an Attempt.
	AttemptsDir = "attempts"
)

// The files and folders of the folder of an Attempt.
const (
	BriefFile  = "brief.md"
	ReportFile = "report.json"
	TokensFile = "tokens.json"
	// TranscriptFile is where the runtime writes its events as they occur,
	// so the HumanEngineer can follow it with tail -f.
	TranscriptFile = "events.jsonl"
	// GateDir holds the log of each target of the Gate.
	GateDir = "gate"
)

// PRGateFolder is the folder of the final Gate of the Run, under ResumeDir:
// it has only a GateDir.
const PRGateFolder = "pr"

// MergeGateFolder is the folder of the Gate that runs after merging the top
// of the branch of the Run into the branch of ticket, under ResumeDir: it has
// only a GateDir.
func MergeGateFolder(ticket int) string {
	return fmt.Sprintf("ticket-%d-merge", ticket)
}

// IssueDir is the folder of the audit of issue in the checkout repoDir.
func IssueDir(repoDir string, issue int) string {
	return filepath.Join(repoDir, FactoryDir, IssueDirPrefix+strconv.Itoa(issue))
}

// ResumeDir is the folder of the audit of the Attempts of the Resume resume,
// under issueDir.
func ResumeDir(issueDir string, resume int) string {
	return filepath.Join(issueDir, AttemptsDir, "resume-"+strconv.Itoa(resume))
}

// RunBranch is the branch of the Run of issue.
func RunBranch(issue int) string {
	return "factory/issue-" + strconv.Itoa(issue)
}

// SummaryMarker is the fixed marker of the Run Summary comment of an issue.
const SummaryMarker = "<!-- factory:run-summary -->"

// The messages of the lines of driver.log. The ones of an Attempt and of a
// Gate carry its attributes (stage, role, ticket, attempt, resume; attempt is
// 0 for a Gate that runs outside an Attempt) and the end ones its outcome.
const (
	MsgAttemptStarts = "empieza el Attempt"
	MsgAttemptEnds   = "termina el Attempt"
	MsgGateStarts    = "empieza el Gate"
	MsgGateEnds      = "termina el Gate"
	// MsgPRReady starts the last line of a Run that left its PR ready for
	// review: the URL of the PR follows it.
	MsgPRReady = "PR listo para review: "
	// MsgPRAlreadyReady starts the line of a start that found the PR of the
	// Run already ready: the URL of the PR follows it.
	MsgPRAlreadyReady = "El PR del Run ya está listo para review: "
	// MsgStoppedPrefix starts the ERROR line of a Run that stopped; the
	// number of the issue, MsgStopped and the cause follow it.
	MsgStoppedPrefix = "el Run del issue #"
	MsgStopped       = " frenó: "
)

// StoppedMessage is the message of the line of the Run of issue that stopped
// with err.
func StoppedMessage(issue int, err error) string {
	return fmt.Sprintf("%s%d%s%v", MsgStoppedPrefix, issue, MsgStopped, err)
}
