package migrate_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// placeholders are the activity nodes the fixtures write as placeholder actions, each with its xmi:id.
var placeholders = []struct{ fixture, fqn, id string }{
	{"bundled_library", "Model::Recorder::Tally::print", "_print"},
	{"documents", "Model::Fleet Viewpoints::Oddities Viewpoint::Oddities Method::Missing Behavior", "_odd_missing"},
	{"empty_behaviors", "Model::Gate::Cycle::Idle::spin::new log", "_idleSpinNew"},
	{"empty_behaviors", "Model::Gate::Cycle::Busy::open::new log", "_busyOpenNew"},
	{"empty_behaviors", "Model::Gate::Cycle::Busy::open::drop log", "_busyOpenOld"},
	{"empty_behaviors", "Model::Gate::Cycle::Cool::seal::new log", "_coolSealNew"},
	{"library_calls", "Model::Recorder::Label::position", "_position"},
	{"library_calls", "Model::Recorder::Label::print", "_print"},
	{"no_v2_actions", "Model::Controller::Process::acceptCall", "_acceptCall"},
	{"no_v2_actions", "Model::Controller::Process::reply", "_reply"},
	{"no_v2_actions", "Model::Controller::Process::unmarshall", "_unmarshall"},
	{"no_v2_actions", "Model::Controller::Process::broadcast", "_broadcast"},
	{"user_library", "Model::Recorder::Tally::get", "_get"},
	{"variables", "Model::Vars::Variables::orphan", "_orphan"},
	{"variables", "Model::Vars::Variables::clash", "_clash"},
	{"variables", "Model::Vars::Reducing::reduceNoIn", "_reduceNoIn"},
	{"variables", "Model::Vars::Reducing::reduceNone", "_reduceNone"},
	{"variables", "Model::Vars::Raising::after", "_after"},
}

// A node written as a placeholder action takes its xmi:id, once, the same on a second
// migration, and stays reported as not migrated.
func TestPlaceholderActionTakesItsNodesXMIID(t *testing.T) {
	notations := map[string][]byte{}
	for _, c := range placeholders {
		r := migrateProject(t, fixtureWith(t, c.fixture), "p")
		if notations[c.fixture] == nil {
			wantClean(t, c.fixture+".sysml", r)
			wantConvertsWithDistinctIds(t, r)
			notations[c.fixture] = r.Notation
			if again := migrateProject(t, fixtureWith(t, c.fixture), "p"); !bytes.Equal(again.Notation, r.Notation) {
				t.Errorf("%s: a second migration writes another notation", c.fixture)
			}
		}
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, c.fqn, c.id, "p")
		for _, e := range entriesFor(r, c.id) {
			if e.Verdict != migrate.Unmapped {
				t.Errorf("%s in %s is reported %v, want unmapped", c.id, c.fixture, e.Verdict)
			}
		}
	}
}

// A placeholder in the effect of an unnamed transition states its identity in the effect's
// body, where its name reaches it, and not at the top level.
func TestPlaceholderInAnUnnamedTransitionsEffectStatesItsIdentityThere(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "empty_behaviors"), "p")
	wantClean(t, "empty_behaviors.sysml", r)
	wantConvertsWithDistinctIds(t, r)
	for _, id := range []string{"_effGoCoolNew", "_effColdOffNew"} {
		wantIdentityWithin(t, r.Notation, "new log", id)
		wantIdentityLine(t, r.Notation, "'new log'", id)
		if bytes.Contains(r.Notation, []byte("\nmetadata : IdentityMetadata::ElementId about 'new log' {\n    id = \""+id)) {
			t.Errorf("%s is stated at the top level, where no name reaches it", id)
		}
	}
}

// A placeholder keeps its id when its node is renamed.
func TestPlaceholderIdFollowsItsNodeNotItsName(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "no_v2_actions", `xmi:id="_reply" name="reply"`, `xmi:id="_reply" name="answer"`), "p")
	wantClean(t, "no_v2_actions.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Controller::Process::answer", "_reply", "p")
	wantConvertsWithDistinctIds(t, r)
}

// A placeholder takes no id without a project id, nor one its xmi:id cannot be, with a note;
// in an unnamed transition's effect too its xmi:id gives way to one that is an id derived of it.
func TestPlaceholderTakesNoIdItMayNotHold(t *testing.T) {
	r, err := migrate.Migrate("no_v2_actions.xmi", fixtureWith(t, "no_v2_actions"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(r.Notation, []byte("IdentityMetadata")) {
		t.Errorf("an identity is written without a project id:\n%s", r.Notation)
	}
	r = migrateProject(t, fixtureWith(t, "no_v2_actions", `xmi:id="_reply"`, `xmi:id="re ply"`), "p")
	wantClean(t, "no_v2_actions.sysml", r)
	wantNoMadeIdentity(t, r.Notation, "re ply")
	wantNote(t, r, "re ply", migrate.Unmapped, "its xmi:id is not written as its identity: an element id holds only letters, digits, _ and -")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Controller::Process::broadcast", "_broadcast", "p")

	for _, suffix := range []string{"_om", "_p0"} {
		derived := "_effGoCoolNew" + suffix
		data := bytes.ReplaceAll(fixtureWith(t, "empty_behaviors"), []byte(`"_log"`), []byte(`"`+derived+`"`))
		r := migrateProject(t, data, "p")
		wantClean(t, "empty_behaviors.sysml", r)
		wantConvertsWithDistinctIds(t, r)
		if !bytes.Contains(r.Notation, []byte(`id = "`+derived+`"`)) {
			t.Errorf("%s is not written", derived)
		}
		wantNoMadeIdentity(t, r.Notation, "_effGoCoolNew")
		got := ""
		for _, e := range entriesFor(r, "_effGoCoolNew") {
			got += e.Note
		}
		if want := "its xmi:id is not written as its identity: the xmi:id " + derived + " of another element is an id derived of it"; !strings.Contains(got, want) {
			t.Errorf("_effGoCoolNew notes = %q, want %q", got, want)
		}
	}
}

// A placeholder takes no id where another element's xmi:id is an id derived of its node's:
// that element keeps its id, whatever it is, and the node's entry says why it has none.
func TestPlaceholderGivesWayToAnXMIIDDerivedOfItsOwn(t *testing.T) {
	for _, holder := range []string{"_payload", "_notice", "_replyValue", "_acceptCall"} {
		for _, suffix := range []string{"_om", "_p0", "_p0_p1"} {
			derived := "_reply" + suffix
			data := bytes.ReplaceAll(fixtureWith(t, "no_v2_actions"), []byte(`"`+holder+`"`), []byte(`"`+derived+`"`))
			r := migrateProject(t, data, "p")
			wantClean(t, "no_v2_actions.sysml", r)
			wantConvertsWithDistinctIds(t, r)
			if n := bytes.Count(r.Notation, []byte(`id = "`+derived+`"`)); n != 1 {
				t.Errorf("%s in place of %s is written %d times, want once", derived, holder, n)
			}
			wantNoMadeIdentity(t, r.Notation, "_reply")
			wantNote(t, r, "_reply", migrate.Unmapped, "its xmi:id is not written as its identity: the xmi:id "+derived+" of another element is an id derived of it")
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Controller::Process::broadcast", "_broadcast", "p")
			wantIdentity(t, table, idx, "Model::Controller::Process::reply::returnInformation", "_replyReturn", "p")
		}
	}
}
