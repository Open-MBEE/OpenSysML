package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// ParseSources checks a document's prose body against the sources it was given:
// a body whose links resolve is clean, and one naming no element is reported there.
func TestParseSourcesChecksADocumentProseBody(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const model = `package Demo {
	private import DocumentQueries::*;
	part def Telescope { part mount; }
	part telescope : Telescope;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /* The mount is at [](sysml:telescope.TARGET). */
	}
}`
	parse := func(target string) []*JDiagnostic {
		t.Helper()
		content := strings.Replace(model, "TARGET", target, 1)
		params, _ := json.Marshal(&JParseSourcesRequest{Documents: []*JSourceDocument{{Name: "report.sysml", Content: &content}}})
		body, err := c.Call(context.Background(), "ParseSources", params)
		if err != nil {
			t.Fatalf("ParseSources: %v", err)
		}
		var parsed JParseSourcesResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			t.Fatalf("ParseSources answered %s (%v)", body, err)
		}
		return parsed.Diagnostics
	}
	if diagnostics := parse("mount"); len(diagnostics) != 0 {
		t.Errorf("a body whose link resolves is reported: %s", diagnostics[0].Message)
	}
	diagnostics := parse("missing")
	if len(diagnostics) != 1 || diagnostics[0].Code == "document-plan-invalid-context" || !strings.Contains(diagnostics[0].Message, "missing") {
		t.Errorf("a body linking no element answered %v, want the one diagnostic naming the link", diagnostics)
	}
}
