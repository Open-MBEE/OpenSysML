package view

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

var update = flag.Bool("update", false, "rewrite the golden artifacts in testdata")

// loadFixture indexes a testdata model over the standard library, the way the
// REPL and the CLI do, and returns a renderer over it.
func loadFixture(t *testing.T, file string) (*Renderer, *symbols.Index) {
	t.Helper()
	return loadFixtures(t, file)
}

// loadFixtures loads several testdata files as separate documents of one model.
func loadFixtures(t *testing.T, files ...string) (*Renderer, *symbols.Index) {
	t.Helper()
	contents := make([][]byte, len(files))
	for i, file := range files {
		path := filepath.Join("testdata", file)
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		contents[i] = content
	}
	return loadSources(t, files, contents)
}

// loadSources loads documents given by name and content as one model.
func loadSources(t *testing.T, names []string, contents [][]byte) (*Renderer, *symbols.Index) {
	t.Helper()
	idx := libs.NewModelIndex()
	sources := make(map[string]*source.SourceFile, len(names))
	for i, name := range names {
		sf := source.New(name, contents[i])
		p := parser.New(sf)
		root := p.ParseFile()
		for _, diag := range p.Diagnostics {
			t.Fatalf("%s: parse diagnostic: %v", name, diag)
		}
		idx.AddDocument(name, root)
		sources[name] = sf
	}
	idx.ExpandWildcardImports()
	resolver := resolve.New(idx)
	sem := semantics.NewModel(resolver)
	resolver.SetModel(sem)
	text := func(doc string, span source.Span) string {
		sf, ok := sources[doc]
		if !ok {
			return ""
		}
		return sf.Text(span)
	}
	renderer := NewRenderer(sem, resolver, text)
	UseDeclarationIDs(renderer)
	return renderer, idx
}

// lookup is the symbol a fixture declares under fqn.
func lookup(t *testing.T, idx *symbols.Index, fqn string) *symbols.Symbol {
	t.Helper()
	syms := idx.LookupQualified(fqn)
	if len(syms) == 0 {
		t.Fatalf("symbol %q not indexed", fqn)
	}
	return syms[0]
}

// render is the rendering of one view of a fixture, which must render.
func render(t *testing.T, file, view string) *Rendering {
	t.Helper()
	return renderIn(t, view, file)
}

// renderIn renders view from a model of several fixture documents.
func renderIn(t *testing.T, view string, files ...string) *Rendering {
	t.Helper()
	r, idx := loadFixtures(t, files...)
	rendering, err := r.Render(lookup(t, idx, view))
	if err != nil {
		t.Fatalf("render %s of %s: %v", view, files, err)
	}
	return rendering
}

