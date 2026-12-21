package dashboard

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/claudecli"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// attemptDir is the folder of the Attempt folder of the Resume resume of
// issue, in the .factory/ of worktree.
func attemptDir(worktree string, issue, resume int, folder string) string {
	return filepath.Join(workspace.ForIssue(worktree, issue).ResumeDir(resume), folder)
}

// transcriptPiece bounds how much of events.jsonl one read of the transcript
// takes, so a large transcript reaches the page in pieces and the page keeps
// answering while it reads them. A line longer than it comes whole.
const transcriptPiece = 128 << 10

// attemptView is what the page of an Attempt shows: its Brief, its Report,
// the logs of its Gate and where to read its transcript.
type attemptView struct {
	Issue    int
	Resume   int
	Folder   string
	Worktree string
	Stage    string
	Role     string
	Ticket   int
	Number   int
	// Gate says that it is a Gate that runs outside an Attempt: it has only
	// the logs of the Gate.
	Gate bool
	// Brief is the Brief of the Attempt; nil if it cannot be read.
	Brief *string
	// Report is the Report, field by field; nil if it is not JSON.
	Report []ReportField
	// ReportRaw is the Report as it is, when it is not JSON; empty if it
	// cannot be read.
	ReportRaw string
	// Gates are the logs of its Gate, one per target; empty if it has none.
	Gates []GateLog
	// HasTranscript says that it has an events.jsonl.
	HasTranscript bool
	// Tab is the tab the page opens with.
	Tab string
}

// ReportField is a field of a Report: its value, or its fields if it is an
// object or a list (whose fields are numbered from 1).
type ReportField struct {
	Key    string
	Value  string
	Fields []ReportField
}

// GateLog is the log of a target of a Gate.
type GateLog struct {
	Name string
	Log  string
}

// readAttempt is the page of the Attempt in the folder name of the Resume
// resume of run; false if run has no such folder.
func readAttempt(run Run, resume int, name string) (attemptView, bool) {
	k, ok := folderKey(name, run.Issue)
	if !ok || run.Worktree == "" {
		return attemptView{}, false
	}
	dir := attemptDir(run.Worktree, run.Issue, resume, name)
	// name matches the folder of an Attempt, so dir stays in the .factory/
	// of a worktree of the repo.
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return attemptView{}, false
	}
	v := attemptView{
		Issue: run.Issue, Resume: resume, Folder: name, Worktree: run.Worktree,
		Stage: k.stage, Role: roleTitle(k.role), Ticket: k.ticket, Number: k.attempt,
		Gate: k.attempt == 0,
	}
	if v.Gate {
		v.Role = ""
		v.Gates = gateLogs(filepath.Join(dir, workspace.GateFolder))
		return v, true
	}
	if raw, err := os.ReadFile(filepath.Join(dir, workspace.BriefFile)); err == nil { //nolint:gosec // a file of the .factory/ the Dashboard shows
		brief := string(raw)
		v.Brief = &brief
	}
	if raw, err := os.ReadFile(filepath.Join(dir, workspace.ReportFile)); err == nil && len(bytes.TrimSpace(raw)) > 0 { //nolint:gosec // a file of the .factory/ the Dashboard shows
		if fields, ok := reportFields(raw); ok {
			v.Report = fields
		} else {
			v.ReportRaw = string(raw)
		}
	}
	v.Gates = gateLogs(filepath.Join(dir, workspace.GateFolder))
	if info, err := os.Stat(filepath.Join(dir, workspace.TranscriptFile)); err == nil && info.Mode().IsRegular() {
		v.HasTranscript = true
	}
	v.Tab = defaultTab(v)
	return v, true
}

// gateLogs are the logs of the targets of the Gate in dir, by name.
func gateLogs(dir string) []GateLog {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var logs []GateLog
	for _, e := range entries {
		if !e.Type().IsRegular() || filepath.Ext(e.Name()) != ".log" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // a file of the .factory/ the Dashboard shows
		if err != nil {
			continue
		}
		logs = append(logs, GateLog{Name: e.Name(), Log: string(raw)})
	}
	return logs
}

// reportFields are the fields of the JSON object raw, in its order; false if
// raw is not a JSON object.
func reportFields(raw []byte) ([]ReportField, bool) {
	if !json.Valid(raw) {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, false
	}
	fields, err := objectFields(dec)
	if err != nil {
		return nil, false
	}
	return fields, true
}

// objectFields reads the fields of an object whose '{' dec already read.
func objectFields(dec *json.Decoder) ([]ReportField, error) {
	var fields []ReportField
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, errors.New("una clave que no es texto")
		}
		f, err := reportValue(dec, key)
		if err != nil {
			return nil, err
		}
		fields = append(fields, f)
	}
	_, err := dec.Token() // '}'
	return fields, err
}

// reportValue reads the next value of dec as the field key.
func reportValue(dec *json.Decoder, key string) (ReportField, error) {
	f := ReportField{Key: key}
	tok, err := dec.Token()
	if err != nil {
		return f, err
	}
	switch t := tok.(type) {
	case json.Delim:
		if t == '{' {
			f.Fields, err = objectFields(dec)
		} else {
			for i := 1; dec.More(); i++ {
				item, err := reportValue(dec, strconv.Itoa(i))
				if err != nil {
					return f, err
				}
				f.Fields = append(f.Fields, item)
			}
			_, err = dec.Token() // ']'
		}
		if len(f.Fields) == 0 {
			f.Value = "—"
		}
		return f, err
	case string:
		f.Value = t
	case json.Number:
		f.Value = t.String()
	case bool:
		f.Value = strconv.FormatBool(t)
	default:
		f.Value = "—"
	}
	return f, nil
}

