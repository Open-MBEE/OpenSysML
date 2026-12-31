package migrate_test

import (
	"bytes"
	"strings"
	"testing"
)

// timingMembers are members written for the duration observations of acquisition.xmi: each
// observation's attribute and start attribute, and the stamp at each end of a node.
var timingMembers = []struct{ member, id string }{
	{"Time_Loop", "_span"},
	{"'Time_Loop start'", "_span-started"},
	{"Time_Between", "_between"},
	{"'Time_Between start'", "_between-started"},
	{"Time_Attempt", "_single"},
	{"'Time_Attempt start'", "_single-started"},
	{"stamp", "_set-start-stamp"},
	{"stamp3", "_set-end-stamp"},
	{"stamp4", "_found-start-stamp"},
	{"stamp2", "_found-end-stamp"},
	{"stamp10", "_final-start-stamp"},
}

const acquire = "Model::Observatory::acquire::"

// The attributes of a duration observation and the stamps beside its nodes take ids made of
// the observation's and the node's xmi:id, the same on a second migration.
func TestTimingMembersTakeIdsMadeOfTheObservationAndTheNode(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "acquisition"), "p")
	if again := migrateProject(t, fixtureWith(t, "acquisition"), "p"); !bytes.Equal(r.Notation, again.Notation) {
		t.Error("a second migration writes another notation")
	}
	table, idx := identityTable(t, r.Notation)
	for _, c := range timingMembers {
		wantIdentity(t, table, idx, acquire+strings.Trim(c.member, "'"), c.id, "p")
		if n := bytes.Count(r.Notation, []byte(`id = "`+c.id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", c.id, n)
		}
	}
	wantEveryMadeIdentityWritten(t, r)
}

// The ids follow a rename of the observation and of the node a stamp is beside.
func TestTimingMemberIdsFollowARename(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "acquisition",
		`xmi:id="_span" name="Time_Loop"`, `xmi:id="_span" name="Lap"`,
		`xmi:id="_set" name="first attempt"`, `xmi:id="_set" name="opening"`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, acquire+"Lap", "_span", "p")
	wantIdentity(t, table, idx, acquire+"Lap start", "_span-started", "p")
	wantIdentity(t, table, idx, acquire+"stamp", "_set-start-stamp", "p")
	wantIdentity(t, table, idx, acquire+"stamp3", "_set-end-stamp", "p")
}

// A made id gives way, with a note, to an xmi:id the document writes; the others stand.
func TestTimingMemberIdGivesWay(t *testing.T) {
	for id, source := range map[string]string{"_span-started": "_span", "_set-end-stamp": "_set"} {
		const at = `<packagedElement xmi:type="uml:Class" xmi:id="_obs"`
		taker := `<packagedElement xmi:type="uml:Class" xmi:id="` + id + `" name="Taker"/>
    `
		data := fixtureWith(t, "acquisition")
		if !bytes.Contains(data, []byte(at)) {
			t.Fatalf("the fixture has no %s", at)
		}
		r := migrateProject(t, bytes.Replace(data, []byte(at), []byte(taker+at), 1), "p")
		if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
			t.Errorf("%s is written %d times", id, n)
		}
		var noted bool
		for _, e := range entriesFor(r, source) {
			noted = noted || strings.Contains(e.Note, id+" is the xmi:id of another element")
		}
		if !noted {
			t.Errorf("entries = %+v", entriesFor(r, source))
		}
		for _, other := range []string{"_span", "_set-start-stamp", "_between-started"} {
			if !bytes.Contains(r.Notation, []byte(`id = "`+other+`"`)) {
				t.Errorf("%s is not written", other)
			}
		}
	}
}

// A stamp takes no id where its node's own xmi:id is not written, nor an observation's
// attributes where the observation's is not; none is written without a project id.
func TestTimingMemberIdGoesWithItsSources(t *testing.T) {
	data := fixtureWith(t, "acquisition")
	for _, id := range []string{"_set", "_span"} {
		data = bytes.ReplaceAll(data, []byte(`"`+id+`"`), []byte(`"`+id+`:x"`))
	}
	r := migrateProject(t, data, "p")
	for _, id := range []string{"_set-start-stamp", "_set:x-start-stamp", "_set-end-stamp", "_span", "_span:x", "_span-started", "_span:x-started", "_init-start-stamp"} {
		wantNoMadeIdentity(t, r.Notation, id)
	}
	if !bytes.Contains(r.Notation, []byte(`id = "_found-end-stamp"`)) || !bytes.Contains(r.Notation, []byte(`id = "_between-started"`)) {
		t.Error("the ids beside a source whose id is not written are not written")
	}
	wantEveryMadeIdentityWritten(t, r)
	bare := migrateProject(t, fixtureWith(t, "acquisition"), "").Notation
	for _, c := range timingMembers {
		wantNoMadeIdentity(t, bare, c.id)
	}
}

