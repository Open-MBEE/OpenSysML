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
	start := strings.Index(content, "view n : GeneralView {")
	if start < 0 {
		return "", "", false
	}
	end := strings.Index(content[start:], "\n\t\t}")
	if end < 0 {
		return "", "", false
	}
	return content[start : start+end], content[:start] + content[start+end:], true
}
