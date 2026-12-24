package migrate_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

const (
	realGeneral    = `<general href="http://www.omg.org/spec/SysML/20181001/SysML.xmi#SysML_dataType.Real"/>`
	integerGeneral = `<general href="http://www.omg.org/spec/SysML/20181001/SysML.xmi#SysML_dataType.Integer"/>`
)

// wantUnitTarget fails unless the one entry for id has the verdict and target.
func wantUnitTarget(t *testing.T, r *migrate.Result, id string, verdict migrate.Verdict, target string) {
	t.Helper()
	es := entriesFor(r, id)
	if len(es) != 1 || es[0].Verdict != verdict || es[0].Target != target {
		t.Errorf("entries for %s = %+v, want one %v entry with target %q", id, es, verdict, target)
	}
}

// A value type in a unit the SI library declares is the ISQ quantity value it
// measures, with literals in the unit; unit and quantity kind are the library's.
func TestValueTypeInAStandardUnitIsItsQuantityValue(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_qk" name="mass"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_plain" name="Plain"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_m_prop" name="m" type="_mass">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_mv" value="900.0"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_n_prop" name="n" type="_mass">
        <defaultValue xmi:type="uml:LiteralInteger" xmi:id="_nv" value="-3"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_o_prop" name="o" type="_mass">
        <defaultValue xmi:type="uml:OpaqueExpression" xmi:id="_ov"><body>12.5</body></defaultValue>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_q_prop" name="q" type="_mass">
        <defaultValue xmi:type="uml:LiteralString" xmi:id="_qv" value="12"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p_prop" name="p" type="_mass">
        <defaultValue xmi:type="uml:OpaqueExpression" xmi:id="_pv"><body>m + n</body></defaultValue>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_s_prop" name="s" type="_mass">
        <defaultValue xmi:type="uml:OpaqueExpression" xmi:id="_sv2"><body>m + 1</body></defaultValue>
      </ownedAttribute>
    </packagedElement>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_r" name="rover" classifier="_b">
      <slot xmi:type="uml:Slot" xmi:id="_slot" definingFeature="_m_prop">
        <value xmi:type="uml:LiteralReal" xmi:id="_sv" value="950.5"/>
      </slot>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_kg" symbol="kg" quantityKind="_qk"/>
  <sysml:QuantityKind xmi:id="_sq" base_InstanceSpecification="_qk"/>
  <sysml:ValueType xmi:id="_s1" base_DataType="_mass" unit="_kg" quantityKind="_qk"/>
  <sysml:ValueType xmi:id="_s2" base_DataType="_plain"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
	wantLine(t, r.Notation, "attribute def Mass :> ISQ::MassValue;")
	wantLine(t, r.Notation, "attribute def Plain;")
	wantLine(t, r.Notation, "attribute m : Mass default = 900.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute n : Mass default = (-3) [SI::kg];")
	wantLine(t, r.Notation, "attribute o : Mass default = 12.5 [SI::kg];")
	wantLine(t, r.Notation, "attribute p : Mass default = m + n;")
	wantLine(t, r.Notation, "attribute q : Mass default = 12.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute s : Mass default = m + 1;")
	wantNote(t, r, "_s_prop", migrate.Approximated, "the numbers in m + 1 are copied without a unit of ISQBase::MassValue")
	wantLine(t, r.Notation, "attribute :>> m = 950.5 [SI::kg];")
	wantNoLine(t, r.Notation, "not migrated")
	wantUnitTarget(t, r, "_mass", migrate.Mapped, "Model::Mass")
	wantUnitTarget(t, r, "_kg", migrate.Mapped, "SI::kg")
	wantUnitTarget(t, r, "_qk", migrate.Mapped, "ISQBase::mass")
	wantClean(t, "quantity.sysml", r)
}

