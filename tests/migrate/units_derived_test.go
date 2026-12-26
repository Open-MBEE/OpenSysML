package migrate_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// roverWithDerivedUnits is a block of quantities in SI units, with a plain Real
// k, a feature u of no type and a Bad whose unit no library declares.
func roverWithDerivedUnits(t *testing.T, members string) *migrate.Result {
	t.Helper()
	units := []struct{ id, name, symbol, typ, feature string }{
		{"_kg", "kilogram", "kg", "Mass", "m"},
		{"_gr", "gram", "g", "MassG", "g"},
		{"_met", "metre", "m", "Length", "l"},
		{"_sec", "second", "s", "Time", "tt"},
		{"_nw", "newton", "N", "Force", "f"},
		{"_m2", "metre squared", "m²", "Area", "ar"},
		{"_ms2", "metre second to the power minus 2", "m⋅s⁻²", "Acc", "acc"},
		{"_fur", "furlong", "fur", "Bad", "b"},
		{"_rad", "radian", "rad", "Angle", "an"},
		{"_sr", "steradian", "sr", "Solid", "so"},
		{"_deg", "degree", "°", "AngleD", "ad"},
	}
	var instances, types, features, applied strings.Builder
	for _, u := range units {
		instances.WriteString(`
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="` + u.id + `" name="` + u.name + `"/>`)
		types.WriteString(`
    <packagedElement xmi:type="uml:DataType" xmi:id="_t` + u.id + `" name="` + u.typ + `"/>`)
		features.WriteString(`
      <ownedAttribute xmi:type="uml:Property" xmi:id="_f` + u.id + `" name="` + u.feature + `" type="_t` + u.id + `"/>`)
		applied.WriteString(`
  <sysml:Unit xmi:id="_su` + u.id + `" base_InstanceSpecification="` + u.id + `" symbol="` + u.symbol + `"/>
  <sysml:ValueType xmi:id="_sv` + u.id + `" base_DataType="_t` + u.id + `" unit="` + u.id + `"/>`)
	}
	return migrateDocument(t, instances.String()+types.String()+`
    <packagedElement xmi:type="uml:Class" xmi:id="_eng" name="Engine">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_em_prop" name="mass" type="_t_kg"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_et_prop" name="thrust" type="_t_nw"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">`+features.String()+`
      <ownedAttribute xmi:type="uml:Property" xmi:id="_n_prop" name="n" type="_t_kg"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_u_prop" name="u"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_e_prop" name="engine" type="_eng" aggregation="composite"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_k_prop" name="k">
        <type href="http://www.omg.org/spec/SysML/20181001/PrimitiveValueTypes.xmi#Real"/>
      </ownedAttribute>`+members+`
    </packagedElement>`, applied.String()+`
  <sysml:Block xmi:id="_s3" base_Class="_b"/>
  <sysml:Block xmi:id="_s4" base_Class="_eng"/>`)
}

// realDefault is opaqueDefault for a feature typed by the SysML Real.
func realDefault(id, name, language, body string) string {
	return strings.Replace(opaqueDefault(id, name, "", language, body), ` type="">`,
		`><type href="http://www.omg.org/spec/SysML/20181001/PrimitiveValueTypes.xmi#Real"/>`, 1)
}

func opaqueRule(id, language, body string) string {
	lang := ""
	if language != "" {
		lang = "<language>" + language + "</language>"
	}
	return `
      <ownedRule xmi:type="uml:Constraint" xmi:id="` + id + `" name="` + strings.TrimPrefix(id, "_") + `">
        <specification xmi:type="uml:OpaqueExpression" xmi:id="` + id + `_s">` + lang + `<body>` + body + `</body></specification>
      </ownedRule>`
}

// derivedCase is one expression bound where typ says ("" a constraint, "body" a
// behavior), with the notation it is written as or the reason the report gives.
type derivedCase struct {
	typ, body, written, refused string
	// sysml is what a body in the language SysML is written as, where it differs.
	sysml string
}

