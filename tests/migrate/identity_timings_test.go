package migrate_test

import (
	"bytes"
	"strings"
	"testing"
)

// timingMembers are members written for the duration observations of acquisition.xmi: each
// observation's attribute and start attribute, and the stamp at each end of a node.
var timingMembers = []struct{ member, id string }{
	{"Time_Loop", "_span"},
	{"'Time_Loop start'", "_span-started"},
	{"Time_Between", "_between"},
	{"'Time_Between start'", "_between-started"},
	{"Time_Attempt", "_single"},
	{"'Time_Attempt start'", "_single-started"},
	{"stamp", "_set-start-stamp"},
	{"stamp3", "_set-end-stamp"},
	{"stamp4", "_found-start-stamp"},
	{"stamp2", "_found-end-stamp"},
	{"stamp10", "_final-start-stamp"},
}

const acquire = "Model::Observatory::acquire::"

// The attributes of a duration observation and the stamps beside its nodes take ids made of
// the observation's and the node's xmi:id, the same on a second migration.
func TestTimingMembersTakeIdsMadeOfTheObservationAndTheNode(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "acquisition"), "p")
	if again := migrateProject(t, fixtureWith(t, "acquisition"), "p"); !bytes.Equal(r.Notation, again.Notation) {
		t.Error("a second migration writes another notation")
	}
	table, idx := identityTable(t, r.Notation)
	for _, c := range timingMembers {
		wantIdentity(t, table, idx, acquire+strings.Trim(c.member, "'"), c.id, "p")
		if n := bytes.Count(r.Notation, []byte(`id = "`+c.id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", c.id, n)
		}
	}
	wantEveryMadeIdentityWritten(t, r)
}

// The ids follow a rename of the observation and of the node a stamp is beside.
func TestTimingMemberIdsFollowARename(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "acquisition",
		`xmi:id="_span" name="Time_Loop"`, `xmi:id="_span" name="Lap"`,
		`xmi:id="_set" name="first attempt"`, `xmi:id="_set" name="opening"`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, acquire+"Lap", "_span", "p")
	wantIdentity(t, table, idx, acquire+"Lap start", "_span-started", "p")
	wantIdentity(t, table, idx, acquire+"stamp", "_set-start-stamp", "p")
	wantIdentity(t, table, idx, acquire+"stamp3", "_set-end-stamp", "p")
}

// A made id gives way, with a note, to an xmi:id the document writes; the others stand.
func TestTimingMemberIdGivesWay(t *testing.T) {
	for id, source := range map[string]string{"_span-started": "_span", "_set-end-stamp": "_set"} {
		const at = `<packagedElement xmi:type="uml:Class" xmi:id="_obs"`
		taker := `<packagedElement xmi:type="uml:Class" xmi:id="` + id + `" name="Taker"/>
    `
		data := fixtureWith(t, "acquisition")
		if !bytes.Contains(data, []byte(at)) {
			t.Fatalf("the fixture has no %s", at)
		}
		r := migrateProject(t, bytes.Replace(data, []byte(at), []byte(taker+at), 1), "p")
		if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", id, n)
		}
		var noted bool
		for _, e := range entriesFor(r, source) {
			noted = noted || strings.Contains(e.Note, id+" is the xmi:id of another element")
		}
		if !noted {
			t.Errorf("entries = %+v", entriesFor(r, source))
		}
		for _, other := range []string{"_span", "_set-start-stamp", "_between-started"} {
			if !bytes.Contains(r.Notation, []byte(`id = "`+other+`"`)) {
				t.Errorf("%s is not written", other)
			}
		}
	}
}

// A stamp takes no id where its node's own xmi:id is not written, nor an observation's
// attributes where the observation's is not; none is written without a project id.
func TestTimingMemberIdGoesWithItsSources(t *testing.T) {
	data := fixtureWith(t, "acquisition")
	for _, id := range []string{"_set", "_span"} {
		data = bytes.ReplaceAll(data, []byte(`"`+id+`"`), []byte(`"`+id+`:x"`))
	}
	r := migrateProject(t, data, "p")
	for _, id := range []string{"_set-start-stamp", "_set:x-start-stamp", "_set-end-stamp", "_span", "_span:x", "_span-started", "_span:x-started", "_init-start-stamp"} {
		wantNoMadeIdentity(t, r.Notation, id)
	}
	if !bytes.Contains(r.Notation, []byte(`id = "_found-end-stamp"`)) || !bytes.Contains(r.Notation, []byte(`id = "_between-started"`)) {
		t.Error("the ids beside a source whose id is not written are not written")
	}
	wantEveryMadeIdentityWritten(t, r)
	bare := migrateProject(t, fixtureWith(t, "acquisition"), "").Notation
	for _, c := range timingMembers {
		wantNoMadeIdentity(t, bare, c.id)
	}
}
