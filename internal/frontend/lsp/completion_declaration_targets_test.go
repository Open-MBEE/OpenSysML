package lsp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// At the target of each specialization spelling, in each kind of scope, a usage is not offered to
// itself, with or without a feature of its name that its owner inherits. Its siblings are, but
// to a redefinition, which names an inherited feature only (KerML 8.3.3.3.6).
func TestCompletionAtADeclarationsOwnTargets(t *testing.T) {
	t.Parallel()
	scopes := []struct{ name, open string }{
		{"package", "package M { item sib; "},
		{"part definition", "package M { part def P { item sib; "},
		{"part usage", "package M { part pp { item sib; "},
		{"action definition", "package M { action def A { item sib; "},
		{"specializing definition", "package M { part def Base { item x; } part def P :> Base { item sib; "},
		{"typed usage", "package M { part def Base { item x; } part pp : Base { item sib; "},
	}
	ops := []string{":>", "subsets", ":>>", "redefines", "::>", "references"}
	for _, sc := range scopes {
		for _, kind := range []string{"item", "part", "attribute", "action", "ref item", "in item"} {
			for _, op := range ops {
				for _, form := range []struct{ name, decl string }{
					{"first target", kind + " x " + op + " "},
					{"second target", kind + " x " + op + " sib, "},
					{"partial name", kind + " x " + op + " si"},
					{"after a multiplicity", kind + " x [1] " + op + " "},
				} {
					t.Run(strings.Join([]string{sc.name, kind, op, form.name}, "/"), func(t *testing.T) {
						t.Parallel()
						// A usage takes a sibling whose kind's type its own kind takes.
						sibling := "item"
						if kind == "attribute" || kind == "action" {
							sibling = kind
						}
						open := strings.NewReplacer("item sib;", sibling+" sib;", "item x;", sibling+" x;").Replace(sc.open)
						src := open + form.decl + "; " + sibling + " later; } }\n"
						items := completionAt(t, src, form.decl)
						redefining := op == ":>>" || op == "redefines"
						// The x its owner inherits is what a redefinition names; the x being written never is.
						inherits := strings.Contains(sc.open, "item x;")
						if _, ok := items["x"]; ok != (redefining && inherits) {
							t.Errorf("x offered = %t", ok)
						}
						for _, sibling := range []string{"sib", "later"} {
							if _, ok := items[sibling]; ok == redefining {
								t.Errorf("%s offered = %t", sibling, ok)
							}
						}
					})
				}
			}
		}
	}
}

