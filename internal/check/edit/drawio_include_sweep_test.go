package edit

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const drawioIncludeSweep = `package Demo {
	private import Views::*;
	part def Engine;
	part def Wheel;
	part def Vehicle {
		part engine : Engine {
			port shaft;
		}
		part front : Wheel {
			port hub;
		}
		part rear : Wheel;
		part spare : Wheel;
		connection drive connect engine.shaft to front.hub;
		connection axle connect front to rear;
		action run {
			action start;
			action stop;
			first start then stop;
		}
		state def Mode {
			state off;
			state on;
			transition go first off then on;
		}
	}
	part def Trailer :> Vehicle;
	view everything {
		expose Vehicle::**;
	}
	view some {
		expose Vehicle::front;
		expose Vehicle::spare;
		render asInterconnectionDiagram;
	}
	view tree {
		expose Vehicle;
		expose Wheel;
		render asTreeDiagram;
	}
	view wheels {
		expose Vehicle::**;
		filter @SysML::PartUsage;
		render asInterconnectionDiagram;
	}
	view flow {
		expose Vehicle::run::*;
	}
	view modes {
		expose Vehicle::Mode::*;
	}
	view nothing {
		expose Vehicle::engine::shaft;
		render asInterconnectionDiagram;
	}
}
`

// An export records an include exactly when the include changed its cells, whichever element it names and whatever
// the view draws: a record with no change would block every deletion, and a change with no record would let an
// import delete what the plain rendering draws and the file never had.
func TestDrawioExportRecordsAnIncludeExactlyWhenItChangesTheCells(t *testing.T) {
	m := loadContent(t, "model.sysml", drawioIncludeSweep)
	r, sem := m.resolver()
	var names []string
	m.Index.Registered(func(fqn string, syms []*symbols.Symbol) {
		if strings.HasPrefix(fqn, "Demo::") && !slices.ContainsFunc(syms, func(s *symbols.Symbol) bool { return s.DocName != "model.sysml" }) {
			names = append(names, fqn)
		}
	})
	slices.Sort(names)
	if len(names) < 20 {
		t.Fatalf("only %d elements to include: %q", len(names), names)
	}
	record := regexp.MustCompile(` render="[^"]*"|<!--[^\n]*-->\n`)
	recorded, silent := 0, 0
	for _, viewName := range []string{"everything", "some", "tree", "wheels", "flow", "modes", "nothing"} {
		_, plain, options := drawioModelOf(t, m, "Demo::"+viewName)
		without, bare := drawioExport(t, plain, options)
		importer := drawioImporter(t, plain, options)
		viewSym, err := m.viewNamed(0, "Demo::"+viewName, "", "no view")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			renderer := view.NewRenderer(sem, r, nil)
			renderer.SetIncluded(m.declared(name))
			including, err := renderer.Render(viewSym)
			if err != nil {
				t.Fatalf("%s including %s: %v", viewName, name, err)
			}
			document, exported := drawioExport(t, including, options)
			same := record.ReplaceAllString(document, "") == record.ReplaceAllString(without, "")
			if says := exported.Render == bare.Render; says != same {
				t.Errorf("%s including %s: the cells are the plain export's: %v, yet the record is %q beside the plain %q", viewName, name, same, exported.Render, bare.Render)
			}
			// Unedited, the file deletes nothing, whatever the include left out of it or added to it.
			_, imp := drawioAuthor(t, importer, plain.View, document)
			for _, edit := range imp.Structure {
				if edit.Kind == view.DrawioDelete {
					t.Errorf("%s including %s: the unedited export deletes %s", viewName, name, edit.Target)
				}
			}
			if same {
				silent++
			} else {
				recorded++
			}
		}
	}
	if recorded == 0 || silent == 0 {
		t.Errorf("%d includes changed the cells and %d did not; the sweep needs both", recorded, silent)
	}
}
