package driver

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// The axes of a Finding.
const (
	axisStandards = "standards"
	axisSpec      = "spec"
)

// reviewerReport is the Report of the Reviewer, once validated.
type reviewerReport struct {
	Status        string    `json:"status"`
	Summary       string    `json:"summary"`
	BlockedReason string    `json:"blocked_reason"`
	Findings      []finding `json:"findings"`
}

// finding is a Finding of the Reviewer. It has no severity: the Implementer
// corrects all of them.
type finding struct {
	Axis       string `json:"axis"`
	File       string `json:"file"`
	Line       *int   `json:"line"`
	Summary    string `json:"summary"`
	Suggestion string `json:"suggestion"`
}

// review runs the Stage of review on worktree, which holds the commit of the
// Implementer: it invokes the Reviewer with the fixed point and the issue and,
// if there are Findings, publishes them on pr and invokes the Implementer to
// correct all of them, verified by the Gate of the ticket. There is a single
// round. It ends in a commit with Factory-Review: done, empty without
// Findings, and pushes it. The comment of the Findings ends saying whether
// they were corrected and, next to each one, what was done with it. The
// Briefs of the Reviewer and of the Implementer of the correction carry the
// Autonomous Decisions of the Run Ledger, of every ticket.
//
// A Resume that finds on pr the Findings of a review of the same commit that
// the Run did not end does not invoke the Reviewer: it corrects those
// Findings and updates their comment, and does not record them again in the
// Run Summary.
func (r *run) review(ctx context.Context, worktree string, pr PullRequest) error {
	fixedPoint, start, err := r.fixedPoint(ctx, StageReview, worktree)
	if err != nil {
		return err
	}

	ledger, err := ReadLedger(ctx, worktree, r.cfg.baseRef(), r.issue.Number, "HEAD")
	if err != nil {
		return stageErr(StageReview, "no se pudo leer el Run Ledger: %v", err)
	}
	decisions := decisionsBrief(ledger.DecisionLog)

	published, resume, reused := r.publishedFindings(ctx, pr, start)
	if reused {
		r.log.InfoContext(ctx, fmt.Sprintf("el review del Resume %d quedó sin terminar sobre el mismo commit: "+
			"se corrigen sus %d Findings publicados, sin invocar al Reviewer.", resume, len(published.Findings)))
	} else {
		size, sizeErr := diffSizeOf(ctx, worktree, fixedPoint)
		if sizeErr != nil {
			return stageErr(StageReview, "no se pudo medir el diff desde el punto fijo: %v", sizeErr)
		}
		var report reviewerReport
		worktree, err = r.runAttempts(ctx, r.readOnlyRound(StageReview, RoleReviewer, start,
			briefData{
				FixedPoint: fixedPoint, Diff: size, ReviewMode: r.cfg.Review.modeFor(size), GreenGate: r.greenGateOn(start),
				Decisions: decisions,
			}, &report), worktree)
		if err != nil {
			return err
		}
		r.summary.reviewed(r.resume, report.Findings)
		published, resume = publishedReview{Commit: start, Findings: report.Findings}, r.resume
	}
	findings := published.Findings
	// publishState publishes the Findings with state and without what was
	// done with each one; publishOutcomes, with it.
	publishOutcomes := func(state string, outcomes map[int]findingOutcome) {
		r.publishFindings(ctx, pr, resume, published, state, outcomes)
	}
	publishState := func(state string) { publishOutcomes(state, nil) }

	var fix implementerReport
	if len(findings) > 0 {
		publishState("corrección pendiente.")
		worktree, fix, err = r.correct(ctx, worktree, start, findings, decisions)
	}
	var commit string
	if err == nil {
		commit, err = r.endReview(ctx, worktree, findings, fix)
	}
	if len(findings) == 0 {
		return err
	}
	if err != nil {
		// Only the short cause: the message of err is for the terminal, with
		// local paths and the end of the log of the Gate.
		publishState(fmt.Sprintf("sin corregir: el **Run** frenó por %s.", exitOf(err).render()))
		return err
	}
	publishOutcomes(fmt.Sprintf("corregidos en %s.", commit), fix.outcomes())
	return nil
}

// greenGateOn returns commit if this invocation ran the Gate green on it, so
// the Brief of the Reviewer says so; empty if it did not, as in a Resume that
// starts at the review.
func (r *run) greenGateOn(commit string) string {
	if r.gates.green(commit) {
		return commit
	}
	return ""
}

// reviewMode is how the Reviewer reviews, as its Brief names it.
type reviewMode string

// The modes of the review.
const (
	// reviewSingleAgent reviews without subagents, in two passes: Standards
	// and then Spec.
	reviewSingleAgent reviewMode = "un agente"
	// reviewTwoAxes reviews with a subagent per axis.
	reviewTwoAxes reviewMode = "dos ejes"
)

// diffSize is the size of the diff since the fixed point.
type diffSize struct {
	// Lines are the added plus the deleted lines; a binary file adds none.
	Lines int
	Files int
}

