package driver_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// issueFormBody renders the issue form of the templates as GitHub does when
// someone submits it: a "### <label>" heading per field, followed by its
// answer.
func issueFormBody(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("..", "templates", "issue-form.yml"))
	require.NoError(t, err)
	var form struct {
		Body []struct {
			Type       string `yaml:"type"`
			Attributes struct {
				Label string `yaml:"label"`
			} `yaml:"attributes"`
		} `yaml:"body"`
	}
	require.NoError(t, yaml.Unmarshal(content, &form))

	var body strings.Builder
	for _, field := range form.Body {
		if field.Type == "markdown" {
			continue
		}
		fmt.Fprintf(&body, "### %s\n\nRespuesta.\n\n", field.Attributes.Label)
	}
	return body.String()
}

const issueNumber = 42

// readyBody is the body of an issue ready for a Direct Run.
const readyBody = `## What to build

Algo.

## Testing Decisions

- Tests externos.
`

// preflightEnv is the world of a preflight test: a real git repo with a bare
// remote, an in-memory GitHub, a fake runtime executable and a config that
// points at it.
type preflightEnv struct {
	repo       testRepo
	github     *fakeGitHub
	runtime    *fakeRuntime
	opts       driver.Options
	out        *bytes.Buffer
	runtimeExe string
	// clock is the clock of the Run, which only the took of an Attempt of
	// the fake runtime advances.
	clock *fakeClock
}

func newPreflightEnv(t *testing.T) *preflightEnv {
	t.Helper()
	clock := newFakeClock()
	env := &preflightEnv{repo: newTestRepo(t), github: newFakeGitHub(), runtime: newFakeRuntime(clock), out: &bytes.Buffer{}, clock: clock}
	env.github.addIssue(driver.Issue{
		Number: issueNumber,
		Title:  "Algo",
		Body:   readyBody,
		Labels: []string{"ready-for-agent"},
	})

	// Unless a test scripts them, the Reviewer finds nothing and the PR
	// Writer writes a valid pull request.
	env.runtime.fallbacks[driver.RoleReviewer] = fakeAttempt{report: noFindingsReport}
	env.runtime.fallbacks[driver.RolePRWriter] = fakeAttempt{report: prWriterReport}

	bin := t.TempDir()
	env.runtimeExe = filepath.Join(bin, "claude")
	require.NoError(t, os.WriteFile(env.runtimeExe, []byte("#!/bin/sh\nexit 0\n"), 0o700)) //nolint:gosec // the fake runtime must be executable

	env.opts = driver.Options{
		Issue:      issueNumber,
		Runtime:    "claude",
		RepoDir:    env.repo.dir,
		ConfigPath: env.writeConfig(t, env.runtimeExe),
		Adapters:   env.adapters(),
		Out:        env.out,
		Clock:      clock.Now,
	}
	return env
}

// adapters builds the fake GitHub and the fake runtime of env, the only
// runtime with an adapter.
func (env *preflightEnv) adapters() driver.Adapters {
	return driver.Adapters{
		NewGitHub: func(driver.GitHubConfig) driver.GitHub { return env.github },
		Runtimes: map[driver.RuntimeName]func(driver.RuntimeConfig) driver.Runtime{
			driver.DefaultRuntime: func(driver.RuntimeConfig) driver.Runtime { return env.runtime },
		},
	}
}

// withCodex writes the config of env with a second runtime, codex, that
// env.adapters has no adapter for.
func (env *preflightEnv) withCodex(t *testing.T) string {
	t.Helper()
	content := configWith(env.runtimeExe, "")
	content = strings.Replace(content, `"runtimes": {`, `"runtimes": {"codex": {"executable": "`+env.runtimeExe+`"}, `, 1)
	for _, role := range []string{"implementer", "reviewer", "pr_writer"} {
		content = strings.Replace(content, `"`+role+`": {`, `"`+role+`": {"codex": {"model": "m", "effort": "low", "timeout": "1m"}, `, 1)
	}
	return writeConfig(t, content)
}

// serialImplementers is the config fragment that runs the tickets of a
// Breakdown in series: one Implementer at a time.
const serialImplementers = `"concurrency": {"implementers": 1}, `

// writeConfig writes a valid config whose claude runtime is runtime, with
// the tickets of a Breakdown in series.
func (env *preflightEnv) writeConfig(t *testing.T, runtime string) string {
	t.Helper()
	return writeConfig(t, configWith(runtime, serialImplementers))
}

