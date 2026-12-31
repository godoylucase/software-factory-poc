package factory_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/claudecli"
)

// doctorOK is how factory-doctor ends when the client has no problem.
const doctorOK = "factory-doctor: OK"

// runDoctor runs make factory-doctor in client, with makefile as the
// Makefile of make (the default one if empty), the environment of the test
// without the variables of make and without the global and system config of
// git, plus extra.
func runDoctor(t *testing.T, client, makefile string, extra ...string) (string, error) {
	t.Helper()
	args := []string{"--no-print-directory"}
	if makefile != "" {
		args = append(args, "-f", makefile)
	}
	cmd := exec.CommandContext(t.Context(), "make", append(args, "factory-doctor")...) //nolint:gosec // the tests choose the make arguments
	cmd.Dir = client
	cmd.Env = append(withoutMakeVars(os.Environ()), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	cmd.Env = append(cmd.Env, extra...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// completeTODOs completes every TODO(factory): of the files of client outside
// factory/: in factory.json it fills the repo of GitHub, in the rest it drops
// the lines with the mark.
func completeTODOs(t *testing.T, client string) {
	t.Helper()
	for name, content := range outside(tree(t, client)) {
		if !strings.Contains(content, todoMark) {
			continue
		}
		var kept []string
		for line := range strings.SplitSeq(content, "\n") {
			switch {
			case !strings.Contains(line, todoMark):
				kept = append(kept, line)
			case name == "factory.json":
				kept = append(kept, `    "repo": "acme/app",`)
			}
		}
		writeFile(t, client, name, strings.Join(kept, "\n"))
	}
}

// newCompleteClient creates a client that meets the contract factory-doctor
// checks: the factory deployed, the files of factory-init completed, origin
// with the base branch, an identity of git, and a config whose gh and claude
// are the fakes it returns, which meet the part of GitHub and the runtime.
func newCompleteClient(t *testing.T) (string, externals) {
	t.Helper()
	client := newDeployedRepo(t)
	out, err := runInit(t, client)
	require.NoError(t, err, out)
	completeTODOs(t, client)
	ext := newExternals(t)
	replaceInFile(t, client, "factory.json", `"executable": "gh"`, `"executable": "`+ext.gh()+`"`)
	replaceInFile(t, client, "factory.json", `"executable": "claude"`, `"executable": "`+ext.claude()+`"`)
	origin := filepath.Join(t.TempDir(), "origin.git")
	git(t, client, "init", "-q", "--bare", origin)
	git(t, client, "remote", "add", "origin", origin)
	git(t, client, "push", "-q", "origin", "main")
	return client, ext
}

// replaceInFile replaces the first old in dir/name with new, which has to be
// there.
func replaceInFile(t *testing.T, dir, name, old, replacement string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // a file of the client of the test
	require.NoError(t, err)
	replaced := strings.Replace(string(content), old, replacement, 1)
	require.NotEqual(t, string(content), replaced, "%s no tiene %q", name, old)
	writeFile(t, dir, name, replaced)
}

// dropLines rewrites dir/name without the lines that contain sub.
func dropLines(t *testing.T, dir, name, sub string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // a file of the client of the test
	require.NoError(t, err)
	var kept []string
	for line := range strings.SplitSeq(string(content), "\n") {
		if !strings.Contains(line, sub) {
			kept = append(kept, line)
		}
	}
	writeFile(t, dir, name, strings.Join(kept, "\n"))
}

func TestFactoryDoctor_FailsOnAFreshClientNamingEveryFileWithATODO(t *testing.T) {
	t.Parallel()
	client := newDeployedRepo(t)
	out, err := runInit(t, client)
	require.NoError(t, err, out)

	out, err = runDoctor(t, client, "")

	require.Error(t, err, out)
	require.NotContains(t, out, doctorOK)
	for _, name := range []string{"Makefile", "factory.json", "AGENTS.md", "CODING_STANDARDS.md"} {
		require.Contains(t, out, "`"+name+"` tiene un "+todoMark+" pendiente", out)
	}
	require.NotContains(t, out, "factory/templates", "no busca la marca en factory/")
	require.NotContains(t, out, "`GLOSSARY.md` tiene", "GLOSSARY.md no tiene la marca")
}

func TestFactoryDoctor_IsGreenOnACompleteClient(t *testing.T) {
	t.Parallel()
	client, _ := newCompleteClient(t)

	out, err := runDoctor(t, client, "")

	require.NoError(t, err, out)
	require.Contains(t, out, doctorOK)
}

func TestFactoryDoctor_IsGreenWhenTheDocumentationOfTheClientQuotesTheMark(t *testing.T) {
	t.Parallel()
	client, _ := newCompleteClient(t)
	writeFile(t, client, "docs/factory.md", "Completá cada `"+todoMark+"` de los archivos que creó factory-init.\n")

	out, err := runDoctor(t, client, "")

	require.NoError(t, err, out)
	require.Contains(t, out, doctorOK, "una marca citada entre backticks no está pendiente")
}

func TestFactoryDoctor_FailsOnAFileOfTheClientItCannotRead(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root lee un archivo sin permisos")
	}
	client, _ := newCompleteClient(t)
	writeFile(t, client, "notes.md", "notas\n")
	require.NoError(t, os.Chmod(filepath.Join(client, "notes.md"), 0o000))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(client, "notes.md"), 0o600) })

	out, err := runDoctor(t, client, "")

	require.Error(t, err, out)
	require.Contains(t, out, "no se pudo leer `notes.md`")
	require.NotContains(t, out, doctorOK)
}

