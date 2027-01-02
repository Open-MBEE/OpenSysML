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

// wantGaveWay checks that kept is written once, that gave is written for nothing and that
// its node, still reported unmapped, says why.
func wantGaveWay(t *testing.T, r *migrate.Result, kept, gave, why string) {
	t.Helper()
	wantConvertsWithDistinctIds(t, r)
	if n := bytes.Count(r.Notation, []byte(`id = "`+kept+`"`)); n != 1 {
		t.Errorf("%s is written %d times, want once:\n%s", kept, n, r.Notation)
	}
	wantNoMadeIdentity(t, r.Notation, gave)
	noted := false
	for _, e := range entriesFor(r, gave) {
		noted = noted || e.Verdict == migrate.Unmapped && strings.Contains(e.Note, "its xmi:id is not written as its identity: "+why)
	}
	if !noted {
		t.Errorf("no unmapped entry of %s notes %q: %+v", gave, why, entriesFor(r, gave))
	}
}

func derivedOf(id string) string {
	return "the xmi:id " + id + " of another element is an id derived of it"
}

// A placeholder takes no id where another element's xmi:id is an id derived of its node's:
// a class, a signal, its own pin or another placeholder keeps the id it has without it.
func TestPlaceholderGivesWayToAnXMIIDDerivedOfItsOwn(t *testing.T) {
	for _, holder := range []string{"_payload", "_notice", "_replyValue", "_broadcast"} {
		for _, suffix := range []string{"_om", "_p0", "_p0_p1"} {
			derived := "_reply" + suffix
			data := bytes.ReplaceAll(fixtureWith(t, "no_v2_actions"), []byte(`"`+holder+`"`), []byte(`"`+derived+`"`))
			r := migrateProject(t, data, "p")
			wantClean(t, "no_v2_actions.sysml", r)
			wantGaveWay(t, r, derived, "_reply", derivedOf(derived))
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Controller::Process::unmarshall", "_unmarshall", "p")
			wantIdentity(t, table, idx, "Model::Controller::Process::reply::returnInformation", "_replyReturn", "p")
		}
	}
}

// Placeholders whose xmi:ids are derived of one another give way in turn: the last stands.
func TestPlaceholdersDerivedOfOneAnotherGiveWayInTurn(t *testing.T) {
	data := fixtureWith(t, "no_v2_actions")
	for _, c := range [][2]string{{"_acceptCall", "_x"}, {"_reply", "_x_om"}, {"_broadcast", "_x_om_om"}} {
		data = bytes.ReplaceAll(data, []byte(`"`+c[0]+`"`), []byte(`"`+c[1]+`"`))
	}
	r := migrateProject(t, data, "p")
	wantClean(t, "no_v2_actions.sysml", r)
	wantGaveWay(t, r, "_x_om_om", "_x", derivedOf("_x_om"))
	wantGaveWay(t, r, "_x_om_om", "_x_om", derivedOf("_x_om_om"))
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Controller::Process::broadcast", "_x_om_om", "p")
}

// In a state's entry, do or exit action and in the effect of a transition with a name, a
// placeholder gives way as well: the class keeps the id derived of the node's.
func TestPlaceholderInAStatesActionOrANamedEffectGivesWay(t *testing.T) {
	named := []string{`xmi:id="_tGoCool"`, `xmi:id="_tGoCool" name="goCool"`}
	for _, c := range []struct {
		node, suffix string
		replacements []string
	}{
		{"_busyOpenNew", "_om", nil}, {"_busyOpenNew", "_p0", nil},
		{"_idleSpinNew", "_om", nil}, {"_idleSpinNew", "_p0", nil},
		{"_coolSealNew", "_om", nil}, {"_coolSealNew", "_p0", nil},
		{"_effGoCoolNew", "_om", named}, {"_effGoCoolNew", "_p0", named},
	} {
		derived := c.node + c.suffix
		data := bytes.ReplaceAll(fixtureWith(t, "empty_behaviors", c.replacements...), []byte(`"_log"`), []byte(`"`+derived+`"`))
		r := migrateProject(t, data, "p")
		wantClean(t, "empty_behaviors.sysml", r)
		wantGaveWay(t, r, derived, c.node, derivedOf(derived))
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Model::Log", derived, "p")
	}
}

// Across the documents of an archive, in either order, a placeholder gives way to a class
// whose xmi:id is derived of its node's, and takes no xmi:id the class has as well.
func TestPlaceholderGivesWayAcrossAnArchivesDocuments(t *testing.T) {
	activity := secondModel(`
    <packagedElement xmi:type="uml:Activity" xmi:id="_actA" name="ActA">
      <node xmi:type="uml:ReplyAction" xmi:id="_ph" name="reply"/>
    </packagedElement>`)
	activity = bytes.Replace(bytes.Replace(activity, []byte(`"_m2"`), []byte(`"_m1"`), 1), []byte(`"Second"`), []byte(`"First"`), 1)
	for _, id := range []string{"_ph_om", "_ph_p0", "_ph"} {
		class := secondModel(`<packagedElement xmi:type="uml:Class" xmi:id="` + id + `" name="BlockB"/>`)
		why := "it is the xmi:id of another element as well"
		if id != "_ph" {
			why = derivedOf(id)
		}
		for order, documents := range [][][]byte{{activity, class}, {class, activity}} {
			r := migrateProject(t, xmiArchive(t, documents...), "p")
			wantClean(t, "archive.sysml", r)
			wantConvertsWithDistinctIds(t, r)
			table, _ := identityTable(t, r.Notation)
			if holder := declaredIdentities(t, table)["_ph"]; holder == "First::ActA::reply" {
				t.Errorf("%s, order %d: the placeholder takes _ph", id, order)
			}
			noted := false
			for _, e := range entriesFor(r, "_ph") {
				noted = noted || strings.Contains(e.Note, "its xmi:id is not written as its identity: "+why)
			}
			if !noted {
				t.Errorf("%s, order %d: no entry of _ph notes %q: %+v", id, order, why, entriesFor(r, "_ph"))
			}
			// The class after the activity's document takes no id it shares, with or without the placeholder.
			if id == "_ph" && order == 0 {
				continue
			}
			if holder := declaredIdentities(t, table)[id]; holder != "Second::BlockB" {
				t.Errorf("%s, order %d: it identifies %q, want Second::BlockB:\n%s", id, order, holder, r.Notation)
			}
		}
	}
}
