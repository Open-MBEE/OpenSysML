package repl

import (
	"strings"
	"testing"
)

const performedReferenceSource = `
package test {
	private import ScalarValues::*;
	action outer {
		action increment {
			in x : Integer = 2;
			out result : Integer;
			assign result := x + 5;
		}
		first start;
		perform action doIt references increment;
		done;
		succession first start then doIt;
		succession first doIt then done;
	}
}
`

// A feature a performed action has from the action it references is named through it
// after a run of its performer as before one.
func TestPerformedReferenceFeatureResolvesAfterARun(t *testing.T) {
	for _, before := range [][]string{nil, {"%action test::outer", "%continue"}} {
		s := loadSource(t, performedReferenceSource)
		for _, cmd := range before {
			run(t, s, cmd)
		}
		if got := evalOK(t, s, "test::outer::doIt::x"); !strings.HasSuffix(got, "= [2]") {
			t.Errorf("after %v: test::outer::doIt::x = %s, want [2]", before, got)
		}
	}
}