// An observation's start attribute takes no id where the observation's own, written first, is
// taken back; the stamps beside its nodes keep theirs.
func TestTimingMemberIdGoesWithATakenBackObservations(t *testing.T) {
	data := bytes.ReplaceAll(fixtureWith(t, "acquisition"), []byte(`"_span"`), []byte(`"_obs_om"`))
	r := migrateProject(t, data, "p")
	wantNoMadeIdentity(t, r.Notation, "_obs_om")
	wantNoMadeIdentity(t, r.Notation, "_obs_om-started")
	notes := ""
	for _, e := range entriesFor(r, "_obs_om") {
		notes += e.Note
	}
	if !strings.Contains(notes, "its xmi:id is not written as its identity: it is the owning-membership id of Model::Observatory") {
		t.Errorf("_obs_om notes = %q", notes)
	}
	for _, other := range []string{"_set-start-stamp", "_found-end-stamp", "_between", "_between-started"} {
		if !bytes.Contains(r.Notation, []byte(`id = "`+other+`"`)) {
			t.Errorf("%s is not written", other)
		}
	}
}

// The payload id made of a port whose xmi:id would be an id derived under an id written here
// is not written, and the port's entry says so; the port and the timing member keep theirs.
func TestTimingMemberIdTakesBackAPayloadIdDerivedUnderIt(t *testing.T) {
	for id, member := range map[string]string{
		"_span":            "Time_Loop",
		"_span-started":    "Time_Loop start",
		"_set-start-stamp": "stamp",
	} {
		t.Run(id, func(t *testing.T) {
			const at, end = `<packagedElement xmi:type="uml:Class" xmi:id="_obs"`, `</xmi:XMI>`
			block := `<packagedElement xmi:type="uml:Class" xmi:id="_b" name="Blk">
      <ownedAttribute xmi:type="uml:Port" xmi:id="` + id + `_p" name="feed" type="_speed" aggregation="composite"/>
    </packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_speed" name="Speed"/>
    `
			applied := `<sysml:Block xmi:id="_sb" base_Class="_b"/>
  <sysml:FlowPort xmi:id="_fp" base_Port="` + id + `_p" direction="out"/>
`
			r := migrateProject(t, fixtureWith(t, "acquisition", at, block+at, end, applied+end), "p")
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, acquire+member, id, "p")
			wantIdentity(t, table, idx, "Model::Blk::feed", id+"_p", "p")
			wantNoMadeIdentity(t, r.Notation, id+"_p-payload")
			notes := ""
			for _, e := range entriesFor(r, id+"_p") {
				notes += e.Note
			}
			want := "the identity " + id + "_p-payload made of its xmi:id is not written: it is an expression-node id of " + acquire + member
			if !strings.Contains(notes, want) {
				t.Errorf("%s_p notes = %q, want %q", id, notes, want)
			}
		})
	}
}

// An observation's xmi:id gives way to an xmi:id of the document that is an id derived of it:
// that one stays written, neither attribute of the observation takes an id, and its entry says so.
func TestTimingObservationIdGivesWayToAnIdDerivedOfIt(t *testing.T) {
	for _, derived := range []string{"_span_om", "_span_p0"} {
		t.Run(derived, func(t *testing.T) {
			data := bytes.ReplaceAll(fixtureWith(t, "acquisition"), []byte(`"_config"`), []byte(`"`+derived+`"`))
			r := migrateProject(t, data, "p")
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Group 0", derived, "p")
			wantNoMadeIdentity(t, r.Notation, "_span")
			wantNoMadeIdentity(t, r.Notation, "_span-started")
			notes := ""
			for _, e := range entriesFor(r, "_span") {
				notes += e.Note
			}
			want := "no identity is written for " + acquire + "Time_Loop: the xmi:id " + derived + " of another element is an id derived of _span"
			if !strings.Contains(notes, want) {
				t.Errorf("_span notes = %q, want %q", notes, want)
			}
			for _, e := range entriesFor(r, derived) {
				if strings.Contains(e.Note, "is not written") {
					t.Errorf("%s notes = %q", derived, e.Note)
				}
			}
			for _, other := range []string{"_set-start-stamp", "_found-end-stamp", "_between", "_between-started"} {
				if !bytes.Contains(r.Notation, []byte(`id = "`+other+`"`)) {
					t.Errorf("%s is not written", other)
				}
			}
		})
	}
}

