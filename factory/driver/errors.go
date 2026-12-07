package driver

import (
	"errors"
	"fmt"
)

// exitCause is why a start of the Run ended, as the Run Summary records it.
type exitCause string

// The causes of an exit besides the cause of the last failed Attempt of a
// Stage that ran out of them (gate, schema, runtime, timeout, side_effect or
// conflict), which is also the cause of a failure of the runtime that stops
// the Run: the pull request ready, a Report with blocked or with
// open_question (also tickets in needs-info that hold the Run), and anything
// else that stops the Run.
const (
	exitPRReady      exitCause = "pr_ready"
	exitBlocked      exitCause = "blocked"
	exitOpenQuestion exitCause = "open_question"
	exitError        exitCause = "error"
)

// stop is the error of a Run that stops. Its message says why and what the
// HumanEngineer has to do; its Stage and its cause go to the Run Summary.
type stop struct {
	stage Stage
	cause exitCause
	// target is the make target that failed when cause is gate.
	target string
	msg    string
}

func (s *stop) Error() string {
	return s.msg
}

// withCause sets the cause of err, a stop, for the Run Summary.
func withCause(cause exitCause, err error) error {
	if s, ok := errors.AsType[*stop](err); ok {
		s.cause = cause
	}
	return err
}

// withGateTarget sets the cause of err, a stop, to gate with the make target
// that failed, for the Run Summary.
func withGateTarget(target string, err error) error {
	if s, ok := errors.AsType[*stop](err); ok {
		s.cause, s.target = exitCause(causeGate), target
	}
	return err
}

func stageErr(stage Stage, format string, args ...any) error {
	return &stop{stage: stage, cause: exitError, msg: fmt.Sprintf("Stage %s: "+format, append([]any{stage}, args...)...)}
}

// stopErr is the error of a Run that stops in Attempt attempt of stage: it
// says the cause and what the HumanEngineer has to do.
func stopErr(stage Stage, attempt int, cause, todo string) error {
	return &stop{stage: stage, cause: exitError, msg: fmt.Sprintf("Stage %s, Attempt %d: %s. Qué hacer: %s", stage, attempt, cause, todo)}
}

// stageStopErr is the error of a Run that stops in stage outside any
// Attempt: it says the cause and what the HumanEngineer has to do.
func stageStopErr(stage Stage, cause, todo string) error {
	return &stop{stage: stage, cause: exitError, msg: fmt.Sprintf("Stage %s: %s. Qué hacer: %s", stage, cause, todo)}
}

func attemptErr(stage Stage, attempt int, format string, args ...any) error {
	return &stop{stage: stage, cause: exitError, msg: fmt.Sprintf("Stage %s, Attempt %d: "+format, append([]any{stage, attempt}, args...)...)}
}

func preflightErr(format string, args ...any) error {
	return fmt.Errorf("preflight: "+format, args...)
}
