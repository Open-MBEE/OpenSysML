package lsp

import (
	"strings"
	"testing"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// Whatever a usage is offered to subset, redefine or reference is accepted there under strict conformance:
// per kind of usage, operator and position, a qualified name's last segment and a second target included.
func TestCompletionAtAUsagesTargetOffersWhatStrictValidationAccepts(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel; attribute def Level;\n" +
		" abstract flow def Carry { item <cg> cargo; }\n" +
		" abstract flow def Haul { end src; end dst; item reserve; }\n" +
		" part def Hull { item inh; out item inhOut; in item inhIn; attribute level : Level; }\n" +
		" part def P :> Hull { part a { out o : Fuel; } part b { in i : Fuel; }\n" +
		" item sib; out item sibOut; in item sibIn; attribute mass; action act; port pt;\n" +
		" flow g from a.o to b.i { ref item extra : Fuel; }\n"
	const ends = " from a.o to b.i;"
	positions := []struct{ before, after, rest string }{
		{"item y ", "", ";"},
		{"part y ", "", ";"},
		{"attribute y ", "", ";"},
		{"action y ", "", ";"},
		{"port y ", "", ";"},
		{"ref item y ", "", ";"},
		{"in item y ", "", ";"},
		{"out item y ", "", ";"},
		{"item y : Fuel ", "", ";"},
		{"part y : P ", "", ";"},
		{"item y ", "inh, ", ";"},
		{"item y ", "M::P::", ";"},
		{"item y ", "M::", ";"},
		{"item y ", "Base::", ";"},
		{"out item y ", "M::", ";"},
		{"out item y ", "M::P::", ";"},
		{"in item y ", "M::P::", ";"},
		{"flow f of x ", "M::", ends},
		{"flow f of x ", "M::P::", ends},
		{"item y ", "Parts::Part::", ";"},
		{"part n : Hull { item y ", "", "; }"},
		{"part n : Hull { out item y ", "", "; }"},
		{"part n : Hull { in item y ", "", "; }"},
		{"part n : Hull { attribute y ", "", "; }"},
		{"flow f of x ", "", ends},
		{"flow f of ", "", ends},
		{"flow f of x ", "inh, ", ends},
		{"flow f : Carry of x ", "", ends},
		{"flow f : Carry of q ", "Carry::", ends},
		{"flow f : Haul of ", "", ends},
		{"flow f : Haul of q ", "payload, ", " : Fuel" + ends},
		{"flow f references g of x ", "", ends},
		{"flow f ::> g of ", "", ends},
		{"message m of x ", "", " from a to b;"},
	}
	// Each kind of usage against the members of each library definition a usage kind implies.
	for _, kind := range []string{"item", "part", "attribute", "action", "port", "ref item", "occurrence"} {
		for _, library := range []string{"Items::Item::", "Parts::Part::", "Actions::Action::", "Ports::Port::",
			"Occurrences::Occurrence::", "Base::Anything::", "Performances::Performance::", "Objects::Object::"} {
			if kind == "item" && library == "Parts::Part::" {
				continue // listed above
			}
			positions = append(positions, struct{ before, after, rest string }{kind + " y ", library, ";"})
		}
	}
	for _, pos := range positions {
		for _, op := range []string{":>", ":>>", "::>"} {
			if op == "::>" && strings.HasSuffix(pos.after, ", ") {
				continue // a usage references one feature, so a second has no target to take
			}
			decl := pos.before + op + " " + pos.after
			t.Run(decl, func(t *testing.T) {
				t.Parallel()
				src := open + decl + pos.rest + "\n item later; } }\n"
				at := strings.Index(src, decl) + len(decl)
				for name, item := range completionAt(t, src, decl) {
					text := name
					if inserted, ok := item.InsertText.Get(); ok {
						text = inserted
					}
					if item.Kind == protocol.CompletionItemKindKeyword || strings.HasSuffix(text, "::") {
						continue
					}
					ws := model.NewWorkspace(model.WithConformanceMode(diag.ConformanceStrict))
					ws.Open("/tmp/audit.sysml", []byte(src[:at]+text+src[at:]), 1)
					for _, d := range ws.Diagnostics("/tmp/audit.sysml") {
						if d.Severity == diag.SeverityError {
							t.Errorf("%s is offered, and accepted: %s: %s", name, d.Code, d.Message)
						}
					}
				}
			})
		}
	}
}

// A definition after a qualifier is the next segment of the name, so the features it holds stay
// within reach of the list, whatever direction the usage or payload has.
func TestCompletionAtAUsagesQualifiedTargetOffersADefinitionToQualifyWith(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel;\n part def Hull { item inh; out item inhOut; }\n" +
		" part def P :> Hull { part a { out o : Fuel; } part b { in i : Fuel; }\n "
	const ends = " from a.o to b.i;"
	for _, pos := range []struct{ decl, rest string }{
		{"item y :>> M::", ";"}, {"item y :> M::", ";"}, {"out item y :>> M::", ";"},
		{"flow f of x :>> M::", ends}, {"flow f of x :> M::", ends},
	} {
		t.Run(pos.decl, func(t *testing.T) {
			src := open + pos.decl + pos.rest + " } }\n"
			labels := completionAt(t, src, pos.decl)
			for _, name := range []string{"P", "Hull"} {
				item, ok := labels[name]
				if text, _ := item.InsertText.Get(); !ok || text != name+"::" {
					t.Errorf("%s is offered = %v, inserting %q; want %s::", name, ok, text, name)
				}
			}
			if _, ok := completionAt(t, strings.Replace(src, "M::", "M::Hull::", 1), strings.Replace(pos.decl, "M::", "M::Hull::", 1))["inh"]; !ok &&
				!strings.Contains(pos.decl, "out ") {
				t.Errorf("inh is not offered after M::Hull::")
			}
		})
	}
}

// A usage named as a feature its owner inherits is offered that feature to redefine: only the
// redefinition frees the name.
func TestCompletionAtAUsageNamedAsAnInheritedFeatureOffersItToRedefine(t *testing.T) {
	t.Parallel()
	const src = "package M { item def Fuel;\n part def A { item x : Fuel; item other : Fuel; }\n" +
		" part c : A { item x :>> ; } }\n"
	labels := completionAt(t, src, "item x :>> ")
	if _, ok := labels["x"]; !ok {
		t.Errorf("x is not offered")
	}
	for _, name := range []string{"other", "subparts", "timeSlices", "snapshots", "this", "that"} {
		if _, ok := labels[name]; ok {
			t.Errorf("%s is offered, and leaves x a duplicate of the inherited name", name)
		}
	}
}

// A payload naming no more than a type is offered what the flow's owner inherits beside the
// flow's own features, whatever multiplicity leads it.
func TestCompletionAtABarePayloadOffersWhatTheOwnerInherits(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel;\n abstract flow def Carry { ref item <cg> cargo : Fuel; }\n" +
		" part def Hull { item inh : Fuel; }\n" +
		" part def P :> Hull { part a { out o : Fuel; } part b { in i : Fuel; }\n "
	for _, decl := range []string{
		"flow f : Carry of ", "flow f : Carry of [1] ", "flow f : Carry of [0..*] ",
		"message m : Carry of ", "message m : Carry of [1] ", "message m : Carry of [0..*] ",
	} {
		t.Run(decl, func(t *testing.T) {
			rest := " from a.o to b.i;"
			if strings.HasPrefix(decl, "message") {
				rest = " from a to b;"
			}
			src := open + decl + rest + " } }\n"
			labels := completionAt(t, src, decl)
			at := strings.Index(src, decl) + len(decl)
			for _, name := range []string{"inh", "cargo", "cg"} {
				if _, ok := labels[name]; !ok {
					t.Errorf("%s is not offered", name)
				}
				ws := model.NewWorkspace(model.WithConformanceMode(diag.ConformanceStrict))
				ws.Open("/tmp/bare.sysml", []byte(src[:at]+name+src[at:]), 1)
				for _, d := range ws.Diagnostics("/tmp/bare.sysml") {
					if d.Severity == diag.SeverityError {
						t.Errorf("%s is accepted: %s: %s", name, d.Code, d.Message)
					}
				}
			}
		})
	}
}

// After a dot the target ends a feature chain, which a subsetting may follow to a feature its usage
// does not access by itself; each name offered there validates, and a redefinition is offered none.
func TestCompletionAtAUsagesChainedTargetOffersWhatTheChainReaches(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel;\n part def Tank { private item hid : Fuel; item vis : Fuel; }\n" +
		" part def P { part tank : Tank;\n "
	for _, pos := range []struct {
		decl string
		vis  bool
	}{
		{"item y :> tank.", true}, {"item y subsets tank.", true}, {"ref item y ::> tank.", true},
		{"item y :>> tank.", false}, {"item y redefines tank.", false},
	} {
		t.Run(pos.decl, func(t *testing.T) {
			src := open + pos.decl + "; } }\n"
			labels := completionAt(t, src, pos.decl)
			if _, ok := labels["vis"]; ok != pos.vis {
				t.Errorf("vis is offered = %v, want %v", ok, pos.vis)
			}
			for name := range labels {
				if errs := strictErrors(strings.Replace(src, pos.decl, pos.decl+name, 1)); len(errs) > 0 {
					t.Errorf("%s is offered but reports %v", name, errs)
				}
			}
		})
	}
}
