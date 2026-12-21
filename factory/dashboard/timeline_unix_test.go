//go:build unix && !aix && !solaris

package dashboard_test

import (
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// began is the line of the log that starts an Attempt.
func began(stage, role string, ticket, attempt, resume int) line {
	return info("empieza el Attempt", "stage", stage, "role", role, "ticket", ticket, "attempt", attempt, "resume", resume)
}

// ended is the line of the log that ends an Attempt, with its cause if it
// failed.
func ended(stage, role string, ticket, attempt, resume int, outcome, cause string) line {
	args := []any{"stage", stage, "role", role, "ticket", ticket, "attempt", attempt, "resume", resume, "outcome", outcome}
	if cause != "" {
		args = append(args, "cause", cause)
	}
	return info("termina el Attempt", args...)
}

// runSummary is the comment of the Run Summary of issue 42 with json as its
// embedded JSON.
func runSummary(json string) string {
	return "<!-- factory:run-summary -->\n## Run Summary\n\nel bloque legible\n\n```json\n" + json + "\n```\n"
}

// timeline is what the detail page shows in the timeline, in order: one
// string per Attempt and per Operation, with its Resume and its cells, and
// one per pass between agents, with its Resume and its arrow. The tokens are
// the exact ones, count by count.
func timeline(t *testing.T, body string) []string {
	t.Helper()
	rows := regexp.MustCompile(`(?s)<tr class="(attempt|handoff|operation)" data-resume="(\d+)">(.*?)</tr>`)
	cell := regexp.MustCompile(`(?s)<td([^>]*)>(.*?)</td>`)
	exact := regexp.MustCompile(` data-exact="([^"]*)"`)
	summary := regexp.MustCompile(`(?s)<summary>(.*?)</summary>`)
	tags := regexp.MustCompile(`<[^>]+>`)
	text := func(s string) string { return strings.TrimSpace(html.UnescapeString(tags.ReplaceAllString(s, ""))) }
	matches := rows.FindAllStringSubmatch(body, -1)
	got := make([]string, 0, len(matches))
	for _, m := range matches {
		parts := []string{m[2]}
		if m[1] == "handoff" {
			s := summary.FindStringSubmatch(m[3])
			require.NotNil(t, s, "a pass between agents opens with a click: %s", m[3])
			parts = append(parts, text(s[1]))
		} else {
			for _, c := range cell.FindAllStringSubmatch(m[3], -1) {
				// The page rounds the tokens, and keeps every count in the cell.
				if e := exact.FindStringSubmatch(c[1]); e != nil {
					parts = append(parts, html.UnescapeString(e[1]))
					continue
				}
				parts = append(parts, text(c[2]))
			}
		}
		got = append(got, strings.Join(parts, " | "))
	}
	return got
}

// findings is what the detail page shows when the pass of the Reviewer is
// opened: every Finding with its axis.
func findings(t *testing.T, body string) []string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<li class="finding"><span class="axis[^"]*">([^<]+)</span> <span class="where[^"]*">([^<]+)</span> <span class="what">([^<]*)</span>`)
	matches := re.FindAllStringSubmatch(body, -1)
	got := make([]string, 0, len(matches))
	for _, m := range matches {
		got = append(got, html.UnescapeString(m[1]+" "+m[2]+" "+m[3]))
	}
	return got
}

// reviewerReport is the Report of a Reviewer with two Findings, one per
// axis.
const reviewerReport = `{"status":"done","summary":"dos cosas","findings":[
  {"axis":"spec","file":"a.go","line":3,"summary":"falta el caso vacío","suggestion":"sumalo"},
  {"axis":"standards","file":"b.go","summary":"nombre en español","suggestion":"traducilo"}
]}`

// twoResumes writes a Direct Run of issue 42 with two starts: the first
// one implements in two Attempts, reviews and stops in the correction; the
// second one leaves the pull request ready.
func twoResumes(t *testing.T, repo string) {
	t.Helper()
	first, second := twoResumesLog()
	writeLog(t, repo, 42, t0, slices.Concat(first, second)...)
	twoResumesAudit(t, repo)
}

// twoResumesLog is the driver.log of twoResumes: the lines of its first start
// and the ones of its second.
func twoResumesLog() (first, second []line) {
	first = []line{
		preflightOK,
		began("implementation", "implementer", 42, 1, 0),
		ended("implementation", "implementer", 42, 1, 0, "failed", "gate"),
		began("implementation", "implementer", 42, 2, 0),
		ended("implementation", "implementer", 42, 2, 0, "ok", ""),
		began("review", "reviewer", 42, 1, 0),
		ended("review", "reviewer", 42, 1, 0, "ok", ""),
		began("review", "implementer", 42, 1, 0),
		info("empieza el Gate", "stage", "review", "role", "implementer", "ticket", 42, "attempt", 1, "resume", 0),
		ended("review", "implementer", 42, 1, 0, "failed", "timeout"),
		stopped,
	}
	second = []line{
		preflightOK,
		began("pr", "pr_writer", 42, 1, 1),
		ended("pr", "pr_writer", 42, 1, 1, "ok", ""),
		prReady,
	}
	return first, second
}

// twoResumesAudit writes the folders of the Attempts of twoResumes.
func twoResumesAudit(t *testing.T, repo string) {
	t.Helper()
	writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.TokensFile), `{"uncached_input":10,"cache_write":90,"cache_read":900,"output":200}`)
	writeAudit(t, repo, 42, inAttempt(t, implementation(2, 0), workspace.TokensFile), `null`)
	// The tokens.json of a previous Driver, with the whole input in input.
	writeAudit(t, repo, 42, inAttempt(t, reviewBy(driver.RoleReviewer), workspace.TokensFile), `{"input":50,"output":20}`)
	writeAudit(t, repo, 42, inAttempt(t, reviewBy(driver.RoleReviewer), workspace.ReportFile), reviewerReport)
	writeAudit(t, repo, 42, inAttempt(t, reviewBy(driver.RoleImplementer), workspace.BriefFile), "el Brief")
	writeAudit(t, repo, 42, inGate(t, prWriter(0, 0), "factory-gate"), "ok")
	// The tokens.json of a runtime that does not report the cache.
	writeAudit(t, repo, 42, inAttempt(t, prWriter(1, 1), workspace.TokensFile), `{"uncached_input":10,"cache_write":null,"cache_read":null,"output":5}`)
}

// reviewBy is the first Attempt of role in the review of issue 42, in the
// first Resume.
func reviewBy(role driver.Role) workspace.Attempt {
	return attemptOf(driver.StageReview, role, 42, 1, 0)
}

// prWriter is Attempt n of the PR Writer of issue 42 in the Resume resume; n
// 0 is the final Gate of the PR.
func prWriter(n, resume int) workspace.Attempt {
	return attemptOf(driver.StagePR, driver.RolePRWriter, 42, n, resume)
}

// ticketAttempt is Attempt n of the Implementer of ticket, in the first
// Resume.
func ticketAttempt(ticket, n int) workspace.Attempt {
	return attemptOf(driver.StageImplementation, driver.RoleImplementer, ticket, n, 0)
}

// integrationAttempt is Attempt n of the Implementer in the integration of
// ticket, in the first Resume; n 0 is the Gate after its merge.
func integrationAttempt(ticket, n int) workspace.Attempt {
	return attemptOf(driver.StageIntegration, driver.RoleImplementer, ticket, n, 0)
}

func TestHandler_ShowsTheAttemptsOfEveryResumeInOrder(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	twoResumes(t, repo)
	srv := newServer(t, repo)

	status, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, http.StatusOK, status)
	require.Equal(t, []string{
		"0 | implementation | Implementer | #42 | 1 | failed | gate | 1s | 10 / 90 / 900 / 200 | sin datos",
		"0 | implementation | Implementer | #42 | 2 | ok | — | 1s | sin datos | sin datos",
		"0 | review | Reviewer | #42 | 1 | ok | — | 1s | sin datos / sin datos / sin datos / 20 | sin datos",
		"0 | Reviewer → 2 Findings → Implementer",
		"0 | review | Implementer | #42 | 1 | failed | timeout | 2s | sin datos | sin datos",
		"0 | pr | — | #42 | Gate | sin datos | — | sin datos | — | —",
		"1 | Implementer → sin datos → PR Writer",
		"1 | pr | PR Writer | #42 | 1 | ok | — | 1s | 10 / sin datos / sin datos / 5 | sin datos",
	}, timeline(t, body))
	require.Contains(t, body, `Resume <span class="mono">0</span>`)
	require.Contains(t, body, `Resume <span class="mono">1</span>`)
	_, fragment := get(t, srv, "/issues/42/detail", nil)
	require.Equal(t, timeline(t, body), timeline(t, fragment), "the fragment the page rereads shows the same")
}

func TestHandler_ShowsTheSameOfADriverLogWithTheTextOfAPreviousDriverAndJSON(t *testing.T) {
	t.Parallel()
	first, second := twoResumesLog()
	text := newRepo(t)
	twoResumes(t, text)
	mixed := newRepo(t)
	writeMixedLog(t, mixed, 42, t0, first, second)
	twoResumesAudit(t, mixed)
	sections := regexp.MustCompile(`(?s)<table class="tickets[^"]*">.*?</table>|<pre class="log mono">.*?</pre>`)
	shown := func(repo string) (string, []string, []string) {
		t.Helper()
		runs := dashboard.ReadRuns(t.Context(), repo)
		require.Len(t, runs, 1)
		_, body := get(t, newServer(t, repo), "/issues/42", nil)
		return runs[0].Status.String(), timeline(t, body), sections.FindAllString(body, -1)
	}

	textStatus, textTimeline, textSections := shown(text)
	mixedStatus, mixedTimeline, mixedSections := shown(mixed)

	require.Equal(t, "PR listo", textStatus)
	require.Equal(t, textStatus, mixedStatus)
	require.Len(t, textTimeline, 8)
	require.Equal(t, textTimeline, mixedTimeline)
	require.Len(t, textSections, 2)
	require.Equal(t, textSections, mixedSections)
}

