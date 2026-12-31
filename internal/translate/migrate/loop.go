package migrate

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// The parts of a LoopNode — setup, test and body — each written as its own
// action block by a graph writer restricted to the part's nodes and edges.
const (
	loopSetup = iota
	loopTest
	loopBody
)

// loopFeed is a pin of a part the loop feeds a value to as its default: the
// loop variable src is, or a pin of the earlier part srcPart.
type loopFeed struct {
	src     *sysmlv1.Element
	srcPart int // -1 when src is a loop variable
}

// loopShape is how a LoopNode's parts, pins and decider write as a v2 loop.
type loopShape struct {
	testedFirst bool
	parts       [3][]*sysmlv1.Element // setup, test and body nodes
	partOf      map[*sysmlv1.Element]int
	edges       [3][]*sysmlv1.Element // intra-part edges
	routers     []*sysmlv1.Element    // loop-level control nodes routing loop data
	loopVars    []*sysmlv1.Element
	lvIns       []*sysmlv1.Element
	results     []*sysmlv1.Element
	bodyOuts    []*sysmlv1.Element
	decider     *sysmlv1.Element
	deciderNode *sysmlv1.Element
	feed        [3]map[*sysmlv1.Element]loopFeed
	// routing state: the loop variable each routing node passes on, the nodes
	// one reaches, and the edges a feed was already reported for.
	routedSrc map[*sysmlv1.Element]*sysmlv1.Element
	routed    map[*sysmlv1.Element]bool
	feedDone  map[*sysmlv1.Element]bool
}

// partOrder is the position a part's block performs in: setup first, then test
// before body when the loop tests first, after it when it does not.
func (s *loopShape) partOrder(part int) int {
	if s.testedFirst {
		return part
	}
	switch part {
	case loopBody:
		return 1
	case loopTest:
		return 2
	}
	return 0
}

// earlier reports whether part a performs before part b in one pass.
func (s *loopShape) earlier(a, b int) bool {
	return s.partOrder(a) < s.partOrder(b)
}

