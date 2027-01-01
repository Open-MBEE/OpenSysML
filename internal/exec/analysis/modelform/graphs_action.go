package modelform

import (
	"fmt"
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// ActionForm is one lowered ActionGraph. Vertices are numbered by their position
// in Nodes; every other field refers to them by that number.
type ActionForm struct {
	// Name is the qualified name of the action; Kind is its symbol kind.
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Error is the lowering's refusal of a performed action, with no graph beside it.
	Error string `json:"error,omitempty"`
	// Scope is the scope the action's body resolves names in.
	Scope string `json:"scope,omitempty"`
	// Parameters is the signature a caller writes and reads back, in invocation
	// order: the action's own, then the inherited ones none redefines.
	Parameters []ParameterForm `json:"parameters,omitempty"`
	Attributes []AttributeForm `json:"attributes,omitempty"`
	Nodes      []NodeForm      `json:"nodes"`
	// Initial is the vertex the flow starts at, absent for a graph without one.
	Initial *int `json:"initial,omitempty"`
	// Concurrent are the subactions no succession reaches, started with the flow.
	Concurrent []int `json:"concurrent,omitempty"`
	Finals     []int `json:"finals,omitempty"`
	// Edges are the control flows, by source vertex then declaration order.
	Edges []EdgeForm `json:"edges,omitempty"`
	// Flows are the object flows between pins, by source vertex then declaration order.
	Flows       []ObjectFlowForm `json:"flows,omitempty"`
	Bindings    []PinBindingForm `json:"bindings,omitempty"`
	Connections []ConnectionForm `json:"connections,omitempty"`
}

// NodeForm is one vertex of an action graph with everything the lowering
// attached to it.
type NodeForm struct {
	ID   int      `json:"id"`
	Kind string   `json:"kind"`
	Name string   `json:"name,omitempty"`
	Span SpanForm `json:"span"`
	// Scope is the scope the node's own members resolve in, when it owns one.
	Scope    string        `json:"scope,omitempty"`
	Features []FeatureForm `json:"features,omitempty"`
	// Body is the node's statements; StatementRun marks a body the node runs as
	// statements rather than as a flow of its own.
	Body         []StatementForm `json:"body,omitempty"`
	StatementRun bool            `json:"statementRun,omitempty"`
	// Block lists the vertices a block's body sequences, for a node that is one.
	Block []int `json:"block,omitempty"`
	// Accept is the message an accept node waits for.
	Accept *AcceptForm `json:"accept,omitempty"`
	// Subflow is the flow the node's own members state, for a node that has one.
	Subflow *SubflowForm `json:"subflow,omitempty"`
	// Performs are the qualified names of the behaviors the node performs or is
	// typed by, as they resolve; each has a graph of its own in the form.
	Performs []string `json:"performs,omitempty"`
	// Footprint is what advancing a token through the node may touch, the
	// independence relation of the model checker; see lower.Footprint.
	Footprint *FootprintForm `json:"footprint,omitempty"`
}

// FootprintForm is a lower.Footprint: the places a move reads and writes, the
// channels it sends on and accepts from, the joins and merges it converges on
// (by vertex number) and whether its target is dynamic, in which case it
// depends on every other move.
type FootprintForm struct {
	Reads   []PlaceForm   `json:"reads,omitempty"`
	Writes  []PlaceForm   `json:"writes,omitempty"`
	Sends   []ChannelForm `json:"sends,omitempty"`
	Accepts []ChannelForm `json:"accepts,omitempty"`
	Control []int         `json:"control,omitempty"`
	Dynamic bool          `json:"dynamic,omitempty"`
}

// PlaceForm is one feature a move touches: the qualified name of the
// declaration it resolves to (absent when unresolved), the name it was written
// under, and whether it is a pin, held per performance.
type PlaceForm struct {
	Symbol string `json:"symbol,omitempty"`
	Name   string `json:"name"`
	Local  bool   `json:"local,omitempty"`
}

// ChannelForm is one message a move sends or waits for: the signal type as
// written (absent for any) and the port it travels through (absent for none).
type ChannelForm struct {
	Signal string `json:"signal,omitempty"`
	Port   string `json:"port,omitempty"`
}

// EdgeForm is a control flow, guarded when Guard is present; Else marks the
// branch of a decision written as `else`, taken when no guarded branch is.
// Probability is the weight a `@Probability` annotation gives a decision's branch.
type EdgeForm struct {
	Source      int       `json:"source"`
	Target      int       `json:"target"`
	Guard       *ExprForm `json:"guard,omitempty"`
	Else        bool      `json:"else,omitempty"`
	Probability *ExprForm `json:"probability,omitempty"`
	Decl        SpanForm  `json:"decl"`
	// Gate is the guarded succession leading to the succession flow this edge
	// orders (`first a if g then f;`), when one does.
	Gate *SpanForm `json:"gate,omitempty"`
}

// ObjectFlowForm is a data flow from a pin of Source to a pin of Target. Kind is
// how it carries its values: "streaming" (a plain `flow`) or "succession".
type ObjectFlowForm struct {
	Name      string   `json:"name,omitempty"`
	Kind      string   `json:"kind"`
	Source    int      `json:"source"`
	SourcePin string   `json:"sourcePin,omitempty"`
	Target    int      `json:"target"`
	TargetPin string   `json:"targetPin,omitempty"`
	Decl      SpanForm `json:"decl"`
	// Gate is the succession leading to this succession flow, which moves its
	// value only when that succession is taken.
	Gate *SpanForm `json:"gate,omitempty"`
}

// PinBindingForm is a binding connector with an end at a node's pin; see
// lower.PinBinding for the reading of each field.
type PinBindingForm struct {
	Node         *int       `json:"node,omitempty"`
	Path         []string   `json:"path,omitempty"`
	Pin          string     `json:"pin,omitempty"`
	Other        *ExprForm  `json:"other,omitempty"`
	OtherNode    *int       `json:"otherNode,omitempty"`
	OtherPath    []string   `json:"otherPath,omitempty"`
	OtherPin     string     `json:"otherPin,omitempty"`
	OtherChain   *ChainForm `json:"otherChain,omitempty"`
	OtherFeature string     `json:"otherFeature,omitempty"`
	Scope        string     `json:"scope,omitempty"`
	Decl         SpanForm   `json:"decl"`
	FromValue    bool       `json:"fromValue,omitempty"`
}

// ChainForm is a feature chain walked from a base expression.
type ChainForm struct {
	Base  *ExprForm `json:"base,omitempty"`
	Steps []string  `json:"steps,omitempty"`
	Text  string    `json:"text"`
}

// ConnectionForm is a connector a behavior routes a `send … via` through. An end
// is its name path; an indexed one is as written, its index also in Selectors.
type ConnectionForm struct {
	Ends      []string          `json:"ends"`
	Selectors []EndSelectorForm `json:"selectors,omitempty"`
	Variation string            `json:"variation,omitempty"`
	Variant   string            `json:"variant,omitempty"`
	Owner     string            `json:"owner"`
	Scope     string            `json:"scope,omitempty"`
}

// EndSelectorForm is an indexed end's position in Ends and its selector, as
// written in the end's declaration scope.
type EndSelectorForm struct {
	At    int       `json:"at"`
	Index *ExprForm `json:"index"`
}

// AcceptForm is what an accept node or a transition trigger receives.
type AcceptForm struct {
	Param        string       `json:"param,omitempty"`
	SignalType   string       `json:"signalType,omitempty"`
	ViaPort      string       `json:"viaPort,omitempty"`
	ViaSelf      bool         `json:"viaSelf,omitempty"`
	SubsetsEvent *ExprForm    `json:"subsetsEvent,omitempty"`
	Trigger      *TriggerForm `json:"trigger,omitempty"`
	Scope        string       `json:"scope,omitempty"`
}

// TriggerForm is a trigger event as classified by the lowering: an accepted
// signal, a change of a condition, or a time.
type TriggerForm struct {
	Kind string   `json:"kind"`
	Text string   `json:"text,omitempty"`
	Span SpanForm `json:"span"`
	// accept
	SignalType string `json:"signalType,omitempty"`
	Subsets    string `json:"subsets,omitempty"`
	Payload    string `json:"payload,omitempty"`
	// call
	Operation  string   `json:"operation,omitempty"`
	Parameters []string `json:"parameters,omitempty"`
	// change
	Condition *ExprForm `json:"condition,omitempty"`
	// time
	Duration *ExprForm `json:"duration,omitempty"`
	Absolute bool      `json:"absolute,omitempty"`
}

// AttributeForm is an attribute the behavior declares, with the types and unit
// the semantic model derives for it.
type AttributeForm struct {
	Name  string    `json:"name"`
	Types []string  `json:"types,omitempty"`
	Unit  string    `json:"unit,omitempty"`
	Value *ExprForm `json:"value,omitempty"`
	Span  SpanForm  `json:"span"`
	Scope string    `json:"scope,omitempty"`
}

// FeatureForm is a parameter or attribute a node declares itself.
type FeatureForm struct {
	Name      string    `json:"name"`
	Direction string    `json:"direction,omitempty"`
	Result    bool      `json:"result,omitempty"`
	Types     []string  `json:"types,omitempty"`
	Unit      string    `json:"unit,omitempty"`
	Value     *ExprForm `json:"value,omitempty"`
	Span      SpanForm  `json:"span"`
	Scope     string    `json:"scope,omitempty"`
}

// ParameterForm is one parameter of the action's signature. Optional marks one a
// caller may leave out: it declares a default or its multiplicity admits no value.
type ParameterForm struct {
	Name      string    `json:"name"`
	Direction string    `json:"direction,omitempty"`
	Result    bool      `json:"result,omitempty"`
	Optional  bool      `json:"optional,omitempty"`
	Types     []string  `json:"types,omitempty"`
	Unit      string    `json:"unit,omitempty"`
	Value     *ExprForm `json:"value,omitempty"`
	Span      SpanForm  `json:"span"`
	Scope     string    `json:"scope,omitempty"`
}

// SubflowForm is the flow nested under a node: its graph, or the lowering's refusal.
type SubflowForm struct {
	Graph *ActionForm `json:"graph,omitempty"`
	Error string      `json:"error,omitempty"`
}

// StatementForm is one lowered statement; Kind selects which fields are set.
type StatementForm struct {
	Kind  string   `json:"kind"`
	Span  SpanForm `json:"span"`
	Scope string   `json:"scope,omitempty"`
	// send
	Message      *ExprForm `json:"message,omitempty"`
	Target       string    `json:"target,omitempty"`
	TargetSymbol string    `json:"targetSymbol,omitempty"`
	TargetPath   bool      `json:"targetPath,omitempty"`
	TargetExpr   *ExprForm `json:"targetExpr,omitempty"`
	Via          bool      `json:"via,omitempty"`
	ViaSelf      bool      `json:"viaSelf,omitempty"`
	Receiver     string    `json:"receiver,omitempty"`
	ReceiverPath bool      `json:"receiverPath,omitempty"`
	ReceiverExpr *ExprForm `json:"receiverExpr,omitempty"`
	// assign, declare, declare usage
	Name  string     `json:"name,omitempty"`
	Chain *ChainForm `json:"chain,omitempty"`
	Value *ExprForm  `json:"value,omitempty"`
	// loop
	Loop       string     `json:"loop,omitempty"`
	Condition  *ExprForm  `json:"condition,omitempty"`
	Until      *ExprForm  `json:"until,omitempty"`
	Variable   string     `json:"variable,omitempty"`
	Collection *ExprForm  `json:"collection,omitempty"`
	Body       *BlockForm `json:"body,omitempty"`
	// if
	Then *BlockForm `json:"then,omitempty"`
	Else *BlockForm `json:"else,omitempty"`
	// effect
	Effect   string   `json:"effect,omitempty"`
	Performs []string `json:"performs,omitempty"`
	// unsupported
	Description string `json:"description,omitempty"`
}

// BlockForm is a block of statements, with the flow graph of one that states
// a flow of its own.
type BlockForm struct {
	Statements []StatementForm `json:"statements"`
	Scope      string          `json:"scope,omitempty"`
	Own        bool            `json:"own,omitempty"`
	Stated     bool            `json:"stated,omitempty"`
	Graph      *ActionForm     `json:"graph,omitempty"`
}

// actionForm writes a lowered action graph.
func (x *graphsExporter) actionForm(sym *symbols.Symbol, graph *lower.ActionGraph) (*ActionForm, error) {
	form, err := x.actionGraph(graph)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", symbols.FQNOf(sym), err)
	}
	form.Name = symbols.FQNOf(sym)
	form.Kind = sym.Kind.String()
	form.Parameters = x.parameters(sym)
	return form, nil
}

