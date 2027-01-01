package migrate_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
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

// A message written without a name, into a gate too, gives its xmi:id up to an element of another
// document of the archive that writes it, which keeps it; noted where the entry is the message's.
func TestMessageWithoutANameGivesWayToAnotherDocumentsElement(t *testing.T) {
	for id, interaction := range map[string][]byte{
		"_mSpin2": fixtureWith(t, "rig_interactions"),
		"_ryCmd":  fixtureWith(t, "interaction_use", `xmi:id="_ryCmd" name="cmd"`, `xmi:id="_ryCmd"`),
	} {
		second := secondModel(`
    <packagedElement xmi:type="uml:Class" xmi:id="` + id + `" name="Clash"/>`)
		note := "its xmi:id is not written as its identity: " + id + " is the xmi:id of another element as well"
		for name, c := range map[string]struct {
			documents [][]byte
			noted     bool
		}{
			// One entry is kept for an xmi:id: the class's where its document is read last.
			"the interaction's document first": {[][]byte{interaction, second}, false},
			"the other document first":         {[][]byte{second, interaction}, true},
		} {
			t.Run(id+", "+name, func(t *testing.T) {
				r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, c.documents...), migrate.Options{ProjectID: "p"})
				if err != nil {
					t.Fatal(err)
				}
				wantClean(t, "rig.sysml", r)
				table, idx := identityTable(t, r.Notation)
				wantIdentity(t, table, idx, "Second::Clash", id, "p")
				if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
					t.Errorf("%s is written %d times", id, n)
				}
				wantNoMadeIdentity(t, r.Notation, id+"-call")
				entries := entriesFor(r, id)
				if len(entries) != 1 || strings.Contains(entries[0].Note, note) != c.noted {
					t.Errorf("entries = %+v, want the note %q: %v", entries, note, c.noted)
				}
			})
		}
	}
}

// A message written without a name, into a gate too, gives way to a declaration made for
// another element that takes that element's xmi:id, whatever the element is.
func TestMessageWithoutANameGivesWayToADeclarationMadeForAnotherElement(t *testing.T) {
	rig := fixtureWith(t, "rig_interactions")
	relay := fixtureWith(t, "interaction_use", `xmi:id="_ryCmd" name="cmd"`, `xmi:id="_ryCmd"`)
	holders := map[string]string{
		"a reception":                   "Second::Alpha::stop",
		"a named constraint":            "Second::Alpha::pos",
		"an unnamed constraint":         "Second::Alpha::Constraint",
		"an input pin":                  "Second::FlowB::Compute::x",
		"an association without a name": "Second::'Pilot to Fly'",
		"the result of reading self":    "Second::Box::run::self2::result",
	}
	type clash struct {
		interaction, other []byte
		id, holder         string
	}
	clashes := map[string]clash{"a reception, into a gate": {
		relay, bytes.ReplaceAll(madeForAnother()["a reception"], []byte("_mSpin2"), []byte("_ryCmd")), "_ryCmd", holders["a reception"],
	}}
	for kind, holder := range holders {
		clashes[kind] = clash{rig, madeForAnother()[kind], "_mSpin2", holder}
	}
	for kind, c := range clashes {
		note := "its xmi:id is not written as its identity: " + c.id + " is the xmi:id of another element as well, the identity of " + c.holder
		for name, o := range map[string]struct {
			documents [][]byte
			noted     bool
		}{
			// One entry is kept for an xmi:id: the other element's own where its document is read last.
			"the interaction's document first": {[][]byte{c.interaction, c.other}, false},
			"the other document first":         {[][]byte{c.other, c.interaction}, true},
		} {
			t.Run(kind+", "+name, func(t *testing.T) {
				r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, o.documents...), migrate.Options{ProjectID: "p"})
				if err != nil {
					t.Fatal(err)
				}
				wantClean(t, "rig.sysml", r)
				table, idx := identityTable(t, r.Notation)
				wantIdentity(t, table, idx, strings.ReplaceAll(c.holder, "'", ""), c.id, "p")
				if n := bytes.Count(r.Notation, []byte(`id = "`+c.id+`"`)); n != 1 {
					t.Errorf("%s is written %d times", c.id, n)
				}
				wantNoMadeIdentity(t, r.Notation, c.id+"-call")
				wantNoMadeIdentity(t, r.Notation, c.id+"Rpm")
				entries := entriesFor(r, c.id)
				if len(entries) != 1 || strings.Contains(entries[0].Note, note) != o.noted {
					t.Errorf("entries = %+v, want the note %q: %v", entries, note, o.noted)
				}
			})
		}
	}
}

