package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The modes of a Run.
const (
	modeDirect    = "direct"
	modeBreakdown = "breakdown"
)

// runSummary is the measurement of a Run. Its JSON is embedded in the Run
// Summary comment.
type runSummary struct {
	Mode  string `json:"mode"`
	Issue int    `json:"issue"`
	// Tickets are the numbers of the tickets of the Run: the issue itself in
	// a Direct Run, the published sub-issues of its Breakdown otherwise.
	Tickets  []int           `json:"tickets"`
	Attempts []attemptRecord `json:"attempts"`
	// OpenQuestions and Blocked count the Reports that came back with
	// open_question and with blocked.
	OpenQuestions int `json:"open_questions"`
	Blocked       int `json:"blocked"`
	// Questions are the open questions of the Implementer of each ticket of
	// a Run with a Breakdown, in the order they were asked.
	Questions []ticketQuestions `json:"questions"`
	// Findings counts the Findings of the Reviewer by axis.
	Findings map[string]int `json:"findings"`
	// ReviewFindings are the Findings of the Reviewer of every Resume, in
	// the order they were returned. A Run Summary of a previous Driver,
	// without them, reads as none.
	ReviewFindings []reviewFinding `json:"review_findings"`
	// CorrectionRounds counts the rounds in which the Implementer corrected
	// Findings.
	CorrectionRounds int          `json:"correction_rounds"`
	Tokens           []roleTokens `json:"tokens"`
	// Resumes counts the starts of the Run after the first one.
	Resumes int `json:"resumes"`
	// Exits are the exits of the Run, one per start, in order.
	Exits []exitRecord `json:"exits"`
	// StartedAt is the first start of the Run.
	StartedAt time.Time `json:"started_at"`
	// WallClockSeconds is the wall-clock time from StartedAt to the pull
	// request ready; nil until then.
	WallClockSeconds *int64   `json:"wall_clock_seconds"`
	Warnings         []string `json:"warnings"`
}

// exitRecord is one exit of the Run: the Stage it left from and its cause.
type exitRecord struct {
	Stage Stage `json:"stage,omitempty"`
	// Cause is pr_ready, blocked, open_question, error, or the cause of the
	// last Attempt of a Stage that ran out of them (gate, schema, runtime,
	// timeout, side_effect or conflict), or runtime for a failure of the
	// runtime that every Attempt would repeat.
	Cause exitCause `json:"cause"`
	// Target is the make target that failed, when Cause is gate.
	Target string `json:"target,omitempty"`
}

// ticketQuestions are the open questions the Implementer of a ticket asked
// in one Attempt.
type ticketQuestions struct {
	Ticket    int      `json:"ticket"`
	Questions []string `json:"questions"`
}

// attemptRecord is one Attempt of a Stage.
type attemptRecord struct {
	Stage Stage `json:"stage"`
	// Resume is the number of the Resume of the invocation of the Driver that
	// ran the Attempt, 0 for the first one: its audit is under
	// attempts/resume-<Resume>/. A Run Summary of a Driver that did not record
	// it reads as 0.
	Resume int `json:"resume"`
	// Ticket is the sub-issue of the Attempt in a Run with a Breakdown; it is
	// left out in a Direct Run and in the review and PR Stages.
	Ticket  int            `json:"ticket,omitempty"`
	Attempt int            `json:"attempt"`
	Role    Role           `json:"role"`
	Outcome attemptOutcome `json:"outcome"`
	// Cause is why the Attempt failed: gate, schema, runtime, timeout,
	// side_effect or, in the integration, conflict.
	Cause failureCause `json:"cause,omitempty"`
	// Target is the make target that failed, when Cause is gate.
	Target string `json:"target,omitempty"`
}

// roleTokens are the input and output tokens a Role spent in a Run, with the
// model and the runtime, the input split as in Tokens. A count is nil when
// the runtime did not report it in some Attempt.
type roleTokens struct {
	Role    Role        `json:"role"`
	Runtime RuntimeName `json:"runtime"`
	Model   string      `json:"model"`
	TokenCounts
	// unsplit says the row comes from a Run Summary of a previous Driver,
	// which added up the whole input in input: its input reads as null.
	unsplit bool
}

// UnmarshalJSON reads a row of tokens, the one of a previous Driver with
// input and without uncached_input included.
func (t *roleTokens) UnmarshalJSON(data []byte) error {
	type plain roleTokens
	if err := json.Unmarshal(data, (*plain)(t)); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	_, input := fields["input"]
	_, uncached := fields["uncached_input"]
	t.unsplit = input && !uncached
	return nil
}

