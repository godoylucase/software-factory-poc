package driver_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
	"github.com/godoylucase/event-handlers/factory/workspace"
)

// resumeSummary is the part of the JSON of the Run Summary about the Resumes.
type resumeSummary struct {
	Attempts         []map[string]any `json:"attempts"`
	Resumes          int              `json:"resumes"`
	Exits            []map[string]any `json:"exits"`
	StartedAt        time.Time        `json:"started_at"`
	WallClockSeconds *int64           `json:"wall_clock_seconds"`
}

func resumeSummaryOf(t *testing.T, env *preflightEnv) resumeSummary {
	t.Helper()
	summaries := runSummaries(env)
	require.Len(t, summaries, 1, "one Run Summary comment")
	_, rest, ok := strings.Cut(summaries[0], "```json\n")
	require.True(t, ok)
	block, _, ok := strings.Cut(rest, "\n```")
	require.True(t, ok)
	var data resumeSummary
	require.NoError(t, json.Unmarshal([]byte(block), &data))
	return data
}

// exit is the record of an exit of the Run in stage with cause.
func exit(stage, cause string) map[string]any {
	return map[string]any{"stage": stage, "cause": cause}
}

// gateExit is the record of an exit from stage because the Gate, make
// factory-gate, failed.
func gateExit(stage string) map[string]any {
	e := exit(stage, "gate")
	e["target"] = "factory-gate"
	return e
}

// freshRuntime gives env a new fake runtime, as a new invocation of
// `make factory` that starts with nothing scripted: the Reviewer finds nothing
// and the PR Writer writes a valid pull request unless the test scripts them.
func freshRuntime(env *preflightEnv) *fakeRuntime {
	env.runtime = newFakeRuntime()
	env.runtime.fallbacks[driver.RoleReviewer] = fakeAttempt{report: noFindingsReport}
	env.runtime.fallbacks[driver.RolePRWriter] = fakeAttempt{report: prWriterReport}
	return env.runtime
}

// invokedRoles returns the Roles the fake runtime received, one per
// invocation, in order.
func invokedRoles(rt *fakeRuntime) []driver.Role {
	var out []driver.Role
	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		for range rt.received(role) {
			out = append(out, role)
		}
	}
	return out
}

