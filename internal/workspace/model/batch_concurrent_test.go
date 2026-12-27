package model

import (
	"fmt"
	"sync"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// Batches opened at once over a record cache each read the library's identity,
// which the index memoizes on first use: under -race they must not write it together.
func TestConcurrentBatchesReadTheLibraryIdentityInTurn(t *testing.T) {
	cache, err := libs.NewCacheIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorkspace(WithRecordCache(cache))
	const batches = 8
	var wg sync.WaitGroup
	for i := range batches {
		wg.Go(func() {
			name := fmt.Sprintf("b%d.sysml", i)
			w.OpenAll([]Input{{Name: name, Content: fmt.Appendf(nil, "package B%d { part def A; }\n", i), Version: 1}})
		})
	}
	wg.Wait()
	if got := len(w.DocumentNames()); got != batches {
		t.Fatalf("the workspace holds %d documents, want %d", got, batches)
	}
}
