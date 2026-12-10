package queryexec

import (
	"fmt"
	"slices"
	"testing"
)

// The ownership walk over an unnamed control node (SysML v2 §7.16.8): the symbol table scopes its
// body but registers no symbol for it, so the walk reads the node the model synthesizes.
var unnamedControlNodes = []struct {
	form      string
	statement string
	metaclass string
	inner     string
}{
	{"if", "if n > 0 { action inner; }", "IfActionUsage", "inner"},
	{"for", "for i in (1, 2) { action inner; }", "ForLoopActionUsage", "inner"},
	{"while", "while n < 3 { action inner; }", "WhileLoopActionUsage", "inner"},
	{"loop", "loop { action inner; } until n > 5;", "WhileLoopActionUsage", "inner"},
}

func unnamedControlFixture(t *testing.T, statement, metaclass string) executionFixture {
	t.Helper()
	return loadExecutionFixture(t, fmt.Sprintf(`
action def Control {
	attribute n : ScalarValues::Integer = 0;
	action before;
	%s
}
calc def Nodes :> Query {
	in root : Element;
	Project(
		source = WhereType(source = Descendants(source = root), type = "%s", exact = true),
		properties = ("@type")
	)
}
calc def Owned :> Query {
	in root : Element;
	Project(
		source = WhereType(source = OwnedElements(source = root), type = "%s", exact = true),
		properties = ("@type")
	)
}
calc def Inner :> Query {
	in root : Element;
	Project(
		source = WhereName(source = Descendants(source = root), operator = "=", value = "inner"),
		properties = ("name")
	)
}
calc def Owners :> Query {
	in root : Element;
	Project(
		source = Ancestors(source = WhereName(source = Descendants(source = root), operator = "=", value = "inner")),
		properties = ("@type")
	)
}
`, statement, metaclass, metaclass))
}

