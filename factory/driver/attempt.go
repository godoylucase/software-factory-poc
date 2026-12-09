package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/godoylucase/event-handlers/factory/roles"
)

// attemptOutcome is how an Attempt ended, as the Run Summary records it.
type attemptOutcome string

// The outcomes of an Attempt.
const (
	outcomeOK     attemptOutcome = "ok"
	outcomeFailed attemptOutcome = "failed"
	// outcomeBlocked and outcomeOpenQuestion are the Attempts whose Report
	// came back with blocked or with open_question.
	outcomeBlocked      attemptOutcome = "blocked"
	outcomeOpenQuestion attemptOutcome = "open_question"
)

// failureCause is why an Attempt failed.
type failureCause string

// The causes of a failed Attempt.
const (
	causeGate       failureCause = "gate"
	causeSchema     failureCause = "schema"
	causeTimeout    failureCause = "timeout"
	causeSideEffect failureCause = "side_effect"
	// causeRuntime is a runtime that ended without returning the Report,
	// other than a timeout.
	causeRuntime failureCause = "runtime"
	// causeConflict is a merge of the integration branch in the branch of a
	// ticket that left paths unresolved or conflict markers.
	causeConflict failureCause = "conflict"
)

// attemptRound is a series of Attempts of a Role within a Stage: the
// implementation, the review, the correction of its Findings or the writing
// of the pull request.
type attemptRound struct {
	stage Stage
	role  Role
	// audit is the prefix of the folders of its Attempts under
	// .factory/issue-<n>/attempts/.
	audit string
	// start is the commit a recreated worktree starts from.
	start string
	// ticket is the sub-issue the round works on in a Run with a Breakdown;
	// nil in a Direct Run and in the review and PR Stages, whose ticket is
	// the issue of the Run.
	ticket *Issue
	// data is what the Brief carries besides the fixed sections the round
	// fills in.
	data briefData
	// findings is the Falla `findings` every Attempt of the round carries;
	// empty outside the correction round.
	findings string
	// first is the Falla of the first Attempt of the round, when what the
	// round fixes failed before it: the merge of the integration branch.
	first string
	// recreate, if set, recreates the worktree of the round after a
	// forbidden side effect instead of recreating it from start.
	recreate func(ctx context.Context) (string, error)
	// readOnly says that the Role does not edit code, so its worktree has to
	// stay clean.
	readOnly bool
	// report receives the Report of the Attempt, once validated.
	report any
	// accept decides on a valid Report that is not blocked: it returns how
	// the Attempt ended, or the error that stops the Run. nil accepts every
	// such Report.
	accept func(ctx context.Context, a attempt) (attemptResult, error)
}

// failure is the Falla section of the Brief of an Attempt of the round after
// the failure of the previous one (empty in the first Attempt).
func (round attemptRound) failure(previous string) string {
	switch {
	case round.findings == "":
		return previous
	case previous == "":
		return round.findings
	default:
		return round.findings + "\n\n" + previous
	}
}

// attemptFailure is a failed Attempt. If the Stage has Attempts left, the
// next one gets its brief.
type attemptFailure struct {
	cause failureCause
	// target is the make target that failed, when cause is gate.
	target string
	// detail says what failed, for the exit message.
	detail string
	// brief is the Falla section of the Brief of the next Attempt.
	brief string
	// recreate says that the next Attempt starts from a worktree recreated
	// from the branch, because the Attempt had a forbidden side effect.
	recreate bool
}

// attemptResult is how an Attempt ended: its outcome and, if it failed, its
// failure. The zero value is an Attempt without outcome, because the Run
// stopped before it got one, or one whose decision is not over yet.
type attemptResult struct {
	outcome attemptOutcome
	failure *attemptFailure
}

// endedWith is the result of an Attempt that ended with outcome, without a
// failure.
func endedWith(outcome attemptOutcome) attemptResult {
	return attemptResult{outcome: outcome}
}

