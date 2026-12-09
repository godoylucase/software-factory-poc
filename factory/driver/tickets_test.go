package driver_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
)

// ticketDone is the Attempt of the Implementer of ticket id that leaves the
// Gate green: it adds <id>.go and declares two Behavior Changes.
func ticketDone(id string) fakeAttempt {
	return fakeAttempt{
		edits: map[string]string{id + ".go": "package " + id + "\n"},
		report: fmt.Sprintf(`{"status": "done", "summary": "Hace el ticket %s.", `+
			`"behavior_changes": [{"description": "Cambio de %s"}, {"description": "Otro cambio de %s"}], `+
			`"open_questions": []}`, id, id, id),
	}
}

// ticketQuestion is the Attempt of the Implementer of a ticket that returns
// open_question.
var ticketQuestion = fakeAttempt{edits: map[string]string{"q.go": "package q\n"}, report: openQuestionReport}

// ticketAttempt is the record of the first Attempt of the Implementer of
// ticket with outcome.
func ticketAttempt(ticket int, outcome string) map[string]any {
	a := attemptWith(1, outcome)
	a["ticket"] = float64(ticket)
	return a
}

// ticketFailed is the record of the first Attempt of the Implementer of
// ticket, failed by cause.
func ticketFailed(ticket int, cause string) map[string]any {
	a := failedAttempt(1, cause)
	a["ticket"] = float64(ticket)
	return a
}

// ticketGateRed is the record of Attempt n of the Implementer of ticket with
// the Gate red on test-integration.
func ticketGateRed(ticket, n int) map[string]any {
	a := failedGate(n)
	a["ticket"] = float64(ticket)
	return a
}

// ticketsSummary is the part of the JSON of the Run Summary about the
// tickets.
type ticketsSummary struct {
	Mode      string           `json:"mode"`
	Tickets   []int            `json:"tickets"`
	Attempts  []map[string]any `json:"attempts"`
	Questions []map[string]any `json:"questions"`
	Resumes   int              `json:"resumes"`
	Exits     []map[string]any `json:"exits"`
}

func ticketsSummaryOf(t *testing.T, env *preflightEnv) ticketsSummary {
	t.Helper()
	summaries := runSummaries(env)
	require.Len(t, summaries, 1, "one Run Summary comment")
	_, rest, ok := strings.Cut(summaries[0], "```json\n")
	require.True(t, ok)
	block, _, ok := strings.Cut(rest, "\n```")
	require.True(t, ok)
	var data ticketsSummary
	require.NoError(t, json.Unmarshal([]byte(block), &data))
	return data
}

// question is the record of the open question of openQuestionReport for
// ticket.
func question(ticket int) map[string]any {
	return map[string]any{"ticket": float64(ticket), "questions": []any{"¿Qué devuelve Run sin issue?"}}
}

// integrationCommits returns the commits of the integration branch in the
// remote over main, from the oldest; nil if the branch is not there.
func integrationCommits(t *testing.T, env *preflightEnv) []string {
	t.Helper()
	if !slices.Contains(branches(t, env.repo.remote), runBranch) {
		return nil
	}
	return strings.Fields(runGit(t, env.repo.remote, "rev-list", "--reverse", "main.."+runBranch))
}

// requireIntegrated checks the commits of the integration branch in the
// remote: one per ticket in want, in order, plus the review commit if
// reviewed. Each ticket commit carries Refs #<t>, Factory-Run: 42 and its
// two Behavior Changes, and the branch only moved by fast-forward: a linear
// history from main, without merges.
func requireIntegrated(t *testing.T, env *preflightEnv, want map[int]string, order []int, reviewed bool) {
	t.Helper()
	commits := integrationCommits(t, env)
	n := len(order)
	if reviewed {
		n++
	}
	require.Len(t, commits, n, "one commit per ticket done")
	if n == 0 {
		return
	}
	parent := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))
	for k, c := range commits {
		require.Equal(t, parent, remoteLogOf(t, env, c, "%P"), "commit %d continues the previous one: fast-forward", k+1)
		parent = c
	}
	for k, ticket := range order {
		c := commits[k]
		id := want[ticket]
		require.Equal(t, fmt.Sprintf("Refs #%d: Ticket %s", ticket, id), remoteLogOf(t, env, c, "%s"))
		require.Equal(t, "42", remoteLogOf(t, env, c, "%(trailers:key=Factory-Run,valueonly)"))
		require.Equal(t, "Cambio de "+id+"|Otro cambio de "+id,
			remoteLogOf(t, env, c, "%(trailers:key=Behavior-Change,valueonly,separator=|)"), "a trailer for each Behavior Change")
		require.Equal(t, id+".go", filesOf(t, env, c), "the work of the Implementer of the ticket")
	}
	if reviewed {
		last := commits[len(commits)-1]
		require.Contains(t, remoteLogOf(t, env, last, "%s"), "Refs #42")
		require.Equal(t, "done", remoteLogOf(t, env, last, "%(trailers:key=Factory-Review,valueonly)"))
	}
}

