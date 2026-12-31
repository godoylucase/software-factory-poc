package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// The modes of a Run.
const (
	modeDirect    = "direct"
	modeBreakdown = "breakdown"
)

// RunSummary is the measurement of a Run, as its JSON is embedded in the Run
// Summary comment. It is only data: the Driver writes it through the events of
// the Run, and another package reads it with ParseRunSummary.
type RunSummary struct {
	// Mode is direct or breakdown.
	Mode  string `json:"mode"`
	Issue int    `json:"issue"`
	// Tickets are the numbers of the tickets of the Run: the issue itself in
	// a Direct Run, the published sub-issues of its Breakdown otherwise.
	Tickets  []int        `json:"tickets"`
	Attempts []RunAttempt `json:"attempts"`
	// Gates are the Gates that ran, in the order they ended. A Run Summary of
	// a previous Driver, without them, reads as nil: unknown.
	Gates []RunGate `json:"gates"`
	// Stages are the wall-clock time of each Stage in each Resume. A Run
	// Summary of a previous Driver, without them, reads as nil: unknown.
	Stages []RunStage `json:"stages"`
	// OpenQuestions and Blocked count the Attempts that ended with
	// open_question and with blocked.
	OpenQuestions int `json:"open_questions"`
	Blocked       int `json:"blocked"`
	// Questions are the open questions of the Implementer, by ticket (the
	// issue in a Direct Run and in the correction), in the order they were
	// asked.
	Questions []RunQuestions `json:"questions"`
	// Decisions are the Autonomous Decisions of the Run, copied from the Run
	// Ledger as the Driver commits them, the oldest first. A Run Summary of a
	// previous Driver, without them, reads as nil: unknown, not none. They
	// stay unknown in its Resumes, because the ones of its first starts are.
	Decisions []RunDecision `json:"decisions"`
	// Findings counts the Findings of the Reviewer by axis.
	Findings map[string]int `json:"findings"`
	// ReviewFindings are the Findings of the Reviewer of every Resume, in
	// the order they were returned. A Run Summary of a previous Driver,
	// without them, reads as none, with ReviewFindingsUnknown.
	ReviewFindings []RunFinding `json:"review_findings"`
	// ReviewFindingsUnknown says the Run Summary comes from a previous
	// Driver, which did not record review_findings: the Findings of its
	// reviews are unknown, not none. ParseRunSummary sets it; it is never
	// written.
	ReviewFindingsUnknown bool `json:"-"`
	// CorrectionRounds counts the rounds in which the Implementer corrected
	// Findings.
	CorrectionRounds int         `json:"correction_rounds"`
	Tokens           []RunTokens `json:"tokens"`
	// Resumes counts the starts of the Run after the first one.
	Resumes int `json:"resumes"`
	// Exits are the exits of the Run, one per start, in order.
	Exits []RunExit `json:"exits"`
	// StartedAt is the first start of the Run.
	StartedAt time.Time `json:"started_at"`
	// WallClockSeconds is the wall-clock time from StartedAt to the pull
	// request ready; nil until then.
	WallClockSeconds *int64   `json:"wall_clock_seconds"`
	Warnings         []string `json:"warnings"`
}

// RunExit is one exit of the Run: the Stage it left from and its cause.
type RunExit struct {
	Stage Stage `json:"stage,omitempty"`
	// Cause is pr_ready, blocked, open_question, error, or the cause of the
	// last Attempt of a Stage that ran out of them (gate, schema, runtime,
	// timeout, side_effect or conflict), or runtime for a failure of the
	// runtime that every Attempt would repeat.
	Cause ExitCause `json:"cause"`
	// Target is the make target that failed, when Cause is gate.
	Target string `json:"target,omitempty"`
	// StartedAt is the start of the invocation of the Driver that exited, and
	// ExitedAt the exit, both in UTC; nil in a Run Summary of a previous
	// Driver, which did not record them.
	StartedAt *time.Time `json:"started_at"`
	ExitedAt  *time.Time `json:"exited_at"`
}

