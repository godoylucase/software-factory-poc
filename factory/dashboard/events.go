package dashboard

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// watchInterval is how often the Dashboard looks at the .factory/ of every
// worktree while a page listens for its events.
const watchInterval = 500 * time.Millisecond

// worktreesEvery is how many looks reuse the worktrees of the repo before
// asking git for them again: a new worktree is rare, and git costs more than
// the look.
const worktreesEvery = 10

// topic names what a page listens to: the list, the detail of an issue or
// the transcript of an Attempt. It carries the event its page receives when
// it changes.
type topic struct {
	// event is the name of the event, and data its data.
	event, data string
	// transcript is the path of the transcript of a topic of a transcript;
	// empty otherwise. Two Attempts of different Runs may have folders of the
	// same name.
	transcript string
}

// listTopic is the topic of the list of Runs: event runs.
var listTopic = topic{event: "runs", data: "runs"}

// issueTopic is the topic of the detail of issue: event detail, with the
// number of the issue.
func issueTopic(issue int) topic {
	return topic{event: "detail", data: strconv.Itoa(issue)}
}

// transcriptTopic is the topic of the transcript at path: event transcript,
// with the name of the folder of its Attempt.
func transcriptTopic(path string) topic {
	path = filepath.Clean(path)
	return topic{event: "transcript", data: filepath.Base(filepath.Dir(path)), transcript: path}
}

// subscriber is a page that listens to the events of its topic. Its channel
// keeps only the number of the last look that changed the topic: a page that
// is behind rereads once.
type subscriber struct {
	topic topic
	ch    chan int64
}

// hub tells the pages what changed. While a page listens, a goroutine looks
// at the size and the time of the files of the .factory/ of every worktree,
// and at the lock of every Run, every watchInterval, and tells each page
// whether its topic changed since the look before. A query to GitHub that
// changes what a page shows tells it too.
type hub struct {
	checkout string
	bg       *background

	mu   sync.Mutex
	subs map[*subscriber]struct{}
	// seq numbers the events, in the order they go out.
	seq int64
	// watching says that the goroutine that looks at .factory/ runs.
	watching bool
	// last is what the last look saw.
	last snapshot
}

func newHub(checkout string, bg *background) *hub {
	return &hub{checkout: checkout, bg: bg, subs: map[*subscriber]struct{}{}}
}

// subscribe adds a page that listens to t. The first page takes the first
// look before it returns, so what changes after subscribe returns reaches
// the page.
func (h *hub) subscribe(ctx context.Context, t topic) *subscriber {
	s := &subscriber{topic: t, ch: make(chan int64, 1)}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs[s] = struct{}{}
	if !h.watching {
		h.last = look(ctx, h.checkout, nil)
		h.watching = h.bg.start(h.watch)
	}
	return s
}

// unsubscribe removes s. The goroutine that looks stops at its next look if
// no page is left.
func (h *hub) unsubscribe(s *subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, s)
}

// notify tells every page that listens to one of topics that it changed.
func (h *hub) notify(topics map[topic]bool) {
	if len(topics) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	for s := range h.subs {
		if !topics[s.topic] {
			continue
		}
		select {
		case <-s.ch:
		default:
		}
		s.ch <- h.seq
	}
}

// watch looks at .factory/ every watchInterval and tells the pages what
// changed, until ctx ends or no page is left.
func (h *hub) watch(ctx context.Context) {
	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		h.mu.Lock()
		if len(h.subs) == 0 {
			h.watching = false
			h.mu.Unlock()
			return
		}
		prev := h.last
		h.mu.Unlock()
		wts := prev.worktrees
		if n%worktreesEvery == 0 {
			wts = nil
		}
		cur := look(ctx, h.checkout, wts)
		h.mu.Lock()
		h.last = cur
		h.mu.Unlock()
		h.notify(prev.changes(cur))
	}
}

// serve answers the stream of events of t: the event of t every time t
// changes, until the page goes away or the Dashboard closes. Each event has
// as id the number of the notice that found the change.
func (h *hub) serve(w http.ResponseWriter, r *http.Request, t topic) {
	s := h.subscribe(r.Context(), t)
	defer h.unsubscribe(s)
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if rc.Flush() != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-h.bg.ctx.Done():
			return
		case id := <-s.ch:
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", id, t.event, t.data); err != nil {
				return
			}
			if rc.Flush() != nil {
				return
			}
		}
	}
}

