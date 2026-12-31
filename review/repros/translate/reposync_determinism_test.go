//go:build review_repro

package translate_repro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/sysmlapi"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// settleViews ranges over the views map and returns the first ambiguous
// metaclass it meets, so the subject named in AmbiguousMetaclassError changes
// from run to run on the same input.
func TestReposyncAmbiguousMetaclassDiagnosticIsNondeterministic(t *testing.T) {
	local := rdf.NewGraph()
	for _, id := range []string{"A", "B", "C"} {
		s := rdf.ElementIRIForID(id)
		local.Add(s, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("PartUsage"))
		local.Add(s, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("ItemUsage"))
	}
	seen := map[string]int{}
	for i := 0; i < 20; i++ {
		_, err := reposync.Diff(local, rdf.NewGraph(), reposync.Options{
			Representation: sysmlapi.Representation{},
		})
		if err == nil {
			t.Fatal("expected an AmbiguousMetaclassError, got nil")
		}
		seen[err.Error()]++
	}
	if len(seen) > 1 {
		t.Fatalf("the same graph produced %d different diagnostics across 20 runs: %v", len(seen), seen)
	}
}