// attempt is one Attempt of a round, once its Atomic Agent returned.
type attempt struct {
	round    attemptRound
	n        int
	dir      string
	worktree string
	invoked  invoked
}

// end records the end of Attempt n of round: its result in the Run Summary
// and in the log or, if it got no outcome, err, the error that stopped the
// Run, in the log only.
func (r *run) end(ctx context.Context, round attemptRound, n int, res attemptResult, err error) {
	attrs := r.attemptAttrs(round, n)
	if res.outcome == "" {
		attrs = append(attrs, slog.String("outcome", "error"), slog.String("error", err.Error()))
		r.log.InfoContext(ctx, "termina el Attempt", attrs...)
		return
	}
	rec := attemptRecord{Stage: round.stage, Resume: r.resume, Attempt: n, Role: round.role, Outcome: res.outcome}
	if round.ticket != nil {
		rec.Ticket = round.ticket.Number
	}
	attrs = append(attrs, slog.String("outcome", string(res.outcome)))
	if f := res.failure; f != nil {
		rec.Cause, rec.Target = f.cause, f.target
		attrs = append(attrs, slog.String("cause", string(f.cause)))
		if f.target != "" {
			attrs = append(attrs, slog.String("target", f.target))
		}
	}
	r.measure(func(s *runSummary) { s.Attempts = append(s.Attempts, rec) })
	r.log.InfoContext(ctx, "termina el Attempt", attrs...)
}

// attemptAttrs are the attributes of the lines of the log of Attempt n of
// round: its Stage, its Role, its ticket and its Resume.
func (r *run) attemptAttrs(round attemptRound, n int) []any {
	ticket := r.issue.Number
	if round.ticket != nil {
		ticket = round.ticket.Number
	}
	return []any{
		slog.String("stage", string(round.stage)),
		slog.String("role", string(round.role)),
		slog.Int("ticket", ticket),
		slog.Int("attempt", n),
		slog.Int("resume", r.resume),
	}
}

// measure applies f to the Run Summary and logs, with level warn, each
// warning f adds to it. The tickets of a Breakdown run in parallel, so every
// change of the Run Summary while they run goes through it.
func (r *run) measure(f func(s *runSummary)) {
	r.summaryMu.Lock()
	defer r.summaryMu.Unlock()
	before := len(r.summary.Warnings)
	f(r.summary)
	for _, w := range r.summary.Warnings[before:] {
		r.log.Warn(w)
	}
}

// fail is the result of Attempt a, failed with failure. The brief of failure
// carries the Report of the Attempt, if there was one.
func (a attempt) fail(failure attemptFailure) attemptResult {
	failure.brief += previousReportBrief(a.invoked.report)
	return attemptResult{outcome: outcomeFailed, failure: &failure}
}

// runAttempts runs the Attempts of round, within the Attempts of the config
// for its Stage, until one is accepted. It returns the worktree it left, or
// the error that stops the Run.
func (r *run) runAttempts(ctx context.Context, round attemptRound, worktree string) (string, error) {
	maxAttempts := r.cfg.Attempts(round.stage)
	failed := attemptFailure{brief: round.first}
	for n := 1; n <= maxAttempts; n++ {
		failure, err := r.runAttempt(ctx, round, worktree, n, round.failure(failed.brief))
		if err != nil {
			return worktree, err
		}
		if failure == nil {
			return worktree, nil
		}
		failed = *failure
		if failed.recreate && n < maxAttempts {
			if worktree, err = r.recreate(ctx, round); err != nil {
				return worktree, err
			}
		}
	}
	return worktree, r.exhausted(round.stage, round.role, maxAttempts, failed, worktree)
}

// recreate recreates the worktree of round: as round.recreate says, or from
// its start: the worktree of its ticket, or the worktree of the Run.
func (r *run) recreate(ctx context.Context, round attemptRound) (string, error) {
	if round.recreate != nil {
		return round.recreate(ctx)
	}
	if round.ticket != nil {
		return r.prepareTicketWorktree(ctx, round.stage, round.ticket.Number, round.start)
	}
	return r.prepareWorktree(ctx, round.stage, round.start)
}

