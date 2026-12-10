package passes

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// constructorDiags is every type-tier diagnostic the full registry, library
// loaded, reports for src.
func constructorDiags(t *testing.T, src string) []diag.Diagnostic {
	t.Helper()
	var out []diag.Diagnostic
	for _, d := range analyzeAll(t, "ctor.sysml", src) {
		if d.Source == "type" {
			out = append(out, d)
		}
	}
	return out
}

// constructorPrelude declares a payload type with an inherited feature and a
// receiver to send it to.
const constructorPrelude = `package P {
	private import ScalarValues::*;
	item def Base { attribute a : Integer; }
	item def Telemetry :> Base { attribute frames : Integer; attribute label : String; }
	part def Station;
	action def Downlink {
		part ground : Station;
		attribute frames : Integer;
		%s
	}
}`

func constructorModel(send string) string {
	return strings.Replace(constructorPrelude, "%s", send, 1)
}

// assertOneConstructorDiag checks that got is one error spanning at whose
// message reads want.
func assertOneConstructorDiag(t *testing.T, src string, got []diag.Diagnostic, at, want string) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("expected one diagnostic, got %+v", got)
	}
	d := got[0]
	if d.Severity != diag.SeverityError {
		t.Errorf("severity %v, want an error", d.Severity)
	}
	if spanned := strings.TrimSpace(src[d.Span.Offset:d.Span.End()]); spanned != at {
		t.Errorf("reported at %q, want %q: %q", spanned, at, d.Message)
	}
	if !strings.Contains(d.Message, want) {
		t.Errorf("message %q does not read %q", d.Message, want)
	}
}

// A constructor's arguments bind the constructed type's features: its own in
// declaration order, then the inherited ones, by position or by label.
func TestConstructorWellFormedArgumentsAreSilent(t *testing.T) {
	cases := map[string]string{
		"no arguments":                              `send new Telemetry() to ground;`,
		"positional own features":                   `send new Telemetry(3, "hi") to ground;`,
		"positional through parent":                 `send new Telemetry(3, "hi", 7) to ground;`,
		"labelled own and inherited":                `send new Telemetry(label = "hi", a = 7) to ground;`,
		"labelled by the sender's same-named value": `send new Telemetry(frames = frames) to ground;`,
		"labelled with a calc":                      `send new Telemetry(frames = frames + 1) to ground;`,
		"untyped feature":                           `item def Note { attribute text; } send new Note("hi") to ground;`,
		"bound to an attribute":                     `item t : Telemetry = new Telemetry(frames = 3);`,
		"inherited types through a redefinition":    `item def Sub :> Base { attribute b redefines a; } send new Sub(b = 3) to ground;`,
		"inherited types through a subsetting":      `item def Sup :> Base { attribute c subsets a; } send new Sup(3, 4) to ground;`,
	}
	for name, send := range cases {
		t.Run(name, func(t *testing.T) {
			if got := constructorDiags(t, constructorModel(send)); len(got) != 0 {
				t.Errorf("unexpected diagnostics: %+v", got)
			}
		})
	}
}

// A constructor instantiates a type; a name that resolves to a package is
// reported at the name, as the reference reports it. A usage is a type and is silent.
func TestConstructorNonTypeTargetIsReported(t *testing.T) {
	src := constructorModel(`package Signals { item def Sig; } send new Signals() to ground;`)
	got := constructorDiags(t, src)
	assertOneConstructorDiag(t, src, got, "Signals", "Must have an invoked/instantiated type: Signals is a package, not a type")
	if got[0].Code != "instantiation-not-type" {
		t.Errorf("code %q, want instantiation-not-type", got[0].Code)
	}
	if got := constructorDiags(t, constructorModel(`item t : Telemetry; send new t(frames = 3) to ground;`)); len(got) != 0 {
		t.Errorf("new usage(...): unexpected diagnostics: %+v", got)
	}
}

// A positional argument beyond the constructed type's public features, inherited
// included, binds nothing, which the first such argument reports; one past the
// type's own features binds the next inherited one, `self` first.
func TestConstructorTooManyPositionalArgumentsIsReported(t *testing.T) {
	const size = `attribute def Size :> Integer; attribute def Pair { attribute a : Integer; attribute b : Integer; } `
	src := constructorModel(size + `attribute s : Size = new Size(4, 5);`)
	assertOneConstructorDiag(t, src, constructorDiags(t, src), "5", "new Size takes 1 argument(s), found 2")
	src = constructorModel(size + `attribute p : Pair = new Pair(1, 2, new Pair(3, 4), 5);`)
	assertOneConstructorDiag(t, src, constructorDiags(t, src), "5", "new Pair takes 3 argument(s), found 4")
	src = constructorModel(`send new Telemetry(3, "hi", 7, 9) to ground;`)
	assertOneConstructorDiag(t, src, constructorDiags(t, src), "9", "self of Telemetry is typed by Telemetry; cannot bind a value of type Natural")
}

// A type declaring no feature of its own is constructed from the public features it
// inherits (KerML 8.3.4.8.3 checkConstructorExpressionResultFeatureRedefinition): the
// one argument of a data type binds `DataValue::self`, by position or by label.
func TestConstructorBindsInheritedPublicFeatures(t *testing.T) {
	const defs = `enum def Kinds { K1; K2; } attribute def Kind :> Kinds; attribute def Size :> Integer;
		item def Hidden { private attribute secret : Integer; protected attribute kept : Integer; attribute shown : String; } `
	silent := map[string]string{
		"enumeration subtype": `attribute k : Kind default new Kind(Kinds::K1);`,
		"scalar subtype":      `attribute s : Size default new Size(4);`,
		"labelled self":       `attribute s : Size default new Size(self = 4);`,
		"inherited library":   `item t : Telemetry = new Telemetry(frames = 1, isSolid = true);`,
		"public only":         `item h : Hidden = new Hidden("x");`,
	}
	for name, use := range silent {
		t.Run(name, func(t *testing.T) {
			if got := constructorDiags(t, constructorModel(defs+use)); len(got) != 0 {
				t.Errorf("unexpected diagnostics: %+v", got)
			}
		})
	}
	reported := map[string]struct{ use, at, want string }{
		"beyond the public features": {use: `attribute s : Size default new Size(4, 5);`, at: "5", want: "new Size takes 1 argument(s), found 2"},
		"enumeration beyond":         {use: `attribute k : Kind default new Kind(Kinds::K1, Kinds::K2);`, at: "Kinds::K2", want: "new Kind takes 1 argument(s), found 2"},
		"self of another type":       {use: `attribute s : Size default new Size("x");`, at: `"x"`, want: "self of Size expects Integer, found String"},
		"self twice":                 {use: `attribute s : Size default new Size(self = 4, self = 5);`, at: "self", want: "self of Size is already bound by an earlier argument"},
		"private skipped":            {use: `item h : Hidden = new Hidden(1);`, at: "1", want: "shown of Hidden expects String, found Natural"},
	}
	for name, c := range reported {
		t.Run(name, func(t *testing.T) {
			src := constructorModel(defs + c.use)
			assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, c.want)
		})
	}
}

