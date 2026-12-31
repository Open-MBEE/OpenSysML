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

// The named effect of an unnamed transition, which no name from the top level reaches, states
// in its own body its identity and those of its nodes, by its own name.
func TestEffectOfAnUnnamedTransitionStatesItsIdentitiesInItsBody(t *testing.T) {
	for _, c := range []struct {
		fixture string
		lines   [][2]string
	}{
		{"instant_waits", [][2]string{{"'Send Ack'", "_sendAck"}, {"'Send Ack'::call", "_saCall"}, {"'Send Ack'::final", "_saFinal"},
			{"'Send Ack Off'", "_sendAckOff"}, {"'Send Ack Off'::call", "_saoCall"}}},
		{"plant_states", [][2]string{{"log", "_resumeLog"}}},
		{"empty_behaviors", [][2]string{{"effect", "_effGoBusy"}, {"effect", "_effGoCool"}, {"effect", "_effGoWarm"}}},
		{"script_locals", [][2]string{{"stamp", "_stamp"}, {"diffTime", "_diffTime"}}},
	} {
		t.Run(c.fixture, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, c.fixture), "p")
			wantClean(t, c.fixture+".sysml", r)
			for _, l := range c.lines {
				wantIdentityLine(t, r.Notation, l[0], l[1])
				if bytes.Contains(r.Notation, []byte("\nmetadata : IdentityMetadata::ElementId about "+l[0]+" {")) {
					t.Errorf("%s is stated at the top level, where no name reaches it", l[1])
				}
			}
			seen := map[string]bool{}
			for _, m := range writtenID.FindAllStringSubmatch(string(r.Notation), -1) {
				if seen[m[1]] {
					t.Errorf("%s is written twice", m[1])
				}
				seen[m[1]] = true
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
	for _, about := range [][2]string{{"'Send Ack'::Lap", "_lap"}, {"'Send Ack'::'Lap start'", "_lap-started"}, {"'Send Ack'::call", "_saCall"}} {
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
