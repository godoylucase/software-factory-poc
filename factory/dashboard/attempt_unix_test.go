//go:build unix && !aix && !solaris

package dashboard_test

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// attemptPath is the page of the first Attempt of the Implementer of a Direct
// Run of issue 42, in its first Resume.
const attemptPath = "/issues/42/attempts/0/implementation-1"

// The events of a transcript, as `claude -p --output-format stream-json
// --verbose` writes them.
const (
	initEvent     = `{"type":"system","subtype":"init","session_id":"s"}`
	thinkingEvent = `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"Primero miro el estado."}]}}`
	textEvent     = `{"type":"assistant","message":{"content":[{"type":"text","text":"Leo el código."}]}}`
	toolEvent     = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"git status"}}]}}`
	resultEvent   = `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"nothing to commit"}]}}`
	reportEvent   = `{"type":"result","subtype":"success","is_error":false,"result":"","structured_output":{"status":"done"}}`
)

// events joins lines as the content of an events.jsonl.
func events(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

// transcriptOf is what a piece of the transcript shows, in order: one string
// per entry, with its kind and its text.
func transcriptOf(body string) []string {
	entry := regexp.MustCompile(`(?s)<(div|details) class="entry[^"]*" data-kind="(\w+)"[^>]*>(.*?)</(?:div|details)>`)
	tags := regexp.MustCompile(`<[^>]+>`)
	space := regexp.MustCompile(`\s+`)
	matches := entry.FindAllStringSubmatch(body, -1)
	got := make([]string, 0, len(matches))
	for _, m := range matches {
		text := strings.TrimSpace(space.ReplaceAllString(html.UnescapeString(tags.ReplaceAllString(m[3], " ")), " "))
		got = append(got, m[2]+": "+text)
	}
	return got
}

// pull reads the transcript of the Attempt of attemptPath on srv from the
// offset from: what it shows and the offset of the next read.
func pull(t *testing.T, get func(path string) (int, string, http.Header), from int64) ([]string, int64) {
	t.Helper()
	status, body, header := get(attemptPath + "/transcript?from=" + strconv.FormatInt(from, 10))
	require.Equal(t, http.StatusOK, status)
	next, err := strconv.ParseInt(header.Get("X-Transcript-Next"), 10, 64)
	require.NoError(t, err, "the answer says where the next read starts")
	return transcriptOf(body), next
}

// getter does GETs on the Dashboard of repo, with their headers.
func getter(t *testing.T, repo string) func(path string) (int, string, http.Header) {
	t.Helper()
	srv := newServer(t, repo)
	return func(path string) (int, string, http.Header) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, http.NoBody)
		require.NoError(t, err)
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp.StatusCode, string(body), resp.Header
	}
}

// directRun writes a Direct Run of issue 42 whose first Attempt is running.
func directRun(t *testing.T, repo string) {
	t.Helper()
	writeLog(t, repo, 42, t0, preflightOK, attemptOn)
	require.NoError(t, os.MkdirAll(filepath.Join(issueDir(repo, 42), firstAttempt(t, "")), 0o750))
}

// firstAttempt is the file name in the folder of the first Attempt of the
// Implementer of a Direct Run of issue 42, in its first Resume, relative to
// the folder of the issue; with name empty, the folder itself.
func firstAttempt(t *testing.T, name string) string {
	t.Helper()
	return inAttempt(t, implementation(1, 0), name)
}

func TestHandler_TranscriptShowsTextsToolsAndThinkingApart(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)
	writeAudit(t, repo, 42, firstAttempt(t, workspace.TranscriptFile),
		events(initEvent, thinkingEvent, textEvent, toolEvent, resultEvent, `no es JSON`, reportEvent))

	got, _ := pull(t, getter(t, repo), 0)

	require.Equal(t, []string{
		"thinking: Primero miro el estado.",
		"text: Leo el código.",
		`tool: Bash git status { "command": "git status" } nothing to commit`,
	}, got)
}

