package driver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// Role is the inference responsibility an Atomic Agent fulfills.
type Role string

// The Roles of a Run, as the config names them.
const (
	RoleImplementer Role = "implementer"
	RoleReviewer    Role = "reviewer"
	RolePRWriter    Role = "pr_writer"
)

var allRoles = []Role{RoleImplementer, RoleReviewer, RolePRWriter}

// roleTitles are how the messages of the Driver name each Role.
var roleTitles = map[Role]string{
	RoleImplementer: "Implementer",
	RoleReviewer:    "Reviewer",
	RolePRWriter:    "PR Writer",
}

// title is how the messages of the Driver name r.
func (r Role) title() string {
	if t, ok := roleTitles[r]; ok {
		return t
	}
	return string(r)
}

// Stage is a unit of work of a Run that has its own Attempts.
type Stage string

// The Stages that invoke Atomic Agents, as the config names them.
const (
	StageImplementation Stage = "implementation"
	StageReview         Stage = "review"
	StagePR             Stage = "pr"
)

var stages = []Stage{StageImplementation, StageReview, StagePR}

// defaultAttempts is the number of Attempts of a Stage the config leaves out.
const defaultAttempts = 2

// RuntimeName is the name of a runtime of the Atomic Agents, as
// FACTORY_RUNTIME and the config name it.
type RuntimeName string

// DefaultRuntime is the runtime of a Run when FACTORY_RUNTIME is empty.
const DefaultRuntime RuntimeName = "claude"

// runtimes are the values FACTORY_RUNTIME (and the config) accept.
var runtimes = []RuntimeName{DefaultRuntime}

// runtimeList joins names for a message.
func runtimeList(names []RuntimeName) string {
	list := make([]string, len(names))
	for i, name := range names {
		list[i] = string(name)
	}
	return strings.Join(list, ", ")
}

// Config is the versioned config of the Driver, loaded and validated at start.
type Config struct {
	GitHub   GitHubConfig
	Runtimes map[RuntimeName]RuntimeConfig
	Gate     GateConfig

	roles    map[Role]map[RuntimeName]RoleSettings
	attempts map[Stage]int
}

// GitHubConfig says how the real GitHub adapter reaches GitHub: the path of
// the gh executable and the repository, as owner/name.
type GitHubConfig struct {
	Executable string `json:"executable"`
	Repo       string `json:"repo"`
}

// RuntimeConfig says how to run the Atomic Agents of a runtime.
type RuntimeConfig struct {
	Executable string `json:"executable"`
}

// GateConfig declares the make targets of the Gate of the ticket and how many
// lines of a failed log travel with the failure.
type GateConfig struct {
	Targets         []string `json:"targets"`
	FailureLogLines int      `json:"failure_log_lines"`
}

// RoleSettings are the model, effort and timeout of a Role in one runtime.
type RoleSettings struct {
	Model   string
	Effort  string
	Timeout time.Duration
}

// Role returns the settings of role in runtime.
func (c Config) Role(role Role, runtime RuntimeName) RoleSettings {
	return c.roles[role][runtime]
}

// Attempts returns how many Attempts stage has: the configured value, or
// defaultAttempts when the config leaves it out.
func (c Config) Attempts(stage Stage) int {
	if n, ok := c.attempts[stage]; ok {
		return n
	}
	return defaultAttempts
}

type fileConfig struct {
	GitHub   GitHubConfig                               `json:"github"`
	Runtimes map[RuntimeName]RuntimeConfig              `json:"runtimes"`
	Roles    map[string]map[RuntimeName]fileRoleSetting `json:"roles"`
	Attempts map[string]int                             `json:"attempts"`
	Gate     GateConfig                                 `json:"gate"`
}

type fileRoleSetting struct {
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Timeout string `json:"timeout"`
}

// LoadConfig reads the config at path and validates it. The error names the
// first invalid field.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path of the config is an input of the Driver
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var fc fileConfig
	if err := dec.Decode(&fc); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	cfg, err := fc.validate()
	if err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	return cfg, nil
}

