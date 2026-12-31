package driver_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// rolePrompts runs a happy Direct Run and returns the Role section of the Brief
// each Role received, by Role.
func rolePrompts(t *testing.T) map[driver.Role]string {
	t.Helper()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	prompts := map[driver.Role]string{}
	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		invs := env.runtime.received(role)
		require.NotEmpty(t, invs, "the %s was invoked", role)
		prompts[role] = section(t, invs[0].Brief, "Role")
	}
	return prompts
}

// reportSection returns the Report section of the prompt of a Role.
func reportSection(t *testing.T, prompt string) string {
	t.Helper()
	_, report, ok := strings.Cut(prompt, "\n## Report\n")
	require.True(t, ok, "the prompt has the Report section")
	report, _, _ = strings.Cut(report, "\n## ")
	return report
}

func TestPrompts_TheImplementerReturnsDoneWhenOnlyAVerificationIsStillRunning(t *testing.T) {
	t.Parallel()

	prompt := rolePrompts(t)[driver.RoleImplementer]

	rule := "Si el ticket está implementado y lo único pendiente es un comando de verificación que sigue corriendo, devolvé `done` y decí en el `summary` qué resultado no viste"
	require.Contains(t, prompt, rule)
	require.Contains(t, prompt, "Eso no es `blocked`: el **Driver** corre el **Gate** por su cuenta")
	require.Contains(t, prompt, "Un **Gate** que terminó en rojo no es `done`")
	report := reportSection(t, prompt)
	require.Contains(t, report, "`done` si el ticket está implementado y el **Gate** da verde o sigue corriendo sin haber terminado en rojo",
		"the definition of status agrees with the rule")
}

func TestPrompts_TheImplementerAndTheReviewerUseGitGrepWithoutContextNorGlobs(t *testing.T) {
	t.Parallel()

	prompts := rolePrompts(t)

	rule := "Usá `git grep` sin `-A`, `-B` ni `-C` y sin globs en las rutas: para ver el contexto de un resultado, abrí el archivo con `Read`."
	require.Contains(t, prompts[driver.RoleImplementer], rule, "the Implementer")
	require.Contains(t, prompts[driver.RoleReviewer], rule, "the Reviewer")
	require.Contains(t, prompts[driver.RoleReviewer], "Pasale esta regla de `git grep` a cada subagente que lances", "the Reviewer passes it to its subagents")
}

func TestPrompts_EveryRoleWritesTheReportInTheLanguageOfTheTicket(t *testing.T) {
	t.Parallel()

	for role, prompt := range rolePrompts(t) {
		require.Contains(t, reportSection(t, prompt), "Los textos del **Report** van en el idioma del ticket", "the %s", role)
	}
}
