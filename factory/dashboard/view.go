package dashboard

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// group is a set of statuses that ask the same of the HumanEngineer. The list
// counts and filters the Runs by group.
type group struct {
	// Key names the group in the page and its styles.
	Key   string
	Label string
	Hint  string
	Count int
}

// The keys of the groups.
const (
	groupAttention = "attention"
	groupRunning   = "running"
	groupReview    = "review"
	groupWaiting   = "waiting"
	groupMerged    = "merged"
)

// groupOf is the key of the group of s.
func groupOf(s Status) string {
	switch s {
	case StatusNeedsInfo, StatusStopped, StatusInterrupted:
		return groupAttention
	case StatusRunning:
		return groupRunning
	case StatusPRReady:
		return groupReview
	case StatusMerged:
		return groupMerged
	default:
		return groupWaiting
	}
}

// groups are the groups of the list, in order of urgency, with how many of
// runs each one has.
func groups(runs []Run) []group {
	out := []group{
		{Key: groupAttention, Label: "Te necesitan", Hint: "con una pregunta o cortados"},
		{Key: groupRunning, Label: "Trabajando", Hint: "con un Driver vivo"},
		{Key: groupReview, Label: "Para revisar", Hint: "con el PR esperándote"},
		{Key: groupWaiting, Label: "En espera", Hint: "sin arrancar o sin datos"},
		{Key: groupMerged, Label: "Terminados", Hint: "con el PR mergeado"},
	}
	for _, r := range runs {
		for i := range out {
			if out[i].Key == groupOf(r.Status) {
				out[i].Count++
			}
		}
	}
	return out
}

// describe says what a line of the log is about, from its attributes: its
// Operation, its Stage, its Role, its ticket, its Attempt and its outcome;
// empty if it has none.
func describe(l logLine) string {
	var parts []string
	if l.Operation != "" {
		parts = append(parts, operationName(l.Operation))
	}
	if l.Stage != "" {
		parts = append(parts, string(l.Stage))
	}
	if l.Role != "" {
		parts = append(parts, roleTitle(string(l.Role)))
	}
	if l.Ticket != nil {
		parts = append(parts, "#"+strconv.Itoa(*l.Ticket))
	}
	if l.Attempt != nil && *l.Attempt > 0 {
		parts = append(parts, "Attempt "+strconv.Itoa(*l.Attempt))
	}
	if l.Outcome != "" {
		parts = append(parts, string(l.Outcome))
	}
	return strings.Join(parts, " · ")
}

// Bar is where a row of the timeline goes in the time of its Resume, as
// percentages of its width.
type Bar struct {
	X     string
	Width string
}

// minBar is the narrowest bar, in percent, so a short Operation is seen.
const minBar = 0.6

// span is the time a row of the timeline took. ended is zero if unknown, or
// while it runs.
type span struct {
	started, ended time.Time
	running        bool
}

// end is when s ended, now while it runs; zero if unknown.
func (s span) end(now time.Time) time.Time {
	if s.running {
		return now
	}
	return s.ended
}

// Since is when a row that runs started, for the page to count its time;
// empty if it does not run.
func (s span) Since() string {
	if !s.running || s.started.IsZero() {
		return ""
	}
	return s.started.Format(time.RFC3339)
}

// layOut places the rows of r in its time, from the first one that started
// to the last one that ended, or now while one runs. A row without its times
// has no bar.
func (r *TimelineResume) layOut(now time.Time) {
	var from, to time.Time
	var spans []span
	var bars []**Bar
	for _, s := range r.Steps {
		switch {
		case s.Attempt != nil:
			spans, bars = append(spans, s.Attempt.span), append(bars, &s.Attempt.Bar)
		case s.Operation != nil:
			spans, bars = append(spans, s.Operation.span), append(bars, &s.Operation.Bar)
		}
	}
	for _, s := range spans {
		end := s.end(now)
		if s.started.IsZero() || end.IsZero() {
			continue
		}
		if from.IsZero() || s.started.Before(from) {
			from = s.started
		}
		if end.After(to) {
			to = end
		}
	}
	total := to.Sub(from)
	if from.IsZero() || total <= 0 {
		return
	}
	r.Time = formatDuration(total)
	for i, s := range spans {
		end := s.end(now)
		if s.started.IsZero() || end.IsZero() {
			continue
		}
		width := max(100*float64(end.Sub(s.started))/float64(total), minBar)
		x := min(100*float64(s.started.Sub(from))/float64(total), 100-width)
		*bars[i] = &Bar{X: fmt.Sprintf("%.2f%%", x), Width: fmt.Sprintf("%.2f%%", width)}
	}
}

// TokenSummary is a set of token counts for a glance: the whole input and the
// output, rounded.
type TokenSummary struct {
	Input  string
	Output string
	// Cached is the part of the input read from the cache; empty if unknown.
	Cached string
}

// summarize is t for a glance. The input is unknown if one of its three
// counts is.
func summarize(t driver.TokenCounts) TokenSummary {
	s := TokenSummary{Input: unknown, Output: unknown}
	if t.UncachedInput != nil && t.CacheWrite != nil && t.CacheRead != nil {
		input := *t.UncachedInput + *t.CacheWrite + *t.CacheRead
		s.Input = compact(input)
		if input > 0 {
			s.Cached = strconv.Itoa(100**t.CacheRead/input) + " %"
		}
	}
	if t.Output != nil {
		s.Output = compact(*t.Output)
	}
	return s
}

