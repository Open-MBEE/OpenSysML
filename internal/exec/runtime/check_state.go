package runtime

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The canonical form of a checked run's state is the text of what a future move
// can observe: the clock, where the modeled stream stands (what the run draws
// next), the executor holding the turn, then every executor on it in invocation
// order — an action's tokens by node and performance and its
// performances root-first with what they hold, a state machine's configuration,
// history, values, queue, timers and do progress — then the messages in flight
// and the objects reached by their materialization path. Identities a run hands
// out — token ids, event ids, object ids, step counters, activation numbers — are
// spelled by position instead, so two runs reaching one state spell it alike.

// stateKey is the SHA-256 of a state's canonical form, hex-encoded.
type stateKey string

// tokenKey names a token of one executor: ids are handed out per executor.
type tokenKey struct {
	owner checkedExecutor
	id    int64
}

// canonicalForm is a state's canonical text, the canonical name of each executor
// on the clock and of each token: what it spells as, numbered among those spelling alike.
type canonicalForm struct {
	text   string
	names  map[checkedExecutor]string
	tokens map[tokenKey]string
}

// key hashes the canonical text.
func (f canonicalForm) key() stateKey {
	sum := sha256.Sum256([]byte(f.text))
	return stateKey(hex.EncodeToString(sum[:]))
}

// canonicalStateFor renders the state of the invocation's run in canonical form,
// the turn settled first.
func (r *invocationRun) canonicalStateFor(omitVisits bool) canonicalForm {
	r.enabledMoves()
	return r.inv.canonicalStateFor(r.turn, omitVisits)
}

// canonicalState renders the invocation's state with turn holding the turn, nil for none.
func (inv *Invocation) canonicalState(turn checkedExecutor) canonicalForm {
	return inv.canonicalStateFor(turn, false)
}

func (inv *Invocation) canonicalStateFor(turn checkedExecutor, omitVisits bool) canonicalForm {
	execs := inv.executors()
	ctx := inv.Context()
	// Reading a feature may derive its default; a probe gives that back.
	defer ctx.beginProbe()()
	s := &stateSpeller{
		ctx:        ctx,
		omitVisits: omitVisits,
		paths:      make(map[int64]string),
		names:      make(map[checkedExecutor]string, len(execs)),
		tokens:     make(map[tokenKey]string),
	}
	text := s.spell(execs, turn)
	return canonicalForm{text: text, names: s.names, tokens: s.tokens}
}

// stateSpeller writes the canonical form, naming objects by materialization
// path and performances by their path in the action.
type stateSpeller struct {
	ctx        *Context
	omitVisits bool
	// exec is the action being spelled.
	exec *ActionExecutor
	// paths are the objects mentioned so far by path; mentioned lists them in order.
	paths     map[int64]string
	mentioned []int64
	// names name the executors canonically; frames are the reachable performances
	// of the action being spelled, root first, labels their labels; tokens the tokens.
	names  map[checkedExecutor]string
	frames []*actionFrame
	labels map[*actionFrame]string
	groups map[repetitionGroupID]string
	tokens map[tokenKey]string
	out    strings.Builder
}

func (s *stateSpeller) spell(execs []checkedExecutor, turn checkedExecutor) string {
	fmt.Fprintf(&s.out, "clock t=%s\n", semantics.FormatReal(s.ctx.clock.now))
	if sched := s.ctx.run.scheduler; sched != nil {
		if at := sched.modeled.position(); at != "" {
			fmt.Fprintf(&s.out, "draws: %s\n", at)
		}
	}
	s.nameExecutors(execs)
	if turn != nil {
		fmt.Fprintf(&s.out, "turn: %s\n", s.names[turn])
	}
	for _, exec := range execs {
		switch e := exec.(type) {
		case *ActionExecutor:
			s.action(e)
		case *StateExecutor:
			s.machine(e)
		}
	}
	for i, msg := range s.ctx.messages {
		fmt.Fprintf(&s.out, "message %d: %s\n", i+1, s.message(msg))
	}
	s.deferredBehaviors()
	// Every root object a run made is observable by name, whether or not a frame holds it.
	for _, id := range s.ctx.created {
		if inst, live := s.ctx.instances[id]; live {
			if owner, _ := inst.Owner(); owner == nil {
				s.objectPath(id)
			}
		}
	}
	s.objects()
	return s.out.String()
}

