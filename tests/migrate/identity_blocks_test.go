package migrate_test

import (
	"bytes"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

var madeIdentity = regexp.MustCompile(`ElementId about (.*) \{\s*id = "([^"]*-document-[^"]*)";`)

// heldByBlock matches the id of a block's calculation, of its row query or of the query's
// parameter, and that of a reference the Document declares, which is no section or block.
var heldByBlock = regexp.MustCompile(`-(rows|items|values|query|query-candidates|reference)$`)

// blockIDs lists the ids the notation writes for the sections and blocks of its Documents,
// each with the name of its declaration; an id written twice fails the test.
func blockIDs(t *testing.T, notation []byte) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, m := range madeIdentity.FindAllSubmatch(notation, -1) {
		if _, twice := ids[string(m[2])]; twice {
			t.Errorf("%s is written twice", m[2])
		}
		ids[string(m[2])] = string(m[1])
	}
	return ids
}

// wantBlockIDs fails unless the notation identifies each named declaration by its id.
func wantBlockIDs(t *testing.T, notation []byte, want map[string]string) {
	t.Helper()
	got := blockIDs(t, notation)
	for id, name := range want {
		if got[id] != name {
			t.Errorf("%s identifies %q, want %s", id, got[id], name)
		}
	}
}

// The sections and blocks of a «Document» class's Document take ids chained of the xmi:ids
// they come of: the property placing a view, the node, the diagram a figure is of, a role.
func TestDocumentSectionsAndBlocksTakeChainedIds(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "figures"), "p")
	wantClean(t, "figures.sysml", r)
	const doc = "Model::'Plant Documents'::'Plant Handbook Document'::"
	wantBlockIDs(t, r.Notation, map[string]string{
		"_doc_plant-document-_doc_behaviors-section":                                    doc + "Behaviors",
		"_doc_plant-document-_doc_behaviors-section-_figures_image-_diag_modes-diagram": doc + "Behaviors::diagram",
		"_doc_plant-document-_doc_behaviors-section-_figures_image-_diag_modes-caption": doc + "Behaviors::paragraph",
		"_doc_plant-document-_doc_behaviors-section-_figures_image-_diag_prime-diagram": doc + "Behaviors::'diagram 2'",
		"_doc_plant-document-_doc_behaviors-section-_figures_image-_diag_prime-caption": doc + "Behaviors::'paragraph 2'",
	})
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Plant Documents::Plant Handbook Document::Behaviors::diagram 2",
		"_doc_plant-document-_doc_behaviors-section-_figures_image-_diag_prime-diagram", "p")
}

// documentFixtures are the fixtures that hold «Document» classes.
var documentFixtures = []string{"collectors", "cross_references", "docgen_columns", "documents", "figures",
	"montecarlo_docgen_scoped", "stereotype_filters", "table_figures"}

// Every section and block of the fixtures' Documents is identified, by an id of its own, the
// same on a second migration.
func TestEverySectionAndBlockOfADocumentIsIdentified(t *testing.T) {
	part := regexp.MustCompile(`(?m)^\s*part (?:'[^']*'|\w+) : DocumentQueries::(?:Section|Paragraph|Table|List|Diagram|Image)\b`)
	for _, fixture := range documentFixtures {
		t.Run(fixture, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, fixture), "p")
			wantClean(t, fixture+".sysml", r)
			ids := blockIDs(t, r.Notation)
			// The Document of a table diagram holds one Table, rows, identified by the diagram.
			parts := len(part.FindAllIndex(r.Notation, -1)) - bytes.Count(r.Notation, []byte("part rows : DocumentQueries::Table {"))
			var identified int
			for id := range ids {
				if !heldByBlock.MatchString(id) {
					identified++
				}
			}
			if identified == 0 || identified != parts {
				t.Fatalf("%d ids for %d sections and blocks", identified, parts)
			}
			again := migrateProject(t, fixtureWith(t, fixture), "p")
			if !maps.Equal(ids, blockIDs(t, again.Notation)) {
				t.Errorf("a second migration writes other ids")
			}
		})
	}
}

