package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/godoylucase/event-handlers/factory/driver"
)

// pluginName is the plugin whose skills the prompts of the Roles invoke by
// name.
const pluginName = "mattpocock-skills"

// pluginID is how claude names the plugin: <plugin>@<marketplace>.
const pluginID = pluginName + "@mattpocock"

// pluginMarketplace is the repository of the marketplace of the plugin.
const pluginMarketplace = "mattpocock/skills"

// TestedPluginVersion is the version of the plugin the factory was tested
// with. Another version works, but CheckRequirements warns about it.
const TestedPluginVersion = "1.3.1"

// installedPlugin is a plugin as `claude plugin list --json` prints it. One
// plugin may appear once per scope it is installed in.
type installedPlugin struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Enabled bool   `json:"enabled"`
}

// CheckRuntime is the driver.RuntimeCheck of the factory, the same for
// factory-doctor and the preflight: it checks a runtime with its adapter,
// CheckRequirements for the claude runtime. Any other runtime has no adapter.
func CheckRuntime(ctx context.Context, name driver.RuntimeName, cfg driver.RuntimeConfig, dir string) driver.Checkup {
	if name != driver.DefaultRuntime {
		return driver.Checkup{Problems: []driver.Problem{{
			Requirement: fmt.Sprintf("el runtime `%s` no tiene adapter", name),
			Fix:         "sacalo de runtimes en la config",
		}}}
	}
	return CheckRequirements(ctx, cfg, dir)
}

// CheckRequirements checks what the claude at cfg.Executable needs for the
// Roles of the factory in the repo dir: the plugin mattpocock-skills,
// installed and enabled. It reads `claude plugin list --json` in dir, so
// the plugins of the scopes of the project count. A version other than
// TestedPluginVersion is only a warning.
func CheckRequirements(ctx context.Context, cfg driver.RuntimeConfig, dir string) driver.Checkup {
	plugins, err := listPlugins(ctx, cfg.Executable, dir)
	if err != nil {
		return driver.Checkup{Problems: []driver.Problem{{
			Requirement: fmt.Sprintf("no se pudieron leer los plugins de claude para comprobar `%s`: %v", pluginName, err),
			Fix:         fmt.Sprintf("revisá que `%s plugin list --json` funcione (hace falta una versión de claude con plugins) y volvé a correr", cfg.Executable),
		}}}
	}

	installed := false
	var enabled []string
	for _, p := range plugins {
		if name, _, _ := strings.Cut(p.ID, "@"); name != pluginName {
			continue
		}
		installed = true
		if p.Enabled {
			enabled = append(enabled, p.Version)
		}
	}
	switch {
	case !installed:
		return driver.Checkup{Problems: []driver.Problem{{
			Requirement: fmt.Sprintf("el plugin `%s` no está instalado en claude: los Roles invocan sus skills por nombre", pluginName),
			Fix: fmt.Sprintf("instalalo con `claude plugin marketplace add %s` y `claude plugin install %s`",
				pluginMarketplace, pluginID),
		}}}
	case len(enabled) == 0:
		return driver.Checkup{Problems: []driver.Problem{{
			Requirement: fmt.Sprintf("el plugin `%s` está desactivado en claude: los Roles invocan sus skills por nombre", pluginName),
			Fix:         fmt.Sprintf("activalo con `claude plugin enable %s`", pluginID),
		}}}
	}
	if slices.Contains(enabled, TestedPluginVersion) {
		return driver.Checkup{}
	}
	return driver.Checkup{Warnings: []string{fmt.Sprintf(
		"el plugin `%s` está activo en la versión %s, y la factory se probó con la %s. Si un Role no encuentra un skill, instalá la %s",
		pluginName, strings.Join(enabled, ", "), TestedPluginVersion, TestedPluginVersion)}}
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
