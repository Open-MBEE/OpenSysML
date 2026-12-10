package export_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// toolkitNotation decodes an element document, returning the notation, the warnings and the refusal.
func toolkitNotation(t *testing.T, document []byte) ([]byte, []string, error) {
	t.Helper()
	graph, err := export.ReadAPIJSON(document)
	if err != nil {
		t.Fatalf("ReadAPIJSON: %v", err)
	}
	var warnings []string
	out, err := export.ToSysMLWarn(graph, func(message string) { warnings = append(warnings, message) })
	return out, warnings, err
}

// toolkitRewritten writes a toolkit fixture back as this mapping's element form.
func toolkitRewritten(t *testing.T, name string, options export.APIJSONOptions) []byte {
	t.Helper()
	graph, err := export.ReadAPIJSON(toolkitFixture(t, name))
	if err != nil {
		t.Fatalf("ReadAPIJSON: %v", err)
	}
	document, err := export.WriteAPIJSONWithOptions(graph, options)
	if err != nil {
		t.Fatalf("WriteAPIJSONWithOptions: %v", err)
	}
	return document
}

var toolkitRewrittenForms = []struct {
	name    string
	options export.APIJSONOptions
}{
	{name: "default"},
	{name: "interchange", options: export.APIJSONOptions{Interchange: true}},
}

// A toolkit export written back as an element document reads as the notation, and with the
// warnings, its direct read gives: by a library stub's stated name, and with its unnamed usages.
func TestToolkitExportsReadBackAsTheirDirectRead(t *testing.T) {
	t.Parallel()
	for _, fixture := range []string{
		"library_identity.toolkit.full.json",
		"qualified_usages.toolkit.compact.json",
		"p10.toolkit.compact.json",
	} {
		want, wantWarnings, err := toolkitNotation(t, toolkitFixture(t, fixture))
		if err != nil {
			t.Fatalf("%s: direct read: %v", fixture, err)
		}
		for _, form := range toolkitRewrittenForms {
			t.Run(fixture+"/"+form.name, func(t *testing.T) {
				t.Parallel()
				got, warnings, err := toolkitNotation(t, toolkitRewritten(t, fixture, form.options))
				if err != nil {
					t.Fatalf("read back: %v", err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("the notation read back differs from the direct read:\n--- want ---\n%s\n--- got ---\n%s", want, got)
				}
				if !slices.Equal(warnings, wantWarnings) {
					t.Errorf("warnings = %q, want %q", warnings, wantWarnings)
				}
			})
		}
	}
}

// A library stub the bundled library cannot match is refused read back as it is read directly:
// for the stub and its stated name, not for an element the document no longer holds.
func TestToolkitUnmatchedLibraryStubRefusesReadBack(t *testing.T) {
	t.Parallel()
	const fixture = "library_unmatched.toolkit.full.json"
	_, _, want := toolkitNotation(t, toolkitFixture(t, fixture))
	if want == nil || !strings.Contains(want.Error(), "Missing::MissingType") {
		t.Fatalf("direct read: %v, want the unmatched-library refusal", want)
	}
	for _, form := range toolkitRewrittenForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := toolkitNotation(t, toolkitRewritten(t, fixture, form.options))
			if err == nil || err.Error() != want.Error() {
				t.Errorf("read back: %v\nwant: %v", err, want)
			}
		})
	}
}

// A library stub the interchange form keeps states what the schema requires of its metaclass:
// its name from its qualified name, a boolean at its default, each other property empty.
func TestToolkitKeptLibraryStubIsStatedInFull(t *testing.T) {
	t.Parallel()
	rewritten := toolkitRewritten(t, "library_identity.toolkit.full.json", export.APIJSONOptions{Interchange: true})
	var elements []map[string]any
	if err := json.Unmarshal(rewritten, &elements); err != nil {
		t.Fatal(err)
	}
	for _, element := range elements {
		if element["qualifiedName"] != "ScalarValues::Real" {
			continue
		}
		for key, want := range map[string]any{
			"name": "Real", "declaredName": "Real", "isAbstract": false, "owner": nil,
			"ownedRelationship": []any{}, "feature": []any{}, "shortName": nil, "isConjugated": false,
		} {
			if got, stated := element[key]; !stated || !reflect.DeepEqual(got, want) {
				t.Errorf("%s = %v (stated %t), want %v", key, got, stated, want)
			}
		}
		return
	}
	t.Fatal("the element document holds no stub for ScalarValues::Real")
}

// toolkitStubAlsoTyped reads library_identity with its foreign-id stub (a DataType) also typed class.
func toolkitStubAlsoTyped(t *testing.T, class string) *rdf.Graph {
	t.Helper()
	graph, err := export.ReadAPIJSON(toolkitFixture(t, "library_identity.toolkit.full.json"))
	if err != nil {
		t.Fatalf("ReadAPIJSON: %v", err)
	}
	stub := rdf.IRI("urn:sysmlv2:element:11111111-2222-4333-8444-555555555555")
	if graph.Type(stub) != rdf.SysML+"DataType" {
		t.Fatalf("the stub's rdf:type is %q, want a DataType", graph.Type(stub))
	}
	graph.Add(stub, rdf.IRI(rdf.RDFType), rdf.IRI(rdf.SysML+class))
	return graph
}

// A library stub typed by a metaclass and one it specializes is written as the more specific,
// as the notation reader takes it, so the element document reads back as the direct read.
func TestLibraryStubOfTwoTypesIsWrittenAsItsMostSpecific(t *testing.T) {
	t.Parallel()
	var wantWarnings []string
	want, err := export.ToSysMLWarn(toolkitStubAlsoTyped(t, "Classifier"), func(message string) {
		wantWarnings = append(wantWarnings, message)
	})
	if err != nil {
		t.Fatalf("direct read: %v", err)
	}
	for _, form := range toolkitRewrittenForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			document, err := export.WriteAPIJSONWithOptions(toolkitStubAlsoTyped(t, "Classifier"), form.options)
			if err != nil {
				t.Fatalf("WriteAPIJSONWithOptions: %v", err)
			}
			if !bytes.Contains(document, []byte(`"DataType"`)) {
				t.Errorf("the element document does not type the stub a DataType")
			}
			got, warnings, err := toolkitNotation(t, document)
			if err != nil {
				t.Fatalf("read back: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("the notation read back differs from the direct read:\n--- want ---\n%s\n--- got ---\n%s", want, got)
			}
			if !slices.Equal(warnings, wantWarnings) {
				t.Errorf("warnings = %q, want %q", warnings, wantWarnings)
			}
		})
	}
}

// A library stub whose types are not one specialization chain names no single metaclass.
func TestLibraryStubOfUnrelatedTypesIsRefused(t *testing.T) {
	t.Parallel()
	for _, form := range toolkitRewrittenForms {
		_, err := export.WriteAPIJSONWithOptions(toolkitStubAlsoTyped(t, "Package"), form.options)
		if err == nil || !strings.Contains(err.Error(), "2 rdf:type statements") {
			t.Errorf("%s: WriteAPIJSONWithOptions: %v, want the refusal of its two rdf:types", form.name, err)
		}
	}
}
