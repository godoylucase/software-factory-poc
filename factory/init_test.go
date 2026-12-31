package factory_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// clientTemplates maps every client file that factory-init creates to the
// template it comes from, relative to templates/.
var clientTemplates = map[string]string{
	"Makefile":                           "Makefile",
	"factory.json":                       "factory.json",
	"AGENTS.md":                          "AGENTS.md",
	"CODING_STANDARDS.md":                "CODING_STANDARDS.md",
	"GLOSSARY.md":                        "GLOSSARY.md",
	"AUTONOMY.md":                        "AUTONOMY.md",
	"CLAUDE.md":                          "CLAUDE.md",
	".gitignore":                         "gitignore",
	".github/ISSUE_TEMPLATE/factory.yml": "issue-form.yml",
}

// todoMark is the mark of what the client completes in a template.
const todoMark = "TODO(factory):"

// The lines factory-init shows for an existing file that lacks them.
const (
	includeLine = "include factory/factory.mk"
	ignoreLine  = ".factory/"
	ruleLink    = "factory/docs/to-tickets.md"
	importLine  = "@AGENTS.md"
)

// runInit runs make -f factory/factory.mk factory-init in client, with the
// environment of the test without the variables of make plus extra.
func runInit(t *testing.T, client string, extra ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "make", "--no-print-directory", "-f", "factory/factory.mk", "factory-init")
	cmd.Dir = client
	cmd.Env = append(withoutMakeVars(os.Environ()), extra...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// withoutMakeVars returns env without the variables that make passes to its
// recipes.
func withoutMakeVars(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(makeVars, name)
	})
}

// newDeployedRepo creates a git repo with this factory deployed in factory/
// and nothing else, and returns its root.
func newDeployedRepo(t *testing.T) string {
	t.Helper()
	client := newRepo(t)
	git(t, client, "commit", "-q", "--allow-empty", "-m", "chore: inicio")
	out, err := runDeploy(t, ".", client)
	require.NoError(t, err, out)
	return client
}

// template reads the template name of this factory.
func template(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("templates", name)) //nolint:gosec // name is a template of this factory
	require.NoError(t, err)
	return string(content)
}

func TestFactoryInit_CreatesEveryClientFileInARepoWithoutThem(t *testing.T) {
	t.Parallel()
	client := newDeployedRepo(t)
	state := repoState(t, client)

	out, err := runInit(t, client)
	require.NoError(t, err, out)

	files := outside(tree(t, client))
	require.ElementsMatch(t, mapsKeys(clientTemplates), mapsKeys(files))
	for name, tmpl := range clientTemplates {
		require.Equal(t, template(t, tmpl), files[name], name)
		require.Contains(t, out, name, "factory-init nombra cada archivo que crea")
	}
	require.Equal(t, state, repoState(t, client), "factory-init no commitea ni toca el índice")
}

func TestFactoryInit_MarksWhatTheClientCompletes(t *testing.T) {
	t.Parallel()
	toComplete := []string{"Makefile", "factory.json", "AGENTS.md", "CODING_STANDARDS.md"}
	for name, tmpl := range clientTemplates {
		if slices.Contains(toComplete, name) {
			require.Contains(t, template(t, tmpl), todoMark, name)
		} else {
			require.NotContains(t, template(t, tmpl), todoMark, name)
		}
	}
}

func TestFactoryInit_TheAutonomyPolicyIsInItsOwnFile(t *testing.T) {
	t.Parallel()
	policy := "\n" + template(t, "AUTONOMY.md")
	for _, section := range []string{"# Autonomía", "## Decidir y contarlo", "## Preguntar siempre", "## Ante la duda"} {
		require.Contains(t, policy, "\n"+section+"\n", "el template de AUTONOMY.md tiene %q", section)
	}
	require.NotContains(t, template(t, "CODING_STANDARDS.md"), "Cuándo preguntar", "cuándo preguntar va en AUTONOMY.md")
	require.Contains(t, template(t, "AGENTS.md"), "AUTONOMY.md", "el template de AGENTS.md manda a AUTONOMY.md")
}

func TestFactoryInit_TheGateOfTheTemplateFailsUntilCompleted(t *testing.T) {
	t.Parallel()
	client := newDeployedRepo(t)
	out, err := runInit(t, client)
	require.NoError(t, err, out)

	gate := exec.CommandContext(t.Context(), "make", "--no-print-directory", "factory-gate")
	gate.Dir = client
	gate.Env = withoutMakeVars(os.Environ())
	gateOut, err := gate.CombinedOutput()

	require.Error(t, err, string(gateOut))
	require.Contains(t, string(gateOut), todoMark)

	makefile := filepath.Join(client, "Makefile")
	content, err := os.ReadFile(makefile) //nolint:gosec // the Makefile of the client of the test
	require.NoError(t, err)
	var completed []string
	for line := range strings.SplitSeq(string(content), "\n") {
		if !strings.Contains(line, todoMark) {
			completed = append(completed, line)
		}
	}
	writeFile(t, client, "Makefile", strings.Join(completed, "\n"))

	gate = exec.CommandContext(t.Context(), "make", "--no-print-directory", "factory-gate")
	gate.Dir = client
	gate.Env = withoutMakeVars(os.Environ())
	gateOut, err = gate.CombinedOutput()
	require.NoError(t, err, "sin las líneas TODO(factory):, factory-gate da verde\n%s", gateOut)
}