// reported says whether some count of t is known.
func (t *roleTokens) reported() bool {
	return t.UncachedInput != nil || t.CacheWrite != nil || t.CacheRead != nil || t.Output != nil
}

// unsplitTokens says whether some row of tokens of s comes from a Run Summary
// of a previous Driver, which did not split the input.
func (s *runSummary) unsplitTokens() bool {
	for _, t := range s.Tokens {
		if t.unsplit {
			return true
		}
	}
	return false
}

// newFindingsCount returns the count of Findings of a new Run Summary: none
// on each axis.
func newFindingsCount() map[string]int {
	return map[string]int{axisStandards: 0, axisSpec: 0}
}

// newRunSummary returns the Run Summary of the first start of a Run of issue
// in mode, with tickets.
func newRunSummary(mode string, issue int, tickets []int) *runSummary {
	return &runSummary{
		Mode:           mode,
		Issue:          issue,
		Tickets:        tickets,
		Attempts:       []attemptRecord{},
		Questions:      []ticketQuestions{},
		Findings:       newFindingsCount(),
		ReviewFindings: []reviewFinding{},
		Tokens:         []roleTokens{},
		Exits:          []exitRecord{},
		Warnings:       []string{},
		// The wall clock of the Run is real time: it is what the Retro
		// measures.
		StartedAt: time.Now().UTC(),
	}
}

// parseSummary reads the Run Summary embedded in body, the comment of a
// previous start.
func parseSummary(body string) (*runSummary, error) {
	_, rest, ok := strings.Cut(body, "```json\n")
	if !ok {
		return nil, errors.New("no tiene el bloque JSON")
	}
	block, _, ok := strings.Cut(rest, "\n```")
	if !ok {
		return nil, errors.New("el bloque JSON no cierra")
	}
	var s runSummary
	if err := json.Unmarshal([]byte(block), &s); err != nil {
		return nil, fmt.Errorf("el JSON es ilegible: %w", err)
	}
	if (s.Mode != modeDirect && s.Mode != modeBreakdown) || s.StartedAt.IsZero() {
		return nil, errors.New("no es el Run Summary de un Run")
	}
	if s.Findings == nil {
		s.Findings = newFindingsCount()
	}
	s.Attempts = nonNil(s.Attempts)
	s.Questions = nonNil(s.Questions)
	s.ReviewFindings = nonNil(s.ReviewFindings)
	s.Tokens = nonNil(s.Tokens)
	s.Exits = nonNil(s.Exits)
	s.Warnings = nonNil(s.Warnings)
	return &s, nil
}

// RunSummary is what another package reads of the Run Summary of a Run: when
// it started, its Resumes, its exits and its tokens.
type RunSummary struct {
	Issue int
	// StartedAt is the first start of the Run.
	StartedAt time.Time
	// Resumes counts the starts of the Run after the first one.
	Resumes int
	// Exits are the exits of the Run, one per start, in order.
	Exits []RunExit
	// Tokens are the rows of tokens of the Run Summary.
	Tokens []RunTokens
}

// RunExit is an exit of a Run: the Stage it left from and its cause
// (pr_ready, open_question, blocked, gate, schema, etc.).
type RunExit struct {
	Stage Stage
	Cause string
}

// RunTokens is a row of tokens of a Run Summary: what a Role spent with a
// runtime and a model. A count is nil when it is unknown.
type RunTokens struct {
	Role    Role
	Runtime RuntimeName
	Model   string
	TokenCounts
	// Unsplit says the row comes from a Run Summary of a previous Driver,
	// which added up the whole input: its input is unknown. The Driver only
	// reads it, so Comment does not write it.
	Unsplit bool
}

// ParseRunSummary reads the Run Summary embedded in body, the Run Summary
// comment of an issue.
func ParseRunSummary(body string) (RunSummary, error) {
	s, err := parseSummary(body)
	if err != nil {
		return RunSummary{}, err
	}
	out := RunSummary{Issue: s.Issue, StartedAt: s.StartedAt, Resumes: s.Resumes}
	for _, e := range s.Exits {
		out.Exits = append(out.Exits, RunExit{Stage: e.Stage, Cause: string(e.Cause)})
	}
	for _, t := range s.Tokens {
		out.Tokens = append(out.Tokens, RunTokens{
			Role: t.Role, Runtime: t.Runtime, Model: t.Model, TokenCounts: t.TokenCounts, Unsplit: t.unsplit,
		})
	}
	return out, nil
}