// TestResume_Scenarios is the table of Resume: each row cuts a Run at one
// point and runs `make factory` again on the same issue. The second
// invocation gets a fresh fake runtime, so what it receives is exactly what
// the Resume repeats.
func TestResume_Scenarios(t *testing.T) {
	t.Parallel()

	const (
		impl   = driver.RoleImplementer
		review = driver.RoleReviewer
		writer = driver.RolePRWriter
	)
	reviewerBlocked := fakeAttempt{report: `{"status": "blocked", "summary": "x", "blocked_reason": "no corre code-review", "findings": []}`}
	tests := []struct {
		name string
		// first scripts the first invocation, which stops at the cut.
		first func(rt *fakeRuntime)
		// firstExit is the exit of the first invocation.
		firstExit map[string]any
		// between is what the HumanEngineer does before the Resume.
		between func(t *testing.T, env *preflightEnv)
		// second scripts the Resume.
		second func(rt *fakeRuntime)
		// wantRoles are the invocations of the Resume, in order of Role.
		wantRoles []driver.Role
		// wantFiles are the files of the commits of the branch over main,
		// from the oldest.
		wantFiles []string
	}{
		{
			name: "after the commit of the Implementer",
			first: func(rt *fakeRuntime) {
				rt.script(impl, implementationDone)
				rt.script(review, reviewerBlocked)
			},
			firstExit: exit("review", "blocked"),
			wantRoles: []driver.Role{review, writer},
			wantFiles: []string{"feature.go", ""},
		},
		{
			name: "after the commit with Factory-Review: done",
			first: func(rt *fakeRuntime) {
				rt.script(impl, implementationDone)
				rt.script(writer, fakeAttempt{report: prWriterBlocked})
			},
			firstExit: exit("pr", "blocked"),
			wantRoles: []driver.Role{writer},
			wantFiles: []string{"feature.go", ""},
		},
		{
			name: "after an answered open_question in the implementation",
			first: func(rt *fakeRuntime) {
				rt.script(impl, fakeAttempt{edits: featureEdits, report: openQuestionReport})
			},
			firstExit: exit("implementation", "open_question"),
			between:   answerOpenQuestion,
			second: func(rt *fakeRuntime) {
				rt.script(impl, implementationDone)
			},
			wantRoles: []driver.Role{impl, review, writer},
			wantFiles: []string{"feature.go", ""},
		},
		{
			name: "after an answered open_question in the correction round",
			first: func(rt *fakeRuntime) {
				rt.script(impl, implementationDone, fakeAttempt{edits: fixEdits, report: openQuestionReport})
				rt.script(review, fakeAttempt{report: findingsReport})
			},
			firstExit: exit("review", "open_question"),
			between:   answerOpenQuestion,
			second: func(rt *fakeRuntime) {
				rt.script(review, fakeAttempt{report: findingsReport})
				rt.script(impl, fakeAttempt{edits: fixEdits, report: fixReport})
			},
			wantRoles: []driver.Role{impl, review, writer},
			wantFiles: []string{"feature.go", "fix.go"},
		},
		{
			name: "after an exhausted Gate",
			first: func(rt *fakeRuntime) {
				rt.script(impl, gateRed, gateRed, gateRed)
			},
			firstExit: gateExit("implementation"),
			second: func(rt *fakeRuntime) {
				rt.script(impl, implementationDone)
			},
			wantRoles: []driver.Role{impl, review, writer},
			wantFiles: []string{"feature.go", ""},
		},
		{
			name: "after an exhausted Gate in the correction round",
			first: func(rt *fakeRuntime) {
				rt.script(impl, implementationDone, fakeAttempt{edits: map[string]string{"fail-check": "x"}, report: fixReport}, fakeAttempt{report: fixReport})
				rt.script(review, fakeAttempt{report: findingsReport})
			},
			firstExit: gateExit("review"),
			second: func(rt *fakeRuntime) {
				rt.script(review, fakeAttempt{report: findingsReport})
				rt.script(impl, fakeAttempt{edits: fixEdits, report: fixReport})
			},
			wantRoles: []driver.Role{impl, review, writer},
			wantFiles: []string{"feature.go", "fix.go"},
		},
		{
			name: "with .factory/ deleted",
			first: func(rt *fakeRuntime) {
				rt.script(impl, implementationDone)
				rt.script(writer, fakeAttempt{report: prWriterBlocked})
			},
			firstExit: exit("pr", "blocked"),
			between: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				require.NoError(t, os.RemoveAll(workspace.Root(env.repo.dir)))
			},
			wantRoles: []driver.Role{writer},
			wantFiles: []string{"feature.go", ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env := newPreflightEnv(t)
				tt.first(env.runtime)
				require.Error(t, driver.Run(t.Context(), env.opts), "the first invocation stops at the cut")
				firstAttempts := resumeSummaryOf(t, env).Attempts
				if tt.between != nil {
					tt.between(t, env)
				}
				rt := freshRuntime(env)
				if tt.second != nil {
					tt.second(rt)
				}

				err := driver.Run(t.Context(), env.opts)

				require.NoError(t, err, "the Resume reaches the pull request ready")
				require.Equal(t, tt.wantRoles, invokedRoles(rt), "the Resume skips the Stages already done")
				commits := strings.Fields(runGit(t, env.repo.remote, "rev-list", "--reverse", "main.."+runBranch))
				require.Len(t, commits, len(tt.wantFiles), "no commit is repeated")
				for k, want := range tt.wantFiles {
					require.Equal(t, want, filesOf(t, env, commits[k]), "files of commit %d", k+1)
				}
				pr := runPullRequest(t, env)
				require.False(t, pr.Draft)
				require.Equal(t, 1, strings.Count(strings.Join(env.github.published(), "\n"), "create draft PR"), "one pull request")

				summary := resumeSummaryOf(t, env)
				require.Equal(t, 1, summary.Resumes)
				require.Equal(t, []map[string]any{tt.firstExit, exit("pr", "pr_ready")}, summary.Exits)
				require.Equal(t, firstAttempts, summary.Attempts[:len(firstAttempts)], "keeps the Attempts of the first invocation")
				require.Len(t, summary.Attempts, len(firstAttempts)+len(tt.wantRoles), "adds the Attempts of the Resume")
				require.Contains(t, runSummaries(env)[0], "Resumes: 1.", "readable block")
			})
		})
	}
}

// answerOpenQuestion is what the HumanEngineer does after an open_question:
// answer it and put ready-for-agent back.
func answerOpenQuestion(t *testing.T, env *preflightEnv) {
	t.Helper()
	require.NoError(t, env.github.Comment(t.Context(), issueNumber, "Devuelve un error."))
	require.NoError(t, env.github.EditLabels(t.Context(), issueNumber, []string{"ready-for-agent"}, []string{"needs-info"}))
}

