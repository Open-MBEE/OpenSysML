package migrate_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

const loopInteger = `<type href="http://www.omg.org/spec/SysML/20181001/SysML.xmi#SysML_dataType.Integer"/>`

// nestedInALoopBody is held by the body of the post-tested loop: structured nodes three
// deep, and a loop with a loop variable, its input, a result and a variable.
const nestedInALoopBody = `<bodyPart xmi:idref="_san"/><bodyPart xmi:idref="_inL"/>
<node xmi:type="uml:StructuredActivityNode" xmi:id="_san" name="san">
  <variable xmi:type="uml:Variable" xmi:id="_temp" name="temp"/>
  <node xmi:type="uml:OpaqueAction" xmi:id="_sanAct" name="sanAct"><result xmi:type="uml:OutputPin" xmi:id="_sanPin" name="r"/><language>JavaScript</language><body>r = 1;</body></node>
  <node xmi:type="uml:StructuredActivityNode" xmi:id="_san2" name="san2">
    <node xmi:type="uml:OpaqueAction" xmi:id="_san2Act" name="san2Act"><result xmi:type="uml:OutputPin" xmi:id="_san2Pin" name="r"/><language>JavaScript</language><body>r = 1;</body></node>
  </node>
</node>
<node xmi:type="uml:LoopNode" xmi:id="_inL" name="inner" isTestedFirst="true" decider="_inTR">
  <loopVariable xmi:type="uml:OutputPin" xmi:id="_inLV" name="lv">` + loopInteger + `</loopVariable>
  <loopVariableInput xmi:type="uml:InputPin" xmi:id="_inLVi" name="lvIn">` + loopInteger + `</loopVariableInput>
  <result xmi:type="uml:OutputPin" xmi:id="_inRes" name="lvOut">` + loopInteger + `</result>
  <bodyOutput xmi:idref="_inBR"/>
  <variable xmi:type="uml:Variable" xmi:id="_inVar" name="iv"/>
  <test xmi:idref="_inT"/><bodyPart xmi:idref="_inB"/>
  <node xmi:type="uml:OpaqueAction" xmi:id="_inT" name="it"><result xmi:type="uml:OutputPin" xmi:id="_inTR" name="r"><type href="http://www.omg.org/spec/SysML/20181001/SysML.xmi#SysML_dataType.Boolean"/></result><language>JavaScript</language><body>r = false;</body></node>
  <node xmi:type="uml:OpaqueAction" xmi:id="_inB" name="ib"><result xmi:type="uml:OutputPin" xmi:id="_inBR" name="r">` + loopInteger + `</result><language>JavaScript</language><body>r = 1;</body></node>
</node>`

// besideADerivedID is the loops model holding nestedInALoopBody, with a class whose
// xmi:id would be the id derived under id.
func besideADerivedID(t *testing.T, id string) []byte {
	t.Helper()
	const at = `<bodyPart xmi:idref="_grow"/>`
	x := bytes.Replace(fixtureXMI(t, "loops"), []byte(at), []byte(at+nestedInALoopBody), 1)
	return bytes.Replace(x, []byte(`<packagedElement `),
		[]byte(`<packagedElement xmi:type="uml:Class" xmi:id="`+id+`_om" name="Other"/><packagedElement `), 1)
}

// A variable and a loop variable held inside a part of a loop keep the identity develop
// writes for them beside an id derived under theirs: only nodes and pins give way.
func TestIdentityOfALoopVariableInsideALoopPartStandsBesideAnIDDerivedUnderIt(t *testing.T) {
	for id, name := range map[string]string{"_temp": "::san::temp", "_inLV": "::inner::lv", "_inVar": "::inner::iv"} {
		r := migrateProject(t, besideADerivedID(t, id), "proj-1")
		table, _ := identityTable(t, r.Notation)
		if fqn, written := declaredIdentities(t, table)[id]; !written || !strings.HasSuffix(fqn, name) {
			t.Errorf("%s identifies %q, want the declaration %s", id, fqn, name)
		}
		if es := entriesFor(r, id); len(es) != 1 || strings.Contains(es[0].Note, "is not written as its identity") {
			t.Errorf("entries for %s = %+v", id, es)
		}
	}
}

