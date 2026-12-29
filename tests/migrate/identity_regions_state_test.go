package migrate_test

import (
	"bytes"
	"strings"
	"testing"
)

// parallelStates are parallel states the migrator makes up to hold the several regions of a
// state or a state machine, each with the id made of that owner's xmi:id.
var parallelStates = []struct{ fixture, fqn, id string }{
	{"orthogonal_initials", "Model::Plant::Life::Donate::regions", "_donate-regions"},
	{"orthogonal_initials", "Model::Plant::Life::Nested::regions", "_nested-regions"},
	{"terminate_orthogonal", "Model::Machine::Run::regions", "_run-regions"},
	{"plant_states", "Model::Plant::Line::Both::regions", "_both-regions"},
	{"station_points", "Model::Station::Cycle::Sync::regions", "_sync-regions"},
}

// The parallel state made up for several regions takes an id made of their owner's xmi:id,
// the same on a second migration, with no made id noted as not written.
func TestParallelStateOfSeveralRegionsTakesAnIdMadeOfItsOwnersXMIID(t *testing.T) {
	for _, c := range parallelStates {
		r := migrateProject(t, fixtureWith(t, c.fixture), "p")
		if again := migrateProject(t, fixtureWith(t, c.fixture), "p"); !bytes.Equal(r.Notation, again.Notation) {
			t.Errorf("a second migration of %s writes another notation", c.fixture)
		}
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, c.fqn, c.id, "p")
		if n := bytes.Count(r.Notation, []byte(`id = "`+c.id+`"`)); n != 1 {
			t.Errorf("%s is written %d times in %s", c.id, n, c.fixture)
		}
		wantEveryMadeIdentityWritten(t, r)
	}
}

// A state machine that is its class's classifier behavior keeps the id of its usage beside
// the id of its parallel state.
func TestParallelStateIdStandsBesideAClassifierBehaviorsUsage(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "terminate_orthogonal"), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Machine::Run", "_run", "p")
	wantIdentity(t, table, idx, "Model::Machine::run", "_run-usage", "p")
	wantIdentity(t, table, idx, "Model::Machine::Run::regions", "_run-regions", "p")
}

// The id follows a rename of the owning state.
func TestParallelStateIdFollowsARename(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "orthogonal_initials", `xmi:id="_donate" name="Donate"`, `xmi:id="_donate" name="Give"`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Plant::Life::Give::regions", "_donate-regions", "p")
}

// The made id gives way, with a note, to an xmi:id the document writes; another state's stands.
func TestParallelStateIdGivesWay(t *testing.T) {
	const at = `<packagedElement xmi:type="uml:Class" xmi:id="_plant"`
	taker := `<packagedElement xmi:type="uml:Class" xmi:id="_donate-regions" name="Taker"/>
    `
	r := migrateProject(t, fixtureWith(t, "orthogonal_initials", at, taker+at), "p")
	if n := bytes.Count(r.Notation, []byte(`id = "_donate-regions"`)); n != 1 {
		t.Errorf("_donate-regions is written %d times", n)
	}
	var noted bool
	for _, e := range entriesFor(r, "_donate") {
		noted = noted || strings.Contains(e.Note, "_donate-regions is the xmi:id of another element")
	}
	if !noted {
		t.Errorf("entries = %+v", entriesFor(r, "_donate"))
	}
	if !bytes.Contains(r.Notation, []byte(`id = "_nested-regions"`)) {
		t.Error("_nested-regions is not written")
	}
}

// The parallel state takes no id where its owner's own xmi:id is not written; none is
// written without a project id.
func TestParallelStateIdGoesWithItsOwners(t *testing.T) {
	data := bytes.ReplaceAll(fixtureWith(t, "orthogonal_initials"), []byte(`"_donate"`), []byte(`"_donate:x"`))
	r := migrateProject(t, data, "p")
	wantNoMadeIdentity(t, r.Notation, "_donate-regions")
	wantNoMadeIdentity(t, r.Notation, "_donate:x-regions")
	if !bytes.Contains(r.Notation, []byte(`id = "_nested-regions"`)) {
		t.Error("_nested-regions is not written beside a state whose id is not")
	}
	for _, c := range parallelStates {
		wantNoMadeIdentity(t, migrateProject(t, fixtureWith(t, c.fixture), "").Notation, c.id)
	}
}

// Where the owning state already has a member named regions, the parallel state takes the
// numbered name and keeps the id made of its owner's xmi:id.
func TestParallelStateIdStandsUnderANumberedName(t *testing.T) {
	const at = `<region xmi:type="uml:Region" xmi:id="_da" name="da">`
	point := `<connectionPoint xmi:type="uml:Pseudostate" xmi:id="_cp" name="regions" kind="entryPoint"/>
            `
	r := migrateProject(t, fixtureWith(t, "orthogonal_initials", at, point+at), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Plant::Life::Donate::regions2", "_donate-regions", "p")
}

// The payload id made of a port whose xmi:id would be an id derived under the parallel state's
// made id is not written, and the port's entry says so; the port and the state keep theirs.
func TestParallelStateIdTakesBackAPayloadIdDerivedUnderIt(t *testing.T) {
	const at, end = `<packagedElement xmi:type="uml:Class" xmi:id="_plant"`, `</xmi:XMI>`
	block := `<packagedElement xmi:type="uml:Class" xmi:id="_b" name="Blk">
      <ownedAttribute xmi:type="uml:Port" xmi:id="_donate-regions_p" name="feed" type="_speed" aggregation="composite"/>
    </packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_speed" name="Speed"/>
    `
	applied := `<sysml:Block xmi:id="_sb" base_Class="_b"/>
  <sysml:FlowPort xmi:id="_fp" base_Port="_donate-regions_p" direction="out"/>
`
	r := migrateProject(t, fixtureWith(t, "orthogonal_initials", at, block+at, end, applied+end), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Plant::Life::Donate::regions", "_donate-regions", "p")
	wantIdentity(t, table, idx, "Model::Blk::feed", "_donate-regions_p", "p")
	wantNoMadeIdentity(t, r.Notation, "_donate-regions_p-payload")
	notes := ""
	for _, e := range entriesFor(r, "_donate-regions_p") {
		notes += e.Note
	}
	const want = "the identity _donate-regions_p-payload made of its xmi:id is not written: it is an expression-node id of Model::Plant::Life::Donate::regions"
	if !strings.Contains(notes, want) {
		t.Errorf("_donate-regions_p notes = %q, want %q", notes, want)
	}
}
