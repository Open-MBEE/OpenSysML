package repl

import (
	"fmt"
	"testing"
)

// heldMembers counts the top-level members of each session document.
func heldMembers(s *Session) map[string]int {
	held := map[string]int{}
	for _, name := range s.ws.DocumentNames() {
		if doc := s.ws.Document(name); doc != nil && doc.AST != nil {
			held[name] = len(doc.AST.Members)
		}
	}
	return held
}

// analyzedAgain runs submit and counts the top-level members the session held
// before it whose document the submission analyzed afresh.
func analyzedAgain(s *Session, submit func() Result) (int, Result) {
	held := heldMembers(s)
	stamps := make(map[string]uint64, len(held))
	for name := range held {
		stamps[name] = s.ws.AnalysisStamp(name)
	}
	res := submit()
	again := 0
	for name, members := range held {
		if s.ws.AnalysisStamp(name) != stamps[name] {
			again += members
		}
	}
	return again, res
}

const growthSubmissions = 40

func growthSubmission(i int) string {
	return fmt.Sprintf("part def V%d { part e : Lib::Engine; attribute n : ScalarValues::Integer = %d; }", i, i)
}

// A submission analyzes afresh everything typed before it. The count is
// recorded as it stands: lower it when the analysis stops repeating.
func TestSubmitAnalyzesEveryEarlierSubmissionAgain(t *testing.T) {
	s := NewSession()
	if r := s.Submit("package Lib { part def Engine; }"); len(r.Diagnostics) != 0 {
		t.Fatalf("diagnostics %v, want none", r.Diagnostics)
	}
	for i := 1; i <= growthSubmissions; i++ {
		again, r := analyzedAgain(s, func() Result { return s.Submit(growthSubmission(i)) })
		if len(r.Diagnostics) != 0 {
			t.Fatalf("submission %d: diagnostics %v, want none", i, r.Diagnostics)
		}
		if again != i {
			t.Fatalf("submission %d analyzed %d earlier members again, recorded %d", i, again, i)
		}
	}
}

// With every submission a document of its own, which nothing earlier refers
// to, no earlier one is analyzed again once the first has been.
func TestSubmitFilesAnalyzesAnEarlierFileAgainOnce(t *testing.T) {
	s := NewSession()
	file := func(i int, text string) []SourceFile {
		return []SourceFile{{Name: fmt.Sprintf("/growth/f%d.sysml", i), Text: text}}
	}
	if r := s.SubmitFiles(file(0, "package Lib { part def Engine; }")); len(r.Diagnostics) != 0 {
		t.Fatalf("diagnostics %v, want none", r.Diagnostics)
	}
	for i := 1; i <= growthSubmissions; i++ {
		again, r := analyzedAgain(s, func() Result { return s.SubmitFiles(file(i, growthSubmission(i))) })
		if len(r.Diagnostics) != 0 {
			t.Fatalf("submission %d: diagnostics %v, want none", i, r.Diagnostics)
		}
		// The first edit moves the one document a batch analyzed to the resolver.
		if want := map[bool]int{true: 1, false: 0}[i == 1]; again != want {
			t.Fatalf("submission %d analyzed %d earlier members again, want %d", i, again, want)
		}
	}
}
