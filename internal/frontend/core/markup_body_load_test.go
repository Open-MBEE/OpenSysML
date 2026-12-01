package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const markupBodyModel = `package Demo {
	private import DocumentQueries::*;
	part def Telescope { part mount; }
	part telescope : Telescope;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /* The mount is at [](sysml:telescope.%s). */
	}
}`

// TestParseSourcesPlansMarkupBodies pins that loading a model plans its
// documents' prose bodies from the documents' text, as the gRPC service and
// the CLI do: a sound body loads clean, and a body naming an element the model
// lacks is reported as that, not as a planner without its inputs.
func TestParseSourcesPlansMarkupBodies(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	load := func(member string) []*JDiagnostic {
		t.Helper()
		content := strings.Replace(markupBodyModel, "%s", member, 1)
		params, _ := json.Marshal(&JParseSourcesRequest{Documents: []*JSourceDocument{{Content: &content}}})
		body, err := c.Call(context.Background(), "ParseSources", params)
		if err != nil {
			t.Fatalf("ParseSources: %v", err)
		}
		var parsed JParseSourcesResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			t.Fatalf("decoding ParseSources: %v\n%s", err, body)
		}
		if parsed.Error != "" || parsed.ModelHash == "" {
			t.Fatalf("ParseSources answered %s", body)
		}
		return parsed.Diagnostics
	}
	if diagnostics := load("mount"); len(diagnostics) != 0 {
		t.Errorf("a sound body loaded with %d diagnostics, first %q, want none", len(diagnostics), diagnostics[0].Message)
	}
	diagnostics := load("mirror")
	if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Message, "mirror") {
		t.Errorf("a body naming a missing element loaded with %d diagnostics, want the one naming it", len(diagnostics))
	}
}
