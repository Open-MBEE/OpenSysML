package migrate_test

import (
	"bytes"
	"strings"
	"testing"
)

// joinedUsages are usages the migrator writes of a definition for a connection to join, each
// with the id made of that definition's xmi:id.
var joinedUsages = []struct{ fixture, fqn, id string }{
	{"association_end_layout", "Model::Blocks::engine", "_blk_engine-joined"},
	{"association_end_layout", "Model::Blocks::vehicle", "_blk_vehicle-joined"},
	{"adjunct_properties", "Model::run", "_run-joined"},
	{"adjunct_properties", "Model::fill", "_fill-joined"},
	{"adjunct_properties", "Model::pump", "_pump-joined"},
	{"anonymous_associations", "Model::Fleet::garage", "_garage-joined"},
	{"anonymous_associations", "Model::Fleet::console", "_console-joined"},
	{"association_qualifiers", "Model::a", "_a-joined"},
	{"diagram_edges", "Model::Structure::component", "_blk_component-joined"},
}

// A part, action or occurrence usage written of a definition for a connection to join takes
// an id made of the definition's xmi:id, the same on a second migration.
func TestJoinedUsageTakesAnIdMadeOfItsDefinitionsXMIID(t *testing.T) {
	notations := map[string][]byte{}
	for _, c := range joinedUsages {
		if notations[c.fixture] == nil {
			notations[c.fixture] = migrateProject(t, fixtureWith(t, c.fixture), "p").Notation
			if again := migrateProject(t, fixtureWith(t, c.fixture), "p"); !bytes.Equal(notations[c.fixture], again.Notation) {
				t.Errorf("a second migration of %s writes another notation", c.fixture)
			}
		}
		table, idx := identityTable(t, notations[c.fixture])
		wantIdentity(t, table, idx, c.fqn, c.id, "p")
		if n := bytes.Count(notations[c.fixture], []byte(`id = "`+c.id+`"`)); n != 1 {
			t.Errorf("%s is written %d times in %s", c.id, n, c.fixture)
		}
	}
}

// The id follows a rename of the definition, and stands under the name the usage takes
// beside a member of the package that already has the definition's.
func TestJoinedUsageIdFollowsARename(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "association_end_layout",
		`xmi:id="_blk_engine" name="Engine"`, `xmi:id="_blk_engine" name="Motor"`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Blocks::motor", "_blk_engine-joined", "p")
	wantIdentity(t, table, idx, "Model::Blocks::vehicle", "_blk_vehicle-joined", "p")

	const at = `<packagedElement xmi:type="uml:Class" xmi:id="_blk_piston"`
	named := `<packagedElement xmi:type="uml:Class" xmi:id="_named" name="engine"/>
      `
	r = migrateProject(t, fixtureWith(t, "association_end_layout", at, named+at), "p")
	table, idx = identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Blocks::engine", "_named", "p")
	wantIdentity(t, table, idx, "Model::Blocks::engine 2", "_blk_engine-joined", "p")
}

// A made id gives way, with a note, to an xmi:id the document writes.
func TestJoinedUsageIdGivesWay(t *testing.T) {
	for _, c := range []struct{ fixture, at, of, fqn string }{
		{"association_end_layout", `<packagedElement xmi:type="uml:Class" xmi:id="_blk_piston"`, "_blk_engine", "Model::Blocks::engine"},
		{"adjunct_properties", `<packagedElement xmi:type="uml:Activity" xmi:id="_run"`, "_run", "Model::run"},
	} {
		t.Run(c.of, func(t *testing.T) {
			taker := c.of + "-joined"
			class := `<packagedElement xmi:type="uml:Class" xmi:id="` + taker + `" name="Taker"/>
      `
			r := migrateProject(t, fixtureWith(t, c.fixture, c.at, class+c.at), "p")
			if n := bytes.Count(r.Notation, []byte(`id = "`+taker+`"`)); n != 1 {
				t.Errorf("%s is written %d times", taker, n)
			}
			if !bytes.Contains(r.Notation, []byte(`id = "`+c.of+`"`)) {
				t.Errorf("%s is not written", c.of)
			}
			var noted bool
			for _, e := range entriesFor(r, c.of) {
				noted = noted || strings.Contains(e.Note, "no identity is written for "+c.fqn+": "+taker+" is the xmi:id of another element")
			}
			if !noted {
				t.Errorf("entries = %+v", entriesFor(r, c.of))
			}
		})
	}
}

// A joined usage takes no id where its definition's own xmi:id is not written; none is
// written without a project id.
func TestJoinedUsageIdGoesWithItsDefinitions(t *testing.T) {
	for _, c := range joinedUsages {
		of := strings.TrimSuffix(c.id, "-joined")
		data := bytes.ReplaceAll(fixtureWith(t, c.fixture), []byte(`"`+of+`"`), []byte(`"`+of+`:x"`))
		r := migrateProject(t, data, "p")
		if bytes.Contains(r.Notation, []byte(of+":x")) {
			t.Errorf("%s:x is written as an identity:\n%s", of, r.Notation)
		}
		wantNoMadeIdentity(t, r.Notation, c.id)
		wantNoMadeIdentity(t, migrateProject(t, fixtureWith(t, c.fixture), "").Notation, c.id)
	}
}

// An activity that is its class's classifier behavior and that a connection joins has two
// usages, each with its own id: the class's takes `-usage`, the package's `-joined`.
func TestJoinedUsageOfAClassifierBehaviorKeepsBothIds(t *testing.T) {
	const at = `<packagedElement xmi:type="uml:Activity" xmi:id="_fill" name="Fill"/>`
	rig := `<packagedElement xmi:type="uml:Class" xmi:id="_rig" name="Rig" classifierBehavior="_spin">
      <ownedBehavior xmi:type="uml:Activity" xmi:id="_spin" name="Spin"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Association" xmi:id="_spinTank" name="Drains" memberEnd="_stA _stB">
      <ownedEnd xmi:type="uml:Property" xmi:id="_stA" name="spin" type="_spin" association="_spinTank"/>
      <ownedEnd xmi:type="uml:Property" xmi:id="_stB" name="tank" type="_tank" association="_spinTank"/>
    </packagedElement>
    `
	r := migrateProject(t, fixtureWith(t, "adjunct_properties", at, rig+at), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rig::Spin", "_spin", "p")
	wantIdentity(t, table, idx, "Model::Rig::spin", "_spin-usage", "p")
	wantIdentity(t, table, idx, "Model::spin", "_spin-joined", "p")
	wantIdentity(t, table, idx, "Model::drains", "_spinTank-usage", "p")
	for _, e := range r.Report.Entries {
		if strings.Contains(e.Note, "no identity is written") || strings.Contains(e.Note, "made of its xmi:id is not written") {
			t.Errorf("%s notes %q", e.ID, e.Note)
		}
	}
}
