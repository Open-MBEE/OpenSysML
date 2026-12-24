package migrate_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// unitDocument is one value type measured in a v1 unit of the given name and
// symbol, with a property holding 2.0 of it.
func unitDocument(t *testing.T, name, symbol, slots string) *migrate.Result {
	t.Helper()
	symbolTag := ""
	if symbol != "" {
		symbolTag = ` symbol="` + symbol + `"`
	}
	return migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_u" name="`+name+`">`+slots+`</packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_q" name="Q"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p" name="p" type="_q">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_pv" value="2.0"/>
      </ownedAttribute>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_u"`+symbolTag+`/>
  <sysml:ValueType xmi:id="_sq" base_DataType="_q" unit="_u"/>
  <sysml:Block xmi:id="_sb" base_Class="_b"/>`)
}

// A v1 unit is a library unit only when its symbol and its name are that one
// unit's: a symbol two units share, or a name short of its qualifier, is refused.
func TestUnitIsALibraryUnitOnlyWhenSymbolAndNameAgree(t *testing.T) {
	for _, tc := range []struct{ name, symbol, why string }{
		{"imperial gallon", "gal", "is USCustomaryUnits::gallon (US) by its symbol gal, but its name is not that unit's name 'gallon (US)'"},
		{"pint", "pt", "is USCustomaryUnits::point (computer) (1/72 in) by its symbol pt, but its name is not that unit's name"},
		{"fluid ounce", "oz", "is USCustomaryUnits::ounce (avoirdupois) by its symbol oz, but its name is not that unit's name"},
		{"troy ounce", "oz", "by its symbol oz, but its name is not that unit's name"},
		{"nautical mile", "mi", "is USCustomaryUnits::mile by its symbol mi, but its name is not that unit's name mile"},
		{"troy pound", "lb", "by its symbol lb, but its name is not that unit's name 'pound (avoirdupois)'"},
		{"month", "m", "is SI::metre by its symbol m, but its name is not that unit's name metre"},
		{"degree Celsius", "°C", "by its symbol °C, but its name is not that unit's name 'degree celsius (temperature difference)'"},
		{"degree Fahrenheit", "°F", "by its symbol °F, but its name is not that unit's name 'degree Fahrenheit (temperature difference)'"},
		{"kilogram", "mykg", "its symbol mykg names no one unit of the SI or USCustomaryUnits library"},
		{"gallon", "gal", "its name is not that unit's name 'gallon (US)'"},
		{"ounce", "oz", "its name is not that unit's name 'ounce (avoirdupois)'"},
		{"degree celsius", "°C", "its name is not that unit's name"},
		{"pound per square inch", "psi", "its symbol psi names no one unit"},
		{"minute", "'", "its symbol ' names no one unit"},
		{"second", "\"", "its symbol \" names no one unit"},
		{"metre", "s", "is SI::second by its symbol s, but SI::metre by its name"},
		{"point", "pt", "its name is not that unit's name"},
		{"horsepower", "hp", "its name is not that unit's name 'horsepower (550 ft*lbf/s)'"},
		{"pound", "lb", "its name is not that unit's name 'pound (avoirdupois)'"},
		{"horsepower", "", "its name horsepower names no one unit"},
		// Known limits: a name or symbol the library spells otherwise is refused, and named.
		{"square metre", "m²", "is SI::metre squared by its symbol m², but its name is not that unit's name 'metre squared'"},
		{"cubic metre", "m³", "is SI::metre cubed by its symbol m³, but its name is not that unit's name 'metre cubed'"},
		{"newton metre", "N·m", "its symbol N·m names no one unit"},
		{"tonne", "t", "its symbol t names no one unit"},
		{"degree", "deg", "its symbol deg names no one unit"},
		{"liter", "m", "is SI::metre by its symbol m, but its name is not that unit's name metre"},
	} {
		t.Run(tc.name+" "+tc.symbol, func(t *testing.T) {
			r := unitDocument(t, tc.name, strings.ReplaceAll(tc.symbol, `"`, "&quot;"), "")
			wantLine(t, r.Notation, "attribute p : Q default = 2.0;")
			wantLine(t, r.Notation, "attribute def Q :> ScalarValues::Real {")
			wantNote(t, r, "_q", migrate.Approximated, tc.why)
			wantUnitTarget(t, r, "_u", migrate.Unmapped, "")
			wantClean(t, "unit.sysml", r)
		})
	}
	for _, tc := range []struct{ name, symbol, ref string }{
		{"kilogram", "kg", "SI::kg"},
		{"Kilogram", "kg", "SI::kg"},
		{"kg", "kg", "SI::kg"},
		{"", "kg", "SI::kg"},
		{"kilogram", "", "SI::kg"},
		{"pound (avoirdupois)", "lb", "USCustomaryUnits::lb"},
		{"gallon (US)", "gal", "USCustomaryUnits::gal"},
		// The US spelling of a unit's name is that unit's name.
		{"meter", "m", "SI::m"},
		{"liter", "L", "SI::L"},
		{"kilometer", "km", "SI::km"},
		{"millimeter", "mm", "SI::mm"},
		{"centimeter", "cm", "SI::cm"},
		{"kilometer per hour", "km/h", "SI::'km/h'"},
		{"meter per second", "m/s", "SI::'m/s'"},
		{"Meter", "m", "SI::m"},
		// So it is with no symbol to find the unit by.
		{"meter", "", "SI::m"},
		{"liter", "", "SI::L"},
		{"kilometer", "", "SI::km"},
		{"millimeter", "", "SI::mm"},
		{"centimeter", "", "SI::cm"},
		{"kilometer per hour", "", "SI::'km/h'"},
		{"meter per second", "", "SI::'m/s'"},
		{"Kilometer", "", "SI::km"},
	} {
		t.Run("agreeing "+tc.name+" "+tc.symbol, func(t *testing.T) {
			r := unitDocument(t, tc.name, tc.symbol, "")
			wantLine(t, r.Notation, "attribute p : Q default = 2.0 ["+tc.ref+"];")
			wantUnitTarget(t, r, "_u", migrate.Mapped, tc.ref)
			wantClean(t, "unit.sysml", r)
		})
	}
}