func TestFactoryDoctor_ShowsTheLinkToTheRuleOfTheTemplate(t *testing.T) {
	t.Parallel()
	client, _ := newCompleteClient(t)
	dropLines(t, client, "AGENTS.md", ruleLink)

	out, err := runDoctor(t, client, "")

	require.Error(t, err, out)
	require.Contains(t, out, ruleLine(t), "la línea para pegar es la del template de AGENTS.md")
}

func TestFactoryDoctor_IsNotStoppedByTheRunMark(t *testing.T) {
	t.Parallel()
	client, _ := newCompleteClient(t)

	out, err := runDoctor(t, client, "", "FACTORY_RUN=7")

	require.NoError(t, err, out)
	require.Contains(t, out, doctorOK)
}

func TestFactoryDoctor_DoesNotRunTheGate(t *testing.T) {
	t.Parallel()
	client, _ := newCompleteClient(t)
	ran := filepath.Join(t.TempDir(), "gate-ran")
	dropLines(t, client, "Makefile", "factory-gate:")
	content, err := os.ReadFile(filepath.Join(client, "Makefile")) //nolint:gosec // the Makefile of the client of the test
	require.NoError(t, err)
	writeFile(t, client, "Makefile", string(content)+"\nfactory-gate:\n\t@touch '"+ran+"'\n\t+@touch '"+ran+"'\n")

	out, err := runDoctor(t, client, "")

	require.NoError(t, err, out)
	require.NoFileExists(t, ran, "factory-doctor no corre factory-gate")
}

