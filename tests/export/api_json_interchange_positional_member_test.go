package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A prefix is numbered after the members of the body it is written ahead of, so its qualified-name
// id states a later place than the one it is listed at. An unnamed member read from a graph that
// states no address takes a place the prefix does not hold, and its redefinition reads back.
func TestUnnamedMemberBesidePrefixReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    private import Metaobjects::SemanticMetadata;
    abstract requirement def Pillar {
        attribute id : ScalarValues::String[0..1];
    }
    abstract requirement pillars : Pillar[0..*] nonunique;
    metadata def <need> NeedMetadata :> SemanticMetadata {
        :>> baseType = pillars meta SysML::RequirementUsage;
    }
    #need requirement characterize {
        doc /* d */
        :>> id = "n-1";
    }
}
`
	for name, options := range map[string]convert.Options{
		"qualified ids": {Interchange: true},
		"uuids":         {Interchange: true, ID: export.IDUUID},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatal(err)
			}
			back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil {
				t.Fatalf("read back: %v", err)
			}
			for _, want := range []string{`redefines Pillar::id = "n-1";`, "metadata NeedMetadata;"} {
				if !strings.Contains(string(back), want) {
					t.Errorf("the notation read back lacks %q\n%s", want, back)
				}
			}
		})
	}
}
