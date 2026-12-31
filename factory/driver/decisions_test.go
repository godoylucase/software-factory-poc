package driver_test

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// decision is an Autonomous Decision of a Report of the Implementer.
type decision struct {
	Decision  string `json:"decision"`
	Chosen    string `json:"chosen"`
	Discarded string `json:"discarded"`
	Reason    string `json:"reason"`
}

// decisionNamed is a decision whose four data start with name, so a test finds it in
// the pull request.
func decisionNamed(name string) decision {
	return decision{Decision: name + " qué", Chosen: name + " elegido", Discarded: name + " descartado", Reason: name + " porque"}
}

// trickyText is an Autonomous Decision whose text carries quotes, colons,
// line breaks and the end of an HTML comment.
var trickyText = decision{
	Decision:  `qué devuelve "Run" sin issue: ¿un error?`,
	Chosen:    "un error  -->  ErrNoIssue",
	Discarded: "devolver cero\ny seguir",
	Reason:    `el spec dice: "frena" <!-- nota -->`,
}

// doneWith is a done Report of the Implementer with summary and decisions.
func doneWith(t *testing.T, summary string, decisions ...decision) string {
	t.Helper()
	if decisions == nil {
		decisions = []decision{}
	}
	raw, err := json.Marshal(map[string]any{
		"status": "done", "summary": summary, "behavior_changes": []any{},
		"autonomous_decisions": decisions, "open_questions": []any{},
	})
	require.NoError(t, err)
	return string(raw)
}

// decisionsHeading heads the section of the Autonomous Decisions of the pull
// request.
const decisionsHeading = "## Decisiones tomadas sin preguntar" //nolint:misspell // «Decisiones» es español, como el cuerpo del PR

// correctionHeading heads the decisions of the correction of the review.
const correctionHeading = "### Al corregir el review"

// prDecisions returns the section of the Autonomous Decisions of the pull
// request of the Run, which goes right after the Summary.
func prDecisions(t *testing.T, env *preflightEnv) string {
	t.Helper()
	body := runPullRequest(t, env).Body
	summary := strings.Index(body, "## Summary")
	decisions := strings.Index(body, decisionsHeading)
	evidence := strings.Index(body, "## Evidence")
	require.GreaterOrEqual(t, summary, 0, body)
	require.Less(t, summary, decisions, "after the Summary:\n%s", body)
	require.Less(t, decisions, evidence, "before the Evidence:\n%s", body)
	return body[decisions:evidence]
}

// requireDecision checks that section lists d once, with prefix (its ticket
// and its origin) and its four data as they were written, except the line
// breaks.
func requireDecision(t *testing.T, section, prefix string, d decision) {
	t.Helper()
	flat := func(s string) string { return strings.ReplaceAll(s, "\n", " ") }
	entry := prefix + ": " + flat(d.Decision) + "\n" +
		"  - Elegido: " + flat(d.Chosen) + "\n" +
		"  - Descartado: " + flat(d.Discarded) + "\n" +
		"  - Por qué: " + flat(d.Reason) + "\n"
	require.Equal(t, 1, strings.Count(section, entry), "once:\n%s\nin:\n%s", entry, section)
}

func TestDecisions_TheImplementationAndTheCorrectionReachThePullRequestApart(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	fix := decisionNamed("corrección")
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: featureEdits, report: doneWith(t, "Agrega feature.go.", trickyText)},
		fakeAttempt{edits: fixEdits, report: fixedWith(t, bothCorrected, fix)})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	section := prDecisions(t, env)
	implementation, correction, ok := strings.Cut(section, correctionHeading)
	require.True(t, ok, section)
	requireDecision(t, implementation, "- **#42**, en la implementación", trickyText)
	require.NotContains(t, implementation, fix.Decision)
	require.Contains(t, correction, "no lo vio ningún **Reviewer**")
	requireDecision(t, correction, "- **#42**", fix)
	require.NotContains(t, correction, trickyText.Reason)

	require.Equal(t, "1", implementationLog(t, env, "%(trailers:key=Autonomous-Decision-Count,valueonly)"))
	require.Equal(t, "1", remoteLog(t, env, "%(trailers:key=Autonomous-Decision-Count,valueonly)"))
}