// A feature is bound once: a second label for it is reported at that label,
// also when the two labels spell the feature differently.
func TestConstructorDuplicateBindingIsReported(t *testing.T) {
	cases := map[string]struct{ send, at string }{
		"repeated label":  {send: `send new Telemetry(frames = 3, frames = 4) to ground;`, at: "frames = 4"},
		"qualified label": {send: `send new Telemetry(frames = 3, Telemetry::frames = 4) to ground;`, at: "Telemetry::frames = 4"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			src := constructorModel(c.send)
			got := constructorDiags(t, src)
			if len(got) != 1 {
				t.Fatalf("expected one diagnostic, got %+v", got)
			}
			if !strings.HasPrefix(src[got[0].Span.Offset:], c.at) {
				t.Errorf("reported at %q, want the label of %q", src[got[0].Span.Offset:got[0].Span.End()], c.at)
			}
			if want := "frames of Telemetry is already bound"; !strings.Contains(got[0].Message, want) {
				t.Errorf("message %q does not read %q", got[0].Message, want)
			}
		})
	}
}

// An argument whose scalar type cannot bind its feature is reported at the
// argument, whether it binds by position or by label, and the feature's type is
// the one it declares or, declaring none, inherits through what it redefines or subsets.
func TestConstructorArgumentTypeMismatchIsReported(t *testing.T) {
	const sub = `item def Sub :> Base { attribute b redefines a; } item def Sup :> Base { attribute c subsets a; } `
	cases := map[string]struct{ send, at, want string }{
		"positional":              {send: `send new Telemetry("hi") to ground;`, at: `"hi"`, want: "frames of Telemetry expects Integer, found String"},
		"labelled":                {send: `send new Telemetry(label = 3) to ground;`, at: "3", want: "label of Telemetry expects String, found"},
		"inherited":               {send: `send new Telemetry(a = "hi") to ground;`, at: `"hi"`, want: "a of Telemetry expects Integer, found String"},
		"outside a send":          {send: `item t : Telemetry = new Telemetry(frames = "hi");`, at: `"hi"`, want: "frames of Telemetry expects Integer, found String"},
		"in a transition":         {send: `state def S { part g : Station; state s; transition first s do send new Telemetry("hi") to g then s; }`, at: `"hi"`, want: "frames of Telemetry expects Integer"},
		"labelled redefinition":   {send: sub + `send new Sub(b = "hi") to ground;`, at: `"hi"`, want: "b of Sub expects Integer, found String"},
		"positional redefinition": {send: sub + `send new Sub("hi") to ground;`, at: `"hi"`, want: "b of Sub expects Integer, found String"},
		"labelled subsetting":     {send: sub + `send new Sup(c = "hi") to ground;`, at: `"hi"`, want: "c of Sup expects Integer, found String"},
		"positional subsetting":   {send: sub + `send new Sup("hi") to ground;`, at: `"hi"`, want: "c of Sup expects Integer, found String"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			src := constructorModel(c.send)
			assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, c.want)
		})
	}
}

// A constructor written in the body a send, a succession, a transition or a
// state subaction declares is checked like one written anywhere else.
func TestConstructorInActionNodeBodiesIsChecked(t *testing.T) {
	bodies := map[string]func(value string) string{
		"send body": func(value string) string {
			return `action m; send m to ground { in delay = ` + value + `; }`
		},
		"succession body": func(value string) string {
			return `action m; action n; first m; then n { item q = ` + value + `; }`
		},
		"transition body": func(value string) string {
			return `state def S { state s; state u; transition s then u { item z = ` + value + `; } }`
		},
		"state subaction body": func(value string) string {
			return `state def S { state s { entry action e { item w = ` + value + `; } } }`
		},
	}
	values := map[string]struct{ value, at, want string }{
		"arity": {value: `new Telemetry(3, "hi", 7, 9)`, at: "9", want: "self of Telemetry is typed by Telemetry; cannot bind a value of type Natural"},
		"label": {value: `new Telemetry(frames = 3, frames = 4)`, at: "frames", want: "frames of Telemetry is already bound"},
		"type":  {value: `new Telemetry("hi")`, at: `"hi"`, want: "frames of Telemetry expects Integer, found String"},
	}
	for bodyName, body := range bodies {
		for valueName, c := range values {
			t.Run(bodyName+"/"+valueName, func(t *testing.T) {
				src := constructorModel(body(c.value))
				assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, c.want)
			})
		}
		t.Run(bodyName+"/well-formed", func(t *testing.T) {
			if got := analyzeAll(t, "ctor.sysml", constructorModel(body(`new Telemetry(3, "hi", 7)`))); len(got) != 0 {
				t.Errorf("unexpected diagnostics: %+v", got)
			}
		})
	}
}

// A qualified label is resolved in scope and must still name a feature of the
// constructed type.
func TestConstructorQualifiedLabelMustBeAFeatureOfTheType(t *testing.T) {
	src := constructorModel(`send new Telemetry(Downlink::frames = 3) to ground;`)
	assertOneConstructorDiag(t, src, constructorDiags(t, src), "Downlink::frames", "Downlink::frames is not a feature of Telemetry")
	silent := constructorModel(`send new Telemetry(P::Telemetry::frames = 3, Base::a = 7) to ground;`)
	if got := analyzeAll(t, "ctor.sysml", silent); len(got) != 0 {
		t.Errorf("unexpected diagnostics: %+v", got)
	}
}

// A feature redefined under another name is one feature: it takes one position
// and one binding, and the name it had before is no feature of the subtype.
func TestConstructorRedefinitionUnderAnotherNameIsOneSlot(t *testing.T) {
	sub := `item def Sub :> Base { attribute b redefines a; attribute k : String; } `
	silent := []string{
		`send new Sub(1, "k") to ground;`,
		`send new Sub(b = 1) to ground;`,
		`send new Sub(Sub::b = 1, k = "k") to ground;`,
	}
	for _, send := range silent {
		if got := analyzeAll(t, "ctor.sysml", constructorModel(sub+send)); len(got) != 0 {
			t.Errorf("%s: unexpected diagnostics: %+v", send, got)
		}
	}
	reported := map[string]struct{ send, at, want string }{
		"two positional for one feature":  {send: `send new Sub(1, "k", 2) to ground;`, at: "2", want: "self of Sub is typed by Sub; cannot bind a value of type Natural"},
		"redefining label twice":          {send: `send new Sub(b = 1, Sub::b = 2) to ground;`, at: "Sub::b", want: "b of Sub is already bound by an earlier argument"},
		"redefined name":                  {send: `send new Sub(P::Base::a = 1) to ground;`, at: "P::Base::a", want: "P::Base::a is not a feature of Sub"},
		"redefined name after redefining": {send: `send new Sub(b = 1, P::Base::a = 2) to ground;`, at: "P::Base::a", want: "P::Base::a is not a feature of Sub"},
	}
	for name, c := range reported {
		t.Run(name, func(t *testing.T) {
			src := constructorModel(sub + c.send)
			assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, c.want)
		})
	}
}

