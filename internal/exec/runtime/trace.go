package runtime

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// traceIndent is one nesting level of evaluation depth in a recorded trace.
const traceIndent = "  "

// TraceKind classifies a trace record.
type TraceKind int

const (
	// TraceLine is a record the trace prints as a line and a query does not read
	// past its text: steps, evaluations, calculations, object lifecycle.
	TraceLine TraceKind = iota
	// TraceAccept is an event a behavior took off its queue: a signal or an
	// operation call. The trace prints no line for it.
	TraceAccept
	// TraceSend is a message posted onto the bus. The trace prints no line for it.
	TraceSend
	// TraceTransition is a transition fired.
	TraceTransition
	// TraceEntry is a state entered.
	TraceEntry
	// TraceExit is a state exited.
	TraceExit
	// TraceDo is one step of a state's do behavior.
	TraceDo
	// TraceChoice is a choice point the run drew.
	TraceChoice
	// TraceGuard is a guard the run read to report a choice and could not evaluate.
	TraceGuard
	// TraceTerminate is a state machine's performance ending without exiting its states:
	// a terminate action, or the end of the occurrence performing it.
	TraceTerminate
	// TraceStep is an action token arriving at a node: over the succession it
	// followed, or where its flow starts. The trace prints no line for it.
	TraceStep
	// TraceWait is an action token parking at an accept node until the message or
	// trigger it awaits arrives. The trace prints no line for it.
	TraceWait
	// TraceAssign is a value a body statement assigned to a feature; the statement's
	// own lines show the evaluation, so the trace prints no line for it.
	TraceAssign
	// TraceDecide is a decision node resolved: its branches and the one taken.
	// The trace prints no line for it.
	TraceDecide
	// TraceComplete is an action's performance completing. The trace prints no line for it.
	TraceComplete
)

// String names the kind as a query reads it.
func (k TraceKind) String() string {
	switch k {
	case TraceLine:
		return "line"
	case TraceAccept:
		return "accept"
	case TraceSend:
		return "send"
	case TraceTransition:
		return "transition"
	case TraceEntry:
		return "entry"
	case TraceExit:
		return "exit"
	case TraceDo:
		return "do"
	case TraceChoice:
		return "choice"
	case TraceGuard:
		return "guard"
	case TraceTerminate:
		return "terminate"
	case TraceStep:
		return "step"
	case TraceWait:
		return "wait"
	case TraceAssign:
		return "assign"
	case TraceDecide:
		return "decide"
	case TraceComplete:
		return "complete"
	}
	return fmt.Sprintf("TraceKind(%d)", int(k))
}

// TraceOrigin is where a record was made: the clock's instant, the object whose
// behavior made it and that behavior, each nil where the run has none.
type TraceOrigin struct {
	At       float64
	Object   *Instance
	Behavior *symbols.Symbol
}

// TraceRecord is one entry of a run's trace. The printed line is derived from
// the record, so what a query reads and what `-trace` prints cannot drift.
type TraceRecord struct {
	Kind   TraceKind
	Origin TraceOrigin
	// State is the state entered, exited or stepped; From and To are a fired
	// transition's endpoints.
	State, From, To string
	// Path qualifies a state by its written enclosing states; Region qualifies
	// the innermost orthogonal region, and is empty outside every region.
	Path, Region string
	// Source is where the state an entry or exit names was declared; zero when unknown.
	Source symbols.Origin
	// Event is the trigger a transition fired on, or the signal or operation an
	// accept or send carries; Payload is the message's payload.
	Event   string
	Payload map[string]Value
	// Message is the Serial of the message a send posted or an accept took; 0 for none.
	Message uint64
	// Target is the object a send was addressed to, nil for a broadcast or a
	// destination named only as text (kept in To).
	Target *Instance
	// Action reports an entry or exit behavior ran with the entry or exit.
	Action bool
	// Note is a TraceChoice's or TraceGuard's note.
	Note RunNote
	// Token is the action token a step, wait, assign, decide or action accept record
	// is about and Step the executor step that made it; 0 for a record of neither.
	Token int64
	Step  int
	// Feature is the feature a TraceAssign wrote and Value what it holds since.
	Feature string
	Value   Value
	// Alternatives are a TraceDecide's branches, as its choice line would name them;
	// the one taken is in To and the decision node in State.
	Alternatives []string
	// text and depth are a TraceLine's line and nesting.
	text  string
	depth int
}