// modeFor returns the mode of the review of a diff of size: a single agent up
// to SingleAgentMaxLines, inclusive, and two axes above it or when it is zero.
func (c ReviewConfig) modeFor(size diffSize) reviewMode {
	if c.SingleAgentMaxLines > 0 && size.Lines <= c.SingleAgentMaxLines {
		return reviewSingleAgent
	}
	return reviewTwoAxes
}

// diffSizeOf counts, with git diff --numstat, the lines and files changed on
// worktree from fixedPoint to HEAD.
func diffSizeOf(ctx context.Context, worktree, fixedPoint string) (diffSize, error) {
	out, err := gitOutput(ctx, worktree, "diff", "--numstat", fixedPoint, "HEAD")
	if err != nil {
		return diffSize{}, err
	}
	var size diffSize
	for line := range strings.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		size.Files++
		for _, count := range fields[:2] {
			// git marks the counts of a binary file with "-".
			if count == "-" {
				continue
			}
			n, err := strconv.Atoi(count)
			if err != nil {
				return diffSize{}, fmt.Errorf("git diff --numstat devolvió una línea inesperada %q: %w", strings.TrimSpace(line), err)
			}
			size.Lines += n
		}
	}
	return size, nil
}

// correct runs the round in which the Implementer corrects findings on
// worktree, which starts from start, with decisions, the section of the
// Autonomous Decisions already recorded. Its Brief names the protected
// directories of the runtime, and its done Report has to say what was done
// with each Finding. It returns the worktree it left and the Report of the
// Implementer.
func (r *run) correct(ctx context.Context, worktree, start string, findings []finding, decisions string) (string, implementerReport, error) {
	r.summary.correctionStarted()
	var fix implementerReport
	round := r.implementerRound(StageReview, start, nil,
		&fault{kind: faultFindings, origin: originReview, findings: findings, protected: r.runtime.ProtectedDirs()}, &fix)
	round.data.Decisions = decisions
	worktree, err := r.runAttempts(ctx, round, worktree)
	return worktree, fix, err
}

// endReview commits the end of the review on worktree, with fix, the
// corrections of findings, and pushes it. It returns the short hash of the
// commit.
func (r *run) endReview(ctx context.Context, worktree string, findings []finding, fix implementerReport) (string, error) {
	if err := r.record(ctx, worktree, r.reviewEntry(len(findings), fix)); err != nil {
		return "", stageErr(StageReview, "%v", err)
	}
	commit, err := gitOutput(ctx, worktree, "rev-parse", "--short", "HEAD")
	if err != nil {
		return "", stageErr(StageReview, "no se pudo leer el commit del review: %v", err)
	}
	return commit, r.push(ctx, StageReview, 0, worktree)
}

// readOnlyRound is a round of role, which does not edit code (the Reviewer
// or the PR Writer), in stage: its Attempts are accepted with a valid done
// Report, which they decode into report, and its worktree is recreated from
// start.
func (r *run) readOnlyRound(stage Stage, role Role, start string, data briefData, report any) attemptRound {
	return attemptRound{
		stage: stage,
		role:  role,
		data:  data,
		kind:  &readOnlyAttempt{r: r, stage: stage, start: start, rep: report},
	}
}

// reviewEntry is the entry of the Run Ledger of the commit that ends the
// round of review, which corrects count Findings, with the Behavior Changes
// and the Autonomous Decisions of the corrections.
func (r *run) reviewEntry(count int, fix implementerReport) ledgerEntry {
	body := "El Reviewer no devolvió Findings."
	if count > 0 {
		body = fmt.Sprintf("Corrige los %d Findings del Reviewer. %s", count, strings.TrimSpace(fix.Summary))
	}
	return ledgerEntry{
		ref:       r.issue.Number,
		subject:   "review de " + r.issue.Title,
		body:      body,
		changes:   fix.BehaviorChanges,
		origin:    StageReview,
		decisions: fix.AutonomousDecisions,
		review:    true,
	}
}

// fixedPoint fetches origin and returns the fixed point of the Run (the
// merge-base of worktree with the base branch of the config) and start, the commit worktree is
// on, where a recreated worktree starts.
func (r *run) fixedPoint(ctx context.Context, stage Stage, worktree string) (fixedPoint, start string, err error) {
	err = r.operation(ctx, OpFetchBase, stage, 0, func() error {
		return git(ctx, r.repoDir, "fetch", "--quiet", "origin")
	})
	if err != nil {
		return "", "", stageErr(stage, "no se pudo hacer git fetch de origin: %v", err)
	}
	fixedPoint, err = gitOutput(ctx, worktree, "merge-base", "HEAD", r.cfg.baseRef())
	if err != nil {
		return "", "", stageErr(stage, "no se pudo obtener el punto fijo: %v", err)
	}
	start, err = gitOutput(ctx, worktree, "rev-parse", "HEAD")
	if err != nil {
		return "", "", stageErr(stage, "%v", err)
	}
	return fixedPoint, start, nil
}