func TestFactoryDoctor_DetectsEachMissingRequirement(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// remove takes a requirement away from a complete client.
		remove func(t *testing.T, client string)
		// makefile is the Makefile make reads, the client's if empty.
		makefile string
		want     string
	}{
		{
			name: "sin el include de factory.mk",
			remove: func(t *testing.T, client string) {
				t.Helper()
				dropLines(t, client, "Makefile", "include factory/factory.mk")
			},
			makefile: "factory/factory.mk",
			want:     "include factory/factory.mk",
		},
		{
			name:   "sin el target factory-gate",
			remove: func(t *testing.T, client string) { t.Helper(); dropLines(t, client, "Makefile", "factory-gate") },
			want:   "no define el target `factory-gate`",
		},
		{
			name: "sin Makefile",
			remove: func(t *testing.T, client string) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(client, "Makefile")))
			},
			// Without a Makefile, make reads only factory.mk.
			makefile: "factory/factory.mk",
			want:     "falta el `Makefile`",
		},
		{
			name:   "factory.json inválido",
			remove: func(t *testing.T, client string) { t.Helper(); writeFile(t, client, "factory.json", "{\n") },
			want:   "`factory.json` es inválido",
		},
		{
			name: "sin factory.json",
			remove: func(t *testing.T, client string) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(client, "factory.json")))
			},
			want: "`factory.json` es inválido",
		},
		{
			name: "un context pointer que no existe",
			remove: func(t *testing.T, client string) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(client, "CODING_STANDARDS.md")))
			},
			want: "falta `CODING_STANDARDS.md`",
		},
		{
			name: "sin AGENTS.md",
			remove: func(t *testing.T, client string) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(client, "AGENTS.md")))
			},
			want: "falta `AGENTS.md`",
		},
		{
			name: "sin AUTONOMY.md",
			remove: func(t *testing.T, client string) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(client, "AUTONOMY.md")))
			},
			want: "falta `AUTONOMY.md`",
		},
		{
			name: "un TODO(factory): pendiente",
			remove: func(t *testing.T, client string) {
				t.Helper()
				replaceInFile(t, client, "GLOSSARY.md", "# Glosario\n", "# Glosario\n\n"+todoMark+" sumar los términos del dominio.\n")
			},
			want: "`GLOSSARY.md` tiene un " + todoMark + " pendiente",
		},
		{
			name: "AGENTS.md sin el enlace a la regla de /to-tickets",
			remove: func(t *testing.T, client string) {
				t.Helper()
				dropLines(t, client, "AGENTS.md", "factory/docs/to-tickets.md")
			},
			want: "`AGENTS.md` no enlaza la regla de `/to-tickets`",
		},
		{
			name: "CLAUDE.md sin importar AGENTS.md",
			remove: func(t *testing.T, client string) {
				t.Helper()
				writeFile(t, client, "CLAUDE.md", "Instrucciones propias.\n")
			},
			want: "`CLAUDE.md` no importa `AGENTS.md`",
		},
		{
			name: "sin CLAUDE.md",
			remove: func(t *testing.T, client string) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(client, "CLAUDE.md")))
			},
			want: "falta `CLAUDE.md`",
		},
		{
			name:   ".factory/ sin ignorar",
			remove: func(t *testing.T, client string) { t.Helper(); writeFile(t, client, ".gitignore", "/out/\n") },
			want:   "git no ignora `.factory/`",
		},
		{
			name:   "sin origin",
			remove: func(t *testing.T, client string) { t.Helper(); git(t, client, "remote", "remove", "origin") },
			want:   "no tiene el remoto `origin`",
		},
		{
			name: "sin la rama base en origin",
			remove: func(t *testing.T, client string) {
				t.Helper()
				git(t, client, "update-ref", "-d", "refs/remotes/origin/main")
			},
			want: "no tiene la rama base `main`",
		},
		{
			name: "sin la rama base de la config",
			remove: func(t *testing.T, client string) {
				t.Helper()
				content, err := os.ReadFile(filepath.Join(client, "factory.json")) //nolint:gosec // the config of the client of the test
				require.NoError(t, err)
				replaced := strings.Replace(string(content), `"base_branch": "main"`, `"base_branch": "develop"`, 1)
				require.NotEqual(t, string(content), replaced)
				writeFile(t, client, "factory.json", replaced)
			},
			want: "no tiene la rama base `develop`",
		},
		{
			name:   "sin user.name",
			remove: func(t *testing.T, client string) { t.Helper(); git(t, client, "config", "--unset", "user.name") },
			want:   "`user.name`",
		},
		{
			name:   "sin user.email",
			remove: func(t *testing.T, client string) { t.Helper(); git(t, client, "config", "--unset", "user.email") },
			want:   "`user.email`",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client, _ := newCompleteClient(t)
			tt.remove(t, client)

			out, err := runDoctor(t, client, tt.makefile)

			require.Error(t, err, out)
			require.Contains(t, out, tt.want)
			require.Contains(t, out, "Arreglo:", "cada falla trae su arreglo")
			require.NotContains(t, out, doctorOK)
		})
	}
}

