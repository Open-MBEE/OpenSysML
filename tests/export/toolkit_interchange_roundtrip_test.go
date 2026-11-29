package export_test

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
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
// warnings, its direct read gives: by a stub's stated name, a `{"@ref"}` name, an unnamed usage.
func TestToolkitExportsReadBackAsTheirDirectRead(t *testing.T) {
	t.Parallel()
	for _, fixture := range []string{
		"library_identity.toolkit.full.json",
		"p10.toolkit.compact.json",
		"qualified_usages.toolkit.compact.json",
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

// A reference this mapping cannot resolve to an id is stated in the interchange form by name,
// at the property the metaclass declares, rather than left out with nothing said.
func TestAPIJSONInterchangeStatesUnresolvedReferencesByName(t *testing.T) {
	t.Parallel()
	document := toolkitRewritten(t, "p10.toolkit.compact.json", export.APIJSONOptions{Interchange: true})
	named := regexp.MustCompile(`"memberElement":\s*\{\s*"@ref":\s*"kg"\s*\}`)
	if count := len(named.FindAll(document, -1)); count != 2 {
		t.Errorf("the interchange form names kg %d times, want 2 as the export does", count)
	}
	if bytes.Contains(document, []byte("sysx:")) {
		t.Error("the interchange form states a sysx: key")
	}
}
