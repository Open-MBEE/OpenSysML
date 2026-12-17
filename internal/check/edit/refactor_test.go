//go:build !sysml_re && !sysml_norewrite

package edit

import (
	"strings"
	"testing"
)

// refactorOne applies one refactoring to src, which analyzes clean, and checks
// that the result does too; it returns the new source.
func refactorOne(t *testing.T, src string, op Operation) string {
	t.Helper()
	m := loadContent(t, "refactor.sysml", src)
	requireClean(t, m)
	got := string(applyOne(t, m, op).Content)
	requireClean(t, loadContent(t, "refactor.sysml", got))
	return got
}

func TestExtractDefinitionCarriesTypesAndBody(t *testing.T) {
	src := "package P {\n" +
		"    part def A;\n" +
		"    part def Vehicle {\n" +
		"        // the engine\n" +
		"        private part engine : A [1] {\n" +
		"            attribute mass : ScalarValues::Real;\n" +
		"        } // trailing\n" +
		"        attribute m = engine.mass;\n" +
		"    }\n" +

		"}\n"
	got := refactorOne(t, src, ExtractDefinition("P::Vehicle::engine", ""))
	want := "package P {\n" +
		"    part def A;\n" +
		"    part def Vehicle {\n" +
		"        // the engine\n" +
		"        private part def Engine :> A {\n" +
		"            attribute mass : ScalarValues::Real;\n" +
		"        }\n" +
		"        private part engine : Engine [1]; // trailing\n" +
		"        attribute m = engine.mass;\n" +
		"    }\n" +

		"}\n"
	if got != want {
		t.Fatalf("extracted source:\n%s\nwant:\n%s", got, want)
	}
}

