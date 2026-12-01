package lsp

import (
	"fmt"
	"strings"
	"testing"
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
					for _, want := range []string{"payload", "a", "after", form.flow} {
						if _, ok := items[want]; !ok && want != "" {
							t.Errorf("%s is not offered", want)
						}
					}
				})
			}
		}
	}
}
