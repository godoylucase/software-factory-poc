// Package roles holds what defines each Role of the factory: its prompt, the
// template of its Brief and the JSON Schema of its Report. They are embedded
// in the binary of the Driver.
package roles

import (
	"embed"
	"fmt"
	"path"
)

//go:embed implementer reviewer pr_writer
var files embed.FS

// Definition is what defines a Role.
type Definition struct {
	// Prompt is the instructions of the Role, in markdown.
	Prompt string
	// BriefTemplate is the text/template of the Brief of the Role.
	BriefTemplate string
	// Schema is the JSON Schema of the Report of the Role.
	Schema []byte
}

// Get returns the Definition of the Role called name, as the config names it.
func Get(name string) (Definition, error) {
	read := func(file string) ([]byte, error) {
		data, err := files.ReadFile(path.Join(name, file))
		if err != nil {
			return nil, fmt.Errorf("role %q: %w", name, err)
		}
		return data, nil
	}
	prompt, err := read("prompt.md")
	if err != nil {
		return Definition{}, err
	}
	brief, err := read("brief.md.tmpl")
	if err != nil {
		return Definition{}, err
	}
	schema, err := read("schema.json")
	if err != nil {
		return Definition{}, err
	}
	return Definition{Prompt: string(prompt), BriefTemplate: string(brief), Schema: schema}, nil
}