func runDerivedCases(t *testing.T, cases []derivedCase) {
	t.Helper()
	for _, c := range cases {
		for _, lang := range []string{"", "JavaScript", "SysML"} {
			if lang == "JavaScript" && (strings.ContainsAny(c.body, ":#") || strings.Contains(c.body, "if ") || strings.Contains(c.body, "null") || strings.Contains(c.body, "??")) {
				continue // v2 syntax only
			}
			if lang == "SysML" && strings.Contains(c.body, "Math.") {
				continue // JavaScript only
			}
			var member string
			switch c.typ {
			case "":
				member = opaqueRule("_w", lang, c.body)
			case "body":
				member = opaqueBehavior("_w", "w", lang, c.body)
			case "Real":
				member = realDefault("_w", "w", lang, c.body)
			default:
				member = opaqueDefault("_w", "w", c.typ, lang, c.body)
			}
			r := roverWithDerivedUnits(t, member)
			name := c.typ + " <- " + c.body + " (" + lang + ")"
			notes := ""
			for _, e := range r.Report.Entries {
				if strings.HasPrefix(e.ID, "_w") {
					notes += e.Note + "\n"
				}
			}
			written := c.written
			if lang == "SysML" && c.sysml != "" {
				written = c.sysml
			}
			if written != "" && !strings.Contains(string(r.Notation), written) {
				t.Errorf("%s: notation lacks %q:\n%s", name, c.written, r.Notation)
			}
			if c.refused != "" && !strings.Contains(notes, c.refused) {
				t.Errorf("%s: report lacks %q:\n%s", name, c.refused, notes)
			}
			if c.written == "" && c.typ != "" && c.typ != "body" && strings.Contains(string(r.Notation), " default = ") {
				t.Errorf("%s: the refused default is written:\n%s", name, r.Notation)
			}
			if c.written != "" && strings.Contains(notes, "are not checked") != strings.Contains(c.refused, "are not checked") {
				t.Errorf("%s: unexpected note on units not checked:\n%s", name, notes)
			}
			wantClean(t, "derived.sysml", r)
		}
	}
}

// A product, a quotient or a whole power that comes to another dimension than
// what it is bound to or set beside is not written: v2 would reject it.
func TestProductOfAnotherDimensionThanItsTargetIsRefused(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "_t_kg", body: "m * n", refused: "the value comes to kg·kg, which is not the ISQBase::MassValue in SI::kg wanted"},
		{typ: "_t_kg", body: "m * engine.mass", refused: "the value comes to kg·kg, which is not the ISQBase::MassValue in SI::kg wanted"},
		{typ: "_t_kg", body: "2 / m", refused: "the value comes to 1/kg, which is not"},
		{typ: "_t_kg", body: "m ** 2", refused: "the value comes to kg^2, which is not"},
		{typ: "_t_kg", body: "m ** -1", refused: "the value comes to kg^-1, which is not"},
		{typ: "_t_kg", body: "m ** +2", refused: "the value comes to kg^2, which is not"},
		{typ: "_t_kg", body: "an * an", refused: "the value comes to rad·rad, which is not"},
		{typ: "_t_rad", body: "l * l", refused: "the value comes to m·m, which is not"},
		{typ: "_t_kg", body: "-(m * n)", refused: "the value comes to kg·kg, which is not"},
		{typ: "_t_kg", body: "m * l", refused: "the value comes to kg·m, which is not"},
		{typ: "_t_nw", body: "m * l", refused: "the value comes to kg·m, which is not the ISQMechanics::ForceValue in SI::N wanted"},
		{typ: "_t_m2", body: "l * m", refused: "the value comes to m·kg, which is not"},
		{typ: "Real", body: "m * n", refused: "the value comes to kg·kg, which is not the number in no unit wanted"},
		{typ: "Real", body: "l / m", refused: "the value comes to m/kg, which is not the number in no unit wanted"},
		{typ: "_t_fur", body: "m * n", refused: "the value comes to kg·kg, which is not the number in no unit wanted"},
		{typ: "_t_kg", body: "m * n + m", refused: "a value that comes to kg·kg stands beside ISQBase::MassValue in SI::kg"},
		{typ: "body", body: "m += m * n", refused: "kg·kg"},
		{typ: "body", body: "m -= m * n", refused: "kg·kg"},
		{typ: "body", body: "m *= n", refused: "ISQBase::MassValue in SI::kg"},
		{typ: "body", body: "k = m * n", refused: "kg·kg"},
		{typ: "body", body: "m = m ** 2", refused: "kg^2"},
		{body: "m * n &gt; m", refused: "a value that comes to kg·kg stands beside ISQBase::MassValue in SI::kg"},
		{body: "m * n == l * l", refused: "a value that comes to kg·kg stands beside a value that comes to m·m"},
		{body: "m * l &gt; ar", refused: "a value that comes to kg·m stands beside ISQSpaceTime::AreaValue"},
		{body: "m * n &gt; 5", refused: "a number in no unit stands beside a value that comes to kg·kg"},
	})
}

