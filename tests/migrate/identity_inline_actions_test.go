package migrate_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

// wantIdentityLine fails unless notation states id as the identity of the declaration about names.
func wantIdentityLine(t *testing.T, notation []byte, about, id string) {
	t.Helper()
	line := regexp.MustCompile(`(?m)^ *metadata : IdentityMetadata::ElementId about ` + regexp.QuoteMeta(about) + ` \{\s*id = "` + regexp.QuoteMeta(id) + `";`)
	if len(line.FindAll(notation, -1)) != 1 {
		t.Errorf("%s is not written once as the identity of %s:\n%s", id, about, notation)
	}
}

// A state's named entry, do and exit actions take their behaviors' xmi:ids, and a node made
// up in one takes the id made of the action's.
func TestInlineActionOfAStateTakesItsXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "empty_behaviors"), "p")
	wantClean(t, "empty_behaviors.sysml", r)
	const cycle = "Model::Gate::Cycle::"
	for _, about := range [][2]string{{"Idle::prime", "_idleEntry"}, {"Idle::spin", "_idleDo"}, {"Idle::flush", "_idleExit"},
		{"Busy::open", "_busyEntry"}, {"Busy::open::'fork'", "_busyEntry-start"}, {"Busy::close", "_busyExit"}} {
		wantIdentityLine(t, r.Notation, cycle+about[0], about[1])
	}
}

// wantIdentityWithin fails unless notation declares id for a declaration whose qualified name
// ends in name, and declares no id twice.
func wantIdentityWithin(t *testing.T, notation []byte, name, id string) {
	t.Helper()
	table, _ := identityTable(t, notation)
	if got := declaredIdentities(t, table)[id]; !strings.HasSuffix(got, "::"+name) {
		t.Errorf("%s is the identity of %q, want a declaration named %s:\n%s", id, got, name, notation)
	}
}

// The named effect of an unnamed transition, which no name from the top level reaches, states
// in its own body its identity, of no name, and those of its nodes, by their names in it.
func TestEffectOfAnUnnamedTransitionStatesItsIdentitiesInItsBody(t *testing.T) {
	for _, c := range []struct {
		fixture string
		lines   [][2]string
	}{
		{"instant_waits", [][2]string{{"Send Ack", "_sendAck"}, {"Send Ack::call", "_saCall"}, {"Send Ack::final", "_saFinal"},
			{"Send Ack Off", "_sendAckOff"}, {"Send Ack Off::call", "_saoCall"}}},
		{"plant_states", [][2]string{{"log", "_resumeLog"}}},
		{"empty_behaviors", [][2]string{{"effect", "_effGoBusy"}, {"effect", "_effGoCool"}, {"effect", "_effGoWarm"}}},
		{"script_locals", [][2]string{{"stamp", "_stamp"}, {"diffTime", "_diffTime"}}},
	} {
		t.Run(c.fixture, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, c.fixture), "p")
			wantClean(t, c.fixture+".sysml", r)
			for _, l := range c.lines {
				wantIdentityWithin(t, r.Notation, l[0], l[1])
				if regexp.MustCompile(`(?m)^metadata : IdentityMetadata::ElementId.*\{\s*id = "` + l[1] + `"`).Match(r.Notation) {
					t.Errorf("%s is stated at the top level, where no name reaches it", l[1])
				}
			}
		})
	}
}