// Line is the line the trace prints for the record; printed is false for a
// record the trace keeps without printing.
func (r TraceRecord) Line() (line string, printed bool) {
	switch r.Kind {
	case TraceLine:
		return strings.Repeat(traceIndent, r.depth) + r.text, true
	case TraceAccept, TraceSend, TraceStep, TraceWait, TraceAssign, TraceDecide, TraceComplete:
		return "", false
	case TraceTransition:
		if r.Event == "" {
			return fmt.Sprintf("transition: %s -> %s", r.From, r.To), true
		}
		return fmt.Sprintf("transition: %s -> %s (event: %s)", r.From, r.To, r.Event), true
	case TraceEntry:
		if r.Action {
			return fmt.Sprintf("enter: %s (entry action)", r.State), true
		}
		return fmt.Sprintf("enter: %s", r.State), true
	case TraceExit:
		if r.Action {
			return fmt.Sprintf("exit: %s (exit action)", r.State), true
		}
		return fmt.Sprintf("exit: %s", r.State), true
	case TraceDo:
		if r.Action {
			return fmt.Sprintf("do: %s (entry action)", r.State), true
		}
		return fmt.Sprintf("do: %s", r.State), true
	case TraceChoice, TraceGuard:
		return r.Note.String(), true
	case TraceTerminate:
		return r.text, true
	}
	return "", false
}

// Text is what a query reads as the record's text: its printed line, or for an
// accept or send its kind and event.
func (r TraceRecord) Text() string {
	if line, printed := r.Line(); printed {
		return line
	}
	switch r.Kind {
	case TraceStep:
		if r.From == "" {
			return "step " + r.To
		}
		return fmt.Sprintf("step %s -> %s", r.From, r.To)
	case TraceAssign:
		return fmt.Sprintf("assign %s = %s", r.Feature, FormatValue(r.Value))
	case TraceDecide:
		return fmt.Sprintf("decide %s -> %s", r.State, r.To)
	case TraceComplete:
		return "complete"
	}
	return r.Kind.String() + " " + r.Event
}

// Machine names the behavior a record came from as its object exhibits it, or
// as declared when it is anonymous or the record has no object.
func (r TraceRecord) Machine() string {
	return machineName(r.Origin.Object, r.Origin.Behavior)
}

// PayloadTexts renders a message payload as `name = value` entries in name order.
func (r TraceRecord) PayloadTexts() []string {
	names := make([]string, 0, len(r.Payload))
	for name := range r.Payload {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, name+" = "+FormatValue(r.Payload[name]))
	}
	return out
}

// TraceRecorder keeps a run's trace as typed records, in the order they were
// made, and prints them as the deterministic lines the golden trace tests read.
//
// Evaluation entries are recorded in post-order: the sub-expressions of an
// expression appear before it, indented one level deeper, so sibling evaluation
// order and nesting are both readable off the trace. A constant sub-expression
// is answered by the semantic constant folder without evaluating its operands,
// so it appears with no children.
//
// Clear marks records printed rather than dropping them: a query reads the whole
// run, or the most recent limit records of one bounded by NewEventRecorder.
type TraceRecorder struct {
	records []TraceRecord
	printed int
	enabled bool
	depth   int
	// queryOnly keeps no TraceLine: nothing prints the recorder, queries read it.
	queryOnly bool
	// limit is the most records kept, 0 for all; dropped and horizon count and date the oldest discarded.
	limit   int
	dropped int
	horizon float64
	// hold is the creation under way whose records may yet be withdrawn, nil outside one.
	hold *traceHold
}

// traceHold is where a recorder stood when a creation began, with the records
// the limit has discarded since that a failure keeps, oldest first.
type traceHold struct {
	at, printed, dropped int
	horizon              float64
	evicted              []TraceRecord
	// older accepts an object the creation did not make, whose records a failure keeps.
	older func(*Instance) bool
	// lost and lostAt count and date the evicted records over the limit, gone either way.
	lost   int
	lostAt float64
}

// evict sets aside the records the limit discards that a failure keeps: those
// made before the creation, and those of an object older than it.
func (h *traceHold) evict(records []TraceRecord, first, limit int) {
	for i, r := range records {
		if first+i < h.at || r.Origin.Object == nil || h.older(r.Origin.Object) {
			h.evicted = append(h.evicted, r)
		}
	}
	if over := len(h.evicted) - limit; over > 0 {
		h.lost, h.lostAt = h.lost+over, h.evicted[over-1].Origin.At
		h.evicted = append(h.evicted[:0], h.evicted[over:]...)
	}
}

// beginHold opens a creation whose records withdraw can take back, nil for a
// recorder that prints its trace (a trace shows what ran) or one already holding.
func (tr *TraceRecorder) beginHold(older func(*Instance) bool) *traceHold {
	if !tr.enabled || !tr.queryOnly || tr.hold != nil {
		return nil
	}
	tr.hold = &traceHold{at: tr.mark(), printed: tr.printed, dropped: tr.dropped, horizon: tr.horizon, older: older}
	return tr.hold
}

// endHold closes the creation hold opened, keeping its records.
func (tr *TraceRecorder) endHold(hold *traceHold) {
	if hold != nil {
		tr.hold = nil
	}
}