// runAttempt runs Attempt n of round, with failure as the Falla of its Brief,
// and keeps its audit under .factory/issue-<n>/attempts/. It returns the
// failure of the Attempt, or the error that stops the Run.
func (r *run) runAttempt(ctx context.Context, round attemptRound, worktree string, n int, failure string) (*attemptFailure, error) {
	def, err := roles.Get(string(round.role))
	if err != nil {
		return nil, stageErr(round.stage, "%v", err)
	}
	data := round.data
	data.Instructions = def.Prompt
	data.Attempt = n
	data.MaxAttempts = r.cfg.Attempts(round.stage)
	data.Ticket = r.issue
	data.Parent = r.issue
	data.Direct = r.breakdown == nil
	if round.ticket != nil {
		data.Ticket = *round.ticket
	}
	data.Failure = failure
	data.BaseRef = r.cfg.baseRef()
	data.ContextPointers = r.cfg.ContextPointers
	brief, err := renderBrief(def, data)
	if err != nil {
		return nil, stageErr(round.stage, "%v", err)
	}
	dir := filepath.Join(r.attemptsDir(), fmt.Sprintf("%s-%d", round.audit, n))
	r.log.InfoContext(ctx, "empieza el Attempt", r.attemptAttrs(round, n)...)
	inv, err := r.invoke(ctx, round.stage, round.role, n, dir, worktree, brief, def.Schema)
	var res attemptResult
	if err == nil {
		res, err = r.classify(ctx, attempt{round: round, n: n, dir: dir, worktree: worktree, invoked: inv}, def.Schema)
	}
	r.end(ctx, round, n, res, err)
	if err != nil {
		return nil, err
	}
	return res.failure, nil
}

// classify decides how Attempt a ended: a forbidden side effect, a timeout, a
// Report the runtime did not return or that is out of schema, blocked, or
// what round.accept says. An error stops the Run, with the result of the
// Attempt if it got one.
func (r *run) classify(ctx context.Context, a attempt, schema []byte) (attemptResult, error) {
	stage, role, n := a.round.stage, a.round.role, a.n
	if a.invoked.moved != "" {
		return a.fail(a.sideEffect(a.invoked.moved)), nil
	}
	if a.round.readOnly {
		status, err := gitOutput(ctx, a.worktree, "status", "--porcelain", "--untracked-files=all")
		if err != nil {
			return attemptResult{}, attemptErr(stage, n, "%v", err)
		}
		if status != "" {
			return a.fail(a.sideEffect(fmt.Sprintf("el %s dejó cambios en el worktree: %s", role.title(), oneLine(status)))), nil
		}
	}
	if a.invoked.timedOut {
		detail := fmt.Sprintf("venció el timeout de %s del %s", a.invoked.timeout, role.title())
		return a.fail(attemptFailure{
			cause:  causeTimeout,
			detail: detail,
			brief:  fmt.Sprintf("Falla `timeout` del Attempt %d: %s sin que devolviera su **Report**.", n, detail),
		}), nil
	}
	if err := a.invoked.runtimeErr; err != nil {
		failure := attemptFailure{
			cause:  causeRuntime,
			detail: fmt.Sprintf("el runtime %s no devolvió el Report del %s: %v", r.runtimeName, role.title(), err),
			brief:  fmt.Sprintf("Falla `runtime` del Attempt %d: el runtime terminó sin devolver tu **Report** (%v).", n, err),
		}
		if _, retry := errors.AsType[*RetryableError](err); retry {
			return a.fail(failure), nil
		}
		return a.fail(failure), r.runtimeFailed(stage, n, failure.detail, a.worktree)
	}
	if err := validateReport(schema, a.invoked.report, a.round.report); err != nil {
		return a.fail(attemptFailure{
			cause: causeSchema,
			detail: fmt.Sprintf("el Report del %s está fuera de schema (%v); Report completo: %s",
				role.title(), err, filepath.Join(a.dir, "report.json")),
			brief: fmt.Sprintf("Falla `schema` del Attempt %d: tu **Report** no cumple el schema de tu **Role** (%v).", n, err),
		}), nil
	}
	var env envelope
	if err := json.Unmarshal(a.invoked.report, &env); err != nil {
		return attemptResult{}, attemptErr(stage, n, "el Report no se pudo leer: %v", err)
	}
	if env.Status == statusBlocked {
		r.measure(func(s *runSummary) { s.Blocked++ })
		return endedWith(outcomeBlocked), r.blocked(stage, role, n, env.BlockedReason, a.worktree)
	}
	if a.round.accept != nil {
		return a.round.accept(ctx, a)
	}
	return endedWith(outcomeOK), nil
}

