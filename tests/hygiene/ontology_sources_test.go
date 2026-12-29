package hygiene

import (
	"os"
	"strings"
	"testing"
)

// TestOntologySourcesAreFetchedBounded pins that the ontology sources' XMI download goes
// through scripts/fetch-https.sh, with its byte cap, and never through a bare curl.
func TestOntologySourcesAreFetchedBounded(t *testing.T) {
	raw, err := os.ReadFile("../../scripts/download-ontology-sources.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	if !strings.Contains(script, `scripts/fetch-https.sh" "$url" "$out" "$OMG_PINNED_FILE_MAX_BYTES"`) {
		t.Error("download-ontology-sources.sh does not fetch the XMI through fetch-https.sh with the byte cap")
	}
	if strings.Contains(script, "curl") {
		t.Error("download-ontology-sources.sh calls curl itself: an unbounded download with no deadline")
	}
}
