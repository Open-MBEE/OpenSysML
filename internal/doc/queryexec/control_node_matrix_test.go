package queryexec

import (
	"fmt"
	"slices"
	"testing"
)

// controlNodeKinds writes each control node around a body, as a bare statement and as a named action.
var controlNodeKinds = []struct {
	kind      string
	metaclass string
	unnamed   string
	named     string
}{
	{"if", "IfActionUsage", "if n > 0 { %s }", "action %s if n > 0 { %s }"},
	{"for", "ForLoopActionUsage", "for %s in (1, 2) { %s }", "action %s for %s in (1, 2) { %s }"},
	{"while", "WhileLoopActionUsage", "while n < 3 { %s }", "action %s while n < 3 { %s }"},
	{"loop", "WhileLoopActionUsage", "loop { %s } until n > 5;", "action %s loop { %s } until n > 5;"},
}

// controlNode writes the control node of a kind around body, its `for` variable and its name ending in suffix.
func controlNode(kind int, named, prefixed bool, suffix, body string) string {
	k := controlNodeKinds[kind]
	var args []any
	form := k.unnamed
	if named {
		form, args = k.named, append(args, "node"+suffix)
	}
	if k.kind == "for" {
		args = append(args, "item"+suffix)
	}
	statement := fmt.Sprintf(form, append(args, body)...)
	if prefixed {
		return "#Tag " + statement
	}
	return statement
}

// Every control node, prefixed or not, named or not, bare or inside another's body, owns what it
// writes: the walk reaches the leaf and each `#` prefix, and the leaf climbs back to the definition.
func TestOwnershipWalkOverControlNodeMatrix(t *testing.T) {
	const leaf = "#Tag action leaf;"
	for inner, k := range controlNodeKinds {
		for _, named := range []bool{false, true} {
			for _, prefixed := range []bool{false, true} {
				for outer := -1; outer < len(controlNodeKinds); outer++ {
					for _, outerNamed := range []bool{false, true} {
						if outer < 0 && outerNamed {
							continue
						}
						statement := controlNode(inner, named, prefixed, "", leaf)
						metaclasses, prefixes, depth := map[string]int{k.metaclass: 1}, 1, "bare"
						if prefixed {
							prefixes++
						}
						if outer >= 0 {
							statement = controlNode(outer, outerNamed, true, "Outer", statement)
							metaclasses[controlNodeKinds[outer].metaclass]++
							prefixes++
							depth = fmt.Sprintf("in %s named=%t", controlNodeKinds[outer].kind, outerNamed)
						}
						t.Run(fmt.Sprintf("%s named=%t prefixed=%t %s", k.kind, named, prefixed, depth), func(t *testing.T) {
							fixture := loadExecutionFixture(t, fmt.Sprintf(`
metadata def Tag;
action def Control {
	attribute n : ScalarValues::Integer = 0;
	%s
}
calc def Types :> Query {
	in root : Element;
	Project(source = Descendants(source = root), properties = ("@type"))
}
calc def Names :> Query {
	in root : Element;
	Project(source = Descendants(source = root), properties = ("name"))
}
calc def Owners :> Query {
	in root : Element;
	Project(
		source = Ancestors(source = WhereName(source = Descendants(source = root), operator = "=", value = "leaf")),
		properties = ("@type")
	)
}
`, statement))
							types := unnamedControlRows(t, fixture, "Types")
							count := func(metaclass string) (n int) {
								for _, got := range types {
									if got == metaclass {
										n++
									}
								}
								return n
							}
							for metaclass, want := range metaclasses {
								if got := count(metaclass); got != want {
									t.Errorf("%s: %d %s rows, want %d; Descendants = %v", statement, got, metaclass, want, types)
								}
							}
							if got := count("MetadataUsage"); got != prefixes {
								t.Errorf("%s: %d MetadataUsage rows, want %d; Descendants = %v", statement, got, prefixes, types)
							}
							names := unnamedControlRows(t, fixture, "Names")
							want := []string{"leaf"}
							if named {
								want = append(want, "node")
							}
							if k.kind == "for" {
								want = append(want, "item")
							}
							for _, name := range want {
								if !slices.Contains(names, name) {
									t.Errorf("%s: Descendants names = %v, want %s among them", statement, names, name)
								}
							}
							if owners := unnamedControlRows(t, fixture, "Owners"); !slices.Contains(owners, "ActionDefinition") || !slices.Contains(owners, k.metaclass) {
								t.Errorf("%s: Ancestors of leaf = %v, want %s and ActionDefinition among them", statement, owners, k.metaclass)
							}
						})
					}
				}
			}
		}
	}
}