// setConcurrency rewrites the config of env with n Implementers in
// parallel; with n = 0 the config leaves concurrency out.
func (env *preflightEnv) setConcurrency(t *testing.T, n int) {
	t.Helper()
	concurrency := ""
	if n > 0 {
		concurrency = fmt.Sprintf(`"concurrency": {"implementers": %d}, `, n)
	}
	env.opts.ConfigPath = writeConfig(t, configWith(env.runtimeExe, concurrency))
}

// configWith is validConfig with runtime as the executable of claude and
// extra, the fields of the config that go before the attempts. runtime is
// also the executable of gh: the preflight only looks it up, since the tests
// hand it the fake GitHub.
func configWith(runtime, extra string) string {
	content := strings.Replace(validConfig, `"executable": "claude"`, `"executable": "`+runtime+`"`, 1)
	content = strings.Replace(content, `"executable": "gh"`, `"executable": "`+runtime+`"`, 1)
	return strings.Replace(content, `"attempts":`, extra+`"attempts":`, 1)
}

func TestPreflight_RejectsTheIssue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		arrange func(t *testing.T, env *preflightEnv)
		wantMsg []string
	}{
		{
			name: "issue that does not exist",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.opts.Issue = 7
			},
			wantMsg: []string{"#7"},
		},
		{
			name: "without ready-for-agent",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addIssue(driver.Issue{Number: issueNumber, Body: readyBody, Labels: []string{"needs-triage"}})
			},
			wantMsg: []string{"ready-for-agent"},
		},
		{
			name: "blocked by an open issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.blockIssue(41)
			},
			wantMsg: []string{"el issue #42 está bloqueado por #41 (abierto)", "Cerrá los bloqueantes o sacá la dependencia en GitHub y volvé a correr"},
		},
		{
			name: "blocked by several open issues and a closed one",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.blockIssue(41, 40, 39)
				env.github.closeIssue(40)
			},
			wantMsg: []string{"el issue #42 está bloqueado por #41 (abierto), #39 (abierto)"},
		},
		{
			name: "blocked by an open issue of another repo",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.blockIssueFrom("other/elsewhere", 41, driver.StateOpen)
			},
			wantMsg: []string{"el issue #42 está bloqueado por other/elsewhere#41 (abierto). Cerrá los bloqueantes"},
		},
		{
			name: "blocked by an open issue of its own repo and one of another repo",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.blockIssue(40)
				env.github.blockIssueFrom("other/elsewhere", 39, driver.StateOpen)
			},
			wantMsg: []string{"el issue #42 está bloqueado por #40 (abierto), other/elsewhere#39 (abierto)."},
		},
		{
			// The blocker counts by its own state, not by the state of the
			// issue of the repo of the Run with its number.
			name: "blocked by an open issue of another repo with the number of a closed issue of its own repo",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addIssue(driver.Issue{Number: 41})
				env.github.closeIssue(41)
				env.github.blockIssueFrom("other/elsewhere", 41, driver.StateOpen)
			},
			wantMsg: []string{"bloqueado por other/elsewhere#41 (abierto)."},
		},
		{
			// GitHub does not tell owner and repo apart by case.
			name: "blocked by an open issue of its own repo named in another case",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.blockIssueFrom("Owner/Repo", 41, driver.StateOpen)
			},
			wantMsg: []string{"bloqueado por #41 (abierto)."},
		},
		{
			// The check runs before the Testing Decisions and the Breakdown.
			name: "blocked by an open issue and without the Testing Decisions section",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.github.addIssue(driver.Issue{Number: issueNumber, Body: "Algo.\n", Labels: []string{"ready-for-agent"}})
				env.github.blockIssue(41)
				writeTickets(t, env, "[")
			},
			wantMsg: []string{"bloqueado por #41"},
		},
		{
			name: "whose blockers cannot be read",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.blockedByErr = errors.New("gh api graphql: HTTP 502: blockedBy")
			},
			wantMsg: []string{"no se pudo leer el issue #42", "HTTP 502: blockedBy"},
		},
		{
			name: "blocked by an open issue on a Resume, with the branch of the Run in the remote",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.repo.pushRunBranch(t, "README.md")
				env.github.blockIssue(41)
			},
			wantMsg: []string{"bloqueado por #41 (abierto)"},
		},
		{
			name: "without the Testing Decisions section",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addIssue(driver.Issue{
					Number: issueNumber,
					Body:   "## What to build\n\nAlgo.\n",
					Labels: []string{"ready-for-agent"},
				})
			},
			wantMsg: []string{"Testing Decisions"},
		},
		{
			name: "with Testing Decisions only mentioned in prose",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addIssue(driver.Issue{
					Number: issueNumber,
					Body:   "## What to build\n\nLas Testing Decisions van después.\n",
					Labels: []string{"ready-for-agent"},
				})
			},
			wantMsg: []string{"Testing Decisions"},
		},
		{
			name: "with sub-issues without the marker of the Driver",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addSubIssue(driver.SubIssue{Number: 43, Body: "Sin marcador."})
				env.github.addSubIssue(driver.SubIssue{Number: 44, Body: "<!-- factory:ticket 42/a -->"})
			},
			wantMsg: []string{"sub-issues", "#43", "marcador", "Sacalos del issue"},
		},
		{
			name: "with sub-issues with the marker of another issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addSubIssue(driver.SubIssue{Number: 43, Body: "<!-- factory:ticket 7/a -->"})
			},
			wantMsg: []string{"sub-issues", "#43", "marcador", "Sacalos del issue"},
		},
		{
			name: "with a tickets.json that is not JSON",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, "[")
			},
			wantMsg: []string{"tickets.json", "JSON"},
		},
		{
			name: "with a tickets.json out of schema",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, `{"tickets": [{"id": "a", "title": "A"}]}`)
			},
			wantMsg: []string{"tickets.json", "schema"},
		},
		{
			// An id the marker of a ticket cannot hold would publish the
			// ticket again on every Resume.
			name: "with an id out of the pattern of the schema in tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, `{"tickets": [{"id": "a b", "title": "A", "body": "B", "blocked_by": []}]}`)
			},
			wantMsg: []string{"tickets.json", "schema", "/tickets/0/id"},
		},
		{
			name: "with no tickets in tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, `{"tickets": []}`)
			},
			wantMsg: []string{"tickets.json", "schema", "/tickets"},
		},
		{
			name: "with an extra field in a ticket of tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, `{"tickets": [{"id": "a", "title": "A", "body": "B", "blocked_by": [], "labels": ["bug"]}]}`)
			},
			wantMsg: []string{"tickets.json", "schema", "labels"},
		},
		{
			name: "with a blocked_by that is not a list in tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, `{"tickets": [{"id": "a", "title": "A", "body": "B", "blocked_by": "b"}]}`)
			},
			wantMsg: []string{"tickets.json", "schema", "/tickets/0/blocked_by"},
		},
		{
			name: "with an empty title in tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, `{"tickets": [{"id": "a", "title": "", "body": "B", "blocked_by": []}]}`)
			},
			wantMsg: []string{"tickets.json", "schema", "/tickets/0/title"},
		},
		{
			name: "with an empty body in tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, `{"tickets": [{"id": "a", "title": "A", "body": "", "blocked_by": []}]}`)
			},
			wantMsg: []string{"tickets.json", "schema", "/tickets/0/body"},
		},
		{
			name: "with a tickets.json in the old format, a bare list",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, "[]")
			},
			wantMsg: []string{"tickets.json", "schema"},
		},
		{
			name: "with repeated ids in tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b"), ticket("a")))
			},
			wantMsg: []string{"tickets.json", "id", `"a"`, "repetido"},
		},
		{
			name: "with a blocked_by to an id that does not exist",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b", "z")))
			},
			wantMsg: []string{"tickets.json", `"b"`, `"z"`, "no existe"},
		},
		{
			name: "with a cycle in tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, ticketsJSON(ticket("a", "c"), ticket("b", "a"), ticket("c", "b"), ticket("d")))
			},
			wantMsg: []string{"tickets.json", "ciclo", `"a"`, `"b"`, `"c"`},
		},
		{
			name: "with a ticket blocked by itself",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, ticketsJSON(ticket("a", "a")))
			},
			wantMsg: []string{"tickets.json", "ciclo", `"a"`},
		},
		{
			name: "with an existing path outside the checkout in the prose of the issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "Los hosts están en "+existingOutside+".")
			},
			wantMsg: []string{"#42", existingOutside, "afuera del checkout"},
		},
		{
			name: "with an existing path outside the checkout between backticks in the issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "Los hosts están en `"+existingOutside+"`.")
			},
			wantMsg: []string{"#42", existingOutside, "afuera del checkout"},
		},
		{
			name: "with an existing path outside the checkout in a code block of the issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "```sh\ncat "+existingOutside+"\n```")
			},
			wantMsg: []string{"#42", existingOutside, "afuera del checkout"},
		},
		{
			name: "with an existing path outside the checkout after =",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "Corré `tool --hosts="+existingOutside+"`.")
			},
			wantMsg: []string{"#42", existingOutside, "afuera del checkout"},
		},
		{
			name: "with an existing path outside the checkout after :",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "Montá hosts:"+existingOutside+" en el contenedor.")
			},
			wantMsg: []string{"#42", existingOutside, "afuera del checkout"},
		},
		{
			name: "with an existing path outside the checkout in a ticket of tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				b := ticket("b")
				b.Body = "Copiá " + existingOutside + " al repo."
				writeTickets(t, env, ticketsJSON(ticket("a"), b))
			},
			wantMsg: []string{`"b"`, existingOutside, "afuera del checkout"},
		},
		{
			name: "with an existing path outside the checkout in a published ticket",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addSubIssue(driver.SubIssue{
					Number: 43,
					Body:   "Usá (" + existingOutside + ") como fixture.\n\n<!-- factory:ticket 42/a -->",
					State:  driver.StateOpen,
				})
			},
			wantMsg: []string{"#43", existingOutside, "afuera del checkout"},
		},
		{
			name: "with a path the runtime protects in the prose of the issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.runtime.protected = []string{".claude/"}
				addIssueNaming(env, "Actualizá el enlace de .claude/skills/x/SKILL.md.")
			},
			wantMsg: []string{"#42", ".claude/skills/x/SKILL.md", "no pueden editar", "claude"},
		},
		{
			name: "with a path the runtime protects between backticks and with ./ in the issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.runtime.protected = []string{".claude/"}
				addIssueNaming(env, "Tocá `./.claude/settings.json`.")
			},
			wantMsg: []string{"#42", "./.claude/settings.json", "no pueden editar"},
		},
		{
			name: "with a path the runtime protects in a ticket of tickets.json",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.runtime.protected = []string{".claude/"}
				b := ticket("b")
				b.Body = "Cambiá .claude/skills/x/SKILL.md."
				writeTickets(t, env, ticketsJSON(ticket("a"), b))
			},
			wantMsg: []string{`"b"`, ".claude/skills/x/SKILL.md", "no pueden editar"},
		},
		{
			name: "with a path the runtime protects in a published ticket",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.runtime.protected = []string{".claude/"}
				env.github.addSubIssue(driver.SubIssue{
					Number: 43,
					Body:   "Cambiá .claude/skills/x/SKILL.md.\n\n<!-- factory:ticket 42/a -->",
					State:  driver.StateOpen,
				})
			},
			wantMsg: []string{"#43", ".claude/skills/x/SKILL.md", "no pueden editar"},
		},
		{
			name: "with the runtime executable missing",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.opts.ConfigPath = env.writeConfig(t, filepath.Join(t.TempDir(), "absent", "claude"))
			},
			wantMsg: []string{"runtime", "claude"},
		},
		{
			name: "with a FACTORY_RUNTIME the config does not declare",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.opts.Runtime = "codex"
			},
			wantMsg: []string{"FACTORY_RUNTIME", "codex"},
		},
		{
			name: "with gh not authenticated",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.authErr = errors.New("You are not logged into any GitHub hosts")
			},
			wantMsg: []string{"gh", "autenticado"},
		},
		{
			name: "with an invalid config",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.opts.ConfigPath = writeConfig(t, strings.Replace(validConfig, `"failure_log_lines": 40`, `"failure_log_lines": 0`, 1))
			},
			wantMsg: []string{"config", "gate.failure_log_lines"},
		},
		{
			name: "with the config file missing",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.opts.ConfigPath = filepath.Join(t.TempDir(), "absent.json")
			},
			wantMsg: []string{"config"},
		},
		{
			name: "with the Gate red on origin/main (first target)",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.repo.commitFile(t, "fail-check", "x", "test: check en rojo")
				runGit(t, env.repo.dir, "push", "origin", "main")
			},
			wantMsg: []string{"Gate", "make factory-gate", "origin/main", "check: algo salió mal"},
		},
		{
			name: "with the Gate red on origin/main (second target)",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.repo.commitFile(t, "fail-test-integration", "x", "test: integración en rojo")
				runGit(t, env.repo.dir, "push", "origin", "main")
			},
			wantMsg: []string{"make factory-gate", "test-integration: algo salió mal"},
		},
		{
			name: "with a Makefile on origin/main without factory-gate",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.repo.commitFile(t, "Makefile", strings.Replace(scriptedMakefile, factoryGateRule, "", 1), "chore: sin factory-gate")
				runGit(t, env.repo.dir, "push", "origin", "main")
			},
			wantMsg: []string{"Gate", "factory-gate", "origin/main"},
		},
		{
			name: "with the Gate red on the base branch of the config",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.opts.ConfigPath = writeConfig(t, strings.Replace(configWith(env.runtimeExe, ""),
					`"repo": "owner/repo"}`, `"repo": "owner/repo", "base_branch": "develop"}`, 1))
				runGit(t, env.repo.dir, "checkout", "--quiet", "--detach", "main")
				env.repo.commitFile(t, "fail-check", "x", "test: develop en rojo")
				runGit(t, env.repo.dir, "push", "origin", "HEAD:refs/heads/develop")
				runGit(t, env.repo.dir, "checkout", "--quiet", "main")
			},
			wantMsg: []string{"make factory-gate", "origin/develop"},
		},
		{
			name: "with the Gate red on the branch of a Run already started",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.repo.pushRunBranch(t, "fail-check")
			},
			wantMsg: []string{"make factory-gate", runBranch},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			tt.arrange(t, env)
			remoteBefore := branches(t, env.repo.remote)

			err := driver.Run(t.Context(), env.opts)

			require.Error(t, err)
			for _, msg := range tt.wantMsg {
				require.ErrorContains(t, err, msg)
			}
			require.Empty(t, env.github.published(), "published on GitHub")
			require.Equal(t, []string{"main"}, branches(t, env.repo.dir), "local branches")
			require.Equal(t, remoteBefore, branches(t, env.repo.remote), "remote branches")
			require.Len(t, worktrees(t, env.repo.dir), 1, "worktrees")
		})
	}
}