// A label naming no feature of the constructed type is the resolver's report;
// the type tier adds nothing to it.
func TestConstructorUnknownLabelIsReportedOnce(t *testing.T) {
	src := constructorModel(`send new Telemetry(count = 3) to ground;`)
	all := analyzeAll(t, "ctor.sysml", src)
	if len(all) != 1 || !strings.Contains(all[0].Message, "count") {
		t.Fatalf("expected the unresolved label alone, got %+v", all)
	}
	if got := constructorDiags(t, src); len(got) != 0 {
		t.Errorf("the type tier reported %+v as well", got)
	}
}

// Positional arguments bind the public features of the type in order (KerML 8.3.4.8.3): an
// expression feature (a `calc`, a KerML `bool` or `expr`) is one, and a value cannot bind it.
func TestConstructorPositionsIncludeExpressionFeatures(t *testing.T) {
	frame := `item def Frame { attribute x : Integer; calc doubled { x * 2 } attribute y : Integer; } calc other { 3 } `
	const refused = "doubled of Frame is an expression, typed by Calculation; a value of type %s cannot bind it (label the arguments that bind the other features)"
	for _, c := range []struct{ send, at, found string }{
		{`new Frame(1, 7)`, "7", "Natural"},
		{`new Frame(1, 5, 7)`, "5", "Natural"},
		{`new Frame(1, "abc", 7)`, `"abc"`, "String"},
		{`new Frame(1, 5 + 1, 7)`, "5 + 1", "Natural"},
		{`new Frame(x = 1, doubled = 2)`, "2", "Natural"},
	} {
		src := constructorModel(frame + `send ` + c.send + ` to ground;`)
		assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, fmt.Sprintf(refused, c.found))
	}
	// What binds an expression is an evaluation: an expression named, or a body.
	for _, send := range []string{`new Frame(x = 1, y = 7)`, `new Frame(1, other, 7)`, `new Frame(1, { 5 }, 7)`} {
		if got := constructorDiags(t, constructorModel(frame+`send `+send+` to ground;`)); len(got) != 0 {
			t.Errorf("%s: unexpected diagnostics: %+v", send, got)
		}
	}
	src := constructorModel(frame + `send new Frame(1, other, "hi") to ground;`)
	assertOneConstructorDiag(t, src, constructorDiags(t, src), `"hi"`, "y of Frame expects Integer, found String")
	src = constructorModel(frame + `send new Frame(1, other, 3, 4) to ground;`)
	assertOneConstructorDiag(t, src, constructorDiags(t, src), "4", "self of Frame is typed by Frame; cannot bind a value of type Natural")
}

// Triggers::TriggerWhen of the library: the condition, a `bool`, binds `bool signalCondition`
// of ChangeSignal and the monitor the feature after it, not the inherited `self`.
func TestConstructorOfLibraryTypeBindsItsBooleanExpression(t *testing.T) {
	const model = `package P { private import Observation::*; struct Station;
		feature ground : Station; feature monitor : ChangeMonitor; bool condition { true }
		feature signal : ChangeSignal = new ChangeSignal(%s); }`
	analyze := func(args string) (string, []diag.Diagnostic) {
		src := strings.Replace(model, "%s", args, 1)
		var out []diag.Diagnostic
		for _, d := range analyzeAll(t, "ctor.kerml", src) {
			if d.Source == "type" {
				out = append(out, d)
			}
		}
		return src, out
	}
	if _, got := analyze(`condition, monitor`); len(got) != 0 {
		t.Errorf("unexpected diagnostics: %+v", got)
	}
	src, got := analyze(`condition, ground`)
	assertOneConstructorDiag(t, src, got, "ground", "signalMonitor of ChangeSignal is typed by ChangeMonitor; cannot bind a value of type Station")
	src, got = analyze(`true, monitor`)
	assertOneConstructorDiag(t, src, got, "true", "signalCondition of ChangeSignal is an expression, typed by BooleanEvaluation; a value of type Boolean cannot bind it")
}

// A KerML `bool` or `expr` feature of a model-declared struct takes its position too.
func TestConstructorOfStructBindsItsExpressionFeatures(t *testing.T) {
	const model = `package P { struct M; struct N; struct CS { bool sc; feature sm : M; }
		struct ES { expr e; feature sm : M; }
		feature n : N; bool cond { true } %s }`
	analyze := func(decl string) (string, []diag.Diagnostic) {
		src := strings.Replace(model, "%s", decl, 1)
		var out []diag.Diagnostic
		for _, d := range analyzeAll(t, "ctor.kerml", src) {
			if d.Source == "type" {
				out = append(out, d)
			}
		}
		return src, out
	}
	for _, decl := range []string{
		`feature cs : CS = new CS(cond, new M());`,
		`feature cs : CS = new CS({ true }, new M());`,
		`feature es : ES = new ES(cond, new M());`,
		`feature es : ES = new ES({ 1 }, new M());`,
	} {
		if _, got := analyze(decl); len(got) != 0 {
			t.Errorf("%s: unexpected diagnostics: %+v", decl, got)
		}
	}
	src, got := analyze(`feature cs : CS = new CS(cond, n);`)
	assertOneConstructorDiag(t, src, got, "n", "sm of CS is typed by M; cannot bind a value of type N")
	// The value of an expression is not the expression: a Boolean binds no `bool`.
	src, got = analyze(`feature cs : CS = new CS(true, new M());`)
	assertOneConstructorDiag(t, src, got, "true", "sc of CS is an expression, typed by BooleanEvaluation; a value of type Boolean cannot bind it")
	src, got = analyze(`feature es : ES = new ES(1, new M());`)
	assertOneConstructorDiag(t, src, got, "1", "e of ES is an expression, typed by Evaluation; a value of type Natural cannot bind it")
	// An expression named is one whatever value it is given.
	if _, got := analyze(`expr supplied = { 5 }; feature es : ES = new ES(supplied, new M());`); len(got) != 0 {
		t.Errorf("unexpected diagnostics: %+v", got)
	}
	// Nothing bound leaves a required expression without its one evaluation.
	src, got = analyze(`struct One { bool condition[1]; } feature one : One = new One(null);`)
	assertOneConstructorDiag(t, src, got, "null", "condition of One: 0 value(s) bound to a feature with multiplicity lower bound 1")
}

