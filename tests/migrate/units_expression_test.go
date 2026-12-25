package migrate_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// roverWithQuantities is a block holding a mass m, a second mass n, a length
// l, a plain real k, and the given further attributes.
func roverWithQuantities(t *testing.T, attributes string) *migrate.Result {
	t.Helper()
	return migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_met" name="metre"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_len" name="Length"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_m_prop" name="m" type="_mass"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_n_prop" name="n" type="_mass"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_l_prop" name="l" type="_len"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_k_prop" name="k">
        <type href="http://www.omg.org/spec/SysML/20181001/PrimitiveValueTypes.xmi#Real"/>
      </ownedAttribute>`+attributes+`
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su1" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:Unit xmi:id="_su2" base_InstanceSpecification="_met" symbol="m"/>
  <sysml:ValueType xmi:id="_s4" base_DataType="_mass" unit="_kg"/>
  <sysml:ValueType xmi:id="_s5" base_DataType="_len" unit="_met"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
}

func opaqueDefault(id, name, typ, language, body string) string {
	lang := ""
	if language != "" {
		lang = "<language>" + language + "</language>"
	}
	return `
      <ownedAttribute xmi:type="uml:Property" xmi:id="` + id + `" name="` + name + `" type="` + typ + `">
        <defaultValue xmi:type="uml:OpaqueExpression" xmi:id="` + id + `_v">` + lang + `<body>` + body + `</body></defaultValue>
      </ownedAttribute>`
}

// v1 reads a mass and 5 as two numbers; v2 adds quantities, so the number
// beside a quantity is stated in that quantity's unit, in a body already in
// v2 syntax and in one translated from a script alike.
func TestNumberBesideAQuantityIsStatedInItsUnit(t *testing.T) {
	r := roverWithQuantities(t,
		opaqueDefault("_a", "a", "_mass", "", "m + 5")+
			opaqueDefault("_c", "c", "_mass", "JavaScript", "m + 5")+
			opaqueDefault("_d", "d", "_mass", "", "m * 2 - 0.5")+
			opaqueDefault("_e", "e", "_mass", "", "k + 1")+
			opaqueDefault("_f", "f", "_mass", "JavaScript", "k + 1")+
			opaqueDefault("_g", "g", "_mass", "", "m + n")+
			opaqueDefault("_h", "h", "_mass", "", "if m &gt; 5 ? m else 0"))
	wantLine(t, r.Notation, "attribute a : Mass default = m + 5 [SI::kg];")
	wantLine(t, r.Notation, "attribute c : Mass default = m + 5 [SI::kg];")
	wantLine(t, r.Notation, "attribute d : Mass default = m * 2 - 0.5 [SI::kg];")
	wantLine(t, r.Notation, "attribute e : Mass default = (k + 1) [SI::kg];")
	wantLine(t, r.Notation, "attribute f : Mass default = (k + 1) [SI::kg];")
	wantLine(t, r.Notation, "attribute g : Mass default = m + n;")
	wantLine(t, r.Notation, "attribute h : Mass default = if m > 5 [SI::kg] ? m else 0 [SI::kg];")
	for _, id := range []string{"_a", "_d", "_e", "_g"} {
		for _, e := range entriesFor(r, id) {
			if e.Verdict != migrate.Mapped || e.Note != "" {
				t.Errorf("%s is %s %q, want mapped with no note", id, e.Verdict, e.Note)
			}
		}
	}
	wantClean(t, "quantities.sysml", r)
	for _, e := range r.Report.Entries {
		if strings.Contains(e.Note, "copied without a unit") {
			t.Errorf("%s still notes %q", e.ID, e.Note)
		}
	}
}

