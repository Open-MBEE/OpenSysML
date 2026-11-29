package export_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// interchangeReadBack is the notation a toolkit export reads back as once written in the interchange form.
func interchangeReadBack(t *testing.T, name string) ([]byte, error) {
	t.Helper()
	graph, err := export.ReadAPIJSON(toolkitFixture(t, name))
	if err != nil {
		t.Fatal(err)
	}
	document, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	written, err := export.ReadAPIJSON(document)
	if err != nil {
		t.Fatal(err)
	}
	return export.ToSysMLWarn(written, nil)
}

// A derived featuringType is the owning type restated, never a `featured by` the notation states.
func TestAPIJSONInterchangeReadsBackWithoutAStatedFeaturing(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"feature_chains.toolkit.compact.json": "interface ic : II connect launchVehicle.instrumentUnit.pip to supplier.pip;",
		"flow_ends.toolkit.full.json":         "flow of Payload from source.holder.payload to target.holder.payload;",
		"satisfy_by.toolkit.full.json":        "satisfy mission by vehicle.engine;",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, err := interchangeReadBack(t, name)
			if err != nil {
				t.Fatalf("the interchange form does not read back: %v", err)
			}
			if !strings.Contains(string(out), want) {
				t.Errorf("the notation read back does not state %q:\n%s", want, out)
			}
			if strings.Contains(string(out), "featured by") {
				t.Errorf("the notation read back states a featuring no TypeFeaturing declares:\n%s", out)
			}
		})
	}
}

// interchangeReadBackRefusals are the exports whose interchange form does not read back, each with
// its refusal (https://github.com/Open-MBEE/OpenSysML/issues/2784); an entry leaves once it does.
var interchangeReadBackRefusals = map[string]string{
	"library_identity.toolkit.full.json":    "the graph defines no element with id",
	"library_unmatched.toolkit.full.json":   "the graph defines no element with id",
	"p10.toolkit.compact.json":              "a feature reference names the feature it reads",
	"qualified_usages.toolkit.compact.json": "does not read back as a reference",
}

// Every toolkit export reads back from the interchange form as the notation the export itself reads as.
func TestAPIJSONInterchangeReadsBackAsTheExportDoes(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob(filepath.Join("testdata", "interchange", "*.toolkit.*.json*"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no toolkit export found: %v", err)
	}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".gz")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, err := interchangeReadBack(t, name)
			if refusal, refused := interchangeReadBackRefusals[name]; refused {
				if err == nil || !strings.Contains(err.Error(), refusal) {
					t.Fatalf("the interchange form reads back as %v, want the refusal %q: drop the entry if it now reads back", err, refusal)
				}
				return
			}
			if err != nil {
				t.Fatalf("the interchange form does not read back: %v", err)
			}
			graph, err := export.ReadAPIJSON(toolkitFixture(t, name))
			if err != nil {
				t.Fatal(err)
			}
			want, err := export.ToSysMLWarn(graph, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out, want) {
				t.Errorf("the interchange form reads back as other notation than the export:\n--- export ---\n%s\n--- interchange ---\n%s", want, out)
			}
		})
	}
}