// A `new` of a calculation is exactly of its type: the general one binds no feature typed by the special.
func TestConstructorExpressionFeatureTakesNoGeneralConstruction(t *testing.T) {
	const calcs = `calc def BaseCalc { in v : Integer; } calc def SpecialCalc :> BaseCalc;
		item def Holder { calc c : SpecialCalc; } calc general : BaseCalc; calc special : SpecialCalc; `
	for _, send := range []string{`new Holder(new SpecialCalc())`, `new Holder(special)`, `new Holder(general)`} {
		if got := constructorDiags(t, constructorModel(calcs+`send `+send+` to ground;`)); len(got) != 0 {
			t.Errorf("%s: unexpected diagnostics: %+v", send, got)
		}
	}
	src := constructorModel(calcs + `send new Holder(new BaseCalc()) to ground;`)
	assertOneConstructorDiag(t, src, constructorDiags(t, src), "new BaseCalc()", "c of Holder is an expression, typed by SpecialCalc; a value of type BaseCalc cannot bind it")
}

// Each member of a sequence bound to an expression feature is checked as one bound alone is.
func TestConstructorExpressionFeatureChecksEachSequenceMember(t *testing.T) {
	const calcs = `calc def BaseCalc { return : Integer; } calc def SpecialCalc :> BaseCalc;
		item def Holder { calc c : SpecialCalc; } item def Many { calc c : SpecialCalc[*]; } calc special : SpecialCalc; `
	const refused = "c of %s is an expression, typed by SpecialCalc; a value of type %s cannot bind it"
	for _, send := range []string{`new Many((special, special))`, `new Many(c = (special, new SpecialCalc()))`, `new Many(())`, `new Many(null)`} {
		if got := constructorDiags(t, constructorModel(calcs+`send `+send+` to ground;`)); len(got) != 0 {
			t.Errorf("%s: unexpected diagnostics: %+v", send, got)
		}
	}
	for _, c := range []struct{ send, at, typ, found string }{
		{`new Holder((special, 5))`, "5", "Holder", "Natural"},
		{`new Holder(c = (special, 5))`, "5", "Holder", "Natural"},
		{`new Many((special, "a"))`, `"a"`, "Many", "String"},
		{`new Many(c = (special, "a"))`, `"a"`, "Many", "String"},
		{`new Many((special, (special, 5)))`, "5", "Many", "Natural"},
		{`new Many((special, new BaseCalc()))`, "new BaseCalc()", "Many", "BaseCalc"},
	} {
		src := constructorModel(calcs + `send ` + c.send + ` to ground;`)
		assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, fmt.Sprintf(refused, c.typ, c.found))
	}
	// Two values report twice.
	if got := constructorDiags(t, constructorModel(calcs+`send new Many((1, 2)) to ground;`)); len(got) != 2 {
		t.Errorf("want one diagnostic a member, got %+v", got)
	}

	const model = `package P { private import ScalarValues::*; function BF { return : Boolean; } function SF { return : String; }
		struct Holder { expr e : BF[1]; } struct Many { expr e : BF[*]; } expr be : BF; expr se : SF; %s }`
	analyze := func(decl string) (string, []diag.Diagnostic) {
		src := strings.Replace(model, "%s", decl, 1)
		var out []diag.Diagnostic
		for _, d := range analyzeAll(t, "ctor.kerml", src) {
			if d.Source == "type" {
				out = append(out, d)
			}
		}
		return src, out
	}
	if _, got := analyze(`feature m = new Many((be, be)); feature l = new Many(e = (be, { true }));`); len(got) != 0 {
		t.Errorf("unexpected diagnostics: %+v", got)
	}
	for _, c := range []struct{ decl, at, found string }{
		{`feature m = new Many((be, se));`, "se", "SF"},
		{`feature m = new Many(e = (be, se));`, "se", "SF"},
		{`feature m = new Many((be, 5));`, "5", "Natural"},
		{`feature m = new Many(e = (be, (be, 5)));`, "5", "Natural"},
	} {
		src, got := analyze(c.decl)
		assertOneConstructorDiag(t, src, got, c.at, "e of Many is an expression, typed by BF; a value of type "+c.found+" cannot bind it")
	}
}

// An object-valued argument must conform to the feature's type, inherited through
// a redefinition or not, and a collection's count must fit its multiplicity.
// A general-typed feature may hold the special value; a `new` of it cannot.
func TestConstructorObjectAndCollectionArgumentsAreChecked(t *testing.T) {
	const report = `item def Report { item src : Telemetry; part where : Station; attribute tags : String[2..*]; attribute code : Integer[1]; }
		item def Sub :> Report { item :>> src; }
		item def Log :> Report { attribute :>> tags; }
		item def Special :> Telemetry; `
	silent := map[string]string{
		"feature":         report + `send new Report(where = ground) to ground;`,
		"constructor":     report + `send new Report(src = new Telemetry(1, "x", 2)) to ground;`,
		"special type":    report + `send new Report(src = new Special(1, "x", 2)) to ground;`,
		"general feature": report + `item general : Base; send new Report(src = general) to ground;`,
		"positional":      report + `send new Report(new Telemetry(1, "x", 2), ground, ("a", "b"), 1) to ground;`,
		"collection":      report + `send new Report(tags = ("a", "b", "c")) to ground;`,
		"reference count": report + `attribute names : String[*]; send new Report(tags = names) to ground;`,
		"redefined":       report + `send new Sub(src = new Telemetry(1, "x", 2)) to ground;`,
		"scalar feature":  report + `send new Report(code = frames) to ground;`,
	}
	for name, send := range silent {
		t.Run(name, func(t *testing.T) {
			if got := constructorDiags(t, constructorModel(send)); len(got) != 0 {
				t.Errorf("unexpected diagnostics: %+v", got)
			}
		})
	}
	reported := map[string]struct{ send, at, want string }{
		"feature":                        {send: report + `send new Report(src = ground) to ground;`, at: "ground", want: "src of Report is typed by Telemetry; cannot bind a value of type Station"},
		"positional":                     {send: report + `send new Report(ground) to ground;`, at: "ground", want: "src of Report is typed by Telemetry; cannot bind a value of type Station"},
		"constructor":                    {send: report + `send new Report(src = new Station()) to ground;`, at: "new Station()", want: "src of Report is typed by Telemetry; cannot bind a value of type Station"},
		"general constructor":            {send: report + `send new Report(src = new Base(1)) to ground;`, at: "new Base(1)", want: "src of Report is typed by Telemetry; cannot bind a value of type Base"},
		"positional general constructor": {send: report + `send new Report(new Base(1)) to ground;`, at: "new Base(1)", want: "src of Report is typed by Telemetry; cannot bind a value of type Base"},
		"literal":                        {send: report + `send new Report(where = 3) to ground;`, at: "3", want: "where of Report is typed by Station; cannot bind a value of type Natural"},
		"redefined":                      {send: report + `send new Sub(src = ground) to ground;`, at: "ground", want: "src of Sub is typed by Telemetry; cannot bind a value of type Station"},
		"object into scalar":             {send: report + `send new Report(code = ground) to ground;`, at: "ground", want: "code of Report is typed by Integer; cannot bind a value of type Station"},
		"constructed into scalar":        {send: report + `send new Report(code = new Station()) to ground;`, at: "new Station()", want: "code of Report is typed by Integer; cannot bind a value of type Station"},
		"positional object into scalar":  {send: `send new Telemetry(ground) to ground;`, at: "ground", want: "frames of Telemetry is typed by Integer; cannot bind a value of type Station"},
		"too few":                        {send: report + `send new Report(tags = "a") to ground;`, at: `"a"`, want: "tags of Report: 1 value(s) bound to a feature with multiplicity lower bound 2"},
		"too many":                       {send: report + `send new Report(code = (1, 2)) to ground;`, at: "(1, 2)", want: "code of Report: 2 value(s) bound to a feature with multiplicity upper bound 1"},
		"redefined too few":              {send: report + `send new Log(tags = "a") to ground;`, at: `"a"`, want: "tags of Log: 1 value(s) bound to a feature with multiplicity lower bound 2"},
		"positional too few":             {send: report + `send new Report(new Telemetry(1, "x", 2), ground, "a") to ground;`, at: `"a"`, want: "tags of Report: 1 value(s) bound to a feature with multiplicity lower bound 2"},
	}
	for name, c := range reported {
		t.Run(name, func(t *testing.T) {
			src := constructorModel(c.send)
			assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, c.want)
		})
	}
	t.Run("each element of a collection", func(t *testing.T) {
		got := constructorDiags(t, constructorModel(report+`send new Report(src = (ground, ground)) to ground;`))
		if len(got) != 2 {
			t.Fatalf("expected one diagnostic per element, got %+v", got)
		}
		for _, d := range got {
			if !strings.Contains(d.Message, "src of Report is typed by Telemetry; cannot bind a value of type Station") {
				t.Errorf("unexpected message %q", d.Message)
			}
		}
	})
}

