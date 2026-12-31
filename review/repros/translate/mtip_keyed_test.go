//go:build review_repro

package translate_repro_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/mtip"
)

func mtipPlacements(keys []string) string {
	var elements strings.Builder
	for i, key := range keys {
		fmt.Fprintf(&elements, `<element _dtype="dict" key="%s"><relationship_metadata _dtype="dict"><top _dtype="int">-10</top><bottom _dtype="int">-20</bottom><left _dtype="int">%d</left><right _dtype="int">100</right></relationship_metadata><id _dtype="str">_e%s</id><type _dtype="str">sysml.Class</type></element>`, key, i, key)
	}
	return `<?xml version="1.0"?><packet><metadata><mtipVersion>x</mtipVersion></metadata><data><id _dtype="dict"><cameo _dtype="str">_d</cameo></id><relationships _dtype="dict"><element _dtype="list">` + elements.String() + `</element></relationships><type _dtype="str">sysml.BlockDefinitionDiagram</type></data></packet>`
}

// keyed's comparator returns false whenever either key is non-numeric, which
// is not a strict weak ordering; numeric keys separated by a non-numeric key
// are not sorted at all.
func TestMTIPKeyedDoesNotSortNumericKeysAroundNonNumeric(t *testing.T) {
	ex, err := mtip.Parse([]byte(mtipPlacements([]string{"10", "x", "2"})))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range ex.Diagrams[0].Placements {
		got = append(got, p.ID)
	}
	// The numeric keys are 10 and 2; in ascending key order _e2 must precede
	// _e10 wherever the non-numeric entry is placed.
	i2, i10 := -1, -1
	for i, id := range got {
		switch id {
		case "_e2":
			i2 = i
		case "_e10":
			i10 = i
		}
	}
	if i2 > i10 {
		t.Fatalf("numeric placements are not sorted across a non-numeric key: keys [10 x 2] -> %v", got)
	}
}