func TestPreflight_Passes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		arrange func(t *testing.T, env *preflightEnv)
	}{
		{
			name:    "issue ready for a Direct Run",
			arrange: func(*testing.T, *preflightEnv) {},
		},
		{
			// However it was closed: as completed or as not planned, GitHub
			// reads it as closed.
			name: "blocked only by a closed issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.blockIssue(41)
				env.github.closeIssue(41)
			},
		},
		{
			name: "blocked only by a closed issue of another repo",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.blockIssueFrom("other/elsewhere", 41, driver.StateClosed)
			},
		},
		{
			// The blocker counts by its own state, not by the state of the
			// issue of the repo of the Run with its number.
			name: "blocked only by a closed issue of another repo with the number of an open issue of its own repo",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addIssue(driver.Issue{Number: 41})
				env.github.blockIssueFrom("other/elsewhere", 41, driver.StateClosed)
			},
		},
		{
			name: "issue written on the web of GitHub, whose lines end with CRLF",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addIssue(driver.Issue{
					Number: issueNumber, Title: "Algo", Labels: []string{"ready-for-agent"},
					Body: crlf("## What to build\n\nAlgo.\n\n## Testing Decisions\n\n- Tests externos.\n"),
				})
			},
		},
		{
			name: "with FACTORY_RUNTIME empty, which means claude",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.opts.Runtime = ""
			},
		},
		{
			name: "issue written with the issue form of the templates",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.github.addIssue(driver.Issue{
					Number: issueNumber,
					Title:  "Algo",
					Body:   issueFormBody(t),
					Labels: []string{"ready-for-agent"},
				})
			},
		},
		{
			// What a ticket needs to be built is in the repo: a path relative
			// to the repo, a link to GitHub, an absolute path inside the
			// checkout and a slash command are not paths from outside.
			name: "issue that names paths of the repo and links to GitHub",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addIssue(driver.Issue{
					Number: issueNumber,
					Title:  "Algo",
					Body: readyBody + "\nLas fuentes están en `assets/fuentes/Lugo.woff2` y en ./assets/logos/, " +
						"como dice https://github.com/acme/app/blob/main/docs/marca.md. " +
						"El checkout las tiene en " + filepath.Join(env.repo.dir, "assets", "fuentes") + ". " +
						"Si cambia, corré `/to-tickets 42`, y/o avisá.\n",
					Labels: []string{"ready-for-agent"},
				})
			},
		},
		{
			// Only a path that exists on the disk is something the Atomic
			// Agents would miss.
			name: "issue that names an absolute path outside the checkout that does not exist",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "Copiá los logos de `/opt/marca/no-existe/logos` al repo.")
			},
		},
		{
			name: "issue that names /tmp/x.log in a command",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "`make factory-gate > /tmp/x.log; echo exit=$?`")
			},
		},
		{
			name: "issue that names an existing path under /tmp",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				f, err := os.CreateTemp("/tmp", "preflight-*.log")
				require.NoError(t, err)
				require.NoError(t, f.Close())
				t.Cleanup(func() { _ = os.Remove(f.Name()) })
				addIssueNaming(env, "El log quedó en "+f.Name()+".")
			},
		},
		{
			name: "issue that names a path under /private/tmp",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "El log quedó en `/private/tmp/x.log`.")
			},
		},
		{
			name: "issue that names an existing path under /dev",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "Tirá la salida a /dev/null.")
			},
		},
		{
			name: "issue that names an existing path under /usr",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "El shebang usa `/usr/bin/env`.")
			},
		},
		{
			// A file whose name only starts like a protected directory is not
			// under it.
			name: "issue that names a file that starts like a directory the runtime protects",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.runtime.protected = []string{".claude/"}
				addIssueNaming(env, "Sumá una entrada a `.claudeignore`.")
			},
		},
		{
			name: "issue that names a path under .claude/ with a runtime that protects nothing",
			arrange: func(_ *testing.T, env *preflightEnv) {
				addIssueNaming(env, "Actualizá .claude/skills/x/SKILL.md.")
			},
		},
		{
			name: "with the Gate red only on an unpushed local commit",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.repo.commitFile(t, "fail-check", "x", "test: rojo local")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			env.runtime.script(driver.RoleImplementer, fakeAttempt{report: doneReport})
			tt.arrange(t, env)

			err := driver.Run(t.Context(), env.opts)

			require.NoError(t, err)
			require.Contains(t, env.out.String(), "preflight")
			require.Contains(t, env.out.String(), "origin/main")
			require.Len(t, env.runtime.received(driver.RoleImplementer), 1, "the Run went past the preflight")
		})
	}
}