func (s *stateSpeller) deferredBehaviors() {
	for _, behavior := range s.ctx.objectBehaviors {
		if behavior.deferred == nil || s.ctx.lifeEnded(behavior.Object) {
			continue
		}
		var waits []string
		for _, block := range s.ctx.behaviorOrderBlocks(behavior) {
			object := s.objectPath(block.predecessor.Object.ID)
			waits = append(waits, fmt.Sprintf("%s on %s for %s", SymbolText(endFeature(block.order.Earlier)), object, behaviorOrderName(block.order)))
		}
		sort.Strings(waits)
		if len(waits) == 0 {
			fmt.Fprintf(&s.out, "held behavior %s on %s: ready\n", behavior.Describe(), s.objectPath(behavior.Object.ID))
			continue
		}
		fmt.Fprintf(&s.out, "held behavior %s on %s waits for %s\n", behavior.Describe(),
			s.objectPath(behavior.Object.ID), strings.Join(waits, ", "))
	}
}

// nameExecutors names every executor by its kind, its behavior and the object it
// performs on, numbered among those spelling alike in invocation order.
func (s *stateSpeller) nameExecutors(execs []checkedExecutor) {
	alike := make(map[string]int, len(execs))
	for _, exec := range execs {
		var name string
		switch e := exec.(type) {
		case *ActionExecutor:
			name = "action " + SymbolText(e.action) + s.performer(e.self)
		case *StateExecutor:
			name = "state machine " + SymbolText(e.stateMachine) + s.performer(e.self)
		default:
			name = exec.dueLabel()
		}
		alike[name]++
		if n := alike[name]; n > 1 {
			name += " #" + strconv.Itoa(n)
		}
		s.names[exec] = name
	}
}

// performer spells the object a behavior performs on, by path; nothing for none.
func (s *stateSpeller) performer(self *Instance) string {
	if self == nil {
		return ""
	}
	return " of " + s.object(self.ID)
}

// action spells one action executor: its state, its performances root-first and its tokens.
func (s *stateSpeller) action(e *ActionExecutor) {
	defer s.enter(e)()
	fmt.Fprintf(&s.out, "%s: state %s\n", s.names[e], e.state)
	for _, perf := range s.frames {
		s.out.WriteString(s.frame(perf))
		s.out.WriteByte('\n')
	}
	for _, line := range s.tokenLines() {
		s.out.WriteString(line)
		s.out.WriteByte('\n')
	}
}

// enter makes e the action being spelled, its performances labelled, and returns
// the restorer of the one spelled around it.
func (s *stateSpeller) enter(e *ActionExecutor) func() {
	exec, frames, labels, groups := s.exec, s.frames, s.labels, s.groups
	s.exec = e
	s.frames = s.labelFrames()
	s.groups = s.labelRepetitionGroups()
	return func() { s.exec, s.frames, s.labels, s.groups = exec, frames, labels, groups }
}

type repetitionGroupSpelling struct {
	id         repetitionGroupID
	base       string
	descriptor string
}

func (s *stateSpeller) labelRepetitionGroups() map[repetitionGroupID]string {
	var groups []repetitionGroupSpelling
	for _, owner := range s.frames {
		for id, state := range owner.repeats {
			live := make([]string, 0, len(state.live))
			for _, perf := range state.live {
				live = append(live, s.frameLabel(perf))
			}
			sort.Strings(live)
			var tokens []string
			for _, token := range s.exec.tokens {
				if token.repetitionGroup == id {
					tokens = append(tokens, s.tokenCore(token))
				}
			}
			sort.Strings(tokens)
			base := s.frameLabel(owner) + " repeat " + s.nodeAt(owner.graph, state.at)
			descriptor := nodeKey(state.at.Node()) + "|" + strconv.FormatInt(state.remaining, 10) +
				"|" + strings.Join(live, ",") + "|" + strings.Join(tokens, ",")
			groups = append(groups, repetitionGroupSpelling{id: id, base: base, descriptor: descriptor})
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].base != groups[j].base {
			return groups[i].base < groups[j].base
		}
		return groups[i].descriptor < groups[j].descriptor
	})
	labels := make(map[repetitionGroupID]string, len(groups))
	byBase := make(map[string]int, len(groups))
	for _, group := range groups {
		byBase[group.base]++
		labels[group.id] = fmt.Sprintf("%s group#%d", group.base, byBase[group.base])
	}
	return labels
}

// tokenLines spells the tokens of the action being spelled, sorted, naming each
// canonically among those spelling alike.
func (s *stateSpeller) tokenLines() []string {
	e := s.exec
	tokens := make([]string, 0, len(e.tokens))
	alike := make(map[string]int)
	for _, token := range slices.SortedFunc(slices.Values(e.tokens), func(a, b Token) int { return cmp.Compare(a.ID, b.ID) }) {
		text := s.token(token)
		tokens = append(tokens, text)
		alike[text]++
		s.tokens[tokenKey{e, token.ID}] = fmt.Sprintf("%s #%d", text, alike[text])
	}
	sort.Strings(tokens)
	return tokens
}

