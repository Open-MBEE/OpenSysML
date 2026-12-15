package lsp

import (
	"context"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// Where a flow's payload names what it is typed by, subsets, redefines or references, completion offers
// the features the flow inherits, `payload` among them, whether or not a sibling flow parses. A payload's
// type is read with the payload in place, which redefines `payload` (KerML 8.3.4.9.5), so none is offered there.
func TestCompletionOffersPayloadToAFlowPayloadSpecialization(t *testing.T) {
	t.Parallel()
	const head = "package M { item def Fuel; part def P { part a { out o : Fuel; } part b { in i : Fuel; }\n"
	for _, tc := range []struct {
		name, body, marker string
		want               bool
	}{
		{"beside a sibling redefining flow", "flow f1 of q redefines payload : Fuel from a.o to b.i;\n flow f2 of :>> }", "f2 of :>> ", true},
		{"beside a sibling flow redefining payload itself", "flow q redefines payload : Fuel;\n flow of :>> }", " of :>> ", true},
		{"payload typing beside a sibling redefining flow", "flow f1 of q redefines payload : Fuel from a.o to b.i;\n flow f2 of p : }", "f2 of p : ", false},
		{"with no sibling", "flow f2 of :>> }", "of :>> ", true},
		{"before the ends", "flow f2 of :>> from a.o to b.i; }", "of :>> ", true},
		{"named payload", "flow f2 of p :>> ; }", "of p :>> ", true},
		{"keyword spelling", "flow f2 of p redefines ; }", "redefines ", true},
		{"second target", "flow f2 of p :> q, ; }", "q, ", true},
		{"subsetting", "flow f2 of :> }", "of :> ", true},
		{"reference subsetting", "flow f2 of ::> }", "of ::> ", true},
		{"message", "message of :>> }", "of :>> ", true},
		{"named payload before its type", "flow f2 of p :>>  : Fuel from a.o to b.i; }", "of p :>> ", true},
		{"unnamed flow before its ends", "flow of :>> from a.o to b.i; }", "of :>> ", true},
		{"unnamed flow before its end", "flow of :>> ; }", "of :>> ", true},
		{"at the end of the target a named payload redefines", "flow f2 of p :>> payload : Fuel from a.o to b.i; }", ":>> payload", true},
		{"after the target a named payload redefines", "flow f2 of p :>> payload, ; }", "payload, ", true},
		{"payload typing", "flow f2 of p : }", "of p : ", false},
		{"type of a payload that redefines it", "flow f2 of q redefines payload : ; }", "payload : ", false},
		{"type of a payload that subsets it", "flow f2 of q subsets payload : ; }", "payload : ", false},
		{"payload named as the feature it redefines", "flow f2 of payload :>>  from a.o to b.i; }", "of payload :>> ", true},
		{"type after a qualified target ending in a clause keyword", "flow f2 of q subsets Carry::default : ; }", "default : ", false},
		{"named payload of a flow whose body redefines payload", "flow f2 of p :>>  from a.o to b.i { item z :>> payload; } }", "of p :>> ", true},
		{"unnamed payload of a flow whose body redefines payload", "flow f2 of :>>  from a.o to b.i { item z :>> payload; } }", "of :>> ", true},
		{"payload named payload in a flow whose body redefines payload", "flow f2 of payload :>>  from a.o to b.i { item z :>> payload; } }", "of payload :>> ", true},
		{"subsetting in a flow whose body redefines payload", "flow f2 of p :>  from a.o to b.i { item z :>> payload; } }", "of p :> ", false},
		{"referencing in a flow whose body redefines payload", "flow f2 of ::>  from a.o to b.i { item z :>> payload; } }", "of ::> ", false},
		{"subsetting what the payload redefines", "flow f2 of p :>> payload :>  from a.o to b.i; }", "payload :> ", false},
		{"redefining what the flow's supertype redefines", "flow g of c2 :>> payload from a.o to b.i; flow f2 :> g of p :>>  from a.o to b.i; }", "of p :>> ", false},
		{"after a quoted name holding a semicolon", "flow 'f;2' of p :>>  from a.o to b.i; }", "of p :>> ", true},
		{"after a comment holding a brace", "flow f2 /* { */ of p :>>  from a.o to b.i; }", "of p :>> ", true},
		{"flow's own redefinition", "flow f2 :>> }", "f2 :>> ", false},
		{"after the ends", "flow f2 of p :>> payload from }", "from ", false},
		{"another usage", "item x :>> }", "x :>> ", false},
		{"partial name", "flow f2 of :>> pay }", ":>> pay", true},
		{"second type", "flow f2 of p : Fuel, ; }", "Fuel, ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := head + " " + tc.body + " }\n"
			if strings.Count(src, tc.marker) != 1 {
				t.Fatalf("marker %q is not unique in %q", tc.marker, src)
			}
			items := completionAt(t, src, tc.marker)
			if _, ok := items["payload"]; ok != tc.want {
				t.Errorf("payload offered = %t, want %t", ok, tc.want)
			}
			if _, ok := items["M"]; !ok {
				t.Error("the names in scope are no longer offered")
			}
		})
	}
}