// ticketWorktree is the worktree of ticket t under the checkout.
func ticketWorktree(env *preflightEnv, t int) string {
	return filepath.Join(env.repo.dir, ".factory", "issue-42", "worktrees", fmt.Sprintf("ticket-%d", t))
}

// labelsOf returns the labels of the sub-issues of the issue of env.
func labelsOf(t *testing.T, env *preflightEnv) map[int][]string {
	t.Helper()
	out := map[int][]string{}
	for n, p := range publishedBreakdown(t, env) {
		out[n] = p.labels
	}
	return out
}

var (
	ready     = []string{"ready-for-agent"}
	needsInfo = []string{"needs-info"}
)

// TestBreakdown_Scenarios is the table of scenarios of a Run with a
// Breakdown, in series: the Driver publishes the tickets of tickets.json as
// #101, #102, ... and runs them one at a time, by number.
func TestBreakdown_Scenarios(t *testing.T) {
	t.Parallel()

	type wantPR struct {
		draft     bool
		closes    []int
		notCloses []int
		questions []int
	}
	tests := []struct {
		name    string
		tickets string
		impl    []fakeAttempt
		// wantErr is empty for exit code 0, the pull request ready.
		wantErr  []string
		wantExit map[string]any
		// ids are the ids of the tickets by number; integrated are the
		// tickets on the integration branch, in order.
		ids        map[int]string
		integrated []int
		reviewed   bool
		wantLabels map[int][]string
		wantPR     *wantPR
		// wantAttempts are the Attempts of the Implementer of the tickets.
		wantAttempts  []map[string]any
		wantQuestions []map[string]any
		// wantWorktree is the ticket whose worktree is left to audit; 0 if
		// none.
		wantWorktree int
	}{
		{
			name:       "linear chain, all done up to the pull request ready",
			tickets:    ticketsJSON(ticket("a"), ticket("b", "a"), ticket("c", "b")),
			impl:       []fakeAttempt{ticketDone("a"), ticketDone("b"), ticketDone("c")},
			wantExit:   exit("pr", "pr_ready"),
			ids:        map[int]string{101: "a", 102: "b", 103: "c"},
			integrated: []int{101, 102, 103},
			reviewed:   true,
			wantLabels: map[int][]string{101: ready, 102: ready, 103: ready},
			wantPR:     &wantPR{closes: []int{101, 102, 103, 42}},
			wantAttempts: []map[string]any{
				ticketAttempt(101, "ok"), ticketAttempt(102, "ok"), ticketAttempt(103, "ok"),
			},
		},
		{
			name:       "diamond: two independent tickets and one that depends on both",
			tickets:    ticketsJSON(ticket("a"), ticket("b"), ticket("c", "a", "b")),
			impl:       []fakeAttempt{ticketDone("a"), ticketDone("b"), ticketDone("c")},
			wantExit:   exit("pr", "pr_ready"),
			ids:        map[int]string{101: "a", 102: "b", 103: "c"},
			integrated: []int{101, 102, 103},
			reviewed:   true,
			wantLabels: map[int][]string{101: ready, 102: ready, 103: ready},
			wantPR:     &wantPR{closes: []int{101, 102, 103, 42}},
			wantAttempts: []map[string]any{
				ticketAttempt(101, "ok"), ticketAttempt(102, "ok"), ticketAttempt(103, "ok"),
			},
		},
		{
			name:       "diamond whose second blocker asks: the ticket waits for every blocker",
			tickets:    ticketsJSON(ticket("a"), ticket("b"), ticket("c", "a", "b")),
			impl:       []fakeAttempt{ticketDone("a"), ticketQuestion},
			wantErr:    []string{"#102 (needs-info)", "#103 (bloqueado por #102)", "draft"},
			wantExit:   exit("implementation", "open_question"),
			ids:        map[int]string{101: "a", 102: "b", 103: "c"},
			integrated: []int{101},
			wantLabels: map[int][]string{101: ready, 102: needsInfo, 103: ready},
			wantPR:     &wantPR{draft: true, closes: []int{101}, notCloses: []int{42, 102, 103}, questions: []int{102}},
			wantAttempts: []map[string]any{
				ticketAttempt(101, "ok"), ticketAttempt(102, "open_question"),
			},
			wantQuestions: []map[string]any{question(102)},
		},
		{
			name: "open_question skips the ticket and its dependents, also transitively, and integrates the rest",
			// b asks; d depends on b and e on d; c is independent.
			tickets:    ticketsJSON(ticket("a"), ticket("b", "a"), ticket("c"), ticket("d", "b"), ticket("e", "d")),
			impl:       []fakeAttempt{ticketDone("a"), ticketQuestion, ticketDone("c")},
			wantErr:    []string{"#102 (needs-info)", "#104 (bloqueado por #102)", "#105 (bloqueado por #104)", "draft", "make factory ISSUE=42"},
			wantExit:   exit("implementation", "open_question"),
			ids:        map[int]string{101: "a", 102: "b", 103: "c", 104: "d", 105: "e"},
			integrated: []int{101, 103},
			wantLabels: map[int][]string{101: ready, 102: needsInfo, 103: ready, 104: ready, 105: ready},
			wantPR:     &wantPR{draft: true, closes: []int{101, 103}, notCloses: []int{42, 102, 104, 105}, questions: []int{102}},
			wantAttempts: []map[string]any{
				ticketAttempt(101, "ok"), ticketAttempt(102, "open_question"), ticketAttempt(103, "ok"),
			},
			wantQuestions: []map[string]any{question(102)},
		},
		{
			name:       "Gate exhausted stops the Run and leaves the worktree to audit",
			tickets:    ticketsJSON(ticket("a"), ticket("b", "a"), ticket("c")),
			impl:       []fakeAttempt{ticketDone("a"), gateRed, gateRed, gateRed},
			wantErr:    []string{"se agotaron los 3 Attempts del Implementer", "ticket-102"},
			wantExit:   gateExit("implementation", "test-integration"),
			ids:        map[int]string{101: "a", 102: "b", 103: "c"},
			integrated: []int{101},
			wantLabels: map[int][]string{101: ready, 102: ready, 103: ready},
			wantPR:     &wantPR{draft: true, closes: []int{101}, notCloses: []int{42, 102, 103}},
			wantAttempts: []map[string]any{
				ticketAttempt(101, "ok"), ticketGateRed(102, 1), ticketGateRed(102, 2), ticketGateRed(102, 3),
			},
			wantWorktree: 102,
		},
		{
			name: "a failure of the runtime that every Attempt would repeat stops the Run in its first Attempt " +
				"and leaves the worktree to audit",
			// b depends on a; the Attempt after the failure would finish a if
			// the Driver retried it.
			tickets: ticketsJSON(ticket("a"), ticket("b", "a")),
			impl:    []fakeAttempt{stoppingRuntimeError, ticketDone("a"), ticketDone("b")},
			wantErr: []string{
				"`runtime`", "--json-schema is not a valid JSON Schema", "config del Driver", "adapter", "ticket-101",
			},
			wantExit:     exit("implementation", "runtime"),
			ids:          map[int]string{101: "a", 102: "b"},
			wantLabels:   map[int][]string{101: ready, 102: ready},
			wantAttempts: []map[string]any{ticketFailed(101, "runtime")},
			wantWorktree: 101,
		},
		{
			name:         "blocked stops the Run and leaves the worktree to audit",
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			impl:         []fakeAttempt{{edits: featureEdits, report: blockedReport}},
			wantErr:      []string{"`blocked`", "make check no encuentra golangci-lint", "ticket-101"},
			wantExit:     exit("implementation", "blocked"),
			ids:          map[int]string{101: "a", 102: "b"},
			wantLabels:   map[int][]string{101: ready, 102: ready},
			wantAttempts: []map[string]any{ticketAttempt(101, "blocked")},
			wantWorktree: 101,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env := newPreflightEnv(t)
				writeTickets(t, env, tt.tickets)
				env.runtime.script(driver.RoleImplementer, tt.impl...)

				err := driver.Run(t.Context(), env.opts)

				if len(tt.wantErr) == 0 {
					require.NoError(t, err, "exit code 0")
				} else {
					require.Error(t, err, "exit code distinto de cero")
					for _, msg := range tt.wantErr {
						require.ErrorContains(t, err, msg)
					}
				}
				requireIntegrated(t, env, tt.ids, tt.integrated, tt.reviewed)
				require.Equal(t, tt.wantLabels, labelsOf(t, env))

				pr, found, ferr := env.github.FindPullRequest(t.Context(), runBranch)
				require.NoError(t, ferr)
				if tt.wantPR == nil {
					require.False(t, found, "opens no pull request without an integration")
				} else {
					require.True(t, found, "opens the pull request after the first integration")
					require.Equal(t, tt.wantPR.draft, pr.Draft)
					for _, c := range tt.wantPR.closes {
						require.Contains(t, pr.Body, fmt.Sprintf("Closes #%d\n", c))
					}
					for _, c := range tt.wantPR.notCloses {
						require.NotContains(t, pr.Body, fmt.Sprintf("Closes #%d\n", c))
					}
					for _, q := range tt.wantPR.questions {
						require.Contains(t, pr.Body, fmt.Sprintf("- #%d: ¿Qué devuelve Run sin issue?", q), "lists the open questions")
					}
					if len(tt.wantPR.questions) == 0 {
						require.NotContains(t, pr.Body, "Preguntas abiertas")
					}
					require.Equal(t, 1, strings.Count(strings.Join(env.github.published(), "\n"), "create draft PR"), "one pull request")
				}

				if tt.reviewed {
					require.Len(t, env.runtime.received(driver.RoleReviewer), 1)
					require.Len(t, env.runtime.received(driver.RolePRWriter), 1)
				} else {
					require.Empty(t, env.runtime.received(driver.RoleReviewer), "no review without every ticket done")
					require.Empty(t, env.runtime.received(driver.RolePRWriter))
				}

				if tt.wantWorktree != 0 {
					require.DirExists(t, ticketWorktree(env, tt.wantWorktree), "left to audit")
				}
				for _, n := range tt.integrated {
					require.NoDirExists(t, ticketWorktree(env, n), "removes the worktree of an integrated ticket")
					require.NotContains(t, branches(t, env.repo.dir), fmt.Sprintf("factory/ticket-%d", n))
				}

				summary := ticketsSummaryOf(t, env)
				require.Equal(t, "breakdown", summary.Mode)
				require.Equal(t, []map[string]any{tt.wantExit}, summary.Exits)
				var ticketAttempts []map[string]any
				for _, a := range summary.Attempts {
					if a["stage"] == "implementation" {
						ticketAttempts = append(ticketAttempts, a)
					} else {
						require.NotContains(t, a, "ticket", "the review and the PR are of the issue")
					}
				}
				require.Equal(t, tt.wantAttempts, ticketAttempts, "records the ticket of each Attempt")
				if tt.wantQuestions == nil {
					require.Empty(t, summary.Questions)
				} else {
					require.Equal(t, tt.wantQuestions, summary.Questions, "records the open questions by ticket")
				}
			})
		})
	}
}