// TestGoldenRenderings locks the exact text and Mermaid artifact of each
// supported rendering kind, rendered from a real model.
func TestGoldenRenderings(t *testing.T) {
	cases := []struct {
		name string
		file string
		view string
		kind Kind
	}{
		{"tree", "tree.sysml", "VehicleViews::vehicleView", KindTree},
		{"tree-edges", "tree-edges.sysml", "FleetViews::structure", KindTree},
		{"feature-membership", "feature-membership.sysml", "MembershipViews::structure", KindTree},
		{"tree-trunk", "tree-trunk.sysml", "MicroscopeViews::structure", KindTree},
		{"interconnection", "interconnection.sysml", "PlantViews::loopView", KindInterconnection},
		{"interconnection-ports", "interconnection-ports.sysml", "ToasterViews::toasterView", KindInterconnection},
		{"interconnection-constraints", "interconnection-constraints.sysml", "ParametricViews::amplifierView", KindInterconnection},
		{"interconnection-constraints-placed", "interconnection-constraints.sysml", "ParametricViews::placedView", KindInterconnection},
		{"state", "state.sysml", "MachineViews::vehicleStates", KindState},
		{"state-entry", "state-entry.sysml", "MachineViews::thermostat", KindState},
		{"state-pseudostates", "cameo-behavior.sysml", "NotationViews::alignmentView", KindState},
		{"action", "action.sysml", "FlowViews::driveView", KindAction},
		{"action-forms", "action-forms.sysml", "ActionFormViews::monitorView", KindAction},
		{"state-forms", "state-forms.sysml", "FurnaceViews::burner", KindState},
		{"state-forms-tree", "state-forms.sysml", "FurnaceViews::burnerTree", KindTree},
		{"calc-action-view", "calc-action-view.sysml", "CalcViews::calcFlows", KindAction},
		{"case", "case.sysml", "CaseExamples::caseDiagram", KindCase},
		{"mixed", "mixed.sysml", "MixedExamples::mixedDiagram", KindMixed},
		{"mixed-memberships", "mixed-memberships.sysml", "MixedMemberships::memberships", KindMixed},
		{"typed-action", "typed-behavior.sysml", "TypedViews::cycleView", KindAction},
		{"typed-state", "typed-behavior.sysml", "TypedViews::boilerView", KindState},
		{"filters", "filters.sysml", "FilteredViews::safetyView", KindTree},
		{"variation-tree", "variation.sysml", "VariationViews::familyTree", KindTree},
		{"variation-interconnection", "variation.sysml", "VariationViews::familyLinks", KindInterconnection},
		{"variation-table", "variation.sysml", "VariationViews::familyTable", KindTable},
		{"variation-mixed", "variation.sysml", "VariationViews::familyMixed", KindMixed},
		{"abstract-tree", "abstract.sysml", "AbstractViews::familyTree", KindTree},
		{"abstract-interconnection", "abstract.sysml", "AbstractViews::familyLinks", KindInterconnection},
		{"abstract-table", "abstract.sysml", "AbstractViews::familyTable", KindTable},
		{"abstract-mixed", "abstract.sysml", "AbstractViews::familyMixed", KindMixed},
		{"walk-filter-tree", "walk-filter.sysml", "FilteredWalk::structure", KindTree},
		{"walk-filter-interconnection", "walk-filter.sysml", "FilteredWalk::links", KindInterconnection},
		{"depth-tree-1", "depth-tree.sysml", "DepthViews::depth1", KindTree},
		{"depth-tree-2", "depth-tree.sysml", "DepthViews::depth2", KindTree},
		{"depth-interconnection", "depth-interconnection.sysml", "DepthLinks::links", KindInterconnection},
		{"typed-usage-inherited-interconnection", "typed-usage-inherited.sysml", "TypedUsageViews::rocketLinks", KindInterconnection},
		{"typed-usage-inherited-tree", "typed-usage-inherited.sysml", "TypedUsageViews::vehicleTree", KindTree},
		{"inherited-prefix-part-tree", "inherited-prefix.sysml", "InheritedPrefixViews::part1Tree", KindTree},
		{"inherited-prefix-tree", "inherited-prefix.sysml", "InheritedPrefixViews::rigTree", KindTree},
		{"inherited-prefix-interconnection", "inherited-prefix.sysml", "InheritedPrefixViews::rigLinks", KindInterconnection},
		{"layout-collapsed-tree", "layout-collapsed.sysml", "FoldedViews::folded", KindTree},
		{"layout-collapsed-interconnection", "layout-collapsed.sysml", "FoldedViews::links", KindInterconnection},
		{"layout-no-parts", "layout-collapsed.sysml", "FoldedViews::noParts", KindTree},
		{"layout-collapsed-state", "layout-collapsed-behavior.sysml", "FoldedBehaviors::states", KindState},
		{"layout-collapsed-action", "layout-collapsed-behavior.sysml", "FoldedBehaviors::flows", KindAction},
		{"table", "table.sysml", "TableViews::partsTable", KindTable},
		{"grid-table", "table.sysml", "TableViews::fleetTable", KindTable},
		{"sequence", "sequence.sysml", "SequenceViews::pubSubView", KindSequence},
		{"sequence-vehicle", "sequence-vehicle.sysml", "VehicleSequenceViews::startVehicleView", KindSequence},
		{"sequence-notices", "sequence-notices.sysml", "NoticeViews::handshakeView", KindSequence},
		{"sequence-order", "sequence-order.sysml", "OrderingViews::relayView", KindSequence},
		{"sequence-cycle", "sequence-order.sysml", "OrderingViews::deadlockView", KindSequence},
		{"sequence-empty", "errors.sysml", "ErrorViews::emptySequenceView", KindSequence},
		{"general-requirement", "general.sysml", "GeneralViews::requirementView", KindRequirement},
		{"general-definition", "general.sysml", "GeneralViews::definitionView", KindDefinition},
		{"general-package", "general.sysml", "GeneralViews::packageView", KindPackage},
		{"annotations-tree", "annotations.sysml", "AnnotationViews::tree", KindTree},
		{"annotations-definitions", "annotations.sysml", "AnnotationViews::definitions", KindDefinition},
		{"annotations-placed", "annotations.sysml", "AnnotationViews::placed", KindTree},
		{"general-plain", "general.sysml", "GeneralViews::plainView", KindTree},
		{"general-unrecognized", "general-robust.sysml", "RobustViews::unrecognized", KindTree},
		{"general-cycle-definition", "general-robust.sysml", "RobustViews::loopDefinitions", KindDefinition},
		{"general-cycle-requirement", "general-robust.sysml", "RobustViews::loopRequirements", KindRequirement},
		{"general-import-cycle", "general-robust.sysml", "RobustViews::importCycle", KindPackage},
		{"general-empty", "general-robust.sysml", "RobustViews::noRequirements", KindRequirement},
		{"general-case", "general-case.sysml", "UseCaseViews::useCaseView", KindCase},
		{"general-case-definitions", "general-case.sysml", "UseCaseViews::caseDefinitionView", KindCase},
		{"glyphs-requirement", "notation-glyphs.sysml", "NotationGlyphs::Diagrams::requirementGlyphs", KindRequirement},
		{"glyphs-definition", "notation-glyphs.sysml", "NotationGlyphs::Diagrams::definitionGlyphs", KindDefinition},
		{"glyphs-package", "notation-glyphs.sysml", "NotationGlyphs::Diagrams::packageGlyphs", KindPackage},
		{"glyphs-tree", "notation-glyphs.sysml", "NotationGlyphs::Diagrams::treeGlyphs", KindTree},
		{"calc-parameters", "calc-parameters.sysml", "ParameterCalcViews::calculations", KindTree},
		{"calc-parameter-definitions", "calc-parameters.sysml", "ParameterCalcViews::definitions", KindTree},
		{"spec-compartments", "spec-compartments.sysml", "HeadingViews::headings", KindTree},
		{"spec-node-forms", "spec-compartments.sysml", "HeadingViews::nodes", KindTree},
		{"glyphs-interconnection", "notation-glyphs.sysml", "NotationGlyphs::Diagrams::lineGlyphs", KindInterconnection},
		{"action-swimlanes-performed", "action-swimlanes.sysml", "SwimLanes::performedView", KindAction},
		{"action-swimlanes-action", "action-swimlanes.sysml", "SwimLanes::actionView", KindAction},
		{"action-swimlanes-shapes", "action-swimlanes.sysml", "LaneShapes::assembleView", KindAction},
		{"glyphs-action", "notation-glyphs.sysml", "NotationGlyphs::Diagrams::fillGlyphs", KindAction},
		{"glyphs-mixed", "notation-glyphs.sysml", "NotationGlyphs::Diagrams::mixedGlyphs", KindMixed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendering := render(t, tc.file, tc.view)
			if rendering.Kind != tc.kind {
				t.Errorf("kind = %q, want %q", rendering.Kind, tc.kind)
			}
			if tc.kind == KindCase || tc.kind == KindMixed || tc.kind == KindState || tc.kind == KindAction {
				assertRenderingEdgeEndpoints(t, rendering)
			}
			checkGolden(t, filepath.Join("testdata", tc.name+".text.golden"), rendering.Text())
			form := tc.kind.MachineForm()
			machine, err := rendering.Write(form)
			if err != nil {
				t.Fatalf("write %s: %v", form, err)
			}
			checkGolden(t, filepath.Join("testdata", tc.name+"."+string(form)+".golden"), machine)
		})
	}
}

