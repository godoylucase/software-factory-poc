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

// The marks of the client contract that checkFiles looks for in the files.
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
	// autonomyFile is the Autonomy Policy of the client, always at the root.
	autonomyFile = "AUTONOMY.md"
)

// agentsImport matches the line of CLAUDE.md that imports AGENTS.md.
var agentsImport = regexp.MustCompile(`(?m)^[ \t]*@AGENTS\.md[ \t]*$`)

// makefileNames are the names make reads by default, in its order.
var makefileNames = []string{"GNUmakefile", "makefile", "Makefile"}

// makeProbe is a goal no Makefile defines: asking make for it, with -p and
// -q, prints the database of make without running any recipe.
const makeProbe = ".factory-doctor-probe"

// CheckContract checks the whole client contract for the checkout dir with
// the config at configPath, which may live in another checkout: the half of
// the directory (make, the files, git and the check of each runtime in dir)
// and the half of the environment (GitHub and the executable and the adapter
// of each runtime). factory-doctor runs it on the checkout of the
// HumanEngineer; the preflight runs the same halves, each once. It loads the
// config once: if it is invalid, it reports it as a Problem and checks only
// what does not need it. It never runs a recipe of the Makefile and writes
// nothing on GitHub.
func CheckContract(ctx context.Context, dir, configPath string, adapters Adapters) Checkup {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		problems := checkMake(ctx, dir)
		problems = append(problems, Problem{
			Requirement: fmt.Sprintf("`%s` es inválido: %v", filepath.Base(configPath), err),
			Fix: "corregilo, o crealo desde el template con `make -f factory/factory.mk factory-init` si no existe (ver «Config» en " + clientContractDoc + "). " +
				"Los context pointers, la rama base, GitHub y el runtime se comprueban cuando sea válido",
		})
		problems = append(problems, checkFiles(ctx, dir, []string{firstContextPointer})...)
		problems = append(problems, checkGit(ctx, dir, "")...)
		return Checkup{Problems: problems}
	}
	env := checkEnvironment(ctx, cfg, adapters.NewGitHub(cfg.GitHub), adapters.runtimes(cfg))
	directory := checkDirectory(ctx, dir, cfg, env.ready)
	// The order of the contract: make, the files and git; then GitHub; then
	// each runtime, by name, with what the environment and its Check found.
	checkup := directory.client
	checkup.Problems = append(checkup.Problems, env.github...)
	for _, name := range slices.Sorted(maps.Keys(cfg.Runtimes)) {
		checkup.Problems = append(checkup.Problems, env.runtimes[name]...)
		found := directory.runtimes[name]
		checkup.Problems = append(checkup.Problems, found.Problems...)
		checkup.Warnings = append(checkup.Warnings, found.Warnings...)
	}
	return checkup
}

// directoryCheckup is what the half of the directory of the client contract
// finds: client, what make, the files and git lack, and runtimes, what the
// Check of each runtime finds, by its name.
type directoryCheckup struct {
	client   Checkup
	runtimes map[RuntimeName]Checkup
}

// all returns every Problem and warning of c: the ones of the client and
// then the ones of each runtime, by name.
func (c directoryCheckup) all() Checkup {
	all := c.client
	for _, name := range slices.Sorted(maps.Keys(c.runtimes)) {
		all.Problems = append(all.Problems, c.runtimes[name].Problems...)
		all.Warnings = append(all.Warnings, c.runtimes[name].Warnings...)
	}
	return all
}

// checkDirectory checks the half of the client contract that lives in the
// checkout dir, with the config cfg: make, the files and git, in the order of
// the contract, and the Check of each runtime of runtimes, whose executables
// the half of the environment already found.
func checkDirectory(ctx context.Context, dir string, cfg Config, runtimes map[RuntimeName]Runtime) directoryCheckup {
	var c directoryCheckup
	c.client.Problems = append(c.client.Problems, checkMake(ctx, dir)...)
	c.client.Problems = append(c.client.Problems, checkFiles(ctx, dir, cfg.ContextPointers)...)
	c.client.Problems = append(c.client.Problems, checkGit(ctx, dir, cfg.GitHub.BaseBranch)...)
	c.runtimes = make(map[RuntimeName]Checkup, len(runtimes))
	for name, rt := range runtimes {
		c.runtimes[name] = rt.Check(ctx, dir)
	}
	return c
}

// environmentCheckup is what the half of the environment of the client
// contract finds: the Problems of GitHub, the Problems of each runtime of the
// config (no adapter, or no executable), by its name, and ready, the
// runtimes whose executable it found, the only ones the half of the
// directory checks.
type environmentCheckup struct {
	github   []Problem
	runtimes map[RuntimeName][]Problem
	ready    map[RuntimeName]Runtime
}