// A block keeps its id when its figures are exposed in another order, though its name moves,
// and when its Document, its section's view or its diagram is renamed.
func TestBlockIdsFollowTheirSourceNotTheirPlaceOrName(t *testing.T) {
	const modes = `<packagedElement xmi:type="uml:Dependency" xmi:id="_expose_behaviors_modes" client="_view_behaviors" supplier="_diag_modes"/>`
	const prime = `<packagedElement xmi:type="uml:Dependency" xmi:id="_expose_behaviors_prime" client="_view_behaviors" supplier="_diag_prime"/>`
	base := blockIDs(t, migrateProject(t, fixtureWith(t, "figures"), "p").Notation)
	const first, second = "_doc_plant-document-_doc_behaviors-section-_figures_image-_diag_modes-diagram",
		"_doc_plant-document-_doc_behaviors-section-_figures_image-_diag_prime-diagram"
	if !strings.HasSuffix(base[first], "::diagram") || !strings.HasSuffix(base[second], "::'diagram 2'") {
		t.Fatalf("figures = %q, %q", base[first], base[second])
	}

	swapped := blockIDs(t, migrateProject(t, fixtureWith(t, "figures", modes, "<!--modes-->", prime, prime+modes), "p").Notation)
	if !slices.Equal(slices.Sorted(maps.Keys(base)), slices.Sorted(maps.Keys(swapped))) {
		t.Errorf("another order of the exposes writes other ids")
	}
	if !strings.HasSuffix(swapped[first], "::'diagram 2'") || !strings.HasSuffix(swapped[second], "::diagram") {
		t.Errorf("swapped figures = %q, %q", swapped[first], swapped[second])
	}

	renamed := blockIDs(t, migrateProject(t, fixtureWith(t, "figures",
		`xmi:id="_doc_plant" name="Plant Handbook"`, `xmi:id="_doc_plant" name="Works Manual"`,
		`xmi:id="_view_behaviors" name="Behaviors"`, `xmi:id="_view_behaviors" name="Conduct"`,
		`xmi:id="_diag_modes" name="Pump Modes"`, `xmi:id="_diag_modes" name="Modes"`), "p").Notation)
	if !slices.Equal(slices.Sorted(maps.Keys(base)), slices.Sorted(maps.Keys(renamed))) {
		t.Errorf("a rename writes other ids")
	}
	if want := "Model::'Plant Documents'::'Works Manual Document'::Conduct::diagram"; renamed[first] != want {
		t.Errorf("renamed figure = %q, want %s", renamed[first], want)
	}
}

// The sections a looping node writes, one per element, and the blocks inside them take the
// element's xmi:id, so each keeps its id when the elements change order or name.
func TestBlockIdsOfALoopPassTakeItsElementsId(t *testing.T) {
	const coll = `<ownedAttribute xmi:type="uml:Property" xmi:id="_prop_coll" name="collimator" type="_blk_coll" aggregation="composite"/>`
	const mirror = `<ownedAttribute xmi:type="uml:Property" xmi:id="_prop_mirror" name="mirror" type="_blk_mirror" aggregation="composite"/>`
	want := func(mirrorName string) map[string]string {
		const per = "Model::Observatory::Documents::'Interface Control Document Document'::'Per Part'::"
		return map[string]string{
			"_doc_icd-document-_doc_per-section-_prop_coll-_per_call-section":                  per + "collimator",
			"_doc_icd-document-_doc_per-section-_prop_coll-_per_call-section-_one_list-list":   per + "collimator::list",
			"_doc_icd-document-_doc_per-section-_prop_mirror-_per_call-section":                per + mirrorName,
			"_doc_icd-document-_doc_per-section-_prop_mirror-_per_call-section-_one_list-list": per + mirrorName + "::list",
		}
	}
	wantBlockIDs(t, migrateProject(t, fixtureWith(t, "docgen_columns"), "p").Notation, want("mirror"))
	wantBlockIDs(t, migrateProject(t, fixtureWith(t, "docgen_columns", coll, "<!--coll-->", mirror, mirror+coll), "p").Notation, want("mirror"))
	wantBlockIDs(t, migrateProject(t, fixtureWith(t, "docgen_columns",
		`xmi:id="_prop_mirror" name="mirror"`, `xmi:id="_prop_mirror" name="primary"`), "p").Notation, want("primary"))
}

