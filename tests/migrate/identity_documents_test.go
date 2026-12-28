package migrate_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// fixtureWith reads a fixture and applies each old, new pair of replacements to it once.
func fixtureWith(t *testing.T, fixture string, replacements ...string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/xmi/" + fixture + ".xmi")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(replacements); i += 2 {
		if !bytes.Contains(data, []byte(replacements[i])) {
			t.Fatalf("%s lacks %q", fixture, replacements[i])
		}
		data = bytes.Replace(data, []byte(replacements[i]), []byte(replacements[i+1]), 1)
	}
	return data
}

// tripod is a class of the table fixture, after which a test writes a further class.
const tripod = `<packagedElement xmi:type="uml:Class" xmi:id="_mount_tripod" name="Tripod"/>`

func classAfterTripod(attrs string) []string {
	return []string{tripod, tripod + `
      <packagedElement xmi:type="uml:Class" ` + attrs + `/>`}
}

// wantNoMadeIdentity fails when notation writes id as an identity.
func wantNoMadeIdentity(t *testing.T, notation []byte, id string) {
	t.Helper()
	if bytes.Contains(notation, []byte(`id = "`+id+`"`)) {
		t.Errorf("%s is written as an identity:\n%s", id, notation)
	}
}

// The Document, its Table and the row query written for a table diagram take ids made of
// the diagram's xmi:id, the same on a second migration and after the diagram is renamed.
func TestTableDocumentTakesIdsMadeOfItsDiagramsXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "block_specialization_profile"), "p")
	wantClean(t, "tables.sysml", r)
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range map[string]string{
		"Model::Bench::Segments":                "_diag_segments",
		"Model::Bench::Segments Document":       "_diag_segments-document",
		"Model::Bench::Segments Document::rows": "_diag_segments-table",
		"Model::Bench::Segments Rows":           "_diag_segments-query",
		"Model::Bench::Tripod":                  "_mount_tripod",
	} {
		wantIdentity(t, table, idx, fqn, id, "p")
	}
	for _, e := range entriesFor(r, "_diag_segments") {
		if strings.Contains(e.Note, "identity") {
			t.Errorf("diagram %s: note %q", e.Name, e.Note)
		}
	}
	again := migrateProject(t, fixtureWith(t, "block_specialization_profile"), "p")
	if !bytes.Equal(r.Notation, again.Notation) {
		t.Error("a second migration of the same source writes another notation")
	}

	renamed := migrateProject(t, fixtureWith(t, "block_specialization_profile",
		`xmi:id="_diag_segments" name="Segments"`, `xmi:id="_diag_segments" name="Lenses"`), "p")
	wantClean(t, "tables.sysml", renamed)
	table, idx = identityTable(t, renamed.Notation)
	for fqn, id := range map[string]string{
		"Model::Bench::Lenses":                "_diag_segments",
		"Model::Bench::Lenses Document":       "_diag_segments-document",
		"Model::Bench::Lenses Document::rows": "_diag_segments-table",
		"Model::Bench::Lenses Rows":           "_diag_segments-query",
	} {
		wantIdentity(t, table, idx, fqn, id, "p")
	}
}

// Every table diagram of a fixture identifies its Document, Table and query.
func TestEveryTableDocumentOfAFixtureIsIdentified(t *testing.T) {
	for _, fixture := range []string{"classifier_usages", "metaclass_tables", "block_specialization_profile"} {
		t.Run(fixture, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, fixture), "p")
			wantClean(t, fixture+".sysml", r)
			table, idx := identityTable(t, r.Notation)
			documents := 0
			for _, e := range r.Report.Entries {
				doc, ok := strings.CutPrefix(e.Target, "part def ")
				if !ok || !strings.HasSuffix(e.Kind, "» Diagram") {
					continue
				}
				documents++
				var diagram string
				for _, d := range diagramEntries(r) {
					if d.Name == e.Name {
						diagram = d.ID
					}
				}
				doc = strings.ReplaceAll(doc, "'", "")
				wantIdentity(t, table, idx, doc, diagram+"-document", "p")
				wantIdentity(t, table, idx, doc+"::rows", diagram+"-table", "p")
				wantIdentity(t, table, idx, strings.TrimSuffix(doc, " Document")+" Rows", diagram+"-query", "p")
			}
			if documents == 0 {
				t.Fatal("no table is written as a Document")
			}
		})
	}
}

