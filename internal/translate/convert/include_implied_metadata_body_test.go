package convert

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// A metadata body's `k = 5` owns the Redefinition of the feature it names, which is not implied, so
// it has no implied Subsetting of its value's result (KerML checkFeatureValuationSpecialization
// holds only of a feature whose owned specializations are all implied); `:>> k = 5` states the
// same element and is written the same way.
func TestIncludedMetadataBodyValueIsNoImpliedSubsetting(t *testing.T) {
	const model = `package P {
    metadata def M { attribute k; ref e; }
    part v;
    part bare { @M { k = 5; e = v; } }
    part stated { @M { :>> k = 5; redefines e = v; } }
    attribute plain = 5;
}
`
	graph, err := ModelGraph([]Input{{Name: "m.sysml", Data: []byte(model)}}, Options{IncludeImplied: true})
	if err != nil {
		t.Fatal(err)
	}
	valued, plain := 0, 0
	for _, subject := range graph.Subjects() {
		hasValue, impliedSubsettings := false, 0
		for _, relationship := range graph.Objects(subject, rdf.SysML+"ownedRelationship") {
			switch rdf.LocalName(graph.Type(relationship)) {
			case "FeatureValue":
				hasValue = true
			case "Subsetting":
				if graph.BoolValue(relationship, rdf.SysML+"isImplied") {
					impliedSubsettings++
				}
			}
		}
		if !hasValue {
			continue
		}
		if strings.HasSuffix(subject.Value, "plain") {
			plain = impliedSubsettings
			continue
		}
		valued++
		if impliedSubsettings != 0 {
			t.Errorf("%s owns %d implied Subsettings beside its Redefinition; want none", subject.Value, impliedSubsettings)
		}
	}
	if valued != 4 || plain != 1 {
		t.Errorf("%d metadata body features with a value, and %d implied Subsettings on the plain attribute; want 4 and 1", valued, plain)
	}
}
