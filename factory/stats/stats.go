// Package stats measures many Runs together: which part of the finished Runs
// were Autonomous Runs, which Interventions the others needed, how many
// tokens each merged pull request cost, how long the finished Runs waited
// for the HumanEngineer and how many Autonomous Decisions each one took. It
// only reads GitHub and git: it
// never writes in GitHub nor in a ref of git. Its only write is its cache,
// in Options.CacheDir, which can be deleted at any time.
package stats

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// GitHub is what the measurement reads from GitHub. It only reads.
type GitHub interface {
	// CommentsWithMarker returns the comments of the issues of the repository
	// that have marker, as driver.Comment.HasMarker says, in the order GitHub
	// lists them.
	CommentsWithMarker(ctx context.Context, marker string) ([]Comment, error)
	// LastPullRequest returns the most recent pull request from this
	// repository whose head is branch, in any state, ignoring pull requests
	// from forks, and whether there is one.
	LastPullRequest(ctx context.Context, branch string) (PullRequest, bool, error)
	// Issue reads an issue.
	Issue(ctx context.Context, number int) (driver.Issue, error)
	// PullRequestCommits returns the commits of the pull request number, the
	// ones of refs/pull/<number>/head that are not on its base.
	PullRequestCommits(ctx context.Context, number int) ([]Commit, error)
}

// Commit is a commit of a pull request.
type Commit struct {
	SHA string
	// Parents are the SHAs of its parents: two for a merge.
	Parents []string
	Message string
}

// Comment is a comment of an issue.
type Comment struct {
	// ID is the id of the comment in GitHub; 0 if it is unknown, and then
	// the cache does not keep its Run.
	ID    int64
	Issue int
	Body  string
	// UpdatedAt is the updated_at of the comment, as GitHub writes it.
	UpdatedAt string
}

// PullRequest is a pull request as the measurement reads it.
type PullRequest struct {
	Number int
	// State is PullRequestOpen, PullRequestMerged or PullRequestClosed.
	State string
}

// The states of a pull request.
const (
	PullRequestOpen   = "open"
	PullRequestMerged = "merged"
	PullRequestClosed = "closed"
)

// Options choose the Runs the measurement takes in.
type Options struct {
	// Since, if not zero, leaves out the Runs whose Run Summary started
	// before it.
	Since time.Time
	// Dir is the git checkout where the measurement redoes the merges of the
	// pull requests; empty is the current directory.
	Dir string
	// CacheDir is the folder of the cache of the Runs with their pull request
	// merged, which no longer change; empty measures every Run without
	// cache. Deleting it does not change the measurement.
	CacheDir string
	// Warnings is where the cache warns that it could not be read or
	// written; nil discards the warnings.
	Warnings io.Writer
}

// The kinds of Intervention that are not the cause of the exit before a
// Resume.
const (
	kindUnrecorded  = "causa sin registrar"
	kindPRClosed    = "PR cerrado sin mergear"
	kindIssueClosed = "issue cerrado sin PR"
)

// state is where a Run is, for the measurement.
type state int

const (
	stateNoData state = iota
	stateInProgress
	stateFinished
)

// intervention is an Intervention of a Run: what it was, as the list shows
// it, and its kind.
type intervention struct {
	what string
	kind string
}

// run is a Run as the measurement sees it.
type run struct {
	issue int
	// pr is the number of the pull request of the Run; 0 if it has none.
	pr    int
	state state
	// noData is why the Run has no data, when its state is stateNoData.
	noData        string
	interventions []intervention
	// autonomous says the Run finished as an Autonomous Run.
	autonomous bool
	// warnings are the warnings of a finished Run, one line each.
	warnings []string
	// tokens are what the Run spent by runtime and model; nil if it is left
	// out of the cost.
	tokens map[costKey]counts
	// noCost is why the Run is left out of the cost, if it has a Run Summary
	// that can be read.
	noCost string
	// merged says the pull request of the Run was merged.
	merged bool
	// wait is how long a finished Run waited for the HumanEngineer; nil if
	// it is unknown, and waitUnknown says why.
	wait        *time.Duration
	waitUnknown string
	// decisions is how many Autonomous Decisions a finished Run recorded;
	// nil if its Run Summary did not record them.
	decisions *int
}