// A made id gives way to an xmi:id of the document, to one derived under it and to the id
// derived for an element; the diagram's entry says so, and the others stand.
func TestTableDocumentIdsGiveWayToTheIdentitiesOfElements(t *testing.T) {
	for name, c := range map[string]struct {
		replacements []string
		diagram      string
		lost, why    string
		keeps        map[string]string
	}{
		"an xmi:id of the document": {
			replacements: classAfterTripod(`xmi:id="_diag_segments-document" name="Clash"`),
			lost:         "_diag_segments-document",
			why:          "no identity is written for Model::Bench::'Segments Document': _diag_segments-document is the xmi:id of another element",
			keeps: map[string]string{"Model::Bench::Clash": "_diag_segments-document",
				"Model::Bench::Segments Document::rows": "_diag_segments-table", "Model::Bench::Segments Rows": "_diag_segments-query"},
		},
		"an xmi:id derived under it": {
			replacements: classAfterTripod(`xmi:id="_diag_segments-query_om" name="Clash"`),
			lost:         "_diag_segments-query",
			why:          "no identity is written for Model::Bench::'Segments Rows': the xmi:id _diag_segments-query_om of another element is an id derived of _diag_segments-query",
			keeps: map[string]string{"Model::Bench::Clash": "_diag_segments-query_om",
				"Model::Bench::Segments Document": "_diag_segments-document", "Model::Bench::Segments Document::rows": "_diag_segments-table"},
		},
		"the id derived for an element": {
			replacements: append(classAfterTripod(`name="Foo-document"`),
				`xmi:id="_diag_segments" name`, `xmi:id="Model__Bench__Foo" name`,
				`base_Diagram="_diag_segments"`, `base_Diagram="Model__Bench__Foo"`),
			diagram: "Model__Bench__Foo",
			lost:    "Model__Bench__Foo-document",
			why:     "the identity Model__Bench__Foo-document made of its xmi:id is not written: it is the id of Model::Bench::Foo-document as well",
			keeps: map[string]string{"Model::Bench::Segments": "Model__Bench__Foo",
				"Model::Bench::Segments Document::rows": "Model__Bench__Foo-table", "Model::Bench::Segments Rows": "Model__Bench__Foo-query"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "block_specialization_profile", c.replacements...), "p")
			wantClean(t, "tables.sysml", r)
			if c.diagram == "" {
				c.diagram = "_diag_segments"
			}
			if es := entriesFor(r, c.diagram); len(es) != 1 || !strings.Contains(es[0].Note, c.why) {
				t.Errorf("diagram entries = %+v", es)
			}
			table, idx := identityTable(t, r.Notation)
			for fqn, id := range c.keeps {
				wantIdentity(t, table, idx, fqn, id, "p")
			}
			if strings.Count(string(r.Notation), `id = "`+c.lost+`"`) > len(entriesWritten(c.keeps, c.lost)) {
				t.Errorf("%s is written for the made declaration:\n%s", c.lost, r.Notation)
			}
		})
	}
}

// entriesWritten lists the names keeps expects to carry id.
func entriesWritten(keeps map[string]string, id string) []string {
	var out []string
	for fqn, kept := range keeps {
		if kept == id {
			out = append(out, fqn)
		}
	}
	return out
}

// A table diagram whose view takes no identity makes none for its Document, and no made id
// is written without a project or under -strict.
func TestTableDocumentIsNotIdentifiedWithoutItsView(t *testing.T) {
	bad := fixtureWith(t, "block_specialization_profile",
		`xmi:id="_diag_segments" name`, `xmi:id="bad.id" name`, `base_Diagram="_diag_segments"`, `base_Diagram="bad.id"`)
	r := migrateProject(t, bad, "p")
	wantClean(t, "tables.sysml", r)
	if !bytes.Contains(r.Notation, []byte("part def 'Segments Document'")) {
		t.Fatalf("the Document is not written:\n%s", r.Notation)
	}
	for _, role := range []string{"document", "table", "query"} {
		wantNoMadeIdentity(t, r.Notation, "bad.id-"+role)
	}
	for name, opts := range map[string]migrate.Options{"no project": {}, "strict": {ProjectID: "p", Strict: true}} {
		t.Run(name, func(t *testing.T) {
			for _, fixture := range []string{"block_specialization_profile", "documents", "viewpoint_concerns"} {
				r, err := migrate.MigrateOptions(fixture+".xmi", fixtureWith(t, fixture), opts)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(r.Notation, []byte("ElementId")) {
					t.Errorf("%s: an identity is written", fixture)
				}
			}
		})
	}
}

