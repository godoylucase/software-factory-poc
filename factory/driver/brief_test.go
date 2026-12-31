package driver_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// implementerBrief runs a happy Direct Run and returns the Brief the
// Implementer received.
func implementerBrief(t *testing.T, arrange func(env *preflightEnv)) string {
	t.Helper()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	arrange(env)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := env.runtime.received(driver.RoleImplementer)
	require.Len(t, invs, 1)
	return invs[0].Brief
}

// sections returns the level-2 headings of brief, in order.
func sections(brief string) []string {
	var out []string
	for line := range strings.Lines(brief) {
		if h, ok := strings.CutPrefix(strings.TrimRight(line, "\n"), "## "); ok {
			out = append(out, h)
		}
	}
	return out
}

// section returns the text of the level-2 section called name.
func section(t *testing.T, brief, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(brief, "\n## "+name+"\n")
	require.True(t, ok, "section %s in:\n%s", name, brief)
	// The prompt of the Role has level-2 headings of its own, so a section
	// ends at the next fixed section.
	next := len(rest)
	for _, fixed := range []string{"Attempt", "Ticket", "Issue padre", agreementsSection, answersSection, "Punto fijo", gateSection, reviewModeSection, "Behavior Changes", "Falla", "Context pointers", autonomySection} {
		if i := strings.Index(rest, "\n## "+fixed+"\n"); i >= 0 && i < next && fixed != name {
			next = i
		}
	}
	return rest[:next]
}

func TestBrief_HasTheFixedSectionsInOrder(t *testing.T) {
	t.Parallel()

	brief := implementerBrief(t, func(*preflightEnv) {})

	var fixed []string
	for _, s := range sections(brief) {
		switch s {
		case "Role", "Attempt", "Ticket", "Issue padre", "Falla", "Context pointers", autonomySection:
			fixed = append(fixed, s)
		}
	}
	require.Equal(t, []string{"Role", "Attempt", "Ticket", "Issue padre", "Falla", "Context pointers", autonomySection}, fixed)
	require.Contains(t, section(t, brief, "Attempt"), "1 de 3", "Attempt and the Attempts of the config")
	require.Contains(t, section(t, brief, "Ticket"), "#42: Algo")
	require.Contains(t, section(t, brief, "Ticket"), "- Tests externos.", "the body of the ticket, read by the Driver")
	require.Contains(t, section(t, brief, "Issue padre"), "#42")
	require.Contains(t, section(t, brief, "Falla"), "Ninguna")
}

// contextPointersOf returns the paths of the Context pointers section of
// brief, in order.
func contextPointersOf(t *testing.T, brief string) []string {
	t.Helper()
	matches := regexp.MustCompile("(?m)^- `([^`]+)`$").FindAllStringSubmatch(section(t, brief, "Context pointers"), -1)
	paths := make([]string, 0, len(matches))
	for _, m := range matches {
		paths = append(paths, m[1])
	}
	return paths
}

func TestBrief_ContextPointersDefaultToAgentsMDCodingStandardsAndGlossary(t *testing.T) {
	t.Parallel()

	brief := implementerBrief(t, func(*preflightEnv) {})

	require.Equal(t, []string{"AGENTS.md", "CODING_STANDARDS.md", "GLOSSARY.md"}, contextPointersOf(t, brief))
}

func TestBrief_TheThreeRolesGetTheContextPointersOfTheConfigInOrder(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	want := []string{"AGENTS.md", "docs/STYLE.md", "GLOSSARY-MAP.md"}
	env.opts.ConfigPath = writeConfig(t, strings.Replace(configWith(env.runtimeExe, ""), `"attempts":`,
		`"context_pointers": ["AGENTS.md", "docs/STYLE.md", "GLOSSARY-MAP.md"], "attempts":`, 1))
	// The preflight checks that every context pointer is on the base.
	require.NoError(t, os.MkdirAll(filepath.Join(env.repo.dir, "docs"), 0o750))
	env.repo.commitFile(t, "docs/STYLE.md", "# Estilo\n", "docs: estilo")
	env.repo.commitFile(t, "GLOSSARY-MAP.md", "# Mapa\n", "docs: mapa")
	runGit(t, env.repo.dir, "push", "origin", "main")
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		invs := env.runtime.received(role)
		require.NotEmpty(t, invs, "invoked the %s", role)
		for _, inv := range invs {
			require.Equal(t, want, contextPointersOf(t, inv.Brief), "the context pointers of the %s", role)
		}
	}
}

// The prompts of the Roles talk about the standards the context pointers
// point at, not about a fixed file.
func TestBrief_PromptsDoNotNameAFixedStandardsFile(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		prompt := section(t, env.runtime.received(role)[0].Brief, "Role")
		require.NotContains(t, prompt, "CODING_STANDARDS.md", "the prompt of the %s", role)
		require.Contains(t, prompt, "context pointers", "the prompt of the %s", role)
	}
}