// existingOutside is a path that exists on the disk, outside the checkout of
// any test and outside the prefixes the preflight ignores.
const existingOutside = "/etc/hosts"

// addIssueNaming replaces the issue of env with one ready for a Direct Run
// whose body also has text.
func addIssueNaming(env *preflightEnv, text string) {
	env.github.addIssue(driver.Issue{
		Number: issueNumber,
		Title:  "Algo",
		Body:   readyBody + "\n" + text + "\n",
		Labels: []string{"ready-for-agent"},
	})
}

// A path that starts with ~/ is under the home of the user: with /etc as the
// home, ~/hosts is /etc/hosts. Not parallel, since it sets HOME.
func TestPreflight_RejectsAnExistingPathUnderTheHome(t *testing.T) {
	t.Setenv("HOME", filepath.Dir(existingOutside))
	env := newPreflightEnv(t)
	addIssueNaming(env, "Los hosts están en ~/"+filepath.Base(existingOutside)+".")

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "#42")
	require.ErrorContains(t, err, "~/"+filepath.Base(existingOutside))
	require.ErrorContains(t, err, "afuera del checkout")
	require.Empty(t, env.runtime.received(driver.RoleImplementer), "the Run stopped in the preflight")
}

func TestPreflight_BaseIsTheBranchOfARunAlreadyStarted(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{report: doneReport})
	env.repo.pushRunBranch(t, "README.md")
	branchHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", runBranch))
	env.repo.commitFile(t, "fail-check", "x", "test: main en rojo")
	runGit(t, env.repo.dir, "push", "origin", "main")

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Contains(t, env.out.String(), runBranch)
	require.Equal(t, branchHead, implementationLog(t, env, "%P"), "the Run goes on from the branch already started")
}

