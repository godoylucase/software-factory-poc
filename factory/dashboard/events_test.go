package dashboard_test

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// event is an event of the stream of a page of the Dashboard.
type event struct {
	ID   int
	Name string
	Data string
}

// eventWait bounds how long a test waits for an event. The Dashboard looks
// at .factory/ in real time, every half second, and the stream goes over a
// real connection, so the test waits in real time too.
const eventWait = 10 * time.Second

// openEvents opens the stream of events of path on srv and returns its
// events as they come. The stream is open once it returns: what changes after
// that is in it.
func openEvents(t *testing.T, srv *httptest.Server, path string) <-chan event {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, http.NoBody)
	require.NoError(t, err)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	require.Equal(t, http.StatusOK, resp.StatusCode, path)
	require.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
	events := make(chan event, 64)
	go func() {
		defer close(events)
		sc := bufio.NewScanner(resp.Body)
		var e event
		for sc.Scan() {
			l := sc.Text()
			switch {
			case l == "":
				if e.Name != "" {
					events <- e
				}
				e = event{}
			case strings.HasPrefix(l, "id: "):
				e.ID, _ = strconv.Atoi(strings.TrimPrefix(l, "id: "))
			case strings.HasPrefix(l, "event: "):
				e.Name = strings.TrimPrefix(l, "event: ")
			case strings.HasPrefix(l, "data: "):
				e.Data = strings.TrimPrefix(l, "data: ")
			}
		}
	}()
	return events
}

// next is the next event of events.
func next(t *testing.T, events <-chan event) event {
	t.Helper()
	select {
	case e, ok := <-events:
		require.True(t, ok, "the stream ended")
		return e
	case <-time.After(eventWait):
		require.FailNow(t, "no event came")
		return event{}
	}
}

func TestHandler_SaysWhichPageChangedWhenADriverLogGrows(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK)
	writeLog(t, checkout, 7, t0, preflightOK)
	srv := newServer(t, checkout)
	list := openEvents(t, srv, "/events")
	issue42 := openEvents(t, srv, "/issues/42/events")
	issue7 := openEvents(t, srv, "/issues/7/events")

	writeLog(t, checkout, 42, t0, preflightOK, attemptOn)

	listEvent := next(t, list)
	require.Equal(t, "runs", listEvent.Name)
	detail := next(t, issue42)
	require.Equal(t, "detail", detail.Name)
	require.Equal(t, "42", detail.Data)

	// Each event has the number of the look that found the change: the first
	// event of issue 7 is the one of its own change, after the one of 42.
	writeLog(t, checkout, 7, t0, preflightOK, stopped)

	other := next(t, issue7)
	require.Equal(t, "detail", other.Name)
	require.Equal(t, "7", other.Data)
	require.Greater(t, other.ID, detail.ID, "the change of issue 42 said nothing to the page of issue 7")
}

func TestHandler_SaysWhenTheTranscriptOfAnAttemptGrows(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, attemptOn)
	transcript := inAttempt(t, implementation(1, 0), workspace.TranscriptFile)
	writeAudit(t, checkout, 42, transcript, `{"type":"system"}`+"\n")
	srv := newServer(t, checkout)
	events := openEvents(t, srv, "/issues/42/attempts/0/implementation-1/events?worktree="+url.QueryEscape(checkout))

	writeAudit(t, checkout, 42, transcript, `{"type":"system"}`+"\n"+`{"type":"assistant"}`+"\n")

	e := next(t, events)
	require.Equal(t, "transcript", e.Name)
}

func TestHandler_SaysWhenGitHubChangesTheList(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeConfig(t, checkout, validConfig)
	gh := newFakeGitHub()
	srv := newServerWith(t, checkout, gh)
	_, page := get(t, srv, "/", nil)
	require.NotContains(t, page, ">#9<")
	list := openEvents(t, srv, "/events")

	gh.label("ready-for-agent", 9)
	status, _ := request(t, srv, http.MethodPost, "/github/refresh", nil)
	require.Equal(t, http.StatusOK, status)

	require.Equal(t, "runs", next(t, list).Name)
}

func TestHandler_RejectsAStreamOfEventsForAnotherHostOrOrigin(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK)
	srv := newServer(t, checkout)
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)

	for _, headers := range []map[string]string{
		{"Host": "evil.example:" + port},
		{"Origin": "http://evil.example"},
	} {
		for _, path := range []string{"/events", "/issues/42/events"} {
			status, _ := request(t, srv, http.MethodGet, path, headers)
			require.Equal(t, http.StatusForbidden, status, "%s %v", path, headers)
		}
	}
}

func TestHandler_PagesListenForTheirEventsInsteadOfAskingEveryTwoSeconds(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK)
	srv := newServer(t, checkout)

	_, list := get(t, srv, "/", nil)
	_, detail := get(t, srv, "/issues/42", nil)

	require.Contains(t, list, `data-events="/events"`)
	require.Contains(t, detail, `data-events="/issues/42/events`)
	require.NotContains(t, list, "data-refresh-ms")
	for _, script := range []string{"/static/dashboard.js", "/static/attempt.js"} {
		status, body := get(t, srv, script, nil)
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, body, "new EventSource(", script)
		require.NotContains(t, body, "setInterval", script)
	}
}