// machine spells one state machine executor: its state, active configuration,
// history, values, visits, queue in dispatch order, deferred events, timers,
// change latches and do progress.
func (s *stateSpeller) machine(e *StateExecutor) {
	fmt.Fprintf(&s.out, "%s: state %s", s.names[e], e.state)
	if e.machineExited {
		s.out.WriteString(" exited")
	}
	if e.activeConfig != nil {
		if e.activeConfig.simpleState != 0 {
			fmt.Fprintf(&s.out, " active{%s}", e.statePath(e.simpleState()))
		}
		for _, region := range e.orderedActiveRegions() {
			fmt.Fprintf(&s.out, " active{%s = %s}", e.regionKey(region), e.statePath(e.regionActiveState(region)))
		}
		complete := make([]program.RegionID, 0, len(e.activeConfig.defaultComplete))
		for region, isComplete := range e.activeConfig.defaultComplete {
			if isComplete {
				complete = append(complete, region)
			}
		}
		sort.Slice(complete, func(i, j int) bool { return e.regionKey(complete[i]) < e.regionKey(complete[j]) })
		for _, region := range complete {
			fmt.Fprintf(&s.out, " default-complete{%s}", e.regionKey(region))
		}
	}
	for _, state := range e.stateStack {
		fmt.Fprintf(&s.out, " stack{%s}", e.statePath(state))
	}
	s.history(e)
	s.joinsArrived(e)
	fmt.Fprintf(&s.out, " data{%s}", s.values(e.stateData))
	for _, state := range sortedStates(e, e.stateAttrs) {
		fmt.Fprintf(&s.out, " attrs{%s: %s}", e.statePath(state), s.values(e.stateAttrs[state]))
	}
	if !s.omitVisits {
		fmt.Fprintf(&s.out, " visits{%s}", strings.Join(e.stateVisits, ", "))
	}
	if e.eventQueue != nil {
		events := slices.Clone(e.eventQueue.events)
		sort.SliceStable(events, func(i, j int) bool { return events.Less(i, j) })
		for _, event := range events {
			fmt.Fprintf(&s.out, " event{%s}", s.event(e, event))
		}
	}
	for _, trans := range sortedTransitions(e, e.timerScheduled) {
		fmt.Fprintf(&s.out, " timer{%s}", s.transition(e, trans))
	}
	for _, trans := range sortedTransitions(e, e.changeFired) {
		fmt.Fprintf(&s.out, " latched{%s}", s.transition(e, trans))
	}
	for _, trans := range sortedTransitions(e, e.changePending) {
		fmt.Fprintf(&s.out, " pending{%s}", s.transition(e, trans))
	}
	for _, trans := range sortedTransitionKeys(e, e.changeObserved) {
		fmt.Fprintf(&s.out, " observed{%s=%t}", s.transition(e, trans), e.changeObserved[e.transID(trans)])
	}
	for _, act := range e.doActions {
		fmt.Fprintf(&s.out, " do{%s: %d pending", e.statePath(act.state), len(act.pending))
		if act.run != nil {
			fmt.Fprintf(&s.out, ", paused{%s}", s.body(act.run.body))
		}
		s.out.WriteString("}")
	}
	s.out.WriteByte('\n')
}

// history spells the last active child, and region children, of each state
// the machine remembers.
func (s *stateSpeller) history(e *StateExecutor) {
	for _, state := range sortedStates(e, e.history) {
		record := e.history[state]
		fmt.Fprintf(&s.out, " history{%s = %s", e.statePath(state), s.stateName(e, record.child))
		for _, region := range sortedRegions(e, record.regions) {
			fmt.Fprintf(&s.out, ", %s = %s", e.regionKey(region), s.stateName(e, record.regions[region]))
		}
		s.out.WriteString("}")
	}
}