// withdraw closes a failed creation: the records made since hold by an object gone
// accepts are dropped, and the records they pushed past the limit are kept again.
func (tr *TraceRecorder) withdraw(hold *traceHold, gone func(*Instance) bool) {
	if hold == nil {
		return
	}
	tr.hold = nil
	kept := max(hold.at-tr.dropped, 0)
	records := append(hold.evicted, tr.records[:kept]...)
	for _, r := range tr.records[kept:] {
		if r.Origin.Object == nil || !gone(r.Origin.Object) {
			records = append(records, r)
		}
	}
	tr.records, tr.printed, tr.dropped, tr.horizon = records, hold.printed, hold.dropped+hold.lost, hold.horizon
	if hold.lost > 0 {
		tr.horizon = hold.lostAt
	}
	tr.trim()
}

// NewTraceRecorder creates a new trace recorder.
func NewTraceRecorder() *TraceRecorder {
	return &TraceRecorder{
		records: make([]TraceRecord, 0),
		enabled: true,
	}
}

// NewEventRecorder creates a recorder nothing prints, keeping the most recent limit records (all when 0).
func NewEventRecorder(limit int) *TraceRecorder {
	return &TraceRecorder{
		records:   make([]TraceRecord, 0),
		enabled:   true,
		queryOnly: true,
		limit:     max(limit, 0),
	}
}

// SetQueryOnly stops the recorder keeping the lines a trace prints, or has it
// keep them again; the records it holds stay either way.
func (tr *TraceRecorder) SetQueryOnly(queryOnly bool) {
	tr.queryOnly = queryOnly
}

// disable disables trace recording.
func (tr *TraceRecorder) disable() {
	tr.enabled = false
}

// add keeps one record.
func (tr *TraceRecorder) add(r TraceRecord) {
	if !tr.enabled || (tr.queryOnly && r.Kind == TraceLine) {
		return
	}
	tr.records = append(tr.records, r)
	tr.trim()
}

// trim drops the oldest records past the limit, remembering how many and up to when.
func (tr *TraceRecorder) trim() {
	if tr.limit == 0 || len(tr.records) <= tr.limit {
		return
	}
	n := len(tr.records) - tr.limit
	if tr.hold != nil {
		tr.hold.evict(tr.records[:n], tr.dropped, tr.limit)
	}
	tr.dropped += n
	tr.horizon = tr.records[n-1].Origin.At
	tr.printed = max(tr.printed-n, 0)
	tr.records = tr.records[n:]
}

// Dropped reports how many records the limit discarded and the instant of the last of them.
func (tr *TraceRecorder) Dropped() (count int, upTo float64) {
	return tr.dropped, tr.horizon
}

// line keeps a TraceLine at nesting depth 0.
func (tr *TraceRecorder) line(text string) {
	tr.add(TraceRecord{Kind: TraceLine, text: text})
}

// recordActionStep records an action executor step with active tokens.
// Tokens are sorted by ID for deterministic output.
func (tr *TraceRecorder) recordActionStep(step int, tokens []Token) {
	if !tr.enabled {
		return
	}

	if len(tokens) == 0 {
		tr.line(fmt.Sprintf("step %d: no active tokens", step))
		return
	}

	// Sort tokens by ID for determinism
	sorted := make([]Token, len(tokens))
	copy(sorted, tokens)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].ID < sorted[j].ID
	})

	// Format: step N: token T1@node1, token T2@node2
	var parts []string
	for _, t := range sorted {
		nodeName := nodeIdentifier(t.Node())
		parts = append(parts, fmt.Sprintf("token %d@%s", t.ID, nodeName))
	}

	tr.line(fmt.Sprintf("step %d: %s", step, strings.Join(parts, ", ")))
}

// RecordNote records a run's note where it was made: before the step line of the
// action step it belongs to, or before the transition it decided.
func (tr *TraceRecorder) RecordNote(origin TraceOrigin, n RunNote) {
	kind := TraceChoice
	if _, isGuard := n.(UnevaluableGuard); isGuard {
		kind = TraceGuard
	}
	tr.add(TraceRecord{Kind: kind, Origin: origin, Note: n})
}

// mark is the whole-run position the next record takes, for recordAcceptAt to insert there later.
func (tr *TraceRecorder) mark() int {
	return tr.dropped + len(tr.records)
}

// recordAcceptAt records an accept as RecordAccept does, placed at mark: before
// the records the dispatch of the event made. A mark already printed stays printed.
func (tr *TraceRecorder) recordAcceptAt(mark int, origin TraceOrigin, serial uint64, event string, payload map[string]Value) {
	if !tr.enabled {
		return
	}
	record := TraceRecord{Kind: TraceAccept, Origin: origin, Event: event, Message: serial, Payload: payload}
	mark = min(max(mark-tr.dropped, 0), len(tr.records))
	tr.records = append(tr.records, TraceRecord{})
	copy(tr.records[mark+1:], tr.records[mark:])
	tr.records[mark] = record
	if mark < tr.printed {
		tr.printed++
	}
	tr.trim()
}

// RecordStateTransition records a transition fired, with the trigger it fired on.
func (tr *TraceRecorder) RecordStateTransition(origin TraceOrigin, fromState, toState, event string) {
	tr.add(TraceRecord{Kind: TraceTransition, Origin: origin, From: fromState, To: toState, Event: event})
}

