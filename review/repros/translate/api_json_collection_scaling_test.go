//go:build review_repro

package translate_repro_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

func ownerCollectionDoc(n int) []byte {
	var b strings.Builder
	b.WriteString(`[{"@type":"Package","@id":"P","declaredName":"P","ownedRelationship":[`)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"@id":"m%d"}`, i)
	}
	b.WriteString(`]}]`)
	return []byte(b.String())
}

func measureReadAPIJSON(t *testing.T, n int) time.Duration {
	t.Helper()
	doc := ownerCollectionDoc(n)
	best := time.Hour
	for i := 0; i < 3; i++ {
		start := time.Now()
		if _, err := export.ReadAPIJSON(doc); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d < best {
			best = d
		}
	}
	return best
}

// apiJSONCollection checks every array member against all earlier members,
// making import quadratic in the collection size. Doubling from 2,000 to 4,000
// members takes roughly 4x here instead of ~2x.
func TestAPIJSONCollectionImportIsQuadratic(t *testing.T) {
	small := measureReadAPIJSON(t, 2000)
	large := measureReadAPIJSON(t, 4000)
	t.Logf("2000 members: %v; 4000 members: %v; ratio %.2fx", small, large, float64(large)/float64(small))
	if float64(large)/float64(small) > 2.6 {
		t.Fatalf("import time grew %.2fx for 2x members (2000: %v, 4000: %v), showing quadratic duplicate detection", float64(large)/float64(small), small, large)
	}
}