// A label binds a public feature of the constructed type, an inherited library
// descriptor included; restated, it is still one feature.
func TestConstructorLabelMustNameConstructibleFeature(t *testing.T) {
	const solid = `item def Solid :> Telemetry { attribute :>> isSolid = false; } `
	const renamed = `item def Hollow :> Telemetry { attribute hollow redefines isSolid = false; } `
	silent := map[string]string{
		"restated":             solid + `send new Solid(frames = 1, isSolid = true) to ground;`,
		"restated positional":  solid + `send new Solid(true, 1, "x", 2) to ground;`,
		"renamed":              renamed + `send new Hollow(hollow = true) to ground;`,
		"inherited descriptor": `send new Telemetry(frames = 1, isSolid = true) to ground;`,
		"outside a send":       `item t : Telemetry = new Telemetry(isSolid = true);`,
	}
	for name, send := range silent {
		t.Run(name, func(t *testing.T) {
			if got := constructorDiags(t, constructorModel(send)); len(got) != 0 {
				t.Errorf("unexpected diagnostics: %+v", got)
			}
		})
	}
	reported := map[string]struct{ send, at, want string }{
		"descriptor twice": {send: `send new Telemetry(isSolid = true, Items::Item::isSolid = false) to ground;`, at: "Items::Item::isSolid", want: "isSolid of Telemetry is already bound by an earlier argument"},
		"renamed twice":    {send: renamed + `send new Hollow(hollow = true, Hollow::hollow = false) to ground;`, at: "Hollow::hollow", want: "hollow of Hollow is already bound by an earlier argument"},
	}
	for name, c := range reported {
		t.Run(name, func(t *testing.T) {
			src := constructorModel(c.send)
			assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, c.want)
		})
	}
}

// A constructed library type is checked like any other: its public features bind by
// position or label, its own before the ones it inherits.
func TestConstructorOfLibraryTypeIsChecked(t *testing.T) {
	silent := map[string]string{
		"no arguments":     `private import Items::*; item i : Item = new Item();`,
		"labelled feature": `private import AnalysisTooling::*; send new ToolExecution(toolName = "solver") to ground;`,
		"value type":       `private import MeasurementReferences::*; attribute r = new Rotation(isIntrinsic = true);`,
	}
	for name, send := range silent {
		t.Run(name, func(t *testing.T) {
			if got := constructorDiags(t, constructorModel(send)); len(got) != 0 {
				t.Errorf("unexpected diagnostics: %+v", got)
			}
		})
	}
	reported := map[string]struct{ send, at, want string }{
		"positional":   {send: `private import AnalysisTooling::*; send new ToolExecution("solver", "file:///solver", "extra") to ground;`, at: `"extra"`, want: "self of ToolExecution is typed by ToolExecution; cannot bind a value of type String"},
		"incompatible": {send: `private import AnalysisTooling::*; send new ToolExecution(toolName = 3) to ground;`, at: "3", want: "toolName of ToolExecution expects String, found Natural"},
		"value type":   {send: `private import MeasurementReferences::*; attribute r = new Rotation(isIntrinsic = "yes");`, at: `"yes"`, want: "isIntrinsic of Rotation expects Boolean, found String"},
	}
	for name, c := range reported {
		t.Run(name, func(t *testing.T) {
			src := constructorModel(c.send)
			assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, c.want)
		})
	}
}

