package migrate_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// An association's connection beside its def, a derivation's or a refinement's connection
// under a made name, and a lifeline's event occurrences each take an identity of their own.
func TestIdentityReachesConnectionsAndEventOccurrences(t *testing.T) {
	for fixture, want := range map[string]map[string]string{
		"vehicle": {
			"Model::Vehicle Design::EngineToVehicle":              "_assoc_vehicle_engine",
			"Model::Vehicle Design::engine to vehicle":            "_assoc_vehicle_engine-usage",
			"Model::Requirements::Derive Engine Mass Requirement": "_dep_derive",
			"Model::Drive refines Speed Requirement":              "_dep_refine",
		},
		"rig_interactions": {
			"Model::Rig::Spinup::c::spinSent":     "_sSpin",
			"Model::Rig::Spinup::m::spinReceived": "_rSpin",
		},
	} {
		r := migrateProject(t, fixtureXMI(t, fixture), "proj-1")
		table, idx := identityTable(t, r.Notation)
		for fqn, id := range want {
			wantIdentity(t, table, idx, fqn, id, "proj-1")
		}
		if again := migrateProject(t, fixtureXMI(t, fixture), "proj-1"); !bytes.Equal(r.Notation, again.Notation) {
			t.Errorf("%s: a second migration writes other bytes", fixture)
		}
	}
}

// An event occurrence is named after its message, so renaming the message moves the
// name and leaves the identity.
func TestIdentityOfAnEventOccurrenceFollowsARenameOfItsMessage(t *testing.T) {
	data := fixtureXMI(t, "rig_interactions")
	renamed := bytes.ReplaceAll(data, []byte(`xmi:id="_mSpin" name="spin"`), []byte(`xmi:id="_mSpin" name="turn"`))
	if bytes.Equal(data, renamed) {
		t.Fatal("the fixture names the message otherwise")
	}
	table, idx := identityTable(t, migrateProject(t, renamed, "proj-1").Notation)
	wantIdentity(t, table, idx, "Model::Rig::Spinup::c::turnSent", "_sSpin", "proj-1")
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::turnReceived", "_rSpin", "proj-1")
}

// The identity of a connection written under a made name gives way to an element whose
// own xmi:id would be an id derived under it: that element keeps its identity.
func TestIdentityOfAConnectionGivesWayToAnIDDerivedUnderIt(t *testing.T) {
	r := migrateProject(t, fixtureXMI(t, "refine_on_activity"), "proj-1")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Ops::pump refines Fill Rate", "_dep_refine_pump", "proj-1")
	if fqn, written := declaredIdentities(t, table)["_dep_refine"]; written {
		t.Errorf("_dep_refine identifies %s beside _dep_refine_pump, an id derived under it", fqn)
	}
	notes := ""
	for _, e := range entriesFor(r, "_dep_refine") {
		notes += e.Note
	}
	if want := "no identity is written for Model::Ops::'Fill Tank refines Fill Rate': the xmi:id _dep_refine_pump of another element is an id derived of _dep_refine"; !strings.Contains(notes, want) {
		t.Errorf("_dep_refine notes = %q, want %q", notes, want)
	}
}

// A relationship written once for each pair of its ends has no one declaration, so none
// of its connections takes its xmi:id.
func TestRelationshipWrittenOncePerPairOfEndsTakesNoIdentity(t *testing.T) {
	data := bytes.ReplaceAll(fixtureXMI(t, "nested_requirement_refs"),
		[]byte(`client="_uc_operate" supplier="_req_inner"`), []byte(`client="_uc_operate" supplier="_req_inner _req_nested"`))
	r := migrateProject(t, data, "proj-1")
	wantLine(t, r.Notation, "connection 'Operate refines Innermost Requirement' connect Cases::Operate to Requirements::'Outer Requirement'.'Nested Requirement'.'Innermost Requirement';")
	wantLine(t, r.Notation, "connection 'Operate refines Nested Requirement' connect Cases::Operate to Requirements::'Outer Requirement'.'Nested Requirement';")
	table, _ := identityTable(t, r.Notation)
	if fqn, written := declaredIdentities(t, table)["_dep_refine_uc"]; written {
		t.Errorf("_dep_refine_uc identifies %s, one of the two connections written for it", fqn)
	}
}

