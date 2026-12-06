package driver

import (
	"context"
	"fmt"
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
// if there are Findings, the Implementer to correct all of them, verified by
// the Gate of the ticket. There is a single round. It ends in a commit with
// Factory-Review: done, empty without Findings, and pushes it.
func (r *run) review(ctx context.Context, worktree string) error {
	fixedPoint, start, err := r.fixedPoint(ctx, StageReview, worktree)
	if err != nil {
		return err
	}

	var report reviewerReport
	worktree, err = r.runAttempts(ctx, r.readOnlyRound(StageReview, RoleReviewer, start,
		briefData{FixedPoint: fixedPoint}, &report), worktree)
	if err != nil {
		return err
	}
	r.measure(func(s *runSummary) {
		for _, f := range report.Findings {
			s.Findings[f.Axis]++
		}
	})

	var fix implementerReport
	if len(report.Findings) > 0 {
		r.measure(func(s *runSummary) { s.CorrectionRounds++ })
		worktree, err = r.runAttempts(ctx,
			r.implementerRound(StageReview, "review-implementer", start, findingsBrief(report.Findings), &fix), worktree)
		if err != nil {
			return err
		}
	}

	if err := r.commit(ctx, StageReview, worktree, r.reviewCommitMessage(len(report.Findings), fix)); err != nil {
		return err
	}
	return r.push(ctx, StageReview, worktree)
}

// readOnlyRound is a round of role, which does not edit code (the Reviewer
// or the PR Writer), in stage: its Attempts are accepted with a valid done
// Report, which they decode into report.
func (r *run) readOnlyRound(stage Stage, role Role, start string, data briefData, report any) attemptRound {
	return attemptRound{
		stage:    stage,
		role:     role,
		audit:    fmt.Sprintf("%s-%s", stage, role),
		start:    start,
		data:     data,
		readOnly: true,
		report:   report,
	}
}

// reviewCommitMessage is the message of the commit that ends the round of
// review: Refs #<n>, the trailers Factory-Run: <n> and Factory-Review: done,
// and a Behavior-Change: trailer for each Behavior Change of the corrections.
func (r *run) reviewCommitMessage(findings int, fix implementerReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Refs #%d: review de %s\n\n", r.issue.Number, oneLine(r.issue.Title))
	if findings == 0 {
		b.WriteString("El Reviewer no devolvió Findings.\n\n")
	} else {
		fmt.Fprintf(&b, "Corrige los %d Findings del Reviewer. %s\n\n", findings, strings.TrimSpace(fix.Summary))
	}
	writeTrailers(&b, r.issue.Number, fix.BehaviorChanges)
	fmt.Fprintf(&b, "%s: %s\n", trailerReview, reviewDone)
	return b.String()
}

// findingsBrief is the Falla `findings` of the Brief of the Implementer in
// the correction round: every Finding of the Reviewer.
func findingsBrief(findings []finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Falla `findings`: el **Reviewer** devolvió %d **Findings** sobre los cambios del **Run**. "+
		"Corregilos todos, sin excepción, y dejá el **Gate** del ticket en verde.\n\n", len(findings))
	for i, f := range findings {
		where := f.File
		if f.Line != nil {
			where = fmt.Sprintf("%s:%d", f.File, *f.Line)
		}
		fmt.Fprintf(&b, "%d. Eje %s, `%s`: %s\n   Sugerencia: %s\n", i+1, f.Axis, where, oneLine(f.Summary), oneLine(f.Suggestion))
	}
	return b.String()
}

// fixedPoint fetches origin and returns the fixed point of the Run (the
// merge-base of worktree with origin/main) and start, the commit worktree is
// on, where a recreated worktree starts.
func (r *run) fixedPoint(ctx context.Context, stage Stage, worktree string) (fixedPoint, start string, err error) {
	if err := git(ctx, r.repoDir, "fetch", "--quiet", "origin"); err != nil {
		return "", "", stageErr(stage, "no se pudo hacer git fetch de origin: %v", err)
	}
	fixedPoint, err = gitOutput(ctx, worktree, "merge-base", "HEAD", mainBranch)
	if err != nil {
		return "", "", stageErr(stage, "no se pudo obtener el punto fijo: %v", err)
	}
	start, err = gitOutput(ctx, worktree, "rev-parse", "HEAD")
	if err != nil {
		return "", "", stageErr(stage, "%v", err)
	}
	return fixedPoint, start, nil
}