// loopShape checks that a LoopNode can write as a v2 loop: a decider in the
// test part, every executable node in exactly one part (or a control node
// routing loop data), matching pin counts and body outputs of the body part;
// why names what fails when not.
func (a *activity) loopShape(n *sysmlv1.Element) (s *loopShape, why string) {
	s = &loopShape{
		testedFirst: n.Attrs["isTestedFirst"] != "false",
		partOf:      map[*sysmlv1.Element]int{},
	}
	s.parts[loopSetup] = a.m.model.Refs(n, "setupPart")
	s.parts[loopTest] = a.m.model.Refs(n, "test")
	s.parts[loopBody] = a.m.model.Refs(n, "bodyPart")
	s.loopVars = n.Owned("loopVariable")
	s.lvIns = n.Owned("loopVariableInput")
	s.results = n.Owned("result")
	s.bodyOuts = append(a.m.model.Refs(n, "bodyOutput"), n.Owned("bodyOutput")...)
	s.decider = a.m.model.Ref(n, "decider")
	if s.decider == nil {
		return nil, "the loop names no decider, so its test cannot be written"
	}
	if s.decider.Parent == nil || nodeKind(s.decider) != nodePin ||
		!slices.Contains(s.parts[loopTest], s.decider.Parent) || !slices.Contains(outputPins(s.decider.Parent), s.decider) {
		return nil, "the decider is not an output pin of a node in the test part"
	}
	if !a.hasResult(s.decider.Parent, s.decider) {
		return nil, "the decider " + describe(s.decider) + " stands for no out parameter of what " + describe(s.decider.Parent) + " calls, so it is not written"
	}
	s.deciderNode = s.decider.Parent
	for i, nodes := range s.parts {
		for _, nd := range nodes {
			if k := nodeKind(nd); k == nodeParam || k == nodePin {
				return nil, describe(nd) + " of the loop's parts is no executable node"
			}
			s.partOf[nd] = i
		}
	}
	for _, nd := range n.Owned("node") {
		if _, inPart := s.partOf[nd]; inPart {
			continue
		}
		if nodeKind(nd) == nodeControl {
			if nd.Type != "ForkNode" {
				return nil, describe(nd) + " routes data by a choice a pin default cannot make"
			}
			s.routers = append(s.routers, nd)
			continue
		}
		return nil, describe(nd) + " is in no part of the loop and routes no data"
	}
	if len(s.loopVars) != len(s.lvIns) || len(s.loopVars) != len(s.results) || len(s.bodyOuts) != len(s.loopVars) {
		return nil, "the loop variables, inputs, body outputs and results differ in count"
	}
	for _, bo := range s.bodyOuts {
		if slices.Contains(s.loopVars, bo) {
			continue
		}
		if bo.Parent == nil || nodeKind(bo) != nodePin || !slices.Contains(s.parts[loopBody], bo.Parent) ||
			!slices.Contains(outputPins(bo.Parent), bo) {
			return nil, "a body output is not an output pin written for a node in the body part"
		}
		if !a.hasResult(bo.Parent, bo) {
			return nil, "the body output " + describe(bo) + " stands for no out parameter of what " + describe(bo.Parent) + " calls, so it is not written"
		}
	}
	// A routing node may only pass a loop variable's value on: walk the
	// routing edges from the loop variables before the edges are sorted and
	// reported, so a rejected shape reports nothing.
	lvPin := map[*sysmlv1.Element]bool{}
	for _, lv := range s.loopVars {
		lvPin[lv] = true
	}
	if len(s.routers) > 0 {
		reached := map[*sysmlv1.Element]*sysmlv1.Element{}
		for changed := true; changed; {
			changed = false
			for _, e := range n.Owned("edge") {
				src, tgt := a.m.model.Ref(e, "source"), a.m.model.Ref(e, "target")
				lv := src
				if !lvPin[lv] {
					lv = reached[src]
					if lv == nil {
						continue
					}
				}
				if s.isRouter(tgt) {
					if from := reached[tgt]; from == nil {
						reached[tgt] = lv
						changed = true
					} else if from != lv {
						return nil, describe(tgt) + " carries values from more than one loop variable"
					}
				}
			}
		}
		for _, nd := range s.routers {
			if reached[nd] == nil {
				return nil, describe(nd) + " routes data no loop variable provides"
			}
		}
	}
	a.sortLoopEdges(n, s)
	for _, nd := range s.routers {
		a.m.add(nd, Approximated, "", "the node routes data only: the flows through it are written from their sources to the pins it leads to")
	}
	return s, ""
}

// isRouter reports whether e is one of the loop's routing control nodes.
func (s *loopShape) isRouter(e *sysmlv1.Element) bool {
	return slices.Contains(s.routers, e)
}

