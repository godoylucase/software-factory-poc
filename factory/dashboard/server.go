package dashboard

import (
	"cmp"
	"context"
	"embed"
	"html/template"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

//go:embed static
var staticFiles embed.FS

//go:embed templates/*.html
var templateFiles embed.FS

var pages = template.Must(template.New("").Funcs(template.FuncMap{
	"when": func(t time.Time) string {
		if t.IsZero() {
			return unknown
		}
		return t.Local().Format("2006-01-02 15:04:05")
	},
	"orUnknown": func(s string) string {
		if s == "" {
			return unknown
		}
		return s
	},
	"stamp": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format(time.RFC3339)
	},
	"base":         filepath.Base,
	"segments":     segments,
	"groups":       groups,
	"groupOf":      groupOf,
	"outcomeClass": outcomeClass,
	"issueName":    issueName,
	"lower":        strings.ToLower,
	"ticketClass": func(s TicketStatus) string {
		switch s {
		case TicketRunning:
			return "running"
		case TicketNeedsInfo:
			return "question"
		case TicketStopped:
			return "stopped"
		case TicketIntegrated:
			return "done"
		default:
			return "idle"
		}
	},
	"statusClass": func(s Status) string {
		switch s {
		case StatusNeedsInfo:
			return "question"
		case StatusStopped, StatusInterrupted:
			return "stopped"
		case StatusRunning:
			return "running"
		case StatusPRReady:
			return "review"
		case StatusMerged:
			return "done"
		default:
			return "idle"
		}
	},
}).ParseFS(templateFiles, "templates/*.html"))

// segment is a piece of the text of a next step: code, between backticks, or
// plain text.
type segment struct {
	Text string
	Code bool
}

// segments splits s at its backticks, so the page shows as code what the
// section «Resume» of the reference writes between them.
func segments(s string) []segment {
	var out []segment
	for i, part := range strings.Split(s, "`") {
		if part != "" {
			out = append(out, segment{Text: part, Code: i%2 == 1})
		}
	}
	return out
}