// At a payload's targets a flow or message offers what it has, its inherited `payload` and itself
// included, and never the payload being written, in each scope and for each spelling.
func TestCompletionAtAPayloadsOwnTargets(t *testing.T) {
	t.Parallel()
	const ends = "part a { out o; } part b { in i; } "
	scopes := []struct{ name, open string }{
		{"part definition", "package M { part def P { " + ends},
		{"part usage", "package M { part pp { " + ends},
		{"action definition", "package M { action def A { " + ends},
	}
	for _, sc := range scopes {
		for _, op := range []string{":>", "subsets", ":>>", "redefines", "::>", "references"} {
			for _, form := range []struct{ name, decl, rest, self, flow string }{
				{"named flow, named payload", "flow f of x " + op + " ", "from a.o to b.i;", "x", "f"},
				{"named flow, named payload, no ends", "flow f of x " + op + " ", ";", "x", "f"},
				{"named flow, unnamed payload", "flow f of " + op + " ", "from a.o to b.i;", "", "f"},
				{"named flow, unnamed payload, no ends", "flow f of " + op + " ", ";", "", "f"},
				{"unnamed flow, named payload", "flow of x " + op + " ", "from a.o to b.i;", "x", ""},
				{"unnamed flow, unnamed payload", "flow of " + op + " ", "from a.o to b.i;", "", ""},
				{"message, named payload", "message m of x " + op + " ", "from a to b;", "x", "m"},
				{"message, unnamed payload", "message m of " + op + " ", "from a to b;", "", "m"},
				{"second target", "flow f of x " + op + " payload, ", "from a.o to b.i;", "x", "f"},
				{"partial name", "flow f of x " + op + " pay", " from a.o to b.i;", "x", "f"},
				{"payload after a multiplicity", "flow f of x [1] " + op + " ", "from a.o to b.i;", "x", "f"},
				{"payload named payload", "flow f of payload " + op + " ", "from a.o to b.i;", "", "f"},
				{"flow whose body redefines payload", "flow f of x " + op + " ", "from a.o to b.i { item z :>> payload; }", "x", "f"},
				{"payload named payload, body redefines payload", "flow f of payload " + op + " ", "from a.o to b.i { item z :>> payload; }", "", "f"},
				{"unnamed payload, body redefines payload", "flow f of " + op + " ", "from a.o to b.i { item z :>> payload; }", "", "f"},
				{"typed flow", "flow f : Flows::Flow of x " + op + " ", "from a.o to b.i;", "x", "f"},
			} {
				t.Run(strings.Join([]string{sc.name, op, form.name}, "/"), func(t *testing.T) {
					t.Parallel()
					src := fmt.Sprintf("%s%s%s item later; } }\n", sc.open, form.decl, form.rest)
					items := completionAt(t, src, form.decl)
					if _, ok := items[form.self]; ok && form.self != "" {
						t.Errorf("%s is offered to itself", form.self)
					}
					// A feature the flow's body redefines is one a redefinition may name and a subsetting may not.
					hidden := strings.Contains(form.rest, ":>> payload") && op != ":>>" && op != "redefines"
					// A redefinition names a member of the flow's declared type, as strict conformance requires.
					refused := form.name == "typed flow" && (op == ":>>" || op == "redefines")
					for _, want := range []string{"payload", "a", "later", form.flow} {
						_, ok := items[want]
						at := strings.Index(src, form.decl) + len(form.decl)
						switch {
						case want == "payload" && hidden && ok:
							t.Errorf("payload is offered, which the flow no longer has")
						case want != "payload" && want != "" && refused:
							if errs := strictErrors(src[:at] + want + " " + src[at:]); ok || len(errs) == 0 {
								t.Errorf("%s offered = %t, strict conformance reports %v", want, ok, errs)
							}
						case want == "payload" && hidden, want == "", ok:
						default:
							t.Errorf("%s is not offered", want)
						}
					}
				})
			}
		}
	}
}

