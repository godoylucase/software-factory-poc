package driver_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// held is attempt waiting, before it touches the worktree, until the test
// closes hold.
func held(attempt fakeAttempt, hold chan struct{}) fakeAttempt {
	attempt.hold = hold
	return attempt
}

// ticketDoneWith is ticketDone("id") with extra edits.
func ticketDoneWith(id string, extra map[string]string) fakeAttempt {
	attempt := ticketDone(id)
	maps.Copy(attempt.edits, extra)
	return attempt
}

// sharedBy is the edit of a ticket that writes shared.go with its own
// content: two tickets that write it conflict.
func sharedBy(id string) map[string]string {
	return map[string]string{"shared.go": "package shared // de " + id + "\n"}
}

// resolvedShared is shared.go once the conflict between a and b is resolved.
const resolvedShared = "package shared // de a y de b\n"

// resolvedSharedWithSplit is shared.go once the conflict between a and b is
// resolved, with a line ======= that is content and not a conflict marker.
const resolvedSharedWithSplit = "package shared // de a y de b\n\n/*\nTítulo\n=======\n*/\n"

// conflictedShared is shared.go with the conflict markers still in it.
const conflictedShared = "<<<<<<< HEAD\npackage shared // de a\n=======\npackage shared // de b\n>>>>>>> b\n"

// integrationDone is the Report of an Attempt of the Implementer in the
// integration.
const integrationDone = `{"status": "done", "summary": "Resuelve la integración.", "behavior_changes": [], "autonomous_decisions": [], "open_questions": []}`

// resolves is the Attempt of the Implementer in the integration that writes
// shared.go with content and marks it resolved.
func resolves(content string) fakeAttempt {
	return fakeAttempt{edits: map[string]string{"shared.go": content}, add: true, report: integrationDone}
}

// gateRedWithB is the Makefile of a ticket whose check fails as soon as b.go,
// the file of ticket b, is in the tree: each ticket is green alone and red
// once both are integrated.
var gateRedWithB = strings.Replace(scriptedMakefile, "@if [ -f fail-check ]", "@if [ -f b.go ] || [ -f fail-check ]", 1)

// fixesGate is the Attempt of the Implementer in the integration that turns
// the Gate of gateRedWithB green again.
var fixesGate = fakeAttempt{edits: map[string]string{"Makefile": scriptedMakefile}, report: integrationDone}

// integrationAttempt is the record of Attempt n of the Implementer of #101,
// ticket a, in the integration with outcome and, if it failed, cause.
func integrationAttempt(n int, outcome driver.Outcome, cause driver.FailureCause) driver.RunAttempt {
	return driver.RunAttempt{
		Stage: driver.StageIntegration, Ticket: 101, Attempt: n, Role: driver.RoleImplementer, Outcome: outcome, Cause: cause,
		Seconds: new(int64(0)),
	}
}

// integrationGateRed is the record of Attempt n of the Implementer of #101
// in the integration with the Gate red on check.
func integrationGateRed(n int) driver.RunAttempt {
	a := integrationAttempt(n, "failed", "gate")
	a.Target = "factory-gate"
	return a
}

// ticketCommits returns the subjects of the commits of the tickets on the
// integration branch in the remote, sorted, and the newest commit of each
// ticket.
func ticketCommits(t *testing.T, env *preflightEnv) ([]string, map[int]string) {
	t.Helper()
	if !slices.Contains(branches(t, env.repo.remote), runBranch) {
		return nil, map[int]string{}
	}
	var subjects []string
	heads := map[int]string{}
	log := runGit(t, env.repo.remote, "log", "--topo-order", "--format=%H %s", "main.."+runBranch)
	for line := range strings.Lines(log) {
		sha, subject, _ := strings.Cut(strings.TrimSpace(line), " ")
		var ticket int
		if _, err := fmt.Sscanf(subject, "Refs #%d:", &ticket); err != nil || ticket == issueNumber {
			continue
		}
		subjects = append(subjects, subject)
		if _, ok := heads[ticket]; !ok {
			heads[ticket] = sha
		}
		require.Equal(t, "42", remoteLogOf(t, env, sha, "%(trailers:key=Factory-Run,valueonly)"), "%s carries Factory-Run", subject)
	}
	slices.Sort(subjects)
	return subjects, heads
}