// compact writes n rounded to three figures, in thousands or millions.
func compact(n int) string {
	v, unit := float64(n), ""
	switch {
	case n >= 999_500:
		v, unit = v/1e6, " M"
	case n >= 1000:
		v, unit = v/1e3, " k"
	default:
		return strconv.Itoa(n)
	}
	decimals := 1
	if v >= 99.95 {
		decimals = 0
	}
	text := strings.TrimSuffix(strconv.FormatFloat(v, 'f', decimals, 64), ".0")
	return strings.Replace(text, ".", ",", 1) + unit
}

// Phase is a step of the way of a Run to its merge: a Stage of the Driver or,
// the last one, the merge the HumanEngineer does.
type Phase struct {
	Name string
	// Class is "done", "running", "stopped", "question" or "pending".
	Class string
	// Text is its state as the page shows it.
	Text string
	// Detail says how much work it took; empty if none.
	Detail string
}

// The classes of a Phase.
const (
	phaseDone     = "done"
	phaseRunning  = "running"
	phaseStopped  = "stopped"
	phaseQuestion = "question"
	phasePending  = "pending"
)

// stageTally is what the timeline has of a Stage.
type stageTally struct {
	attempts int
	running  bool
	// failed says that the last Attempt of some ticket and Role, or the last
	// Gate of one, did not end ok.
	failed bool
}

// tally is what t has of stage.
func (t Timeline) tally(stage driver.Stage) stageTally {
	type worker struct {
		role   string
		ticket int
		gate   bool
	}
	var out stageTally
	last := map[worker]string{}
	for _, r := range t.Resumes {
		for _, s := range r.Steps {
			a := s.Attempt
			if a == nil || a.Stage != string(stage) {
				continue
			}
			if !a.Gate {
				out.attempts++
			}
			out.running = out.running || a.running
			last[worker{a.Role, a.Ticket, a.Gate}] = a.Outcome
		}
	}
	for _, outcome := range last {
		out.failed = out.failed || outcome != string(driver.OutcomeOK)
	}
	return out
}

// phases are the steps of the Run of d to its merge, each with its state;
// empty if nothing is known of the Run. The integration only shows if it ran:
// a ticket that merges clean does not need it.
func phases(d detail) []Phase {
	if d.Run.Status == StatusUnknown {
		return nil
	}
	stages := []driver.Stage{driver.StageImplementation, driver.StageIntegration, driver.StageReview, driver.StagePR}
	tallies := make([]stageTally, len(stages))
	furthest := -1
	for i, s := range stages {
		tallies[i] = d.Timeline.tally(s)
		if tallies[i].attempts > 0 {
			furthest = i
		}
	}
	var out []Phase
	for i, s := range stages {
		t := tallies[i]
		if s == driver.StageIntegration && t.attempts == 0 {
			continue
		}
		p := Phase{Name: string(s)}
		p.Class, p.Text = stageState(d, s, t, i, furthest)
		switch t.attempts {
		case 0:
		case 1:
			p.Detail = "1 Attempt"
		default:
			p.Detail = strconv.Itoa(t.attempts) + " Attempts"
		}
		if s == driver.StageImplementation && !d.Direct && len(d.Tickets) > 0 {
			p.Detail = fmt.Sprintf("%d de %d tickets", integrated(d.Tickets), len(d.Tickets))
		}
		out = append(out, p)
	}
	merge := Phase{Name: "merge", Class: phasePending, Text: "pendiente"}
	if d.Run.Status == StatusMerged {
		merge.Class, merge.Text = phaseDone, "hecho"
	}
	if d.Run.Status == StatusPRReady {
		merge.Class, merge.Text = phaseQuestion, "te toca a vos"
	}
	return append(out, merge)
}

// stageState is the class and the text of the Stage s, number i of the way,
// when the Run got as far as the number furthest.
func stageState(d detail, s driver.Stage, t stageTally, i, furthest int) (class, text string) {
	finished := d.Run.Status == StatusPRReady || d.Run.Status == StatusMerged
	switch {
	case t.running:
		return phaseRunning, running
	case finished, i < furthest:
		return phaseDone, "hecho"
	case t.attempts == 0:
		return phasePending, "pendiente"
	case d.Run.Status == StatusRunning:
		return phaseRunning, running
	case !t.failed && (d.Direct || s != driver.StageImplementation):
		return phaseDone, "hecho"
	case d.Run.Status == StatusNeedsInfo:
		return phaseQuestion, "espera tu respuesta"
	default:
		return phaseStopped, "cortado"
	}
}

// integrated counts the tickets on the branch of the Run.
func integrated(tickets []Ticket) int {
	n := 0
	for _, t := range tickets {
		if t.Status == TicketIntegrated {
			n++
		}
	}
	return n
}

// outcomeClass is the style of an outcome of the timeline.
func outcomeClass(outcome string) string {
	switch outcome {
	case string(driver.OutcomeOK):
		return "ok"
	case running:
		return "running"
	case unknown:
		return "unknown"
	case string(driver.OutcomeOpenQuestion):
		return "question"
	default:
		return "failed"
	}
}

// defaultTab is the tab the page of the Attempt v opens with: what the
// HumanEngineer looks for first in it. Its Report, once it ended; until then,
// its transcript; and its Brief if it has none of them.
func defaultTab(v attemptView) string {
	hasReport := len(v.Report) > 0 || v.ReportRaw != ""
	switch {
	case hasReport:
		return "report"
	case v.HasTranscript:
		return "transcript"
	default:
		return "brief"
	}
}

// issueName is what the page calls an issue: its title, or its number if the
// title is unknown.
func issueName(title string, issue int) string {
	return cmp.Or(title, "Issue #"+strconv.Itoa(issue))
}
