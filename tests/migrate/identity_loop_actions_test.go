package migrate_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// madeLoopActions are actions the migrator makes up for a loop of the loops fixture, each
// with the id made of the loop's xmi:id.
var madeLoopActions = []struct{ fqn, id string }{
	{"Model::Loops::Looping::loop::setup", "_loop-setup"},
	{"Model::Loops::Looping::loop::iterate", "_loop-iterate"},
	{"Model::Loops::Looping::loop::iterate::cycle", "_loop-cycle"},
	{"Model::Loops::Looping::loop::iterate::cycle::test", "_loop-test"},
	{"Model::Loops::Looping::loop::iterate::cycle::closing", "_loop-closing"},
	{"Model::Loops::Looping::loop::iterate::cycle::closing::again", "_loop-again"},
	{"Model::Loops::Looping::loop::iterate::cycle::closing::again::body", "_loop-body"},
	{"Model::Loops::Looping::loop::iterate::cycle::closing::again::next", "_loop-next"},
	{"Model::Loops::Looping::loop::results", "_loop-results"},
	{"Model::Loops::PostLoop::post::iterate", "_post-iterate"},
	{"Model::Loops::PostLoop::post::iterate::cycle", "_post-cycle"},
	{"Model::Loops::PostLoop::post::iterate::cycle::body", "_post-body"},
	{"Model::Loops::PostLoop::post::iterate::cycle::next", "_post-next"},
	{"Model::Loops::PostLoop::post::iterate::cycle::test", "_post-test"},
	{"Model::Loops::PostLoop::post::results", "_post-results"},
	{"Model::Loops::BadLoops::names::iterate::cycle::test2", "_names-test"},
	{"Model::Loops::BadLoops::names::iterate::cycle::closing::again::body", "_names-body"},
}

// Each action made up for a loop takes an id made of the loop's xmi:id and what it is of the
// loop, the same on a second migration, and a loop tested last has no closing, again or setup.
func TestMadeLoopActionTakesAnIdMadeOfTheLoopsXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "loops"), "p")
	if again := migrateProject(t, fixtureWith(t, "loops"), "p"); !bytes.Equal(r.Notation, again.Notation) {
		t.Error("a second migration writes another notation")
	}
	table, idx := identityTable(t, r.Notation)
	for _, c := range madeLoopActions {
		wantIdentity(t, table, idx, c.fqn, c.id, "p")
	}
	for _, id := range []string{"_post-closing", "_post-again", "_post-setup", "_loop-ended"} {
		wantNoMadeIdentity(t, r.Notation, id)
	}
	wantEveryMadeIdentityWritten(t, r)
}

// The ids follow a rename of the loop, and a loop within a loop's body takes its own.
func TestMadeLoopActionIdFollowsARenameAndANesting(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "loops", `xmi:id="_post" name="post"`, `xmi:id="_post" name="after"`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Loops::PostLoop::after::iterate::cycle::next", "_post-next", "p")

	inner := loopNodeXMI("_n", false, "starts", "", "diamond", "")
	r = migrateProject(t, loopActivityXMI(loopNodeXMI("_l", true, "starts", "", "_n", inner)), "p")
	table, idx = identityTable(t, r.Notation)
	const n = "Model::Act::l::iterate::cycle::closing::again::body::n::"
	wantIdentity(t, table, idx, "Model::Act::l::iterate::cycle::closing::again::body", "_l-body", "p")
	wantIdentity(t, table, idx, "Model::Act::l::setup", "_l-setup", "p")
	wantIdentity(t, table, idx, n+"setup2", "_n-setup", "p")
	wantIdentity(t, table, idx, n+"iterate2::cycle2", "_n-cycle", "p")
	wantIdentity(t, table, idx, n+"iterate2::cycle2::body2", "_n-body", "p")
	wantIdentity(t, table, idx, n+"iterate2::cycle2::next2", "_n-next", "p")
	wantIdentity(t, table, idx, n+"results2", "_n-results", "p")
	wantEveryMadeIdentityWritten(t, r)
}