// joinsArrived spells the incoming segments that have arrived at each join.
func (s *stateSpeller) joinsArrived(e *StateExecutor) {
	for _, id := range e.graph.PseudoIDs() {
		arrived := e.joinArrived[id]
		if len(arrived) == 0 {
			continue
		}
		fmt.Fprintf(&s.out, " arrived{%s: ", e.pseudoName(id))
		first := true
		for _, segment := range e.joinIncoming(id) {
			if !slices.Contains(arrived, e.transID(segment)) {
				continue
			}
			if !first {
				s.out.WriteString(", ")
			}
			first = false
			name := segment.Name
			if name == "" {
				name = e.nameOfVertex(segment.SourceRef)
			}
			s.out.WriteString(name)
		}
		s.out.WriteString("}")
	}
	fmt.Fprintf(&s.out, " data{%s}", s.bodyValues(e.stateData, e.stateCells))
	for _, state := range sortedStates(e, e.stateAttrs) {
		fmt.Fprintf(&s.out, " attrs{%s: %s}", e.statePath(state), s.bodyValues(e.stateAttrs[state], e.stateAttrCells[state]))
	}
	if !s.omitVisits {
		fmt.Fprintf(&s.out, " visits{%s}", strings.Join(e.stateVisits, ", "))
	}
	if e.eventQueue != nil {
		events := slices.Clone(e.eventQueue.events)
		sort.SliceStable(events, func(i, j int) bool { return events.Less(i, j) })
		for _, event := range events {
			fmt.Fprintf(&s.out, " event{%s}", s.event(e, event))
		}
	}
	for _, trans := range sortedTransitions(e, e.timerScheduled) {
		fmt.Fprintf(&s.out, " timer{%s}", s.transition(e, trans))
	}
	for _, trans := range sortedTransitions(e, e.changeFired) {
		fmt.Fprintf(&s.out, " latched{%s}", s.transition(e, trans))
	}
	for _, act := range e.doActions {
		fmt.Fprintf(&s.out, " do{%s: %d pending", e.statePath(act.state), len(act.pending))
		if act.run != nil {
			fmt.Fprintf(&s.out, ", paused{%s}", s.body(act.run.body))
		}
		s.out.WriteString("}")
	}
	s.out.WriteByte('\n')
}

// stateName spells a state by its path in the machine, nothing for none.
func (s *stateSpeller) stateName(e *StateExecutor, state program.StateID) string {
	if state == 0 {
		return ""
	}
	return e.statePath(state)
}

// stateKey identifies a state by its name and where it was written.
func (e *StateExecutor) stateKey(state program.StateID) string {
	name, span := e.nameOfState(state), e.graph.StateSpan(state)
	if name == "" {
		name = "state_anonymous"
	}
	return fmt.Sprintf("%s@%d-%d", name, span.Offset, span.End())
}

// regionKey identifies a region by its name and where it was written.
func (e *StateExecutor) regionKey(region program.RegionID) string {
	site, _ := e.graph.RegionSite(region)
	span := site.Span
	return fmt.Sprintf("%s@%d-%d", e.regionName(region), span.Offset, span.End())
}

// sortedStates orders a map's state keys by identity, so the form is independent of map order.
func sortedStates[V any](e *StateExecutor, m map[program.StateID]V) []program.StateID {
	states := make([]program.StateID, 0, len(m))
	for state := range m {
		states = append(states, state)
	}
	sort.Slice(states, func(i, j int) bool {
		return e.stateKey(states[i]) < e.stateKey(states[j])
	})
	return states
}

// sortedRegions orders a map's region keys by identity.
func sortedRegions[V any](e *StateExecutor, m map[program.RegionID]V) []program.RegionID {
	regions := make([]program.RegionID, 0, len(m))
	for region := range m {
		regions = append(regions, region)
	}
	sort.Slice(regions, func(i, j int) bool { return e.regionKey(regions[i]) < e.regionKey(regions[j]) })
	return regions
}

// sortedTransitions orders a set's transitions by source and position.
func sortedTransitions(e *StateExecutor, m map[program.TransID]bool) []*lower.Transition {
	transitions := make([]*lower.Transition, 0, len(m))
	for trans, set := range m {
		if set {
			transitions = append(transitions, e.transDecl(trans))
		}
	}
	sort.Slice(transitions, func(i, j int) bool { return e.transitionKey(transitions[i]) < e.transitionKey(transitions[j]) })
	return transitions
}

func sortedTransitionKeys(e *StateExecutor, m map[program.TransID]bool) []*lower.Transition {
	transitions := make([]*lower.Transition, 0, len(m))
	for trans := range m {
		transitions = append(transitions, e.transDecl(trans))
	}
	sort.Slice(transitions, func(i, j int) bool { return e.transitionKey(transitions[i]) < e.transitionKey(transitions[j]) })
	return transitions
}

// transitionKey identifies a transition by its source, target and where it was written.
func (e *StateExecutor) transitionKey(trans *lower.Transition) string {
	key := nodeKey(e.vertexDecl(trans.SourceRef)) + "->" + nodeKey(e.vertexDecl(trans.TargetRef))
	if trans.Written() {
		key += fmt.Sprintf("@%s@%d-%d", trans.Origin.Doc, trans.Origin.Span.Offset, trans.Origin.Span.End())
	}
	return key
}

// transition spells a transition by its source state and its position among the
// source's transitions, as the trace names it.
func (s *stateSpeller) transition(e *StateExecutor, trans *lower.Transition) string {
	transitions := e.transitionsFrom(trans.SourceRef)
	if pos := slices.Index(transitions, trans); pos >= 0 {
		return e.nameOfVertex(trans.SourceRef) + " " + e.transitionName(transitions, pos)
	}
	return e.transitionDescription(trans)
}

