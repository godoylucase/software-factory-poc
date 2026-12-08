package driver_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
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
	for _, fixed := range []string{"Attempt", "Ticket", "Issue padre", "Punto fijo", "Behavior Changes", "Falla", "Context pointers"} {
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
		case "Role", "Attempt", "Ticket", "Issue padre", "Falla", "Context pointers":
			fixed = append(fixed, s)
		}
	}
	require.Equal(t, []string{"Role", "Attempt", "Ticket", "Issue padre", "Falla", "Context pointers"}, fixed)
	require.Contains(t, section(t, brief, "Attempt"), "1 de 3", "Attempt and the Attempts of the config")
	require.Contains(t, section(t, brief, "Ticket"), "#42: Algo")
	require.Contains(t, section(t, brief, "Ticket"), "- Tests externos.", "the body of the ticket, read by the Driver")
	require.Contains(t, section(t, brief, "Issue padre"), "#42")
	require.Contains(t, section(t, brief, "Falla"), "Ninguna")
}

func TestBrief_ContextPointersArePathsWithAgentsMDFirst(t *testing.T) {
	t.Parallel()

	brief := implementerBrief(t, func(*preflightEnv) {})

	pointers := regexp.MustCompile("(?m)^- `([^`]+)`$").FindAllStringSubmatch(section(t, brief, "Context pointers"), -1)
	require.NotEmpty(t, pointers)
	require.Equal(t, "AGENTS.md", pointers[0][1])
	paths := make([]string, 0, len(pointers))
	for _, p := range pointers {
		paths = append(paths, p[1])
	}
	require.Contains(t, paths, "CODING_STANDARDS.md")
}

func TestBrief_DoesNotCopyTheRepoNorCarryOtherTicketsOrTheStateOfTheRun(t *testing.T) {
	t.Parallel()

	brief := implementerBrief(t, func(env *preflightEnv) {
		env.repo.commitFile(t, "AGENTS.md", "regla-que-no-se-copia\n", "docs: AGENTS.md")
		runGit(t, env.repo.dir, "push", "origin", "main")
		env.github.addIssue(driver.Issue{Number: 43, Title: "Ticket ajeno", Body: "cuerpo-ajeno", Labels: []string{"ready-for-agent"}})
	})

	require.NotContains(t, brief, "regla-que-no-se-copia", "repo files go as paths")
	require.NotContains(t, brief, "Ticket ajeno")
	require.NotContains(t, brief, "cuerpo-ajeno")
	require.NotContains(t, brief, "<!-- factory:run-summary -->", "no state of the Run")
	require.NotContains(t, brief, "Run Summary")
}

// The prompts of the Roles point at a section of AGENTS.md by its name.
func TestAgentsMDOfThisRepo_HasTheRulesOfTheRoles(t *testing.T) {
	t.Parallel()

	agents, err := os.ReadFile(filepath.Join("..", "..", "AGENTS.md"))
	require.NoError(t, err)

	_, rules, found := strings.Cut(string(agents), "# Reglas para los Roles\n")
	require.True(t, found, "the section the prompts name")
	rules, _, _ = strings.Cut(rules, "\n**Regla de")
	require.Contains(t, rules, "dos tickets se contradicen")
	require.Contains(t, rules, "`open_question`")
}

func TestBrief_PromptOfTheImplementer(t *testing.T) {
	t.Parallel()

	role := section(t, implementerBrief(t, func(*preflightEnv) {}), "Role")

	require.Contains(t, role, "**Implementer**")
	require.Contains(t, role, "«Reglas para los Roles»", "names the rules of the Roles in AGENTS.md")
	agents := strings.Index(role, "`AGENTS.md`")
	require.GreaterOrEqual(t, agents, 0, "names AGENTS.md")
	require.Less(t, agents, strings.Index(role, "`CODING_STANDARDS.md`"), "names AGENTS.md first")
	require.Contains(t, role, "`tdd`")
	require.Contains(t, role, "un test que falla si ese comportamiento falta", "rule of #59")
	require.Contains(t, role, "test que pasaría con una implementación vacía no cuenta", "rule of #59")
	require.Contains(t, role, "Si un estándar pide preguntar")
	require.Contains(t, role, "`open_question`")
	for _, forbidden := range []string{"git commit", "git checkout", "git reset", "git stash", "git merge", "git push", "gh", "etiquetas"} {
		require.Contains(t, role, forbidden, "lists the forbidden side effect %s", forbidden)
	}
}
