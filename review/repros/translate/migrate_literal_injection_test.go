//go:build review_repro

package translate_repro_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

const literalInjectionXMI = `<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
         xmlns:uml="http://www.omg.org/spec/UML/20161101">
  <uml:Model xmi:type="uml:Model" xmi:id="_m" name="M">
    <packagedElement xmi:type="uml:Class" xmi:id="_c" name="C">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p" name="p">
        <type xmi:type="uml:PrimitiveType" href="http://www.omg.org/spec/UML/20131001/PrimitiveTypes.xmi#Integer"/>
        <defaultValue xmi:type="uml:LiteralInteger" xmi:id="_v" value="0&#10;injected&#10;"/>
      </ownedAttribute>
    </packagedElement>
  </uml:Model>
</xmi:XMI>`

// A LiteralInteger's UML value is copied into the generated notation without
// any lexical check (unlike LiteralReal, which ParseFloat validates). A newline
// in the value breaks out of the expression and injects declarations.
func TestMigrateLiteralIntegerInjectsNotation(t *testing.T) {
	res, err := migrate.Migrate("bad.xmi", []byte(literalInjectionXMI))
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	out := string(res.Notation)
	t.Logf("migrated notation:\n%s", out)
	if strings.Contains(out, "\ninjected") {
		t.Fatalf("unvalidated LiteralInteger value injected raw notation:\n%s", out)
	}
	// The output should still be valid SysML with exactly the intended members.
	p := parser.New(source.New("out.sysml", res.Notation))
	p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("migrated notation does not parse clean: %v\n%s", p.Diagnostics, out)
	}
}
