package migrate_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

// writtenID matches an identity annotation's id.
var writtenID = regexp.MustCompile(`\bid = "([^"]+)"`)

// madeControlNodes are control nodes the migrator writes for a behavior or a node, each with
// the id made of that element's xmi:id.
var madeControlNodes = []struct{ fixture, fqn, id string }{
	{"variables", "Model::Vars::Variables::fork", "_vars-start"},
	{"variables", "Model::Vars::Variables::nest::fork", "_nest-start"},
	{"variables", "Model::Vars::Raising::terminate", "_raise-terminate"},
	{"variables", "Model::Vars::Raising::nestRaise::terminate", "_raiseNested-terminate"},
	{"stub_actions", "Model::Rig::sampling::fork", "_stamp-fork"},
	{"stub_actions", "Model::Rig::sampling::join", "_recordCall-join"},
	{"acquisition", "Model::Observatory::acquire::fork2", "_abort-fork"},
	{"loops", "Model::Loops::BadLoops::merge", "_bfinal-merge"},
	{"loops", "Model::Loops::PlainLoop::plain::fork", "_plain-start"},
	{"heater_receptions", "Model::Heater::setLevel::spread", "_rcvSet-spread"},
	{"accept_via_context_port", "Model::Receiver::ping::spread", "_reception-spread"},
}

// A fork, join, merge or terminate the migrator writes takes an id made of the xmi:id of the
// behavior or node it is written for, the same on a second migration.
func TestMadeControlNodeTakesAnIdMadeOfItsSourcesXMIID(t *testing.T) {
	notations := map[string][]byte{}
	for _, c := range madeControlNodes {
		if notations[c.fixture] == nil {
			notations[c.fixture] = migrateProject(t, fixtureWith(t, c.fixture), "p").Notation
			if again := migrateProject(t, fixtureWith(t, c.fixture), "p"); !bytes.Equal(notations[c.fixture], again.Notation) {
				t.Errorf("a second migration of %s writes another notation", c.fixture)
			}
		}
		table, idx := identityTable(t, notations[c.fixture])
		wantIdentity(t, table, idx, c.fqn, c.id, "p")
	}
}

// The id follows a rename of the node and of the behavior it is made of.
func TestMadeControlNodeIdFollowsARename(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "stub_actions",
		`xmi:id="_recordCall" name="record"`, `xmi:id="_recordCall" name="log"`,
		`xmi:id="_stamp" name="stamp"`, `xmi:id="_stamp" name="mark"`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rig::sampling::fork", "_stamp-fork", "p")
	wantIdentity(t, table, idx, "Model::Rig::sampling::join", "_recordCall-join", "p")
	r = migrateProject(t, fixtureWith(t, "variables",
		`xmi:id="_vars" name="Variables"`, `xmi:id="_vars" name="Slots"`), "p")
	table, idx = identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Vars::Slots::fork", "_vars-start", "p")
}

// A made id gives way, with a note, to an xmi:id the document writes.
func TestMadeControlNodeIdGivesWay(t *testing.T) {
	for _, c := range []struct{ fixture, at, taker, of, fqn string }{
		{"variables", `<packagedElement xmi:type="uml:Activity" xmi:id="_vars"`, "_vars-start", "_vars", "Model::Vars::Variables::'fork'"},
		{"variables", `<packagedElement xmi:type="uml:Activity" xmi:id="_vars"`, "_raise-terminate", "_raise", "Model::Vars::Raising::'terminate'"},
		{"stub_actions", `<ownedBehavior xmi:type="uml:Activity" xmi:id="_sampling"`, "_stamp-fork", "_stamp", "Model::Rig::sampling::'fork'"},
		{"stub_actions", `<ownedBehavior xmi:type="uml:Activity" xmi:id="_sampling"`, "_recordCall-join", "_recordCall", "Model::Rig::sampling::'join'"},
		{"loops", `<packagedElement xmi:type="uml:Activity" xmi:id="_badAct"`, "_bfinal-merge", "_bfinal", "Model::Loops::BadLoops::'merge'"},
		{"heater_receptions", `<ownedReception xmi:type="uml:Reception" xmi:id="_rcvSet"`, "_rcvSet-spread", "_rcvSet", "Model::Heater::setLevel::spread"},
	} {
		t.Run(c.taker, func(t *testing.T) {
			taker := `<packagedElement xmi:type="uml:Class" xmi:id="` + c.taker + `" name="Taker"/>
    `
			if !strings.HasPrefix(c.at, "<packagedElement") {
				taker = `<ownedAttribute xmi:type="uml:Property" xmi:id="` + c.taker + `" name="taker"/>
    `
			}
			r := migrateProject(t, fixtureWith(t, c.fixture, c.at, taker+c.at), "p")
			if n := bytes.Count(r.Notation, []byte(`id = "`+c.taker+`"`)); n != 1 {
				t.Errorf("%s is written %d times", c.taker, n)
			}
			if !bytes.Contains(r.Notation, []byte(`id = "`+c.of+`"`)) {
				t.Errorf("%s is not written", c.of)
			}
			var noted bool
			for _, e := range entriesFor(r, c.of) {
				noted = noted || strings.Contains(e.Note, "no identity is written for "+c.fqn+": "+c.taker+" is the xmi:id of another element")
			}
			if !noted {
				t.Errorf("entries = %+v", entriesFor(r, c.of))
			}
		})
	}
}

