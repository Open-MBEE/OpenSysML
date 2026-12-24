package migrate_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// libraryValueType refers to a value type of the ISO-80000 library as a tool
// exports the reference: by href, with the qualified name beside it.
func libraryValueType(tag, id, name string) string {
	return `<` + tag + ` href="ISO-80000.mdzip#` + id + `"><xmi:Extension extender="Some Tool">` +
		`<referenceExtension referentPath="ISO-80000::ISO80000-4 Mechanics::Quantities::` + name + `" referentType="DataType"/>` +
		`</xmi:Extension></` + tag + `>`
}

// A value type of a quantity library the document only refers to is the ISQ
// quantity value its name states, kind and unit, and a number of it is in that unit.
func TestReferencedQuantityLibraryValueTypeIsItsQuantityValue(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:DataType" xmi:id="_lm" name="LibMass">
      <generalization xmi:type="uml:Generalization" xmi:id="_g1">`+libraryValueType("general", "_iso_mass", "mass[kilogram]")+`</generalization>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_x_prop" name="x">
        `+libraryValueType("type", "_iso_mass", "mass[kilogram]")+`
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_xv" value="7"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_y_prop" name="y" type="_lm">
        <defaultValue xmi:type="uml:LiteralInteger" xmi:id="_yv" value="3"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_l_prop" name="l">
        `+libraryValueType("type", "_iso_len", "length[meter]")+`
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_lv" value="2.5"/>
      </ownedAttribute>
    </packagedElement>`, `
  <sysml:ValueType xmi:id="_s4" base_DataType="_lm"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
	wantLine(t, r.Notation, "attribute def LibMass :> ISQ::MassValue;")
	wantLine(t, r.Notation, "attribute x : ISQ::MassValue default = 7.0 [SI::kg];")
	wantLine(t, r.Notation, "attribute y : LibMass default = 3 [SI::kg];")
	wantLine(t, r.Notation, "attribute l : ISQ::LengthValue default = 2.5 [SI::m];")
	for _, id := range []string{"_lm", "_x_prop", "_y_prop", "_l_prop"} {
		for _, e := range entriesFor(r, id) {
			if e.Verdict != migrate.Mapped || e.Note != "" {
				t.Errorf("%s is %s %q, want mapped with no note", id, e.Verdict, e.Note)
			}
		}
	}
	wantClean(t, "library.sysml", r)
}

// A library value type whose name states no unit the SI library declares, or a
// unit that does not measure its kind, stays a plain Real, and the report says why.
func TestReferencedQuantityLibraryValueTypeOfNoKnownUnitStaysReal(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:DataType" xmi:id="_odd" name="Odd">
      <generalization xmi:type="uml:Generalization" xmi:id="_g1">`+libraryValueType("general", "_iso_odd", "mass[furlong]")+`</generalization>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_w_prop" name="w">
        `+libraryValueType("type", "_iso_wrong", "mass[metre]")+`
        <defaultValue xmi:type="uml:LiteralReal" xmi:id="_wv" value="7"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_u_prop" name="u">
        `+libraryValueType("type", "_iso_bare", "Unnamed")+`
      </ownedAttribute>
    </packagedElement>`, `
  <sysml:ValueType xmi:id="_s4" base_DataType="_odd"/>
  <sysml:Block xmi:id="_s3" base_Class="_b"/>`)
	wantLine(t, r.Notation, "attribute def Odd :> ScalarValues::Real;")
	wantNote(t, r, "_odd", migrate.Approximated, "its unit furlong names no one unit of the")
	wantLine(t, r.Notation, "attribute w : ScalarValues::Real default = 7.0;")
	wantNote(t, r, "_w_prop", migrate.Approximated, "its unit SI::m does not measure its quantity kind ISQBase::mass")
	wantLine(t, r.Notation, "attribute u : ScalarValues::Real;")
	wantNote(t, r, "_u_prop", migrate.Approximated, "its name is not a quantity kind with its unit in brackets")
	wantClean(t, "library.sysml", r)
}