// operationAttrs are the attributes of the lines of Operation op on ticket,
// in stage (empty for none) in the Resume resume (-1 for none), with the keys
// of the schema of the Driver.
func operationAttrs(op driver.Operation, stage string, ticket, resume int) []any {
	args := []any{driver.AttrOperation, string(op), driver.AttrTicket, ticket}
	if stage != "" {
		args = append(args, driver.AttrStage, stage)
	}
	if resume >= 0 {
		args = append(args, driver.AttrResume, resume)
	}
	return args
}

// operationEnds is the end line of the Operation of attrs, with outcome and
// cause (empty for none), which took ms.
func operationEnds(attrs []any, outcome driver.Outcome, cause driver.FailureCause, ms int64) line {
	args := append(slices.Clone(attrs), driver.AttrOutcome, string(outcome))
	if cause != "" {
		args = append(args, driver.AttrCause, string(cause))
	}
	return info(driver.MsgOperationEnds, append(args, driver.AttrDurationMS, ms)...)
}

// operationLines are the lines of an Operation on issue 42 that ended ok, as
// operationAttrs, which took ms.
func operationLines(op driver.Operation, stage string, resume int, ms int64) (starts, ends line) {
	attrs := operationAttrs(op, stage, 42, resume)
	return info(driver.MsgOperationStarts, attrs...), operationEnds(attrs, driver.OutcomeOK, "", ms)
}