// One view class placed twice in a Document writes two sections, each identified by the
// property that places it, and what a section holds by that section.
func TestAViewPlacedTwiceInADocumentIsIdentifiedByItsProperty(t *testing.T) {
	const placed = `<ownedAttribute xmi:type="uml:Property" xmi:id="_doc_behaviors" name="behaviors" type="_view_behaviors" aggregation="composite"/>`
	r := migrateProject(t, fixtureWith(t, "figures", placed, placed+`
          <ownedAttribute xmi:type="uml:Property" xmi:id="_doc_again" name="again" type="_view_behaviors" aggregation="composite"/>`), "p")
	wantClean(t, "figures.sysml", r)
	const doc = "Model::'Plant Documents'::'Plant Handbook Document'::"
	wantBlockIDs(t, r.Notation, map[string]string{
		"_doc_plant-document-_doc_behaviors-section":                                    doc + "Behaviors",
		"_doc_plant-document-_doc_again-section":                                        doc + "'Behaviors 2'",
		"_doc_plant-document-_doc_behaviors-section-_figures_image-_diag_modes-diagram": doc + "Behaviors::diagram",
		"_doc_plant-document-_doc_again-section-_figures_image-_diag_modes-diagram":     doc + "'Behaviors 2'::diagram",
	})
}

// A section's or a block's id gives way to an element that writes it as its xmi:id; the ids
// of the others, those inside the section too, stand.
func TestBlockIdGivesWayToAnElementsXMIID(t *testing.T) {
	const class = `<packagedElement xmi:type="uml:Class" xmi:id="_doc_plant" name="Plant Handbook">`
	const section = "_doc_plant-document-_doc_behaviors-section"
	r := migrateProject(t, fixtureWith(t, "figures", class,
		`<packagedElement xmi:type="uml:Class" xmi:id="`+section+`" name="Clash"/>
        `+class), "p")
	wantClean(t, "figures.sysml", r)
	ids := blockIDs(t, r.Notation)
	if want := "Model::'Plant Documents'::Clash"; ids[section] != want {
		t.Errorf("%s identifies %q, want %s", section, ids[section], want)
	}
	if n := strings.Count(string(r.Notation), `id = "`+section+`"`); n != 1 {
		t.Errorf("%s is written %d times", section, n)
	}
	if ids[section+"-_figures_image-_diag_modes-diagram"] == "" {
		t.Errorf("the section's figure lost its id: %v", ids)
	}
	wantNote(t, r, "_doc_plant", migrate.Mapped, "no identity is written for Model::'Plant Documents'::'Plant Handbook Document'::Behaviors: "+
		section+" is the xmi:id of another element")
}

// The sections and blocks are identified only inside a Document that keeps its own id: none
// where an element writes the Document's, or where the class's own identity is taken back.
func TestBlockIdsGoWithTheirDocumentsIdentity(t *testing.T) {
	const class = `<packagedElement xmi:type="uml:Class" xmi:id="_doc_plant" name="Plant Handbook">`
	for name, data := range map[string][]byte{
		"the Document's id is an element's": fixtureWith(t, "figures", class,
			`<packagedElement xmi:type="uml:Class" xmi:id="_doc_plant-document" name="Clash"/>
        `+class),
		"the class's id is taken back": bytes.ReplaceAll(fixtureWith(t, "figures", class,
			`<packagedElement xmi:type="uml:Class" name="Ghost"/>
        `+class), []byte(`"_doc_plant"`), []byte(`"Model__Plant_20Documents__Ghost"`)),
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, data, "p")
			wantClean(t, "figures.sysml", r)
			wantLine(t, r.Notation, "part def 'Plant Handbook Document' :> DocumentQueries::Document {")
			for id, decl := range blockIDs(t, r.Notation) {
				if strings.Contains(decl, "'Plant Handbook Document'") {
					t.Errorf("%s is written for %s", id, decl)
				}
			}
		})
	}
}

