//go:build unix && !aix && !solaris

package dashboard_test

import (
	"html"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// tiles is how many Runs the list says that each group has, by its key.
func tiles(body string) map[string]string {
	got := map[string]string{}
	for _, m := range regexp.MustCompile(`data-filter="(\w+)" data-count="(\d+)"`).FindAllStringSubmatch(body, -1) {
		got[m[1]] = m[2]
	}
	return got
}

// phasesOf are the steps of the Run to its merge that the detail shows, each
// one with its class and its text.
func phasesOf(body string) []string {
	re := regexp.MustCompile(`<li class="phase phase-(\w+)"[^>]*>.*?<span class="phase-name">([^<]*)</span><span class="phase-text">([^<]*)</span>`)
	matches := re.FindAllStringSubmatch(body, -1)
	got := make([]string, 0, len(matches))
	for _, m := range matches {
		got = append(got, html.UnescapeString(strings.Join([]string{m[2], m[1], m[3]}, " | ")))
	}
	return got
}

func TestHandler_CountsTheRunsByWhatTheyAskOfTheHumanEngineer(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 1, t0, preflightOK, prReady)
	writeLog(t, checkout, 2, t0, preflightOK, stopped)
	writeLog(t, checkout, 3, t0, preflightOK, attemptOn)
	writeAudit(t, checkout, 4, workspace.TicketsFile, "{}")
	srv := newServer(t, checkout)

	_, body := get(t, srv, "/", nil)

	require.Equal(t, map[string]string{"attention": "2", "running": "0", "review": "1", "waiting": "1", "merged": "0"}, tiles(body))
	groups := regexp.MustCompile(`<tr data-issue="(\d+)" data-group="(\w+)">`).FindAllStringSubmatch(body, -1)
	got := map[string]string{}
	for _, m := range groups {
		got[m[1]] = m[2]
	}
	require.Equal(t, map[string]string{"1": "review", "2": "attention", "3": "attention", "4": "waiting"}, got, "the page filters every row by its group")
}

func TestHandler_ShowsTheTitleAndThePullRequestOfEveryRun(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		writeLog(t, checkout, 6, t0, preflightOK, prReady)
		writeLog(t, checkout, 7, t0, preflightOK, stopped)
		gh := newFakeGitHub()
		gh.issue(driver.Issue{Number: 6, Title: "Sumar <b>filtros</b>"})
		gh.pullRequest("factory/issue-6", "trunk", dashboard.PullRequest{URL: "https://github.com/acme/app/pull/9", State: "open"})
		h := newHandler(t, checkout, gh)
		serve(t, h, http.MethodGet, "/")
		synctest.Wait()

		_, body := serve(t, h, http.MethodGet, "/runs")

		require.Contains(t, body, `<span class="run-title">Sumar &lt;b&gt;filtros&lt;/b&gt;</span>`)
		require.Contains(t, body, `<span class="run-title">Issue #7</span>`, "an issue whose title GitHub does not give keeps its number, and the list goes on")
		require.Contains(t, body, `class="pr-link" href="https://github.com/acme/app/pull/9"`)
		require.NotContains(t, body, "GitHub no respondió")
	})
}

func TestHandler_SaysWhatTheLastEventIsAbout(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, began("review", "reviewer", 42, 2, 0))
	srv := newServer(t, checkout)

	_, body := get(t, srv, "/runs", nil)

	require.Contains(t, body, `<span class="event-detail">review · Reviewer · #42 · Attempt 2</span>`)
}

func TestHandler_ShowsHowFarTheRunGot(t *testing.T) {
	t.Parallel()
	implemented := []line{preflightOK, began("implementation", "implementer", 42, 1, 0), ended("implementation", "implementer", 42, 1, 0, "ok", "")}
	reviewing := slices.Concat(implemented, []line{began("review", "reviewer", 42, 1, 0)})
	tests := map[string]struct {
		lines []line
		alive bool
		want  []string
	}{
		"reviewing": {
			lines: reviewing,
			alive: true,
			want:  []string{"implementation | done | hecho · 1 Attempt", "review | running | en curso · 1 Attempt", "pr | pending | pendiente", "merge | pending | pendiente"},
		},
		"interrupted in the review": {
			lines: reviewing,
			want:  []string{"implementation | done | hecho · 1 Attempt", "review | stopped | cortado · 1 Attempt", "pr | pending | pendiente", "merge | pending | pendiente"},
		},
		"stopped in the implementation": {
			lines: []line{preflightOK, began("implementation", "implementer", 42, 1, 0), ended("implementation", "implementer", 42, 1, 0, "failed", "gate"), stopped},
			want:  []string{"implementation | stopped | cortado · 1 Attempt", "review | pending | pendiente", "pr | pending | pendiente", "merge | pending | pendiente"},
		},
		"with its pull request ready": {
			lines: append(implemented[:3:3], prReady),
			want:  []string{"implementation | done | hecho · 1 Attempt", "review | done | hecho", "pr | done | hecho", "merge | question | te toca a vos"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			writeLog(t, repo, 42, t0, tt.lines...)
			if tt.alive {
				holdLock(t, repo, 42)
			}

			_, body := get(t, newServer(t, repo), "/issues/42", nil)

			require.Equal(t, tt.want, phasesOf(body))
		})
	}
}

