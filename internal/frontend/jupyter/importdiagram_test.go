package jupyter

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const plantNotebook = `package Plant {
	part def Pump;
	part def Tank;
	part def Loop {
		part pump : Pump;
		part tank : Tank;
		connection supply connect pump to tank;
	}
}
package PlantViews {
	private import Views::*;
	private import StandardViewDefinitions::*;

	view loopView : InterconnectionView {
		expose Plant::Loop;
	}
}`

// A cell imports the draw.io file an earlier cell rendered once a cell of it
// was dragged: a dry run plans, the import places, and the next render agrees.
func TestACellImportsAnEditedDrawioFile(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, plantNotebook)
	rendered := mustRun(t, e, "%render PlantViews::loopView drawio")
	if len(rendered.displays) != 1 {
		t.Fatalf("%%render produced %d displays, want 1", len(rendered.displays))
	}
	drawn, _ := rendered.displays[0][mimeText].(string)
	cell := regexp.MustCompile(`(?s)(<object id="[^"]*" [^>]*fqn="Plant::Loop::tank"[^>]*>.*?<mxGeometry x="[^"]*" y=")([^"]*)(")`)
	m := cell.FindStringSubmatch(drawn)
	if m == nil {
		t.Fatalf("no cell of Plant::Loop::tank in the export:\n%s", drawn)
	}
	y, _ := strconv.ParseFloat(m[2], 64)
	path := filepath.Join(t.TempDir(), "loop.drawio")
	moved := cell.ReplaceAllString(drawn, "${1}"+strconv.FormatFloat(y+70, 'f', -1, 64)+"${3}")
	if err := os.WriteFile(path, []byte(moved), 0o600); err != nil {
		t.Fatal(err)
	}

	if out := mustRun(t, e, "%import-diagram "+path+" dry-run").text(); !strings.Contains(out, "would import") || !strings.Contains(out, "Plant::Loop::tank") {
		t.Errorf("dry run:\n%s", out)
	}
	if out := mustRun(t, e, "%import-diagram "+path).text(); !strings.Contains(out, "✓ imported") {
		t.Errorf("import:\n%s", out)
	}
	again, _ := mustRun(t, e, "%render PlantViews::loopView drawio").displays[0][mimeText].(string)
	if after := cell.FindStringSubmatch(again); after == nil || after[2] != strconv.FormatFloat(y+70, 'f', -1, 64) {
		t.Errorf("the tank is not where the file put it:\n%s", again)
	}

	if failure := mustFail(t, e, "%import-diagram "+filepath.Join(t.TempDir(), "missing.drawio")); !strings.Contains(failure.Value, "missing.drawio") {
		t.Errorf("a missing file: %q", failure.Value)
	}
}
