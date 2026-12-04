package passes

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A qualified name reads a member through the generals as a chain does, and a subsetted feature
// the library declares is accessible from anywhere: each fixture's errors are the pilot's.
// The constraint tier is skipped past an unresolved name, so that fixture compares those alone.
func TestQualifiedMemberReadsMatchThePilot(t *testing.T) {
	dir := filepath.Join("testdata", "qualified_member_paths")
	for _, c := range []struct {
		name       string
		accessible bool
	}{{"unresolved", false}, {"accessible", true}, {"library", true}, {"library_reference", true}, {"node_parameters", true}} {
		t.Run(c.name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(dir, c.name+".sysml"))
			if err != nil {
				t.Fatal(err)
			}
			pilot, err := os.ReadFile(filepath.Join(dir, c.name+".pilot.txt"))
			if err != nil {
				t.Fatal(err)
			}
			want := map[string][]int{}
			for _, line := range strings.Split(strings.TrimSpace(string(pilot)), "\n") {
				n, err := strconv.Atoi(strings.Split(line, ":")[1])
				if err != nil {
					t.Fatalf("pilot line %q: %v", line, err)
				}
				switch {
				case strings.Contains(line, "Couldn't resolve reference"):
					want["unresolved"] = append(want["unresolved"], n)
				case strings.Contains(line, msgSubsettingFeaturingTypes):
					want["subsetting-featuring-types"] = append(want["subsetting-featuring-types"], n)
				default:
					t.Fatalf("pilot line %q is neither refusal", line)
				}
			}
			codes := []string{"unresolved"}
			if c.accessible {
				codes = append(codes, "subsetting-featuring-types")
			}
			for _, code := range codes {
				slices.Sort(want[code])
				if got := errorLines(t, string(src), code); !slices.Equal(got, want[code]) {
					t.Errorf("%s at lines %v, the pilot refuses %v", code, got, want[code])
				}
			}
		})
	}
}
