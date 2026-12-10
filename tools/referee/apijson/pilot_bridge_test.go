package apijson

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/tools/oracle/repo"
)

// A reference reached only through a filtered import is resolved before the pilot's
// transformation adds the implied relationships that stop the filter selecting.
func TestTheBridgeResolvesReferencesBeforeItTransforms(t *testing.T) {
	root, err := repo.Choose("")
	if err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(root, "build", "pilot-json-exporter", "export-json")
	if _, err := os.Stat(launcher); err != nil {
		t.Skipf("pilot JSON exporter not built at %s; run ./scripts/download-pilot-json-exporter.sh", launcher)
	}
	const rel = "filters/namesake_a.sysml"
	out := t.TempDir()
	if _, err := launchPilot(launcher, filepath.Join(root, "tests", "testdata"), out, nil, []string{rel}, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(rel)+".json"))
	if err != nil {
		t.Fatal(err)
	}
	document, err := readPilotDocument(content)
	if err != nil {
		t.Fatal(err)
	}
	for _, written := range document.Elements {
		id, _ := written.Payload["@id"].(string)
		if document.Keys[id] != "ClientA::a/Subsetting[0]" {
			continue
		}
		general, _ := written.Payload["general"].(map[string]any)
		id, _ = general["@id"].(string)
		if key := document.Keys[id]; key != "LibA::belt" {
			t.Fatalf("general of `part a :> belt` is keyed %q, want LibA::belt", key)
		}
		return
	}
	t.Fatal("the bridge wrote no ClientA::a/Subsetting[0]")
}
