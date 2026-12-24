package factory_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// makeVars are the variables that make passes to its recipes: under make
// check, they would reach the make of the test.
var makeVars = []string{"MAKEFLAGS", "MFLAGS", "MAKELEVEL", "MAKEOVERRIDES", "TO"}

// runDeploy runs make deploy of the factory in factoryDir with TO=to, or
// without TO when to is empty. extra are variables added to the environment.
func runDeploy(t *testing.T, factoryDir, to string, extra ...string) (string, error) {
	t.Helper()
	args := []string{"--no-print-directory", "-C", factoryDir, "deploy"}
	if to != "" {
		args = append(args, "TO="+to)
	}
	cmd := exec.CommandContext(t.Context(), "make", args...) //nolint:gosec // the tests choose the make arguments
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(makeVars, name)
	})
	cmd.Env = append(cmd.Env, extra...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// git runs git in dir and returns its trimmed output.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // the tests choose the git arguments
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	return strings.TrimSpace(string(out))
}

// newRepo creates a git repo in a temporary directory, with an identity and
// without signing, and returns its physical path.
func newRepo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	git(t, dir, "init", "-q", "--initial-branch=main")
	git(t, dir, "config", "user.name", "Test")
	git(t, dir, "config", "user.email", "test@example.com")
	git(t, dir, "config", "commit.gpgsign", "false")
	return dir
}

// writeFile writes content to dir/name, creating its directories.
// It writes through os.Root because gosec reports os.WriteFile here only in some
// runs: it checks at most 32 callers, in random order, and few pass file content.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o750))
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, root.Close()) }()
	require.NoError(t, root.MkdirAll(filepath.Dir(name), 0o750))
	require.NoError(t, root.WriteFile(name, []byte(content), 0o600))
}

// commitAll commits every file of the repo.
func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", msg)
}

// newClient creates a client repo with its own files committed.
func newClient(t *testing.T) string {
	t.Helper()
	dir := newRepo(t)
	writeFile(t, dir, "Makefile", "check:\n\t@true\n")
	writeFile(t, dir, "AGENTS.md", "# cliente\n")
	writeFile(t, dir, ".gitignore", "/out/\n")
	commitAll(t, dir, "chore: cliente")
	return dir
}

// sourceVersion is the VERSION of the factory that newSource builds.
const sourceVersion = "9.9.9"

// newSource creates a repo whose factory/ has the real Makefile and deploy
// script of this factory, a VERSION of its own, a committed file, an ignored
// file and a new file that git does not ignore. It returns the root of the
// repo and its factory/.
func newSource(t *testing.T) (string, string) {
	t.Helper()
	root := newRepo(t)
	factory := filepath.Join(root, "factory")
	for _, name := range []string{"Makefile", "scripts/deploy.sh"} {
		content, err := os.ReadFile(name) //nolint:gosec // name is a fixed file of this factory
		require.NoError(t, err)
		writeFile(t, factory, name, string(content))
	}
	writeFile(t, factory, "VERSION", sourceVersion+"\n")
	writeFile(t, factory, ".gitignore", "/bin/\n")
	writeFile(t, factory, "driver/driver.go", "package driver\n")
	commitAll(t, root, "feat: factory")
	writeFile(t, factory, "bin/tool", "binario")
	writeFile(t, factory, "roles/new.md", "nuevo")
	return root, factory
}

// sourceFiles are the files that a deploy from newSource leaves in factory/.
var sourceFiles = []string{
	".gitignore", "Makefile", "VERSION", "driver/driver.go", "roles/new.md", "scripts/deploy.sh",
}

// tree reads every file under dir, outside .git, by its path relative to dir.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		content, err := os.ReadFile(path) //nolint:gosec // path comes from walking a temporary directory of the test
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = string(content)
		return nil
	})
	require.NoError(t, err)
	return files
}

// installedFactory returns the files of files under factory/, relative to it.
func installedFactory(files map[string]string) map[string]string {
	sub := map[string]string{}
	for name, content := range files {
		if rest, ok := strings.CutPrefix(name, "factory/"); ok {
			sub[rest] = content
		}
	}
	return sub
}

// outside returns the files of files that are not under factory/.
func outside(files map[string]string) map[string]string {
	out := map[string]string{}
	for name, content := range files {
		if !strings.HasPrefix(name, "factory/") {
			out[name] = content
		}
	}
	return out
}