// A start attribute's and a stamp's id give way to the same id made for a member of a
// reception's accept loop via a port: that member keeps it, and the timing source's entry says so.
func TestTimingMemberIdGivesWayToAReceptionRouteMembers(t *testing.T) {
	for _, c := range []struct{ port, node, observation, id, source, timing, route string }{
		{"x-started", "_work", "_rcvSet-receive-via-x", "_rcvSet-receive-via-x-started", "_rcvSet-receive-via-x",
			"Model::TimingAct::'Elapsed start'", "Model::Heater::setLevel::receive via rx"},
		{"y-start-stamp", "_rcvSet-run-via-y", "_elapsed", "_rcvSet-run-via-y-start-stamp", "_rcvSet-run-via-y",
			"Model::TimingAct::stamp", "Model::Heater::setLevel::run via rx"},
	} {
		t.Run(c.id, func(t *testing.T) {
			const at = `<packagedElement xmi:type="uml:Class" xmi:id="_thermostat"`
			activity := `<packagedElement xmi:type="uml:Activity" xmi:id="_tact" name="TimingAct">
      <node xmi:type="uml:InitialNode" xmi:id="_ti"/>
      <node xmi:type="uml:CallBehaviorAction" xmi:id="` + c.node + `" name="work"/>
      <node xmi:type="uml:ActivityFinalNode" xmi:id="_tf"/>
      <edge xmi:type="uml:ControlFlow" xmi:id="_te1" source="_ti" target="` + c.node + `"/>
      <edge xmi:type="uml:ControlFlow" xmi:id="_te2" source="` + c.node + `" target="_tf"/>
      <observation xmi:type="uml:DurationObservation" xmi:id="` + c.observation + `" name="Elapsed">
        <event xmi:idref="` + c.node + `"/>
      </observation>
    </packagedElement>
    `
			data := bytes.ReplaceAll(fixtureWith(t, "heater_receptions", at, activity+at), []byte(`"_rx"`), []byte(`"`+c.port+`"`))
			r := migrateProject(t, data, "p")
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, c.route, c.id, "p")
			if n := bytes.Count(r.Notation, []byte(`id = "`+c.id+`"`)); n != 1 {
				t.Errorf("%s is written %d times", c.id, n)
			}
			notes := ""
			for _, e := range entriesFor(r, c.source) {
				notes += e.Note
			}
			if !strings.Contains(notes, "no identity is written for "+c.timing+": "+c.id+" is the identity of Model::Heater::setLevel::") {
				t.Errorf("%s notes = %q", c.source, notes)
			}
			for _, e := range entriesFor(r, "_rcvSet") {
				if strings.Contains(e.Note, c.id) {
					t.Errorf("_rcvSet notes = %q", e.Note)
				}
			}
		})
	}
}

