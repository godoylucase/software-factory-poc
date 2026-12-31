package stats_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/stats"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// report runs the measurement on gh with opts and returns what it prints.
func report(t *testing.T, gh *fakeGitHub, opts stats.Options) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, stats.Report(t.Context(), gh, opts, &out))
	return out.String()
}

func TestReport_Autonomy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// setup adds the Run of issue 10 to gh.
		setup func(gh *fakeGitHub)
		want  []string
	}{
		{
			name:  "a merged PR without Resumes is autonomous",
			setup: func(gh *fakeGitHub) { gh.run(10, summary(day, 0, "pr_ready"), merged(20)) },
			want: []string{
				"Autonomous Runs: 1 de 1 Runs terminados (100%).",
				"Runs en curso: 0. Runs sin datos: 0.",
				"Interventions por tipo: ninguna.",
				"Runs no autónomos: ninguno.",
			},
		},
		{
			name:  "a Resume after a schema is an Intervention",
			setup: func(gh *fakeGitHub) { gh.run(10, summary(day, 1, "schema", "pr_ready"), merged(20)) },
			want: []string{
				"Autonomous Runs: 0 de 1 Runs terminados (0%).",
				"Interventions por tipo:\n- schema: 1\n\n",
				"Runs no autónomos:\n- #10 (PR #20): Resume 1 (schema)\n",
			},
		},
		{
			name: "three open questions with their three Resumes are three Interventions",
			setup: func(gh *fakeGitHub) {
				gh.run(10, summary(day, 3, "open_question", "open_question", "open_question", "pr_ready"), merged(20))
			},
			want: []string{
				"Autonomous Runs: 0 de 1 Runs terminados (0%).",
				"Interventions por tipo:\n- open_question: 3\n\n",
				"- #10 (PR #20): Resume 1 (open_question), Resume 2 (open_question), Resume 3 (open_question)\n",
			},
		},
		{
			name:  "a Resume without an exit before it has an unrecorded cause",
			setup: func(gh *fakeGitHub) { gh.run(10, summary(day, 2, "open_question"), merged(20)) },
			want: []string{
				"Interventions por tipo:\n- causa sin registrar: 1\n- open_question: 1\n\n",
				"- #10 (PR #20): Resume 1 (open_question), Resume 2 (causa sin registrar)\n",
			},
		},
		{
			name:  "a PR closed without merging is not autonomous",
			setup: func(gh *fakeGitHub) { gh.run(10, summary(day, 0, "pr_ready"), closed(20)) },
			want: []string{
				"Autonomous Runs: 0 de 1 Runs terminados (0%).",
				"Interventions por tipo:\n- PR cerrado sin mergear: 1\n\n",
				"- #10 (PR #20): PR cerrado sin mergear\n",
			},
		},
		{
			name: "an issue closed without PR is not autonomous",
			setup: func(gh *fakeGitHub) {
				gh.run(10, summary(day, 0, "blocked"), noPR)
				gh.issues[10] = driver.StateClosed
			},
			want: []string{
				"Autonomous Runs: 0 de 1 Runs terminados (0%).",
				"Interventions por tipo:\n- issue cerrado sin PR: 1\n\n",
				"- #10 (sin PR): issue cerrado sin PR\n",
			},
		},
		{
			name:  "an open PR is in progress",
			setup: func(gh *fakeGitHub) { gh.run(10, summary(day, 1, "gate"), open(20)) },
			want: []string{
				"Autonomous Runs: 0 de 0 Runs terminados (sin porcentaje: ningún Run terminó).",
				"Runs en curso: 1. Runs sin datos: 0.",
				"Interventions por tipo: ninguna.",
				"Runs no autónomos: ninguno.",
			},
		},
		{
			name:  "an open issue without PR is in progress",
			setup: func(gh *fakeGitHub) { gh.run(10, summary(day, 0, "open_question"), noPR) },
			want:  []string{"Runs en curso: 1. Runs sin datos: 0."},
		},
		{
			name:  "a Run Summary without exits and a merged PR has no data",
			setup: func(gh *fakeGitHub) { gh.run(10, summary(day, 0), merged(20)) },
			want: []string{
				"Autonomous Runs: 0 de 0 Runs terminados (sin porcentaje: ningún Run terminó).",
				"Runs en curso: 0. Runs sin datos: 1.",
				"Avisos:\n- #10 sin datos: el Run Summary no registra ninguna salida aunque su PR #20 está mergeado\n",
			},
		},
		{
			name: "an unreadable Run Summary has no data",
			setup: func(gh *fakeGitHub) {
				gh.runBody(10, driver.SummaryMarker+"\n## Run Summary\n\nsin JSON\n", merged(20))
			},
			want: []string{
				"Runs en curso: 0. Runs sin datos: 1.",
				"- #10 sin datos: el Run Summary es ilegible (no tiene el bloque JSON)\n",
			},
		},
		{
			name: "the commits of the Driver on the PR branch are not Interventions",
			setup: func(gh *fakeGitHub) {
				gh.run(10, summary(day, 0, "pr_ready"), merged(20))
				gh.commits[20] = []stats.Commit{driverCommit("aaaaaaa111", 10), driverCommit("bbbbbbb222", 10)}
			},
			want: []string{"Autonomous Runs: 1 de 1 Runs terminados (100%).", "Interventions por tipo: ninguna."},
		},
		{
			name: "a commit without Factory-Run on the PR branch is an Intervention",
			setup: func(gh *fakeGitHub) {
				gh.run(10, summary(day, 0, "pr_ready"), merged(20))
				gh.commits[20] = []stats.Commit{
					driverCommit("aaaaaaa111", 10),
					ownCommit("ccccccc333", "fix: lo arreglé a mano\n\nSigned-off-by: alguien"),
				}
			},
			want: []string{
				"Autonomous Runs: 0 de 1 Runs terminados (0%).",
				"Interventions por tipo:\n- commit propio: 1\n\n",
				"Runs no autónomos:\n- #10 (PR #20): commit propio ccccccc\n",
			},
		},
		{
			name: "Factory-Run in the subject is not the trailer",
			setup: func(gh *fakeGitHub) {
				gh.run(10, summary(day, 0, "pr_ready"), merged(20))
				gh.commits[20] = []stats.Commit{ownCommit("ddddddd444", driver.TrailerRun+": 10")}
			},
			want: []string{"- #10 (PR #20): commit propio ddddddd\n"},
		},
		{
			name: "the own commits of a PR closed without merging are Interventions too",
			setup: func(gh *fakeGitHub) {
				gh.run(10, summary(day, 1, "gate", "pr_ready"), closed(20))
				gh.commits[20] = []stats.Commit{ownCommit("ccccccc333", "a mano")}
			},
			want: []string{"- #10 (PR #20): Resume 1 (gate), commit propio ccccccc, PR cerrado sin mergear\n"},
		},
		{
			name: "the commits of a PR that cannot be read leave the Run without data",
			setup: func(gh *fakeGitHub) {
				gh.run(10, summary(day, 0, "pr_ready"), merged(20))
				gh.commitErrs[20] = errGitHubDown
			},
			want: []string{
				"Runs en curso: 0. Runs sin datos: 1.",
				"- #10 sin datos: no se pudieron leer los commits de su PR #20 (gh: no hay conexión)\n",
			},
		},
		{
			name: "a PR that cannot be read has no data",
			setup: func(gh *fakeGitHub) {
				gh.run(10, summary(day, 0, "pr_ready"), noPR)
				gh.prErrs[workspace.RunBranch(10)] = errGitHubDown
			},
			want: []string{
				"Runs en curso: 0. Runs sin datos: 1.",
				"- #10 sin datos: no se pudo leer su PR (gh: no hay conexión)\n",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gh := newFakeGitHub(t)
			tt.setup(gh)

			out := report(t, gh, stats.Options{})

			for _, w := range tt.want {
				require.Contains(t, out, w)
			}
		})
	}
}