// sideEffect is the failure of Attempt a for a forbidden side effect: the
// next Attempt starts from a recreated worktree.
func (a attempt) sideEffect(detail string) attemptFailure {
	rule := "Commit, checkout y los demás efectos laterales prohibidos son trabajo del **Driver**. " +
		"Tu worktree se recreó a partir de la rama, así que las ediciones de ese Attempt se perdieron."
	if a.round.readOnly {
		rule = fmt.Sprintf("El **%s** no edita código ni tiene otro efecto lateral. Tu worktree se recreó a partir de la rama.",
			a.round.role.title())
	}
	return attemptFailure{
		cause:    causeSideEffect,
		detail:   detail,
		recreate: true,
		brief:    fmt.Sprintf("Falla `side_effect` del Attempt %d: %s. %s", a.n, detail, rule),
	}
}

// exhausted is the error of a Stage whose role used up its maxAttempts, the
// last one with failed.
func (r *run) exhausted(stage Stage, role Role, maxAttempts int, failed attemptFailure, worktree string) error {
	err := withCause(exitCause(failed.cause), stopErr(stage, maxAttempts,
		fmt.Sprintf("se agotaron los %d Attempts del %s; el último falló por `%s`: %s", maxAttempts, role.title(), failed.cause, failed.detail),
		fmt.Sprintf("revisá el worktree %s, que queda para auditar, y la auditoría de cada Attempt en %s; "+
			"destrabá la causa y volvé a correr `make factory ISSUE=%d` para retomar el Run",
			worktree, r.attemptsDir(), r.issue.Number)))
	if failed.cause == causeGate {
		return withGateTarget(failed.target, err)
	}
	return err
}

// runtimeFailed is the error of a Run that stops in Attempt n of stage
// because the runtime failed without the Report in a way every Attempt would
// repeat, as detail says.
func (r *run) runtimeFailed(stage Stage, n int, detail, worktree string) error {
	return withCause(exitCause(causeRuntime), stopErr(stage, n,
		fmt.Sprintf("falla `runtime`, que otro Attempt repetiría: %s", detail),
		fmt.Sprintf("revisá la config del Driver (el ejecutable, el modelo y el effort del runtime %s) y el adapter del runtime, "+
			"que no llegó a devolver el Report (el worktree %s queda para auditar); corregí la causa y volvé a correr "+
			"`make factory ISSUE=%d` para retomar el Run", r.runtimeName, worktree, r.issue.Number)))
}

// blocked is the error of a Run that stops because role returned blocked in
// Attempt n of stage.
func (r *run) blocked(stage Stage, role Role, n int, reason, worktree string) error {
	return withCause(exitBlocked, stopErr(stage, n,
		fmt.Sprintf("el %s devolvió `blocked`: %s", role.title(), reason),
		fmt.Sprintf("resolvé lo que lo trabó (el worktree %s queda para auditar) y volvé a correr `make factory ISSUE=%d` para retomar el Run",
			worktree, r.issue.Number)))
}