// Listen listens on a TCP port of 127.0.0.1 only, so the Dashboard is never
// reachable from another machine. Port 0 picks a free one.
func Listen(ctx context.Context, port int) (net.Listener, error) {
	var lc net.ListenConfig
	return lc.Listen(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

// Handler serves the Dashboard. It asks GitHub in goroutines of its own until
// Close.
type Handler struct {
	http.Handler
	bg *background
}

// Close stops the queries to GitHub of the Handler and waits for them to
// end. It goes after the server stops serving.
func (h *Handler) Close() {
	h.bg.close()
}

// NewHandler serves the Dashboard of the checkout for a server that listens
// on addr (host:port of 127.0.0.1). It rereads .factory/ on every request.
// Every page listens to a stream of Server-Sent Events that says when what it
// shows changed: the list (/events), the detail of an issue
// (/issues/<n>/events) or the transcript of an Attempt (.../events of its
// page). The page then asks for that part again.
// From the first request of the list, or of the page of an issue, a goroutine
// asks the GitHub that newGitHub builds for the repository of factory.json
// once a minute, so a request shows the last data it has without waiting for
// GitHub. Only the request that forces the query, with POST /github/refresh
// or the one of an issue, waits for its answer. It rejects a request whose
// Host or Origin is not its own, so another site open in the browser cannot
// read it.
func NewHandler(checkout, addr string, newGitHub NewGitHub) *Handler {
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // the embedded tree always has static/
	}
	bg := newBackground()
	events := newHub(checkout, bg)
	titles := titleCache{}
	gh := newGitHubView(checkout, newGitHub, bg, func(ctx context.Context, g GitHub, cfg driver.GitHubConfig) (*githubData, error) {
		return fetch(ctx, g, cfg.BaseBranch, ReadRuns(ctx, checkout), titles)
	}, func() { events.notify(map[topic]bool{listTopic: true}) })
	list := func(r *http.Request, force bool) pageData {
		runs := ReadRuns(r.Context(), checkout)
		data, status := gh.read(r.Context(), force)
		return pageData{Checkout: checkout, Runs: withGitHub(runs, data), GitHub: status}
	}
	issues := &issueViews{checkout: checkout, newGitHub: newGitHub, bg: bg, events: events, views: map[int]*githubView[*issueData]{}}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheFonts(http.FileServerFS(static))))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		render(w, "page", list(r, false))
	})
	mux.HandleFunc("GET /runs", func(w http.ResponseWriter, r *http.Request) {
		render(w, "runs", list(r, false))
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		events.serve(w, r, listTopic)
	})
	mux.HandleFunc("GET /issues/{issue}/events", func(w http.ResponseWriter, r *http.Request) {
		issue, ok := pathNumber(r, "issue")
		if !ok || issue <= 0 {
			http.NotFound(w, r)
			return
		}
		events.serve(w, r, issueTopic(issue))
	})
	mux.HandleFunc("GET /issues/{issue}/attempts/{resume}/{attempt}/events", func(w http.ResponseWriter, r *http.Request) {
		folder, ok := attemptPath(r, checkout)
		if !ok {
			http.NotFound(w, r)
			return
		}
		events.serve(w, r, transcriptTopic(filepath.Join(folder.dir, workspace.TranscriptFile)))
	})
	mux.HandleFunc("POST /github/refresh", func(w http.ResponseWriter, r *http.Request) {
		render(w, "runs", list(r, true))
	})
	mux.HandleFunc("GET /issues/{issue}", func(w http.ResponseWriter, r *http.Request) {
		data, ok := issues.page(r, false)
		if !ok {
			http.NotFound(w, r)
			return
		}
		render(w, "issue", data)
	})
	mux.HandleFunc("GET /issues/{issue}/detail", func(w http.ResponseWriter, r *http.Request) {
		data, ok := issues.page(r, false)
		if !ok {
			http.NotFound(w, r)
			return
		}
		render(w, "detail", data)
	})
	mux.HandleFunc("POST /issues/{issue}/github/refresh", func(w http.ResponseWriter, r *http.Request) {
		data, ok := issues.page(r, true)
		if !ok {
			http.NotFound(w, r)
			return
		}
		render(w, "detail", data)
	})
	mux.HandleFunc("GET /issues/{issue}/attempts/{resume}/{attempt}", func(w http.ResponseWriter, r *http.Request) {
		a, ok := attempt(r, checkout)
		if !ok {
			http.NotFound(w, r)
			return
		}
		renderTemplate(w, "attempt", a)
	})
	mux.HandleFunc("GET /issues/{issue}/attempts/{resume}/{attempt}/transcript", func(w http.ResponseWriter, r *http.Request) {
		folder, ok := attemptPath(r, checkout)
		from, err := strconv.ParseInt(cmp.Or(r.URL.Query().Get("from"), "0"), 10, 64)
		if !ok || err != nil || from < 0 {
			http.NotFound(w, r)
			return
		}
		entries, next := readTranscript(filepath.Join(folder.dir, workspace.TranscriptFile), from)
		for i := range entries {
			entries[i].Hint = shortHint(entries[i].Hint, folder.ws, folder.ticket)
		}
		w.Header().Set("X-Transcript-Next", strconv.FormatInt(next, 10))
		renderTemplate(w, "transcript", entries)
	})
	return &Handler{Handler: sameOrigin(addr, mux), bg: bg}
}

// cacheFonts lets the browser keep the fonts, which weigh the most and never
// change while the Dashboard runs, so a page does not blink while it asks for
// them again. The rest it asks for every time, as it changes with the binary.
func cacheFonts(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "fonts/") {
			w.Header().Set("Cache-Control", "max-age=86400")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}

// issueViews keeps what GitHub said of every issue whose detail the page
// asked for, each one asked for again once a minute, or when forced. A query
// that changes what GitHub says of an issue tells the page of its detail.
type issueViews struct {
	checkout  string
	newGitHub NewGitHub
	bg        *background
	events    *hub

	mu    sync.Mutex
	views map[int]*githubView[*issueData]
}

func (v *issueViews) view(issue int) *githubView[*issueData] {
	v.mu.Lock()
	defer v.mu.Unlock()
	view, ok := v.views[issue]
	if !ok {
		view = newGitHubView(v.checkout, v.newGitHub, v.bg, func(ctx context.Context, g GitHub, cfg driver.GitHubConfig) (*issueData, error) {
			return fetchIssue(ctx, g, cfg, issue)
		}, func() { v.events.notify(map[topic]bool{issueTopic(issue): true}) })
		v.views[issue] = view
	}
	return view
}

// page is what the detail page of the issue of the path of r shows, in the
// worktree of its query, if any. It is false if the path has no issue.
func (v *issueViews) page(r *http.Request, force bool) (pageData, bool) {
	issue, ok := pathNumber(r, "issue")
	if !ok || issue <= 0 {
		return pageData{}, false
	}
	data, status := v.view(issue).read(r.Context(), force)
	run, choices, _ := runOf(r, v.checkout, issue)
	if data != nil {
		run.Status = statusWithGitHub(run, data.asList(issue))
	}
	d := buildDetail(r.Context(), v.checkout, run, choices, data)
	return pageData{Checkout: v.checkout, GitHub: status, Detail: &d}, true
}

