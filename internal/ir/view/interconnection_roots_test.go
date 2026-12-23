package view

import (
	"strings"
	"testing"
)

// everyNode collects the nodes of a rendering at every depth.
func everyNode(roots []*Node) []*Node {
	var out []*Node
	var walk func(*Node)
	walk = func(node *Node) {
		out = append(out, node)
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, root := range roots {
		walk(root)
	}
	return out
}

// pinnedPorts are the ports pinned on the nodes of a rendering, by name.
func pinnedPorts(roots []*Node) map[string][]Port {
	out := map[string][]Port{}
	for _, node := range everyNode(roots) {
		for _, port := range node.Ports {
			out[port.Name] = append(out[port.Name], port)
		}
	}
	return out
}

// checkSingleDraw asserts each node is drawn once, each port once as a pin of the
// part declaring it, and the edges join the pins.
func checkSingleDraw(t *testing.T, rendering *Rendering) {
	t.Helper()
	if len(rendering.Roots) != 1 {
		t.Fatalf("roots = %d, want 1: %v", len(rendering.Roots), nodeNames(rendering.Roots))
	}
	counts := map[string]int{}
	for _, node := range everyNode(rendering.Roots) {
		counts[node.Name]++
		if strings.Contains(node.Detail, "already shown") {
			t.Errorf("node %s detail = %q, want no stub", node.Name, node.Detail)
		}
	}
	pins := pinnedPorts(rendering.Roots)
	for _, name := range []string{"pa", "pb"} {
		if counts[name] != 0 || len(pins[name]) != 1 {
			t.Fatalf("port %q drawn as %d node(s) and %d pin(s), want one pin; nodes: %v", name, counts[name], len(pins[name]), counts)
		}
	}
	if len(rendering.Edges) != 1 {
		t.Fatalf("edges = %v, want the one connection", rendering.Edges)
	}
	edge := rendering.Edges[0]
	pa, pb := pins["pa"][0].ID, pins["pb"][0].ID
	if (edge.FromPort != pa || edge.ToPort != pb) && (edge.FromPort != pb || edge.ToPort != pa) {
		t.Errorf("edge %s -> %s does not join the pins %s, %s", edge.FromPort, edge.ToPort, pa, pb)
	}
}

// checkPortDrawnOnce asserts each form draws one port under its declared
// name, and no exposed port a second time under its qualified name.
func checkPortDrawnOnce(t *testing.T, label, form, portLiteral string) {
	t.Helper()
	if got := strings.Count(form, portLiteral); got != 1 {
		t.Errorf("%s draws %q %d times, want once:\n%s", label, portLiteral, got, form)
	}
	for _, bad := range []string{"a::pa", "b::pb", "already shown"} {
		if strings.Contains(withoutFrameExposes(form), bad) {
			t.Errorf("%s contains %q:\n%s", label, bad, form)
		}
	}
}

// withoutFrameExposes drops the view frame's expose compartment, which quotes
// the exposed ports' qualified names as the view wrote them.
func withoutFrameExposes(form string) string {
	var kept []string
	for _, line := range strings.Split(form, "\n") {
		if strings.Contains(line, "frame_tr") || strings.HasPrefix(line, "mainframe ") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// An exposed feature an exposed container already draws is no second root: a port is
// drawn once, pinned on the part declaring it, and the connections join the pins.
func TestExposedNestedFeaturesAreNoSecondRoots(t *testing.T) {
	rendering := render(t, "interconnection-exposed.sysml", "FixtureViews::dupIBD")
	checkSingleDraw(t, rendering)
	dot, err := rendering.DOTWith(fullNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkPortDrawnOnce(t, "DOT", dot, `xlabel="pa : P"`)
	checkPortDrawnOnce(t, "DOT", dot, `xlabel="pb : P"`)
	cameo, err := rendering.DOTWith(Options{Show: AllShown(), Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOTWith: %v", err)
	}
	checkPortDrawnOnce(t, "cameo DOT", cameo, `xlabel="pa : P"`)
	checkPortDrawnOnce(t, "cameo DOT", cameo, `xlabel="pb : P"`)
	mermaid := rendering.MermaidWith(fullNotation)
	checkPortDrawnOnce(t, "Mermaid", mermaid, `["pa : P"]`)
	checkPortDrawnOnce(t, "Mermaid", mermaid, `["pb : P"]`)
	plantuml, err := rendering.PlantUMLWith(fullNotation)
	if err != nil {
		t.Fatalf("PlantUML: %v", err)
	}
	checkPortDrawnOnce(t, "PlantUML", plantuml, `port "pa : P"`)
	checkPortDrawnOnce(t, "PlantUML", plantuml, `port "pb : P"`)
}

// An exposed port's one pin keeps its Layout's place: on the border of its owner's stated
// box level with the Layout's centre, or centred on it, an unboxed owner boxed round it.
func TestExposedNestedFeaturesKeepTheirLayout(t *testing.T) {
	rendering := render(t, "interconnection-exposed.sysml", "FixtureViews::dupIBD")
	dot, err := rendering.DOTWith(pilotNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	for _, want := range []string{
		`"n1.0" [shape=box, label="", xlabel="pa : P", fontsize=8, width=0.16666666666666666, height=0.16666666666666666, fixedsize=true, pos="176,-90!", pin=true]`,
		`"n2.0" [shape=box, label="", xlabel="pb : P", fontsize=8, width=0.16666666666666666, height=0.16666666666666666, fixedsize=true, pos="230,-90!", pin=true]`,
		`"n2" [style="rounded,filled", label=<<font point-size="10"><i>«part»</i></font><br/><b>b</b>>, pos="230,-90!", pin=true`,
	} {
		if !strings.Contains(dot, want) {
			t.Errorf("DOT lacks %q:\n%s", want, dot)
		}
	}
}

// An exposed feature stays a root when no exposed element draws it nested.
func TestNestedFeatureWithoutDrawnParentStaysARoot(t *testing.T) {
	rendering := render(t, "interconnection-exposed.sysml", "FixtureViews::portsOnly")
	if len(rendering.Roots) != 2 {
		t.Fatalf("roots = %d, want 2: %v", len(rendering.Roots), nodeNames(rendering.Roots))
	}
	names := map[string]*Node{}
	for _, root := range rendering.Roots {
		names[root.Name] = root
	}
	for _, want := range []string{"pa", "pb"} {
		var found bool
		for name := range names {
			if strings.HasSuffix(name, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no root named for %q; roots: %v", want, nodeNames(rendering.Roots))
		}
	}
	if len(rendering.Edges) != 1 {
		t.Fatalf("edges = %v, want the one connection", rendering.Edges)
	}
	edge := rendering.Edges[0]
	var pa, pb *Node
	for _, root := range rendering.Roots {
		if strings.HasSuffix(root.Name, "pa") {
			pa = root
		}
		if strings.HasSuffix(root.Name, "pb") {
			pb = root
		}
	}
	if (edge.From != pa.ID || edge.To != pb.ID) && (edge.From != pb.ID || edge.To != pa.ID) {
		t.Errorf("edge %s -> %s does not join the exposed port roots %s, %s", edge.From, edge.To, pa.ID, pb.ID)
	}
}

// An exposed element an interconnection rendering does not draw — a package is
// a notice, a connector an edge — does not suppress what is nested in it: a
// part exposed beside the package holding it still stands as the root.
func TestExposedPackageDoesNotSuppressTheFeatureItHolds(t *testing.T) {
	rendering := render(t, "interconnection-exposed.sysml", "FixtureViews::packageIBD")
	if len(rendering.Roots) != 1 {
		t.Fatalf("roots = %d, want 1: %v", len(rendering.Roots), nodeNames(rendering.Roots))
	}
	root := rendering.Roots[0]
	if root.Kind != "part def" || !strings.HasSuffix(root.Name, "Whole") {
		t.Errorf("root = %s %s, want the part def Whole", root.Kind, root.Name)
	}
	names := nodeNames(rendering.Roots)
	for _, want := range []string{"a", "b"} {
		if !names[want] {
			t.Errorf("no nested node %q; nodes: %v", want, names)
		}
	}
	pins := pinnedPorts(rendering.Roots)
	if len(pins["pa"]) != 1 || len(pins["pb"]) != 1 {
		t.Fatalf("pins = %v, want pa and pb pinned once each", pins)
	}
	if len(rendering.Edges) != 1 {
		t.Fatalf("edges = %v, want the one connection", rendering.Edges)
	}
	edge := rendering.Edges[0]
	pa, pb := pins["pa"][0].ID, pins["pb"][0].ID
	if (edge.FromPort != pa || edge.ToPort != pb) && (edge.FromPort != pb || edge.ToPort != pa) {
		t.Errorf("edge %s -> %s does not join the pins %s, %s", edge.FromPort, edge.ToPort, pa, pb)
	}
	var noticed bool
	for _, notice := range rendering.Notices {
		if strings.Contains(notice, "has no place in an interconnection rendering") && strings.Contains(notice, "Fixture") {
			noticed = true
		}
	}
	if !noticed {
		t.Errorf("no notice for the exposed package; notices: %v", rendering.Notices)
	}
}

// The order elements are exposed in does not change what is drawn nested:
// ports exposed before the part that contains them are still drawn once.
func TestExposeOrderDoesNotDuplicateNestedFeatures(t *testing.T) {
	rendering := render(t, "interconnection-exposed.sysml", "FixtureViews::orderedIBD")
	checkSingleDraw(t, rendering)
	dot, err := rendering.DOTWith(fullNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkPortDrawnOnce(t, "DOT", dot, `xlabel="pa : P"`)
	checkPortDrawnOnce(t, "DOT", dot, `xlabel="pb : P"`)
}
