package driver

import (
	"bufio"
	"bytes"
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
	"strings"
)

// Problem is a requirement of the client contract that a repo lacks, with
// how to fix it. Both are messages for the HumanEngineer.
type Problem struct {
	// Requirement says what is missing.
	Requirement string
	// Fix says how to add it.
	Fix string
}

// The marks of the client contract that CheckClient looks for in the files.
const (
	// todoMark marks in a template what the client completes.
	todoMark = "TODO(factory):"
	// factoryDirName is the directory of the factory in the client.
	factoryDirName = "factory"
	// includeLine is the line of the Makefile that includes factory.mk.
	includeLine = "include factory/factory.mk"
	// toTicketsRule is the link of AGENTS.md to the rule of /to-tickets.
	toTicketsRule = "factory/docs/to-tickets.md"
	// stateDir is the directory of the Runs, that git has to ignore.
	stateDir = ".factory/"
	// claudeFile imports AGENTS.md for the runtime claude.
	claudeFile = "CLAUDE.md"
)

// agentsImport matches the line of CLAUDE.md that imports AGENTS.md.
var agentsImport = regexp.MustCompile(`(?m)^[ \t]*@AGENTS\.md[ \t]*$`)

// makefileNames are the names make reads by default, in its order.
var makefileNames = []string{"GNUmakefile", "makefile", "Makefile"}

// makeProbe is a goal no Makefile defines: asking make for it, with -p and
// -q, prints the database of make without running any recipe.
const makeProbe = ".factory-doctor-probe"

// CheckClient checks the part of the client contract that lives in a
// checkout: make, the files and git. dir is the checkout whose files and git
// it checks; configPath is the config of the Driver, which may live in
// another checkout. It never runs a recipe of the Makefile. It returns every
// Problem it finds, in the order of the contract, or none.
func CheckClient(ctx context.Context, dir, configPath string) []Problem {
	var problems []Problem
	problems = append(problems, checkMake(ctx, dir)...)

	cfg, cfgErr := LoadConfig(configPath)
	if cfgErr != nil {
		problems = append(problems, Problem{
			Requirement: fmt.Sprintf("`%s` es inválido: %v", filepath.Base(configPath), cfgErr),
			Fix: "corregilo, o crealo desde el template con `make -f factory/factory.mk factory-init` si no existe (ver «Config» en factory/README.md). " +
				"Los context pointers, la rama base, GitHub y el runtime se comprueban cuando sea válido",
		})
	}
	pointers := []string{firstContextPointer}
	if cfgErr == nil {
		pointers = cfg.ContextPointers
	}
	problems = append(problems, checkFiles(ctx, dir, pointers)...)

	var baseBranch string
	if cfgErr == nil {
		baseBranch = cfg.GitHub.BaseBranch
	}
	problems = append(problems, checkGit(ctx, dir, baseBranch)...)
	return problems
}

// checkMake checks that the Makefile of dir includes factory.mk and defines
// gateTarget, reading the database of make instead of running a target.
func checkMake(ctx context.Context, dir string) []Problem {
	if !slices.ContainsFunc(makefileNames, func(name string) bool { return isFile(filepath.Join(dir, name)) }) {
		return []Problem{{
			Requirement: "falta el `Makefile` en la raíz del repo",
			Fix:         "crealo desde el template con `make -f factory/factory.mk factory-init`",
		}}
	}
	db, err := makeDatabase(ctx, dir)
	if err != nil {
		return []Problem{{
			Requirement: fmt.Sprintf("make no puede leer el `Makefile`: %v", err),
			Fix:         "corregí el `Makefile` hasta que `make -n` lo lea sin errores",
		}}
	}
	var problems []Problem
	if !includesFactoryMk(dir, db) {
		problems = append(problems, Problem{
			Requirement: "el `Makefile` no incluye `factory/factory.mk`",
			Fix: fmt.Sprintf("agregá al principio del `Makefile` la línea `%s`. Mientras tanto, factory-doctor se corre con `make -f factory/factory.mk factory-doctor`",
				includeLine),
		})
	}
	if !definesTarget(db, gateTarget) {
		problems = append(problems, Problem{
			Requirement: fmt.Sprintf("el `Makefile` no define el target `%s`, el Gate del ticket", gateTarget),
			Fix: fmt.Sprintf("definí en el `Makefile` la regla `%s: <targets que verifican un cambio>` (ver «Contrato del cliente» en factory/README.md)",
				gateTarget),
		})
	}
	return problems
}