// parameters writes the signature the runtime invokes the action with.
func (x *graphsExporter) parameters(sym *symbols.Symbol) []ParameterForm {
	var out []ParameterForm
	for _, p := range x.sem.BehaviorParametersOf(sym) {
		if p.Symbol == nil || !p.Symbol.Named() {
			continue
		}
		scope := p.Symbol.OwnerScope
		value := lower.Valued(p.Symbol)
		types, unit := x.typing(scope, p.Symbol.Name, value)
		direction := ""
		if p.Direction != 0 {
			direction = p.Direction.String()
		}
		out = append(out, ParameterForm{
			Name:      p.Symbol.Name,
			Direction: direction,
			Result:    p.IsResult,
			Optional:  x.sem.OptionalParameter(p.Symbol),
			Types:     types,
			Unit:      unit,
			Value:     x.exprAt(scope, value.Extent()),
			Span:      x.span(scope, lower.Declared(p.Symbol).Extent()),
			Scope:     scopeName(scope),
		})
	}
	return out
}

// flowNode names the node behind id in graph, the zero FlowNode for none.
func flowNode(graph *lower.ActionGraph, id program.NodeID) lower.FlowNode {
	if graph == nil || id == 0 {
		return lower.FlowNode{}
	}
	return lower.FlowNode{Graph: graph, ID: id}
}

