package runtime

import (
	"cmp"
	"container/heap"
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Token represents a control token in action execution. It carries no values of
// its own: the action's features are one space every token shares (see ActionExecutor.Data).
type Token struct {
	ID              int64   // Unique token ID
	Location        NodeRef // Current node position, by id in its flow
	repetition      int64   // Nonzero when this token is one performance of a repeated step.
	repetitionGroup repetitionGroupID

	// Via is the succession the token travelled to reach Location; the zero edge for a
	// token no succession delivered (a flow's first, or the one a synchronized node performs with).
	Via lower.ActionEdge

	// moved is the sweep of its flow that last moved the token along a succession
	// (ActionExecutor.sweep): until that sweep ends, it has not arrived.
	moved uint64

	// Wait records that this token is parked at an accept node: the accept
	// found no message it could consume, so the action is suspended there
	// until one arrives. It is nil for every token that is free to advance.
	Wait *AcceptWait

	// frame is the activation of a nested action node's own flow this token is
	// running in, nil for a token in the action's own flow (action_subflow.go).
	frame *actionFrame

	// body is the work of this token's step a breakpoint paused, resumed by the
	// next step (action_body_run.go); nil for a token with none pending.
	body *bodyRun

	// control is what the token's path stands on: each decision it passed whose
	// guard read or draw was order-dependent, until the node its branches rejoin at.
	control []tokenControl
	// accepted is what the message the token's accept node took stood on, for
	// the marks of what the node's performance binds from it.
	accepted []int64
}

// tokenControl is one decision a token's path stands on: the choice points its
// guard read or draw stood on, and the nodes every branch of the decision reaches,
// where the path no longer depends on which branch was taken.
type tokenControl struct {
	by   []int64
	ends map[NodeRef]bool
}

// unionControl is the controls of two paths that meet: a decision both passed,
// standing on the same choice points until the same ends, counts once.
func unionControl(a, b []tokenControl) []tokenControl {
	out := slices.Clone(a)
	for _, c := range b {
		if !slices.ContainsFunc(out, func(o tokenControl) bool {
			return slices.Equal(o.by, c.by) && maps.Equal(o.ends, c.ends)
		}) {
			out = append(out, c)
		}
	}
	return out
}

// controlSerials is every choice point the token's path stands on.
func (t Token) controlSerials() []int64 {
	var out []int64
	for _, c := range t.control {
		out = unionSerials(out, c.by)
	}
	return out
}

// underControl is the token with its path standing on one more decision.
func (t *Token) underControl(by []int64, ends map[NodeRef]bool) {
	if len(by) == 0 {
		return
	}
	t.control = append(slices.Clone(t.control), tokenControl{by: by, ends: ends})
}

// Within lists the nested action nodes whose own flows the token runs in,
// outermost first; empty for a token in the action's own flow.
func (t Token) Within() []NodeRef {
	return t.frame.within()
}

// label names the node the token stands at as a trace does.
func (t Token) label() string {
	if at := t.Location; at.Graph != nil && at.ID != 0 {
		return at.Graph.TraceLabel(at.ID)
	}
	return lower.NodeLabel(t.Node())
}

// Node is the declaration the token stands at: its node, or the action itself for
// the token of a state-space run, which stands at no node of the flow.
func (t Token) Node() ast.Node {
	if node := t.Location.Node(); node != nil {
		return node
	}
	if t.frame != nil && t.frame.perfs != nil && t.frame.perfs.flow != nil && t.frame.perfs.flow.dynamics != nil {
		return t.frame.perfs.flow.dynamicsNode()
	}
	return nil
}

// travel moves the token along a succession in the given sweep, recording the one it arrived over.
func (t *Token) travel(edge lower.ActionEdge, sweep uint64) {
	t.Location = NodeRef{Graph: t.Location.Graph, ID: edge.TargetID}
	t.Via = edge
	t.moved = sweep
	if slices.ContainsFunc(t.control, func(c tokenControl) bool { return c.ends[t.Location] }) {
		t.control = slices.DeleteFunc(slices.Clone(t.control), func(c tokenControl) bool { return c.ends[t.Location] })
	}
}

// AcceptWait describes the message a parked token is waiting for. It is the
// accept's lowered shape plus the step the token parked at, which is what lets
// a blocked run report which accept is waiting for what rather than only that
// it is stuck.
type AcceptWait struct {
	ParamName  string // the accept parameter the message will bind to
	SignalType string // the type awaited, empty when the accept named none
	ViaPort    string // the port awaited on, empty when the accept named none
	Since      int    // the step during which the token parked, numbered as the trace numbers steps
	// Trigger describes the time or change event awaited instead of a message
	// (`accept when x > 1`), empty when the accept waits for a message.
	Trigger string
	// Timed is set for a wait on the context's clock, Due the instant it ends.
	Timed bool
	Due   float64
}

// String describes what a parked token is waiting for, and since when, for
// error messages and for the REPL's view of a suspended executor.
func (w AcceptWait) String() string {
	if w.Timed {
		return fmt.Sprintf("%s waiting since step %d for the clock to reach t=%s", w.Trigger, w.Since, semantics.FormatReal(w.Due))
	}
	if w.Trigger != "" {
		return fmt.Sprintf("%s waiting since step %d for its event", w.Trigger, w.Since)
	}
	return fmt.Sprintf("accept %s waiting since step %d for a message of type %s%s",
		w.ParamName, w.Since, orAny(w.SignalType), viaSuffix(w.ViaPort))
}

// ExecutionState tracks executor state.
type ExecutionState int

const (
	StateReady      ExecutionState = iota // Not started
	StateRunning                          // In progress
	StateCompleted                        // Reached terminal state
	StateSuspended                        // Paused for debugging
	StateWaiting                          // Every remaining token is parked at an accept
	StateTerminated                       // Ended by a terminate before reaching a terminal state
)

// Ended reports an execution over for good: completed, or ended by a terminate.
func (s ExecutionState) Ended() bool { return s == StateCompleted || s == StateTerminated }

func (s ExecutionState) String() string {
	switch s {
	case StateReady:
		return "Ready"
	case StateRunning:
		return "Running"
	case StateCompleted:
		return "Completed"
	case StateSuspended:
		return "Suspended"
	case StateWaiting:
		return "Waiting"
	case StateTerminated:
		return "Terminated"
	default:
		return "Unknown"
	}
}

// EventType identifies event kinds for state machines.
type EventType int

const (
	eventTime   EventType = iota // TimeEvent - fires after duration
	eventChange                  // ChangeEvent - fires when condition true
	eventAccept                  // AcceptEvent - fires when signal received
	eventCall                    // CallEvent - fires when operation invoked
)

func (t EventType) String() string {
	switch t {
	case eventTime:
		return "TimeEvent"
	case eventChange:
		return "ChangeEvent"
	case eventAccept:
		return "AcceptEvent"
	case eventCall:
		return "CallEvent"
	default:
		return "Unknown"
	}
}

// Event represents a state machine event.
type Event struct {
	ID        int64       // Unique event ID
	Type      EventType   // Event type
	Timestamp float64     // Virtual time when event fires
	Payload   interface{} // Event-specific data
}

func (e Event) String() string {
	return fmt.Sprintf("Event{ID:%d, Type:%s, Time:%s}", e.ID, e.Type, semantics.FormatReal(e.Timestamp))
}

// EventQueue is a priority queue of events sorted by timestamp (min-heap).
type EventQueue struct {
	events eventHeap
}

// newEventQueue creates an empty event queue.
func newEventQueue() *EventQueue {
	q := &EventQueue{events: make(eventHeap, 0)}
	heap.Init(&q.events)
	return q
}

// Push adds an event to the queue.
func (q *EventQueue) Push(e Event) {
	heap.Push(&q.events, e)
}

// With is a copy of the queue with the event pushed; the queue itself is untouched.
func (q *EventQueue) With(e Event) *EventQueue {
	copied := &EventQueue{events: slices.Clone(q.events)}
	copied.Push(e)
	return copied
}

// Pop removes and returns the earliest event.
func (q *EventQueue) Pop() Event {
	if len(q.events) == 0 {
		return Event{} // Return zero Event if empty
	}
	return heap.Pop(&q.events).(Event)
}

// tied lists the events the queue leaves unordered at its head, in arrival
// order: none when the head is a completion event or every event at its instant
// came from the pool, whose arrival order is fixed; else the time triggers due at
// that instant and the earliest pool event, when there are two or more of them.
func (q *EventQueue) tied() []Event {
	if len(q.events) == 0 || isCompletionEvent(q.events[0]) {
		return nil
	}
	at := q.events[0].Timestamp
	var tied []Event
	var pool *Event
	for i := range q.events {
		event := &q.events[i]
		if event.Timestamp != at {
			continue
		}
		if event.Type == eventTime {
			tied = append(tied, *event)
		} else if pool == nil || event.ID < pool.ID {
			pool = event
		}
	}
	if len(tied) == 0 {
		return nil
	}
	if pool != nil {
		tied = append(tied, *pool)
	}
	if len(tied) < 2 {
		return nil
	}
	slices.SortFunc(tied, func(a, b Event) int { return cmp.Compare(a.ID, b.ID) })
	return tied
}

// completionsOf lists the queued completion events carrying a transition out of
// source, in arrival order.
func (q *EventQueue) completionsOf(source program.VertexRef) []Event {
	var events []Event
	for _, event := range q.events {
		if trans, ok := event.Payload.(*lower.Transition); ok && isCompletionEvent(event) && trans.SourceRef == source {
			events = append(events, event)
		}
	}
	slices.SortFunc(events, func(a, b Event) int { return cmp.Compare(a.ID, b.ID) })
	return events
}

// take removes and returns the event with the given ID, false when none has it.
func (q *EventQueue) take(id int64) (Event, bool) {
	for i, event := range q.events {
		if event.ID == id {
			heap.Remove(&q.events, i)
			return event, true
		}
	}
	return Event{}, false
}

// Peek returns the earliest event without removing it.
func (q *EventQueue) Peek() Event {
	if len(q.events) == 0 {
		return Event{}
	}
	return q.events[0]
}

// Len returns the number of pending events.
func (q *EventQueue) Len() int {
	return len(q.events)
}

// Events lists the pending events in dispatch order.
func (q *EventQueue) Events() []Event {
	events := slices.Clone(q.events)
	sort.Sort(events)
	return events
}

// withdraw drops every pending event the predicate accepts, which cancels an
// occurrence a state no longer waits for.
func (q *EventQueue) withdraw(drop func(Event) bool) {
	kept := q.events[:0]
	for _, event := range q.events {
		if !drop(event) {
			kept = append(kept, event)
		}
	}
	q.events = kept
	heap.Init(&q.events)
}

// eventHeap implements heap.Interface for Event.
type eventHeap []Event

func (h eventHeap) Len() int { return len(h) }

func (h eventHeap) Less(i, j int) bool {
	if h[i].Timestamp != h[j].Timestamp {
		return h[i].Timestamp < h[j].Timestamp
	}
	// A completion event is dispatched before the pool events queued for the same
	// instant: a state that has completed leaves before it reacts to a signal.
	if isCompletionEvent(h[i]) != isCompletionEvent(h[j]) {
		return isCompletionEvent(h[i])
	}
	// Otherwise events are dispatched in arrival order: IDs are handed out in that
	// order and a deferred event keeps its ID when it is recalled, so it still
	// comes before whatever arrived after it.
	return h[i].ID < h[j].ID
}

// isCompletionEvent reports whether an event carries a completion transition,
// the transition a state takes once it is done rather than on a trigger.
func isCompletionEvent(event Event) bool {
	if event.Type != eventTime {
		return false
	}
	transition, ok := event.Payload.(*lower.Transition)
	return ok && transition.Awaits.Kind == lower.TriggerNone
}

func (h eventHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
}

func (h *eventHeap) Push(x interface{}) {
	*h = append(*h, x.(Event))
}

func (h *eventHeap) Pop() interface{} {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[0 : n-1]
	return x
}
