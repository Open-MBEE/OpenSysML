package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// drawioReexport applies an authoring import of the vehicle view and exports the view again.
func drawioReexport(t *testing.T, m Model, importer *view.DrawioImporter, edited string) (*view.DrawioFile, *view.DrawioImport, string, *view.DrawioFile) {
	t.Helper()
	file, imp := drawioAuthor(t, importer, "Demo::vehicleView", edited)
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("apply: %v (notices %q)", err, imp.Notices)
	}
	content := string(res.Content)
	_, redrawn, reoptions := drawioModel(t, content, "Demo::vehicleView")
	_, re := drawioExport(t, redrawn, reoptions)
	return file, imp, content, re
}

func TestDrawioImportRedrawsANamedTransitionItAuthors(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	mode := drawioCellOf(t, exported, "state def", "Demo::Vehicle::Mode")
	on := drawioCellOf(t, exported, "state", "Demo::Vehicle::Mode::on")
	edited := drawioDraw(document, drawioShapeCell("u1", "state idle", mode.ID), drawioLineCell("u2", "t1", on.ID, "u1"))
	_, imp, content, re := drawioReexport(t, m, drawioImporter(t, rendering, options), edited)
	if !strings.Contains(content, "transition t1 first on then idle;") {
		t.Fatalf("the transition is not authored (notices %q):\n%s", imp.Notices, content)
	}
	// The view draws a named transition as it draws `go`: a node of its own, joined to its states.
	for _, name := range []string{"go", "t1"} {
		node := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "Demo::Vehicle::Mode::"+name })
		if node == nil {
			t.Errorf("transition %s is not redrawn as a node:\n%s", name, content)
		}
	}
}

func TestDrawioImportPlacesPartsDrawnInAGroup(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	vehicle := drawioCellOf(t, exported, "part def", "Demo::Vehicle")
	group := `<mxCell id="g1" value="" style="group" vertex="1" connectable="0" parent="` + vehicle.ID + `"><mxGeometry x="300" y="60" width="200" height="120" as="geometry"/></mxCell>`
	boxA := strings.Replace(drawioShapeCell("u1", "part boxA", "g1"), `x="400" y="90"`, `x="10" y="20"`, 1)
	boxB := strings.Replace(drawioShapeCell("u2", "part boxB", "g1"), `x="400" y="90"`, `x="110" y="70"`, 1)
	edited := drawioDraw(document, group, boxA, boxB)
	_, imp, content, re := drawioReexport(t, m, drawioImporter(t, rendering, options), edited)
	for name, at := range map[string]view.DrawioBox{"boxA": {X: 360, Y: 130, Width: 80, Height: 40}, "boxB": {X: 460, Y: 180, Width: 80, Height: 40}} {
		fqn := "Demo::Vehicle::" + name
		redrawn := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == fqn })
		if redrawn == nil {
			t.Errorf("%s is not redrawn as a shape (notices %q):\n%s", fqn, imp.Notices, content)
		} else if redrawn.Parent != drawioCellOf(t, re, "part def", "Demo::Vehicle").ID || redrawn.Geometry != at {
			t.Errorf("%s is redrawn at %+v in %s, want %+v in the vehicle, where the group drew it", fqn, redrawn.Geometry, redrawn.Parent, at)
		}
	}
}