// At a payload's targets a name is offered exactly when writing it there resolves: per spelling, for a
// flow whose body or supertype redefines or subsets `payload`, that inherits it twice, or that is typed.
func TestCompletionAtAPayloadsTargetsOffersWhatResolves(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel; abstract flow def Carry { item <cg> cargo; }\n" +
		" part def P { part a { out o : Fuel; } part b { in i : Fuel; } item sib;\n"
	shapes := []struct{ name, before, flow, rest string }{
		{"plain", "", "flow f", " from a.o to b.i;"},
		{"no ends", "", "flow f", ";"},
		{"body redefines", "", "flow f", " from a.o to b.i { item z :>> payload; }"},
		{"body subsets", "", "flow f", " from a.o to b.i { item z :> payload; }"},
		{"supertype redefines", "flow g of c2 :>> payload from a.o to b.i;\n", "flow f :> g", " from a.o to b.i;"},
		{"references a flow", "flow g of c2 :>> payload from a.o to b.i;\n", "flow f references g", " from a.o to b.i;"},
		{"references a flow with a body", "flow g from a.o to b.i { ref item extra : Fuel; }\n", "flow f references g", " from a.o to b.i;"},
		{"reference-subsets a flow with a body", "flow g from a.o to b.i { ref item extra : Fuel; }\n", "flow f ::> g", " from a.o to b.i;"},
		{"subsets a flow with a body", "flow g from a.o to b.i { ref item extra : Fuel; }\n", "flow f :> g", " from a.o to b.i;"},
		{"references a typed flow", "flow g : Carry of c2 :>> cargo from a.o to b.i;\n", "flow f ::> g", " from a.o to b.i;"},
		{"inherited twice", "flow g of c2 :>> payload from a.o to b.i; flow h from a.o to b.i;\n", "flow f :> g, h", " from a.o to b.i;"},
		{"typed", "", "flow f : Carry", " from a.o to b.i;"},
		{"unnamed flow", "", "flow", " from a.o to b.i;"},
		{"message", "", "message f", " from a to b;"},
	}
	for _, sh := range shapes {
		for _, op := range []string{":>", "subsets", ":>>", "redefines", "::>", "references"} {
			for _, pl := range []struct{ name, self, text string }{
				{"named", "x", " of x " + op + " "},
				{"unnamed", "", " of " + op + " "},
				{"named payload", "payload", " of payload " + op + " "},
				{"second target", "x", " of x " + op + " sib, "},
				{"after a redefinition", "x", " of x :>> payload " + op + " "},
				{"after a multiplicity", "x", " of x [1] " + op + " "},
			} {
				t.Run(strings.Join([]string{sh.name, op, pl.name}, "/"), func(t *testing.T) {
					t.Parallel()
					decl := sh.flow + pl.text
					src := open + sh.before + decl + sh.rest + "\n item later; } }\n"
					items := completionAt(t, src, decl)
					for _, name := range []string{"payload", "c2", "z", "cargo", "cg", "extra", "f", "g", "h", "a", "sib", "later", "source", "target", "Fuel", "Carry", "P"} {
						if name == pl.self {
							continue
						}
						_, offered := items[name]
						// A model with an error either way is not checked past it, so nothing vouches for the name.
						resolves, checked := resolvesAfter(src, decl, name, false)
						if resolves && !offered {
							// A name that resolves is still left out where strict conformance refuses it.
							resolves, _ = resolvesAfter(src, decl, name, true)
						}
						if offered != resolves && (checked || offered) {
							t.Errorf("%s offered = %t, resolves = %t", name, offered, resolves)
						}
					}
				})
			}
		}
	}
}

// resolvesAfter reports whether name, written in src after marker, names an element there and brings
// no error the sibling `later` written there does not, and whether `later` leaves the model free of errors.
func resolvesAfter(src, marker, name string, strict bool) (resolves, checked bool) {
	at := strings.Index(src, marker) + len(marker)
	errorsWith := func(name string) (codes []string, unresolved bool) {
		mode := diag.ConformanceDefault
		if strict {
			mode = diag.ConformanceStrict
		}
		ws := model.NewWorkspace(model.WithConformanceMode(mode))
		ws.Open("/tmp/resolves.sysml", []byte(src[:at]+name+src[at:]), 1)
		for _, d := range ws.Diagnostics("/tmp/resolves.sysml") {
			// Strictly, the payload answers for what is reported of it, not of a later usage naming it.
			if d.Severity != diag.SeverityError || strict && d.Span.Offset > at+len(name) {
				continue
			}
			codes = append(codes, d.Code)
			unresolved = unresolved || d.Code == "unresolved" && d.Span.Offset <= at+len(name) && at <= d.Span.End()
		}
		slices.Sort(codes)
		return codes, unresolved
	}
	codes, unresolved := errorsWith(name)
	// What strict conformance adds for the name is measured against the sibling under the default mode.
	strict = false
	base, _ := errorsWith("later")
	// The name may also settle an error of the sibling's: a payload redefining `payload` keeps that name for the flow's body.
	clean, rest := len(base) == 0, base
	for _, code := range codes {
		at, found := slices.BinarySearch(rest, code)
		if !found {
			return false, clean
		}
		rest = slices.Delete(rest, at, at+1)
	}
	return !unresolved, clean
}