// wantSettled fails unless the notation converts to API JSON and every note gives its reason.
func wantSettled(t *testing.T, r *migrate.Result) {
	t.Helper()
	if _, err := convert.Convert("rig.sysml", r.Notation, convert.FormatSysML, convert.FormatAPIJSON); err != nil {
		t.Errorf("the notation does not convert to API JSON: %v", err)
	}
	for _, e := range r.Report.Entries {
		if strings.HasSuffix(e.Note, ": ") || strings.Contains(e.Note, ": ;") {
			t.Errorf("the note of %s gives no reason: %q", e.ID, e.Note)
		}
	}
}

// A message written without a name gives way to the parameter another document's call binds
// with its xmi:id, where nothing else is written for it; develop writes the id for neither.
func TestMessageWithoutANameGivesWayToAnotherCallsParameter(t *testing.T) {
	interaction := fixtureWith(t, "rig_interactions")
	other := []byte(strings.NewReplacer(`"_`, `"_z`, ` _`, ` _z`, `name="Model"`, `name="Other"`).Replace(string(interaction)))
	other = bytes.ReplaceAll(other, []byte("_zmSpinRpm"), []byte("_mSpin2"))
	const holder = "Other::Rig::Spinup::m::spinReceived::spinCall::rpm"
	for name, documents := range map[string][][]byte{
		"the interaction's document first": {interaction, other},
		"the other document first":         {other, interaction},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, documents...), migrate.Options{ProjectID: "p"})
			if err != nil {
				t.Fatal(err)
			}
			wantClean(t, "rig.sysml", r)
			wantIdentityLine(t, r.Notation, holder, "_mSpin2")
			if n := bytes.Count(r.Notation, []byte(`id = "_mSpin2"`)); n != 1 {
				t.Errorf("_mSpin2 is written %d times", n)
			}
			wantNoMadeIdentity(t, r.Notation, "_mSpin2-call")
			wantNoMadeIdentity(t, r.Notation, "_mSpin2Rpm")
			wantSettled(t, r)
		})
	}
}

// A parameter of another document's call that keeps the message's xmi:id takes none where its
// call's message takes none: the id is then written for neither, as before, and the note says why.
func TestMessageWithoutANameAndAParameterLeftWithoutItsId(t *testing.T) {
	interaction := fixtureWith(t, "rig_interactions")
	other := []byte(strings.NewReplacer(`"_`, `"_z`, ` _`, ` _z`, `name="Model"`, `name="Other"`).Replace(string(interaction)))
	other = bytes.ReplaceAll(other, []byte("_zmSpinRpm"), []byte("_mSpin2"))
	other = bytes.ReplaceAll(other, []byte(`"_zmSpin"`), []byte(`"_zq_om"`))
	class := secondModel(`<packagedElement xmi:type="uml:Class" xmi:id="_zq" name="Q"/>`)
	const note = "; its xmi:id is not written as its identity: _mSpin2 is the xmi:id of another element as well, " +
		"and is written for none: the identity of Other::Rig::Spinup::m::spinReceived::spinCall::rpm is not written: " +
		"the identity _zq_om it follows is not written: it is the owning-membership id of Second::Q"
	for name, c := range map[string]struct {
		documents [][]byte
		noted     bool
	}{
		"the interaction, the call, the class": {[][]byte{interaction, other, class}, false},
		"the interaction, the class, the call": {[][]byte{interaction, class, other}, false},
		"the class, the interaction, the call": {[][]byte{class, interaction, other}, false},
		"the call, the interaction, the class": {[][]byte{other, interaction, class}, true},
		"the call, the class, the interaction": {[][]byte{other, class, interaction}, true},
		"the class, the call, the interaction": {[][]byte{class, other, interaction}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, c.documents...), migrate.Options{ProjectID: "p"})
			if err != nil {
				t.Fatal(err)
			}
			wantClean(t, "rig.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Second::Q", "_zq", "p")
			for _, id := range []string{"_mSpin2", "_mSpin2-call", "_mSpin2Rpm", "_zq_om", "_zq_om-call"} {
				wantNoMadeIdentity(t, r.Notation, id)
			}
			wantSettled(t, r)
			if _, err := convert.Convert("rig.sysml", r.Notation, convert.FormatSysML, convert.FormatTurtle); err != nil {
				t.Errorf("the notation does not convert to Turtle: %v", err)
			}
			// Read before the call's document the interaction is not migrated, so the message has no entry.
			entries := entriesFor(r, "_mSpin2")
			if noted := len(entries) == 1 && strings.HasSuffix(entries[0].Note, note); noted != c.noted || len(entries) > 1 {
				t.Errorf("entries = %+v, want the note %q: %v", entries, note, c.noted)
			}
		})
	}
}