// repoState is what a deploy must not change in a repo besides its files:
// HEAD, the index and the branch.
func repoState(t *testing.T, dir string) string {
	t.Helper()
	return git(t, dir, "rev-parse", "HEAD") + " " + git(t, dir, "write-tree") + " " +
		git(t, dir, "symbolic-ref", "HEAD")
}

func TestDeploy_InstallsTheFactoryInARepoWithoutIt(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	head := repoState(t, client)
	before := tree(t, client)

	out, err := runDeploy(t, ".", client)
	require.NoError(t, err, out)

	version, err := os.ReadFile("VERSION")
	require.NoError(t, err)
	require.Regexp(t, `^\d+\.\d+\.\d+\n$`, string(version), "VERSION es una versión semántica")
	after := tree(t, client)
	require.Equal(t, string(version), after["factory/VERSION"])
	require.Contains(t, out, "factory "+strings.TrimSpace(string(version))+" instalada en "+client+"/factory")

	tracked := strings.Split(git(t, ".", "ls-files", "--cached", "--others", "--exclude-standard"), "\n")
	installed := installedFactory(after)
	for _, name := range tracked {
		if _, err := os.Stat(name); err != nil {
			continue
		}
		content, err := os.ReadFile(name) //nolint:gosec // name is a file of this factory listed by git
		require.NoError(t, err)
		require.Equal(t, string(content), installed[name], "factory/%s", name)
	}

	require.Equal(t, before, outside(after), "deploy no cambia nada fuera de factory/")
	require.Equal(t, head, repoState(t, client), "deploy no commitea ni toca el índice")
	require.Equal(t, "?? factory/", git(t, client, "status", "--porcelain"))
}

func TestDeploy_CopiesTheFilesThatGitDoesNotIgnore(t *testing.T) {
	t.Parallel()
	_, source := newSource(t)
	client := newClient(t)

	out, err := runDeploy(t, source, client)
	require.NoError(t, err, out)

	installed := installedFactory(tree(t, client))
	require.ElementsMatch(t, sourceFiles, mapsKeys(installed))
	require.Equal(t, "nuevo", installed["roles/new.md"], "copia los cambios sin commitear")
	require.Equal(t, sourceVersion+"\n", installed["VERSION"])
	require.Contains(t, out, "deploy: aviso: la factory de origen tiene cambios sin commitear",
		"avisa que la copia no corresponde a ningún commit")
}

// lateTar is a tar that, when it creates an archive, writes the last of its
// padding late: the tar that extracts may have finished by then.
const lateTar = `#!/bin/sh
PATH=$REAL_PATH
tar "$@" || exit
case " $* " in
*" -cf "*) sleep 0.3 && head -c 10240 /dev/zero ;;
esac
`

func TestDeploy_ReadsThePaddingThatTarWritesLate(t *testing.T) {
	t.Parallel()
	_, source := newSource(t)
	client := newClient(t)
	bin := t.TempDir()
	require.NoError(t, writeExecutable(filepath.Join(bin, "tar"), lateTar))
	path := os.Getenv("PATH")

	out, err := runDeploy(t, source, client,
		"REAL_PATH="+path, "PATH="+bin+string(os.PathListSeparator)+path)

	require.NoError(t, err, out)
	require.ElementsMatch(t, sourceFiles, mapsKeys(installedFactory(tree(t, client))))
}

func TestDeploy_DoesNotWarnFromACleanSource(t *testing.T) {
	t.Parallel()
	root, source := newSource(t)
	commitAll(t, root, "feat: rol nuevo")
	client := newClient(t)

	out, err := runDeploy(t, source, client)
	require.NoError(t, err, out)

	require.NotContains(t, out, "aviso", "una factory commiteada es la de su VERSION")
	require.ElementsMatch(t, sourceFiles, mapsKeys(installedFactory(tree(t, client))))
}

func TestDeploy_ReplacesAPreviousVersionEntirely(t *testing.T) {
	t.Parallel()
	_, source := newSource(t)
	client := newClient(t)
	writeFile(t, client, "factory/VERSION", "0.0.1\n")
	writeFile(t, client, "factory/Makefile", "viejo")
	writeFile(t, client, "factory/obsolete/old.go", "package obsolete\n")
	commitAll(t, client, "chore: factory 0.0.1")
	writeFile(t, client, "out/build.log", "ignorado por el cliente")
	writeFile(t, client, "notes.txt", "sin commitear, fuera de factory/")
	head := repoState(t, client)
	before := tree(t, client)

	out, err := runDeploy(t, source, client)
	require.NoError(t, err, out)
	require.Contains(t, out, "factory actualizada de 0.0.1 a "+sourceVersion)

	after := tree(t, client)
	installed := installedFactory(after)
	require.ElementsMatch(t, sourceFiles, mapsKeys(installed), "borra lo que la versión nueva ya no tiene")
	require.Equal(t, sourceVersion+"\n", installed["VERSION"])
	require.NotEqual(t, "viejo", installed["Makefile"])
	require.Equal(t, outside(before), outside(after), "deploy no cambia nada fuera de factory/")
	require.Equal(t, head, repoState(t, client), "deploy no commitea ni toca el índice")
}

func TestDeploy_RefusesWithoutChangingTheTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// setup returns the root of the factory to deploy, the TO and the
		// directory that must stay intact.
		setup func(t *testing.T) (string, string, string)
		want  string
	}{
		{
			name: "sin TO",
			setup: func(t *testing.T) (string, string, string) {
				t.Helper()
				_, source := newSource(t)
				return source, "", source
			},
			want: "falta TO",
		},
		{
			name: "TO relativo",
			setup: func(t *testing.T) (string, string, string) {
				t.Helper()
				_, source := newSource(t)
				return source, "..", filepath.Dir(source)
			},
			want: "tiene que ser una ruta absoluta",
		},
		{
			name: "TO que no existe",
			setup: func(t *testing.T) (string, string, string) {
				t.Helper()
				_, source := newSource(t)
				dir := t.TempDir()
				return source, filepath.Join(dir, "missing"), dir
			},
			want: "no es un directorio",
		},
		{
			name: "TO que no es un repo de git",
			setup: func(t *testing.T) (string, string, string) {
				t.Helper()
				_, source := newSource(t)
				dir := t.TempDir()
				writeFile(t, dir, "README.md", "sin git")
				return source, dir, dir
			},
			want: "no es un repo de git",
		},
		{
			name: "TO dentro de un repo pero no en su raíz",
			setup: func(t *testing.T) (string, string, string) {
				t.Helper()
				_, source := newSource(t)
				client := newClient(t)
				writeFile(t, client, "sub/x.txt", "x")
				commitAll(t, client, "chore: sub")
				return source, filepath.Join(client, "sub"), client
			},
			want: "no es su raíz",
		},
		{
			name: "TO es el propio repo de origen",
			setup: func(t *testing.T) (string, string, string) {
				t.Helper()
				root, source := newSource(t)
				return source, root, root
			},
			want: "es el propio repo de origen",
		},
		{
			name: "TO es otro worktree del repo de origen",
			setup: func(t *testing.T) (string, string, string) {
				t.Helper()
				root, source := newSource(t)
				worktree := filepath.Join(t.TempDir(), "wt")
				git(t, root, "worktree", "add", "-q", "-b", "other", worktree)
				return source, worktree, worktree
			},
			want: "es el propio repo de origen",
		},
		{
			name: "factory/ del cliente con un archivo modificado",
			setup: func(t *testing.T) (string, string, string) {
				t.Helper()
				_, source := newSource(t)
				client := newClient(t)
				writeFile(t, client, "factory/VERSION", "0.0.1\n")
				commitAll(t, client, "chore: factory 0.0.1")
				writeFile(t, client, "factory/VERSION", "0.0.2\n")
				return source, client, client
			},
			want: "factory/ tiene cambios sin commitear",
		},
		{
			name: "factory/ del cliente con un archivo nuevo",
			setup: func(t *testing.T) (string, string, string) {
				t.Helper()
				_, source := newSource(t)
				client := newClient(t)
				writeFile(t, client, "factory/local.txt", "ajuste del cliente")
				return source, client, client
			},
			want: "factory/ tiene cambios sin commitear",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			source, to, intact := tt.setup(t)
			before := tree(t, intact)
			var state string
			if isRepo(intact) {
				state = repoState(t, intact)
			}

			out, err := runDeploy(t, source, to)

			require.Error(t, err, out)
			require.Contains(t, lastDeployLine(out), tt.want, out)
			require.Equal(t, before, tree(t, intact), "el destino queda intacto")
			if state != "" {
				require.Equal(t, state, repoState(t, intact))
			}
		})
	}
}

// lastDeployLine returns the last line of out written by the deploy script,
// or the empty string if there is none.
func lastDeployLine(out string) string {
	lines := strings.Split(out, "\n")
	for _, line := range slices.Backward(lines) {
		if strings.HasPrefix(line, "deploy: ") {
			return line
		}
	}
	return ""
}

// isRepo reports whether dir is the root of a git repo or worktree.
func isRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// mapsKeys returns the keys of m.
func mapsKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