// actionGraph writes a graph without naming it, as a nested flow is written.
func (x *graphsExporter) actionGraph(graph *lower.ActionGraph) (*ActionForm, error) {
	outer := x.exprs
	x.exprs = graph.Exprs
	defer func() { x.exprs = outer }()

	ids := newVertexIDs[lower.FlowNode]()
	for _, id := range graph.NodeIDs() {
		ids.add(flowNode(graph, id))
	}
	ids.add(flowNode(graph, graph.InitialID()))
	for _, id := range graph.ConcurrentIDs() {
		ids.add(flowNode(graph, id))
	}
	for _, id := range graph.FinalIDs() {
		ids.add(flowNode(graph, id))
	}
	// The nodes a body's blocks declare are numbered after the graph's own, in
	// the order the graph's own reach them; each is a node of its block's flow.
	for i := 0; i < len(ids.order); i++ {
		node := ids.order[i]
		if node.Graph != graph {
			continue
		}
		for _, member := range graph.BlockNodesOf(node.ID) {
			ids.add(flowNode(member.Graph, member.ID))
		}
	}
	vertices := len(ids.order)

	form := &ActionForm{Scope: scopeName(graph.Scope)}
	for _, attr := range graph.Attributes {
		form.Attributes = append(form.Attributes, x.attribute(graph.Scope, attr))
	}
	form.Initial = ids.ref(flowNode(graph, graph.InitialID()))
	for _, id := range graph.ConcurrentIDs() {
		form.Concurrent = append(form.Concurrent, ids.add(flowNode(graph, id)))
	}
	for _, id := range graph.FinalIDs() {
		form.Finals = append(form.Finals, ids.add(flowNode(graph, id)))
	}
	for id, node := range ids.order {
		if node.Graph != graph {
			form.Nodes = append(form.Nodes, x.blockNode(graph, id, node))
			continue
		}
		scope := graph.ScopeOf(node.ID)
		if scope == nil {
			scope = graph.Scope
		}
		nf, err := x.node(graph, ids, id, node.ID, scope)
		if err != nil {
			return nil, err
		}
		form.Nodes = append(form.Nodes, nf)
		for _, edge := range graph.EdgesOf(node.ID) {
			ef := EdgeForm{
				Source: ids.add(flowNode(graph, edge.SourceID)),
				Target: ids.add(flowNode(graph, edge.TargetID)),
				Guard:  x.expr(scope, edge.GuardID),
				Else:   edge.Else,
				Decl:   x.span(scope, edge.At()),
			}
			if edge.Probability != nil {
				ef.Probability = x.expr(scope, edge.Probability.ExprID)
			}
			ef.Gate = x.gate(scope, edge.GateAt())
			form.Edges = append(form.Edges, ef)
		}
		for _, flow := range graph.FlowsOf(node.ID) {
			written, ok := flow.Written()
			form.Flows = append(form.Flows, ObjectFlowForm{
				Name:      flow.Name,
				Kind:      flowKindForm(flow.Kind),
				Source:    id,
				SourcePin: flow.SourcePin,
				Target:    ids.add(flowNode(graph, flow.TargetID)),
				TargetPin: flow.TargetPin,
				Decl:      x.span(scope, lower.Extent{Span: written, Written: ok}),
				Gate:      x.gate(scope, flow.GateAt()),
			})
		}
	}
	for _, b := range graph.Bindings {
		if b.InitializerOnly {
			continue
		}
		scope := b.Scope
		if scope == nil {
			scope = graph.Scope
		}
		form.Bindings = append(form.Bindings, PinBindingForm{
			Node:         ids.ref(flowNode(graph, b.NodeID)),
			Path:         b.PathNames(),
			Pin:          b.Pin,
			Other:        x.exprAt(scope, b.OtherAt()),
			OtherNode:    ids.ref(flowNode(graph, b.OtherNodeID)),
			OtherPath:    b.OtherPathNames(),
			OtherPin:     b.OtherPin,
			OtherChain:   x.chain(scope, b.OtherChain),
			OtherFeature: b.OtherFeature,
			Scope:        scopeName(b.Scope),
			FromValue:    b.FromValue,
			Decl:         x.span(scope, lower.Extent{Span: b.Origin.Span, Written: b.Origin.Kind != ""}),
		})
	}
	if len(ids.order) != vertices || ids.late {
		return nil, fmt.Errorf("%w: a vertex is reached only while it is written", ErrGraphsOrder)
	}
	form.Connections = x.connections(graph.Connections, graph.Scope)
	return form, nil
}