// One that comes to the dimension of its target in another scale is not
// written either: v2 converts between the units, where v1 hands over the number.
func TestProductInAnotherScaleThanItsTargetIsRefused(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "_t_kg", body: "m * n / g", refused: "the value comes to kg·kg/g, which v2 converts to the ISQBase::MassValue in SI::kg wanted and v1 hands over as it is"},
		{typ: "_t_nw", body: "g * acc", refused: "which v2 converts to the ISQMechanics::ForceValue in SI::N wanted"},
		{typ: "Real", body: "g / m", refused: "the value comes to g/kg, which v2 converts to the number in no unit wanted"},
		{body: "m * n / n + g &gt; 0", refused: "which v2 converts to one unit and v1 reads as they are"},
		{body: "g * acc &gt; f", refused: "which v2 converts to one unit and v1 reads as they are"},
	})
}

// One that comes to the unit of its target is written as it reads, and one
// whose units cancel is the plain number v2 evaluates it to.
func TestProductThatComesToTheUnitOfItsTargetIsWritten(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "_t_kg", body: "m * n / n", written: "default = m * n / n;"},
		{typ: "_t_kg", body: "m / n * n", written: "default = m / n * n;"},
		{typ: "_t_kg", body: "m ** 2 / n", written: "default = m ** 2 / n;"},
		{typ: "_t_kg", body: "tt * m / tt", written: "default = tt * m / tt;"},
		{typ: "_t_kg", body: "m * n / n + m", written: "default = m * n / n + m;"},
		{typ: "_t_kg", body: "engine.thrust / acc", written: "default = engine.thrust / acc;"},
		{typ: "_t_kg", body: "m * engine.mass / engine.mass", written: "default = m * engine.mass / engine.mass;"},
		{typ: "_t_kg", body: "f / acc", written: "default = f / acc;"},
		{typ: "_t_nw", body: "m * acc", written: "default = m * acc;"},
		{typ: "_t_kg", body: "m * an", written: "default = m * an;"},
		{typ: "_t_rad", body: "l / l", written: "default = (l / l) [SI::rad];"},
		{typ: "_t_nw", body: "2 * m * acc", written: "default = 2 * m * acc;"},
		{typ: "_t_nw", body: "m * l / (tt * tt)", written: "default = m * l / (tt * tt);"},
		{typ: "_t_nw", body: "m * l / tt ** 2", written: "default = m * l / tt ** 2;"},
		{typ: "_t_nw", body: "m * l * tt ** -2", written: "default = m * l * tt ** -2;"},
		{typ: "_t_nw", body: "m * acc + f", written: "default = m * acc + f;"},
		{typ: "_t_m2", body: "l * l", written: "default = l * l;"},
		{typ: "_t_m2", body: "l ** 2", written: "default = l ** 2;"},
		{typ: "_t_m2", body: "l * l + ar", written: "default = l * l + ar;"},
		{typ: "Real", body: "m / n", written: "default = m / n;"},
		{typ: "Real", body: "m / n + 1", written: "default = m / n + 1;"},
		{typ: "Real", body: "(m / n) ** 2", written: "default = (m / n) ** 2;"},
		{typ: "Real", body: "m ** 2 / (n * n)", written: "default = m ** 2 / (n * n);"},
		{typ: "_t_kg", body: "m / n", written: "default = (m / n) [SI::kg];"},
		{typ: "_t_kg", body: "m ** 0", written: "default = (m ** 0) [SI::kg];"},
		{typ: "_t_kg", body: "m / n + m", written: "default = (m / n) [SI::kg] + m;"},
		{typ: "body", body: "m /= n", written: "assign context.m := (context.m / context.n) [SI::kg];",
			sysml: "assign context.m := (context.m / (context.n)) [SI::kg];"},
		{typ: "body", body: "u *= m", written: "assign context.u := context.u * context.m;", sysml: "assign context.u := context.u * (context.m);"},
		{body: "m * n == n * m", written: "context.m * context.n == context.n * context.m"},
		{body: "m * acc &gt; f", written: "context.m * context.acc > context.f"},
		{body: "m / n &gt; 1", written: "context.m / context.n > 1"},
		{body: "m / n + 1 &gt; 0", written: "context.m / context.n + 1 > 0"},
	})
}

