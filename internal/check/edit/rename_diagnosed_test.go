package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// errorsOf lists the messages of the errors the model already carries.
func errorsOf(m Model) []string {
	var out []string
	for _, d := range errorsOnly(m.SemDiags) {
		out = append(out, d.Code+": "+d.Message)
	}
	return out
}

// A rename is not refused for an error the model already had whose message quotes
// the renamed element: the edited model words the same error with the new name.
func TestRenameUnderAnErrorNamingTheRenamedElement(t *testing.T) {
	for _, tc := range []struct{ label, src, has, want string }{
		{
			"unresolved member of the renamed definition",
			"package P {\n    part def A { part x; }\n    part a : A { part y :>> A::nope; }\n}\n",
			"unresolved: unresolved reference: A::nope",
			"package P {\n    part def C { part x; }\n    part a : C { part y :>> C::nope; }\n}\n",
		},
		{
			"unresolved literal of the renamed enumeration",
			"package P {\n    enum def A { enum r; }\n    attribute c : A = A::nope;\n}\n",
			"unresolved: unresolved reference: A::nope",
			"package P {\n    enum def C { enum r; }\n    attribute c : C = C::nope;\n}\n",
		},
		{
			"circular specialization of the renamed definition",
			"package P {\n    part def A :> B;\n    part def B :> A;\n}\n",
			"",
			"package P {\n    part def C :> B;\n    part def B :> C;\n}\n",
		},
	} {
		t.Run(tc.label, func(t *testing.T) {
			m := loadContent(t, "p.sysml", tc.src)
			if got := errorsOf(m); tc.has != "" && strings.Join(got, "\n") != tc.has {
				t.Fatalf("original errors = %q, want %q", got, tc.has)
			}
			res, err := Apply(m, []Operation{Rename("P::A", "C")})
			if err != nil {
				t.Fatalf("rename refused: %v", err)
			}
			if got := string(res.Content); got != tc.want {
				t.Errorf("edited source:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

// A rename that leaves a second error naming the element is still refused: one
// original error accounts for one respelled error only.
func TestRenameRespellsEachOriginalErrorOnce(t *testing.T) {
	before := []diag.Diagnostic{{Source: "name-resolution", Code: "unresolved", Message: "unresolved reference: A::nope"}}
	after := []diag.Diagnostic{
		{Source: "name-resolution", Code: "unresolved", Message: "unresolved reference: C::nope"},
		{Source: "name-resolution", Code: "unresolved", Message: "unresolved reference: C::nope"},
	}
	m := Model{renames: renamesOf([]Operation{Rename("P::A", "C")})}
	if got := m.introducedBy(before, after); len(got) != 1 {
		t.Errorf("introduced = %v, want the second error alone", got)
	}
	if got := m.introducedBy(before, after[:1]); len(got) != 0 {
		t.Errorf("introduced = %v, want none: the error is the original's, respelled", got)
	}
	if got := (Model{}).introducedBy(before, after[:1]); len(got) != 1 {
		t.Errorf("introduced without a rename = %v, want the differently worded error", got)
	}
	for message, want := range map[string]string{
		"unresolved reference: A::nope": "unresolved reference: C::nope",
		"AB::A and A_1 beside 'A'":      "AB::C and A_1 beside 'C'",
	} {
		if got := respellName(message, respelling{from: "A", to: "C"}); got != want {
			t.Errorf("respellName(%q) = %q, want %q", message, got, want)
		}
	}
}

// A batch that renames and also edits is held to the wording of its errors: an original
// error another operation removed does not account for a new one under the new name.
func TestRenameBatchDoesNotRespellAnErrorAnotherOperationRemoved(t *testing.T) {
	const src = "package P {\n    enum def A { enum r; }\n    attribute bad : A = A::nope;\n    attribute good : A = A::r;\n}\n"
	for label, ops := range map[string][]Operation{
		"the value is corrected": {Rename("P::A", "C"), SetValue("P::bad", "C::r"), SetValue("P::good", "C::nope")},
		"the element is deleted": {Rename("P::A", "C"), Delete("P::bad", false), SetValue("P::good", "C::nope")},
	} {
		t.Run(label, func(t *testing.T) {
			m := loadContent(t, "p.sysml", src)
			res, err := Apply(m, ops)
			if err == nil {
				t.Fatalf("batch accepted, leaving P::good unresolved:\n%s", res.Content)
			}
			if !strings.Contains(err.Error(), "unresolved reference: C::nope") {
				t.Errorf("refusal = %v, want the unresolved reference named", err)
			}
		})
	}
}