func TestHandler_ShowsTheOperationsBetweenTheAttemptsWithTheirDuration(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	preflightStarts, preflightEnds := operationLines(driver.OpPreflight, "", -1, 2500)
	worktreeStarts, worktreeEnds := operationLines(driver.OpCreateWorktree, "implementation", 0, 300)
	pushStarts, pushEnds := operationLines(driver.OpPush, "implementation", 0, 61000)
	pushAgain, _ := operationLines(driver.OpPush, "review", 1, 0)
	failed := operationEnds(operationAttrs(driver.OpPush, "review", 42, 1), driver.LogOutcomeError, "", 1000)
	mergeAttrs := operationAttrs(driver.OpMergeTicket, "integration", 11, 1)
	conflicts := operationEnds(mergeAttrs, driver.OutcomeFailed, driver.CauseConflict, 200)
	summaryStarts, summaryEnds := operationLines(driver.OpPublishRunSummary, "", 1, 400)
	writeJSONLog(t, repo, 42, t0,
		preflightStarts, preflightEnds, preflightOK,
		worktreeStarts, worktreeEnds,
		began("implementation", "implementer", 42, 1, 0),
		ended("implementation", "implementer", 42, 1, 0, "ok", ""),
		pushStarts, pushEnds,
		stopped,
		preflightStarts,
		preflightEnds,
		summaryStarts,
		summaryEnds,
		began("review", "reviewer", 42, 1, 1),
		ended("review", "reviewer", 42, 1, 1, "ok", ""),
		pushAgain, failed,
		info(driver.MsgOperationStarts, mergeAttrs...), conflicts,
		summaryStarts,
	)

	_, body := get(t, newServer(t, repo), "/issues/42", nil)

	require.Equal(t, []string{
		"0 | — | preflight | — | — | ok | — | 3s | — | —",
		"0 | implementation | crear un worktree | #42 | — | ok | — | 0s | — | —",
		"0 | implementation | Implementer | #42 | 1 | ok | — | 1s | sin datos | sin datos",
		"0 | implementation | push | #42 | — | ok | — | 1m 01s | — | —",
		"1 | — | preflight | — | — | ok | — | 3s | — | —",
		"1 | — | publicar el Run Summary | — | — | ok | — | 0s | — | —",
		"1 | review | Reviewer | #42 | 1 | ok | — | 1s | sin datos | sin datos",
		"1 | review | push | #42 | — | error | — | 1s | — | —",
		"1 | integration | merge del ticket | #11 | — | failed | conflict | 0s | — | —",
		"1 | — | publicar el Run Summary | — | — | sin datos | — | sin datos | — | —",
	}, timeline(t, body), "each Operation, in its Resume, between the Attempts in the order of the log")
}

