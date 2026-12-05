package edit

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// TestDrawioInlineImportRewritesTheLayoutTheViewStates moves a node the view's body states a Layout
// about and imports inline: the view draws its own Layout, so that one takes the place.
func TestDrawioInlineImportRewritesTheLayoutTheViewStates(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant {
		part tank { part valve; }
		part pump { part rotor; }
	}
	view v : GeneralView {
		expose Plant::**;
		metadata Layout about Plant::pumpLAYOUT
	}
}
`
	// edits counts the pump with every node the file shows, the rotor a root beside its folded pump,
	// which the move places in a view placing nothing yet.
	for _, c := range []struct {
		name, layout, want string
		edits              int
	}{
		{"folding only", ` { collapsed = true; }`, `about Plant::pump { collapsed = true; x = `, 5},
		{"placing", ` { x = 400; y = 300; }`, `about Plant::pump { x = 440; y = 300; }`, 1},
		{"binding nothing", `;`, `about Plant::pump { x = `, 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, rendering, options := drawioModel(t, strings.Replace(model, "LAYOUT", c.layout, 1), "P::v")
			document, exported := drawioExport(t, rendering, options)
			pump := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" })
			if pump == nil {
				t.Fatal("the export draws no pump")
			}
			edited := drawioMutate(t, document, pump.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
			editedFile, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
			res, err := Apply(m, DrawioOperations(imp, true))
			if err != nil {
				t.Fatalf("apply %+v: %v", imp.Edits, err)
			}
			content := string(res.Content)
			if !strings.Contains(content, c.want) || strings.Count(content, "about Plant::pump") != 1 {
				t.Errorf("the view's Layout about the pump was not the one rewritten:\n%s", content)
			}
			if strings.Contains(content, "part pump { part rotor;\n") {
				t.Errorf("an inline Layout the view never draws was written on the pump:\n%s", content)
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
				if e.FQN != "P::Plant::pump" && strings.Contains(content, "about "+e.FQN) {
					t.Errorf("%s, which the view states nothing about, was not placed inline:\n%s", e.FQN, content)
				}
			}
			if len(imp.Edits) != c.edits {
				t.Errorf("edits %+v, want %d", imp.Edits, c.edits)
			}
		})
	}
}

// TestDrawioInlineImportRewritesTheLayoutOfTheNestedViewThatDrew moves a node a nested view draws
// by its own Layout: that one takes the place, not the Layout the outer view states about the node.
func TestDrawioInlineImportRewritesTheLayoutOfTheNestedViewThatDrew(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant {
		part tank { part valve; }
		part pump { part rotor; }
	}
	view v : GeneralView {
		view n : GeneralView {
			expose Plant::**;
			metadata Layout about Plant::pump { x = 200; y = 100; }
		}
		metadata Layout about Plant::pump { x = 400; y = 300; }
	}
}
`
	m, rendering, options := drawioModel(t, model, "P::v")
	document, exported := drawioExport(t, rendering, options)
	pump := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" })
	if pump == nil {
		t.Fatal("the export draws no pump")
	}
	edited := drawioMutate(t, document, pump.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, true))
	if err != nil {
		t.Fatalf("apply %+v: %v", imp.Edits, err)
	}
	content := string(res.Content)
	for _, want := range []string{`about Plant::pump { x = 240; y = 100; }`, `about Plant::pump { x = 400; y = 300; }`} {
		if !strings.Contains(content, want) {
			t.Errorf("no %q, the nested view's Layout being the one to rewrite:\n%s", want, content)
		}
	}
	_, redrawn, reoptions := drawioModel(t, content, "P::v")
	_, re := drawioExport(t, redrawn, reoptions)
	if again := drawioFirst(re, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" }); again == nil || again.Geometry.X != pump.Geometry.X+40 {
		t.Errorf("the pump was at x = %v and moved by 40, re-exported as %+v", pump.Geometry.X, again)
	}
}