// A control node of an activity takes no id where the behavior's or the node's own xmi:id is
// not written; none is written without a project id.
func TestMadeControlNodeIdGoesWithItsOwn(t *testing.T) {
	for _, c := range []struct{ fixture, id, role string }{
		{"variables", "_vars", "-start"},
		{"variables", "_raise", "-terminate"},
		{"stub_actions", "_stamp", "-fork"},
		{"stub_actions", "_recordCall", "-join"},
		{"loops", "_bfinal", "-merge"},
		{"heater_receptions", "_rcvSet", "-spread"},
	} {
		t.Run(c.id, func(t *testing.T) {
			data := bytes.ReplaceAll(fixtureWith(t, c.fixture), []byte(`"`+c.id+`"`), []byte(`"`+c.id+`:x"`))
			r := migrateProject(t, data, "p")
			if bytes.Contains(r.Notation, []byte(c.id+":x")) {
				t.Errorf("%s:x is written as an identity:\n%s", c.id, r.Notation)
			}
			wantNoMadeIdentity(t, r.Notation, c.id+c.role)
		})
	}
	for _, c := range madeControlNodes {
		wantNoMadeIdentity(t, migrateProject(t, fixtureWith(t, c.fixture), "").Notation, c.id)
	}
}

// Every fork, join, merge and terminate the migrator makes up in the control-flow fixtures
// is identified, but those written for a node whose own xmi:id is not written; each id once.
func TestEveryMadeControlNodeIsIdentified(t *testing.T) {
	left := map[string]int{"acquisition": 2, "empty_behaviors": 1}
	for _, fixture := range []string{"accept_via_context_port", "acquisition", "adjunct_properties", "calc_context",
		"decision_property_probability", "empty_behaviors", "heater_receptions", "loops", "object_flows",
		"ported_calls", "simconfig", "stub_actions", "variables", "weighted_decision"} {
		t.Run(fixture, func(t *testing.T) {
			notation := string(migrateProject(t, fixtureWith(t, fixture), "p").Notation)
			control := map[string]bool{}
			for _, m := range controlNode.FindAllStringSubmatch(notation, -1) {
				control[m[1]+m[2]] = true
			}
			made := strings.Count(notation, "fork spread;")
			for _, m := range standIns.FindAllStringSubmatch(notation, -1) {
				for _, name := range strings.Split(m[1], ", ") {
					if control[name] {
						made++
					}
				}
			}
			ids := 0
			seen := map[string]bool{}
			for _, m := range writtenID.FindAllStringSubmatch(notation, -1) {
				if seen[m[1]] {
					t.Errorf("%s is written twice", m[1])
				}
				seen[m[1]] = true
				if madeControlID.MatchString(m[1]) {
					ids++
				}
			}
			if made == 0 || made-ids != left[fixture] {
				t.Errorf("%d control nodes are made and %d identified, with %d to be left", made, ids, left[fixture])
			}
		})
	}
}

var (
	// controlNode matches a control node's declaration, standIns a body's stand-in members.
	controlNode   = regexp.MustCompile(`(?m)^\s*(?:(?:fork|join|merge) (\S+);|action (\S+) terminate;)$`)
	standIns      = regexp.MustCompile(`(?m)MigrationMetadata::StandIn about (.*);$`)
	madeControlID = regexp.MustCompile(`-(start|fork|join|merge|terminate|spread)$`)
)

// The fixture's loop with two nodes starting its body, with a fork and a join in it, and with
// a loop variable named as the fork would be: each made node takes its id in the body.
func TestMadeControlNodeOfTheFixtureLoopsBodyIsIdentified(t *testing.T) {
	const body = "Model::Loops::Looping::loop::iterate::cycle::closing::again::body::"
	const flow = `<edge xmi:type="uml:ControlFlow" xmi:id="_bc1" source="_plus" target="_inc"/>`
	r := migrateProject(t, fixtureWith(t, "loops", flow, ``), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, body+"fork", "_loop-body-start", "p")
	wantEveryMadeIdentityWritten(t, r)
	r = migrateProject(t, fixtureWith(t, "loops",
		flow, flow+`<edge xmi:type="uml:ControlFlow" xmi:id="_bc9" source="_plus" target="_last"/>`), "p")
	table, idx = identityTable(t, r.Notation)
	wantIdentity(t, table, idx, body+"fork", "_plus-fork", "p")
	wantIdentity(t, table, idx, body+"join", "_last-join", "p")
	wantEveryMadeIdentityWritten(t, r)
	r = migrateProject(t, fixtureWith(t, "loops", flow, ``,
		`xmi:id="_lvI" name="i"`, `xmi:id="_lvI" name="fork"`), "p")
	table, idx = identityTable(t, r.Notation)
	wantIdentity(t, table, idx, body+"fork2", "_loop-body-start", "p")
	wantIdentity(t, table, idx, "Model::Loops::Looping::loop::fork", "_lvI", "p")
	wantEveryMadeIdentityWritten(t, r)
}