// Two sections whose chains of xmi:ids spell one id take none, under a note each; no id is
// ever written for two declarations.
func TestSectionsMakingOneIdTakeNone(t *testing.T) {
	const placed = `<ownedAttribute xmi:type="uml:Property" xmi:id="_doc_behaviors" name="behaviors" type="_view_behaviors" aggregation="composite"/>`
	const general = `<generalization xmi:type="uml:Generalization" xmi:id="_gen_behaviors" general="_vp_figures"/>`
	r := migrateProject(t, fixtureWith(t, "figures", placed, placed+`
          <ownedAttribute xmi:type="uml:Property" xmi:id="_doc_behaviors-section-_x" name="more" type="_view_pictures" aggregation="composite"/>`,
		general, general+`
        <ownedAttribute xmi:type="uml:Property" xmi:id="_x" name="inner" type="_view_shown" aggregation="composite"/>`), "p")
	wantClean(t, "figures.sysml", r)
	const id = "_doc_plant-document-_doc_behaviors-section-_x-section"
	ids := blockIDs(t, r.Notation)
	if decl, written := ids[id]; written {
		t.Errorf("%s is written for %s", id, decl)
	}
	if ids["_doc_plant-document-_doc_behaviors-section"] == "" {
		t.Errorf("the section beside them lost its id: %v", ids)
	}
	const doc = "Model::'Plant Documents'::'Plant Handbook Document'::"
	for _, section := range []string{"Behaviors::Shown", "Pictures"} {
		wantNote(t, r, "_doc_plant", migrate.Mapped,
			"no identity is written for "+doc+section+": "+id+" is made of another section or block as well")
	}
}

// An id taken back for being the id derived for a declaration goes alone when it is a
// section's and takes every section and block with it when it is the Document's.
func TestBlockIdsTakenBackOnceTheNotationIsWhole(t *testing.T) {
	const class = `<packagedElement xmi:type="uml:Class" xmi:id="_doc_plant" name="Plant Handbook">`
	const made = "Model__Plant_20Documents__Foo-document"
	for name, c := range map[string]struct {
		ghost string
		kept  bool
	}{
		"a section's":    {"Foo-document-beh-section", true},
		"the Document's": {"Foo-document", false},
	} {
		t.Run(name, func(t *testing.T) {
			data := fixtureWith(t, "figures", class, `<packagedElement xmi:type="uml:Class" name="`+c.ghost+`"/>
        `+class)
			data = bytes.ReplaceAll(data, []byte(`"_doc_plant"`), []byte(`"Model__Plant_20Documents__Foo"`))
			data = bytes.ReplaceAll(data, []byte(`"_doc_behaviors"`), []byte(`"beh"`))
			r := migrateProject(t, data, "p")
			wantClean(t, "figures.sysml", r)
			ids := blockIDs(t, r.Notation)
			wantNoMadeIdentity(t, r.Notation, "Model__Plant_20Documents__"+c.ghost)
			if _, kept := ids[made+"-beh-section-_figures_image-_diag_modes-diagram"]; kept != c.kept {
				t.Errorf("the figure's id is written: %v, want %v", kept, c.kept)
			}
			if _, kept := ids[made+"-_doc_pictures-section"]; kept != c.kept {
				t.Errorf("the other section's id is written: %v, want %v", kept, c.kept)
			}
			if c.kept != bytes.Contains(r.Notation, []byte(`id = "`+made+`"`)) {
				t.Errorf("the Document's id is written: %v, want %v", !c.kept, c.kept)
			}
			wantNote(t, r, "Model__Plant_20Documents__Foo", migrate.Mapped,
				"the identity Model__Plant_20Documents__"+c.ghost+" made of its xmi:id is not written: it is the id of Model::Plant Documents::"+c.ghost+" as well")
			if n := strings.Count(entriesFor(r, "Model__Plant_20Documents__Foo")[0].Note, "made of its xmi:id is not written"); n != 1 {
				t.Errorf("%d ids are noted as taken back", n)
			}
		})
	}
}