func TestHandler_ShowsAnOperationWithoutItsEndAsRunningWhileTheRunIsAlive(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	pushStarts, _ := operationLines(driver.OpPush, "implementation", 0, 0)
	writeJSONLog(t, repo, 42, t0,
		preflightOK,
		began("implementation", "implementer", 42, 1, 0),
		ended("implementation", "implementer", 42, 1, 0, "ok", ""),
		pushStarts,
	)
	holdLock(t, repo, 42)

	_, body := get(t, newServer(t, repo), "/issues/42", nil)

	require.Equal(t, []string{
		"0 | implementation | Implementer | #42 | 1 | ok | — | 1s | sin datos | sin datos",
		"0 | implementation | push | #42 | — | en curso | — | sin datos | — | —",
	}, timeline(t, body), "the push the Driver is doing")
}

func TestHandler_OpensThePassOfTheReviewerWithEveryFindingAndItsAxis(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	twoResumes(t, repo)
	srv := newServer(t, repo)

	_, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, []string{
		"spec a.go:3 falta el caso vacío",
		"standards b.go nombre en español",
	}, findings(t, body))
}

func TestHandler_TakesTheFindingsFromTheRunSummaryWithoutTheReportOfTheReviewer(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeConfig(t, repo, validConfig)
	writeLog(t, repo, 42, t0,
		preflightOK,
		began("review", "reviewer", 42, 1, 0),
		ended("review", "reviewer", 42, 1, 0, "ok", ""),
		began("review", "implementer", 42, 1, 0),
	)
	holdLock(t, repo, 42)
	gh := newFakeGitHub()
	gh.issue(driver.Issue{Number: 42, Labels: ready})
	gh.comment(42, runSummary(`{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z","review_findings":[
	  {"resume":0,"axis":"spec","file":"c.go","line":9,"summary":"del resumen"},
	  {"resume":1,"axis":"spec","file":"d.go","summary":"de otro Resume"}
	]}`))
	srv := newServerWith(t, repo, gh)

	_, body := get(t, srv, "/issues/42", nil)

	require.Contains(t, timeline(t, body), "0 | Reviewer → 1 Findings → Implementer")
	require.Equal(t, []string{"spec c.go:9 del resumen"}, findings(t, body))
	require.Contains(t, timeline(t, body), "0 | review | Implementer | #42 | 1 | en curso | — | sin datos | sin datos | sin datos")
}

func TestHandler_ReadsTheFindingsOfTheRunSummaryOnlyWhenItRecordsThem(t *testing.T) {
	t.Parallel()
	reviewerOK := `"attempts":[{"stage":"review","resume":0,"attempt":1,"role":"reviewer","outcome":"ok"}]`
	tests := map[string]struct {
		summary     string
		wantHandoff string
	}{
		"a Run Summary of a previous Driver, without review_findings": {
			summary:     `{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z",` + reviewerOK + `}`,
			wantHandoff: "0 | Reviewer → sin datos → Implementer",
		},
		"a Run Summary with the Findings of another Resume only": {
			summary: `{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z","review_findings":[
			  {"resume":1,"axis":"spec","file":"d.go","summary":"de otro Resume"}]}`,
			wantHandoff: "0 | Reviewer → 0 Findings → Implementer",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			writeConfig(t, repo, validConfig)
			writeLog(t, repo, 42, t0,
				preflightOK,
				began("review", "reviewer", 42, 1, 0),
				ended("review", "reviewer", 42, 1, 0, "ok", ""),
				began("review", "implementer", 42, 1, 0),
			)
			holdLock(t, repo, 42)
			gh := newFakeGitHub()
			gh.issue(driver.Issue{Number: 42, Labels: ready})
			gh.comment(42, runSummary(tt.summary))
			srv := newServerWith(t, repo, gh)

			_, body := get(t, srv, "/issues/42", nil)

			require.Contains(t, timeline(t, body), tt.wantHandoff)
			require.Empty(t, findings(t, body))
		})
	}
}