func TestFactoryDoctor_RequiresTheAutonomyPolicyEvenIfNoContextPointerListsIt(t *testing.T) {
	t.Parallel()
	client, _ := newCompleteClient(t)
	config, err := os.ReadFile(filepath.Join(client, "factory.json")) //nolint:gosec // the config of the client of the test
	require.NoError(t, err)
	require.NotContains(t, string(config), "AUTONOMY.md", "context_pointers no la lista")
	require.NoError(t, os.Remove(filepath.Join(client, "AUTONOMY.md")))

	out, err := runDoctor(t, client, "")

	require.Error(t, err, out)
	require.Contains(t, out, "falta `AUTONOMY.md`, la Autonomy Policy")
	require.Contains(t, out, "Arreglo: crealo desde el template con `make -f factory/factory.mk factory-init` y commitealo en la rama base")
	require.Equal(t, 1, strings.Count(out, "Arreglo:"), out)
	require.NotContains(t, out, doctorOK)
}

func TestFactoryDoctor_DetectsEachMissingRequirementOutsideTheRepo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// remove takes a requirement of GitHub or the runtime away from the
		// fakes of a complete client.
		remove func(t *testing.T, ext externals)
		wants  []string
	}{
		{
			name:   "gh sin autenticar",
			remove: func(t *testing.T, ext externals) { t.Helper(); writeFile(t, ext.ghDir, "noauth", "") },
			wants:  []string{"`gh` no está autenticado", "You are not logged into any GitHub hosts.", "gh auth login"},
		},
		{
			name: "sin gh",
			remove: func(t *testing.T, ext externals) {
				t.Helper()
				require.NoError(t, os.Remove(ext.gh()))
			},
			wants: []string{"no se encuentra `gh`", "github.executable"},
		},
		{
			name:   "sin la etiqueta ready-for-agent",
			remove: func(t *testing.T, ext externals) { t.Helper(); ext.setLabels(t, "bug", "needs-info") },
			wants:  []string{"no tiene la etiqueta `ready-for-agent`", "gh label create ready-for-agent --repo acme/app"},
		},
		{
			name:   "sin la etiqueta needs-info",
			remove: func(t *testing.T, ext externals) { t.Helper(); ext.setLabels(t, "bug", "ready-for-agent") },
			wants:  []string{"no tiene la etiqueta `needs-info`", "gh label create needs-info --repo acme/app"},
		},
		{
			name:   "sin las dos etiquetas",
			remove: func(t *testing.T, ext externals) { t.Helper(); ext.setLabels(t, "bug") },
			wants: []string{
				"gh label create ready-for-agent --repo acme/app",
				"gh label create needs-info --repo acme/app",
			},
		},
		{
			name: "sin el CLI del runtime",
			remove: func(t *testing.T, ext externals) {
				t.Helper()
				require.NoError(t, os.Remove(ext.claude()))
			},
			wants: []string{"el runtime `claude`", "no se encuentra"},
		},
		{
			name: "sin el plugin",
			remove: func(t *testing.T, ext externals) {
				t.Helper()
				writeFile(t, ext.claudeDir, "plugins.json", `[{"id":"other@market","version":"1.0.0","scope":"user","enabled":true}]`)
			},
			wants: []string{"`mattpocock-skills` no está instalado", "claude plugin install"},
		},
		{
			name:   "con el plugin desactivado",
			remove: func(t *testing.T, ext externals) { t.Helper(); ext.setPlugin(t, claudecli.TestedPluginVersion, false) },
			wants:  []string{"`mattpocock-skills` está desactivado", "claude plugin enable"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client, ext := newCompleteClient(t)
			tt.remove(t, ext)

			out, err := runDoctor(t, client, "")

			require.Error(t, err, out)
			for _, want := range tt.wants {
				require.Contains(t, out, want)
			}
			require.Contains(t, out, "Arreglo:", "cada falla trae su arreglo")
			require.NotContains(t, out, doctorOK)
		})
	}
}