// A usage being written is not offered as the feature it itself subsets, redefines or references, a
// flow's payload included; what the flow inherits still is.
func TestCompletionDoesNotOfferADeclarationToItself(t *testing.T) {
	t.Parallel()
	const head = "package M { item def Fuel; item base; part def P { part a { out o : Fuel; } part b { in i : Fuel; }\n"
	for _, tc := range []struct{ name, body, marker, self, kept string }{
		{"payload of an unnamed flow before its ends", "flow of p :>  from a.o to b.i; }", "of p :> ", "p", "payload"},
		{"payload of a named flow before its ends", "flow f2 of p :>  from a.o to b.i; }", "of p :> ", "p", "payload"},
		{"payload before the flow's end", "flow f2 of p :> ; }", "of p :> ", "p", "payload"},
		{"payload of an unterminated flow", "flow f2 of p :> }", "of p :> ", "p", "payload"},
		{"payload redefinition", "flow f2 of p :>>  from a.o to b.i; }", "of p :>> ", "p", "payload"},
		{"payload's second target", "flow of p :> payload,  from a.o to b.i; }", "payload, ", "p", "payload"},
		{"message payload", "message of p :>  from a to b; }", "of p :> ", "p", "payload"},
		{"flow", "flow g from a.o to b.i; flow f2 :> ; }", "f2 :> ", "f2", "g"},
		{"usage at package level", "} item x :>  ;", "x :> ", "x", "base"},
		{"usage in a part", "part y { item x :>  ; } }", "x :> ", "x", "y"},
		{"usage in an action", "action y { item x :>  ; } }", "x :> ", "x", "y"},
		{"keyword spelling", "item x subsets  ; }", "x subsets ", "x", "base"},
		{"redefinition", "item x :>>  ; }", "x :>> ", "x", "base"},
		{"second target", "item x :> base,  ; }", "base, ", "x", "base"},
		{"partial name", "item x :> ba; }", ":> ba", "x", "base"},
		{"unterminated", "item x :> }", "x :> ", "x", "base"},
		{"quoted name", "item 'x y' :>  ; }", "'x y' :> ", "x y", "base"},
		{"short name", "item <s> x :>  ; }", "x :> ", "s", "base"},
		{"usage with a multiplicity", "item x [1] :>  ; }", "x [1] :> ", "x", "base"},
		{"usage nested in a redefining usage", "part y { item x :>> x { item z :>  ; } } }", "z :> ", "z", "x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := completionAt(t, head+" "+tc.body+" }\n", tc.marker)
			if _, ok := items[tc.self]; ok {
				t.Errorf("%s is offered to itself", tc.self)
			}
			if _, ok := items[tc.kept]; !ok {
				t.Errorf("%s is no longer offered", tc.kept)
			}
		})
	}
}