// TranscriptEntry is an entry of the transcript of an Attempt: a text of the
// agent, its thinking, a tool it used with its result, or the result of a
// tool of an earlier read.
type TranscriptEntry struct {
	// Kind is "text", "thinking", "tool" or "result".
	Kind string
	Text string
	// Tool is the name of the tool; Hint, a short view of its input, one line
	// that shortHint cuts; Input, its whole input.
	Tool, Hint, Input string
	// ToolID names the tool its result belongs to.
	ToolID string
	// Result is the result of the tool; HasResult says that it has one.
	Result    string
	HasResult bool
	IsError   bool
}

// streamEvent is an event of the transcript, from `claude -p --output-format
// stream-json --verbose`, with the fields the Dashboard reads: the page of
// the Attempt, its content, and the timeline, its metrics. Its types are the
// ones of claudecli.
type streamEvent struct {
	Type string `json:"type"`
	// ParentToolUseID is the tool that launched the subagent that wrote the
	// event; nil or empty in the main thread.
	ParentToolUseID *string `json:"parent_tool_use_id"`
	// NumTurns are the turns of the invocation, in its result event.
	NumTurns *int `json:"num_turns"`
	Message  *struct {
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			InputTokens              int `json:"input_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// mainThread says that e is of the main thread, not of a subagent.
func (e streamEvent) mainThread() bool {
	return e.ParentToolUseID == nil || *e.ParentToolUseID == ""
}

// contentBlock is a block of the content of a message.
type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// readTranscript reads the transcript at path from the offset from: its
// entries in whole lines, up to about transcriptPiece bytes, and the offset of
// the next read. A line still being written waits for the next read. It is
// from, without entries, if the file cannot be read.
func readTranscript(path string, from int64) ([]TranscriptEntry, int64) {
	f, err := os.Open(path) //nolint:gosec // a file of the .factory/ the Dashboard shows
	if err != nil {
		return nil, from
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return nil, from
	}
	r := bufio.NewReader(f)
	var entries []TranscriptEntry
	tools := map[string]int{}
	next := from
	for next-from < transcriptPiece {
		line, err := r.ReadBytes('\n')
		if err != nil {
			break
		}
		next += int64(len(line))
		entries = appendEvent(entries, tools, line)
	}
	return entries, next
}

// appendEvent adds to entries what the event line shows. tools are the
// indexes of the tools of entries by id, to put each result with its tool.
func appendEvent(entries []TranscriptEntry, tools map[string]int, line []byte) []TranscriptEntry {
	var e streamEvent
	if json.Unmarshal(line, &e) != nil || e.Message == nil || (e.Type != claudecli.EventAssistant && e.Type != claudecli.EventUser) {
		return entries
	}
	var blocks []contentBlock
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		return entries
	}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if e.Type == claudecli.EventAssistant && strings.TrimSpace(b.Text) != "" {
				entries = append(entries, TranscriptEntry{Kind: "text", Text: b.Text})
			}
		case "thinking":
			if strings.TrimSpace(b.Thinking) != "" {
				entries = append(entries, TranscriptEntry{Kind: "thinking", Text: b.Thinking})
			}
		case claudecli.BlockToolUse:
			tools[b.ID] = len(entries)
			entries = append(entries, TranscriptEntry{Kind: "tool", Tool: b.Name, ToolID: b.ID, Hint: toolHint(b.Input), Input: indent(b.Input)})
		case "tool_result":
			result := resultText(b.Content)
			if i, ok := tools[b.ToolUseID]; ok {
				entries[i].Result, entries[i].HasResult, entries[i].IsError = result, true, b.IsError
				continue
			}
			entries = append(entries, TranscriptEntry{Kind: "result", ToolID: b.ToolUseID, Result: result, HasResult: true, IsError: b.IsError})
		}
	}
	return entries
}

// shortHint is hint, of an Attempt of the ticket of ws, with the paths of the
// worktree the Atomic Agent works in from its root, so the name of a file is
// not cut, and up to hintLength characters.
func shortHint(hint string, ws workspace.Issue, ticket int) string {
	for _, root := range []string{ws.RunWorktree(), ws.TicketWorktree(ticket)} {
		hint = strings.ReplaceAll(hint, root+string(filepath.Separator), "")
	}
	if r := []rune(hint); len(r) > hintLength {
		return string(r[:hintLength]) + "…"
	}
	return hint
}

// hintLength bounds the short view of the input of a tool.
const hintLength = 120

// toolHint is a view of the input of a tool: its first text field, on one
// line.
func toolHint(input json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(input))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return ""
	}
	for dec.More() {
		if _, err := dec.Token(); err != nil {
			return ""
		}
		var v any
		if err := dec.Decode(&v); err != nil {
			return ""
		}
		if s, ok := v.(string); ok && s != "" {
			return strings.Join(strings.Fields(s), " ")
		}
	}
	return ""
}

// indent is the JSON raw indented, or as it is if it is not JSON.
func indent(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") != nil {
		return string(raw)
	}
	return b.String()
}

// resultText is the text of the content of a tool result: a text, or a list
// of blocks whose texts it joins.
func resultText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var blocks []contentBlock
	if json.Unmarshal(content, &blocks) != nil {
		return string(content)
	}
	texts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	return strings.Join(texts, "\n")
}
