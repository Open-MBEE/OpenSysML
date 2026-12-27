package repl

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

// noteSummary is the line a debugger command adds when the steps it ran noted
// choice points, guards it could not evaluate or tools that answered equal inputs
// differently beyond the before notes the executor's run started with: how many
// of each, and how to see them.
func (s *Session) noteSummary(notes []runtime.RunNote, before int) []string {
	if before >= len(notes) {
		return nil
	}
	var choices, independent, unevaluable, diverged int
	for _, n := range notes[before:] {
		switch n := n.(type) {
		case runtime.ChoicePoint:
			choices++
			if n.Independent {
				independent++
			}
		case runtime.UnevaluableGuard:
			unevaluable++
		case runtime.ToolDivergence:
			diverged++
		}
	}
	var parts []string
	if choices > 0 {
		part := fmt.Sprintf("%d %s", choices, plural(choices, "choice point", "choice points"))
		if independent > 0 {
			part += fmt.Sprintf(" (%d independent)", independent)
		}
		parts = append(parts, part)
	}
	if unevaluable > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", unevaluable, plural(unevaluable, "guard not evaluable", "guards not evaluable")))
	}
	if diverged > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", diverged, plural(diverged, "tool answer diverged", "tool answers diverged")))
	}
	line := "  " + strings.Join(parts, "; ")
	if s.trace == nil || s.traceSilent {
		line += "; %trace on to see them"
	}
	return []string{line}
}

// tracePrefix marks a recorded execution step, so a trace is distinguishable
// from a command's own output.
const tracePrefix = "[trace] "

// Tracing reports whether execution steps are being recorded.
func (s *Session) Tracing() bool {
	defer s.reading()()
	return s.trace != nil && !s.traceSilent
}

// SetTracing turns recording of execution steps on or off. It takes effect at
// once, on the session's runtime context and on a debugging session already
// under way as well as on everything created afterwards.
func (s *Session) SetTracing(on bool) {
	defer s.enter()()
	s.setTracing(on)
}

// SetRecording records typed execution events without printing trace lines; a
// session already tracing keeps printing them.
func (s *Session) SetRecording(on bool) {
	defer s.enter()()
	if on && s.trace != nil {
		return
	}
	s.setTraceMode(traceModeIf(on, traceRecord))
}

// traceMode is how a session traces: not at all, recording and printing each
// step, or recording alone, for %render-run and the Events query to read.
type traceMode int

const (
	traceOff traceMode = iota
	traceOn
	traceRecord
)

// traceModeIf is mode when on, else traceOff.
func traceModeIf(on bool, mode traceMode) traceMode {
	if on {
		return mode
	}
	return traceOff
}

// parseTraceMode reads a %trace argument.
func parseTraceMode(text string) (traceMode, bool) {
	switch text {
	case "on":
		return traceOn, true
	case "off":
		return traceOff, true
	case "record":
		return traceRecord, true
	}
	return traceOff, false
}

func (m traceMode) String() string {
	switch m {
	case traceOn:
		return "on"
	case traceRecord:
		return "record"
	}
	return "off"
}

// tracingMode is the mode the session traces in.
func (s *Session) tracingMode() traceMode {
	switch {
	case s.trace == nil:
		return traceOff
	case s.traceSilent:
		return traceRecord
	}
	return traceOn
}

func (s *Session) setTracing(on bool) {
	s.setTraceMode(traceModeIf(on, traceOn))
}

// traceHistoryLimit is the most trace records a session keeps for rendering its
// run, so tracing a long session holds a bounded history rather than every run.
const traceHistoryLimit = 100000

// setTraceMode moves the session between trace modes. Between on and record the
// recorder stays, so a run stays renderable; lines recorded before the switch never print.
func (s *Session) setTraceMode(mode traceMode) {
	switch mode {
	case traceOff:
		s.trace = nil
		s.traceSilent = false
	default:
		silent := mode == traceRecord
		switch {
		case s.trace == nil && silent:
			s.trace = runtime.NewEventRecorder(traceHistoryLimit)
		case s.trace == nil:
			s.trace = runtime.NewBoundedTraceRecorder(traceHistoryLimit)
		case s.traceSilent != silent:
			s.trace.Clear()
			s.trace.SetQueryOnly(silent)
		}
		s.traceSilent = silent
	}
	s.attachTrace()
}

func (s *Session) attachTrace() {
	if s.rtCtx != nil {
		s.rtCtx.SetTrace(s.trace)
	}
	if s.actionExec != nil {
		s.actionExec.executor.SetTrace(s.trace)
	}
	if s.stateExec != nil {
		s.stateExec.executor.SetTrace(s.trace)
	}
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// drainTrace returns what was recorded since the last command, prefixed, and
// resets the recorder so each command reports only its own steps.
func (s *Session) drainTrace() []string {
	if s.trace == nil || s.traceSilent {
		return nil
	}
	entries := s.trace.Entries()
	if len(entries) == 0 {
		return nil
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = tracePrefix + e
	}
	s.trace.Clear()
	return out
}
