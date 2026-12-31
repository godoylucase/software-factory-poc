package driver

import (
	"context"
	"fmt"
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
// commit: it invokes the PR Writer, runs the Gate of the ticket one last time
// and has the pull request of the Run write the title and the final body of
// pr from state and, with the Gate green, mark it ready, without waiting for
// CI. With the Gate red it stops the Run; otherwise, last, it removes the
// worktree.
func (r *run) finishPullRequest(ctx context.Context, worktree string, pr PullRequest, state prState) error {
	fixedPoint, start, err := r.fixedPoint(ctx, StagePR, worktree)
	if err != nil {
		return err
	}
	ledger, err := ReadLedger(ctx, worktree, r.cfg.baseRef(), r.issue.Number, "HEAD")
	if err != nil {
		return stageErr(StagePR, "no se pudo leer el Run Ledger: %v", err)
	}
	state.decisions, state.unrecorded = ledger.Decisions, ledger.Unrecorded

	var report prWriterReport
	worktree, err = r.runAttempts(ctx, r.readOnlyRound(StagePR, RolePRWriter, start,
		briefData{FixedPoint: fixedPoint, BehaviorChanges: ledger.BehaviorChanges}, &report), worktree)
	if err != nil {
		return err
	}

	gate, err := r.gateOutsideAttempt(ctx, StagePR, RolePRWriter, nil, worktree)
	if err != nil {
		return stageErr(StagePR, "%v", err)
	}
	err = r.operation(ctx, OpSyncPR, StagePR, 0, func() error {
		return r.pr().finish(ctx, pr, state, report, gate)
	})
	if err != nil {
		return err
	}
	if gate != nil {
		return withGateTarget(gate.target, stageStopErr(StagePR,
			fmt.Sprintf("el Gate final del ticket está en rojo: falló `make %s` (%v). Log completo: %s\n%s", gate.target, gate.err, gate.logPath, gate.tail),
			fmt.Sprintf("el PR %s queda en draft y el worktree %s para auditar; arreglá la rama y volvé a correr `make factory ISSUE=%d`",
				pr.URL, worktree, r.issue.Number)))
	}
	err = r.operation(ctx, OpRemoveWorktree, StagePR, 0, func() error {
		return r.worktrees.RemoveRun(ctx)
	})
	if err != nil {
		return stageErr(StagePR, "el PR %s quedó listo, pero no se pudo borrar el worktree %s: %v", pr.URL, worktree, err)
	}
	return nil
}