// runDecision is d as the Run Summary records it: from origin, on ticket, in
// the Resume resume, with its four data as the Run Ledger keeps them.
func runDecision(resume, ticket int, origin driver.Stage, d decision) driver.RunDecision {
	flat := func(s string) string { return strings.ReplaceAll(s, "\n", " ") }
	return driver.RunDecision{Resume: resume, RecordedDecision: driver.RecordedDecision{
		Ticket: ticket, Origin: origin,
		AutonomousDecision: driver.AutonomousDecision{
			Decision: flat(d.Decision), Chosen: flat(d.Chosen), Discarded: flat(d.Discarded), Reason: flat(d.Reason),
		},
	}}
}

func TestDecisions_TheRunSummaryCarriesThemWithTheirOriginTheirTicketAndTheirResume(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	fix := decisionNamed("corrección")
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: featureEdits, report: doneWith(t, "Agrega feature.go.", trickyText)},
		fakeAttempt{edits: fixEdits, report: fixedWith(t, bothCorrected, fix)})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Equal(t, []driver.RunDecision{
		runDecision(0, issueNumber, driver.StageImplementation, trickyText),
		runDecision(0, issueNumber, driver.StageReview, fix),
	}, summaryOf(t, env).Decisions)
	requireInOrder(t, runSummaries(env)[0], "### Autonomous Decisions",
		"- #42, Resume 0, en la implementación: **"+trickyText.Decision+"** Elegido: "+trickyText.Chosen+
			". Descartado: devolver cero y seguir. Por qué: "+trickyText.Reason+".",
		"- #42, Resume 0, al corregir el review: **corrección qué** Elegido: corrección elegido. "+
			"Descartado: corrección descartado. Por qué: corrección porque.",
		"<details>")
}

func TestDecisions_WithoutDecisionsTheRunSummarySaysNinguna(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Equal(t, []driver.RunDecision{}, summaryOf(t, env).Decisions, "none, not unknown")
	require.Contains(t, runSummaries(env)[0], "### Autonomous Decisions\n\nNinguna.\n\n")
}

func TestDecisions_WithoutDecisionsThePullRequestSaysNinguna(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Equal(t, decisionsHeading+"\n\nNinguna.", strings.TrimSpace(prDecisions(t, env)))
	require.Equal(t, "0", implementationLog(t, env, "%(trailers:key=Autonomous-Decision-Count,valueonly)"),
		"the commit of the Implementer carries the record, empty")
}

func TestDecisions_OnlyTheAcceptedReportIsRecordedOnce(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	dropped, kept := decisionNamed("descartada"), decisionNamed("repetida")
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: gateRedEdits, report: doneWith(t, "Agrega feature.go con su test.", dropped, kept)},
		fakeAttempt{removals: []string{"fail-test-integration"}, report: doneWith(t, "Arregla el Gate.", kept)})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	section := prDecisions(t, env)
	requireDecision(t, section, "- **#42**, en la implementación", kept)
	require.NotContains(t, section, dropped.Decision, "the failed Attempt is not recorded")
	require.Equal(t, []driver.RunDecision{runDecision(0, issueNumber, driver.StageImplementation, kept)}, summaryOf(t, env).Decisions,
		"the Run Summary records only the accepted Report, once")
}

func TestDecisions_AResumeKeepsTheRecordedDecisions(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	recorded := decisionNamed("registrada")
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneWith(t, "Agrega feature.go.", recorded)})
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterBlocked})
	require.Error(t, driver.Run(t.Context(), env.opts))
	freshRuntime(env)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	requireDecision(t, prDecisions(t, env), "- **#42**, en la implementación", recorded)
	require.Equal(t, []driver.RunDecision{runDecision(0, issueNumber, driver.StageImplementation, recorded)}, summaryOf(t, env).Decisions,
		"the Resume keeps the decision of the first start, without repeating it")
}