// Every declared element offered at a target, the library's included, validates once accepted: none
// a supertype keeps private and none of another direction.
func TestCompletionAtATargetOffersOnlyWhatValidates(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel; abstract flow def Carry { item <cg> cargo; }\n" +
		" part def Base { item inherited; }\n" +
		" part def P :> Base { part a { out o : Fuel; } part b { in i : Fuel; } item sib;\n" +
		" flow g from a.o to b.i { ref item extra : Fuel; }\n"
	for _, c := range []struct{ decl, rest string }{
		{"flow f references g of x :>> ", " from a.o to b.i;"},
		{"flow f references g of x :> ", " from a.o to b.i;"},
		{"flow f ::> g of x ::> ", " from a.o to b.i;"},
		{"flow f ::> g of redefines ", " from a.o to b.i;"},
		{"flow f of x :>> ", " from a.o to b.i;"},
		{"flow f of x :> ", " from a.o to b.i;"},
		{"flow f : Carry of ", " from a.o to b.i;"},
		{"flow f of ", " from a.o to b.i;"},
		{"message m4 of ", " from a to b;"},
		{"message m4 of x :> ", " from a to b;"},
		{"message m4 of x :>> ", " from a to b;"},
		{"item y :> ", ";"},
		{"item y ::> ", ";"},
		{"item y :>> ", ";"},
		{"part y redefines ", ";"},
		{"attribute y :>> ", ";"},
		{"attribute y :> ", ";"},
		{"action y :> ", ";"},
		{"part y : P :> ", ";"},
		{"action y :>> ", ";"},
		{"ref item y redefines ", ";"},
		{"in item y :>> ", ";"},
		{"part n : Base { item y :>> ", "; }"},
		{"part n : Base { item y :> ", "; }"},
	} {
		t.Run(c.decl, func(t *testing.T) {
			t.Parallel()
			src := open + c.decl + c.rest + "\n item later; } }\n"
			at := strings.Index(src, c.decl) + len(c.decl)
			checked := 0
			for name, item := range completionAt(t, src, c.decl) {
				if item.Kind == protocol.CompletionItemKindKeyword || item.Kind == protocol.CompletionItemKindModule {
					continue
				}
				text := name
				if inserted, ok := item.InsertText.Get(); ok {
					text = inserted
				}
				checked++
				ws := model.NewWorkspace()
				ws.Open("/tmp/validates.sysml", []byte(src[:at]+text+src[at:]), 1)
				for _, d := range ws.Diagnostics("/tmp/validates.sysml") {
					if d.Severity == diag.SeverityError {
						t.Errorf("%s is offered, and accepted: %s", name, d.Message)
					}
				}
			}
			if checked == 0 {
				t.Error("nothing is offered")
			}
		})
	}
}