// An inline action's identity stays the action's where a declaration of its body, written or
// made up, carries the action's name, and that declaration keeps its own.
func TestInlineActionIdentityIsNotTakenByAMemberOfItsName(t *testing.T) {
	const call = `<node xmi:type="uml:CallBehaviorAction" xmi:id="_saCall" behavior="_ackOn"/>`
	const empty = `<effect xmi:type="uml:Activity" xmi:id="_effGoBusy" name="effect"/>`
	for _, c := range []struct {
		name, fixture, from, to, action, named string
		// members are the ids of the body with the names their declarations take in it.
		members [][2]string
	}{
		{"node", "empty_behaviors", empty, `<effect xmi:type="uml:Activity" xmi:id="_effGoBusy" name="effect">` +
			`<node xmi:type="uml:CallBehaviorAction" xmi:id="_inner" name="effect"/></effect>`,
			"_effGoBusy", "effect", [][2]string{{"_inner", "effect"}}},
		{"node of a named effect", "instant_waits", call, `<node xmi:type="uml:CallBehaviorAction" xmi:id="_saCall" name="Send Ack" behavior="_ackOn"/>`,
			"_sendAck", "Send Ack", [][2]string{{"_saCall", "Send Ack"}}},
		{"observation", "instant_waits", call, call + `<observation xmi:type="uml:DurationObservation" xmi:id="_lap" name="Send Ack"><event xmi:idref="_saCall"/></observation>`,
			"_sendAck", "Send Ack", [][2]string{{"_saCall", "call"}, {"_lap", "Send Ack"}, {"_lap-started", "Send Ack start"}}},
		{"parameter", "instant_waits", call, call + `<ownedParameter xmi:type="uml:Parameter" xmi:id="_par" name="Send Ack" direction="in"/>`,
			"_sendAck", "Send Ack", [][2]string{{"_saCall", "call"}, {"_par", "Send Ack"}}},
		{"variable", "instant_waits", call, call + `<variable xmi:type="uml:Variable" xmi:id="_var" name="Send Ack"/>`,
			"_sendAck", "Send Ack", [][2]string{{"_saCall", "call"}, {"_var", "Send Ack"}}},
		{"made-up fork", "empty_behaviors", empty, `<effect xmi:type="uml:Activity" xmi:id="_effGoBusy" name="fork">` +
			`<node xmi:type="uml:InitialNode" xmi:id="_fi"/><node xmi:type="uml:CallBehaviorAction" xmi:id="_fa" name="a"/>` +
			`<node xmi:type="uml:CallBehaviorAction" xmi:id="_fb" name="b"/>` +
			`<edge xmi:type="uml:ControlFlow" xmi:id="_fe1" source="_fi" target="_fa"/>` +
			`<edge xmi:type="uml:ControlFlow" xmi:id="_fe2" source="_fi" target="_fb"/></effect>`,
			"_effGoBusy", "fork", [][2]string{{"_effGoBusy-start", "fork"}, {"_fa", "a"}, {"_fb", "b"}}},
		{"script local", "script_locals", "<body>t1 = simtime;\ntdiffOld = tdiff;\ntdiff = (t1 - t0);", "<body>diffTime = simtime;\ntdiffOld = tdiff;\ntdiff = (diffTime - t0);",
			"_diffTime", "diffTime", nil},
		{"node of a state's action", "empty_behaviors", `<node xmi:type="uml:CreateObjectAction" xmi:id="_busyOpenNew" name="new log" classifier="_log"/>`,
			`<node xmi:type="uml:CallBehaviorAction" xmi:id="_inner" name="open"/>`, "_busyEntry", "open", [][2]string{{"_inner", "open"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, c.fixture, c.from, c.to), "p")
			wantClean(t, c.fixture+".sysml", r)
			table, _ := identityTable(t, r.Notation)
			ids := declaredIdentities(t, table)
			action := ids[c.action]
			if !strings.HasSuffix(action, "::"+c.named) || strings.HasSuffix(action, "::"+c.named+"::"+c.named) {
				t.Fatalf("%s is the identity of %q, want the action %s:\n%s", c.action, action, c.named, r.Notation)
			}
			for _, m := range c.members {
				if ids[m[0]] != action+"::"+m[1] {
					t.Errorf("%s is the identity of %q, want %s::%s", m[0], ids[m[0]], action, m[1])
				}
			}
		})
	}
}

// The effect of an initial transition, written as the entry action beside it, states its
// identities in its own body, whether or not a diagram gives the transition a name.
func TestEffectOfAnInitialTransitionStatesItsIdentitiesInItsBody(t *testing.T) {
	const initial = `<transition xmi:type="uml:Transition" xmi:id="_t_init" source="_sm_init" target="_st_idle"`
	effect := initial + `><effect xmi:type="uml:Activity" xmi:id="_effBoot" name="warm">` +
		`<node xmi:type="uml:CallBehaviorAction" xmi:id="_bootStep" name="step"/></effect></transition>`
	const used = `<usedElements>_t_go</usedElements>`
	for name, data := range map[string][]byte{
		"unnamed":    fixtureWith(t, "diagram_edges", initial+"/>", effect),
		"diagrammed": fixtureWith(t, "diagram_edges", initial+"/>", effect, used, used+`<usedElements>_t_init</usedElements>`),
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, data, "p")
			wantClean(t, "diagram_edges.sysml", r)
			wantIdentityWithin(t, r.Notation, "warm", "_effBoot")
			wantIdentityWithin(t, r.Notation, "warm::step", "_bootStep")
		})
	}
}