// Report prints in w the autonomy and the cost of the Runs of gh: the Runs are the issues
// with a Run Summary comment. A Run that cannot be read is a warning: the
// measurement only fails if it cannot list the comments of the repository.
func Report(ctx context.Context, gh GitHub, opts Options, w io.Writer) error {
	comments, err := gh.CommentsWithMarker(ctx, driver.SummaryMarker)
	if err != nil {
		return fmt.Errorf("no se pudieron listar los comentarios del repo: %w", err)
	}
	cached := loadCache(opts.CacheDir, opts.Warnings)
	seen := map[int]bool{}
	var runs []run
	for _, c := range comments {
		if seen[c.Issue] {
			continue
		}
		seen[c.Issue] = true
		if r, ok := measure(ctx, gh, c, opts, cached); ok {
			runs = append(runs, r)
		}
	}
	cached.save()
	slices.SortFunc(runs, func(a, b run) int { return cmp.Compare(a.issue, b.issue) })
	return render(w, runs)
}

// measure reads the Run of the Run Summary comment c; false if it started
// before opts.Since. A Run with its pull request merged and without warnings
// is kept in cached, and a Run that cached has is not read again from GitHub
// nor from git.
func measure(ctx context.Context, gh GitHub, c Comment, opts Options, cached *cache) (run, bool) {
	r := run{issue: c.Issue}
	s, err := driver.ParseRunSummary(c.Body)
	if err != nil {
		// Without a Run Summary that can be read it is unknown when the Run
		// started, so it is in even with opts.Since, to warn about it.
		r.noData = fmt.Sprintf("el Run Summary es ilegible (%v)", err)
		return r, true
	}
	if !opts.Since.IsZero() && s.StartedAt.Before(opts.Since) {
		return run{}, false
	}
	r.tokens, r.noCost = cost(s)
	if pr, own, ok := cached.get(c); ok {
		finish(&r, s, &PullRequest{Number: pr, State: PullRequestMerged}, own, nil)
		return r, true
	}
	cached.forget(c)
	own := measureFromGitHub(ctx, gh, c, s, opts, &r)
	if r.state == stateFinished && r.merged && len(r.warnings) == 0 {
		cached.put(c, r.pr, own)
	}
	return r, true
}

// measureFromGitHub reads in r the Run of the Run Summary comment c, with
// Run Summary s, from GitHub and git, and returns the Interventions of the
// own commits of its pull request.
func measureFromGitHub(ctx context.Context, gh GitHub, c Comment, s driver.RunSummary, opts Options, r *run) []intervention {
	pr, hasPR, err := gh.LastPullRequest(ctx, workspace.RunBranch(c.Issue))
	if err != nil {
		// Its tokens still add up, as the ones of a Run whose pull request
		// was not merged.
		r.noData = fmt.Sprintf("no se pudo leer su PR (%v)", err)
		return nil
	}
	if hasPR {
		r.pr = pr.Number
		r.merged = pr.State == PullRequestMerged
		switch pr.State {
		case PullRequestOpen:
			r.state = stateInProgress
			return nil
		case PullRequestMerged, PullRequestClosed:
			if len(s.Exits) == 0 {
				r.noData = fmt.Sprintf("el Run Summary no registra ninguna salida aunque su PR #%d está %s", pr.Number, prStateName(pr.State))
				return nil
			}
		default:
			r.noData = fmt.Sprintf("su PR #%d está en un estado desconocido (%s)", pr.Number, pr.State)
			return nil
		}
	} else {
		issue, err := gh.Issue(ctx, c.Issue)
		if err != nil {
			r.noData = fmt.Sprintf("no se pudo leer el issue (%v)", err)
			return nil
		}
		if issue.State != driver.StateClosed {
			r.state = stateInProgress
			return nil
		}
	}

	var commits []Commit
	var finished *PullRequest
	if hasPR {
		commits, err = gh.PullRequestCommits(ctx, pr.Number)
		if err != nil {
			r.noData = fmt.Sprintf("no se pudieron leer los commits de su PR #%d (%v)", pr.Number, err)
			return nil
		}
		finished = &pr
	}
	own, warnings := ownCommits(ctx, opts.Dir, c.Issue, pr.Number, commits)
	finish(r, s, finished, own, warnings)
	return own
}