// A unit is found by its name when it has no symbol, and a Real base is the
// number the quantity value already holds, so it is not written beside it.
func TestStandardUnitIsFoundByNameAndReplacesARealBase(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_n" name="newton"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_lb" name="pound (avoirdupois)"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_force" name="Thrust">
      <generalization xmi:type="uml:Generalization" xmi:id="_g">`+realGeneral+`</generalization>
    </packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_weight" name="Weight"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_t" name="thrust" type="_force">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_tv" value="4.5"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_w" name="weight" type="_weight">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_wv" value="2.0"/>
      </ownedAttribute>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_n"/>
  <sysml:Unit xmi:id="_sl" base_InstanceSpecification="_lb" symbol="lb"/>
  <sysml:ValueType xmi:id="_s1" base_DataType="_force" unit="_n"/>
  <sysml:ValueType xmi:id="_s2" base_DataType="_weight" unit="_lb"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
	wantLine(t, r.Notation, "attribute def Thrust :> ISQ::ForceValue;")
	wantLine(t, r.Notation, "attribute thrust : Thrust default = 4.5 [SI::N];")
	wantLine(t, r.Notation, "attribute def Weight :> ISQ::MassValue;")
	wantLine(t, r.Notation, "attribute weight : Weight default = 2.0 [USCustomaryUnits::lb];")
	wantUnitTarget(t, r, "_n", migrate.Mapped, "SI::N")
	wantUnitTarget(t, r, "_lb", migrate.Mapped, "USCustomaryUnits::lb")
	wantClean(t, "quantity.sysml", r)
}

// A unit no unit library declares is refused by name: the unit stays behind
// as a comment and the value type measured in it is a plain number.
func TestUnknownUnitIsRefusedByName(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_fur" name="furlong"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_qk" name="curb mass"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_dist" name="Distance"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_curb" name="CurbMass"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_d" name="d" type="_dist">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_dv" value="8.0"/>
      </ownedAttribute>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_fur" symbol="fur"/>
  <sysml:QuantityKind xmi:id="_sq" base_InstanceSpecification="_qk"/>
  <sysml:ValueType xmi:id="_s1" base_DataType="_dist" unit="_fur"/>
  <sysml:ValueType xmi:id="_s2" base_DataType="_curb" quantityKind="_qk"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
	wantLine(t, r.Notation, "attribute def Distance :> ScalarValues::Real {")
	wantLine(t, r.Notation, "attribute d : Distance default = 8.0;")
	wantLine(t, r.Notation, "attribute def CurbMass :> ScalarValues::Real {")
	wantNote(t, r, "_dist", migrate.Approximated, "the unit 'furlong' is not migrated as a library unit: its symbol fur names no one unit of the SI or USCustomaryUnits library")
	wantNote(t, r, "_dist", migrate.Approximated, "«ValueType» unit = furlong has no v2 form")
	wantNote(t, r, "_curb", migrate.Approximated, "its quantity kind 'curb mass' comes with no unit to state its numbers in, so it is written as ScalarValues::Real")
	wantNote(t, r, "_fur", migrate.Unmapped, "units and quantity kinds")
	wantNote(t, r, "_qk", migrate.Unmapped, "units and quantity kinds")
	wantClean(t, "quantity.sysml", r)
}

// A unit that measures two quantities needs the quantity kind to say which;
// a quantity kind the unit does not measure refuses the unit.
func TestQuantityKindSelectsAndChecksTheQuantityValue(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_k" name="kelvin"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_qt" name="thermodynamic temperature"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_ql" name="length"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_temp" name="Temperature"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_either" name="Either"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_wrong" name="Wrong"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_t" name="t" type="_temp">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_tv" value="293.15"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_e" name="e" type="_either">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_ev" value="1.0"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_w" name="w" type="_wrong">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_wv" value="2.0"/>
      </ownedAttribute>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_k" symbol="K"/>
  <sysml:Unit xmi:id="_sg" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:QuantityKind xmi:id="_sq" base_InstanceSpecification="_qt"/>
  <sysml:QuantityKind xmi:id="_sl" base_InstanceSpecification="_ql"/>
  <sysml:ValueType xmi:id="_s1" base_DataType="_temp" unit="_k" quantityKind="_qt"/>
  <sysml:ValueType xmi:id="_s2" base_DataType="_either" unit="_k"/>
  <sysml:ValueType xmi:id="_s4" base_DataType="_wrong" unit="_kg" quantityKind="_ql"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
	wantLine(t, r.Notation, "attribute def Temperature :> ISQ::ThermodynamicTemperatureValue;")
	wantLine(t, r.Notation, "attribute t : Temperature default = 293.15 [SI::K];")
	wantLine(t, r.Notation, "attribute def Either :> ScalarValues::Real {")
	wantLine(t, r.Notation, "attribute e : Either default = 1.0;")
	wantNote(t, r, "_either", migrate.Approximated, "its unit SI::K measures ISQBase::ThermodynamicTemperatureValue and ISQ::TemperatureDifferenceValue, and no quantity kind of the ISQ library says which")
	wantLine(t, r.Notation, "attribute def Wrong :> ScalarValues::Real {")
	wantLine(t, r.Notation, "attribute w : Wrong default = 2.0;")
	wantNote(t, r, "_wrong", migrate.Approximated, "its unit SI::kg measures ISQBase::MassValue, not its quantity kind ISQBase::length, which is ISQBase::LengthValue")
	wantClean(t, "quantity.sysml", r)
}