func TestFactoryDoctor_DoesNotCreateTheMissingLabels(t *testing.T) {
	t.Parallel()
	client, ext := newCompleteClient(t)
	ext.setLabels(t, "bug")

	out, err := runDoctor(t, client, "")

	require.Error(t, err, out)
	calls := ext.ghCalls(t)
	require.NotEmpty(t, calls)
	require.NotContains(t, calls, "label create", "factory-doctor no crea etiquetas")
	require.NotContains(t, calls, "mutation", "factory-doctor no escribe en GitHub")
	require.NotContains(t, calls, "--method", "factory-doctor no escribe en GitHub")
}

func TestFactoryDoctor_FindsTheLabelsBeyondTheDefaultListOfGh(t *testing.T) {
	t.Parallel()
	client, ext := newCompleteClient(t)
	filler := make([]string, 0, 60)
	for i := range 60 {
		filler = append(filler, fmt.Sprintf("tema-%02d", i))
	}
	ext.setLabels(t, append(filler, requiredLabels...)...)

	out, err := runDoctor(t, client, "")

	require.NoError(t, err, out)
	require.Contains(t, out, doctorOK)
}

func TestFactoryDoctor_WarnsAndIsGreenWithAnotherVersionOfThePlugin(t *testing.T) {
	t.Parallel()
	client, ext := newCompleteClient(t)
	ext.setPlugin(t, "9.0.0", true)

	out, err := runDoctor(t, client, "")

	require.NoError(t, err, out)
	require.Contains(t, out, doctorOK)
	require.Contains(t, out, "Aviso")
	require.Contains(t, out, "9.0.0")
	require.Contains(t, out, claudecli.TestedPluginVersion)
}

func TestFactoryDoctor_ListsEveryFailureInASingleRun(t *testing.T) {
	t.Parallel()
	client, ext := newCompleteClient(t)
	writeFile(t, client, "CLAUDE.md", "Instrucciones propias.\n")
	writeFile(t, client, ".gitignore", "/out/\n")
	git(t, client, "remote", "remove", "origin")
	git(t, client, "config", "--unset", "user.email")
	ext.setLabels(t, "ready-for-agent")
	ext.setPlugin(t, claudecli.TestedPluginVersion, false)

	out, err := runDoctor(t, client, "")

	require.Error(t, err, out)
	wants := []string{
		"`CLAUDE.md` no importa `AGENTS.md`", "git no ignora `.factory/`", "no tiene el remoto `origin`", "`user.email`",
		"no tiene la etiqueta `needs-info`", "`mattpocock-skills` está desactivado",
	}
	for _, want := range wants {
		require.Contains(t, out, want)
	}
	require.Equal(t, len(wants), strings.Count(out, "Arreglo:"), out)
	require.Contains(t, out, "6 requisitos")
}

func TestFactoryDoctor_ListsAnUnauthenticatedGhWithTheFailuresOfTheRepo(t *testing.T) {
	t.Parallel()
	client, ext := newCompleteClient(t)
	git(t, client, "config", "--unset", "user.name")
	writeFile(t, ext.ghDir, "noauth", "")
	require.NoError(t, os.Remove(ext.claude()))

	out, err := runDoctor(t, client, "")

	require.Error(t, err, out)
	for _, want := range []string{"`user.name`", "`gh` no está autenticado", "el runtime `claude`"} {
		require.Contains(t, out, want)
	}
	require.Contains(t, out, "3 requisitos")
}

func TestFactoryDoctor_SaysWhenGoIsMissing(t *testing.T) {
	t.Parallel()
	client, _ := newCompleteClient(t)

	out, err := runDoctor(t, client, "", "PATH="+t.TempDir())

	require.Error(t, err, out)
	require.Contains(t, out, "necesita Go")
}
