//go:build review_repro

package repro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

type latePass struct{}

func (latePass) Level() passes.PassLevel { return passes.LevelType }
func (latePass) Run(ctx *passes.Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	return []diag.Diagnostic{{Severity: diag.SeverityError, Source: "late", Message: "ran despite parse error"}}
}

func TestRegistryRunsDocumentPassDespiteParseErrorsWithoutSyntaxPass(t *testing.T) {
	reg := passes.NewRegistry()
	reg.Register(latePass{})
	parse := []diag.Diagnostic{{Severity: diag.SeverityError, Span: source.Span{Offset: 0, Len: 2}, Source: "syntax", Message: "parse error"}}
	ctx := passes.NewContext("t.sysml", nil, parse)
	got := reg.Run(ctx, "t.sysml", &ast.RootNamespace{})
	for _, d := range got {
		t.Logf("diagnostic: %s: %s", d.Source, d.Message)
	}
	if len(got) != 0 {
		t.Errorf("document-scoped LevelType pass ran despite blocking parse errors on the context (no SyntaxPass registered): %+v", got)
	}
}