// sharedOnBranch returns shared.go at the top of the integration branch in
// the remote; empty if the branch or the file is not there.
func sharedOnBranch(t *testing.T, env *preflightEnv) string {
	t.Helper()
	if !slices.Contains(branches(t, env.repo.remote), runBranch) {
		return ""
	}
	if strings.TrimSpace(runGit(t, env.repo.remote, "ls-tree", "--name-only", runBranch, "shared.go")) == "" {
		return ""
	}
	return runGit(t, env.repo.remote, "show", runBranch+":shared.go")
}

// requireFastForward checks that the integration branch took the tickets in
// order, each one by fast-forward from the previous one: the newest commit
// of each ticket descends from the newest commit of the ticket before it,
// and the branch ends at the last one (or at the review commit on top).
func requireFastForward(t *testing.T, env *preflightEnv, heads map[int]string, order []int, reviewed bool) {
	t.Helper()
	require.Len(t, heads, len(order), "the tickets integrated")
	for k := 1; k < len(order); k++ {
		prev, next := heads[order[k-1]], heads[order[k]]
		runGit(t, env.repo.remote, "merge-base", "--is-ancestor", prev, next)
	}
	if len(order) == 0 {
		return
	}
	tip := runBranch
	if reviewed {
		tip += "~1"
	}
	require.Equal(t, heads[order[len(order)-1]], remoteLogOf(t, env, tip, "%H"), "the branch ends at the last ticket")
}

// implementerTickets returns the tickets the Implementer was invoked for, in
// order.
func implementerTickets(rt *fakeRuntime) []int {
	invs := rt.received(driver.RoleImplementer)
	out := make([]int, 0, len(invs))
	for _, inv := range invs {
		out = append(out, inv.Ticket)
	}
	return out
}

// integrate is the subject of the merge of the integration branch into the
// branch of ticket.
func integrate(ticket int) string {
	return fmt.Sprintf("Refs #%d: integra %s en el ticket", ticket, runBranch)
}

// scenario is a Run of the tickets of a Breakdown in parallel. The first
// Attempt of some tickets is held on a channel, and the test releases them in
// order, waiting in between for the Driver to block, so the tickets finish in
// a fixed order without depending on the clock.
type scenario struct {
	name string
	// implementers is concurrency.implementers; 0 leaves it out.
	implementers int
	tickets      string
	// attempts are the Attempts of the Implementer of each ticket, in the
	// implementation and in the integration.
	attempts map[int][]fakeAttempt
	// holds names the channel that holds the first Attempt of a ticket;
	// releases closes them in order.
	holds    map[int]string
	releases []string
	// wantStarted are the tickets the Implementer got, once per invocation,
	// once every ticket that started is blocked, before the first release.
	wantStarted []int
	// wantPeak is the most Attempts that are ever in flight at once.
	wantPeak int
	wantExit driver.RunExit
	// wantCommits are the subjects of the commits of the tickets, and order
	// is the order in which the tickets reached the integration branch.
	wantCommits []string
	order       []int
	// wantAttempts are the Attempts of the Implementer in the
	// implementation and the integration, in order.
	wantAttempts []driver.RunAttempt
	// wantTickets are the tickets the Implementer got, once per invocation.
	wantTickets []int
	// wantShared is shared.go at the top of the integration branch; empty if
	// it is not there.
	wantShared string
}

// run runs the Driver on a new env inside a synctest bubble as sc says and
// returns env and the error of the Run.
func (sc scenario) run(t *testing.T) (*preflightEnv, error) {
	t.Helper()
	env := newPreflightEnv(t)
	env.setConcurrency(t, sc.implementers)
	writeTickets(t, env, sc.tickets)
	holds := map[string]chan struct{}{}
	for ticket, attempts := range sc.attempts {
		attempts = slices.Clone(attempts)
		if name, ok := sc.holds[ticket]; ok {
			holds[name] = make(chan struct{})
			attempts[0] = held(attempts[0], holds[name])
		}
		env.runtime.scriptTicket(ticket, attempts...)
	}
	released := map[string]bool{}
	// A failed check must not leave the Run blocked on a hold.
	defer func() {
		for name, h := range holds {
			if !released[name] {
				close(h)
			}
		}
	}()

	errc := make(chan error, 1)
	go func() { errc <- driver.Run(t.Context(), env.opts) }()
	synctest.Wait()
	require.ElementsMatch(t, sc.wantStarted, implementerTickets(env.runtime), "the tickets that start before the first release")
	for _, name := range sc.releases {
		close(holds[name])
		released[name] = true
		synctest.Wait()
	}
	return env, <-errc
}

