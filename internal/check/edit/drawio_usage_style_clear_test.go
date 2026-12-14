package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

const singleUsageStyled = `package SingleUsage {
 private import StandardViewDefinitions::*;
 private import DiagramLayout::*;
 part def S { part valve { @Style { fill = "#B3D9FF"; line = "#236FA1"; } } }
 part a : S%s
 view v : InterconnectionView { expose a::**; }
}
`

// TestDrawioInlineImportClearsColoursOfOneUsagesMember clears, in the drawing of the one usage a view
// exposes, the colours of a member the usage inherits: the Style the declaration carries is every
// usage's and stays, and the usage's body states an empty one of its own, written or emptied there.
func TestDrawioInlineImportClearsColoursOfOneUsagesMember(t *testing.T) {
	uncolour := func(cell string) string {
		for _, c := range []string{"fillColor=#B3D9FF;", "strokeColor=#236FA1;", "fillColor=#00FF00;", "strokeColor=#FF0000;"} {
			cell = strings.ReplaceAll(cell, c, "")
		}
		return cell
	}
	for name, body := range map[string]string{
		"declared": ";",
		"own":      " { metadata Style about valve { fill = \"#00FF00\"; line = \"#FF0000\"; } }",
	} {
		t.Run(name, func(t *testing.T) {
			m, rendering, options := drawioModel(t, strings.Replace(singleUsageStyled, "%s", body, 1), "SingleUsage::v")
			res, err := drawioChange(t, m, rendering, options, drawioCells{"SingleUsage::S::valve", func(int) bool { return true }}, true, uncolour)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(res.Content), `part valve { @Style { fill = "#B3D9FF"; line = "#236FA1"; } }`) {
				t.Errorf("the declaration's Style is gone:\n%s", res.Content)
			}
			_, redrawn, reoptions := drawioModel(t, string(res.Content), "SingleUsage::v")
			_, file := drawioExport(t, redrawn, reoptions)
			cell := drawioFirst(file, func(c *view.DrawioCell) bool { return c.FQN == "SingleUsage::S::valve" })
			if !strings.Contains(string(res.Content), "Style about valve { }") {
				t.Errorf("the body of a states no empty Style about its valve:\n%s", res.Content)
			}
			if cell == nil || cell.Style["fillColor"] != "" || cell.Style["strokeColor"] != "" {
				t.Errorf("the valve is still coloured after the import: %+v", cell)
			}
		})
	}
}