// finish completes r as a finished Run with Run Summary s, the pull request
// pr, nil if it has none, and the own commits own of the pull request, with
// their warnings.
func finish(r *run, s driver.RunSummary, pr *PullRequest, own []intervention, warnings []string) {
	if pr != nil {
		r.pr = pr.Number
		r.merged = pr.State == PullRequestMerged
	}
	r.state = stateFinished
	r.wait, r.waitUnknown = humanWait(s)
	if s.Decisions != nil {
		r.decisions = new(len(s.Decisions))
	}
	r.interventions = resumes(s)
	r.interventions = append(r.interventions, own...)
	r.warnings = warnings
	switch {
	case pr == nil:
		r.interventions = append(r.interventions, intervention{what: kindIssueClosed, kind: kindIssueClosed})
	case pr.State == PullRequestClosed:
		r.interventions = append(r.interventions, intervention{what: kindPRClosed, kind: kindPRClosed})
	}
	r.autonomous = r.merged && len(r.interventions) == 0
}

func prStateName(state string) string {
	if state == PullRequestMerged {
		return "mergeado"
	}
	return "cerrado sin mergear"
}

// costKey is a row of the table of cost: a runtime and a model.
type costKey struct {
	runtime string
	model   string
}

// counts are the tokens of a costKey, every count known.
type counts struct {
	uncached, cacheWrite, cacheRead, output int
}

// cost returns the tokens of s by runtime and model, or why s is left out of
// the cost: a row with a count in null, or a Run Summary of a Driver that did
// not split the input.
func cost(s driver.RunSummary) (map[costKey]counts, string) {
	out := map[costKey]counts{}
	for _, t := range s.Tokens {
		if t.Unsplit {
			return nil, "su Run Summary es de antes de que se separara el cache"
		}
		if t.UncachedInput == nil || t.CacheWrite == nil || t.CacheRead == nil || t.Output == nil {
			return nil, fmt.Sprintf("tiene tokens en null (%s, %s, %s)", t.Role, t.Runtime, t.Model)
		}
		k := costKey{runtime: string(t.Runtime), model: t.Model}
		c := out[k]
		c.uncached += *t.UncachedInput
		c.cacheWrite += *t.CacheWrite
		c.cacheRead += *t.CacheRead
		c.output += *t.Output
		out[k] = c
	}
	return out, ""
}

// humanWait returns how long the Run of s waited for the HumanEngineer: the
// time between each exit and the next start, added up. It is unknown (nil),
// with why, if some exit lacks the time of its start or of its exit, as in a
// Run Summary of a previous Driver, or if some start has no exit, because
// then the exits cannot be paired with the starts that follow them.
func humanWait(s driver.RunSummary) (*time.Duration, string) {
	if starts := s.Resumes + 1; len(s.Exits) != starts {
		return nil, fmt.Sprintf("algún arranque no registró su salida (%d salidas para %d arranques)", len(s.Exits), starts)
	}
	var wait time.Duration
	for i, e := range s.Exits {
		if e.StartedAt == nil || e.ExitedAt == nil {
			return nil, "su Run Summary no registra la hora de cada arranque y de cada salida"
		}
		if i > 0 {
			wait += e.StartedAt.Sub(*s.Exits[i-1].ExitedAt)
		}
	}
	return &wait, ""
}

