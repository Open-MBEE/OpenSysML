package queryexec

import (
	"context"
	"errors"
	"testing"
)

// TestRelationshipScanStopsWithItsContext: a scan its context ends fails with the
// context's error and leaves no partial table for the next execution.
func TestRelationshipScanStopsWithItsContext(t *testing.T) {
	fixture := loadExecutionFixtureFile(t, "testdata/tmt_derivation.sysml")
	tables := NewRelationshipTables()
	done, cancel := context.WithCancel(context.Background())
	cancel()
	stopped := &executor{context: fixture.context(), related: tables, interrupt: &interrupt{stop: done.Err}}
	if edges, err := stopped.relationshipEdges(relationshipDerivation); !errors.Is(err, context.Canceled) || edges != nil {
		t.Fatalf("scan under a done context = %v, %v; want no table and context.Canceled", edges, err)
	}
	if _, kept := tables.entries[relationshipDerivation]; kept {
		t.Fatal("a stopped scan left a table behind")
	}
	live := &executor{context: fixture.context(), related: tables, interrupt: &interrupt{stop: context.Background().Err}}
	edges, err := live.relationshipEdges(relationshipDerivation)
	if err != nil {
		t.Fatalf("scan under a live context: %v", err)
	}
	if len(edges.incoming) == 0 || len(edges.outgoing) == 0 {
		t.Fatalf("scan under a live context found no derivation edges")
	}
}
