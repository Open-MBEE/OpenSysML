package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

func TestDrawioImportReadsARenamedEmptyPageByItsNameByDefault(t *testing.T) {
	const source = `package Demo {
	part def Wheel;
	part def Vehicle;
	view wheelView {
		expose Wheel;
	}
	view vehicleView {
		expose Vehicle;
	}
}
`
	_, rendering, options := drawioModel(t, source, "Demo::wheelView")
	document, exported := drawioExport(t, rendering, options)
	emptied := drawioDelete(t, document, exported, drawioCellOf(t, exported, "part def", "Demo::Wheel").ID)
	renamed := strings.ReplaceAll(emptied, `name="Demo::wheelView"`, `name="Demo::vehicleView"`)
	// The layout-only import reads the page as it did before the root cell recorded a view: by its name.
	for _, selector := range []string{"Demo::vehicleView", ""} {
		file, err := view.ReadDrawio([]byte(renamed), selector)
		if err != nil || file.View != "Demo::vehicleView" {
			t.Errorf("selected with %q, the renamed page reads as %v (error %v), want Demo::vehicleView", selector, file, err)
		}
	}
}
