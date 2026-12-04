package driver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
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
	// it is already in the remote, origin/main if not.
	base string
}

// preflight decides whether the Run of opts.Issue can start. It fails closed
// and publishes nothing: it does not create branches nor write on GitHub.
func preflight(ctx context.Context, opts Options) (runSetup, error) {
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
	if len(issue.SubIssues) > 0 {
		return runSetup{}, preflightErr("el issue #%d tiene sub-issues (%s): esta versión del Driver solo hace Direct Runs", issue.Number, issueRefs(issue.SubIssues))
	}
	breakdown := filepath.Join(opts.RepoDir, ".factory", fmt.Sprintf("issue-%d", issue.Number), "tickets.json")
	if _, err := os.Stat(breakdown); err == nil {
		return runSetup{}, preflightErr("el issue #%d tiene un Breakdown local (%s): esta versión del Driver solo hace Direct Runs", issue.Number, breakdown)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return runSetup{}, preflightErr("no se pudo comprobar el Breakdown local %s: %v", breakdown, err)
	}

	base, err := checkGateOnBase(ctx, opts.RepoDir, issue.Number, cfg.Gate)
	if err != nil {
		return runSetup{}, err
	}
	return runSetup{cfg: cfg, github: gh, runtime: rt, runtimeName: runtime, issue: issue, base: base}, nil
}

// checkGateOnBase runs the Gate of the ticket on the base of the Run (the
// branch of the Run if it is already in the remote, origin/main if not) in a
// detached worktree that it removes before returning. It returns the base.
func checkGateOnBase(ctx context.Context, repoDir string, issue int, gate GateConfig) (string, error) {
	if err := git(ctx, repoDir, "fetch", "--quiet", "--prune", "origin"); err != nil {
		return "", preflightErr("no se pudo hacer git fetch de origin: %v", err)
	}
	base := mainBranch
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

	failure, err := runGate(ctx, worktree, gate, filepath.Join(issueDir, "preflight"))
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