// A node of a part of a loop is identified with its pins: the loop and its body are
// written under names, so a qualified name reaches the setup, the test and the body.
func TestIdentityReachesThePartsOfALoop(t *testing.T) {
	r := migrateProject(t, fixtureXMI(t, "loops"), "proj-1")
	wantClean(t, "loops.sysml", r)
	table, idx := identityTable(t, r.Notation)
	for _, c := range []struct{ fqn, id string }{
		{"Model::Loops::Looping::loop::setup::zero", "_zero"},
		{"Model::Loops::Looping::loop::setup::zero::r", "_zeroR"},
		{"Model::Loops::VarLoop::acc::setup::init", "_vzero"},
		{"Model::Loops::Looping::loop::iterate::cycle::test::le", "_le"},
		{"Model::Loops::Looping::loop::iterate::cycle::test::le::r", "_leR"},
		{"Model::Loops::Looping::loop::iterate::cycle::closing::again::body::plus", "_plus"},
		{"Model::Loops::Looping::loop::iterate::cycle::closing::again::body::plus::x", "_plusX"},
		{"Model::Loops::PostLoop::post::iterate::cycle::test::lt", "_lt"},
		{"Model::Loops::PostLoop::post::iterate::cycle::body::grow", "_grow"},
		{"Model::Loops::PostLoop::post::iterate::cycle::body::grow::r", "_growR"},
		{"Model::Loops::BadLoops::names::iterate::cycle::test2::nle", "_nmT"},
		{"Model::Loops::BadLoops::names::iterate::cycle::closing::again::body::nb::v", "_nmbV"},
	} {
		wantIdentity(t, table, idx, c.fqn, c.id, "proj-1")
	}
	for _, e := range r.Report.Entries {
		if strings.Contains(e.Note, "no name written at its annotation reaches") {
			t.Errorf("%s (%s) is written where no name reaches it: %s", e.ID, e.Name, e.Note)
		}
	}
}

// A node of a loop's test or body, and its pin, gives way to an element whose xmi:id
// would be an id derived under its own, which keeps its id.
func TestIdentityOfATestOrBodyNodeGivesWayToAnIDDerivedUnderIt(t *testing.T) {
	for _, id := range []string{"_le", "_leR", "_plus", "_plusX", "_grow", "_ltV"} {
		x := bytes.Replace(fixtureXMI(t, "loops"), []byte(`<packagedElement `),
			[]byte(`<packagedElement xmi:type="uml:Class" xmi:id="`+id+`_om" name="Other"/><packagedElement `), 1)
		r := migrateProject(t, x, "proj-1")
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Model::Other", id+"_om", "proj-1")
		if fqn, written := declaredIdentities(t, table)[id]; written {
			t.Errorf("%s identifies %s beside %s_om, an id derived under it", id, fqn, id)
		}
		if es := entriesFor(r, id); len(es) != 1 || !strings.Contains(es[0].Note, "the xmi:id "+id+"_om of another element is an id derived of") {
			t.Errorf("entries for %s = %+v", id, es)
		}
	}
}