// The Document definition written for a «Document» class takes an id made of the class's
// xmi:id, beside the class's own declaration, and gives way to an element that writes it.
func TestDocGenDocumentTakesAnIdMadeOfItsClassXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "documents"), "p")
	wantClean(t, "documents.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Fleet Documents::Fleet Handbook", "_doc_handbook", "p")
	wantIdentity(t, table, idx, "Model::Fleet Documents::Fleet Handbook Document", "_doc_handbook-document", "p")

	const class = `<packagedElement xmi:type="uml:Class" xmi:id="_doc_handbook" name="Fleet Handbook">`
	r = migrateProject(t, fixtureWith(t, "documents", class,
		`<packagedElement xmi:type="uml:Class" xmi:id="_doc_handbook-document" name="Clash"/>
      `+class), "p")
	wantClean(t, "documents.sysml", r)
	table, idx = identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Fleet Documents::Clash", "_doc_handbook-document", "p")
	wantIdentity(t, table, idx, "Model::Fleet Documents::Fleet Handbook", "_doc_handbook", "p")
	if n := strings.Count(string(r.Notation), `id = "_doc_handbook-document"`); n != 1 {
		t.Errorf("_doc_handbook-document is written %d times", n)
	}
	wantNote(t, r, "_doc_handbook", migrate.Mapped,
		"no identity is written for Model::'Fleet Documents'::'Fleet Handbook Document': _doc_handbook-document is the xmi:id of another element")
}

// A view whose id is taken back once the notation is whole takes the ids made of it back as
// well, under the view's one note.
func TestTableDocumentIdsGoWithAViewsIdentityTakenBack(t *testing.T) {
	const tripod = `<packagedElement xmi:type="uml:Class" xmi:id="_mount_tripod"`
	for name, c := range map[string]struct {
		id, beside, why string
	}{
		"the id derived for a declaration": {"Model__Bench__Ghost",
			`<packagedElement xmi:type="uml:Class" name="Ghost"/>`, "it is the id of Model::Bench::Ghost as well"},
		"an id derived under an element's": {"_mount_tripod_om", "", "it is the owning-membership id of Model::Bench::Tripod"},
	} {
		t.Run(name, func(t *testing.T) {
			data := fixtureWith(t, "block_specialization_profile", tripod, c.beside+tripod)
			data = bytes.ReplaceAll(data, []byte("_diag_segments"), []byte(c.id))
			r := migrateProject(t, data, "p")
			wantClean(t, "tables.sysml", r)
			wantLine(t, r.Notation, "part def 'Segments Document' :> DocumentQueries::Document {")
			for _, role := range []string{"", "-document", "-table", "-query"} {
				wantNoMadeIdentity(t, r.Notation, c.id+role)
			}
			entries := diagramEntries(r)
			if len(entries) != 1 || !strings.Contains(entries[0].Note, "its xmi:id is not written as its identity: ") ||
				!strings.Contains(entries[0].Note, c.why) || strings.Contains(entries[0].Note, "made of its xmi:id") {
				t.Errorf("diagram entries = %+v", entries)
			}
		})
	}
}

// The made ids one pass takes back are noted in the order of the ids, on every migration.
func TestTableDocumentIdsTakenBackAreNotedInOrder(t *testing.T) {
	const tripod = `<packagedElement xmi:type="uml:Class" xmi:id="_mount_tripod"`
	data := fixtureWith(t, "block_specialization_profile", tripod,
		`<packagedElement xmi:type="uml:Class" name="Foo-document"/>
      <packagedElement xmi:type="uml:Class" name="Foo-table"/>
      <packagedElement xmi:type="uml:Class" name="Foo-query"/>
      `+tripod)
	data = bytes.ReplaceAll(data, []byte("_diag_segments"), []byte("Model__Bench__Foo"))
	var want string
	for _, role := range []string{"document", "query", "table"} {
		want += "; the identity Model__Bench__Foo-" + role + " made of its xmi:id is not written: it is the id of Model::Bench::Foo-" + role + " as well"
	}
	for range 12 {
		r := migrateProject(t, data, "p")
		wantClean(t, "tables.sysml", r)
		if entries := diagramEntries(r); len(entries) != 1 || !strings.HasSuffix(entries[0].Note, want) {
			t.Fatalf("diagram entries = %+v", entries)
		}
	}
}

