package migrate_test

import (
	"archive/zip"
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// viewDiagram is a block definition diagram of the given xmi:id and name, showing _b;
// owner is its ownerOfDiagram attribute, or "" for none.
func viewDiagram(id, name, owner string) string {
	attrs := ` name="` + name + `"`
	if id != "" {
		attrs = ` xmi:id="` + id + `"` + attrs
	}
	if owner != "" {
		attrs += ` ownerOfDiagram="` + owner + `"`
	}
	return `
    <xmi:Extension extender="Example UML Tool 1.0">
      <modelExtension>
        <ownedDiagram xmi:type="uml:Diagram"` + attrs + `>
          <xmi:Extension extender="Example UML Tool 1.0">
            <diagramRepresentation>
              <diagram:DiagramRepresentationObject xmlns:diagram="http://www.example.com/tool/diagram" type="SysML Block Definition Diagram" umlType="Class Diagram">
                <diagramContents><usedElements>_b</usedElements></diagramContents>
              </diagram:DiagramRepresentationObject>
            </diagramRepresentation>
          </xmi:Extension>
        </ownedDiagram>
      </modelExtension>
    </xmi:Extension>`
}

const viewRover = `
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover"/>`

const viewRoverBlock = `
  <sysml:Block xmi:id="_sb" base_Class="_b"/>`

// diagramEntries are the report's entries of the diagrams written as views.
func diagramEntries(r *migrate.Result) []migrate.Entry {
	var out []migrate.Entry
	for _, e := range r.Report.Entries {
		if e.Kind == "Diagram" && e.Target != "" {
			out = append(out, e)
		}
	}
	return out
}

// Every diagram of a fixture written as a view takes its xmi:id, and none is noted as left.
func TestEveryDiagramViewOfAFixtureIsIdentified(t *testing.T) {
	for _, fixture := range []string{"adjunct_layout", "layout", "diagram_edges", "documents"} {
		t.Run(fixture, func(t *testing.T) {
			data, err := os.ReadFile("testdata/xmi/" + fixture + ".xmi")
			if err != nil {
				t.Fatal(err)
			}
			r := migrateProject(t, data, "p")
			wantClean(t, fixture+".sysml", r)
			table, idx := identityTable(t, r.Notation)
			entries := diagramEntries(r)
			if len(entries) == 0 {
				t.Fatal("no diagram is written as a view")
			}
			for _, e := range entries {
				if strings.Contains(e.Note, "not written as its identity") {
					t.Errorf("diagram %s: note %q", e.Name, e.Note)
				}
				wantIdentity(t, table, idx, strings.ReplaceAll(e.Target, "'", ""), e.ID, "p")
			}
		})
	}
}

// A view takes its diagram's xmi:id wherever it is written, keeps it when the diagram is
// renamed, and two diagrams of one name keep theirs apart.
func TestDiagramViewTakesItsDiagramsXMIID(t *testing.T) {
	members := viewRover + viewDiagram("_d1", "Rover BDD", "_b") + viewDiagram("_d2", "Overview", "_m") +
		viewDiagram("_d3", "Loose", "") + viewDiagram("_d4", "Overview", "_m")
	r := migrateDocumentOptions(t, members, viewRoverBlock, migrate.Options{ProjectID: "p"})
	wantClean(t, "views.sysml", r)
	wantLine(t, r.Notation, `metadata : IdentityMetadata::ElementId about Model::Rover::'Rover BDD' { id = "_d1"; }`)
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range map[string]string{
		"Model::Rover::Rover BDD": "_d1",
		"Model::Overview":         "_d2",
		"Model::Loose":            "_d3",
		"Model::Overview 2":       "_d4",
	} {
		wantIdentity(t, table, idx, fqn, id, "p")
	}
	for _, e := range diagramEntries(r) {
		if strings.Contains(e.Note, "identity") {
			t.Errorf("diagram %s: note %q", e.Name, e.Note)
		}
	}
	again := migrateDocumentOptions(t, members, viewRoverBlock, migrate.Options{ProjectID: "p"})
	if !bytes.Equal(r.Notation, again.Notation) {
		t.Error("a second migration writes other bytes")
	}
	renamed := migrateDocumentOptions(t, strings.ReplaceAll(members, `name="Rover BDD"`, `name="Rover Blocks"`), viewRoverBlock, migrate.Options{ProjectID: "p"})
	wantClean(t, "views.sysml", renamed)
	table, idx = identityTable(t, renamed.Notation)
	wantIdentity(t, table, idx, "Model::Rover::Rover Blocks", "_d1", "p")
	wantIdentity(t, table, idx, "Model::Rover", "_b", "p")
}

// No identity is written for a view without a project id, or under -strict.
func TestDiagramViewIsNotIdentifiedWithoutAProject(t *testing.T) {
	members := viewRover + viewDiagram("_d1", "Rover BDD", "_b")
	for name, opts := range map[string]migrate.Options{"no project": {}, "strict": {ProjectID: "p", Strict: true}} {
		t.Run(name, func(t *testing.T) {
			r := migrateDocumentOptions(t, members, viewRoverBlock, opts)
			if bytes.Contains(r.Notation, []byte("ElementId")) {
				t.Errorf("an identity is written:\n%s", r.Notation)
			}
			for _, e := range diagramEntries(r) {
				if strings.Contains(e.Note, "identity") {
					t.Errorf("diagram %s: note %q", e.Name, e.Note)
				}
			}
		})
	}
}

// A diagram's xmi:id that cannot stand as an identity is left out, the view's entry says
// why, and every other element keeps the identity it has without the diagram.
func TestDiagramViewGivesWayToTheIdentitiesOfElements(t *testing.T) {
	class := func(id, name string) string {
		attrs := ` name="` + name + `"`
		if id != "" {
			attrs = ` xmi:id="` + id + `"` + attrs
		}
		return `
    <packagedElement xmi:type="uml:Class"` + attrs + `/>`
	}
	for name, c := range map[string]struct {
		diagram, others, why string
		keeps                map[string]string
	}{
		"an xmi:id derived under it": {
			diagram: "_d", others: class("_d_om", "Other"),
			why:   "its xmi:id is not written as its identity: the xmi:id _d_om of another element is an id derived of it",
			keeps: map[string]string{"Model::Other": "_d_om"},
		},
		"an expression id derived under it": {
			diagram: "_d", others: class("_d_p0", "Other"),
			why:   "its xmi:id is not written as its identity: the xmi:id _d_p0 of another element is an id derived of it",
			keeps: map[string]string{"Model::Other": "_d_p0"},
		},
		"the id derived for an element": {
			diagram: "Model__Alpha", others: class("", "Alpha"),
			why: "its xmi:id is not written as its identity: it is the id of Model::Alpha as well",
		},
		"the membership id of an element": {
			diagram: "_c_om", others: class("_c", "Gamma"),
			why:   "its xmi:id is not written as its identity: it is the owning-membership id of Model::Gamma",
			keeps: map[string]string{"Model::Gamma": "_c"},
		},
		"an id of another shape": {
			diagram: "bad.id",
			why:     "its xmi:id is not written as its identity: an element id holds only letters, digits, _ and -",
		},
		"no id": {
			why: "its xmi:id is not written as its identity: the diagram has none",
		},
	} {
		t.Run(name, func(t *testing.T) {
			members := viewRover + c.others + viewDiagram(c.diagram, "Rover BDD", "_b")
			r := migrateDocumentOptions(t, members, viewRoverBlock, migrate.Options{ProjectID: "p"})
			wantClean(t, "views.sysml", r)
			if c.diagram != "" && bytes.Contains(r.Notation, []byte(`id = "`+c.diagram+`"`)) {
				t.Errorf("%s is written as an identity:\n%s", c.diagram, r.Notation)
			}
			entries := diagramEntries(r)
			if len(entries) != 1 || !strings.Contains(entries[0].Note, c.why) {
				t.Errorf("diagram entries = %+v", entries)
			}
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Rover", "_b", "p")
			for fqn, id := range c.keeps {
				wantIdentity(t, table, idx, fqn, id, "p")
			}
		})
	}
}

// xmiArchive zips the given XMI documents as the .xmi entries of one archive.
func xmiArchive(t *testing.T, documents ...[]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, data := range documents {
		w, err := zw.Create(string(rune('a'+i)) + ".xmi")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// secondModel is a document of one model, Second, holding members.
func secondModel(members string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
         xmlns:uml="http://www.omg.org/spec/UML/20161101">
  <uml:Model xmi:type="uml:Model" xmi:id="_m2" name="Second">` + members + `
  </uml:Model>
</xmi:XMI>`)
}

// A view that alone would bind a root to the project gives way when an id derived in that
// root is the xmi:id of an element: the element keeps the identity it has without the diagram.
func TestDiagramViewDoesNotBindARootOverAnElementsIdentity(t *testing.T) {
	for name, id := range map[string]string{
		"the id derived for a member of the root": "Other__Alpha",
		"the id derived for the root itself":      "Other",
	} {
		t.Run(name, func(t *testing.T) {
			data := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
         xmlns:uml="http://www.omg.org/spec/UML/20161101"
         xmlns:sysml="http://www.omg.org/spec/SysML/20181001/SysML">
  <uml:Model xmi:type="uml:Model" xmi:id="_m" name="Model">` + viewRover + `
    <packagedElement xmi:type="uml:Class" xmi:id="` + id + `" name="Beta"/>
  </uml:Model>
  <uml:Model xmi:type="uml:Model" name="Other">
    <packagedElement xmi:type="uml:Class" name="Alpha"/>` + viewDiagram("_d", "Other BDD", "") + `
  </uml:Model>` + viewRoverBlock + `
</xmi:XMI>`)
			r := migrateProject(t, data, "p")
			wantClean(t, "views.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Rover", "_b", "p")
			wantIdentity(t, table, idx, "Model::Beta", id, "p")
			if bytes.Contains(r.Notation, []byte(`id = "_d"`)) || bytes.Contains(r.Notation, []byte("about Other ")) {
				t.Errorf("the view binds its root:\n%s", r.Notation)
			}
			if entries := entriesFor(r, id); len(entries) != 1 || strings.Contains(entries[0].Note, "identity") {
				t.Errorf("Beta entries = %+v", entries)
			}
			why := "its xmi:id is not written as its identity: the xmi:id " + id + " of another element stands only where this one is not written"
			if entries := diagramEntries(r); len(entries) != 1 || !strings.Contains(entries[0].Note, why) {
				t.Errorf("diagram entries = %+v", entries)
			}
		})
	}
}