// A block's id that the Table of a table diagram makes as well is written for neither.
func TestBlockIdMadeOfATableDiagramAsWellIsWrittenForNeither(t *testing.T) {
	const id = "_doc_report-document-_doc_inventory-section-_titled_image-_diag_pumps"
	data := bytes.ReplaceAll(fixtureWith(t, "table_figures"), []byte("_diag_blocks"), []byte(id))
	r := migrateProject(t, data, "p")
	wantClean(t, "table_figures.sysml", r)
	wantNoMadeIdentity(t, r.Notation, id+"-table")
	ids := blockIDs(t, r.Notation)
	if ids[id+"-caption"] == "" || ids[id+"-document"] == "" {
		t.Errorf("the ids beside it are lost: %v", ids)
	}
}

// The calculation a Table, a List or a queried Paragraph holds takes its block's id and its
// own name, and none where its block's id gives way.
func TestBlockCalculationTakesItsBlocksId(t *testing.T) {
	const doc = "Model::Observatory::Documents::'Interface Control Document Document'::"
	const table, list = "_doc_icd-document-_doc_totals-section-_tot_each-table",
		"_doc_icd-document-_doc_per-section-_prop_coll-_per_call-section-_one_list-list"
	r := migrateProject(t, fixtureWith(t, "docgen_columns"), "p")
	wantClean(t, "docgen_columns.sysml", r)
	wantBlockIDs(t, r.Notation, map[string]string{
		table + "-rows": doc + "'Interface Totals'::'table 2'::rows",
		list + "-items": doc + "'Per Part'::collimator::list::items",
	})
	wantBlockIDs(t, migrateProject(t, fixtureWith(t, "documents"), "p").Notation, map[string]string{
		"_doc_handbook-document-_doc_reqs-section-_reqs_texts-paragraph-values": "Model::'Fleet Documents'::'Fleet Handbook Document'::Requirements::'paragraph 2'::values",
	})

	const class = `<packagedElement xmi:type="uml:Class" xmi:id="_doc_icd" name="Interface Control Document">`
	r = migrateProject(t, fixtureWith(t, "docgen_columns", class,
		`<packagedElement xmi:type="uml:Class" xmi:id="`+table+`" name="Clash"/>
        `+class), "p")
	wantClean(t, "docgen_columns.sysml", r)
	ids := blockIDs(t, r.Notation)
	if strings.Contains(ids[table], "Document'") || ids[table+"-rows"] != "" {
		t.Errorf("%s identifies %q and its rows %q", table, ids[table], ids[table+"-rows"])
	}
	if ids[list+"-items"] == "" {
		t.Errorf("the items of another block lost their id")
	}
}

// A captioned figure of a diagram with two table definitions writes a Table and a caption
// for each, and each of the four takes the id of its definition.
func TestCaptionsOfADiagramsTablesTakeTheirDefinitionsId(t *testing.T) {
	const pumps = `  <MagicDraw_Profile:InstanceTable xmi:id="_tbl_pumps"`
	r := migrateProject(t, fixtureWith(t, "table_figures", pumps,
		`  <MagicDraw_Profile:DiagramTable xmi:id="_tbl_pumps_too" base_Diagram="_diag_pumps" scope="_pkg_inventory" includeSubtypesOfRowTypes="true">
    <rowElementType href="http://www.omg.org/spec/SysML/20181001/SysML.xmi#SysML.Block"/>
    <columnIds>QPROP:Element:name</columnIds>
  </MagicDraw_Profile:DiagramTable>
`+pumps), "p")
	wantClean(t, "table_figures.sysml", r)
	const figure = "_doc_report-document-_doc_inventory-section-_titled_image-_diag_pumps-"
	ids := blockIDs(t, r.Notation)
	for _, id := range []string{"_tbl_pumps-table", "_tbl_pumps-caption", "_tbl_pumps_too-table", "_tbl_pumps_too-caption"} {
		if !strings.Contains(ids[figure+id], "'Plant Report Document'::Inventory::") {
			t.Errorf("%s identifies %q", figure+id, ids[figure+id])
		}
	}
	if es := entriesFor(r, "_doc_report"); len(es) != 1 || strings.Contains(es[0].Note, "no identity is written") {
		t.Errorf("entries = %+v", es)
	}
}