func TestBrief_DoesNotCopyTheRepoNorCarryOtherTicketsOrTheStateOfTheRun(t *testing.T) {
	t.Parallel()

	brief := implementerBrief(t, func(env *preflightEnv) {
		env.repo.commitFile(t, "AGENTS.md", clientFiles["AGENTS.md"]+"regla-que-no-se-copia\n", "docs: AGENTS.md")
		runGit(t, env.repo.dir, "push", "origin", "main")
		env.github.addIssue(driver.Issue{Number: 43, Title: "Ticket ajeno", Body: "cuerpo-ajeno", Labels: []string{"ready-for-agent"}})
	})

	require.NotContains(t, brief, "regla-que-no-se-copia", "repo files go as paths")
	require.NotContains(t, brief, "Ticket ajeno")
	require.NotContains(t, brief, "cuerpo-ajeno")
	require.NotContains(t, brief, "<!-- factory:run-summary -->", "no state of the Run")
	require.NotContains(t, brief, "Run Summary")
}

func TestBrief_PromptOfTheImplementer(t *testing.T) {
	t.Parallel()

	role := section(t, implementerBrief(t, func(*preflightEnv) {}), "Role")

	require.Contains(t, role, "**Implementer**")
	agents := strings.Index(role, "`AGENTS.md`")
	require.GreaterOrEqual(t, agents, 0, "names AGENTS.md")
	require.Contains(t, role, "los estándares que apuntan los context pointers", "decides with the standards of the context pointers")
	require.Contains(t, role, "`tdd`")
	require.Contains(t, role, "un test que falla si ese comportamiento falta", "every behavior of the spec has a test")
	require.Contains(t, role, "test que pasaría con una implementación vacía no cuenta", "every behavior of the spec has a test")
	require.Contains(t, role, "Si un estándar pide preguntar")
	require.Contains(t, role, "`open_question`")
	for _, forbidden := range []string{"git commit", "git checkout", "git reset", "git stash", "git merge", "git push", "gh", "etiquetas"} {
		require.Contains(t, role, forbidden, "lists the forbidden side effect %s", forbidden)
	}
}

// The rules every Implementer follows travel in its prompt, once each.
func TestBrief_PromptOfTheImplementer_CarriesTheRulesOfTheRole(t *testing.T) {
	t.Parallel()

	role := section(t, implementerBrief(t, func(*preflightEnv) {}), "Role")

	for rule, text := range map[string]string{
		"seams already agreed":      "Los seams de las *Testing Decisions* del issue ya están acordados",
		"only what the ticket asks": "Cambiá solo lo que pide tu ticket: lo que corresponde a otro ticket del **Breakdown** queda para ese ticket.",
		"ticket already covered":    "Si tu ticket ya está cubierto, no cambies nada y decilo en el **Report**.",
		"contradicting tickets":     "Cuando dos tickets se contradicen, o tu ticket",
		"contradicting integrated":  "lo ya integrado, devolvé `open_question` con las dos ",                                       // the two versions; the word trips misspell
		"Gate before done":          "Antes de devolver `done`, corré `make factory-gate`, el **Gate** del ticket, además de los ", // and the quality commands of AGENTS.md; the word trips misspell
		"quality commands":          " de calidad que pide `AGENTS.md`.",
	} {
		require.Equal(t, 1, strings.Count(role, text), "carries the rule %q once", rule)
	}
}

// The commands that the permissions admit are a single make or git, as is, so
// the prompts say that exact shape instead of letting the agent find it out.
const commandShape = "Cada comando de Bash es un solo `make <target>` o un `git` de lectura, tal cual, " +
	"sin `cd`, `;`, `&&`, tuberías ni redirecciones."

// readOnlyCommandShape is commandShape for a Role that does not edit, which
// does not run make: only a git that reads.
const readOnlyCommandShape = "Cada comando de Bash es un solo `git` de lectura, tal cual, " +
	"sin `cd`, `;`, `&&`, tuberías ni redirecciones."

// seenCommandsOnly is the rule of the Report that keeps a Role from naming a
// command whose result it did not see.
const seenCommandsOnly = "En `summary` nombrá solo los comandos cuyo resultado viste."

func TestBrief_PromptOfTheImplementer_SaysTheShapeOfTheCommandsAndToNameOnlyTheSeenOnes(t *testing.T) {
	t.Parallel()

	role := section(t, implementerBrief(t, func(*preflightEnv) {}), "Role")

	require.Equal(t, 1, strings.Count(role, commandShape), "says the shape of the commands once")
	require.Contains(t, role, "Para editar usás Edit y Write.", "says how to edit")
	_, report, ok := strings.Cut(role, "\n## Report\n")
	require.True(t, ok, "has a section Report")
	require.Contains(t, report, seenCommandsOnly, "the Report names only the commands whose result was seen")
}

// The prompts of the Roles serve any project: they name nothing of this one.
func TestBrief_PromptsOfTheRolesDoNotDependOnThisProject(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport})
	require.NoError(t, driver.Run(t.Context(), env.opts))

	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		received := env.runtime.received(role)
		require.NotEmpty(t, received, "the %s ran", role)
		prompt := section(t, received[0].Brief, "Role")
		for _, local := range []string{"Reglas para los Roles", "reintento", "rehidratación", "pr-title", "release-please", "#59"} {
			require.NotContains(t, prompt, local, "the prompt of the %s names %q", role, local)
		}
	}
}