// problems returns every Problem of c: the ones of GitHub and then the ones
// of each runtime, by name.
func (c environmentCheckup) problems() []Problem {
	problems := slices.Clone(c.github)
	for _, name := range slices.Sorted(maps.Keys(c.runtimes)) {
		problems = append(problems, c.runtimes[name]...)
	}
	return problems
}

// checkEnvironment checks the half of the client contract that does not
// depend on a checkout, with the config cfg: that gh is authenticated through
// gh, that the repository has the labels of the Driver, and that every
// runtime of cfg has an adapter in runtimes and its executable. It writes
// nothing on GitHub.
func checkEnvironment(ctx context.Context, cfg Config, gh GitHub, runtimes map[RuntimeName]Runtime) environmentCheckup {
	c := environmentCheckup{
		github:   checkGitHub(ctx, cfg.GitHub, gh),
		runtimes: map[RuntimeName][]Problem{},
		ready:    make(map[RuntimeName]Runtime, len(runtimes)),
	}
	for name, rc := range cfg.Runtimes {
		rt, ok := runtimes[name]
		if !ok {
			c.runtimes[name] = []Problem{{
				Requirement: fmt.Sprintf("el runtime `%s` no tiene adapter", name),
				Fix:         "sacalo de runtimes en la config",
			}}
			continue
		}
		if _, err := exec.LookPath(rc.Executable); err != nil {
			c.runtimes[name] = []Problem{{
				Requirement: fmt.Sprintf("el runtime `%s` no está disponible: no se encuentra su CLI `%s` (%v)", name, rc.Executable, err),
				Fix:         fmt.Sprintf("instalalo, o corregí runtimes.%s.executable en la config", name),
			}}
			continue
		}
		c.ready[name] = rt
	}
	return c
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
			Fix: fmt.Sprintf("definí en el `Makefile` la regla `%s: <targets que verifican un cambio>` (ver %s)",
				gateTarget, clientContractDoc),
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
// the Autonomy Policy, the link of AGENTS.md to the rule of /to-tickets, the
// import of CLAUDE.md, that git ignores .factory/ and that no TODO(factory):
// is left. The Autonomy Policy is a requirement of its own, whether the
// context pointers list it or not.
func checkFiles(ctx context.Context, dir string, pointers []string) []Problem {
	var problems []Problem
	for _, p := range pointers {
		if filepath.Clean(p) == autonomyFile {
			continue
		}
		if !isFile(filepath.Join(dir, p)) {
			problems = append(problems, Problem{
				Requirement: fmt.Sprintf("falta `%s`, un context pointer de la config", p),
				Fix:         fmt.Sprintf("crealo (`make -f factory/factory.mk factory-init` crea los del template que falten) o sacalo de `context_pointers` en la config, salvo %s, que va siempre", firstContextPointer),
			})
		}
	}

	if !isFile(filepath.Join(dir, autonomyFile)) {
		problems = append(problems, Problem{
			Requirement: fmt.Sprintf("falta `%s`, la Autonomy Policy: qué decide solo un Atomic Agent durante un Run y qué le pregunta al HumanEngineer", autonomyFile),
			Fix:         "crealo desde el template con `make -f factory/factory.mk factory-init` y commitealo en la rama base",
		})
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

// clientContractDoc is the document of the client contract, as a path from
// the root of the client, that the messages of factory-doctor and the
// preflight point to.
const clientContractDoc = "factory/docs/referencia/contrato-del-cliente.md"

// MissingRequirements says how many requirements of the client contract are
// missing, for the headline of the problems that FormatProblems lists:
// factory-doctor and the preflight say it the same way.
func MissingRequirements(n int) string {
	noun := "requisitos"
	if n == 1 {
		noun = "requisito"
	}
	return fmt.Sprintf("faltan %d %s del contrato del cliente (ver %s)", n, noun, clientContractDoc)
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

// checkGitHub checks that gh, the GitHub adapter of cfg, is there and
// authenticated, and that the repository of cfg has the labels of the
// Driver. It does not create them.
func checkGitHub(ctx context.Context, cfg GitHubConfig, gh GitHub) []Problem {
	if _, err := exec.LookPath(cfg.Executable); err != nil {
		return []Problem{{
			Requirement: fmt.Sprintf("no se encuentra `gh` (github.executable de la config: `%s`): %v", cfg.Executable, err),
			Fix:         "instalalo desde https://cli.github.com, o corregí github.executable en la config. Las etiquetas se comprueban cuando esté",
		}}
	}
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