// event spells a queued event by its instant, what it carries and where it goes;
// its id is arrival order, which the queue's order spells.
func (s *stateSpeller) event(e *StateExecutor, event Event) string {
	var b strings.Builder
	fmt.Fprintf(&b, "t=%s ", semantics.FormatReal(event.Timestamp))
	switch payload := event.Payload.(type) {
	case Message:
		b.WriteString(s.message(payload))
	case Call:
		fmt.Fprintf(&b, "call %s args{%s}", orAny(payload.Operation), s.values(payload.Args))
	case *lower.Transition:
		if payload.Awaits.Kind == lower.TriggerNone {
			b.WriteString("completion ")
		}
		b.WriteString(s.transition(e, payload))
	default:
		b.WriteString(eventName(&event))
	}
	return b.String()
}

// objects spells every object the form mentioned, and those their features
// mention in turn, in path order.
func (s *stateSpeller) objects() {
	lines := make(map[string]string)
	for i := 0; i < len(s.mentioned); i++ {
		id := s.mentioned[i]
		inst, ok := s.ctx.Instance(id)
		if !ok {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "object %s: %s{%s}", s.paths[id], s.ctx.typeName(inst), s.features(inst))
		for i, end := range inst.Ends {
			name := end.Name
			if name == "" {
				name = strconv.Itoa(i)
			}
			fmt.Fprintf(&b, " end %s = %s", name, s.value(end.Value))
		}
		b.WriteString(s.ownedRuns(inst))
		lines[s.paths[id]] = b.String()
	}
	paths := make([]string, 0, len(lines))
	for path := range lines {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		s.out.WriteString(lines[path])
		s.out.WriteByte('\n')
	}
}

// ownedRuns spells the runs inst keeps as values of its features, by feature and then in begin
// order: one the form spells by its name, any other by what it still holds.
func (s *stateSpeller) ownedRuns(inst *Instance) string {
	var b strings.Builder
	runs := slices.Clone(inst.runs)
	slices.SortStableFunc(runs, func(a, b ownedRun) int {
		return strings.Compare(a.feature.Feature.Name, b.feature.Feature.Name)
	})
	for _, run := range runs {
		fmt.Fprintf(&b, " run %s{", run.feature.Feature.Name)
		switch name, spelled := s.names[run.executor()]; {
		case spelled:
			b.WriteString(name)
		case run.state != nil:
			fmt.Fprintf(&b, "data{%s}", s.bodyValues(run.state.stateData, run.state.stateCells))
		default:
			leave := s.enter(run.action)
			for i, perf := range s.frames {
				if i > 0 {
					b.WriteString("; ")
				}
				b.WriteString(s.frame(perf))
			}
			leave()
		}
		b.WriteString("}")
		if run.replaced {
			b.WriteString(" after others")
		}
	}
	return b.String()
}

// labelFrames names every reachable performance by its path, numbering the
// performances of one node by the order they began, and lists them root-first.
func (s *stateSpeller) labelFrames() []*actionFrame {
	frames := s.exec.reachableFrames()
	sort.Slice(frames, func(i, j int) bool {
		if pi, pj := frames[i].path(), frames[j].path(); pi != pj {
			return pi < pj
		}
		return frames[i].began < frames[j].began
	})
	s.labels = make(map[*actionFrame]string, len(frames))
	byPath := make(map[string]int)
	for _, perf := range frames {
		path := perf.path()
		byPath[path]++
		label := path
		if label == "" {
			label = "action"
		}
		if byPath[path] > 1 {
			label += "#" + strconv.Itoa(byPath[path])
		}
		s.labels[perf] = label
	}
	return frames
}

func (s *stateSpeller) frameLabel(perf *actionFrame) string {
	if perf == nil {
		return "action"
	}
	if label, ok := s.labels[perf]; ok {
		return label
	}
	return "unreached " + perf.path()
}

