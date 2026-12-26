package fmi

import (
	"strings"
	"testing"

	execfmi "github.com/Open-MBEE/OpenSysML/internal/exec/fmi"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A start text that is not a value of the variable's kind is refused, so no
// text of a model description is written as notation.
func TestStartValueThatIsNotOfItsKindIsRefused(t *testing.T) {
	for _, c := range []struct {
		name  string
		kind  execfmi.Kind
		dims  []execfmi.Dimension
		start string
	}{
		{"integer", execfmi.KindInteger, nil, "0\n\t\tattribute injected : Integer = 1"},
		{"enumeration", execfmi.KindEnumeration, nil, "1; } attribute injected"},
		{"real", execfmi.KindReal, nil, "1.0; attribute injected"},
		{"infinite real", execfmi.KindReal, nil, "Inf"},
		{"integer array", execfmi.KindInteger, []execfmi.Dimension{{Start: 2, HasStart: true}}, "1 2);injected"},
	} {
		d := &execfmi.Description{FMIVersion: "3.0", ModelName: "M", Variables: []execfmi.Variable{{
			Name: "n", Kind: c.kind, Causality: execfmi.CausalityInput, HasStart: true, Start: c.start, Dimensions: c.dims,
		}}}
		out, err := Notation(d, Options{URI: "file:///x.fmu"})
		if err == nil {
			t.Errorf("%s: start %q was imported:\n%s", c.name, c.start, out)
		} else if !strings.Contains(err.Error(), `"n"`) {
			t.Errorf("%s: the error does not name the variable: %v", c.name, err)
		}
	}
}

// Numbers are written as the numbers they are, and a string, a variable name and
// the URI as string literals that read back to their text.
func TestStartValuesAndStringsAreWrittenAsLiterals(t *testing.T) {
	text := "a\u2028b\x01c\"d\\e\nf"
	d := &execfmi.Description{FMIVersion: "3.0", ModelName: "M", Variables: []execfmi.Variable{
		{Name: "i", Kind: execfmi.KindInteger, Causality: execfmi.CausalityInput, HasStart: true, Start: " -007 "},
		{Name: "r", Kind: execfmi.KindReal, Causality: execfmi.CausalityInput, HasStart: true, Start: "2"},
		{Name: text, Kind: execfmi.KindString, Causality: execfmi.CausalityInput, HasStart: true, Start: text},
	}}
	out, err := Notation(d, Options{URI: "file:///" + text})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{" = -7 {", " = 2.0 {", " = " + source.StringText(text) + " {", "name = " + source.StringText(text) + ";", "uri = " + source.StringText("file:///"+text) + ";"} {
		if !strings.Contains(got, want) {
			t.Errorf("notation lacks %q:\n%s", want, got)
		}
	}
	if source.StringValue(source.StringText(text)) != text {
		t.Errorf("the string literal reads back as %q", source.StringValue(source.StringText(text)))
	}
	p := parser.New(source.New("m.sysml", out))
	p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Errorf("the notation does not parse clean: %v\n%s", p.Diagnostics, got)
	}
}
