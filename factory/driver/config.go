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
	"unicode"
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

// Edits says that the Atomic Agent of r may edit the worktree: only the
// Implementer. The Reviewer and the PR Writer do not edit code.
func (r Role) Edits() bool {
	return r == RoleImplementer
}

// Stage is a unit of work of a Run that has its own Attempts.
type Stage string

// The Stages that invoke Atomic Agents, as the config names them.
const (
	StageImplementation Stage = "implementation"
	// StageIntegration is the integration of a ticket of a Breakdown: the
	// Implementer resolves the conflicts of the merge of the integration
	// branch or turns its Gate green.
	StageIntegration Stage = "integration"
	StageReview      Stage = "review"
	StagePR          Stage = "pr"
)

var stages = []Stage{StageImplementation, StageIntegration, StageReview, StagePR}

// defaultAttempts is the number of Attempts of a Stage the config leaves out.
const defaultAttempts = 2

// defaultImplementers is how many tickets run in parallel when the config
// leaves concurrency.implementers out.
const defaultImplementers = 3

// defaultBaseBranch is the branch of origin a Run starts from when the config
// leaves github.base_branch out.
const defaultBaseBranch = "main"

// firstContextPointer is the context pointer every Brief names first.
const firstContextPointer = "AGENTS.md"

// defaultContextPointers are the context pointers of every Brief when the
// config leaves context_pointers out.
var defaultContextPointers = []string{firstContextPointer, "CODING_STANDARDS.md", "GLOSSARY.md"}

// RuntimeName is the name of a runtime of the Atomic Agents, as
// FACTORY_RUNTIME and the config name it.
type RuntimeName string

// DefaultRuntime is the runtime of a Run when FACTORY_RUNTIME is empty.
const DefaultRuntime RuntimeName = "claude"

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
	GitHub      GitHubConfig
	Runtimes    map[RuntimeName]RuntimeConfig
	Gate        GateConfig
	Concurrency ConcurrencyConfig
	Review      ReviewConfig
	// ContextPointers are the paths of the repo every Brief points at, in
	// order: AGENTS.md always goes first.
	ContextPointers []string

	roles    map[Role]map[RuntimeName]RoleSettings
	attempts map[Stage]int
}

// defaultSingleAgentMaxLines is the size of the diff up to which a single
// agent reviews when the config leaves review.single_agent_max_lines out.
const defaultSingleAgentMaxLines = 400

// ReviewConfig says how the Reviewer reviews.
type ReviewConfig struct {
	// SingleAgentMaxLines is the most changed lines since the fixed point
	// that a single agent reviews, without subagents; above it, the review
	// has two axes. Zero means always two axes.
	SingleAgentMaxLines int
}

type fileReview struct {
	// SingleAgentMaxLines is nil when the config leaves it out.
	SingleAgentMaxLines *int `json:"single_agent_max_lines"`
}

// ConcurrencyConfig says how much of a Run with a Breakdown runs in
// parallel.
type ConcurrencyConfig struct {
	// Implementers is how many tickets run at once; the integration has a
	// single lane.
	Implementers int
}

// GitHubConfig says how the real GitHub adapter reaches GitHub (the path of
// the gh executable and the repository, as owner/name) and the branch of
// origin a Run starts from and opens its PR against.
type GitHubConfig struct {
	Executable string `json:"executable"`
	Repo       string `json:"repo"`
	BaseBranch string `json:"base_branch"`
}

// RuntimeConfig says how to run the Atomic Agents of a runtime.
type RuntimeConfig struct {
	Executable string `json:"executable"`
}

// GateConfig says how many lines of the log of a red Gate travel with the
// failure. What the Gate runs is the client's: its Makefile defines
// gateTarget.
type GateConfig struct {
	FailureLogLines int
}

// gateTarget is the make target the Driver runs as the Gate of the ticket.
const gateTarget = "factory-gate"