func TestBreakdown_AnOpenQuestionIsAskedOnTheSubIssue(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
	env.runtime.script(driver.RoleImplementer, ticketQuestion, ticketDone("b"))

	err := driver.Run(t.Context(), env.opts)

	require.Error(t, err)
	comments := env.github.commentsOf(101)
	require.Len(t, comments, 1, "comments the question on the sub-issue")
	require.Contains(t, comments[0], "¿Qué devuelve Run sin issue?")
	require.Contains(t, comments[0], "El spec no lo dice.")
	require.Contains(t, comments[0], "make factory ISSUE=42")
	require.Empty(t, env.github.commentsOf(102))
	issue, ierr := env.github.Issue(t.Context(), issueNumber)
	require.NoError(t, ierr)
	require.Equal(t, []string{"ready-for-agent"}, issue.Labels, "the issue of the Run keeps ready-for-agent")
	require.Contains(t, runSummaries(env)[0], "### Preguntas abiertas\n\n- #101: ¿Qué devuelve Run sin issue?", "readable block")
}

func TestBreakdown_ReviewAndPROnTheIntegrationBranch(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b", "a")))
	env.runtime.script(driver.RoleImplementer, ticketDone("a"), ticketDone("b"))

	require.NoError(t, driver.Run(t.Context(), env.opts))

	reviews := env.runtime.received(driver.RoleReviewer)
	require.Len(t, reviews, 1)
	require.Equal(t, runWorktree(env), reviews[0].Worktree, "the worktree of the integration branch")
	require.Contains(t, section(t, reviews[0].Brief, "Ticket"), "#42: Algo", "the issue of the Run is the spec of the review")
	require.Contains(t, section(t, reviews[0].Brief, "Issue padre"), "**Breakdown**")
	writer := env.runtime.received(driver.RolePRWriter)
	require.Len(t, writer, 1)
	changes := section(t, writer[0].Brief, "Behavior Changes")
	require.Contains(t, changes, "Cambio de a", "the Behavior Changes of every ticket")
	require.Contains(t, changes, "Cambio de b")

	pr := runPullRequest(t, env)
	require.False(t, pr.Draft)
	require.Contains(t, pr.Body, "## Summary")
	require.True(t, strings.HasSuffix(pr.Body, "Closes #101\nCloses #102\nCloses #42\n"), pr.Body)
	require.Len(t, worktrees(t, env.repo.dir), 1, "removes every worktree")
	require.Contains(t, env.out.String(), pr.URL)
}