func TestPreflight_StopsOnARuntimeWithoutAdapterBeforeReadingTheIssue(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.opts.ConfigPath = env.withCodex(t)
	// The issue does not exist: a preflight that read it would stop on it.
	env.opts.Issue = 7
	remoteBefore := branches(t, env.repo.remote)

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "preflight")
	require.ErrorContains(t, err, "el runtime `codex` no tiene adapter")
	require.ErrorContains(t, err, "Arreglo: sacalo de runtimes en la config")
	require.NotContains(t, err.Error(), "#7", "the preflight read the issue")
	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		require.Empty(t, env.runtime.received(role), "invoked the %s", role)
	}
	require.Empty(t, env.github.published(), "published on GitHub")
	require.Equal(t, []string{"main"}, branches(t, env.repo.dir), "local branches")
	require.Equal(t, remoteBefore, branches(t, env.repo.remote), "remote branches")
	require.Empty(t, env.runtime.checked(), "checked the base")
}

func TestPreflight_StopsOnAMissingLabelBeforeReadingTheIssue(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.missingLabels = []string{"needs-info"}
	// The issue does not exist: a preflight that read it would stop on it.
	env.opts.Issue = 7
	remoteBefore := branches(t, env.repo.remote)

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "preflight")
	require.ErrorContains(t, err, "no tiene la etiqueta `needs-info`")
	require.ErrorContains(t, err, "Arreglo: creala con `gh label create needs-info --repo ")
	require.NotContains(t, err.Error(), "#7", "the preflight read the issue")
	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		require.Empty(t, env.runtime.received(role), "invoked the %s", role)
	}
	require.Empty(t, env.github.published(), "published on GitHub")
	require.Equal(t, []string{"main"}, branches(t, env.repo.dir), "local branches")
	require.Equal(t, remoteBefore, branches(t, env.repo.remote), "remote branches")
	require.Empty(t, env.runtime.checked(), "checked the base")
}

