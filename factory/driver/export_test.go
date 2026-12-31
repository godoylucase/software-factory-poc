package driver

import (
	"context"
	"log/slog"
	"time"
)

// Summary is the Run Summary of a start of a Run, for the external tests of
// its events.
type Summary = summary

// ReviewerFinding is a Finding of the Report of the Reviewer.
type ReviewerFinding = finding

// The ends of the hidden block of the comment of the Findings, for the tests
// that compare the comment as GitHub shows it.
const (
	FindingsDataOpen  = findingsDataOpen
	FindingsDataClose = findingsDataClose
)

// ClientContractDoc is the document of the client contract that the
// messages of factory-doctor and the preflight point to.
const ClientContractDoc = clientContractDoc

// LoadSummary is the Run Summary of this start of the Run of issue in mode,
// direct or breakdown, with tickets, started on clock at its time when
// LoadSummary is called: see loadSummary.
func LoadSummary(ctx context.Context, gh GitHub, log *slog.Logger, clock Clock, mode string, issue int, tickets []int, claim func(resumes int) int) *Summary {
	return loadSummary(ctx, gh, log, clock, clock(), mode, issue, tickets, claim)
}

// AttemptEnded is the event of the end of Attempt a.
func (s *summary) AttemptEnded(a RunAttempt) { s.attemptEnded(a) }

// GateEnded is the event of the end of Gate g.
func (s *summary) GateEnded(g RunGate) { s.gateEnded(g) }

// WorkStarted is the event of the start of an Attempt or a Gate of stage at
// at.
func (s *summary) WorkStarted(stage Stage, at time.Time) { s.workStarted(stage, at) }

// WorkEnded is the event of the end of an Attempt or a Gate of stage at at.
func (s *summary) WorkEnded(stage Stage, at time.Time) { s.workEnded(stage, at) }

// TokensSpent is the event of the tokens of an Attempt.
func (s *summary) TokensSpent(role Role, runtime RuntimeName, model string, resume, attempt int, tokens *Tokens) {
	s.tokensSpent(role, runtime, model, resume, attempt, tokens)
}

// Reviewed is the event of the review of the Resume resume with findings.
func (s *summary) Reviewed(resume int, findings ...ReviewerFinding) { s.reviewed(resume, findings) }

// CorrectionStarted is the event of a round of correction.
func (s *summary) CorrectionStarted() { s.correctionStarted() }

// TicketAsked is the event of the open questions of ticket.
func (s *summary) TicketAsked(ticket int, questions ...RunQuestion) { s.ticketAsked(ticket, questions) }

// Decided is the event of the Autonomous Decisions of a commit of the Run
// Ledger.
func (s *summary) Decided(decisions ...RecordedDecision) { s.decided(decisions) }

// Warn is the event of a warning.
func (s *summary) Warn(warning string) { s.warn(warning) }

// TicketsPublished is the event of the published tickets.
func (s *summary) TicketsPublished(tickets ...int) { s.ticketsPublished(tickets) }

// Exited is the event of the exit of the Run with err.
func (s *summary) Exited(err error) { s.exited(err) }

// Publish publishes the Run Summary on the issue.
func (s *summary) Publish(ctx context.Context) { s.publish(ctx) }

// StopErr is the error of a Run that stops in stage with cause.
func StopErr(stage Stage, cause ExitCause) error {
	return withCause(cause, stageErr(stage, "frena"))
}

// GateStopErr is the error of a Run that stops in stage because the make
// target target of its Gate failed.
func GateStopErr(stage Stage, target string) error {
	return withGateTarget(target, stageErr(stage, "frena"))
}

// Worktrees is the module of worktrees of a Run, for the external tests that
// run it on the real git repos of gitrepo_test.go.
type Worktrees = worktrees

// NewWorktrees is the module of worktrees of the Run of issue in the
// checkout repoDir.
func NewWorktrees(repoDir string, issue int) *Worktrees {
	return newWorktrees(repoDir, issue)
}

// StageWorktreeErr is the error that prepareWorktree and
// prepareTicketWorktree give the HumanEngineer for err, a failure of
// Worktrees.
func StageWorktreeErr(stage Stage, err error) error {
	return stageWorktreeErr(stage, err)
}

// PreflightWorktreeErr is the error that the preflight gives the
// HumanEngineer for err, a failure of the worktree of the preflight on base.
func PreflightWorktreeErr(base string, err error) error {
	return preflightWorktreeErr(base, err)
}