// Where the parameters of two other documents' calls are written with the message's xmi:id,
// none of the three takes it in any document order, as before, and the message's note names both.
func TestMessageWithoutANameAndTwoParametersOfItsId(t *testing.T) {
	interaction := fixtureWith(t, "rig_interactions")
	renamed := func(prefix, model string) []byte {
		other := strings.NewReplacer(`"_`, `"_`+prefix, ` _`, ` _`+prefix, `name="Model"`, `name="`+model+`"`).Replace(string(interaction))
		return []byte(strings.ReplaceAll(other, "_"+prefix+"mSpinRpm", "_mSpin2"))
	}
	other, third := renamed("z", "Other"), renamed("y", "Third")
	const note = "; its xmi:id is not written as its identity: _mSpin2 is the xmi:id of other elements as well, and is written for none: " +
		"Other::Rig::Spinup::m::spinReceived::spinCall::rpm and Third::Rig::Spinup::m::spinReceived::spinCall::rpm are each written with it"
	for name, c := range map[string]struct {
		documents [][]byte
		noted     bool
	}{
		"the interaction's document first": {[][]byte{interaction, other, third}, false},
		"the other documents first":        {[][]byte{other, third, interaction}, true},
		"the other documents reversed":     {[][]byte{third, other, interaction}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, c.documents...), migrate.Options{ProjectID: "p"})
			if err != nil {
				t.Fatal(err)
			}
			wantClean(t, "rig.sysml", r)
			for _, id := range []string{"_mSpin2", "_mSpin2-call", "_mSpin2Rpm"} {
				wantNoMadeIdentity(t, r.Notation, id)
			}
			wantSettled(t, r)
			if _, err := convert.Convert("rig.sysml", r.Notation, convert.FormatSysML, convert.FormatTurtle); err != nil {
				t.Errorf("the notation does not convert to Turtle: %v", err)
			}
			// Read before the calls' documents the interaction is not migrated, so the message has no entry.
			entries := entriesFor(r, "_mSpin2")
			if noted := len(entries) == 1 && strings.HasSuffix(entries[0].Note, note); noted != c.noted || len(entries) > 1 {
				t.Errorf("entries = %+v, want the note %q: %v", entries, note, c.noted)
			}
		})
	}
}

// A class keeping the id of a message's parameter is still checked against the ids derived
// of others, and keeps it where the message's own id is taken back or given up afterwards.
func TestClassKeepingAParametersIdOfAMessage(t *testing.T) {
	class := func(id, name string) string {
		return `<packagedElement xmi:type="uml:Class" xmi:id="` + id + `" name="` + name + `"/>`
	}
	rig := fixtureWith(t, "rig_interactions")
	checked := bytes.ReplaceAll(rig, []byte("_mSpin2Rpm"), []byte("_n_om"))
	takenBack := bytes.ReplaceAll(bytes.ReplaceAll(rig, []byte("_mSpin2Rpm"), []byte("_w9")), []byte("_mSpin2"), []byte("_q_om"))
	for kind, c := range map[string]struct {
		interaction, other []byte
		written            map[string]string
		unwritten          []string
	}{
		"the class's id is the owning-membership id of another": {
			checked,
			secondModel(class("_mSpin2", "A") + class("_n_om", "B") + class("_n", "K")),
			map[string]string{"_mSpin2": "Second::A", "_n": "Second::K"},
			[]string{"_n_om", "_mSpin2-call"},
		},
		"the message's id is taken back": {
			takenBack,
			secondModel(class("_w9", "B") + class("_q", "Q")),
			map[string]string{"_w9": "Second::B", "_q": "Second::Q"},
			[]string{"_q_om", "_q_om-call"},
		},
		"a named message gives its id up": {
			rig,
			secondModel(class("_mSpin", "Other") + class("_mSpinRpm", "Keeper")),
			map[string]string{"_mSpinRpm": "Second::Keeper"},
			[]string{"_mSpin-call"},
		},
	} {
		for name, documents := range map[string][][]byte{
			"the interaction's document first": {c.interaction, c.other},
			"the other document first":         {c.other, c.interaction},
		} {
			t.Run(kind+", "+name, func(t *testing.T) {
				r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, documents...), migrate.Options{ProjectID: "p"})
				if err != nil {
					t.Fatal(err)
				}
				wantClean(t, "rig.sysml", r)
				table, idx := identityTable(t, r.Notation)
				for id, holder := range c.written {
					wantIdentity(t, table, idx, holder, id, "p")
				}
				for _, id := range c.unwritten {
					wantNoMadeIdentity(t, r.Notation, id)
				}
				wantSettled(t, r)
			})
		}
	}
}

