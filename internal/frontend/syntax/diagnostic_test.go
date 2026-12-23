package syntax

import (
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestDiagnosticFixJSON(t *testing.T) {
	t.Parallel()
	sf := source.New("test.sysml", []byte("part a;\r\n  part b;\r\n"))
	fixes := []diag.Fix{
		{Title: "Declare a part", Preferred: true, Edits: []diag.Edit{diag.InsertLine(11, "part c;")}},
		{Edits: []diag.Edit{diag.Replace(source.Span{Offset: 5, Len: 1}, "")}},
		{},
	}
	const wantFixes = `,"fixes":[{"title":"Declare a part","preferred":true,"edits":[{"span":{"file":"test.sysml","startLine":2,"startCol":3,"endLine":2,"endCol":3},"newText":"part c;\r\n  "}]},{"edits":[{"span":{"file":"test.sysml","startLine":1,"startCol":6,"endLine":1,"endCol":7}}]},{}]`
	const span = `"span":{"file":"test.sysml","startLine":1,"startCol":1,"endLine":1,"endCol":1}`
	for _, tt := range []struct {
		name string
		got  *Diagnostic
		want string
	}{
		{"semantic", FromDiag(diag.Diagnostic{Severity: diag.SeverityWarning, Fixes: fixes}, sf), `{"severity":"warning",` + span + wantFixes + `}`},
		{"parser", ParserDiagnostic(parser.Diagnostic{Fixes: fixes}, sf), `{"severity":"error",` + span + `,"code":"syntax"` + wantFixes + `}`},
		{"no fixes", ParserDiagnostic(parser.Diagnostic{}, sf), `{"severity":"error",` + span + `,"code":"syntax"}`},
		{"no source", ParserDiagnostic(parser.Diagnostic{Fixes: fixes}, nil), `{"severity":"error","code":"syntax"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.got)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}
