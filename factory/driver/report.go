package driver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// The statuses of a Report.
const (
	statusDone         = "done"
	statusOpenQuestion = "open_question"
	statusBlocked      = "blocked"
)

// implementerReport is the Report of the Implementer, once validated.
type implementerReport struct {
	Status              string               `json:"status"`
	Summary             string               `json:"summary"`
	BlockedReason       string               `json:"blocked_reason"`
	BehaviorChanges     []behaviorChange     `json:"behavior_changes"`
	AutonomousDecisions []AutonomousDecision `json:"autonomous_decisions"`
	OpenQuestions       []openQuestion       `json:"open_questions"`
	// Findings are what the Implementer did with each Finding, in the
	// correction of the review; empty in the other rounds.
	Findings []findingOutcome `json:"findings"`
}

// findingOutcome is what the Implementer did with a Finding, by its number in
// the Brief: in one line, and whether it was a correction or an Autonomous
// Decision.
type findingOutcome struct {
	Finding int         `json:"finding"`
	Action  string      `json:"action"`
	Kind    outcomeKind `json:"kind"`
}

// outcomeKind is how the Implementer settled a Finding, as the schema of the
// Report names it.
type outcomeKind string

// The kinds of a findingOutcome: a correction, or an Autonomous Decision.
const (
	outcomeCorrection outcomeKind = "correction"
	outcomeDecision   outcomeKind = "autonomous_decision"
)

// text returns o as the comment of the Findings shows it, next to its
// Finding.
func (o findingOutcome) text() string {
	var kind string
	switch o.Kind {
	case outcomeCorrection:
		kind = "corrección"
	case outcomeDecision:
		kind = "**Autonomous Decision**"
	default:
		kind = string(o.Kind)
	}
	return fmt.Sprintf("%s (%s)", oneLine(o.Action), kind)
}

// checkFindings checks that r accounts for each of count Findings, by their
// number in the Brief: all of them, none repeated nor out of range, and that
// one settled with an Autonomous Decision comes with the decisions recorded.
// Its error says every problem.
func (r implementerReport) checkFindings(count int) error {
	var problems []string
	seen := make(map[int]bool, len(r.Findings))
	for _, o := range r.Findings {
		switch {
		case o.Finding < 1 || o.Finding > count:
			problems = append(problems, fmt.Sprintf("nombra el Finding %d, que no existe: el Brief trae %d", o.Finding, count))
		case seen[o.Finding]:
			problems = append(problems, fmt.Sprintf("repite el Finding %d", o.Finding))
		}
		seen[o.Finding] = true
		if o.Kind == outcomeDecision && len(r.AutonomousDecisions) == 0 {
			problems = append(problems, fmt.Sprintf("el Finding %d dice que fue una Autonomous Decision y `autonomous_decisions` está vacía", o.Finding))
		}
	}
	for n := 1; n <= count; n++ {
		if !seen[n] {
			problems = append(problems, fmt.Sprintf("falta el Finding %d", n))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("la lista `findings` tiene que traer una entrada por Finding: %s", strings.Join(problems, "; "))
}

// outcomes returns the entries of r by the number of their Finding.
func (r implementerReport) outcomes() map[int]findingOutcome {
	out := make(map[int]findingOutcome, len(r.Findings))
	for _, o := range r.Findings {
		out[o.Finding] = o
	}
	return out
}

type behaviorChange struct {
	Description string `json:"description"`
}

// openQuestion is a question of the Implementer, with what it recommends, so
// that a «sí» answers it, and why it asks: one of the reasons to ask.
type openQuestion struct {
	Question       string         `json:"question"`
	Context        string         `json:"context"`
	Recommendation string         `json:"recommendation"`
	Reason         QuestionReason `json:"reason"`
}

// QuestionReason is why the Implementer asks, as the schema of its Report
// names it.
type QuestionReason string

// The reasons of the Implementer to ask: a doubt, a rule of «Preguntar
// siempre» of the Autonomy Policy, or two behaviors that contradict each
// other.
const (
	reasonDoubt         QuestionReason = "doubt"
	reasonAskAlways     QuestionReason = "ask_always"
	reasonContradiction QuestionReason = "contradiction"
)

// reasonText returns reason as the comments of the Driver show it.
func reasonText(reason QuestionReason) string {
	switch reason {
	case reasonDoubt:
		return "duda"
	case reasonAskAlways:
		return "«Preguntar siempre»"
	case reasonContradiction:
		return "contradicción"
	}
	return string(reason)
}

// asked returns q as the Run Summary records it.
func (q openQuestion) asked() RunQuestion {
	return RunQuestion{Question: oneLine(q.Question), Recommendation: oneLine(q.Recommendation), Reason: q.Reason}
}

// validateReport validates raw against schema by itself, without trusting the
// runtime, and decodes it into report.
func validateReport(schema, raw []byte, report any) error {
	return validateJSON(schema, raw, "el Report", report)
}

// validateJSON validates raw, which its errors call what, against schema by
// itself and decodes it into out.
func validateJSON(schema, raw []byte, what string, out any) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return fmt.Errorf("el schema que valida %s es ilegible: %w", what, err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("schema.json", doc); err != nil {
		return fmt.Errorf("el schema que valida %s es inválido: %w", what, err)
	}
	compiled, err := c.Compile("schema.json")
	if err != nil {
		return fmt.Errorf("el schema que valida %s es inválido: %w", what, err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("%s no es JSON: %w", what, err)
	}
	if err := compiled.Validate(inst); err != nil {
		return fmt.Errorf("%s no cumple el schema: %w", what, err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s no se pudo leer: %w", what, err)
	}
	return nil
}