// sortLoopEdges sorts the loop's edges into its parts' writers and the feeds
// the loop gives pins by default, reporting each it cannot carry: a flow to an
// earlier part or a control flow across parts, a flow into a pin that takes no
// default, and a flow out of the loop's parts as today.
func (a *activity) sortLoopEdges(n *sysmlv1.Element, s *loopShape) {
	lvPin := map[*sysmlv1.Element]bool{}
	for _, lv := range s.loopVars {
		lvPin[lv] = true
	}
	router := map[*sysmlv1.Element]bool{}
	for _, r := range s.routers {
		router[r] = true
	}
	s.routed = map[*sysmlv1.Element]bool{}
	s.routedSrc = map[*sysmlv1.Element]*sysmlv1.Element{}
	var routing []*sysmlv1.Element
	// Every same-part edge is partitioned before the feed and unmapped
	// decisions are made, so a cross-part flow listed first cannot take a pin
	// its own part already feeds.
	type loopEdgeWork struct {
		e, src, tgt *sysmlv1.Element
		pf, pt      int
		pfOk, ptOk  bool
	}
	var work []loopEdgeWork
	for _, e := range n.Owned("edge") {
		src, tgt := a.m.model.Ref(e, "source"), a.m.model.Ref(e, "target")
		if src == nil || tgt == nil {
			a.m.unmapped(e, "the edge's ends resolve to nothing")
			continue
		}
		from, to := ownerNode(src), ownerNode(tgt)
		pf, pfOk := s.partOf[from]
		pt, ptOk := s.partOf[to]
		switch {
		case router[src] || lvPin[src]:
			routing = append(routing, e)
		case pfOk && ptOk && pf == pt:
			s.edges[pf] = append(s.edges[pf], e)
		default:
			work = append(work, loopEdgeWork{e, src, tgt, pf, pt, pfOk, ptOk})
		}
	}
	for _, w := range work {
		e, src, tgt := w.e, w.src, w.tgt
		switch {
		case w.pfOk && w.ptOk && e.Type == "ControlFlow":
			a.m.unmapped(e, "a control flow between parts of the loop is not written")
		case w.pfOk && w.ptOk && nodeKind(tgt) == nodePin && s.earlier(w.pf, w.pt):
			a.feedPin(e, s, w.pt, tgt, src, w.pf)
		case w.pfOk && w.ptOk:
			a.m.unmapped(e, "the flow runs from a later part of the loop to an earlier one; nothing carries the value back")
		case lvPin[tgt]:
			a.m.unmapped(e, "the loop variable "+describe(tgt)+" takes its value from its loop-variable input")
		default:
			a.m.unmapped(e, "the edge between the loop's parts is not written")
		}
	}
	// The routing edges reach pins of parts through loop-level control nodes;
	// each such node only passes a loop variable's value on.
	for changed := true; changed; {
		changed = false
		for _, e := range routing {
			src, tgt := a.m.model.Ref(e, "source"), a.m.model.Ref(e, "target")
			lv := src
			if router[src] {
				lv = s.routedSrc[src]
				if lv == nil {
					continue
				}
			}
			if router[tgt] {
				if s.routedSrc[tgt] == nil {
					s.routedSrc[tgt], s.routed[tgt] = lv, true
					changed = true
				}
				continue
			}
			if s.feedDone == nil {
				s.feedDone = map[*sysmlv1.Element]bool{}
			}
			if !s.feedDone[e] {
				s.feedDone[e] = true
				pt, ptOk := s.partOf[ownerNode(tgt)]
				a.feedLoopPin(e, s, tgt, lv, pt, ptOk)
				changed = true
			}
		}
	}
}

// feedLoopPin gives the pin of a part a flow from a loop variable or a routing
// node carries as its default; a target in no part — a loop-level pin or a
// node nested deeper than a part — keeps the edge unmapped.
func (a *activity) feedLoopPin(e *sysmlv1.Element, s *loopShape, tgt, lv *sysmlv1.Element, pt int, ptOk bool) {
	if lv == nil || !ptOk || nodeKind(tgt) != nodePin {
		a.m.unmapped(e, "the edge from the loop's routing is not written")
		return
	}
	a.feedPin(e, s, pt, tgt, lv, -1)
}

// feedPin records that pin tgt of part pt defaults to the value source src
// carries — the loop variable, or the pin srcPart performs. A pin standing for
// a callee's parameter, or one already fed inside its part, takes no default.
func (a *activity) feedPin(e *sysmlv1.Element, s *loopShape, pt int, tgt, src *sysmlv1.Element, srcPart int) {
	owner := tgt.Parent
	if owner == nil || a.calleeOf(owner) != nil || isStructured(owner) {
		a.m.unmapped(e, "the pin "+describe(tgt)+" takes no default value, so the flow feeding it is not written")
		return
	}
	for _, ie := range s.edges[pt] {
		if a.m.model.Ref(ie, "target") == tgt {
			a.m.unmapped(e, "the pin "+describe(tgt)+" is already fed inside its part")
			return
		}
	}
	if s.feed[pt] == nil {
		s.feed[pt] = map[*sysmlv1.Element]loopFeed{}
	}
	s.feed[pt][tgt] = loopFeed{src: src, srcPart: srcPart}
	if srcPart < 0 {
		a.m.add(e, Mapped, "", "the pin takes the loop variable "+describe(src))
	} else {
		a.m.add(e, Mapped, "", "the pin takes "+describe(src)+", computed by an earlier part of the loop")
	}
}

