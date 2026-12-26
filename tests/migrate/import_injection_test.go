package migrate_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

func literalIntegerXMI(value string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
         xmlns:uml="http://www.omg.org/spec/UML/20161101">
  <uml:Model xmi:type="uml:Model" xmi:id="_m" name="M">
    <packagedElement xmi:type="uml:Class" xmi:id="_c" name="C">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p" name="p">
        <type xmi:type="uml:PrimitiveType" href="http://www.omg.org/spec/UML/20131001/PrimitiveTypes.xmi#Integer"/>
        <defaultValue xmi:type="uml:LiteralInteger" xmi:id="_v" value="` + value + `"/>
      </ownedAttribute>
    </packagedElement>
  </uml:Model>
</xmi:XMI>`
}

// A LiteralInteger whose value is not an integer is not written as a value, so
// its text cannot end the declaration and state others.
func TestLiteralIntegerThatIsNoIntegerIsNotWritten(t *testing.T) {
	for _, value := range []string{"0&#10;injected&#10;", "1; attribute injected = 2", "1 */ attribute injected = 2; /*", "0x10"} {
		r, err := migrate.Migrate("bad.xmi", []byte(literalIntegerXMI(value)))
		if err != nil {
			t.Fatalf("%q: %v", value, err)
		}
		out := string(r.Notation)
		if !strings.Contains(out, "attribute p : ScalarValues::Integer {\n") || strings.Contains(out, "*/ attribute") {
			t.Errorf("%q was written as notation:\n%s", value, out)
		}
		p := parser.New(source.New("out.sysml", r.Notation))
		p.ParseFile()
		if len(p.Diagnostics) != 0 {
			t.Errorf("%q: the notation does not parse clean: %v\n%s", value, p.Diagnostics, out)
		}
		noted := false
		for _, e := range r.Report.Entries {
			noted = noted || strings.Contains(e.Note, "is not an integer")
		}
		if !noted {
			t.Errorf("%q: no report entry says the literal is not an integer: %+v", value, r.Report.Entries)
		}
	}
	r, err := migrate.Migrate("ok.xmi", []byte(literalIntegerXMI(" -42 ")))
	if err != nil {
		t.Fatal(err)
	}
	wantLine(t, r.Notation, "attribute p : ScalarValues::Integer default = -42;")
}

// An <img src> of the form //host/path names another server, so the base URL
// does not resolve it: the image is not shown from a host the caller did not name.
func TestProtocolRelativeImageIsNotServedByBaseURL(t *testing.T) {
	data, err := os.ReadFile("testdata/xmi/documents.xmi")
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(string(data), `xmi:id="_note_blank_image"/`,
		`xmi:id="_note_blank_image" body="&lt;img src=&quot;//evil.example/x.png&quot;&gt;Figure A"/`, 1)
	doc = strings.Replace(doc, `file="depot.png"`, `file=""`, 1)
	if doc == string(data) {
		t.Fatal("the fixture lacks the blank image comment")
	}
	for _, opts := range []migrate.Options{{ImageBaseURL: "https://mms.example.org"}, {}} {
		r, err := migrate.MigrateOptions("documents.xmi", []byte(doc), opts)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(r.Notation), "evil.example") {
			t.Errorf("base %q: the notation names the other host:\n%s", opts.ImageBaseURL, r.Notation)
		}
		wantOneNote(t, r, "_st_note_blank_image", migrate.Approximated,
			`the attached image "//evil.example/x.png" is not in the archive; its caption stands as the paragraph`)
	}
}