func TestHandler_ShowsTheTimeAndTheTokensOfTheRunFromTheRunSummary(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		summary   string
		wantTime  string
		wantSpent string
	}{
		"a Run with its pull request ready": {
			summary: `{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z","wall_clock_seconds":3725,"tokens":[
			  {"role":"implementer","runtime":"claude","model":"m","uncached_input":10,"cache_write":90,"cache_read":900,"output":200},
			  {"role":"reviewer","runtime":"claude","model":"m","uncached_input":5,"cache_write":5,"cache_read":40,"output":20},
			  {"role":"pr_writer","runtime":"claude","model":"m","uncached_input":10,"cache_write":0,"cache_read":0,"output":5}]}`,
			wantTime:  "1h 02m 05s",
			wantSpent: "25 / 95 / 940 / 225",
		},
		"a Role whose tokens the runtime did not report": {
			summary: `{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z","wall_clock_seconds":59,"tokens":[
			  {"role":"implementer","runtime":"claude","model":"m","uncached_input":null,"cache_write":null,"cache_read":null,"output":null},
			  {"role":"reviewer","runtime":"claude","model":"m","uncached_input":5,"cache_write":5,"cache_read":40,"output":20}]}`,
			wantTime:  "59s",
			wantSpent: "sin datos / sin datos / sin datos / sin datos",
		},
		"a Role whose cache the runtime did not report": {
			summary: `{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z","wall_clock_seconds":59,"tokens":[
			  {"role":"implementer","runtime":"claude","model":"m","uncached_input":7,"cache_write":null,"cache_read":null,"output":3},
			  {"role":"reviewer","runtime":"claude","model":"m","uncached_input":5,"cache_write":5,"cache_read":40,"output":20}]}`,
			wantTime:  "59s",
			wantSpent: "12 / sin datos / sin datos / 23",
		},
		"a Run Summary of a previous Driver, with the whole input in input": {
			summary: `{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z","wall_clock_seconds":59,"tokens":[
			  {"role":"implementer","runtime":"claude","model":"m","input":1000,"output":200}]}`,
			wantTime:  "59s",
			wantSpent: "sin datos / sin datos / sin datos / 200",
		},
		"a Run without its pull request ready yet": {
			summary: `{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z","wall_clock_seconds":null,"tokens":[
			  {"role":"implementer","runtime":"claude","model":"m","uncached_input":7,"cache_write":1,"cache_read":2,"output":3}]}`,
			wantTime:  "14s hasta el último evento",
			wantSpent: "7 / 1 / 2 / 3",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			writeConfig(t, repo, validConfig)
			twoResumes(t, repo)
			gh := newFakeGitHub()
			gh.issue(driver.Issue{Number: 42, Labels: ready})
			gh.comment(42, "otro comentario")
			gh.comment(7, runSummary(`{"mode":"direct","issue":7,"started_at":"2026-12-09T10:00:00Z","wall_clock_seconds":1,"tokens":[]}`))
			gh.comment(42, runSummary(tt.summary))
			srv := newServerWith(t, repo, gh)

			_, body := get(t, srv, "/issues/42", nil)

			require.Equal(t, [2]string{tt.wantTime, tt.wantSpent}, runTotal(t, body))
		})
	}
}

func TestHandler_ShowsTheTotalOfTheRunAsUnknownWithoutTheRunSummary(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.BriefFile), "el Brief")
	srv := newServer(t, repo)

	_, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, [2]string{"sin datos", "sin datos"}, runTotal(t, body))
}

func TestHandler_ShowsARunSummaryWithoutModeAsUnknown(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeConfig(t, repo, validConfig)
	writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.BriefFile), "el Brief")
	gh := newFakeGitHub()
	gh.issue(driver.Issue{Number: 42, Labels: ready})
	// A Run Summary written by hand, without mode: the Driver cannot read it.
	gh.comment(42, runSummary(`{"issue":42,"started_at":"2026-12-09T10:00:00Z","wall_clock_seconds":59,"tokens":[
	  {"role":"implementer","runtime":"claude","model":"m","uncached_input":7,"cache_write":1,"cache_read":2,"output":3}]}`))
	srv := newServerWith(t, repo, gh)

	_, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, [2]string{"sin datos", "sin datos"}, runTotal(t, body))
}