// fileState is the size and the time of a file, in nanoseconds.
type fileState struct {
	size int64
	mod  int64
}

// runKey names the folder of a Run in the .factory/ of a worktree.
type runKey struct {
	worktree string
	issue    int
}

// runState is what a look sees of the folder of a Run.
type runState struct {
	dir    string
	locked bool
	// log is the state of driver.log; hasLog says that it exists.
	log    fileState
	hasLog bool
	// files are the states of the other files of the folder that the
	// Dashboard shows, tickets.json and the ones of attempts/, by their path
	// relative to the folder.
	files map[string]fileState
}

// snapshot is what a look sees of the .factory/ of every worktree.
type snapshot struct {
	worktrees []string
	runs      map[runKey]runState
}

// look looks at the folder of every Run of the .factory/ of wts or, if nil,
// of every worktree of the repo of checkout. It reads only the states of the
// files, never their content, and never goes into the worktrees of a Run.
func look(ctx context.Context, checkout string, wts []string) snapshot {
	if wts == nil {
		wts = worktrees(ctx, checkout)
	}
	s := snapshot{worktrees: wts, runs: map[runKey]runState{}}
	for _, wt := range wts {
		entries, err := os.ReadDir(workspace.Root(wt))
		if err != nil {
			continue
		}
		for _, e := range entries {
			issue, ok := workspace.IssueOf(e.Name())
			if !ok || !e.IsDir() {
				continue
			}
			s.runs[runKey{worktree: wt, issue: issue}] = lookRun(workspace.ForIssue(wt, issue))
		}
	}
	return s
}

// lookRun is what a look sees of the folder of a Run, named by ws.
func lookRun(ws workspace.Issue) runState {
	st := runState{dir: ws.Dir(), locked: lockHeld(ws.Lock()), files: map[string]fileState{}}
	st.log, st.hasLog = stat(ws.Log())
	if f, ok := stat(ws.Tickets()); ok {
		st.files[workspace.TicketsFile] = f
	}
	// What a look cannot read it skips: the walk never fails.
	_ = filepath.WalkDir(ws.AttemptsDir(), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			f, ok := stat(path)
			rel, relErr := filepath.Rel(ws.Dir(), path)
			if ok && relErr == nil {
				st.files[rel] = f
			}
		}
		return nil
	})
	return st
}

// stat is the state of the regular file at path; false if there is none.
func stat(path string) (fileState, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fileState{}, false
	}
	return fileState{size: info.Size(), mod: info.ModTime().UnixNano()}, true
}

// changes are the topics that changed from s to cur: the list when a Run
// appears or goes, or its log or its lock change; the detail of an issue
// when anything of its folder changes; and the transcript of an Attempt when
// its events.jsonl changes.
func (s snapshot) changes(cur snapshot) map[topic]bool {
	out := map[topic]bool{}
	keys := maps.Clone(s.runs)
	maps.Copy(keys, cur.runs)
	for k := range keys {
		before, wasThere := s.runs[k]
		after, isThere := cur.runs[k]
		if wasThere != isThere || before.locked != after.locked || before.hasLog != after.hasLog || before.log != after.log {
			out[listTopic] = true
			out[issueTopic(k.issue)] = true
		}
		dir := cmp.Or(after.dir, before.dir)
		for _, rel := range changedFiles(before.files, after.files) {
			out[issueTopic(k.issue)] = true
			if filepath.Base(rel) == workspace.TranscriptFile {
				out[transcriptTopic(filepath.Join(dir, rel))] = true
			}
		}
	}
	return out
}

// changedFiles are the paths whose state differs between before and after,
// the ones that appear or go included.
func changedFiles(before, after map[string]fileState) []string {
	var out []string
	for rel, f := range after {
		if b, ok := before[rel]; !ok || b != f {
			out = append(out, rel)
		}
	}
	for rel := range before {
		if _, ok := after[rel]; !ok {
			out = append(out, rel)
		}
	}
	return out
}