// A library feature a flow or message inherits is no target where naming it fails: one its
// library keeps private, or an `in` or `out` the redefining payload does not restate.
func TestCompletionAtATargetOffersNoUnusableLibraryFeature(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel;\n part def P { part a { out o : Fuel; } part b { in i : Fuel; }\n" +
		" flow g from a.o to b.i { ref item extra : Fuel; }\n"
	private := []string{
		"thisConnection", "instant", "instantNum", "seBeforeNum", "teAfterNum",
		"delivering", "moving", "pushing", "sending",
	}
	directed := []string{"sourceEvent", "targetEvent"}
	var cases []struct {
		decl, rest string
		gone       []string
	}
	add := func(decl, rest string, gone ...[]string) {
		cases = append(cases, struct {
			decl, rest string
			gone       []string
		}{decl, rest, slices.Concat(gone...)})
	}
	for _, owner := range []string{"flow f references g of ", "flow f ::> g of ", "flow f references g of x ", "flow f ::> g of x "} {
		for _, op := range []string{":> ", "subsets ", "::> "} {
			add(owner+op, " from a.o to b.i;", private)
		}
		for _, op := range []string{":>> ", "redefines "} {
			add(owner+op, " from a.o to b.i;", private, directed)
		}
	}
	add("message m4 of ", " from a to b;", private)
	add("message m4 of x :> ", " from a to b;", private)
	add("message m4 of x :>> ", " from a to b;", private, directed)
	add("flow f of ", " from a.o to b.i;", private)
	for _, c := range cases {
		t.Run(c.decl, func(t *testing.T) {
			t.Parallel()
			items := completionAt(t, open+c.decl+c.rest+"\n } }\n", c.decl)
			if _, offered := items["extra"]; strings.Contains(c.decl, " g ") && !offered {
				t.Error("extra is not offered")
			}
			for _, name := range c.gone {
				if _, offered := items[name]; offered {
					t.Errorf("%s is offered", name)
				}
			}
		})
	}
}

// A redefinition is offered no `in` or `out` feature it does not restate, inherited by what is
// around it or declared there; a subsetting, or a usage of that direction, is (KerML 8.3.3.3.8).
func TestCompletionAtARedefinitionOffersNoOtherDirection(t *testing.T) {
	t.Parallel()
	const open = "package M { part def Hull { out item inhOut; }\n" +
		" part def P :> Hull { part a { out o; } part b { in i; } out item sibOut; item plain;\n"
	// A typed usage's member redefines a member of that type alone, as strict conformance requires.
	for _, c := range []struct {
		decl, rest          string
		inhOut, sibOut, own bool
	}{
		{"flow f of x :>> ", " from a.o to b.i;", false, false, true},
		{"flow f of redefines ", " from a.o to b.i;", false, false, true},
		{"message m of x :>> ", " from a to b;", false, false, true},
		{"part n : Hull { item y :>> ", "; }", false, false, false},
		{"part n : Hull { out item y :>> ", "; }", true, false, false},
		{"flow f of x :> ", " from a.o to b.i;", true, true, true},
		{"part n : Hull { item y :> ", "; }", true, true, true},
	} {
		t.Run(c.decl, func(t *testing.T) {
			t.Parallel()
			items := completionAt(t, open+c.decl+c.rest+"\n } }\n", c.decl)
			for name, want := range map[string]bool{"inhOut": c.inhOut, "sibOut": c.sibOut, "plain": c.own} {
				if _, offered := items[name]; offered != want {
					t.Errorf("%s offered = %t", name, offered)
				}
			}
		})
	}
}

// A usage subsets or references a feature it sees and redefines one its owner inherits: no
// definition is offered there, a sibling to no redefinition, and a package as `M::` (KerML 8.3.3.3.6).
func TestCompletionAtAUsagesTargetOffersNoDefinition(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel; part def Hull { item inh; }\n" +
		" part def P :> Hull { part a { out o; } part b { in i; } item sib; item <sn> shortsib;\n"
	siblings, inherited, definitions := []string{"sib", "shortsib", "sn", "a"}, []string{"inh"}, []string{"Fuel", "Hull", "P"}
	for _, c := range []struct {
		decl          string
		offered, gone [][]string
	}{
		{"item y :> ", [][]string{siblings, inherited}, [][]string{definitions}},
		{"part y ::> ", [][]string{siblings, inherited}, [][]string{definitions}},
		{"attribute y subsets ", nil, [][]string{siblings, inherited, definitions}},
		{"item y : Fuel :> ", [][]string{siblings, inherited}, [][]string{definitions}},
		{"item y :> sib, ", [][]string{siblings, inherited}, [][]string{definitions}},
		{"flow f of x :> ", [][]string{siblings, inherited}, [][]string{definitions}},
		{"flow f references ", nil, [][]string{siblings, inherited, definitions}},
		{"item y :>> ", [][]string{inherited}, [][]string{siblings, definitions}},
		{"part y redefines ", [][]string{inherited}, [][]string{siblings, definitions}},
		{"ref item y [1] redefines ", [][]string{inherited}, [][]string{siblings, definitions}},
		{"item y : Fuel :>> ", [][]string{inherited}, [][]string{siblings, definitions}},
		{"item y :>> inh, ", [][]string{inherited}, [][]string{siblings, definitions}},
		{"part n : Hull { item y :>> ", [][]string{inherited}, [][]string{siblings, definitions}},
		{"part n : Hull { item y :> ", [][]string{siblings, inherited, {"n"}}, [][]string{definitions}},
		{"flow f of x :>> ", [][]string{siblings, inherited}, [][]string{definitions}},
		{"item def D :> ", [][]string{definitions}, nil},
		{"part def D specializes Fuel, ", [][]string{definitions}, nil},
	} {
		t.Run(c.decl, func(t *testing.T) {
			t.Parallel()
			items := completionAt(t, open+c.decl+";"+strings.Repeat(" }", strings.Count(c.decl, "{"))+"\n } }\n", c.decl)
			for _, name := range slices.Concat(c.offered...) {
				if _, offered := items[name]; !offered {
					t.Errorf("%s is not offered", name)
				}
			}
			for _, name := range slices.Concat(c.gone...) {
				if _, offered := items[name]; offered {
					t.Errorf("%s is offered", name)
				}
			}
			want := "M::"
			if strings.Contains(c.decl, " def ") {
				want = ""
			}
			if text, _ := items["M"].InsertText.Get(); text != want {
				t.Errorf("M inserted as %q, want %q", text, want)
			}
		})
	}
}

func TestCompletionAtADeclarationsTargetQuotesAName(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel; abstract flow def Carry { item 'z;w'; }\n" +
		" part def P { part a { out o : Fuel; } part b { in i : Fuel; } item 'z;w' : Fuel;\n"
	for _, decl := range []string{"item x :> ", "item x : Fuel :> ", "flow f : Carry of x :>> ", "flow f : Carry of x :> "} {
		t.Run(decl, func(t *testing.T) {
			t.Parallel()
			item, offered := completionAt(t, open+decl+";\n } }\n", decl)["z;w"]
			if text, _ := item.InsertText.Get(); !offered || text != "'z;w'" {
				t.Errorf("`z;w` offered = %t, inserted as %q, want 'z;w'", offered, text)
			}
		})
	}
}

func TestCompletionAtABarePayloadOffersWhatResolves(t *testing.T) {
	t.Parallel()
	const open = "package M { item def Fuel; abstract flow def Carry { item <cg> cargo; }\n" +
		" part def P { part a { out o : Fuel; } part b { in i : Fuel; } item sib;\n"
	for _, c := range []struct{ decl, rest string }{
		{"flow f : Carry of ", " from a.o to b.i;"},
		{"flow f of ", " from a.o to b.i;"},
		{"flow f : Carry of ", ";"},
		{"flow : Carry of ", " from a.o to b.i;"},
		{"message f : Carry of ", " from a to b;"},
		{"flow f : Carry of ", " from a.o to b.i { item z; }"},
		{"flow f : Carry of [1] ", " from a.o to b.i;"},
		{"flow f : Carry of [0..*] ", " from a.o to b.i;"},
		{"message f : Carry of [1] ", " from a to b;"},
	} {
		t.Run(c.decl+c.rest, func(t *testing.T) {
			t.Parallel()
			src := open + c.decl + c.rest + "\n item later; } }\n"
			items := completionAt(t, src, c.decl)
			for _, name := range []string{"payload", "cargo", "cg", "Fuel", "z", "a", "sib", "later", "nosuch"} {
				_, offered := items[name]
				if resolves, checked := resolvesAfter(src, c.decl, name, false); offered != resolves && (checked || offered) {
					t.Errorf("%s offered = %t, resolves = %t", name, offered, resolves)
				}
			}
		})
	}
}