// timedExit is an exit with cause of a start at started that exited at
// exited.
func timedExit(cause driver.ExitCause, started, exited time.Time) driver.RunExit {
	return driver.RunExit{Stage: driver.StageImplementation, Cause: cause, StartedAt: &started, ExitedAt: &exited}
}

func TestReport_TheWaitForTheHumanEngineer(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	at := func(minutes int) time.Time { return day.Add(time.Duration(minutes) * time.Minute) }
	// Two starts: the first one exits at 10 with an open question, and the
	// HumanEngineer answers and resumes at 130.
	twoStarts := summary(day, 1)
	twoStarts.Exits = []driver.RunExit{timedExit("open_question", at(0), at(10)), timedExit("pr_ready", at(130), at(140))}
	gh.run(10, twoStarts, merged(20))
	// One start: nothing to wait for.
	oneStart := summary(day, 0)
	oneStart.Exits = []driver.RunExit{timedExit("pr_ready", at(0), at(30))}
	gh.run(11, oneStart, merged(21))
	// A Run Summary of a previous Driver, without the times.
	gh.run(12, summary(day, 1, "gate", "pr_ready"), merged(22))
	// A Run in progress is not finished.
	inProgress := summary(day, 1)
	inProgress.Exits = []driver.RunExit{timedExit("gate", at(0), at(10)), timedExit("gate", at(70), at(80))}
	gh.run(13, inProgress, open(23))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Espera al HumanEngineer: 2h0m0s en total, de 2 Runs terminados con la espera conocida.\n"+
		"- #10: 2h0m0s\n"+
		"- #11: 0s\n"+
		"- #12: desconocida, su Run Summary no registra la hora de cada arranque y de cada salida\n\n")
	require.NotContains(t, out, "#13: ")
}