// RecordAccept records an event a behavior took off its queue: the signal or
// operation it names, with the payload it carries.
func (tr *TraceRecorder) RecordAccept(origin TraceOrigin, serial uint64, event string, payload map[string]Value) {
	tr.add(TraceRecord{Kind: TraceAccept, Origin: origin, Event: event, Message: serial, Payload: payload})
}

// recordActionAccept records an accept node taking a message off the queue, as
// RecordAccept does, under the token and node that took it.
func (tr *TraceRecorder) recordActionAccept(origin TraceOrigin, token int64, step int, node string, serial uint64, event string, payload map[string]Value) {
	tr.add(TraceRecord{Kind: TraceAccept, Origin: origin, Token: token, Step: step, State: node, Event: event, Message: serial, Payload: payload})
}

// recordTokenStep records token arriving at node to in step: over the succession
// from from, or where its flow starts when from is empty.
func (tr *TraceRecorder) recordTokenStep(origin TraceOrigin, token int64, step int, from, to string) {
	tr.add(TraceRecord{Kind: TraceStep, Origin: origin, Token: token, Step: step, From: from, To: to})
}

// recordTokenWait records token parking at accept node node for awaited: the
// message type, or the trigger, it waits for.
func (tr *TraceRecorder) recordTokenWait(origin TraceOrigin, token int64, step int, node, awaited string) {
	tr.add(TraceRecord{Kind: TraceWait, Origin: origin, Token: token, Step: step, State: node, Event: awaited})
}

// recordAssign records the statement token steps at node writing value to feature.
func (tr *TraceRecorder) recordAssign(origin TraceOrigin, token int64, step int, node, feature string, value Value) {
	tr.add(TraceRecord{Kind: TraceAssign, Origin: origin, Token: token, Step: step, State: node, Feature: feature, Value: value})
}

// recordDecide records token resolving decision node node among alternatives, taking taken.
func (tr *TraceRecorder) recordDecide(origin TraceOrigin, token int64, step int, node string, alternatives []string, taken string) {
	tr.add(TraceRecord{Kind: TraceDecide, Origin: origin, Token: token, Step: step, State: node, Alternatives: alternatives, To: taken})
}

// recordActionComplete records the action's performance completing in step.
func (tr *TraceRecorder) recordActionComplete(origin TraceOrigin, step int) {
	tr.add(TraceRecord{Kind: TraceComplete, Origin: origin, Step: step})
}

// RecordSend records a message posted onto the bus by the object at origin, or
// from outside the run where it has none.
func (tr *TraceRecorder) RecordSend(origin TraceOrigin, msg Message, target *Instance) {
	event := msg.SignalType
	if msg.EventName != "" {
		event = msg.EventName
	}
	tr.add(TraceRecord{Kind: TraceSend, Origin: origin, Event: event, Message: msg.Serial, To: msg.Target, Target: target, Payload: msg.Payload})
}

// recordStateTerminate records a state machine's performance ending without exiting its
// states: a terminate action, or the end of the occurrence performing it.
func (tr *TraceRecorder) recordStateTerminate(origin TraceOrigin, stop string, abandoned []string) {
	text := fmt.Sprintf("terminate: %s", stop)
	if len(abandoned) == 0 {
		tr.add(TraceRecord{Kind: TraceTerminate, Origin: origin, text: text})
	} else {
		text += fmt.Sprintf(" (do behavior abandoned: %s)", strings.Join(abandoned, ", "))
		tr.add(TraceRecord{Kind: TraceTerminate, Origin: origin, text: text})
	}
}

// recordStateEndedWithOccurrence records the machine's performance ending with the
// occurrence a `terminate` named, with the states whose do behaviors it abandoned.
func (tr *TraceRecorder) recordStateEndedWithOccurrence(origin TraceOrigin, machine string, abandoned []string) {
	text := fmt.Sprintf("terminated with occurrence: %s", machine)
	if len(abandoned) == 0 {
		tr.add(TraceRecord{Kind: TraceTerminate, Origin: origin, text: text})
	} else {
		text += fmt.Sprintf(" (do behavior abandoned: %s)", strings.Join(abandoned, ", "))
		tr.add(TraceRecord{Kind: TraceTerminate, Origin: origin, text: text})
	}
}

// RecordStateEntry records entering a state with optional entry action execution.
func (tr *TraceRecorder) RecordStateEntry(origin TraceOrigin, state, path, region string, hasEntryAction bool) {
	tr.recordStateEntryWithSource(origin, state, path, region, hasEntryAction, symbols.Origin{})
}

// recordStateEntryWithSource records entering a state with its declaration origin.
func (tr *TraceRecorder) recordStateEntryWithSource(origin TraceOrigin, state, path, region string, hasEntryAction bool, source symbols.Origin) {
	tr.add(TraceRecord{
		Kind: TraceEntry, Origin: origin, State: state, Path: path, Region: region,
		Source: source, Action: hasEntryAction,
	})
}