func TestBreakdown_TheBodyOfThePullRequestIsRegeneratedAfterEachIntegration(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b"), ticket("c")))
	// c stops the Run: the body is the one of the integration of b.
	env.runtime.script(driver.RoleImplementer, ticketDone("a"), ticketDone("b"), fakeAttempt{report: blockedReport})

	require.Error(t, driver.Run(t.Context(), env.opts))

	writes := env.github.published()
	require.Equal(t, []string{"create draft PR " + runBranch, "edit PR #1001"},
		writesWith(writes, "create draft PR", "edit PR"), "opens it after the first integration and regenerates its body after the next")
	pr := runPullRequest(t, env)
	require.True(t, pr.Draft)
	require.Equal(t, "Algo", pr.Title)
	require.Contains(t, pr.Body, "Closes #101\nCloses #102\n")
	require.NotContains(t, pr.Body, "Closes #103")
	require.NotContains(t, pr.Body, "Closes #42", "not every ticket is done")
}

func TestBrief_TheImplementerOfATicketGetsTheSubIssueAndTheParent(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b", "a"), ticket("c")))
	env.runtime.script(driver.RoleImplementer, ticketDone("a"), ticketDone("b"), ticketDone("c"))

	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := env.runtime.received(driver.RoleImplementer)
	require.Len(t, invs, 3)
	brief := invs[1].Brief
	require.Equal(t, ticketWorktree(env, 102), invs[1].Worktree, "the worktree of the ticket")
	tk := section(t, brief, "Ticket")
	require.Contains(t, tk, "#102: Ticket b")
	require.Contains(t, tk, "Cuerpo de b.")
	parent := section(t, brief, "Issue padre")
	require.Contains(t, parent, "#42: Algo")
	require.Contains(t, parent, "- Tests externos.", "the body of the issue of the Run")
	require.NotContains(t, parent, "Direct Run")
	for _, other := range []string{"Ticket a", "Cuerpo de a.", "Ticket c", "Cuerpo de c.", "#101", "#103"} {
		require.NotContains(t, brief, other, "no other ticket")
	}
	require.FileExists(t, filepath.Join(env.repo.dir, ".factory", "issue-42", "attempts", "resume-0", "ticket-102-1", "brief.md"), "keeps the audit of the Attempt")
}

