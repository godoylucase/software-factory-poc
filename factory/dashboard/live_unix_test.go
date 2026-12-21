//go:build unix && !aix && !solaris

package dashboard_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// liveTranscript is the events.jsonl of an Attempt that is still running, as
// `claude -p --output-format stream-json --verbose` writes it: the stream
// repeats the usage of a message in every block of it, and a subagent writes
// its own messages, with the tool that launched it as parent_tool_use_id.
// One usage per message gives 3+5+2 new tokens, 100+20+30 of cache write and
// 1000+200+1100 of cache read. The main thread has one user event, so the
// Attempt is in its second turn.
const liveTranscript = `{"type":"system","subtype":"init","session_id":"s"}
{"type":"assistant","message":{"id":"msg_1","content":[{"type":"thinking","thinking":"pienso"}],"usage":{"input_tokens":3,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":1}},"parent_tool_use_id":null,"session_id":"s"}
{"type":"assistant","message":{"id":"msg_1","content":[{"type":"tool_use","id":"t1","name":"Task","input":{"prompt":"buscá"}}],"usage":{"input_tokens":3,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":50}},"parent_tool_use_id":null,"session_id":"s"}
{"type":"assistant","message":{"id":"msg_sub","content":[{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"a.go"}}],"usage":{"input_tokens":5,"cache_creation_input_tokens":20,"cache_read_input_tokens":200,"output_tokens":7}},"parent_tool_use_id":"t1","session_id":"s"}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":"package a"}]},"parent_tool_use_id":"t1","session_id":"s"}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"encontrado"}]},"parent_tool_use_id":null,"session_id":"s"}
{"type":"assistant","message":{"id":"msg_2","content":[{"type":"text","text":"sigo"}],"usage":{"input_tokens":2,"cache_creation_input_tokens":30,"cache_read_input_tokens":1100,"output_tokens":9}},"parent_tool_use_id":null,"session_id":"s"}
`

// finishedTranscript is liveTranscript once the Attempt ended: its result
// event says how many turns it took.
const finishedTranscript = liveTranscript + `{"type":"result","subtype":"success","is_error":false,"num_turns":4,"result":"{}","session_id":"s"}
`

func TestHandler_ShowsTheTokensAndTheTurnsOfTheRunningAttemptFromItsTranscript(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		// written is the tokens.json of the running Attempt; empty if none.
		written   string
		wantRow   string
		wantTotal string
	}{
		"without tokens.json, the input of one usage per message and no output": {
			wantRow:   "1 | implementation | Implementer | #42 | 1 | en curso | — | sin datos | 10 / 150 / 2300 / sin datos | 2",
			wantTotal: "11 / 155 / 2310 / sin datos hasta ahora",
		},
		"with tokens.json, its four numbers": {
			written:   `{"uncached_input":7,"cache_write":8,"cache_read":9,"output":10}`,
			wantRow:   "1 | implementation | Implementer | #42 | 1 | en curso | — | sin datos | 7 / 8 / 9 / 10 | 2",
			wantTotal: "8 / 13 / 19 / 110 hasta ahora",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			writeLog(t, repo, 42, t0,
				preflightOK,
				ended("implementation", "implementer", 42, 1, 0, "failed", "gate"),
				began("implementation", "implementer", 42, 1, 1),
			)
			holdLock(t, repo, 42)
			// A finished Attempt of an earlier start, with its tokens.json.
			writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.TokensFile), `{"uncached_input":1,"cache_write":5,"cache_read":10,"output":100}`)
			writeAudit(t, repo, 42, inAttempt(t, implementation(1, 1), workspace.TranscriptFile), liveTranscript)
			if tt.written != "" {
				writeAudit(t, repo, 42, inAttempt(t, implementation(1, 1), workspace.TokensFile), tt.written)
			}

			_, body := get(t, newServer(t, repo), "/issues/42", nil)

			require.Contains(t, timeline(t, body), tt.wantRow)
			require.Equal(t, tt.wantTotal, runTotal(t, body)[1], "the output of the Run is unknown while an Attempt without tokens.json runs")
		})
	}
}

func TestHandler_LeavesTheTokensOfTheRunUnknownWhileAnAttemptRunsWithoutATranscript(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		// folder says that the running Attempt has its folder, still without
		// events.jsonl.
		folder bool
	}{
		"without its folder":       {},
		"without its events.jsonl": {folder: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			writeLog(t, repo, 42, t0,
				preflightOK,
				ended("implementation", "implementer", 42, 1, 0, "failed", "gate"),
				began("implementation", "implementer", 42, 1, 1),
			)
			holdLock(t, repo, 42)
			writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.TokensFile), `{"uncached_input":1,"cache_write":5,"cache_read":10,"output":100}`)
			if tt.folder {
				writeAudit(t, repo, 42, inAttempt(t, implementation(1, 1), workspace.BriefFile), "# Brief")
			}

			_, body := get(t, newServer(t, repo), "/issues/42", nil)

			require.Contains(t, timeline(t, body), "1 | implementation | Implementer | #42 | 1 | en curso | — | sin datos | sin datos | sin datos")
			require.Equal(t, "sin datos / sin datos / sin datos / sin datos hasta ahora", runTotal(t, body)[1], "an Attempt that lacks a count leaves it unknown in the Run")
		})
	}
}

func TestHandler_ShowsTheTurnsOfAFinishedAttemptFromTheResultOfItsTranscript(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	writeLog(t, repo, 42, t0,
		preflightOK,
		began("implementation", "implementer", 42, 1, 0),
		ended("implementation", "implementer", 42, 1, 0, "failed", "gate"),
		began("implementation", "implementer", 42, 2, 0),
		ended("implementation", "implementer", 42, 2, 0, "failed", "gate"),
		stopped,
	)
	writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.TranscriptFile), finishedTranscript)
	writeAudit(t, repo, 42, inAttempt(t, implementation(1, 0), workspace.TokensFile), `{"uncached_input":1,"cache_write":2,"cache_read":3,"output":4}`)
	// A transcript cut before its result event.
	writeAudit(t, repo, 42, inAttempt(t, implementation(2, 0), workspace.TranscriptFile), liveTranscript)

	_, body := get(t, newServer(t, repo), "/issues/42", nil)

	require.Equal(t, []string{
		"0 | implementation | Implementer | #42 | 1 | failed | gate | 1s | 1 / 2 / 3 / 4 | 4",
		"0 | implementation | Implementer | #42 | 2 | failed | gate | 1s | sin datos | sin datos",
	}, timeline(t, body), "the num_turns of the result event; an Attempt that ended reads nothing else of its transcript")
}
