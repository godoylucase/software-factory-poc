package driver_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// validConfig is a complete config in the versioned format; the tests derive
// invalid configs from it by replacing one piece.
const validConfig = `{
  "github": {"executable": "gh", "repo": "owner/repo"},
  "runtimes": {"claude": {"executable": "claude"}},
  "roles": {
    "implementer": {"claude": {"model": "claude-opus-5-5", "effort": "medium", "timeout": "45m"}},
    "reviewer": {"claude": {"model": "claude-opus-5-5", "effort": "high", "timeout": "30m"}},
    "pr_writer": {"claude": {"model": "claude-sonnet-5-5", "effort": "low", "timeout": "10m"}}
  },
  "attempts": {"implementation": 3},
  "gate": {"failure_log_lines": 40}
}`

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestLoadConfig_ReadsEveryDeclaredValue(t *testing.T) {
	t.Parallel()

	cfg, err := driver.LoadConfig(writeConfig(t, validConfig))
	require.NoError(t, err)

	require.Equal(t, driver.GitHubConfig{Executable: "gh", Repo: "owner/repo", BaseBranch: "main"}, cfg.GitHub)
	require.Equal(t, "claude", cfg.Runtimes["claude"].Executable)
	require.Equal(t, driver.RoleSettings{Model: "claude-opus-5-5", Effort: "medium", Timeout: 45 * time.Minute},
		cfg.Role(driver.RoleImplementer, "claude"))
	require.Equal(t, driver.RoleSettings{Model: "claude-opus-5-5", Effort: "high", Timeout: 30 * time.Minute},
		cfg.Role(driver.RoleReviewer, "claude"))
	require.Equal(t, driver.RoleSettings{Model: "claude-sonnet-5-5", Effort: "low", Timeout: 10 * time.Minute},
		cfg.Role(driver.RolePRWriter, "claude"))
	require.Equal(t, 40, cfg.Gate.FailureLogLines)
	require.Equal(t, 3, cfg.Attempts(driver.StageImplementation))
}

// TestLoadConfig_AcceptsARuntimeItDoesNotKnow checks that the config does
// not decide which runtimes are valid: the adapters of the Driver do.
func TestLoadConfig_AcceptsARuntimeItDoesNotKnow(t *testing.T) {
	t.Parallel()
	content := strings.Replace(validConfig, `"runtimes": {`, `"runtimes": {"codex": {"executable": "codex"}, `, 1)
	for _, role := range []string{"implementer", "reviewer", "pr_writer"} {
		content = strings.Replace(content, `"`+role+`": {`, `"`+role+`": {"codex": {"model": "m", "effort": "e", "timeout": "1m"}, `, 1)
	}

	cfg, err := driver.LoadConfig(writeConfig(t, content))

	require.NoError(t, err)
	require.Equal(t, "codex", cfg.Runtimes["codex"].Executable)
	require.Equal(t, driver.RoleSettings{Model: "m", Effort: "e", Timeout: time.Minute}, cfg.Role(driver.RoleReviewer, "codex"))
}

func TestLoadConfig_AttemptsDefaultToTwoPerStage(t *testing.T) {
	t.Parallel()

	cfg, err := driver.LoadConfig(writeConfig(t, validConfig))
	require.NoError(t, err)

	require.Equal(t, 2, cfg.Attempts(driver.StageReview))
	require.Equal(t, 2, cfg.Attempts(driver.StagePR))
	require.Equal(t, 2, cfg.Attempts(driver.StageIntegration))
}

func TestLoadConfig_ConcurrencyOfTheImplementers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		concurrency string
		want        int
	}{
		{name: "defaults to three when the config leaves it out", want: 3},
		{name: "defaults to three when concurrency leaves it out", concurrency: `"concurrency": {}, `, want: 3},
		{name: "reads the configured value", concurrency: `"concurrency": {"implementers": 5}, `, want: 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			content := strings.Replace(validConfig, `"attempts":`, tt.concurrency+`"attempts":`, 1)
			cfg, err := driver.LoadConfig(writeConfig(t, content))
			require.NoError(t, err)

			require.Equal(t, tt.want, cfg.Concurrency.Implementers)
		})
	}
}