// An identity develop writes stays: an element's own xmi:id holds beside a stereotype
// application whose id would be derived under it, which declares nothing.
func TestIdentityOfAnElementStandsBesideAnApplicationIDDerivedUnderIt(t *testing.T) {
	for _, c := range []struct{ fixture, fqn, id string }{
		{"heater_receptions", "Model::Heater::setLevel", "_rcvSet"},
		{"heater_receptions", "Model::Heater::reset", "_rcvReset"},
		{"heater_receptions", "", "_setVal"},
		{"stub_actions", "Model::Rig::sampling::gain::result", "_gainOut"},
		{"accept_payload_name", "Model::AccProbe::Wait::wait::s3", "_payload"},
		{"vehicle", "Model::Vehicle Design::EngineToVehicle", "_assoc_vehicle_engine"},
		{"vehicle", "Model::Vehicle Design::EngineToVehicle::vehicle", "_ae_vehicle_1"},
	} {
		plain := migrateProject(t, fixtureXMI(t, c.fixture), "proj-1")
		table, _ := identityTable(t, plain.Notation)
		fqn, written := declaredIdentities(t, table)[c.id]
		if !written || (c.fqn != "" && fqn != c.fqn) {
			t.Fatalf("%s: %s identifies %q, want %q", c.fixture, c.id, fqn, c.fqn)
		}
		x := bytes.Replace(fixtureXMI(t, c.fixture), []byte("</xmi:XMI>"),
			[]byte(`<sysml:Block xmi:id="`+c.id+`_om" base_Class="_absent"/></xmi:XMI>`), 1)
		r := migrateProject(t, x, "proj-1")
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, fqn, c.id, "proj-1")
	}
}

// A derivation written under a made name gives way to an element whose xmi:id would be an
// id derived under its own, and that element keeps the identity it had.
func TestIdentityOfADerivationGivesWayToAnIDDerivedUnderIt(t *testing.T) {
	const derive = `<packagedElement xmi:type="uml:Abstraction" xmi:id="_dep_derive"`
	x := bytes.Replace(fixtureXMI(t, "vehicle"), []byte(derive),
		[]byte(`<packagedElement xmi:type="uml:Class" xmi:id="_dep_derive_om" name="Other"/>`+derive), 1)
	r := migrateProject(t, x, "proj-1")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Requirements::Other", "_dep_derive_om", "proj-1")
	if fqn, written := declaredIdentities(t, table)["_dep_derive"]; written {
		t.Errorf("_dep_derive identifies %s beside _dep_derive_om, an id derived under it", fqn)
	}
	notes := ""
	for _, e := range entriesFor(r, "_dep_derive") {
		notes += e.Note
	}
	if want := "its xmi:id is not written as its identity: the xmi:id _dep_derive_om of another element is an id derived of it"; !strings.Contains(notes, want) {
		t.Errorf("_dep_derive notes = %q, want %q", notes, want)
	}
}

// The destruction occurrence a delete message reaches is written as that message's receive
// event, so it is approximated as the event and the event takes its xmi:id.
func TestIdentityReachesTheEventADeleteMessageReaches(t *testing.T) {
	x := fixtureXMI(t, "rig_interactions")
	x = bytes.Replace(x, []byte(`<fragment xmi:type="uml:MessageOccurrenceSpecification" xmi:id="_rBrake"`),
		[]byte(`<fragment xmi:type="uml:DestructionOccurrenceSpecification" xmi:id="_rBrake"`), 1)
	x = bytes.Replace(x, []byte(`name="brake" messageSort="asynchCall" signature="_brake"`),
		[]byte(`name="brake" messageSort="deleteMessage"`), 1)
	r := migrateProject(t, x, "proj-1")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rig::Spinup::m::brakeReceived", "_rBrake", "proj-1")
	wantIdentity(t, table, idx, "Model::Rig::Spinup::c::brakeSent", "_sBrake", "proj-1")
	entries := entriesFor(r, "_rBrake")
	if len(entries) != 1 || entries[0].Verdict != migrate.Approximated || !strings.Contains(entries[0].Note, "the destruction has no form in v2 sequence notation") {
		t.Errorf("_rBrake is reported as %+v, want one approximated entry noting the destruction", entries)
	}
}