// The documents of an archive may each write an xmi:id. A diagram's that an element or
// another diagram writes too is no identity, and the element keeps what it has without it.
func TestDiagramViewGivesWayToAnXMIIDAnotherDocumentWrites(t *testing.T) {
	const why = "its xmi:id is not written as its identity: another element or diagram of the model writes that xmi:id as well"
	first := document(viewRover+viewDiagram("_d", "Rover BDD", "_b"), viewRoverBlock)
	migrated := func(t *testing.T, second []byte) *migrate.Result {
		t.Helper()
		r, err := migrate.MigrateOptions("views.zip", xmiArchive(t, first, second), migrate.Options{ProjectID: "p"})
		if err != nil {
			t.Fatal(err)
		}
		wantClean(t, "views.sysml", r)
		for _, e := range diagramEntries(r) {
			if !strings.Contains(e.Note, why) {
				t.Errorf("diagram entry = %+v", e)
			}
		}
		return r
	}
	t.Run("an element's", func(t *testing.T) {
		r := migrated(t, secondModel(`
    <packagedElement xmi:type="uml:Class" xmi:id="_d" name="Gamma"/>`))
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Second::Gamma", "_d", "p")
		wantIdentity(t, table, idx, "Model::Rover", "_b", "p")
		if len(diagramEntries(r)) != 1 || bytes.Contains(r.Notation, []byte("'Rover BDD' { id")) {
			t.Errorf("the view is identified:\n%s", r.Notation)
		}
	})
	t.Run("an element's read before it", func(t *testing.T) {
		r, err := migrate.MigrateOptions("views.zip", xmiArchive(t, secondModel(`
    <packagedElement xmi:type="uml:Class" xmi:id="_d" name="Gamma"/>`), first), migrate.Options{ProjectID: "p"})
		if err != nil {
			t.Fatal(err)
		}
		wantClean(t, "views.sysml", r)
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Second::Gamma", "_d", "p")
		if entries := diagramEntries(r); len(entries) != 1 || !strings.Contains(entries[0].Note, why) {
			t.Errorf("diagram entries = %+v", entries)
		}
		if entries := entriesFor(r, "_d"); len(entries) != 2 {
			t.Errorf("entries of _d = %+v", entries)
		}
	})
	t.Run("a diagram's", func(t *testing.T) {
		r := migrated(t, secondModel(`
    <packagedElement xmi:type="uml:Class" xmi:id="_g" name="Gamma"/>`+viewDiagram("_d", "Second BDD", "_g")))
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Second::Gamma", "_g", "p")
		if len(diagramEntries(r)) != 2 || bytes.Contains(r.Notation, []byte(`id = "_d"`)) {
			t.Errorf("a view is identified:\n%s", r.Notation)
		}
	})
}
