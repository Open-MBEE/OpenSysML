package migrate_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// loopPart writes one part of a loop in a shape: "" one node, "starts", "diamond", "merge",
// "raise", or the id of a nested loop; last is the node its flows end at, the decider's in a test.
func loopPart(role, prefix, last, shape string) (refs, nodes string) {
	id := func(n string) string {
		if n == "d" {
			return last
		}
		return prefix + n
	}
	var ids []string
	node := func(kind, n string) {
		ids = append(ids, id(n))
		if id(n) == last && role == "test" {
			return
		}
		nodes += `<node xmi:type="uml:` + kind + `" xmi:id="` + id(n) + `" name="` + strings.TrimPrefix(id(n), "_") + `"/>`
	}
	flow := func(from, to string) {
		nodes += `<edge xmi:type="uml:ControlFlow" xmi:id="` + id(from) + id(to) + `" source="` + id(from) + `" target="` + id(to) + `"/>`
	}
	switch shape {
	case "":
		node("OpaqueAction", "d")
	case "starts":
		node("OpaqueAction", "a")
		node("OpaqueAction", "d")
	case "diamond":
		for _, n := range []string{"a", "b", "c", "d"} {
			node("OpaqueAction", n)
		}
		flow("a", "b")
		flow("a", "c")
		flow("b", "d")
		flow("c", "d")
	case "merge":
		node("OpaqueAction", "a")
		node("OpaqueAction", "d")
		node("ActivityFinalNode", "f")
		flow("a", "f")
		flow("d", "f")
	case "raise":
		node("OpaqueAction", "d")
		node("RaiseExceptionAction", "r")
		flow("d", "r")
	default:
		ids = append(ids, shape)
	}
	for _, i := range ids {
		refs += `<` + role + ` xmi:idref="` + i + `"/>`
	}
	return refs, nodes
}

// loopNodeXMI is a loop node id whose setup, test and body take the given shapes; held is
// written within it.
func loopNodeXMI(id string, testedFirst bool, setup, test, body, held string) string {
	dec := id + "T"
	sr, sn := loopPart("setupPart", id+"S", id+"Sd", setup)
	tr, tn := loopPart("test", id+"T", dec, test)
	br, bn := loopPart("bodyPart", id+"B", id+"Bd", body)
	first := "true"
	if !testedFirst {
		first = "false"
	}
	return `<node xmi:type="uml:LoopNode" xmi:id="` + id + `" name="` + strings.TrimPrefix(id, "_") + `" isTestedFirst="` + first + `" decider="` + dec + `R">` +
		sr + tr + br + sn + tn + bn +
		`<node xmi:type="uml:OpaqueAction" xmi:id="` + dec + `" name="` + strings.TrimPrefix(dec, "_") + `">
<result xmi:type="uml:OutputPin" xmi:id="` + dec + `R" name="r"><type href="http://www.omg.org/spec/SysML/20181001/SysML.xmi#SysML_dataType.Boolean"/></result>
<language>JavaScript</language><body>r = false;</body></node>` + held + `</node>`
}

