package driver

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// readyLabel is the label an issue needs to start a Run.
const readyLabel = "ready-for-agent"

// needsInfoLabel is the label of an issue with an open question of spec.
const needsInfoLabel = "needs-info"

// testingDecisions matches the heading of the Testing Decisions section.
var testingDecisions = regexp.MustCompile(`(?mi)^#{1,6}[ \t]+Testing Decisions[ \t]*$`)

// runSetup is what a passed preflight hands to the rest of the Run:
// the config, the adapters, the issue and the base of the Run.
type runSetup struct {
	cfg         Config
	github      GitHub
	runtime     Runtime
	runtimeName RuntimeName
	issue       Issue
	// base is the remote branch the Run starts from: the branch of the Run if
	// it is already in the remote, the base branch of the config if not.
	base string
	// breakdown is the Breakdown of the issue; nil for a Direct Run.
	breakdown *breakdown
	// ws names what the Run leaves in the checkout.
	ws workspace.Issue
	// worktrees creates and removes the worktrees of the Run.
	worktrees *worktrees
	// comments keeps what the Briefs take from the comments of each issue,
	// read once per start: the preflight reads the ones of the issue and of
	// its open sub-issues.
	comments *commentsCache
}

// preflight decides whether the Run of opts.Issue can start. It fails closed
// and publishes nothing: it does not create branches nor write on GitHub. It
// logs on log the warnings of the client contract, which do not stop it.
func preflight(ctx context.Context, opts Options, log *runLog) (runSetup, error) {
	cfg, err := LoadConfig(opts.ConfigPath)
	if err != nil {
		return runSetup{}, preflightErr("la config del Driver es inválida: %v. Corregila y volvé a correr", err)
	}

	runtime := opts.Runtime
	if runtime == "" {
		runtime = DefaultRuntime
	}
	if _, ok := cfg.Runtimes[runtime]; !ok {
		return runSetup{}, preflightErr("FACTORY_RUNTIME=%q no es un runtime declarado en la config (válidos: %s)",
			runtime, runtimeList(slices.Sorted(maps.Keys(cfg.Runtimes))))
	}

	// The half of the environment of the client contract, once, before
	// anything else reads GitHub: the half of the directory waits for the
	// base.
	gh := opts.Adapters.NewGitHub(cfg.GitHub)
	env := checkEnvironment(ctx, cfg, gh, opts.Adapters.runtimes(cfg))
	if problems := env.problems(); len(problems) > 0 {
		n := len(problems)
		return runSetup{}, preflightErr("el entorno no cumple el contrato del cliente: %s. Arreglalo y volvé a correr\n%s",
			MissingRequirements(n), FormatProblems(problems))
	}

	issue, err := gh.Issue(ctx, opts.Issue)
	if err != nil {
		return runSetup{}, preflightErr("no se pudo leer el issue #%d: %v", opts.Issue, err)
	}
	if !slices.Contains(issue.Labels, readyLabel) {
		return runSetup{}, preflightErr("el issue #%d no tiene la etiqueta %s: triagealo antes de correr la factory", issue.Number, readyLabel)
	}
	if err := checkBlockers(issue, cfg.GitHub.Repo); err != nil {
		return runSetup{}, err
	}
	comments := &commentsCache{}
	own, err := readComments(ctx, comments, gh, log, issue.Number, issue.Body)
	if err != nil {
		return runSetup{}, err
	}
	if !testingDecisions.MatchString(issue.Body) && !testingDecisions.MatchString(own.agreementsText()) {
		return runSetup{}, preflightErr("el issue #%d no tiene la sección Testing Decisions, ni en su cuerpo ni en los acuerdos del triage de sus comentarios: "+
			"un Run no arranca sin los seams acordados", issue.Number)
	}
	bd, err := findBreakdown(ctx, gh, opts.RepoDir, issue.Number)
	if err != nil {
		return runSetup{}, err
	}
	agreements := map[int]string{issue.Number: own.agreementsText()}
	for _, s := range openSubIssues(bd) {
		ic, err := readComments(ctx, comments, gh, log, s.Number, s.Body)
		if err != nil {
			return runSetup{}, err
		}
		agreements[s.Number] = ic.agreementsText()
	}
	docs := specDocs(issue, bd, agreements)
	if err := checkOutsidePaths(opts.RepoDir, docs); err != nil {
		return runSetup{}, err
	}
	if err := checkProtectedPaths(docs, runtime, env.ready[runtime].ProtectedDirs()); err != nil {
		return runSetup{}, err
	}

	wt := newWorktrees(opts.RepoDir, opts.Issue)
	base, err := checkBase(ctx, opts, cfg, env.ready, wt, log)
	if err != nil {
		return runSetup{}, err
	}
	return runSetup{
		cfg: cfg, github: gh, runtime: env.ready[runtime], runtimeName: runtime, issue: issue, base: base, breakdown: bd,
		ws: wt.ws, worktrees: wt, comments: comments,
	}, nil
}

