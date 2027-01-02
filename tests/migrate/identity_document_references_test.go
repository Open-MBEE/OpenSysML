package migrate_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

// documentReferences are the reference usages the fixtures' Documents reach their figures
// through, each with the id made of the «Document» class's xmi:id and its definition's.
var documentReferences = []struct{ fixture, fqn, id string }{
	{"collectors", "Yard::Yard Handbook::Yard Handbook Document::gantry", "_doc_handbook-document-_blk_gantry-reference"},
	{"collectors", "Yard::Yard Handbook::Yard Handbook Document::crane", "_doc_handbook-document-_blk_crane-reference"},
	{"collectors", "Yard::Yard Handbook::Yard Handbook Document::unnamed", "_doc_handbook-document-_blk_draft-reference"},
	{"collectors", "Yard::Yard Handbook::Yard Handbook Document::sketchy", "_doc_handbook-document-_blk_sketchy-reference"},
	{"documents", "Model::Fleet Documents::Fleet Brief Document::parts Method", "_doc_brief-document-_act_parts-reference"},
	{"documents", "Model::Fleet Documents::Fleet Brief Document::truck", "_doc_brief-document-_blk_truck-reference"},
	{"figures", "Model::Plant Documents::Plant Handbook Document::modes", "_doc_plant-document-_sm_modes-reference"},
	{"figures", "Model::Plant Documents::Plant Handbook Document::prime", "_doc_plant-document-_act_prime-reference"},
	{"stereotype_filters", "Depot::Depot Handbook::Depot Handbook Document::pump", "_doc_handbook-document-_blk_pump-reference"},
	{"stereotype_filters", "Depot::Depot Handbook::Depot Handbook Document::valve", "_doc_handbook-document-_blk_valve-reference"},
	{"stereotype_filters", "Depot::Depot Handbook::Depot Handbook Document::tank", "_doc_handbook-document-_blk_tank-reference"},
}

// documentReference matches a reference usage a Document declares of a definition.
var documentReference = regexp.MustCompile(`(?m)^ {12}ref (?:'[^']*'|\w+) : [^;=]+;$`)

// Every reference usage a Document declares to reach a definition's views takes an id made of
// the class's xmi:id and the definition's, once, the same on a second migration.
func TestDocumentReferenceTakesAnIdMadeOfItsClassAndItsDefinition(t *testing.T) {
	notations := map[string][]byte{}
	for _, c := range documentReferences {
		if notations[c.fixture] == nil {
			r := migrateProject(t, fixtureWith(t, c.fixture), "p")
			wantClean(t, c.fixture+".sysml", r)
			wantConvertsWithDistinctIds(t, r)
			notations[c.fixture] = r.Notation
			if again := migrateProject(t, fixtureWith(t, c.fixture), "p"); !bytes.Equal(again.Notation, r.Notation) {
				t.Errorf("%s: a second migration writes another notation", c.fixture)
			}
			declared := len(documentReference.FindAll(r.Notation, -1))
			if made := bytes.Count(r.Notation, []byte(`-reference";`)); made == 0 || made != declared {
				t.Errorf("%s: %d ids for %d references", c.fixture, made, declared)
			}
		}
		table, idx := identityTable(t, notations[c.fixture])
		wantIdentity(t, table, idx, c.fqn, c.id, "p")
	}
}

// A reference keeps its id when its definition, and with it the reference, is renamed, and
// when its Document is.
func TestDocumentReferenceIdFollowsItsDefinitionNotItsName(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "figures",
		`xmi:id="_sm_modes" name="Modes"`, `xmi:id="_sm_modes" name="Phases"`,
		`xmi:id="_doc_plant" name="Plant Handbook"`, `xmi:id="_doc_plant" name="Works Manual"`), "p")
	wantClean(t, "figures.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Plant Documents::Works Manual Document::phases", "_doc_plant-document-_sm_modes-reference", "p")
	wantIdentity(t, table, idx, "Model::Plant Documents::Works Manual Document::prime", "_doc_plant-document-_act_prime-reference", "p")
	wantConvertsWithDistinctIds(t, r)
}

// A reference's id gives way, with a note on the class's entry, to an element that writes it.
func TestDocumentReferenceIdGivesWay(t *testing.T) {
	const class = `<packagedElement xmi:type="uml:Class" xmi:id="_doc_plant" name="Plant Handbook">`
	r := migrateProject(t, fixtureWith(t, "figures", class,
		`<packagedElement xmi:type="uml:Class" xmi:id="_doc_plant-document-_sm_modes-reference" name="Clash"/>
      `+class), "p")
	wantClean(t, "figures.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Plant Documents::Clash", "_doc_plant-document-_sm_modes-reference", "p")
	wantIdentity(t, table, idx, "Model::Plant Documents::Plant Handbook Document::prime", "_doc_plant-document-_act_prime-reference", "p")
	var noted bool
	for _, e := range entriesFor(r, "_doc_plant") {
		noted = noted || strings.Contains(e.Note, "no identity is written for Model::'Plant Documents'::'Plant Handbook Document'::modes: "+
			"_doc_plant-document-_sm_modes-reference is the xmi:id of another element")
	}
	if !noted {
		t.Errorf("entries = %+v", entriesFor(r, "_doc_plant"))
	}
	wantConvertsWithDistinctIds(t, r)
}

// A reference takes no id where the Document's own is not written, where its definition's
// xmi:id cannot be part of one, or without a project id; the Document's others keep theirs.
func TestDocumentReferenceIdGoesWithItsDocumentAndItsDefinition(t *testing.T) {
	r := migrateProject(t, bytes.ReplaceAll(fixtureWith(t, "figures"), []byte(`"_doc_plant"`), []byte(`"_doc_plant:x"`)), "p")
	if bytes.Contains(r.Notation, []byte(`-reference";`)) {
		t.Errorf("a reference is identified though its Document is not:\n%s", r.Notation)
	}
	wantConvertsWithDistinctIds(t, r)

	r = migrateProject(t, bytes.ReplaceAll(fixtureWith(t, "figures"), []byte(`"_sm_modes"`), []byte(`"_sm_modes:x"`)), "p")
	wantNoMadeIdentity(t, r.Notation, "_doc_plant-document-_sm_modes:x-reference")
	wantNoMadeIdentity(t, r.Notation, "_doc_plant-document-_sm_modes-reference")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Plant Documents::Plant Handbook Document::prime", "_doc_plant-document-_act_prime-reference", "p")
	wantConvertsWithDistinctIds(t, r)

	for _, c := range documentReferences {
		if c.fixture == "figures" {
			wantNoMadeIdentity(t, migrateProject(t, fixtureWith(t, "figures"), "").Notation, c.id)
		}
	}
}