// Elsewhere a usage is offered by its name: as a type, in its own value, in its body and to its siblings.
func TestCompletionOffersADeclarationOutsideItsOwnTargets(t *testing.T) {
	t.Parallel()
	const head = "package M { item def Fuel; part def P {\n"
	for _, tc := range []struct{ name, body, marker string }{
		{"a sibling's target", "item x; item z :> ; }", "z :> "},
		{"a later statement", "item x :> z; item z; ref r = ; }", "r = "},
		{"its own type", "item x : ; }", "x : "},
		{"a payload's own type", "flow f2 of x : ; }", "of x : "},
		{"a type after its own target", "item x :> y : ; }", "y : "},
		{"its own value", "attribute x : Fuel = ; }", "Fuel = "},
		{"its own body", "part x : Fuel {  } }", "Fuel { "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := completionAt(t, head+" "+tc.body+" }\n", tc.marker)["x"]; !ok {
				t.Error("x is no longer offered")
			}
		})
	}
}

// The flow a payload is written in is no declaration being written at the payload's target, and a
// qualified name still reaches the feature of the usage's own name.
func TestCompletionOffersOtherElementsAtADeclarationsTargets(t *testing.T) {
	t.Parallel()
	const head = "package M { item def Fuel; part def Parent { item x; }\n"
	for _, tc := range []struct{ name, body, marker, want string }{
		{"namesake through a qualified name", "part c : Parent { item x :>> Parent::  ; }", "Parent::", "x"},
		{"flow of an unnamed payload", "part def P { flow supply of :>>  }", "of :>> ", "supply"},
		{"flow of an unnamed payload before its ends", "part def P { flow supply of :>>  from a.o to b.i; }", "of :>> ", "supply"},
		{"message of an unnamed payload", "part def P { message m of :>>  }", "of :>> ", "m"},
		{"flow of a named payload", "part def P { flow supply of p :>>  }", "of p :>> ", "supply"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := completionAt(t, head+" "+tc.body+" }\n", tc.marker)[tc.want]; !ok {
				t.Errorf("%s is not offered", tc.want)
			}
		})
	}
}

// The payload being written is found in its own document: a feature the flow inherits from another
// one, declared at an offset inside this statement, is still offered and the payload still is not.
func TestCompletionKeepsAnotherDocumentsFeatureForAPayload(t *testing.T) {
	t.Parallel()
	const src, marker = "part def P { flow f : L::Carry of p :>  ; }\n", "of p :> "
	cursor := strings.Index(src, marker) + len(marker)
	lib := "package L { flow def Carry {"
	lib += strings.Repeat(" ", cursor-2-len(lib)) + "item cargo; } }\n"
	ws := model.NewWorkspace()
	s := NewServer(ws)
	ws.Open(uri.File("/tmp/lib.sysml").FsPath(), []byte(lib), 1)
	name := uri.File("/tmp/main.sysml").FsPath()
	ws.Open(name, []byte(src), 1)
	list, err := completions(t, s, context.Background(), &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
			Position:     offsetToPosition([]byte(src), cursor),
		},
	})
	if err != nil {
		t.Fatalf("Completion err = %v", err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["cargo"] {
		t.Error("the inherited cargo is not offered")
	}
	if labels["p"] {
		t.Error("the payload is offered to itself")
	}
}

// A flow's end owns the feature it names, which completion offers after a chain through the end, as
// it offers the flow's own implied features after a chain through the flow.
func TestCompletionOffersTheFeatureAFlowEndOwns(t *testing.T) {
	t.Parallel()
	const head = "package M { item def Fuel; part def P { part a { out o : Fuel; } part b { in i : Fuel; }\n" +
		" flow f of Fuel from a.o to b.i;\n"
	for _, tc := range []struct{ name, body, marker, want string }{
		{"source", "ref x :> f.source.; }", "f.source.", "o"},
		{"target", "ref x :> f.target.; }", "f.target.", "i"},
		{"flow source", "ref x :> f.; }", ":> f.", "source"},
		{"flow payload", "ref x :> f.; }", ":> f.", "payload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := completionAt(t, head+" "+tc.body+" }\n", tc.marker)[tc.want]; !ok {
				t.Errorf("%s is not offered", tc.want)
			}
		})
	}
}