// The test takes git out of the PATH of the process with t.Setenv, so it
// cannot run beside the others.
func TestHandler_TranscriptReadsOnlyItsEventsWithoutGit(t *testing.T) {
	repo := newRepo(t)
	// The Run is in another worktree of the repo, which the query names.
	worktree := addWorktree(t, repo, "run")
	directRun(t, worktree)
	writeAudit(t, worktree, 42, firstAttempt(t, workspace.TranscriptFile), events(textEvent))
	// The page of an Attempt reads its Brief, its Report and its Gate
	// together: a piece of the transcript that reads neither the Brief nor the
	// Report does not read the Gate. The Gate cannot be a FIFO: the page reads
	// only the regular files of gate/.
	dir := filepath.Join(issueDir(worktree, 42), firstAttempt(t, ""))
	read := map[string]func() bool{
		"the Brief":  readOnce(t, filepath.Join(dir, workspace.BriefFile), "el Brief"),
		"the Report": readOnce(t, filepath.Join(dir, workspace.ReportFile), `{"status":"done"}`),
	}
	get := getter(t, repo)
	query := "worktree=" + url.QueryEscape(worktree)
	path := os.Getenv("PATH")
	t.Setenv("PATH", "")

	status, body, header := get(attemptPath + "/transcript?from=0&" + query)

	require.Equal(t, http.StatusOK, status)
	require.Equal(t, []string{"text: Leo el código."}, transcriptOf(body))
	require.Equal(t, strconv.Itoa(len(events(textEvent))), header.Get("X-Transcript-Next"))
	for name, done := range read {
		require.False(t, done(), "a piece of the transcript does not read %s", name)
	}

	t.Setenv("PATH", path)
	status, page, _ := get(attemptPath + "?" + query)
	require.Equal(t, http.StatusOK, status)
	require.Contains(t, tab(t, page, "brief"), "el Brief")
	require.Equal(t, []string{"status: done"}, fields(tab(t, page, "report")), "the page shows the Report of its only read")
	for name, done := range read {
		require.True(t, done(), "the page of the Attempt reads %s", name)
	}
}

func TestHandler_TranscriptOfAWorktreeOutsideTheRepoIsNotFound(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	other := newRepo(t)
	directRun(t, other)
	writeAudit(t, other, 42, firstAttempt(t, workspace.TranscriptFile), events(textEvent))
	get := getter(t, repo)

	status, _, _ := get(attemptPath + "/transcript?from=0&worktree=" + url.QueryEscape(other))

	require.Equal(t, http.StatusNotFound, status, "the worktree of another repo is not one of the Dashboard")
}

func TestHandler_TranscriptWithoutWorktreeIsTheOneOfTheRunTheListShows(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	worktree := addWorktree(t, repo, "run")
	directRun(t, worktree)
	writeAudit(t, worktree, 42, firstAttempt(t, workspace.TranscriptFile), events(textEvent))

	got, _ := pull(t, getter(t, repo), 0)

	require.Equal(t, []string{"text: Leo el código."}, got, "as the page of the Attempt, the Run is in its worktree")
}

func TestHandler_TranscriptOfAnAttemptWithoutFolderIsNotFound(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)
	get := getter(t, repo)

	for _, path := range []string{
		"/issues/42/attempts/0/implementation-9/transcript",
		"/issues/42/attempts/1/implementation-1/transcript",
		"/issues/42/attempts/0/notes-1/transcript",
		"/issues/7/attempts/0/implementation-1/transcript",
		"/issues/42/attempts/0/implementation-1/transcript?worktree=" + url.QueryEscape(t.TempDir()),
		"/issues/42/attempts/0/implementation-1/transcript?worktree=relative",
		"/issues/42/attempts/0/implementation-1/transcript?from=-1",
	} {
		status, _, _ := get(path)
		require.Equal(t, http.StatusNotFound, status, path)
	}
}

