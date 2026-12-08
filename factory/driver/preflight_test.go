package driver_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
)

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
}

func newPreflightEnv(t *testing.T) *preflightEnv {
	t.Helper()
	env := &preflightEnv{repo: newTestRepo(t), github: newFakeGitHub(), runtime: newFakeRuntime(), out: &bytes.Buffer{}}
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
		NewGitHub:  func(driver.GitHubConfig) driver.GitHub { return env.github },
		NewRuntime: func(driver.RuntimeName, driver.RuntimeConfig) (driver.Runtime, error) { return env.runtime, nil },
		Out:        env.out,
	}
	return env
}

// writeConfig writes a valid config whose claude runtime is runtime, with
// the tickets of a Breakdown in series: one Implementer at a time.
func (env *preflightEnv) writeConfig(t *testing.T, runtime string) string {
	t.Helper()
	return writeConfig(t, configWith(runtime, `"concurrency": {"implementers": 1}, `))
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
// concurrency before the attempts.
func configWith(runtime, concurrency string) string {
	content := strings.Replace(validConfig, `"executable": "claude"`, `"executable": "`+runtime+`"`, 1)
	return strings.Replace(content, `"attempts":`, concurrency+`"attempts":`, 1)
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
			wantMsg: []string{"Gate", "make check", "origin/main", "check: algo salió mal"},
		},
		{
			name: "with the Gate red on origin/main (second target)",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.repo.commitFile(t, "fail-test-integration", "x", "test: integración en rojo")
				runGit(t, env.repo.dir, "push", "origin", "main")
			},
			wantMsg: []string{"make test-integration", "test-integration: algo salió mal"},
		},
		{
			name: "with the Gate red on the branch of a Run already started",
			arrange: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				env.repo.pushRunBranch(t, "fail-check")
			},
			wantMsg: []string{"make check", "factory/issue-42"},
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
			name: "with FACTORY_RUNTIME empty, which means claude",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.opts.Runtime = ""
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
	require.Contains(t, env.out.String(), "factory/issue-42")
	require.Equal(t, branchHead, implementationLog(t, env, "%P"), "the Run goes on from the branch already started")
}

func TestPreflight_FailsIfTheRuntimeCannotBeBuilt(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.opts.NewRuntime = func(driver.RuntimeName, driver.RuntimeConfig) (driver.Runtime, error) {
		return nil, errors.New("adapter sin implementar")
	}

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "preflight")
	require.ErrorContains(t, err, "adapter sin implementar")
	require.Empty(t, env.github.published(), "published on GitHub")
	require.Equal(t, []string{"main"}, branches(t, env.repo.dir), "local branches")
	require.Equal(t, []string{"main"}, branches(t, env.repo.remote), "remote branches")
}