// blockNode writes a node a body's block declares: a node of the block's flow,
// which the graph names and resolves but holds nothing else about.
func (x *graphsExporter) blockNode(graph *lower.ActionGraph, id int, node lower.FlowNode) NodeForm {
	site, _ := node.Graph.SiteOf(node.ID)
	return NodeForm{
		ID:       id,
		Kind:     site.Kind,
		Name:     site.Name,
		Span:     x.span(graph.Scope, lower.Extent{Span: site.Span, Written: true}),
		Performs: x.perform(node.Graph.PerformedBy(node.ID, x.model.Resolver(), graph.Scope)),
	}
}

// node writes one vertex with its features, body, accept and nested flow.
func (x *graphsExporter) node(graph *lower.ActionGraph, ids *vertexIDs[lower.FlowNode], id int, node program.NodeID, scope *symbols.Scope) (NodeForm, error) {
	site, _ := graph.SiteOf(node)
	nf := NodeForm{
		ID:           id,
		Kind:         site.Kind,
		Name:         site.Name,
		Span:         x.span(graph.Scope, lower.Extent{Span: site.Span, Written: true}),
		Scope:        scopeName(graph.ScopeOf(node)),
		StatementRun: graph.StatementRun(node),
		Performs:     x.perform(graph.PerformedBy(node, x.model.Resolver(), scope)),
	}
	for _, f := range graph.FeaturesOf(node) {
		nf.Features = append(nf.Features, x.feature(scope, f))
	}
	body, err := x.statements(scope, graph.BodyOf(node))
	if err != nil {
		return nf, err
	}
	nf.Body = body
	for _, member := range graph.BlockNodesOf(node) {
		nf.Block = append(nf.Block, ids.add(flowNode(member.Graph, member.ID)))
	}
	if accept, ok := graph.AcceptOf(node); ok {
		nf.Accept = x.accept(scope, accept)
	}
	if fp, ok := graph.FootprintOf(node); ok {
		nf.Footprint = footprintForm(graph, ids, fp)
	}
	if sub := graph.SubflowOf(node); sub != nil {
		sf := &SubflowForm{}
		if sub.Err != nil {
			sf.Error = sub.Err.Error()
		}
		if sub.Graph != nil {
			g, err := x.actionGraph(sub.Graph)
			if err != nil {
				return nf, err
			}
			sf.Graph = g
		}
		nf.Subflow = sf
	}
	return nf, nil
}