// The effect of an unnamed transition written once for each of its triggers takes no id, with
// a note, whatever its name, and nor do its nodes: no copy is the effect more than another.
func TestEffectOfATransitionWrittenForEachTriggerTakesNoId(t *testing.T) {
	for _, c := range []struct {
		fixture, trigger, event, effect string
		nodes                           []string
	}{
		{"empty_behaviors", `<trigger xmi:type="uml:Trigger" xmi:id="_trGoCool" event="_goEv"/>`, "_stopEv", "_effGoCool", nil},
		{"instant_waits", `<trigger xmi:type="uml:Trigger" xmi:id="_trOn" event="_cmdOnEv"/>`, "_cmdHoldEv", "_sendAck", []string{"_saCall"}},
	} {
		t.Run(c.effect, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, c.fixture, c.trigger, c.trigger+`<trigger xmi:type="uml:Trigger" xmi:id="_trSecond" event="`+c.event+`"/>`), "p")
			wantClean(t, c.fixture+".sysml", r)
			for _, id := range append([]string{c.effect}, c.nodes...) {
				wantNoMadeIdentity(t, r.Notation, id)
			}
			got := ""
			for _, e := range entriesFor(r, c.effect) {
				got += e.Note
			}
			if want := "run by each of the transitions written for it; its xmi:id is not written as its identity: it is the id of "; !strings.Contains(got, want) {
				t.Errorf("%s notes = %q, want %q", c.effect, got, want)
			}
		})
	}
}

// The timing members of an unnamed transition's effect take their ids in the effect's body.
func TestTimingMembersOfAnUnnamedTransitionsEffectTakeTheirIds(t *testing.T) {
	const step = `<node xmi:type="uml:CallBehaviorAction" xmi:id="_saCall" behavior="_ackOn"/>`
	r := migrateProject(t, fixtureWith(t, "instant_waits", step, step+`
              <observation xmi:type="uml:DurationObservation" xmi:id="_lap" name="Lap">
                <event xmi:idref="_saCall"/>
              </observation>`), "p")
	wantClean(t, "instant_waits.sysml", r)
	for _, about := range [][2]string{{"Lap", "_lap"}, {"'Lap start'", "_lap-started"}, {"call", "_saCall"}} {
		wantIdentityLine(t, r.Notation, about[0], about[1])
	}
	for _, id := range []string{"_saCall-start-stamp", "_saCall-end-stamp"} {
		if n := bytes.Count(r.Notation, []byte(`id = "`+id+`"`)); n != 1 {
			t.Errorf("%s is written %d times, want once", id, n)
		}
	}
}

// An inline action's xmi:id, and that of a node in an unnamed transition's effect, gives way
// to an xmi:id of the document that is an id derived of it, which stays written.
func TestInlineActionIdGivesWayToAnIdDerivedOfIt(t *testing.T) {
	for _, c := range []struct{ fixture, held, own string }{
		{"empty_behaviors", "_log", "_idleEntry"},
		{"plant_states", "_hold", "_resumeLog"},
		{"instant_waits", "_cmdOn", "_saCall"},
	} {
		for _, suffix := range []string{"_om", "_p0"} {
			t.Run(c.own+suffix, func(t *testing.T) {
				derived := c.own + suffix
				data := bytes.ReplaceAll(fixtureWith(t, c.fixture), []byte(`"`+c.held+`"`), []byte(`"`+derived+`"`))
				r := migrateProject(t, data, "p")
				wantClean(t, c.fixture+".sysml", r)
				if !bytes.Contains(r.Notation, []byte(`id = "`+derived+`"`)) {
					t.Errorf("%s is not written", derived)
				}
				wantNoMadeIdentity(t, r.Notation, c.own)
				got := ""
				for _, e := range entriesFor(r, c.own) {
					got += e.Note
				}
				if want := "its xmi:id is not written as its identity: the xmi:id " + derived + " of another element is an id derived of it"; !strings.Contains(got, want) {
					t.Errorf("%s notes = %q, want %q", c.own, got, want)
				}
			})
		}
	}
}

// An effect that states nothing in its body, its xmi:id being no id an identity may hold, is
// written as it is without a project id.
func TestInlineActionStatingNothingKeepsItsForm(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "empty_behaviors", `xmi:id="_effGoBusy"`, `xmi:id="eff GoBusy"`), "p")
	wantClean(t, "empty_behaviors.sysml", r)
	wantLine(t, r.Notation, "do action effect { }\nthen Busy;")
	wantNoMadeIdentity(t, r.Notation, "eff GoBusy")
}