func TestResume_OnAPullRequestAlreadyReadyDoesNothing(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	require.NoError(t, driver.Run(t.Context(), env.opts))
	writes := env.github.published()
	comments := env.github.comments()
	branchHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", runBranch))
	rt := freshRuntime(env)
	env.out.Reset()

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err, "exit code 0: the pull request is ready")
	require.Empty(t, invokedRoles(rt), "invokes no Atomic Agent")
	require.Equal(t, writes, env.github.published(), "publishes nothing on GitHub, not even the Run Summary")
	require.Equal(t, comments, env.github.comments())
	require.Equal(t, branchHead, strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", runBranch)), "commits nothing")
	require.NoDirExists(t, runWorktree(env), "creates no worktree")
	require.Contains(t, env.out.String(), runPullRequest(t, env).URL)
	require.Contains(t, env.out.String(), "nada que hacer")
}

func TestResume_RecreatesTheWorktreeFromTheBranch(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: `{"status": "blocked", "summary": "x", "blocked_reason": "r", "findings": []}`})
	require.Error(t, driver.Run(t.Context(), env.opts))
	// What is left in the worktree after the stop: an untracked file and a
	// local commit that never reached the branch.
	worktree := runWorktree(env)
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "stray.txt"), []byte("x"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "local.txt"), []byte("x"), 0o600))
	runGit(t, worktree, "add", "local.txt")
	runGit(t, worktree, "commit", "-m", "test: commit local")
	rt := freshRuntime(env)

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Equal(t, []map[string]any{withResume(reviewedBy("reviewer", 1, "ok"), 1)},
		slices.DeleteFunc(resumeSummaryOf(t, env).Attempts, func(a map[string]any) bool {
			return a["role"] != "reviewer" || a["outcome"] == "blocked"
		}), "the Reviewer finds a clean worktree: the untracked file is gone")
	require.Len(t, rt.received(driver.RoleReviewer), 1)
	require.NotContains(t, runGit(t, env.repo.remote, "log", "--format=%s", runBranch), "commit local",
		"the local commit is gone: the worktree starts from the branch in the remote")
}

func TestResume_RunSummaryMeasuresTheWallClockFromTheFirstStart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: openQuestionReport})
		start := time.Now()
		require.Error(t, driver.Run(t.Context(), env.opts))
		first := resumeSummaryOf(t, env)
		require.Nil(t, first.WallClockSeconds, "null until the pull request is ready")
		require.True(t, first.StartedAt.Equal(start), "the first start")
		require.Contains(t, runSummaries(env)[0], "Tiempo de reloj hasta el PR listo: todavía no")

		time.Sleep(2 * time.Hour)
		answerOpenQuestion(t, env)
		freshRuntime(env).script(driver.RoleImplementer, implementationDone)
		require.NoError(t, driver.Run(t.Context(), env.opts))

		summary := resumeSummaryOf(t, env)
		require.True(t, summary.StartedAt.Equal(start), "keeps the first start")
		require.NotNil(t, summary.WallClockSeconds)
		require.Equal(t, int64(2*60*60), *summary.WallClockSeconds, "from the first start to the pull request ready")
		require.Contains(t, runSummaries(env)[0], "Tiempo de reloj hasta el PR listo: 2h0m0s")
	})
}

func TestResume_RunSummaryStartsOverIfThePreviousOneCannotBeRead(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	require.NoError(t, env.github.UpsertComment(t.Context(), issueNumber, summaryMarker, summaryMarker+"\nroto, sin JSON"))

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err, "the measurement is never a Gate")
	summary := runSummaryJSON(t, env)
	require.True(t, slices.ContainsFunc(summary.Warnings, func(w string) bool {
		return strings.Contains(w, "Run Summary anterior")
	}), "warns: %v", summary.Warnings)
	require.Equal(t, 0, resumeSummaryOf(t, env).Resumes)
}

func TestResume_ReadsARunSummaryWithoutTheSplitOfTheInput(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport, tokens: cachedTokens(5, 6, 7, 8)})
	// The Run Summary of a Driver that added up the whole input in input.
	legacy := summaryMarker + "\n```json\n" + `{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z","tokens":[` +
		`{"role":"implementer","runtime":"claude","model":"claude-opus-5-5","input":1000,"output":200}]}` + "\n```\n"
	require.NoError(t, env.github.UpsertComment(t.Context(), issueNumber, summaryMarker, legacy))

	require.NoError(t, driver.Run(t.Context(), env.opts), "the measurement is never a Gate")

	summary := runSummaryJSON(t, env)
	require.Equal(t, implementerTokens(nil, nil, nil, float64(208)), summary.Tokens[0],
		"the three kinds of input in null, the output kept and added up")
	require.Contains(t, summary.Warnings,
		"el Run Summary anterior no separaba el cache: los tokens de entrada de este Run quedan incompletos, en null")
	require.Equal(t, 1, resumeSummaryOf(t, env).Resumes, "accumulates the previous Run Summary")
}