func TestExtractDefinitionForms(t *testing.T) {
	cases := []struct{ name, src, target, as, want string }{
		{"untyped", "package P {\n    part engine {\n        attribute mass;\n    }\n}\n", "P::engine", "",
			"package P {\n    part def Engine {\n        attribute mass;\n    }\n    part engine : Engine;\n}\n"},
		{"bodyless", "package P {\n    part def A;\n    part engine : A;\n}\n", "P::engine", "Motor",
			"package P {\n    part def A;\n    part def Motor :> A;\n    part engine : Motor;\n}\n"},
		{"bodyless untyped", "package P {\n    ref item cargo [2];\n}\n", "P::cargo", "",
			"package P {\n    item def Cargo;\n    ref item cargo : Cargo [2];\n}\n"},
		{"several types", "package P {\n    part def A;\n    part def B;\n    part x defined by A, B { part y; }\n}\n", "P::x", "",
			"package P {\n    part def A;\n    part def B;\n    part def X :> A, B { part y; }\n    part x defined by X;\n}\n"},
		{"parallel state", "package P {\n    state s parallel {\n        state a;\n        state b;\n    }\n}\n", "P::s", "",
			"package P {\n    state def S parallel {\n        state a;\n        state b;\n    }\n    state s : S;\n}\n"},
		{"subsetting stays", "package P {\n    part def A { part ps [*]; }\n    part def B :> A {\n        part p :> ps { attribute k; }\n    }\n}\n", "P::B::p", "",
			"package P {\n    part def A { part ps [*]; }\n    part def B :> A {\n        part def P { attribute k; }\n        part p : P :> ps;\n    }\n}\n"},
		{"line endings kept", "package P {\r\n    part engine {\r\n        part x;\r\n    }\r\n}\r\n", "P::engine", "",
			"package P {\r\n    part def Engine {\r\n        part x;\r\n    }\r\n    part engine : Engine;\r\n}\r\n"},
		{"sharing its line", "package P {\n    action a { action b; action c { in x; } first b then c; }\n}\n", "P::a::c", "",
			"package P {\n    action a { action b; action def C { in x; } action c : C; first b then c; }\n}\n"},
		{"short name and modifiers stay", "package P {\n    part def A { part ps [*]; }\n    part def B :> A {\n        abstract ref part <e> engine [2] ordered :> ps { part x; }\n    }\n}\n", "P::B::engine", "",
			"package P {\n    part def A { part ps [*]; }\n    part def B :> A {\n        part def Engine { part x; }\n        abstract ref part <e> engine : Engine [2] ordered :> ps;\n    }\n}\n"},
		{"quoted name", "package P {\n    part 'my engine' { part x; }\n}\n", "P::'my engine'", "'My Engine'",
			"package P {\n    part def 'My Engine' { part x; }\n    part 'my engine' : 'My Engine';\n}\n"},
		{"at the root", "part engine { part x; }\n", "engine", "",
			"part def Engine { part x; }\npart engine : Engine;\n"},
		{"action", "package P {\n    action run {\n        action a;\n        action b;\n        first a then b;\n    }\n}\n", "P::run", "",
			"package P {\n    action def Run {\n        action a;\n        action b;\n        first a then b;\n    }\n    action run : Run;\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := refactorOne(t, tc.src, ExtractDefinition(tc.target, tc.as)); got != tc.want {
				t.Fatalf("extracted source:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestExtractDefinitionRefusals(t *testing.T) {
	cases := []struct {
		name, src, target, as string
		failure               Failure
		message               string
	}{
		{"definition", "package P {\n    part def A;\n}\n", "P::A", "", FailureIllegalKind, "not a usage"},
		{"name taken", "package P {\n    part def Engine;\n    part engine { part x; }\n}\n", "P::engine", "", FailureMemberNameTaken, `already declares "Engine"`},
		{"no name follows", "package P {\n    part Engine { part x; }\n}\n", "P::Engine", "", FailureInvalidName, "name the definition"},
		{"bad name", "package P {\n    part engine;\n}\n", "P::engine", "part", FailureInvalidName, "keyword"},
		{"reference", "package P {\n    part def A;\n    ref r : A;\n}\n", "P::r", "", FailureIllegalKind, "kind keyword of its own"},
		{"conjugated", "package P {\n    port def PD;\n    part def A {\n        port p : ~PD;\n    }\n}\n", "P::A::p", "", FailureIllegalKind, "conjugated"},
		{"perform", "package P {\n    action def A;\n    part def B {\n        perform action a : A;\n    }\n}\n", "P::B::a", "", FailureIllegalKind, "kind keyword of its own"},
		{"body names a feature of the owner", "package P {\n    part v {\n        attribute k = 1;\n        part engine { attribute m = k; }\n    }\n}\n",
			"P::v::engine", "", FailureResultInvalid, "not valid"},
		{"variation", "package P {\n    variation part engine { variant part a; }\n}\n", "P::engine", "", FailureResultInvalid, "variant"},
		{"shadows a name", "package Q {\n    part def Engine;\n}\npackage P {\n    private import Q::*;\n    part other : Engine;\n    part engine { part x; }\n}\n",
			"P::engine", "", FailureMoveReferenced, "the reference to Q::Engine in P::other"},
		{"body redefines through the usage", "package P {\n    part def A { part ps { attribute k; } }\n    part def B :> A {\n        part p :>> ps { attribute :>> k; }\n    }\n}\n",
			"P::B::p", "", FailureMoveReferenced, "would no longer reach it"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := loadContent(t, "refactor.sysml", tc.src)
			requireClean(t, m)
			_, err := Apply(m, []Operation{ExtractDefinition(tc.target, tc.as)})
			refusal := editError(t, err)
			if refusal.Failure != tc.failure || !strings.Contains(refusal.Message, tc.message) {
				t.Fatalf("refusal = %s %q, want %s containing %q", refusal.Failure, refusal.Message, tc.failure, tc.message)
			}
		})
	}
}

func TestInlineDefinitionForms(t *testing.T) {
	cases := []struct{ name, src, target, want string }{
		{"generals and body",
			"package P {\n    part def A;\n    // the engine\n    part def Engine :> A {\n        attribute mass;\n    }\n    part def Vehicle {\n        part engine : Engine [1];\n        attribute m = engine.mass;\n    }\n}\n",
			"P::Engine",
			"package P {\n    part def A;\n    // the engine\n    part def Vehicle {\n        part engine : A [1] {\n            attribute mass;\n        }\n        attribute m = engine.mass;\n    }\n}\n"},
		{"no generals", "package P {\n    part def Engine { part x; }\n    part engine defined by Engine;\n}\n", "P::Engine",
			"package P {\n    part engine { part x; }\n}\n"},
		{"bodyless", "package P {\n    part def A;\n    part def Engine :> A;\n    part engine : Engine;\n}\n", "P::Engine",
			"package P {\n    part def A;\n    part engine : A;\n}\n"},
		{"sharing its line", "package P {\n    part def E { part x; } part e : E; // c\n}\n", "P::E",
			"package P {\n    part e { part x; } // c\n}\n"},
		{"qualified generals into another namespace", "package P {\n    private part def E :> Q::A, Q::B { part x; }\n    package Q { part def A; part def B; }\n    package R { part e : E [3]; }\n}\n", "P::E",
			"package P {\n    package Q { part def A; part def B; }\n    package R { part e : Q::A, Q::B [3] { part x; } }\n}\n"},
		{"string running over lines", "package P {\n    part def E {\n        attribute s = \"a\n  b\";\n    }\n    package R {\n        part e : E;\n    }\n}\n", "P::E",
			"package P {\n    package R {\n        part e {\n            attribute s = \"a\n  b\";\n        }\n    }\n}\n"},
		{"parallel state", "package P {\n    state def S parallel {\n        state a;\n    }\n    state s : S;\n}\n", "P::S",
			"package P {\n    state s parallel {\n        state a;\n    }\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := refactorOne(t, tc.src, InlineDefinition(tc.target)); got != tc.want {
				t.Fatalf("inlined source:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestInlineDefinitionRefusals(t *testing.T) {
	cases := []struct{ name, src, target, message string }{
		{"usage", "package P {\n    part p;\n}\n", "P::p", "not a definition"},
		{"unused", "package P {\n    part def A;\n}\n", "P::A", "defines no usage"},
		{"two usages", "package P {\n    part def A;\n    part a : A;\n    part b : A;\n}\n", "P::A", "is named in 2 places"},
		{"specialized", "package P {\n    part def A;\n    part def B :> A;\n}\n", "P::A", "other than the type of a usage"},
		{"abstract", "package P {\n    abstract part def A;\n    part a : A;\n}\n", "P::A", "modifiers"},
		{"usage has a body", "package P {\n    part def A { part x; }\n    part a : A { part y; }\n}\n", "P::A", "a body of its own"},
		{"other kind", "package P {\n    part def A;\n    item a : A;\n}\n", "P::A", "defines a item"},
		{"names itself", "package P {\n    part def E { part again : E; }\n    part e : E;\n}\n", "P::E", "is named in 2 places"},
		{"aliased", "package P {\n    part def E;\n    alias F for E;\n    part e : E;\n}\n", "P::E", "is named in 2 places"},
		{"other types", "package P {\n    part def A;\n    part def B;\n    part a : A, B;\n    part b : B;\n}\n", "P::A", "other types as well"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := loadContent(t, "refactor.sysml", tc.src)
			requireClean(t, m)
			_, err := Apply(m, []Operation{InlineDefinition(tc.target)})
			refusal := editError(t, err)
			if refusal.Failure != FailureIllegalKind || !strings.Contains(refusal.Message, tc.message) {
				t.Fatalf("refusal = %s %q, want %s containing %q", refusal.Failure, refusal.Message, FailureIllegalKind, tc.message)
			}
		})
	}
}

func TestExtractThenInlineRestoresTheSource(t *testing.T) {
	src := "package P {\n" +
		"    part def A;\n" +
		"    part def Vehicle {\n" +
		"        part engine : A [1] {\n" +
		"            attribute mass;\n" +
		"        }\n" +
		"    }\n" +
		"}\n"
	m := loadContent(t, "refactor.sysml", src)
	res, err := Apply(m, []Operation{ExtractDefinition("P::Vehicle::engine", ""), InlineDefinition("P::Vehicle::Engine")})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); got != src {
		t.Fatalf("round trip:\n%s\nwant:\n%s", got, src)
	}
}

func TestExtractDefinitionKeepsReferencesOfOtherDocuments(t *testing.T) {
	siblings := map[string]string{"other.sysml": "package O {\n    private import P::*;\n    part def Engine;\n    part e : Engine;\n}\n"}
	m := loadEditableWorkspace(t, "refactor.sysml", "package P {\n    part engine { part x; }\n}\n", siblings)
	_, err := Apply(m, []Operation{ExtractDefinition("P::engine", "")})
	if err != nil {
		t.Fatalf("a local name still hides the imported one: %v", err)
	}
	siblings = map[string]string{"other.sysml": "package Q {\n    part def Engine;\n}\npackage O {\n    private import P::*;\n    private import Q::*;\n    part e : Engine;\n}\n"}
	m = loadEditableWorkspace(t, "refactor.sysml", "package P {\n    part engine { part x; }\n}\n", siblings)
	_, err = Apply(m, []Operation{ExtractDefinition("P::engine", "")})
	refusal := editError(t, err)
	if refusal.Failure != FailureMoveReferenced || len(refusal.Referrers) != 1 || refusal.Referrers[0].Document != "other.sysml" {
		t.Fatalf("refusal = %s %q %v, want the reference of other.sysml", refusal.Failure, refusal.Message, refusal.Referrers)
	}
}

func TestDefinitionKindFollowsTheLanguage(t *testing.T) {
	m := loadContent(t, "refactor.sysml", "package P;\n")
	for keyword, want := range map[string]bool{"part": true, "state": true, "use case": true, "connection": false, "feature": false, "ref": false} {
		if _, ok := m.definitionKind(keyword); ok != want {
			t.Errorf("definitionKind(%q) = %v, want %v", keyword, ok, want)
		}
	}
}

// A usage of another document at the byte range the definition's own name has in this one is a reference.
func TestInlineDefinitionSeesAReferenceAtTheDeclarationsOffsets(t *testing.T) {
	siblings := map[string]string{"other.sysml": "package O{\n    part o:P::E;\n}\n"}
	m := loadEditableWorkspace(t, "refactor.sysml", "package P {\n    part def E;\n    part e : E;\n}\n", siblings)
	if a, b := strings.Index(string(m.Source.Bytes()), "E;"), strings.Index(siblings["other.sysml"], "E;"); a != b {
		t.Fatalf("fixture: the name is at %d and the other document's reference at %d", a, b)
	}
	_, err := Apply(m, []Operation{InlineDefinition("P::E")})
	refusal := editError(t, err)
	if refusal.Failure != FailureIllegalKind || !strings.Contains(refusal.Message, "is named in 2 places") {
		t.Fatalf("refusal = %s %q, want the reference of other.sysml counted", refusal.Failure, refusal.Message)
	}
}
