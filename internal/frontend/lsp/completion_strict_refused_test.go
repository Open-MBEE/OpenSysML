package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The label each cursor document is named for is not offered: strict conformance refuses the redefinition,
// by design where the pilot's recorded verdict accepts it. The four messages are refused at their header too.
func TestCompletionOffersNoRedefinitionStrictValidationRefuses(t *testing.T) {
	const dir = "testdata/strict_refused_redefinitions"
	files, err := filepath.Glob(filepath.Join(dir, "*.cursor.txt"))
	if err != nil || len(files) != 14 {
		t.Fatalf("%d cursor documents (%v), want 14", len(files), err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".cursor.txt")
		t.Run(name, func(t *testing.T) {
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			pilot, err := os.ReadFile(filepath.Join(dir, name+".pilot.txt"))
			if err != nil {
				t.Fatal(err)
			}
			before, after, ok := strings.Cut(string(content), "|")
			if !ok {
				t.Fatal("no cursor")
			}
			label := name[strings.LastIndex(name, "-")+1:]
			labels := completionAt(t, before+after, before)
			if len(labels) == 0 {
				t.Fatal("nothing is offered")
			}
			if _, offered := labels[label]; offered {
				t.Errorf("%s is offered", label)
			}
			errs := strings.Join(strictErrors(before+label+after), "; ")
			if !strings.Contains(errs, "redefinition-resolves-to-nothing: member "+label+" ") {
				t.Errorf("strict conformance reports %q, want the redefinition refused", errs)
			}
			message := strings.Contains(name, "-message-")
			if refused := strings.Contains(string(pilot), ": error: Cannot have more than two ends"); refused != message ||
				!message && !strings.Contains(string(pilot), "exit=0") {
				t.Errorf("the pilot's verdict is not the one expected of the form:\n%s", pilot)
			}
			if header := strings.Contains(errs, "connector-ends: f has 4 ends"); header != message {
				t.Errorf("strict conformance reports %q, header refusal = %t, want %t", errs, header, message)
			}
		})
	}
}

// A payload's redefinition is offered the feature it names in each spelling the pilot accepts:
// under an import, under an alias, and after its qualifier.
func TestCompletionOffersARedefinitionNamedByAnAliasOrAQualifiedName(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "check", "passes", "testdata", "redefinition_named_forms", "*.sysml"))
	if err != nil || len(files) != 48 {
		t.Fatalf("fixtures = %d (%v), want 48", len(files), err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			src := string(data)
			end := strings.Index(src, " from a.o")
			start := 1 + strings.LastIndexAny(src[:end], " :")
			if end < 0 || start == end {
				t.Fatalf("no payload target in %s", file)
			}
			if _, offered := completionAt(t, src[:start]+src[end:], src[:start])[src[start:end]]; !offered {
				t.Errorf("%s is not offered after %q", src[start:end], src[strings.LastIndex(src[:start], "flow f"):start])
			}
		})
	}
}

// An alias whose own name holds `::` is looked up by that whole name, as strict validation reads it.
func TestCompletionOffersARedefinitionNamedByAnAliasWhoseNameHoldsAQualifier(t *testing.T) {
	const before = "package X {\n\titem def Fuel;\n\titem ext : Fuel;\n}\npackage User {\n\tpart def P {\n" +
		"\t\tprivate alias 'cargo::main' for X::ext;\n\t\tpart a { out o; } part b { in i; }\n\t\tflow f of x :>> "
	if _, offered := completionAt(t, before+" from a.o to b.i;\n\t}\n}\n", before)["cargo::main"]; !offered {
		t.Error("cargo::main is not offered after `flow f of x :>> `")
	}
}

// A target chosen in place of a written one is offered as the empty slot offers it: the usage keeps
// its kind's definition, so a feature whose type draws a second `self` beside it is left out.
func TestCompletionReplacingAWrittenTargetOffersWhatTheEmptySlotDoes(t *testing.T) {
	const head = "package M {\n\titem def Fuel;\n\tflow def Carry { end a; end b; ref item fuelReserve : Fuel; ref item payload; }\n\tpart def P {\n" +
		"\t\taction a { out o : Fuel; }\n\t\taction b { in i : Fuel; }\n"
	for _, c := range []struct {
		name, before, written, after string
		refused                      []string
	}{
		{"subsetting in a part", head + "\t\tpart pa; part child :> ", "pa",
			"; part pb;\n\t\tflow f0 of p : Fuel from a.o to b.i;\n\t\tmessage m4 of Fuel from pa to pb;\n" +
				"\t\tsuccession flow f7 of Fuel from a.o to b.i;\n\t}\n}\n",
			[]string{"ownedPorts", "f7", "performedActions", "incomingTransfers"}},
		{"redefinition in a flow", head + "\t\tflow f : Carry of p :>> payload : Fuel from a.o to b.i { item z :>> ", "payload",
			"; item w : Fuel; }\n\t}\n}\n", []string{"controls", "self", "subactions", "incomingTransfers"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			word, empty := completionAt(t, c.before+c.written+c.after, c.before), completionAt(t, c.before+c.after, c.before)
			for _, refused := range c.refused {
				if _, offered := word[refused]; offered {
					t.Errorf("%s is offered in place of `%s`: strict validation refuses it", refused, c.written)
				}
			}
			if _, offered := word[c.written]; !offered {
				t.Errorf("%s is not offered in place of itself", c.written)
			}
			for name := range word {
				if _, offered := empty[name]; !offered {
					t.Errorf("%s is offered in place of `%s` and not in the empty slot", name, c.written)
				}
			}
			for name := range empty {
				if _, offered := word[name]; !offered {
					t.Errorf("%s is offered in the empty slot and not in place of `%s`", name, c.written)
				}
			}
		})
	}
}