// `x as T` is a T (KerML checkCastExpressionResultSpecialization) and either branch of a
// conditional may be the value bound, so each binds as it would written alone.
func TestConstructorCastAndConditionalArgumentsAreChecked(t *testing.T) {
	const decls = `calc def SpecialCalc { return : Integer; } item def Holder { calc c : SpecialCalc[*]; } calc special : SpecialCalc;
		item def Special :> Telemetry; item def Report { item src : Telemetry[*]; attribute code : Integer; }
		attribute def Size :> Integer; attribute def Other :> String; item def Sized { attribute z : Size; }
		item tm : Telemetry; item sp : Special; item base : Base; attribute text : String; attribute ratio : Real; attribute flag : Boolean; `
	for _, send := range []string{
		`new Report(base as Telemetry)`, `new Report((tm, sp as Telemetry))`, `new Report(code = ratio as Integer)`,
		`new Report(if flag ? tm else sp)`, `new Report(if flag ? tm else null)`, `new Report(code = if flag ? 1 else 2)`,
		`new Holder(if flag ? special else special)`,
		// A scalar among them binds by its scalar type, as one bound alone does.
		`new Size(if flag ? 4 else new Size(5))`, `new Size((4, new Size(5)))`, `new Size(4 as Natural)`,
		`new Sized(4 as Natural)`, `new Sized(frames)`, `new Sized(if flag ? frames else new Size(5))`,
	} {
		if got := constructorDiags(t, constructorModel(decls+`send `+send+` to ground;`)); len(got) != 0 {
			t.Errorf("%s: unexpected diagnostics: %+v", send, got)
		}
	}
	const object = "src of Report is typed by Telemetry; cannot bind a value of type "
	const expression = "c of Holder is an expression, typed by SpecialCalc; a value of type "
	for _, c := range []struct{ send, at, want string }{
		{`new Report(text as String)`, "text as String", object + "String"},
		{`new Report((tm, text as String))`, "text as String", object + "String"},
		{`new Report(src = text as String)`, "text as String", object + "String"},
		{`new Holder(text as String)`, "text as String", expression + "String"},
		{`new Holder((special, text as String))`, "text as String", expression + "String"},
		{`new Report(if flag ? tm else 5)`, "5", object + "Natural"},
		{`new Report(src = if flag ? ground else tm)`, "ground", object + "Station"},
		{`new Report((tm, if flag ? tm else ground))`, "ground", object + "Station"},
		{`new Report(if flag ? (tm, ground) else tm)`, "ground", object + "Station"},
		{`new Report(if flag ? tm else if flag ? tm else ground)`, "ground", object + "Station"},
		{`new Report(if flag ? tm else text as String)`, "text as String", object + "String"},
		{`new Report(code = if flag ? 1 else "a")`, `"a"`, "code of Report expects Integer, found String"},
		{`new Report(code = if flag ? 1 else new Other("b"))`, `new Other("b")`, "code of Report is typed by Integer; cannot bind a value of type Other"},
		{`new Sized(new Other("b"))`, `new Other("b")`, "z of Sized is typed by Size; cannot bind a value of type Other"},
		{`new Holder(if flag ? special else 5)`, "5", expression + "Natural"},
		{`new Holder(c = if flag ? 5 else special)`, "5", expression + "Natural"},
	} {
		src := constructorModel(decls + `send ` + c.send + ` to ground;`)
		assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, c.want)
	}
	// Each branch reports.
	if got := constructorDiags(t, constructorModel(decls+`send new Report(if flag ? ground else ground) to ground;`)); len(got) != 2 {
		t.Errorf("want one diagnostic a branch, got %+v", got)
	}

	const model = `package P { private import ScalarValues::*; function BF { return : Boolean; } function SF { return : String; }
		struct Many { expr e : BF[*]; } expr be : BF; expr se : SF; feature flag : Boolean; feature s : String; feature m = new Many(%s); }`
	for _, c := range []struct{ arg, at, found string }{
		{`if flag ? be else se`, "se", "SF"},
		{`e = if flag ? be else se`, "se", "SF"},
		{`(be, s as String)`, "s as String", "String"},
	} {
		src := strings.Replace(model, "%s", c.arg, 1)
		var got []diag.Diagnostic
		for _, d := range analyzeAll(t, "ctor.kerml", src) {
			if d.Source == "type" {
				got = append(got, d)
			}
		}
		assertOneConstructorDiag(t, src, got, c.at, "e of Many is an expression, typed by BF; a value of type "+c.found+" cannot bind it")
	}
}

// A scalar is checked where it is written: a literal refused bound alone is refused as a
// branch of a conditional or a member of a sequence.
func TestConstructorScalarBranchesAndMembersAreCheckedAlone(t *testing.T) {
	const decls = `item def Counts { attribute n : Integer[*]; } item def Count { attribute n : Natural; }
		attribute flag : Boolean; attribute ratio : Real; `
	for _, send := range []string{
		`new Counts(if flag ? 1 else 2)`, `new Counts((1, frames, -3))`, `new Counts((1, ratio))`,
		`new Count(if flag ? 1 else frames)`,
	} {
		if got := constructorDiags(t, constructorModel(decls+`send `+send+` to ground;`)); len(got) != 0 {
			t.Errorf("%s: unexpected diagnostics: %+v", send, got)
		}
	}
	const integer, natural = "n of Counts expects Integer, found Rational", "n of Count expects Natural, found Integer"
	for _, c := range []struct{ send, at, want string }{
		{`new Counts(1.5)`, "1.5", integer},
		{`new Counts(if flag ? 1 else 1.5)`, "1.5", integer},
		{`new Counts(n = if flag ? 1 else 1.5)`, "1.5", integer},
		{`new Counts(if flag ? 1 else (if flag ? 2 else 2.5))`, "2.5", integer},
		{`new Counts((1, 1.5))`, "1.5", integer},
		{`new Counts((1, (2, 1.5)))`, "1.5", integer},
		{`new Count(-1)`, "-1", natural},
		{`new Count(if flag ? 1 else -1)`, "-1", natural},
		{`new Count(n = if flag ? -1 else 1)`, "-1", natural},
	} {
		src := constructorModel(decls + `send ` + c.send + ` to ground;`)
		assertOneConstructorDiag(t, src, constructorDiags(t, src), c.at, c.want)
	}
}

// A cast to a type that only specializes a scalar is a value of that type:
// only a cast to a library scalar is checked as the scalar.
func TestConstructorCastToAnUnrelatedScalarSubtypeIsRefused(t *testing.T) {
	const decls = `enum def LevelA :> Integer { enum a1 = 1; } enum def LevelB :> Integer { enum b7 = 7; }
		attribute def Size :> Integer; attribute def Size2 :> Integer;
		item def Holder { attribute l : LevelA; } item def Holders { attribute l : LevelA[*]; }
		item def Sized { attribute z : Size; } item def SizedM { attribute z : Size[*]; }
		item def Plain { attribute i : Integer; } item def Count { attribute n : Natural; }
		attribute a : LevelA; attribute b : LevelB; attribute i : Integer; attribute sz : Size; attribute flag : Boolean; `
	for _, send := range []string{
		`new Holder(i as LevelA)`, `new Holder(i as Integer)`, `new Plain(b as LevelB)`, `new Plain((i as Size))`,
		`new Sized(i as Natural)`, `new Sized(i as Positive)`, `new Sized(4 as Natural)`, `new Size(4 as Natural)`,
		`new SizedM((sz, i as Natural, i as Size))`, `new Sized(if flag ? sz else i as Natural)`,
		// A scalar binds an enumeration feature, so the cast to one binds as the literal does.
		`new Holder(4)`, `new Holder(4 as Natural)`,
	} {
		if got := constructorDiags(t, constructorModel(decls+`send `+send+` to ground;`)); len(got) != 0 {
			t.Errorf("%s: unexpected diagnostics: %+v", send, got)
		}
	}
	for _, c := range []struct{ typ, bound, typed, cast string }{
		{"Holder", "a", "l of Holder is typed by LevelA", "LevelB"},
		{"Holders", "a", "l of Holders is typed by LevelA", "LevelB"},
		{"Sized", "sz", "z of Sized is typed by Size", "Size2"},
		{"Sized", "sz", "z of Sized is typed by Size", "LevelA"},
		{"SizedM", "sz", "z of SizedM is typed by Size", "Size2"},
		{"SizedM", "sz", "z of SizedM is typed by Size", "LevelA"},
		{"Count", "1", "n of Count is typed by Natural", "Size"},
		{"Size", "sz", "self of Size is typed by Size", "Size2"},
		{"Size", "sz", "self of Size is typed by Size", "LevelA"},
	} {
		at, want := "i as "+c.cast, c.typed+"; cannot bind a value of type "+c.cast
		forms := []string{at, "(" + at + ")", "if flag ? " + c.bound + " else " + at, "if flag ? " + at + " else " + c.bound}
		if c.typ == "Holders" || c.typ == "SizedM" {
			forms = append(forms, "("+c.bound+", "+at+")", "("+c.bound+", ("+at+", "+c.bound+"))")
		}
		for _, form := range forms {
			src := constructorModel(decls + `send new ` + c.typ + `(` + form + `) to ground;`)
			assertOneConstructorDiag(t, src, constructorDiags(t, src), at, want)
		}
	}
}