// RunGate is one Gate that ran.
type RunGate struct {
	Stage  Stage `json:"stage"`
	Resume int   `json:"resume"`
	// Ticket is the sub-issue of the Gate in a Run with a Breakdown; it is
	// left out in a Direct Run and in the review and PR Stages, as in
	// RunAttempt.
	Ticket int `json:"ticket,omitempty"`
	// Attempt is the number of the Attempt the Gate verifies, 0 for a Gate
	// outside an Attempt: the one after the merge of a ticket and the final
	// one.
	Attempt int   `json:"attempt"`
	Seconds int64 `json:"seconds"`
	// Outcome is ok or failed.
	Outcome Outcome `json:"outcome"`
	// Target is the make target that failed, when Outcome is failed.
	Target string `json:"target,omitempty"`
}

// RunStage is the wall-clock time of a Stage in a Resume: from the start of
// its first Attempt or Gate to the end of the last one, or to the exit that
// cut it. The tickets that run in parallel count once.
type RunStage struct {
	Stage   Stage `json:"stage"`
	Resume  int   `json:"resume"`
	Seconds int64 `json:"seconds"`
}

// RunQuestions are the open questions the Implementer of a ticket asked in
// one Attempt.
type RunQuestions struct {
	Ticket    int           `json:"ticket"`
	Questions []RunQuestion `json:"questions"`
}

