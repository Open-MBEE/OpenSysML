package lsp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// At the target of each specialization spelling, in each kind of scope, a usage is not offered to
// itself, with or without a feature of its name that its owner inherits, and its siblings are.
func TestCompletionAtADeclarationsOwnTargets(t *testing.T) {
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
						src := sc.open + form.decl + "; item after; } }\n"
						items := completionAt(t, src, form.decl)
						if _, ok := items["x"]; ok {
							t.Error("x is offered to itself")
						}
						for _, want := range []string{"sib", "after"} {
							if _, ok := items[want]; !ok {
								t.Errorf("%s is not offered", want)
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
					src := fmt.Sprintf("%s%s%s item after; } }\n", sc.open, form.decl, form.rest)
					items := completionAt(t, src, form.decl)
					if _, ok := items[form.self]; ok && form.self != "" {
						t.Errorf("%s is offered to itself", form.self)
					}
					// A feature the flow's body redefines is one a redefinition may name and a subsetting may not.
					hidden := strings.Contains(form.rest, ":>> payload") && op != ":>>" && op != "redefines"
					for _, want := range []string{"payload", "a", "after", form.flow} {
						_, ok := items[want]
						switch {
						case want == "payload" && hidden && ok:
							t.Errorf("payload is offered, which the flow no longer has")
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
	const open = "package M { item def Fuel; flow def Carry { item <cg> cargo; }\n" +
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
					decl := sh.flow + pl.text
					src := open + sh.before + decl + sh.rest + "\n item after; } }\n"
					items := completionAt(t, src, decl)
					for _, name := range []string{"payload", "c2", "z", "cargo", "cg", "extra", "f", "g", "h", "a", "sib", "after", "source", "target"} {
						if name == pl.self {
							continue
						}
						_, offered := items[name]
						// A model with an error either way is not checked past it, so nothing vouches for the name.
						if resolves, checked := resolvesAfter(src, decl, name); offered != resolves && (checked || offered) {
							t.Errorf("%s offered = %t, resolves = %t", name, offered, resolves)
						}
					}
				})
			}
		}
	}
}

// resolvesAfter reports whether name, written in src after marker, names an element there and brings
// no error the sibling `after` written there does not, and whether `after` leaves the model free of errors.
func resolvesAfter(src, marker, name string) (resolves, checked bool) {
	at := strings.Index(src, marker) + len(marker)
	errorsWith := func(name string) (codes []string, unresolved bool) {
		ws := model.NewWorkspace()
		ws.Open("/tmp/resolves.sysml", []byte(src[:at]+name+src[at:]), 1)
		for _, d := range ws.Diagnostics("/tmp/resolves.sysml") {
			if d.Severity != diag.SeverityError {
				continue
			}
			codes = append(codes, d.Code)
			unresolved = unresolved || d.Code == "unresolved" && d.Span.Offset <= at+len(name) && at <= d.Span.End()
		}
		slices.Sort(codes)
		return codes, unresolved
	}
	codes, unresolved := errorsWith(name)
	base, _ := errorsWith("after")
	return !unresolved && slices.Equal(codes, base), len(base) == 0
}

func TestCompletionAtADeclarationsTargetQuotesAName(t *testing.T) {
	const open = "package M { item def Fuel; flow def Carry { item 'z;w'; }\n" +
		" part def P { part a { out o : Fuel; } part b { in i : Fuel; } item 'z;w' : Fuel;\n"
	for _, decl := range []string{"item x :> ", "item x : Fuel :> ", "flow f : Carry of x :>> ", "flow f : Carry of x :> "} {
		t.Run(decl, func(t *testing.T) {
			item, offered := completionAt(t, open+decl+";\n } }\n", decl)["z;w"]
			if text, _ := item.InsertText.Get(); !offered || text != "'z;w'" {
				t.Errorf("`z;w` offered = %t, inserted as %q, want 'z;w'", offered, text)
			}
		})
	}
}

func TestCompletionAtABarePayloadOffersWhatResolves(t *testing.T) {
	const open = "package M { item def Fuel; flow def Carry { item <cg> cargo; }\n" +
		" part def P { part a { out o : Fuel; } part b { in i : Fuel; } item sib;\n"
	for _, c := range []struct{ decl, rest string }{
		{"flow f : Carry of ", " from a.o to b.i;"},
		{"flow f of ", " from a.o to b.i;"},
		{"flow f : Carry of ", ";"},
		{"flow : Carry of ", " from a.o to b.i;"},
		{"message f : Carry of ", " from a to b;"},
		{"flow f : Carry of ", " from a.o to b.i { item z; }"},
	} {
		t.Run(c.decl+c.rest, func(t *testing.T) {
			src := open + c.decl + c.rest + "\n item after; } }\n"
			items := completionAt(t, src, c.decl)
			for _, name := range []string{"payload", "cargo", "cg", "Fuel", "z", "a", "sib", "after", "nosuch"} {
				_, offered := items[name]
				if resolves, checked := resolvesAfter(src, c.decl, name); offered != resolves && (checked || offered) {
					t.Errorf("%s offered = %t, resolves = %t", name, offered, resolves)
				}
			}
		})
	}
}