// A value of a type a union names, nested unions included, is a value of the union
// (KerML 1.1 §7.3.2.7); a value of the union is not one of a member.
func TestConstructorBindsAUnionMemberToAUnionTypedFeature(t *testing.T) {
	const decls = `package P { private import ScalarValues::*;
		datatype MyInt :> Integer; datatype Small :> MyInt; datatype MyReal :> Real; datatype Other :> String;
		datatype Num unions MyInt, MyReal; datatype Wide unions Num, Other; datatype LibNum unions Integer, Real;
		struct H { feature n : Num; } struct HS { feature n : Num[*]; } struct HW { feature n : Wide; }
		struct HL { feature n : LibNum; } struct HM { feature n : MyInt; }
		feature i : Integer; feature mi : MyInt; feature sm : Small; feature num : Num; feature o : Other;
		class CA; class CB; class CC; class CD; class Both :> CA, CC, CD;
		class T unions CA, CB intersects CC, CD; struct HT { feature t : T; }
		class A; class B; class C; class ABx :> A, B; class DAB differences A, B; class UD unions A, C differences A, B;
		class IAB intersects A, B; datatype Diff differences MyInt, MyReal;
		class UDC unions DAB, C; struct HUDC { feature n : UDC; } feature c : C;
		class DCA differences C, A; class UDD unions DAB, DCA; struct HUDD { feature n : UDD; }
		class UU unions UD, B; struct HUU { feature n : UU; } feature d : DAB;
		struct HDAB { feature n : DAB; } struct HUD { feature n : UD; } struct HIAB { feature n : IAB; } struct HD { feature n : Diff; }
		feature x : A = new ABx(); feature abx : ABx;
		datatype IR :> MyInt, MyReal; datatype Inter intersects MyInt, MyReal; datatype UI unions Inter, String;
		datatype NoInt differences Real, Integer; datatype XI :> NoInt intersects MyInt, MyReal;
		datatype XU :> NoInt unions MyInt, MyReal; datatype RI :> Real intersects MyInt, MyReal;
		datatype RU :> Real unions MyInt, MyReal; feature ir : IR;
		struct HUI { feature n : UI; } struct HXI { feature n : XI; } struct HXU { feature n : XU; }
		struct HRI { feature n : RI; } struct HRU { feature n : RU; }
		class I intersects A, B; class UI2 :> A unions I, C; feature ii : I;
		struct HUI2 { feature n : UI2; } struct HA { feature n : A; } struct HI { feature n : I; }
		class Sedan; class SUV; class Boat; class Vehicle unions Car, Boat;
		class Car :> Vehicle unions Sedan, SUV; feature sedan : Sedan; feature boat : Boat;
		struct Garage { feature v : Vehicle; } struct CarPark { feature c : Car; }
		datatype SA unions A, String; datatype D1; class CU unions D1, A; feature d1 : D1;
		struct HSA { feature v : SA; } struct HCU { feature v : CU; }
		feature ca : CA; feature both : Both; feature flag : Boolean; `
	diags := func(bind string) (string, []diag.Diagnostic) {
		src := decls + `feature r = ` + bind + `; }`
		var got []diag.Diagnostic
		for _, d := range analyzeAll(t, "ctor.kerml", src) {
			if d.Code == codeConstructorArgument {
				got = append(got, d)
			}
		}
		return src, got
	}
	for _, bind := range []string{
		`new H(mi)`, `new H(n = mi)`, `new H(i as MyInt)`, `new H(sm)`, `new H(num)`, `new H(if flag ? mi else i as MyInt)`,
		`new HS((mi, i as MyInt, sm))`, `new HW(mi)`, `new HW(i as MyInt)`, `new HW(num)`, `new HW(o)`, `new HL(i)`,
		`new HT(both)`, `new HT(new Both())`,
		`new HUDC(c)`, `new HUDC(new C())`, `new HUDC(new A())`, `new HUDD(new A())`, `new HUDD(new C())`,
		`new HUDC(d)`, `new HUU(abx)`,
		`new HIAB(new ABx())`, `new HIAB(abx)`, `new HDAB(new A())`, `new HUD(new A())`,
		`new HUI(ir)`, `new HRI(ir)`, `new HRU(mi)`,
		`new HUI2(new I())`, `new HUI2(ii)`, `new HA(new I())`, `new HA(ii)`,
		`new CarPark(sedan)`, `new CarPark(new Sedan())`, `new Garage(sedan)`, `new Garage(new Sedan())`,
		`new Garage(boat)`, `new HSA(new A())`, `new HSA(x)`, `new HSA("s")`, `new HCU(d1)`, `new HCU(new A())`,
	} {
		if _, got := diags(bind); len(got) != 0 {
			t.Errorf("%s: unexpected diagnostics: %+v", bind, got)
		}
	}
	const bound = `feature e : A = ii; feature w : Car = sedan; feature g : Vehicle = sedan; }`
	for _, d := range analyzeAll(t, "bind.kerml", decls+bound) {
		if d.Code == "binding-connector-type-conformance" {
			t.Errorf("%s: unexpected diagnostic: %+v", bound, d)
		}
	}
	for _, c := range []struct{ bind, at, want string }{
		{`new H("x")`, `"x"`, "n of H is typed by Num; cannot bind a value of type String"},
		{`new H(o)`, `o`, "n of H is typed by Num; cannot bind a value of type Other"},
		{`new H(i as Other)`, `i as Other`, "n of H is typed by Num; cannot bind a value of type Other"},
		{`new HS((mi, o))`, `o`, "n of HS is typed by Num; cannot bind a value of type Other"},
		{`new HM(num)`, `num`, "n of HM is typed by MyInt; cannot bind a value of type Num"},
		// A union that also intersects holds only the values every intersected type classifies.
		{`new HT(new CA())`, `new CA()`, "t of HT is typed by T; cannot bind a value of type CA"},
		{`new HT(ca)`, `ca`, "t of HT is typed by T; cannot bind a value of type CA"},
		// A value declared an A may be a B too, so only one made as an A is outside a difference's B.
		{`new HDAB(x)`, `x`, "n of HDAB is typed by DAB; cannot bind a value of type A"},
		{`new HDAB(new ABx() as A)`, `new ABx() as A`, "n of HDAB is typed by DAB; cannot bind a value of type A"},
		{`new HDAB(abx as A)`, `abx as A`, "n of HDAB is typed by DAB; cannot bind a value of type A"},
		{`new HDAB(new ABx())`, `new ABx()`, "n of HDAB is typed by DAB; cannot bind a value of type ABx"},
		{`new HUD(x)`, `x`, "n of HUD is typed by UD; cannot bind a value of type A"},
		{`new HUDC(x)`, `x`, "n of HUDC is typed by UDC; cannot bind a value of type A"},
		{`new HUU(x)`, `x`, "n of HUU is typed by UU; cannot bind a value of type A"},
		{`new HUU(c)`, `c`, "n of HUU is typed by UU; cannot bind a value of type C"},
		{`new HUDD(x)`, `x`, "n of HUDD is typed by UDD; cannot bind a value of type A"},
		{`new HUDD(c)`, `c`, "n of HUDD is typed by UDD; cannot bind a value of type C"},
		{`new HD(mi)`, `mi`, "n of HD is typed by Diff; cannot bind a value of type MyInt"},
		{`new HUI(mi)`, `mi`, "n of HUI is typed by UI; cannot bind a value of type MyInt"},
		// A composed type is one of every type it specializes, and NoInt holds no Integer.
		{`new HXI(ir)`, `ir`, "n of HXI is typed by XI; cannot bind a value of type IR"},
		{`new HXU(mi)`, `mi`, "n of HXU is typed by XU; cannot bind a value of type MyInt"},
		// A value of an intersection is one of each type it intersects, but an A alone is no I.
		{`new HI(new A())`, `new A()`, "n of HI is typed by I; cannot bind a value of type A"},
		// A union specializing the union that names it keeps its members, and only those.
		{`new CarPark(boat)`, `boat`, "c of CarPark is typed by Car; cannot bind a value of type Boat"},
		{`new CarPark(new Boat())`, `new Boat()`, "c of CarPark is typed by Car; cannot bind a value of type Boat"},
		// The base a union's kind implies is not asked of a member, which still must be one.
		{`new HSA(new B())`, `new B()`, "v of HSA is typed by SA; cannot bind a value of type B"},
		{`new HM(i as Num)`, `i as Num`, "n of HM is typed by MyInt; cannot bind a value of type Num"},
	} {
		src, got := diags(c.bind)
		assertOneConstructorDiag(t, src, got, c.at, c.want)
	}
}