// A value type specializing a quantity keeps its general's quantity value; its
// own unit states its literals when it measures that value, else it is refused.
func TestSpecializedQuantityStatesLiteralsInItsOwnUnit(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_g" name="gram"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_met" name="metre"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_small" name="SmallMass">
      <generalization xmi:type="uml:Generalization" xmi:id="_g1" general="_mass"/>
    </packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_same" name="DryMass">
      <generalization xmi:type="uml:Generalization" xmi:id="_g2" general="_mass"/>
    </packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_odd" name="Odd">
      <generalization xmi:type="uml:Generalization" xmi:id="_g3" general="_mass"/>
    </packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_count" name="Count">
      <generalization xmi:type="uml:Generalization" xmi:id="_g4">`+integerGeneral+`</generalization>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_a" name="a" type="_small">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_av" value="5.0"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_c" name="c" type="_same">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_cv" value="6.0"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_d" name="d" type="_odd">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_dv" value="7.0"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_e" name="e" type="_count">
        <defaultValue xmi:type="uml:LiteralInteger" xmi:id="_ev" value="8"/>
      </ownedAttribute>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_u1" base_InstanceSpecification="_kg"/>
  <sysml:Unit xmi:id="_u2" base_InstanceSpecification="_g"/>
  <sysml:Unit xmi:id="_u3" base_InstanceSpecification="_met"/>
  <sysml:ValueType xmi:id="_s1" base_DataType="_mass" unit="_kg"/>
  <sysml:ValueType xmi:id="_s2" base_DataType="_small" unit="_g"/>
  <sysml:ValueType xmi:id="_s4" base_DataType="_same"/>
  <sysml:ValueType xmi:id="_s5" base_DataType="_odd" unit="_met"/>
  <sysml:ValueType xmi:id="_s6" base_DataType="_count" unit="_kg"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
	wantLine(t, r.Notation, "attribute def Mass :> ISQ::MassValue;")
	wantLine(t, r.Notation, "attribute def SmallMass :> Mass;")
	wantLine(t, r.Notation, "attribute a : SmallMass default = 5.0 [SI::g];")
	wantLine(t, r.Notation, "attribute def DryMass :> Mass;")
	wantLine(t, r.Notation, "attribute c : DryMass default = 6.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute def Odd :> Mass {")
	wantLine(t, r.Notation, "attribute d : Odd {")
	wantNote(t, r, "_d", migrate.Approximated, "default value not migrated: the number 7.0 is not a value of ISQBase::MassValue without a unit, and the unit of its type is not kept")
	wantNote(t, r, "_odd", migrate.Approximated, "its unit SI::m measures ISQBase::LengthValue, not the ISQBase::MassValue its general is written as")
	wantLine(t, r.Notation, "attribute def Count :> ScalarValues::Integer {")
	wantLine(t, r.Notation, "attribute e : Count default = 8;")
	wantNote(t, r, "_count", migrate.Approximated, "its unit SI::kg is not kept: its base ScalarValues::Integer is not the Real a quantity value's number is")
	wantClean(t, "quantity.sysml", r)
}