func TestLoadConfig_BaseBranchAndContextPointersHaveDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := driver.LoadConfig(writeConfig(t, validConfig))
	require.NoError(t, err)

	require.Equal(t, "main", cfg.GitHub.BaseBranch)
	require.Equal(t, []string{"AGENTS.md", "CODING_STANDARDS.md", "GLOSSARY.md"}, cfg.ContextPointers)
}

func TestLoadConfig_ReadsTheBaseBranchAndTheContextPointers(t *testing.T) {
	t.Parallel()

	content := strings.Replace(validConfig, `"repo": "owner/repo"}`, `"repo": "owner/repo", "base_branch": "develop"}`, 1)
	content = strings.Replace(content, `"attempts":`, `"context_pointers": ["AGENTS.md", "docs/STYLE.md", "GLOSSARY-MAP.md"], "attempts":`, 1)
	cfg, err := driver.LoadConfig(writeConfig(t, content))
	require.NoError(t, err)

	require.Equal(t, "develop", cfg.GitHub.BaseBranch)
	require.Equal(t, []string{"AGENTS.md", "docs/STYLE.md", "GLOSSARY-MAP.md"}, cfg.ContextPointers)
}

func TestLoadConfig_SingleAgentMaxLinesOfTheReview(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		review string
		want   int
	}{
		{name: "defaults to 400 when the config leaves it out", want: 400},
		{name: "defaults to 400 when review leaves it out", review: `"review": {}, `, want: 400},
		{name: "reads the configured value", review: `"review": {"single_agent_max_lines": 120}, `, want: 120},
		{name: "reads zero, always two axes", review: `"review": {"single_agent_max_lines": 0}, `, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			content := strings.Replace(validConfig, `"attempts":`, tt.review+`"attempts":`, 1)
			cfg, err := driver.LoadConfig(writeConfig(t, content))
			require.NoError(t, err)

			require.Equal(t, tt.want, cfg.Review.SingleAgentMaxLines)
		})
	}
}

func TestLoadConfig_ReadsTheAttemptsOfTheIntegration(t *testing.T) {
	t.Parallel()

	content := strings.Replace(validConfig, `"attempts": {"implementation": 3}`, `"attempts": {"implementation": 3, "integration": 4}`, 1)
	cfg, err := driver.LoadConfig(writeConfig(t, content))
	require.NoError(t, err)

	require.Equal(t, 4, cfg.Attempts(driver.StageIntegration))
}

// TestLoadConfig_AcceptsTheCompletedTemplate checks that the factory.json
// template the factory ships, once the client completes its TODO(factory):,
// is valid. The config of a client lives in its repo and the Driver validates
// it when it starts: no test of the factory reads it.
func TestLoadConfig_AcceptsTheCompletedTemplate(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile(filepath.Join("..", "templates", "factory.json"))
	require.NoError(t, err)
	todo := regexp.MustCompile(`"TODO\(factory\):[^"]*"`)
	require.Len(t, todo.FindAll(content, -1), 1, "the client completes only the repo")

	completed := todo.ReplaceAllString(string(content), `"owner/name"`)
	path := filepath.Join(t.TempDir(), "factory.json")
	require.NoError(t, os.WriteFile(path, []byte(completed), 0o600)) //nolint:gosec // the test writes the template in its temporary directory
	cfg, err := driver.LoadConfig(path)

	require.NoError(t, err)
	require.Equal(t, "owner/name", cfg.GitHub.Repo)
	require.Contains(t, string(content), `"single_agent_max_lines": 400`, "the template carries the key explicitly")
	require.Equal(t, 400, cfg.Review.SingleAgentMaxLines)
}