// Where v2 would not read the expression as v1 does, the value is not written
// and the report says why, rather than a text the v2 checker then warns about.
func TestQuantityExpressionV2ReadsOtherwiseIsRefused(t *testing.T) {
	r := roverWithQuantities(t,
		opaqueDefault("_a", "a", "_mass", "", "m + l")+
			opaqueDefault("_c", "c", "_mass", "JavaScript", "m + l")+
			opaqueDefault("_d", "d", "_mass", "", "m * l + 5")+
			opaqueDefault("_e", "e", "_len", "", "m + 1"))
	wantNoLine(t, r.Notation, "default =")
	wantNote(t, r, "_a", migrate.Approximated, "ISQBase::MassValue in SI::kg stands beside ISQBase::LengthValue in SI::m")
	wantNote(t, r, "_c", migrate.Approximated, "ISQBase::MassValue in SI::kg stands beside ISQBase::LengthValue in SI::m")
	wantNote(t, r, "_d", migrate.Approximated, "a number in no unit stands beside a quantity no one library unit states")
	wantNote(t, r, "_e", migrate.Approximated, "ISQBase::MassValue in SI::kg is not the ISQBase::LengthValue in SI::m wanted")
	wantClean(t, "quantities.sysml", r)
}

func opaqueBehavior(id, name, language, body string) string {
	lang := ""
	if language != "" {
		lang = "<language>" + language + "</language>"
	}
	return `
      <ownedBehavior xmi:type="uml:OpaqueBehavior" xmi:id="` + id + `" name="` + name + `">` + lang + `<body>` + body + `</body></ownedBehavior>`
}

// An assignment hands a quantity what v1 hands it, a number in the target's
// unit, and a rule compares a quantity with a number in its unit.
func TestAssignmentToAQuantityIsStatedInItsUnit(t *testing.T) {
	r := roverWithQuantities(t,
		opaqueBehavior("_set", "set", "", "m = 5; m += 1; m = n * 2; m++; k = 3")+
			opaqueBehavior("_js", "js", "JavaScript", "m = 5; m += 1; m = n * 2; m++; k = 3;")+
			opaqueBehavior("_loc", "loc", "JavaScript", "var t = m + 2; n = t - 1;")+
			opaqueBehavior("_bad", "bad", "", "m = l")+
			opaqueBehavior("_badjs", "badjs", "JavaScript", "m = l;")+
			`
      <ownedRule xmi:type="uml:Constraint" xmi:id="_rule" name="light">
        <specification xmi:type="uml:OpaqueExpression" xmi:id="_rule_s"><body>m + 5 &lt; n</body></specification>
      </ownedRule>`)
	for _, line := range []string{
		"assign context.m := 5 [SI::kg];",
		"assign context.m := context.m + 1 [SI::kg];",
		"assign context.m := context.n * 2;",
		"assign context.k := 3;",
		"attribute t : ISQBase::MassValue;",
		"assign t := context.m + 2 [SI::kg];",
		"assign context.n := t - 1 [SI::kg];",
		"context.m + 5 [SI::kg] < context.n",
	} {
		wantLine(t, r.Notation, line)
	}
	if got := strings.Count(string(r.Notation), "assign context.m := context.m + 1 [SI::kg];"); got != 4 {
		t.Errorf("%d of the 4 increments of m are stated in its unit:\n%s", got, r.Notation)
	}
	wantNoLine(t, r.Notation, "assign context.m := context.l")
	wantNote(t, r, "_bad", migrate.Approximated, "ISQBase::LengthValue in SI::m is not the ISQBase::MassValue in SI::kg wanted")
	wantNote(t, r, "_badjs", migrate.Approximated, "ISQBase::LengthValue in SI::m is not the ISQBase::MassValue in SI::kg wanted")
	wantClean(t, "quantities.sysml", r)
}

const plainReal = `<type href="http://www.omg.org/spec/SysML/20181001/PrimitiveValueTypes.xmi#Real"/>`

func opaqueRealDefault(id, name, language, body string) string {
	lang := ""
	if language != "" {
		lang = "<language>" + language + "</language>"
	}
	return `
      <ownedAttribute xmi:type="uml:Property" xmi:id="` + id + `" name="` + name + `">` + plainReal + `
        <defaultValue xmi:type="uml:OpaqueExpression" xmi:id="` + id + `_v">` + lang + `<body>` + body + `</body></defaultValue>
      </ownedAttribute>`
}