// calleeOf returns the behavior or operation whose parameters a call node's
// pins stand for; their declarations take no default.
func (a *activity) calleeOf(n *sysmlv1.Element) *sysmlv1.Element {
	switch n.Type {
	case "CallBehaviorAction":
		if b := a.m.model.Ref(n, "behavior"); b != nil {
			if op := a.m.methodOf[b]; op != nil {
				return op
			}
			return b
		}
	case "CallOperationAction":
		if op := a.m.model.Ref(n, "operation"); op != nil {
			return op
		}
	}
	return nil
}

// loopNode writes a LoopNode as a v2 loop: its input and result pins, its loop
// variables and an `ended` flag as private features, the setup part once, the
// loop performing test before body — or body before test when the loop tests
// last — and the results read from the variables at the end.
func (a *activity) loopNode(n *sysmlv1.Element, name string, s *loopShape) {
	// Settle the loop's pins first so they keep the source names; name the
	// loop variables and the loop's own variables next, and choose the made-up
	// names last, so no member of the loop action shadows another.
	a.settleLoopPins(n, s.lvIns)
	for _, pin := range append(inputPins(n), s.lvIns...) {
		a.used[a.m.pins[pin].name] = true
		a.m.take(n, a.m.pins[pin].name)
	}
	for _, pin := range outputPins(n) {
		a.used[a.m.pins[pin].name] = true
		a.m.take(n, a.m.pins[pin].name)
	}
	for _, lv := range s.loopVars {
		a.vars[lv] = a.name(lv, "variable")
	}
	for _, v := range n.Owned("variable") {
		a.vars[v] = a.name(v, "variable")
	}
	setup := a.fresh("setup")
	iterate := a.fresh("iterate")
	test := a.fresh("test")
	body := a.fresh("body")
	next := a.fresh("next")
	results := a.fresh("results")
	ended := a.fresh("ended")
	for _, madeUp := range []string{setup, iterate, test, body, next, results, ended} {
		a.m.take(n, madeUp)
	}
	// A node of a part keeps its name and the made name takes the number.
	cycle, closing, again := a.besideParts(n, s, "cycle"), "", ""
	if s.testedFirst {
		closing, again = a.besideParts(n, s, "closing"), a.besideParts(n, s, "again")
	}
	// Taken in the loop alone, so a reference written in a part knows them without a later loop doing so.
	for _, madeUp := range []string{cycle, closing, again} {
		if madeUp != "" {
			a.m.take(n, madeUp)
		}
	}
	partName := [3]string{setup, test, body}
	// Each part is reached through the named actions it is written within.
	partPath := [3][]string{{setup}, {iterate, cycle, test}, {iterate, cycle, body}}
	if s.testedFirst {
		partPath[loopBody] = []string{iterate, cycle, closing, again, body}
	}
	writers := a.loopParts(n, s, partName, partPath, ended)
	a.loopIdentities(n, s, partPath, next, results)
	a.m.w.block(actionKw+name, func() {
		for _, madeUp := range []string{iterate, results, ended} {
			a.madeUp(writeName(madeUp))
		}
		if len(s.parts[loopSetup]) > 0 {
			a.madeUp(writeName(setup))
		}
		a.declarePins(n, append(inputPins(n), s.lvIns...), outputPins(n), nil)
		for i, lv := range s.loopVars {
			vname, decl, note := a.variableFeature(lv)
			decl += " := " + writeName(a.m.pins[s.lvIns[i]].name)
			a.m.w.line(decl + ";")
			a.m.add(lv, verdictFor(note), vname, note)
			a.m.localIdentity(lv, vname)
		}
		// The LoopNode's own variables are declared here once, at the loop
		// level, so every part's write reaches the same member.
		for _, v := range n.Owned("variable") {
			vname, decl, note := a.variableFeature(v)
			a.m.w.line(decl + ";")
			a.m.add(v, verdictFor(note), vname, note)
			a.m.localIdentity(v, vname)
		}
		a.m.w.line("private attribute " + writeName(ended) + " : ScalarValues::Boolean := false;")
		// The loop follows the setup; with none, `first start then iterate;` already sequences it, and a
		// `then` there would look past that succession to the member before it (SysML v2 §7.17.4).
		afterSetup := ""
		if len(s.parts[loopSetup]) > 0 {
			a.m.w.line(firstKw + "start" + thenKw + writeName(setup) + ";")
			a.m.w.block(actionKw+writeName(setup), func() { writers[loopSetup].write() })
			afterSetup = "then "
		} else {
			a.m.w.line(firstKw + "start" + thenKw + writeName(iterate) + ";")
		}
		// The loop and its body are both named, so a qualified name reaches the parts.
		a.m.w.line(afterSetup + actionKw + writeName(iterate) + " loop " + actionKw + writeName(cycle) + " {")
		a.m.w.indented(func() { a.loopCycle(writers, s, test, body, next, ended, closing, again) })
		a.m.w.line("} until " + writeName(ended) + ";")
		a.m.w.block("then "+actionKw+writeName(results), func() {
			for i, r := range s.results {
				then := ""
				if i > 0 {
					then = "then "
				}
				a.m.w.line(then + assignKeyword + writeName(a.m.pins[r].name) + " := " + writeName(a.names[s.loopVars[i]]) + ";")
			}
		})
	})
	a.m.add(n, Mapped, name, "")
}

