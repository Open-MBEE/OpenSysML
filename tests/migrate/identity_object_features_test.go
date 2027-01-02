package migrate_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// objectFeatures are the features the fixture's forks, joins and merges carry their object
// flows by, each with the id made of the node's xmi:id, the direction and the flow's.
var objectFeatures = []struct{ fqn, id string }{
	{"Model::Pipeline::spread::copy::inputObject1", "_sfork-in-_so1"},
	{"Model::Pipeline::spread::copy::outputObject1", "_sfork-out-_so2"},
	{"Model::Pipeline::spread::copy::outputObject2", "_sfork-out-_so3"},
	{"Model::Pipeline::hold::ready::inputObject1", "_hjoin-in-_ho1"},
	{"Model::Pipeline::hold::ready::outputObject1", "_hjoin-out-_ho2"},
	{"Model::Pipeline::either::pick::inputObject1", "_emerge-in-_eo1"},
	{"Model::Pipeline::either::pick::inputObject2", "_emerge-in-_eo2"},
	{"Model::Pipeline::either::pick::outputObject1", "_emerge-out-_eo3"},
	{"Model::Pipeline::count::again::inputObject1", "_cmerge-in-_co1"},
	{"Model::Pipeline::count::again::inputObject2", "_cmerge-in-_co3"},
	{"Model::Pipeline::count::again::outputObject1", "_cmerge-out-_co2"},
	{"Model::Pipeline::Pair::gather::inputObject1", "_pj-in-_po1"},
	{"Model::Pipeline::Pair::gather::inputObject2", "_pj-in-_po2"},
	{"Model::Pipeline::Pair::gather::outputObject1", "_pj-out-_po3"},
}

// wantConvertsWithDistinctIds fails unless the notation converts to API JSON and to Turtle,
// every note gives its reason and no id is written twice.
func wantConvertsWithDistinctIds(t *testing.T, r *migrate.Result) {
	t.Helper()
	wantSettled(t, r)
	if _, err := convert.Convert("flows.sysml", r.Notation, convert.FormatSysML, convert.FormatTurtle); err != nil {
		t.Errorf("the notation does not convert to Turtle: %v", err)
	}
	seen := map[string]bool{}
	for _, m := range writtenID.FindAllSubmatch(r.Notation, -1) {
		if seen[string(m[1])] {
			t.Errorf("%s is written twice", m[1])
		}
		seen[string(m[1])] = true
	}
}

// The feature a fork, join or merge carries an object flow by takes an id made of the node's
// xmi:id, the direction and the flow's xmi:id, the same on a second migration.
func TestObjectFeatureOfAControlNodeTakesAnIdMadeOfItsNodeAndFlow(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "object_flows"), "p")
	if again := migrateProject(t, fixtureWith(t, "object_flows"), "p"); !bytes.Equal(r.Notation, again.Notation) {
		t.Errorf("a second migration writes another notation")
	}
	table, idx := identityTable(t, r.Notation)
	for _, c := range objectFeatures {
		wantIdentity(t, table, idx, c.fqn, c.id, "p")
	}
	wantEveryMadeIdentityWritten(t, r)
	wantConvertsWithDistinctIds(t, r)
	if n := strings.Count(string(r.Notation), " ref inputObject") + strings.Count(string(r.Notation), " ref outputObject"); n != len(objectFeatures) {
		t.Errorf("%d object features are written, %d identified", n, len(objectFeatures))
	}
}

// The id follows the flow and not its place at the node: a flow listed second keeps its id
// under the feature named for the second, and a rename of the node moves no id.
func TestObjectFeatureIdFollowsItsFlowAndARename(t *testing.T) {
	const first = `<edge xmi:type="uml:ObjectFlow" xmi:id="_eo1" source="_ehiy" target="_emerge"/>`
	const second = `<edge xmi:type="uml:ObjectFlow" xmi:id="_eo2" source="_eloy" target="_emerge"/>`
	r := migrateProject(t, fixtureWith(t, "object_flows", first, "<swap/>", second, first, "<swap/>", second,
		`xmi:id="_emerge" name="pick"`, `xmi:id="_emerge" name="choose"`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Pipeline::either::choose::inputObject1", "_emerge-in-_eo2", "p")
	wantIdentity(t, table, idx, "Model::Pipeline::either::choose::inputObject2", "_emerge-in-_eo1", "p")
	wantIdentity(t, table, idx, "Model::Pipeline::either::choose::outputObject1", "_emerge-out-_eo3", "p")
	wantLine(t, r.Notation, "succession flow of ScalarValues::Real from low.y to choose.inputObject1;")
	wantConvertsWithDistinctIds(t, r)
}

// A made id gives way, with a note, to an xmi:id the document writes.
func TestObjectFeatureIdGivesWay(t *testing.T) {
	const at = `<ownedBehavior xmi:type="uml:Activity" xmi:id="_either"`
	for _, taker := range []string{"_emerge-in-_eo1", "_emerge-out-_eo3"} {
		t.Run(taker, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "object_flows", at,
				`<ownedAttribute xmi:type="uml:Property" xmi:id="`+taker+`" name="taker"/>
      `+at), "p")
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Pipeline::taker", taker, "p")
			wantIdentity(t, table, idx, "Model::Pipeline::either::pick::inputObject2", "_emerge-in-_eo2", "p")
			var noted bool
			for _, e := range entriesFor(r, "_emerge") {
				noted = noted || strings.Contains(e.Note, "::pick::"+map[bool]string{true: "inputObject1", false: "outputObject1"}[strings.Contains(taker, "-in-")]+": "+taker+" is the xmi:id of another element")
			}
			if !noted {
				t.Errorf("entries = %+v", entriesFor(r, "_emerge"))
			}
			wantConvertsWithDistinctIds(t, r)
		})
	}
}

