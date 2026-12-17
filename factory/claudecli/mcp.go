package claudecli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// MCPConfigFile is the file at the root of the repo of the client that
// declares the MCP servers of its Atomic Agents. It is optional: without it,
// the Atomic Agents run without MCP servers.
const MCPConfigFile = ".mcp.json"

// mcpConfigFix is how the client fixes a .mcp.json that claude cannot read.
var mcpConfigFix = fmt.Sprintf(
	"dejá en `%s` un objeto JSON con un objeto `mcpServers` (por ejemplo `{\"mcpServers\": {}}`), o borralo si los Atomic Agents no usan servidores MCP",
	MCPConfigFile)

// mcpConfigPath returns the absolute path of the .mcp.json of dir; ok is false
// if dir has none.
func mcpConfigPath(dir string) (string, bool, error) {
	path, err := filepath.Abs(filepath.Join(dir, MCPConfigFile))
	if err != nil {
		return "", false, fmt.Errorf("no se pudo resolver la ruta de %s: %w", MCPConfigFile, err)
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("no se pudo leer %s: %w", MCPConfigFile, err)
	}
	return path, true, nil
}

// checkMCPConfig returns the Problem of the .mcp.json of dir: it is not a JSON
// object with an object mcpServers. ok is false if there is no .mcp.json or it
// is valid.
func checkMCPConfig(dir string) (driver.Problem, bool) {
	data, err := os.ReadFile(filepath.Join(dir, MCPConfigFile)) //nolint:gosec // the .mcp.json of the repo the Driver checks
	if errors.Is(err, fs.ErrNotExist) {
		return driver.Problem{}, false
	}
	if err != nil {
		return mcpConfigProblem(fmt.Sprintf("no se pudo leer: %v", err)), true
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(data, &config); err != nil {
		if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
			return mcpConfigProblem("no es un objeto JSON con un objeto `mcpServers`"), true
		}
		return mcpConfigProblem(fmt.Sprintf("no es JSON: %v", err)), true
	}
	servers := bytes.TrimSpace(config["mcpServers"])
	if len(servers) == 0 || servers[0] != '{' {
		return mcpConfigProblem("no tiene un objeto `mcpServers`"), true
	}
	return driver.Problem{}, false
}

// mcpConfigProblem is the Problem of a .mcp.json that claude cannot read, for
// reason.
func mcpConfigProblem(reason string) driver.Problem {
	return driver.Problem{
		Requirement: fmt.Sprintf("`%s` %s: claude no puede darles sus servidores MCP a los Atomic Agents", MCPConfigFile, reason),
		Fix:         mcpConfigFix,
	}
}