// runTotal is the time and the exact tokens of the Run that the detail page
// shows.
func runTotal(t *testing.T, body string) [2]string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<span class="run-time" data-exact="([^"]*)".*?<span class="run-tokens" data-exact="([^"]*)"`).FindStringSubmatch(body)
	require.NotNil(t, m, "the detail shows the total of the Run")
	return [2]string{html.UnescapeString(m[1]), html.UnescapeString(m[2])}
}

func TestHandler_ShowsTheAttemptsOfAnOldFolderWithWhatItCanRead(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeConfig(t, repo, validConfig)
	writeAudit(t, repo, 42, inAttempt(t, ticketAttempt(12, 1), workspace.BriefFile), "el Brief")
	writeAudit(t, repo, 42, inAttempt(t, integrationAttempt(11, 1), workspace.TokensFile), "ilegible")
	writeAudit(t, repo, 42, inAttempt(t, ticketAttempt(11, 1), workspace.TokensFile), `{"input":4,"output":2}`)
	writeAudit(t, repo, 42, inGate(t, integrationAttempt(11, 0), "factory-gate"), "ok")
	writeAudit(t, repo, 42, inAttempt(t, reviewBy(driver.RoleReviewer), workspace.ReportFile), "ilegible")
	writeAudit(t, repo, 42, inAttempt(t, reviewBy(driver.RoleImplementer), workspace.BriefFile), "el Brief")
	resume := filepath.Dir(inAttempt(t, ticketAttempt(13, 1), ""))
	writeAudit(t, repo, 42, filepath.Join(filepath.Dir(resume), "resume-x", "ticket-13-1", workspace.BriefFile), "no es de un Resume")
	writeAudit(t, repo, 42, filepath.Join(resume, "otra-cosa", workspace.BriefFile), "no es de un Attempt")
	gh := newFakeGitHub()
	gh.issue(driver.Issue{Number: 42, Labels: ready})
	gh.comment(42, runSummary(`{"mode":"breakdown","issue":42,"started_at":"2026-12-09T10:00:00Z","attempts":[
	  {"stage":"implementation","resume":0,"ticket":12,"attempt":1,"role":"implementer","outcome":"failed","cause":"schema"}
	]}`))
	srv := newServerWith(t, repo, gh)

	status, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, http.StatusOK, status)
	require.Equal(t, []string{
		"0 | implementation | Implementer | #11 | 1 | sin datos | — | sin datos | sin datos / sin datos / sin datos / 2 | sin datos",
		"0 | implementation | Implementer | #12 | 1 | failed | schema | sin datos | sin datos | sin datos",
		"0 | integration | — | #11 | Gate | sin datos | — | sin datos | — | —",
		"0 | Implementer → sin datos → Implementer",
		"0 | integration | Implementer | #11 | 1 | sin datos | — | sin datos | sin datos | sin datos",
		"0 | review | Reviewer | #42 | 1 | sin datos | — | sin datos | sin datos | sin datos",
		"0 | Reviewer → sin datos → Implementer",
		"0 | review | Implementer | #42 | 1 | sin datos | — | sin datos | sin datos | sin datos",
	}, timeline(t, body))
}

func TestHandler_OrdersTheAttemptsOfABreakdownAsTheyStarted(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeLog(t, repo, 42, t0,
		preflightOK,
		began("implementation", "implementer", 13, 1, 0),
		began("implementation", "implementer", 11, 1, 0),
		ended("implementation", "implementer", 13, 1, 0, "ok", ""),
		began("integration", "implementer", 13, 1, 0),
		ended("implementation", "implementer", 11, 1, 0, "open_question", ""),
	)
	holdLock(t, repo, 42)
	srv := newServer(t, repo)

	_, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, []string{
		"0 | implementation | Implementer | #13 | 1 | ok | — | 2s | sin datos | sin datos",
		"0 | implementation | Implementer | #11 | 1 | open_question | — | 3s | sin datos | sin datos",
		"0 | Implementer → sin datos → Implementer",
		"0 | integration | Implementer | #13 | 1 | en curso | — | sin datos | sin datos | sin datos",
	}, timeline(t, body))
}

// implementerReport is the Report of an Implementer, as its Attempt leaves
// it in its folder.
const implementerReport = `{"status":"done","summary":"el ticket hecho","behavior_changes":[{"description":"la lista ordena por urgencia"}],"open_questions":[]}`

// passes is what the detail page shows when every pass between agents is
// opened, by the key of the pass: the fields of a Report, the Behavior
// Changes or what it says when it has none.
func passes(t *testing.T, body string) map[string]string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<details data-key="([^"]+)"><summary>.*?</summary>(.*?)</details>`)
	tags := regexp.MustCompile(`<[^>]+>`)
	space := regexp.MustCompile(`\s+`)
	got := map[string]string{}
	for _, m := range re.FindAllStringSubmatch(body, -1) {
		got[m[1]] = strings.TrimSpace(space.ReplaceAllString(html.UnescapeString(tags.ReplaceAllString(m[2], " ")), " "))
	}
	return got
}

