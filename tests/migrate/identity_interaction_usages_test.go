package migrate_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// The occurrence usage by which a block binds an interaction's lifelines to its features takes
// an id made of the interaction's xmi:id, which a renamed interaction keeps.
func TestInteractionOccurrenceUsageTakesAnIdMadeOfItsInteractionsXMIID(t *testing.T) {
	for name, c := range map[string]struct {
		fixture, was, renamed string
		ids, after            map[string]string
	}{
		"of a block": {"rig_interactions", `xmi:id="_spinup" name="Spinup"`, `xmi:id="_spinup" name="Windup"`,
			map[string]string{"Model::Rig::Spinup": "_spinup", "Model::Rig::spinup": "_spinup-usage"},
			map[string]string{"Model::Rig::Windup": "_spinup", "Model::Rig::windup": "_spinup-usage"}},
		"of a part's type": {"interaction_use", `xmi:id="_kick" name="Kick"`, `xmi:id="_kick" name="Jolt"`,
			map[string]string{"Model::Drive::Kick": "_kick", "Model::Drive::kick": "_kick-usage"},
			map[string]string{"Model::Drive::Jolt": "_kick", "Model::Drive::jolt": "_kick-usage"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, c.fixture), "p")
			wantClean(t, c.fixture+".sysml", r)
			table, idx := identityTable(t, r.Notation)
			for fqn, id := range c.ids {
				wantIdentity(t, table, idx, fqn, id, "p")
			}
			again := migrateProject(t, fixtureWith(t, c.fixture), "p")
			if !bytes.Equal(r.Notation, again.Notation) {
				t.Error("a second migration of the same source writes another notation")
			}
			renamed := migrateProject(t, fixtureWith(t, c.fixture, c.was, c.renamed), "p")
			wantClean(t, c.fixture+".sysml", renamed)
			table, idx = identityTable(t, renamed.Notation)
			for fqn, id := range c.after {
				wantIdentity(t, table, idx, fqn, id, "p")
			}
		})
	}
}

// An interaction's occurrence usage's made id gives way to an xmi:id the document writes and
// goes with its interaction's own identity; none is written without a project id.
func TestInteractionOccurrenceUsageIdGivesWay(t *testing.T) {
	const rig = `<ownedAttribute xmi:type="uml:Property" xmi:id="_rCtrl" name="ctrl" type="_ctrl" aggregation="composite"/>`
	t.Run("an xmi:id of the document", func(t *testing.T) {
		r := migrateProject(t, fixtureWith(t, "interaction_use", rig, rig+`
      <nestedClassifier xmi:type="uml:Class" xmi:id="_run-usage" name="Taker"/>`), "p")
		wantClean(t, "interaction_use.sysml", r)
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Model::Rig::Taker", "_run-usage", "p")
		wantIdentity(t, table, idx, "Model::Rig::Run", "_run", "p")
		if n := bytes.Count(r.Notation, []byte(`id = "_run-usage"`)); n != 1 {
			t.Errorf("_run-usage is written %d times", n)
		}
		var noted bool
		for _, e := range entriesFor(r, "_run") {
			noted = noted || strings.Contains(e.Note, "no identity is written for Model::Rig::run: _run-usage is the xmi:id of another element")
		}
		if !noted {
			t.Errorf("entries = %+v", entriesFor(r, "_run"))
		}
	})
	for _, suffix := range []string{"_om", "_p0"} {
		t.Run("an id derived of it"+suffix, func(t *testing.T) {
			derived := "_run-usage" + suffix
			r := migrateProject(t, bytes.ReplaceAll(fixtureWith(t, "interaction_use"), []byte(`"_runAt30"`), []byte(`"`+derived+`"`)), "p")
			wantClean(t, "interaction_use.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Rig::Run::m::at30", derived, "p")
			wantIdentity(t, table, idx, "Model::Drive::kick", "_kick-usage", "p")
			wantNoMadeIdentity(t, r.Notation, "_run-usage")
			var noted bool
			for _, e := range entriesFor(r, "_run") {
				noted = noted || strings.Contains(e.Note, "no identity is written for Model::Rig::run: the xmi:id "+derived+" of another element is an id derived of _run-usage")
			}
			if !noted {
				t.Errorf("entries = %+v", entriesFor(r, "_run"))
			}
		})
	}
	t.Run("its interaction's identity not written", func(t *testing.T) {
		data := bytes.ReplaceAll(fixtureWith(t, "interaction_use"), []byte(`"_run"`), []byte(`"run 1"`))
		r := migrateProject(t, data, "p")
		wantClean(t, "interaction_use.sysml", r)
		wantLine(t, r.Notation, "occurrence run : Run {")
		wantNoMadeIdentity(t, r.Notation, "run 1")
		wantNoMadeIdentity(t, r.Notation, "run 1-usage")
		// The other interactions' usages keep theirs.
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Model::Drive::kick", "_kick-usage", "p")
	})
	t.Run("no project id", func(t *testing.T) {
		r := migrateProject(t, fixtureWith(t, "interaction_use"), "")
		if bytes.Contains(r.Notation, []byte("ElementId")) {
			t.Errorf("an identity is written without a project id:\n%s", r.Notation)
		}
	})
}