func TestLoadConfig_RejectsInvalidConfig(t *testing.T) {
	t.Parallel()

	roles := func(implementer string) string {
		return `"roles": {
    "implementer": {"claude": ` + implementer + `},
    "reviewer": {"claude": {"model": "m", "effort": "e", "timeout": "1m"}},
    "pr_writer": {"claude": {"model": "m", "effort": "e", "timeout": "1m"}}
  }`
	}
	build := func(github, runtimes, rolesJSON, attempts, gate string) string {
		return `{"github": ` + github + `, "runtimes": ` + runtimes + `, ` + rolesJSON +
			`, "attempts": ` + attempts + `, "gate": ` + gate + `}`
	}
	const (
		okGitHub   = `{"executable": "gh", "repo": "owner/repo"}`
		okRuntimes = `{"claude": {"executable": "claude"}}`
		okRole     = `{"model": "m", "effort": "e", "timeout": "1m"}`
		okAttempts = `{}`
		okGate     = `{"failure_log_lines": 10}`
	)
	withConcurrency := func(concurrency string) string {
		return `{"github": ` + okGitHub + `, "runtimes": ` + okRuntimes + `, ` + roles(okRole) +
			`, "concurrency": ` + concurrency + `, "attempts": ` + okAttempts + `, "gate": ` + okGate + `}`
	}

	withReview := func(review string) string {
		return `{"github": ` + okGitHub + `, "runtimes": ` + okRuntimes + `, ` + roles(okRole) +
			`, "review": ` + review + `, "attempts": ` + okAttempts + `, "gate": ` + okGate + `}`
	}

	withPointers := func(pointers string) string {
		return `{"github": ` + okGitHub + `, "runtimes": ` + okRuntimes + `, ` + roles(okRole) +
			`, "context_pointers": ` + pointers + `, "attempts": ` + okAttempts + `, "gate": ` + okGate + `}`
	}

	tests := []struct {
		name    string
		content string
		wantMsg string
	}{
		{"not JSON", `{`, "config"},
		{"unknown field", `{"surprise": 1}`, "surprise"},
		{"missing gh executable", build(`{"repo": "owner/repo"}`, okRuntimes, roles(okRole), okAttempts, okGate), "github.executable"},
		{"repo without owner", build(`{"executable": "gh", "repo": "repo"}`, okRuntimes, roles(okRole), okAttempts, okGate), "github.repo"},
		{"no runtimes", build(okGitHub, `{}`, roles(okRole), okAttempts, okGate), "runtimes"},
		{"runtime without its role settings", build(okGitHub, `{"claude": {"executable": "claude"}, "codex": {"executable": "codex"}}`, roles(okRole), okAttempts, okGate), "roles.implementer.codex"},
		{"unknown runtime without executable", build(okGitHub, `{"claude": {"executable": "claude"}, "codex": {"executable": " "}}`, roles(okRole), okAttempts, okGate), "runtimes.codex.executable"},
		{"runtime without executable", build(okGitHub, `{"claude": {}}`, roles(okRole), okAttempts, okGate), "runtimes.claude.executable"},
		{"missing role", build(okGitHub, okRuntimes, `"roles": {"implementer": {"claude": `+okRole+`}, "reviewer": {"claude": `+okRole+`}}`, okAttempts, okGate), "pr_writer"},
		{"unknown role", build(okGitHub, okRuntimes, `"roles": {"implementer": {"claude": `+okRole+`}, "reviewer": {"claude": `+okRole+`}, "pr_writer": {"claude": `+okRole+`}, "merger": {"claude": `+okRole+`}}`, okAttempts, okGate), "merger"},
		{"role without the runtime", build(okGitHub, okRuntimes, `"roles": {"implementer": {}, "reviewer": {"claude": `+okRole+`}, "pr_writer": {"claude": `+okRole+`}}`, okAttempts, okGate), "roles.implementer.claude"},
		{"role without model", build(okGitHub, okRuntimes, roles(`{"effort": "e", "timeout": "1m"}`), okAttempts, okGate), "roles.implementer.claude.model"},
		{"role without effort", build(okGitHub, okRuntimes, roles(`{"model": "m", "timeout": "1m"}`), okAttempts, okGate), "roles.implementer.claude.effort"},
		{"unparsable timeout", build(okGitHub, okRuntimes, roles(`{"model": "m", "effort": "e", "timeout": "soon"}`), okAttempts, okGate), "roles.implementer.claude.timeout"},
		{"non-positive timeout", build(okGitHub, okRuntimes, roles(`{"model": "m", "effort": "e", "timeout": "0s"}`), okAttempts, okGate), "roles.implementer.claude.timeout"},
		{"zero implementers", withConcurrency(`{"implementers": 0}`), "concurrency.implementers"},
		{"negative implementers", withConcurrency(`{"implementers": -2}`), "concurrency.implementers"},
		{"implementers that are not a number", withConcurrency(`{"implementers": "3"}`), "implementers"},
		{"unknown field in concurrency", withConcurrency(`{"reviewers": 2}`), "reviewers"},
		{"negative single agent max lines", withReview(`{"single_agent_max_lines": -1}`), "review.single_agent_max_lines"},
		{"single agent max lines that is not an integer", withReview(`{"single_agent_max_lines": 1.5}`), "single_agent_max_lines"},
		{"single agent max lines that is not a number", withReview(`{"single_agent_max_lines": "400"}`), "single_agent_max_lines"},
		{"unknown field in review", withReview(`{"axes": 2}`), "axes"},
		{"zero integration attempts", build(okGitHub, okRuntimes, roles(okRole), `{"integration": 0}`, okGate), "attempts.integration"},
		{"negative integration attempts", build(okGitHub, okRuntimes, roles(okRole), `{"integration": -1}`, okGate), "attempts.integration"},
		{"negative attempts", build(okGitHub, okRuntimes, roles(okRole), `{"review": -1}`, okGate), "attempts.review"},
		{"unknown stage", build(okGitHub, okRuntimes, roles(okRole), `{"merge": 2}`, okGate), "merge"},
		{"empty gate.targets", build(okGitHub, okRuntimes, roles(okRole), okAttempts, `{"targets": [], "failure_log_lines": 10}`), "factory-gate"},
		{"no failure log lines", build(okGitHub, okRuntimes, roles(okRole), okAttempts, `{}`), "gate.failure_log_lines"},
		{"unknown field in gate", build(okGitHub, okRuntimes, roles(okRole), okAttempts, `{"failure_log_lines": 10, "target": "check"}`), "target"},
		{"context pointers without AGENTS.md first", withPointers(`["CODING_STANDARDS.md", "AGENTS.md"]`), "context_pointers"},
		{"context pointers without AGENTS.md", withPointers(`["CODING_STANDARDS.md"]`), "context_pointers"},
		{"empty context pointers", withPointers(`[]`), "context_pointers"},
		{"blank context pointer", withPointers(`["AGENTS.md", " "]`), "context_pointers"},
		{"blank base branch", build(`{"executable": "gh", "repo": "owner/repo", "base_branch": " "}`, okRuntimes, roles(okRole), okAttempts, okGate), "github.base_branch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := driver.LoadConfig(writeConfig(t, tt.content))
			require.Error(t, err)
			require.ErrorContains(t, err, tt.wantMsg)
		})
	}
}

// TestLoadConfig_ExplainsHowToMoveGateTargetsToFactoryGate checks that a
// config from before factory-gate stops with the line its Makefile needs.
func TestLoadConfig_ExplainsHowToMoveGateTargetsToFactoryGate(t *testing.T) {
	t.Parallel()

	content := strings.Replace(validConfig, `"gate": {"failure_log_lines": 40}`,
		`"gate": {"targets": ["check", "test-integration"], "failure_log_lines": 40}`, 1)
	require.NotEqual(t, validConfig, content, "the fixture has the gate")

	_, err := driver.LoadConfig(writeConfig(t, content))

	require.Error(t, err)
	require.ErrorContains(t, err, "gate.targets")
	require.ErrorContains(t, err, "factory-gate: check test-integration", "the line the Makefile needs")
	require.ErrorContains(t, err, "Makefile")
}

func TestLoadConfig_MissingFile(t *testing.T) {
	t.Parallel()

	_, err := driver.LoadConfig(filepath.Join(t.TempDir(), "absent.json"))
	require.Error(t, err)
}