// The timing members of an activity written inline, as a state's entry, do or exit action or
// as a named transition's effect, take their ids as those of any activity do.
func TestTimingMembersOfAnInlineActivityTakeTheirIds(t *testing.T) {
	const open, shut = `<ownedBehavior xmi:type="uml:Activity" xmi:id="_acq" name="Acquire">`, `</ownedBehavior>`
	whole := string(fixtureWith(t, "acquisition"))
	head, rest, found := strings.Cut(whole, open)
	body, tail, closed := strings.Cut(rest, shut)
	if !found || !closed {
		t.Fatal("the fixture has no Acquire activity")
	}
	for _, kind := range []string{"entry", "doActivity", "exit"} {
		t.Run(kind, func(t *testing.T) {
			machine := `<ownedBehavior xmi:type="uml:StateMachine" xmi:id="_life" name="Life">
        <region xmi:type="uml:Region" xmi:id="_lifeR" name="main">
          <subvertex xmi:type="uml:Pseudostate" xmi:id="_lifeI"/>
          <subvertex xmi:type="uml:State" xmi:id="_busy" name="Busy">
            <` + kind + ` xmi:type="uml:Activity" xmi:id="_acq" name="Acquire">` + body + `</` + kind + `>
          </subvertex>
          <subvertex xmi:type="uml:State" xmi:id="_rest" name="Rest"/>
          <transition xmi:type="uml:Transition" xmi:id="_lifeT" source="_lifeI" target="_busy"/>
          <transition xmi:type="uml:Transition" xmi:id="_go" name="go" source="_busy" target="_rest">
            <effect xmi:type="uml:Activity" xmi:id="_eff" name="Eff">
              <node xmi:type="uml:InitialNode" xmi:id="_effI"/>
              <node xmi:type="uml:CallBehaviorAction" xmi:id="_step" name="step"/>
              <node xmi:type="uml:ActivityFinalNode" xmi:id="_effF"/>
              <edge xmi:type="uml:ControlFlow" xmi:id="_effE1" source="_effI" target="_step"/>
              <edge xmi:type="uml:ControlFlow" xmi:id="_effE2" source="_step" target="_effF"/>
              <observation xmi:type="uml:DurationObservation" xmi:id="_lap" name="Lap">
                <event xmi:idref="_step"/>
              </observation>
            </effect>
          </transition>
        </region>
      `
			r := migrateProject(t, []byte(head+machine+shut+tail), "p")
			for _, written := range []string{"attribute Time_Loop ", "attribute 'Time_Loop start' ", "attribute Lap ", "attribute 'Lap start' ",
				`id = "_set"`, `id = "_found"`, `id = "_step"`} {
				if !bytes.Contains(r.Notation, []byte(written)) {
					t.Errorf("%s is not written", written)
				}
			}
			wantClean(t, "inline.sysml", r)
			const busy, eff = "Model::Observatory::Life::Busy::Acquire", "Model::Observatory::Life::go::Eff"
			for _, about := range [][2]string{{busy, "_acq"}, {busy + "::Time_Loop", "_span"}, {busy + "::'Time_Loop start'", "_span-started"},
				{eff, "_eff"}, {eff + "::Lap", "_lap"}, {eff + "::'Lap start'", "_lap-started"}} {
				wantIdentityLine(t, r.Notation, about[0], about[1])
			}
			for _, id := range []string{"_set-start-stamp", "_found-end-stamp", "_step-start-stamp", "_step-end-stamp"} {
				if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
					t.Errorf("%s is written %d times, want once", id, n)
				}
			}
		})
	}
}

// The timing members of an observation a loop node owns are written in the loop's parts and
// take no id, with a note on the observation's and the node's entry; the node keeps its own.
func TestTimingMembersOfALoopOwnedObservationTakeNoId(t *testing.T) {
	const first = `<node xmi:type="uml:OpaqueAction" xmi:id="_zero" name="zero">`
	const unreached = "no name written at its annotation reaches the declaration written for it"
	for _, event := range []string{"_zero", "_inc"} {
		t.Run(event, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "loops", first, `<observation xmi:type="uml:DurationObservation" xmi:id="_lpObs" name="InPart">
            <event xmi:idref="`+event+`"/>
          </observation>
          `+first), "p")
			for _, written := range []string{"attribute InPart ", "attribute 'InPart start' ", `id = "` + event + `"`} {
				if !bytes.Contains(r.Notation, []byte(written)) {
					t.Errorf("%s is not written", written)
				}
			}
			if !bytes.Contains(r.Notation, []byte(":= localClock.currentTime")) {
				t.Error("no stamp reads the clock")
			}
			for _, id := range []string{"_lpObs", "_lpObs-started", event + "-start-stamp", event + "-end-stamp"} {
				wantNoMadeIdentity(t, r.Notation, id)
			}
			for id, notes := range map[string][]string{
				"_lpObs": {"its xmi:id is not written as its identity: " + unreached},
				event: {
					"the identity " + event + "-start-stamp made of its xmi:id is not written: " + unreached,
					"the identity " + event + "-end-stamp made of its xmi:id is not written: " + unreached,
				},
			} {
				got := ""
				for _, e := range entriesFor(r, id) {
					got += e.Note
				}
				for _, want := range notes {
					if !strings.Contains(got, want) {
						t.Errorf("%s notes = %q, want %q", id, got, want)
					}
				}
			}
		})
	}
}
