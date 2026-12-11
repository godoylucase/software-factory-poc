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