// footprintForm writes a footprint with its places, channels and control
// vertices sorted, since the lowering collects them in no fixed order.
func footprintForm(graph *lower.ActionGraph, ids *vertexIDs[lower.FlowNode], fp lower.Footprint) *FootprintForm {
	form := &FootprintForm{
		Reads:   places(fp.Reads),
		Writes:  places(fp.Writes),
		Sends:   channels(fp.Sends),
		Accepts: channels(fp.Accepts),
		Dynamic: fp.Dynamic,
	}
	for _, node := range graph.ControlIDs(fp) {
		// A node the footprint converges on outside the graph's own has no number.
		if node == 0 {
			ids.late = true
			continue
		}
		form.Control = append(form.Control, ids.add(flowNode(graph, node)))
	}
	sort.Ints(form.Control)
	return form
}

// places writes the places of a footprint sorted by name, symbol and locality.
func places(in []lower.Place) []PlaceForm {
	out := make([]PlaceForm, 0, len(in))
	for _, p := range in {
		out = append(out, PlaceForm{Symbol: symbols.FQNOf(p.Sym), Name: p.Name, Local: p.Local})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		if out[i].Symbol != out[j].Symbol {
			return out[i].Symbol < out[j].Symbol
		}
		return !out[i].Local && out[j].Local
	})
	return out
}

