package driver

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// prWriterReport is the Report of the PR Writer, once validated.
type prWriterReport struct {
	Status      string `json:"status"`
	Title       string `json:"title"`
	Summary     string `json:"summary"`
	Evidence    string `json:"evidence"`
	MergeDanger string `json:"merge_danger"`
}

// finishPullRequest runs the Stage of PR on worktree, which holds the review
// commit: it invokes the PR Writer, sets the title and the body of pr
// (Summary, Evidence, Merge Danger and Closes #<n>), runs the Gate of the
// ticket one last time and marks pr ready, without waiting for CI. Last, it
// removes the worktree.
func (r *run) finishPullRequest(ctx context.Context, worktree string, pr PullRequest) error {
	fixedPoint, start, err := r.fixedPoint(ctx, StagePR, worktree)
	if err != nil {
		return err
	}
	changes, err := gitOutput(ctx, worktree, "log", "--format=%(trailers:key="+trailerBehaviorChange+",valueonly)", fixedPoint+"..HEAD")
	if err != nil {
		return stageErr(StagePR, "no se pudieron leer los trailers Behavior-Change: %v", err)
	}

	var report prWriterReport
	worktree, err = r.runAttempts(ctx, r.readOnlyRound(StagePR, RolePRWriter, start,
		briefData{FixedPoint: fixedPoint, BehaviorChanges: nonEmptyLines(changes)}, &report), worktree)
	if err != nil {
		return err
	}

	if err := r.github.EditPullRequest(ctx, pr.Number, oneLine(report.Title), r.pullRequestBody(report)); err != nil {
		return stageErr(StagePR, "no se pudo escribir el título y el cuerpo del PR %s: %v", pr.URL, err)
	}
	gate, err := runGate(ctx, worktree, r.cfg.Gate, filepath.Join(r.attemptsDir(), "pr", "gate"))
	if err != nil {
		return stageErr(StagePR, "%v", err)
	}
	if gate != nil {
		return withGateTarget(gate.target, stageStopErr(StagePR,
			fmt.Sprintf("el Gate final del ticket está en rojo: falló `make %s` (%v). Log completo: %s\n%s", gate.target, gate.err, gate.logPath, gate.tail),
			fmt.Sprintf("el PR %s queda en draft y el worktree %s para auditar; arreglá la rama y volvé a correr `make factory ISSUE=%d`",
				pr.URL, worktree, r.issue.Number)))
	}
	if err := r.github.MarkReady(ctx, pr.Number); err != nil {
		return stageErr(StagePR, "no se pudo marcar listo el PR %s: %v", pr.URL, err)
	}
	if err := removeWorktree(ctx, r.repoDir, worktree); err != nil {
		return stageErr(StagePR, "el PR %s quedó listo, pero no se pudo borrar el worktree %s: %v", pr.URL, worktree, err)
	}
	return nil
}

// pullRequestBody is the body of the pull request of the Run: what the PR
// Writer wrote and the Closes #<x> lines, which the Driver regenerates.
func (r *run) pullRequestBody(report prWriterReport) string {
	closes := r.closes
	if closes == nil {
		closes = []int{r.issue.Number}
	}
	return fmt.Sprintf("## Summary\n\n%s\n\n## Evidence\n\n%s\n\n## Merge Danger\n\n%s\n\n%s",
		strings.TrimSpace(report.Summary), strings.TrimSpace(report.Evidence), strings.TrimSpace(report.MergeDanger), closesLines(closes))
}

func nonEmptyLines(s string) []string {
	var out []string
	for line := range strings.Lines(s) {
		if l := strings.TrimSpace(line); l != "" {
			out = append(out, l)
		}
	}
	return out
}