func TestDecisions_TheRunSummaryRecordsTheResumeOfEachDecision(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	first, fix := decisionNamed("primera"), decisionNamed("corrección")
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneWith(t, "Agrega feature.go.", first)})
	env.runtime.script(driver.RoleReviewer, reviewerBlocked)
	require.Error(t, driver.Run(t.Context(), env.opts))
	freshRuntime(env)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: fixedWith(t, bothCorrected, fix)})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Equal(t, []driver.RunDecision{
		runDecision(0, issueNumber, driver.StageImplementation, first),
		runDecision(1, issueNumber, driver.StageReview, fix),
	}, summaryOf(t, env).Decisions)
}

func TestDecisions_CommitsOfAPreviousDriverAreSaidInsteadOfNinguna(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterBlocked})
	require.Error(t, driver.Run(t.Context(), env.opts))
	runGit(t, env.repo.dir, "fetch", "--quiet", "origin")
	runGit(t, env.repo.dir, "checkout", "--quiet", "--detach", "origin/"+runBranch)
	env.repo.commitFile(t, "old.txt", "x", "Refs #42: de un Driver anterior\n\nFactory-Run: 42")
	runGit(t, env.repo.dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+runBranch)
	runGit(t, env.repo.dir, "checkout", "--quiet", "main")
	freshRuntime(env)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	section := prDecisions(t, env)
	require.Contains(t, section, "**Driver** anterior")
	require.NotContains(t, section, "Ninguna")
}

// TestDecisions_TheIntegration covers the two cases of the integration: an
// accepted Report that leaves nothing to commit after the merge, and a
// resolved merge, already committed, whose Gate is red.
func TestDecisions_TheIntegration(t *testing.T) {
	t.Parallel()
	dropped, kept, ofB := decisionNamed("descartada"), decisionNamed("repetida"), decisionNamed("de b")
	tests := []struct {
		name string
		a    func(t *testing.T) []fakeAttempt
		// want are the decisions of the integration of #101 in the pull
		// request; unwanted, the ones that must not be there.
		want     []decision
		unwanted []decision
	}{
		{
			name: "conflict resolved without changes after the merge",
			a: func(t *testing.T) []fakeAttempt {
				t.Helper()
				return []fakeAttempt{
					ticketDoneWith("a", sharedBy("a")),
					{edits: map[string]string{"shared.go": resolvedShared}, add: true, report: doneWith(t, "Resuelve.", kept)},
				}
			},
			want: []decision{kept},
		},
		{
			name: "conflict resolved with the Gate red and then green",
			a: func(t *testing.T) []fakeAttempt {
				t.Helper()
				return []fakeAttempt{
					ticketDoneWith("a", map[string]string{"Makefile": gateRedWithB, "shared.go": "package shared // de a\n"}),
					{edits: map[string]string{"shared.go": resolvedShared}, add: true, report: doneWith(t, "Resuelve.", dropped, kept)},
					{edits: map[string]string{"Makefile": scriptedMakefile}, report: doneWith(t, "Arregla el Gate.", kept)},
				}
			},
			want:     []decision{kept},
			unwanted: []decision{dropped},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := ticketDoneWith("b", sharedBy("b"))
				b.report = doneWith(t, "Hace el ticket b.", ofB)
				sc := scenario{
					implementers: 2,
					tickets:      ticketsJSON(ticket("a"), ticket("b")),
					attempts:     map[int][]fakeAttempt{101: tt.a(t), 102: {b}},
					holds:        map[int]string{101: "a", 102: "b"},
					releases:     []string{"b", "a"},
					wantStarted:  []int{101, 102},
				}
				env, err := sc.run(t)
				require.NoError(t, err)

				section := prDecisions(t, env)
				requireDecision(t, section, "- **#102**, en la implementación", ofB)
				for _, d := range tt.want {
					requireDecision(t, section, "- **#101**, en la integración", d)
				}
				for _, d := range tt.unwanted {
					require.NotContains(t, section, d.Decision)
				}

				recorded := summaryOf(t, env).Decisions
				require.Contains(t, recorded, runDecision(0, 102, driver.StageImplementation, ofB))
				for _, d := range tt.want {
					require.Contains(t, recorded, runDecision(0, 101, driver.StageIntegration, d))
				}
				for _, d := range tt.unwanted {
					require.NotContains(t, recorded, runDecision(0, 101, driver.StageIntegration, d))
				}
				require.Len(t, recorded, 1+len(tt.want), "each decision once")
			})
		})
	}
}