// A «Document» class or a viewpoint whose own xmi:id is taken back, here for being the id
// derived for a declaration, takes the id made of it back as well.
func TestMadeIdsGoWithTheirElementsIdentityTakenBack(t *testing.T) {
	for name, c := range map[string]struct {
		fixture, id, ghost, class, made string
	}{
		"a «Document» class": {"documents", "_doc_handbook", "Model__Fleet_20Documents__Ghost",
			`<packagedElement xmi:type="uml:Class" xmi:id="_doc_handbook" name="Fleet Handbook">`,
			"part def 'Fleet Handbook Document' :> DocumentQueries::Document {"},
		"a viewpoint": {"viewpoint_concerns", "_vp2", "Model__Views__Ghost",
			`<packagedElement xmi:type="uml:Class" xmi:id="_vp2" name="Safety Viewpoint"/>`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			data := fixtureWith(t, c.fixture, c.class, `<packagedElement xmi:type="uml:Class" name="Ghost"/>
      `+c.class)
			data = bytes.ReplaceAll(data, []byte(`"`+c.id+`"`), []byte(`"`+c.ghost+`"`))
			r := migrateProject(t, data, "p")
			wantClean(t, c.fixture+".sysml", r)
			if c.made != "" {
				wantLine(t, r.Notation, c.made)
			}
			if bytes.Contains(r.Notation, []byte(`id = "`+c.ghost)) {
				t.Errorf("an id of %s is written:\n%s", c.ghost, r.Notation)
			}
			entries := entriesFor(r, c.ghost)
			if len(entries) != 1 || !strings.Contains(entries[0].Note, "its xmi:id is not written as its identity: ") ||
				strings.Contains(entries[0].Note, "made of its xmi:id") {
				t.Errorf("entries = %+v", entries)
			}
		})
	}
}

// A root whose only identities are an element's or a view's own and the ones made of it loses
// its binding with them, and an xmi:id that is an id derived in that root stands as before.
func TestMadeIdsTakenBackUnbindTheirRootInTheSamePass(t *testing.T) {
	const head = `<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
         xmlns:uml="http://www.omg.org/spec/UML/20161101"
         xmlns:sysml="http://www.omg.org/spec/SysML/20181001/SysML"
         xmlns:MagicDraw_Profile="http://www.omg.org/spec/UML/20131001/MagicDrawProfile"
         xmlns:Document_Profile_="http://www.magicdraw.com/schemas/manual/Document_Profile.xmi"
         xmlns:diagram="http://www.example.com/tool/diagram">
  <uml:Model xmi:type="uml:Model" name="A">`
	keeper := func(id string) string {
		return `
  </uml:Model>
  <uml:Model xmi:type="uml:Model" xmi:id="_b" name="B">
    <packagedElement xmi:type="uml:Class" xmi:id="` + id + `" name="Keeper"/>
  </uml:Model>`
	}
	const idless = `
    <packagedElement xmi:type="uml:Class" name="Ghost"/>
    <packagedElement xmi:type="uml:Class" name="Ghost2"/>
    <packagedElement xmi:type="uml:Class" name="Other"/>`
	for name, c := range map[string]struct {
		body, kept, made string
	}{
		"a viewpoint": {idless + `
    <packagedElement xmi:type="uml:Class" xmi:id="A__Ghost" name="Safety Viewpoint"/>` + keeper("A__Other") + `
  <sysml:Viewpoint xmi:id="_s" base_Class="A__Ghost"/>`, "A__Other", "viewpoint 'safety Viewpoint' {"},
		"a «Document» class": {idless + `
    <packagedElement xmi:type="uml:Class" xmi:id="A__Ghost" name="Handbook"/>` + keeper("A__Other") + `
  <Document_Profile_:Document xmi:id="_s" base_Class="A__Ghost"/>`, "A__Other",
			"part def 'Handbook Document' :> DocumentQueries::Document {"},
		"a table diagram beside an element": {`
    <packagedElement xmi:type="uml:Package" name="Bench">` + idless + `
    <packagedElement xmi:type="uml:Class" xmi:id="A__Bench__Ghost2" name="Elem"/>
      <xmi:Extension extender="Example UML Tool 1.0">
        <modelExtension>
        <ownedDiagram xmi:type="uml:Diagram" xmi:id="A__Bench__Ghost" name="Segments">
          <xmi:Extension extender="Example UML Tool 1.0">
            <diagramRepresentation>
              <diagram:DiagramRepresentationObject type="Generic Table" umlType="Class Diagram">
                <diagramContents/>
              </diagram:DiagramRepresentationObject>
            </diagramRepresentation>
          </xmi:Extension>
        </ownedDiagram>
        </modelExtension>
      </xmi:Extension>
    </packagedElement>` + keeper("A__Bench__Other") + `
  <MagicDraw_Profile:DiagramTable xmi:id="_tbl" base_Diagram="A__Bench__Ghost" scope="A__Bench__Other">
    <columnIds>QPROP:Element:name</columnIds>
  </MagicDraw_Profile:DiagramTable>`, "A__Bench__Other", "part def 'Segments Document' :> DocumentQueries::Document {"},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, []byte(head+c.body+"\n</xmi:XMI>"), "p")
			wantClean(t, "roots.sysml", r)
			wantLine(t, r.Notation, c.made)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "B::Keeper", c.kept, "p")
			if bytes.Contains(r.Notation, []byte(`Ghost`+`"; }`)) || bytes.Contains(r.Notation, []byte(`Ghost-`)) ||
				bytes.Contains(r.Notation, []byte("about A ")) {
				t.Errorf("an id is written in A, or A is bound:\n%s", r.Notation)
			}
			if entries := entriesFor(r, c.kept); len(entries) != 1 || strings.Contains(entries[0].Note, "identity") {
				t.Errorf("Keeper entries = %+v", entries)
			}
		})
	}
}