// TestResume_TheOpenQuestionsOfThePRDoNotDependOnTheRunSummary resumes a
// Breakdown with a ticket in needs-info whose previous Run Summary cannot be
// read: the pull request still lists the ticket in its open questions.
func TestResume_TheOpenQuestionsOfThePRDoNotDependOnTheRunSummary(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b"), ticket("c")))
		env.runtime.script(driver.RoleImplementer, ticketQuestion, ticketDone("b"), fakeAttempt{report: blockedReport})
		require.Error(t, driver.Run(t.Context(), env.opts), "the first invocation stops at the blocked ticket")
		require.NoError(t, env.github.UpsertComment(t.Context(), issueNumber, summaryMarker, summaryMarker+"\nroto, sin JSON"))
		freshRuntime(env).script(driver.RoleImplementer, ticketDone("c"))

		err := driver.Run(t.Context(), env.opts)

		require.ErrorContains(t, err, "#101 (needs-info)")
		pr, found, ferr := env.github.FindPullRequest(t.Context(), runBranch)
		require.NoError(t, ferr)
		require.True(t, found)
		require.True(t, pr.Draft)
		require.Contains(t, pr.Body, "Closes #103\n", "the body is regenerated after the integration of the Resume")
		_, questions, ok := strings.Cut(pr.Body, "## Preguntas abiertas\n\n")
		require.True(t, ok, pr.Body)
		require.Equal(t, "- #101\n", questions, "lists the ticket in needs-info without the Run Summary")
	})
}

// auditFiles returns the content of every file the Driver wrote under the
// folder of the issue, by path relative to it: all of it but the worktrees,
// which are not audit.
func auditFiles(t *testing.T, env *preflightEnv) map[string]string {
	t.Helper()
	ws := layout(env.repo.dir)
	root := ws.Dir()
	files := map[string]string{}
	require.NoError(t, filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == filepath.Dir(ws.RunWorktree()) {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(path) //nolint:gosec // the test reads the audit the Driver made
		if err != nil {
			return err
		}
		files[rel] = string(data)
		return nil
	}))
	return files
}

// auditPath is path, under the folder of the issue in the checkout, as
// auditFiles names it.
func auditPath(t *testing.T, path string) string {
	t.Helper()
	rel, err := filepath.Rel(layout("").Dir(), path)
	require.NoError(t, err)
	return rel
}