// v1 hands a plain number the number of a quantity; a v2 Real does not hold
// a quantity, so the value is not written and the report says why. What a
// quotient of quantities yields is not checked and is copied.
func TestQuantityIntoAPlainNumberIsRefused(t *testing.T) {
	r := roverWithQuantities(t,
		opaqueRealDefault("_a", "a", "", "m")+
			opaqueRealDefault("_c", "c", "JavaScript", "m")+
			opaqueRealDefault("_d", "d", "", "m + 1")+
			opaqueRealDefault("_e", "e", "JavaScript", "m + 1")+
			opaqueRealDefault("_f", "f", "", "k + 1")+
			opaqueRealDefault("_g", "g", "", "m / n")+
			opaqueBehavior("_set", "set", "", "k = m"))
	wantLine(t, r.Notation, "attribute f : ScalarValues::Real default = k + 1;")
	wantLine(t, r.Notation, "attribute g : ScalarValues::Real default = m / n;")
	for _, id := range []string{"_a", "_c", "_d", "_e"} {
		wantNote(t, r, id, migrate.Approximated, "ISQBase::MassValue in SI::kg is not the number in no unit wanted")
	}
	if got := strings.Count(string(r.Notation), "default ="); got != 2 {
		t.Errorf("%d defaults are written, want the 2 that hold a number in no unit:\n%s", got, r.Notation)
	}
	wantClean(t, "quantities.sysml", r)
}

// An expression that reads no quantity yields a number in no unit however it
// is built, so a call on a collection is assigned to a number and added to
// one as before.
func TestExpressionReadingNoQuantityIsAPlainNumber(t *testing.T) {
	r := roverWithQuantities(t, `
      <ownedAttribute xmi:type="uml:Property" xmi:id="_parts" name="parts" type="_b"/>`+
		opaqueBehavior("_set", "set", "", "k = parts->SequenceFunctions::size(); k = parts->SequenceFunctions::size() + 1")+
		opaqueRealDefault("_a", "a", "", "parts->SequenceFunctions::size() + 1"))
	wantLine(t, r.Notation, "assign context.k := context.parts->SequenceFunctions::size();")
	wantLine(t, r.Notation, "assign context.k := context.parts->SequenceFunctions::size() + 1;")
	wantLine(t, r.Notation, "attribute a : ScalarValues::Real default = parts->SequenceFunctions::size() + 1;")
	wantClean(t, "quantities.sysml", r)
}

// The size of a collection is a count whatever the collection holds, so the
// size of a collection of quantities is added to a number and assigned to one.
func TestSizeOfACollectionOfQuantitiesIsAPlainNumber(t *testing.T) {
	r := roverWithQuantities(t,
		opaqueBehavior("_set", "set", "", "k = m->SequenceFunctions::size() + 1")+
			opaqueRealDefault("_a", "a", "", "m->SequenceFunctions::size() + 1")+
			opaqueDefault("_c", "c", "_mass", "", "m->SequenceFunctions::size() + 1"))
	wantLine(t, r.Notation, "assign context.k := context.m->SequenceFunctions::size() + 1;")
	wantLine(t, r.Notation, "attribute a : ScalarValues::Real default = m->SequenceFunctions::size() + 1;")
	wantLine(t, r.Notation, "attribute c : Mass default = (m->SequenceFunctions::size() + 1) [SI::kg];")
	wantClean(t, "quantities.sysml", r)
}

// What a call is made on is read like any operand: a number in it beside a
// quantity is stated, and a choice between numbers stays a number.
func TestReceiverOfACallIsReadForItsQuantities(t *testing.T) {
	r := roverWithQuantities(t,
		opaqueBehavior("_count", "count", "", "k = (m + 5)->SequenceFunctions::size() + 1")+
			opaqueBehavior("_pick", "pick", "", "k = (if m > 5 [SI::kg] ? 1 else 2)->NumericalFunctions::abs() + 1")+
			opaqueBehavior("_lit", "lit", "", "k = (if 1 [SI::kg] &lt; 2 [SI::kg] ? 3 else 4)->NumericalFunctions::abs() + 1")+
			opaqueBehavior("_mix", "mix", "", "k = (m + l)->SequenceFunctions::size() + 1"))
	wantLine(t, r.Notation, "assign context.k := (context.m + 5 [SI::kg])->SequenceFunctions::size() + 1;")
	wantLine(t, r.Notation, "assign context.k := (if context.m > 5 [SI::kg] ? 1 else 2)->NumericalFunctions::abs() + 1;")
	wantLine(t, r.Notation, "assign context.k := (if 1 [SI::kg] < 2 [SI::kg] ? 3 else 4)->NumericalFunctions::abs() + 1;")
	wantNote(t, r, "_mix", migrate.Approximated, "stands beside ISQBase::LengthValue in SI::m")
	wantClean(t, "quantities.sysml", r)
}