// A tree rendering shows what the view exposes and each view nested in it, and
// defaults to a tree because the view states no rendering.
func TestTreeRenderingShowsNestedViewsAndDefaults(t *testing.T) {
	rendering := render(t, "tree.sysml", "VehicleViews::vehicleView")
	if rendering.Stated != "" {
		t.Errorf("Stated = %q, want empty: the view states no rendering", rendering.Stated)
	}
	if !strings.Contains(rendering.Text(), "the view states no rendering; a tree is the default") {
		t.Errorf("text does not say the tree is the default:\n%s", rendering.Text())
	}
	names := nodeNames(rendering.Roots)
	for _, want := range []string{"Vehicles::Vehicle", "engine", "wheels", "VehicleViews::vehicleView::engineSubview", "Vehicles::Engine", "cylinder"} {
		if !names[want] {
			t.Errorf("tree rendering has no node %q; nodes: %v", want, slices.Sorted(maps.Keys(names)))
		}
	}
}

// An interconnection rendering draws the connections the model holds between the
// exposed features, and no containment edge.
func TestInterconnectionRenderingDrawsConnections(t *testing.T) {
	rendering := render(t, "interconnection.sysml", "PlantViews::loopView")
	var connections, flows int
	for _, edge := range rendering.Edges {
		switch edge.Kind {
		case EdgeConnection:
			connections++
		case EdgeFlow:
			flows++
		default:
			t.Errorf("interconnection rendering has an edge of kind %v", edge.Kind)
		}
	}
	if connections == 0 || flows == 0 {
		t.Errorf("edges: %d connections, %d flows; want at least one of each", connections, flows)
	}
	if !strings.Contains(rendering.Mermaid(), "flowchart LR") {
		t.Errorf("Mermaid is no left-to-right flowchart:\n%s", rendering.Mermaid())
	}
}

// A state rendering comes from the lowered state graph: nested states are nested
// nodes, and every transition is an edge that carries its trigger and guard.
func TestStateRenderingComesFromTheLoweredGraph(t *testing.T) {
	rendering := render(t, "state.sysml", "MachineViews::vehicleStates")
	names := nodeNames(rendering.Roots)
	for _, want := range []string{"off", "operating", "idle", "moving"} {
		if !names[want] {
			t.Errorf("state rendering has no state %q; nodes: %v", want, slices.Sorted(maps.Keys(names)))
		}
	}
	var labeled bool
	for _, edge := range rendering.Edges {
		if edge.Kind != EdgeTransition {
			t.Errorf("state rendering has an edge of kind %v, want a transition", edge.Kind)
		}
		if strings.Contains(edge.Label, "accept") && strings.Contains(edge.Label, "[") {
			labeled = true
		}
	}
	if !labeled {
		t.Errorf("no transition carries its trigger and guard; edges: %v", rendering.Edges)
	}
	if !strings.Contains(rendering.Mermaid(), "stateDiagram-v2") {
		t.Errorf("Mermaid is no state diagram:\n%s", rendering.Mermaid())
	}
}

// A machine with a non-ancestor run-to-completion scope is refused by state
// rendering too, using the same lowered scope resolution as the runtime.
func TestStateRenderingRefusesWhatTheRuntimeRefuses(t *testing.T) {
	rendering := render(t, "state-refused.sysml", "MachineViews::relaxedStates")
	if len(rendering.Roots) != 0 {
		t.Fatalf("roots = %v, want none: the machine does not lower", rendering.Roots)
	}
	if len(rendering.Notices) != 1 {
		t.Fatalf("notices = %v, want one refusing the machine", rendering.Notices)
	}
	for _, want := range []string{"Machines::Relaxed does not lower to a state graph", "runToCompletionScope", "neither the state itself"} {
		if !strings.Contains(rendering.Notices[0], want) {
			t.Errorf("notice = %q, want %q named", rendering.Notices[0], want)
		}
	}
}

// A body's entry transitions are edges out of its start node, in the order their
// guards are tried in and carrying the guard as transitions carry theirs; only
// the state an unguarded first entry transition names is initial, a guarded
// alternative never is. The machine's own body, a composite state and a region
// of a parallel state each have a start of their own.
func TestStateRenderingDrawsGuardedEntryTransitions(t *testing.T) {
	rendering := render(t, "state-entry.sysml", "MachineViews::thermostat")
	byID := map[string]*Node{}
	bodies := map[string]string{} // start node ID -> name of the body it starts
	var walk func(*Node)
	walk = func(node *Node) {
		byID[node.ID] = node
		for _, child := range node.Children {
			if child.Kind == "start" {
				bodies[child.ID] = node.Name
			}
			walk(child)
		}
	}
	for _, root := range rendering.Roots {
		walk(root)
	}
	if len(bodies) != 4 {
		t.Errorf("%d start nodes, want one each for the machine, idle, lights and fans: %v", len(bodies), bodies)
	}

	states := map[string]*Node{}
	for _, node := range byID {
		if node.Kind == "state" {
			states[node.Name] = node
		}
	}
	initial := map[string]bool{"off": true}
	for _, name := range []string{"heating", "idle", "drying", "resting", "lit", "unlit", "off", "on"} {
		node := states[name]
		if node == nil {
			t.Fatalf("state rendering has no state %q", name)
		}
		if got := strings.Contains(node.Detail, "initial"); got != initial[name] {
			t.Errorf("state %s detail = %q; initial = %t, want %t", name, node.Detail, got, initial[name])
		}
	}

	var entries []string
	for _, edge := range rendering.Edges {
		body, fromStart := bodies[edge.From]
		if edge.Kind != EdgeTransition || byID[edge.To] == nil || !edge.Origin.Located() {
			t.Errorf("edge %s -> %s is no located transition between nodes: %+v", edge.From, edge.To, edge)
		}
		if fromStart {
			entries = append(entries, body+" -> "+byID[edge.To].Name+": "+edge.Label)
		}
	}
	want := []string{
		"Machines::Thermostat -> heating: [cold]",
		"Machines::Thermostat -> idle: [not cold]",
		"idle -> drying: [wet]",
		"idle -> resting: ",
		"lights -> lit: [dark]",
		"lights -> unlit: [not dark]",
		"fans -> off: ",
	}
	if strings.Join(entries, "\n") != strings.Join(want, "\n") {
		t.Errorf("entry edges:\n%s\nwant:\n%s", strings.Join(entries, "\n"), strings.Join(want, "\n"))
	}

	// Mermaid draws each body's entry transitions from its own start marker,
	// inside the body, and no second start arrow for an initial state.
	mermaid := rendering.Mermaid()
	blocks := []string{
		"    [*] --> n1 : [cold]\n    [*] --> n2 : [not cold]\n  }",
		"      [*] --> n3 : [wet]\n      [*] --> n4\n    }",
		"        [*] --> n8 : [dark]\n        [*] --> n9 : [not dark]\n      }",
		"        [*] --> n10\n      }",
	}
	for _, block := range blocks {
		if !strings.Contains(mermaid, block) {
			t.Errorf("Mermaid lacks %q:\n%s", block, mermaid)
		}
	}
	if got := strings.Count(mermaid, "[*] -->"); got != len(entries) {
		t.Errorf("Mermaid draws %d start arrows, want %d, one per entry transition:\n%s", got, len(entries), mermaid)
	}
}

