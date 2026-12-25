package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A relationship keeps every name it leaves unresolved in the interchange form, whichever end
// states it: both ends of a keyword-first member, each supplier of a dependency, the type a
// disjoining, unioning or expose names, and the port definition a `~P` typing conjugates.
func TestUnresolvedRelationshipEndsReadBackFromTheInterchangeForm(t *testing.T) {
	for _, c := range []struct {
		name, file, src string
		carried         int
		want            []string
	}{
		{"keyword-first members", "m.kerml", `package K {
    classifier A;
    feature f;
    specialization Gen subtype Left specializes Right;
    typing customer typed by Person;
    subset mine subsets theirs;
    redefinition narrow redefines wide;
    disjoining apart disjoint Here from There;
    inverting parent_child inverse Person::parent of Person::child;
    subtype A specializes Gone;
    disjoint Lost from A;
}
`, 15, []string{ // 14 names; Person twice, on the typing member and on the FeatureTyping written under it
			"specialization Gen subtype Left specializes Right;",
			"typing customer typed by Person;",
			"subset mine subsets theirs;",
			"redefinition narrow redefines wide;",
			"disjoining apart disjoint Here from There;",
			"inverting parent_child inverse Person::parent of Person::child;",
			"subtype A specializes Gone;",
			"disjoint Lost from A;",
		}},
		{"owned relationships", "m.kerml", `package K {
    classifier A;
    classifier B unions Nope1, A;
    classifier C disjoint from Nope2;
    classifier D intersects A, Nope3;
    classifier E differences Nope4, Nope5;
}
`, 5, []string{
			"classifier B unions Nope1, A;",
			"classifier C disjoint from Nope2;",
			"classifier D intersects A, Nope3;",
			"classifier E differences Nope4, Nope5;",
		}},
		{"dependencies, exposes and conjugated ports", "m.sysml", `package P {
    part def A;
    dependency d from A to Nope1, Nope2;
    dependency from Nope3, A to Nope4;
    view v {
        expose Missing;
        expose Gone::*;
    }
    part y {
        port p : ~Nope5;
        port q : ~Far::Nope6;
    }
}
`, 8, []string{
			"dependency d from A to Nope1, Nope2;",
			"dependency from Nope3, A to Nope4;",
			"expose Missing;",
			"expose Gone::*;",
			"port p : ~Nope5;",
			"port q : ~Far::Nope6;",
		}},
	} {
		for id, options := range map[string]convert.Options{
			"qualified ids": {Interchange: true},
			"uuids":         {Interchange: true, ID: export.IDUUID},
		} {
			name := c.name + ", " + id
			document, err := convert.ConvertWith(c.file, []byte(c.src), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatalf("%s: to the interchange form: %v", name, err)
			}
			if bytes.Contains(document, []byte(`"sysx:`)) {
				t.Errorf("%s: the interchange form states a key of the mapping's own", name)
			}
			if got := bytes.Count(document, []byte("x-sysmlv2-unresolved-reference")); got != c.carried {
				t.Errorf("%s: %d names are carried, want the %d the model leaves unresolved", name, got, c.carried)
			}
			back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
			if err != nil {
				t.Fatalf("%s: read back: %v", name, err)
			}
			for _, want := range c.want {
				if !strings.Contains(string(back), want) {
					t.Errorf("%s: the notation read back lacks %q\n%s", name, want, back)
				}
			}
			again, err := convert.ConvertWith(c.file, back, convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatalf("%s: the notation read back does not convert: %v\n%s", name, err, back)
			}
			if !bytes.Equal(document, again) {
				t.Errorf("%s: the notation read back states a different model\n%s", name, back)
			}
		}
	}
}
