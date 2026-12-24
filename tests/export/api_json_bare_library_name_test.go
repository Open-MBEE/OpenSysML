package export_test

import (
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// typingAndSubsetting are the type of the FeatureTyping and the subsetted feature of the
// Subsetting a document states, "" where it states none.
func typingAndSubsetting(t *testing.T, document []byte) (typ, subsetted string) {
	t.Helper()
	var elements []map[string]json.RawMessage
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	reference := func(raw json.RawMessage) string {
		var ref struct {
			ID string `json:"@id"`
		}
		if len(raw) == 0 || json.Unmarshal(raw, &ref) != nil {
			return ""
		}
		return ref.ID
	}
	for _, element := range elements {
		var metaclass string
		if err := json.Unmarshal(element["@type"], &metaclass); err != nil {
			continue
		}
		switch metaclass {
		case "FeatureTyping":
			typ = reference(element["type"])
		case "Subsetting":
			subsetted = reference(element["subsettedFeature"])
		}
	}
	return typ, subsetted
}

// A bare name is a library member only where an import makes it visible: a name the model leaves
// unresolved stays a name instead of becoming whichever library member happens to share it.
func TestAPIJSONBareNameReachesTheLibraryOnlyThroughAnImport(t *testing.T) {
	t.Parallel()
	const unimported = `package P {
    part def A {
        attribute x : Real;
        attribute z :> mass;
    }
}
`
	document, err := convert.ConvertWith("m.sysml", []byte(unimported), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if typ, subsetted := typingAndSubsetting(t, document); typ != "" || subsetted != "" {
		t.Errorf("with no import, Real is typed by %q and mass subsets %q, want neither resolved", typ, subsetted)
	}

	// A graph may state the name where this converter would state the element: with the import
	// in sight the name is the library's Real, and mass, which nothing imports, is still a name.
	const imported = `package P {
    private import ScalarValues::*;
    part def A {
        attribute x : Real;
        attribute z :> mass;
    }
}
`
	turtle, err := convert.ConvertWith("m.sysml", []byte(imported), convert.FormatSysML, convert.FormatTurtle, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	real := rdf.ElementIRIForID(realID)
	named := 0
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		if triple.Object == real && graph.Type(triple.Subject) == rdf.SysML+"FeatureTyping" {
			triple.Object = rdf.String("Real")
			named++
		}
		// The annotation restates the typed triples in their order, element and all.
		return triple.Predicate.Value != rdf.AnnotationJSON+"relatedElement"
	})
	if named == 0 {
		t.Fatal("the graph does not type the attribute by the library's Real")
	}
	document, err = export.WriteAPIJSON(graph)
	if err != nil {
		t.Fatal(err)
	}
	if typ, subsetted := typingAndSubsetting(t, document); typ != realID || subsetted != "" {
		t.Errorf("with the import, Real is typed by %q and mass subsets %q, want %q and nothing", typ, subsetted, realID)
	}
}
