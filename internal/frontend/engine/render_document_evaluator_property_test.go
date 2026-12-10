package engine_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	_ "github.com/Open-MBEE/OpenSysML/internal/doc/queryexec/elementids" // the reader evaluator-served properties are read from
	"github.com/Open-MBEE/OpenSysML/internal/frontend/engine"
)

const evaluatorPropertyDocumentModel = `
package Observatory {
	private import DocumentQueries::*;
	private import KerML::Root::Element;
	private import ScalarValues::*;

	action def Point {
		attribute error : Integer;
		action correct if error < 2 { action hold; } else { action slew; }
	}

	calc def Branches :> Query {
		in root : Element;
		Project(source = Descendants(source = root, maxDepth = 1), properties = ("name", "ifArgument.operator", "elseAction.ownedMember"), tolerate = true)
	}

	part def PointingReport :> Document {
		attribute redefines title = "Pointing Report";

		part branches : Table {
			attribute redefines caption = "Branches";
			calc rows : Branches {
				in root = Point;
			}
		}
	}
}
`

// An engine that links the converter renders a document over a property the metamodel
// evaluator serves and the semantic model does not.
func TestRenderDocumentReadsEvaluatorServedProperties(t *testing.T) {
	eng, err := engine.New()
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	call := func(method string, params, into any) {
		t.Helper()
		request, err := json.Marshal(params)
		if err != nil {
			t.Fatalf("encoding %s: %v", method, err)
		}
		body, err := eng.Call(context.Background(), method, request)
		if err != nil {
			t.Fatalf("%s refused: %v", method, err)
		}
		if err := json.Unmarshal(body, into); err != nil {
			t.Fatalf("decoding %s: %v\n%s", method, err, body)
		}
	}
	var parsed engine.JParseSourcesResponse
	call("ParseSources", map[string]any{
		"documents": []map[string]string{{"name": "report.sysml", "content": evaluatorPropertyDocumentModel}},
	}, &parsed)
	if parsed.ModelHash == "" || len(parsed.Diagnostics) != 0 {
		t.Fatalf("ParseSources = %+v, want a hash and no diagnostics", parsed)
	}
	var rendered engine.JRenderDocumentResponse
	call("RenderDocument", map[string]any{"modelHash": parsed.ModelHash, "documentId": "Observatory::PointingReport"}, &rendered)
	if !strings.Contains(rendered.Markdown, `| correct | \< | slew |`) {
		t.Errorf("markdown lacks the if action's row with its argument and else branch:\n%s", rendered.Markdown)
	}
}
