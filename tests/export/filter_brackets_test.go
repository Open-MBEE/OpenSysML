package export_test

import (
	"testing"
)

// TestImportFilterBracketsEachOwnTheirMembership pins `[c1][c2]` as a filter package owning one
// ElementFilterMembership per bracket (KerML 8.2.3.4.2), not one membership of their conjunction.
func TestImportFilterBracketsEachOwnTheirMembership(t *testing.T) {
	src := `package T {
    metadata def Structure;
    metadata def Approval;
    package M {
        part a {
            @Structure;
            @Approval;
        }
    }
    package F {
        private import M::**[@Structure][@Approval];
    }
    package G {
        private import M::**[@Structure and @Approval];
    }
}
`
	turtle := roundTripsExactly(t, src)
	if back := toNotation(t, withoutSourceText(t, turtle)); back != src {
		t.Errorf("without source text the notation reads back as:\n%s", back)
	}
	filters := map[string]int{}
	for _, element := range apiJSONOf(t, src) {
		if element["@type"] != "ElementFilterMembership" {
			continue
		}
		namespace, _ := element["membershipOwningNamespace"].(map[string]any)
		id, _ := namespace["@id"].(string)
		filters[id]++
	}
	counts := map[int]int{}
	for _, count := range filters {
		counts[count]++
	}
	if len(filters) != 2 || counts[2] != 1 || counts[1] != 1 {
		t.Errorf("the filter packages own %v element filter memberships, want two for `[c1][c2]` and one for `[c1 and c2]`", filters)
	}
}
