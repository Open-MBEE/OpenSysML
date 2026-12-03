package lsp

import (
	"testing"

	"go.lsp.dev/protocol"
)

// Accepting an offer replaces the whole name the cursor is in or before, quoted or qualified, so no
// tail of the name written there is left behind the accepted one. A qualifier stands for the first
// segment alone, so it leaves the member written after it.
func TestCompletionEditReplacesTheWholeWrittenName(t *testing.T) {
	const head = "package X {\n\tpackage In { item def Deep; }\n\tpackage Out { item def Deep; }\n\titem def Fuel;\n\titem ext : Fuel;\n\titem spare : Fuel;\n\tpart pa;\n}\npackage User {\n" +
		"\tprivate alias e for X::ext;\n\tpart def P {\n\t\tprivate alias 'cargo::main' for X::ext;\n" +
		"\t\tpart pa; part a { out o; } part b { in i; }\n\t\t"
	const tail = "\n\t}\n}\n"
	for _, c := range []struct {
		name, before, after, label, replaced, text string
	}{
		{"alias before a qualified name", "flow f of x :>> ", "X::ext from a.o to b.i;", "e", "X::ext", "e"},
		{"qualifier before a qualified name", "flow f of x :>> ", "X::ext from a.o to b.i;", "X", "X::", "X::"},
		{"qualifier before a basic name", "part c :> ", "pa;", "X", "", "X::"},
		{"qualifier before a quoted name", "flow f of x :>> ", "'cargo::main' from a.o to b.i;", "X", "", "X::"},
		{"quoted alias before a quoted name", "flow f of x :>> ", "'cargo::main' from a.o to b.i;", "cargo::main", "'cargo::main'", "'cargo::main'"},
		{"alias before a quoted name", "flow f of x :>> ", "'cargo::main' from a.o to b.i;", "e", "'cargo::main'", "e"},
		{"quoted alias inside a quoted name", "flow f of x :>> 'cargo", "::main' from a.o to b.i;", "cargo::main", "'cargo::main'", "'cargo::main'"},
		{"member within a qualified name", "flow f of x :>> X::e", "xt from a.o to b.i;", "spare", "ext", "spare"},
		{"member at a segment start", "flow f of x :>> X::", "ext from a.o to b.i;", "spare", "ext", "spare"},
		{"name before a qualified name in a usage", "part c :> ", "X::pa;", "pa", "X::pa", "pa"},
		{"package before a qualified type", "item m : ", "X::Fuel;", "User", "X", "User"},
		{"package within a qualified type", "item m : X", "::Fuel;", "User", "X", "User"},
		{"package within a basic type", "item m : Fu", "el;", "X", "Fuel", "X"},
		{"type after a qualifier", "item m : X::Fu", ";", "Fuel", "Fu", "Fuel"},
		{"package within a three-part type", "item m : X::I", "n::Deep;", "Out", "In", "Out"},
		{"package before the middle of a three-part type", "item m : X::", "In::Deep;", "Out", "In", "Out"},
		{"qualifier inside a quoted name", "flow f of x :>> 'cargo", "::main' from a.o to b.i;", "X", "'cargo::main'", "X::"},
		{"package inside a quoted type", "item m : 'cargo", "::main';", "X", "'cargo::main'", "X"},
		{"qualifier within a basic name", "part c :> p", "a;", "X", "p", "X::"},
		{"name within a basic name", "part c :> p", "a;", "pa", "pa", "pa"},
		{"name in an empty slot", "part c :> ", " ;", "pa", "", "pa"},
		{"keyword before a name", "", "part c;", "private", "part", "private"},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := head + c.before
			src := before + c.after + tail
			item, ok := completionAt(t, src, before)[c.label]
			if !ok {
				t.Fatalf("%s is not offered", c.label)
			}
			edit, ok := item.TextEdit.(*protocol.TextEdit)
			if !ok {
				t.Fatalf("%s carries the edit %#v, want a text edit", c.label, item.TextEdit)
			}
			from, to := positionToOffset([]byte(src), edit.Range.Start), positionToOffset([]byte(src), edit.Range.End)
			if from > len(before) || to < len(before) || from > to {
				t.Fatalf("%s replaces [%d,%d), which does not hold the cursor at %d", c.label, from, to, len(before))
			}
			if got := src[from:to]; got != c.replaced || edit.NewText != c.text {
				t.Errorf("%s replaces %q with %q, want %q with %q", c.label, got, edit.NewText, c.replaced, c.text)
			}
		})
	}
}