func TestHandler_PlacesEveryAttemptInTheTimeOfItsResume(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeLog(t, repo, 42, t0, began("implementation", "implementer", 42, 1, 0), preflightOK, preflightOK,
		ended("implementation", "implementer", 42, 1, 0, "ok", ""), began("review", "reviewer", 42, 1, 0))

	_, body := get(t, newServer(t, repo), "/issues/42", nil)

	require.Contains(t, body, `<rect class="bar-fill" x="0.00%" width="100.00%" height="100%"/>`)
	require.Equal(t, 1, strings.Count(body, "bar-fill"), "an Attempt without its end has no bar")
	require.NotContains(t, body, "data-since", "an Attempt whose Driver died does not count its time")
}

func TestHandler_RoundsTheTokensAndKeepsTheExactOnes(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeLog(t, repo, 42, t0, began("implementation", "implementer", 42, 1, 0), ended("implementation", "implementer", 42, 1, 0, "ok", ""))
	writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.TokensFile),
		`{"uncached_input":4982,"cache_write":125777,"cache_read":3624811,"output":999600}`)

	_, body := get(t, newServer(t, repo), "/issues/42", nil)

	require.Contains(t, body, ">3,8 M → 1 M</td>")
	require.Contains(t, body, "96 % de cache")
	require.Equal(t, "4982 / 125777 / 3624811 / 999600", runTotal(t, body)[1])
}

func TestHandler_OpensAnAttemptWithItsReportOrElseItsTranscript(t *testing.T) {
	t.Parallel()
	files := map[string]string{workspace.BriefFile: "el Brief", workspace.TranscriptFile: "{}\n", workspace.ReportFile: `{"status":"done"}`}
	for want, names := range map[string][]string{
		"brief":      {workspace.BriefFile},
		"transcript": {workspace.BriefFile, workspace.TranscriptFile},
		"report":     {workspace.BriefFile, workspace.TranscriptFile, workspace.ReportFile},
	} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			for _, name := range names {
				writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), name), files[name])
			}

			_, page, _ := getter(t, repo)(attemptPath)

			selected := regexp.MustCompile(`data-tab="(\w+)"[^>]* aria-selected="true"`).FindAllStringSubmatch(page, -1)
			require.Len(t, selected, 1)
			require.Equal(t, want, selected[0][1])
			require.Regexp(t, `<section class="tab" data-tab="`+want+`"[^>]*aria-label="\w+">`, page, "its panel is not hidden")
		})
	}
}

func TestHandler_PagesHaveNoInlineStyleNorScript(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	twoResumes(t, repo)
	srv := newServer(t, repo)

	for _, path := range []string{"/", "/issues/42"} {
		_, body := get(t, srv, path, nil)
		require.NotRegexp(t, `<[^>]+ style=|<style|<script>`, body, "the Content-Security-Policy blocks them: %s", path)
	}
	for _, asset := range []string{"ui.js", "brand/favicon.svg", "icons/sprite.svg", "icons/done.svg", "icons/idle.svg", "icons/question.svg", "icons/review.svg", "icons/stopped.svg"} {
		status, _ := get(t, srv, "/static/"+asset, nil)
		require.Equal(t, http.StatusOK, status, asset)
	}
}

func TestHandler_ShowsTheFilesOfATranscriptFromTheRootOfItsWorktree(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	file := workspace.ForIssue(repo, 42).RunWorktree() + "/" + strings.Repeat("internal/", 5) + "list.go"
	writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.TranscriptFile),
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"`+file+`"}}]}}`+"\n")

	_, body, _ := getter(t, repo)(attemptPath + "/transcript?from=0")

	require.Contains(t, body, `<span class="tool-hint">`+strings.Repeat("internal/", 5)+`list.go</span>`)
	require.Contains(t, body, file, "the whole input keeps the whole path")
}