// TestDrawioInlineImportRewritesWhatTheOuterViewDrawsAmongNestedNodes edits what the imported view
// draws itself beside the nodes of a nested view: the annotation its own body states is rewritten.
func TestDrawioInlineImportRewritesWhatTheOuterViewDrawsAmongNestedNodes(t *testing.T) {
	const head = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant {
		part tank;
		part pump;
		connection link connect tank to pump;
	}
	part def Site;
`
	for _, c := range []struct {
		name, views, want string
		// edit picks the cell to edit in the exported document and returns the edited document.
		edit func(t *testing.T, document string, exported *view.DrawioFile) string
	}{
		{"an edge it exposes between nested nodes", `	view v : GeneralView {
		expose Plant::link;
		view n : GeneralView {
			expose Plant::tank;
			expose Plant::pump;
			metadata Layout about Plant::tank { x = 50; y = 100; }
			metadata Layout about Plant::pump { x = 300; y = 100; }
			metadata Route about Plant::link { points = (200, 300); }
		}
		metadata Route about Plant::link { points = (200, 200); }
	}
}
`, "\t\tmetadata Route about Plant::link { points = (150, 80); }", func(t *testing.T, document string, exported *view.DrawioFile) string {
			link := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.Edge && cell.FQN == "P::Plant::link" })
			if link == nil {
				t.Fatal("the export draws no link")
			}
			return drawioMutate(t, document, link.ID, drawioRerouteThrough(`<mxPoint x="150" y="80"/>`))
		}},
		{"a node the file gives a nested node's id", `	view v : GeneralView {
		expose Site;
		view n : GeneralView {
			expose Plant::pump;
			metadata Layout about Plant::pump { x = 300; y = 100; }
			metadata Layout about Site { x = 10; y = 10; }
		}
		metadata Layout about Site { x = 50; y = 100; }
	}
}
`, "\t\tmetadata Layout about Site { x = 90; y = 100; }", func(t *testing.T, document string, exported *view.DrawioFile) string {
			site := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Site" })
			pump := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" })
			if site == nil || pump == nil {
				t.Fatal("the export draws no site or no pump")
			}
			siteID, pumpID := `"`+site.ID+`"`, `"`+pump.ID+`"`
			swapped := strings.NewReplacer(siteID, pumpID, pumpID, siteID).Replace(document)
			return drawioMutate(t, swapped, pump.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			model := head + c.views
			m, rendering, options := drawioModel(t, model, "P::v")
			document, exported := drawioExport(t, rendering, options)
			_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, c.edit(t, document, exported))
			res, err := Apply(m, DrawioOperations(imp, true))
			if err != nil {
				t.Fatalf("apply %+v: %v", imp.Edits, err)
			}
			content := string(res.Content)
			if !strings.Contains(content, c.want) || strings.Count(content, "metadata") != strings.Count(model, "metadata") {
				t.Errorf("no %q, the outer view's annotation being the one to rewrite:\n%s", c.want, content)
			}
		})
	}
}

// TestDrawioInlineImportPinsADroppedNestedNodeInline moves a node of a nested view in a file that
// dropped its child: the child is pinned as the nested view drew it, not through the outer view's Layout.
func TestDrawioInlineImportPinsADroppedNestedNodeInline(t *testing.T) {
	const outer = "\t\tmetadata Layout about Plant::pump::rotor { x = 400; y = 300; }\n"
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant {
		part pump { part rotor; }
	}
	part def Site;
	view v : GeneralView {
		expose Site;
		view n : GeneralView {
			expose Plant::**;
		}
` + outer + `	}
}
`
	for _, c := range []struct {
		name string
		// reused gives the dropped cell's id to a node the outer view draws.
		reused bool
	}{{"its id gone from the file", false}, {"its id on a node the outer view draws", true}} {
		t.Run(c.name, func(t *testing.T) {
			m, rendering, options := drawioModel(t, model, "P::v")
			document, exported := drawioExport(t, rendering, options)
			pump := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" })
			rotor := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump::rotor" })
			site := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Site" })
			if pump == nil || rotor == nil || site == nil {
				t.Fatal("the export draws no pump, no rotor or no site")
			}
			dropped := regexp.MustCompile(`(?s)<object id="` + regexp.QuoteMeta(rotor.ID) + `".*?</object>\s*`)
			if !dropped.MatchString(document) {
				t.Fatalf("no cell %s to drop", rotor.ID)
			}
			document = dropped.ReplaceAllString(document, "")
			if c.reused {
				document = strings.ReplaceAll(document, `"`+site.ID+`"`, `"`+rotor.ID+`"`)
			}
			edited := drawioMutate(t, document, pump.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
			_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
			res, err := Apply(m, DrawioOperations(imp, true))
			if err != nil {
				t.Fatalf("apply %+v: %v", imp.Edits, err)
			}
			content := string(res.Content)
			if !strings.Contains(content, outer) || !strings.Contains(content, "part rotor {\n\t\t\t@DiagramLayout::Layout") {
				t.Errorf("the rotor was not pinned inline, the outer view's Layout left as written:\n%s", content)
			}
		})
	}
}

// TestDrawioInlineImportStatesAnInheritedMemberInTheView moves a member an owner inherits, placed
// by the Layout the view states through its declaring owner: the view states the inheritor's own.
func TestDrawioInlineImportStatesAnInheritedMemberInTheView(t *testing.T) {
	const declared = "\t\tmetadata Layout about Tank::valve { x = 400; y = 300; collapsed = true; }\n"
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Tank { part valve; }
	part def Plant { part tank : Tank; }
	view v : GeneralView {
		expose Plant::**;
` + declared + `		metadata Layout about Plant { x = 40; y = 30; }
		metadata Layout about Plant::tank { x = 200; y = 30; }
	}
}
`
	m, rendering, options := drawioModel(t, model, "P::v")
	document, exported := drawioExport(t, rendering, options)
	inherited := func(cell *view.DrawioCell) bool { return cell.FQN == "P::Tank::valve" }
	valve := drawioFirst(exported, inherited)
	if valve == nil {
		t.Fatal("the export draws no inherited valve")
	}
	edited := drawioMutate(t, document, valve.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	editedFile, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, true))
	if err != nil {
		t.Fatalf("apply %+v: %v", imp.Edits, err)
	}
	content := string(res.Content)
	if !strings.Contains(content, declared) ||
		!strings.Contains(content, "about P::Plant::tank::valve { x = 440; y = 300; collapsed = true; }") {
		t.Fatalf("the view does not state the valve's place as the tank has it, the declaring owner's left as written:\n%s", content)
	}
	_, redrawn, reoptions := drawioModel(t, content, "P::v")
	_, re := drawioExport(t, redrawn, reoptions)
	was, again := editedFile.Cell(valve.ID), drawioFirst(re, inherited)
	if again == nil || again.Geometry.X != was.Geometry.X || again.Geometry.Y != was.Geometry.Y || !again.Collapsed {
		t.Errorf("the valve was folded at %+v, re-exported as %+v", was.Geometry, again)
	}
}