func (fc fileConfig) validate() (Config, error) {
	if strings.TrimSpace(fc.GitHub.Executable) == "" {
		return Config{}, errors.New("github.executable está vacío")
	}
	if owner, name, ok := strings.Cut(fc.GitHub.Repo, "/"); !ok || owner == "" || name == "" {
		return Config{}, fmt.Errorf("github.repo %q no tiene la forma owner/name", fc.GitHub.Repo)
	}
	if len(fc.Runtimes) == 0 {
		return Config{}, errors.New("runtimes no declara ningún runtime")
	}
	runtimeNames := slices.Sorted(maps.Keys(fc.Runtimes))
	for _, name := range runtimeNames {
		if !slices.Contains(runtimes, name) {
			return Config{}, fmt.Errorf("runtimes: runtime %q desconocido (válidos: %s)", name, runtimeList(runtimes))
		}
		if strings.TrimSpace(fc.Runtimes[name].Executable) == "" {
			return Config{}, fmt.Errorf("runtimes.%s.executable está vacío", name)
		}
	}

	cfg := Config{
		GitHub:   fc.GitHub,
		Runtimes: fc.Runtimes,
		Gate:     fc.Gate,
		roles:    make(map[Role]map[RuntimeName]RoleSettings, len(allRoles)),
		attempts: make(map[Stage]int, len(fc.Attempts)),
	}
	for _, name := range slices.Sorted(maps.Keys(fc.Roles)) {
		if !slices.Contains(allRoles, Role(name)) {
			return Config{}, fmt.Errorf("roles: role %q desconocido", name)
		}
	}
	for _, role := range allRoles {
		perRuntime, ok := fc.Roles[string(role)]
		if !ok {
			return Config{}, fmt.Errorf("roles.%s falta", role)
		}
		cfg.roles[role] = make(map[RuntimeName]RoleSettings, len(fc.Runtimes))
		for _, runtime := range runtimeNames {
			field := fmt.Sprintf("roles.%s.%s", role, runtime)
			setting, ok := perRuntime[runtime]
			if !ok {
				return Config{}, fmt.Errorf("%s falta", field)
			}
			settings, err := setting.validate(field)
			if err != nil {
				return Config{}, err
			}
			cfg.roles[role][runtime] = settings
		}
	}
	for _, name := range slices.Sorted(maps.Keys(fc.Attempts)) {
		if !slices.Contains(stages, Stage(name)) {
			return Config{}, fmt.Errorf("attempts: stage %q desconocido", name)
		}
		if fc.Attempts[name] < 1 {
			return Config{}, fmt.Errorf("attempts.%s debe ser al menos 1", name)
		}
		cfg.attempts[Stage(name)] = fc.Attempts[name]
	}
	if len(fc.Gate.Targets) == 0 {
		return Config{}, errors.New("gate.targets no declara ningún target de make")
	}
	for _, target := range fc.Gate.Targets {
		if strings.TrimSpace(target) == "" {
			return Config{}, errors.New("gate.targets tiene un target vacío")
		}
	}
	if fc.Gate.FailureLogLines < 1 {
		return Config{}, errors.New("gate.failure_log_lines debe ser al menos 1")
	}
	return cfg, nil
}

func (s fileRoleSetting) validate(field string) (RoleSettings, error) {
	if strings.TrimSpace(s.Model) == "" {
		return RoleSettings{}, fmt.Errorf("%s.model está vacío", field)
	}
	if strings.TrimSpace(s.Effort) == "" {
		return RoleSettings{}, fmt.Errorf("%s.effort está vacío", field)
	}
	timeout, err := time.ParseDuration(s.Timeout)
	if err != nil {
		return RoleSettings{}, fmt.Errorf("%s.timeout: %w", field, err)
	}
	if timeout <= 0 {
		return RoleSettings{}, fmt.Errorf("%s.timeout debe ser positivo", field)
	}
	return RoleSettings{Model: s.Model, Effort: s.Effort, Timeout: timeout}, nil
}
