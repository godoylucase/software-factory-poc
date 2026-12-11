// Package adapters is the only place that says which adapters the commands
// of the factory build: ghcli for GitHub and claudecli for the claude
// runtime, the only runtime with an adapter.
package adapters

import (
	"github.com/godoylucase/software-factory-poc/factory/claudecli"
	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/ghcli"
)

// Default returns the adapters of the factory, the same for the Driver and
// factory-doctor.
func Default() driver.Adapters {
	return driver.Adapters{
		NewGitHub: func(cfg driver.GitHubConfig) driver.GitHub { return ghcli.New(cfg) },
		Runtimes: map[driver.RuntimeName]func(driver.RuntimeConfig) driver.Runtime{
			driver.DefaultRuntime: func(cfg driver.RuntimeConfig) driver.Runtime { return claudecli.New(cfg) },
		},
	}
}