func TestReport_TheWaitOfAStartWithoutExitIsUnknown(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	// Two Resumes but two exits: one start ended without recording its exit.
	s := summary(day, 2)
	s.Exits = []driver.RunExit{timedExit("gate", day, day), timedExit("pr_ready", day.Add(time.Hour), day.Add(time.Hour))}
	gh.run(10, s, merged(20))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Espera al HumanEngineer: 0s en total, de 0 Runs terminados con la espera conocida.\n"+
		"- #10: desconocida, algún arranque no registró su salida (2 salidas para 3 arranques)\n")
}

func TestReport_TheWaitWithoutFinishedRuns(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(10, summary(day, 0, "gate"), open(20))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Espera al HumanEngineer: ningún Run terminó.\n\n")
}

// withDecisions is s with n Autonomous Decisions recorded.
func withDecisions(s driver.RunSummary, n int) driver.RunSummary {
	s.Decisions = []driver.RunDecision{}
	for range n {
		s.Decisions = append(s.Decisions, driver.RunDecision{RecordedDecision: driver.RecordedDecision{
			Ticket: 1, Origin: driver.StageImplementation,
			AutonomousDecision: driver.AutonomousDecision{Decision: "d", Chosen: "c", Discarded: "x", Reason: "r"},
		}})
	}
	return s
}

func TestReport_TheAutonomousDecisionsOfEachFinishedRun(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(10, withDecisions(summary(day, 0, "pr_ready"), 2), merged(20))
	gh.run(11, withDecisions(summary(day, 0, "pr_ready"), 0), merged(21))
	// A Run Summary of a previous Driver, without the decisions.
	gh.runBody(12, oldSummary(), merged(22))
	// A Run in progress is not finished.
	gh.run(13, withDecisions(summary(day, 0, "gate"), 1), open(23))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Autonomous Decisions por Run terminado:\n"+
		"- #10: 2\n"+
		"- #11: 0\n"+
		"- #12: desconocida, su Run Summary no las registra\n\n")
	require.NotContains(t, out, "#13: ")
}

func TestReport_TheAutonomousDecisionsWithoutFinishedRuns(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(10, withDecisions(summary(day, 0, "gate"), 1), open(20))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Autonomous Decisions por Run terminado: ningún Run terminó.\n\n")
}

func TestReport_ThePercentageOnlyCountsTheFinishedRuns(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summary(day, 0, "pr_ready"), merged(21))
	gh.run(2, summary(day, 0, "pr_ready"), merged(22))
	gh.run(3, summary(day, 1, "gate", "pr_ready"), merged(23))
	gh.run(4, summary(day, 0, "gate"), open(24))
	gh.runBody(5, "ilegible "+driver.SummaryMarker, noPR)
	gh.run(6, summary(day, 0), closed(26))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Autonomous Runs: 2 de 3 Runs terminados (67%).\nRuns en curso: 1. Runs sin datos: 2.\n")
}