func TestCheckContract_ListsTheProblemsInTheOrderOfTheContract(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	require.NoError(t, os.Remove(filepath.Join(env.repo.dir, "CLAUDE.md")))
	env.github.missingLabels = []string{"needs-info"}
	env.runtime.checkup = driver.Checkup{Problems: []driver.Problem{{Requirement: "el plugin no está instalado", Fix: "instalalo"}}}

	checkup := driver.CheckContract(t.Context(), env.repo.dir, env.withCodex(t), env.adapters())

	// make, the files and git; then GitHub; then each runtime, by name.
	order := make([]string, 0, len(checkup.Problems))
	for _, p := range checkup.Problems {
		order = append(order, p.Requirement)
	}
	index := func(substr string) int {
		t.Helper()
		i := slices.IndexFunc(order, func(r string) bool { return strings.Contains(r, substr) })
		require.NotEqual(t, -1, i, "%q in %v", substr, order)
		return i
	}
	files, label := index("falta `CLAUDE.md`"), index("`needs-info`")
	claude, codex := index("el plugin no está instalado"), index("`codex` no tiene adapter")
	require.Less(t, files, label, "the files before GitHub: %v", order)
	require.Less(t, label, claude, "GitHub before the runtimes: %v", order)
	require.Less(t, claude, codex, "the runtimes by name: %v", order)
}

