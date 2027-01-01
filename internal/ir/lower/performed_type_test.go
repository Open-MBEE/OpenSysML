package lower

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// performedIn lowers the action definition named in src with a resolver and
// answers what its node named step performs by inheritance.
func performedIn(t *testing.T, src, definition, step string) PerformedType {
	t.Helper()
	p := parser.New(source.New("test.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx := symbols.NewIndexFromDoc("test.sysml", root)
	decl := actionDefinition(t, root, definition)
	scope := idx.DocumentRoot("test.sysml").ChildFor(decl)
	graph, err := ToActionGraphWith(decl, scope, resolve.New(idx))
	if err != nil {
		t.Fatalf("lower %s: %v", definition, err)
	}
	performed, ok := graph.PerformedOf(graph.ids[nodeNamed(t, graph, step)])
	if !ok {
		t.Fatalf("%s::%s performs nothing by inheritance", definition, step)
	}
	return performed
}

// A redefining step performs what the step it redefines names, resolved where
// that step was declared, whichever way the name was written (SysML 7.17.6).
func TestPerformedTypeNamesTheCalleeLoweringResolved(t *testing.T) {
	t.Run("typing", func(t *testing.T) {
		got := performedIn(t, `
			action def Foo;
			action def Base { action a : Foo; }
			action def Derived :> Base { action a2 :>> a; }
		`, "Derived", "a2")
		if got.Name != "Foo" || got.Referenced || got.Chained || got.Self || got.Path != "" {
			t.Fatalf("performed = %+v, want Foo by typing", got)
		}
		if len(got.Segments) != 1 || got.Segments[0].Text != "Foo" || got.Global {
			t.Errorf("segments = %+v, want the one segment Foo", got.Segments)
		}
		if !got.Named || !got.Simple {
			t.Errorf("named, simple = %v, %v, want a name of one segment", got.Named, got.Simple)
		}
		if got.Callee == nil || got.Callee.Name != "Foo" {
			t.Errorf("callee = %v, want Foo", got.Callee)
		}
	})
	t.Run("reference", func(t *testing.T) {
		got := performedIn(t, `
			action def Base {
				action close;
				perform action c ::> close;
			}
			action def Derived :> Base { action c2 :>> c; }
		`, "Derived", "c2")
		if got.Name != "close" || !got.Referenced || got.Chained || got.Self || got.Segments != nil {
			t.Fatalf("performed = %+v, want close by reference", got)
		}
		if !got.Named || !got.Simple {
			t.Errorf("named, simple = %v, %v, want a name of one segment", got.Named, got.Simple)
		}
		if got.Callee == nil || got.Callee.Name != "close" {
			t.Errorf("callee = %v, want close", got.Callee)
		}
	})
	t.Run("chain", func(t *testing.T) {
		got := performedIn(t, chainEndParts+`
			action def Base {
				part v : Vehicle;
				perform action c ::> v.close;
			}
			action def Derived :> Base { action c2 :>> c; }
		`, "Derived", "c2")
		if got.Name != "close" || got.Path != "v.close" || !got.Referenced || !got.Chained || got.Self {
			t.Fatalf("performed = %+v, want v.close by reference", got)
		}
		if !got.Named || got.Simple {
			t.Errorf("named, simple = %v, %v, want a name written as a chain", got.Named, got.Simple)
		}
		if got.Performer == 0 {
			t.Error("the part performing has no expression")
		}
		if got.Callee == nil || got.Callee.Name != "close" || got.Callee.Owner() == nil || got.Callee.Owner().Name != "Vehicle" {
			t.Errorf("callee = %v, want Vehicle::close", got.Callee)
		}
	})
	t.Run("empty name", func(t *testing.T) {
		got := performedIn(t, `
			action def '';
			action def Base { action a : ''; }
			action def Derived :> Base { action a2 :>> a; }
		`, "Derived", "a2")
		if got.Name != "" || !got.Named || !got.Simple || got.Callee == nil {
			t.Fatalf("performed = %+v, want the written empty name denoting its action", got)
		}
	})
	t.Run("unresolved", func(t *testing.T) {
		got := performedIn(t, `
			action def Base { action a : Missing; }
			action def Derived :> Base { action a2 :>> a; }
		`, "Derived", "a2")
		if got.Name != "Missing" || got.Callee != nil {
			t.Fatalf("performed = %+v, want the name Missing denoting nothing", got)
		}
	})
}