func TestBreakdown_TheTicketStartsFromTheTopOfTheIntegrationBranch(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b", "a")))
	env.runtime.script(driver.RoleImplementer, ticketDone("a"), fakeAttempt{report: blockedReport})

	require.Error(t, driver.Run(t.Context(), env.opts))

	worktree := ticketWorktree(env, 102)
	require.Equal(t, "factory/ticket-102", strings.TrimSpace(runGit(t, worktree, "branch", "--show-current")))
	require.Equal(t, strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", runBranch)),
		strings.TrimSpace(runGit(t, worktree, "rev-parse", "HEAD")), "created from the top of the integration branch")
	require.FileExists(t, filepath.Join(worktree, "a.go"), "with the ticket integrated before")

	// The Resume recreates the worktree of the ticket.
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "stray.txt"), []byte("x"), 0o600))
	freshRuntime(env).script(driver.RoleImplementer, fakeAttempt{report: blockedReport})
	require.Error(t, driver.Run(t.Context(), env.opts))
	require.NoFileExists(t, filepath.Join(worktree, "stray.txt"), "recreated in each start")
}

func TestBreakdown_ASideEffectRecreatesTheWorktreeOfTheTicket(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a")))
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: map[string]string{"agent.go": "package agent\n"}, commit: true, report: doneReport},
		ticketDone("a"))

	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := env.runtime.received(driver.RoleImplementer)
	require.Len(t, invs, 2)
	require.Equal(t, ticketWorktree(env, 101), invs[1].Worktree, "the next Attempt runs on the worktree of the ticket")
	requireIntegrated(t, env, map[int]string{101: "a"}, []int{101}, true)
	require.NotContains(t, runGit(t, env.repo.remote, "log", "--format=%s", runBranch), "commit prohibido",
		"the worktree of the ticket was recreated from the integration branch")
}