// check checks what every scenario records: the Attempts in flight, the
// tickets the Implementer got, the commits of the integration branch and
// that it moved by fast-forward (with the review on top if reviewed), and
// the Run Summary.
func (sc scenario) check(t *testing.T, env *preflightEnv, reviewed bool) {
	t.Helper()
	require.Equal(t, sc.wantPeak, env.runtime.peak(), "never more Attempts in flight than concurrency.implementers")
	// Tickets that start together reach the runtime in any order.
	require.ElementsMatch(t, sc.wantTickets, implementerTickets(env.runtime))

	commits, heads := ticketCommits(t, env)
	require.Equal(t, sc.wantCommits, commits)
	requireFastForward(t, env, heads, sc.order, reviewed)
	require.Equal(t, sc.wantShared, sharedOnBranch(t, env))

	summary := summaryOf(t, env)
	require.Equal(t, []driver.RunExit{sc.wantExit}, summary.Exits)
	var attempts []driver.RunAttempt
	for _, a := range summary.Attempts {
		if a.Stage == driver.StageImplementation || a.Stage == driver.StageIntegration {
			attempts = append(attempts, a)
		}
	}
	require.Equal(t, sc.wantAttempts, attempts, "records the Attempts of each ticket, the integration with its cause")
}

// TestParallel_Scenarios is the table of scenarios of the tickets of a
// Breakdown in parallel that end with the pull request ready, exit code 0.
func TestParallel_Scenarios(t *testing.T) {
	t.Parallel()

	tests := []scenario{
		{
			name:         "two tickets in parallel without conflict",
			implementers: 2,
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			attempts:     map[int][]fakeAttempt{101: {ticketDone("a")}, 102: {ticketDone("b")}},
			holds:        map[int]string{101: "a", 102: "b"},
			releases:     []string{"b", "a"},
			wantStarted:  []int{101, 102},
			wantPeak:     2,
			wantExit:     exit("pr", "pr_ready"),
			wantCommits:  []string{"Refs #101: Ticket a", integrate(101), "Refs #102: Ticket b"},
			order:        []int{102, 101},
			wantAttempts: []driver.RunAttempt{ticketAttempt(102, "ok"), ticketAttempt(101, "ok")},
			wantTickets:  []int{101, 102},
		},
		{
			name:         "conflict resolved",
			implementers: 2,
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			attempts: map[int][]fakeAttempt{
				101: {ticketDoneWith("a", sharedBy("a")), resolves(resolvedShared)},
				102: {ticketDoneWith("b", sharedBy("b"))},
			},
			holds:       map[int]string{101: "a", 102: "b"},
			releases:    []string{"b", "a"},
			wantStarted: []int{101, 102},
			wantPeak:    2,
			wantExit:    exit("pr", "pr_ready"),
			wantCommits: []string{"Refs #101: Ticket a", integrate(101), "Refs #102: Ticket b"},
			order:       []int{102, 101},
			wantAttempts: []driver.RunAttempt{
				ticketAttempt(102, "ok"), ticketAttempt(101, "ok"), integrationAttempt(1, "ok", ""),
			},
			wantTickets: []int{101, 102, 101},
			wantShared:  resolvedShared,
		},
		{
			name:         "conflict resolved with a line ======= that is content",
			implementers: 2,
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			attempts: map[int][]fakeAttempt{
				101: {ticketDoneWith("a", sharedBy("a")), resolves(resolvedSharedWithSplit)},
				102: {ticketDoneWith("b", sharedBy("b"))},
			},
			holds:       map[int]string{101: "a", 102: "b"},
			releases:    []string{"b", "a"},
			wantStarted: []int{101, 102},
			wantPeak:    2,
			wantExit:    exit("pr", "pr_ready"),
			wantCommits: []string{"Refs #101: Ticket a", integrate(101), "Refs #102: Ticket b"},
			order:       []int{102, 101},
			wantAttempts: []driver.RunAttempt{
				ticketAttempt(102, "ok"), ticketAttempt(101, "ok"), integrationAttempt(1, "ok", ""),
			},
			wantTickets: []int{101, 102, 101},
			wantShared:  resolvedSharedWithSplit,
		},
		{
			name:         "a side effect while resolving recreates the merge with its conflicts",
			implementers: 2,
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			attempts: map[int][]fakeAttempt{
				101: {
					ticketDoneWith("a", sharedBy("a")),
					{edits: map[string]string{"shared.go": resolvedShared}, commit: true, report: integrationDone},
					resolves(resolvedShared),
				},
				102: {ticketDoneWith("b", sharedBy("b"))},
			},
			holds:       map[int]string{101: "a", 102: "b"},
			releases:    []string{"b", "a"},
			wantStarted: []int{101, 102},
			wantPeak:    2,
			wantExit:    exit("pr", "pr_ready"),
			wantCommits: []string{"Refs #101: Ticket a", integrate(101), "Refs #102: Ticket b"},
			order:       []int{102, 101},
			wantAttempts: []driver.RunAttempt{
				ticketAttempt(102, "ok"), ticketAttempt(101, "ok"),
				integrationAttempt(1, "failed", "side_effect"), integrationAttempt(2, "ok", ""),
			},
			wantTickets: []int{101, 102, 101, 101},
			wantShared:  resolvedShared,
		},
		{
			name:         "aborting the merge is a side effect that recreates the merge with its conflicts",
			implementers: 2,
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			attempts: map[int][]fakeAttempt{
				101: {
					ticketDoneWith("a", sharedBy("a")),
					{abortMerge: true, edits: map[string]string{"shared.go": resolvedShared}, add: true, report: integrationDone},
					resolves(resolvedShared),
				},
				102: {ticketDoneWith("b", sharedBy("b"))},
			},
			holds:       map[int]string{101: "a", 102: "b"},
			releases:    []string{"b", "a"},
			wantStarted: []int{101, 102},
			wantPeak:    2,
			wantExit:    exit("pr", "pr_ready"),
			wantCommits: []string{"Refs #101: Ticket a", integrate(101), "Refs #102: Ticket b"},
			order:       []int{102, 101},
			wantAttempts: []driver.RunAttempt{
				ticketAttempt(102, "ok"), ticketAttempt(101, "ok"),
				integrationAttempt(1, "failed", "side_effect"), integrationAttempt(2, "ok", ""),
			},
			wantTickets: []int{101, 102, 101, 101},
			wantShared:  resolvedShared,
		},
		{
			name:         "Gate red after the merge and then green",
			implementers: 2,
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			attempts: map[int][]fakeAttempt{
				101: {ticketDoneWith("a", map[string]string{"Makefile": gateRedWithB}), {report: integrationDone}, fixesGate},
				102: {ticketDone("b")},
			},
			holds:       map[int]string{101: "a", 102: "b"},
			releases:    []string{"b", "a"},
			wantStarted: []int{101, 102},
			wantPeak:    2,
			wantExit:    exit("pr", "pr_ready"),
			wantCommits: []string{
				"Refs #101: Ticket a", "Refs #101: corrige el ticket después de integrar " + runBranch, integrate(101), "Refs #102: Ticket b",
			},
			order: []int{102, 101},
			wantAttempts: []driver.RunAttempt{
				ticketAttempt(102, "ok"), ticketAttempt(101, "ok"),
				integrationGateRed(1), integrationAttempt(2, "ok", ""),
			},
			wantTickets: []int{101, 102, 101, 101},
		},
		{
			name:         "conflict resolved with the Gate red and then green",
			implementers: 2,
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			attempts: map[int][]fakeAttempt{
				101: {
					ticketDoneWith("a", map[string]string{"Makefile": gateRedWithB, "shared.go": "package shared // de a\n"}),
					resolves(resolvedShared),
					fixesGate,
				},
				102: {ticketDoneWith("b", sharedBy("b"))},
			},
			holds:       map[int]string{101: "a", 102: "b"},
			releases:    []string{"b", "a"},
			wantStarted: []int{101, 102},
			wantPeak:    2,
			wantExit:    exit("pr", "pr_ready"),
			wantCommits: []string{
				"Refs #101: Ticket a", "Refs #101: corrige el ticket después de integrar " + runBranch, integrate(101), "Refs #102: Ticket b",
			},
			order: []int{102, 101},
			wantAttempts: []driver.RunAttempt{
				ticketAttempt(102, "ok"), ticketAttempt(101, "ok"),
				integrationGateRed(1), integrationAttempt(2, "ok", ""),
			},
			wantTickets: []int{101, 102, 101, 101},
			wantShared:  resolvedShared,
		},
		{
			name:    "the limit of concurrency holds, three by default",
			tickets: ticketsJSON(ticket("a"), ticket("b"), ticket("c"), ticket("d")),
			attempts: map[int][]fakeAttempt{
				101: {ticketDone("a")}, 102: {ticketDone("b")}, 103: {ticketDone("c")}, 104: {ticketDone("d")},
			},
			holds:       map[int]string{101: "a", 102: "b", 103: "c", 104: "d"},
			releases:    []string{"a", "b", "c", "d"},
			wantStarted: []int{101, 102, 103},
			wantPeak:    3,
			wantExit:    exit("pr", "pr_ready"),
			wantCommits: []string{
				"Refs #101: Ticket a", "Refs #102: Ticket b", integrate(102), "Refs #103: Ticket c", integrate(103),
				"Refs #104: Ticket d", integrate(104),
			},
			order: []int{101, 102, 103, 104},
			wantAttempts: []driver.RunAttempt{
				ticketAttempt(101, "ok"), ticketAttempt(102, "ok"), ticketAttempt(103, "ok"), ticketAttempt(104, "ok"),
			},
			wantTickets: []int{101, 102, 103, 104},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env, err := tt.run(t)

				require.NoError(t, err, "exit code 0")
				tt.check(t, env, true)
			})
		})
	}
}

