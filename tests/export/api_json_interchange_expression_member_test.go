package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// The Membership an expression owns names the element the expression is about: a body's
// parameter read in the body, the type a constructor instantiates, the element a metadata
// access reads. Each reads back from interchange, which records no spelling.
func TestExpressionMembersReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    private import ControlFunctions::*;
    attribute def Ping { attribute strength : ScalarValues::Real; }
    part def Component { attribute rate : ScalarValues::Real; }
    part camera;
    part def W {
        part parts : Component[*];
        %MEMBER%
    }
}
`
	for _, row := range []struct{ name, member, want string }{
		{name: "body parameter", member: "attribute doubled = collect(parts.rate, { in r : ScalarValues::Real; r * 2 });", want: "r * 2"},
		{name: "body parameter chained", member: "attribute any = exists(parts, { in p : Component; p.rate > 1 });", want: "p.rate > 1"},
		{name: "constructor", member: "attribute ping = new Ping(3.0);", want: "new Ping(3.0)"},
		{name: "metadata access", member: "attribute annotations [*] = camera.metadata;", want: "camera.metadata"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			back := interchangeRoundTrip(t, strings.ReplaceAll(model, "%MEMBER%", row.member))
			if !strings.Contains(back, row.want) {
				t.Errorf("the notation read back lacks %q\n%s", row.want, back)
			}
		})
	}
}

// A constructor's member is the type it instantiates, declared or not: the interchange form
// states the function the expression derives beside it, which is not that type, and `new T()`
// reads back with the name written.
func TestConstructorExpressionsReadBackFromTheInterchangeForm(t *testing.T) {
	const src = `package P {
    item def Declared;
    part controller;
    state def Operating {
        entry send new Declared() to controller;
        do send new ReadySignal() to controller;
        exit send new Lib::Done(controller) to controller;
    }
}
`
	for name, options := range map[string]convert.Options{
		"qualified ids": {Interchange: true},
		"uuids":         {Interchange: true, ID: export.IDUUID},
	} {
		document, err := convert.ConvertWith("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: to the interchange form: %v", name, err)
		}
		if bytes.Contains(document, []byte(`"sysx:`)) {
			t.Errorf("%s: the interchange form states a key of the mapping's own", name)
		}
		back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
		if err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		for _, want := range []string{
			"entry send new Declared() to controller;",
			"do send new ReadySignal() to controller;",
			"exit send new Lib::Done(controller) to controller;",
		} {
			if !strings.Contains(string(back), want) {
				t.Errorf("%s: the notation read back lacks %q\n%s", name, want, back)
			}
		}
		again, err := convert.ConvertWith("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: the notation read back does not convert: %v\n%s", name, err, back)
		}
		if !bytes.Equal(document, again) {
			t.Errorf("%s: the notation read back states a different model\n%s", name, back)
		}
	}
}

// A name an expression refers to that the model does not declare stays that name, though a
// library element shares it: the property the expression derives names the member the
// expression owns, and the two read back as the name written.
func TestUndeclaredExpressionReferentsReadBackFromTheInterchangeForm(t *testing.T) {
	const src = `package P {
    part def V {
        attribute total;
    }
    part v : V {
        attribute sum = mass + total;
        constraint {
            total == mass * 2
        }
        calc c {
            in x;
            missing(x)
        }
    }
}
`
	for name, options := range map[string]convert.Options{
		"qualified ids": {Interchange: true},
		"uuids":         {Interchange: true, ID: export.IDUUID},
	} {
		document, err := convert.ConvertWith("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: to the interchange form: %v", name, err)
		}
		if bytes.Contains(document, []byte(`"sysx:`)) {
			t.Errorf("%s: the interchange form states a key of the mapping's own", name)
		}
		back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
		if err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		if string(back) != src {
			t.Errorf("%s: the notation read back is not the notation written\n%s", name, back)
		}
		again, err := convert.ConvertWith("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: the notation read back does not convert: %v\n%s", name, err, back)
		}
		if !bytes.Equal(document, again) {
			t.Errorf("%s: the notation read back states a different model", name)
		}
	}
}
