package lsp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// strictErrors returns the errors strict conformance reports on src.
func strictErrors(src string) []string {
	ws := model.NewWorkspace(model.WithConformanceMode(diag.ConformanceStrict))
	ws.Open("/tmp/audit.sysml", []byte(src), 1)
	var out []string
	for _, d := range ws.Diagnostics("/tmp/audit.sysml") {
		if d.Severity == diag.SeverityError {
			out = append(out, d.Code+": "+d.Message)
		}
	}
	return out
}

// At a flow's or message's payload, in its body and at an item beside it, the names of the model that
// are offered as a usage's target are the ones strict conformance accepts there: per operator and
// cursor shape, after a qualifier included.
func TestCompletionAtAFlowsUsageTargetOffersTheNamesStrictValidationAccepts(t *testing.T) {
	const open = "package Delivery { item def Fuel;\n" +
		" flow def Carry { end a; end b; ref item payload; ref item fuelReserve : Fuel; ref item coolant : Fuel; ref item q : Fuel; }\n" +
		" part def Pump { item base : Fuel; action a { out o : Fuel; } action b { in i : Fuel; }\n "
	names := []string{"a", "b", "f", "base", "payload", "fuelReserve", "coolant", "q", "w", "o", "i", "z", "p"}
	type shape struct{ before, after, rest string }
	var shapes []shape
	for _, kw := range []struct{ word, ends string }{{"flow", " from a.o to b.i"}, {"message", " from a to b"}} {
		head := kw.word + " f"
		shapes = append(shapes,
			shape{head + " : Carry of ", "", kw.ends + ";"},
			shape{head + " : Carry of q ", "", kw.ends + ";"},
			shape{head + " : Carry of q ", "", " : Fuel" + kw.ends + ";"},
			shape{head + " : Carry of q ", "Carry::", " : Fuel" + kw.ends + ";"},
			shape{head + " : Carry of q ", "Delivery::Pump::", " : Fuel" + kw.ends + ";"},
			shape{head + " of q ", "", " : Fuel" + kw.ends + ";"},
			shape{head + " of p :>> payload : Fuel" + kw.ends + " { item z ", "", "; item w : Fuel; }"},
			shape{head + " : Carry of p redefines payload : Fuel" + kw.ends + " { item z ", "", "; item w : Fuel; }"},
			shape{head + " : Carry of p redefines payload : Fuel" + kw.ends + " { item z ", "Carry::", "; item w : Fuel; }"},
			shape{head + " : Carry" + kw.ends + " { item z ", "", "; item w : Fuel; }"},
			shape{head + kw.ends + " { item z ", "", "; item w : Fuel; }"},
		)
	}
	shapes = append(shapes,
		shape{"item z ", "", ";"},
		shape{"item z ", "Carry::", ";"},
		shape{"item z ", "Delivery::", ";"},
		shape{"item z ", "Delivery::Pump::", ";"},
		shape{"flow f : Carry from a.o to b.i; item z ", "", ";"},
	)
	for _, sh := range shapes {
		for _, op := range []string{":>", ":>>", "subsets", "redefines", "::>"} {
			decl := sh.before + op + " " + sh.after
			t.Run(decl, func(t *testing.T) {
				t.Parallel()
				src := open + decl + sh.rest + "\n } }\n"
				at := strings.Index(src, decl) + len(decl)
				// A message typed by a flow definition with ends of its own is refused at its header whatever
				// it names, as the pilot refuses it ("Cannot have more than two ends"); the names are graded apart.
				all, strictErrors := strictErrors, strictErrors
				if strings.HasPrefix(sh.before, "message f : Carry") {
					strictErrors = func(src string) []string {
						return slices.DeleteFunc(all(src), func(e string) bool { return strings.HasPrefix(e, "connector-ends: f has 4 ends") })
					}
				}
				offered := map[string]bool{}
				for name, item := range completionAt(t, src, decl) {
					text := name
					if inserted, ok := item.InsertText.Get(); ok {
						text = inserted
					}
					if item.Kind == protocol.CompletionItemKindKeyword || strings.HasSuffix(text, "::") {
						continue
					}
					offered[text] = true
					if errs := strictErrors(src[:at] + text + src[at:]); len(errs) > 0 {
						t.Errorf("%s is offered, and accepted: %s", name, strings.Join(errs, "; "))
					}
				}
				// A usage is no target of its own. The pilot refuses a varying usage's reference to a constant
				// end ("Subsetting/redefining feature must be constant if subsetted/redefined feature is constant").
				fields := strings.Fields(sh.before)
				own := fields[len(fields)-1]
				constantEnd := op == "::>" && strings.Contains(sh.before, ": Carry") && strings.Contains(sh.before, "{")
				for _, name := range names {
					if name == own || constantEnd && (name == "a" || name == "b") {
						continue
					}
					if !offered[name] && len(strictErrors(src[:at]+name+src[at:])) == 0 {
						t.Errorf("%s is accepted, and not offered", name)
					}
				}
			})
		}
	}
}