// A node and a pin give way at any depth inside a part of a loop: within a structured
// node, within one inside that, and within a loop held by the body.
func TestIdentityGivesWayAtAnyDepthInsideALoopPart(t *testing.T) {
	for _, id := range []string{"_sanAct", "_sanPin", "_san2", "_san2Act", "_san2Pin", "_inL", "_inLVi", "_inRes", "_inT", "_inTR", "_inB", "_inBR"} {
		r := migrateProject(t, besideADerivedID(t, id), "proj-1")
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Model::Other", id+"_om", "proj-1")
		if fqn, written := declaredIdentities(t, table)[id]; written {
			t.Errorf("%s identifies %s beside %s_om, an id derived under it", id, fqn, id)
		}
	}
	// Without such an id every one of them is identified.
	const at = `<bodyPart xmi:idref="_grow"/>`
	r := migrateProject(t, bytes.Replace(fixtureXMI(t, "loops"), []byte(at), []byte(at+nestedInALoopBody), 1), "proj-1")
	table, _ := identityTable(t, r.Notation)
	ids := declaredIdentities(t, table)
	for _, id := range []string{"_san", "_sanAct", "_sanPin", "_san2", "_san2Act", "_san2Pin", "_inL", "_inLV", "_inLVi", "_inRes", "_inVar", "_inT", "_inTR", "_inB", "_inBR", "_temp"} {
		if _, written := ids[id]; !written {
			t.Errorf("%s takes no identity", id)
		}
	}
}

// A node the model names as a made action of the loop keeps its name, and so the
// qualified name develop writes; the made action takes the number.
func TestLoopPartNodeKeepsANameTheLoopWouldMake(t *testing.T) {
	node := func(id, name string) string {
		return `<node xmi:type="uml:OpaqueAction" xmi:id="` + id + `" name="` + name + `"><language>JavaScript</language><body>x = 1;</body></node>`
	}
	const setupAt, bodyAt = `<setupPart xmi:idref="_zero"/>`, `<bodyPart xmi:idref="_grow"/>`
	x := bytes.Replace(fixtureXMI(t, "loops"), []byte(setupAt), []byte(setupAt+
		`<setupPart xmi:idref="_sc"/><setupPart xmi:idref="_sl"/><setupPart xmi:idref="_sa"/>`+
		node("_sc", "cycle")+node("_sl", "closing")+node("_sa", "again")), 1)
	x = bytes.Replace(x, []byte(bodyAt), []byte(bodyAt+
		`<bodyPart xmi:idref="_pc"/><bodyPart xmi:idref="_pl"/><bodyPart xmi:idref="_pa"/>`+
		node("_pc", "cycle")+node("_pl", "closing")+node("_pa", "again")), 1)
	r := migrateProject(t, x, "proj-1")
	table, _ := identityTable(t, r.Notation)
	ids := declaredIdentities(t, table)
	for id, want := range map[string]string{
		"_sc": "Model::Loops::Looping::loop::setup::cycle",
		"_sl": "Model::Loops::Looping::loop::setup::closing",
		"_sa": "Model::Loops::Looping::loop::setup::again",
		// The loop that tests last writes no closing and no again: only cycle is numbered.
		"_pc": "Model::Loops::PostLoop::post::iterate::cycle2::body::cycle",
		"_pl": "Model::Loops::PostLoop::post::iterate::cycle2::body::closing",
		"_pa": "Model::Loops::PostLoop::post::iterate::cycle2::body::again",
	} {
		if ids[id] != want {
			t.Errorf("%s identifies %q, want %q", id, ids[id], want)
		}
	}
	wantLine(t, r.Notation, "then action iterate loop action cycle2 {")
	wantLine(t, r.Notation, "then action closing2 if not test.le.r {")
	wantLine(t, r.Notation, "} else action again2 {")
}