type fileGate struct {
	// Targets is the list of make targets of the Gate before gateTarget: a
	// config that still has it stops with how to move it to the Makefile.
	Targets         *[]string `json:"targets"`
	FailureLogLines int       `json:"failure_log_lines"`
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

// baseRef is the remote-tracking ref of the base branch: the branch a Run
// starts from and the fixed point of the review is computed against.
func (c Config) baseRef() string {
	return "origin/" + c.GitHub.BaseBranch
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
	GitHub      GitHubConfig                               `json:"github"`
	Runtimes    map[RuntimeName]RuntimeConfig              `json:"runtimes"`
	Roles       map[string]map[RuntimeName]fileRoleSetting `json:"roles"`
	Attempts    map[string]int                             `json:"attempts"`
	Gate        fileGate                                   `json:"gate"`
	Concurrency fileConcurrency                            `json:"concurrency"`
	Review      fileReview                                 `json:"review"`
	// ContextPointers is nil when the config leaves it out.
	ContextPointers *[]string `json:"context_pointers"`
}

type fileConcurrency struct {
	// Implementers is nil when the config leaves it out.
	Implementers *int `json:"implementers"`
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
	github := fc.GitHub
	if github.BaseBranch == "" {
		github.BaseBranch = defaultBaseBranch
	}
	if strings.ContainsFunc(github.BaseBranch, unicode.IsSpace) {
		return Config{}, fmt.Errorf("github.base_branch %q no es un nombre de rama", github.BaseBranch)
	}
	pointers, err := fc.contextPointers()
	if err != nil {
		return Config{}, err
	}
	if len(fc.Runtimes) == 0 {
		return Config{}, errors.New("runtimes no declara ningún runtime")
	}
	runtimeNames := slices.Sorted(maps.Keys(fc.Runtimes))
	// Which runtimes are valid is up to the adapters of the Driver: the
	// preflight and factory-doctor report a runtime without one.
	for _, name := range runtimeNames {
		if strings.TrimSpace(fc.Runtimes[name].Executable) == "" {
			return Config{}, fmt.Errorf("runtimes.%s.executable está vacío", name)
		}
	}

	cfg := Config{
		GitHub:          github,
		Runtimes:        fc.Runtimes,
		Gate:            GateConfig{FailureLogLines: fc.Gate.FailureLogLines},
		Concurrency:     ConcurrencyConfig{Implementers: defaultImplementers},
		Review:          ReviewConfig{SingleAgentMaxLines: defaultSingleAgentMaxLines},
		ContextPointers: pointers,
		roles:           make(map[Role]map[RuntimeName]RoleSettings, len(allRoles)),
		attempts:        make(map[Stage]int, len(fc.Attempts)),
	}
	if n := fc.Concurrency.Implementers; n != nil {
		if *n < 1 {
			return Config{}, errors.New("concurrency.implementers debe ser al menos 1")
		}
		cfg.Concurrency.Implementers = *n
	}
	if n := fc.Review.SingleAgentMaxLines; n != nil {
		if *n < 0 {
			return Config{}, errors.New("review.single_agent_max_lines no puede ser negativo")
		}
		cfg.Review.SingleAgentMaxLines = *n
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
	if fc.Gate.Targets != nil {
		return Config{}, gateTargetsErr(*fc.Gate.Targets)
	}
	if fc.Gate.FailureLogLines < 1 {
		return Config{}, errors.New("gate.failure_log_lines debe ser al menos 1")
	}
	return cfg, nil
}

// gateTargetsErr explains how to move the targets of gate.targets to
// gateTarget in the Makefile.
func gateTargetsErr(targets []string) error {
	prereqs := strings.Join(slices.DeleteFunc(slices.Clone(targets), func(t string) bool { return strings.TrimSpace(t) == "" }), " ")
	if prereqs == "" {
		prereqs = "<targets>"
	}
	return fmt.Errorf("gate.targets ya no existe: el Gate del ticket es `make %[1]s`. "+
		"Definí en el Makefile del repo la regla `%[1]s: %[2]s` y borrá gate.targets de la config", gateTarget, prereqs)
}

// contextPointers returns the context pointers of the config, or
// defaultContextPointers when it leaves them out.
func (fc fileConfig) contextPointers() ([]string, error) {
	if fc.ContextPointers == nil {
		return slices.Clone(defaultContextPointers), nil
	}
	pointers := *fc.ContextPointers
	if len(pointers) == 0 || pointers[0] != firstContextPointer {
		return nil, fmt.Errorf("context_pointers tiene que empezar con %s", firstContextPointer)
	}
	for _, p := range pointers {
		if strings.TrimSpace(p) == "" {
			return nil, errors.New("context_pointers tiene una ruta vacía")
		}
	}
	return slices.Clone(pointers), nil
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