func TestHandler_TranscriptFoldsEveryToolAndHidesTheThinking(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)
	writeAudit(t, repo, 42, firstAttempt(t, workspace.TranscriptFile), events(thinkingEvent, toolEvent, resultEvent))
	get := getter(t, repo)

	_, body, _ := get(attemptPath + "/transcript?from=0")
	_, page, _ := get(attemptPath)

	require.Regexp(t, `<details class="entry entry-tool" data-kind="tool"[^>]*><summary>`, body, "a tool is a folded line that opens with a click")
	require.NotRegexp(t, `<details[^>]* open`, body, "a tool starts folded")
	require.Regexp(t, `class="entry entry-thinking"`, body)
	require.Regexp(t, `<input type="checkbox" id="show-thinking"`, page, "a switch shows the thinking, hidden at first")
}

func TestHandler_TranscriptAddsALineWrittenAfterTheFirstRead(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)
	path := filepath.Join(issueDir(repo, 42), firstAttempt(t, workspace.TranscriptFile))
	writeAudit(t, repo, 42, firstAttempt(t, workspace.TranscriptFile), events(textEvent))
	get := getter(t, repo)

	first, next := pull(t, get, 0)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // the path is built by the test
	require.NoError(t, err)
	_, err = f.WriteString(toolEvent + "\n" + `{"type":"assistant","message":{"content":[{"type":"text","te`)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	second, after := pull(t, get, next)
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // the path is built by the test
	require.NoError(t, err)
	_, err = f.WriteString(`xt":"Listo."}]}}` + "\n")
	require.NoError(t, err)
	require.NoError(t, f.Close())
	third, _ := pull(t, get, after)

	require.Equal(t, []string{"text: Leo el código."}, first)
	require.Equal(t, []string{`tool: Bash git status { "command": "git status" }`}, second, "only what is new, and not a line still being written")
	require.Equal(t, []string{"text: Listo."}, third)
}

func TestHandler_TranscriptPutsAResultOfAnEarlierReadWithItsTool(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)
	writeAudit(t, repo, 42, firstAttempt(t, workspace.TranscriptFile), events(toolEvent))
	get := getter(t, repo)

	_, next := pull(t, get, 0)
	writeAudit(t, repo, 42, firstAttempt(t, workspace.TranscriptFile), events(toolEvent, resultEvent))
	_, body, _ := get(attemptPath + "/transcript?from=" + strconv.FormatInt(next, 10))

	require.Regexp(t, `class="tool-result"[^>]* data-tool-id="t1"`, body, "the page moves the result into the tool of the same id")
	require.Contains(t, body, "nothing to commit")
}

