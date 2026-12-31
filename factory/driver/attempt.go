package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/roles"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// Outcome is how an Attempt ended, as the Run Summary records it, and how an
// Attempt, a Gate or an Operation ended, as driver.log records it.
type Outcome string

// The outcomes of an Attempt. A Gate and an Operation end with OutcomeOK,
// OutcomeFailed or LogOutcomeError.
const (
	OutcomeOK     Outcome = "ok"
	OutcomeFailed Outcome = "failed"
	// OutcomeBlocked and OutcomeOpenQuestion are the Attempts whose Report
	// came back with blocked or with open_question.
	OutcomeBlocked      Outcome = "blocked"
	OutcomeOpenQuestion Outcome = "open_question"
)

// FailureCause is why an Attempt failed, as the Run Summary records it.
type FailureCause string

// The causes of a failed Attempt.
const (
	CauseGate       FailureCause = "gate"
	CauseSchema     FailureCause = "schema"
	CauseTimeout    FailureCause = "timeout"
	CauseSideEffect FailureCause = "side_effect"
	// CauseRuntime is a runtime that ended without returning the Report,
	// other than a timeout.
	CauseRuntime FailureCause = "runtime"
	// CauseConflict is a merge of the integration branch in the branch of a
	// ticket that left paths unresolved or conflict markers.
	CauseConflict FailureCause = "conflict"
)

// attemptRound is a series of Attempts of a Role within a Stage: the
// implementation, the review, the correction of its Findings, the
// integration or the writing of the pull request.
type attemptRound struct {
	stage Stage
	role  Role
	// ticket is the sub-issue the round works on in a Run with a Breakdown;
	// nil in a Direct Run and in the review and PR Stages, whose ticket is
	// the issue of the Run.
	ticket *Issue
	// data is what the Brief carries besides the fixed sections the round
	// fills in.
	data briefData
	// initial is the Falla the round starts with, if any: the Findings of
	// the Reviewer, which every Attempt of the correction round carries, or
	// the merge of the integration branch, which only the first Attempt
	// carries.
	initial *fault
	// kind is what is particular to the Attempts of the round.
	kind attemptKind
}

// attemptKind is what an Attempt of a kind does around its Atomic Agent; the
// timeout, the check of HEAD, the schema, blocked, the audit and the Run
// Summary are the common path of runAttempts and classify.
type attemptKind interface {
	// report is where the Report of the Attempt is decoded, once validated.
	report() any
	// check looks for the forbidden side effects of Attempt a right after
	// its agent: it returns the Falla side_effect, or nil if there is none.
	check(ctx context.Context, a attempt) (*fault, error)
	// settle decides on Attempt a, whose Report is valid and not blocked:
	// it returns how the Attempt ended, or the error that stops the Run.
	settle(ctx context.Context, a attempt) (attemptResult, error)
	// recreate recreates the worktree of the round after a forbidden side
	// effect and returns it.
	recreate(ctx context.Context) (string, error)
}

// attemptResult is how an Attempt ended: its outcome and, if it failed, its
// Falla, which the next Attempt gets if the Stage has Attempts left. The
// zero value is an Attempt without outcome, because the Run stopped before
// it got one.
type attemptResult struct {
	outcome Outcome
	failure *fault
}