func TestHandler_DrawsEveryPassBetweenAgents(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeLog(t, repo, 42, t0,
		preflightOK,
		// A retry: the Driver gives the Report of the Attempt that failed to
		// the next one.
		began("implementation", "implementer", 11, 1, 0),
		ended("implementation", "implementer", 11, 1, 0, "failed", "gate"),
		began("implementation", "implementer", 11, 2, 0),
		ended("implementation", "implementer", 11, 2, 0, "ok", ""),
		// The integration with conflicts: the Implementer of the integration
		// gets the Report of the implementation.
		began("integration", "implementer", 11, 1, 0),
		ended("integration", "implementer", 11, 1, 0, "ok", ""),
		// The PR Writer gets the Behavior Changes of the commits of the Run.
		began("pr", "pr_writer", 42, 1, 0),
	)
	holdLock(t, repo, 42)
	writeAudit(t, repo, 42, inAttempt(t, ticketAttempt(11, 1), workspace.ReportFile), `{"status":"done","summary":"el primer intento"}`)
	writeAudit(t, repo, 42, inAttempt(t, ticketAttempt(11, 2), workspace.ReportFile), implementerReport)
	writeAudit(t, repo, 42, inAttempt(t, integrationAttempt(11, 1), workspace.BriefFile), "el Brief")
	writeAudit(t, repo, 42, inAttempt(t, prWriter(1, 0), workspace.BriefFile),
		"## Contexto\n\nLos trailers `Behavior-Change:` de los commits del **Run**, leídos por el **Driver**:\n\n"+
			"- la lista ordena por urgencia\n- el detalle muestra el próximo paso\n\n## Falla\n\nNinguna.\n")
	srv := newServer(t, repo)

	_, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, []string{
		"0 | implementation | Implementer | #11 | 1 | failed | gate | 1s | sin datos | sin datos",
		"0 | Implementer → Report → Implementer",
		"0 | implementation | Implementer | #11 | 2 | ok | — | 1s | sin datos | sin datos",
		"0 | Implementer → Report → Implementer",
		"0 | integration | Implementer | #11 | 1 | ok | — | 1s | sin datos | sin datos",
		"0 | Implementer → 2 Behavior Changes → PR Writer",
		"0 | pr | PR Writer | #42 | 1 | en curso | — | sin datos | sin datos | sin datos",
	}, timeline(t, body))
	got := passes(t, body)
	require.Len(t, got, 3, "one pass per arrow, each with its own key: %v", got)
	opened := make([]string, 0, len(got))
	for _, p := range got {
		opened = append(opened, p)
	}
	require.ElementsMatch(t, []string{
		"status done summary el primer intento",
		"status done summary el ticket hecho behavior_changes 1 description la lista ordena por urgencia open_questions —",
		"la lista ordena por urgencia el detalle muestra el próximo paso",
	}, opened)
}

func TestHandler_ReadsTheBehaviorChangesAsTheBriefOfThePRWriterListsThem(t *testing.T) {
	t.Parallel()
	tmpl, err := os.ReadFile("../roles/pr_writer/brief.md.tmpl")
	require.NoError(t, err)

	require.Contains(t, string(tmpl), "Los trailers `Behavior-Change:` de los commits del **Run**, leídos por el **Driver**:\n{{range .BehaviorChanges}}\n- {{.}}{{else}}\nNinguno.{{end}}",
		"the Dashboard reads the list of the Brief of the PR Writer as this template writes it")
}

func TestHandler_SaysWhenThePRWriterGetsNoBehaviorChanges(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeLog(t, repo, 42, t0, preflightOK, began("pr", "pr_writer", 42, 1, 0))
	holdLock(t, repo, 42)
	writeAudit(t, repo, 42, inAttempt(t, prWriter(1, 0), workspace.BriefFile),
		"Los trailers `Behavior-Change:` de los commits del **Run**, leídos por el **Driver**:\n\nNinguno.\n\n## Falla\n")
	srv := newServer(t, repo)

	_, body := get(t, srv, "/issues/42", nil)

	require.Contains(t, timeline(t, body), "0 | Implementer → 0 Behavior Changes → PR Writer")
	require.Contains(t, passes(t, body), "pr-0")
	require.Equal(t, "sin Behavior Changes", passes(t, body)["pr-0"])
}

func TestHandler_ShowsNoNumbersAcrossRuns(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	twoResumes(t, repo)
	writeLog(t, repo, 7, t0, preflightOK, stopped)
	srv := newServer(t, repo)

	_, list := get(t, srv, "/", nil)
	_, detail := get(t, srv, "/issues/42", nil)

	require.NotContains(t, list, "tokens", "the list has no totals across Runs")
	require.NotContains(t, list, "1010", "the list has no totals across Runs")
	require.NotContains(t, detail, "#7", "the detail only shows its own Run")
}

// outsideGate is a line of the log of a Gate that runs outside an Attempt,
// the one after a merge or the final one: its Attempt is 0.
func outsideGate(msg, stage, role string, ticket int, extra ...any) line {
	args := append([]any{"stage", stage, "role", role, "ticket", ticket, "attempt", 0, "resume", 0}, extra...)
	return info(msg, args...)
}