// channels writes the channels of a footprint sorted by signal then port.
func channels(in []lower.Channel) []ChannelForm {
	out := make([]ChannelForm, 0, len(in))
	for _, c := range in {
		out = append(out, ChannelForm{Signal: c.Signal, Port: c.Port})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Signal != out[j].Signal {
			return out[i].Signal < out[j].Signal
		}
		return out[i].Port < out[j].Port
	})
	return out
}

// statements writes a body in order.
func (x *graphsExporter) statements(scope *symbols.Scope, body []lower.Statement) ([]StatementForm, error) {
	var out []StatementForm
	for _, s := range body {
		sf, err := x.statement(scope, s)
		if err != nil {
			return nil, err
		}
		out = append(out, sf)
	}
	return out, nil
}

// statement writes one lowered statement by its kind.
func (x *graphsExporter) statement(enclosing *symbols.Scope, s lower.Statement) (StatementForm, error) {
	switch s := s.(type) {
	case lower.Send:
		scope := orScope(s.Scope, enclosing)
		var targetExpr, receiverExpr *ExprForm
		if s.Target == "" {
			targetExpr = x.expr(scope, s.TargetExprID)
		}
		if s.Receiver == "" {
			receiverExpr = x.expr(scope, s.ReceiverExprID)
		}
		return StatementForm{
			Kind:         "send",
			Span:         x.span(scope, lower.StatementAt(s)),
			Scope:        scopeName(s.Scope),
			Message:      x.expr(scope, s.MessageID),
			Target:       s.Target,
			TargetSymbol: symbols.FQNOf(s.TargetSym),
			TargetPath:   s.TargetPath,
			TargetExpr:   targetExpr,
			Via:          s.IsVia,
			ViaSelf:      s.ViaSelf,
			Receiver:     s.Receiver,
			ReceiverPath: s.ReceiverPath,
			ReceiverExpr: receiverExpr,
		}, nil
	case lower.Assign:
		scope := orScope(s.Scope, enclosing)
		return StatementForm{
			Kind:  "assign",
			Span:  x.span(scope, lower.StatementAt(s)),
			Scope: scopeName(s.Scope),
			Name:  s.Target,
			Chain: x.chain(scope, s.Chain),
			Value: x.expr(scope, s.ValueID),
		}, nil
	case lower.Declare:
		scope := orScope(s.Scope, enclosing)
		return StatementForm{
			Kind:  "declare",
			Span:  x.span(scope, lower.StatementAt(s)),
			Scope: scopeName(s.Scope),
			Name:  s.Name,
			Value: x.expr(scope, s.ValueID),
		}, nil
	case lower.DeclareUsage:
		scope := orScope(s.Scope, enclosing)
		return StatementForm{Kind: "declare usage", Span: x.span(scope, lower.StatementAt(s)), Scope: scopeName(s.Scope), Name: s.Name}, nil
	case lower.Block:
		scope := orScope(s.Scope, enclosing)
		body, err := x.block(scope, s)
		if err != nil {
			return StatementForm{}, err
		}
		return StatementForm{Kind: "block", Span: x.span(scope, lower.StatementAt(s)), Scope: scopeName(s.Scope), Body: body}, nil
	case lower.Loop:
		scope := orScope(s.Scope, enclosing)
		body, err := x.block(scope, s.Body)
		if err != nil {
			return StatementForm{}, err
		}
		return StatementForm{
			Kind:       "loop",
			Span:       x.span(scope, lower.StatementAt(s)),
			Scope:      scopeName(s.Scope),
			Loop:       s.Word(),
			Condition:  x.expr(scope, s.ConditionID),
			Until:      x.expr(scope, s.UntilID),
			Variable:   s.Variable,
			Collection: x.expr(scope, s.CollectionID),
			Body:       body,
		}, nil
	case lower.If:
		scope := orScope(s.Scope, enclosing)
		then, err := x.block(scope, s.Then)
		if err != nil {
			return StatementForm{}, err
		}
		sf := StatementForm{
			Kind:      "if",
			Span:      x.span(scope, lower.StatementAt(s)),
			Scope:     scopeName(s.Scope),
			Condition: x.expr(scope, s.ConditionID),
			Then:      then,
		}
		if s.Else != nil {
			sf.Else, err = x.block(scope, *s.Else)
			if err != nil {
				return StatementForm{}, err
			}
		}
		return sf, nil
	case lower.Return:
		scope := orScope(s.Scope, enclosing)
		return StatementForm{
			Kind:  "return",
			Span:  x.span(scope, lower.StatementAt(s)),
			Scope: scopeName(s.Scope),
			Value: x.expr(scope, s.ValueID),
		}, nil
	case lower.Effect:
		scope := orScope(s.Scope, enclosing)
		return StatementForm{
			Kind:     "effect",
			Span:     x.span(scope, lower.StatementAt(s)),
			Scope:    scopeName(s.Scope),
			Effect:   s.Kind.String(),
			Performs: x.perform(s.Performed(x.model.Resolver(), scope)),
		}, nil
	case lower.Unsupported:
		scope := orScope(s.Scope, enclosing)
		return StatementForm{
			Kind:        "unsupported",
			Span:        x.span(scope, lower.StatementAt(s)),
			Scope:       scopeName(s.Scope),
			Description: s.Description,
		}, nil
	}
	return StatementForm{}, fmt.Errorf("graphs: statement %T is not exported", s)
}