// After a flow definition's qualifier at a payload, the members offered are the ones strict conformance
// accepts: no library member whose name an action and an item both pass on is among them.
func TestCompletionAtAFlowPayloadsQualifiedTargetOffersNoNameInheritedTwice(t *testing.T) {
	const open = "package Delivery { item def Fuel;\n" +
		" flow def Carry { end a; end b; ref item payload; ref item fuelReserve : Fuel; ref item coolant : Fuel; ref item q : Fuel; }\n" +
		" part def Pump { item base : Fuel; action a { out o : Fuel; } action b { in i : Fuel; }\n "
	const decl = "flow f : Carry of q :> Carry::"
	src := open + decl + " : Fuel from a.o to b.i;\n } }\n"
	at := strings.Index(src, decl) + len(decl)
	labels := completionAt(t, src, decl)
	var conflicting []string
	for _, sym := range completionMembersOf(t, src, "Delivery::Carry") {
		errs := strictErrors(src[:at] + sym + src[at:])
		if len(errs) == 0 {
			continue
		}
		if strings.HasPrefix(errs[0], "name-conflict") {
			conflicting = append(conflicting, sym)
		}
		if _, ok := labels[sym]; ok {
			t.Errorf("%s is offered, and accepted: %s", sym, strings.Join(errs, "; "))
		}
	}
	// The members the pushed head offered there, each refused once accepted.
	for _, name := range strings.Fields("assignments controls decisionTransitions decisions differencesOf done " +
		"enclosedPerformances forLoops forks ifSubactions incomingTransferSort innerSpaceDimension intersectionsOf " +
		"isClosed isDispatch isInstant isRunToCompletion joins loops merges outerSpaceDimension payloadNum self start " +
		"subactions subperformances terminateSubactions thisPerformance transitions unionsOf whileLoops") {
		if !slices.Contains(conflicting, name) {
			t.Errorf("%s is not refused for a name inherited twice", name)
		}
	}
	for _, name := range []string{"fuelReserve", "coolant", "payload"} {
		if _, ok := labels[name]; !ok {
			t.Errorf("%s is not offered", name)
		}
	}
}

// completionMembersOf names the members of the type fqn in src.
func completionMembersOf(t *testing.T, src, fqn string) []string {
	t.Helper()
	ws := model.NewWorkspace()
	ws.Open("/tmp/audit.sysml", []byte(src), 1)
	found := ws.LookupQualified(fqn)
	if len(found) != 1 {
		t.Fatalf("%s is declared %d times, want once", fqn, len(found))
	}
	sym := found[0]
	var out []string
	for _, member := range ws.MembersOf(sym.Scope, sym) {
		out = append(out, member.Name)
	}
	return out
}

// At the 35 payload and body positions of testdata/payload_end_positions, each a document with `|` at
// the cursor, neither end of the flow definition is offered where strict conformance refuses it.
func TestCompletionAtAPayloadOffersNoEndStrictValidationRefuses(t *testing.T) {
	const dir = "testdata/payload_end_positions"
	files, err := filepath.Glob(filepath.Join(dir, "*.cursor.txt"))
	if err != nil || len(files) != 35 {
		t.Fatalf("%d cursor documents (%v), want 35", len(files), err)
	}
	library, err := os.ReadFile(filepath.Join(dir, "valid-cross-flow-anon.library.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".cursor.txt"), func(t *testing.T) {
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			before, after, ok := strings.Cut(string(content), "|")
			if !ok {
				t.Fatal("no cursor")
			}
			// Accepting an offer replaces the name the cursor stands before.
			after = strings.TrimLeft(after, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_")
			if strings.HasPrefix(filepath.Base(file), "valid-cross-flow-anon") {
				after += "\n" + string(library)
			}
			labels := completionAt(t, before+after, before)
			if len(labels) == 0 {
				t.Fatal("nothing is offered")
			}
			for _, end := range []string{"a", "b"} {
				if _, ok := labels[end]; !ok {
					continue
				}
				if errs := strictErrors(before + end + after); len(errs) > 0 {
					t.Errorf("%s is offered, and accepted: %s", end, strings.Join(errs, "; "))
				}
			}
		})
	}
}