// loopIdentities records each action made up for loop n as identified by n's xmi:id and what
// it is of the loop, where n's own stands; the private flag takes none, as no name reaches it.
func (a *activity) loopIdentities(n *sysmlv1.Element, s *loopShape, partPath [3][]string, next, results string) {
	body := partPath[loopBody]
	made := map[string][]string{
		"iterate": body[:1], "cycle": body[:2], "test": partPath[loopTest], "body": body,
		"next": append(body[:len(body)-1:len(body)-1], next), "results": {results},
	}
	if len(s.parts[loopSetup]) > 0 {
		made["setup"] = partPath[loopSetup]
	}
	if s.testedFirst {
		made["closing"], made["again"] = body[:3], body[:4]
	}
	for _, role := range slices.Sorted(maps.Keys(made)) {
		path := made[role]
		names := make([]string, len(path))
		for i, name := range path {
			names[i] = writeName(name)
		}
		a.m.declaresBeside(n, n, strings.Join(names, "::"), role)
	}
}

// loopCycle writes one iteration: test before body when the loop tests first,
// else body before test — each followed by the assignments feeding the values
// forward, and the decider closing the loop when false.
func (a *activity) loopCycle(writers [3]*activity, s *loopShape, test, body, next, ended, closing, again string) {
	partWriter := func(part int, name string, then bool) {
		prefix := ""
		if then {
			prefix = "then "
		}
		a.m.w.block(prefix+actionKw+writeName(name), func() { writers[part].write() })
	}
	nextAssigns := func() {
		a.m.w.block("then "+actionKw+writeName(next), func() {
			for i, bo := range s.bodyOuts {
				then := ""
				if i > 0 {
					then = "then "
				}
				var from string
				if slices.Contains(s.loopVars, bo) {
					from = writeName(a.names[bo])
				} else {
					from = a.partRef(writers[loopBody], body, bo)
				}
				a.m.w.line(then + assignKeyword + writeName(a.names[s.loopVars[i]]) + " := " + from + ";")
			}
		})
	}
	decision := func(withElse bool) {
		cond := "if not " + a.partRef(writers[loopTest], test, s.decider) + " {"
		if withElse {
			// The body is a member of the else clause: both are named so a name reaches it.
			cond = actionKw + writeName(closing) + " " + cond
		}
		a.m.w.line("then " + cond)
		a.m.w.indented(func() { a.m.w.line(assignKeyword + writeName(ended) + " := true;") })
		if withElse {
			a.m.w.line("} else " + actionKw + writeName(again) + " {")
			a.m.w.indented(func() {
				partWriter(loopBody, body, false)
				nextAssigns()
			})
		}
		a.m.w.line("}")
	}
	if s.testedFirst {
		partWriter(loopTest, test, false)
		decision(true)
		return
	}
	partWriter(loopBody, body, false)
	nextAssigns()
	partWriter(loopTest, test, true)
	decision(false)
}

