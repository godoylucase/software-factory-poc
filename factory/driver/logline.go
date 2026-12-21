package driver

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// The keys of the attributes of the lines of driver.log, as LogLine names
// them in JSON.
const (
	attrStage      = "stage"
	attrRole       = "role"
	attrTicket     = "ticket"
	attrAttempt    = "attempt"
	attrResume     = "resume"
	attrOperation  = "operation"
	attrOutcome    = "outcome"
	attrCause      = "cause"
	attrTarget     = "target"
	attrError      = "error"
	attrDurationMS = "duration_ms"
)

// LogLine is the schema of a line of driver.log: its time, its level, its
// message (the Msg constants) and the attributes the Driver writes. An
// attribute the line does not have is empty, or nil for the numbers. The
// Driver writes it in JSON; ParseLogLine reads it, and reads the text of a
// previous Driver too.
type LogLine struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"`
	Msg   string    `json:"msg"`
	// Stage, Role, Ticket, Attempt and Resume name the Attempt or the Gate of
	// the line; an Operation has the Stage, the ticket and the Resume it runs
	// in, if any.
	Stage   Stage `json:"stage,omitempty"`
	Role    Role  `json:"role,omitempty"`
	Ticket  *int  `json:"ticket,omitempty"`
	Attempt *int  `json:"attempt,omitempty"`
	Resume  *int  `json:"resume,omitempty"`
	// Operation is the Operation of the lines of an Operation.
	Operation Operation `json:"operation,omitempty"`
	// Outcome is the result of an end line: an Outcome, or LogOutcomeError.
	Outcome string `json:"outcome,omitempty"`
	// Cause is the type of the Failure of an Attempt that failed, and Target
	// the make target that failed of a red Gate.
	Cause  string `json:"cause,omitempty"`
	Target string `json:"target,omitempty"`
	// Error is the error that cut an Attempt or a Gate.
	Error string `json:"error,omitempty"`
	// DurationMS is the duration of an Operation, in milliseconds, on its end
	// line.
	DurationMS *int64 `json:"duration_ms,omitempty"`
}

// ParseLogLine reads a line of driver.log, with or without its newline, in
// the format it has: JSON, or the text of log/slog of a previous Driver,
// since a driver.log keeps the lines of every start. It is false for a line
// of neither, or without its time, its level or its message.
func ParseLogLine(line string) (LogLine, bool) {
	line = strings.TrimRight(line, "\r\n")
	if strings.HasPrefix(line, "{") {
		return parseJSONLine(line)
	}
	return parseTextLine(line)
}

func parseJSONLine(line string) (LogLine, bool) {
	var l LogLine
	if err := json.Unmarshal([]byte(line), &l); err != nil {
		return LogLine{}, false
	}
	if l.Time.IsZero() || l.Level == "" || l.Msg == "" {
		return LogLine{}, false
	}
	return l, true
}

// parseTextLine reads a line of the text format of log/slog: time=, level= and
// msg=, in that order, and the attributes after msg. An attribute it cannot
// parse ends the attributes, not the line.
func parseTextLine(s string) (LogLine, bool) {
	rawTime, rest, ok := textField(s, "time")
	if !ok {
		return LogLine{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, rawTime)
	if err != nil {
		return LogLine{}, false
	}
	level, rest, ok := textField(rest, "level")
	if !ok {
		return LogLine{}, false
	}
	msg, rest, ok := textField(rest, "msg")
	if !ok {
		return LogLine{}, false
	}
	l := LogLine{Time: t, Level: level, Msg: msg}
	for rest != "" {
		key, _, ok := strings.Cut(rest, "=")
		if !ok || key == "" || strings.ContainsAny(key, ` "`) {
			break
		}
		var value string
		value, rest, ok = textField(rest, key)
		if !ok {
			break
		}
		l.setText(key, value)
	}
	return l, true
}

// setText sets the attribute key of l to value, as the text format writes it.
// A number it cannot read stays nil, and a key it does not know is skipped.
func (l *LogLine) setText(key, value string) {
	switch key {
	case attrStage:
		l.Stage = Stage(value)
	case attrRole:
		l.Role = Role(value)
	case attrTicket:
		l.Ticket = textInt(value)
	case attrAttempt:
		l.Attempt = textInt(value)
	case attrResume:
		l.Resume = textInt(value)
	case attrOperation:
		l.Operation = Operation(value)
	case attrOutcome:
		l.Outcome = value
	case attrCause:
		l.Cause = value
	case attrTarget:
		l.Target = value
	case attrError:
		l.Error = value
	case attrDurationMS:
		if n, err := strconv.ParseInt(value, 10, 64); err == nil {
			l.DurationMS = &n
		}
	}
}

func textInt(value string) *int {
	n, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}
	return &n
}

// textField reads key=value at the start of s, with value quoted or bare, and
// returns the value and what follows it.
func textField(s, key string) (value, rest string, ok bool) {
	s, ok = strings.CutPrefix(s, key+"=")
	if !ok {
		return "", "", false
	}
	if strings.HasPrefix(s, `"`) {
		quoted, err := strconv.QuotedPrefix(s)
		if err != nil {
			return "", "", false
		}
		value, err = strconv.Unquote(quoted)
		if err != nil {
			return "", "", false
		}
		return value, strings.TrimPrefix(s[len(quoted):], " "), true
	}
	value, rest, _ = strings.Cut(s, " ")
	return value, rest, true
}