// frame spells one performance: its flags, held values, block locals, the
// deliveries its nodes' pins queue and which performance of each node is the latest.
func (s *stateSpeller) frame(perf *actionFrame) string {
	var b strings.Builder
	fmt.Fprintf(&b, "frame %s:", s.frameLabel(perf))
	if perf.ended {
		b.WriteString(" ended")
	}
	if perf.inBody {
		b.WriteString(" body")
	}
	if perf.repetition > 0 {
		fmt.Fprintf(&b, " repetition=%d", perf.repetition)
	}
	if group := s.groups[perf.repetitionGroup]; group != "" {
		fmt.Fprintf(&b, " %s", group)
	}
	fmt.Fprintf(&b, " live=%d", perf.live)
	fmt.Fprintf(&b, " data{%s}", s.bodyValues(perf.data, perf.cells))
	for i, local := range perf.locals {
		var cells *bodyCells
		if i < len(perf.localCells) {
			cells = perf.localCells[i]
		}
		fmt.Fprintf(&b, " local{%s}", s.bodyValues(local, cells))
	}
	s.deliveries(&b, perf)
	for _, node := range sortedRefs(perf.subactions) {
		fmt.Fprintf(&b, " latest{%s = %s}", s.nodeAt(perf.graph, node), s.frameLabel(perf.subactions[node]))
	}
	s.repeats(&b, perf)
	streamed := slices.Sorted(maps.Keys(perf.streamed))
	if len(streamed) > 0 {
		fmt.Fprintf(&b, " streamed{%s}", strings.Join(streamed, ","))
	}
	for _, node := range sortedRefs(perf.staged) {
		pins := perf.staged[node]
		for _, pin := range slices.Sorted(maps.Keys(pins)) {
			for _, staged := range pins[pin] {
				fmt.Fprintf(&b, " staged{%s.%s[%d] by %s}", s.nodeAt(perf.graph, node), pin, staged.at, s.frameLabel(staged.source))
			}
		}
	}
	for _, node := range sortedRefs(perf.unreceived) {
		for _, stream := range perf.unreceived[node] {
			fmt.Fprintf(&b, " unreceived{%s.%s[%d] from %s.%s}", s.nodeAt(perf.graph, node), stream.pin, stream.at,
				nodeKeyAt(NodeRef{Graph: node.Graph, ID: stream.source}), orAnyPin(stream.flow.SourcePin))
		}
	}
	return b.String()
}

// deliveries spells the values pending on a frame's pins and those delivered
// to the pins of its nested nodes.
func (s *stateSpeller) deliveries(b *strings.Builder, perf *actionFrame) {
	for _, node := range sortedRefs(perf.pending) {
		pins := perf.pending[node]
		for _, pin := range slices.Sorted(maps.Keys(pins)) {
			fmt.Fprintf(b, " pending{%s.%s = (%s)}", s.nodeAt(perf.graph, node), pin, s.elements(pins[pin]))
		}
	}
	for _, node := range sortedRefs(perf.held) {
		pins := perf.held[node]
		for _, pin := range slices.Sorted(maps.Keys(pins)) {
			for _, h := range pins[pin] {
				fmt.Fprintf(b, " held{%s.%s = %s by %s}", s.nodeAt(perf.graph, node), pin, s.value(h.value), flowKey(h.flow))
			}
		}
	}
	for _, node := range sortedRefs(perf.nested) {
		for _, delivery := range perf.nested[node] {
			path := make([]string, 0, len(delivery.path)+1)
			path = append(path, s.nodeAt(perf.graph, node))
			for _, step := range delivery.path {
				path = append(path, lower.NodeLabel(step))
			}
			fmt.Fprintf(b, " nested{%s.%s = %s}", strings.Join(path, "."), delivery.pin, s.value(delivery.value))
		}
	}
}

// repeats spells each repetition group of a frame with the performances still live in it.
func (s *stateSpeller) repeats(b *strings.Builder, perf *actionFrame) {
	groups := slices.Collect(maps.Keys(perf.repeats))
	sort.Slice(groups, func(i, j int) bool { return s.groups[groups[i]] < s.groups[groups[j]] })
	for _, id := range groups {
		state := perf.repeats[id]
		live := make([]string, 0, len(state.live))
		for _, repeated := range state.live {
			live = append(live, s.frameLabel(repeated))
		}
		sort.Strings(live)
		fmt.Fprintf(b, " repeat{%s remaining=%d live=%s}", s.groups[id], state.remaining, strings.Join(live, ","))
	}
}

// nodeKey identifies a node by its name and where it was written.
func nodeKey(node ast.Node) string {
	span := node.Span()
	return fmt.Sprintf("%s@%d-%d", lower.NodeLabel(node), span.Offset, span.End())
}

// nodeKeyAt is nodeKey of the node at names, read from its flow by id.
func nodeKeyAt(at NodeRef) string {
	span := at.Origin().Span
	return fmt.Sprintf("%s@%d-%d", at.Graph.TraceLabel(at.ID), span.Offset, span.End())
}

// flowKey spells an object flow by the position of the node it leaves and its own among that node's.
func flowKey(flow lower.FlowKey) string {
	return fmt.Sprintf("%d#%d", flow.Source-1, flow.Index)
}

// node spells a node of a flow by its position in it, its name beside; one the
// flow does not hold is spelled by where it was written.
func (s *stateSpeller) node(graph *lower.ActionGraph, node ast.Node) string {
	if graph != nil {
		if id, ok := graph.NodeIDOf(node); ok {
			return fmt.Sprintf("%d:%s", id-1, lower.NodeLabel(node))
		}
	}
	return nodeKey(node)
}