// renderWait prints in b how long each finished Run of runs waited for the
// HumanEngineer, and the total of the ones whose wait is known.
func renderWait(b *strings.Builder, runs []run) {
	var total time.Duration
	var known int
	var lines []string
	for _, r := range runs {
		if r.state != stateFinished {
			continue
		}
		if r.wait == nil {
			lines = append(lines, fmt.Sprintf("- #%d: desconocida, %s\n", r.issue, r.waitUnknown))
			continue
		}
		known++
		total += *r.wait
		lines = append(lines, fmt.Sprintf("- #%d: %s\n", r.issue, *r.wait))
	}
	if len(lines) == 0 {
		b.WriteString("Espera al HumanEngineer: ningún Run terminó.\n\n")
		return
	}
	fmt.Fprintf(b, "Espera al HumanEngineer: %s en total, de %d Runs terminados con la espera conocida.\n%s\n",
		total, known, strings.Join(lines, ""))
}

// renderDecisions prints in b how many Autonomous Decisions each finished Run
// of runs recorded, or that they are unknown if its Run Summary did not
// record them.
func renderDecisions(b *strings.Builder, runs []run) {
	var lines []string
	for _, r := range runs {
		if r.state != stateFinished {
			continue
		}
		if r.decisions == nil {
			lines = append(lines, fmt.Sprintf("- #%d: desconocida, su Run Summary no las registra\n", r.issue))
			continue
		}
		lines = append(lines, fmt.Sprintf("- #%d: %d\n", r.issue, *r.decisions))
	}
	if len(lines) == 0 {
		b.WriteString("Autonomous Decisions por Run terminado: ningún Run terminó.\n\n")
		return
	}
	fmt.Fprintf(b, "Autonomous Decisions por Run terminado:\n%s\n", strings.Join(lines, ""))
}

// resumes are the Interventions of the Resumes of s: one per Resume, of the
// kind of the cause of the exit before it. An open question and the Resume
// that answers it are one.
func resumes(s driver.RunSummary) []intervention {
	out := make([]intervention, 0, s.Resumes)
	for k := 1; k <= s.Resumes; k++ {
		kind := kindUnrecorded
		if k-1 < len(s.Exits) && s.Exits[k-1].Cause != "" {
			kind = string(s.Exits[k-1].Cause)
		}
		out = append(out, intervention{what: fmt.Sprintf("Resume %d (%s)", k, kind), kind: kind})
	}
	return out
}