// RecordStateExit records exiting a state with optional exit action execution.
func (tr *TraceRecorder) RecordStateExit(origin TraceOrigin, state, path, region string, hasExitAction bool) {
	tr.recordStateExitWithSource(origin, state, path, region, hasExitAction, symbols.Origin{})
}

// recordStateExitWithSource records exiting a state with its declaration origin.
func (tr *TraceRecorder) recordStateExitWithSource(origin TraceOrigin, state, path, region string, hasExitAction bool, source symbols.Origin) {
	tr.add(TraceRecord{
		Kind: TraceExit, Origin: origin, State: state, Path: path, Region: region,
		Source: source, Action: hasExitAction,
	})
}

// recordActionNodeEnter records a token entering the flow an action node owns,
// whose steps are that node's subperformances.
func (tr *TraceRecorder) recordActionNodeEnter(node string) {
	tr.line(fmt.Sprintf("enter action node: %s", node))
}

// recordActionNodeExit records the flow an action node owns having completed,
// which is when the node itself completes.
func (tr *TraceRecorder) recordActionNodeExit(node string) {
	tr.line(fmt.Sprintf("leave action node: %s", node))
}

// recordActionTerminate records a performance ended by a terminate, with the tokens
// dropped from its flow in the order they were, lowest ID first.
func (tr *TraceRecorder) recordActionTerminate(perf string, dropped []Token) {
	if !tr.enabled {
		return
	}
	if len(dropped) == 0 {
		tr.line(fmt.Sprintf("terminate %s: no token dropped", perf))
		return
	}
	parts := make([]string, 0, len(dropped))
	for _, t := range dropped {
		parts = append(parts, fmt.Sprintf("token %d@%s", t.ID, nodeIdentifier(t.Node())))
	}
	tr.line(fmt.Sprintf("terminate %s: dropped %s", perf, strings.Join(parts, ", ")))
}

// recordActionTerminatePending records a performance a terminate ended at a parked token:
// one waiting at an accept, or one whose step had yet to begin.
func (tr *TraceRecorder) recordActionTerminatePending(perf string, waiting bool) {
	how := "ended before it began"
	if waiting {
		how = "ended waiting"
	}
	tr.line(fmt.Sprintf("terminate %s: %s", perf, how))
}

// recordCalcEnter records entering a calc invocation and opens a nesting level.
func (tr *TraceRecorder) recordCalcEnter(name string) {
	tr.recordCalculationEnter("calc", name)
}

// recordCalculationEnter records entering a calculation of the given kind — a
// calc, or an analysis case — and opens a nesting level.
func (tr *TraceRecorder) recordCalculationEnter(kind, name string) {
	tr.record(fmt.Sprintf("enter %s %s", kind, name))
	tr.depth++
}

// recordCalcBind records binding one calc input parameter. source names where
// the value came from ("argument" or "default").
func (tr *TraceRecorder) recordCalcBind(param string, value Value, source string) {
	tr.record(fmt.Sprintf("bind %s = %s [%s]", param, FormatTraceValue(value), source))
}

// recordStatement records one body statement about to run and opens a nesting
// level for the expressions it evaluates and the statements it contains.
func (tr *TraceRecorder) recordStatement(label string) {
	tr.record("stmt " + label)
	tr.depth++
}

// recordLoopIteration records one iteration of a loop and opens a nesting level
// for what that iteration does, which is how a loop's progress is readable off
// the trace.
func (tr *TraceRecorder) recordLoopIteration(iteration int) {
	tr.record(fmt.Sprintf("iteration %d", iteration))
	tr.depth++
}

// endStatement closes the level recordStatement or recordLoopIteration opened.
func (tr *TraceRecorder) endStatement() {
	tr.closeLevel()
}

// recordCalcExit closes a calc invocation's nesting level and records its result.
func (tr *TraceRecorder) recordCalcExit(name string, result Value) {
	tr.recordCalculationExit("calc", name, result)
}

// recordCalculationExit closes a calculation's nesting level and records its result.
func (tr *TraceRecorder) recordCalculationExit(kind, name string, result Value) {
	tr.closeLevel()
	tr.record(fmt.Sprintf("exit %s %s -> %s", kind, name, FormatTraceValue(result)))
}

// recordCalcExitError closes a calc invocation that failed, recording why.
// The failure is part of the ordering contract: it says how far binding and
// evaluation got before the calc gave up.
func (tr *TraceRecorder) recordCalcExitError(name string, err error) {
	tr.recordCalculationExitError("calc", name, err)
}

// recordCalculationExitError closes a calculation that failed, recording why.
func (tr *TraceRecorder) recordCalculationExitError(kind, name string, err error) {
	tr.closeLevel()
	tr.record(fmt.Sprintf("exit %s %s -> error: %v", kind, name, err))
}

