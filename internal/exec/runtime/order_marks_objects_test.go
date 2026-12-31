package runtime

import (
	"slices"
	"testing"
)

// TestObjectMarksPastScanLimit: marks answer the same scanned and indexed, a rewrite
// replaces in place, and a clone is not written through.
func TestObjectMarksPastScanLimit(t *testing.T) {
	keys := make([]featureMarkKey, 3*objectMarkScanLimit)
	for i := range keys {
		keys[i] = featureMarkKey{inst: &Instance{}, fv: &FeatureValue{}}
	}
	var marks objectMarks
	for i, key := range keys {
		marks.set(key, []int64{int64(i)})
		if i == objectMarkScanLimit-1 && marks.index != nil {
			t.Fatalf("indexed at %d marks, within the scan limit", len(marks.list))
		}
		for j, earlier := range keys[:i+1] {
			if by, ok := marks.get(earlier); !ok || !slices.Equal(by, []int64{int64(j)}) {
				t.Fatalf("after %d marks, mark %d = %v, %v", i+1, j, by, ok)
			}
		}
		if _, ok := marks.get(featureMarkKey{inst: key.inst}); ok {
			t.Fatalf("after %d marks, a feature never written has one", i+1)
		}
	}
	if marks.index == nil {
		t.Fatalf("%d marks are not indexed", len(marks.list))
	}
	held := marks.clone()
	marks.set(keys[0], nil)
	marks.set(featureMarkKey{inst: &Instance{}, fv: &FeatureValue{}}, []int64{7})
	if by, ok := marks.get(keys[0]); !ok || by != nil {
		t.Fatalf("a mark rewritten clean = %v, %v", by, ok)
	}
	if len(marks.list) != len(keys)+1 {
		t.Fatalf("%d marks listed, want %d", len(marks.list), len(keys)+1)
	}
	if by, _ := held.get(keys[0]); !slices.Equal(by, []int64{0}) || len(held.list) != len(keys) {
		t.Fatalf("the clone was written through: %v, %d marks", by, len(held.list))
	}
}