// What a function, a remainder, a power by no whole number literal or a unit of
// dimension one makes of quantities is written as it reads, and the report says its units are not checked.
func TestUnitsTheMigratorCannotDecideAreNoted(t *testing.T) {
	const note = "are not checked: the migrator does not know the unit a function, a remainder, a power of quantities or a product of quantities of dimension one comes to"
	runDerivedCases(t, []derivedCase{
		{typ: "_t_kg", body: "m ** k", written: "default = m ** k;", refused: note},
		{typ: "_t_kg", body: "(m * n) ** 0.5", written: "default = (m * n) ** 0.5;", refused: note},
		{typ: "_t_kg", body: "m % n", written: "default = m % n;", refused: note},
		{typ: "_t_kg", body: "NumericalFunctions::max(m, n)", written: "default = NumericalFunctions::max(m, n);", refused: note},
		{typ: "_t_kg", body: "(m * n, n)#(1)", written: "default = (m * n, n)#(1);", refused: note},
		// A unit of dimension one stays named in what v2 makes of it.
		{typ: "_t_rad", body: "an * an", written: "default = an * an;", refused: note},
		{typ: "_t_rad", body: "an * an / an", written: "default = an * an / an;", refused: note},
		{typ: "body", body: "m = Math.sqrt(m * n)", written: "RealFunctions::sqrt(context.m * context.n)", refused: note},
	})
}

// A feature whose type does not say what it holds, and a number the body
// itself states in a unit, are left as written and draw no note.
func TestProductOfAnUntypedFeatureOrAStatedNumberIsLeftAsWritten(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "_t_kg", body: "m * u", written: "default = m * u;"},
		{typ: "Real", body: "u * m", written: "default = u * m;"},
		{typ: "_t_kg", body: "5 [SI::kg] * 2", written: "default = 5 [SI::kg] * 2;"},
		{typ: "_t_kg", body: "1 [SI::kg] + g", written: "default = 1 [SI::kg] + g;"},
		{typ: "_t_kg", body: "g * 2 + 1 [SI::kg]", written: "default = g * 2 + 1 [SI::kg];"},
		{typ: "_t_kg", body: "m * n / (1 [SI::kg])", written: "default = m * n / (1 [SI::kg]);"},
		{typ: "_t_kg", body: "m * 2", written: "default = m * 2;"},
		{typ: "_t_kg", body: "(m + n) / 2", written: "default = (m + n) / 2;"},
	})
}

// A UML Expression tree is read as the body spelling the same expression is.
func TestExpressionTreeProductIsReadAsABodyIs(t *testing.T) {
	tree := func(symbol, left, right string) string {
		return `
      <ownedAttribute xmi:type="uml:Property" xmi:id="_w" name="w" type="_t_kg">
        <defaultValue xmi:type="uml:Expression" xmi:id="_w_d" symbol="` + symbol + `">
          <operand xmi:type="uml:Expression" xmi:id="_w_l" symbol="` + left + `"/>
          <operand xmi:type="uml:Expression" xmi:id="_w_r" symbol="` + right + `"/>
        </defaultValue>
      </ownedAttribute>`
	}
	r := roverWithDerivedUnits(t, tree("*", "m", "n"))
	wantNoLine(t, r.Notation, "attribute w : Mass default = m * n;")
	wantNote(t, r, "_w", migrate.Approximated, "the value comes to kg·kg, which is not the ISQBase::MassValue in SI::kg wanted")
	wantClean(t, "tree.sysml", r)

	r = roverWithDerivedUnits(t, tree("/", "f", "acc"))
	wantLine(t, r.Notation, "attribute w : Mass default = f / acc;")
	wantClean(t, "tree.sysml", r)
}

// A unit of dimension one cancels against itself like any other, so the quotient
// is a plain number; one at another scale beside it is refused like any other.
func TestUnitOfDimensionOneCancelsAgainstItself(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "Real", body: "an / an", written: "default = an / an;"},
		{typ: "", body: "an / an &gt; 1", written: "context.an / context.an > 1"},
		{typ: "", body: "g / m &gt; an", refused: "which v2 converts to one unit and v1 reads as they are"},
	})
}

