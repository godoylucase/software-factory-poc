package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// The messages of factory-doctor and the preflight send the HumanEngineer to
// the Contrato del cliente: the document they name has to exist in the factory.
func TestClientContractDoc_Exists(t *testing.T) {
	t.Parallel()
	inFactory, ok := strings.CutPrefix(driver.ClientContractDoc, "factory/")
	require.True(t, ok, "%s is a path from the root of the client, inside factory/", driver.ClientContractDoc)

	info, err := os.Stat(filepath.Join("..", filepath.FromSlash(inFactory)))
	require.NoError(t, err, "the messages of the client contract name %s", driver.ClientContractDoc)
	require.False(t, info.IsDir())
}

func TestMissingRequirements_NamesTheClientContractDoc(t *testing.T) {
	t.Parallel()

	require.Contains(t, driver.MissingRequirements(2), driver.ClientContractDoc)
}
