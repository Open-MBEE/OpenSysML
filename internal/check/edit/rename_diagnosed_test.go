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
	unresolved := func(name string) located {
		return located{Diagnostic: diag.Diagnostic{Source: "name-resolution", Code: "unresolved", Message: "unresolved reference: " + name}}
	}
	before := []located{unresolved("A::nope")}
	after := []located{unresolved("C::nope"), unresolved("C::nope")}
	m := Model{places: &relocations{renames: []respelling{{from: "A", to: "C", in: [][]string{nil}}}}}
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

// An error is the original's only in the element the original reported it in: an edit that
// removes one and writes the same words into another element has introduced that one.
func TestEditDoesNotExchangeAnErrorForTheSameWordsElsewhere(t *testing.T) {
	const src = "package P {\n    enum def A { enum r; }\n    attribute bad : A = A::nope;\n    attribute good : A = A::r;\n}\n"
	for label, ops := range map[string][]Operation{
		"the value is corrected": {SetValue("P::bad", "A::r"), SetValue("P::good", "A::nope")},
		"the element is deleted": {Delete("P::bad", false), SetValue("P::good", "A::nope")},
	} {
		t.Run(label, func(t *testing.T) {
			res, err := Apply(loadContent(t, "p.sysml", src), ops)
			if err == nil {
				t.Fatalf("edit accepted, leaving P::good unresolved:\n%s", res.Content)
			}
			if !strings.Contains(err.Error(), "unresolved reference: A::nope") {
				t.Errorf("refusal = %v, want the unresolved reference named", err)
			}
		})
	}
}

// A rename respells an error as the message quotes the new name: without the quotes of a
// name the notation quotes.
func TestRenameRespellsAnErrorWithTheNameTheNotationQuotes(t *testing.T) {
	const plain = "package P {\n    enum def A { enum r; }\n    attribute bad : A = A::nope;\n}\n"
	const quoted = "package P {\n    enum def 'old name' { enum r; }\n    attribute bad : 'old name' = 'old name'::nope;\n}\n"
	for label, c := range map[string]struct {
		src string
		ops []Operation
	}{
		"to a name with a space":        {plain, []Operation{Rename("P::A", "'my name'")}},
		"to a basic name in quotes":     {plain, []Operation{Rename("P::A", "'C'")}},
		"to a keyword in quotes":        {plain, []Operation{Rename("P::A", "'part'")}},
		"from a quoted name to another": {quoted, []Operation{Rename("P::'old name'", "'new name'")}},
		"beside an added member":        {plain, []Operation{Rename("P::A", "'my name'"), AddMember("P", "part def", "Extra")}},
	} {
		t.Run(label, func(t *testing.T) {
			m := loadContent(t, "p.sysml", c.src)
			if got := errorsOf(m); len(got) != 1 {
				t.Fatalf("original errors = %q, want the one unresolved reference", got)
			}
			if _, err := Apply(m, c.ops); err != nil {
				t.Errorf("rename refused: %v", err)
			}
		})
	}
}

// A rename accounts for the new wording of an error only in an element where it wrote the
// new name and no other operation of the edit wrote: there the edit worded the error itself.
func TestRenameRespellsAnErrorOnlyWhereItAloneWroteTheName(t *testing.T) {
	const src = "package P {\n    enum def A { enum r; }\n    part def Z { part def A; }\n    attribute bad : A = A::nope;\n}\n"
	again := []Operation{Delete("P::bad", false), AddMember("P", "attribute", "bad"), SetValue("P::bad", "C::nope")}
	for label, ops := range map[string][]Operation{
		"the value alone is set":                     {SetValue("P::bad", "C::nope")},
		"another definition is renamed":              {Rename("P::Z::A", "C"), SetValue("P::bad", "C::nope")},
		"another is renamed, the element redeclared": append([]Operation{Rename("P::Z::A", "C")}, again...),
		"the quoted definition is renamed":           {Rename("P::A", "C"), SetValue("P::bad", "C::nope")},
		"it is renamed, the element redeclared":      append([]Operation{Rename("P::A", "C")}, again...),
	} {
		t.Run(label, func(t *testing.T) {
			res, err := Apply(loadContent(t, "p.sysml", src), ops)
			if err == nil {
				t.Fatalf("edit accepted, wording the error it wrote as a rename's:\n%s", res.Content)
			}
			if !strings.Contains(err.Error(), "unresolved reference: C::nope") {
				t.Errorf("refusal = %v, want the unresolved reference named", err)
			}
		})
	}
}

// Each rename respells the errors of the elements it wrote in, not every error that quotes
// a name some rename of the edit replaced.
func TestRenamesOfOneEditRespellOnlyTheirOwnErrors(t *testing.T) {
	const src = "package P {\n    enum def A { enum r; }\n    part def Q { part def B; }\n    part def Z { part def nope; }\n    attribute bad : A = A::nope;\n}\n"
	for label, ops := range map[string][]Operation{
		"a later rename replaces the new name elsewhere": {Rename("P::A", "B"), Rename("P::Q::B", "C")},
		"a later rename replaces another quoted name":    {Rename("P::A", "C"), Rename("P::Z::nope", "other")},
	} {
		t.Run(label, func(t *testing.T) {
			if _, err := Apply(loadContent(t, "p.sysml", src), ops); err != nil {
				t.Errorf("renames refused: %v", err)
			}
		})
	}
}

