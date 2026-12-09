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
// if there are Findings, publishes them on pr and invokes the Implementer to
// correct all of them, verified by the Gate of the ticket. There is a single
// round. It ends in a commit with Factory-Review: done, empty without
// Findings, and pushes it. The comment of the Findings ends saying whether
// they were corrected.
func (r *run) review(ctx context.Context, worktree string, pr PullRequest) error {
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
			s.ReviewFindings = append(s.ReviewFindings, reviewFinding{
				Resume: r.resume, Axis: f.Axis, File: f.File, Line: f.Line, Summary: f.Summary,
			})
		}
	})
	findings := report.Findings

	var fix implementerReport
	if len(findings) > 0 {
		r.publishFindings(ctx, pr, findings, "corrección pendiente.")
		worktree, fix, err = r.correct(ctx, worktree, start, findings)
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
		r.publishFindings(ctx, pr, findings, fmt.Sprintf("sin corregir: el **Run** frenó por %s.", exitOf(err).render()))
		return err
	}
	r.publishFindings(ctx, pr, findings, fmt.Sprintf("corregidos en %s. %s", commit, oneLine(fix.Summary)))
	return nil
}

// correct runs the round in which the Implementer corrects findings on
// worktree, which starts from start. It returns the worktree it left and the
// Report of the Implementer.
func (r *run) correct(ctx context.Context, worktree, start string, findings []finding) (string, implementerReport, error) {
	r.measure(func(s *runSummary) { s.CorrectionRounds++ })
	var fix implementerReport
	worktree, err := r.runAttempts(ctx,
		r.implementerRound(StageReview, "review-implementer", start, findingsBrief(findings), &fix), worktree)
	return worktree, fix, err
}

// endReview commits the end of the review on worktree, with fix, the
// corrections of findings, and pushes it. It returns the short hash of the
// commit.
func (r *run) endReview(ctx context.Context, worktree string, findings []finding, fix implementerReport) (string, error) {
	if err := r.commit(ctx, StageReview, worktree, r.reviewCommitMessage(len(findings), fix)); err != nil {
		return "", err
	}
	commit, err := gitOutput(ctx, worktree, "rev-parse", "--short", "HEAD")
	if err != nil {
		return "", stageErr(StageReview, "no se pudo leer el commit del review: %v", err)
	}
	return commit, r.push(ctx, StageReview, worktree)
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
// review, which corrects count Findings: Refs #<n>, the trailers
// Factory-Run: <n> and Factory-Review: done, and a Behavior-Change: trailer
// for each Behavior Change of the corrections.
func (r *run) reviewCommitMessage(count int, fix implementerReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Refs #%d: review de %s\n\n", r.issue.Number, oneLine(r.issue.Title))
	if count == 0 {
		b.WriteString("El Reviewer no devolvió Findings.\n\n")
	} else {
		fmt.Fprintf(&b, "Corrige los %d Findings del Reviewer. %s\n\n", count, strings.TrimSpace(fix.Summary))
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
// merge-base of worktree with the base branch of the config) and start, the commit worktree is
// on, where a recreated worktree starts.
func (r *run) fixedPoint(ctx context.Context, stage Stage, worktree string) (fixedPoint, start string, err error) {
	if err := git(ctx, r.repoDir, "fetch", "--quiet", "origin"); err != nil {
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