// loopActivityXMI is a model of one activity Act holding nodes, which start it.
func loopActivityXMI(nodes string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001" xmlns:uml="http://www.omg.org/spec/UML/20161101" xmlns:sysml="http://www.omg.org/spec/SysML/20181001/SysML">
<uml:Model xmi:type="uml:Model" xmi:id="_m" name="Model">
<packagedElement xmi:type="uml:Activity" xmi:id="_act" name="Act">` + nodes + `</packagedElement>
</uml:Model></xmi:XMI>`)
}

// opaqueXMI is an opaque action id, named for it.
func opaqueXMI(id string) string {
	return `<node xmi:type="uml:OpaqueAction" xmi:id="` + id + `" name="` + id[1:] + `"/>`
}

// wantEveryMadeIdentityWritten fails where the report says a made id is not written.
func wantEveryMadeIdentityWritten(t *testing.T, r *migrate.Result) {
	t.Helper()
	for _, e := range r.Report.Entries {
		if strings.Contains(e.Note, "made of its xmi:id is not written") {
			t.Errorf("%s notes %q", e.ID, e.Note)
		}
	}
}

// The parts of a loop as written: setup first, then the test and the body in the order the
// loop performs them, which is the order their made names are numbered in.
func loopPartPaths(testedFirst bool) (paths, numbers [3]string) {
	if testedFirst {
		return [3]string{"setup::", "iterate::cycle::test::", "iterate::cycle::closing::again::body::"}, [3]string{"", "2", "3"}
	}
	return [3]string{"setup::", "iterate::cycle::test::", "iterate::cycle::body::"}, [3]string{"", "3", "2"}
}

// A control node made up in the setup, test or body of a loop is a member of that part and
// takes its id there, tested first or last; the report notes no made id as not written.
func TestMadeControlNodeOfEveryLoopPartIsIdentified(t *testing.T) {
	roles := [3]string{"setup", "test", "body"}
	for _, c := range []struct {
		shape string
		made  func(part int) map[string]string // made name to id
	}{
		{"starts", func(part int) map[string]string {
			return map[string]string{"fork": "_l-" + roles[part] + "-start"}
		}},
		{"diamond", func(part int) map[string]string {
			last := [3]string{"_lSd", "_lT", "_lBd"}[part]
			return map[string]string{"fork": "_l" + [3]string{"S", "T", "B"}[part] + "a-fork", "join": last + "-join"}
		}},
		{"merge", func(part int) map[string]string {
			return map[string]string{"fork": "_l-" + roles[part] + "-start", "merge": "_l" + [3]string{"S", "T", "B"}[part] + "f-merge"}
		}},
		{"raise", func(part int) map[string]string {
			return map[string]string{"terminate": "_l" + [3]string{"S", "T", "B"}[part] + "r-terminate"}
		}},
	} {
		for _, testedFirst := range []bool{true, false} {
			name := c.shape + " tested last"
			if testedFirst {
				name = c.shape + " tested first"
			}
			t.Run(name, func(t *testing.T) {
				r := migrateProject(t, loopActivityXMI(loopNodeXMI("_l", testedFirst, c.shape, c.shape, c.shape, "")), "p")
				table, idx := identityTable(t, r.Notation)
				paths, numbers := loopPartPaths(testedFirst)
				for part := range 3 {
					for made, id := range c.made(part) {
						wantIdentity(t, table, idx, "Model::Act::l::"+paths[part]+made+numbers[part], id, "p")
					}
				}
				wantEveryMadeIdentityWritten(t, r)
			})
		}
	}
}

// The control nodes of a loop nested in another loop's body are identified beside the outer
// loop's, each in its own part.
func TestMadeControlNodeOfANestedLoopIsIdentified(t *testing.T) {
	inner := loopNodeXMI("_n", false, "starts", "", "diamond", "")
	r := migrateProject(t, loopActivityXMI(loopNodeXMI("_l", true, "starts", "", "_n", inner)), "p")
	table, idx := identityTable(t, r.Notation)
	const n = "Model::Act::l::iterate::cycle::closing::again::body::n::"
	wantIdentity(t, table, idx, "Model::Act::l::setup::fork", "_l-setup-start", "p")
	wantIdentity(t, table, idx, n+"setup2::fork", "_n-setup-start", "p")
	wantIdentity(t, table, idx, n+"iterate2::cycle2::body2::fork2", "_nBa-fork", "p")
	wantIdentity(t, table, idx, n+"iterate2::cycle2::body2::join", "_nBd-join", "p")
	wantEveryMadeIdentityWritten(t, r)
}

// A loop in a structured node of an activity, both of which make a fork of their own: the
// three forks off a start take the activity's, the node's and the loop part's id.
func TestMadeControlNodeOfALoopPartStandsBesideItsOwners(t *testing.T) {
	r := migrateProject(t, loopActivityXMI(opaqueXMI("_o")+
		`<node xmi:type="uml:StructuredActivityNode" xmi:id="_s" name="s">`+opaqueXMI("_p")+
		loopNodeXMI("_l", true, "", "", "starts", "")+`</node>`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Act::fork", "_act-start", "p")
	wantIdentity(t, table, idx, "Model::Act::s::fork", "_s-start", "p")
	wantIdentity(t, table, idx, "Model::Act::s::l::iterate::cycle::closing::again::body::fork", "_l-body-start", "p")
	wantEveryMadeIdentityWritten(t, r)
}

// An id made in a loop part gives way, with a note, to an xmi:id the document writes.
func TestMadeControlNodeIdOfALoopPartGivesWay(t *testing.T) {
	const fork = "Model::Act::l::iterate::cycle::closing::again::body::'fork'"
	for _, c := range []struct{ shape, taker, of string }{
		{"starts", "_l-body-start", "_l"},
		{"diamond", "_lBa-fork", "_lBa"},
	} {
		t.Run(c.taker, func(t *testing.T) {
			r := migrateProject(t, loopActivityXMI(loopNodeXMI("_l", true, "", "", c.shape, "")+opaqueXMI(c.taker)), "p")
			if n := bytes.Count(r.Notation, []byte(`id = "`+c.taker+`"`)); n != 1 {
				t.Errorf("%s is written %d times", c.taker, n)
			}
			wantNote(t, r, c.of, entriesFor(r, c.of)[0].Verdict, "no identity is written for "+fork+": "+c.taker+" is the xmi:id of another element")
			wantEveryMadeIdentityWritten(t, r)
		})
	}
}

// The body fork of a loop _x and the start fork of a node _x-body would share one made id:
// neither takes it, and the report says so.
func TestMadeControlNodeIdsOfTwoElementsThatMeetAreNotWritten(t *testing.T) {
	r := migrateProject(t, loopActivityXMI(loopNodeXMI("_x", true, "", "", "starts", "")+
		`<node xmi:type="uml:StructuredActivityNode" xmi:id="_x-body" name="s">`+opaqueXMI("_p")+opaqueXMI("_q")+`</node>`), "p")
	wantNoMadeIdentity(t, r.Notation, "_x-body-start")
	for _, own := range []string{"_x", "_x-body"} {
		if !bytes.Contains(r.Notation, []byte(`id = "`+own+`"`)) {
			t.Errorf("%s is not written", own)
		}
	}
	var noted bool
	for _, e := range append(entriesFor(r, "_x"), entriesFor(r, "_x-body")...) {
		noted = noted || strings.Contains(e.Note, "the identity _x-body-start made of its xmi:id is not written: it is the id of ")
	}
	if !noted {
		t.Errorf("no note: %+v %+v", entriesFor(r, "_x"), entriesFor(r, "_x-body"))
	}
}