// TestParallel_Stops is the table of scenarios of the tickets of a Breakdown
// in parallel in which a ticket or its integration stops the Run: no ticket
// starts anymore, the ones running finish and are integrated, and the Run
// ends with exit code distinto de cero.
func TestParallel_Stops(t *testing.T) {
	t.Parallel()

	tests := []struct {
		scenario
		wantErr []string
	}{
		{
			scenario: scenario{
				name:         "conflict unresolved in every Attempt",
				implementers: 2,
				tickets:      ticketsJSON(ticket("a"), ticket("b")),
				attempts: map[int][]fakeAttempt{
					101: {
						ticketDoneWith("a", sharedBy("a")),
						// Without git add: the path stays unresolved.
						{edits: map[string]string{"shared.go": resolvedShared}, report: integrationDone},
						// Marked resolved, but with the markers in it.
						resolves(conflictedShared),
					},
					102: {ticketDoneWith("b", sharedBy("b"))},
				},
				holds:       map[int]string{101: "a", 102: "b"},
				releases:    []string{"b", "a"},
				wantStarted: []int{101, 102},
				wantPeak:    2,
				wantExit:    exit("integration", "conflict"),
				wantCommits: []string{"Refs #102: Ticket b"},
				order:       []int{102},
				wantAttempts: []driver.RunAttempt{
					ticketAttempt(102, "ok"), ticketAttempt(101, "ok"),
					integrationAttempt(1, "failed", "conflict"), integrationAttempt(2, "failed", "conflict"),
				},
				wantTickets: []int{101, 102, 101, 101},
				wantShared:  "package shared // de b\n",
			},
			wantErr: []string{"Stage integration, Attempt 2", "se agotaron los 2 Attempts del Implementer", "`conflict`", "shared.go", "ticket-101", "make factory ISSUE=42"},
		},
		{
			scenario: scenario{
				name:         "Gate red after the merge in every Attempt",
				implementers: 2,
				tickets:      ticketsJSON(ticket("a"), ticket("b")),
				attempts: map[int][]fakeAttempt{
					101: {ticketDoneWith("a", map[string]string{"Makefile": gateRedWithB}), {report: integrationDone}, {report: integrationDone}},
					102: {ticketDone("b")},
				},
				holds:       map[int]string{101: "a", 102: "b"},
				releases:    []string{"b", "a"},
				wantStarted: []int{101, 102},
				wantPeak:    2,
				wantExit:    gateExit("integration"),
				wantCommits: []string{"Refs #102: Ticket b"},
				order:       []int{102},
				wantAttempts: []driver.RunAttempt{
					ticketAttempt(102, "ok"), ticketAttempt(101, "ok"), integrationGateRed(1), integrationGateRed(2),
				},
				wantTickets: []int{101, 102, 101, 101},
			},
			wantErr: []string{"Stage integration, Attempt 2", "se agotaron los 2 Attempts del Implementer", "`gate`", "ticket-101"},
		},
		{
			scenario: scenario{
				name:         "Gate exhausted with another ticket running that is still integrated",
				implementers: 2,
				tickets:      ticketsJSON(ticket("a"), ticket("b"), ticket("c")),
				attempts: map[int][]fakeAttempt{
					101: {gateRed, gateRed, gateRed}, 102: {ticketDone("b")}, 103: {ticketDone("c")},
				},
				holds:       map[int]string{101: "a", 102: "b"},
				releases:    []string{"a", "b"},
				wantStarted: []int{101, 102},
				wantPeak:    2,
				wantExit:    gateExit("implementation"),
				wantCommits: []string{"Refs #102: Ticket b"},
				order:       []int{102},
				wantAttempts: []driver.RunAttempt{
					ticketGateRed(101, 1), ticketGateRed(101, 2), ticketGateRed(101, 3), ticketAttempt(102, "ok"),
				},
				wantTickets: []int{101, 101, 101, 102},
			},
			wantErr: []string{"se agotaron los 3 Attempts del Implementer", "ticket-101"},
		},
		{
			scenario: scenario{
				name:         "blocked with another ticket running that is still integrated",
				implementers: 2,
				tickets:      ticketsJSON(ticket("a"), ticket("b"), ticket("c")),
				attempts: map[int][]fakeAttempt{
					101: {ticketDone("a")}, 102: {{report: blockedReport}}, 103: {ticketDone("c")},
				},
				holds:        map[int]string{101: "a", 102: "b"},
				releases:     []string{"b", "a"},
				wantStarted:  []int{101, 102},
				wantPeak:     2,
				wantExit:     exit("implementation", "blocked"),
				wantCommits:  []string{"Refs #101: Ticket a"},
				order:        []int{101},
				wantAttempts: []driver.RunAttempt{ticketAttempt(102, "blocked"), ticketAttempt(101, "ok")},
				wantTickets:  []int{101, 102},
			},
			wantErr: []string{"`blocked`", "ticket-102"},
		},
		{
			// #102 is integrated and #103 takes its place; #101 runs out of
			// the Attempts of its integration while #103 runs, so #104 does
			// not start and #103 is still integrated.
			scenario: scenario{
				name:         "integration exhausted with another ticket running that is still integrated",
				implementers: 2,
				tickets:      ticketsJSON(ticket("a"), ticket("b"), ticket("c"), ticket("d")),
				attempts: map[int][]fakeAttempt{
					101: {ticketDoneWith("a", sharedBy("a")), resolves(conflictedShared), resolves(conflictedShared)},
					102: {ticketDoneWith("b", sharedBy("b"))},
					103: {ticketDone("c")},
					104: {ticketDone("d")},
				},
				holds:       map[int]string{101: "a", 103: "c"},
				releases:    []string{"a", "c"},
				wantStarted: []int{101, 102, 103},
				wantPeak:    2,
				wantExit:    exit("integration", "conflict"),
				wantCommits: []string{"Refs #102: Ticket b", "Refs #103: Ticket c"},
				order:       []int{102, 103},
				wantAttempts: []driver.RunAttempt{
					ticketAttempt(102, "ok"), ticketAttempt(101, "ok"),
					integrationAttempt(1, "failed", "conflict"), integrationAttempt(2, "failed", "conflict"),
					ticketAttempt(103, "ok"),
				},
				wantTickets: []int{101, 102, 103, 101, 101},
				wantShared:  "package shared // de b\n",
			},
			wantErr: []string{"Stage integration, Attempt 2", "`conflict`", "ticket-101"},
		},
		{
			scenario: scenario{
				name:         "blocked in the integration with another ticket running that is still integrated",
				implementers: 2,
				tickets:      ticketsJSON(ticket("a"), ticket("b"), ticket("c"), ticket("d")),
				attempts: map[int][]fakeAttempt{
					101: {ticketDoneWith("a", sharedBy("a")), {report: blockedReport}},
					102: {ticketDoneWith("b", sharedBy("b"))},
					103: {ticketDone("c")},
					104: {ticketDone("d")},
				},
				holds:       map[int]string{101: "a", 103: "c"},
				releases:    []string{"a", "c"},
				wantStarted: []int{101, 102, 103},
				wantPeak:    2,
				wantExit:    exit("integration", "blocked"),
				wantCommits: []string{"Refs #102: Ticket b", "Refs #103: Ticket c"},
				order:       []int{102, 103},
				wantAttempts: []driver.RunAttempt{
					ticketAttempt(102, "ok"), ticketAttempt(101, "ok"), integrationAttempt(1, "blocked", ""), ticketAttempt(103, "ok"),
				},
				wantTickets: []int{101, 102, 103, 101},
				wantShared:  "package shared // de b\n",
			},
			wantErr: []string{"Stage integration, Attempt 1", "`blocked`", "ticket-101"},
		},
		{
			// The Run already stopped for #101 when #102 also stops: the
			// error says both, and the exit is the cause of the first.
			scenario: scenario{
				name:         "every ticket that stops the Run is in the error",
				implementers: 2,
				tickets:      ticketsJSON(ticket("a"), ticket("b"), ticket("c")),
				attempts: map[int][]fakeAttempt{
					101: {gateRed, gateRed, gateRed}, 102: {{report: blockedReport}}, 103: {ticketDone("c")},
				},
				holds:       map[int]string{101: "a", 102: "b"},
				releases:    []string{"a", "b"},
				wantStarted: []int{101, 102},
				wantPeak:    2,
				wantExit:    gateExit("implementation"),
				wantAttempts: []driver.RunAttempt{
					ticketGateRed(101, 1), ticketGateRed(101, 2), ticketGateRed(101, 3), ticketAttempt(102, "blocked"),
				},
				wantTickets: []int{101, 101, 101, 102},
			},
			wantErr: []string{"se agotaron los 3 Attempts del Implementer", "ticket-101", "`blocked`", "ticket-102"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env, err := tt.run(t)

				require.Error(t, err, "exit code distinto de cero")
				for _, msg := range tt.wantErr {
					require.ErrorContains(t, err, msg)
				}
				tt.check(t, env, false)
			})
		})
	}
}

