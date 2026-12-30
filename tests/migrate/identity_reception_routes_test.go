package migrate_test

import (
	"bytes"
	"strings"
	"testing"
)

// receptionRouteMembers are members of the accept loops written for a reception of the
// heater fixture, each with the id made of the reception's xmi:id.
var receptionRouteMembers = []struct{ fqn, id string }{
	{"Model::Heater::setLevel::receive", "_rcvSet-receive"},
	{"Model::Heater::setLevel::receive::setLevel", "_rcvSet-payload"},
	{"Model::Heater::setLevel::run", "_rcvSet-run"},
	{"Model::Heater::setLevel::receive via rx", "_rcvSet-receive-via-_rx"},
	{"Model::Heater::setLevel::receive via rx::setLevel via rx", "_rcvSet-payload-via-_rx"},
	{"Model::Heater::setLevel::run via rx", "_rcvSet-run-via-_rx"},
	{"Model::Heater::Reset::receive", "_rcvReset-receive"},
	{"Model::Heater::Reset::receive::reset", "_rcvReset-payload"},
	{"Model::Heater::onNudge::receive", "_rcvNudge-receive"},
	{"Model::Heater::onNudge::receive::nudge2", "_rcvNudge-payload"},
	{"Model::Heater::onNudge::run", "_rcvNudge-run"},
}

// The accept, its payload and the performed method of each accept loop of a reception take
// ids made of the reception's xmi:id, and of the port's for a loop via a port.
func TestReceptionRouteMemberTakesAnIdMadeOfTheReceptionsXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "heater_receptions"), "p")
	if again := migrateProject(t, fixtureWith(t, "heater_receptions"), "p"); !bytes.Equal(r.Notation, again.Notation) {
		t.Error("a second migration writes another notation")
	}
	table, idx := identityTable(t, r.Notation)
	for _, c := range receptionRouteMembers {
		wantIdentity(t, table, idx, c.fqn, c.id, "p")
		if n := bytes.Count(r.Notation, []byte(`id = "`+c.id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", c.id, n)
		}
	}
	wantNoMadeIdentity(t, r.Notation, "_rcvReset-run")
	wantEveryMadeIdentityWritten(t, r)
}

// The ids follow a rename of the reception and of the port a loop accepts via.
func TestReceptionRouteMemberIdFollowsARename(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "heater_receptions",
		`xmi:id="_rcvSet" name="SetLevel"`, `xmi:id="_rcvSet" name="Level"`,
		`xmi:id="_rx" name="rx"`, `xmi:id="_rx" name="inbox"`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Heater::level 2::receive", "_rcvSet-receive", "p")
	wantIdentity(t, table, idx, "Model::Heater::level 2::run via inbox", "_rcvSet-run-via-_rx", "p")
	wantIdentity(t, table, idx, "Model::Heater::level 2::receive via inbox::setLevel via inbox", "_rcvSet-payload-via-_rx", "p")
}

// A made id gives way, with a note, to an xmi:id the document writes; the others stand.
func TestReceptionRouteMemberIdGivesWay(t *testing.T) {
	const at = `<packagedElement xmi:type="uml:Class" xmi:id="_heater"`
	for _, taker := range []string{"_rcvSet-receive", "_rcvSet-run-via-_rx", "_rcvNudge-payload"} {
		t.Run(taker, func(t *testing.T) {
			class := `<packagedElement xmi:type="uml:Class" xmi:id="` + taker + `" name="Taker"/>
    `
			r := migrateProject(t, fixtureWith(t, "heater_receptions", at, class+at), "p")
			if n := bytes.Count(r.Notation, []byte(`id = "`+taker+`"`)); n != 1 {
				t.Errorf("%s is written %d times", taker, n)
			}
			of := taker[:strings.Index(taker, "-")]
			var noted bool
			for _, e := range entriesFor(r, of) {
				noted = noted || strings.Contains(e.Note, taker+" is the xmi:id of another element")
			}
			if !noted {
				t.Errorf("entries = %+v", entriesFor(r, of))
			}
			if !bytes.Contains(r.Notation, []byte(`id = "_rcvSet-payload"`)) {
				t.Error("_rcvSet-payload is not written")
			}
		})
	}
}