// TestResume_KeepsTheAuditOfEveryInvocation runs an Implementer that uses up
// its Attempts with the Gate red and reports no tokens, and then a Resume in
// which it is done and the Reviewer reports no tokens: the Resume writes its
// own audit, the preflight and the final Gate included, and the Run Summary
// says which invocation each Attempt belongs to.
func TestResume_KeepsTheAuditOfEveryInvocation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// unreadable replaces the Run Summary of the first invocation with
		// one the Resume cannot read.
		unreadable bool
		// wantFirst are the Attempts of the first invocation the Resume keeps
		// in the Run Summary.
		wantFirst []map[string]any
	}{
		{
			name: "with the previous Run Summary",
			wantFirst: []map[string]any{
				withResume(failedGate(1), 0), withResume(failedGate(2), 0), withResume(failedGate(3), 0),
			},
		},
		{name: "when the previous Run Summary cannot be read", unreadable: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			env.runtime.script(driver.RoleImplementer, gateRed, gateRed, gateRed)
			require.Error(t, driver.Run(t.Context(), env.opts), "the first invocation uses up the Attempts")
			ws := layout("")
			first := auditFiles(t, env)
			require.Contains(t, first, auditPath(t, filepath.Join(ws.AttemptDir(implementation(1, 0)), workspace.BriefFile)))
			require.Contains(t, first, auditPath(t, filepath.Join(ws.PreflightGateDir(1), "factory-gate.log")))
			require.Contains(t, runSummaries(env)[0], "| 0 | implementation | #42 | 1 | implementer | failed |",
				"the readable block says the Resume of each Attempt")
			if tt.unreadable {
				require.NoError(t, env.github.UpsertComment(t.Context(), issueNumber, summaryMarker, summaryMarker+"\nroto, sin JSON"))
			}
			freshRuntime(env).script(driver.RoleImplementer,
				fakeAttempt{edits: featureEdits, report: doneReport, tokens: cachedTokens(7, 0, 0, 1)})

			require.NoError(t, driver.Run(t.Context(), env.opts))

			second := auditFiles(t, env)
			for path, content := range first {
				if path == workspace.LogFile {
					// The one file of the audit every start appends to.
					require.True(t, strings.HasPrefix(second[path], content), "the Resume appends to driver.log")
					continue
				}
				require.Equal(t, content, second[path], "the Resume keeps %s of the first invocation", path)
			}
			resumed := auditPath(t, ws.AttemptDir(implementation(1, 1)))
			require.JSONEq(t, `{"uncached_input": 7, "cache_write": 0, "cache_read": 0, "output": 1}`, second[filepath.Join(resumed, workspace.TokensFile)],
				"the Resume writes its Attempt in a folder of its own")
			require.Equal(t, doneReport, second[filepath.Join(resumed, workspace.ReportFile)])
			require.Contains(t, second, auditPath(t, filepath.Join(ws.PreflightGateDir(2), "factory-gate.log")), "the preflight of the Resume has a folder of its own")
			require.Contains(t, second, auditPath(t, filepath.Join(ws.GateDir(prGate(1)), "factory-gate.log")),
				"the final Gate of the Resume goes to the folder of the Resume")

			summary := runSummaryJSON(t, env)
			require.Equal(t, append(tt.wantFirst,
				withResume(attemptWith(1, "ok"), 1),
				withResume(reviewedBy("reviewer", 1, "ok"), 1),
				withResume(prWritten, 1),
			), summary.Attempts, "the Run Summary tells the Attempts of each invocation apart")
			require.Contains(t, runSummaries(env)[0], "| 1 | implementation | #42 | 1 | implementer | ok |")
			require.Equal(t, 1, resumeSummaryOf(t, env).Resumes)
			require.Contains(t, summary.Warnings,
				"el runtime claude no informó los tokens del Attempt 1 del Resume 1 del reviewer: sus tokens quedan en null",
				"the warning says the Resume of the Attempt of the Resume")
			if tt.unreadable {
				require.True(t, slices.ContainsFunc(summary.Warnings, func(w string) bool {
					return strings.HasSuffix(w, "la medición arranca de cero, salvo el número de Resume, que sigue al de las carpetas de attempts/")
				}), "the warning says the Resume does not start over: %v", summary.Warnings)
			} else {
				require.Contains(t, summary.Warnings,
					"el runtime claude no informó los tokens del Attempt 1 del Resume 0 del implementer: sus tokens quedan en null",
					"the warning says the Resume of the Attempt")
			}
		})
	}
}

// withResume is record with the number of the Resume of its invocation.
func withResume(record map[string]any, resume int) map[string]any {
	out := maps.Clone(record)
	out["resume"] = float64(resume)
	return out
}

func TestResume_PointsToTheAuditOfItsInvocation(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, gateRed, gateRed, gateRed)
	ws := layout(env.repo.dir)
	require.ErrorContains(t, driver.Run(t.Context(), env.opts), ws.ResumeDir(0))
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, gateRed, gateRed, gateRed)

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, ws.ResumeDir(1), "the exit message points to the audit of the Resume")
	require.Contains(t, rt.received(driver.RoleImplementer)[1].Brief,
		filepath.Join(ws.GateDir(implementation(1, 1)), "factory-gate.log"),
		"the Falla points to the log of the Attempt of the Resume")
}

func TestResume_ReadsARunSummaryWithoutTheResumeOfItsAttempts(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, gateRed, gateRed, gateRed)
	require.Error(t, driver.Run(t.Context(), env.opts))
	// The Run Summary of a Driver that did not record the Resume of each
	// Attempt.
	legacy := strings.ReplaceAll(runSummaries(env)[0], `"resume": 0,`, "")
	require.NotContains(t, legacy, `"resume"`)
	require.NoError(t, env.github.UpsertComment(t.Context(), issueNumber, summaryMarker, legacy))
	freshRuntime(env).script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	summary := resumeSummaryOf(t, env)
	require.Equal(t, 1, summary.Resumes, "accumulates the previous Run Summary")
	require.Len(t, summary.Attempts, 6)
	require.Equal(t, withResume(attemptWith(1, "ok"), 1), summary.Attempts[3])
}