// TestResume_Breakdown is the table of Resume of a Run with a Breakdown: each
// row cuts a Run and runs `make factory` again on the same issue, with a
// fresh fake runtime.
func TestResume_Breakdown(t *testing.T) {
	t.Parallel()

	const (
		impl   = driver.RoleImplementer
		review = driver.RoleReviewer
		writer = driver.RolePRWriter
	)
	tests := []struct {
		name      string
		tickets   string
		first     func(rt *fakeRuntime)
		firstExit map[string]any
		between   func(t *testing.T, env *preflightEnv)
		second    func(rt *fakeRuntime)
		// wantTickets are the tickets the Implementer of the Resume gets,
		// in order.
		wantTickets []int
		wantRoles   []driver.Role
		ids         map[int]string
		integrated  []int
		closes      []int
		notCloses   []int
		// wantErr is empty when the Resume reaches the pull request ready;
		// otherwise the Resume stops with secondExit, the pull request in
		// draft, if there is one, and without review.
		wantErr    []string
		secondExit map[string]any
	}{
		{
			name:    "with tickets done and others pending",
			tickets: ticketsJSON(ticket("a"), ticket("b", "a")),
			first: func(rt *fakeRuntime) {
				rt.script(impl, ticketDone("a"), fakeAttempt{report: blockedReport})
			},
			firstExit:   exit("implementation", "blocked"),
			second:      func(rt *fakeRuntime) { rt.script(impl, ticketDone("b")) },
			wantTickets: []int{102},
			wantRoles:   []driver.Role{impl, review, writer},
			ids:         map[int]string{101: "a", 102: "b"},
			integrated:  []int{101, 102},
			closes:      []int{101, 102, 42},
		},
		{
			name:    "after answering a needs-info",
			tickets: ticketsJSON(ticket("a"), ticket("b", "a"), ticket("c")),
			first: func(rt *fakeRuntime) {
				rt.script(impl, ticketQuestion, ticketDone("c"))
			},
			firstExit: exit("implementation", "open_question"),
			between: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				require.NoError(t, env.github.Comment(t.Context(), 101, "Devuelve un error."))
				require.NoError(t, env.github.EditLabels(t.Context(), 101, []string{"ready-for-agent"}, []string{"needs-info"}))
			},
			second:      func(rt *fakeRuntime) { rt.script(impl, ticketDone("a"), ticketDone("b")) },
			wantTickets: []int{101, 102},
			wantRoles:   []driver.Role{impl, impl, review, writer},
			ids:         map[int]string{101: "a", 102: "b", 103: "c"},
			integrated:  []int{103, 101, 102},
			closes:      []int{101, 102, 103, 42},
		},
		{
			name:    "with a blocker closed by hand on GitHub",
			tickets: ticketsJSON(ticket("a"), ticket("b", "a")),
			first: func(rt *fakeRuntime) {
				rt.script(impl, ticketQuestion)
			},
			firstExit: exit("implementation", "open_question"),
			between: func(_ *testing.T, env *preflightEnv) {
				env.github.editSubIssue(101, func(is *fakeIssue) { is.state = driver.StateClosed })
			},
			second:      func(rt *fakeRuntime) { rt.script(impl, ticketDone("b")) },
			wantTickets: []int{102},
			wantRoles:   []driver.Role{impl},
			ids:         map[int]string{101: "a", 102: "b"},
			integrated:  []int{102},
			closes:      []int{102},
			// #101 is closed, but not done: the Run does not close the issue
			// nor reach the review.
			notCloses:  []int{101, 42},
			wantErr:    []string{"#101 (needs-info)", "draft"},
			secondExit: exit("implementation", "open_question"),
		},
		{
			name:    "without answering the needs-info",
			tickets: ticketsJSON(ticket("a"), ticket("b", "a")),
			first: func(rt *fakeRuntime) {
				rt.script(impl, ticketQuestion)
			},
			firstExit:  exit("implementation", "open_question"),
			ids:        map[int]string{101: "a", 102: "b"},
			wantErr:    []string{"#101 (needs-info)", "#102 (bloqueado por #101)"},
			secondExit: exit("implementation", "open_question"),
		},
		{
			name:    "with a ticket without ready-for-agent",
			tickets: ticketsJSON(ticket("a")),
			first: func(rt *fakeRuntime) {
				rt.script(impl, ticketQuestion)
			},
			firstExit: exit("implementation", "open_question"),
			between: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				require.NoError(t, env.github.EditLabels(t.Context(), 101, nil, []string{"needs-info"}))
			},
			ids:        map[int]string{101: "a"},
			wantErr:    []string{"#101 (sin ready-for-agent)"},
			secondExit: exit("implementation", "error"),
		},
		{
			name:    "with the review already done",
			tickets: ticketsJSON(ticket("a"), ticket("b", "a")),
			first: func(rt *fakeRuntime) {
				rt.script(impl, ticketDone("a"), ticketDone("b"))
				rt.script(writer, fakeAttempt{report: prWriterBlocked})
			},
			firstExit:  exit("pr", "blocked"),
			wantRoles:  []driver.Role{writer},
			ids:        map[int]string{101: "a", 102: "b"},
			integrated: []int{101, 102},
			closes:     []int{101, 102, 42},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env := newPreflightEnv(t)
				writeTickets(t, env, tt.tickets)
				tt.first(env.runtime)
				require.Error(t, driver.Run(t.Context(), env.opts), "the first invocation stops at the cut")
				firstAttempts := ticketsSummaryOf(t, env).Attempts
				if tt.between != nil {
					tt.between(t, env)
				}
				rt := freshRuntime(env)
				if tt.second != nil {
					tt.second(rt)
				}

				err := driver.Run(t.Context(), env.opts)

				done := len(tt.wantErr) == 0
				if done {
					require.NoError(t, err, "the Resume reaches the pull request ready")
				} else {
					require.Error(t, err, "exit code distinto de cero")
					for _, msg := range tt.wantErr {
						require.ErrorContains(t, err, msg)
					}
				}
				require.Equal(t, tt.wantRoles, invokedRoles(rt), "the Resume does not repeat what is done")
				var got []int
				for _, inv := range rt.received(impl) {
					for _, n := range []int{101, 102, 103} {
						if strings.Contains(section(t, inv.Brief, "Ticket"), fmt.Sprintf("#%d:", n)) {
							got = append(got, n)
						}
					}
				}
				require.Equal(t, tt.wantTickets, got, "the tickets the Resume runs")
				requireIntegrated(t, env, tt.ids, tt.integrated, done)
				pr, found, ferr := env.github.FindPullRequest(t.Context(), runBranch)
				require.NoError(t, ferr)
				if len(tt.integrated) == 0 {
					require.False(t, found, "opens no pull request without an integration")
				} else {
					require.True(t, found)
					require.Equal(t, !done, pr.Draft)
					for _, c := range tt.closes {
						require.Contains(t, pr.Body, fmt.Sprintf("Closes #%d\n", c))
					}
					for _, c := range tt.notCloses {
						require.NotContains(t, pr.Body, fmt.Sprintf("Closes #%d\n", c))
					}
					require.Equal(t, 1, strings.Count(strings.Join(env.github.published(), "\n"), "create draft PR"), "one pull request")
				}

				summary := ticketsSummaryOf(t, env)
				require.Equal(t, 1, summary.Resumes)
				secondExit := exit("pr", "pr_ready")
				if !done {
					secondExit = tt.secondExit
				}
				require.Equal(t, []map[string]any{tt.firstExit, secondExit}, summary.Exits)
				require.Equal(t, firstAttempts, summary.Attempts[:len(firstAttempts)], "keeps the Attempts of the first invocation")
			})
		})
	}
}