// An action rendering comes from the lowered action graph, down to the flow
// within a nested action, and shows successions, guards and object flows.
func TestActionRenderingComesFromTheLoweredGraph(t *testing.T) {
	rendering := render(t, "action.sysml", "FlowViews::driveView")
	names := nodeNames(rendering.Roots)
	for _, want := range []string{"start", "provide", "monitor", "split", "sync", "check", "done", "record"} {
		if !names[want] {
			t.Errorf("action rendering has no node %q; nodes: %v", want, slices.Sorted(maps.Keys(names)))
		}
	}
	var guards, flows int
	for _, edge := range rendering.Edges {
		if edge.Kind == EdgeFlow {
			flows++
		}
		if strings.HasPrefix(edge.Label, "[") {
			guards++
		}
	}
	if guards == 0 || flows == 0 {
		t.Errorf("edges: %d guarded, %d flows; want at least one of each", guards, flows)
	}
}

// A weighted succession is labeled with the weight its Probability annotation
// states, read through the resolver as the runtime reads it.
func TestActionRenderingLabelsWeightedSuccessions(t *testing.T) {
	rendering := render(t, "weighted.sysml", "WeightedViews::routeView")
	labels := edgeLabels(rendering)
	for _, want := range []string{"p = 0.7", "p = 0.3"} {
		if !labels[want] {
			t.Errorf("edge labels %v lack %q", slices.Sorted(maps.Keys(labels)), want)
		}
	}
	if text := rendering.Text(); !strings.Contains(text, "p = 0.7") {
		t.Errorf("text lacks the weight:\n%s", text)
	}
}

// A behavior rendering carries the declared type of a typed action or state usage
// apart from its notes, and every form writes the type after the name.
func TestBehaviorRenderingsCarryTheDeclaredType(t *testing.T) {
	cases := []struct {
		view, name, label, kind, typ, detail string
		container                            bool
	}{
		{view: "TypedViews::cycleView", name: "Typed::run", label: "run", kind: "action", typ: "Cycle", container: true},
		{view: "TypedViews::cycleView", name: "warm", label: "warm", kind: "action", typ: "Warm"},
		{view: "TypedViews::cycleView", name: "start", label: "start", kind: "initial"},
		{view: "TypedViews::boilerView", name: "heating", label: "heating", kind: "state", typ: "Heating"},
		{view: "TypedViews::boilerView", name: "idle", label: "idle", kind: "state", detail: "initial"},
	}
	for _, tc := range cases {
		rendering := render(t, "typed-behavior.sysml", tc.view)
		node := nodeNamed(t, rendering, tc.name)
		if node.Kind != tc.kind || node.Type != tc.typ || node.Detail != tc.detail {
			t.Errorf("%s: node %s = kind %q type %q detail %q, want kind %q type %q detail %q",
				tc.view, tc.name, node.Kind, node.Type, node.Detail, tc.kind, tc.typ, tc.detail)
		}
		if tc.typ == "" {
			continue
		}
		if text, head := rendering.textWith(fullNotation), tc.name+" : "+tc.typ; !strings.Contains(text, tc.kind+" "+head) {
			t.Errorf("%s: text lacks %q:\n%s", tc.view, tc.kind+" "+head, text)
		}
		head := tc.label + " : " + tc.typ
		mermaid := rendering.MermaidWith(fullNotation)
		label := "*«" + tc.kind + "»*\n**" + head + "**"
		switch {
		case rendering.Kind == KindState && tc.container:
			label = "«" + tc.kind + "» " + head
		case rendering.Kind == KindState || rendering.Kind == KindSequence:
			label = "«" + tc.kind + "»<br>" + head
		case tc.container:
			label = "*«" + tc.kind + "»* **" + head + "**"
		}
		if !strings.Contains(mermaid, label) {
			t.Errorf("%s: Mermaid lacks the label for %q:\n%s", tc.view, head, mermaid)
		}
		dot, err := rendering.WriteWith(FormDot, fullNotation)
		if err != nil {
			t.Fatalf("%s: DOT: %v", tc.view, err)
		}
		if !strings.Contains(dot, "<b>"+head+"</b>") {
			t.Errorf("%s: DOT lacks a bold %q:\n%s", tc.view, head, dot)
		}
	}
}