// RunQuestion is an open question of the Implementer, with what it
// recommends and why it asks: doubt, ask_always or contradiction. A previous
// Driver wrote only the question, so both are empty, unknown, and left out of
// the JSON.
type RunQuestion struct {
	Question       string `json:"question"`
	Recommendation string `json:"recommendation,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// UnmarshalJSON reads a question, the one of a previous Driver as plain text
// included.
func (q *RunQuestion) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*q = RunQuestion{Question: text}
		return nil
	}
	type plain RunQuestion
	return json.Unmarshal(data, (*plain)(q))
}

// render returns q as the readable block shows it, without what a previous
// Driver did not record.
func (q RunQuestion) render() string {
	out := "**" + q.Question + "**"
	if q.Recommendation != "" {
		out += " Recomienda: " + q.Recommendation
		if !strings.HasSuffix(q.Recommendation, ".") {
			out += "."
		}
	}
	if q.Reason != "" {
		out += " Pregunta por: " + reasonText(q.Reason) + "."
	}
	return out
}

// RunDecision is an Autonomous Decision as the Run Summary records it: the
// Resume of the start that committed it, its ticket (the issue in a Direct
// Run and in the correction), the Stage whose accepted Report declared it
// (implementation, integration or review, the correction) and its four data
// as the Run Ledger keeps them.
type RunDecision struct {
	Resume    int    `json:"resume"`
	Ticket    int    `json:"ticket"`
	Origin    Stage  `json:"origin"`
	Decision  string `json:"decision"`
	Chosen    string `json:"chosen"`
	Discarded string `json:"discarded"`
	Reason    string `json:"reason"`
}

// render returns d as the readable block shows it.
func (d RunDecision) render() string {
	return fmt.Sprintf("#%d, Resume %d, %s: **%s** Elegido: %s Descartado: %s Por qué: %s", d.Ticket, d.Resume, originText(d.Origin),
		d.Decision, sentence(d.Chosen), sentence(d.Discarded), sentence(d.Reason))
}

// originText says where an Autonomous Decision from origin was taken.
func originText(origin Stage) string {
	switch origin {
	case StageImplementation:
		return "en la implementación"
	case StageIntegration:
		return "en la integración"
	case StageReview:
		return "al corregir el review"
	default:
		return "en " + string(origin)
	}
}

// sentence is s ended by a period.
func sentence(s string) string {
	if strings.HasSuffix(s, ".") {
		return s
	}
	return s + "."
}

// RunAttempt is one Attempt of a Stage.
type RunAttempt struct {
	Stage Stage `json:"stage"`
	// Resume is the number of the Resume of the invocation of the Driver that
	// ran the Attempt, 0 for the first one: its audit is under
	// attempts/resume-<Resume>/. A Run Summary of a Driver that did not record
	// it reads as 0.
	Resume int `json:"resume"`
	// Ticket is the sub-issue of the Attempt in a Run with a Breakdown; it is
	// left out in a Direct Run and in the review and PR Stages.
	Ticket  int  `json:"ticket,omitempty"`
	Attempt int  `json:"attempt"`
	Role    Role `json:"role"`
	// Outcome is ok, failed, blocked or open_question.
	Outcome Outcome `json:"outcome"`
	// Cause is why the Attempt failed: gate, schema, runtime, timeout,
	// side_effect or, in the integration, conflict.
	Cause FailureCause `json:"cause,omitempty"`
	// Target is the make target that failed, when Cause is gate.
	Target string `json:"target,omitempty"`
	// Seconds is how long the Attempt lasted, from the invocation of its
	// Atomic Agent to its end, its Gate included.
	Seconds *int64 `json:"seconds"`
	// Turns are the turns of the Atomic Agent, and Tools the uses of each
	// tool by name; nil when the runtime did not report them.
	Turns *int           `json:"turns"`
	Tools map[string]int `json:"tools"`
}

// RunFinding is a Finding of the Reviewer as the Run Summary records it:
// without its suggestion, which goes only on the pull request.
type RunFinding struct {
	// Resume is the number of the Resume whose review returned it.
	Resume  int    `json:"resume"`
	Axis    string `json:"axis"`
	File    string `json:"file"`
	Line    *int   `json:"line,omitempty"`
	Summary string `json:"summary"`
}

// RunTokens are the input and output tokens a Role spent in a Run, with the
// model and the runtime, the input split as in Tokens. A count is nil when
// the runtime did not report it in some Attempt.
type RunTokens struct {
	Role    Role        `json:"role"`
	Runtime RuntimeName `json:"runtime"`
	Model   string      `json:"model"`
	TokenCounts
	// Unsplit says the row comes from a Run Summary of a previous Driver,
	// which added up the whole input in input: its input is unknown. The
	// Driver only reads it, so it is never written.
	Unsplit bool `json:"-"`
}

// UnmarshalJSON reads a row of tokens, the one of a previous Driver with
// input and without uncached_input included.
func (t *RunTokens) UnmarshalJSON(data []byte) error {
	type plain RunTokens
	if err := json.Unmarshal(data, (*plain)(t)); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	_, input := fields["input"]
	_, uncached := fields["uncached_input"]
	t.Unsplit = input && !uncached
	return nil
}

// reported says whether some count of t is known.
func (t *RunTokens) reported() bool {
	return t.UncachedInput != nil || t.CacheWrite != nil || t.CacheRead != nil || t.Output != nil
}

// newFindingsCount returns the count of Findings of a new Run Summary: none
// on each axis.
func newFindingsCount() map[string]int {
	return map[string]int{axisStandards: 0, axisSpec: 0}
}

// newRunSummary returns the Run Summary of the first start of a Run of issue
// in mode, with tickets, that started at started.
func newRunSummary(mode string, issue int, tickets []int, started time.Time) RunSummary {
	return RunSummary{
		Mode:           mode,
		Issue:          issue,
		Tickets:        nonNil(tickets),
		Attempts:       []RunAttempt{},
		Gates:          []RunGate{},
		Stages:         []RunStage{},
		Questions:      []RunQuestions{},
		Decisions:      []RunDecision{},
		Findings:       newFindingsCount(),
		ReviewFindings: []RunFinding{},
		Tokens:         []RunTokens{},
		Exits:          []RunExit{},
		Warnings:       []string{},
		StartedAt:      started.UTC(),
	}
}

// ParseRunSummary reads the Run Summary embedded in body, the Run Summary
// comment of an issue. A body without the JSON block, with the JSON
// unreadable, without a valid mode or without started_at is an error. The
// lists it lacks read as empty, but gates, stages and decisions, which read as
// nil (unknown), and the Findings it lacks as none on each axis; without
// review_findings, or with it in null, ReviewFindingsUnknown is set. The
// fields of an Attempt or of an exit that a previous Driver did not record
// read as nil.
func ParseRunSummary(body string) (RunSummary, error) {
	_, rest, ok := strings.Cut(body, "```json\n")
	if !ok {
		return RunSummary{}, errors.New("no tiene el bloque JSON")
	}
	block, _, ok := strings.Cut(rest, "\n```")
	if !ok {
		return RunSummary{}, errors.New("el bloque JSON no cierra")
	}
	var s RunSummary
	if err := json.Unmarshal([]byte(block), &s); err != nil {
		return RunSummary{}, fmt.Errorf("el JSON es ilegible: %w", err)
	}
	if (s.Mode != modeDirect && s.Mode != modeBreakdown) || s.StartedAt.IsZero() {
		return RunSummary{}, errors.New("no es el Run Summary de un Run")
	}
	// Without review_findings, or with it in null, the list stays nil.
	s.ReviewFindingsUnknown = s.ReviewFindings == nil
	if s.Findings == nil {
		s.Findings = newFindingsCount()
	}
	s.Tickets = nonNil(s.Tickets)
	s.Attempts = nonNil(s.Attempts)
	s.Questions = nonNil(s.Questions)
	s.ReviewFindings = nonNil(s.ReviewFindings)
	s.Tokens = nonNil(s.Tokens)
	s.Exits = nonNil(s.Exits)
	s.Warnings = nonNil(s.Warnings)
	return s, nil
}