// A feature takes no id where the node's own xmi:id is not written, where the flow's cannot
// be part of one, or without a project id; the node's other features keep theirs.
func TestObjectFeatureIdGoesWithItsNodesAndItsFlows(t *testing.T) {
	r := migrateProject(t, bytes.ReplaceAll(fixtureWith(t, "object_flows"), []byte(`"_emerge"`), []byte(`"_emerge:x"`)), "p")
	for _, id := range []string{"_emerge:x-in-_eo1", "_emerge:x-in-_eo2", "_emerge:x-out-_eo3", "_emerge-in-_eo1"} {
		wantNoMadeIdentity(t, r.Notation, id)
	}
	wantConvertsWithDistinctIds(t, r)

	r = migrateProject(t, bytes.ReplaceAll(fixtureWith(t, "object_flows"), []byte(`"_eo1"`), []byte(`"_eo1:x"`)), "p")
	wantNoMadeIdentity(t, r.Notation, "_emerge-in-_eo1:x")
	wantNoMadeIdentity(t, r.Notation, "_emerge-in-_eo1")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Pipeline::either::pick::inputObject2", "_emerge-in-_eo2", "p")
	wantIdentity(t, table, idx, "Model::Pipeline::either::pick::outputObject1", "_emerge-out-_eo3", "p")
	wantConvertsWithDistinctIds(t, r)

	plain := migrateProject(t, fixtureWith(t, "object_flows"), "").Notation
	for _, c := range objectFeatures {
		wantNoMadeIdentity(t, plain, c.id)
	}
}

// Two features whose node and flow ids make one same id are both left without it, with a note.
func TestObjectFeaturesThatMakeOneIdTakeNone(t *testing.T) {
	data := bytes.ReplaceAll(fixtureWith(t, "object_flows"), []byte(`"_cmerge"`), []byte(`"_emerge-in-_q"`))
	data = bytes.ReplaceAll(data, []byte(`"_eo1"`), []byte(`"_q-in-_co1"`))
	r := migrateProject(t, data, "p")
	wantNoMadeIdentity(t, r.Notation, "_emerge-in-_q-in-_co1")
	var noted bool
	for _, e := range r.Report.Entries {
		noted = noted || strings.Contains(e.Note, "the identity _emerge-in-_q-in-_co1 made of its xmi:id is not written")
	}
	if !noted {
		t.Errorf("no entry notes the id left unwritten")
	}
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Pipeline::either::pick::inputObject2", "_emerge-in-_eo2", "p")
	wantIdentity(t, table, idx, "Model::Pipeline::count::again::inputObject2", "_emerge-in-_q-in-_co3", "p")
	wantConvertsWithDistinctIds(t, r)
}

// holdBody is the body of the fixture's Hold activity, whose join carries an object flow.
func holdBody(t *testing.T) string {
	t.Helper()
	_, body, found := strings.Cut(string(fixtureWith(t, "object_flows")), `xmi:id="_hold" name="Hold">`)
	body, _, closed := strings.Cut(body, `</ownedBehavior>`)
	if !found || !closed {
		t.Fatal("the fixture lacks the Hold activity")
	}
	return body
}

// A control node of a structured node's body carries its features' ids under that node.
func TestObjectFeatureInAStructuredNodeIsIdentified(t *testing.T) {
	body := holdBody(t)
	r := migrateProject(t, fixtureWith(t, "object_flows", body,
		`<node xmi:type="uml:StructuredActivityNode" xmi:id="_wrap" name="wrap">`+body+`</node>`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Pipeline::hold::wrap::ready::inputObject1", "_hjoin-in-_ho1", "p")
	wantIdentity(t, table, idx, "Model::Pipeline::hold::wrap::ready::outputObject1", "_hjoin-out-_ho2", "p")
	wantConvertsWithDistinctIds(t, r)
}

// A control node of a behavior written inline carries its features' ids as in any behavior:
// by the full name under a state's named action, in the body of an unnamed transition's effect.
func TestObjectFeatureInAnInlineActionIsIdentified(t *testing.T) {
	body := holdBody(t)
	r := migrateProject(t, fixtureWith(t, "empty_behaviors",
		`<exit xmi:type="uml:Activity" xmi:id="_busyExit" name="close"/>`,
		`<exit xmi:type="uml:Activity" xmi:id="_busyExit" name="close">`+body+`</exit>`,
		`<effect xmi:type="uml:Activity" xmi:id="_effGoBusy" name="effect"/>`,
		`<effect xmi:type="uml:Activity" xmi:id="_effGoBusy" name="effect">`+strings.ReplaceAll(body, `"_h`, `"_x`)+`</effect>`), "p")
	wantIdentityLine(t, r.Notation, "Model::Gate::Cycle::Busy::close::ready::inputObject1", "_hjoin-in-_ho1")
	wantIdentityLine(t, r.Notation, "Model::Gate::Cycle::Busy::close::ready::outputObject1", "_hjoin-out-_ho2")
	wantIdentityLine(t, r.Notation, "ready::inputObject1", "_xjoin-in-_xo1")
	wantIdentityLine(t, r.Notation, "ready::outputObject1", "_xjoin-out-_xo2")
	wantConvertsWithDistinctIds(t, r)
}
