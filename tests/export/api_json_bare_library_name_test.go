package export_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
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
	// The interchange form carries a name only where it does not resolve, so the imported Real
	// is the library's there too and no carrier restates it.
	document, err = export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	if typ, _ := typingAndSubsetting(t, document); typ != realID {
		t.Errorf("in the interchange form, with the import, Real is typed by %q, want %q", typ, realID)
	}
	if bytes.Contains(document, []byte(`"body": "Real"`)) || bytes.Contains(document, []byte(`"body":"Real"`)) {
		t.Errorf("the interchange form carries Real as an unresolved name though the import resolves it")
	}
}

// A dependency that names some ends and resolves others relates all of them: its source and
// target are every client and every supplier, in the order stated.
func TestMixedDependencyEndsAreAllRelatedInTheInterchangeForm(t *testing.T) {
	t.Parallel()
	const model = `package P {
    part a;
    part b;
    part c;
    dependency m from a, Missing, c to Gone, b;
}
`
	document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]json.RawMessage
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, element := range elements {
		var metaclass string
		if json.Unmarshal(element["@type"], &metaclass) != nil || metaclass != "Dependency" {
			continue
		}
		found = true
		ids := func(key string) []string {
			var references []struct {
				ID string `json:"@id"`
			}
			if err := json.Unmarshal(element[key], &references); err != nil {
				t.Fatalf("%s: %v", key, err)
			}
			out := make([]string, len(references))
			for i, reference := range references {
				out[i] = reference.ID
			}
			return out
		}
		client, supplier := ids("client"), ids("supplier")
		if len(client) != 3 || len(supplier) != 2 {
			t.Fatalf("the dependency has clients %v and suppliers %v, want three and two", client, supplier)
		}
		if source := ids("source"); !slices.Equal(source, client) {
			t.Errorf("source is %v, want the clients %v", source, client)
		}
		if target := ids("target"); !slices.Equal(target, supplier) {
			t.Errorf("target is %v, want the suppliers %v", target, supplier)
		}
		if related, want := ids("relatedElement"), slices.Concat(client, supplier); !slices.Equal(related, want) {
			t.Errorf("relatedElement is %v, want %v", related, want)
		}
	}
	if !found {
		t.Fatal("the document holds no Dependency")
	}
	back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "dependency m from a, Missing, c to Gone, b;"; !strings.Contains(string(back), want) {
		t.Errorf("the notation read back lacks %q\n%s", want, back)
	}
}
