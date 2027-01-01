package migrate_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// unnamedMessages strips the name of every message of the rig's interactions.
var unnamedMessages = regexp.MustCompile(`(<message xmi:type="uml:Message" xmi:id="_m\w+") name="\w+"`)

func wantNoIdentityNote(t *testing.T, r *migrate.Result, id string) {
	t.Helper()
	for _, e := range entriesFor(r, id) {
		if strings.Contains(e.Note, "not written as its identity") {
			t.Errorf("%s note = %q", id, e.Note)
		}
	}
}

// A message written without a name takes its xmi:id under the name made for it, and the call
// its receiving event performs and that call's parameter theirs; a renamed operation keeps them.
func TestMessageWithoutANameTakesItsXMIID(t *testing.T) {
	data := fixtureWith(t, "rig_interactions")
	r := migrateProject(t, data, "p")
	wantClean(t, "rig_interactions.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rig::Spinup::callSpin", "_mSpin2", "p")
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::callSpinReceived::callSpin", "_mSpin2-call", "p")
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::callSpinReceived::callSpin::rpm", "_mSpin2Rpm", "p")
	wantNoIdentityNote(t, r, "_mSpin2")
	for _, id := range []string{"_mSpin2", "_mSpin2-call", "_mSpin2Rpm"} {
		if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", id, n)
		}
	}
	if again := migrateProject(t, data, "p"); !bytes.Equal(again.Notation, r.Notation) {
		t.Error("a second migration writes another notation")
	}
	renamed := migrateProject(t, fixtureWith(t, "rig_interactions", `xmi:id="_spin" name="Spin"`, `xmi:id="_spin" name="Whirl"`), "p")
	wantClean(t, "rig_interactions.sysml", renamed)
	table, idx = identityTable(t, renamed.Notation)
	wantIdentity(t, table, idx, "Model::Rig::Spinup::callWhirl", "_mSpin2", "p")
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::callWhirlReceived::callWhirl", "_mSpin2-call", "p")
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::callWhirlReceived::callWhirl::rpm", "_mSpin2Rpm", "p")
	if plain := migrateProject(t, data, ""); bytes.Contains(plain.Notation, []byte("_mSpin2")) {
		t.Error("an id is written without a project id")
	}
}

// Messages of each sort written without names in one interaction, two of them calls of one
// operation, each take their own xmi:id under the name made for them.
func TestMessagesWithoutNamesOfEachSortTakeDistinctIds(t *testing.T) {
	r := migrateProject(t, unnamedMessages.ReplaceAll(fixtureWith(t, "rig_interactions"), []byte("$1")), "p")
	wantClean(t, "rig_interactions.sysml", r)
	table, idx := identityTable(t, r.Notation)
	for id, name := range map[string]string{
		"_mSpin": "callSpin", "_mRet": "replySpin", "_mGo": "sendGo", "_mBrake": "callBrake",
		"_mSpin2": "callSpin2", "_mGo2": "sendGo2", "_mDone": "sendDone", "_mNew": "createM",
	} {
		wantIdentity(t, table, idx, "Model::Rig::Spinup::"+name, id, "p")
		wantNoIdentityNote(t, r, id)
		if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", id, n)
		}
	}
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::callSpinReceived::callSpin", "_mSpin-call", "p")
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::callSpin2Received::callSpin2", "_mSpin2-call", "p")
}

// A message written without a name gives its xmi:id up, with a note, to an xmi:id of the
// document that would be an id derived of it, which that element keeps; its call takes none.
func TestMessageWithoutANameGivesWayToAnIdDerivedOfIt(t *testing.T) {
	for _, suffix := range []string{"_om", "_p0"} {
		t.Run(suffix, func(t *testing.T) {
			held := "_mSpin2" + suffix
			r := migrateProject(t, fixtureWith(t, "rig_interactions", `"_sSpin2"`, `"`+held+`"`, `"_sSpin2"`, `"`+held+`"`), "p")
			wantClean(t, "rig_interactions.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Rig::Spinup::c::callSpinSent", held, "p")
			for _, id := range []string{"_mSpin2", "_mSpin2-call", "_mSpin2Rpm"} {
				wantNoMadeIdentity(t, r.Notation, id)
			}
			const note = "its xmi:id is not written as its identity: the xmi:id "
			if entries := entriesFor(r, "_mSpin2"); len(entries) != 1 || !strings.Contains(entries[0].Note, note+held+" of another element is an id derived of it") {
				t.Errorf("_mSpin2 entries = %+v", entries)
			}
		})
	}
}

// A message two occurrences of a lifeline name as theirs is received where it says: it is
// written once, and it and its call each take one id, with a name or without.
func TestMessageReceivedMoreThanOnceTakesOneId(t *testing.T) {
	const received = `<fragment xmi:type="uml:MessageOccurrenceSpecification" xmi:id="_rSpin2" covered="_lm" message="_mSpin2"/>`
	const again = `<fragment xmi:type="uml:MessageOccurrenceSpecification" xmi:id="_rSpin2b" covered="_lm" message="_mSpin2"/>`
	for name, c := range map[string]struct{ attr, message string }{
		"without a name": {``, "callSpin"},
		"with a name":    {` name="respin"`, "respin"},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "rig_interactions", received, received+again,
				`xmi:id="_mSpin2" messageSort`, `xmi:id="_mSpin2"`+c.attr+` messageSort`), "p")
			wantClean(t, "rig_interactions.sysml", r)
			if n := bytes.Count(r.Notation, []byte("message "+c.message+" from ")); n != 1 {
				t.Fatalf("the message is written %d times:\n%s", n, r.Notation)
			}
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Rig::Spinup::"+c.message, "_mSpin2", "p")
			wantIdentity(t, table, idx, "Model::Rig::Spinup::m::"+c.message+"Received::"+c.message, "_mSpin2-call", "p")
			for _, id := range []string{"_mSpin2", "_mSpin2-call", "_mSpin2Rpm"} {
				if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
					t.Errorf("%s is written %d times", id, n)
				}
			}
			wantNoMadeIdentity(t, r.Notation, "_rSpin2b")
		})
	}
}

// A call of no operation written without a name takes its xmi:id under the name call; its
// receiving event performs nothing, so no call's id is made of it.
func TestCallOfNoOperationWithoutANameTakesItsXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "rig_interactions", `xmi:id="_mSpin2" messageSort="synchCall" signature="_spin"`, `xmi:id="_mSpin2" messageSort="synchCall"`), "p")
	wantClean(t, "rig_interactions.sysml", r)
	if !bytes.Contains(r.Notation, []byte("message call from c.callSent to m.callReceived;")) {
		t.Fatalf("the call of no operation is not written:\n%s", r.Notation)
	}
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rig::Spinup::call", "_mSpin2", "p")
	wantNoIdentityNote(t, r, "_mSpin2")
	if n := bytes.Count(r.Notation, []byte(`id = "_mSpin2"`)); n != 1 {
		t.Errorf("_mSpin2 is written %d times", n)
	}
	for _, id := range []string{"_mSpin2-call", "_mSpin2Rpm"} {
		wantNoMadeIdentity(t, r.Notation, id)
	}
}