// invoked is what one invocation of an Atomic Agent left.
type invoked struct {
	// report is the raw Report; nil if the runtime returned none.
	report []byte
	// timedOut says that the timeout of the Role elapsed.
	timedOut bool
	timeout  time.Duration
	// runtimeErr is the error of a runtime that did not return the Report,
	// other than a timeout.
	runtimeErr error
	// moved says what the agent changed of HEAD or the branch; empty if
	// nothing.
	moved string
}

// invoke runs Attempt n of role in stage on worktree with brief: it keeps the
// audit of the Attempt in dir, applies the timeout of the Role, adds the
// tokens to the Run Summary and checks that HEAD and the branch did not
// change. Its error stops the Run.
func (r *run) invoke(ctx context.Context, stage Stage, role Role, n int, dir, worktree, brief string, schema []byte) (invoked, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return invoked{}, stageErr(stage, "no se pudo crear %s: %v", dir, err)
	}
	if err := writeAudit(dir, "brief.md", []byte(brief)); err != nil {
		return invoked{}, err
	}
	before, err := headOf(ctx, worktree)
	if err != nil {
		return invoked{}, attemptErr(stage, n, "%v", err)
	}
	settings := r.cfg.Role(role, r.runtimeName)
	tr := openTranscript(filepath.Join(dir, transcriptFile))
	attemptCtx, cancel := context.WithTimeout(ctx, settings.Timeout)
	res, invokeErr := r.runtime.Invoke(attemptCtx, Invocation{
		Role:       role,
		Brief:      brief,
		Schema:     schema,
		Model:      settings.Model,
		Effort:     settings.Effort,
		Timeout:    settings.Timeout,
		Worktree:   worktree,
		Transcript: tr,
	})
	timedOut := errors.Is(attemptCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
	cancel()
	if err := tr.close(); err != nil {
		warning := fmt.Sprintf("no se pudo escribir el transcript del Attempt %d del Resume %d del %s (%v): el Attempt sigue igual",
			n, r.resume, role, err)
		r.measure(func(s *runSummary) { s.Warnings = append(s.Warnings, warning) })
	}
	if ctx.Err() != nil {
		return invoked{}, stopErr(stage, n,
			fmt.Sprintf("se canceló el Run mientras corría el %s: %v", role.title(), ctx.Err()),
			fmt.Sprintf("volvé a correr `make factory ISSUE=%d` para retomar el Run", r.issue.Number))
	}
	r.measure(func(s *runSummary) { s.addTokens(role, r.runtimeName, settings.Model, r.resume, n, res.Tokens) })
	tokens, err := json.Marshal(res.Tokens)
	if err != nil {
		return invoked{}, err
	}
	if err := writeAudit(dir, "tokens.json", tokens); err != nil {
		return invoked{}, err
	}
	if res.Report != nil {
		if err := writeAudit(dir, "report.json", res.Report); err != nil {
			return invoked{}, err
		}
	}
	after, err := headOf(ctx, worktree)
	if err != nil {
		return invoked{}, attemptErr(stage, n, "%v", err)
	}
	inv := invoked{report: res.Report, timedOut: timedOut, timeout: settings.Timeout}
	if invokeErr != nil && !timedOut {
		inv.runtimeErr = invokeErr
	}
	if after != before {
		inv.moved = fmt.Sprintf("el %s cambió %s (antes %s, después %s)", role.title(), after.changed(before), before, after)
	}
	return inv, nil
}

// previousReportBrief is the part of the Falla of the next Attempt that
// carries report, the Report of the Attempt that failed; empty if there was
// none.
func previousReportBrief(report []byte) string {
	trimmed := strings.TrimSpace(string(report))
	if trimmed == "" {
		return ""
	}
	return fmt.Sprintf("\n\nReport del Attempt anterior:\n\n```json\n%s\n```\n", trimmed)
}

// envelope is what every Report shares.
type envelope struct {
	Status        string `json:"status"`
	BlockedReason string `json:"blocked_reason"`
}
