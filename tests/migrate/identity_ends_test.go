package migrate_test

import (
	"bytes"
	"strings"
	"testing"
)

// carWheel is the association of the fixture whose two ends are properties of its classes.
const carWheel = `<packagedElement xmi:type="uml:Association" xmi:id="_carWheel" memberEnd="_carWheels _wheelCar"/>`

// The end a connection def writes for a class's property takes an id made of the property's
// xmi:id, the same on a second migration and after the property is renamed.
func TestConnectionDefEndTakesAnIdMadeOfItsPropertysXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "anonymous_associations"), "p")
	wantClean(t, "ends.sysml", r)
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range map[string]string{
		"Model::Fleet::Car::wheels":              "_carWheels",
		"Model::Fleet::Wheel::car":               "_wheelCar",
		"Model::Fleet::WheelToCar":               "_carWheel",
		"Model::Fleet::WheelToCar::wheels":       "_carWheels-end",
		"Model::Fleet::WheelToCar::car":          "_wheelCar-end",
		"Model::Fleet::CarToGarage::cars":        "_garageCars-end",
		"Model::Fleet::CarToGarage::garage":      "_carGarage-end",
		"Model::Fleet::DriverToCar::driver":      "_carDriver-end",
		"Model::Fleet::wheel to car":             "_carWheel-usage",
		"Model::Fleet::ReadingToSource::reading": "_sensorReading-end",
	} {
		wantIdentity(t, table, idx, fqn, id, "p")
	}
	again := migrateProject(t, fixtureWith(t, "anonymous_associations"), "p")
	if !bytes.Equal(r.Notation, again.Notation) {
		t.Error("a second migration of the same source writes another notation")
	}
	renamed := migrateProject(t, fixtureWith(t, "anonymous_associations", `name="wheels"`, `name="tyres"`), "p")
	wantClean(t, "ends.sysml", renamed)
	table, idx = identityTable(t, renamed.Notation)
	wantIdentity(t, table, idx, "Model::Fleet::Car::tyres", "_carWheels", "p")
	wantIdentity(t, table, idx, "Model::Fleet::WheelToCar::tyres", "_carWheels-end", "p")
	wantIdentity(t, table, idx, "Model::Fleet::WheelToCar::car", "_wheelCar-end", "p")
}

// An end's made id gives way to an xmi:id the document writes and to one derived under it,
// goes with its property's own identity, and is written for neither of two defs of one property.
func TestConnectionDefEndIdGivesWay(t *testing.T) {
	for name, c := range map[string]struct {
		replacements []string
		note         string
		keeps        map[string]string
	}{
		"an xmi:id of the document": {
			[]string{carWheel, carWheel + `
      <packagedElement xmi:type="uml:Class" xmi:id="_carWheels-end" name="Taker"/>`},
			"no identity is written for Model::Fleet::WheelToCar::wheels: _carWheels-end is the xmi:id of another element",
			map[string]string{"Model::Fleet::Taker": "_carWheels-end", "Model::Fleet::Car::wheels": "_carWheels"},
		},
		"an xmi:id derived under it": {
			[]string{carWheel, carWheel + `
      <packagedElement xmi:type="uml:Class" xmi:id="_carWheels-end_om" name="Taker"/>`},
			"no identity is written for Model::Fleet::WheelToCar::wheels: the xmi:id _carWheels-end_om of another element is an id derived of _carWheels-end",
			map[string]string{"Model::Fleet::Taker": "_carWheels-end_om", "Model::Fleet::Car::wheels": "_carWheels"},
		},
		"two defs of one property": {
			[]string{carWheel, carWheel + `
      <packagedElement xmi:type="uml:Association" xmi:id="_carWheelB" name="Again" memberEnd="_carWheels _wheelCar"/>`},
			"the identity _carWheels-end made of its xmi:id is not written: it is the id of Model::Fleet::WheelToCar::wheels as well",
			map[string]string{"Model::Fleet::Car::wheels": "_carWheels", "Model::Fleet::Again": "_carWheelB"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "anonymous_associations", c.replacements...), "p")
			wantClean(t, "ends.sysml", r)
			wantLine(t, r.Notation, "end wheels : Wheel crosses car.wheels;")
			table, idx := identityTable(t, r.Notation)
			for fqn, id := range c.keeps {
				wantIdentity(t, table, idx, fqn, id, "p")
			}
			if strings.HasPrefix(name, "two") {
				wantNoMadeIdentity(t, r.Notation, "_carWheels-end")
			}
			var noted bool
			for _, e := range entriesFor(r, "_carWheels") {
				noted = noted || strings.Contains(e.Note, c.note)
			}
			if !noted {
				t.Errorf("entries = %+v", entriesFor(r, "_carWheels"))
			}
		})
	}
	t.Run("its property's identity taken back", func(t *testing.T) {
		data := fixtureWith(t, "anonymous_associations", carWheel, carWheel+`
      <packagedElement xmi:type="uml:Class" name="Ghost"/>`)
		data = bytes.ReplaceAll(data, []byte(`_carWheels`), []byte(`Model__Fleet__Ghost`))
		r := migrateProject(t, data, "p")
		wantClean(t, "ends.sysml", r)
		wantLine(t, r.Notation, "end wheels : Wheel crosses car.wheels;")
		if bytes.Contains(r.Notation, []byte(`id = "Model__Fleet__Ghost`)) {
			t.Errorf("an id of the property is written:\n%s", r.Notation)
		}
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Model::Fleet::WheelToCar::car", "_wheelCar-end", "p")
	})
}

