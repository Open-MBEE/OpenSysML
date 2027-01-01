package migrate_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// The action a call message's receiving event performs takes an id made of the message's
// xmi:id, and each parameter it binds the xmi:id of the argument bound to it.
func TestInteractionCallTakesAnIdMadeOfItsMessagesXMIID(t *testing.T) {
	for name, c := range map[string]struct {
		fixture string
		ids     map[string]string
	}{
		"of a block's interaction": {"rig_interactions", map[string]string{
			"Model::Rig::Spinup::spin":                                "_mSpin",
			"Model::Rig::Spinup::m::spinReceived::spinCall":           "_mSpin-call",
			"Model::Rig::Spinup::m::spinReceived::spinCall::rpm":      "_mSpinRpm",
			"Model::Rig::Spinup::m::spinReceived::spinCall::times":    "_mSpinTimes",
			"Model::Rig::Spinup::m::brakeReceived::brakeCall":         "_mBrake-call",
			"Model::Rig::Spinup::m::brakeReceived::brakeCall::force":  "_mBrakeF",
			"Model::Rig::Spinup Test::m::spinReceived::spinCall":      "_tmSpin-call",
			"Model::Rig::Spinup Test::m::spinReceived::spinCall::rpm": "_tmSpinRpm",
		}},
		"of a part's type and of an interaction that is used": {"interaction_use", map[string]string{
			"Model::Drive::Kick::m::kickSpinReceived::kickSpin":      "_kmSpin-call",
			"Model::Drive::Kick::m::kickSpinReceived::kickSpin::rpm": "_kmSpinRpm",
			"Model::Rig::Spin Up::m::spinReceived::spinCall":         "_sumSpin-call",
			"Model::Rig::Spin Up::m::spinReceived::spinCall::rpm":    "_sumSpinRpm",
			"Model::Rig::Run::m::slowReceived::slow":                 "_runSlow-call",
			"Model::Rig::Run::m::slowReceived::slow::rpm":            "_runSlowRpm",
			"Model::Rig::Overrun::m::spinReceived::spinCall":         "_oSpin-call",
			"Model::Rig::Overrun::m::spinReceived::spinCall::rpm":    "_oSpinRpm",
		}},
		"of a use case": {"usecase_sequence", map[string]string{
			"Model::Acquire Images::Acquire Images::stage::moveReceived::moveCall":     "_mMove-call",
			"Model::Acquire Images::Acquire Images::stage::moveReceived::moveCall::to": "_mMoveTo",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, c.fixture), "p")
			wantClean(t, c.fixture+".sysml", r)
			table, idx := identityTable(t, r.Notation)
			for fqn, id := range c.ids {
				wantIdentity(t, table, idx, fqn, id, "p")
				if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
					t.Errorf("%s is written %d times", id, n)
				}
			}
			again := migrateProject(t, fixtureWith(t, c.fixture), "p")
			if !bytes.Equal(r.Notation, again.Notation) {
				t.Error("a second migration of the same source writes another notation")
			}
		})
	}
	t.Run("the execution specification's xmi:id is not the action's", func(t *testing.T) {
		r := migrateProject(t, fixtureWith(t, "rig_interactions"), "p")
		wantNoMadeIdentity(t, r.Notation, "_exec")
	})
	t.Run("no project id", func(t *testing.T) {
		r := migrateProject(t, fixtureWith(t, "rig_interactions"), "")
		if bytes.Contains(r.Notation, []byte("ElementId")) {
			t.Errorf("an identity is written without a project id:\n%s", r.Notation)
		}
	})
}

// Two calls of one operation in one interaction take distinct ids: no id is written twice.
func TestInteractionCallsOfOneOperationTakeDistinctIds(t *testing.T) {
	const ret = `<message xmi:type="uml:Message" xmi:id="_mRet" name="spun"`
	r := migrateProject(t, fixtureWith(t, "rig_interactions",
		`<fragment xmi:type="uml:MessageOccurrenceSpecification" xmi:id="_sRet" covered="_lm" message="_mRet"/>`,
		`<fragment xmi:type="uml:MessageOccurrenceSpecification" xmi:id="_sAgain" covered="_lc" message="_mAgain"/>
        <fragment xmi:type="uml:MessageOccurrenceSpecification" xmi:id="_rAgain" covered="_lm" message="_mAgain"/>
        <fragment xmi:type="uml:MessageOccurrenceSpecification" xmi:id="_sRet" covered="_lm" message="_mRet"/>`,
		ret, `<message xmi:type="uml:Message" xmi:id="_mAgain" name="spin" messageSort="synchCall" signature="_spin" sendEvent="_sAgain" receiveEvent="_rAgain">
          <argument xmi:type="uml:LiteralReal" xmi:id="_mAgainRpm" value="31.0"/>
        </message>
        `+ret), "p")
	wantClean(t, "rig_interactions.sysml", r)
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range map[string]string{
		"Model::Rig::Spinup::m::spinReceived::spinCall":      "_mSpin-call",
		"Model::Rig::Spinup::m::spinReceived::spinCall::rpm": "_mSpinRpm",
		"Model::Rig::Spinup::m::spin 2Received::spin 2":      "_mAgain-call",
		"Model::Rig::Spinup::m::spin 2Received::spin 2::rpm": "_mAgainRpm",
	} {
		wantIdentity(t, table, idx, fqn, id, "p")
		if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", id, n)
		}
	}
}