// A call's target pin keeps the id where the flow feeding it reaches it; read before the
// message's document the flow reaches the message, no pin is written and the message keeps it.
func TestMessageWithoutANameAndACallTargetPinOfItsId(t *testing.T) {
	interaction := fixtureWith(t, "rig_interactions")
	other := secondModel(strings.ReplaceAll(strings.ReplaceAll(createdTarget, `"_`, `"_t9`), "_t9callTgt", "_mSpin2"))
	for name, c := range map[string]struct {
		documents [][]byte
		holder    string
	}{
		"the interaction's document first": {[][]byte{interaction, other}, "Second::Build::spin::target"},
		"the other document first":         {[][]byte{other, interaction}, "Model::Rig::Spinup::callSpin"},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, c.documents...), migrate.Options{ProjectID: "p"})
			if err != nil {
				t.Fatal(err)
			}
			wantClean(t, "rig.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, c.holder, "_mSpin2", "p")
			if n := bytes.Count(r.Notation, []byte(`id = "_mSpin2"`)); n != 1 {
				t.Errorf("_mSpin2 is written %d times", n)
			}
		})
	}
}

// A message written without a name, into a gate too, gives way only to an element that writes
// its xmi:id itself: not to a diagram, nor to a comment or an import, which take none.
func TestMessageWithoutANameKeepsItsIdAgainstWhatWritesNone(t *testing.T) {
	rig := fixtureWith(t, "rig_interactions")
	relay := fixtureWith(t, "interaction_use", `xmi:id="_ryCmd" name="cmd"`, `xmi:id="_ryCmd"`)
	comment := func(id string) string {
		return `
    <packagedElement xmi:type="uml:Class" xmi:id="_c9" name="Alpha">
      <ownedComment xmi:type="uml:Comment" xmi:id="` + id + `" body="hello" annotatedElement="_c9"/>
    </packagedElement>`
	}
	for name, c := range map[string]struct {
		interaction  []byte
		id, message  string
		other        string
		entryIsOther bool
	}{
		"a diagram":              {rig, "_mSpin2", "Model::Rig::Spinup::callSpin", viewDiagram("_mSpin2", "Second BDD", ""), false},
		"a diagram, into a gate": {relay, "_ryCmd", "Model::Rig::Relay::intoKick", viewDiagram("_ryCmd", "Second BDD", ""), false},
		"a comment":              {rig, "_mSpin2", "Model::Rig::Spinup::callSpin", comment("_mSpin2"), true},
		"a comment, into a gate": {relay, "_ryCmd", "Model::Rig::Relay::intoKick", comment("_ryCmd"), true},
		"a package import": {rig, "_mSpin2", "Model::Rig::Spinup::callSpin", `
    <packageImport xmi:type="uml:PackageImport" xmi:id="_mSpin2" importedPackage="_pk9"/>
    <packagedElement xmi:type="uml:Package" xmi:id="_pk9" name="Pk"/>`, true},
	} {
		second := secondModel(c.other)
		for order, o := range map[string]struct {
			documents [][]byte
			last      bool
		}{
			"the interaction's document first": {[][]byte{c.interaction, second}, false},
			"the other document first":         {[][]byte{second, c.interaction}, true},
		} {
			t.Run(name+", "+order, func(t *testing.T) {
				r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, o.documents...), migrate.Options{ProjectID: "p"})
				if err != nil {
					t.Fatal(err)
				}
				wantClean(t, "rig.sysml", r)
				for _, e := range r.Report.Entries {
					if e.ID == c.id && strings.Contains(e.Note, "identity") && e.Kind != "Diagram" {
						t.Errorf("entry = %+v", e)
					}
				}
				// One entry is kept for an xmi:id: where it is the other element's, which is
				// written as nothing to identify, no element of that xmi:id takes it, named or not.
				if c.entryIsOther && !o.last {
					if bytes.Contains(r.Notation, []byte(`id = "`+c.id+`"`)) {
						t.Errorf("%s is written:\n%s", c.id, r.Notation)
					}
					return
				}
				table, idx := identityTable(t, r.Notation)
				wantIdentity(t, table, idx, c.message, c.id, "p")
				if c.id == "_mSpin2" {
					const call = "Model::Rig::Spinup::m::callSpinReceived::callSpin"
					wantIdentity(t, table, idx, call, "_mSpin2-call", "p")
					wantIdentity(t, table, idx, call+"::rpm", "_mSpin2Rpm", "p")
				}
			})
		}
	}
}