func TestHandler_ShowsTheGatesOutsideAnAttemptAndOpensTheirLog(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeLog(t, repo, 42, t0,
		preflightOK,
		outsideGate(driver.MsgGateStarts, "integration", "implementer", 15),
		outsideGate(driver.MsgGateEnds, "integration", "implementer", 15, "outcome", "ok"),
		began("pr", "pr_writer", 42, 1, 0),
		ended("pr", "pr_writer", 42, 1, 0, "ok", ""),
		outsideGate(driver.MsgGateStarts, "pr", "pr_writer", 42),
		outsideGate(driver.MsgGateEnds, "pr", "pr_writer", 42, "outcome", "failed", "target", "check"),
		stopped,
	)
	writeAudit(t, repo, 42, inGate(t, integrationAttempt(15, 0), "factory-gate"), "ok")
	writeAudit(t, repo, 42, inGate(t, prWriter(0, 0), "check"), "FAIL ./x")
	get := getter(t, repo)

	_, body, _ := get("/issues/42")

	require.Equal(t, []string{
		"0 | integration | — | #15 | Gate | ok | — | 1s | — | —",
		"0 | Implementer → sin datos → PR Writer",
		"0 | pr | PR Writer | #42 | 1 | ok | — | 1s | sin datos | sin datos",
		"0 | pr | — | #42 | Gate | failed | check | 1s | — | —",
	}, timeline(t, body), "a Gate outside an Attempt has its own row, without Role nor tokens, and passes nothing")
	for path, log := range map[string]string{
		"/issues/42/attempts/0/ticket-15-merge": "ok",
		"/issues/42/attempts/0/pr":              "FAIL ./x",
	} {
		require.Contains(t, body, `href="`+path+`?worktree=`, "the row of the Gate opens its page")
		status, page, _ := get(path)
		require.Equal(t, http.StatusOK, status, path)
		require.Contains(t, page, `<h1>Gate</h1>`, path)
		require.Contains(t, page, log, "the page of the Gate shows its log")
		require.NotContains(t, page, `data-tab="brief"`, "a Gate has no Brief, Report nor transcript")
	}
}

func TestHandler_AddsUpTheTokensOfEveryAttemptBeforeTheRunSummaryCatchesUp(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeConfig(t, repo, validConfig)
	writeLog(t, repo, 42, t0,
		preflightOK,
		began("implementation", "implementer", 42, 1, 0),
		ended("implementation", "implementer", 42, 1, 0, "failed", "gate"),
		stopped,
		preflightOK,
		began("implementation", "implementer", 42, 2, 1),
		ended("implementation", "implementer", 42, 2, 1, "ok", ""),
	)
	writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.TokensFile), `{"uncached_input":10,"cache_write":90,"cache_read":900,"output":200}`)
	writeAudit(t, repo, 42, inAttempt(t, implementation(2, 1), workspace.TokensFile), `{"uncached_input":1,"cache_write":null,"cache_read":null,"output":5}`)
	writeAudit(t, repo, 42, inGate(t, prWriter(0, 0), "factory-gate"), "ok")
	gh := newFakeGitHub()
	gh.issue(driver.Issue{Number: 42, Labels: ready})
	// The Run Summary of the first start: the second one has not left yet.
	gh.comment(42, runSummary(`{"mode":"direct","issue":42,"started_at":"2026-12-09T10:00:00Z","wall_clock_seconds":null,"tokens":[
	  {"role":"implementer","runtime":"claude","model":"m","uncached_input":10,"cache_write":90,"cache_read":900,"output":200}]}`))
	srv := newServerWith(t, repo, gh)

	_, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, "11 / sin datos / sin datos / 205", runTotal(t, body)[1],
		"the tokens.json of every Attempt, the ones of the start after the Run Summary included; a Gate outside an Attempt has none; "+
			"only the columns some Attempt lacks are unknown")
}

func TestHandler_ReadsTheTokensOfEveryAttemptOnce(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	// A tokens.json that only its first read gets: read a second time, the
	// Attempt or the Run shows its tokens as unknown.
	read := readOnce(t, filepath.Join(issueDir(repo, 42), inAttempt(t, implementation(1, 0), workspace.TokensFile)), `{"input":7,"output":3}`)
	srv := newServer(t, repo)

	_, body := get(t, srv, "/issues/42", nil)

	require.True(t, read())
	const shown = "sin datos / sin datos / sin datos / 3"
	require.Equal(t, shown, runTotal(t, body)[1], "the Run adds up the tokens.json it already read")
	rows := timeline(t, body)
	require.Len(t, rows, 1)
	require.True(t, strings.HasSuffix(rows[0], " | "+shown+" | sin datos"), "the Attempt shows them too: %s", rows[0])
}

func TestHandler_ShowsTheTokensOfTheRunWithoutTheRunSummary(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.TokensFile), `{"input":7,"output":3}`)
	srv := newServer(t, repo)

	_, body := get(t, srv, "/issues/42", nil)

	require.Equal(t, "sin datos / sin datos / sin datos / 3", runTotal(t, body)[1],
		"a tokens.json of a previous Driver, with the whole input in input, has no split input")
}
