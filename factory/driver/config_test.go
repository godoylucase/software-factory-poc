package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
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
  "gate": {"targets": ["check", "test-integration"], "failure_log_lines": 40}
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

	require.Equal(t, driver.GitHubConfig{Executable: "gh", Repo: "owner/repo"}, cfg.GitHub)
	require.Equal(t, "claude", cfg.Runtimes["claude"].Executable)
	require.Equal(t, driver.RoleSettings{Model: "claude-opus-5-5", Effort: "medium", Timeout: 45 * time.Minute},
		cfg.Role(driver.RoleImplementer, "claude"))
	require.Equal(t, driver.RoleSettings{Model: "claude-opus-5-5", Effort: "high", Timeout: 30 * time.Minute},
		cfg.Role(driver.RoleReviewer, "claude"))
	require.Equal(t, driver.RoleSettings{Model: "claude-sonnet-5-5", Effort: "low", Timeout: 10 * time.Minute},
		cfg.Role(driver.RolePRWriter, "claude"))
	require.Equal(t, []string{"check", "test-integration"}, cfg.Gate.Targets)
	require.Equal(t, 40, cfg.Gate.FailureLogLines)
	require.Equal(t, 3, cfg.Attempts(driver.StageImplementation))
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

func TestLoadConfig_ReadsTheAttemptsOfTheIntegration(t *testing.T) {
	t.Parallel()

	content := strings.Replace(validConfig, `"attempts": {"implementation": 3}`, `"attempts": {"implementation": 3, "integration": 4}`, 1)
	cfg, err := driver.LoadConfig(writeConfig(t, content))
	require.NoError(t, err)

	require.Equal(t, 4, cfg.Attempts(driver.StageIntegration))
}

func TestLoadConfig_VersionedConfigOfThisRepo(t *testing.T) {
	t.Parallel()

	cfg, err := driver.LoadConfig(filepath.Join("..", "config.json"))
	require.NoError(t, err)

	require.Equal(t, []string{"check", "test-integration"}, cfg.Gate.Targets)
	impl := cfg.Role(driver.RoleImplementer, "claude")
	require.Equal(t, "claude-opus-5-5", impl.Model)
	require.Equal(t, "medium", impl.Effort)
	require.Equal(t, "godoylucase/event-handlers", cfg.GitHub.Repo)
	require.Equal(t, 3, cfg.Concurrency.Implementers)
	for _, stage := range []driver.Stage{driver.StageImplementation, driver.StageIntegration, driver.StageReview, driver.StagePR} {
		require.Equal(t, 2, cfg.Attempts(stage), "stage %s", stage)
	}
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
		okGate     = `{"targets": ["check"], "failure_log_lines": 10}`
	)
	withConcurrency := func(concurrency string) string {
		return `{"github": ` + okGitHub + `, "runtimes": ` + okRuntimes + `, ` + roles(okRole) +
			`, "concurrency": ` + concurrency + `, "attempts": ` + okAttempts + `, "gate": ` + okGate + `}`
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
		{"unknown runtime", build(okGitHub, `{"claude": {"executable": "claude"}, "codex": {"executable": "codex"}}`, roles(okRole), okAttempts, okGate), "codex"},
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
		{"zero integration attempts", build(okGitHub, okRuntimes, roles(okRole), `{"integration": 0}`, okGate), "attempts.integration"},
		{"negative integration attempts", build(okGitHub, okRuntimes, roles(okRole), `{"integration": -1}`, okGate), "attempts.integration"},
		{"negative attempts", build(okGitHub, okRuntimes, roles(okRole), `{"review": -1}`, okGate), "attempts.review"},
		{"unknown stage", build(okGitHub, okRuntimes, roles(okRole), `{"merge": 2}`, okGate), "merge"},
		{"no gate targets", build(okGitHub, okRuntimes, roles(okRole), okAttempts, `{"targets": [], "failure_log_lines": 10}`), "gate.targets"},
		{"blank gate target", build(okGitHub, okRuntimes, roles(okRole), okAttempts, `{"targets": [" "], "failure_log_lines": 10}`), "gate.targets"},
		{"no failure log lines", build(okGitHub, okRuntimes, roles(okRole), okAttempts, `{"targets": ["check"]}`), "gate.failure_log_lines"},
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

func TestLoadConfig_MissingFile(t *testing.T) {
	t.Parallel()

	_, err := driver.LoadConfig(filepath.Join(t.TempDir(), "absent.json"))
	require.Error(t, err)
}