// A hidden end no def crosses states its ids in its class's body; the def's end id goes with its own there too.
func TestConnectionDefEndIdOfAHiddenEndGoesWithItsOwn(t *testing.T) {
	const wheels = `xmi:type="uml:Property" xmi:id="_carWheels" name="wheels"`
	for _, tc := range []struct{ name, decl, line string }{
		{"private property", `xmi:type="uml:Property" xmi:id="_carWheels" name="wheels" visibility="private"`, "private ref part wheels : Wheel[4];"},
		{"protected property", `xmi:type="uml:Property" xmi:id="_carWheels" name="wheels" visibility="protected"`, "protected ref part wheels : Wheel[4];"},
		{"private port", `xmi:type="uml:Port" xmi:id="_carWheels" name="wheels" visibility="private"`, "private port wheels[4] {"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hidden := []string{wheels, tc.decl, `xmi:id="_wheelCar" name="car" type="_car"`, `xmi:id="_wheelCar" name="car" type="_driver"`}
			r := migrateProject(t, fixtureWith(t, "anonymous_associations", hidden...), "p")
			wantClean(t, "ends.sysml", r)
			wantLine(t, r.Notation, tc.line)
			for _, id := range []string{`id = "_carWheels";`, `id = "_carWheels-end";`} {
				if !bytes.Contains(r.Notation, []byte(id)) {
					t.Errorf("%s is not written:\n%s", id, r.Notation)
				}
			}
			data := fixtureWith(t, "anonymous_associations", append(hidden, carWheel, carWheel+`
      <packagedElement xmi:type="uml:Class" name="Ghost"/>`)...)
			data = bytes.ReplaceAll(data, []byte(`_carWheels`), []byte(`Model__Fleet__Ghost`))
			r = migrateProject(t, data, "p")
			wantClean(t, "ends.sysml", r)
			wantLine(t, r.Notation, tc.line)
			for _, id := range []string{`id = "Model__Fleet__Ghost";`, `id = "Model__Fleet__Ghost-end";`} {
				if bytes.Contains(r.Notation, []byte(id)) {
					t.Errorf("%s is written:\n%s", id, r.Notation)
				}
			}
		})
	}
}

// The two ends of a derivation's connection def take ids made of the derivation's xmi:id,
// under a made name and under its own; one written once for each pair of its ends takes none.
func TestDerivationEndsTakeIdsMadeOfTheDerivationsXMIID(t *testing.T) {
	const derive = `xmi:id="_dep_derive" client="_req_power"`
	for name, c := range map[string]struct {
		replacements []string
		def          string
	}{
		"a made name":  {nil, "Derive Payload Power"},
		"its own name": {[]string{derive, `xmi:id="_dep_derive" name="Traced" client="_req_power"`}, "Traced"},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "requirement_diagram", c.replacements...), "p")
			wantClean(t, "derive.sysml", r)
			table, idx := identityTable(t, r.Notation)
			def := "Model::Requirements::" + c.def
			wantIdentity(t, table, idx, def, "_dep_derive", "p")
			wantIdentity(t, table, idx, def+"::originalRequirement", "_dep_derive-original", "p")
			wantIdentity(t, table, idx, def+"::derivedRequirement", "_dep_derive-derived", "p")
			again := migrateProject(t, fixtureWith(t, "requirement_diagram", c.replacements...), "p")
			if !bytes.Equal(r.Notation, again.Notation) {
				t.Error("a second migration of the same source writes another notation")
			}
		})
	}
	t.Run("one def for each pair", func(t *testing.T) {
		r := migrateProject(t, fixtureWith(t, "requirement_diagram", derive, `xmi:id="_dep_derive" client="_req_power _req_mission"`), "p")
		wantClean(t, "derive.sysml", r)
		wantLine(t, r.Notation, "connection def 'Derive Payload Power 2' :> RequirementDerivation::Derivation {")
		if bytes.Contains(r.Notation, []byte(`id = "_dep_derive`)) {
			t.Errorf("an id of the derivation is written:\n%s", r.Notation)
		}
	})
	t.Run("the derivation's identity taken back", func(t *testing.T) {
		data := fixtureWith(t, "requirement_diagram", `<packagedElement xmi:type="uml:Class" xmi:id="_blk_bus" name="Bus"/>`,
			`<packagedElement xmi:type="uml:Class" xmi:id="_blk_bus" name="Bus"/>
      <packagedElement xmi:type="uml:Class" name="Ghost"/>`)
		data = bytes.ReplaceAll(data, []byte(`"_dep_derive"`), []byte(`"Model__Requirements__Ghost"`))
		r := migrateProject(t, data, "p")
		wantClean(t, "derive.sysml", r)
		wantLine(t, r.Notation, "connection def 'Derive Payload Power' :> RequirementDerivation::Derivation {")
		if bytes.Contains(r.Notation, []byte(`id = "Model__Requirements__Ghost`)) {
			t.Errorf("an id of the derivation is written:\n%s", r.Notation)
		}
	})
}