func TestReport_KeepsTheFirstRunSummaryOfAnIssue(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summary(day, 0, "pr_ready"), merged(21))
	gh.comments = append(gh.comments, stats.Comment{Issue: 1, Body: gh.comment(summary(day, 1, "gate", "pr_ready"))})

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Autonomous Runs: 1 de 1 Runs terminados (100%).")
}

func TestReport_ListsTheRunsInOrderOfIssue(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(30, summary(day, 0, "pr_ready"), closed(31))
	gh.run(7, summary(day, 0, "pr_ready"), closed(8))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Runs no autónomos:\n- #7 (PR #8): PR cerrado sin mergear\n- #30 (PR #31): PR cerrado sin mergear\n")
}

func TestReport_OnlyReadsTheCommentsWithTheMarker(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.comments = append(gh.comments, stats.Comment{Issue: 3, Body: "un comentario cualquiera"})

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Autonomous Runs: 0 de 0 Runs terminados (sin porcentaje: ningún Run terminó).\nRuns en curso: 0. Runs sin datos: 0.\n")
	require.NotContains(t, out, "Avisos")
}

func TestReport_SinceLeavesOutTheRunsThatStartedBefore(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summary(time.Date(2026, 12, 7, 23, 59, 59, 0, time.UTC), 0, "pr_ready"), closed(21))
	gh.run(2, summary(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), 0, "pr_ready"), merged(22))
	gh.run(3, summary(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC), 1, "schema", "pr_ready"), merged(23))

	out := report(t, gh, stats.Options{Since: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)})

	require.Contains(t, out, "Autonomous Runs: 1 de 2 Runs terminados (50%).")
	require.NotContains(t, out, "#1 ")
}

func TestReport_SinceKeepsAnUnreadableRunSummaryAsWithoutData(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summary(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), 0, "pr_ready"), merged(21))
	gh.runBody(2, driver.SummaryMarker+"\n## Run Summary\n\nsin JSON\n", merged(22))

	out := report(t, gh, stats.Options{Since: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)})

	require.Contains(t, out, "Autonomous Runs: 0 de 0 Runs terminados (sin porcentaje: ningún Run terminó).\nRuns en curso: 0. Runs sin datos: 1.\n")
	require.Contains(t, out, "- #2 sin datos: el Run Summary es ilegible (no tiene el bloque JSON)\n")
	require.NotContains(t, out, "#1 ")
}

const costHeader = "Costo por PR mergeado, en tokens:\n" +
	"| Runtime | Modelo | PRs mergeados | Nuevos | Escritura de cache | Lectura de cache | Salida |\n" +
	"| --- | --- | --- | --- | --- | --- | --- |\n"

func TestReport_CostAddsUpEveryRunAndDividesByTheMergedPRs(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summaryWithTokens(
		tokens("implementer", "claude", "opus", new(100), new(10), new(1000), new(50)),
		tokens("reviewer", "claude", "opus", new(20), new(2), new(200), new(10)),
	), merged(21))
	gh.run(2, summaryWithTokens(tokens("implementer", "claude", "opus", new(300), new(30), new(3000), new(60))), closed(22))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, costHeader+"| claude | opus | 1 | 420 | 42 | 4200 | 120 |\n\n")
}

func TestReport_CostCountsTheRunsInProgress(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summaryWithTokens(tokens("implementer", "claude", "opus", new(100), new(10), new(1000), new(50))), merged(21))
	gh.run(2, summaryWithTokens(tokens("implementer", "claude", "opus", new(100), new(10), new(1000), new(50))), merged(22))
	gh.run(3, summaryWithTokens(tokens("implementer", "claude", "opus", new(101), new(11), new(1001), new(51))), open(23))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, costHeader+"| claude | opus | 2 | 151 | 16 | 1501 | 76 |\n\n")
}