// pushForeignCommits pushes to the integration branch in the remote, from
// main, a commit for each message, as someone outside the Run did.
func pushForeignCommits(t *testing.T, env *preflightEnv, messages ...string) {
	t.Helper()
	runGit(t, env.repo.dir, "checkout", "--quiet", "--detach", "main")
	for k, msg := range messages {
		env.repo.commitFile(t, fmt.Sprintf("foreign-%d.txt", k), "x", msg)
	}
	runGit(t, env.repo.dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+runBranch)
	runGit(t, env.repo.dir, "checkout", "--quiet", "main")
}

func TestResume_BreakdownATicketIsDoneOnlyWithTheFactoryRunOfTheIssue(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a")))
	env.runtime.script(driver.RoleImplementer, fakeAttempt{report: blockedReport})
	require.Error(t, driver.Run(t.Context(), env.opts))
	pushForeignCommits(t, env,
		"Refs #101: sin trailer",
		"Refs #101: de otro Run\n\nFactory-Run: 7")
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, ticketDone("a"))

	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := rt.received(driver.RoleImplementer)
	require.Len(t, invs, 1, "#101 is not done: none of its commits has Factory-Run: 42")
	require.Contains(t, section(t, invs[0].Brief, "Ticket"), "#101: Ticket a")
	tip := runBranch + "~1"
	require.Equal(t, "Refs #101: Ticket a", remoteLogOf(t, env, tip, "%s"))
	require.Equal(t, "42", remoteLogOf(t, env, tip, "%(trailers:key=Factory-Run,valueonly)"))
	require.Contains(t, runPullRequest(t, env).Body, "Closes #101\n")
}