// runBThenA runs the Driver on env inside a synctest bubble, with the first
// Attempt of #101 held on a and the one of #102 held on b, and releases b
// first: #102 is integrated before #101 finishes. It returns the error of
// the Run.
func runBThenA(t *testing.T, env *preflightEnv, a, b chan struct{}) error {
	t.Helper()
	errc := make(chan error, 1)
	go func() { errc <- driver.Run(t.Context(), env.opts) }()
	synctest.Wait()
	close(b)
	synctest.Wait()
	close(a)
	return <-errc
}

func TestParallel_AnOpenQuestionInTheIntegrationIsAskedWithItsStage(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.setConcurrency(t, 2)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
		a, b := make(chan struct{}), make(chan struct{})
		env.runtime.scriptTicket(101,
			held(ticketDoneWith("a", sharedBy("a")), a),
			fakeAttempt{report: openQuestionReport})
		env.runtime.scriptTicket(102, held(ticketDoneWith("b", sharedBy("b")), b))

		err := runBThenA(t, env, a, b)

		require.ErrorContains(t, err, "#101 (needs-info)")
		comments := env.github.commentsOf(101)
		require.Len(t, comments, 1, "comments the question on the sub-issue")
		require.Contains(t, comments[0], "Stage integration, Attempt 1", "the Stage of the Attempt that asked")
		require.Contains(t, comments[0], "¿Qué devuelve Run sin issue?")
		require.Equal(t, []string{"needs-info"}, labelsOf(t, env)[101])
		summary := summaryOf(t, env)
		require.Contains(t, summary.Attempts, integrationAttempt(1, "open_question", ""), "records the Attempt in the integration")
		require.Equal(t, []driver.RunQuestions{question(101)}, summary.Questions)
		commits, _ := ticketCommits(t, env)
		require.Equal(t, []string{"Refs #102: Ticket b"}, commits)
	})
}

