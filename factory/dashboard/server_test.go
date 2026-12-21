package dashboard_test

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// newServer serves the Dashboard of the checkout on a test server of
// 127.0.0.1, with the handler built for the address it listens on and a
// GitHub that knows nothing.
func newServer(t *testing.T, checkout string) *httptest.Server {
	t.Helper()
	return newServerWith(t, checkout, newFakeGitHub())
}

// newServerWith is newServer with gh as the GitHub of the Dashboard.
func newServerWith(t *testing.T, checkout string, gh *fakeGitHub) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	h := dashboard.NewHandler(checkout, srv.Listener.Addr().String(), gh.adapter)
	t.Cleanup(h.Close)
	srv.Config.Handler = h
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

// newHandler is the Dashboard of the checkout for a server of addr, with gh
// as its GitHub, closed when the test ends.
func newHandler(t *testing.T, checkout string, gh *fakeGitHub) *dashboard.Handler {
	t.Helper()
	h := dashboard.NewHandler(checkout, addr, gh.adapter)
	t.Cleanup(h.Close)
	return h
}

// askingGitHub is what the page says while its first query to GitHub runs.
const askingGitHub = "consultando GitHub…"

// get does a GET of path on srv with the headers of headers, and returns its
// status and body. The Dashboard asks GitHub in the background: if the page
// says it is asking, get forces the query, which waits for the answer, and
// does the GET again, so the tests read what GitHub says.
func get(t *testing.T, srv *httptest.Server, path string, headers map[string]string) (int, string) {
	t.Helper()
	status, body := request(t, srv, http.MethodGet, path, headers)
	if !strings.Contains(body, askingGitHub) {
		return status, body
	}
	forced, _ := request(t, srv, http.MethodPost, refreshOf(path), headers)
	require.Equal(t, http.StatusOK, forced)
	return request(t, srv, http.MethodGet, path, headers)
}

// refreshOf is the path that forces the query to GitHub of the page of path:
// the one of its issue or, out of an issue, the one of the list.
func refreshOf(path string) string {
	if m := regexp.MustCompile(`^/issues/\d+`).FindString(path); m != "" {
		return m + "/github/refresh"
	}
	return "/github/refresh"
}

// request does a request of method on path on srv with the headers of
// headers, and returns its status and body.
func request(t *testing.T, srv *httptest.Server, method, path string, headers map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, http.NoBody)
	require.NoError(t, err)
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

func TestHandler_ShowsTheListWithTheTextOfEveryStatus(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 1, t0, preflightOK, prReady)
	writeLog(t, checkout, 2, t0, preflightOK, stopped)
	writeLog(t, checkout, 3, t0, preflightOK, attemptOn)
	writeAudit(t, checkout, 4, workspace.TicketsFile, "{}")
	srv := newServer(t, checkout)

	status, body := get(t, srv, "/", nil)

	require.Equal(t, http.StatusOK, status)
	for _, want := range []string{">#1<", ">#2<", ">#3<", ">#4<", ">PR listo<", ">frenado<", ">interrumpido<", ">sin datos<"} {
		require.Contains(t, body, want)
	}
	require.Less(t, strings.Index(body, ">#2<"), strings.Index(body, ">#3<"), "frenado before interrumpido")
	require.Less(t, strings.Index(body, ">#3<"), strings.Index(body, ">#4<"), "interrumpido before sin datos")
	require.Less(t, strings.Index(body, ">#4<"), strings.Index(body, ">#1<"), "sin datos before PR listo")
	require.Contains(t, body, checkout, "the page says which checkout it reads")
}

func TestHandler_SaysWhenThereAreNoRuns(t *testing.T) {
	t.Parallel()
	srv := newServer(t, t.TempDir())

	status, body := get(t, srv, "/", nil)

	require.Equal(t, http.StatusOK, status)
	require.Contains(t, body, "No hay Runs en la .factory/ de los worktrees de este repo.")
}

func TestHandler_EscapesWhatItReadsFromTheLog(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, info("<script>alert(1)</script>"))
	srv := newServer(t, checkout)

	_, body := get(t, srv, "/", nil)

	require.NotContains(t, body, "<script>alert(1)</script>")
	require.Contains(t, body, "&lt;script&gt;alert(1)&lt;/script&gt;")
}

func TestHandler_RereadsDotFactoryOnEveryRequest(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, prReady)
	srv := newServer(t, checkout)
	_, body := get(t, srv, "/runs", nil)
	require.Contains(t, body, "PR listo")

	writeLog(t, checkout, 42, t0, preflightOK, prReady, preflightOK)

	_, body = get(t, srv, "/runs", nil)
	require.Contains(t, body, "interrumpido")
	require.NotContains(t, body, "PR listo")
}