// Types that intersect and subtract one another through a cycle are read once each.
func TestConstructorArgumentOfMutuallyComposedTypesTerminates(t *testing.T) {
	const src = `package P {
		class A intersects V, D; class B unions A, C; class C differences D, V;
		class D intersects C, V differences A, C; class V :> B;
		struct HA { feature n : A; }
		feature r = new HA(new V()); }`
	var got []string
	for _, d := range analyzeAll(t, "cycle.kerml", src) {
		if d.Code == codeConstructorArgument {
			got = append(got, d.Message)
		}
	}
	const want = "n of HA is typed by A; cannot bind a value of type V"
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Errorf("got %q, want one diagnostic containing %q", got, want)
	}
}

// A literal is exactly of its type, so an intersection one of whose types refuses it does too,
// by constructor and by feature value; a value only declared a MyReal is left to evaluation.
// A union or difference naming the intersection refuses the literal too; one with a type holding it does not.
func TestLiteralIsRefusedByAUnionOrDifferenceOfAnIntersectionRefusingIt(t *testing.T) {
	const src = `package P { private import ScalarValues::*;
		datatype MyInt :> Integer; datatype MyReal :> Real; datatype MyStr :> String;
		datatype IR :> MyInt, MyReal;
		datatype Inter intersects MyInt, MyReal; datatype SubInter :> Inter;
		datatype UI unions Inter, String; datatype DN differences Inter, MyStr;
		datatype USub unions SubInter, Boolean;
		datatype UR unions Inter, Real; datatype DR differences Real, MyStr;
		feature ir : IR = 3;
		feature a : UI = 2.5; feature b : DN = 2.5; feature c : USub = 2.5;
		feature d : UR = 2.5; feature e : DR = 2.5; feature f : UI = "s";
		feature g : UI = ir; feature h : USub = true; }`
	var got []string
	for _, d := range analyzeAll(t, "literal.kerml", src) {
		if d.Severity == diag.SeverityError {
			got = append(got, d.Message)
		}
	}
	want := []string{
		"cannot bind Rational value to a feature typed by UI",
		"cannot bind Rational value to a feature typed by DN",
		"cannot bind Rational value to a feature typed by USub",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A type a union has already refused is read again where an intersection names it beside that union.
func TestLiteralIsRefusedByAnIntersectionSharingATypeItsUnionRefused(t *testing.T) {
	const src = `package P { private import ScalarValues::*;
		datatype MyInt :> Integer; datatype MyReal :> Real;
		datatype Inter intersects MyInt, MyReal;
		datatype UI unions Inter, String; datatype U2 unions UI, MyInt;
		datatype X intersects U2, UI; datatype Y intersects UI, U2;
		feature a : X = 2.5; feature b : Y = 2.5; }`
	var got []string
	for _, d := range analyzeAll(t, "literal.kerml", src) {
		if d.Severity == diag.SeverityError {
			got = append(got, d.Message)
		}
	}
	want := []string{
		"cannot bind Rational value to a feature typed by X",
		"cannot bind Rational value to a feature typed by Y",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLiteralIsRefusedByAnIntersectionOneTypeRefuses(t *testing.T) {
	const src = `package P { private import ScalarValues::*;
		datatype MyInt :> Integer; datatype MyReal :> Real;
		datatype Inter intersects MyInt, MyReal; datatype SubInter :> Inter;
		struct HI { feature n : Inter; } struct HSub { feature n : SubInter; }
		feature mr : MyReal = 2.5;
		feature w : SubInter = 2.5; feature v : Inter = 2.5;
		feature r1 = new HSub(2.5); feature r2 = new HI(2.5);
		feature r3 = new HSub(mr); feature r4 = new HI(mr); }`
	var got []string
	for _, d := range analyzeAll(t, "literal.kerml", src) {
		if d.Code == codeConstructorArgument || d.Code == codeBindingConnectorTypeConformance {
			got = append(got, d.Message)
		}
	}
	want := []string{
		"cannot bind Rational value to a feature typed by SubInter",
		"cannot bind Rational value to a feature typed by Inter",
		"n of HSub is typed by SubInter; cannot bind a value of type Rational",
		"n of HI is typed by Inter; cannot bind a value of type Rational",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
