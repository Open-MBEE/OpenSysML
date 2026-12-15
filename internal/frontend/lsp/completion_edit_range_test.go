package lsp

import (
	"slices"
	"strings"
	"testing"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Accepting an offer replaces the whole name the cursor is in or before, quoted or qualified, so no
// tail of the name written there is left behind the accepted one. A qualifier stands for the first
// segment alone, so it leaves the member written after it.
func TestCompletionEditReplacesTheWholeWrittenName(t *testing.T) {
	t.Parallel()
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
		{"keyword before a keyword", "", "part c;", "private", "", "private "},
		{"clause keyword before a flow's from", "flow f of ", "from a.o to b.i;", "default", "", "default "},
		{"name before a flow's from", "flow f of ", "from a.o to b.i;", "pa", "", "pa "},
		{"package before a flow's from", "flow f of ", "from a.o to b.i;", "X", "", "X "},
		{"clause keyword within a word before a flow's from", "flow f of de", " from a.o to b.i;", "default", "de", "default"},
		{"package before a keyword", "item m : ", "default 1;", "User", "", "User "},
		{"qualifier before a flow's from", "flow f of x :>> ", "from a.o to b.i;", "X", "", "X::"},
		{"name before a space and a flow's from", "flow f of ", " from a.o to b.i;", "pa", "", "pa"},
		{"clause keyword before a space and a flow's from", "flow f of ", " from a.o to b.i;", "default", "", "default"},
		{"chain member before a flow's to", "flow f from a.", "to b.i;", "o", "", "o "},
		{"chain member before a space and a flow's to", "flow f from a.", " to b.i;", "o", "", "o"},
		{"name before a semicolon", "part c : ", ";", "User", "", "User"},
		{"name before a body", "part c : ", "{ }", "User", "", "User"},
		{"member spelled as a keyword", "flow f of x :>> X::", "default from a.o to b.i;", "spare", "default", "spare"},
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

// Where a declaration names its type or what it specializes, the grammar takes a name, so no keyword
// is offered there but the clauses an unnamed flow payload may open with; elsewhere the keywords stay.
func TestCompletionKeywordsAtADeclarationsTarget(t *testing.T) {
	t.Parallel()
	const head = "package X {\n\titem def Fuel;\n\titem ext : Fuel;\n\tpart pa;\n}\npackage User {\n" +
		"\tpart def Q { part 'my part'; }\n\tpart def P :> Q {\n\t\tprivate alias 'cargo::main' for X::ext;\n" +
		"\t\tpart pa; part a { out o; } part b { in i; }\n\t\t"
	const tail = "\n\t}\n}\n"
	for _, c := range []struct {
		name, before, after string
		keywords            string
	}{
		{"redefinition in a flow payload", "flow f of x :>> ", "'cargo::main' from a.o to b.i;", ""},
		{"redefinition inside a quoted name", "flow f of x :>> 'cargo", "::main' from a.o to b.i;", ""},
		{"subsetting in a flow payload", "flow f of x :> ", " from a.o to b.i;", ""},
		{"flow payload", "flow f of ", " from a.o to b.i;", "default redefines references subsets"},
		{"flow payload within a word", "flow f of re", " from a.o to b.i;", "default redefines references subsets"},
		{"flow payload inside a quoted name", "flow f of 'ca", " from a.o to b.i;", "default redefines references subsets"},
		{"flow payload after its multiplicity", "flow f of [1] ", " from a.o to b.i;", "redefines references subsets"},
		{"message payload", "message m of ", " from a to b;", "default redefines references subsets"},
		{"typing of a named flow payload", "flow f of x : ", " from a.o to b.i;", ""},
		{"target of an unnamed flow payload", "flow f of redefines ", " from a.o to b.i;", ""},
		{"binding's end", "binding bnd of ", "a = b;", ""},
		{"binding's end in an empty slot", "binding b of ", " = b.i;", ""},
		{"succession flow payload", "succession flow sf of ", " from a.o to b.i;", "default redefines references subsets"},
		{"flow payload before its from", "flow f of ", "from a.o to b.i;", "default redefines references subsets"},
		{"featuring's feature", "featuring of ", " by P;", ""},
		{"featuring's feature after its name", "featuring g of ", " by P;", ""},
		{"subsetting", "part c :> ", "'my part';", ""},
		{"subsetting inside a quoted name", "part c :> 'my", " part';", ""},
		{"redefinition", "part c :>> ", ";", ""},
		{"second name of a list", "part c :> pa, ", ";", ""},
		{"typing", "item m : ", ";", ""},
		{"typing within a name", "item m : Fu", ";", ""},
		{"definition's supertype", "part def D :> ", ";", ""},
		{"references", "ref part r references ", ";", ""},
		{"start of a declaration", "", "part c;", "all"},
		{"after a name", "part c ", ";", "all"},
		{"value", "attribute v = ", ";", "all"},
		{"body", "part c :> pa { ", " }", "all"},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := head + c.before
			var keywords []string
			for label, item := range completionAt(t, before+c.after+tail, before) {
				if item.Kind == protocol.CompletionItemKindKeyword {
					keywords = append(keywords, label)
				}
			}
			slices.Sort(keywords)
			if got := strings.Join(keywords, " "); c.keywords == "all" && len(keywords) < 100 || c.keywords != "all" && got != c.keywords {
				t.Errorf("%d keywords are offered (%.6q), want %q", len(keywords), keywords, c.keywords)
			}
		})
	}
}

