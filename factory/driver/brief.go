package driver

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/godoylucase/event-handlers/factory/roles"
)

// briefData fills the template of a Brief.
type briefData struct {
	// Instructions are the instructions of the Role, which open the Brief.
	Instructions string
	// FixedPoint is the commit the Reviewer reviews from; empty for the
	// Implementer.
	FixedPoint string
	// BaseRef is the remote-tracking ref of the base branch of the Run, the
	// one the fixed point is computed against.
	BaseRef string
	// BehaviorChanges are the Behavior-Change: trailers of the commits of
	// the Run; only the PR Writer gets them.
	BehaviorChanges []string
	Attempt         int
	MaxAttempts     int
	Ticket          Issue
	// Parent is the issue of the Run.
	Parent Issue
	// Direct says that the Run is a Direct Run, so the ticket is the issue.
	Direct bool
	// Failure is what the Attempt has to fix; empty in the first Attempt.
	Failure string
	// ContextPointers are the paths of the repo the Brief points at, in the
	// order of the config.
	ContextPointers []string
}

func renderBrief(def roles.Definition, data briefData) (string, error) {
	tmpl, err := template.New("brief").Option("missingkey=error").Parse(def.BriefTemplate)
	if err != nil {
		return "", fmt.Errorf("la plantilla del Brief es inválida: %w", err)
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, data); err != nil {
		return "", fmt.Errorf("no se pudo armar el Brief: %w", err)
	}
	return b.String(), nil
}

func writeAudit(dir, name string, data []byte) error {
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("no se pudo guardar la auditoría en %s: %w", path, err)
	}
	return nil
}

// oneLine joins the lines of s, so it fits in a subject or a trailer.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