// TestDecisions_ATicketThatStopsInTheIntegrationIsRecordedByTheResumeOnly is
// a ticket whose decisions never reach the branch of the Run, because its
// integration stops the Run: the Resume implements it again, and the Run
// Summary ends with the same decisions as the pull request.
func TestDecisions_ATicketThatStopsInTheIntegrationIsRecordedByTheResumeOnly(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lost, again, ofB := decisionNamed("perdida"), decisionNamed("de nuevo"), decisionNamed("de b")
		a := ticketDoneWith("a", sharedBy("a"))
		a.report = doneWith(t, "Hace el ticket a.", lost)
		b := ticketDoneWith("b", sharedBy("b"))
		b.report = doneWith(t, "Hace el ticket b.", ofB)
		sc := scenario{
			implementers: 2,
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			attempts:     map[int][]fakeAttempt{101: {a, {report: blockedReport}}, 102: {b}},
			holds:        map[int]string{101: "a", 102: "b"},
			releases:     []string{"b", "a"},
			wantStarted:  []int{101, 102},
		}
		env, err := sc.run(t)
		require.Error(t, err, "the integration of #101 stops the Run")
		require.Equal(t, []driver.RunDecision{runDecision(0, 102, driver.StageImplementation, ofB)}, summaryOf(t, env).Decisions,
			"the decision of #101 never reached the branch of the Run")
		rt := freshRuntime(env)
		redo := ticketDone("a")
		redo.report = doneWith(t, "Hace el ticket a otra vez.", again)
		rt.scriptTicket(101, redo)

		require.NoError(t, driver.Run(t.Context(), env.opts))

		section := prDecisions(t, env)
		requireDecision(t, section, "- **#101**, en la implementación", again)
		require.NotContains(t, section, lost.Decision)
		require.Equal(t, []driver.RunDecision{
			runDecision(0, 102, driver.StageImplementation, ofB),
			runDecision(1, 101, driver.StageImplementation, again),
		}, summaryOf(t, env).Decisions, "the same decisions as the pull request")
	})
}

func TestBrief_PromptOfTheImplementerAsksForTheAutonomousDecisions(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	require.NoError(t, driver.Run(t.Context(), env.opts))

	inv := env.runtime.received(driver.RoleImplementer)[0]
	role := section(t, inv.Brief, "Role")

	require.Contains(t, role, "`autonomous_decisions`")
	require.Contains(t, role, "**Autonomous Decision**")
	for _, data := range []string{"`decision`", "`chosen`", "`discarded`", "`reason`"} {
		require.Contains(t, role, data, "names the data %s", data)
	}
	require.Contains(t, role, "también va en `behavior_changes`", "what the user notices also goes in behavior_changes")
	require.Contains(t, string(inv.Schema), "autonomous_decisions")
}

func TestBrief_PromptOfThePRWriterDoesNotRepeatTheDecisions(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	require.NoError(t, driver.Run(t.Context(), env.opts))

	role := section(t, env.runtime.received(driver.RolePRWriter)[0].Brief, "Role")

	require.Contains(t, role, "«"+strings.TrimPrefix(decisionsHeading, "## ")+"»")
	require.Contains(t, role, "no la repitas ni la resumas")
}
