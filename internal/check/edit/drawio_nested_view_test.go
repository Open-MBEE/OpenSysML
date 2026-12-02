package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// TestDrawioImportWritesTheLayoutOfTheNestedViewThatDrew moves a node a nested view draws and imports
// into the views' bodies: the nested view reads its own body, so the Layout is written there.
func TestDrawioImportWritesTheLayoutOfTheNestedViewThatDrew(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant {
		part tank { part valve; }
		part pump { part rotor; }
	}
	part def Site;
	view v : GeneralView {
		expose Site;
		view n : GeneralView {
			expose Plant::**;NESTED
		}OUTER
	}
}
`
	const nested, outer = "\n\t\t\tmetadata Layout about Plant::pump { x = 200; y = 100; }", "\n\t\tmetadata Layout about Plant::pump { x = 400; y = 300; }"
	for _, c := range []struct {
		name, nested, outer string
	}{
		{"both views stating one", nested, outer},
		{"the nested view stating one", nested, ""},
		{"the outer view stating one", "", outer},
		{"neither view stating one", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			source := strings.NewReplacer("NESTED", c.nested, "OUTER", c.outer).Replace(model)
			m, rendering, options := drawioModel(t, source, "P::v")
			document, exported := drawioExport(t, rendering, options)
			pump := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" })
			if pump == nil {
				t.Fatal("the export draws no pump")
			}
			edited := drawioMutate(t, document, pump.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
			editedFile, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
			res, err := Apply(m, DrawioOperations(imp, false))
			if err != nil {
				t.Fatalf("apply %+v: %v", imp.Edits, err)
			}
			content := string(res.Content)
			inner, rest, ok := nestedViewBody(content)
			if !ok {
				t.Fatalf("no nested view in:\n%s", content)
			}
			if strings.Count(inner, "Plant::pump {") != 1 {
				t.Errorf("the nested view's body does not state the pump's one Layout:\n%s", content)
			}
			if c.outer != "" && !strings.Contains(rest, strings.TrimSpace(c.outer)) {
				t.Errorf("the outer view's Layout about the pump, which the nested view does not read, was rewritten:\n%s", content)
			}
			if rest = strings.Replace(rest, c.outer, "", 1); strings.Contains(rest, "Plant::") {
				t.Errorf("a Layout the nested view does not read was written outside its body:\n%s", content)
			}
			_, redrawn, reoptions := drawioModel(t, content, "P::v")
			_, re := drawioExport(t, redrawn, reoptions)
			for _, e := range imp.Edits {
				was := editedFile.Cell(e.Cell)
				again := drawioFirst(re, func(cell *view.DrawioCell) bool { return cell.FQN == was.FQN })
				if again == nil {
					t.Errorf("%s is left undrawn", was.FQN)
				} else if again.Geometry.X != was.Geometry.X || again.Geometry.Y != was.Geometry.Y {
					t.Errorf("%s was at %+v, re-exported at %+v", was.FQN, was.Geometry, again.Geometry)
				}
			}
		})
	}
}

// TestDrawioImportWritesWhatTheOuterViewDrawsInItsOwnBody moves a node the imported view draws
// itself beside a nested view's nodes: its Layout stays in the imported view's body.
func TestDrawioImportWritesWhatTheOuterViewDrawsInItsOwnBody(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant {
		part pump;
	}
	part def Site;
	view v : GeneralView {
		expose Site;
		view n : GeneralView {
			expose Plant::pump;
			metadata Layout about Plant::pump { x = 300; y = 100; }
		}
		metadata Layout about Site { x = 50; y = 100; }
	}
}
`
	m, rendering, options := drawioModel(t, model, "P::v")
	document, exported := drawioExport(t, rendering, options)
	site := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Site" })
	if site == nil {
		t.Fatal("the export draws no site")
	}
	edited := drawioMutate(t, document, site.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, false))
	if err != nil {
		t.Fatalf("apply %+v: %v", imp.Edits, err)
	}
	content := string(res.Content)
	inner, rest, ok := nestedViewBody(content)
	if !ok {
		t.Fatalf("no nested view in:\n%s", content)
	}
	if strings.Contains(inner, "about Site") || !strings.Contains(rest, "metadata Layout about Site { x = 90; y = 100; }") {
		t.Errorf("the outer view's Layout about the site was not the one rewritten:\n%s", content)
	}
}

// nestedViewBody splits content into the body of its `view n` and all the rest of it.
func nestedViewBody(content string) (inner, rest string, ok bool) {
	start := strings.Index(content, "view n : ")
	if start < 0 {
		return "", "", false
	}
	end := strings.Index(content[start:], "\n\t\t}")
	if end < 0 {
		return "", "", false
	}
	return content[start : start+end], content[:start] + content[start+end:], true
}