// beginEval opens a nesting level for one expression's sub-expressions.
func (tr *TraceRecorder) beginEval() {
	tr.depth++
}

// endEval closes the level beginEval opened and records the expression's
// outcome, so the entry appears after the sub-expressions it consumed.
func (tr *TraceRecorder) endEval(label string, value Value, err error) {
	if tr.depth > 0 {
		tr.depth--
	}
	if err != nil {
		tr.record(fmt.Sprintf("eval %s -> error: %v", label, err))
		return
	}
	tr.record(fmt.Sprintf("eval %s -> %s", label, FormatTraceValue(value)))
}

// nesting is the depth the next entry is recorded at, 0 for no recorder.
func (tr *TraceRecorder) nesting() int {
	if tr == nil {
		return 0
	}
	return tr.depth
}

// setNesting sets the depth the next entry is recorded at: work pausing mid-entry
// closes the levels it holds open while other work records, reopening them when resumed.
func (tr *TraceRecorder) setNesting(depth int) {
	if tr != nil {
		tr.depth = max(depth, 0)
	}
}

// closeLevel closes the innermost nesting level an entry opened.
func (tr *TraceRecorder) closeLevel() {
	if tr.depth > 0 {
		tr.depth--
	}
}

// record appends one entry at the current nesting depth. Depth is tracked
// whether or not recording is enabled, so nesting stays consistent across a
// recorder that is disabled and re-enabled mid-evaluation.
func (tr *TraceRecorder) record(entry string) {
	tr.add(TraceRecord{Kind: TraceLine, text: entry, depth: tr.depth})
}

// recordDoStep records one action of a state's do behavior, which is how the
// interleaving of concurrently active states' do behaviors becomes visible.
func (tr *TraceRecorder) recordDoStep(origin TraceOrigin, state, path, region string) {
	tr.add(TraceRecord{Kind: TraceDo, Origin: origin, State: state, Path: path, Region: region})
}

// recordEntryStep records one action of a state's parked entry behavior gone on with in a do round.
func (tr *TraceRecorder) recordEntryStep(origin TraceOrigin, state, path, region string) {
	tr.add(TraceRecord{Kind: TraceDo, Origin: origin, State: state, Path: path, Region: region, Action: true})
}

// recordCrossing records a zero crossing of a dynamics at the instant it was
// located, in full: an instant inside a step is no round number.
func (tr *TraceRecorder) recordCrossing(crossing, action string, time float64) {
	tr.line(fmt.Sprintf("event: zero crossing %s of %s (t=%s)", crossing, action, semantics.FormatReal(time)))
}

// recordStateSpaceStep records the state a dynamics holds at an instant, with the
// output it computes there: one `(t, x)` sample of the run.
func (tr *TraceRecorder) recordStateSpaceStep(action string, time float64, state, output Value) {
	if !tr.enabled {
		return
	}
	tr.line(fmt.Sprintf("state: %s t=%s x=%s y=%s",
		action, semantics.FormatReal(time), FormatValue(state), FormatValue(output)))
}

// recordObjectMaterialized records an object being materialized, before any
// behavior of it starts.
func (tr *TraceRecorder) recordObjectMaterialized(typeName string, id int64) {
	tr.line(fmt.Sprintf("materialize: %s #%d", typeName, id))
}

// recordOccurrenceCreated records `create` starting an object during a call.
func (tr *TraceRecorder) recordOccurrenceCreated(typeName string, id int64) {
	tr.line(fmt.Sprintf("create: %s #%d", typeName, id))
}

// recordOccurrenceDestroyed records an object ending by `destroy`.
func (tr *TraceRecorder) recordOccurrenceDestroyed(typeName string, id int64) {
	tr.line(fmt.Sprintf("destroy: %s #%d", typeName, id))
}

// recordOccurrenceTerminated records an occurrence ending by `terminate`.
func (tr *TraceRecorder) recordOccurrenceTerminated(typeName string, id int64) {
	tr.line(fmt.Sprintf("terminate: %s #%d", typeName, id))
}

// recordBehaviorStart records an object's own execution of a behavior its type
// exhibits or performs starting.
func (tr *TraceRecorder) recordBehaviorStart(kind, name string, id int64) {
	tr.line(fmt.Sprintf("start: %s %s of #%d", kind, name, id))
}

// recordBehaviorRun records an object's behavior being advanced, which is how
// the interleaving of several objects' behaviors becomes visible.
func (tr *TraceRecorder) recordBehaviorRun(kind, name string, id int64) {
	tr.line(fmt.Sprintf("run: %s %s of #%d", kind, name, id))
}

// Entries returns the lines of the records made since the last Clear, in order.
func (tr *TraceRecorder) Entries() []string {
	entries := make([]string, 0, len(tr.records)-tr.printed)
	for _, r := range tr.records[tr.printed:] {
		if line, printed := r.Line(); printed {
			entries = append(entries, line)
		}
	}
	return entries
}

