package driver

import (
	"fmt"
	"strings"
)

// AutonomousDecision is an Autonomous Decision of the Implementer, with its
// four data: what had to be decided, what it chose, what it discarded and
// why.
type AutonomousDecision struct {
	Decision  string `json:"decision"`
	Chosen    string `json:"chosen"`
	Discarded string `json:"discarded"`
	Reason    string `json:"reason"`
}

// flat is d as the Run Ledger keeps it: each datum trimmed, with each line
// break turned into a space.
func (d AutonomousDecision) flat() AutonomousDecision {
	return AutonomousDecision{
		Decision:  withoutLineBreaks(d.Decision),
		Chosen:    withoutLineBreaks(d.Chosen),
		Discarded: withoutLineBreaks(d.Discarded),
		Reason:    withoutLineBreaks(d.Reason),
	}
}

// lineBreaks turns each line break into a space.
var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// withoutLineBreaks is s, trimmed, with each line break turned into a space.
func withoutLineBreaks(s string) string {
	return lineBreaks.Replace(strings.TrimSpace(s))
}

// RecordedDecision is an Autonomous Decision of the Run Ledger: the ticket of
// its commit, the Stage whose Report declared it and its four data, as they
// were written except their line breaks.
type RecordedDecision struct {
	Ticket int   `json:"ticket"`
	Origin Stage `json:"origin"`
	AutonomousDecision
}

// DecisionLog is what a Run Ledger says about the Autonomous Decisions.
type DecisionLog struct {
	// Decisions are the Autonomous Decisions of the commits, the oldest
	// first.
	Decisions []RecordedDecision
	// Unrecorded says that a commit of the Driver does not carry the record
	// of the Autonomous Decisions: it is of a previous Driver, which did not
	// record them.
	Unrecorded bool
}

// unrecordedWarning is what the Brief and the pull request say when the Run
// has commits of a previous Driver.
const unrecordedWarning = "El **Run** tiene commits de un **Driver** anterior, que no registraba las **Autonomous Decisions**: " +
	"lo de esos commits no figura acá."

// originTexts say where an Autonomous Decision from each Stage was taken.
var originTexts = map[Stage]string{
	StageImplementation: "en la implementación",
	StageIntegration:    "en la integración",
	StageReview:         "al corregir el review",
}

// originText says where an Autonomous Decision from origin was taken.
func originText(origin Stage) string {
	if text, ok := originTexts[origin]; ok {
		return text
	}
	return "de origen desconocido"
}

// writeDecision writes d to b after bullet: its ticket, where it was taken
// when withOrigin, and its four data verbatim, each one nested under it.
func writeDecision(b *strings.Builder, bullet string, d RecordedDecision, withOrigin bool) {
	fmt.Fprintf(b, "%s **#%d**", bullet, d.Ticket)
	if withOrigin {
		b.WriteString(", " + originText(d.Origin))
	}
	indent := strings.Repeat(" ", len(bullet)+1)
	fmt.Fprintf(b, ": %s\n%s- Elegido: %s\n%s- Descartado: %s\n%s- Por qué: %s\n",
		d.Decision, indent, d.Chosen, indent, d.Discarded, indent, d.Reason)
}