// endedWith is the result of an Attempt that ended with outcome, without a
// failure.
func endedWith(outcome Outcome) attemptResult {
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

// end records the end of Attempt n of round, which started at started and
// whose agent left inv: its result in the Run Summary, with its duration, its
// turns and its tools, and in the log or, if it got no outcome, err, the
// error that stopped the Run, in the log only.
func (r *run) end(ctx context.Context, round attemptRound, n int, started time.Time, inv invoked, res attemptResult, err error) {
	lasted := r.endWork(round.stage, started)
	attrs := r.attemptAttrs(round, n)
	if res.outcome == "" {
		attrs = append(attrs, slog.String(AttrOutcome, string(LogOutcomeError)), slog.String(AttrError, err.Error()))
		r.log.InfoContext(ctx, MsgAttemptEnds, attrs...)
		return
	}
	rec := RunAttempt{
		Stage: round.stage, Resume: r.resume, Ticket: round.ticketNumber(), Attempt: n, Role: round.role,
		Outcome: res.outcome, Seconds: &lasted, Turns: inv.turns, Tools: inv.tools,
	}
	attrs = append(attrs, slog.String(AttrOutcome, string(res.outcome)))
	if f := res.failure; f != nil {
		rec.Cause, rec.Target = f.cause(), f.target()
		attrs = append(attrs, slog.String(AttrCause, string(f.cause())))
		if f.target() != "" {
			attrs = append(attrs, slog.String(AttrTarget, f.target()))
		}
	}
	r.summary.attemptEnded(rec)
	r.log.InfoContext(ctx, MsgAttemptEnds, attrs...)
}

// attemptAttrs are the attributes of the lines of the log of Attempt n of
// round: its Stage, its Role, its ticket and its Resume.
func (r *run) attemptAttrs(round attemptRound, n int) []any {
	return []any{
		slog.String(AttrStage, string(round.stage)),
		slog.String(AttrRole, string(round.role)),
		slog.Int(AttrTicket, r.ticketOf(round)),
		slog.Int(AttrAttempt, n),
		slog.Int(AttrResume, r.resume),
	}
}

// audit names Attempt n of round, 0 for a Gate outside an Attempt, for its
// folders in workspace: with the same attributes as its lines of the log.
func (r *run) audit(round attemptRound, n int) workspace.Attempt {
	return workspace.Attempt{
		Stage:  string(round.stage),
		Role:   string(round.role),
		Ticket: r.ticketOf(round),
		N:      n,
		Resume: r.resume,
	}
}

// ticketNumber is the sub-issue of round in a Run with a Breakdown, as the Run
// Summary records it: 0 without ticket, for the issue of the Run.
func (round attemptRound) ticketNumber() int {
	if round.ticket != nil {
		return round.ticket.Number
	}
	return 0
}

// startWork reads the clock and records in the Run Summary that an Attempt or
// a Gate of stage started; it returns when.
func (r *run) startWork(stage Stage) time.Time {
	started := r.clock()
	r.summary.workStarted(stage, started)
	return started
}

// endWork reads the clock and records in the Run Summary that an Attempt or a
// Gate of stage that started at started ended; it returns how many seconds it
// lasted.
func (r *run) endWork(stage Stage, started time.Time) int64 {
	ended := r.clock()
	r.summary.workEnded(stage, ended)
	return seconds(ended.Sub(started))
}

// ticketOf is the number of the ticket of round: its sub-issue in a Run with
// a Breakdown, or else the issue of the Run.
func (r *run) ticketOf(round attemptRound) int {
	if round.ticket != nil {
		return round.ticket.Number
	}
	return r.issue.Number
}

// fail is the result of Attempt a, failed with f. The Falla comes from a and
// carries its Report, if there was one.
func (a attempt) fail(f fault) attemptResult {
	f.origin, f.attempt, f.role = originAttempt, a.n, a.round.role
	f.report = a.invoked.report
	return attemptResult{outcome: OutcomeFailed, failure: &f}
}

// runAttempts runs the Attempts of round, within the Attempts of the config
// for its Stage, until one is accepted. It returns the worktree it left, or
// the error that stops the Run. Every Brief carries the agreements of the
// triage and the questions and answers of the round: if they cannot be read,
// the Run stops without any Attempt.
func (r *run) runAttempts(ctx context.Context, round attemptRound, worktree string) (string, error) {
	agreements, answers, err := r.roundComments(ctx, round)
	if err != nil {
		return worktree, err
	}
	round.data.Agreements, round.data.Answers = agreements, answers
	maxAttempts := r.cfg.Attempts(round.stage)
	var failed *fault
	for n := 1; n <= maxAttempts; n++ {
		failure, err := r.runAttempt(ctx, round, worktree, n, failureBrief(round.initial, failed))
		if err != nil {
			return worktree, err
		}
		if failure == nil {
			return worktree, nil
		}
		failed = failure
		// A forbidden side effect: the next Attempt starts from a worktree
		// recreated from the branch.
		if failed.kind == faultSideEffect && n < maxAttempts {
			if worktree, err = round.kind.recreate(ctx); err != nil {
				return worktree, err
			}
		}
	}
	return worktree, r.exhausted(round.stage, round.role, maxAttempts, failed, worktree)
}

// runAttempt runs Attempt n of round, with failure as the Falla of its Brief,
// and keeps its audit under .factory/issue-<n>/attempts/. It returns the
// failure of the Attempt, or the error that stops the Run.
func (r *run) runAttempt(ctx context.Context, round attemptRound, worktree string, n int, failure string) (*fault, error) {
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
	data.AutonomyPolicy = autonomyFile
	brief, err := renderBrief(def, data)
	if err != nil {
		return nil, stageErr(round.stage, "%v", err)
	}
	dir := r.ws.AttemptDir(r.audit(round, n))
	r.log.InfoContext(ctx, MsgAttemptStarts, r.attemptAttrs(round, n)...)
	started := r.startWork(round.stage)
	inv, err := r.invoke(ctx, round, n, dir, worktree, brief, def.Schema)
	var res attemptResult
	if err == nil {
		res, err = r.classify(ctx, attempt{round: round, n: n, dir: dir, worktree: worktree, invoked: inv}, def.Schema)
	}
	r.end(ctx, round, n, started, inv, res, err)
	if err != nil {
		return nil, err
	}
	return res.failure, nil
}

// classify decides how Attempt a ended: HEAD or the branch moved, a forbidden
// side effect its kind finds, a timeout, a Report the runtime did not return
// or that is out of schema, blocked, or what its kind settles. An error stops
// the Run, with the result of the Attempt if it got one.
func (r *run) classify(ctx context.Context, a attempt, schema []byte) (attemptResult, error) {
	stage, role, n := a.round.stage, a.round.role, a.n
	if a.invoked.moved != "" {
		return a.fail(a.sideEffect(a.invoked.moved)), nil
	}
	if a.invoked.policy != "" {
		return a.fail(a.sideEffect(a.invoked.policy)), nil
	}
	effect, err := a.round.kind.check(ctx, a)
	if err != nil {
		return attemptResult{}, err
	}
	if effect != nil {
		return a.fail(*effect), nil
	}
	if a.invoked.timedOut {
		return a.fail(fault{kind: faultTimeout, timeout: a.invoked.timeout}), nil
	}
	if err := a.invoked.runtimeErr; err != nil {
		res := a.fail(fault{kind: faultRuntime, runtime: r.runtimeName, err: err})
		if _, retry := errors.AsType[*RetryableError](err); retry {
			return res, nil
		}
		return res, r.runtimeFailed(stage, n, res.failure.detail(), a.worktree)
	}
	if err := validateReport(schema, a.invoked.report, a.round.kind.report()); err != nil {
		return a.fail(fault{kind: faultSchema, err: err, reportPath: filepath.Join(a.dir, workspace.ReportFile)}), nil
	}
	var env envelope
	if err := json.Unmarshal(a.invoked.report, &env); err != nil {
		return attemptResult{}, attemptErr(stage, n, "el Report no se pudo leer: %v", err)
	}
	if env.Status == statusBlocked {
		return endedWith(OutcomeBlocked), r.blocked(stage, role, n, env.BlockedReason, a.worktree)
	}
	return a.round.kind.settle(ctx, a)
}

// sideEffect is the Falla of Attempt a for the forbidden side effect effect:
// the next Attempt starts from a recreated worktree.
func (a attempt) sideEffect(effect string) fault {
	return fault{kind: faultSideEffect, effect: effect, readOnly: !a.round.role.Edits()}
}

// readOnlyAttempt is an Attempt of a Role that does not edit code, the
// Reviewer or the PR Writer: its worktree has to stay clean, and it accepts
// every valid Report that is not blocked.
type readOnlyAttempt struct {
	r     *run
	stage Stage
	// start is the commit a recreated worktree starts from.
	start string
	// rep receives the Report of the Attempt.
	rep any
}

func (k *readOnlyAttempt) report() any { return k.rep }

// check fails the Attempt when its agent left changes in the worktree.
func (k *readOnlyAttempt) check(ctx context.Context, a attempt) (*fault, error) {
	status, err := gitOutput(ctx, a.worktree, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return nil, attemptErr(a.round.stage, a.n, "%v", err)
	}
	if status == "" {
		return nil, nil
	}
	f := a.sideEffect(fmt.Sprintf("el %s dejó cambios en el worktree: %s", a.round.role.title(), oneLine(status)))
	return &f, nil
}

func (k *readOnlyAttempt) settle(context.Context, attempt) (attemptResult, error) {
	return endedWith(OutcomeOK), nil
}

// recreate recreates the worktree of the Run from start.
func (k *readOnlyAttempt) recreate(ctx context.Context) (string, error) {
	return k.r.prepareWorktree(ctx, k.stage, k.start)
}

// exhausted is the error of a Stage whose role used up its maxAttempts, the
// last one with failed.
func (r *run) exhausted(stage Stage, role Role, maxAttempts int, failed *fault, worktree string) error {
	if failed == nil {
		failed = &fault{}
	}
	err := withCause(ExitCause(failed.cause()), stopErr(stage, maxAttempts,
		fmt.Sprintf("se agotaron los %d Attempts del %s; el último falló por `%s`: %s", maxAttempts, role.title(), failed.cause(), failed.detail()),
		fmt.Sprintf("revisá el worktree %s, que queda para auditar, y la auditoría de cada Attempt en %s; "+
			"destrabá la causa y volvé a correr `make factory ISSUE=%d` para retomar el Run",
			worktree, r.attemptsDir(), r.issue.Number)))
	if failed.cause() == CauseGate {
		return withGateTarget(failed.target(), err)
	}
	return err
}

// runtimeFailed is the error of a Run that stops in Attempt n of stage
// because the runtime failed without the Report in a way every Attempt would
// repeat, as detail says.
func (r *run) runtimeFailed(stage Stage, n int, detail, worktree string) error {
	return withCause(ExitCause(CauseRuntime), stopErr(stage, n,
		fmt.Sprintf("falla `runtime`, que otro Attempt repetiría: %s", detail),
		fmt.Sprintf("revisá la config del Driver (el ejecutable, el modelo y el effort del runtime %s) y el adapter del runtime, "+
			"que no llegó a devolver el Report (el worktree %s queda para auditar); corregí la causa y volvé a correr "+
			"`make factory ISSUE=%d` para retomar el Run", r.runtimeName, worktree, r.issue.Number)))
}

// blocked is the error of a Run that stops because role returned blocked in
// Attempt n of stage.
func (r *run) blocked(stage Stage, role Role, n int, reason, worktree string) error {
	return withCause(ExitBlocked, stopErr(stage, n,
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
	// policy says what the agent changed of the Autonomy Policy at the root
	// of the worktree; empty if nothing.
	policy string
	// turns and tools are what the runtime reported of the agent; nil if it
	// did not.
	turns *int
	tools map[string]int
}

// invoke runs Attempt n of round on worktree with brief: it keeps the audit
// of the Attempt in dir, applies the timeout of the Role, adds the tokens to
// the Run Summary and checks that HEAD and the branch did not change. Its
// error stops the Run.
func (r *run) invoke(ctx context.Context, round attemptRound, n int, dir, worktree, brief string, schema []byte) (invoked, error) {
	stage, role := round.stage, round.role
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return invoked{}, stageErr(stage, "no se pudo crear %s: %v", dir, err)
	}
	if err := writeAudit(dir, workspace.BriefFile, []byte(brief)); err != nil {
		return invoked{}, err
	}
	before, err := headOf(ctx, worktree)
	if err != nil {
		return invoked{}, attemptErr(stage, n, "%v", err)
	}
	policyBefore, err := readPolicy(worktree)
	if err != nil {
		return invoked{}, attemptErr(stage, n, "%v", err)
	}
	settings := r.cfg.Role(role, r.runtimeName)
	tr := openTranscript(filepath.Join(dir, workspace.TranscriptFile))
	attemptCtx, cancel := context.WithTimeout(ctx, settings.Timeout)
	res, invokeErr := r.runtime.Invoke(attemptCtx, Invocation{
		Role:       role,
		Edits:      role.Edits(),
		Ticket:     r.ticketOf(round),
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
		r.summary.warn(fmt.Sprintf("no se pudo escribir el transcript del Attempt %d del Resume %d del %s (%v): el Attempt sigue igual",
			n, r.resume, role, err))
	}
	if ctx.Err() != nil {
		return invoked{}, stopErr(stage, n,
			fmt.Sprintf("se canceló el Run mientras corría el %s: %v", role.title(), ctx.Err()),
			fmt.Sprintf("volvé a correr `make factory ISSUE=%d` para retomar el Run", r.issue.Number))
	}
	r.summary.tokensSpent(role, r.runtimeName, settings.Model, r.resume, n, res.Tokens)
	tokens, err := json.Marshal(res.Tokens)
	if err != nil {
		return invoked{}, err
	}
	if err := writeAudit(dir, workspace.TokensFile, tokens); err != nil {
		return invoked{}, err
	}
	if res.Report != nil {
		if err := writeAudit(dir, workspace.ReportFile, res.Report); err != nil {
			return invoked{}, err
		}
	}
	after, err := headOf(ctx, worktree)
	if err != nil {
		return invoked{}, attemptErr(stage, n, "%v", err)
	}
	inv := invoked{report: res.Report, timedOut: timedOut, timeout: settings.Timeout, turns: res.Turns, tools: res.Tools}
	if invokeErr != nil && !timedOut {
		inv.runtimeErr = invokeErr
	}
	if after != before {
		inv.moved = fmt.Sprintf("el %s cambió %s (antes %s, después %s)", role.title(), after.changed(before), before, after)
	}
	policyAfter, err := readPolicy(worktree)
	if err != nil {
		return invoked{}, attemptErr(stage, n, "%v", err)
	}
	inv.policy = policyAfter.changed(policyBefore, role)
	return inv, nil
}

// policyState is the Autonomy Policy at the root of a worktree at one moment:
// whether it is there and its content.
type policyState struct {
	present bool
	content string
}

// readPolicy reads the Autonomy Policy at the root of worktree.
func readPolicy(worktree string) (policyState, error) {
	path := filepath.Join(worktree, autonomyFile)
	data, err := os.ReadFile(path) //nolint:gosec // the path is the root of a worktree of the Driver
	if errors.Is(err, fs.ErrNotExist) {
		return policyState{}, nil
	}
	if err != nil {
		return policyState{}, fmt.Errorf("no se pudo leer %s: %w", path, err)
	}
	return policyState{present: true, content: string(data)}, nil
}

// changed says what the agent of role changed of the Autonomy Policy, from
// before to p; empty if nothing.
func (p policyState) changed(before policyState, role Role) string {
	switch {
	case p == before:
		return ""
	case before.present && !p.present:
		return fmt.Sprintf("el %s borró o movió `%s`, la Autonomy Policy de la raíz, que un Run no puede cambiar", role.title(), autonomyFile)
	default:
		return fmt.Sprintf("el %s cambió `%s`, la Autonomy Policy de la raíz, que un Run no puede cambiar", role.title(), autonomyFile)
	}
}

// envelope is what every Report shares.
type envelope struct {
	Status        string `json:"status"`
	BlockedReason string `json:"blocked_reason"`
}