func TestBrief_TheFailureConflictCarriesTheFilesAndTheSHAsOfBothSides(t *testing.T) {
	t.Parallel()
	var briefs []string
	var tip, ticketHead string
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.setConcurrency(t, 2)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
		a, b := make(chan struct{}), make(chan struct{})
		env.runtime.scriptTicket(101,
			held(ticketDoneWith("a", sharedBy("a")), a),
			fakeAttempt{edits: map[string]string{"shared.go": resolvedShared}, report: integrationDone},
			resolves(resolvedShared))
		env.runtime.scriptTicket(102, held(ticketDoneWith("b", sharedBy("b")), b))

		require.NoError(t, runBThenA(t, env, a, b))

		for _, inv := range env.runtime.received(driver.RoleImplementer) {
			if inv.Ticket == 101 && strings.Contains(section(t, inv.Brief, "Falla"), "Falla `conflict`") {
				briefs = append(briefs, inv.Brief)
			}
		}
		tip = strings.TrimSpace(runGit(t, env.repo.remote, "log", "-1", "--format=%H", "--grep=^Refs #102: Ticket b", runBranch))
		ticketHead = strings.TrimSpace(runGit(t, env.repo.remote, "log", "-1", "--format=%H", "--grep=^Refs #101: Ticket a", runBranch))
	})

	require.Len(t, briefs, 2, "both Attempts of the integration")
	require.Contains(t, section(t, briefs[0], "Attempt"), "1 de 2", "the Attempts of the integration")
	first := section(t, briefs[0], "Falla")
	require.Contains(t, first, "`shared.go`", "the files in conflict")
	require.Contains(t, first, "`"+runBranch+"`: `"+tip+"`", "the SHA of the integration branch")
	require.Contains(t, first, "`"+workspace.TicketBranch(101)+"`: `"+ticketHead+"`", "the SHA of the branch of the ticket")
	require.Contains(t, first, "Report del Attempt anterior", "the previous Report")
	require.Contains(t, first, "Hace el ticket a.")
	require.Contains(t, first, "git add")
	require.Contains(t, first, "No commitees")

	second := section(t, briefs[1], "Falla")
	require.Contains(t, section(t, briefs[1], "Attempt"), "2 de 2")
	require.Contains(t, second, "Falla `conflict` del Attempt 1")
	require.Contains(t, second, "`shared.go` sigue sin resolver")
	require.Contains(t, second, tip)
	require.Contains(t, second, ticketHead)
	require.Contains(t, second, "Resuelve la integración.", "the Report of the Attempt that failed")
}