// A message written without a name takes no id, and neither does the call its receiving
// event performs nor the parameter that call binds: a known limit.
func TestInteractionCallOfAMessageWithoutANameTakesNoId(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "rig_interactions"), "p")
	wantClean(t, "rig_interactions.sysml", r)
	if !bytes.Contains(r.Notation, []byte("perform action callSpin ::> Motor::spin {")) {
		t.Fatalf("the call of the message without a name is not written:\n%s", r.Notation)
	}
	for _, id := range []string{"_mSpin2", "_mSpin2-call", "_mSpin2Rpm"} {
		wantNoMadeIdentity(t, r.Notation, id)
	}
}

// A call's made id gives way, with a note, to an xmi:id of the document that is that id or an
// id derived of it, its parameters' with it; a parameter's to an id derived of its argument's.
func TestInteractionCallIdGivesWay(t *testing.T) {
	const rig = `<ownedAttribute xmi:type="uml:Property" xmi:id="_rCtrl" name="ctrl" type="_ctrl" aggregation="composite"/>`
	noted := func(t *testing.T, r *migrate.Result, note string) {
		t.Helper()
		for _, e := range entriesFor(r, "_mSpin") {
			if strings.Contains(e.Note, note) {
				return
			}
		}
		t.Errorf("entries = %+v, want the note %q", entriesFor(r, "_mSpin"), note)
	}
	const call, rpm = "Model::Rig::Spinup::m::spinReceived::spinCall", "Model::Rig::Spinup::m::spinReceived::spinCall::rpm"
	withoutParameters := func(t *testing.T, r *migrate.Result) {
		t.Helper()
		for _, p := range []string{"rpm", "times"} {
			noted(t, r, "no identity is written for "+call+"::"+p+": none is written for the declaration it is a member of")
		}
		wantNoMadeIdentity(t, r.Notation, "_mSpinRpm")
		wantNoMadeIdentity(t, r.Notation, "_mSpinTimes")
	}
	for _, held := range []string{"_mSpin-call", "_mSpin-call_om", "_mSpin-call_p0", "_mSpinRpm_om", "_mSpinRpm_p0"} {
		t.Run(held, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "rig_interactions", rig, rig+`
      <nestedClassifier xmi:type="uml:Class" xmi:id="`+held+`" name="Taker"/>`), "p")
			wantClean(t, "rig_interactions.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Rig::Taker", held, "p")
			wantIdentity(t, table, idx, "Model::Rig::Spinup::spin", "_mSpin", "p")
			if n := bytes.Count(r.Notation, []byte(`id = "`+held+`"`)); n != 1 {
				t.Errorf("%s is written %d times", held, n)
			}
			switch {
			case held == "_mSpin-call":
				noted(t, r, "no identity is written for "+call+": _mSpin-call is the xmi:id of another element")
				withoutParameters(t, r)
			case strings.HasPrefix(held, "_mSpin-call"):
				wantNoMadeIdentity(t, r.Notation, "_mSpin-call")
				noted(t, r, "no identity is written for "+call+": the xmi:id "+held+" of another element is an id derived of _mSpin-call")
				withoutParameters(t, r)
			default:
				wantIdentity(t, table, idx, call, "_mSpin-call", "p")
				wantNoMadeIdentity(t, r.Notation, "_mSpinRpm")
				noted(t, r, "no identity is written for "+rpm+": the xmi:id "+held+" of another element is an id derived of _mSpinRpm")
			}
		})
	}
}

// A parameter whose argument's xmi:id is no id an identity may hold takes none, with a note.
func TestInteractionCallParameterOfAnArgumentIdOutsideTheShapeTakesNoId(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "rig_interactions", `xmi:id="_mSpinRpm"`, `xmi:id="_mSpin.Rpm"`), "p")
	wantClean(t, "rig_interactions.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::spinReceived::spinCall", "_mSpin-call", "p")
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::spinReceived::spinCall::times", "_mSpinTimes", "p")
	wantNoMadeIdentity(t, r.Notation, "_mSpin.Rpm")
	const note = "no identity is written for Model::Rig::Spinup::m::spinReceived::spinCall::rpm: an element id holds only letters, digits, _ and -"
	if entries := entriesFor(r, "_mSpin"); len(entries) != 1 || !strings.Contains(entries[0].Note, note) {
		t.Errorf("entries = %+v, want the note %q", entries, note)
	}
}

// A parameter's id gives way, with a note, to an element of another document of the archive
// that writes its argument's xmi:id, whichever document is read first; that element keeps it.
func TestInteractionCallParameterIdGivesWayToAnotherDocumentsElement(t *testing.T) {
	rig := fixtureWith(t, "rig_interactions")
	second := secondModel(`
    <packagedElement xmi:type="uml:Class" xmi:id="_mSpinRpm" name="Clash"/>`)
	for name, documents := range map[string][][]byte{
		"the interaction's document first": {rig, second},
		"the other document first":         {second, rig},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := migrate.MigrateOptions("rig.zip", xmiArchive(t, documents...), migrate.Options{ProjectID: "p"})
			if err != nil {
				t.Fatal(err)
			}
			wantClean(t, "rig.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Second::Clash", "_mSpinRpm", "p")
			wantIdentity(t, table, idx, "Model::Rig::Spinup::m::spinReceived::spinCall", "_mSpin-call", "p")
			if n := bytes.Count(r.Notation, []byte(`id = "_mSpinRpm"`)); n != 1 {
				t.Errorf("_mSpinRpm is written %d times", n)
			}
			const note = "no identity is written for Model::Rig::Spinup::m::spinReceived::spinCall::rpm: _mSpinRpm is the xmi:id of another element as well"
			if entries := entriesFor(r, "_mSpin"); len(entries) != 1 || !strings.Contains(entries[0].Note, note) {
				t.Errorf("entries = %+v, want the note %q", entries, note)
			}
		})
	}
}