// readComments reads into cache the comments of issue, whose body is body,
// for the checks of the preflight and the Briefs. If they cannot be read, the
// preflight stops.
func readComments(ctx context.Context, cache *commentsCache, gh GitHub, log *runLog, issue int, body string) (issueComments, error) {
	ic, err := cache.read(ctx, gh, log, issue, body)
	if err != nil {
		return issueComments{}, preflightErr("no se pudieron leer los comentarios del issue #%d, de donde salen los acuerdos del triage y las preguntas y respuestas: %v. "+
			"Volvé a correr", issue, err)
	}
	return ic, nil
}

// openSubIssues returns the sub-issues of bd that are not closed, by number;
// none for a Direct Run.
func openSubIssues(bd *breakdown) []SubIssue {
	if bd == nil {
		return nil
	}
	subs := slices.Collect(maps.Values(bd.published))
	subs = slices.DeleteFunc(subs, func(s SubIssue) bool { return s.State == StateClosed })
	slices.SortFunc(subs, func(a, b SubIssue) int { return a.Number - b.Number })
	return subs
}

// checkBlockers rejects an issue blocked by an issue that is not closed,
// whatever the reason a closed one was closed for: the Run would build on a
// base without the change it depends on. A blocker of another repo counts
// the same. It names every such blocker: as #n if it is of repo, the repo of
// the Run, and as owner/name#n if not.
func checkBlockers(issue Issue, repo string) error {
	var open []string
	for _, b := range issue.BlockedBy {
		if b.State == StateClosed {
			continue
		}
		ref := fmt.Sprintf("#%d", b.Number)
		if !strings.EqualFold(b.Repo, repo) {
			ref = b.Repo + ref
		}
		open = append(open, ref+" (abierto)")
	}
	if len(open) == 0 {
		return nil
	}
	return preflightErr("el issue #%d está bloqueado por %s. Cerrá los bloqueantes o sacá la dependencia en GitHub y volvé a correr",
		issue.Number, strings.Join(open, ", "))
}

// findBreakdown returns the Breakdown of issue: its local Breakdown, if there
// is one, and the tickets already published as its sub-issues. It returns nil
// if there is neither, for a Direct Run. It rejects an invalid local
// Breakdown and, until the Breakdown is published, sub-issues that lack the
// marker of the Driver. Once published,
// GitHub rules: a sub-issue whose marker was edited out is not an error.
func findBreakdown(ctx context.Context, gh GitHub, repoDir string, issue int) (*breakdown, error) {
	subs, err := gh.SubIssues(ctx, issue)
	if err != nil {
		return nil, preflightErr("no se pudieron leer los sub-issues del issue #%d: %v", issue, err)
	}
	path := workspace.ForIssue(repoDir, issue).Tickets()
	tickets, found, err := loadTickets(path)
	if err != nil {
		return nil, preflightErr("el Breakdown local %s es inválido: %v. Corregilo (o volvé a correr /to-tickets %d) y volvé a correr", path, err, issue)
	}
	if !found && len(subs) == 0 {
		return nil, nil //nolint:nilnil // no Breakdown means a Direct Run
	}
	_, done, err := gh.FindComment(ctx, issue, publishedMarker)
	if err != nil {
		return nil, preflightErr("no se pudo comprobar si el Breakdown del issue #%d ya está publicado: %v", issue, err)
	}
	published, unmarked := publishedTickets(issue, subs)
	if len(unmarked) > 0 && !done {
		return nil, preflightErr("el issue #%d tiene sub-issues sin el marcador del Driver (%s). Sacalos del issue y volvé a correr",
			issue, issueRefs(unmarked))
	}
	return &breakdown{tickets: tickets, published: published, unmarked: unmarked, done: done}, nil
}