// makeDatabase returns the database make prints after reading the Makefile
// of dir. It asks for makeProbe in question mode, so make runs no recipe
// beyond the $(shell) of the Makefile itself.
func makeDatabase(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "make", "--no-print-directory", "-p", "-q", "-C", dir, makeProbe) //nolint:gosec // dir is the checkout the HumanEngineer or the Driver checks
	cmd.Env = append(withoutEnv(os.Environ(), "MAKEFLAGS", "MFLAGS", "MAKELEVEL", "MAKEOVERRIDES", "MAKEFILES"), "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return "", err
	}
	// The probe has no rule: that is the only error make may give.
	for line := range strings.SplitSeq(strings.TrimSpace(stderr.String()), "\n") {
		if line != "" && !strings.Contains(line, makeProbe) {
			return "", errors.New(strings.TrimSpace(stderr.String()))
		}
	}
	return stdout.String(), nil
}

// includesFactoryMk reports whether the Makefile of dir, as db says, read
// factory/factory.mk of dir.
func includesFactoryMk(dir, db string) bool {
	want := filepath.Join(dir, factoryDirName, "factory.mk")
	for line := range strings.SplitSeq(db, "\n") {
		list, ok := strings.CutPrefix(line, "MAKEFILE_LIST := ")
		if !ok {
			continue
		}
		for mk := range strings.FieldsSeq(list) {
			if !filepath.IsAbs(mk) {
				mk = filepath.Join(dir, mk)
			}
			if filepath.Clean(mk) == want {
				return true
			}
		}
	}
	return false
}

// definesTarget reports whether db, the database of make, has target as a
// target: make lists the names it only mentions under «# Not a target:».
func definesTarget(db, target string) bool {
	prev := ""
	sc := bufio.NewScanner(strings.NewReader(db))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, target+":") && prev != "# Not a target:" {
			return true
		}
		prev = line
	}
	return false
}

// checkFiles checks the files of the client in dir: the context pointers,
// the link of AGENTS.md to the rule of /to-tickets, the import of CLAUDE.md,
// that git ignores .factory/ and that no TODO(factory): is left.
func checkFiles(ctx context.Context, dir string, pointers []string) []Problem {
	var problems []Problem
	for _, p := range pointers {
		if !isFile(filepath.Join(dir, p)) {
			problems = append(problems, Problem{
				Requirement: fmt.Sprintf("falta `%s`, un context pointer de la config", p),
				Fix:         fmt.Sprintf("crealo (`make -f factory/factory.mk factory-init` crea los del template que falten) o sacalo de `context_pointers` en la config, salvo %s, que va siempre", firstContextPointer),
			})
		}
	}

	if agents, err := os.ReadFile(filepath.Join(dir, firstContextPointer)); err == nil && !bytes.Contains(agents, []byte(toTicketsRule)) { //nolint:gosec // a file of the client
		problems = append(problems, Problem{
			Requirement: fmt.Sprintf("`%s` no enlaza la regla de `/to-tickets` (`%s`)", firstContextPointer, toTicketsRule),
			Fix: fmt.Sprintf("pegá en `%s` la línea: - **Breakdown**: `/to-tickets` sigue la [regla de `/to-tickets` de la factory](%s), que manda sobre el paso de publicación del skill",
				firstContextPointer, toTicketsRule),
		})
	}

	claude, err := os.ReadFile(filepath.Join(dir, claudeFile)) //nolint:gosec // a file of the client
	switch {
	case err != nil:
		problems = append(problems, Problem{
			Requirement: fmt.Sprintf("falta `%s`, que importa `%s`", claudeFile, firstContextPointer),
			Fix:         "crealo desde el template con `make -f factory/factory.mk factory-init`",
		})
	case !agentsImport.Match(claude):
		problems = append(problems, Problem{
			Requirement: fmt.Sprintf("`%s` no importa `%s`", claudeFile, firstContextPointer),
			Fix:         fmt.Sprintf("pegá en `%s` una línea con `@%s`", claudeFile, firstContextPointer),
		})
	}

	if err := git(ctx, dir, "check-ignore", "--quiet", "--no-index", stateDir); err != nil {
		problems = append(problems, Problem{
			Requirement: fmt.Sprintf("git no ignora `%s`, donde van los worktrees y la auditoría de cada Run", stateDir),
			Fix:         fmt.Sprintf("pegá en `.gitignore` la línea `%s`", stateDir),
		})
	}

	return append(problems, checkTODOs(ctx, dir)...)
}

