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
	Status          string           `json:"status"`
	Summary         string           `json:"summary"`
	BlockedReason   string           `json:"blocked_reason"`
	BehaviorChanges []behaviorChange `json:"behavior_changes"`
	OpenQuestions   []openQuestion   `json:"open_questions"`
}

type behaviorChange struct {
	Description string `json:"description"`
}

type openQuestion struct {
	Question string `json:"question"`
	Context  string `json:"context"`
}

// validateReport validates raw against schema by itself, without trusting the
// runtime, and decodes it into report.
func validateReport(schema, raw []byte, report any) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return fmt.Errorf("el schema del Role es ilegible: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("report.json", doc); err != nil {
		return fmt.Errorf("el schema del Role es inválido: %w", err)
	}
	compiled, err := c.Compile("report.json")
	if err != nil {
		return fmt.Errorf("el schema del Role es inválido: %w", err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("el Report no es JSON: %w", err)
	}
	if err := compiled.Validate(inst); err != nil {
		return fmt.Errorf("el Report no cumple el schema: %w", err)
	}
	if err := json.Unmarshal(raw, report); err != nil {
		return fmt.Errorf("el Report no se pudo leer: %w", err)
	}
	return nil
}