func unnamedControlRows(t *testing.T, fixture executionFixture, query string) []string {
	t.Helper()
	result, err := fixture.execute(t, query, Bindings{
		"root": {ElementValue(fixture.symbol(t, "Control"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute %s: %v", query, err)
	}
	var cells []string
	for _, row := range result.Rows() {
		for _, value := range row.Cells()[0].Values() {
			text, _ := value.String()
			cells = append(cells, text)
		}
	}
	return cells
}

func TestDescendantsReachUnnamedControlNodes(t *testing.T) {
	for _, tc := range unnamedControlNodes {
		t.Run(tc.form, func(t *testing.T) {
			fixture := unnamedControlFixture(t, tc.statement, tc.metaclass)
			if got := unnamedControlRows(t, fixture, "Nodes"); len(got) != 1 {
				t.Errorf("Descendants rows of %s = %v, want one", tc.metaclass, got)
			}
			if got := unnamedControlRows(t, fixture, "Owned"); len(got) != 1 {
				t.Errorf("OwnedElements rows of %s = %v, want one", tc.metaclass, got)
			}
			if got := unnamedControlRows(t, fixture, "Inner"); !slices.Equal(got, []string{tc.inner}) {
				t.Errorf("Descendants rows named inner = %v, want it once", got)
			}
		})
	}
}

// Ancestors climbs the same ownership: the action a body writes is owned by the body or branch,
// that by the control node, that by the action definition.
func TestAncestorsClimbThroughUnnamedControlNodes(t *testing.T) {
	for _, tc := range unnamedControlNodes {
		t.Run(tc.form, func(t *testing.T) {
			fixture := unnamedControlFixture(t, tc.statement, tc.metaclass)
			want := []string{"ActionUsage", tc.metaclass, "ActionDefinition", "Package"}
			if got := unnamedControlRows(t, fixture, "Owners"); !slices.Equal(got, want) {
				t.Errorf("Ancestors of inner = %v, want %v", got, want)
			}
		})
	}
}

func controlOwnershipFixture(t *testing.T, body string) executionFixture {
	t.Helper()
	return loadExecutionFixture(t, fmt.Sprintf(`
action def Control {
	attribute n : ScalarValues::Integer = 0;
	%s
}
calc def OwnedTypes :> Query {
	in root : Element;
	Project(source = OwnedElements(source = root), properties = ("@type"))
}
calc def Names :> Query {
	in root : Element;
	Project(source = WhereType(source = Descendants(source = root), type = "Feature"), properties = ("name"))
}
`, body))
}

// An unnamed control node is a row where its statement is written among its owner's members.
func TestOwnedElementsKeepUnnamedControlNodesInDeclarationOrder(t *testing.T) {
	for _, tc := range unnamedControlNodes {
		t.Run(tc.form, func(t *testing.T) {
			fixture := controlOwnershipFixture(t, "action before;\n"+tc.statement+"\naction after;")
			want := []string{"AttributeUsage", "ActionUsage", tc.metaclass, "ActionUsage"}
			if got := unnamedControlRows(t, fixture, "OwnedTypes"); !slices.Equal(got, want) {
				t.Errorf("OwnedElements = %v, want %v", got, want)
			}
		})
	}
}

// A loop written as a named action under an unnamed branch owns its variable, and its body what the body writes.
func TestDescendantsReachNamedLoopUnderUnnamedBranch(t *testing.T) {
	fixture := controlOwnershipFixture(t, "if n > 0 { action each for item in (1, 2) { action inner; } }")
	got := unnamedControlRows(t, fixture, "Names")
	for _, name := range []string{"each", "item", "inner"} {
		if !slices.Contains(got, name) {
			t.Errorf("Descendants names = %v, want %s among them", got, name)
		}
	}
}

// A loop written as a named action owns its `#` prefix, its variable and its body, in that order.
func TestOwnedElementsOfNamedLoopKeepPrefixMetadata(t *testing.T) {
	fixture := loadExecutionFixture(t, `
metadata def Tag;
action def Control {
	#Tag action each for item in (1, 2) { action inner; }
}
calc def OwnedTypes :> Query {
	in root : Element;
	Project(source = OwnedElements(source = root), properties = ("@type"))
}
`)
	result, err := fixture.execute(t, "OwnedTypes", Bindings{
		"root": {ElementValue(fixture.symbol(t, "Control::each"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute OwnedTypes: %v", err)
	}
	var got []string
	for _, row := range result.Rows() {
		text, _ := row.Cells()[0].Values()[0].String()
		got = append(got, text)
	}
	if want := []string{"MetadataUsage", "ReferenceUsage", "ActionUsage"}; !slices.Equal(got, want) {
		t.Errorf("OwnedElements of the loop = %v, want %v", got, want)
	}
}

// The walk reads every statement node the model synthesizes, not the four control forms alone: a
// decision's guarded successions and a bare assignment are rows too, each where it is written.
func TestOwnedElementsReachOtherUnnamedStatementNodes(t *testing.T) {
	fixture := loadExecutionFixture(t, `
action def Control {
	attribute g : ScalarValues::Boolean = true;
	action a1;
	action a2;
	first start;
	then decide d1;
		if g then a1;
		else a2;
}
state on {
	attribute x : ScalarValues::Integer;
	exit action leave assign x := 1;
}
calc def OwnedTypes :> Query {
	in root : Element;
	Project(source = OwnedElements(source = root), properties = ("@type"))
}
`)
	for root, want := range map[string][]string{
		"Control": {
			"AttributeUsage", "ActionUsage", "ActionUsage", "Relationship",
			"SuccessionAsUsage", "ActionUsage", "TransitionUsage", "TransitionUsage",
		},
		"on::leave": {"AssignmentActionUsage"},
	} {
		result, err := fixture.execute(t, "OwnedTypes", Bindings{
			"root": {ElementValue(fixture.symbol(t, root))},
		}, Options{})
		if err != nil {
			t.Fatalf("execute OwnedTypes of %s: %v", root, err)
		}
		var got []string
		for _, row := range result.Rows() {
			for _, value := range row.Cells()[0].Values() {
				text, _ := value.String()
				got = append(got, text)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("OwnedElements of %s = %v, want %v", root, got, want)
		}
	}
}