// The members take no id where the reception's own xmi:id is not written, and none is
// written without a project id.
func TestReceptionRouteMemberIdGoesWithTheReceptions(t *testing.T) {
	data := bytes.ReplaceAll(fixtureWith(t, "heater_receptions"), []byte(`"_rcvSet"`), []byte(`"_rcvSet:x"`))
	r := migrateProject(t, data, "p")
	bare := migrateProject(t, fixtureWith(t, "heater_receptions"), "")
	for _, c := range receptionRouteMembers {
		if strings.HasPrefix(c.id, "_rcvSet-") {
			wantNoMadeIdentity(t, r.Notation, c.id)
			wantNoMadeIdentity(t, r.Notation, strings.Replace(c.id, "_rcvSet", "_rcvSet:x", 1))
		}
		wantNoMadeIdentity(t, bare.Notation, c.id)
	}
	if !bytes.Contains(r.Notation, []byte(`id = "_rcvNudge-run"`)) {
		t.Error("_rcvNudge-run is not written beside a reception whose id is not")
	}
}

// A reception whose xmi:id is taken back (it is the owning-membership id of a block) leaves
// its accept loops' members without ids, those via a port included.
func TestReceptionRouteMemberIdGoesWithATakenBackReceptions(t *testing.T) {
	data := bytes.ReplaceAll(fixtureWith(t, "heater_receptions"), []byte(`"_rcvSet"`), []byte(`"_room_om"`))
	r := migrateProject(t, data, "p")
	wantNoMadeIdentity(t, r.Notation, "_room_om")
	for _, c := range receptionRouteMembers {
		if strings.HasPrefix(c.id, "_rcvSet-") {
			wantNoMadeIdentity(t, r.Notation, strings.Replace(c.id, "_rcvSet", "_room_om", 1))
		}
	}
	if !bytes.Contains(r.Notation, []byte(`id = "_rcvNudge-run"`)) {
		t.Error("_rcvNudge-run is not written beside a reception whose id is taken back")
	}
}

// A loop via a port whose xmi:id is not one an identity may be takes no ids; the loop from
// the object keeps its own.
func TestReceptionRouteViaAPortOfNoWrittenIdTakesNoId(t *testing.T) {
	data := bytes.ReplaceAll(fixtureWith(t, "heater_receptions"), []byte(`"_rx"`), []byte(`"_rx:x"`))
	r := migrateProject(t, data, "p")
	if bytes.Contains(r.Notation, []byte(`-via-`)) {
		t.Errorf("an id via the port is written:\n%s", r.Notation)
	}
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Heater::setLevel::receive", "_rcvSet-receive", "p")
	wantIdentity(t, table, idx, "Model::Heater::setLevel::run", "_rcvSet-run", "p")
}

// Two receptions accepting via one port, and one reception accepting via two ports, take ids
// that all differ: each is made of its reception's xmi:id and its port's.
func TestReceptionRouteMemberIdsOfTwoReceptionsAndTwoPortsDiffer(t *testing.T) {
	const link = `<ownedConnector xmi:type="uml:Connector" xmi:id="_roomLink">`
	aux := `<ownedConnector xmi:type="uml:Connector" xmi:id="_auxLink">
        <end xmi:type="uml:ConnectorEnd" xmi:id="_auxLink1" role="_tx" partWithPort="_roomT"/>
        <end xmi:type="uml:ConnectorEnd" xmi:id="_auxLink2" role="_aux" partWithPort="_roomH"/>
      </ownedConnector>
      `
	r := migrateProject(t, fixtureWith(t, "heater_receptions", link, aux+link), "p")
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range map[string]string{
		"Model::Heater::setLevel::receive":         "_rcvSet-receive",
		"Model::Heater::setLevel::receive via rx":  "_rcvSet-receive-via-_rx",
		"Model::Heater::setLevel::receive via aux": "_rcvSet-receive-via-_aux",
		"Model::Heater::setLevel::run via rx":      "_rcvSet-run-via-_rx",
		"Model::Heater::setLevel::run via aux":     "_rcvSet-run-via-_aux",
		"Model::Heater::stop::receive via rx":      "_rcvStop-receive-via-_rx",
		"Model::Heater::stop::receive via aux":     "_rcvStop-receive-via-_aux",
	} {
		wantIdentity(t, table, idx, fqn, id, "p")
		if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", id, n)
		}
	}
	wantEveryMadeIdentityWritten(t, r)
}

