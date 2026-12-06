package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// drawioReexport applies an authoring import of the view and exports the view again.
func drawioReexport(t *testing.T, m Model, importer *view.DrawioImporter, viewName, edited string) (*view.DrawioImport, string, *view.DrawioFile) {
	t.Helper()
	_, imp := drawioAuthor(t, importer, viewName, edited)
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("apply: %v (notices %q)", err, imp.Notices)
	}
	content := string(res.Content)
	_, redrawn, reoptions := drawioModel(t, content, viewName)
	_, re := drawioExport(t, redrawn, reoptions)
	return imp, content, re
}

func drawioCentreOf(c *view.DrawioCell) view.Point {
	return view.Point{X: c.Geometry.X + c.Geometry.Width/2, Y: c.Geometry.Y + c.Geometry.Height/2}
}

// A general view draws a named transition as it draws `go`: a node of its own, here where the line ran.
func TestDrawioImportRedrawsANamedTransitionItAuthors(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	mode := drawioCellOf(t, exported, "state def", "Demo::Vehicle::Mode")
	on := drawioCellOf(t, exported, "state", "Demo::Vehicle::Mode::on")
	edited := drawioDraw(document, drawioShapeCell("u1", "state idle", mode.ID), drawioLineCell("u2", "t1", on.ID, "u1"))
	imp, content, re := drawioReexport(t, m, drawioImporter(t, rendering, options), "Demo::vehicleView", edited)
	if !strings.Contains(content, "transition t1 first on then idle;") {
		t.Fatalf("the transition is not authored (notices %q):\n%s", imp.Notices, content)
	}
	if len(imp.Notices) != 0 {
		t.Errorf("notices %q, want none: everything drawn is authored and placed", imp.Notices)
	}
	if drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::Vehicle::Mode::go" }) == nil {
		t.Fatalf("the view does not draw the transition it had as a node:\n%s", content)
	}
	node := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::Vehicle::Mode::t1" })
	idle := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::Vehicle::Mode::idle" })
	reOn := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::Vehicle::Mode::on" })
	if node == nil || idle == nil || reOn == nil {
		t.Fatalf("transition t1 and its states are not all redrawn as nodes (t1 %v, idle %v, on %v):\n%s", node, idle, reOn, content)
	}
	from, to := drawioCentreOf(reOn), drawioCentreOf(idle)
	middle := view.Point{X: (from.X + to.X) / 2, Y: (from.Y + to.Y) / 2}
	if at := (view.Point{X: node.Geometry.X, Y: node.Geometry.Y}); at != middle {
		t.Errorf("transition t1 is redrawn at %+v, want the middle %+v of the line drawn from on to idle", at, middle)
	}
}

// A state transition view draws a transition as a line: the authored one is the line the file drew, and nothing places it.
func TestDrawioImportRedrawsANamedTransitionAsTheLineOfAStateView(t *testing.T) {
	const source = `package Demo {
	state def Mode {
		state off;
		state on;
		transition go first off then on;
	}
	view modes : StandardViewDefinitions::StateTransitionView {
		expose Mode::**;
	}
}
`
	m, rendering, options := drawioModel(t, source, "Demo::modes")
	document, exported := drawioExport(t, rendering, options)
	on := drawioFirst(exported, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::Mode::on" })
	if on == nil {
		t.Fatalf("the view draws no state on:\n%s", document)
	}
	idleCell := strings.Replace(drawioShapeCell("u1", "state idle", on.Parent), `x="400" y="90"`, `x="520" y="310"`, 1)
	edited := drawioDraw(document, idleCell, drawioLineCell("u2", "t1", on.ID, "u1"))
	imp, content, re := drawioReexport(t, m, drawioImporter(t, rendering, options), "Demo::modes", edited)
	if !strings.Contains(content, "transition t1 first on then idle;") {
		t.Fatalf("the transition is not authored (notices %q):\n%s", imp.Notices, content)
	}
	if len(imp.Notices) != 0 || strings.Contains(content, "about t1") {
		t.Errorf("notices %q, want none and no Layout about the line:\n%s", imp.Notices, content)
	}
	reOn := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::Mode::on" })
	idle := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::Mode::idle" })
	if reOn == nil || idle == nil {
		t.Fatalf("the states are not redrawn (on %v, idle %v):\n%s", reOn, idle, content)
	}
	frame := drawioFirst(exported, func(c *view.DrawioCell) bool { return c.ID == on.Parent })
	if at := (view.DrawioBox{X: frame.Geometry.X + 520, Y: frame.Geometry.Y + 310, Width: 80, Height: 40}); idle.Geometry != at {
		t.Errorf("idle is redrawn at %+v, want %+v, where the file drew it", idle.Geometry, at)
	}
	for _, name := range []string{"go", "t1"} {
		fqn := "Demo::Mode::" + name
		line := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Edge && c.FQN == fqn })
		if line == nil {
			t.Errorf("transition %s is not redrawn as a line:\n%s", name, content)
		} else if name == "t1" && (line.Source != reOn.ID || line.Target != idle.ID) {
			t.Errorf("transition t1 is redrawn from %s to %s, want from on %s to idle %s", line.Source, line.Target, reOn.ID, idle.ID)
		}
	}
	if drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::Mode::t1" }) != nil {
		t.Errorf("the state view draws transition t1 as a node as well")
	}
}