// A typing the model cannot resolve (a conjugated port typing names no element) is spelled as
// written, headed by the name it ends in with the `~` kept, and resolves to no typing.
func TestUnresolvedTypingIsSpelledAsWritten(t *testing.T) {
	rendering := render(t, "typings-unresolved.sysml", "SpelledViews::rigView")
	if node := nodeNamed(t, rendering, "mirrored"); node.Type != "~Rail::'Frame *rail*'" {
		t.Errorf("node mirrored: type %q, want %q", node.Type, "~Rail::'Frame *rail*'")
	}
	if text := rendering.textWith(fullNotation); !strings.Contains(text, "port mirrored : ~Rail::'Frame *rail*'") {
		t.Errorf("text lacks %q:\n%s", "port mirrored : ~Rail::'Frame *rail*'", text)
	}
	mermaid := rendering.MermaidWith(Options{Show: AllShown(), Ports: PortsFull})
	if !strings.Contains(mermaid, "«port»<br>mirrored : ~'Frame *rail*'") {
		t.Errorf("Mermaid lacks %q:\n%s", "«port»<br>mirrored : ~'Frame *rail*'", mermaid)
	}
	if node := findNode(t, rendering.Roots, "mirrored"); node.Typings != nil {
		t.Errorf("node mirrored: typings %q, want none", node.Typings)
	}
}

// A declared type is spelled as the notation does: a conjugated port typing
// keeps its `~`, a name that is not a basic one its quotes, a global name its
// `$::` root, and a usage typed by several types lists them all. A diagram
// heads each type by the name it ends in, the `~` and the quotes kept.
func TestDeclaredTypesAreSpelledAsWritten(t *testing.T) {
	rendering := render(t, "typings.sysml", "SpelledViews::rigView")
	cases := map[string]string{
		"plug": "~Link",
		"rail": "'Frame *rail*'",
		"base": "Mount, Cart",
		"root": "$::Spelled::Mount",
	}
	for name, want := range cases {
		if node := nodeNamed(t, rendering, name); node.Type != want {
			t.Errorf("node %s: type %q, want %q", name, node.Type, want)
		}
	}
	text := rendering.textWith(fullNotation)
	for _, want := range []string{
		"port plug : ~Link", "part rail : 'Frame *rail*'", "part base : Mount, Cart",
		"part root : $::Spelled::Mount",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	mermaid := rendering.MermaidWith(Options{Show: AllShown(), Ports: PortsFull})
	for _, want := range []string{
		"`*«part def»*\n**Rig**`", "«port»<br>plug : ~Link", "`*«part»*\n**base : Mount, Cart**`",
		"`*«part»*\n**root : Mount**`",
	} {
		if !strings.Contains(mermaid, want) {
			t.Errorf("Mermaid lacks %q:\n%s", want, mermaid)
		}
	}
	// Beside the spelling, a node carries the qualified names its typings
	// resolve to.
	typings := map[string][]string{
		"plug": {"Spelled::Link"},
		"rail": {"Spelled::'Frame *rail*'"},
		"base": {"Spelled::Mount", "Spelled::Cart"},
		"root": {"Spelled::Mount"},
	}
	for name, want := range typings {
		if node := findNode(t, rendering.Roots, name); !slices.Equal(node.Typings, want) {
			t.Errorf("node %s: typings %q, want %q", name, node.Typings, want)
		}
	}
	// An anonymous connection or message is labeled by its type, spelled once.
	if got := edgeLabels(render(t, "typings.sysml", "SpelledViews::rigConnections")); !got["Bolt, Weld"] {
		t.Errorf("connection edge labels %v lack %q", slices.Sorted(maps.Keys(got)), "Bolt, Weld")
	}
	if got := edgeLabels(render(t, "typings.sysml", "SpelledViews::exchangeView")); !got["$::Spelled::Note"] {
		t.Errorf("message edge labels %v lack %q", slices.Sorted(maps.Keys(got)), "$::Spelled::Note")
	}
}

// edgeLabels is the set of labels the edges of a rendering carry.
func edgeLabels(rendering *Rendering) map[string]bool {
	labels := map[string]bool{}
	for _, edge := range rendering.Edges {
		labels[edge.Label] = true
	}
	return labels
}

// A node performing statements rather than a flow of its own is rendered as the
// node it is, with nothing reported: it is no action the rendering cannot show.
func TestActionRenderingSaysNothingOfANodePerformingStatements(t *testing.T) {
	rendering := render(t, "action.sysml", "FlowViews::driveView")
	if len(rendering.Notices) != 0 {
		t.Errorf("notices = %v, want none: every node the action declares is shown", rendering.Notices)
	}
	if !nodeNames(rendering.Roots)["tally"] {
		t.Errorf("action rendering has no node %q; nodes: %v", "tally", slices.Sorted(maps.Keys(nodeNames(rendering.Roots))))
	}
}

// The rendering is of the real exposed set: a filtered recursive expose and the
// exposes inherited from the view it specializes, and nothing else.
func TestRenderingUsesFilteredAndInheritedExposure(t *testing.T) {
	rendering := render(t, "filters.sysml", "FilteredViews::safetyView")
	var roots []string
	for _, root := range rendering.Roots {
		roots = append(roots, root.Name)
	}
	want := []string{"Systems::Airbag", "Systems::Braking::Brake", "Systems::Radio"}
	if strings.Join(sorted(roots), " ") != strings.Join(want, " ") {
		t.Errorf("exposed set rendered = %v, want %v (filtered, inherited, and the view's own)", sorted(roots), want)
	}
}

// A tabular rendering is rows rather than nodes: one per exposed element, one per
// element declared in it, and one per nested view with its own exposed elements.
func TestTableRenderingRows(t *testing.T) {
	rendering := render(t, "table.sysml", "TableViews::fleetTable")
	if len(rendering.Roots) != 0 || len(rendering.Edges) != 0 {
		t.Errorf("a table rendering has %d nodes and %d edges, want neither", len(rendering.Roots), len(rendering.Edges))
	}
	if strings.Join(rendering.Columns, "|") != strings.Join(tableColumns, "|") {
		t.Errorf("Columns = %v, want %v", rendering.Columns, tableColumns)
	}
	owners := map[string]string{}
	for _, row := range rendering.Rows {
		if len(row) != len(tableColumns) {
			t.Fatalf("row %v has %d cells, want %d", row, len(row), len(tableColumns))
		}
		owners[row[0]] = row[3]
	}
	for name, owner := range map[string]string{
		"Fleet::Engine":                         "",
		"power":                                 "Fleet::Engine",
		"cylinder":                              "Fleet::Engine",
		"TableViews::fleetTable::partsSubtable": "TableViews::fleetTable",
		"Fleet::Truck":                          "TableViews::fleetTable::partsSubtable",
		"engine":                                "Fleet::Truck",
	} {
		got, ok := owners[name]
		if !ok {
			t.Errorf("table has no row for %q; rows: %v", name, slices.Sorted(maps.Keys(rowNames(rendering.Rows))))
			continue
		}
		if got != owner {
			t.Errorf("row %q is declared in %q, want %q", name, got, owner)
		}
	}
}

// A table is written as a Markdown table, and asking for the Mermaid a diagram is
// written as is a typed error naming the form the kind is written in.
func TestTableFormsAreMarkdownNotMermaid(t *testing.T) {
	rendering := render(t, "table.sysml", "TableViews::partsTable")
	markdown, err := rendering.Write(FormMarkdown)
	if err != nil {
		t.Fatalf("write markdown: %v", err)
	}
	if !strings.Contains(markdown, "| Element | Kind | Type | Declared in |") {
		t.Errorf("Markdown carries no table header:\n%s", markdown)
	}
	text := rendering.Text()
	if !strings.Contains(text, "Element ") || !strings.Contains(text, "\n------") {
		t.Errorf("text is no aligned table:\n%s", text)
	}
	_, err = rendering.Write(FormMermaid)
	var wrong *WrongFormError
	if !errors.As(err, &wrong) || !errors.Is(err, ErrWrongForm) {
		t.Fatalf("write mermaid error = %v, want a *WrongFormError", err)
	}
	if !strings.Contains(err.Error(), string(FormMarkdown)) {
		t.Errorf("error %q does not name the form a table is written in", err)
	}
	// The graph-shaped kinds are the other way round.
	if _, err := render(t, "tree.sysml", "VehicleViews::vehicleView").Write(FormMarkdown); !errors.Is(err, ErrWrongForm) {
		t.Errorf("markdown of a tree error = %v, want ErrWrongForm", err)
	}
	// A rendering of no named view leaves the view out of the message.
	anonymous := (&WrongFormError{Form: FormMarkdown, Kind: KindTree}).Error()
	if strings.HasPrefix(anonymous, ":") || !strings.HasPrefix(anonymous, "a tree rendering is not written as markdown") {
		t.Errorf("anonymous error = %q, want it to open with the kind", anonymous)
	}
}

// A rendering kind OpenSysML does not produce is a typed error naming the kind
// and the view, never another kind's rendering.
func TestUnsupportedRenderingKinds(t *testing.T) {
	r, idx := loadFixture(t, "errors.sysml")
	cases := []struct {
		view string
		kind Kind
		says string
	}{
		{"ErrorViews::geometryView", KindGeometry, "view def GeometryView"},
	}
	for _, tc := range cases {
		t.Run(tc.view, func(t *testing.T) {
			rendering, err := r.Render(lookup(t, idx, tc.view))
			if rendering != nil {
				t.Fatalf("rendered %v, want no rendering", rendering)
			}
			var unsupported *UnsupportedKindError
			if !errors.As(err, &unsupported) {
				t.Fatalf("error = %v, want an *UnsupportedKindError", err)
			}
			if !errors.Is(err, ErrUnsupportedKind) {
				t.Errorf("error does not wrap ErrUnsupportedKind: %v", err)
			}
			if unsupported.Kind != tc.kind {
				t.Errorf("Kind = %q, want %q", unsupported.Kind, tc.kind)
			}
			if !strings.Contains(err.Error(), tc.view) || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("error %q names neither the view nor how it states the kind (%q)", err, tc.says)
			}
		})
	}
}