// block writes a block and, when it states a flow of its own, that flow's graph.
func (x *graphsExporter) block(enclosing *symbols.Scope, b lower.Block) (*BlockForm, error) {
	scope := orScope(b.Scope, enclosing)
	statements, err := x.statements(scope, b.Statements)
	if err != nil {
		return nil, err
	}
	form := &BlockForm{Statements: statements, Scope: scopeName(b.Scope), Own: b.Own, Stated: b.Stated}
	if form.Statements == nil {
		form.Statements = []StatementForm{}
	}
	if b.Graph != nil {
		form.Graph, err = x.actionGraph(b.Graph)
		if err != nil {
			return nil, err
		}
	}
	return form, nil
}

// accept writes what an accept node waits for.
func (x *graphsExporter) accept(enclosing *symbols.Scope, a lower.Accept) *AcceptForm {
	scope := orScope(a.Scope, enclosing)
	return &AcceptForm{
		Param:        a.ParamName,
		SignalType:   a.SignalName(),
		ViaPort:      a.ViaPort,
		ViaSelf:      a.ViaSelf,
		SubsetsEvent: x.exprAt(scope, a.SubsetsAt()),
		Trigger:      x.trigger(scope, a),
		Scope:        scopeName(a.Scope),
	}
}

// trigger writes a trigger event by the class the lowering gave it.
func (x *graphsExporter) trigger(scope *symbols.Scope, waiting interface {
	TriggerWritten() (lower.Trigger, bool)
}) *TriggerForm {
	t, ok := waiting.TriggerWritten()
	if !ok {
		return nil
	}
	e := x.exprAt(scope, lower.Extent{Span: t.Span, Written: true})
	form := &TriggerForm{
		Text:       e.Text,
		Span:       e.Span,
		Kind:       t.Kind,
		SignalType: t.SignalType,
		Subsets:    t.Subsets,
		Payload:    t.Payload,
		Operation:  t.Operation,
		Parameters: t.Parameters,
		Absolute:   t.Absolute,
	}
	switch t.Kind {
	case "change":
		form.Condition = x.exprAt(scope, t.Expr)
	case "time":
		form.Duration = x.exprAt(scope, t.Expr)
	}
	return form
}