// nodeAt spells the node at names as node does: by its position in graph and its
// label where graph is its flow, else by where it was written.
func (s *stateSpeller) nodeAt(graph *lower.ActionGraph, at NodeRef) string {
	if graph != nil && at.Graph == graph && at.ID != 0 {
		return fmt.Sprintf("%d:%s", at.ID-1, graph.TraceLabel(at.ID))
	}
	return s.node(graph, at.Node())
}

// token spells a token by its node, performance, the succession it arrived over
// and the wait it is parked in; its id is scheduling detail and is dropped.
func (s *stateSpeller) token(t Token) string {
	text := s.tokenCore(t)
	if group := s.groups[t.repetitionGroup]; group != "" {
		text += " " + group
	}
	return text
}

func (s *stateSpeller) tokenCore(t Token) string {
	graph := s.exec.graph
	if t.frame != nil && t.frame.graph != nil {
		graph = t.frame.graph
	}
	var b strings.Builder
	var at string
	if t.Location.ID != 0 {
		at = s.nodeAt(graph, t.Location)
	} else {
		at = s.node(graph, t.Node())
	}
	fmt.Fprintf(&b, "token %s in %s", at, s.frameLabel(t.frame))
	if t.repetition > 0 {
		fmt.Fprintf(&b, " repetition=%d", t.repetition)
	}
	if t.Via != (lower.ActionEdge{}) {
		fmt.Fprintf(&b, " via %s", s.edge(graph, t.Via))
	}
	if t.Wait != nil {
		fmt.Fprintf(&b, " wait{%s}", s.wait(*t.Wait))
	}
	if t.body != nil {
		fmt.Fprintf(&b, " paused{%s}", s.body(t.body))
	}
	return b.String()
}

// edge spells a succession by its source and its position among the source's successions.
func (s *stateSpeller) edge(graph *lower.ActionGraph, edge lower.ActionEdge) string {
	source := s.nodeAt(graph, NodeRef{Graph: graph, ID: edge.SourceID})
	if graph != nil {
		if i := slices.Index(graph.EdgesOf(edge.SourceID), edge); i >= 0 {
			return fmt.Sprintf("%s/%d", source, i)
		}
	}
	return source + "->" + s.nodeAt(graph, NodeRef{Graph: graph, ID: edge.TargetID})
}

// wait spells what a token waits for; the step it parked at is a counter and is dropped.
func (s *stateSpeller) wait(w AcceptWait) string {
	switch {
	case w.Timed:
		return fmt.Sprintf("%s until t=%s", w.Trigger, semantics.FormatReal(w.Due))
	case w.Trigger != "":
		return w.Trigger
	}
	return fmt.Sprintf("accept %s of type %s%s", w.ParamName, orAny(w.SignalType), viaSuffix(w.ViaPort))
}

// message spells a message in flight: its type, destination and what it carries.
func (s *stateSpeller) message(m Message) string {
	var b strings.Builder
	b.WriteString(orAny(m.SignalType))
	if m.Signal != nil {
		b.WriteString(" (" + s.ctx.symbolName(m.Signal) + ")")
	}
	for _, further := range m.Signals {
		b.WriteString(" (" + s.ctx.symbolName(further) + ")")
	}
	if m.EventName != "" || m.Event != nil {
		name := m.EventName
		if m.Event != nil {
			name = s.ctx.symbolName(m.Event)
		}
		fmt.Fprintf(&b, " from %s", name)
		if m.EventObject != 0 {
			fmt.Fprintf(&b, " of %s", s.object(m.EventObject))
		}
	}
	fmt.Fprintf(&b, " delivery=%d", m.Delivery)
	if m.Target != "" {
		fmt.Fprintf(&b, " to %s", m.Target)
	}
	if m.Port != "" {
		fmt.Fprintf(&b, " via %s", m.Port)
	}
	if m.Object != 0 {
		fmt.Fprintf(&b, " object %s", s.object(m.Object))
	}
	if m.PortID != 0 {
		fmt.Fprintf(&b, " port %s", s.object(m.PortID))
	}
	fmt.Fprintf(&b, " payload{%s}", s.values(m.Payload))
	if m.Value != nil {
		fmt.Fprintf(&b, " value %s", s.value(*m.Value))
	}
	return b.String()
}

// values spells a map of named values in name order.
func (s *stateSpeller) values(m map[string]Value) string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = name + " = " + s.value(m[name])
	}
	return strings.Join(parts, ", ")
}