// A name that is no view is semantics.ErrNotAView, as %view reports it, from
// both Render and KindOf.
func TestRenderingSomethingThatIsNoView(t *testing.T) {
	r, idx := loadFixture(t, "errors.sysml")
	for _, name := range []string{"Kit", "Kit::Widget"} {
		if _, err := r.Render(lookup(t, idx, name)); !errors.Is(err, semantics.ErrNotAView) {
			t.Errorf("Render(%s) error = %v, want ErrNotAView", name, err)
		}
	}
	if _, err := r.Render(nil); !errors.Is(err, semantics.ErrNotAView) {
		t.Errorf("Render(nil) error = %v, want ErrNotAView", err)
	}
	if _, _, err := r.KindOf(nil); !errors.Is(err, semantics.ErrNotAView) {
		t.Errorf("KindOf(nil) error = %v, want ErrNotAView", err)
	}
}

// A view exposing nothing renders an empty artifact and says so, in both forms.
func TestRenderingAViewExposingNothing(t *testing.T) {
	rendering := render(t, "errors.sysml", "ErrorViews::emptyView")
	if !rendering.Empty() {
		t.Fatalf("rendering is not empty: %+v", rendering.Roots)
	}
	if len(rendering.Notices) != 0 {
		t.Errorf("notices = %v, want none: the view exposes nothing at all", rendering.Notices)
	}
	if !strings.Contains(rendering.Text(), "the view exposes nothing") {
		t.Errorf("text does not say the view exposes nothing:\n%s", rendering.Text())
	}
	if !strings.Contains(rendering.Mermaid(), "the view exposes nothing") {
		t.Errorf("Mermaid does not say the view exposes nothing:\n%s", rendering.Mermaid())
	}
}

