//go:build review_repro

package perfrepros

import (
	"fmt"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// BenchmarkREPLSubmitSequence submits n small packages into one session after a
// warm-up submission. Every Submit rebuilds and re-analyzes the whole transcript,
// so allocs and time per submission grow with the session length.
func BenchmarkREPLSubmitSequence(b *testing.B) {
	for _, n := range []int{10, 20, 40} {
		b.Run(fmt.Sprintf("submissions=%d", n), func(b *testing.B) {
			b.StopTimer()
			sessions := make([]*repl.Session, b.N)
			for i := range sessions {
				s := repl.NewSession()
				s.Submit("package Warm { private import ScalarValues::*; attribute x : Real = 1.0; }")
				sessions[i] = s
			}
			b.StartTimer()
			b.ReportAllocs()
			for _, s := range sessions {
				for i := 0; i < n; i++ {
					s.Submit(fmt.Sprintf("package S%d { private import ScalarValues::*; attribute a : Real = %d.0; }", i, i))
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/submit")
		})
	}
}

// TestREPLBenchmarkPatternAccumulates mirrors the accumulation in
// tests/perf/perf_test.go:BenchmarkREPLSubmitSnippet: unique package names
// per submission grow the session's transcript without bound, while resubmitting
// the same package name keeps the transcript bounded.
func TestREPLBenchmarkPatternAccumulates(t *testing.T) {
	accumulating := repl.NewSession()
	accumulating.Submit("package Base { private import ScalarValues::*; attribute b : Real = 1.0; }")
	start := len(accumulating.Text())
	for i := 0; i < 5; i++ {
		accumulating.Submit(fmt.Sprintf("package Snip%d { private import ScalarValues::*; attribute a : Real = %d.0; }", i, i))
	}
	if grew := len(accumulating.Text()) - start; grew <= 0 {
		t.Fatalf("unique package names did not grow transcript: %d -> %d", start, len(accumulating.Text()))
	} else {
		t.Logf("unique package names grew transcript by %d bytes over 5 submissions", grew)
	}

	steady := repl.NewSession()
	steady.Submit("package Snip { private import ScalarValues::*; attribute a : Real = 1.0; }")
	afterFirst := len(steady.Text())
	for i := 0; i < 5; i++ {
		steady.Submit(fmt.Sprintf("package Snip { private import ScalarValues::*; attribute a : Real = %d.0; }", i+2))
	}
	t.Logf("same package name transcript length: %d -> %d", afterFirst, len(steady.Text()))
}