// An association line reads the Route of the view that exposes its connection def, so a
// reroute of one the outer view exposes between nodes a nested view drew is the outer view's.
func TestDrawioImportWritesTheRouteOfTheViewThatDrewTheAssociation(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Tank;
	part def Pump;
	connection def Link { end part t : Tank; end part p : Pump; }
	view v : GeneralView {
		expose Link;
		view n : GeneralView {
			expose Tank;
			expose Pump;
			metadata Layout about Tank { x = 50; y = 100; }
			metadata Layout about Pump { x = 300; y = 100; }
		}
	}
}
`
	m, rendering, options := drawioModel(t, model, "P::v")
	document, exported := drawioExport(t, rendering, options)
	link := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.Edge && cell.FQN == "P::Link" })
	if link == nil {
		t.Fatal("the export draws no line for P::Link")
	}
	edited := drawioMutate(t, document, link.ID, drawioRerouteThrough(`<mxPoint x="150" y="80"/>`))
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, false))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := string(res.Content)
	nested, outer, ok := nestedViewBody(got)
	if !ok {
		t.Fatalf("no nested view in:\n%s", got)
	}
	if strings.Contains(nested, "Route") {
		t.Errorf("the nested view's body states a Route its rendering never reads:\n%s", got)
	}
	if !strings.Contains(outer, "Route about") {
		t.Fatalf("the outer view's body states no Route:\n%s", got)
	}
	_, redrawn, _ := drawioModel(t, got, "P::v")
	for _, e := range redrawn.Edges {
		if e.Kind == view.EdgeAssociation && len(e.Route) == 1 && e.Route[0].X == 150 && e.Route[0].Y == 80 {
			return
		}
	}
	t.Errorf("the redrawn association does not follow the imported route:\n%s", got)
}

// A nested view is drawn in the kind of the view it is nested in, so a node a nested table
// view drew in a diagram is placed in the nested view's body though its own rendering has none.
func TestDrawioImportPlacesTheNodeOfANestedViewOfAnotherKind(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant { part pump; part tank; }
	view v : GeneralView {
		view n : GridView {
			expose Plant::*;
		}
	}
}
`
	m, rendering, options := drawioModel(t, model, "P::v")
	document, exported := drawioExport(t, rendering, options)
	pump := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" })
	if pump == nil {
		t.Fatal("the export draws no node for P::Plant::pump")
	}
	edited := drawioMutate(t, document, pump.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, false))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := string(res.Content)
	if nested, _, _ := nestedViewBody(got); !strings.Contains(nested, "Plant::pump {") {
		t.Fatalf("the nested view's body states no Layout about the pump:\n%s", got)
	}
	_, redrawn, _ := drawioModel(t, got, "P::v")
	_, again := drawioExport(t, redrawn, options)
	moved := drawioFirst(again, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" })
	if moved == nil || moved.Geometry.X != pump.Geometry.X+40 {
		t.Errorf("the redrawn pump is not where the import put it: %+v, exported at x=%v\n%s", moved, pump.Geometry.X, got)
	}
}

// TestDrawioImportPlacesTheInheritedNodeOfANestedViewOfAnotherKind moves a member a usage
// inherits, drawn for a table view nested in a diagram: the table's body takes its Layout.
func TestDrawioImportPlacesTheInheritedNodeOfANestedViewOfAnotherKind(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Tank { part valve; }
	part def Plant { part tank : Tank; }
	view v : GeneralView {
		view n : GridView {
			expose Plant::**;
		}
	}
}
`
	m, rendering, options := drawioModel(t, model, "P::v")
	document, exported := drawioExport(t, rendering, options)
	inherited := func(cell *view.DrawioCell) bool { return cell.FQN == "P::Tank::valve" }
	valve := drawioFirst(exported, inherited)
	if valve == nil {
		t.Fatal("the export draws no node for the valve the tank inherits")
	}
	edited := drawioMutate(t, document, valve.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, false))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := string(res.Content)
	if nested, _, _ := nestedViewBody(got); !strings.Contains(nested, "Plant::tank::valve {") {
		t.Fatalf("the nested view's body states no Layout about the inherited valve:\n%s", got)
	}
	_, redrawn, _ := drawioModel(t, got, "P::v")
	_, again := drawioExport(t, redrawn, options)
	if moved := drawioFirst(again, inherited); moved == nil || moved.Geometry.X != valve.Geometry.X+40 {
		t.Errorf("the redrawn valve is not where the import put it: %+v, exported at x=%v\n%s", moved, valve.Geometry.X, got)
	}
}
