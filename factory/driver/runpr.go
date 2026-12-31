package driver

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// prState is the state of the Run the pull request tells, already computed
// by the Stages: the module never reads git.
type prState struct {
	// direct says that the Run is a Direct Run.
	direct bool
	// issue is the number of the issue of the Run.
	issue int
	// tickets are the tickets of the Run: [issue] in a Direct Run.
	tickets []int
	// done are the tickets done: in a Direct Run, [issue] once it is
	// implemented.
	done []int
	// needsInfo are the tickets in needs-info.
	needsInfo []int
	// decisions are the Autonomous Decisions of the Run Ledger, the oldest
	// first.
	decisions []RecordedDecision
	// unrecorded says that the Run has commits of a previous Driver, which
	// did not record the Autonomous Decisions.
	unrecorded bool
}

// closes are the issues the pull request closes: each ticket done other than
// the issue, and the issue once every ticket is done.
func (s prState) closes() []int {
	var out []int
	for _, t := range s.done {
		if t != s.issue {
			out = append(out, t)
		}
	}
	if s.allDone() {
		out = append(out, s.issue)
	}
	return out
}

// allDone says that every ticket of the Run is done.
func (s prState) allDone() bool {
	if len(s.tickets) == 0 {
		return false
	}
	for _, t := range s.tickets {
		if !slices.Contains(s.done, t) {
			return false
		}
	}
	return true
}

// directPRState is the state of the pull request of a Direct Run, with the
// issue implemented or not.
func (r *run) directPRState(implemented bool) prState {
	s := prState{direct: true, issue: r.issue.Number, tickets: []int{r.issue.Number}}
	if implemented {
		s.done = []int{r.issue.Number}
	}
	return s
}

// breakdownPRState is the state of the pull request of a Run with a
// Breakdown, from the tickets of this start.
func (r *run) breakdownPRState(ts *tickets) prState {
	s := prState{issue: r.issue.Number, done: ts.doneNumbers()}
	for _, sub := range ts.subs {
		s.tickets = append(s.tickets, sub.Number)
		if slices.Contains(sub.Labels, needsInfoLabel) {
			s.needsInfo = append(s.needsInfo, sub.Number)
		}
	}
	return s
}

// runPR is the pull request of the Run: it finds or opens it in draft, keeps
// its draft body in sync with the state of the Run, writes its final body and
// marks it ready.
type runPR struct {
	github GitHub
	// branch is the branch of the Run and base the branch the pull request
	// goes into.
	branch, base string
	issue        Issue
}

// pr is the pull request of r.
func (r *run) pr() runPR {
	return runPR{github: r.github, branch: r.branch(), base: r.cfg.GitHub.BaseBranch, issue: r.issue}
}

// syncPR is sync of the pull request of r with state, as the Operation that
// opens or updates the pull request in stage.
func (r *run) syncPR(ctx context.Context, stage Stage, state prState) (PullRequest, error) {
	return operationValue(ctx, r.log.Logger, OpSyncPR, r.stageAttrs(stage, 0), func() (PullRequest, error) {
		return r.pr().sync(ctx, state)
	})
}

// sync finds the open pull request of the branch and regenerates its draft
// body, without touching its title. Without one, it opens it in draft with
// the title of the issue, but only if something is done: otherwise it opens
// nothing and returns the zero PullRequest.
func (p runPR) sync(ctx context.Context, state prState) (PullRequest, error) {
	body := draftBody(state)
	pr, found, err := p.github.FindPullRequest(ctx, p.branch)
	if err != nil {
		return PullRequest{}, stageErr(StageImplementation, "no se pudo buscar el PR de %s: %v", p.branch, err)
	}
	if found {
		if err := p.github.EditPullRequest(ctx, pr.Number, pr.Title, body); err != nil {
			return PullRequest{}, stageErr(StageImplementation, "no se pudo regenerar el cuerpo del PR %s: %v", pr.URL, err)
		}
		pr.Body = body
		return pr, nil
	}
	if len(state.done) == 0 {
		return PullRequest{}, nil
	}
	pr, err = p.github.CreateDraftPullRequest(ctx, NewPullRequest{
		Branch: p.branch,
		Base:   p.base,
		Title:  p.issue.Title,
		Body:   body,
	})
	if err != nil {
		return PullRequest{}, stageErr(StageImplementation, "no se pudo abrir el PR en draft: %v", err)
	}
	return pr, nil
}

// finish writes the title of the PR Writer and the final body of pr, and
// marks it ready only if the final Gate is green (gate nil).
func (p runPR) finish(ctx context.Context, pr PullRequest, state prState, writer prWriterReport, gate *gateFailure) error {
	if err := p.github.EditPullRequest(ctx, pr.Number, oneLine(writer.Title), finalBody(state, writer, gate)); err != nil {
		return stageErr(StagePR, "no se pudo escribir el título y el cuerpo del PR %s: %v", pr.URL, err)
	}
	if gate != nil {
		return nil
	}
	if err := p.github.MarkReady(ctx, pr.Number); err != nil {
		return stageErr(StagePR, "no se pudo marcar listo el PR %s: %v", pr.URL, err)
	}
	return nil
}