func TestCheckContract_ListsARuntimeWithoutAdapterWithTheOtherProblems(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	require.NoError(t, os.Remove(filepath.Join(env.repo.dir, "CLAUDE.md")))

	checkup := driver.CheckContract(t.Context(), env.repo.dir, env.withCodex(t), env.adapters())

	require.Contains(t, checkup.Problems, driver.Problem{
		Requirement: "el runtime `codex` no tiene adapter",
		Fix:         "sacalo de runtimes en la config",
	})
	require.True(t, slices.ContainsFunc(checkup.Problems, func(p driver.Problem) bool {
		return strings.Contains(p.Requirement, "falta `CLAUDE.md`")
	}), "the other problems: %v", checkup.Problems)
}

func TestPreflight_ChecksEachThingOnce(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{report: doneReport})
	codex := newFakeRuntime(env.clock)
	env.opts.ConfigPath = env.withCodex(t)
	env.opts.Adapters.Runtimes["codex"] = func(driver.RuntimeConfig) driver.Runtime { return codex }

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Equal(t, 1, env.github.authChecked(), "CheckAuth")
	base := []string{layout(env.repo.dir).PreflightWorktree()}
	require.Equal(t, base, env.runtime.checked(), "one Check of claude, on the worktree of the base and not on the checkout")
	require.Equal(t, base, codex.checked(), "one Check of codex, on the worktree of the base and not on the checkout")
}

func TestRun_TellsTheRuntimeWhichRolesEditTheWorktree(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{report: doneReport})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	for role, edits := range map[driver.Role]bool{driver.RoleImplementer: true, driver.RoleReviewer: false, driver.RolePRWriter: false} {
		invocations := env.runtime.received(role)
		require.NotEmpty(t, invocations, "invoked the %s", role)
		for _, inv := range invocations {
			require.Equal(t, edits, inv.Edits, "Edits of the %s", role)
		}
	}
}

// removeOnBranch commits on branch, created from main, the removal of names,
// pushes it and leaves the clone on main, as the remote has it.
func (r testRepo) removeOnBranch(t *testing.T, branch string, names ...string) {
	t.Helper()
	runGit(t, r.dir, "checkout", "--quiet", "--detach", "main")
	runGit(t, r.dir, append([]string{"rm", "--quiet"}, names...)...)
	runGit(t, r.dir, "commit", "-m", "test: sin "+strings.Join(names, ", "))
	runGit(t, r.dir, "push", "origin", "HEAD:refs/heads/"+branch)
	runGit(t, r.dir, "checkout", "--quiet", "main")
	runGit(t, r.dir, "reset", "--quiet", "--hard", "origin/main")
}