// bodyValues spells stored values and the tracking state of body bindings.
func (s *stateSpeller) bodyValues(values map[string]Value, cells *bodyCells) string {
	if cells == nil {
		return s.values(values)
	}
	names := make(map[string]bool, len(values)+len(cells.cells))
	for name := range values {
		names[name] = true
	}
	for name, cell := range cells.cells {
		if cell.binding != nil {
			names[name] = true
		}
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)
	parts := make([]string, 0, len(ordered))
	for _, name := range ordered {
		cell := cells.cells[name]
		value, held := values[name]
		if cell != nil && cell.binding != nil {
			state := "tracking"
			switch {
			case cell.fv.Written:
				state = "written"
			case cell.binding.frozen:
				state = "frozen"
			}
			if !cell.fv.Materialized {
				held = false
			}
			text := UnsetText
			if held {
				text = s.value(value)
			}
			parts = append(parts, fmt.Sprintf("%s = %s [%s]", name, text, state))
		} else if held {
			parts = append(parts, name+" = "+s.value(value))
		}
	}
	return strings.Join(parts, ", ")
}

func (s *stateSpeller) elements(elements []Value) string {
	parts := make([]string, len(elements))
	for i, element := range elements {
		parts[i] = s.value(element)
	}
	return strings.Join(parts, ", ")
}

// required spells a sequence ending in required members: each one made by its contents,
// each run of members not made yet by its length, as they are alike until reached.
func (s *stateSpeller) required(seq *Sequence) string {
	var parts []string
	if len(seq.elements) > 0 {
		parts = append(parts, s.elements(seq.elements))
	}
	r := seq.required
	next := r.first
	unmade := func(upTo int64) {
		if upTo > next {
			parts = append(parts, fmt.Sprintf("%d unmade %s", upTo-next, SymbolText(r.typ)))
		}
	}
	for _, inst := range s.ctx.madeRequired(r) {
		unmade(inst.ID)
		parts = append(parts, s.object(inst.ID))
		next = inst.ID + 1
	}
	unmade(r.first + r.count)
	return strings.Join(parts, ", ")
}

// value spells a value through the trace's formatter, objects by their contents.
func (s *stateSpeller) value(v Value) string {
	switch v.Kind {
	case ValInstance:
		return s.object(v.Instance)
	case ValVariant:
		variant := v.Variant()
		if variant == nil {
			return FormatTraceValue(v)
		}
		if v.Instance != 0 {
			return variant.Name + " " + s.object(v.Instance)
		}
		return variant.Name
	case ValSequence:
		if v.Sequence() == nil {
			return "()"
		}
		if seq := requiredTail(v); seq != nil {
			return "(" + s.required(seq) + ")"
		}
		return "(" + s.elements(v.Sequence().Elements()) + ")"
	case ValSet:
		if v.Set() == nil {
			return "{}"
		}
		return "{" + s.elements(v.Set().Elements()) + "}"
	case ValArray:
		if v.Array() == nil {
			return FormatTraceValue(v)
		}
		return v.Array().Format(s.value)
	}
	return FormatTraceValue(v)
}

// object spells an object as `@path`, its contents following in the objects section.
func (s *stateSpeller) object(id int64) string {
	if s.ctx.HoldsNoValue(Value{Kind: ValInstance, Instance: id}) {
		return UnsetText
	}
	return "@" + s.objectPath(id)
}

// objectPath is the object's materialization path (see Context.objectPath), the
// holders on the way mentioned too so their contents follow in the objects section.
func (s *stateSpeller) objectPath(id int64) string {
	if path, ok := s.paths[id]; ok {
		return path
	}
	inst, ok := s.ctx.Instance(id)
	if !ok {
		return "<unknown object>"
	}
	var path string
	owner, feature := inst.Owner()
	if owner == nil {
		path = s.ctx.rankedRootPath(inst)
	} else {
		path = s.objectPath(owner.ID) + "." + feature
		if fv := owner.FeatureValues[feature]; fv != nil && !fv.Feature.Scalar() {
			if i := s.ctx.memberIndex(fv.Values, id); i >= 0 {
				path += "[" + strconv.Itoa(i) + "]"
			}
		}
	}
	s.paths[id] = path
	s.mentioned = append(s.mentioned, id)
	return path
}

// features spells what every feature of inst holds, in name order.
func (s *stateSpeller) features(inst *Instance) string {
	names := make([]string, 0, len(inst.FeatureValues))
	for name := range inst.FeatureValues {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+" = "+s.feature(inst, name))
	}
	return strings.Join(parts, ", ")
}

func (s *stateSpeller) feature(inst *Instance, name string) string {
	fv := inst.FeatureValues[name]
	if !fv.Feature.Scalar() {
		if fv.Values.Kind == ValInvalid {
			return "()"
		}
		return s.value(fv.Values)
	}
	if !fv.Materialized || fv.Value.Kind == ValInvalid {
		return UnsetText
	}
	return s.value(fv.Value)
}