// Records returns the records kept in order, printed ones included. The slice is read-only.
func (tr *TraceRecorder) Records() []TraceRecord {
	return tr.records
}

// String returns the trace as a single string (newline-separated entries).
func (tr *TraceRecorder) String() string {
	return strings.Join(tr.Entries(), "\n")
}

// Clear marks every record printed, so Entries starts over, and resets nesting depth.
func (tr *TraceRecorder) Clear() {
	tr.printed = len(tr.records)
	tr.depth = 0
}

// FormatTraceValue renders a runtime value canonically for a trace. Set
// elements are sorted by their rendering, since a set has no order of its own
// and its backing map does not iterate in a stable one.
func FormatTraceValue(v Value) string {
	switch v.Kind {
	case ValConst:
		return formatConst(v.Const)
	case ValNull:
		return "null"
	case ValString:
		return strconv.Quote(v.Str())
	case ValInstance:
		return fmt.Sprintf("instance#%d", v.Instance)
	case ValSequence:
		if v.Sequence() == nil {
			return "()"
		}
		var parts []string
		for _, elem := range listedElements(v) {
			parts = append(parts, FormatTraceValue(elem))
		}
		if seq := requiredTail(v); seq != nil {
			parts = append(parts, formatRequired(seq))
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case ValSet:
		if v.Set() == nil {
			return "{}"
		}
		parts := make([]string, 0, v.Set().Size())
		for _, elem := range v.Set().Elements() {
			parts = append(parts, FormatTraceValue(elem))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case ValQuantity:
		if v.Quantity() == nil {
			return v.Kind.String()
		}
		// A unit-carrying value is rendered as the REPL renders it, with the
		// magnitude in the trace's own convention for numbers.
		return v.Quantity().TextWithMagnitude(formatConst(v.Quantity().Num))
	case ValVariant:
		if v.Variant() == nil {
			return v.Kind.String()
		}
		return v.Variant().Name
	case ValEnumLiteral:
		return v.LiteralText()
	case ValComplex:
		return FormatComplex(v.Complex())
	case ValArray:
		if v.Array() == nil {
			return v.Kind.String()
		}
		return v.Array().Format(FormatTraceValue)
	case ValVector:
		if v.Vector() == nil {
			return v.Kind.String()
		}
		return v.Vector().format(formatConst)
	case ValVectorQuantity:
		if v.VectorQuantity() == nil {
			return v.Kind.String()
		}
		return v.VectorQuantity().format(formatConst)
	case ValTensorQuantity:
		if v.TensorQuantity() == nil {
			return v.Kind.String()
		}
		return v.TensorQuantity().format(formatConst)
	case ValMeasurementRef:
		if v.MeasurementRef() == nil {
			return v.Kind.String()
		}
		return v.MeasurementRef().String()
	case ValCoordinateFrame:
		if v.CoordinateFrame() == nil {
			return v.Kind.String()
		}
		return v.CoordinateFrame().String()
	case ValCoordinateTransformation:
		if v.CoordinateTransformation() == nil {
			return v.Kind.String()
		}
		return v.CoordinateTransformation().String()
	case valExpr:
		return fmt.Sprintf("expr(%s)", traceLabel(v.expr()))
	case ValFunction:
		return fmt.Sprintf("calc(%s)", v.FunctionName())
	case ValMetaobject:
		return v.metaobjectText()
	case ValUndetermined:
		return fmt.Sprintf("undetermined(%s)", v.Undetermined().Reason())
	default:
		return v.Kind.String()
	}
}

// formatConst renders a folded constant. Reals print with the shortest form
// that round-trips, so the same value always renders the same way.
func formatConst(c semantics.Value) string {
	switch c.Kind {
	case semantics.ValInt:
		return c.FormatInt()
	case semantics.ValReal:
		return semantics.FormatReal(c.Real)
	case semantics.ValRational:
		return c.FormatRational()
	case semantics.ValBool:
		return strconv.FormatBool(c.Bool)
	case semantics.ValInfinity:
		return semantics.FormatConst(c)
	default:
		return "invalid"
	}
}

// literalLabel prefixes the trace label of a literal expression.
const literalLabel = "literal "

// traceLabel names an expression node for a trace: its kind plus the token that
// identifies it, which is stable across reformatting of the source.
func traceLabel(node ast.Node) string {
	switch n := node.(type) {
	case nil:
		return "nil"
	case *ast.LiteralInteger:
		return literalLabel + n.Value
	case *ast.LiteralReal:
		return literalLabel + n.Value
	case *ast.LiteralBool:
		return literalLabel + strconv.FormatBool(n.Value)
	case *ast.LiteralString:
		return literalLabel + n.Value
	case *ast.LiteralInfinity:
		return "literal *"
	case *ast.NullExpr:
		return "null"
	case *ast.FeatureReference:
		return "feature " + qualifiedNameToString(n.Name)
	case *ast.QualifiedName:
		return "feature " + qualifiedNameToString(n)
	case *ast.FeatureChainExpr:
		return "chain " + qualifiedNameToString(n.Member)
	case *ast.OperatorExpr:
		return "operator " + n.Operator.String()
	case *ast.InvocationExpr:
		return "invoke " + qualifiedNameToString(n.Type)
	case *ast.SequenceExpr:
		return fmt.Sprintf("sequence of %d", len(n.Elements))
	case *ast.CollectExpr:
		return "collect"
	case *ast.SelectExpr:
		return "select"
	case *ast.IndexExpr:
		return "index"
	case *ast.BodyExpr:
		return "body"
	case *ast.ConstructorExpr:
		return "construct " + qualifiedNameToString(n.Type)
	case *ast.MetadataAccessExpr:
		return "metadata"
	case *ast.CastExpr:
		return "cast " + qualifiedNameToString(n.TargetType)
	default:
		return nodeIdentifier(node)
	}
}

// nodeIdentifier returns a stable identifier for an AST node.
// Prefers named nodes (Ident.Name), falls back to node type.
func nodeIdentifier(node ast.Node) string {
	if node == nil {
		return "nil"
	}

	switch n := node.(type) {
	case *ast.Usage:
		// A step written as a redefinition is traced under the name it
		// answers to, the one it redefines.
		if name, _ := ast.EffectiveName(n); name != "" {
			return name
		}
		return fmt.Sprintf("usage_%s", n.Kind)
	case *ast.Definition:
		if n.Ident.Name != "" {
			return n.Ident.Name
		}
		return fmt.Sprintf("def_%s", n.Kind)
	case *ast.StateNode:
		if n.Name != "" {
			return n.Name
		}
		return "state_anonymous"
	case *ast.InitialNode:
		return controlNodeName(n.Name(), "initial")
	case *ast.FinalNode:
		return "done"
	case *ast.ForkNode:
		return controlNodeName(n.Name, "fork")
	case *ast.JoinNode:
		return controlNodeName(n.Name, "join")
	case *ast.MergeNode:
		return controlNodeName(n.Name, "merge")
	case *ast.DecisionNode:
		return controlNodeName(n.Name, "decision")
	case *ast.ActionExecutionNode:
		return controlNodeName(n.Name, "action")
	case *ast.PseudostateNode:
		return controlNodeName(n.Name, n.Kind.String())
	case *ast.StateRegion:
		return controlNodeName(n.Name, "region")
	case *ast.WhileLoopActionNode:
		variable, _ := n.Variable.DeclaredName()
		return loopLabel(n.Kind, variable, n.Condition != nil)
	case *ast.IfActionNode:
		return "if"
	case *ast.IfBranchNode:
		return n.Kind.String()
	case *ast.AssignmentActionNode:
		return "assign " + chainText(n.Target)
	case *ast.SendStatement:
		return "send"
	case *ast.PerformActionNode:
		if inv := n.PerformedInvocation(); inv != nil {
			return "perform " + qualifiedNameToString(inv.Type)
		}
		return "perform " + chainText(n.ActionRef)
	case *ast.TerminateStatement:
		if n.Target != nil {
			return "terminate " + chainText(n.Target)
		}
		return "terminate"
	case *ast.AcceptActionUsage:
		return controlNodeName(n.Name, "accept")
	default:
		return fmt.Sprintf("%T", node)
	}
}

// loopLabel names a loop by the keywords that introduce and end it and, for a
// `for` loop, the variable it binds.
func loopLabel(kind ast.LoopKind, variable string, conditioned bool) string {
	switch kind {
	case ast.LoopFor:
		return "for " + variable
	case ast.LoopUntil:
		if !conditioned {
			return "loop"
		}
		return "loop until"
	default:
		return "while"
	}
}

// controlNodeName names an unnamed control node by what it does, since a Go
// type name means nothing to someone reading a trace.
func controlNodeName(name, kind string) string {
	if name != "" {
		return name
	}
	return kind
}

// recordCalcUsageExit closes the nesting level of a calc usage's evaluation,
// which computes the usage's output features rather than one result, so there is
// no single value to record for it.
func (tr *TraceRecorder) recordCalcUsageExit(kind, name string) {
	tr.closeLevel()
	tr.record(fmt.Sprintf("exit %s %s", kind, name))
}

// recordCalcUsageReuse records a calc usage read again with the inputs it
// already ran over, whose values come from that one run. It opens no nesting
// level of its own, since nothing runs.
func (tr *TraceRecorder) recordCalcUsageReuse(kind, name string) {
	tr.record(fmt.Sprintf("reuse %s %s", kind, name))
}

// recordCalcOutput records the value one output feature of a calc usage took.
// The outputs appear after the one evaluation of the usage's body they are read
// from, which is how the trace shows that reading several of them ran it once.
func (tr *TraceRecorder) recordCalcOutput(calc, output string, value Value) {
	tr.record(fmt.Sprintf("output %s.%s = %s", calc, output, FormatTraceValue(value)))
}
