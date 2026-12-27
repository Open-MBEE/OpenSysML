package reposync_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/sysmlapi"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// Of several subjects stating two metaclasses, every run reports the same one:
// the first in id order.
func TestDiffNamesTheSameAmbiguousSubjectEveryRun(t *testing.T) {
	local := rdf.NewGraph()
	for _, id := range []string{"C", "A", "D", "B"} {
		subject := rdf.ElementIRIForID(id)
		local.Add(subject, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("PartUsage"))
		local.Add(subject, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("ItemUsage"))
	}
	for run := range 50 {
		_, err := reposync.Diff(local, rdf.NewGraph(), reposync.Options{Representation: sysmlapi.Representation{}})
		var ambiguous *reposync.AmbiguousMetaclassError
		if !errors.As(err, &ambiguous) {
			t.Fatalf("run %d: err = %v, want an AmbiguousMetaclassError", run, err)
		}
		if ambiguous.Subject != "A" || !slices.Equal(ambiguous.Classes, []string{"PartUsage", "ItemUsage"}) {
			t.Fatalf("run %d: %v, want A named with PartUsage and ItemUsage", run, err)
		}
	}
}

// The declaredId statements of the minted elements are written in the order
// of the ids they replace, whatever order the mints map yields.
func TestWriteBackOrdersDeclaredIDs(t *testing.T) {
	g := rdf.NewGraph()
	mints := map[string]string{}
	var want []string
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		g.Add(rdf.ElementIRIForID(id), rdf.IRI(rdf.RDFType), rdf.SysMLTerm("PartUsage"))
		mints[id] = "minted-" + id
		want = append(want, rdf.Element+"minted-"+id)
	}
	for run := range 50 {
		var got []string
		for _, triple := range writeBack(t, g, mints).Triples() {
			if triple.Predicate.Value == rdf.OpenSysML+"declaredId" {
				got = append(got, triple.Subject.Value)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("run %d: declaredId written for %v, want %v", run, got, want)
		}
	}
}
