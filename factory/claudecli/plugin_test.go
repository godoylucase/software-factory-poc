package claudecli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/claudecli"
)

// pluginList is what `claude plugin list --json` prints with another plugin
// and the plugin id at version, enabled or not.
func pluginList(id, version string, enabled bool) string {
	state := "false"
	if enabled {
		state = "true"
	}
	return `[{"id":"other@market","version":"9.9.9","scope":"user","enabled":true},` +
		`{"id":"` + id + `","version":"` + version + `","scope":"user","enabled":` + state + `,"installPath":"/p"}]`
}

func TestRuntime_Check(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		list string
		// wantProblem is in the requirement of the only Problem; wantWarning
		// in the only warning. Neither means the plugin is fine.
		wantProblem string
		wantWarning string
	}{
		{
			name: "activo en la versión probada",
			list: pluginList("mattpocock-skills@mattpocock", claudecli.TestedPluginVersion, true),
		},
		{
			name: "activo en la versión probada y desactivado en otro scope",
			list: `[{"id":"mattpocock-skills@mattpocock","version":"1.0.0","scope":"project","enabled":false},` +
				`{"id":"mattpocock-skills@mattpocock","version":"` + claudecli.TestedPluginVersion + `","scope":"user","enabled":true,"installPath":"/p"}]`,
		},
		{
			name:        "activo sin installPath",
			list:        `[{"id":"mattpocock-skills@mattpocock","version":"` + claudecli.TestedPluginVersion + `","scope":"user","enabled":true}]`,
			wantProblem: "installPath",
		},
		{
			name: "activo en la versión probada sin installPath y en otra con installPath",
			list: `[{"id":"mattpocock-skills@mattpocock","version":"2.0.0","scope":"project","enabled":true,"installPath":"/newer"},` +
				`{"id":"mattpocock-skills@mattpocock","version":"` + claudecli.TestedPluginVersion + `","scope":"user","enabled":true,"installPath":""}]`,
			wantProblem: "installPath",
		},
		{
			name:        "activo en otra versión",
			list:        pluginList("mattpocock-skills@mattpocock", "2.0.0", true),
			wantWarning: "2.0.0",
		},
		{
			name:        "desactivado",
			list:        pluginList("mattpocock-skills@mattpocock", claudecli.TestedPluginVersion, false),
			wantProblem: "está desactivado",
		},
		{
			name:        "no instalado",
			list:        `[{"id":"other@market","version":"1.0.0","scope":"user","enabled":true}]`,
			wantProblem: "no está instalado",
		},
		{
			name:        "otro plugin con un nombre que lo contiene",
			list:        pluginList("mattpocock-skills-extra@mattpocock", claudecli.TestedPluginVersion, true),
			wantProblem: "no está instalado",
		},
		{
			name:        "sin plugins",
			list:        `[]`,
			wantProblem: "no está instalado",
		},
		{
			name:        "salida ilegible",
			list:        `no es json`,
			wantProblem: "no se pudieron leer",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.plugins(t, tt.list)
			dir := t.TempDir()

			got := newRuntime(f).Check(t.Context(), dir)

			resolved, err := filepath.EvalSymlinks(dir)
			require.NoError(t, err)
			require.Equal(t, resolved, f.pluginCwd(t), "lista los plugins que ve el repo que se comprueba")
			switch {
			case tt.wantProblem != "":
				require.Len(t, got.Problems, 1, got)
				require.Contains(t, got.Problems[0].Requirement, "mattpocock-skills")
				require.Contains(t, got.Problems[0].Requirement, tt.wantProblem)
				require.NotEmpty(t, got.Problems[0].Fix)
				require.Empty(t, got.Warnings)
			case tt.wantWarning != "":
				require.Empty(t, got.Problems, "otra versión solo avisa")
				require.Len(t, got.Warnings, 1)
				require.Contains(t, got.Warnings[0], tt.wantWarning)
				require.Contains(t, got.Warnings[0], claudecli.TestedPluginVersion)
			default:
				require.Empty(t, got.Problems)
				require.Empty(t, got.Warnings)
			}
		})
	}
}

func TestRuntime_Check_FailingClaude(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.failPlugins(t, 1, "unknown command plugin")

	got := newRuntime(f).Check(t.Context(), t.TempDir())

	require.Len(t, got.Problems, 1)
	require.Contains(t, got.Problems[0].Requirement, "unknown command plugin")
	require.Empty(t, got.Warnings)
}

func TestRuntime_Check_MCPConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// mcp is the .mcp.json at the root of the repo; empty for none.
		mcp string
		// wantProblem is in the requirement of the only Problem; empty means
		// no Problem.
		wantProblem string
	}{
		{name: "sin .mcp.json"},
		{name: "válido", mcp: `{"mcpServers":{"docs":{"command":"docs-mcp"}}}`},
		{name: "válido sin servidores", mcp: `{"mcpServers":{}}`},
		{name: "no es JSON", mcp: `{"mcpServers":`, wantProblem: "no es JSON"},
		{name: "sin mcpServers", mcp: `{"servers":{}}`, wantProblem: "mcpServers"},
		{name: "mcpServers no es un objeto", mcp: `{"mcpServers":[]}`, wantProblem: "mcpServers"},
		{name: "mcpServers nulo", mcp: `{"mcpServers":null}`, wantProblem: "mcpServers"},
		{name: "no es un objeto", mcp: `[]`, wantProblem: "mcpServers"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			dir := t.TempDir()
			if tt.mcp != "" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, claudecli.MCPConfigFile), []byte(tt.mcp), 0o600))
			}

			got := newRuntime(f).Check(t.Context(), dir)

			require.Empty(t, got.Warnings)
			if tt.wantProblem == "" {
				require.Empty(t, got.Problems)
				return
			}
			require.Len(t, got.Problems, 1, got)
			require.Contains(t, got.Problems[0].Requirement, ".mcp.json")
			require.Contains(t, got.Problems[0].Requirement, tt.wantProblem)
			require.Contains(t, got.Problems[0].Fix, "mcpServers")
		})
	}
}

func TestRuntime_Check_ReportsTheMCPConfigBesidesThePlugin(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.plugins(t, `[]`)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, claudecli.MCPConfigFile), []byte(`no`), 0o600))

	got := newRuntime(f).Check(t.Context(), dir)

	require.Len(t, got.Problems, 2, got)
	require.Contains(t, got.Problems[0].Requirement, "mattpocock-skills")
	require.Contains(t, got.Problems[1].Requirement, ".mcp.json")
}