// A draw.io group declares nothing: each part in it is declared in the vehicle and placed where the file drew it.
func TestDrawioImportPlacesPartsDrawnInAGroup(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	vehicle := drawioCellOf(t, exported, "part def", "Demo::Vehicle")
	group := `<mxCell id="g1" value="" style="group" vertex="1" connectable="0" parent="` + vehicle.ID + `"><mxGeometry x="300" y="60" width="200" height="120" as="geometry"/></mxCell>`
	boxA := strings.Replace(drawioShapeCell("u1", "part boxA", "g1"), `x="400" y="90"`, `x="10" y="20"`, 1)
	boxB := strings.Replace(drawioShapeCell("u2", "part boxB", "g1"), `x="400" y="90"`, `x="110" y="70"`, 1)
	edited := drawioDraw(document, group, boxA, boxB)
	imp, content, re := drawioReexport(t, m, drawioImporter(t, rendering, options), "Demo::vehicleView", edited)
	if len(imp.Notices) != 0 {
		t.Errorf("notices %q, want none", imp.Notices)
	}
	reVehicle := drawioCellOf(t, re, "part def", "Demo::Vehicle")
	// Each part's own place on the page: the vehicle's corner, the group's offset in it, the part's offset in the group.
	for name, in := range map[string]view.Point{"boxA": {X: 300 + 10, Y: 60 + 20}, "boxB": {X: 300 + 110, Y: 60 + 70}} {
		fqn := "Demo::Vehicle::" + name
		at := view.DrawioBox{X: vehicle.Geometry.X + in.X, Y: vehicle.Geometry.Y + in.Y, Width: 80, Height: 40}
		redrawn := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == fqn })
		if redrawn == nil {
			t.Errorf("%s is not redrawn as a shape (notices %q):\n%s", fqn, imp.Notices, content)
		} else if redrawn.Parent != reVehicle.ID || redrawn.Geometry != at {
			t.Errorf("%s is redrawn at %+v in %s, want %+v in the vehicle %s, where the file drew it", fqn, redrawn.Geometry, redrawn.Parent, at, reVehicle.ID)
		}
	}
}

// A line the view draws as a line places nothing, so a view laid out automatically stays so: both machines are drawn again.
func TestDrawioImportPinsNothingForALineBesideAnotherStateMachine(t *testing.T) {
	const source = `package Demo {
	state def M {
		state off;
		state on;
		transition go first off then on;
	}
	state def N {
		state a;
		state b;
	}
	view modes : StandardViewDefinitions::StateTransitionView {
		expose M::**;
		expose N::**;
	}
}
`
	m, rendering, options := drawioModel(t, source, "Demo::modes")
	document, exported := drawioExport(t, rendering, options)
	on := drawioFirst(exported, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::M::on" })
	off := drawioFirst(exported, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::M::off" })
	edited := drawioDraw(document, drawioLineCell("u2", "t1", on.ID, off.ID))
	imp, content, re := drawioReexport(t, m, drawioImporter(t, rendering, options), "Demo::modes", edited)
	if !strings.Contains(content, "transition t1 first on then off;") || strings.Contains(content, "DiagramLayout") || len(imp.Notices) != 0 {
		t.Fatalf("want the transition authored and nothing placed (notices %q):\n%s", imp.Notices, content)
	}
	for _, fqn := range []string{"Demo::M", "Demo::M::on", "Demo::M::off", "Demo::N", "Demo::N::a", "Demo::N::b"} {
		if drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == fqn }) == nil {
			t.Errorf("%s is not drawn again:\n%s", fqn, content)
		}
	}
	if drawioFirst(re, func(c *view.DrawioCell) bool { return c.Edge && c.FQN == "Demo::M::t1" }) == nil {
		t.Errorf("transition t1 is not drawn again as a line:\n%s", content)
	}
}
