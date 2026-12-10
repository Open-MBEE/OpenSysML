package passes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// A payload redefining a feature named through an alias or by a qualified name is judged as the one
// naming it through an import: the pilot accepts every document, and so does strict conformance.
func TestStrictRedefinitionReadsAnAliasAndAQualifiedNameAsAnImport(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "redefinition_named_forms", "*.sysml"))
	if err != nil || len(files) != 48 {
		t.Fatalf("fixtures = %d (%v), want 48", len(files), err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range strictRedefinitionDiags(t, filepath.Base(file), string(src), diag.ConformanceStrict) {
				if d.Severity == diag.SeverityError {
					t.Errorf("%s: %s", d.Code, d.Message)
				}
			}
		})
	}
}