// The payload id made of a port whose xmi:id would be an id derived under a member's made id
// is not written, and the port's entry says so; the port and the member keep theirs.
func TestReceptionRouteMemberIdTakesBackAPayloadIdDerivedUnderIt(t *testing.T) {
	const at, end = `<packagedElement xmi:type="uml:Class" xmi:id="_heater"`, `</xmi:XMI>`
	block := `<packagedElement xmi:type="uml:Class" xmi:id="_b" name="Blk">
      <ownedAttribute xmi:type="uml:Port" xmi:id="_rcvSet-receive_p" name="feed" type="_speed" aggregation="composite"/>
    </packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_speed" name="Speed"/>
    `
	applied := `<sysml:Block xmi:id="_sb" base_Class="_b"/>
  <sysml:FlowPort xmi:id="_fp" base_Port="_rcvSet-receive_p" direction="out"/>
  `
	r := migrateProject(t, fixtureWith(t, "heater_receptions", at, block+at, end, applied+end), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Heater::setLevel::receive", "_rcvSet-receive", "p")
	wantIdentity(t, table, idx, "Model::Blk::feed", "_rcvSet-receive_p", "p")
	wantNoMadeIdentity(t, r.Notation, "_rcvSet-receive_p-payload")
	notes := ""
	for _, e := range entriesFor(r, "_rcvSet-receive_p") {
		notes += e.Note
	}
	const want = "the identity _rcvSet-receive_p-payload made of its xmi:id is not written: it is an expression-node id of Model::Heater::setLevel::receive"
	if !strings.Contains(notes, want) {
		t.Errorf("_rcvSet-receive_p notes = %q, want %q", notes, want)
	}
}

// A loop via a port whose own xmi:id is taken back (it is the owning-membership id of a block)
// still takes ids made of that xmi:id: they are told apart by it, not derived under it.
func TestReceptionRouteViaAPortWhoseIdIsTakenBackKeepsItsIds(t *testing.T) {
	data := bytes.ReplaceAll(fixtureWith(t, "heater_receptions"), []byte(`"_rx"`), []byte(`"_room_om"`))
	r := migrateProject(t, data, "p")
	wantNoMadeIdentity(t, r.Notation, "_room_om")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Heater::setLevel::receive via rx", "_rcvSet-receive-via-_room_om", "p")
	wantIdentity(t, table, idx, "Model::Heater::setLevel::receive via rx::setLevel via rx", "_rcvSet-payload-via-_room_om", "p")
	wantIdentity(t, table, idx, "Model::Heater::setLevel::run via rx", "_rcvSet-run-via-_room_om", "p")
	wantEveryMadeIdentityWritten(t, r)
}

// Two routes whose reception and port xmi:ids join to one made id (the ids themselves hold
// "-receive-via-") write it for neither, and a reception's entry says so; the others stand.
func TestReceptionRouteMemberIdsThatJoinToOneAreNotWritten(t *testing.T) {
	const link = `<ownedConnector xmi:type="uml:Connector" xmi:id="_roomLink">`
	aux := `<ownedConnector xmi:type="uml:Connector" xmi:id="_auxLink">
        <end xmi:type="uml:ConnectorEnd" xmi:id="_auxLink1" role="_tx" partWithPort="_roomT"/>
        <end xmi:type="uml:ConnectorEnd" xmi:id="_auxLink2" role="_q" partWithPort="_roomH"/>
      </ownedConnector>
      `
	data := fixtureWith(t, "heater_receptions", link, aux+link)
	for _, to := range [][2]string{
		{`"_rcvSet"`, `"_r"`}, {`"_rcvStop"`, `"_r-receive-via-_p"`},
		{`"_rx"`, `"_p-receive-via-_q"`}, {`"_aux"`, `"_q"`},
	} {
		data = bytes.ReplaceAll(data, []byte(to[0]), []byte(to[1]))
	}
	r := migrateProject(t, data, "p")
	const joined = "_r-receive-via-_p-receive-via-_q"
	wantNoMadeIdentity(t, r.Notation, joined)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Heater::setLevel::receive via aux", "_r-receive-via-_q", "p")
	wantIdentity(t, table, idx, "Model::Heater::setLevel::run via rx", "_r-run-via-_p-receive-via-_q", "p")
	wantIdentity(t, table, idx, "Model::Heater::stop", "_r-receive-via-_p", "p")
	notes := ""
	for _, id := range []string{"_r", "_r-receive-via-_p"} {
		for _, e := range entriesFor(r, id) {
			notes += e.Note
		}
	}
	if want := "the identity " + joined + " made of its xmi:id is not written: it is the id of Model::Heater::"; !strings.Contains(notes, want) {
		t.Errorf("notes = %q, want %q", notes, want)
	}
}