// A unit stating a conversion of its own is not taken for the library unit of
// its name, whose conversion nothing compares it with.
func TestUnitWithAConversionOfItsOwnIsNotALibraryUnit(t *testing.T) {
	r := unitDocument(t, "kilogram", "kg", `
      <slot xmi:type="uml:Slot" xmi:id="_fs" definingFeature="_factor">
        <value xmi:type="uml:LiteralReal" xmi:id="_fv" value="1000.0"/>
      </slot>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_cbu" name="ConversionBasedUnit">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_factor" name="factor"/>`)
	wantLine(t, r.Notation, "attribute p : Q default = 2.0;")
	wantNote(t, r, "_q", migrate.Approximated, "the unit 'kilogram' states a factor of its own, which SI::kilogram is not known to share")
	wantUnitTarget(t, r, "_u", migrate.Unmapped, "")
	wantClean(t, "factor.sysml", r)
}

// A property that redefines or subsets a quantity without a type of its own
// holds that quantity, so its default and its slot values are stated in the unit.
func TestUntypedRedefinitionAndSubsettingKeepTheUnit(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_ma" name="mass" type="_mass"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_pm" name="payloadMass" subsettedProperty="_ma">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_pmv" value="500.0"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_fm" name="fuelMass" subsettedProperty="_pm">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_fmv" value="40.0"/>
      </ownedAttribute>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_c" name="Heavy">
      <generalization xmi:type="uml:Generalization" xmi:id="_g" general="_b"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_m2" name="mass" redefinedProperty="_ma">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_m2v" value="2500.0"/>
      </ownedAttribute>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_d" name="Heavier">
      <generalization xmi:type="uml:Generalization" xmi:id="_g2" general="_c"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_m3" name="mass" redefinedProperty="_m2">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_m3v" value="9000.0"/>
      </ownedAttribute>
    </packagedElement>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_r" name="rover" classifier="_d">
      <slot xmi:type="uml:Slot" xmi:id="_s1" definingFeature="_m3">
        <value xmi:type="uml:LiteralReal" xmi:id="_s1v" value="3000.0"/>
      </slot>
      <slot xmi:type="uml:Slot" xmi:id="_s2" definingFeature="_fm">
        <value xmi:type="uml:LiteralReal" xmi:id="_s2v" value="35.0"/>
      </slot>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:ValueType xmi:id="_s1t" base_DataType="_mass" unit="_kg"/>
  <sysml:Block xmi:id="_sb" base_Class="_b"/>
  <sysml:Block xmi:id="_sc" base_Class="_c"/>
  <sysml:Block xmi:id="_sd" base_Class="_d"/>`)
	wantLine(t, r.Notation, "attribute payloadMass :> mass default = 500.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute fuelMass :> payloadMass default = 40.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute mass :>> mass default = 2500.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute mass :>> mass default = 9000.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute :>> mass = 3000.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute :>> fuelMass = 35.0 [SI::kg];")
	wantClean(t, "inherited.sysml", r)
}

// A property subsetting quantities of different units takes the unit of neither, in
// whichever order they are written, and the report says so.
func TestUntypedSubsettingOfDifferentUnitsTakesNone(t *testing.T) {
	for _, subsetted := range []string{"_ma _mg", "_mg _ma"} {
		r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_g" name="gram"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_light" name="LightMass"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_ma" name="mass" type="_mass"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_mg" name="sampleMass" type="_light"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_pm" name="payloadMass" subsettedProperty="`+subsetted+`">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_pmv" value="500.0"/>
      </ownedAttribute>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:Unit xmi:id="_sg" base_InstanceSpecification="_g" symbol="g"/>
  <sysml:ValueType xmi:id="_s1t" base_DataType="_mass" unit="_kg"/>
  <sysml:ValueType xmi:id="_s2t" base_DataType="_light" unit="_g"/>
  <sysml:Block xmi:id="_sb" base_Class="_b"/>`)
		if strings.Contains(string(r.Notation), "500.0 [") {
			t.Errorf("subsetting %s: the default takes a unit:\n%s", subsetted, r.Notation)
		}
		wantNote(t, r, "_pm", migrate.Approximated,
			"what it redefines or subsets is of different types (LightMass, Mass)")
	}
}