func TestFactoryInit_NeverChangesAnExistingFile(t *testing.T) {
	t.Parallel()
	client := newDeployedRepo(t)
	existing := map[string]string{
		"Makefile":                           "all:\n\t@echo cliente\n",
		"factory.json":                       "{\"propia\": true}\n",
		"AGENTS.md":                          "# Proyecto\n",
		"CODING_STANDARDS.md":                "# Estándares propios\n",
		"GLOSSARY.md":                        "# Glosario propio\n",
		"AUTONOMY.md":                        "# Autonomía propia\n",
		"CLAUDE.md":                          "Instrucciones propias.\n",
		".gitignore":                         "/out/\n",
		".github/ISSUE_TEMPLATE/factory.yml": "name: propio\n",
	}
	for name, content := range existing {
		writeFile(t, client, name, content)
	}

	out, err := runInit(t, client)
	require.NoError(t, err, out)

	require.Equal(t, existing, outside(tree(t, client)))
	for _, line := range []string{includeLine, ignoreLine, ruleLine(t), importLine} {
		require.Contains(t, out, line, "factory-init muestra la línea que falta")
	}
}

// ruleLine is the line of the template of AGENTS.md that links the rule of
// /to-tickets: the one factory-init and factory-doctor show to paste.
func ruleLine(t *testing.T) string {
	t.Helper()
	for line := range strings.SplitSeq(template(t, "AGENTS.md"), "\n") {
		if strings.Contains(line, ruleLink) {
			return line
		}
	}
	require.FailNow(t, "el template de AGENTS.md no enlaza "+ruleLink)
	return ""
}

func TestFactoryInit_ShowsOnlyTheLinesThatAreMissing(t *testing.T) {
	t.Parallel()
	client := newDeployedRepo(t)
	writeFile(t, client, "Makefile", "SHELL := /bin/bash\n"+includeLine+"\n")
	writeFile(t, client, ".gitignore", "/out/\n/.factory/\n")
	writeFile(t, client, "AGENTS.md", "# Proyecto\n\nVer la [regla](factory/docs/to-tickets.md).\n")
	writeFile(t, client, "CLAUDE.md", "Contexto.\n\n@AGENTS.md\n")

	out, err := runInit(t, client)
	require.NoError(t, err, out)

	for _, line := range []string{includeLine, ruleLink, importLine} {
		require.NotContains(t, out, line)
	}
	require.NotContains(t, out, "\n"+ignoreLine)
}

func TestFactoryInit_IsIdempotent(t *testing.T) {
	t.Parallel()
	client := newDeployedRepo(t)
	writeFile(t, client, "Makefile", "all:\n\t@echo cliente\n")

	first, err := runInit(t, client)
	require.NoError(t, err, first)
	after := tree(t, client)
	state := repoState(t, client)

	second, err := runInit(t, client)
	require.NoError(t, err, second)

	require.Equal(t, after, tree(t, client))
	require.Equal(t, state, repoState(t, client))
	require.Contains(t, second, includeLine, "la segunda corrida vuelve a mostrar la línea que sigue faltando")
	require.NotContains(t, second, "AGENTS.md creado", "la segunda corrida no crea nada")
}

// referenceSection matches the section of a document of the factory that a
// message names, as «<section>» en factory/<document>.
var referenceSection = regexp.MustCompile(`«([^»]+)» en factory/(\S+\.md)`)

func TestFactoryInit_NamesASectionThatTheReferenceHas(t *testing.T) {
	t.Parallel()
	client := newDeployedRepo(t)

	out, err := runInit(t, client)
	require.NoError(t, err, out)

	m := referenceSection.FindStringSubmatch(out)
	require.NotNil(t, m, "factory-init dice dónde está el detalle de los archivos del cliente\n%s", out)
	doc, err := os.ReadFile(filepath.FromSlash(m[2]))
	require.NoError(t, err, "factory-init nombra %s", m[2])
	require.Contains(t, headingAnchors(string(doc)), headingAnchors("## " + m[1])[0],
		"%s tiene la sección «%s» que nombra factory-init", m[2], m[1])
}

func TestFactoryInit_SaysWhenGoIsMissingAndStillCreatesTheFiles(t *testing.T) {
	t.Parallel()
	client := newDeployedRepo(t)
	// A PATH with only the tools that factory-init uses, without go.
	bin := t.TempDir()
	for _, tool := range []string{"bash", "mkdir", "cp"} {
		path, err := exec.LookPath(tool)
		require.NoError(t, err)
		require.NoError(t, os.Symlink(path, filepath.Join(bin, tool)))
	}

	out, err := runInit(t, client, "PATH="+bin)

	require.NoError(t, err, out)
	require.Contains(t, out, "necesita Go")
	require.FileExists(t, filepath.Join(client, "AGENTS.md"))
}

func TestFactoryInit_DoesNotTouchGitHubNorStopOnTheRunMark(t *testing.T) {
	t.Parallel()
	client := newDeployedRepo(t)
	bin := t.TempDir()
	called := filepath.Join(t.TempDir(), "gh-called")
	fakeGH := "#!/bin/sh\necho \"$@\" >> '" + called + "'\nexit 1\n"
	require.NoError(t, os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeGH), 0o700)) //nolint:gosec // the fake gh must be executable

	out, err := runInit(t, client, "FACTORY_RUN=7", "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	require.NoError(t, err, out)
	require.FileExists(t, filepath.Join(client, "AGENTS.md"))
	require.NoFileExists(t, called, "factory-init no llama a gh")
}