// A feature of no type holds whatever it is handed, a quantity included.
func TestFeatureOfNoTypeTakesAQuantity(t *testing.T) {
	r := roverWithQuantities(t, `
      <ownedAttribute xmi:type="uml:Property" xmi:id="_u_prop" name="u"/>`+
		opaqueBehavior("_set", "set", "", "u = 5 [SI::kg]")+
		opaqueBehavior("_add", "add", "", "u += 5 [SI::kg]")+`
      <ownedBehavior xmi:type="uml:OpaqueBehavior" xmi:id="_out" name="out"><ownedParameter xmi:type="uml:Parameter" xmi:id="_r" name="r" direction="out"/><body>r = 5 [SI::kg]</body></ownedBehavior>`)
	wantLine(t, r.Notation, "assign context.u := 5 [SI::kg];")
	wantLine(t, r.Notation, "assign context.u := context.u + (5 [SI::kg]);")
	wantLine(t, r.Notation, "assign r := 5 [SI::kg];")
	wantClean(t, "quantities.sysml", r)
}

// A property of no type of its own holds what the one it redefines holds.
func TestRedefiningFeatureHoldsTheQuantityItRedefines(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_met" name="metre"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_len" name="Length"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_m_prop" name="m" type="_mass"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_c" name="Lander">
      <generalization xmi:type="uml:Generalization" xmi:id="_g" general="_b"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_m2" name="m2" redefinedProperty="_m_prop"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_l_prop" name="l" type="_len"/>`+
		opaqueBehavior("_mix", "mix", "", "m2 = l")+
		opaqueBehavior("_add", "add", "", "m2 += 5")+`
      <ownedRule xmi:type="uml:Constraint" xmi:id="_heavy" name="heavy">
        <specification xmi:type="uml:OpaqueExpression" xmi:id="_heavy_s"><body>m2 &gt; 5</body></specification>
      </ownedRule>
      <ownedRule xmi:type="uml:Constraint" xmi:id="_same" name="same">
        <specification xmi:type="uml:OpaqueExpression" xmi:id="_same_s"><body>m2 == l</body></specification>
      </ownedRule>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su1" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:Unit xmi:id="_su2" base_InstanceSpecification="_met" symbol="m"/>
  <sysml:ValueType xmi:id="_s4" base_DataType="_mass" unit="_kg"/>
  <sysml:ValueType xmi:id="_s5" base_DataType="_len" unit="_met"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>
  <sysml:Block xmi:id="_s6" base_Class="_c"/>`)
	wantLine(t, r.Notation, "assign context.m2 := context.m2 + 5 [SI::kg];")
	wantLine(t, r.Notation, "m2 > 5 [SI::kg]")
	wantNote(t, r, "_mix", migrate.Approximated, "ISQBase::LengthValue in SI::m is not the ISQBase::MassValue in SI::kg wanted")
	wantNote(t, r, "_same", migrate.Unmapped, "ISQBase::MassValue in SI::kg stands beside ISQBase::LengthValue in SI::m")
	for _, wrong := range []string{"m2 [SI::m]", "[SI::m] == "} {
		if strings.Contains(string(r.Notation), wrong) {
			t.Errorf("m2 is not read as the mass it redefines, %q is written:\n%s", wrong, r.Notation)
		}
	}
	wantClean(t, "quantities.sysml", r)
}

// One of a collection of quantities is that quantity, stated in no second unit.
func TestOneOfACollectionOfQuantitiesIsThatQuantity(t *testing.T) {
	r := roverWithQuantities(t, `
      <ownedAttribute xmi:type="uml:Property" xmi:id="_ms" name="ms" type="_mass">
        <upperValue xmi:type="uml:LiteralUnlimitedNatural" xmi:id="_msu" value="*"/>
      </ownedAttribute>`+
		opaqueBehavior("_head", "head", "", "m = ms#(1)->SequenceFunctions::head()")+
		opaqueBehavior("_self", "self", "", "m = m#(1)")+
		opaqueDefault("_d", "d", "_mass", "", "ms#(1)->SequenceFunctions::head()")+
		opaqueBehavior("_one", "one", "", "m = ms#(1) + 5")+
		opaqueBehavior("_lit", "lit", "", "m = (m, n)#(1)")+
		opaqueBehavior("_sum", "sum", "", "m = (m, n)#(1) + 5")+
		opaqueBehavior("_num", "num", "", "k = (m, n)#(1)")+
		opaqueBehavior("_mix", "mix", "", "l = ms#(1)"))
	wantLine(t, r.Notation, "assign context.m := context.ms#(1)->SequenceFunctions::head();")
	wantLine(t, r.Notation, "assign context.m := context.m#(1);")
	wantLine(t, r.Notation, "attribute d : Mass default = ms#(1)->SequenceFunctions::head();")
	wantLine(t, r.Notation, "assign context.m := context.ms#(1) + 5 [SI::kg];")
	wantLine(t, r.Notation, "assign context.m := (context.m, context.n)#(1);")
	wantLine(t, r.Notation, "assign context.m := (context.m, context.n)#(1) + 5 [SI::kg];")
	wantNote(t, r, "_num", migrate.Approximated, "is not the number in no unit wanted")
	wantNote(t, r, "_mix", migrate.Approximated, "ISQBase::MassValue in SI::kg is not the ISQBase::LengthValue in SI::m wanted")
	wantClean(t, "quantities.sysml", r)
}

// A collection of plain numbers is plain, though one is counted from a
// collection of quantities: bound to a mass, one of it is stated in the unit.
func TestCollectionOfCountsIsPlain(t *testing.T) {
	r := roverWithQuantities(t, `
      <ownedAttribute xmi:type="uml:Property" xmi:id="_ms" name="ms" type="_mass">
        <upperValue xmi:type="uml:LiteralUnlimitedNatural" xmi:id="_msu" value="*"/>
      </ownedAttribute>`+
		opaqueDefault("_d", "d", "_mass", "", "(ms->SequenceFunctions::size(), 1)#(1)")+
		opaqueBehavior("_num", "num", "", "k = (ms->SequenceFunctions::size(), 1)#(1)"))
	wantLine(t, r.Notation, "attribute d : Mass default = (ms->SequenceFunctions::size(), 1)#(1) [SI::kg];")
	wantLine(t, r.Notation, "assign context.k := (context.ms->SequenceFunctions::size(), 1)#(1);")
	wantClean(t, "quantities.sysml", r)
}

// subsettingRover is a Rover holding a mass m, a weight w in the same unit, a
// length l, a plain number k, a property u of no type, pmw subsetting m and w
// and pml subsetting m and l, with one opaque behavior x of the body given.
func subsettingRover(t *testing.T, body, attributes string) *migrate.Result {
	t.Helper()
	return migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_met" name="metre"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_wt" name="Weight"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_len" name="Length"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_m_prop" name="m" type="_mass"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_w_prop" name="w" type="_wt"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_l_prop" name="l" type="_len"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_u_prop" name="u"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_k_prop" name="k">
        <type href="http://www.omg.org/spec/SysML/20181001/PrimitiveValueTypes.xmi#Real"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_pml" name="pml" subsettedProperty="_m_prop _l_prop"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_pmw" name="pmw" subsettedProperty="_m_prop _w_prop"/>`+attributes+
		opaqueBehavior("_x", "x", "", body)+`
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su1" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:Unit xmi:id="_su2" base_InstanceSpecification="_met" symbol="m"/>
  <sysml:ValueType xmi:id="_s4" base_DataType="_mass" unit="_kg"/>
  <sysml:ValueType xmi:id="_s5" base_DataType="_wt" unit="_kg"/>
  <sysml:ValueType xmi:id="_s7" base_DataType="_len" unit="_met"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
}

func subsettingDefault(id, name, subsetted, body string) string {
	return `
      <ownedAttribute xmi:type="uml:Property" xmi:id="` + id + `" name="` + name + `" subsettedProperty="` + subsetted + `">
        <defaultValue xmi:type="uml:OpaqueExpression" xmi:id="` + id + `_v"><body>` + body + `</body></defaultValue>
      </ownedAttribute>`
}

// An untyped property subsetting features of two types that both measure a
// mass in kilograms holds a mass in kilograms, in a body and as a default alike.
func TestFeatureSubsettingTwoTypesOfOneUnitHoldsThatQuantity(t *testing.T) {
	for body, want := range map[string]string{
		"pmw = 5 [SI::kg]": "assign context.pmw := 5 [SI::kg];",
		"pmw += 5":         "assign context.pmw := context.pmw + 5 [SI::kg];",
		"pmw = m":          "context.pmw == context.m",
		"pmw = m + w":      "context.pmw == context.m + context.w",
		"m = pmw + 5":      "context.m == context.pmw + 5 [SI::kg]",
	} {
		r := subsettingRover(t, body, "")
		wantLine(t, r.Notation, want)
		if strings.Contains(string(r.Notation), "pmw [SI::kg]") {
			t.Errorf("%s: pmw is read as a plain number and stated in a unit:\n%s", body, r.Notation)
		}
		wantClean(t, "quantities.sysml", r)
	}
	r := subsettingRover(t, "pmw = l + l",
		subsettingDefault("_e1", "e1", "_m_prop _w_prop", "5")+
			subsettingDefault("_e2", "e2", "_m_prop _w_prop", "m + 5")+
			subsettingDefault("_e3", "e3", "_m_prop _w_prop", "l")+`
      <ownedAttribute xmi:type="uml:Property" xmi:id="_e4" name="e4" subsettedProperty="_m_prop _w_prop">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_e4v" value="5.0"/>
      </ownedAttribute>`)
	wantNote(t, r, "_x", migrate.Approximated, "ISQBase::LengthValue in SI::m is not the ISQBase::MassValue in SI::kg wanted")
	wantLine(t, r.Notation, "attribute e1 :> m :> w default = 5 [SI::kg];")
	wantLine(t, r.Notation, "attribute e4 :> m :> w default = 5.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute e2 :> m :> w default = m + 5 [SI::kg];")
	wantNote(t, r, "_e3", migrate.Approximated, "ISQBase::LengthValue in SI::m is not the ISQBase::MassValue in SI::kg wanted")
	wantClean(t, "quantities.sysml", r)
}

// What a feature holds is not told where it has no type, or subsets features
// that measure differently: it takes what it is handed, and neither it nor a
// number beside it is stated in a unit.
func TestFeatureWhoseTypeDoesNotSayIsLeftAsWritten(t *testing.T) {
	for body, want := range map[string]string{
		"pml = 5 [SI::kg]":                   "assign context.pml := 5 [SI::kg];",
		"pml += 5":                           "assign context.pml := context.pml + 5;",
		"pml = m + m":                        "context.pml == context.m + context.m",
		"pml = l + l":                        "context.pml == context.l + context.l",
		"m = pml + 5":                        "context.m == context.pml + 5",
		"k = pml + 5":                        "context.k == context.pml + 5",
		"u = m + m":                          "context.u == context.m + context.m",
		"u += 5":                             "assign context.u := context.u + 5;",
		"m = u + 5":                          "context.m == context.u + 5",
		"k = u + m":                          "context.k == context.u + context.m",
		"m = (u, m)#(1)":                     "assign context.m := (context.u, context.m)#(1);",
		"m = NumericalFunctions::abs(u) + m": "assign context.m := NumericalFunctions::abs(context.u) + context.m;",
	} {
		r := subsettingRover(t, body, "")
		wantLine(t, r.Notation, want)
		for _, stamped := range []string{"pml [", "u [", ") ["} {
			if strings.Contains(string(r.Notation), stamped) {
				t.Errorf("%s: %q is written, a unit on what no type tells:\n%s", body, stamped, r.Notation)
			}
		}
		wantClean(t, "quantities.sysml", r)
	}
	r := subsettingRover(t, "k = 1",
		subsettingDefault("_e1", "e1", "_m_prop _l_prop", "5")+
			subsettingDefault("_e2", "e2", "_m_prop _l_prop", "m + 5"))
	wantLine(t, r.Notation, "attribute e1 :> m :> l default = 5;")
	wantLine(t, r.Notation, "attribute e2 :> m :> l default = m + 5 [SI::kg];")
	wantNote(t, r, "_e1", migrate.Approximated, "is of different types (Length, Mass)")
	wantClean(t, "quantities.sysml", r)
}

// A UML literal default is read as an opaque one is: stated in the unit where
// the several subsetted types measure one quantity in it, also through another
// untyped feature, and left as written where they differ.
func TestLiteralDefaultOfFeatureSubsettingSeveralTypes(t *testing.T) {
	literal := func(name, subsetted, kind, value string) string {
		return `
      <ownedAttribute xmi:type="uml:Property" xmi:id="_d` + name + `" name="` + name + `" subsettedProperty="` + subsetted + `">
        <defaultValue xmi:type="uml:` + kind + `" xmi:id="_d` + name + `v" value="` + value + `"/>
      </ownedAttribute>`
	}
	r := subsettingRover(t, "k = 1",
		literal("r1", "_m_prop _w_prop", "LiteralReal", "5.0")+
			literal("i1", "_m_prop _w_prop", "LiteralInteger", "5")+
			literal("s1", "_m_prop _w_prop", "LiteralString", "x")+
			literal("b1", "_m_prop _w_prop", "LiteralBoolean", "true")+
			literal("r2", "_pmw", "LiteralReal", "5.0")+
			literal("i2", "_pmw", "LiteralInteger", "5")+
			literal("r3", "_m_prop _l_prop", "LiteralReal", "5.0")+
			literal("i3", "_m_prop _l_prop", "LiteralInteger", "5")+
			literal("s3", "_m_prop _l_prop", "LiteralString", "x")+
			literal("r4", "_pml", "LiteralReal", "5.0")+
			literal("r5", "_m_prop _k_prop", "LiteralReal", "5.0"))
	wantLine(t, r.Notation, "attribute r1 :> m :> w default = 5.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute i1 :> m :> w default = 5 [SI::kg];")
	wantNote(t, r, "_ds1", migrate.Approximated, `the string "x" is not a value of Real`)
	wantNote(t, r, "_db1", migrate.Approximated, "the boolean true is not a value of Real")
	wantLine(t, r.Notation, "attribute r2 :> pmw default = 5.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute i2 :> pmw default = 5 [SI::kg];")
	wantLine(t, r.Notation, "attribute r3 :> m :> l default = 5.0;")
	wantLine(t, r.Notation, "attribute i3 :> m :> l default = 5;")
	wantLine(t, r.Notation, `attribute s3 :> m :> l default = "x";`)
	wantLine(t, r.Notation, "attribute r4 :> pml default = 5.0;")
	wantLine(t, r.Notation, "attribute r5 :> m :> k default = 5.0;")
	wantClean(t, "quantities.sysml", r)
}

// Two types whose unit is not kept are not shown to measure alike: a feature
// subsetting features of both is left as written, as one of differing units is.
func TestFeatureSubsettingTwoTypesOfNoKeptUnitIsLeftAsWritten(t *testing.T) {
	stereotypes := map[string]string{
		"a quantity kind and no unit": `
  <sysml:QuantityKind xmi:id="_sq" base_InstanceSpecification="_qk"/>
  <sysml:ValueType xmi:id="_s4" base_DataType="_ma" quantityKind="_qk"/>
  <sysml:ValueType xmi:id="_s5" base_DataType="_mb" quantityKind="_qk"/>`,
		"units no library declares": `
  <sysml:Unit xmi:id="_su1" base_InstanceSpecification="_fur" symbol="fur"/>
  <sysml:Unit xmi:id="_su2" base_InstanceSpecification="_smo" symbol="smoot"/>
  <sysml:ValueType xmi:id="_s4" base_DataType="_ma" unit="_fur"/>
  <sysml:ValueType xmi:id="_s5" base_DataType="_mb" unit="_smo"/>`,
	}
	for name, applied := range stereotypes {
		for body, want := range map[string]string{
			"p = 5 [SI::kg]": "assign context.p := 5 [SI::kg];",
			"p += 5":         "assign context.p := context.p + 5;",
			"p = a":          "context.p == context.a",
		} {
			r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_qk" name="mass"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_fur" name="furlong"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_smo" name="smoot"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_ma" name="MassA"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mb" name="MassB"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_a_prop" name="a" type="_ma"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_b_prop" name="b" type="_mb"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p" name="p" subsettedProperty="_a_prop _b_prop"/>`+
				opaqueBehavior("_x", "x", "", body)+`
    </packagedElement>`, applied+`
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
			if !strings.Contains(string(r.Notation), want) {
				t.Errorf("%s, %s: notation lacks %q:\n%s", name, body, want, r.Notation)
			}
			wantClean(t, "quantities.sysml", r)
		}
	}
}

// null is the absence of a value, not a number: a quantity tested against it
// is left as written.
func TestQuantityTestedAgainstNullIsLeftAsWritten(t *testing.T) {
	r := roverWithQuantities(t, `
      <ownedRule xmi:type="uml:Constraint" xmi:id="_set" name="set">
        <specification xmi:type="uml:OpaqueExpression" xmi:id="_set_s"><body>m != null and null == m</body></specification>
      </ownedRule>`+
		opaqueDefault("_a", "a", "_mass", "", "m ?? n")+
		opaqueDefault("_c", "c", "_mass", "", "if m == null ? 5 else m"))
	wantLine(t, r.Notation, "context.m != null and null == context.m")
	wantLine(t, r.Notation, "attribute a : Mass default = m ?? n;")
	wantLine(t, r.Notation, "attribute c : Mass default = if m == null ? 5 [SI::kg] else m;")
	wantClean(t, "quantities.sysml", r)
}

// A number the body states in a unit is a quantity: it is not handed to a
// plain number, and a collection of such numbers gets no second unit.
func TestNumberStatedInAUnitByTheBodyIsAQuantity(t *testing.T) {
	r := roverWithQuantities(t,
		opaqueBehavior("_add", "add", "", "k += 5 [SI::kg]")+
			opaqueBehavior("_put", "put", "", "k = 5 [SI::kg]")+
			opaqueBehavior("_set", "set", "", "m = 5 [SI::kg]")+
			opaqueDefault("_a", "a", "_mass", "", "(1 [SI::kg], 2 [SI::kg])")+
			opaqueRealDefault("_c", "c", "", "5 [SI::kg]"))
	wantLine(t, r.Notation, "assign context.m := 5 [SI::kg];")
	wantLine(t, r.Notation, "attribute a : Mass default = (1 [SI::kg], 2 [SI::kg]);")
	for _, id := range []string{"_add", "_put", "_c"} {
		wantNote(t, r, id, migrate.Approximated, "a quantity the expression states in a unit is not the number in no unit wanted")
	}
	if strings.Contains(string(r.Notation), "context.k") {
		t.Errorf("a quantity is handed to the number k:\n%s", r.Notation)
	}
	wantClean(t, "quantities.sysml", r)
}

// A parameter holds a quantity as an attribute does, so a number beside one
// in a behavior's result is stated in the parameter's unit.
func TestNumberBesideAQuantityParameterIsStatedInItsUnit(t *testing.T) {
	r := roverWithQuantities(t, `
      <ownedBehavior xmi:type="uml:OpaqueBehavior" xmi:id="_calc" name="heavier">
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_in" name="mass" type="_mass"/>
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_out" name="result" type="_mass" direction="return"/>
        <body>mass + 5</body>
      </ownedBehavior>
      <ownedBehavior xmi:type="uml:OpaqueBehavior" xmi:id="_bad" name="longer">
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_bin" name="mass" type="_mass"/>
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_bout" name="result" type="_len" direction="return"/>
        <body>mass + 5</body>
      </ownedBehavior>`)
	wantLine(t, r.Notation, "mass + 5 [SI::kg]")
	wantNoLine(t, r.Notation, "(mass + 5) [SI::kg]")
	wantNoLine(t, r.Notation, "(mass + 5) [SI::m]")
	wantNote(t, r, "_bad", migrate.Approximated, "ISQBase::MassValue in SI::kg is not the ISQBase::LengthValue in SI::m wanted")
	wantClean(t, "quantities.sysml", r)
}
