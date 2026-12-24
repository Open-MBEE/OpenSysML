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