// runOf is the Run of issue in the worktree of the query of r or, without
// one, the one the list shows, and the Runs of the issue in every worktree.
// chosen is false if the query names a worktree without a Run of the issue.
func runOf(r *http.Request, checkout string, issue int) (run Run, choices []Run, chosen bool) {
	run = Run{Issue: issue, Status: StatusUnknown}
	for _, other := range ReadRuns(r.Context(), checkout) {
		if other.Issue == issue {
			run = other
			break
		}
	}
	choices = append([]Run{run}, run.Others...)
	wt := r.URL.Query().Get("worktree")
	if wt == "" {
		return run, choices, true
	}
	for _, c := range choices {
		if c.Worktree == wt {
			return c, choices, true
		}
	}
	return run, choices, false
}

// attempt is the page of the Attempt of the path of r, in the worktree of its
// query, if any; false if the Run of the issue has no such Attempt.
func attempt(r *http.Request, checkout string) (attemptView, bool) {
	issue, resume, ok := attemptRoute(r)
	if !ok {
		return attemptView{}, false
	}
	run, _, chosen := runOf(r, checkout, issue)
	if !chosen {
		return attemptView{}, false
	}
	return readAttempt(run, resume, r.PathValue("attempt"))
}

// attemptRoute is the issue and the Resume of the path of an Attempt; false
// if the path has none of them.
func attemptRoute(r *http.Request) (issue, resume int, ok bool) {
	issue, ok = pathNumber(r, "issue")
	if !ok || issue == 0 {
		return 0, 0, false
	}
	resume, ok = pathNumber(r, "resume")
	return issue, resume, ok
}

// attemptFolder is the folder of an Attempt.
type attemptFolder struct {
	dir string
	// ws is the folder of its issue, and ticket the one it works on.
	ws     workspace.Issue
	ticket int
}

// attemptPath is the folder of the Attempt of the path of r; false if there
// is no such folder. With a worktree in its query, which has to be one of the
// repo of checkout, it runs no git and reads no Run: the files of git say
// whether the worktree is of the repo, and workspace builds the folder from
// the issue, the Resume and the name of an Attempt folder, which cannot leave
// the .factory/ of the worktree. So a piece of the transcript the page of an
// Attempt asks for, always with its worktree, costs only its read. Without a
// worktree, the folder is the one of the Run the list shows, as in the page
// of the Attempt.
func attemptPath(r *http.Request, checkout string) (attemptFolder, bool) {
	issue, resume, ok := attemptRoute(r)
	if !ok {
		return attemptFolder{}, false
	}
	name := r.PathValue("attempt")
	key, ok := folderKey(name, issue)
	if !ok {
		return attemptFolder{}, false
	}
	worktree := r.URL.Query().Get("worktree")
	if worktree == "" {
		run, _, _ := runOf(r, checkout, issue)
		worktree = run.Worktree
	} else if !inRepo(checkout, worktree) {
		return attemptFolder{}, false
	}
	if worktree == "" {
		return attemptFolder{}, false
	}
	dir := attemptDir(worktree, issue, resume, name)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return attemptFolder{}, false
	}
	return attemptFolder{dir: dir, ws: workspace.ForIssue(worktree, issue), ticket: key.ticket}, true
}

// pathNumber is the number of the wildcard name of the path of r, written
// without signs nor leading zeros.
func pathNumber(r *http.Request, name string) (int, bool) {
	n, err := strconv.Atoi(r.PathValue(name))
	return n, err == nil && n >= 0 && strconv.Itoa(n) == r.PathValue(name)
}

// pageData is what the templates show.
type pageData struct {
	Checkout string
	Runs     []Run
	GitHub   GitHubStatus
	// Detail is the detail of an issue, on its page.
	Detail *detail
}

func render(w http.ResponseWriter, name string, data pageData) {
	renderTemplate(w, name, data)
}

// renderTemplate writes the template name with data.
func renderTemplate(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, "no se pudo armar la página", http.StatusInternalServerError)
	}
}

// sameOrigin lets through only the requests for addr, as 127.0.0.1 or as
// localhost, and whose Origin, if any, is one of those two.
func sameOrigin(addr string, next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(addr)
	hosts := map[string]bool{
		net.JoinHostPort("127.0.0.1", port): true,
		net.JoinHostPort("localhost", port): true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if !hosts[r.Host] || (origin != "" && !originAllowed(origin, hosts)) {
			http.Error(w, "el Dashboard solo responde a su propia página", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func originAllowed(origin string, hosts map[string]bool) bool {
	for h := range hosts {
		if origin == "http://"+h {
			return true
		}
	}
	return false
}