// checkBase checks the base of the Run (the branch of the Run if it is
// already in the remote, the base branch of cfg if not) in a detached
// worktree that it removes before returning: first the half of the directory
// of the client contract, as factory-doctor checks it, with the runtimes
// whose executable the half of the environment found, and then the Gate of
// the ticket. The contract is checked on the base, which is what the Atomic
// Agents read, with the config of the checkout. It returns the base.
func checkBase(ctx context.Context, opts Options, cfg Config, runtimes map[RuntimeName]Runtime, wt *worktrees, log *runLog) (string, error) {
	repoDir, gate, attrs := opts.RepoDir, cfg.Gate, issueAttrs(opts.Issue)
	err := operation(ctx, log.Logger, OpFetchBase, attrs, func() error {
		return git(ctx, repoDir, "fetch", "--quiet", "--prune", "origin")
	})
	if err != nil {
		return "", preflightErr("no se pudo hacer git fetch de origin: %v", err)
	}
	base := cfg.baseRef()
	runBranch := "origin/" + wt.ws.Branch()
	if err := git(ctx, repoDir, "rev-parse", "--verify", "--quiet", "refs/remotes/"+runBranch); err == nil {
		base = runBranch
	}

	worktree, err := operationValue(ctx, log.Logger, OpCreateWorktree, attrs, func() (string, error) {
		return wt.Preflight(ctx, base)
	})
	if err != nil {
		return "", preflightWorktreeErr(base, err)
	}
	// A worktree of the preflight left behind does not stop the Run: the next
	// preflight removes it. Its Operation still ends with the error.
	defer func() {
		_ = operation(context.WithoutCancel(ctx), log.Logger, OpRemoveWorktree, attrs, func() error {
			return wt.RemovePreflight(context.WithoutCancel(ctx))
		})
	}()

	checkup := checkDirectory(ctx, worktree, cfg, runtimes).all()
	for _, w := range checkup.Warnings {
		log.WarnContext(ctx, fmt.Sprintf("aviso del contrato del cliente: %s.", w))
	}
	if n := len(checkup.Problems); n > 0 {
		return "", preflightErr("la base %s no cumple el contrato del cliente: %s. "+
			"Los Atomic Agents leen la base, no tu checkout: arreglá la base y volvé a correr. `make factory-doctor` comprueba tu checkout antes de commitear.\n%s",
			base, MissingRequirements(n), FormatProblems(checkup.Problems))
	}

	// The preflight runs before the Run Summary says the Resume of this
	// invocation: its logs go to the first folder of preflight/ no other
	// start took.
	logDir := wt.ws.PreflightGateDir
	failure, err := runGate(ctx, worktree, gate, logDir(firstFree(1, logDir)))
	if err != nil {
		return "", preflightErr("%v", err)
	}
	if failure != nil {
		return "", preflightErr("el Gate del ticket está en rojo sobre la base %s: falló `make %s` (%v). Arreglá la base antes de correr la factory. Log completo: %s\n%s",
			base, failure.target, failure.err, failure.logPath, failure.tail)
	}
	return base, nil
}

// preflightWorktreeErr is the error of the preflight for err, a failure of
// the worktree of the preflight on base.
func preflightWorktreeErr(base string, err error) error {
	e, ok := errors.AsType[*worktreeError](err)
	switch {
	case !ok:
		return preflightErr("%v", err)
	case e.add:
		return preflightErr("no se pudo crear el worktree del preflight sobre %s: %v", base, e.err)
	default:
		return preflightErr("no se pudo limpiar el worktree del preflight %s: %v", e.path, e.err)
	}
}

// absolutePath matches what looks like an absolute path: a slash and two
// segments or more, or ~/ and one segment or more, at the start of a line or
// after a blank, an opening mark, = or :. It matches in prose, between
// backticks and in code blocks alike. A slash command (/to-tickets) has a
// single segment, and the slashes of a link (https://…) do not start a
// segment.
var absolutePath = regexp.MustCompile(pathStart +
	"(~(?:/[^/\\s`'\"()\\[\\]<>]+)+|/[^/\\s`'\"()\\[\\]<>]+(?:/[^/\\s`'\"()\\[\\]<>]+)+)")

// ignoredPrefixes are the folders whose paths never count as from outside:
// scratch files and the system, which an issue names as an example, not as
// something to build with.
var ignoredPrefixes = []string{"/tmp", "/private/tmp", "/dev", "/usr"}

// specDoc is a document of the spec the preflight checks: its name, as an
// error names it, and its text.
type specDoc struct{ name, body string }

// specDocs returns the documents of the spec of issue still to build, in
// order: the issue and each ticket of bd still to build, each one followed by
// the agreements of the triage of its comments, as agreements has them by
// issue. The tickets still to build are those of the local Breakdown not yet
// published and the open sub-issues.
func specDocs(issue Issue, bd *breakdown, agreements map[int]string) []specDoc {
	docs := []specDoc{{fmt.Sprintf("el issue #%d", issue.Number), issue.Body}}
	withAgreements := func(n int) {
		if text := agreements[n]; text != "" {
			docs = append(docs, specDoc{fmt.Sprintf("un comentario del issue #%d, en los acuerdos del triage", n), text})
		}
	}
	withAgreements(issue.Number)
	if bd == nil {
		return docs
	}
	for _, t := range bd.tickets {
		if _, ok := bd.published[t.ID]; !ok {
			docs = append(docs, specDoc{fmt.Sprintf("el ticket %q de %s", t.ID, workspace.TicketsFile), t.Body})
		}
	}
	for _, s := range openSubIssues(bd) {
		docs = append(docs, specDoc{fmt.Sprintf("el ticket #%d", s.Number), s.Body})
		withAgreements(s.Number)
	}
	return docs
}

