package passes

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A member one general redefines is still read through another general that does not: a usage typed
// by a calculation whose return is renamed keeps `result` through the calculations it subsets, and
// only a redefinition on every path, or the usage's own, removes the name. Rows are the pilot's verdicts.
func TestChainedMemberIsReadThroughAGeneralThatDoesNotRedefineIt(t *testing.T) {
	for _, c := range []struct{ expr, unresolved string }{
		{"ca1.result", ""},
		{"ca1.r", ""},
		{"ca2.result", ""},
		{"ca3.result", ""},
		{"ca4.result", "result"},
		{"ca4.q", ""},
		{"ca5.result", "result"},
		{"ca5.r", "r"},
		{"ca5.s", ""},
		{"new Ca1().result", "result"},
		{"new Ca1().r", ""},
		{"new Ca2().result", ""},
		{"c1.x", ""},
		{"c1.y", ""},
		{"c2.x", ""},
		{"c3.x", "x"},
		{"c4.x", ""},
		{"c5.x", ""},
		{"new D().x", ""},
		{"new D2().x", ""},
		{"new B().x", "x"},
	} {
		t.Run(c.expr, func(t *testing.T) {
			src := `package Probe {
	private import ScalarValues::*;
	calc def Ca1 { return r : Integer = 1; }
	calc def Ca2 { return : Integer = 1; }
	calc def Ca3 { 1 }
	part def A { attribute x = 1; }
	part def B :> A { attribute y :>> x; }
	part def C :> A;
	part def D :> B, C;
	part def D2 :> C, B;
	part cu : A;
	part def Owner {
		calc ca1 : Ca1;
		calc ca2 : Ca2;
		calc ca3 : Ca3;
		calc ca4 { return q : Integer = 1; }
		calc ca5 : Ca1 { return s :>> r; }
		part c1 : B, C;
		part c2 : B :> cu;
		part c3 : B;
		part c4 : D;
		part c5 : C, B;
		attribute read = ` + c.expr + `;
	}
}
`
			if c.unresolved == "" {
				wantLibraryClean(t, src)
				return
			}
			wantLibraryDiag(t, src, "unresolved", "unresolved member: "+c.unresolved)
		})
	}
}

// Each fixture's unresolved chain members are the lines the pilot (0.63.1) refuses beside it: case
// roles, return parameters, `connect` ends and plain generals, usage and constructor alike.
func TestChainedMemberReadsMatchThePilot(t *testing.T) {
	dir := filepath.Join("testdata", "chain_member_paths")
	for _, name := range []string{"roles", "returns", "connect_ends", "generals"} {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(dir, name+".sysml"))
			if err != nil {
				t.Fatal(err)
			}
			pilot, err := os.ReadFile(filepath.Join(dir, name+".pilot.txt"))
			if err != nil {
				t.Fatal(err)
			}
			var want []int
			for _, line := range strings.Split(string(pilot), "\n") {
				if !strings.Contains(line, "Couldn't resolve reference") {
					continue
				}
				n, err := strconv.Atoi(strings.Split(line, ":")[1])
				if err != nil {
					t.Fatalf("pilot line %q: %v", line, err)
				}
				want = append(want, n)
			}
			slices.Sort(want)
			if got := errorLines(t, string(src), "unresolved"); len(want) == 0 || !slices.Equal(got, want) {
				t.Errorf("unresolved at lines %v, the pilot refuses %v", got, want)
			}
		})
	}
}