// An interaction use written without a name takes its xmi:id under the name made for it, as
// a named one does, and keeps it when the interaction it refers to is renamed.
func TestInteractionUseWithoutANameTakesItsXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "interaction_use"), "p")
	wantClean(t, "interaction_use.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rig::Overrun::spin Up", "_oUse", "p")
	wantIdentity(t, table, idx, "Model::Rig::Run::warm", "_runUse", "p")
	for _, e := range entriesFor(r, "_oUse") {
		if strings.Contains(e.Note, "not written as its identity") {
			t.Errorf("_oUse note = %q", e.Note)
		}
	}
	renamed := migrateProject(t, fixtureWith(t, "interaction_use", `xmi:id="_spinup" name="Spin Up"`, `xmi:id="_spinup" name="Wind Up"`), "p")
	wantClean(t, "interaction_use.sysml", renamed)
	table, idx = identityTable(t, renamed.Notation)
	wantIdentity(t, table, idx, "Model::Rig::Overrun::wind Up", "_oUse", "p")
}

// Interaction uses repeated in one interaction, with and without names and of an interaction
// that uses another, each take their own xmi:id; the interaction's one usage keeps its made id.
func TestInteractionUsesRepeatedAndNestedTakeDistinctIds(t *testing.T) {
	const use = `<fragment xmi:type="uml:InteractionUse" xmi:id="_oUse" covered="_olC _olM" refersTo="_spinup">
          <argument xmi:type="uml:LiteralReal" xmi:id="_oUseRpm" value="5.0"/>
        </fragment>`
	r := migrateProject(t, fixtureWith(t, "interaction_use", use, use+`
        <fragment xmi:type="uml:InteractionUse" xmi:id="_oUse2" covered="_olC _olM" refersTo="_spinup">
          <argument xmi:type="uml:LiteralReal" xmi:id="_oUse2Rpm" value="6.0"/>
        </fragment>
        <fragment xmi:type="uml:InteractionUse" xmi:id="_oNest" covered="_olC _olM" refersTo="_run"/>`), "p")
	wantClean(t, "interaction_use.sysml", r)
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range map[string]string{
		"Model::Rig::Overrun::spin Up":  "_oUse",
		"Model::Rig::Overrun::spin Up2": "_oUse2",
		"Model::Rig::Overrun::run":      "_oNest",
		"Model::Rig::Run::warm":         "_runUse",
		"Model::Rig::run":               "_run-usage",
		"Model::Rig::spin Up":           "_spinup-usage",
		"Model::Rig::overrun":           "_overrun-usage",
	} {
		wantIdentity(t, table, idx, fqn, id, "p")
	}
	for _, id := range []string{"_run-usage", "_spinup-usage", "_overrun-usage", "_oUse", "_oUse2", "_oNest"} {
		if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", id, n)
		}
	}
}

// An interaction use written without a name gives its xmi:id up, with a note, to an xmi:id of
// the document that would be an id derived of it, which that element keeps.
func TestInteractionUseWithoutANameGivesWayToAnIdDerivedOfIt(t *testing.T) {
	for _, suffix := range []string{"_om", "_p0"} {
		t.Run(suffix, func(t *testing.T) {
			held := "_oUse" + suffix
			r := migrateProject(t, fixtureWith(t, "interaction_use", `"_runAt30"`, `"`+held+`"`), "p")
			wantClean(t, "interaction_use.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Rig::Run::m::at30", held, "p")
			if bytes.Contains(r.Notation, []byte(`id = "_oUse"`)) {
				t.Error("_oUse is written beside an id derived of it")
			}
			var noted bool
			for _, e := range entriesFor(r, "_oUse") {
				noted = noted || strings.Contains(e.Note, "its xmi:id is not written as its identity: the xmi:id "+held+" of another element is an id derived of it")
			}
			if !noted {
				t.Errorf("_oUse entries = %+v", entriesFor(r, "_oUse"))
			}
		})
	}
}

// An interaction use under a combined fragment's operand, named or not, is written as an
// occurrence usage that takes no id: a known limit.
func TestInteractionUseUnderAnOperandTakesNoId(t *testing.T) {
	const use = `<fragment xmi:type="uml:InteractionUse" xmi:id="_oUse" covered="_olC _olM" refersTo="_spinup">
          <argument xmi:type="uml:LiteralReal" xmi:id="_oUseRpm" value="5.0"/>
        </fragment>`
	r := migrateProject(t, fixtureWith(t, "interaction_use", use, use+`
        <fragment xmi:type="uml:CombinedFragment" xmi:id="_opt" interactionOperator="opt">
          <operand xmi:type="uml:InteractionOperand" xmi:id="_optA">
            <fragment xmi:type="uml:InteractionUse" xmi:id="_opUse" covered="_olC _olM" refersTo="_spinup"/>
            <fragment xmi:type="uml:InteractionUse" xmi:id="_opNamed" name="again" covered="_olC _olM" refersTo="_spinup"/>
          </operand>
        </fragment>`), "p")
	wantClean(t, "interaction_use.sysml", r)
	wantTarget(t, r, "_opUse", migrate.Mapped, "'spin Up2'")
	wantTarget(t, r, "_opNamed", migrate.Mapped, "again")
	for _, id := range []string{"_opUse", "_opNamed"} {
		if bytes.Contains(r.Notation, []byte(`id = "`+id+`"`)) {
			t.Errorf("%s is written as an identity", id)
		}
	}
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rig::Overrun::spin Up", "_oUse", "p")
}