// checkTODOs returns a Problem for every file of the client in dir, outside
// factory/, that still has a TODO(factory): (see hasPendingTODO). The client
// files are the ones git does not ignore. A file it cannot read is a Problem
// too: otherwise the check would pass without having looked at it.
func checkTODOs(ctx context.Context, dir string) []Problem {
	list, err := gitOutput(ctx, dir, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return []Problem{{
			Requirement: fmt.Sprintf("no se pudieron listar los archivos del repo para buscar %s: %v", todoMark, err),
			Fix:         "corré factory-doctor en la raíz de un repo de git",
		}}
	}
	var problems []Problem
	for name := range strings.SplitSeq(list, "\x00") {
		if name == "" || strings.HasPrefix(name, factoryDirName+"/") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // a file of the client listed by git
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			problems = append(problems, Problem{
				Requirement: fmt.Sprintf("no se pudo leer `%s` para buscar %s: %v", name, todoMark, err),
				Fix:         fmt.Sprintf("dale permiso de lectura a `%s`, o hacé que git lo ignore si no es del repo", name),
			})
			continue
		}
		if !hasPendingTODO(content) {
			continue
		}
		problems = append(problems, Problem{
			Requirement: fmt.Sprintf("`%s` tiene un %s pendiente", name, todoMark),
			Fix:         fmt.Sprintf("completá lo que pide cada %s de `%s` y borrá la marca", todoMark, name),
		})
	}
	return problems
}

// hasPendingTODO reports whether content has a TODO(factory): left to
// complete. A mark right after a backtick is quoted, as in the documentation
// of a client that explains the contract (`TODO(factory):`), and is not
// pending.
func hasPendingTODO(content []byte) bool {
	mark := []byte(todoMark)
	for rest := content; ; {
		before, after, found := bytes.Cut(rest, mark)
		if !found {
			return false
		}
		if len(before) == 0 || before[len(before)-1] != '`' {
			return true
		}
		rest = after
	}
}

// checkGit checks the git of dir: origin, baseBranch in origin (unless it is
// empty) and an identity.
func checkGit(ctx context.Context, dir, baseBranch string) []Problem {
	var problems []Problem
	if err := git(ctx, dir, "remote", "get-url", "origin"); err != nil {
		problems = append(problems, Problem{
			Requirement: "el repo no tiene el remoto `origin`, donde el Driver busca la rama base y publica el Run",
			Fix:         "agregalo con `git remote add origin <url del repo en GitHub>`",
		})
	} else if baseBranch != "" {
		if err := git(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+baseBranch); err != nil {
			problems = append(problems, Problem{
				Requirement: fmt.Sprintf("`origin` no tiene la rama base `%s` (github.base_branch de la config)", baseBranch),
				Fix: fmt.Sprintf("traéla con `git fetch origin`, o subila con `git push -u origin %s`, o corregí github.base_branch en la config",
					baseBranch),
			})
		}
	}
	for _, key := range []string{"user.name", "user.email"} {
		if value, err := gitOutput(ctx, dir, "config", "--get", key); err != nil || value == "" {
			problems = append(problems, Problem{
				Requirement: fmt.Sprintf("git no tiene identidad: falta `%s`, con el que salen los commits del Run", key),
				Fix:         fmt.Sprintf("configuralo con `git config %s <valor>` (o con --global)", key),
			})
		}
	}
	return problems
}

// Checkup is what a check of the client contract finds: the Problems, which
// make it fail, and the warnings, which do not. Both are messages for the
// HumanEngineer.
type Checkup struct {
	Problems []Problem
	Warnings []string
}

// RuntimeCheck checks what the adapter of a runtime needs besides its
// executable, which CheckEnvironment already found, for the client in dir.
// Only the adapter knows how to ask its runtime.
type RuntimeCheck func(ctx context.Context, name RuntimeName, cfg RuntimeConfig, dir string) Checkup

// EnvironmentAdapters are the adapters CheckEnvironment checks GitHub and the
// runtimes through.
type EnvironmentAdapters struct {
	NewGitHub    func(GitHubConfig) GitHub
	CheckRuntime RuntimeCheck
}

