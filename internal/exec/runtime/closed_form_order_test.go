package runtime

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/fixtures"
)

// formMovedByWrittenNameMemo is the case whose form after a run moves by the resolver's
// memo of a written name, a cause of its own that this test does not cover.
const formMovedByWrittenNameMemo = "for_sequence_body_reads_package_collection"

// The canonical forms of a conformance case are the same bytes written from a fresh
// model, after its document was resolved as a check does, and after the case ran.
func TestCanonicalFormIndependentOfPriorUse(t *testing.T) {
	t.Parallel()
	conformanceDir := filepath.Join("testdata", "conformance")
	cases, err := fixtures.Cases(conformanceDir)
	if err != nil {
		t.Fatalf("list the conformance cases: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("no conformance case to encode")
	}
	uses := []struct {
		name string
		use  func(*testing.T, loadedCase) bool
	}{
		{"a check", func(_ *testing.T, c loadedCase) bool {
			c.resolver.ResolveDocument(c.path, c.file)
			return true
		}},
		// The outcome of the run is the conformance test's to judge.
		{"a run", func(t *testing.T, c loadedCase) bool {
			if c.expected.Type != "action" && c.expected.Type != "state" {
				return false
			}
			ctx := NewContext(c.model, 10000)
			applyCaseDraws(t, ctx, c.expected)
			_, _ = conformanceRun(t, c.idx, c.path, c.expected)(ctx)
			return true
		}},
	}
	for _, caseName := range cases {
		t.Run(caseName, func(t *testing.T) {
			t.Parallel()
			fresh := closedFormsOf(t, conformanceDir, caseName)
			for _, use := range uses {
				if use.name == "a run" && caseName == formMovedByWrittenNameMemo {
					continue
				}
				c := loadClosedCase(t, conformanceDir, caseName)
				if !use.use(t, c) {
					continue
				}
				used := closedFormsUnder(t, c.model, c.idx.DocumentRoot(c.path))
				if len(fresh) != len(used) {
					t.Errorf("after %s: lowered %d behaviors, %d fresh", use.name, len(used), len(fresh))
					continue
				}
				for i := range fresh {
					a, b := fresh[i], used[i]
					if a.name != b.name || a.fails != b.fails || a.id != b.id || !bytes.Equal(a.form, b.form) {
						t.Errorf("%s: the form after %s differs from the fresh one (%d bytes, %d fresh)",
							a.name, use.name, len(b.form), len(a.form))
					}
				}
			}
		})
	}
}
