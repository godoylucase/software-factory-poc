package dashboard

import (
	"bufio"
	"encoding/json"
	"os"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// metricsEvent is an event of the transcript of an Attempt, from `claude -p
// --output-format stream-json --verbose`, with the fields its metrics read.
type metricsEvent struct {
	Type string `json:"type"`
	// ParentToolUseID is the tool that launched the subagent that wrote the
	// event; nil or empty in the main thread.
	ParentToolUseID *string `json:"parent_tool_use_id"`
	// NumTurns are the turns of the invocation, in its result event.
	NumTurns *int `json:"num_turns"`
	Message  *struct {
		ID    string `json:"id"`
		Usage *struct {
			InputTokens              int `json:"input_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// liveMetrics are the metrics of a running Attempt that its transcript gives
// before its tokens.json exists.
type liveMetrics struct {
	// tokens are its input tokens, new, cache write and cache read, with its
	// output unknown: the stream does not report it whole until the end.
	tokens driver.TokenCounts
	turns  int
}

// readLiveMetrics reads the metrics of the running Attempt whose transcript is
// at path, from its whole lines: the input of one usage per message, as the
// stream repeats the usage of a message in every block of it, subagents
// included; and its turns, the user events of the main thread plus one. It is
// false if the file cannot be read.
func readLiveMetrics(path string) (liveMetrics, bool) {
	f, err := os.Open(path) //nolint:gosec // a file of the .factory/ the Dashboard shows
	if err != nil {
		return liveMetrics{}, false
	}
	defer func() { _ = f.Close() }()
	var uncached, cacheWrite, cacheRead int
	users := 0
	seen := map[string]bool{}
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			// A line still being written waits for the next read.
			break
		}
		var e metricsEvent
		if json.Unmarshal(line, &e) != nil {
			continue
		}
		if e.Type == "user" && (e.ParentToolUseID == nil || *e.ParentToolUseID == "") {
			users++
		}
		if e.Type != "assistant" || e.Message == nil || e.Message.Usage == nil {
			continue
		}
		// A message without id cannot be told from another: each counts.
		if id := e.Message.ID; id != "" {
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		u := e.Message.Usage
		uncached += u.InputTokens
		cacheWrite += u.CacheCreationInputTokens
		cacheRead += u.CacheReadInputTokens
	}
	return liveMetrics{
		tokens: driver.TokenCounts{UncachedInput: &uncached, CacheWrite: &cacheWrite, CacheRead: &cacheRead},
		turns:  users + 1,
	}, true
}

// resultTurns are the turns of the finished Attempt whose transcript is at
// path: the num_turns of its last result event, read from the end of the
// file. It is false if the file cannot be read or no result event has them.
func resultTurns(path string) (int, bool) {
	return lastLine(path, func(b []byte) (int, bool) {
		var e metricsEvent
		if json.Unmarshal(b, &e) != nil || e.Type != "result" || e.NumTurns == nil {
			return 0, false
		}
		return *e.NumTurns, true
	})
}