// attribute writes an attribute with the types and unit the semantic model derives.
func (x *graphsExporter) attribute(enclosing *symbols.Scope, a lower.Attribute) AttributeForm {
	scope := orScope(a.Scope, enclosing)
	types, unit := x.typing(scope, a.Name, x.exprs.Entry(a.ValueID))
	return AttributeForm{
		Name:  a.Name,
		Types: types,
		Unit:  unit,
		Value: x.expr(scope, a.ValueID),
		Span:  x.span(scope, a.At()),
		Scope: scopeName(a.Scope),
	}
}

// feature writes a node's own parameter or attribute.
func (x *graphsExporter) feature(enclosing *symbols.Scope, f lower.Feature) FeatureForm {
	scope := orScope(f.Scope, enclosing)
	types, unit := x.typing(scope, f.Name, x.exprs.Entry(f.ValueID))
	direction := f.DirectionWord()
	return FeatureForm{
		Name:      f.Name,
		Direction: direction,
		Result:    f.IsResult,
		Types:     types,
		Unit:      unit,
		Value:     x.expr(scope, f.ValueID),
		Span:      x.span(scope, f.At()),
		Scope:     scopeName(f.Scope),
	}
}

// typing is the declared types of the feature named in scope, by qualified name,
// and the unit its value carries; each empty where the semantic model derives none.
func (x *graphsExporter) typing(scope *symbols.Scope, name string, value *lower.ExprEntry) ([]string, string) {
	var types []string
	if scope != nil && name != "" {
		if sym, ok := scope.LookupLocal(name); ok {
			for _, t := range x.sem.FeatureTypes(sym) {
				types = append(types, symbols.FQNOf(t))
			}
		}
	}
	unit := ""
	if value != nil {
		if u, err := value.Unit(x.sem, scope); err == nil {
			unit = u.String()
		}
	}
	return types, unit
}

// chain writes a feature chain; nil for none.
func (x *graphsExporter) chain(scope *symbols.Scope, c *lower.AssignTarget) *ChainForm {
	if c == nil {
		return nil
	}
	return &ChainForm{Base: x.expr(scope, c.BaseID), Steps: c.Steps, Text: c.Text}
}

// span locates what was written at an extent in scope; zero for nothing written.
func (x *graphsExporter) span(scope *symbols.Scope, at lower.Extent) SpanForm {
	if !at.Written {
		return SpanForm{}
	}
	return SpanForm{Document: docOf(scope), Offset: at.Span.Offset, Len: at.Span.Len}
}

// gate is the span of the succession gating a succession flow, nil when none does.
func (x *graphsExporter) gate(scope *symbols.Scope, at lower.Extent) *SpanForm {
	if !at.Written {
		return nil
	}
	span := x.span(scope, at)
	return &span
}

// connections writes the connectors a behavior routes through, reading each
// indexed end's selector from its source extent in the end's declaration scope.
func (x *graphsExporter) connections(conns []lower.Connection, enclosing *symbols.Scope) []ConnectionForm {
	var out []ConnectionForm
	for _, c := range conns {
		owner := "behavior"
		if c.Owner == lower.OwnerObject {
			owner = "object"
		}
		scope := orScope(c.Scope, enclosing)
		ends := make([]string, 0, len(c.Ends))
		var selectors []EndSelectorForm
		for i, end := range c.Ends {
			ends = append(ends, end.Path)
			if !end.Indexed() {
				continue
			}
			// An indexed end reads the written name, not Path: `'a.b'` and `a.b` flatten alike.
			name := end.Path
			if written := x.exprAt(scope, end.TargetAt()); written != nil && written.Text != "" {
				name = written.Text
			}
			index := x.exprAt(scope, end.IndexAt())
			if index == nil {
				index = &ExprForm{Span: x.span(scope, end.IndexAt())}
			}
			selectors = append(selectors, EndSelectorForm{At: i, Index: index})
			if index.Text != "" {
				ends[i] = name + "#(" + index.Text + ")"
			}
		}
		out = append(out, ConnectionForm{
			Ends: ends, Selectors: selectors, Variation: c.Variation, Variant: c.Variant,
			Owner: owner, Scope: scopeName(c.Scope),
		})
	}
	return out
}

// orScope is scope, or enclosing when the lowering recorded none.
func orScope(scope, enclosing *symbols.Scope) *symbols.Scope {
	if scope != nil {
		return scope
	}
	return enclosing
}

// flowKindForm spells a flow's kind in the form.
func flowKindForm(kind lower.FlowKind) string {
	if kind == lower.FlowSuccession {
		return "succession"
	}
	return "streaming"
}