func TestHandler_TranscriptOfAlmostOneMegabyteOpensInPieces(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)
	const tools = 2000
	var b strings.Builder
	for i := range tools {
		fmt.Fprintf(&b, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t%d","name":"Read","input":{"file_path":"f%d.go"}}]}}`+"\n", i, i)
		fmt.Fprintf(&b, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t%d","content":%q}]}}`+"\n", i, strings.Repeat("x", 300))
	}
	require.Greater(t, b.Len(), 900*1024)
	require.Less(t, b.Len(), 1024*1024)
	writeAudit(t, repo, 42, firstAttempt(t, workspace.TranscriptFile), b.String())
	get := getter(t, repo)

	_, page, _ := get(attemptPath)
	var seen []string
	var from int64
	reads := 0
	for {
		got, next := pull(t, get, from)
		reads++
		if next == from {
			break
		}
		seen = append(seen, got...)
		from = next
	}

	require.Less(t, len(page), 64*1024, "the page opens without the transcript, which it reads after")
	require.Greater(t, reads, 2, "the transcript comes in pieces, so the page keeps answering")
	var used, results int
	for _, s := range seen {
		if strings.HasPrefix(s, "tool: Read ") {
			used++
		}
		results += strings.Count(s, strings.Repeat("x", 300))
	}
	require.Equal(t, tools, used, "every tool once")
	require.Equal(t, tools, results, "every result once, with its tool or after it")
	require.Equal(t, int64(b.Len()), from)
	require.Contains(t, seen, "tool: Read f0.go { \"file_path\": \"f0.go\" } "+strings.Repeat("x", 300))
}

// tab is the text of the tab name of the page of an Attempt.
func tab(t *testing.T, page, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<section class="tab" data-tab="` + name + `"[^>]*>(.*?)</section>`).FindStringSubmatch(page)
	require.NotNil(t, m, "the page has the tab %s", name)
	return m[1]
}

// fields are the leaves of the Report as the page shows it: key and value.
func fields(report string) []string {
	matches := regexp.MustCompile(`<dt>([^<]*)</dt><dd>([^<]*)</dd>`).FindAllStringSubmatch(report, -1)
	got := make([]string, 0, len(matches))
	for _, m := range matches {
		got = append(got, html.UnescapeString(m[1]+": "+m[2]))
	}
	return got
}

func TestHandler_AttemptShowsItsBriefReportGateAndTranscript(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)
	writeAudit(t, repo, 42, firstAttempt(t, workspace.BriefFile), "# Brief\n\nhacé <esto>")
	writeAudit(t, repo, 42, firstAttempt(t, workspace.ReportFile), `{"status":"done","summary":"hice X","behavior_changes":[{"description":"cambia Y"}],"open_questions":[]}`)
	writeAudit(t, repo, 42, inGate(t, implementation(1, 0), "factory-gate"), "go test ./...\nok")
	writeAudit(t, repo, 42, firstAttempt(t, workspace.TranscriptFile), events(textEvent))

	status, page, _ := getter(t, repo)(attemptPath)

	require.Equal(t, http.StatusOK, status)
	require.Regexp(t, `(?s)data-tab="brief".*data-tab="report".*data-tab="gate".*data-tab="transcript"`, page, "four tabs, in order")
	require.Contains(t, tab(t, page, "brief"), "hacé &lt;esto&gt;")
	require.Equal(t, []string{"status: done", "summary: hice X", "description: cambia Y", "open_questions: —"}, fields(tab(t, page, "report")))
	require.Contains(t, tab(t, page, "gate"), "factory-gate.log")
	require.Contains(t, tab(t, page, "gate"), "go test ./...\nok")
	require.NotContains(t, tab(t, page, "transcript"), unknownText)
	require.Contains(t, tab(t, page, "transcript"), `data-src="`+attemptPath+`/transcript?worktree=`+url.QueryEscape(repo)+`"`)
	require.Contains(t, tab(t, page, "transcript"), `data-events="`+attemptPath+`/events?worktree=`+url.QueryEscape(repo)+`"`, "the transcript listens for its events")
	require.Regexp(t, `(?s)<script src="/static/events.js" defer></script>\s*<script src="/static/attempt.js" defer></script>`, page, "events.js goes before the script that uses it")
}

// unknownText is what the page shows for what it cannot read.
const unknownText = "sin datos"

func TestHandler_AttemptWithoutDataSaysSoInEveryTab(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)

	status, page, _ := getter(t, repo)(attemptPath)

	require.Equal(t, http.StatusOK, status)
	for _, name := range []string{"brief", "report", "gate", "transcript"} {
		require.Contains(t, tab(t, page, name), unknownText, "the tab %s", name)
	}
}

func TestHandler_AttemptShowsAReportThatIsNotJSONAsItIs(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)
	writeAudit(t, repo, 42, firstAttempt(t, workspace.ReportFile), "no es JSON")

	_, page, _ := getter(t, repo)(attemptPath)

	require.Contains(t, tab(t, page, "report"), "no es JSON")
}

func TestHandler_TimelineOpensEveryAttemptWithAFolder(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)

	_, body, _ := getter(t, repo)("/issues/42")

	require.Contains(t, body, `href="`+attemptPath+`?worktree=`+url.QueryEscape(repo)+`"`)
}

func TestHandler_AttemptOutsideTheRunIsNotFound(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	directRun(t, repo)
	get := getter(t, repo)

	for _, path := range []string{
		"/issues/42/attempts/0/implementation-9",
		"/issues/42/attempts/0/..",
		"/issues/42/attempts/x/implementation-1",
		"/issues/42/attempts/0/implementation-1?worktree=" + url.QueryEscape(t.TempDir()),
		"/issues/42/attempts/0/notes-1",
		"/issues/7/attempts/0/implementation-1",
	} {
		status, _, _ := get(path)
		require.Equal(t, http.StatusNotFound, status, path)
	}
}
