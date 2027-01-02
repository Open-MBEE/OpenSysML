package edit

import (
	"errors"
	"strings"
	"testing"
)

// A session makes each operation on the notation the ones before it left: the
// same value is set twice, and the second edit is placed in the edited text.
func TestSessionMakesOperationsInOrder(t *testing.T) {
	src := "package P {\n    attribute a = 1;\n    attribute b = 2;\n}\n"
	s, err := Begin(loadContent(t, "session.sysml", src))
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	for i, op := range []Operation{SetValue("P::a", "1000"), SetValue("P::a", "7"), SetValue("P::b", "3")} {
		found := string(s.Content())
		docs, err := s.Apply(i, op)
		if err != nil {
			t.Fatalf("operation %d: %v", i, err)
		}
		for _, a := range docs[0].Applied {
			if got := found[a.Span.Offset:a.Span.End()]; got != a.OldText {
				t.Errorf("operation %d replaced %q where the notation it found holds %q", i, a.OldText, got)
			}
		}
	}
	if len(s.Index().LookupQualified("P::b")) != 1 {
		t.Error("the session's index lacks P::b after the edits")
	}
	res, err := s.Finish()
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if got := string(res.Content); !strings.Contains(got, "a = 7;") || !strings.Contains(got, "b = 3;") {
		t.Errorf("edited notation:\n%s", got)
	}
}

// What the operations leave is judged once, at Finish, so a usage may be made before its type.
func TestSessionJudgesWhatItsOperationsLeave(t *testing.T) {
	open := func() *Session {
		s, err := Begin(loadContent(t, "session.sysml", "package P;\n"))
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		return s
	}
	s := open()
	usage := Operation{Kind: OpAddMember, Owner: "P", MemberKind: "part", MemberName: "x", Type: "X"}
	if _, err := s.Apply(0, usage); err != nil {
		t.Fatalf("usage: %v", err)
	}
	if _, err := s.Apply(1, AddMember("P", "part def", "X")); err != nil {
		t.Fatalf("definition: %v", err)
	}
	if _, err := s.Finish(); err != nil {
		t.Errorf("a usage made before its type: %v", err)
	}

	s = open()
	if _, err := s.Apply(0, usage); err != nil {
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