// A made id goes with its element's or its view's own even where its own clash would wait for
// a root the pass unbinds: here the own id is root C's and the made one is the second root's.
func TestMadeIdGoesWithItsOwnThoughItsClashWaits(t *testing.T) {
	const head = `<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
         xmlns:uml="http://www.omg.org/spec/UML/20161101"
         xmlns:sysml="http://www.omg.org/spec/SysML/20181001/SysML"
         xmlns:MagicDraw_Profile="http://www.omg.org/spec/UML/20131001/MagicDrawProfile"
         xmlns:Document_Profile_="http://www.magicdraw.com/schemas/manual/Document_Profile.xmi"
         xmlns:diagram="http://www.example.com/tool/diagram">
  <uml:Model xmi:type="uml:Model" xmi:id="_a" name="A">
    <packagedElement xmi:type="uml:Class" xmi:id="_anchor" name="Anchor"/>`
	roots := func(made string) string {
		return `
  </uml:Model>
  <uml:Model xmi:type="uml:Model" name="C">
    <packagedElement xmi:type="uml:Class" xmi:id="_k" name="Keeper"/>
  </uml:Model>
  <uml:Model xmi:type="uml:Model" name="` + made + `">
    <packagedElement xmi:type="uml:Class" name="Ghost"/>
    <packagedElement xmi:type="uml:Class" xmi:id="` + made + `__Ghost" name="Elem"/>
  </uml:Model>`
	}
	for name, c := range map[string]struct {
		body, made, line string
	}{
		"a viewpoint": {`
    <packagedElement xmi:type="uml:Class" xmi:id="C" name="Safety Viewpoint"/>` + roots("C-viewpoint") + `
  <sysml:Viewpoint xmi:id="_s" base_Class="C"/>`, "C-viewpoint", "viewpoint 'safety Viewpoint' {"},
		"a «Document» class": {`
    <packagedElement xmi:type="uml:Class" xmi:id="C" name="Handbook"/>` + roots("C-document") + `
  <Document_Profile_:Document xmi:id="_s" base_Class="C"/>`, "C-document",
			"part def 'Handbook Document' :> DocumentQueries::Document {"},
		"a table diagram": {`
      <xmi:Extension extender="Example UML Tool 1.0">
        <modelExtension>
        <ownedDiagram xmi:type="uml:Diagram" xmi:id="C" name="Segments">
          <xmi:Extension extender="Example UML Tool 1.0">
            <diagramRepresentation>
              <diagram:DiagramRepresentationObject type="Generic Table" umlType="Class Diagram">
                <diagramContents/>
              </diagram:DiagramRepresentationObject>
            </diagramRepresentation>
          </xmi:Extension>
        </ownedDiagram>
        </modelExtension>
      </xmi:Extension>` + roots("C-document") + `
  <MagicDraw_Profile:DiagramTable xmi:id="_tbl" base_Diagram="C" scope="_anchor">
    <columnIds>QPROP:Element:name</columnIds>
  </MagicDraw_Profile:DiagramTable>`, "C-document", "part def 'Segments Document' :> DocumentQueries::Document {"},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, []byte(head+c.body+"\n</xmi:XMI>"), "p")
			wantClean(t, "roots.sysml", r)
			wantLine(t, r.Notation, c.line)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "C::Keeper", "_k", "p")
			wantIdentity(t, table, idx, "A::Anchor", "_anchor", "p")
			for _, id := range []string{"C", "C-document", "C-table", "C-query", "C-viewpoint"} {
				wantNoMadeIdentity(t, r.Notation, id)
			}
			entries := entriesFor(r, "C")
			if len(entries) != 1 || !strings.Contains(entries[0].Note, "its xmi:id is not written as its identity: ") ||
				strings.Contains(entries[0].Note, "made of its xmi:id") {
				t.Errorf("entries = %+v", entries)
			}
		})
	}
}