// A message written without a name gives way to an element of an archive that writes its xmi:id
// where a diagram of another document writes it too: the element keeps it.
func TestMessageWithoutANameGivesWayToAnElementBesideADiagram(t *testing.T) {
	rig := fixtureWith(t, "rig_interactions")
	diagram := secondModel(viewDiagram("_mSpin2", "Second BDD", ""))
	clash := bytes.Replace(secondModel(`
    <packagedElement xmi:type="uml:Class" xmi:id="_mSpin2" name="Clash"/>`), []byte(`xmi:id="_m2" name="Second"`), []byte(`xmi:id="_m3" name="Third"`), 1)
	for order, documents := range map[string][][]byte{
		"the interaction's document first": {rig, diagram, clash},
		"the other documents first":        {diagram, clash, rig},
	} {
		t.Run(order, func(t *testing.T) {
			r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, documents...), migrate.Options{ProjectID: "p"})
			if err != nil {
				t.Fatal(err)
			}
			wantClean(t, "rig.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Third::Clash", "_mSpin2", "p")
			if n := bytes.Count(r.Notation, []byte(`id = "_mSpin2"`)); n != 1 {
				t.Errorf("_mSpin2 is written %d times", n)
			}
			wantNoMadeIdentity(t, r.Notation, "_mSpin2-call")
		})
	}
}

// A parameter keeps its argument's xmi:id against a diagram of another document that writes it,
// whose view takes none, under a named message and under one written without a name.
func TestCallParameterKeepsItsIdAgainstADiagram(t *testing.T) {
	rig := fixtureWith(t, "rig_interactions")
	for id, parameter := range map[string]string{
		"_mSpinRpm":  "Model::Rig::Spinup::m::spinReceived::spinCall::rpm",
		"_mSpin2Rpm": "Model::Rig::Spinup::m::callSpinReceived::callSpin::rpm",
	} {
		second := secondModel(viewDiagram(id, "Second BDD", ""))
		for order, documents := range map[string][][]byte{
			"the interaction's document first": {rig, second},
			"the other document first":         {second, rig},
		} {
			t.Run(id+", "+order, func(t *testing.T) {
				r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, documents...), migrate.Options{ProjectID: "p"})
				if err != nil {
					t.Fatal(err)
				}
				wantClean(t, "rig.sysml", r)
				table, idx := identityTable(t, r.Notation)
				wantIdentity(t, table, idx, parameter, id, "p")
				if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
					t.Errorf("%s is written %d times", id, n)
				}
				for _, e := range entriesFor(r, strings.TrimSuffix(id, "Rpm")) {
					if strings.Contains(e.Note, "no identity is written") {
						t.Errorf("message entry = %+v", e)
					}
				}
			})
		}
	}
}

