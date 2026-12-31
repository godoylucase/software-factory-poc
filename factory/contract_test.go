package factory_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestClientContract_FromAnEmptyRepoToAGreenDoctor walks what a new client
// does: deploy the factory into an empty repo, create its files with
// factory-init, see factory-doctor fail only for the TODO(factory): marks,
// complete them and see it green.
func TestClientContract_FromAnEmptyRepoToAGreenDoctor(t *testing.T) {
	t.Parallel()
	client := newRepo(t)
	require.Empty(t, tree(t, client), "el repo empieza vacío")

	out, err := runDeploy(t, ".", client)
	require.NoError(t, err, out)
	out, err = runInit(t, client)
	require.NoError(t, err, out)
	require.FileExists(t, filepath.Join(client, "AUTONOMY.md"), "factory-init crea la Autonomy Policy")
	require.NotContains(t, tree(t, client)["AUTONOMY.md"], todoMark, "la Autonomy Policy no tiene nada por completar")
	// The client adjusts its policy: a second factory-init leaves it as is.
	const ownPolicy = "# Autonomía\n\nPreguntar todo.\n"
	writeFile(t, client, "AUTONOMY.md", ownPolicy)
	out, err = runInit(t, client)
	require.NoError(t, err, out)
	require.Equal(t, ownPolicy, tree(t, client)["AUTONOMY.md"], "factory-init no toca la Autonomy Policy que ya existe")

	// What lives outside the checkout: the fakes of gh and claude, and origin
	// with the base branch.
	ext := newExternals(t)
	replaceInFile(t, client, "factory.json", `"executable": "gh"`, `"executable": "`+ext.gh()+`"`)
	replaceInFile(t, client, "factory.json", `"executable": "claude"`, `"executable": "`+ext.claude()+`"`)
	commitAll(t, client, "chore: factory")
	origin := filepath.Join(t.TempDir(), "origin.git")
	git(t, client, "init", "-q", "--bare", origin)
	git(t, client, "remote", "add", "origin", origin)
	git(t, client, "push", "-q", "origin", "main")

	out, err = runDoctor(t, client, "")

	require.Error(t, err, out)
	require.NotContains(t, out, doctorOK)
	pending := []string{"Makefile", "factory.json", "AGENTS.md", "CODING_STANDARDS.md"}
	for _, name := range pending {
		require.Contains(t, out, "`"+name+"` tiene un "+todoMark+" pendiente", out)
	}
	require.Equal(t, len(pending), strings.Count(out, "Arreglo:"), "solo fallan los TODO(factory):\n%s", out)

	completeTODOs(t, client)
	out, err = runDoctor(t, client, "")

	require.NoError(t, err, out)
	require.Contains(t, out, doctorOK)
}