// A sum the body states in a unit is left to v2 within its dimension, and is
// refused where it is bound to a quantity of another.
func TestAuthoredSumOfAnotherDimensionThanItsTargetIsRefused(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "_t_met", body: "1 [SI::kg] + g", refused: "which is not the ISQBase::LengthValue in SI::m wanted"},
		{typ: "_t_met", body: "g + 1 [SI::kg]", refused: "which is not the ISQBase::LengthValue in SI::m wanted"},
		{typ: "_t_gr", body: "1 [SI::kg] + m", written: "default = 1 [SI::kg] + m;"},
		{typ: "_t_kg", body: "1 [SI::kg] + g", written: "default = 1 [SI::kg] + g;"},
		{typ: "_t_met", body: "1 [SI::kg] + 1 [SI::g]", refused: "which is not the ISQBase::LengthValue in SI::m wanted"},
		{typ: "_t_kg", body: "1 [SI::kg] + 1 [SI::g]", written: "default = 1 [SI::kg] + 1 [SI::g];"},
		{typ: "_t_kg", body: "m * 1 [SI::kg]", refused: "the value comes to kg·kg"},
		{typ: "_t_met", body: "2 * 1 [SI::kg]", refused: "which is not the ISQBase::LengthValue in SI::m wanted"},
		{typ: "_t_kg", body: "2 * 1 [SI::kg]", written: "default = 2 * 1 [SI::kg];"},
		{typ: "_t_kg", body: "5 [SI::m]", refused: "which is not the ISQBase::MassValue in SI::kg wanted"},
		{typ: "", body: "1 [SI::kg] + l &gt; m", refused: "which v1 reads as two plain numbers and v2 does not"},
	})
}

// A unit the body states by its name, a quotient of stated units at two scales, a plain
// number beside a stated unit of dimension one and branches in two such units are read as v2 reads them.
func TestStatedUnitIsReadAsV2ReadsIt(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "_t_met", body: "5 [SI::kilogram]", refused: "which is not the ISQBase::LengthValue in SI::m wanted"},
		{typ: "_t_kg", body: "5 [SI::kilogram]", written: "default = 5 [SI::kilogram];"},
		{typ: "_t_kg", body: "1 [SI::kg] / 1 [SI::g]", written: "default = (1 [SI::kg] / 1 [SI::g]) [SI::kg];"},
		{typ: "Real", body: "1 [SI::kg] / 1 [SI::g]", written: "default = 1 [SI::kg] / 1 [SI::g];"},
		{typ: "_t_rad", body: "1 [SI::rad] + m / n", written: "default = 1 [SI::rad] + m / n;"},
		{typ: "_t_rad", body: "1 [SI::radian] / 1 [SI::rad] + an", written: "default = (1 [SI::radian] / 1 [SI::rad]) [SI::rad] + an;"},
		{typ: "_t_kg", body: "1 [SI::kg] + m / n", refused: "a number in no unit stands beside a quantity the expression states in a unit"},
		{typ: "_t_rad", body: "(if k &gt; 1 ? 1 [SI::rad] else 1 [SI::rad] * 1 [SI::rad]) / an", refused: "one branch of the value is a number in no unit, which is not the ISQSpaceTime::AngularMeasureValue in SI::rad wanted"},
		{typ: "_t_rad", body: "(if k &gt; 1 ? an else an * an) / an", refused: "one branch of the value is a number in no unit, which is not the ISQSpaceTime::AngularMeasureValue in SI::rad wanted"},
		{typ: "_t_rad", body: "(if k &gt; 1 ? m / n else 1 [SI::rad]) / an", refused: "one branch of the value is a number in no unit, which is not the ISQSpaceTime::AngularMeasureValue in SI::rad wanted"},
		{typ: "_t_kg", body: "(if k &gt; 1 ? m / n else 1 [SI::rad]) / an", refused: "which is not the ISQBase::MassValue in SI::kg wanted"},
		{typ: "Real", body: "(if k &gt; 1 ? 2 else m / n) / an", refused: "which v2 keeps a quantity and is not the number in no unit wanted"},
		{typ: "_t_rad", body: "(if k &gt; 1 ? 1 [SI::rad] else 1 [SI::rad] * 1 [SI::rad]) / 1 [SI::rad]",
			refused: "one branch of the value is a number in no unit, which is not the ISQSpaceTime::AngularMeasureValue in SI::rad wanted"},
		{typ: "Real", body: "an / so", written: "default = an / so;"},
		{typ: "Real", body: "an * an / so", written: "default = an * an / so;"},
		{typ: "_t_rad", body: "an / so * an", written: "default = an / so * an;"},
		{typ: "Real", body: "an * an", refused: "which v2 keeps a quantity and is not the number in no unit wanted"},
		{typ: "Real", body: "2 / an", refused: "which v2 keeps a quantity and is not the number in no unit wanted"},
		{typ: "_t_rad", body: "if k &gt; 1 ? 1 [SI::rad] else 2", refused: "one branch of the value is a number in no unit"},
		{typ: "_t_rad", body: "2 + an", written: "default = 2 [SI::rad] + an;"},
		{typ: "_t_rad", body: "an + 2", written: "default = an + 2 [SI::rad];"},
	})
}