func TestReport_CostGoesByRuntimeAndModel(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summaryWithTokens(
		tokens("implementer", "claude", "opus", new(100), new(10), new(1000), new(50)),
		tokens("reviewer", "claude", "sonnet", new(20), new(2), new(200), new(10)),
	), merged(21))
	gh.run(2, summaryWithTokens(tokens("implementer", "codex", "gpt", new(7), new(0), new(0), new(3))), closed(22))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, costHeader+
		"| claude | opus | 1 | 100 | 10 | 1000 | 50 |\n"+
		"| claude | sonnet | 1 | 20 | 2 | 200 | 10 |\n"+
		"| codex | gpt | 0 | sin PR mergeado | sin PR mergeado | sin PR mergeado | sin PR mergeado |\n\n")
}

func TestReport_ARunWithIncompleteTokensIsLeftOutOfTheCost(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summaryWithTokens(tokens("implementer", "claude", "opus", new(100), new(10), new(1000), new(50))), merged(21))
	gh.run(2, summaryWithTokens(
		tokens("implementer", "claude", "opus", new(100), new(10), new(1000), new(50)),
		tokens("reviewer", "claude", "opus", new(9), nil, nil, new(9)),
	), merged(22))
	gh.runBody(3, oldSummary(), merged(23))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Autonomous Runs: 3 de 3 Runs terminados (100%).")
	require.Contains(t, out, costHeader+"| claude | opus | 1 | 100 | 10 | 1000 | 50 |\n\n")
	require.Contains(t, out, "Avisos:\n"+
		"- 2 Runs fuera del costo:\n"+
		"  - #2: tiene tokens en null (reviewer, claude, opus)\n"+
		"  - #3: su Run Summary es de antes de que se separara el cache\n")
}

func TestReport_ARunWhosePRCannotBeReadStillAddsItsTokens(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summaryWithTokens(tokens("implementer", "claude", "opus", new(100), new(10), new(1000), new(50))), merged(21))
	gh.run(2, summaryWithTokens(tokens("implementer", "claude", "opus", new(300), new(30), new(3000), new(60))), noPR)
	gh.prErrs[workspace.RunBranch(2)] = errGitHubDown

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, costHeader+"| claude | opus | 1 | 400 | 40 | 4000 | 110 |\n\n")
	require.Contains(t, out, "Avisos:\n- #2 sin datos: no se pudo leer su PR (gh: no hay conexión)\n")
	require.NotContains(t, out, "fuera del costo")
}

func TestReport_PrintsTheWarningsInOrder(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summary(day, 0, "pr_ready"), merged(21))
	gh.commits[21] = []stats.Commit{{
		SHA:     "1234567890abcdef1234567890abcdef12345678",
		Parents: []string{"abcdef1234567890abcdef1234567890abcdef12", "fedcba0987654321fedcba0987654321fedcba09"},
		Message: "Merge branch 'main' into " + workspace.RunBranch(1),
	}}
	gh.run(2, summaryWithTokens(tokens("implementer", "claude", "opus", new(1), nil, nil, new(1))), merged(22))
	gh.runBody(3, driver.SummaryMarker+"\n## Run Summary\n\nsin JSON\n", merged(23))

	out := report(t, gh, stats.Options{Dir: t.TempDir()})

	require.Regexp(t, `(?s)Avisos:\n`+
		`- #3 sin datos: [^\n]*\n`+
		`- 1 Run fuera del costo:\n  - #2: [^\n]*\n`+
		`- #1: el merge 1234567 de su PR #21 queda sin verificar [^\n]*\n$`, out)
}

func TestReport_CostWithoutTokens(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summary(day, 0, "pr_ready"), merged(21))

	out := report(t, gh, stats.Options{})

	require.Contains(t, out, "Costo por PR mergeado: ningún Run registra tokens.\n\n")
}

func TestReport_PrintsTheCostAfterTheInterventionsAndBeforeTheRunsThatAreNotAutonomous(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(1, summaryWithTokens(tokens("implementer", "claude", "opus", new(1), new(1), new(1), new(1))), merged(21))

	out := report(t, gh, stats.Options{})

	require.Regexp(t, `(?s)Interventions por tipo.*Costo por PR mergeado.*Runs no autónomos`, out)
}

func TestReport_FailsIfItCannotListTheComments(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.commentsErr = errGitHubDown
	var out bytes.Buffer

	err := stats.Report(t.Context(), gh, stats.Options{}, &out)

	require.ErrorIs(t, err, errGitHubDown)
	require.ErrorContains(t, err, "no se pudieron listar los comentarios del repo")
}