// A pin of a loop's setup node, named or written under a made name, gives way like its
// node to an element whose xmi:id would be an id derived under its own.
func TestIdentityOfASetupPinGivesWayToAnIDDerivedUnderIt(t *testing.T) {
	named := fixtureXMI(t, "loops")
	unnamed := bytes.Replace(named, []byte(`xmi:id="_zeroR" name="r"`), []byte(`xmi:id="_zeroR"`), 1)
	input := bytes.Replace(named, []byte(`<language>JavaScript</language>
            <body>r = 0;</body>`), []byte(`<inputValue xmi:type="uml:InputPin" xmi:id="_setupPin"/>
            <language>JavaScript</language>
            <body>r = 0;</body>`), 1)
	for _, c := range []struct {
		xmi     []byte
		id, pin string
	}{
		{named, "_zeroR", "Model::Loops::Looping::loop::setup::zero::r"},
		{unnamed, "_zeroR", "Model::Loops::Looping::loop::setup::zero::out"},
		{input, "_setupPin", ""},
	} {
		table, _ := identityTable(t, migrateProject(t, c.xmi, "proj-1").Notation)
		pin, written := declaredIdentities(t, table)[c.id]
		if !written || (c.pin != "" && pin != c.pin) {
			t.Fatalf("%s identifies %q, want %q", c.id, pin, c.pin)
		}
		x := bytes.Replace(c.xmi, []byte(`<packagedElement `),
			[]byte(`<packagedElement xmi:type="uml:Class" xmi:id="`+c.id+`_om" name="Other"/><packagedElement `), 1)
		r := migrateProject(t, x, "proj-1")
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Model::Other", c.id+"_om", "proj-1")
		if fqn, written := declaredIdentities(t, table)[c.id]; written {
			t.Errorf("%s identifies %s beside %s_om, an id derived under it", c.id, fqn, c.id)
		}
		if es := entriesFor(r, c.id); len(es) != 1 || !strings.Contains(es[0].Note, "the xmi:id "+c.id+"_om of another element is an id derived of") {
			t.Errorf("entries for %s = %+v", c.id, es)
		}
	}
}

// A variable of a structured node inside a part of a loop keeps the identity develop
// writes beside an id derived under its own; a node within that node gives way.
func TestIdentityOfAVariableInsideALoopPartStandsBesideAnIDDerivedUnderIt(t *testing.T) {
	const structured = `<node xmi:type="uml:StructuredActivityNode" xmi:id="_sn" name="sn"><variable xmi:type="uml:Variable" xmi:id="_snVar" name="tmp"><type href="http://www.omg.org/spec/SysML/20181001/SysML.xmi#SysML_dataType.Integer"/></variable><node xmi:type="uml:OpaqueAction" xmi:id="_snIn" name="inner"><language>JavaScript</language><body>tmp = 1;</body></node></node>`
	for _, part := range []struct{ at, ref string }{
		{`<bodyPart xmi:idref="_grow"/>`, `<bodyPart xmi:idref="_sn"/>`},
		{`<test xmi:idref="_lt"/>`, `<test xmi:idref="_sn"/>`},
	} {
		x := bytes.Replace(fixtureXMI(t, "loops"), []byte(part.at), []byte(part.at+part.ref+structured), 1)
		x = bytes.Replace(x, []byte(`<packagedElement `),
			[]byte(`<packagedElement xmi:type="uml:Class" xmi:id="_snVar_om" name="Other"/><packagedElement `), 1)
		r := migrateProject(t, x, "proj-1")
		table, _ := identityTable(t, r.Notation)
		if fqn, written := declaredIdentities(t, table)["_snVar"]; !written || !strings.HasSuffix(fqn, "::sn::tmp") {
			t.Errorf("%s: _snVar identifies %q, want the variable sn::tmp", part.ref, fqn)
		}
		if es := entriesFor(r, "_snVar"); len(es) != 1 || strings.Contains(es[0].Note, "is not written as its identity") {
			t.Errorf("%s: entries for _snVar = %+v", part.ref, es)
		}
		// The node within the structured node is newly identified, so it does give way.
		x = bytes.Replace(x, []byte(`xmi:id="_snVar_om"`), []byte(`xmi:id="_snIn_om"`), 1)
		nested, _ := identityTable(t, migrateProject(t, x, "proj-1").Notation)
		ids := declaredIdentities(t, nested)
		if _, kept := ids["_snIn_om"]; !kept {
			t.Errorf("%s: _snIn_om lost its identity to the node within the structured node", part.ref)
		}
		if _, written := ids["_snIn"]; written {
			t.Errorf("%s: _snIn is identified beside _snIn_om", part.ref)
		}
	}
}