// A Document written at the top level, which alone would bind a root, takes no made id.
func TestDocGenDocumentAtTheTopLevelTakesNoMadeId(t *testing.T) {
	r, err := migrate.MigrateOptions("top.xmi", []byte(`<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
         xmlns:uml="http://www.omg.org/spec/UML/20161101"
         xmlns:Document_Profile_="http://www.magicdraw.com/schemas/manual/Document_Profile.xmi">
  <uml:Class xmi:type="uml:Class" xmi:id="_doc" name="Handbook"/>
  <Document_Profile_:Document xmi:id="_st_doc" base_Class="_doc"/>
</xmi:XMI>`), migrate.Options{ProjectID: "p"})
	if err != nil {
		t.Fatal(err)
	}
	wantClean(t, "top.sysml", r)
	wantLine(t, r.Notation, "part def 'Handbook Document' :> DocumentQueries::Document {")
	wantLine(t, r.Notation, `metadata : IdentityMetadata::ElementId about Handbook { id = "_doc"; }`)
	wantNoMadeIdentity(t, r.Notation, "_doc-document")
	if bytes.Contains(r.Notation, []byte("ProjectRef about 'Handbook Document'")) {
		t.Errorf("the Document's root is bound:\n%s", r.Notation)
	}
}

// The viewpoint usage nested in a viewpoint's definition takes an id made of the
// viewpoint's xmi:id, and gives way to an element that writes it.
func TestViewpointUsageTakesAnIdMadeOfItsViewpointsXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "viewpoint_concerns"), "p")
	wantClean(t, "viewpoints.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Views::Review Viewpoint", "_vp1", "p")
	wantIdentity(t, table, idx, "Model::Views::Review Viewpoint::review Viewpoint", "_vp1-viewpoint", "p")
	wantIdentity(t, table, idx, "Model::Views::Safety Viewpoint::safety Viewpoint", "_vp2-viewpoint", "p")

	const safety = `<packagedElement xmi:type="uml:Class" xmi:id="_vp2" name="Safety Viewpoint"/>`
	r = migrateProject(t, fixtureWith(t, "viewpoint_concerns", safety, safety+`
      <packagedElement xmi:type="uml:Class" xmi:id="_vp2-viewpoint" name="Clash"/>`), "p")
	wantClean(t, "viewpoints.sysml", r)
	table, idx = identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Views::Clash", "_vp2-viewpoint", "p")
	wantIdentity(t, table, idx, "Model::Views::Safety Viewpoint", "_vp2", "p")
	if n := strings.Count(string(r.Notation), `id = "_vp2-viewpoint"`); n != 1 {
		t.Errorf("_vp2-viewpoint is written %d times", n)
	}
}