// The usage by which an object runs its classifier behavior takes an id made of the behavior's
// xmi:id: a state machine exhibited, an activity performed, and a viewpoint's method.
func TestClassifierBehaviorUsageTakesAnIdMadeOfItsBehaviorsXMIID(t *testing.T) {
	for name, c := range map[string]struct {
		fixture, was, renamed string
		ids, after            map[string]string
	}{
		"a state machine": {"adjunct_properties", `xmi:id="_modes" name="Modes"`, `xmi:id="_modes" name="Phases"`,
			map[string]string{"Model::Plant::Modes": "_modes", "Model::Plant::modes": "_modes-usage"},
			map[string]string{"Model::Plant::Phases": "_modes", "Model::Plant::phases": "_modes-usage"}},
		"a viewpoint's method": {"collectors", `xmi:id="_act_bdds" name="Block Diagrams Method"`, `xmi:id="_act_bdds" name="Block Figures"`,
			map[string]string{
				"Yard::Yard Viewpoints::Block Diagrams Viewpoint::Block Diagrams Method": "_act_bdds",
				"Yard::Yard Viewpoints::Block Diagrams Viewpoint::block Diagrams Method": "_act_bdds-usage",
			},
			map[string]string{
				"Yard::Yard Viewpoints::Block Diagrams Viewpoint::Block Figures": "_act_bdds",
				"Yard::Yard Viewpoints::Block Diagrams Viewpoint::block Figures": "_act_bdds-usage",
			}},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, c.fixture), "p")
			wantClean(t, c.fixture+".sysml", r)
			table, idx := identityTable(t, r.Notation)
			for fqn, id := range c.ids {
				wantIdentity(t, table, idx, fqn, id, "p")
			}
			again := migrateProject(t, fixtureWith(t, c.fixture), "p")
			if !bytes.Equal(r.Notation, again.Notation) {
				t.Error("a second migration of the same source writes another notation")
			}
			renamed := migrateProject(t, fixtureWith(t, c.fixture, c.was, c.renamed), "p")
			wantClean(t, c.fixture+".sysml", renamed)
			table, idx = identityTable(t, renamed.Notation)
			for fqn, id := range c.after {
				wantIdentity(t, table, idx, fqn, id, "p")
			}
		})
	}
}

// A classifier behavior usage's made id gives way to an xmi:id the document writes and goes
// with its behavior's own identity; none is written without a project id.
func TestClassifierBehaviorUsageIdGivesWay(t *testing.T) {
	const plant = `<ownedAttribute xmi:type="uml:Property" xmi:id="_pPump" name="pump" type="_pump" aggregation="composite"/>`
	t.Run("an xmi:id of the document", func(t *testing.T) {
		r := migrateProject(t, fixtureWith(t, "adjunct_properties", plant, plant+`
      <nestedClassifier xmi:type="uml:Class" xmi:id="_modes-usage" name="Taker"/>`), "p")
		wantClean(t, "modes.sysml", r)
		table, idx := identityTable(t, r.Notation)
		wantIdentity(t, table, idx, "Model::Plant::Taker", "_modes-usage", "p")
		wantIdentity(t, table, idx, "Model::Plant::Modes", "_modes", "p")
		if n := bytes.Count(r.Notation, []byte(`id = "_modes-usage"`)); n != 1 {
			t.Errorf("_modes-usage is written %d times", n)
		}
		var noted bool
		for _, e := range entriesFor(r, "_modes") {
			noted = noted || strings.Contains(e.Note, "no identity is written for Model::Plant::modes: _modes-usage is the xmi:id of another element")
		}
		if !noted {
			t.Errorf("entries = %+v", entriesFor(r, "_modes"))
		}
	})
	t.Run("its behavior's identity taken back", func(t *testing.T) {
		data := fixtureWith(t, "adjunct_properties", plant, plant+`
      <nestedClassifier xmi:type="uml:Class" name="Ghost"/>`)
		data = bytes.ReplaceAll(data, []byte(`"_modes"`), []byte(`"Model__Plant__Ghost"`))
		r := migrateProject(t, data, "p")
		wantClean(t, "modes.sysml", r)
		wantLine(t, r.Notation, "exhibit state modes : Modes {")
		// The context parameter's id stands on its own, as before.
		wantNoMadeIdentity(t, r.Notation, "Model__Plant__Ghost")
		wantNoMadeIdentity(t, r.Notation, "Model__Plant__Ghost-usage")
	})
	t.Run("no project id", func(t *testing.T) {
		r := migrateProject(t, fixtureWith(t, "adjunct_properties"), "")
		if bytes.Contains(r.Notation, []byte("ElementId")) {
			t.Errorf("an identity is written:\n%s", r.Notation)
		}
	})
}
