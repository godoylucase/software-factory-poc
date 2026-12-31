package dashboard_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// rows is the issue and the status of every row of the list, in order.
func rows(t *testing.T, body string) [][2]string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<td class="mono"><a href="/issues/\d+[^"]*">#(\d+)</a></td>\s*<td><span class="status[^"]*">([^<]+)</span>`)
	matches := re.FindAllStringSubmatch(body, -1)
	got := make([][2]string, 0, len(matches))
	for _, m := range matches {
		got = append(got, [2]string{m[1], m[2]})
	}
	return got
}

func TestHandler_AddsWhatGitHubSaysInOrderOfUrgency(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeConfig(t, checkout, validConfig)
	gh := newFakeGitHub()
	// PR listo: a folder without log whose pull request is ready.
	writeAudit(t, checkout, 1, workspace.TicketsFile, "{}")
	gh.pullRequest(workspace.RunBranch(1), "trunk", dashboard.PullRequest{URL: "https://github.com/acme/app/pull/11", State: dashboard.PullRequestOpen})
	// Necesita respuesta: a Run that stopped and whose issue is in needs-info.
	writeLog(t, checkout, 2, t0, preflightOK, stopped)
	// Mergeado: its pull request was merged.
	writeLog(t, checkout, 3, t0, preflightOK, prReady)
	gh.pullRequest(workspace.RunBranch(3), "trunk", dashboard.PullRequest{URL: "https://github.com/acme/app/pull/13", State: dashboard.PullRequestMerged})
	// Listo: ready-for-agent without folder.
	// Necesita respuesta: needs-info without folder.
	// Frenado: GitHub says nothing of it.
	writeLog(t, checkout, 6, t0, preflightOK, stopped)
	// Sin datos: its pull request is still a draft.
	writeAudit(t, checkout, 7, workspace.TicketsFile, "{}")
	gh.pullRequest(workspace.RunBranch(7), "trunk", dashboard.PullRequest{URL: "https://github.com/acme/app/pull/17", State: dashboard.PullRequestOpen, Draft: true})
	// A pull request against another base is not the one of the Run.
	writeAudit(t, checkout, 8, workspace.TicketsFile, "{}")
	gh.pullRequest(workspace.RunBranch(8), "main", dashboard.PullRequest{URL: "https://github.com/acme/app/pull/18", State: dashboard.PullRequestMerged})
	gh.label("ready-for-agent", 4)
	gh.label("needs-info", 2, 5)
	srv := newServerWith(t, checkout, gh)

	status, body := get(t, srv, "/", nil)

	require.Equal(t, http.StatusOK, status)
	require.Equal(t, [][2]string{
		{"2", "necesita respuesta"},
		{"5", "necesita respuesta"},
		{"6", "frenado"},
		{"7", "sin datos"},
		{"8", "sin datos"},
		{"4", "listo"},
		{"1", "PR listo"},
		{"3", "mergeado"},
	}, rows(t, body))
	require.Equal(t, driver.GitHubConfig{Executable: "gh", Repo: "acme/app", BaseBranch: "trunk"}, gh.builtWith(),
		"GitHub is reached with the repo of factory.json")
}

func TestHandler_ShowsOnlyTheIssuesOfGitHubThatAreOfTheFactory(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeConfig(t, checkout, validConfig)
	gh := newFakeGitHub()
	gh.label("needs-triage", 9)
	gh.label("ready-for-agent", 4)
	srv := newServerWith(t, checkout, gh)

	_, body := get(t, srv, "/runs", nil)

	require.Equal(t, [][2]string{{"4", "listo"}}, rows(t, body))
}

func TestHandler_ShowsABreakdownInOneRowThatNeedsAnAnswerIfATicketDoes(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeConfig(t, checkout, validConfig)
	gh := newFakeGitHub()
	// A Breakdown that stopped because its ticket 12 asked: the issue itself
	// is not in needs-info.
	writeLog(t, checkout, 42, t0, preflightOK, stopped)
	gh.subIssues(42, sub(11, "core", ready), sub(12, "list", []string{"needs-info"}))
	// Another Breakdown that stopped, with no ticket in needs-info.
	writeLog(t, checkout, 43, t0, preflightOK, stopped)
	gh.subIssues(43, sub(21, "core", ready))
	gh.label("ready-for-agent", 11, 21, 42, 43)
	gh.label("needs-info", 12)
	srv := newServerWith(t, checkout, gh)

	_, body := get(t, srv, "/runs", nil)

	require.Equal(t, [][2]string{{"42", "necesita respuesta"}, {"43", "frenado"}}, rows(t, body),
		"its tickets go in the detail of the issue, not in rows of their own")
}

// serve does a request of method on path straight on h, as the page of addr
// does, and returns its status and body.
func serve(t *testing.T, h http.Handler, method, path string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, "http://"+addr+path, http.NoBody)
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://"+addr)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, err := io.ReadAll(rec.Result().Body)
	require.NoError(t, err)
	return rec.Code, string(body)
}

const addr = "127.0.0.1:8080"

func TestHandler_AsksGitHubOnceAMinute(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		gh := newFakeGitHub()
		gh.label("ready-for-agent", 4)
		h := newHandler(t, checkout, gh)

		serve(t, h, http.MethodGet, "/")
		synctest.Wait()
		_, body := serve(t, h, http.MethodGet, "/runs")
		require.Equal(t, [][2]string{{"4", "listo"}}, rows(t, body))
		asked := gh.callCount()
		require.Positive(t, asked)

		gh.label("ready-for-agent", 4, 5)
		time.Sleep(59 * time.Second)
		serve(t, h, http.MethodGet, "/runs")
		synctest.Wait()
		_, body = serve(t, h, http.MethodGet, "/runs")
		require.Equal(t, asked, gh.callCount(), "within the minute, GitHub is not asked again")
		require.Equal(t, [][2]string{{"4", "listo"}}, rows(t, body))

		time.Sleep(time.Second)
		serve(t, h, http.MethodGet, "/runs")
		synctest.Wait()
		_, body = serve(t, h, http.MethodGet, "/runs")
		require.Greater(t, gh.callCount(), asked, "after a minute, GitHub is asked again")
		require.Equal(t, [][2]string{{"4", "listo"}, {"5", "listo"}}, rows(t, body))
	})
}

func TestHandler_AsksGitHubEveryMinuteWithoutRequests(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		gh := newFakeGitHub()
		gh.label("ready-for-agent", 4)
		h := newHandler(t, checkout, gh)
		serve(t, h, http.MethodGet, "/runs")
		synctest.Wait()
		asked := gh.callCount()

		gh.label("ready-for-agent", 4, 5)
		time.Sleep(time.Minute)
		synctest.Wait()
		afterOne := gh.callCount()
		time.Sleep(time.Minute)
		synctest.Wait()

		require.Greater(t, afterOne, asked, "a minute later, GitHub is asked with no request")
		require.Greater(t, gh.callCount(), afterOne, "and again the next minute")
		_, body := serve(t, h, http.MethodGet, "/runs")
		require.Equal(t, [][2]string{{"4", "listo"}, {"5", "listo"}}, rows(t, body))
		require.NotContains(t, body, askingGitHub, "the request finds the data ready")
	})
}

func TestHandler_CloseStopsTheQueriesToGitHub(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		gh := newFakeGitHub()
		gh.hang()
		h := dashboard.NewHandler(checkout, addr, gh.adapter)
		serve(t, h, http.MethodGet, "/runs")
		serve(t, h, http.MethodGet, "/issues/6")
		synctest.Wait()

		h.Close()
		asked := gh.callCount()
		gh.answer()
		time.Sleep(10 * time.Minute)
		synctest.Wait()

		require.Equal(t, asked, gh.callCount(), "once closed, GitHub is not asked again")
		status, _ := serve(t, h, http.MethodPost, "/github/refresh")
		synctest.Wait()
		require.Equal(t, http.StatusOK, status, "the page still answers with what it has")
		require.Equal(t, asked, gh.callCount(), "not even by a request")
	})
}

func TestHandler_TheButtonForcesTheQueryToGitHub(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		gh := newFakeGitHub()
		gh.label("ready-for-agent", 4)
		h := newHandler(t, checkout, gh)
		_, page := serve(t, h, http.MethodGet, "/")
		require.Contains(t, page, `id="github-refresh"`, "the page has the button")
		asked := gh.callCount()

		gh.label("ready-for-agent", 4, 5)
		status, body := serve(t, h, http.MethodPost, "/github/refresh")

		require.Equal(t, http.StatusOK, status)
		require.Greater(t, gh.callCount(), asked)
		require.Equal(t, [][2]string{{"4", "listo"}, {"5", "listo"}}, rows(t, body))
	})
}

func TestHandler_TheButtonIsWiredToTheRefresh(t *testing.T) {
	t.Parallel()
	srv := newServer(t, t.TempDir())

	_, script := get(t, srv, "/static/dashboard.js", nil)

	require.Contains(t, script, `"github-refresh"`)
	require.Contains(t, script, `"/github/refresh"`)
}

func TestHandler_ForcingGitHubFromAnotherOriginIsRejected(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeConfig(t, checkout, validConfig)
	gh := newFakeGitHub()
	h := newHandler(t, checkout, gh)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/github/refresh", http.NoBody)
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Zero(t, gh.callCount())
}

func TestHandler_KeepsTheLocalListWhenGitHubFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		writeLog(t, checkout, 6, t0, preflightOK, stopped)
		gh := newFakeGitHub()
		gh.fail(errGitHubDown)
		h := newHandler(t, checkout, gh)

		serve(t, h, http.MethodGet, "/")
		synctest.Wait()
		_, body := serve(t, h, http.MethodGet, "/")

		require.Equal(t, [][2]string{{"6", "frenado"}}, rows(t, body))
		require.Contains(t, body, "GitHub no respondió")
		require.Contains(t, body, "gh: no hay conexión")
		require.Contains(t, body, "todavía no hay datos de GitHub")
	})
}

func TestHandler_SaysHowOldTheLastDataOfGitHubIsWhenItFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		writeLog(t, checkout, 6, t0, preflightOK, stopped)
		gh := newFakeGitHub()
		gh.label("needs-info", 5)
		h := newHandler(t, checkout, gh)
		fetched := time.Now()
		serve(t, h, http.MethodGet, "/")
		synctest.Wait()
		_, body := serve(t, h, http.MethodGet, "/")
		require.Contains(t, body, "datos de GitHub de "+fetched.Local().Format("2006-01-02 15:04:05"))
		require.NotContains(t, body, "GitHub no respondió")

		time.Sleep(time.Minute)
		gh.fail(errGitHubDown)
		serve(t, h, http.MethodGet, "/runs")
		synctest.Wait()
		_, body = serve(t, h, http.MethodGet, "/runs")

		require.Equal(t, [][2]string{{"5", "necesita respuesta"}, {"6", "frenado"}}, rows(t, body),
			"the list keeps the local and the last data of GitHub")
		require.Contains(t, body, "GitHub no respondió")
		require.Contains(t, body, "el último dato de GitHub es de "+fetched.Local().Format("2006-01-02 15:04:05"))

		gh.recover()
		_, body = serve(t, h, http.MethodPost, "/github/refresh")
		require.NotContains(t, body, "GitHub no respondió", "once GitHub answers, the warning goes away")
	})
}

func TestHandler_KeepsTheLastDataOfGitHubWhenThePullRequestOfOneRunFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		writeAudit(t, checkout, 1, workspace.TicketsFile, "{}")
		gh := newFakeGitHub()
		gh.pullRequest(workspace.RunBranch(1), "trunk", dashboard.PullRequest{URL: "https://github.com/acme/app/pull/11", State: dashboard.PullRequestOpen})
		writeLog(t, checkout, 3, t0, preflightOK, prReady)
		gh.pullRequest(workspace.RunBranch(3), "trunk", dashboard.PullRequest{URL: "https://github.com/acme/app/pull/13", State: dashboard.PullRequestMerged})
		h := newHandler(t, checkout, gh)
		fetched := time.Now()
		serve(t, h, http.MethodGet, "/")
		synctest.Wait()
		_, body := serve(t, h, http.MethodGet, "/runs")
		want := [][2]string{{"1", "PR listo"}, {"3", "mergeado"}}
		require.Equal(t, want, rows(t, body))

		time.Sleep(time.Minute)
		gh.failOn(callPullRequest, 3, errGitHubDown)
		_, body = serve(t, h, http.MethodPost, "/github/refresh")

		require.Equal(t, want, rows(t, body), "the list keeps the pull request it had of the Run")
		require.Contains(t, body, "https://github.com/acme/app/pull/13")
		require.Contains(t, body, "GitHub no respondió")
		require.Contains(t, body, "gh: no hay conexión")
		require.Contains(t, body, "el último dato de GitHub es de "+fetched.Local().Format("2006-01-02 15:04:05"))
	})
}

func TestHandler_KeepsTheLastDataOfGitHubWhenTheSubIssuesOfOneRunFail(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		gh := newFakeGitHub()
		// A Breakdown that stopped because its ticket 12 asked.
		writeLog(t, checkout, 42, t0, preflightOK, stopped)
		gh.subIssues(42, sub(11, "core", ready), sub(12, "list", []string{"needs-info"}))
		writeLog(t, checkout, 43, t0, preflightOK, stopped)
		gh.subIssues(43, sub(21, "core", ready))
		gh.label("ready-for-agent", 11, 21)
		gh.label("needs-info", 12)
		h := newHandler(t, checkout, gh)
		fetched := time.Now()
		serve(t, h, http.MethodGet, "/")
		synctest.Wait()
		_, body := serve(t, h, http.MethodGet, "/runs")
		want := [][2]string{{"42", "necesita respuesta"}, {"43", "frenado"}}
		require.Equal(t, want, rows(t, body))

		time.Sleep(time.Minute)
		gh.failOn(callSubIssues, 42, errGitHubDown)
		_, body = serve(t, h, http.MethodPost, "/github/refresh")

		require.Equal(t, want, rows(t, body), "the list keeps the tickets it had of the Run")
		require.Contains(t, body, "GitHub no respondió")
		require.Contains(t, body, "gh: no hay conexión")
		require.Contains(t, body, "el último dato de GitHub es de "+fetched.Local().Format("2006-01-02 15:04:05"))
	})
}

func TestHandler_ShowsTheLocalListAndSuggestsTheDoctorWithoutAValidConfig(t *testing.T) {
	t.Parallel()

	tests := map[string]func(t *testing.T, checkout string){
		"without factory.json": func(*testing.T, string) {},
		"with a factory.json that is not JSON": func(t *testing.T, checkout string) {
			t.Helper()
			writeConfig(t, checkout, "{")
		},
		"with a factory.json the Driver rejects": func(t *testing.T, checkout string) {
			t.Helper()
			writeConfig(t, checkout, strings.Replace(validConfig, `"acme/app"`, `"acme"`, 1))
		},
	}
	for name, arrange := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkout := t.TempDir()
			arrange(t, checkout)
			writeLog(t, checkout, 6, t0, preflightOK, stopped)
			gh := newFakeGitHub()
			gh.label("ready-for-agent", 4)
			srv := newServerWith(t, checkout, gh)

			_, body := get(t, srv, "/", nil)

			require.Equal(t, [][2]string{{"6", "frenado"}}, rows(t, body))
			require.Contains(t, body, "make factory-doctor")
			require.Zero(t, gh.callCount(), "without a valid config, GitHub is not asked")
		})
	}
}

func TestHandler_TheListDoesNotWaitForGitHub(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		writeLog(t, checkout, 6, t0, preflightOK, stopped)
		gh := newFakeGitHub()
		gh.label("ready-for-agent", 4)
		gh.hang()
		h := newHandler(t, checkout, gh)

		for _, path := range []string{"/", "/runs"} {
			_, body := serve(t, h, http.MethodGet, path)
			require.Equal(t, [][2]string{{"6", "frenado"}}, rows(t, body), path)
			require.Contains(t, body, askingGitHub, path)
		}

		gh.answer()
		synctest.Wait()
		_, body := serve(t, h, http.MethodGet, "/runs")
		require.Equal(t, [][2]string{{"6", "frenado"}, {"4", "listo"}}, rows(t, body),
			"once GitHub answers, the next request brings what it says")
		require.NotContains(t, body, askingGitHub)
	})
}

func TestHandler_TheDetailDoesNotWaitForGitHub(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		writeLog(t, checkout, 6, t0, preflightOK, stopped)
		gh := newFakeGitHub()
		gh.issue(driver.Issue{Number: 6})
		const pr = "https://github.com/acme/app/pull/16"
		gh.pullRequest(workspace.RunBranch(6), "trunk", dashboard.PullRequest{URL: pr, State: dashboard.PullRequestOpen})
		gh.hang()
		h := newHandler(t, checkout, gh)

		for _, path := range []string{"/issues/6", "/issues/6/detail"} {
			status, body := serve(t, h, http.MethodGet, path)
			require.Equal(t, http.StatusOK, status, path)
			require.Contains(t, body, ">frenado<", path)
			require.Contains(t, body, askingGitHub, path)
			require.NotContains(t, body, pr, path)
		}

		gh.answer()
		synctest.Wait()
		_, body := serve(t, h, http.MethodGet, "/issues/6/detail")
		require.Contains(t, body, pr, "once GitHub answers, the next request brings what it says")
		require.NotContains(t, body, askingGitHub)
	})
}

func TestHandler_TheButtonOfTheDetailWaitsForGitHub(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		writeLog(t, checkout, 6, t0, preflightOK, stopped)
		gh := newFakeGitHub()
		gh.issue(driver.Issue{Number: 6})
		h := newHandler(t, checkout, gh)
		serve(t, h, http.MethodGet, "/issues/6")
		synctest.Wait()

		const pr = "https://github.com/acme/app/pull/16"
		gh.pullRequest(workspace.RunBranch(6), "trunk", dashboard.PullRequest{URL: pr, State: dashboard.PullRequestOpen})
		status, body := serve(t, h, http.MethodPost, "/issues/6/github/refresh")

		require.Equal(t, http.StatusOK, status)
		require.Contains(t, body, pr)
		require.NotContains(t, body, askingGitHub)
	})
}

func TestHandler_AsksGitHubAFewCallsAtATime(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		for issue := 1; issue <= 10; issue++ {
			writeLog(t, checkout, issue, t0, preflightOK, stopped)
		}
		gh := newFakeGitHub()
		gh.hang()
		h := newHandler(t, checkout, gh)

		serve(t, h, http.MethodGet, "/runs")
		synctest.Wait()

		most := gh.mostAtOnce()
		gh.answer()
		synctest.Wait()
		require.Greater(t, most, 1, "the calls to GitHub go at the same time")
		require.LessOrEqual(t, most, 4, "but only a few at once")
	})
}

func TestParallel_FailsWithoutRunningTheTasksOnceTheContextEnded(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var ran atomic.Int32
	tasks := make([]func(context.Context) error, 10)
	for i := range tasks {
		tasks[i] = func(context.Context) error {
			ran.Add(1)
			return nil
		}
	}

	err := dashboard.Parallel(ctx, tasks...)

	require.ErrorIs(t, err, context.Canceled, "a query cut short is not a query that answered")
	require.Zero(t, ran.Load())
}

func TestParallel_GivesTheFirstErrorAndCancelsTheOthers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// A task can start before or after the failure: once the context is
		// canceled, Parallel skips the tasks that did not start yet. What
		// matters is that every task that started was canceled and that none
		// is left running when Parallel returns.
		var started, canceled atomic.Int32
		wait := func(ctx context.Context) error {
			started.Add(1)
			<-ctx.Done()
			canceled.Add(1)
			return ctx.Err()
		}
		fail := func(context.Context) error { return errGitHubDown }

		err := dashboard.Parallel(t.Context(), wait, wait, fail, wait)

		require.ErrorIs(t, err, errGitHubDown)
		require.Equal(t, started.Load(), canceled.Load(), "every task that started was canceled")
		require.LessOrEqual(t, started.Load(), int32(3))
	})
}

func TestHandler_TheButtonKeepsTheLastDataWhenGitHubFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		checkout := t.TempDir()
		writeConfig(t, checkout, validConfig)
		for issue := 1; issue <= 10; issue++ {
			writeLog(t, checkout, issue, t0, preflightOK, stopped)
		}
		gh := newFakeGitHub()
		gh.label("ready-for-agent", 11)
		h := newHandler(t, checkout, gh)
		serve(t, h, http.MethodGet, "/runs")
		synctest.Wait()

		gh.fail(errGitHubDown)
		status, body := serve(t, h, http.MethodPost, "/github/refresh")

		require.Equal(t, http.StatusOK, status)
		require.Contains(t, body, "GitHub no respondió")
		require.Contains(t, body, "gh: no hay conexión")
		require.Contains(t, rows(t, body), [2]string{"11", "listo"}, "the list keeps the last data of GitHub")
	})
}