// A compound quotient of a feature whose name needs quoting reads it quoted.
func TestCompoundQuotientQuotesTheFeatureItReads(t *testing.T) {
	r := roverWithDerivedUnits(t, `
      <ownedAttribute xmi:type="uml:Property" xmi:id="_dm_prop" name="dry mass" type="_t_kg"/>`+
		opaqueBehavior("_w", "w", "SysML", "dry mass /= n"))
	wantClean(t, "quoted.sysml", r)
	if want := "assign context.'dry mass' := (context.'dry mass' / (context.n)) [SI::kg];"; !strings.Contains(string(r.Notation), want) {
		t.Errorf("notation lacks %q:\n%s", want, r.Notation)
	}
}

// Each branch of a conditional is read on its own: no value is no number to
// state in a unit, a branch of no stated type does not hide one of another
// dimension, and one bare number is not both a degree and a number in no unit.
func TestBranchesOfAConditionalAreEachReadOnTheirOwn(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "_t_kg", body: "if k > 1 ? m else null", written: "default = if k > 1 ? m else null;"},
		{typ: "_t_kg", body: "if k > 1 ? null else m", written: "default = if k > 1 ? null else m;"},
		{typ: "_t_kg", body: "if k > 1 ? 1 [SI::kg] else null", written: "default = if k > 1 ? 1 [SI::kg] else null;"},
		{typ: "_t_kg", body: "if k > 1 ? null else null", written: "default = if k > 1 ? null else null;"},
		{typ: "_t_kg", body: "if k > 1 ? 2 else null", written: "default = if k > 1 ? 2 [SI::kg] else null;"},
		{typ: "_t_kg", body: "if k > 1 ? null else m / n", written: "default = if k > 1 ? null else (m / n) [SI::kg];"},
		{typ: "_t_kg", body: "(if k > 1 ? m else null) + m", refused: "may be no value, which v2 has no arithmetic and no order for"},
		{typ: "Real", body: "(if k > 1 ? null else m / n) + 1", refused: "may be no value, which v2 has no arithmetic and no order for"},
		{typ: "", body: "(if k > 1 ? null else m / n) > 1", refused: "may be no value, which v2 has no arithmetic and no order for"},
		{typ: "_t_kg", body: "if k > 1 ? u else m", written: "default = if k > 1 ? u else m;"},
		{typ: "_t_kg", body: "if k > 1 ? u else l",
			refused: "ISQBase::LengthValue in SI::m is not the ISQBase::MassValue in SI::kg wanted"},
		{typ: "_t_kg", body: "if k > 1 ? l else u",
			refused: "ISQBase::LengthValue in SI::m is not the ISQBase::MassValue in SI::kg wanted"},
		{typ: "_t_kg", body: "(if k > 1 ? u else m) + n", written: "default = (if k > 1 ? u else m) + n;"},
		{typ: "_t_kg", body: "(if k > 1 ? u else l) + m", refused: "stands beside"},
		{typ: "_t_kg", body: "(if k > 1 ? u ** 2 else m) + 1", refused: "on one branch and a value of no stated type on another, so no one unit states it"},
		{typ: "", body: "(if k > 1 ? l else u ** 2) > 1",
			refused: "a number in no unit stands beside ISQBase::LengthValue in SI::m on one branch and a value of no stated type on another, so no one unit states it"},
		{typ: "_t_kg", body: "if k > 1 ? u else 2", refused: "one branch of the value is a number in no unit"},
		{typ: "_t_kg", body: "(if k > 1 ? u else l) * n", refused: "is not the ISQBase::MassValue in SI::kg wanted"},
		{typ: "", body: "(if k > 1 ? u else an) > 1", written: "(if context.k > 1 ? context.u else context.an) > 1"},
		{typ: "", body: "(if k > 1 ? ad else m / n) > 1",
			refused: "a number in no unit stands beside a value whose branches come to different units, so no one unit states it"},
		{typ: "", body: "(if k > 1 ? an else m / n) > 1",
			written: "(if context.k > 1 ? context.an else context.m / context.n) > 1"},
		{typ: "", body: "(if k > 1 ? ad else ad) > 1",
			written: "(if context.k > 1 ? context.ad else context.ad) > 1 [SI::'°']"},
	})
}