func TestHandler_RefreshesTheListEveryTwoSecondsOrLess(t *testing.T) {
	t.Parallel()
	srv := newServer(t, t.TempDir())

	_, page := get(t, srv, "/", nil)

	m := regexp.MustCompile(`data-refresh-ms="(\d+)"`).FindStringSubmatch(page)
	require.NotNil(t, m, "the list says how often it is refreshed")
	ms, err := strconv.Atoi(m[1])
	require.NoError(t, err)
	require.Positive(t, ms)
	require.LessOrEqual(t, ms, 2000)
	require.Contains(t, page, `src="/static/dashboard.js"`)
	status, script := get(t, srv, "/static/dashboard.js", nil)
	require.Equal(t, http.StatusOK, status)
	require.Contains(t, script, `"/runs"`, "the script rereads the list from /runs")
}

func TestHandler_ServesTheFontsWithTheirLicense(t *testing.T) {
	t.Parallel()
	srv := newServer(t, t.TempDir())

	for _, font := range []string{"Figtree", "BricolageGrotesque"} {
		status, body := get(t, srv, "/static/fonts/"+font+".ttf", nil)
		require.Equal(t, http.StatusOK, status, font)
		require.NotEmpty(t, body, font)
		status, license := get(t, srv, "/static/fonts/"+font+"-OFL.txt", nil)
		require.Equal(t, http.StatusOK, status, font)
		require.Contains(t, license, "SIL OPEN FONT LICENSE", font)
	}
	_, css := get(t, srv, "/static/dashboard.css", nil)
	require.Contains(t, css, "/static/fonts/Figtree.ttf")
	require.Contains(t, css, "/static/fonts/BricolageGrotesque.ttf")
	require.Contains(t, css, "identidad/sistema/tokens.css", "the palette says where it comes from")
}

func TestHandler_SignsTheHeaderWithTheMonogramAndFactory(t *testing.T) {
	t.Parallel()
	srv := newServer(t, t.TempDir())

	_, page := get(t, srv, "/", nil)

	require.Contains(t, page, `src="/static/brand/sl.svg"`)
	require.Contains(t, page, ">factory<")
	status, svg := get(t, srv, "/static/brand/sl.svg", nil)
	require.Equal(t, http.StatusOK, status)
	require.Contains(t, svg, "monograma sl")
}

func TestHandler_RejectsARequestFromAnotherHostOrOrigin(t *testing.T) {
	t.Parallel()
	srv := newServer(t, t.TempDir())
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)
	own := srv.URL

	tests := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{name: "its own host", want: http.StatusOK},
		{name: "localhost with its port", headers: map[string]string{"Host": "localhost:" + port}, want: http.StatusOK},
		{name: "its own origin", headers: map[string]string{"Origin": own}, want: http.StatusOK},
		{name: "the origin of localhost", headers: map[string]string{"Origin": "http://localhost:" + port}, want: http.StatusOK},
		{name: "another host", headers: map[string]string{"Host": "evil.example"}, want: http.StatusForbidden},
		{name: "another host with its port", headers: map[string]string{"Host": "evil.example:" + port}, want: http.StatusForbidden},
		{name: "another port", headers: map[string]string{"Host": "127.0.0.1:1"}, want: http.StatusForbidden},
		{name: "another origin", headers: map[string]string{"Origin": "http://evil.example"}, want: http.StatusForbidden},
		{name: "an origin with another port", headers: map[string]string{"Origin": "http://127.0.0.1:1"}, want: http.StatusForbidden},
		{name: "an opaque origin", headers: map[string]string{"Origin": "null"}, want: http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, path := range []string{"/", "/runs", "/static/dashboard.css"} {
				status, _ := get(t, srv, path, tt.headers)
				require.Equal(t, tt.want, status, path)
			}
		})
	}
}

func TestHandler_OnlyAnswersGet(t *testing.T) {
	t.Parallel()
	srv := newServer(t, t.TempDir())
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/", strings.NewReader("x"))
	require.NoError(t, err)

	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	require.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
}

func TestListen_OnlyListensOnLoopback(t *testing.T) {
	t.Parallel()

	l, err := dashboard.Listen(t.Context(), 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })

	addr, ok := l.Addr().(*net.TCPAddr)
	require.True(t, ok)
	require.Equal(t, "127.0.0.1", addr.IP.String())
	require.NotZero(t, addr.Port)
}