// checkOutsidePaths rejects docs, the spec of an issue, if one of them names
// an absolute path outside the checkout at repoDir that exists on the disk:
// the Atomic Agents only read the repo and the branch of the Run. A path that
// starts with ~/ is under the home of the user, and a path under
// ignoredPrefixes never counts.
func checkOutsidePaths(repoDir string, docs []specDoc) error {
	checkout, err := filepath.Abs(repoDir)
	if err != nil {
		return preflightErr("no se pudo resolver la ruta del checkout %s: %v", repoDir, err)
	}
	found := findPaths(docs, func(text string) []string { return outsidePaths(text, checkout) })
	if len(found) > 0 {
		return preflightErr("hay rutas absolutas de afuera del checkout, que los Atomic Agents no pueden leer: %s. "+
			"Lo que un ticket necesita para construirse tiene que estar en el repo, o en la rama del Run, antes de correr la factory: "+
			"traelo, nombralo con una ruta relativa al repo y volvé a correr", strings.Join(found, "; "))
	}
	return nil
}

// checkProtectedPaths rejects docs, the spec of an issue, if one of them
// names a path under one of dirs, the ProtectedDirs of runtime: an Atomic
// Agent of runtime cannot edit it, so the Run would stop when a Role has to.
func checkProtectedPaths(docs []specDoc, runtime RuntimeName, dirs []string) error {
	if len(dirs) == 0 {
		return nil
	}
	found := findPaths(docs, func(text string) []string { return protectedPaths(text, dirs) })
	if len(found) > 0 {
		return preflightErr("hay rutas que los Atomic Agents del runtime %s no pueden editar: %s. "+
			"Ese cambio lo hace el HumanEngineer, antes del Run o en un PR aparte: "+
			"sacalo del spec y volvé a correr", runtime, strings.Join(found, "; "))
	}
	return nil
}

// findPaths returns, for each of docs, the paths that paths finds in its
// text, as «<document>: <path>, <path>».
func findPaths(docs []specDoc, paths func(text string) []string) []string {
	var found []string
	for _, d := range docs {
		if ps := paths(d.body); len(ps) > 0 {
			found = append(found, d.name+": "+strings.Join(ps, ", "))
		}
	}
	return found
}

// pathStart is what may come right before a path that text names: the start
// of a line, a blank, an opening mark, = or :.
const pathStart = "(?:^|[\\s`'\"(\\[<=:])"

// pathRest is the rest of a path after its first characters: up to a blank or
// a closing mark.
const pathRest = "[^\\s`'\"()\\[\\]<>]*"

// protectedPaths returns the paths relative to the repo that text names under
// one of dirs, with or without a leading ./, once each and in the order of
// text.
func protectedPaths(text string, dirs []string) []string {
	quoted := make([]string, len(dirs))
	for i, d := range dirs {
		quoted[i] = regexp.QuoteMeta(d)
	}
	re := regexp.MustCompile(pathStart + "((?:\\./)?(?:" + strings.Join(quoted, "|") + ")" + pathRest + ")")
	var paths []string
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		p := strings.TrimRight(m[1], ".,;:!?")
		if !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	return paths
}

// outsidePaths returns the paths text names that exist outside checkout, as
// text writes them, once each and in the order of text.
func outsidePaths(text, checkout string) []string {
	var paths []string
	for _, m := range absolutePath.FindAllStringSubmatch(text, -1) {
		p := strings.TrimRight(m[1], ".,;:!?")
		if !slices.Contains(paths, p) && isOutside(p, checkout) {
			paths = append(paths, p)
		}
	}
	return paths
}

// isOutside reports whether path, absolute or under ~/, exists on the disk
// outside checkout and outside ignoredPrefixes.
func isOutside(path, checkout string) bool {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		path = filepath.Join(home, rest)
	}
	path = filepath.Clean(path)
	for _, prefix := range ignoredPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return false
		}
	}
	if rel, err := filepath.Rel(checkout, path); err == nil && filepath.IsLocal(rel) {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func issueRefs(numbers []int) string {
	refs := make([]string, len(numbers))
	for i, n := range numbers {
		refs[i] = "#" + strconv.Itoa(n)
	}
	return strings.Join(refs, ", ")
}