// An empty state rendering says so as a state, since a state diagram takes a
// note only attached to a state.
func TestEmptyStateRenderingIsAStateNotABareNote(t *testing.T) {
	rendering := render(t, "errors.sysml", "ErrorViews::emptyStateView")
	if rendering.Kind != KindState || !rendering.Empty() {
		t.Fatalf("rendering = %s, empty = %v, want an empty state rendering", rendering.Kind, rendering.Empty())
	}
	mermaid := rendering.Mermaid()
	if !strings.Contains(mermaid, "state \"") || !strings.Contains(mermaid, "as empty") {
		t.Errorf("the empty state diagram holds no state:\n%s", mermaid)
	}
	for _, line := range strings.Split(mermaid, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "note \"") {
			t.Errorf("a bare note is no state diagram: %q", line)
		}
	}
}

// An element a rendering cannot represent is reported, not dropped.
func TestRenderingReportsWhatItCannotRepresent(t *testing.T) {
	rendering := render(t, "errors.sysml", "ErrorViews::misfitView")
	if len(rendering.Notices) != 1 || !strings.Contains(rendering.Notices[0], "Kit::Widget") {
		t.Fatalf("notices = %v, want one naming Kit::Widget", rendering.Notices)
	}
	if !strings.Contains(rendering.Text(), "not represented:") {
		t.Errorf("text does not report what it dropped:\n%s", rendering.Text())
	}
	// The kind is named with the article it reads with, "an action" rather than "a action".
	if !strings.Contains(rendering.Text(), "the rendering is empty: nothing the view exposes is shown by an action rendering") {
		t.Errorf("text does not say the rendering came out empty:\n%s", rendering.Text())
	}
	if !strings.Contains(rendering.Mermaid(), "%% not represented:") {
		t.Errorf("Mermaid loses the notice:\n%s", rendering.Mermaid())
	}
}

// Mermaid labels keep Markdown-safe flowchart text in Markdown and escape
// unsafe text into the plain-label form.
func TestMermaidLabelsAreEscaped(t *testing.T) {
	mermaid := render(t, "action.sysml", "FlowViews::driveView").MermaidWith(fullNotation)
	lines := strings.Split(mermaid, "\n")
	for i := 0; i < len(lines); i++ {
		start := strings.Index(lines[i], `["`)
		end := `"]`
		if start < 0 {
			start = strings.Index(lines[i], `("`)
			end = `")`
		}
		if start < 0 {
			continue
		}
		label := lines[i][start+2:]
		for !strings.Contains(label, end) && i+1 < len(lines) {
			i++
			label += "\n" + lines[i]
		}
		if closeAt := strings.LastIndex(label, end); closeAt >= 0 {
			label = label[:closeAt]
			if strings.ContainsAny(strings.ReplaceAll(label, "<br>", ""), "\"<>") {
				t.Errorf("unescaped label %q", label)
			}
		} else {
			t.Errorf("unterminated Mermaid label %q", label)
		}
	}
	node := &Node{Kind: "part", Name: `a<b> "c" #d`, Type: "T<U>", Detail: "x; y"}
	if got, want := (labeller{shown: AllShown()}).mermaid(node), "«part»<br>a#lt;b#gt; #quot;c#quot; #35;d : T#lt;U#gt;<br>x#59; y"; got != want {
		t.Errorf("mermaidLabel = %q, want %q", got, want)
	}
}

// A state transition's label follows an unquoted colon, where Mermaid reads
// `::` as its class marker: a qualified trigger is written with entity colons.
func TestMermaidTransitionLabelsEscapeColons(t *testing.T) {
	rendering := &Rendering{View: "V", Kind: KindState,
		Roots: []*Node{{ID: "a", Kind: "state", Name: "idle"}, {ID: "b", Kind: "state", Name: "busy"}},
		Edges: []Edge{{From: "a", To: "b", Label: "accept Signals::'Go Now'; [x : T]"}}}
	mermaid := rendering.MermaidWith(fullNotation)
	want := "  a --> b : accept Signals#58;#58;'Go Now'#59; [x #58; T]\n"
	if !strings.Contains(mermaid, want) {
		t.Errorf("Mermaid lacks %q:\n%s", want, mermaid)
	}
	for _, line := range strings.Split(mermaid, "\n") {
		if _, label, ok := strings.Cut(line, " : "); ok && strings.Contains(label, "::") {
			t.Errorf("transition label carries a bare `::`: %q", line)
		}
	}
}

// nodeNames collects the names of a rendering's nodes, at every depth.
func nodeNames(nodes []*Node) map[string]bool {
	out := map[string]bool{}
	var walk func([]*Node)
	walk = func(nodes []*Node) {
		for _, node := range nodes {
			out[node.Name] = true
			walk(node.Children)
		}
	}
	walk(nodes)
	return out
}

// rowNames collects the element each row of a table is about.
func rowNames(rows [][]string) map[string]bool {
	out := map[string]bool{}
	for _, row := range rows {
		if len(row) > 0 {
			out[row[0]] = true
		}
	}
	return out
}

