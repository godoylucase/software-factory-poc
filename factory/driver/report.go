package driver

import (
	"bytes"
	"encoding/json"
	"fmt"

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
	AutonomousDecisions []autonomousDecision `json:"autonomous_decisions"`
	OpenQuestions       []openQuestion       `json:"open_questions"`
}

type behaviorChange struct {
	Description string `json:"description"`
}

// autonomousDecision is an Autonomous Decision of the Implementer, with its
// four data: what had to be decided, what it chose, what it discarded and
// why.
type autonomousDecision struct {
	Decision  string `json:"decision"`
	Chosen    string `json:"chosen"`
	Discarded string `json:"discarded"`
	Reason    string `json:"reason"`
}

// openQuestion is a question of the Implementer, with what it recommends, so
// that a «sí» answers it, and why it asks: one of the reasons to ask.
type openQuestion struct {
	Question       string `json:"question"`
	Context        string `json:"context"`
	Recommendation string `json:"recommendation"`
	Reason         string `json:"reason"`
}

// The reasons of the Implementer to ask, as the schema of its Report names
// them: a doubt, a rule of «Preguntar siempre» of the Autonomy Policy, or two
// behaviors that contradict each other.
const (
	reasonDoubt         = "doubt"
	reasonAskAlways     = "ask_always"
	reasonContradiction = "contradiction"
)

// reasonText returns reason as the comments of the Driver show it.
func reasonText(reason string) string {
	switch reason {
	case reasonDoubt:
		return "duda"
	case reasonAskAlways:
		return "«Preguntar siempre»"
	case reasonContradiction:
		return "contradicción"
	}
	return reason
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