// A made id gives way, with a note, to an xmi:id the document writes; the others stand.
func TestMadeLoopActionIdGivesWay(t *testing.T) {
	const at = `<packagedElement xmi:type="uml:Activity" xmi:id="_badAct"`
	for _, taker := range []string{"_loop-body", "_loop-iterate", "_post-next"} {
		t.Run(taker, func(t *testing.T) {
			class := `<packagedElement xmi:type="uml:Class" xmi:id="` + taker + `" name="Taker"/>
      `
			r := migrateProject(t, fixtureWith(t, "loops", at, class+at), "p")
			if n := bytes.Count(r.Notation, []byte(`id = "`+taker+`"`)); n != 1 {
				t.Errorf("%s is written %d times", taker, n)
			}
			of := taker[:strings.LastIndex(taker, "-")]
			var noted bool
			for _, e := range entriesFor(r, of) {
				noted = noted || strings.Contains(e.Note, taker+" is the xmi:id of another element")
			}
			if !noted {
				t.Errorf("entries = %+v", entriesFor(r, of))
			}
			if !bytes.Contains(r.Notation, []byte(`id = "`+of+`-results"`)) {
				t.Errorf("%s-results is not written", of)
			}
		})
	}
}

// A loop's made actions take no id where the loop's own xmi:id is not written; none is
// written without a project id.
func TestMadeLoopActionIdGoesWithTheLoops(t *testing.T) {
	data := bytes.ReplaceAll(fixtureWith(t, "loops"), []byte(`"_loop"`), []byte(`"_loop:x"`))
	r := migrateProject(t, data, "p")
	bare := migrateProject(t, fixtureWith(t, "loops"), "")
	for _, c := range madeLoopActions {
		if strings.HasPrefix(c.id, "_loop-") {
			wantNoMadeIdentity(t, r.Notation, c.id)
		}
		wantNoMadeIdentity(t, bare.Notation, c.id)
	}
	if !bytes.Contains(r.Notation, []byte(`id = "_post-next"`)) {
		t.Error("_post-next is not written beside a loop whose id is not")
	}
}

// A part of a loop and the fork made off the part's start each take an id of the loop's:
// `-setup` beside `-setup-start`, and so for the test and the body, each written once.
func TestMadeLoopActionIdStandsBesideItsPartsStartFork(t *testing.T) {
	roles := [3]string{"setup", "test", "body"}
	for _, testedFirst := range []bool{true, false} {
		name := "tested last"
		if testedFirst {
			name = "tested first"
		}
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, loopActivityXMI(loopNodeXMI("_l", testedFirst, "starts", "starts", "starts", "")), "p")
			table, idx := identityTable(t, r.Notation)
			paths, numbers := loopPartPaths(testedFirst)
			for part, role := range roles {
				wantIdentity(t, table, idx, "Model::Act::l::"+strings.TrimSuffix(paths[part], "::"), "_l-"+role, "p")
				wantIdentity(t, table, idx, "Model::Act::l::"+paths[part]+"fork"+numbers[part], "_l-"+role+"-start", "p")
				for _, id := range []string{"_l-" + role, "_l-" + role + "-start"} {
					if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
						t.Errorf("%s is written %d times", id, n)
					}
				}
			}
			wantEveryMadeIdentityWritten(t, r)
			for _, e := range r.Report.Entries {
				if strings.Contains(e.Note, "no identity is written") {
					t.Errorf("%s notes %q", e.ID, e.Note)
				}
			}
		})
	}
}

// The payload id made of a port whose xmi:id would be an id derived under a loop action's
// made id is not written, and the port's entry says so; the port and the action keep theirs.
func TestMadeLoopActionIdTakesBackAPayloadIdDerivedUnderIt(t *testing.T) {
	members := `
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Blk">
      <ownedAttribute xmi:type="uml:Port" xmi:id="_l-iterate_p" name="feed" type="_speed" aggregation="composite"/>
    </packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_speed" name="Speed"/>
    <packagedElement xmi:type="uml:Activity" xmi:id="_act" name="Act">` + loopNodeXMI("_l", true, "starts", "", "diamond", "") + `</packagedElement>`
	r := migrateDocumentOptions(t, members, `
  <sysml:Block xmi:id="_sb" base_Class="_b"/>
  <sysml:FlowPort xmi:id="_fp" base_Port="_l-iterate_p" direction="out"/>`, migrate.Options{ProjectID: "p"})
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Act::l::iterate", "_l-iterate", "p")
	wantIdentity(t, table, idx, "Model::Blk::feed", "_l-iterate_p", "p")
	wantNoMadeIdentity(t, r.Notation, "_l-iterate_p-payload")
	notes := ""
	for _, e := range entriesFor(r, "_l-iterate_p") {
		notes += e.Note
	}
	const want = "the identity _l-iterate_p-payload made of its xmi:id is not written: it is an expression-node id of Model::Act::l::iterate"
	if !strings.Contains(notes, want) {
		t.Errorf("_l-iterate_p notes = %q, want %q", notes, want)
	}
}