// A power of a feature whose type does not say what it holds is left as
// written, as its product is: stated in a unit it would fail where it holds a quantity.
func TestPowerOfAnUntypedFeatureIsLeftAsWritten(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "_t_m2", body: "u ** 2", written: "default = u ** 2;"},
		{typ: "_t_m2", body: "u * u", written: "default = u * u;"},
		{typ: "_t_kg", body: "u ** 2 + m", written: "default = u ** 2 + m;"},
		{typ: "_t_kg", body: "if k > 1 ? u ** 2 else m", written: "default = if k > 1 ? u ** 2 else m;"},
	})
}

func TestKnownBranchesBesideAnUntypedOneAreReadAsTheRunTakesThem(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		// The sum states its unit, so v2 converts the gram branch into it.
		{typ: "_t_kg", body: "1 [SI::kg] + (if k > 1 ? u else g)",
			written: "default = 1 [SI::kg] + (if k > 1 ? u else g);"},
		{typ: "_t_kg", body: "m + (if k > 1 ? u else g)",
			refused: "ISQBase::MassValue in SI::kg stands beside ISQBase::MassValue in SI::g"},
		// A plain number plus a quantity stated in radians is what its left side is.
		{typ: "Real", body: "(if k > 1 ? u else 2) + 1 [SI::rad]",
			written: "default = (if k > 1 ? u else 2) + 1 [SI::rad];"},
		{typ: "Real", body: "1 [SI::rad] + (if k > 1 ? u else 2)",
			refused: "which v2 keeps a quantity and is not the number in no unit wanted"},
	})
}

func TestZeroInNoUnitIsOrderedBesideAnyBranch(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "", body: "(if k > 1 ? ad else m / n) > 0",
			written: "(if context.k > 1 ? context.ad else context.m / context.n) > 0"},
		{typ: "", body: "(if k > 1 ? u else m) > 0",
			written: "(if context.k > 1 ? context.u else context.m) > 0"},
		{typ: "", body: "(if k > 1 ? m else l) >= 0",
			written: "(if context.k > 1 ? context.m else context.l) >= 0"},
		{typ: "", body: "(if k > 1 ? u else m) > 1",
			refused: "on one branch and a value of no stated type on another, so no one unit states it"},
		{typ: "", body: "m > 0",
			written: "context.m > 0 [SI::kg]"},
		{typ: "", body: "(if k > 1 ? m else l) > -0",
			written: "(if context.k > 1 ? context.m else context.l) > -0"},
		{typ: "", body: "(if k > 1 ? m else l) > +0",
			written: "(if context.k > 1 ? context.m else context.l) > +0"},
		{typ: "", body: "(if k > 1 ? m else l) > -1",
			refused: "a number in no unit stands beside a value whose branches come to different units"},
	})
}

// The run takes one side of `??` as it is, so a fallback stating its unit converts nothing of the other side.
func TestSidesOfAFallbackAreEachReadOnTheirOwn(t *testing.T) {
	const scale = "ISQBase::MassValue in SI::g stands beside ISQBase::MassValue in SI::kg"
	runDerivedCases(t, []derivedCase{
		{typ: "", body: "((if k > 1 ? u else g) ?? 1 [SI::kg]) > m", refused: scale},
		{typ: "", body: "(g ?? 1 [SI::kg]) > m", refused: scale},
		{typ: "_t_kg", body: "g ?? 1 [SI::kg]",
			refused: "ISQBase::MassValue in SI::g is not the ISQBase::MassValue in SI::kg wanted"},
		{typ: "", body: "(m ?? 1 [SI::kg]) > m",
			written: "(context.m ?? 1 [SI::kg]) > context.m"},
		// A sum beside a number that states its unit is v2's to convert, whichever side the run takes.
		{typ: "_t_kg", body: "1 [SI::kg] + (m ?? g)", written: "1 [SI::kg] + (m ?? g)"},
		{typ: "_t_kg", body: "m + (m ?? g)", refused: "ISQBase::MassValue in SI::kg stands beside ISQBase::MassValue in SI::g"},
	})
}