// An untyped chain is read once per property, and one longer than the cap takes no unit.
func TestLongUntypedSubsettingChainIsReadOnceAndCapped(t *testing.T) {
	const links = 10000
	var props strings.Builder
	for i := 1; i <= links; i++ {
		fmt.Fprintf(&props, `
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p%d" name="p%d" subsettedProperty="_p%d">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_v%d" value="1.0"/>
      </ownedAttribute>`, i, i, i-1, i)
	}
	started := time.Now()
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p0" name="p0" type="_mass"/>`+props.String()+`
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:ValueType xmi:id="_s1t" base_DataType="_mass" unit="_kg"/>
  <sysml:Block xmi:id="_sb" base_Class="_b"/>`)
	// A walk per property of the whole chain takes minutes; one read of it, seconds.
	if took := time.Since(started); took > 45*time.Second {
		t.Errorf("the chain took %s", took)
	}
	wantLine(t, r.Notation, "attribute p1000 :> p999 default = 1.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute p1001 :> p1000 default = 1.0;")
	wantLine(t, r.Notation, fmt.Sprintf("attribute p%d :> p%d default = 1.0;", links, links-1))
	wantNote(t, r, "_p1001", migrate.Approximated,
		"more than 1000 redefinitions or subsettings lie between it and a typed feature, so its value is written as it stands, without a unit")
}

// A negated number is a number: every spelling of one an opaque default takes
// is stated in the unit, as is a behavior's result and its parameter's default.
func TestNegatedAndBehaviorNumbersTakeTheUnit(t *testing.T) {
	bodies := []string{"-3.0", "- 3.0", "(-3.0)", "-3", "( - 3 )", "+3.0", "1e-3", "(3.0)", "-(3.0)", "-1.5e2"}
	var props, params strings.Builder
	for i, body := range bodies {
		fmt.Fprintf(&props, `
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p%d" name="p%d" type="_mass">
        <defaultValue xmi:type="uml:OpaqueExpression" xmi:id="_pv%d"><body>%s</body></defaultValue>
      </ownedAttribute>`, i, i, i, body)
		fmt.Fprintf(&params, `
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_x%d" name="x%d" type="_mass" direction="in">
          <defaultValue xmi:type="uml:OpaqueExpression" xmi:id="_xv%d"><body>%s</body></defaultValue>
        </ownedParameter>`, i, i, i, body)
	}
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">`+props.String()+`
      <ownedBehavior xmi:type="uml:OpaqueBehavior" xmi:id="_ob" name="baseMass">
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_obr" name="res" type="_mass" direction="return"/>
        <body>42.0</body>
      </ownedBehavior>
      <ownedBehavior xmi:type="uml:OpaqueBehavior" xmi:id="_nb" name="deficit">
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_nbr" name="res" type="_mass" direction="return"/>
        <body>-42.0</body>
      </ownedBehavior>
      <ownedBehavior xmi:type="uml:OpaqueBehavior" xmi:id="_wb" name="weigh">`+params.String()+`
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_y" name="y" type="_mass" direction="in">
          <defaultValue xmi:type="uml:LiteralReal" xmi:id="_yv" value="10.0"/>
        </ownedParameter>
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_wbr" name="res" type="_mass" direction="return"/>
        <body>y</body>
      </ownedBehavior>
      <ownedOperation xmi:type="uml:Operation" xmi:id="_op" name="load">
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_opx" name="x" type="_mass" direction="in">
          <defaultValue xmi:type="uml:LiteralReal" xmi:id="_opv" value="10.0"/>
        </ownedParameter>
      </ownedOperation>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:ValueType xmi:id="_s1t" base_DataType="_mass" unit="_kg"/>
  <sysml:Block xmi:id="_sb" base_Class="_b"/>`)
	for i, want := range []string{"(-3.0)", "(-3.0)", "(-3.0)", "(-3)", "(-3)", "3.0", "0.001", "3.0", "(-3.0)", "(-150.0)"} {
		wantLine(t, r.Notation, fmt.Sprintf("attribute p%d : Mass default = %s [SI::kg];", i, want))
		wantLine(t, r.Notation, fmt.Sprintf("in x%d : Mass[1] default = %s [SI::kg];", i, want))
	}
	wantLine(t, r.Notation, "42.0 [SI::kg]")
	wantLine(t, r.Notation, "(-42.0) [SI::kg]")
	wantLine(t, r.Notation, "in y : Mass[1] default = 10.0 [SI::kg];")
	wantLine(t, r.Notation, "in x : Mass[1] default = 10.0 [SI::kg];")
	wantClean(t, "numbers.sysml", r)
}
