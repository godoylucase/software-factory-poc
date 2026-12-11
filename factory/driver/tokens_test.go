package driver_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

func TestTokenCountsAddSumsEachCountOnItsOwn(t *testing.T) {
	t.Parallel()
	a := driver.TokenCounts{UncachedInput: new(1), CacheWrite: new(10), CacheRead: new(100), Output: new(1000)}
	b := driver.TokenCounts{UncachedInput: new(2), CacheWrite: new(20), CacheRead: new(200), Output: new(2000)}

	require.Equal(t,
		driver.TokenCounts{UncachedInput: new(3), CacheWrite: new(30), CacheRead: new(300), Output: new(3000)},
		a.Add(b))
}

func TestTokenCountsAddLeavesUnknownOnlyTheCountMissingInEither(t *testing.T) {
	t.Parallel()
	a := driver.TokenCounts{UncachedInput: new(1), CacheWrite: nil, CacheRead: new(100), Output: new(1000)}
	b := driver.TokenCounts{UncachedInput: new(2), CacheWrite: new(20), CacheRead: new(200), Output: nil}

	require.Equal(t,
		driver.TokenCounts{UncachedInput: new(3), CacheWrite: nil, CacheRead: new(300), Output: nil},
		a.Add(b))
}

func TestTokenCountsReadsAnOldTokensJSONWithTheInputUnknown(t *testing.T) {
	t.Parallel()
	var c driver.TokenCounts
	require.NoError(t, json.Unmarshal([]byte(`{"input": 1000, "output": 5}`), &c))

	require.Equal(t, driver.TokenCounts{Output: new(5)}, c)
}

func TestTokensWriteTheJSONOfTheirCounts(t *testing.T) {
	t.Parallel()
	data, err := json.Marshal(driver.Tokens{UncachedInput: 1, CacheWrite: new(2), CacheRead: nil, Output: 4})
	require.NoError(t, err)

	require.JSONEq(t, `{"uncached_input": 1, "cache_write": 2, "cache_read": null, "output": 4}`, string(data))
}
