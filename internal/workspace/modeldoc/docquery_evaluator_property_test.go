package modeldoc_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/doc/docrender"
	_ "github.com/Open-MBEE/OpenSysML/internal/doc/queryexec/elementids" // the reader evaluator-served properties are read from
	"github.com/Open-MBEE/OpenSysML/internal/workspace/modeldoc"
)

// evaluatorPropertyDocumentModel renders a table over an if action's argument and else
// branch, which the metamodel evaluator serves and the semantic model does not.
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

// A rendered document reads a property the metamodel evaluator serves.
func TestRenderDocumentMarkdownReadsEvaluatorServedProperties(t *testing.T) {
	ws := openDoc(t, "report.sysml", evaluatorPropertyDocumentModel)
	markdown, err := modeldoc.RenderDocumentMarkdown(ws, "Observatory::PointingReport", docrender.MarkdownOptions{})
	if err != nil {
		t.Fatalf("RenderDocumentMarkdown: %v", err)
	}
	if !strings.Contains(markdown, `| correct | \< | slew |`) {
		t.Errorf("markdown lacks the if action's row with its argument and else branch:\n%s", markdown)
	}
}