func sorted(in []string) []string {
	out := append([]string(nil), in...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func checkGolden(t *testing.T, path, got string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs\n--- want ---\n%s\n--- got ---\n%s", path, want, got)
	}
}

// TestMermaidLimits checks the limits every chart fits under are sized to the
// largest, not fixed at Mermaid's defaults, so no chart of a model under the
// ceilings is refused, and never raised past the ceilings.
func TestMermaidLimits(t *testing.T) {
	small := "flowchart LR\n  a --> b"
	large := "flowchart LR\n" + strings.Repeat("  n --> n\n", 1000) + strings.Repeat("x", 60000)
	textSize, edges := MermaidLimits(small)
	if textSize <= len(small) || textSize > 100 || edges <= 1 || edges > 10 {
		t.Errorf("a two-line chart gets limits %d, %d, not ones sized to it", textSize, edges)
	}
	textSize, edges = MermaidLimits(small, large, small)
	if textSize <= len(large) || edges <= 1000 {
		t.Errorf("limits %d, %d do not fit a chart of %d bytes and 1000 edges", textSize, edges, len(large))
	}
	if !MermaidFits(small) || !MermaidFits(large) {
		t.Errorf("a chart under the ceilings does not fit")
	}
	if textSize, edges = MermaidLimits(); textSize != 0 || edges != 0 {
		t.Errorf("no chart gets limits %d, %d", textSize, edges)
	}
	manyEdges := "flowchart LR\n" + strings.Repeat("  n --> n\n", MermaidEdgeCeiling)
	longText := "flowchart LR\n  a[\"" + strings.Repeat("x", MermaidTextCeiling) + "\"]"
	if MermaidFits(manyEdges) || MermaidFits(longText) {
		t.Errorf("a chart past a ceiling fits")
	}
	if textSize, edges = MermaidLimits(manyEdges, longText); textSize != MermaidTextCeiling || edges != MermaidEdgeCeiling {
		t.Errorf("limits %d, %d are raised past the ceilings %d, %d", textSize, edges, MermaidTextCeiling, MermaidEdgeCeiling)
	}
}

// TestMermaidSizeCountsEdges checks a chart's edge count is the edges it
// declares, not its lines: a chart of many nodes, comments and labels spelling
// an arrow fits under the edge ceiling, and a rendering of each kind is sized
// to the edges it draws.
func TestMermaidSizeCountsEdges(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\nconfig:\n  flowchart:\n    subGraphTitleMargin:\n      bottom: 24\n---\n")
	b.WriteString("%% a --> b is not an edge in a comment\nflowchart TD\n  subgraph s [\"a ->> b\"]\n    direction TD\n")
	for i := 0; i < MermaidEdgeCeiling; i++ {
		fmt.Fprintf(&b, "    n%d[\"n%d --> n%d\"]\n", i, i, i+1)
	}
	b.WriteString("  end\n  n0 --> n1\n  n1 ---|\"a --- b\"| n2\n")
	if textSize, edges := MermaidSize(b.String()); edges != 3 || textSize != b.Len()+1 {
		t.Errorf("a chart of two edges and %d node lines is sized %d characters, %d edges", MermaidEdgeCeiling, textSize, edges)
	}
	if !MermaidFits(b.String()) {
		t.Errorf("a chart of two edges does not fit for its node lines")
	}
	if _, edges := MermaidSize("sequenceDiagram\n  participant a as a-#gt;#gt;b\n  a->>b: x\n  b->>a:"); edges != 3 {
		t.Errorf("a sequence diagram of two messages is sized %d edges", edges)
	}
	if _, edges := MermaidSize("stateDiagram-v2\n  state \"a --> b\" as a\n  [*] --> a\n  a --> b : go --> now"); edges != 3 {
		t.Errorf("a state diagram of two transitions is sized %d edges", edges)
	}
	for _, tc := range []struct{ file, view string }{
		{"tree.sysml", "VehicleViews::vehicleView"},
		{"interconnection.sysml", "PlantViews::loopView"},
		{"state-entry.sysml", "MachineViews::thermostat"},
		{"action.sysml", "FlowViews::driveView"},
		{"sequence-vehicle.sysml", "VehicleSequenceViews::startVehicleView"},
		{"case.sysml", "CaseExamples::caseDiagram"},
		{"mixed.sysml", "MixedExamples::mixedDiagram"},
	} {
		rendering := render(t, tc.file, tc.view)
		drawn := len(rendering.Edges)
		if rendering.Kind == KindTree {
			for _, root := range rendering.Roots {
				drawn += containmentEdges(root)
			}
			drawn -= len(rendering.nestingEdges())
		} else {
			// A membership shown by a subgraph's nesting is no flowchart edge.
			drawn -= len(rendering.nestedInSubgraphs(rendering.usedPorts(rendering.portView(PortsMinimal))))
		}
		if drawn == 0 {
			t.Errorf("%s draws no edge", tc.view)
		}
		if _, edges := MermaidSize(rendering.Mermaid()); edges != drawn+1 {
			t.Errorf("%s draws %d edges and is sized %d, want one past the edges:\n%s", tc.view, drawn, edges, rendering.Mermaid())
		}
	}
}

// containmentEdges counts the edges a tree draws from node down to what it contains.
func containmentEdges(node *Node) int {
	n := len(node.Children)
	for _, child := range node.Children {
		n += containmentEdges(child)
	}
	return n
}

// A guarded succession leading to a succession flow is drawn as the succession it
// orders, labeled with its guard and located at its own declaration, beside the flow.
func TestActionRenderingDrawsTheSuccessionGatingAFlow(t *testing.T) {
	rendering := render(t, "gated-flow.sysml", "GatedViews::passView")
	sf := fixtureText(t, "gated-flow.sysml")
	var gated, flows int
	for _, edge := range rendering.Data().Edges {
		switch edge.Kind {
		case EdgeSuccession:
			if edge.Label != "[go]" {
				continue
			}
			gated++
			if text := sf.Text(edge.Origin.Span); !strings.HasPrefix(text, "first producer if go then f") {
				t.Errorf("the gated succession is located at %q, want its own declaration", text)
			}
		case EdgeSuccessionFlow:
			flows++
		case EdgeFlow:
			t.Errorf("the succession flow %s is drawn as a flow", edge.Label)
		}
	}
	if gated != 1 || flows != 1 {
		t.Errorf("edges: %d gated successions, %d flows; want one of each:\n%s", gated, flows, rendering.Text())
	}
}

// textWithQualifiers is a rendering's text form naming each node by its qualified name.
func textWithQualifiers(t *testing.T, rendering *Rendering) string {
	t.Helper()
	out, err := rendering.WriteWith(FormText, Options{Show: Shown{ElementQualifiers: true}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