// render prints the measurement of runs, in order: the autonomy, the
// Interventions by kind, the cost per merged pull request, the wait for the
// HumanEngineer, the Autonomous Decisions of each finished Run, the Runs that
// are not autonomous and the warnings.
func render(w io.Writer, runs []run) error {
	var b strings.Builder
	var finished, autonomous, inProgress, noData int
	counts := map[string]int{}
	for _, r := range runs {
		switch r.state {
		case stateFinished:
			finished++
			if r.autonomous {
				autonomous++
			}
			for _, i := range r.interventions {
				counts[i.kind]++
			}
		case stateInProgress:
			inProgress++
		case stateNoData:
			noData++
		}
	}

	if finished == 0 {
		fmt.Fprintf(&b, "Autonomous Runs: 0 de 0 Runs terminados (sin porcentaje: ningún Run terminó).\n")
	} else {
		fmt.Fprintf(&b, "Autonomous Runs: %d de %d Runs terminados (%.0f%%).\n",
			autonomous, finished, 100*float64(autonomous)/float64(finished))
	}
	fmt.Fprintf(&b, "Runs en curso: %d. Runs sin datos: %d.\n\n", inProgress, noData)

	if len(counts) == 0 {
		b.WriteString("Interventions por tipo: ninguna.\n\n")
	} else {
		kinds := make([]string, 0, len(counts))
		for k := range counts {
			kinds = append(kinds, k)
		}
		slices.SortFunc(kinds, func(a, c string) int {
			return cmp.Or(cmp.Compare(counts[c], counts[a]), cmp.Compare(a, c))
		})
		b.WriteString("Interventions por tipo:\n")
		for _, k := range kinds {
			fmt.Fprintf(&b, "- %s: %d\n", k, counts[k])
		}
		b.WriteString("\n")
	}

	renderCost(&b, runs)
	renderWait(&b, runs)
	renderDecisions(&b, runs)

	var lines, noDataLines, noCost, unverified []string
	for _, r := range runs {
		if r.noCost != "" {
			noCost = append(noCost, fmt.Sprintf("  - #%d: %s\n", r.issue, r.noCost))
		}
		switch {
		case r.state == stateFinished && !r.autonomous:
			whats := make([]string, len(r.interventions))
			for i, in := range r.interventions {
				whats[i] = in.what
			}
			lines = append(lines, fmt.Sprintf("- #%d (%s): %s\n", r.issue, prName(r.pr), strings.Join(whats, ", ")))
		case r.state == stateNoData:
			noDataLines = append(noDataLines, fmt.Sprintf("- #%d sin datos: %s\n", r.issue, r.noData))
		}
		unverified = append(unverified, r.warnings...)
	}
	if len(lines) == 0 {
		b.WriteString("Runs no autónomos: ninguno.\n")
	} else {
		b.WriteString("Runs no autónomos:\n" + strings.Join(lines, ""))
	}
	if len(noDataLines)+len(noCost)+len(unverified) > 0 {
		b.WriteString("\nAvisos:\n" + strings.Join(noDataLines, ""))
		if len(noCost) > 0 {
			fmt.Fprintf(&b, "- %s fuera del costo:\n%s", pluralRuns(len(noCost)), strings.Join(noCost, ""))
		}
		b.WriteString(strings.Join(unverified, ""))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// renderCost prints in b the cost per merged pull request of runs, by
// runtime and model: the tokens of every Run with that runtime and model,
// divided by how many of those Runs have their pull request merged.
func renderCost(b *strings.Builder, runs []run) {
	totals := map[costKey]counts{}
	mergedPRs := map[costKey]int{}
	for _, r := range runs {
		for k, c := range r.tokens {
			t := totals[k]
			t.uncached += c.uncached
			t.cacheWrite += c.cacheWrite
			t.cacheRead += c.cacheRead
			t.output += c.output
			totals[k] = t
			if r.merged {
				mergedPRs[k]++
			}
		}
	}
	if len(totals) == 0 {
		b.WriteString("Costo por PR mergeado: ningún Run registra tokens.\n\n")
		return
	}
	keys := make([]costKey, 0, len(totals))
	for k := range totals {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, c costKey) int {
		return cmp.Or(cmp.Compare(a.runtime, c.runtime), cmp.Compare(a.model, c.model))
	})
	b.WriteString("Costo por PR mergeado, en tokens:\n" +
		"| Runtime | Modelo | PRs mergeados | Nuevos | Escritura de cache | Lectura de cache | Salida |\n" +
		"| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, k := range keys {
		t, prs := totals[k], mergedPRs[k]
		fmt.Fprintf(b, "| %s | %s | %d | %s | %s | %s | %s |\n", k.runtime, k.model, prs,
			perPR(t.uncached, prs), perPR(t.cacheWrite, prs), perPR(t.cacheRead, prs), perPR(t.output, prs))
	}
	b.WriteString("\n")
}

// perPR returns total divided by prs, rounded to the nearest token.
func perPR(total, prs int) string {
	if prs == 0 {
		return "sin PR mergeado"
	}
	return fmt.Sprint(int(math.Round(float64(total) / float64(prs))))
}

// pluralRuns is n Runs, in singular if n is 1.
func pluralRuns(n int) string {
	if n == 1 {
		return "1 Run"
	}
	return fmt.Sprintf("%d Runs", n)
}

func prName(pr int) string {
	if pr == 0 {
		return "sin PR"
	}
	return fmt.Sprintf("PR #%d", pr)
}