// The call and the parameter of a message written without a name give way, with a note, to an
// element of another document of the archive that writes their id; the message keeps its own.
func TestCallOfAMessageWithoutANameGivesWayToAnotherDocumentsElement(t *testing.T) {
	rig := fixtureWith(t, "rig_interactions")
	const call = "Model::Rig::Spinup::m::callSpinReceived::callSpin"
	for id, c := range map[string]struct{ note, kept string }{
		"_mSpin2-call": {"no identity is written for " + call + ": _mSpin2-call is the xmi:id of another element", ""},
		"_mSpin2Rpm":   {"no identity is written for " + call + "::rpm: _mSpin2Rpm is the xmi:id of another element as well", "_mSpin2-call"},
	} {
		second := secondModel(`
    <packagedElement xmi:type="uml:Class" xmi:id="` + id + `" name="Clash"/>`)
		for order, documents := range map[string][][]byte{
			"the interaction's document first": {rig, second},
			"the other document first":         {second, rig},
		} {
			t.Run(id+", "+order, func(t *testing.T) {
				r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, documents...), migrate.Options{ProjectID: "p"})
				if err != nil {
					t.Fatal(err)
				}
				wantClean(t, "rig.sysml", r)
				table, idx := identityTable(t, r.Notation)
				wantIdentity(t, table, idx, "Second::Clash", id, "p")
				wantIdentity(t, table, idx, "Model::Rig::Spinup::callSpin", "_mSpin2", "p")
				if c.kept != "" {
					wantIdentity(t, table, idx, call, c.kept, "p")
				}
				if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
					t.Errorf("%s is written %d times", id, n)
				}
				if entries := entriesFor(r, "_mSpin2"); len(entries) != 1 || !strings.Contains(entries[0].Note, c.note) {
					t.Errorf("entries = %+v, want the note %q", entries, c.note)
				}
			})
		}
	}
}

// madeForAnother are second documents in which a declaration made for an element takes
// the xmi:id _mSpin2 that element writes, by the kind of the element.
func madeForAnother() map[string][]byte {
	return map[string][]byte{
		"a reception": secondModel(`
    <packagedElement xmi:type="uml:Signal" xmi:id="_sg9" name="Stop"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_c9" name="Alpha">
      <ownedReception xmi:type="uml:Reception" xmi:id="_mSpin2" name="Stop" signal="_sg9"/>
    </packagedElement>`),
		"a named constraint": secondModel(`
    <packagedElement xmi:type="uml:Class" xmi:id="_c9" name="Alpha">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_c9x" name="x"/>
      <ownedRule xmi:type="uml:Constraint" xmi:id="_mSpin2" name="pos" constrainedElement="_c9">
        <specification xmi:type="uml:OpaqueExpression" xmi:id="_c9s"><body>x > 0</body><language>SysML</language></specification>
      </ownedRule>
    </packagedElement>`),
		"an unnamed constraint": secondModel(`
    <packagedElement xmi:type="uml:Class" xmi:id="_c9" name="Alpha">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_c9x" name="x"/>
      <ownedRule xmi:type="uml:Constraint" xmi:id="_mSpin2" constrainedElement="_c9">
        <specification xmi:type="uml:OpaqueExpression" xmi:id="_c9s"><body>x > 0</body><language>SysML</language></specification>
      </ownedRule>
    </packagedElement>`),
		"an input pin": secondModel(`
    <packagedElement xmi:type="uml:Activity" xmi:id="_a9" name="FlowB">
      <node xmi:type="uml:InitialNode" xmi:id="_a9i"/>
      <node xmi:type="uml:OpaqueAction" xmi:id="_a9c" name="Compute">
        <inputValue xmi:type="uml:InputPin" xmi:id="_mSpin2" name="x"/>
      </node>
      <node xmi:type="uml:ActivityFinalNode" xmi:id="_a9f"/>
      <edge xmi:type="uml:ControlFlow" xmi:id="_a9e1" source="_a9i" target="_a9c"/>
      <edge xmi:type="uml:ControlFlow" xmi:id="_a9e2" source="_a9c" target="_a9f"/>
    </packagedElement>`),
		"an association without a name": secondModel(`
    <packagedElement xmi:type="uml:Actor" xmi:id="_p9" name="Pilot"/>
    <packagedElement xmi:type="uml:UseCase" xmi:id="_u9" name="Fly"/>
    <packagedElement xmi:type="uml:Association" xmi:id="_mSpin2" memberEnd="_p9e _u9e">
      <ownedEnd xmi:type="uml:Property" xmi:id="_p9e" type="_p9" association="_mSpin2"/>
      <ownedEnd xmi:type="uml:Property" xmi:id="_u9e" type="_u9" association="_mSpin2"/>
    </packagedElement>`),
		"the result of reading self": secondModel(`<packagedElement xmi:type="uml:Class" xmi:id="_box" name="Box">` + objectWriteFeatures +
			objectWriteActivity("", `<node xmi:type="uml:ReadSelfAction" xmi:id="_self" name="self">
          <result xmi:type="uml:OutputPin" xmi:id="_mSpin2" name="result" type="_box"/>
        </node>`, "", "_self") + `</packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_child" name="Child"/>`),
	}
}