// Comment returns the body of the Run Summary comment of a Direct Run with s,
// as the Driver writes it.
func (s RunSummary) Comment() (string, error) {
	rs := newRunSummary(modeDirect, s.Issue, []int{s.Issue})
	rs.StartedAt = s.StartedAt
	rs.Resumes = s.Resumes
	for _, e := range s.Exits {
		rs.Exits = append(rs.Exits, exitRecord{Stage: e.Stage, Cause: exitCause(e.Cause)})
	}
	for _, t := range s.Tokens {
		rs.Tokens = append(rs.Tokens, roleTokens{Role: t.Role, Runtime: t.Runtime, Model: t.Model, TokenCounts: t.TokenCounts})
	}
	return rs.render()
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// exit records the exit of this start: the pull request ready when err is
// nil, with the wall clock since the first start, or the cause of err.
func (s *runSummary) exit(err error) {
	if err == nil {
		s.Exits = append(s.Exits, exitRecord{Stage: StagePR, Cause: exitPRReady})
		seconds := int64(time.Since(s.StartedAt) / time.Second)
		s.WallClockSeconds = &seconds
		return
	}
	s.Exits = append(s.Exits, exitOf(err))
}

// exitOf returns the exit of a Run that stops with err.
func exitOf(err error) exitRecord {
	if st, ok := errors.AsType[*stop](err); ok {
		return exitRecord{Stage: st.stage, Cause: st.cause, Target: st.target}
	}
	return exitRecord{Cause: exitError}
}

// render returns e as the comments of the Driver show it: the cause, the make
// target that failed and the Stage.
func (e exitRecord) render() string {
	out := fmt.Sprintf("`%s`", e.Cause)
	if e.Target != "" {
		out += fmt.Sprintf(" (`make %s`)", e.Target)
	}
	if e.Stage != "" {
		out += " en " + string(e.Stage)
	}
	return out
}

// addTokens adds the tokens of Attempt attempt of role in the Resume resume.
// Each count adds up on its own. nil tokens make every total of role unknown
// (null), and a missing cache makes the totals of the cache unknown, each
// with a warning.
func (s *runSummary) addTokens(role Role, runtime RuntimeName, model string, resume, attempt int, tokens *Tokens) {
	i := -1
	for k, rt := range s.Tokens {
		if rt.Role == role && rt.Runtime == runtime && rt.Model == model {
			i = k
		}
	}
	if i < 0 {
		s.Tokens = append(s.Tokens, roleTokens{
			Role: role, Runtime: runtime, Model: model,
			TokenCounts: TokenCounts{UncachedInput: new(int), CacheWrite: new(int), CacheRead: new(int), Output: new(int)},
		})
		i = len(s.Tokens) - 1
	}
	rt := &s.Tokens[i]
	if tokens == nil {
		if rt.reported() {
			s.Warnings = append(s.Warnings, fmt.Sprintf(
				"el runtime %s no informó los tokens del Attempt %d del Resume %d del %s: sus tokens quedan en null",
				runtime, attempt, resume, role))
		}
		rt.TokenCounts = TokenCounts{}
		return
	}
	if (tokens.CacheWrite == nil && rt.CacheWrite != nil) || (tokens.CacheRead == nil && rt.CacheRead != nil) {
		s.Warnings = append(s.Warnings, fmt.Sprintf(
			"el runtime %s no informó el cache del Attempt %d del Resume %d del %s: su escritura y su lectura de cache quedan en null",
			runtime, attempt, resume, role))
	}
	rt.TokenCounts = rt.Add(tokens.Counts())
}

// render returns the body of the Run Summary comment: the marker, a readable
// block and the embedded JSON.
func (s *runSummary) render() (string, error) {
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

func (s *runSummary) renderExits() string {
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

// publishSummary creates or updates the Run Summary comment of the issue.
// The measurement is never a Gate: if it cannot publish, it warns on the log
// and the Run goes on.
func (r *run) publishSummary(ctx context.Context) {
	body, err := r.summary.render()
	if err == nil {
		err = r.github.UpsertComment(ctx, r.summary.Issue, SummaryMarker, body)
	}
	if err != nil {
		r.log.WarnContext(ctx, fmt.Sprintf("no se pudo publicar el Run Summary en el issue #%d (%v); el Run sigue", r.summary.Issue, err))
	}
}