func TestBrief_TheFailureGateAfterTheMergeCarriesTheLog(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// taken are the Resumes of earlier invocations whose folders the Run
		// Summary does not know about.
		taken []int
		// wantResume is the Resume of this invocation.
		wantResume int
	}{
		{name: "in the first invocation", wantResume: 0},
		{name: "in a Resume", taken: []int{0}, wantResume: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var brief, log, logPath string
			synctest.Test(t, func(t *testing.T) {
				env := newPreflightEnv(t)
				env.setConcurrency(t, 2)
				writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
				ws := layout(env.repo.dir)
				for _, resume := range tt.taken {
					require.NoError(t, os.MkdirAll(ws.ResumeDir(resume), 0o750))
				}
				a, b := make(chan struct{}), make(chan struct{})
				env.runtime.scriptTicket(101,
					held(ticketDoneWith("a", map[string]string{"Makefile": gateRedWithB}), a),
					fixesGate)
				env.runtime.scriptTicket(102, held(ticketDone("b"), b))

				require.NoError(t, runBThenA(t, env, a, b))

				invs := env.runtime.received(driver.RoleImplementer)
				require.Len(t, invs, 3)
				brief = invs[2].Brief
				mergeGate := attemptOf(driver.StageIntegration, driver.RoleImplementer, 101, 0, tt.wantResume)
				logPath = filepath.Join(ws.GateDir(mergeGate), "factory-gate.log")
				data, err := os.ReadFile(logPath) //nolint:gosec // the test reads the audit the Driver made
				require.NoError(t, err, "keeps the log of the Gate after the merge in the folder of the invocation")
				log = string(data)
			})

			require.Contains(t, log, "check: algo salió mal")
			require.Contains(t, section(t, brief, "Attempt"), "1 de 2")
			failure := section(t, brief, "Falla")
			require.Contains(t, failure, "Falla `gate`")
			require.Contains(t, failure, "`make factory-gate`")
			require.Contains(t, failure, "Log completo: `"+logPath+"`", "points to the log in the folder of the invocation")
			require.Contains(t, failure, "check: algo salió mal", "the end of the log")
			require.Contains(t, failure, "Hace el ticket a.", "the previous Report")
		})
	}
}

func TestBrief_PromptOfTheImplementerExplainsTheFailureConflict(t *testing.T) {
	t.Parallel()

	role := section(t, implementerBrief(t, func(*preflightEnv) {}), "Role")

	require.Contains(t, role, "## Falla `conflict`")
	require.Contains(t, role, "Resolvé cada conflicto editando", "resolves by editing")
	require.Contains(t, role, "`git add <archivo>`")
	require.Contains(t, role, "No commitees")
	_, conflict, _ := strings.Cut(role, "## Falla `conflict`")
	conflict, _, _ = strings.Cut(conflict, "\n## ")
	require.Contains(t, conflict, "es una contradicción: devolvé `open_question`", "does not pick a side on its own")
}
