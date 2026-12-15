package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// TestImportFilterBracketsEachOwnTheirMembership pins `[c1][c2]` as a filter package owning one
// ElementFilterMembership per bracket (KerML 8.2.3.4.2), not one membership of their conjunction.
func TestImportFilterBracketsEachOwnTheirMembership(t *testing.T) {
	t.Parallel()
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

// The interchange form states no member index, so the brackets read back in ownedRelationship order.
func TestImportFilterBracketsReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	for _, brackets := range []string{"[true]", "[true][not false]", "[not false][true][true and false]", "[@S]", "[@S][true]"} {
		t.Run(brackets, func(t *testing.T) {
			want := "private import M::**" + brackets + ";"
			src := "package T {\n    metadata def S;\n    package M {\n        part a;\n    }\n    package F {\n        " + want + "\n    }\n}\n"
			document, err := convert.ConvertWith("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
			if err != nil {
				t.Fatal(err)
			}
			back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(back), want) {
				t.Errorf("the notation read back should state %q\n%s", want, back)
			}
		})
	}
}
