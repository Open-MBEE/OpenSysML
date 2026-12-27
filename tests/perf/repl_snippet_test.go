package perf

import "testing"

// The snippets BenchmarkREPLSubmitSnippet submits replace one another, so every
// iteration measures a submission into the same session: with a package name per
// iteration the session grew with b.N and the benchmark timed an ever larger model.
func TestREPLSnippetBenchmarkKeepsTheSessionSteady(t *testing.T) {
	s := loadedSession(t, syntheticPath(t))
	if res := s.Submit(replSnippet(0)); len(res.Diagnostics) > 0 {
		t.Fatalf("diag: %v", res.Diagnostics[0].Message)
	}
	size := len(s.Text())
	for i := 1; i <= 12; i++ {
		if res := s.Submit(replSnippet(i)); len(res.Diagnostics) > 0 {
			t.Fatalf("submission %d: %v", i, res.Diagnostics[0].Message)
		}
		if got := len(s.Text()); got != size {
			t.Fatalf("submission %d left a session of %d bytes, the first %d: the benchmark accumulates", i, got, size)
		}
	}
}