// A symbol and a name spelling two different library units name neither, and
// a model package named as a unit library is stepped around.
func TestUnitSpellingConflictsAndShadowedLibraries(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Package" xmi:id="_si" name="SI">
      <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
      <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_mix" name="metre"/>
      <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
      <packagedElement xmi:type="uml:DataType" xmi:id="_mixed" name="Mixed"/>
      <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
        <ownedAttribute xmi:type="uml:Property" xmi:id="_a" name="a" type="_mass">
          <defaultValue xmi:type="uml:LiteralReal" xmi:id="_av" value="5.0"/>
        </ownedAttribute>
      </packagedElement>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_u1" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:Unit xmi:id="_u2" base_InstanceSpecification="_mix" symbol="s"/>
  <sysml:ValueType xmi:id="_s1" base_DataType="_mass" unit="_kg"/>
  <sysml:ValueType xmi:id="_s2" base_DataType="_mixed" unit="_mix"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
	wantLine(t, r.Notation, "attribute def Mass :> ISQ::MassValue;")
	wantLine(t, r.Notation, "attribute a : Mass default = 5.0 [$::SI::kg];")
	wantLine(t, r.Notation, "attribute def Mixed :> ScalarValues::Real {")
	wantNote(t, r, "_mixed", migrate.Approximated, "the unit 'metre' is SI::second by its symbol s, but SI::metre by its name, so which unit it is cannot be told")
	wantNote(t, r, "_mix", migrate.Unmapped, "units and quantity kinds")
	wantClean(t, "quantity.sysml", r)
}

// A unit is refused when one of its spellings names another unit; a number of a quantity is
// stated in its unit as a negated opaque literal, a behavior's result and a redefinition's value.
func TestUnitSpellingsMustAgreeAndEveryNumberTakesItsUnit(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_kg" name="kilogram"/>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_ig" name="imperial gallon"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_mass" name="Mass"/>
    <packagedElement xmi:type="uml:DataType" xmi:id="_vol" name="Vol"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_m_prop" name="m" type="_mass"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_o_prop" name="o" type="_mass">
        <defaultValue xmi:type="uml:OpaqueExpression" xmi:id="_ov"><body>-3.0</body></defaultValue>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_v_prop" name="v" type="_vol">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_vv" value="2.0"/>
      </ownedAttribute>
      <ownedBehavior xmi:type="uml:OpaqueBehavior" xmi:id="_ob" name="weigh">
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_obp" name="w" type="_mass" direction="in">
          <defaultValue xmi:type="uml:LiteralReal" xmi:id="_obv" value="4.0"/>
        </ownedParameter>
        <ownedParameter xmi:type="uml:Parameter" xmi:id="_obr" name="r" type="_mass" direction="return"/>
        <body>5.0</body>
      </ownedBehavior>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_c" name="Sub">
      <generalization xmi:type="uml:Generalization" xmi:id="_g" general="_b"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_m2" name="m" redefinedProperty="_m_prop">
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_m2v" value="7.0"/>
      </ownedAttribute>
    </packagedElement>
    <packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_r" name="sub" classifier="_c">
      <slot xmi:type="uml:Slot" xmi:id="_slot" definingFeature="_m2">
        <value xmi:type="uml:LiteralReal" xmi:id="_sv" value="950.5"/>
      </slot>
    </packagedElement>`, `
  <sysml:Unit xmi:id="_su" base_InstanceSpecification="_kg" symbol="kg"/>
  <sysml:Unit xmi:id="_su2" base_InstanceSpecification="_ig" symbol="gal"/>
  <sysml:ValueType xmi:id="_s1" base_DataType="_mass" unit="_kg"/>
  <sysml:ValueType xmi:id="_s4" base_DataType="_vol" unit="_ig"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>
  <sysml:Block xmi:id="_s5" base_Class="_c"/>`)
	wantLine(t, r.Notation, "attribute def Vol :> ScalarValues::Real {")
	wantNote(t, r, "_vol", migrate.Approximated, "the unit 'imperial gallon' is USCustomaryUnits::gallon (US) by its symbol gal, but its name is not that unit's name 'gallon (US)', so which unit it is cannot be told")
	wantUnitTarget(t, r, "_ig", migrate.Unmapped, "")
	wantLine(t, r.Notation, "attribute v : Vol default = 2.0;")
	wantLine(t, r.Notation, "attribute o : Mass default = (-3.0) [SI::kg];")
	wantLine(t, r.Notation, "in w : Mass[1] default = 4.0 [SI::kg];")
	wantLine(t, r.Notation, "5.0 [SI::kg]")
	wantLine(t, r.Notation, "attribute m :>> m default = 7.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute :>> m = 950.5 [SI::kg];")
	wantClean(t, "spellings.sysml", r)
}
