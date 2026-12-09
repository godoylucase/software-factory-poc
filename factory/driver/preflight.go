package driver

import (
	"context"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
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
	rc, ok := cfg.Runtimes[runtime]
	if !ok {
		return runSetup{}, preflightErr("FACTORY_RUNTIME=%q no es un runtime declarado en la config (válidos: %s)",
			runtime, runtimeList(slices.Sorted(maps.Keys(cfg.Runtimes))))
	}
	if _, err := exec.LookPath(rc.Executable); err != nil {
		return runSetup{}, preflightErr("el runtime %q no está disponible: no se encuentra el ejecutable %q (%v). Instalalo o corregí runtimes.%s.executable en la config",
			runtime, rc.Executable, err, runtime)
	}

	rt, err := opts.NewRuntime(runtime, rc)
	if err != nil {
		return runSetup{}, preflightErr("el runtime %q no está disponible: %v", runtime, err)
	}

	gh := opts.NewGitHub(cfg.GitHub)
	if err := gh.CheckAuth(ctx); err != nil {
		return runSetup{}, preflightErr("gh no está autenticado (%v). Corré `gh auth login` y volvé a correr", err)
	}

	issue, err := gh.Issue(ctx, opts.Issue)
	if err != nil {
		return runSetup{}, preflightErr("no se pudo leer el issue #%d: %v", opts.Issue, err)
	}
	if !slices.Contains(issue.Labels, readyLabel) {
		return runSetup{}, preflightErr("el issue #%d no tiene la etiqueta %s: triagealo antes de correr la factory", issue.Number, readyLabel)
	}
	if !testingDecisions.MatchString(issue.Body) {
		return runSetup{}, preflightErr("el issue #%d no tiene la sección Testing Decisions: un Run no arranca sin los seams acordados", issue.Number)
	}
	bd, err := findBreakdown(ctx, gh, opts.RepoDir, issue.Number)
	if err != nil {
		return runSetup{}, err
	}

	base, err := checkBase(ctx, opts, cfg, log)
	if err != nil {
		return runSetup{}, err
	}
	return runSetup{cfg: cfg, github: gh, runtime: rt, runtimeName: runtime, issue: issue, base: base, breakdown: bd}, nil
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
	path := ticketsPath(repoDir, issue)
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
// worktree that it removes before returning: first the client contract, as
// factory-doctor checks it, and then the Gate of the ticket. The contract is
// checked on the base, which is what the Atomic Agents read, with the config
// of the checkout. It returns the base.
func checkBase(ctx context.Context, opts Options, cfg Config, log *runLog) (string, error) {
	repoDir, issue, gate := opts.RepoDir, opts.Issue, cfg.Gate
	if err := git(ctx, repoDir, "fetch", "--quiet", "--prune", "origin"); err != nil {
		return "", preflightErr("no se pudo hacer git fetch de origin: %v", err)
	}
	base := cfg.baseRef()
	runBranch := fmt.Sprintf("origin/factory/issue-%d", issue)
	if err := git(ctx, repoDir, "rev-parse", "--verify", "--quiet", "refs/remotes/"+runBranch); err == nil {
		base = runBranch
	}

	issueDir := filepath.Join(repoDir, ".factory", fmt.Sprintf("issue-%d", issue))
	worktree := filepath.Join(issueDir, "worktrees", "preflight")
	if err := removeWorktree(ctx, repoDir, worktree); err != nil {
		return "", preflightErr("no se pudo limpiar el worktree del preflight %s: %v", worktree, err)
	}
	if err := git(ctx, repoDir, "worktree", "add", "--quiet", "--detach", worktree, base); err != nil {
		return "", preflightErr("no se pudo crear el worktree del preflight sobre %s: %v", base, err)
	}
	defer func() { _ = removeWorktree(context.WithoutCancel(ctx), repoDir, worktree) }()

	checkup := CheckContract(ctx, worktree, opts.ConfigPath, EnvironmentAdapters{NewGitHub: opts.NewGitHub, CheckRuntime: opts.CheckRuntime})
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
	logDir := func(n int) string { return filepath.Join(issueDir, "preflight", strconv.Itoa(n)) }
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

func issueRefs(numbers []int) string {
	refs := make([]string, len(numbers))
	for i, n := range numbers {
		refs[i] = "#" + strconv.Itoa(n)
	}
	return strings.Join(refs, ", ")
}
