package document_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A NASA-STD-7009 register written in a form the document planner refuses plans no
// document, so no table renders from it and the planner's error is the finding.
func TestNASASTD7009RegisterFormsThePlannerRefusesRenderNoTable(t *testing.T) {
	for _, tc := range []struct{ name, register, code string }{
		{"root bound under another name", `calc register : RequirementsIdentificationRegister { in r :>> root = entries; }`, "document-plan-unknown-parameter"},
		{"named invocation", `calc register = RequirementsIdentificationRegister(root = entries);`, "document-plan-unknown-query"},
		{"null depth", `calc register : RequirementsIdentificationRegister { in :>> root = entries; in :>> depth = null; }`, "document-plan-binding-multiplicity"},
		{"positional invocation", `calc register = RequirementsIdentificationRegister(entries);`, "document-plan-unknown-query"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "matrix.sysml"
			p := parser.New(source.New(name, []byte(`
package M {
	private import NASASTD7009::*;
	private import NASASTD7009::MSRequirements::*;
	private import DocumentQueries::*;
	part entries {
		requirement a : MS40 { @Applicability { applicable = Applicable::yes; recordLocation = "docs/intended-use.md"; } }
	}
	part def Matrix :> RequirementsIdentificationMatrix {
		part rows : Section {
			:>> title = "Requirements identification matrix";
			part table : Table { `+tc.register+` }
		}
	}
	part matrix : Matrix;
}`)))
			root := p.ParseFile()
			index := libs.NewModelIndex()
			index.AddDocument(name, root)
			index.ExpandWildcardImports()
			var refused []diag.Diagnostic
			for _, diagnostic := range passes.Analyze(name, root, parserDiagnostics(p), index) {
				if diagnostic.Code == tc.code {
					refused = append(refused, diagnostic)
				}
			}
			if len(refused) != 1 || refused[0].Severity != diag.SeverityError {
				t.Fatalf("want one %s error, got %v", tc.code, refused)
			}
			matrix := symbols.PreferDeclared(index.LookupQualified("M::Matrix"))
			if len(matrix) != 1 {
				t.Fatalf("M::Matrix resolves to %d symbols", len(matrix))
			}
			resolver := resolve.New(index)
			if plan, err := docplan.Compile(index, semantics.NewModel(resolver), resolver, matrix[0]); err == nil {
				t.Errorf("the planner plans a document, so a table renders: %v", plan)
			}
		})
	}
}
