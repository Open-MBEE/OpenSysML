//go:build review_repro

package translate_repro_test

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/translate/codegen"
)

func compileRepro(t *testing.T, src, name string, target codegen.Target) ([]byte, error) {
	t.Helper()
	s := repl.NewSession()
	s.Submit(src)
	program, err := repl.CompileCalc(s, name, func(model *semantics.Model, resolver *resolve.Resolver, entry *symbols.Symbol, _ repl.ReadSteps) (*codegen.Program, error) {
		return codegen.New(model, resolver).Compile(entry, target)
	})
	if err != nil {
		return nil, err
	}
	return codegen.Source(program, target)
}

// Generated C and Go embed a calculation's qualified name and parameter names
// in string literals and comments with raw %s formatting rather than escaping
// them. A legal unrestricted SysML name containing a quote, backslash/newline,
// or C comment terminator therefore breaks or injects generated source.
func TestCodegenEscapesNamesInDiagnostics(t *testing.T) {
	src := `package P {
		private import ScalarValues::*;
		calc def 'a"b' {
			in 'p"q' : Real;
			return : Real = 'p"q';
		}
	}`
	cSrc, cErr := compileRepro(t, src, `P::'a"b'`, codegen.TargetC)
	if cErr == nil {
		t.Logf("C source functions+entry:\n%s", cSrc[max(0, len(cSrc)-1200):])
		if !strings.Contains(string(cSrc), `\"`) {
			t.Errorf("C source did not escape the quote in the calc/parameter name")
		}
	}
	goSrc, goErr := compileRepro(t, src, `P::'a"b'`, codegen.TargetGo)
	if goErr == nil {
		if _, err := parser.ParseFile(token.NewFileSet(), "main.go", goSrc, 0); err != nil {
			t.Fatalf("generated Go source does not parse: %v", err)
		}
	}
	if cErr != nil {
		t.Fatalf("compile failed: %v", cErr)
	}
	if goErr != nil {
		t.Fatalf("go compile failed: %v", goErr)
	}
}
