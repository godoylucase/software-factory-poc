package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	// OpenQuestions and Blocked count the Attempts that ended with
	// open_question and with blocked.
	OpenQuestions int `json:"open_questions"`
	Blocked       int `json:"blocked"`
	// Questions are the open questions of the Implementer of each ticket of
	// a Run with a Breakdown, in the order they were asked.
	Questions []RunQuestions `json:"questions"`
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
}

// RunQuestions are the open questions the Implementer of a ticket asked in
// one Attempt.
type RunQuestions struct {
	Ticket    int      `json:"ticket"`
	Questions []string `json:"questions"`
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
// in mode, with tickets.
func newRunSummary(mode string, issue int, tickets []int) RunSummary {
	return RunSummary{
		Mode:           mode,
		Issue:          issue,
		Tickets:        nonNil(tickets),
		Attempts:       []RunAttempt{},
		Questions:      []RunQuestions{},
		Findings:       newFindingsCount(),
		ReviewFindings: []RunFinding{},
		Tokens:         []RunTokens{},
		Exits:          []RunExit{},
		Warnings:       []string{},
		// The wall clock of the Run is real time: it is what the Retro
		// measures.
		StartedAt: time.Now().UTC(),
	}
}

// ParseRunSummary reads the Run Summary embedded in body, the Run Summary
// comment of an issue. A body without the JSON block, with the JSON
// unreadable, without a valid mode or without started_at is an error. The
// lists it lacks read as empty and the Findings it lacks as none on each
// axis; without review_findings, or with it in null, ReviewFindingsUnknown
// is set.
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
		out += fmt.Sprintf(" (`make %s`)", e.Target)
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
		b.WriteString("| Resume | Stage | Ticket | Attempt | Role | Resultado | Causa |\n| --- | --- | --- | --- | --- | --- | --- |\n")
		for _, a := range s.Attempts {
			cause := string(a.Cause)
			if a.Target != "" {
				cause += " (`make " + a.Target + "`)"
			}
			ticket := s.Issue
			if a.Ticket != 0 {
				ticket = a.Ticket
			}
			fmt.Fprintf(&b, "| %d | %s | #%d | %d | %s | %s | %s |\n", a.Resume, a.Stage, ticket, a.Attempt, a.Role, a.Outcome, cause)
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "Reports con `open_question`: %d. Reports con `blocked`: %d.\n\n", s.OpenQuestions, s.Blocked)
	if len(s.Questions) > 0 {
		b.WriteString("### Preguntas abiertas\n\n")
		for _, q := range s.Questions {
			fmt.Fprintf(&b, "- #%d: %s\n", q.Ticket, strings.Join(q.Questions, " "))
		}
		b.WriteString("\n")
	}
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

	mu sync.Mutex
	s  RunSummary
}

// loadSummary returns the Run Summary of this start of the Run of issue in
// mode, with tickets: the previous Run Summary of the issue with one more
// Resume, the mode and the tickets of this start, or a new one if there is
// none. It reads the previous comment only to accumulate the measurement; if
// it cannot, it starts over with a warning, because the measurement is never
// a Gate. claim gets the Resumes of the Run Summary and returns the number of
// the Resume of this invocation, which the Run Summary records: the folders
// of attempts/ decide it, never the Run Summary.
func loadSummary(ctx context.Context, gh GitHub, log *slog.Logger, mode string, issue int, tickets []int, claim func(resumes int) int) *summary {
	fresh := newRunSummary(mode, issue, tickets)
	s, warning := previousSummary(ctx, gh, fresh)
	s.Resumes = claim(s.Resumes)
	sum := &summary{github: gh, log: log, s: s}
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

// ticketAsked records the open questions the Implementer of ticket asked.
func (s *summary) ticketAsked(ticket int, questions []string) {
	s.record(func(rs *RunSummary) {
		rs.Questions = append(rs.Questions, RunQuestions{Ticket: ticket, Questions: questions})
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

// exited records the exit of this start: the pull request ready when err is
// nil, with the wall clock since the first start, or the Stage and the cause
// of err.
func (s *summary) exited(err error) {
	s.record(func(rs *RunSummary) {
		if err == nil {
			rs.Exits = append(rs.Exits, RunExit{Stage: StagePR, Cause: ExitPRReady})
			seconds := int64(time.Since(rs.StartedAt) / time.Second)
			rs.WallClockSeconds = &seconds
			return
		}
		rs.Exits = append(rs.Exits, exitOf(err))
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