// draftBody is the body the Driver keeps on the draft pull request until the
// PR Writer writes it: a line that presents it by mode, the Closes and, with
// tickets in needs-info, the open questions.
func draftBody(state prState) string {
	var b strings.Builder
	if state.direct {
		fmt.Fprintf(&b, "PR del **Direct Run** del issue #%d", state.issue)
	} else {
		fmt.Fprintf(&b, "PR del **Run** con **Breakdown** del issue #%d", state.issue)
	}
	b.WriteString(", abierto en draft por el **Driver** de la software factory.\n\n")
	b.WriteString(closesLines(state.closes()))
	if questions := openQuestions(state); questions != "" {
		fmt.Fprintf(&b, "\n## Preguntas abiertas\n\n%s", questions)
	}
	return b.String()
}

// openQuestions lists the tickets in needs-info that are not done: the
// question is on each sub-issue, which GitHub links.
func openQuestions(state prState) string {
	var b strings.Builder
	for _, t := range state.needsInfo {
		if !slices.Contains(state.done, t) {
			fmt.Fprintf(&b, "- #%d\n", t)
		}
	}
	return b.String()
}

// finalBody is the body of the ready pull request: what the PR Writer wrote,
// without the headings the Driver already puts; right after the Summary, the
// Autonomous Decisions of state, which the Driver writes verbatim; the
// result of the final Gate, nil if green, at the end of the Evidence; and the
// Closes of state.
func finalBody(state prState, writer prWriterReport, gate *gateFailure) string {
	return fmt.Sprintf("## Summary\n\n%s\n\n%s\n\n## Evidence\n\n%s\n\n%s\n\n## Merge Danger\n\n%s\n\n%s",
		withoutHeading(writer.Summary, "Summary"),
		decisionsSection(state),
		withoutHeading(writer.Evidence, "Evidence"), finalGateEvidence(gate),
		withoutHeading(writer.MergeDanger, "Merge Danger"),
		closesLines(state.closes()))
}

// decisionsHeading heads the section of the Autonomous Decisions of the body
// of the pull request.
const decisionsHeading = "## Decisiones tomadas sin preguntar" //nolint:misspell // «Decisiones» es español, como el cuerpo del PR

// decisionsSection is the section of the Autonomous Decisions of state: the
// ones of the implementation and the integration apart from the ones of the
// correction of the review, which no Reviewer saw. Without decisions it says
// Ninguna, unless the Run has commits of a previous Driver, which it says
// instead.
func decisionsSection(state prState) string {
	var b strings.Builder
	b.WriteString(decisionsHeading + "\n\n")
	if state.unrecorded {
		b.WriteString("El **Run** tiene commits de un **Driver** anterior, que no registraba lo que el **Implementer** " +
			"decidía sin preguntar: lo de esos commits no figura acá.\n\n")
	}
	if len(state.decisions) == 0 {
		if !state.unrecorded {
			b.WriteString("Ninguna.")
		}
		return strings.TrimSpace(b.String())
	}
	var implemented, corrected []RecordedDecision
	for _, d := range state.decisions {
		if d.Origin == StageReview {
			corrected = append(corrected, d)
		} else {
			implemented = append(implemented, d)
		}
	}
	b.WriteString("### En la implementación y la integración\n\n")
	writeDecisions(&b, implemented)
	b.WriteString("### Al corregir el review\n\n")
	if len(corrected) > 0 {
		b.WriteString("Esto no lo vio ningún **Reviewer**: se decidió después del review.\n\n")
	}
	writeDecisions(&b, corrected)
	return strings.TrimSpace(b.String())
}

// writeDecisions writes each decision to b, with its ticket and its four
// data verbatim, or Ninguna without decisions.
func writeDecisions(b *strings.Builder, decisions []RecordedDecision) {
	if len(decisions) == 0 {
		b.WriteString("Ninguna.\n\n")
		return
	}
	for _, d := range decisions {
		fmt.Fprintf(b, "- **#%d**", d.Ticket)
		switch d.Origin {
		case StageImplementation:
			b.WriteString(", en la implementación")
		case StageIntegration:
			b.WriteString(", en la integración")
		default:
			// The correction has its own heading.
		}
		fmt.Fprintf(b, ": %s\n  - Elegido: %s\n  - Descartado: %s\n  - Por qué: %s\n", d.Decision, d.Chosen, d.Discarded, d.Reason)
	}
	b.WriteString("\n")
}

// finalGateEvidence is what the Evidence says about the final Gate: green or
// red, naming the target of the Gate.
func finalGateEvidence(gate *gateFailure) string {
	if gate != nil {
		return fmt.Sprintf("El **Gate** final del **Driver** está en rojo: falló `make %s`.", gate.target)
	}
	return fmt.Sprintf("El **Gate** final del **Driver** quedó en verde: `make %s`.", gateTarget)
}

// withoutHeading is text, trimmed, without its first line when that line,
// trimmed, is exactly the heading "## " + title.
func withoutHeading(text, title string) string {
	text = strings.TrimSpace(text)
	first, rest, _ := strings.Cut(text, "\n")
	if strings.TrimSpace(first) != "## "+title {
		return text
	}
	return strings.TrimSpace(rest)
}

// closesLines is a Closes #<x> line for each number.
func closesLines(numbers []int) string {
	var b strings.Builder
	for _, n := range numbers {
		fmt.Fprintf(&b, "Closes #%d\n", n)
	}
	return b.String()
}