// CheckEnvironment checks the part of the client contract that lives outside
// the checkout dir: that gh is authenticated, that the repository has the
// labels of the Driver, and that every runtime of the config has its
// executable and meets what its adapter checks. It writes nothing on GitHub.
// It checks nothing if the config at configPath is invalid: CheckClient
// already reports it.
func CheckEnvironment(ctx context.Context, dir, configPath string, adapters EnvironmentAdapters) Checkup {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return Checkup{}
	}
	var c Checkup
	c.Problems = append(c.Problems, checkGitHub(ctx, cfg.GitHub, adapters.NewGitHub)...)
	for _, name := range slices.Sorted(maps.Keys(cfg.Runtimes)) {
		rc := cfg.Runtimes[name]
		if _, err := exec.LookPath(rc.Executable); err != nil {
			c.Problems = append(c.Problems, Problem{
				Requirement: fmt.Sprintf("el runtime `%s` no está disponible: no se encuentra su CLI `%s` (%v)", name, rc.Executable, err),
				Fix:         fmt.Sprintf("instalalo, o corregí runtimes.%s.executable en la config", name),
			})
			continue
		}
		found := adapters.CheckRuntime(ctx, name, rc, dir)
		c.Problems = append(c.Problems, found.Problems...)
		c.Warnings = append(c.Warnings, found.Warnings...)
	}
	return c
}

// CheckContract checks the whole client contract for the checkout dir with
// the config at configPath: what CheckClient and CheckEnvironment check, in
// that order. factory-doctor runs it on the checkout of the HumanEngineer and
// the preflight on the base of the Run: both run the same checks.
func CheckContract(ctx context.Context, dir, configPath string, adapters EnvironmentAdapters) Checkup {
	problems := CheckClient(ctx, dir, configPath)
	env := CheckEnvironment(ctx, dir, configPath, adapters)
	return Checkup{Problems: append(problems, env.Problems...), Warnings: env.Warnings}
}

// MissingRequirements says how many requirements of the client contract are
// missing, for the headline of the problems that FormatProblems lists:
// factory-doctor and the preflight say it the same way.
func MissingRequirements(n int) string {
	noun := "requisitos"
	if n == 1 {
		noun = "requisito"
	}
	return fmt.Sprintf("faltan %d %s del contrato del cliente (ver «Contrato del cliente» en factory/README.md)", n, noun)
}

// FormatProblems lists problems for the HumanEngineer, one per item, each
// with its fix.
func FormatProblems(problems []Problem) string {
	var b strings.Builder
	for _, p := range problems {
		fmt.Fprintf(&b, "\n- %s.\n  Arreglo: %s.\n", p.Requirement, p.Fix)
	}
	return b.String()
}

// checkGitHub checks that gh is there and authenticated, and that the
// repository of cfg has the labels of the Driver. It does not create them.
func checkGitHub(ctx context.Context, cfg GitHubConfig, newGitHub func(GitHubConfig) GitHub) []Problem {
	if _, err := exec.LookPath(cfg.Executable); err != nil {
		return []Problem{{
			Requirement: fmt.Sprintf("no se encuentra `gh` (github.executable de la config: `%s`): %v", cfg.Executable, err),
			Fix:         "instalalo desde https://cli.github.com, o corregí github.executable en la config. Las etiquetas se comprueban cuando esté",
		}}
	}
	gh := newGitHub(cfg)
	if err := gh.CheckAuth(ctx); err != nil {
		return []Problem{{
			Requirement: fmt.Sprintf("`gh` no está autenticado: %v", err),
			Fix:         "corré `gh auth login`. Las etiquetas se comprueban cuando lo esté",
		}}
	}
	var problems []Problem
	for _, label := range []string{readyLabel, needsInfoLabel} {
		ok, err := gh.HasLabel(ctx, label)
		switch {
		case err != nil:
			problems = append(problems, Problem{
				Requirement: fmt.Sprintf("no se pudo comprobar si `%s` tiene la etiqueta `%s`: %v", cfg.Repo, label, err),
				Fix:         fmt.Sprintf("revisá que github.repo de la config sea el repo de GitHub y que `gh` tenga acceso, y volvé a correr. Si falta, creala con `gh label create %s --repo %s`", label, cfg.Repo),
			})
		case !ok:
			problems = append(problems, Problem{
				Requirement: fmt.Sprintf("el repo `%s` no tiene la etiqueta `%s` en GitHub", cfg.Repo, label),
				Fix:         fmt.Sprintf("creala con `gh label create %s --repo %s`", label, cfg.Repo),
			})
		}
	}
	return problems
}

// isFile reports whether path is a regular file.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// withoutEnv returns env without the variables in names.
func withoutEnv(env []string, names ...string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}