// A payload is what a flow's `of` opens; a KerML binding's or featuring's `of` names a feature, and no
// clause keyword stands in place of that name.
func TestCompletionKeywordsAfterOfInKerML(t *testing.T) {
	t.Parallel()
	const head = "package K {\n\tclass T;\n\tfeature a; feature b; feature f;\n\tstep s { out o; } step r { in i; }\n\t"
	const tail = "\n}\n"
	for _, c := range []struct {
		name, before, after string
		keywords            string
	}{
		{"binding's end", "binding bnd of ", "a = b;", ""},
		{"featuring's feature", "featuring ft of ", "f by T;", ""},
		{"featuring's feature with no name", "featuring of ", "f by T;", ""},
		{"inverting's feature", "inverting iv inverse a of ", "b;", ""},
		{"flow payload", "flow fl of ", " from s.o to r.i;", "default redefines references subsets"},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := head + c.before
			var keywords []string
			for label, item := range completionInFile(t, "/tmp/completion.kerml", before+c.after+tail, before, false) {
				if item.Kind == protocol.CompletionItemKindKeyword {
					keywords = append(keywords, label)
				}
			}
			slices.Sort(keywords)
			if strings.Join(keywords, " ") != c.keywords {
				t.Errorf("%d keywords are offered (%.6q), want %q", len(keywords), keywords, c.keywords)
			}
		})
	}
}

// With the cursor in a quoted name, every edit starts at the opening quote, and a client keeps an offer
// by matching the text from there to the cursor (`'ca`) against it: each item is filtered as quoted.
func TestCompletionInAQuotedNameFiltersFromTheQuote(t *testing.T) {
	t.Parallel()
	const head = "package X {\n\tpackage In { item def Deep; }\n\titem def Fuel;\n\titem ext : Fuel;\n\titem spare : Fuel;\n\tpart pa;\n}\npackage User {\n" +
		"\tprivate alias e for X::ext;\n\tpart def Q { part 'my part'; part 'it\\'s'; item 'cargo x' : X::Fuel; }\n\tpart def P :> Q {\n" +
		"\t\tprivate alias 'cargo::main' for X::ext;\n\t\tpart pa; part a { out o; } part b { in i; }\n\t\t"
	const tail = "\n\t}\n}\n"
	for _, c := range []struct {
		name, before, typed, after string
		labels                     []string
	}{
		{"redefinition inside a closed quoted name", "flow f of x :>> ", "'cargo", "::main' from a.o to b.i;", []string{"cargo::main", "cargo x", "e", "X"}},
		{"subsetting in an open quoted name", "flow f of x :> ", "'ca", " from a.o to b.i;", []string{"cargo::main", "cargo x", "e", "X"}},
		{"flow payload in an open quoted name", "flow f of ", "'ca", " from a.o to b.i;", []string{"cargo::main", "cargo x", "default", "X"}},
		{"part subsetting inside a closed quoted name", "part c :> ", "'my", " part';", []string{"my part", "pa", "X"}},
		{"part redefinition in an open quoted name", "part c :>> ", "'my", ";", []string{"my part", "X"}},
		{"after a closed quoted name", "part c :> ", "'my part'", ";", []string{"my part", "pa"}},
		{"after an escaped quote", "part c :> ", `'it\'`, ";", []string{"it's", "my part"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := head + c.before + c.typed
			src := before + c.after + tail
			items := completionAt(t, src, before)
			for _, label := range c.labels {
				item, ok := items[label]
				if !ok {
					t.Fatalf("%s is not offered", label)
				}
				edit, ok := item.TextEdit.(*protocol.TextEdit)
				if !ok {
					t.Fatalf("%s carries the edit %#v, want a text edit", label, item.TextEdit)
				}
				if from := positionToOffset([]byte(src), edit.Range.Start); from != len(before)-len(c.typed) {
					t.Errorf("%s is replaced from %d, want the opening quote at %d", label, from, len(before)-len(c.typed))
				}
				if filter, _ := item.FilterText.Get(); filter != source.UnrestrictedNameText(label) {
					t.Errorf("%s is filtered as %q, want %q", label, filter, source.UnrestrictedNameText(label))
				}
			}
			if item := items["cargo::main"]; strings.HasPrefix(c.typed, "'ca") {
				if filter, _ := item.FilterText.Get(); !strings.HasPrefix(filter, c.typed) {
					t.Errorf("cargo::main is filtered as %q, which the typed %q does not match", filter, c.typed)
				}
			}
		})
	}
	// Before a quoted name nothing is typed, so no filter text is needed.
	before := head + "part c :> "
	if filter, ok := completionAt(t, before+"'my part';"+tail, before)["pa"].FilterText.Get(); ok {
		t.Errorf("pa is filtered as %q before a quoted name, want its label", filter)
	}
}
