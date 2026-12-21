package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// pluginName is the plugin whose skills the prompts of the Roles invoke by
// name.
const pluginName = "mattpocock-skills"

// pluginID is how claude names the plugin: <plugin>@<marketplace>.
const pluginID = pluginName + "@mattpocock"

// pluginMarketplace is the repository of the marketplace of the plugin.
const pluginMarketplace = "mattpocock/skills"

// TestedPluginVersion is the version of the plugin the factory was tested
// with. Another version works, but Runtime.Check warns about it.
const TestedPluginVersion = "1.3.1"

// ProtectedDirs implements driver.Runtime. claude -p denies an edit under
// .claude/ of the worktree even with acceptEdits and an allow rule for the
// path: it asks for approval, and an Atomic Agent has no one to ask.
func (r *Runtime) ProtectedDirs() []string {
	return []string{".claude/"}
}

// installedPlugin is a plugin as `claude plugin list --json` prints it. One
// plugin may appear once per scope it is installed in.
type installedPlugin struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Enabled     bool   `json:"enabled"`
	InstallPath string `json:"installPath"`
}

// pluginState is what `claude plugin list --json` says of the plugin
// mattpocock-skills.
type pluginState struct {
	installed bool
	// enabled are its enabled entries, in the order claude lists them.
	enabled []installedPlugin
}

// readPluginState reads the state of the plugin mattpocock-skills in plugins.
func readPluginState(plugins []installedPlugin) pluginState {
	var s pluginState
	for _, p := range plugins {
		if name, _, _ := strings.Cut(p.ID, "@"); name != pluginName {
			continue
		}
		s.installed = true
		if p.Enabled {
			s.enabled = append(s.enabled, p)
		}
	}
	return s
}

// active returns the enabled entry the Atomic Agents load: the one at
// TestedPluginVersion if there is one, and the first otherwise. It is the
// zero installedPlugin if no entry is enabled, which problem reports.
func (s pluginState) active() installedPlugin {
	for _, p := range s.enabled {
		if p.Version == TestedPluginVersion {
			return p
		}
	}
	if len(s.enabled) == 0 {
		return installedPlugin{}
	}
	return s.enabled[0]
}

// problem is the Problem of s for the Roles, if it has one.
func (s pluginState) problem() (driver.Problem, bool) {
	switch {
	case !s.installed:
		return driver.Problem{
			Requirement: fmt.Sprintf("el plugin `%s` no está instalado en claude: los Roles invocan sus skills por nombre", pluginName),
			Fix: fmt.Sprintf("instalalo con `claude plugin marketplace add %s` y `claude plugin install %s`",
				pluginMarketplace, pluginID),
		}, true
	case len(s.enabled) == 0:
		return driver.Problem{
			Requirement: fmt.Sprintf("el plugin `%s` está desactivado en claude: los Roles invocan sus skills por nombre", pluginName),
			Fix:         fmt.Sprintf("activalo con `claude plugin enable %s`", pluginID),
		}, true
	case s.active().InstallPath == "":
		return driver.Problem{
			Requirement: fmt.Sprintf("claude no dice dónde está instalado el plugin `%s` (`installPath` en `claude plugin list --json`): los Atomic Agents no pueden cargar sus skills", pluginName),
			Fix: fmt.Sprintf("actualizá claude a una versión que informe `installPath`, o reinstalá el plugin con `claude plugin uninstall %s` y `claude plugin install %s`",
				pluginID, pluginID),
		}, true
	}
	return driver.Problem{}, false
}

// Check implements driver.Runtime: it checks what claude needs for the Roles
// of the factory in the repo dir: the plugin mattpocock-skills, installed and
// enabled with an installPath, and the .mcp.json of dir, if there is one. It reads `claude plugin
// list --json` in dir, so the plugins of the scopes of the project count. A
// version other than TestedPluginVersion is only a warning.
func (r *Runtime) Check(ctx context.Context, dir string) driver.Checkup {
	var up driver.Checkup
	r.checkPlugin(ctx, dir, &up)
	if p, ok := checkMCPConfig(dir); ok {
		up.Problems = append(up.Problems, p)
	}
	return up
}

// checkPlugin adds to up what the plugin mattpocock-skills lacks in dir.
func (r *Runtime) checkPlugin(ctx context.Context, dir string, up *driver.Checkup) {
	plugins, err := listPlugins(ctx, r.executable, dir)
	if err != nil {
		up.Problems = append(up.Problems, driver.Problem{
			Requirement: fmt.Sprintf("no se pudieron leer los plugins de claude para comprobar `%s`: %v", pluginName, err),
			Fix:         fmt.Sprintf("revisá que `%s plugin list --json` funcione (hace falta una versión de claude con plugins) y volvé a correr", r.executable),
		})
		return
	}
	s := readPluginState(plugins)
	if p, ok := s.problem(); ok {
		up.Problems = append(up.Problems, p)
		return
	}
	if s.active().Version == TestedPluginVersion {
		return
	}
	versions := make([]string, 0, len(s.enabled))
	for _, p := range s.enabled {
		versions = append(versions, p.Version)
	}
	up.Warnings = append(up.Warnings, fmt.Sprintf(
		"el plugin `%s` está activo en la versión %s, y la factory se probó con la %s. Si un Role no encuentra un skill, instalá la %s",
		pluginName, strings.Join(versions, ", "), TestedPluginVersion, TestedPluginVersion))
}

// activePluginDir returns the installPath of the plugin mattpocock-skills that
// the Atomic Agents of the repo dir load, as active chooses it.
func activePluginDir(ctx context.Context, executable, dir string) (string, error) {
	plugins, err := listPlugins(ctx, executable, dir)
	if err != nil {
		return "", fmt.Errorf("no se pudieron leer los plugins de claude: %w", err)
	}
	s := readPluginState(plugins)
	if p, ok := s.problem(); ok {
		return "", fmt.Errorf("%s (%s)", p.Requirement, p.Fix)
	}
	return s.active().InstallPath, nil
}

// listPlugins runs `claude plugin list --json` in dir and returns the
// plugins it prints.
func listPlugins(ctx context.Context, executable, dir string) ([]installedPlugin, error) {
	cmd := exec.CommandContext(ctx, executable, "plugin", "list", "--json")
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var plugins []installedPlugin
	if err := json.Unmarshal(stdout.Bytes(), &plugins); err != nil {
		return nil, fmt.Errorf("salida ilegible: %w", err)
	}
	return plugins, nil
}