// besideParts is base, numbered until it is neither a name visible where the loop is
// written (a member of an enclosing package or block, inherited or imported, which a part
// may refer to bare) nor that of a node of its parts. It is a member of the loop's own
// action, so it is reserved nowhere outside the loop.
func (a *activity) besideParts(n *sysmlv1.Element, s *loopShape, base string) string {
	named := func(name string) bool {
		return slices.ContainsFunc(s.parts[:], func(part []*sysmlv1.Element) bool {
			return slices.ContainsFunc(part, func(node *sysmlv1.Element) bool { return a.m.nameOf(node) == name })
		})
	}
	visible, hidden := a.m.visibleFrom(a.act)
	name := base
	for i := 2; a.used[name] || a.m.taken[a.def][name] || a.m.taken[n][name] || named(name) || visible[name] != nil || hidden[name] != nil; i++ {
		name = base + strconv.Itoa(i)
	}
	return name
}

// yieldsWithin marks a node of a loop part, the nodes within it and their pins as giving
// way; a variable, a loop variable among them, keeps the identity it has always taken.
func (a *activity) yieldsWithin(node *sysmlv1.Element) {
	a.m.givesWay[node] = true
	for _, held := range node.Children {
		switch {
		case held.Role == "node":
			a.yieldsWithin(held)
		case nodeKind(held) == nodePin && held.Role != "loopVariable":
			a.m.givesWay[held] = true
		}
	}
}

// loopParts builds the writer of each part: one graph over the part's nodes
// and intra-part edges, with the loop's names reserved so nothing in a part
// shadows them, and the pins an outside value feeds given their defaults once
// every writer exists to spell them.
func (a *activity) loopParts(n *sysmlv1.Element, s *loopShape, partName [3]string, partPath [3][]string, ended string) (writers [3]*activity) {
	for part := loopSetup; part <= loopBody; part++ {
		inner := a.m.newActivity(n, n)
		inner.nodes = s.parts[part]
		inner.part, inner.partRole = partPath[part], [3]string{"setup", "test", "body"}[part]
		// Each part is a named action within the loop: its nodes are members of it.
		for _, node := range inner.nodes {
			a.m.nestedIn[node] = partPath[part]
			a.yieldsWithin(node)
		}
		inner.edges = s.edges[part]
		for v, declared := range a.vars {
			inner.vars[v] = declared
			inner.used[declared] = true
		}
		for _, pin := range append(inputPins(n), s.lvIns...) {
			if d, ok := a.m.pins[pin]; ok {
				inner.used[d.name] = true
			}
		}
		for _, pin := range outputPins(n) {
			if d, ok := a.m.pins[pin]; ok {
				inner.used[d.name] = true
			}
		}
		for _, reserved := range partName {
			inner.used[reserved] = true
		}
		inner.used[ended] = true
		writers[part] = inner
	}
	for part := loopSetup; part <= loopBody; part++ {
		for pin, feed := range s.feed[part] {
			writers[part].computed[pin] = a.feedRef(writers, s, partName, feed)
			writers[part].fed[pin] = true
		}
	}
	return writers
}

// settleLoopPins fixes the declarations of the loop node's pins — inputs,
// loop-variable inputs and outputs — in one name set, so a part writer's feed
// can spell them before the loop is declared.
func (a *activity) settleLoopPins(n *sysmlv1.Element, lvIns []*sysmlv1.Element) {
	used := map[string]bool{}
	for _, pin := range append(inputPins(n), lvIns...) {
		a.settlePin(n, pin, "in", used)
	}
	for _, pin := range outputPins(n) {
		a.settlePin(n, pin, "out", used)
	}
}

// feedRef spells the value a feed gives a pin: the loop variable's name when
// the source is one, else the earlier part's pin reference.
func (a *activity) feedRef(writers [3]*activity, s *loopShape, partName [3]string, feed loopFeed) string {
	if feed.srcPart < 0 {
		return writeName(a.names[feed.src])
	}
	return a.partRef(writers[feed.srcPart], partName[feed.srcPart], feed.src)
}

// partRef spells a reference to a pin of a node of part w's graph: the part's
// block, the node, the pin — settled ahead of the part's write so a feed can
// name it.
func (a *activity) partRef(w *activity, part string, pin *sysmlv1.Element) string {
	owner := pin.Parent
	w.settlePins(owner)
	return part + "." + writeName(w.name(owner, baseName(owner))) + "." + writeName(a.m.pins[pin].name)
}
