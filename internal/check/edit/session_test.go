package edit

import (
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func beginSession(t *testing.T, m Model) *Session {
	t.Helper()
	s, err := Begin(m)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	return s
}

// sessionPlace is the byte the element named name is declared from in doc as s left it.
func sessionPlace(t *testing.T, s *Session, doc, name string) int {
	t.Helper()
	idx, err := s.Index()
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	for _, sym := range idx.LookupQualified(name) {
		if sym.DocName == doc {
			return sym.DeclSpan.Offset
		}
	}
	t.Fatalf("%s declares no %s", doc, name)
	return 0
}

// A session makes each operation on the notation the ones before it left: the
// same value is set twice, and the second edit is placed in the edited text.
func TestSessionMakesOperationsInOrder(t *testing.T) {
	src := "package P {\n    attribute a = 1;\n    attribute b = 2;\n}\n"
	s := beginSession(t, loadContent(t, "session.sysml", src))
	for i, op := range []Operation{SetValue("P::a", "1000"), SetValue("P::a", "7"), SetValue("P::b", "3")} {
		found, err := s.Content("")
		if err != nil {
			t.Fatalf("Content: %v", err)
		}
		docs, err := s.Apply(i, "", Unplaced, op)
		if err != nil {
			t.Fatalf("operation %d: %v", i, err)
		}
		for _, a := range docs[0].Applied {
			if got := string(found[a.Span.Offset:a.Span.End()]); got != a.OldText {
				t.Errorf("operation %d replaced %q where the notation it found holds %q", i, a.OldText, got)
			}
		}
	}
	if idx, err := s.Index(); err != nil || len(idx.LookupQualified("P::b")) != 1 {
		t.Errorf("the session's index lacks P::b after the edits (%v)", err)
	}
	res, err := s.Finish()
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if got := string(res[0].Content); !strings.Contains(got, "a = 7;") || !strings.Contains(got, "b = 3;") {
		t.Errorf("edited notation:\n%s", got)
	}
}

// What the operations leave is judged once, at Finish, so a usage may be made before its type.
func TestSessionJudgesWhatItsOperationsLeave(t *testing.T) {
	open := func() *Session { return beginSession(t, loadContent(t, "session.sysml", "package P;\n")) }
	s := open()
	usage := Operation{Kind: OpAddMember, Owner: "P", MemberKind: "part", MemberName: "x", Type: "X"}
	if _, err := s.Apply(0, "", Unplaced, usage); err != nil {
		t.Fatalf("usage: %v", err)
	}
	if _, err := s.Apply(1, "", Unplaced, AddMember("P", "part def", "X")); err != nil {
		t.Fatalf("definition: %v", err)
	}
	if _, err := s.Finish(); err != nil {
		t.Errorf("a usage made before its type: %v", err)
	}

	s = open()
	if _, err := s.Apply(0, "", Unplaced, usage); err != nil {
		t.Fatalf("usage: %v", err)
	}
	var refusal *Error
	if _, err := s.Finish(); !errors.As(err, &refusal) || refusal.Failure != FailureResultInvalid {
		t.Errorf("a usage left without its type: %v; want a result-invalid refusal", err)
	}
	if _, err := open().Finish(); !errors.As(err, &refusal) || refusal.Failure != FailureNoOperations {
		t.Errorf("a session of no operation: %v; want a no-operations refusal", err)
	}
}

const (
	sessionTypes  = "package Types {\n    part def Old;\n}\n"
	sessionUsages = "package Usages {\n    part old : Types::Old;\n    attribute kept = 1;\n}\n"
)

// The documents are judged together once the last operation is made: a usage is typed in one
// document by a definition a later operation adds to another, with operations on the first between.
func TestSessionJudgesItsDocumentsTogether(t *testing.T) {
	s := beginSession(t, loadEditableWorkspace(t, "usages.sysml", sessionUsages, map[string]string{"types.sysml": sessionTypes}))
	ops := []struct {
		doc string
		op  Operation
	}{
		{"usages.sysml", Operation{Kind: OpAddMember, Owner: "Usages", MemberKind: "part", MemberName: "fresh", Type: "Types::New"}},
		{"types.sysml", AddMember("Types", "part def", "New")},
		{"usages.sysml", SetValue("Usages::kept", "2")},
	}
	for i, o := range ops {
		if _, err := s.Apply(i, o.doc, Unplaced, o.op); err != nil {
			t.Fatalf("operation %d: %v", i, err)
		}
	}
	res, err := s.Finish()
	if err != nil {
		t.Fatalf("a usage made in one document before its type in another: %v", err)
	}
	if len(res) != 2 || res[0].Name != "types.sysml" || !strings.Contains(string(res[0].Content), "part def New;") ||
		!strings.Contains(string(res[1].Content), "part fresh : Types::New;") || !strings.Contains(string(res[1].Content), "kept = 2;") {
		t.Errorf("rewritten documents: %+v", res)
	}
}

// An element is removed before what refers to it, in whichever document, when a later
// operation removes or rewrites the reference; one left written refuses the delete that owed it.
func TestSessionRemovesAnElementBeforeItsReferrer(t *testing.T) {
	open := func() *Session {
		return beginSession(t, loadEditableWorkspace(t, "usages.sysml", sessionUsages, map[string]string{"types.sysml": sessionTypes}))
	}
	s := open()
	if _, err := s.Apply(0, "types.sysml", sessionPlace(t, s, "types.sysml", "Types::Old"), Delete("", false)); err != nil {
		t.Fatalf("removing the definition first: %v", err)
	}
	if _, err := s.Apply(1, "usages.sysml", sessionPlace(t, s, "usages.sysml", "Usages::old"), Delete("", false)); err != nil {
		t.Fatalf("removing the usage: %v", err)
	}
	res, err := s.Finish()
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if len(res) != 2 || strings.Contains(string(res[0].Content), "Old") || strings.Contains(string(res[1].Content), "old") {
		t.Errorf("rewritten documents: %+v", res)
	}

	s = open()
	if _, err := s.Apply(0, "usages.sysml", Unplaced, SetValue("Usages::kept", "2")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(1, "types.sysml", sessionPlace(t, s, "types.sysml", "Types::Old"), Delete("", false)); err != nil {
		t.Fatalf("removing the definition: %v", err)
	}
	var refusal *Error
	if _, err := s.Finish(); !errors.As(err, &refusal) || refusal.Failure != FailureDeleteReferenced || refusal.OperationIndex != 1 ||
		len(refusal.Referrers) != 1 || refusal.Referrers[0] != (Referrer{Name: "Usages::old", Document: "usages.sysml"}) {
		t.Errorf("a reference left written: %+v; want operation 1 refused for Usages::old", err)
	}
}

// An element no name reaches is edited where it is declared.
func TestSessionEditsAnUnnamedElement(t *testing.T) {
	src := "package P {\n    part def A;\n    part : A;\n    attribute : ScalarValues::Integer = 1;\n}\n"
	m := loadContent(t, "session.sysml", src)
	s := beginSession(t, m)
	if _, err := s.Apply(0, "", strings.Index(src, "attribute :"), SetValue("", "2")); err != nil {
		t.Fatalf("setting an unnamed attribute's value: %v", err)
	}
	if _, err := s.Apply(1, "", strings.Index(src, "part :"), Delete("", false)); err != nil {
		t.Fatalf("removing an unnamed part: %v", err)
	}
	res, err := s.Finish()
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if got := string(res[0].Content); strings.Contains(got, "part :") || !strings.Contains(got, "Integer = 2;") {
		t.Errorf("edited notation:\n%s", got)
	}
	s = beginSession(t, m)
	var refusal *Error
	if _, err := s.Apply(0, "", strings.Index(src, "part :"), Rename("", "named")); !errors.As(err, &refusal) || refusal.Failure != FailureNotNamed {
		t.Errorf("renaming an element that declares no name: %v; want a not-named refusal", err)
	}
}

// Operations that cannot affect each other are made in one reading of their document,
// and one that depends on another has the document read again.
func TestSessionReadsADocumentOnceForIndependentOperations(t *testing.T) {
	var src strings.Builder
	src.WriteString("package P {\n")
	names := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	for _, name := range names {
		src.WriteString("    part def " + strings.ToUpper(name) + " {\n        attribute " + name + " = 1;\n    }\n")
	}
	src.WriteString("}\n")
	m := loadContent(t, "session.sysml", src.String())
	reads := 0
	m.Indexed = func(*symbols.Index, *source.SourceFile, *ast.RootNamespace) { reads++ }
	s := beginSession(t, m)
	i := 0
	for _, name := range names {
		owner := "P::" + strings.ToUpper(name)
		for _, op := range []Operation{SetValue(owner+"::"+name, "2"), AddMember(owner, "attribute", "extra")} {
			if _, err := s.Apply(i, "", Unplaced, op); err != nil {
				t.Fatalf("operation %d: %v", i, err)
			}
			i++
		}
	}
	if reads != 0 {
		t.Errorf("%d independent operations read the document %d times while they were made", i, reads)
	}
	if _, err := s.Apply(i, "", Unplaced, SetValue("P::A::extra", "3")); err != nil {
		t.Fatalf("an operation on an element an earlier one added: %v", err)
	}
	res, err := s.Finish()
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	got := string(res[0].Content)
	if strings.Count(got, "= 2;") != len(names) || strings.Count(got, "attribute extra") != len(names) || !strings.Contains(got, "attribute extra = 3;") {
		t.Errorf("edited notation:\n%s", got)
	}
	if reads == 0 || reads > 4 {
		t.Errorf("the document was read %d times for %d operations", reads, i+1)
	}
}