// A plain number bound to a quantity is stated in its unit where it stands, on each side of a value that may be none.
func TestUnitOfANumberThatMayBeNoneIsStatedOnTheNumberAlone(t *testing.T) {
	runDerivedCases(t, []derivedCase{
		{typ: "_t_kg", body: "(if k > 1 ? 2 else null) ?? null", written: "(if k > 1 ? 2 [SI::kg] else null) ?? null"},
		{typ: "_t_kg", body: "(if k > 1 ? 2 else null) ?? (if k > 2 ? 3 else null)",
			written: "(if k > 1 ? 2 [SI::kg] else null) ?? (if k > 2 ? 3 [SI::kg] else null)"},
		{typ: "_t_kg", body: "if k > 1 ? (if k > 2 ? 2 else null) else 3",
			written: "if k > 1 ? (if k > 2 ? 2 [SI::kg] else null) else 3 [SI::kg]"},
		{typ: "_t_kg", body: "(if k > 1 ? 2 else null) ?? 3", written: "((if k > 1 ? 2 else null) ?? 3) [SI::kg]"},
		{typ: "_t_kg", body: "null ?? null", written: "= null ?? null;"},
		{typ: "_t_kg", body: "null", written: "= null;"},
	})
}

// No value reaches arithmetic and ordering through a nested conditional and a fallback that may itself be none.
func TestValueThatMayBeNoneThroughAFallbackOrANestedConditionalIsRefused(t *testing.T) {
	const none = "may be no value, which v2 has no arithmetic and no order for"
	runDerivedCases(t, []derivedCase{
		{typ: "", body: "((if k > 1 ? m else null) ?? (if k > 2 ? m else null)) > 0", refused: none},
		{typ: "", body: "(if k > 1 ? (if k > 2 ? m else null) else m) > m", refused: none},
		{typ: "_t_kg", body: "(if k > 1 ? (if k > 2 ? m else null) else m) + m", refused: none},
		{typ: "_t_kg", body: "(if k > 1 ? (if k > 2 ? m else null) else m) * m", refused: none},
		{typ: "_t_kg", body: "m * (if k > 1 ? (if k > 2 ? m else null) else m)", refused: none},
		{typ: "_t_kg", body: "((if k > 1 ? m else null) ?? null) + 1 [SI::kg]", refused: none},
		{typ: "", body: "(null ?? null) > 0", refused: none},
		{typ: "_t_kg", body: "(null ?? null) * m", refused: none},
		{typ: "_t_kg", body: "1 [SI::kg] + (if k > 1 ? (if k > 2 ? m else null) else m)", refused: none},
		// The conditions are not compared: sides that are none in turn are refused as two that may both be.
		{typ: "", body: "((if k > 1 ? m else null) ?? (if k > 1 ? null else m)) > m", refused: none},
		{typ: "", body: "((if k > 1 ? m else null) ?? (if 1 >= k ? m else null)) > m", refused: none},
		{typ: "", body: "((if k > 1 ? m else null) ?? m) > m",
			written: "((if context.k > 1 ? context.m else null) ?? context.m) > context.m"},
	})
}

// A product or a sum of conditionals multiplies the branches to follow, which are kept to a
// bound: past it the expression is not written beside or into a measured value.
func TestBranchesOfChainedConditionalsAreBounded(t *testing.T) {
	chain := func(factor, op string, n int) string {
		return strings.Repeat(factor+op, n-1) + factor
	}
	const beyond = "its conditionals come to more than sixteen different units, which are not each checked"
	start := time.Now()
	runDerivedCases(t, []derivedCase{
		{typ: "", body: chain("(if k > 1 ? (if k > 2 ? m else l) else u)", " * ", 40) + " > 1", refused: beyond},
		{typ: "", body: chain("(if k > 1 ? u else (if k > 2 ? m else l))", " * ", 40) + " > 1", refused: beyond},
		{typ: "_t_kg", body: chain("(if k > 1 ? u else (if k > 2 ? m else l))", " * ", 40), refused: beyond},
		{typ: "", body: chain("(if k > 2 ? m else l)", " * ", 40) + " > 1", refused: beyond},
		{typ: "_t_kg", body: chain("(if k > 1 ? u else (if k > 2 ? 1 [SI::kg] else g))", " + ", 40),
			refused: "ISQBase::MassValue in SI::g is not the ISQBase::MassValue in SI::kg wanted"},
		{typ: "_t_kg", body: chain("(if k > 1 ? u else (if k > 2 ? 1 [SI::kg] else m))", " + ", 40),
			written: "else m));"},
		{typ: "", body: chain("(if k > 1 ? u else m)", " * ", 3) + " > 1 [SI::kg]",
			refused: "kg"},
	})
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("chains of 40 conditionals took %v", took)
	}
}