// A variable of a later loop of the same activity keeps a name an earlier loop makes for
// an action of its own: the made action is reserved in no scope but that of its loop.
func TestLoopVariableKeepsANameAnEarlierLoopMakes(t *testing.T) {
	x := fixtureXMI(t, "loops")
	from := bytes.Index(x, []byte(`<node xmi:type="uml:LoopNode" xmi:id="_post"`))
	upTo := bytes.Index(x, []byte(`<node xmi:type="uml:ActivityFinalNode" xmi:id="_pfinal"/>`))
	if from < 0 || upTo < from {
		t.Fatal("the fixture no longer holds the loop post before its final node")
	}
	// The second loop is the first with other ids, holding variables under the made names.
	second := bytes.ReplaceAll(x[from:upTo], []byte(`"_`), []byte(`"_b`))
	second = bytes.Replace(second, []byte(`name="post"`), []byte(`name="post2"`), 1)
	held := `<variable xmi:type="uml:Variable" xmi:id="_bv1" name="cycle"/><variable xmi:type="uml:Variable" xmi:id="_bv2" name="closing"/><variable xmi:type="uml:Variable" xmi:id="_bv3" name="again"/>`
	second = bytes.Replace(second, []byte(`<loopVariable `), []byte(held+`<loopVariable `), 1)
	x = append(append(append([]byte{}, x[:upTo]...), second...), x[upTo:]...)
	r := migrateProject(t, x, "proj-1")
	table, _ := identityTable(t, r.Notation)
	ids := declaredIdentities(t, table)
	for id, want := range map[string]string{"_bv1": "::post2::cycle", "_bv2": "::post2::closing", "_bv3": "::post2::again"} {
		if !strings.HasSuffix(ids[id], want) {
			t.Errorf("%s identifies %q, want the variable %s", id, ids[id], want)
		}
	}
	// Its own made action takes the number, so the variable is not hidden from its parts.
	wantLine(t, r.Notation, "then action iterate2 loop action cycle2 {")
}

// besideALaterLoop is the loops model with a second loop after the loop first of its
// activity: a copy under other ids, holding the variables named, the first of them read
// in its body by an action whose result pin is named readPin.
func besideALaterLoop(t *testing.T, x []byte, first, upTo, body, readPin string, variables ...string) []byte {
	t.Helper()
	from, end := bytes.Index(x, []byte(`<node xmi:type="uml:LoopNode" xmi:id="`+first+`"`)), bytes.Index(x, []byte(upTo))
	if from < 0 || end < from {
		t.Fatalf("the fixture no longer holds the loop %s before %s", first, upTo)
	}
	second := bytes.ReplaceAll(x[from:end], []byte(`"_`), []byte(`"_q`))
	held := ""
	for i, name := range variables {
		held += `<variable xmi:type="uml:Variable" xmi:id="_qv` + string(rune('0'+i)) + `" name="` + name + `"/>`
	}
	second = bytes.Replace(second, []byte(`<loopVariable `), []byte(held+`<loopVariable `), 1)
	second = bytes.Replace(second, []byte(body), []byte(body+`<bodyPart xmi:idref="_qrd"/>`+
		`<node xmi:type="uml:ReadVariableAction" xmi:id="_qrd" name="reads" variable="_qv0">`+
		`<result xmi:type="uml:OutputPin" xmi:id="_qrdR" name="`+readPin+`"/></node>`), 1)
	return append(append(append([]byte{}, x[:end]...), second...), x[end:]...)
}