// Comment returns the body of the Run Summary comment with s, as the Driver
// writes it: the marker, a readable block and the embedded JSON.
func (s RunSummary) Comment() (string, error) {
	return s.render()
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// exitOf returns the exit of a Run that stops with err.
func exitOf(err error) RunExit {
	if st, ok := errors.AsType[*stop](err); ok {
		return RunExit{Stage: st.stage, Cause: st.cause, Target: st.target}
	}
	return RunExit{Cause: ExitError}
}

// render returns e as the comments of the Driver show it: the cause, the make
// target that failed and the Stage.
func (e RunExit) render() string {
	out := fmt.Sprintf("`%s`", e.Cause)
	if e.Target != "" {
		out += " (" + makeTarget(e.Target) + ")"
	}
	if e.Stage != "" {
		out += " en " + string(e.Stage)
	}
	return out
}

// render returns the body of the Run Summary comment: the marker, a readable
// block and the embedded JSON.
func (s RunSummary) render() (string, error) {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n## Run Summary\n\n", SummaryMarker)
	if s.Mode == modeBreakdown {
		fmt.Fprintf(&b, "**Breakdown** del issue #%d, con %d tickets publicados", s.Issue, len(s.Tickets))
		if len(s.Tickets) > 0 {
			fmt.Fprintf(&b, ": %s", issueRefs(s.Tickets))
		}
		b.WriteString(".\n\n")
	} else {
		fmt.Fprintf(&b, "**Direct Run** del issue #%d, con un único ticket: el propio issue.\n\n", s.Issue)
	}

	b.WriteString("### Attempts\n\n")
	if len(s.Attempts) == 0 {
		b.WriteString("Todavía ninguno.\n\n")
	} else {
		b.WriteString("| Resume | Stage | Ticket | Attempt | Role | Resultado | Causa | Duración | Turnos |\n" +
			"| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
		for _, a := range s.Attempts {
			cause := string(a.Cause)
			if a.Target != "" {
				cause += " (" + makeTarget(a.Target) + ")"
			}
			fmt.Fprintf(&b, "| %d | %s | #%d | %d | %s | %s | %s | %s | %s |\n", a.Resume, a.Stage, s.ticketOrIssue(a.Ticket), a.Attempt, a.Role,
				a.Outcome, cause, durationOrNull(a.Seconds), countOrNull(a.Turns))
		}
		b.WriteString("\n")
	}

	s.renderGates(&b)
	s.renderStages(&b)

	fmt.Fprintf(&b, "Reports con `open_question`: %d. Reports con `blocked`: %d.\n\n", s.OpenQuestions, s.Blocked)
	if len(s.Questions) > 0 {
		b.WriteString("### Preguntas abiertas\n\n")
		for _, qs := range s.Questions {
			for _, q := range qs.Questions {
				fmt.Fprintf(&b, "- #%d: %s\n", qs.Ticket, q.render())
			}
		}
		b.WriteString("\n")
	}
	s.renderDecisions(&b)
	fmt.Fprintf(&b, "Findings: %d de Standards y %d de Spec. Rondas de corrección: %d.\n\n",
		s.Findings[axisStandards], s.Findings[axisSpec], s.CorrectionRounds)

	fmt.Fprintf(&b, "Resumes: %d. Salidas: %s.\n\n", s.Resumes, s.renderExits())
	if s.WallClockSeconds == nil {
		b.WriteString("Tiempo de reloj hasta el PR listo: todavía no, el PR no está listo.\n\n")
	} else {
		fmt.Fprintf(&b, "Tiempo de reloj hasta el PR listo: %s.\n\n", time.Duration(*s.WallClockSeconds)*time.Second)
	}

	b.WriteString("### Tokens\n\n")
	if len(s.Tokens) == 0 {
		b.WriteString("Todavía ninguno.\n\n")
	} else {
		b.WriteString("| Role | Runtime | Modelo | Nuevos | Escritura de cache | Lectura de cache | Salida |\n" +
			"| --- | --- | --- | --- | --- | --- | --- |\n")
		for _, t := range s.Tokens {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", t.Role, t.Runtime, t.Model,
				countOrNull(t.UncachedInput), countOrNull(t.CacheWrite), countOrNull(t.CacheRead), countOrNull(t.Output))
		}
		b.WriteString("\n")
	}

	if len(s.Warnings) > 0 {
		b.WriteString("### Avisos\n\n")
		for _, w := range s.Warnings {
			fmt.Fprintf(&b, "- %s\n", w)
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "<details><summary>JSON</summary>\n\n```json\n%s\n```\n\n</details>\n", data)
	return b.String(), nil
}

// ticketOrIssue returns ticket, or the issue of the Run if ticket is 0.
func (s RunSummary) ticketOrIssue(ticket int) int {
	if ticket != 0 {
		return ticket
	}
	return s.Issue
}

// renderGates writes in b the section of the Gates.
func (s RunSummary) renderGates(b *strings.Builder) {
	if !renderSection(b, "Gates", s.Gates == nil, len(s.Gates)) {
		return
	}
	b.WriteString("| Resume | Stage | Ticket | Attempt | Resultado | Target | Duración |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, g := range s.Gates {
		fmt.Fprintf(b, "| %d | %s | #%d | %d | %s | %s | %s |\n", g.Resume, g.Stage, s.ticketOrIssue(g.Ticket), g.Attempt, g.Outcome,
			makeTarget(g.Target), duration(g.Seconds))
	}
	b.WriteString("\n")
}

// renderStages writes in b the section of the Stages.
func (s RunSummary) renderStages(b *strings.Builder) {
	if !renderSection(b, "Stages", s.Stages == nil, len(s.Stages)) {
		return
	}
	b.WriteString("| Resume | Stage | Duración |\n| --- | --- | --- |\n")
	for _, st := range s.Stages {
		fmt.Fprintf(b, "| %d | %s | %s |\n", st.Resume, st.Stage, duration(st.Seconds))
	}
	b.WriteString("\n")
}

// renderDecisions writes in b the section of the Autonomous Decisions: each
// one, Ninguna without them, or that they are unknown in a Run Summary of a
// previous Driver.
func (s RunSummary) renderDecisions(b *strings.Builder) {
	b.WriteString("### Autonomous Decisions\n\n")
	switch {
	case s.Decisions == nil:
		b.WriteString(unrecordedSection)
	case len(s.Decisions) == 0:
		b.WriteString("Ninguna.\n\n")
	default:
		for _, d := range s.Decisions {
			fmt.Fprintf(b, "- %s\n", d.render())
		}
		b.WriteString("\n")
	}
}

// unrecordedSection is what a section of a list that a previous Driver did
// not record says.
const unrecordedSection = "Sin registrar: el Run Summary es de un Driver anterior.\n\n"

// renderSection writes in b the heading of the section title, whose list has
// rows and is unknown (nil) in a Run Summary of a previous Driver. When the
// list is unknown or empty it also writes so, and it returns whether the
// rows are left to write.
func renderSection(b *strings.Builder, title string, unknown bool, rows int) bool {
	fmt.Fprintf(b, "### %s\n\n", title)
	switch {
	case unknown:
		b.WriteString(unrecordedSection)
		return false
	case rows == 0:
		b.WriteString("Todavía ninguno.\n\n")
		return false
	}
	return true
}

// makeTarget returns target as the make command that runs it, or "" if there
// is no target.
func makeTarget(target string) string {
	if target == "" {
		return ""
	}
	return "`make " + target + "`"
}

// duration returns seconds as a duration.
func duration(seconds int64) string {
	return (time.Duration(seconds) * time.Second).String()
}

// durationOrNull returns seconds as a duration, or null if it is unknown.
func durationOrNull(seconds *int64) string {
	if seconds == nil {
		return "null"
	}
	return duration(*seconds)
}

func (s RunSummary) renderExits() string {
	if len(s.Exits) == 0 {
		return "ninguna todavía"
	}
	exits := make([]string, len(s.Exits))
	for i, e := range s.Exits {
		exits[i] = e.render()
	}
	return strings.Join(exits, ", ")
}

func countOrNull(n *int) string {
	if n == nil {
		return "null"
	}
	return fmt.Sprint(*n)
}

// summary is the Run Summary of a start of a Run: it records the events of the
// Run, one method per event, and publishes them on the issue. Its methods are
// safe to call in parallel, as the tickets of a Breakdown run: no other code
// of the Driver touches the fields of the Run Summary.
type summary struct {
	github GitHub
	log    *slog.Logger
	// clock is the clock of the Run.
	clock Clock
	// started is the start of this invocation of the Driver.
	started time.Time

	mu sync.Mutex
	s  RunSummary
	// stageWindows are the Stages of this start that have started some
	// Attempt or Gate, by Stage.
	stageWindows map[Stage]*stageWindow
}

// stageWindow is the wall-clock time of a Stage in this start: from the start
// of its first Attempt or Gate to the end of the last one.
type stageWindow struct {
	start, end time.Time
	// open counts the Attempts and Gates that started and did not end yet.
	open int
	// row is the index of the Stage in the stages of the Run Summary, or -1
	// until something of the Stage ends.
	row int
}

// Clock tells the time of a Run: time.Now outside the tests.
type Clock func() time.Time

// loadSummary returns the Run Summary of this start of the Run of issue in
// mode, with tickets: the previous Run Summary of the issue with one more
// Resume, the mode and the tickets of this start, or a new one if there is
// none. It reads the previous comment only to accumulate the measurement; if
// it cannot, it starts over with a warning, because the measurement is never
// a Gate. claim gets the Resumes of the Run Summary and returns the number of
// the Resume of this invocation, which the Run Summary records: the folders
// of attempts/ decide it, never the Run Summary. started is the start of this
// invocation of the Driver, on clock.
func loadSummary(ctx context.Context, gh GitHub, log *slog.Logger, clock Clock, started time.Time,
	mode string, issue int, tickets []int, claim func(resumes int) int,
) *summary {
	fresh := newRunSummary(mode, issue, tickets, started)
	s, warning := previousSummary(ctx, gh, fresh)
	s.Resumes = claim(s.Resumes)
	sum := &summary{github: gh, log: log, clock: clock, started: started.UTC(), s: s, stageWindows: map[Stage]*stageWindow{}}
	if warning != "" {
		sum.warn(warning)
	}
	return sum
}

// previousSummary returns the previous Run Summary of the issue of fresh with
// one more Resume, or fresh if there is none or it cannot be read, with the
// warning. The mode and the tickets are the ones of fresh. A previous Run
// Summary that did not split the input reads with its input in null, with the
// warning.
func previousSummary(ctx context.Context, gh GitHub, fresh RunSummary) (RunSummary, string) {
	body, ok, err := gh.FindComment(ctx, fresh.Issue, SummaryMarker)
	if err == nil && !ok {
		return fresh, ""
	}
	var prev RunSummary
	if err == nil {
		prev, err = ParseRunSummary(body)
	}
	if err != nil {
		return fresh, fmt.Sprintf("no se pudo leer el Run Summary anterior (%v): la medición arranca de cero, "+
			"salvo el número de Resume, que sigue al de las carpetas de attempts/", err)
	}
	prev.Resumes++
	prev.Mode, prev.Tickets = fresh.Mode, fresh.Tickets
	for _, t := range prev.Tokens {
		if t.Unsplit {
			return prev, "el Run Summary anterior no separaba el cache: los tokens de entrada de este Run quedan incompletos, en null"
		}
	}
	return prev, ""
}

// record applies f to the Run Summary under its lock and logs, with level
// warn, each warning f adds to it.
func (s *summary) record(f func(rs *RunSummary)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.s.Warnings)
	f(&s.s)
	for _, w := range s.s.Warnings[before:] {
		s.log.Warn(w)
	}
}

// attemptEnded records the end of Attempt a. An Attempt that ended with
// blocked or with open_question counts as such.
func (s *summary) attemptEnded(a RunAttempt) {
	s.record(func(rs *RunSummary) {
		rs.Attempts = append(rs.Attempts, a)
		switch a.Outcome {
		case OutcomeBlocked:
			rs.Blocked++
		case OutcomeOpenQuestion:
			rs.OpenQuestions++
		case OutcomeOK, OutcomeFailed, LogOutcomeError:
		}
	})
}

// gateEnded records the end of Gate g.
func (s *summary) gateEnded(g RunGate) {
	s.record(func(rs *RunSummary) { rs.Gates = append(rs.Gates, g) })
}

// workStarted records that an Attempt or a Gate of stage started at at.
func (s *summary) workStarted(stage Stage, at time.Time) {
	s.record(func(*RunSummary) {
		w, ok := s.stageWindows[stage]
		if !ok {
			w = &stageWindow{start: at, end: at, row: -1}
			s.stageWindows[stage] = w
		}
		w.open++
	})
}

// workEnded records that an Attempt or a Gate of stage that started with
// workStarted ended at at.
func (s *summary) workEnded(stage Stage, at time.Time) {
	s.record(func(rs *RunSummary) {
		if w, ok := s.stageWindows[stage]; ok {
			w.open = max(w.open-1, 0)
			s.extend(rs, stage, w, at)
		}
	})
}

// extend makes w, the stageWindow of stage, last until at, if it ends before
// it, and writes it in the stages of rs.
func (s *summary) extend(rs *RunSummary, stage Stage, w *stageWindow, at time.Time) {
	if at.After(w.end) {
		w.end = at
	}
	row := RunStage{Stage: stage, Resume: rs.Resumes, Seconds: seconds(w.end.Sub(w.start))}
	if w.row < 0 {
		rs.Stages = append(rs.Stages, row)
		w.row = len(rs.Stages) - 1
		return
	}
	rs.Stages[w.row] = row
}

// seconds returns d in whole seconds.
func seconds(d time.Duration) int64 {
	return int64(d / time.Second)
}

// tokensSpent adds the tokens of Attempt attempt of role in the Resume resume.
// Each count adds up on its own. nil tokens make every total of role unknown
// (null), and a missing cache makes the totals of the cache unknown, each
// with a warning.
func (s *summary) tokensSpent(role Role, runtime RuntimeName, model string, resume, attempt int, tokens *Tokens) {
	s.record(func(rs *RunSummary) {
		i := -1
		for k, rt := range rs.Tokens {
			if rt.Role == role && rt.Runtime == runtime && rt.Model == model {
				i = k
			}
		}
		if i < 0 {
			rs.Tokens = append(rs.Tokens, RunTokens{
				Role: role, Runtime: runtime, Model: model,
				TokenCounts: TokenCounts{UncachedInput: new(int), CacheWrite: new(int), CacheRead: new(int), Output: new(int)},
			})
			i = len(rs.Tokens) - 1
		}
		rt := &rs.Tokens[i]
		if tokens == nil {
			if rt.reported() {
				rs.Warnings = append(rs.Warnings, fmt.Sprintf(
					"el runtime %s no informó los tokens del Attempt %d del Resume %d del %s: sus tokens quedan en null",
					runtime, attempt, resume, role))
			}
			rt.TokenCounts = TokenCounts{}
			return
		}
		if (tokens.CacheWrite == nil && rt.CacheWrite != nil) || (tokens.CacheRead == nil && rt.CacheRead != nil) {
			rs.Warnings = append(rs.Warnings, fmt.Sprintf(
				"el runtime %s no informó el cache del Attempt %d del Resume %d del %s: su escritura y su lectura de cache quedan en null",
				runtime, attempt, resume, role))
		}
		rt.TokenCounts = rt.Add(tokens.Counts())
	})
}

// reviewed records the Findings of the Reviewer of the review of the Resume
// resume: by axis and one by one.
func (s *summary) reviewed(resume int, findings []finding) {
	s.record(func(rs *RunSummary) {
		for _, f := range findings {
			rs.Findings[f.Axis]++
			rs.ReviewFindings = append(rs.ReviewFindings, RunFinding{
				Resume: resume, Axis: f.Axis, File: f.File, Line: f.Line, Summary: f.Summary,
			})
		}
	})
}

// correctionStarted records a round of correction of Findings.
func (s *summary) correctionStarted() {
	s.record(func(rs *RunSummary) { rs.CorrectionRounds++ })
}

// ticketAsked records the open questions the Implementer of ticket (the issue
// in a Direct Run and in the correction) asked.
func (s *summary) ticketAsked(ticket int, questions []RunQuestion) {
	s.record(func(rs *RunSummary) {
		rs.Questions = append(rs.Questions, RunQuestions{Ticket: ticket, Questions: questions})
	})
}

// decided records decisions, the Autonomous Decisions of a commit of the Run
// Ledger, in the Resume of this start. In a Run Summary whose decisions are
// unknown they stay unknown.
func (s *summary) decided(decisions []RecordedDecision) {
	s.record(func(rs *RunSummary) {
		if rs.Decisions == nil {
			return
		}
		for _, d := range decisions {
			rs.Decisions = append(rs.Decisions, RunDecision{
				Resume: rs.Resumes, Ticket: d.Ticket, Origin: d.Origin,
				Decision: d.Decision, Chosen: d.Chosen, Discarded: d.Discarded, Reason: d.Reason,
			})
		}
	})
}

// warn records warning, which also goes to the log with level warn.
func (s *summary) warn(warning string) {
	s.record(func(rs *RunSummary) { rs.Warnings = append(rs.Warnings, warning) })
}

// ticketsPublished records tickets as the tickets of the Run.
func (s *summary) ticketsPublished(tickets []int) {
	s.record(func(rs *RunSummary) { rs.Tickets = nonNil(tickets) })
}

// exited records the exit of this start, with the time of its start and of
// the exit: the pull request ready when err is nil, with the wall clock since
// the first start, or the Stage and the cause of err. The Stages with an
// Attempt or a Gate that did not end, and the Stage err stops, last until the
// exit.
func (s *summary) exited(err error) {
	at := s.clock().UTC()
	s.record(func(rs *RunSummary) {
		exit := RunExit{Stage: StagePR, Cause: ExitPRReady}
		if err != nil {
			exit = exitOf(err)
		}
		started := s.started
		exit.StartedAt, exit.ExitedAt = &started, &at
		rs.Exits = append(rs.Exits, exit)
		for _, stage := range slices.Sorted(maps.Keys(s.stageWindows)) {
			w := s.stageWindows[stage]
			if w.open > 0 || (err != nil && stage == exit.Stage) {
				w.open = 0
				s.extend(rs, stage, w, at)
			}
		}
		if err == nil {
			wall := seconds(at.Sub(rs.StartedAt))
			rs.WallClockSeconds = &wall
		}
	})
}

// publish creates or updates the Run Summary comment of the issue, as the
// Operation of the issue in the Resume of this start, outside a Stage. The
// measurement is never a Gate: if it cannot publish, it warns on the log and
// the Run goes on.
func (s *summary) publish(ctx context.Context) {
	s.mu.Lock()
	issue, resume := s.s.Issue, s.s.Resumes
	body, err := s.s.render()
	s.mu.Unlock()
	if err == nil {
		attrs := []any{slog.Int(AttrTicket, issue), slog.Int(AttrResume, resume)}
		err = operation(ctx, s.log, OpPublishRunSummary, attrs, func() error {
			return s.github.UpsertComment(ctx, issue, SummaryMarker, body)
		})
	}
	if err != nil {
		s.log.WarnContext(ctx, fmt.Sprintf("no se pudo publicar el Run Summary en el issue #%d (%v); el Run sigue", issue, err))
	}
}