// requireStoppedBeforeTheGate checks that the Run stopped in the preflight
// before the Gate of the base: without invoking the runtime, creating
// branches nor publishing on GitHub.
func requireStoppedBeforeTheGate(t *testing.T, env *preflightEnv, remoteBefore []string) {
	t.Helper()
	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		require.Empty(t, env.runtime.received(role), "invoked the %s", role)
	}
	require.Empty(t, env.github.published(), "published on GitHub")
	require.Equal(t, []string{"main"}, branches(t, env.repo.dir), "local branches")
	require.Equal(t, remoteBefore, branches(t, env.repo.remote), "remote branches")
	require.Len(t, worktrees(t, env.repo.dir), 1, "worktrees")
	require.NoDirExists(t, filepath.Dir(layout(env.repo.dir).PreflightGateDir(1)), "ran the Gate of the base")
}

func TestPreflight_StopsIfTheBaseLacksARequirementTheCheckoutHas(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.repo.removeOnBranch(t, "main", "CLAUDE.md")
	// The checkout has it, uncommitted: the Atomic Agents would not see it.
	require.NoError(t, os.WriteFile(filepath.Join(env.repo.dir, "CLAUDE.md"), []byte("@AGENTS.md\n"), 0o600))
	remoteBefore := branches(t, env.repo.remote)

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "preflight")
	require.ErrorContains(t, err, "origin/main")
	require.ErrorContains(t, err, "falta `CLAUDE.md`")
	require.ErrorContains(t, err, "Arreglo: crealo desde el template")
	requireStoppedBeforeTheGate(t, env, remoteBefore)
}

func TestPreflight_StopsIfTheBaseLacksTheAutonomyPolicyTheCheckoutHas(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.repo.removeOnBranch(t, "main", "AUTONOMY.md")
	// The checkout has it, uncommitted: the Atomic Agents would not see it.
	require.NoError(t, os.WriteFile(filepath.Join(env.repo.dir, "AUTONOMY.md"), []byte(clientFiles["AUTONOMY.md"]), 0o600))
	remoteBefore := branches(t, env.repo.remote)

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "preflight")
	require.ErrorContains(t, err, "origin/main")
	require.ErrorContains(t, err, "falta `AUTONOMY.md`, la Autonomy Policy")
	require.ErrorContains(t, err, "factory-init` y commitealo en la rama base")
	requireStoppedBeforeTheGate(t, env, remoteBefore)
}

func TestPreflight_ChecksTheAutonomyPolicyOnTheBranchOfARunAlreadyStarted(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.repo.removeOnBranch(t, runBranch, "AUTONOMY.md")
	remoteBefore := branches(t, env.repo.remote)

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "origin/"+runBranch)
	require.ErrorContains(t, err, "falta `AUTONOMY.md`, la Autonomy Policy")
	requireStoppedBeforeTheGate(t, env, remoteBefore)
}

func TestPreflight_ListsEveryMissingRequirementWithItsFixInTheLog(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.repo.removeOnBranch(t, "main", "GLOSSARY.md", ".gitignore")
	env.runtime.checkup = driver.Checkup{Problems: []driver.Problem{{Requirement: "el plugin no está instalado", Fix: "instalalo"}}}
	remoteBefore := branches(t, env.repo.remote)

	err := driver.Run(t.Context(), env.opts)

	require.Error(t, err)
	log, readErr := os.ReadFile(layout(env.repo.dir).Log())
	require.NoError(t, readErr)
	for _, msg := range []string{
		"faltan 3 requisitos", "falta `GLOSSARY.md`", "git no ignora `.factory/`", "pegá en `.gitignore`",
		"el plugin no está instalado", "Arreglo: instalalo",
	} {
		require.ErrorContains(t, err, msg)
		require.Contains(t, env.out.String(), msg, "the terminal")
		require.Contains(t, string(log), msg, "driver.log")
	}
	requireStoppedBeforeTheGate(t, env, remoteBefore)
}

func TestPreflight_AWarningOfTheRuntimeDoesNotStopTheRun(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.checkup = driver.Checkup{Warnings: []string{"el plugin está en otra versión"}}
	env.runtime.script(driver.RoleImplementer, fakeAttempt{report: doneReport})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Contains(t, env.out.String(), "level=WARN")
	require.Contains(t, env.out.String(), "el plugin está en otra versión")
	require.Len(t, env.runtime.received(driver.RoleImplementer), 1, "the Run went past the preflight")
}

func TestPreflight_ChecksTheBranchOfARunAlreadyStarted(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.repo.removeOnBranch(t, runBranch, "CLAUDE.md")
	remoteBefore := branches(t, env.repo.remote)

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "origin/"+runBranch)
	require.ErrorContains(t, err, "falta `CLAUDE.md`")
	requireStoppedBeforeTheGate(t, env, remoteBefore)
}