// What a loop makes is reserved nowhere outside it: the variables of a later loop keep
// their names, and a read of one beside a pin under the numbered name is still written.
func TestLaterLoopKeepsTheNamesAnEarlierLoopMakes(t *testing.T) {
	const postEnd, postBody = `<node xmi:type="uml:ActivityFinalNode" xmi:id="_pfinal"/>`, `<bodyPart xmi:idref="_qgrow"/>`
	loops := fixtureXMI(t, "loops")
	// The earlier loop holds a node named cycle, so it makes cycle2 after trying cycle.
	const grow = `<bodyPart xmi:idref="_grow"/>`
	holdsCycle := bytes.Replace(loops, []byte(grow), []byte(grow+`<bodyPart xmi:idref="_pc"/>`+
		`<node xmi:type="uml:OpaqueAction" xmi:id="_pc" name="cycle"><language>JavaScript</language><body>x = 1;</body></node>`), 1)
	for _, c := range []struct {
		name string
		x    []byte
		want map[string]string
	}{
		{"a loop that tests last", besideALaterLoop(t, loops, "_post", postEnd, postBody, "cycle2", "cycle"),
			map[string]string{"_qv0": "::cycle", "_qrdR": "::reads::cycle2"}},
		{"a made name that took a number", besideALaterLoop(t, holdsCycle, "_post", postEnd, postBody, "cycle22", "cycle2", "cycle"),
			map[string]string{"_qv0": "::cycle2", "_qv1": "::cycle", "_qrdR": "::reads::cycle22"}},
		{"a loop that tests first", besideALaterLoop(t, loops, "_loop", `<node xmi:type="uml:ActivityParameterNode" xmi:id="_feed"`,
			`<bodyPart xmi:idref="_qplus"/>`, "closing2", "closing", "again", "cycle"),
			map[string]string{"_qv0": "::closing", "_qv1": "::again", "_qv2": "::cycle", "_qrdR": "::reads::closing2"}},
	} {
		r := migrateProject(t, c.x, "proj-1")
		if strings.Contains(string(r.Notation), "not migrated: ReadVariableAction") {
			t.Errorf("%s: the read of the variable is left behind", c.name)
		}
		table, _ := identityTable(t, r.Notation)
		ids := declaredIdentities(t, table)
		for id, want := range c.want {
			if !strings.HasSuffix(ids[id], want) {
				t.Errorf("%s: %s identifies %q, want %s", c.name, id, ids[id], want)
			}
		}
		if es := entriesFor(r, "_qrd"); len(es) != 1 || es[0].Verdict != migrate.Mapped {
			t.Errorf("%s: entries for the read = %+v", c.name, es)
		}
	}
}

// A part that calls an activity under a name its loop makes reaches the activity, not
// the made action around it.
func TestLoopPartCallsAnActivityNamedAsTheLoopMakes(t *testing.T) {
	x := fixtureXMI(t, "loops")
	const first = `<packagedElement xmi:type="uml:Activity" xmi:id="_loopAct"`
	activities, calls := "", ""
	for _, name := range []string{"cycle", "closing", "again"} {
		activities += `<packagedElement xmi:type="uml:Activity" xmi:id="_k` + name + `" name="` + name + `"/>`
		calls += `<bodyPart xmi:idref="_c` + name + `"/>` +
			`<node xmi:type="uml:CallBehaviorAction" xmi:id="_c` + name + `" name="calls` + name + `" behavior="_k` + name + `"/>`
	}
	x = bytes.Replace(x, []byte(first), []byte(activities+first), 1)
	const testsFirst, testsLast = `<bodyPart xmi:idref="_plus"/>`, `<bodyPart xmi:idref="_grow"/>`
	for _, body := range []string{testsFirst, testsLast} {
		if !bytes.Contains(x, []byte(body)) {
			t.Fatalf("the fixture no longer holds %s", body)
		}
	}
	x = bytes.Replace(x, []byte(testsFirst), []byte(testsFirst+calls), 1)
	x = bytes.Replace(x, []byte(testsLast), []byte(testsLast+`<bodyPart xmi:idref="_pc"/>`+
		`<node xmi:type="uml:CallBehaviorAction" xmi:id="_pc" name="callsLast" behavior="_kcycle"/>`), 1)
	r := migrateProject(t, x, "proj-1")
	for _, line := range []string{
		"action callscycle : Loops::cycle;", "action callsclosing : Loops::closing;",
		"action callsagain : Loops::again;", "action callsLast : Loops::cycle;",
	} {
		wantLine(t, r.Notation, line)
	}
	wantClean(t, "the loops model", r)
}