// TestResume_BreakdownWithABlockerOutsideTheRun is a sub-issue blocked by an
// issue that is not a ticket of the Run: it runs only once that issue is
// closed on GitHub.
func TestResume_BreakdownWithABlockerOutsideTheRun(t *testing.T) {
	t.Parallel()
	const outside = 77
	tests := []struct {
		name    string
		state   string
		wantErr string
		want    int
	}{
		{name: "closed: the ticket runs", state: driver.StateClosed, want: 1},
		{name: "open: the ticket waits", state: driver.StateOpen, wantErr: "#101 (bloqueado por #77)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			writeTickets(t, env, ticketsJSON(ticket("a")))
			env.runtime.script(driver.RoleImplementer, fakeAttempt{report: blockedReport})
			require.Error(t, driver.Run(t.Context(), env.opts))
			env.github.addIssue(driver.Issue{Number: outside, Title: "Fuera del Run"})
			env.github.editSubIssue(outside, func(is *fakeIssue) { is.state = tt.state })
			env.github.editSubIssue(101, func(is *fakeIssue) { is.blockedBy = []int{outside} })
			rt := freshRuntime(env)
			rt.script(driver.RoleImplementer, ticketDone("a"))

			err := driver.Run(t.Context(), env.opts)

			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
			require.Len(t, rt.received(driver.RoleImplementer), tt.want)
		})
	}
}

func TestBrief_TheImplementerOfTheCorrectionsOfABreakdownGetsTheIssueAsTheTicket(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a")))
	env.runtime.script(driver.RoleImplementer, ticketDone("a"), fakeAttempt{edits: fixEdits, report: fixReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := env.runtime.received(driver.RoleImplementer)
	require.Len(t, invs, 2)
	brief := invs[1].Brief
	require.Contains(t, section(t, brief, "Ticket"), "#42: Algo", "the issue of the Run is the ticket of the corrections")
	parent := section(t, brief, "Issue padre")
	require.Contains(t, parent, "**Breakdown**")
	require.Contains(t, parent, "propio issue padre")
	require.NotContains(t, parent, "- Tests externos.", "does not repeat the issue as its own parent")
	require.NotContains(t, brief, "Ticket a", "no ticket of the Breakdown")
}

func TestResume_BreakdownOnAPullRequestAlreadyReadyDoesNothing(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a")))
	env.runtime.script(driver.RoleImplementer, ticketDone("a"))
	require.NoError(t, driver.Run(t.Context(), env.opts))
	writes := env.github.published()
	rt := freshRuntime(env)
	env.out.Reset()

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Empty(t, invokedRoles(rt))
	require.Equal(t, writes, env.github.published(), "publishes nothing")
	require.Contains(t, env.out.String(), "nada que hacer")
}
