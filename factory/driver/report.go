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
