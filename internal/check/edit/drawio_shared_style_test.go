package edit

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// TestDrawioInlineImportRecoloursOnlyTheNodeOfASharedStyle recolours one node of two a view's
// Style names: the other keeps the shared colour, the recoloured one getting a Style of its own.
func TestDrawioInlineImportRecoloursOnlyTheNodeOfASharedStyle(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant {
		part tank;
		part pump;
	}
	view v : GeneralView {
		expose Plant::**;
		metadata Style about Plant::pump, Plant::tank { fill = "#00FF00"; }
	}
}
`
	m, rendering, options := drawioModel(t, model, "P::v")
	document, exported := drawioExport(t, rendering, options)
	named := func(fqn string) func(*view.DrawioCell) bool {
		return func(cell *view.DrawioCell) bool { return cell.FQN == fqn }
	}
	pump := drawioFirst(exported, named("P::Plant::pump"))
	if pump == nil {
		t.Fatal("the export draws no pump")
	}
	fill := regexp.MustCompile(`fillColor=[^;"]*;?`)
	edited := drawioMutate(t, document, pump.ID, func(cell string) string { return fill.ReplaceAllString(cell, "fillColor=#FFCC00;") })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, true))
	if err != nil {
		t.Fatalf("apply %+v: %v", imp.Edits, err)
	}
	content := string(res.Content)
	if !strings.Contains(content, `metadata Style about Plant::tank { fill = "#00FF00"; }`) {
		t.Errorf("the tank does not keep the shared Style to itself:\n%s", content)
	}
	_, redrawn, reoptions := drawioModel(t, content, "P::v")
	_, re := drawioExport(t, redrawn, reoptions)
	for fqn, want := range map[string]string{"P::Plant::pump": "#FFCC00", "P::Plant::tank": "#00FF00"} {
		if cell := drawioFirst(re, named(fqn)); cell == nil || !strings.EqualFold(cell.Style["fillColor"], want) {
			t.Errorf("%s re-exported as %+v, want it filled %s:\n%s", fqn, cell, want, content)
		}
	}
}
