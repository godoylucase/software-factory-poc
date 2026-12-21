package driver

import (
	"fmt"
)

// What the Driver leaves for whoever watches a Run from outside, as the
// Dashboard does (ADR 0004): the marker of the Run Summary and the messages
// of the lines of driver.log. The folders and files of .factory/ and the
// branches are named by the package workspace. The Dashboard reads them
// through these names, so the compiler keeps the two in step: a change here
// changes what the Dashboard reads too.

// SummaryMarker is the fixed marker of the Run Summary comment of an issue.
const SummaryMarker = "<!-- factory:run-summary -->"

// The messages of the lines of driver.log, whose schema is LogLine. The ones
// of an Attempt and of a Gate carry its attributes (stage, role, ticket,
// attempt, resume; attempt is 0 for a Gate that runs outside an Attempt) and
// the end ones its outcome. The ones of an Operation carry its operation and
// the attributes of the Stage it runs in, if any (stage, ticket, resume), and
// the end one its outcome (OutcomeOK or LogOutcomeError) and its duration_ms.
const (
	MsgAttemptStarts   = "empieza el Attempt"
	MsgAttemptEnds     = "termina el Attempt"
	MsgGateStarts      = "empieza el Gate"
	MsgGateEnds        = "termina el Gate"
	MsgOperationStarts = "empieza la Operation"
	MsgOperationEnds   = "termina la Operation"
	// LogOutcomeError is the outcome of the end line of an Attempt, a Gate or
	// an Operation cut by an error that stopped the Run.
	LogOutcomeError = "error"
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

// Operation is an Operation of the Driver, as the lines of driver.log name
// it. The list is closed: Operations has every one.
type Operation string

// The Operations of the Driver.
const (
	OpPreflight         Operation = "preflight"
	OpFetchBase         Operation = "fetch_base"
	OpCreateWorktree    Operation = "create_worktree"
	OpRemoveWorktree    Operation = "remove_worktree"
	OpMergeTicket       Operation = "merge_ticket"
	OpPush              Operation = "push"
	OpPublishTicket     Operation = "publish_ticket"
	OpPublishRunSummary Operation = "publish_run_summary"
	OpSyncPR            Operation = "sync_pr"
)

// Operations returns the closed list of the Operations of the Driver.
func Operations() []Operation {
	return []Operation{
		OpPreflight, OpFetchBase, OpCreateWorktree, OpRemoveWorktree, OpMergeTicket,
		OpPush, OpPublishTicket, OpPublishRunSummary, OpSyncPR,
	}
}

// StoppedMessage is the message of the line of the Run of issue that stopped
// with err.
func StoppedMessage(issue int, err error) string {
	return fmt.Sprintf("%s%d%s%v", MsgStoppedPrefix, issue, MsgStopped, err)
}