// A rename beside an operation that writes next to the erroneous element, not in it, still
// respells the element's error: a deleted sibling, with the notes over it, or a doc added to
// the owner is not its text.
func TestRenameRespellsAnErrorBesideAnOperationWritingNextToIt(t *testing.T) {
	const lines = "package P {\n    enum def A { enum r; }\n    part def other;\n    attribute bad : A = A::nope;\n}\n"
	const inline = "package P { attribute bad : A = A::nope;\n    enum def A { enum r; }\n}\n"
	noted := func(note string) string {
		return strings.Replace(lines, "    part def other;", "    "+note+"\n    part def other;", 1)
	}
	for label, c := range map[string]struct {
		src string
		ops []Operation
	}{
		"a sibling on its own line is deleted": {lines, []Operation{Rename("P::A", "C"), Delete("P::other", false)}},
		"a sibling under a note is deleted":    {noted("// note"), []Operation{Rename("P::A", "C"), Delete("P::other", false)}},
		"a sibling under a comment is deleted": {noted("/* note */"), []Operation{Rename("P::A", "C"), Delete("P::other", false)}},
		"a doc is added before it on its line": {inline, []Operation{Rename("P::A", "C"), AddDocumentation("P", "hello")}},
	} {
		t.Run(label, func(t *testing.T) {
			if _, err := Apply(loadContent(t, "p.sysml", c.src), c.ops); err != nil {
				t.Errorf("edit refused: %v", err)
			}
		})
	}
}

// A rename respells an error that names the renamed element without the erroneous element
// spelling it: a positional argument or parameter binds the feature the message names.
func TestRenameRespellsAnErrorNamingWhatTheElementDoesNotSpell(t *testing.T) {
	const constructed = "package P {\n    attribute def D { attribute x : ScalarValues::Integer; }\n    attribute c : D = new D(\"wrong\");\n}\n"
	const redefined = "package P {\n    action def A { in x; }\n    action def B :> A { out y; }\n}\n"
	for label, c := range map[string]struct {
		src, names string
		op         Operation
	}{
		"a feature a constructor binds by position":    {constructed, "x of D expects Integer", Rename("P::D::x", "y")},
		"a parameter redefined by position":            {redefined, "redefines in P::A::x by position", Rename("P::A::x", "z")},
		"the package qualifying a redefined parameter": {redefined, "redefines in P::A::x by position", Rename("P", "Q")},
	} {
		t.Run(label, func(t *testing.T) {
			m := loadContent(t, "p.sysml", c.src)
			if got := errorsOf(m); len(got) != 1 || !strings.Contains(got[0], c.names) {
				t.Fatalf("original errors = %q, want the one naming %q", got, c.names)
			}
			if _, err := Apply(m, []Operation{c.op}); err != nil {
				t.Errorf("rename refused: %v", err)
			}
		})
	}
}

// Beside an operation that is no rename, a rename respells no error in an element it wrote
// nothing in: the operation may have worded that error, as deleting the feature a
// constructor binds first binds the argument to the next.
func TestRenameDoesNotRespellAnErrorAnotherOperationRebound(t *testing.T) {
	const src = "package P {\n    part def Z { part x; }\n    attribute def D { attribute x : ScalarValues::Integer; attribute y : ScalarValues::Integer; }\n    attribute c : D = new D(\"wrong\");\n}\n"
	for label, ops := range map[string][]Operation{
		"the feature is deleted":                       {Delete("P::D::x", false)},
		"the feature is deleted beside another rename": {Rename("P::Z::x", "y"), Delete("P::D::x", false)},
	} {
		t.Run(label, func(t *testing.T) {
			m := loadContent(t, "p.sysml", src)
			if got := errorsOf(m); len(got) != 1 || !strings.Contains(got[0], "x of D expects Integer") {
				t.Fatalf("original errors = %q, want the one naming x of D", got)
			}
			_, err := Apply(m, ops)
			if err == nil {
				t.Fatal("edit accepted, wording the binding it made as a rename's")
			}
			if !strings.Contains(err.Error(), "y of D expects Integer") {
				t.Errorf("refusal = %v, want the new binding named", err)
			}
		})
	}
}

// a move of the element or of one around it, and beside operations that leave it alone.
func TestEditKeepsAnErrorOfTheElementItRelocates(t *testing.T) {
	const src = "package P {\n    enum def A { enum r; }\n    part def Q;\n    part def <hh> H { attribute bad : A = A::nope; }\n}\n"
	for label, ops := range map[string][]Operation{
		"the element is renamed":                {Rename("P::H::bad", "worse")},
		"its owner is renamed":                  {Rename("P::H", "G"), AddMember("P", "part def", "Extra")},
		"the name it quotes is renamed":         {Rename("P::A", "C"), AddMember("P", "part def", "Extra")},
		"its owner is renamed, then it is":      {Rename("P::H", "G"), Rename("P::G::bad", "worse")},
		"its owner is renamed by short name":    {Rename("P::hh", "G"), AddMember("P", "part def", "Extra")},
		"its owner is renamed to a quoted name": {Rename("P::H", "'my owner'"), AddMember("P", "part def", "Extra")},
		"its owner's quoted name is renamed":    {Rename("P::H", "'my owner'"), Rename("P::'my owner'", "G")},
		"the element is moved":                  {Move("P::H::bad", "P::Q")},
		"its owner is moved":                    {Move("P::H", "P::Q")},
		"another element is set":                {AddMember("P::Q", "attribute", "n")},
	} {
		t.Run(label, func(t *testing.T) {
			m := loadContent(t, "p.sysml", src)
			if got := errorsOf(m); len(got) != 1 {
				t.Fatalf("original errors = %q, want the one unresolved reference", got)
			}
			if _, err := Apply(m, ops); err != nil {
				t.Errorf("edit refused: %v", err)
			}
		})
	}
}
