package runtime

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/tests/fixtures"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/birschema"
)

// closedForm is the canonical form of one behavior of a case, or the error it failed to lower with.
type closedForm struct {
	name  string
	form  []byte
	id    program.GraphID
	fails string
}

// closedFormsOf parses and lowers a conformance case afresh and returns the canonical
// form of every action and state machine its document declares, in declaration order.
func closedFormsOf(t *testing.T, conformanceDir, caseName string) []closedForm {
	t.Helper()
	path := fixtures.ModelPath(conformanceDir, caseName)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	expectedData, err := os.ReadFile(filepath.Join(conformanceDir, caseName+".expected.json"))
	if err != nil {
		t.Fatalf("read the expectation of %s: %v", caseName, err)
	}
	var expected ExpectedOutcome
	if err := json.Unmarshal(expectedData, &expected); err != nil {
		t.Fatalf("parse the expectation of %s: %v", caseName, err)
	}
	src := source.New(path, data)
	idx, _ := indexCaseDocuments(t, conformanceDir, src, parser.New(src).ParseFile(), expected)
	resolver := resolve.New(idx)
	model := typedModel(semantics.NewModel(resolver), resolver)

	var forms []closedForm
	seen := map[*symbols.Scope]bool{}
	var walk func(scope *symbols.Scope)
	walk = func(scope *symbols.Scope) {
		if scope == nil || seen[scope] {
			return
		}
		seen[scope] = true
		for _, sym := range scope.Declarations() {
			var closed func() (*bir.Artifact, error)
			switch sym.Kind {
			case symbols.SymbolActionDef, symbols.SymbolActionUsage:
				graph, err := model.actionGraph(sym)
				if err != nil {
					forms = append(forms, closedForm{name: symbols.FQNOf(sym), fails: err.Error()})
				} else {
					closed = graph.Closed
				}
			case symbols.SymbolStateDef, symbols.SymbolStateUsage:
				graph, err := model.stateGraph(sym)
				if err != nil {
					forms = append(forms, closedForm{name: symbols.FQNOf(sym), fails: err.Error()})
				} else {
					closed = graph.Closed
				}
			}
			if closed != nil {
				forms = append(forms, encodeClosed(t, symbols.FQNOf(sym), closed))
			}
			walk(sym.Scope)
		}
	}
	walk(idx.DocumentRoot(path))
	return append(forms, encodeClosedModel(t, NewContext(model, DefaultMaxSteps), idx.DocumentRoot(path)))
}

// encodeClosedModel closes the behaviors under root as one model and checks the published
// schema admits its form and that the form decodes to the same form.
func encodeClosedModel(t *testing.T, ctx *Context, root *symbols.Scope) closedForm {
	t.Helper()
	const name = "the model"
	closed, err := ctx.ClosedModel(root)
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return closedForm{name: name, fails: err.Error()}
	}
	form, err := bir.EncodeModel(closed)
	if err != nil {
		t.Errorf("%s: encode: %v", name, err)
		return closedForm{name: name, fails: err.Error()}
	}
	if err := birschema.ValidateModel(form); err != nil {
		t.Errorf("%s: %v", name, err)
	}
	decoded, err := bir.DecodeModel(form)
	if err != nil {
		t.Errorf("%s: decode its own form: %v", name, err)
		return closedForm{name: name, form: form}
	}
	again, err := bir.EncodeModel(decoded)
	if err != nil || !bytes.Equal(form, again) {
		t.Errorf("%s: the decoded form encodes differently (%v)", name, err)
	}
	return closedForm{name: name, form: form}
}

// encodeClosed closes one graph and checks the published schema admits its form and
// that the form decodes to the same form.
func encodeClosed(t *testing.T, name string, closed func() (*bir.Artifact, error)) closedForm {
	t.Helper()
	art, err := closed()
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return closedForm{name: name, fails: err.Error()}
	}
	form, err := bir.Encode(art)
	if err != nil {
		t.Errorf("%s: encode: %v", name, err)
		return closedForm{name: name, fails: err.Error()}
	}
	if err := birschema.Validate(form); err != nil {
		t.Errorf("%s: %v", name, err)
	}
	decoded, err := bir.Decode(form)
	if err != nil {
		t.Errorf("%s: decode its own form: %v", name, err)
		return closedForm{name: name, form: form}
	}
	again, err := bir.Encode(decoded)
	if err != nil || !bytes.Equal(form, again) {
		t.Errorf("%s: the decoded form encodes differently (%v)", name, err)
	}
	id, err := bir.Digest(art)
	if err != nil || program.GraphID(id).IsZero() {
		t.Errorf("%s: graph id %x: %v", name, id, err)
	}
	return closedForm{name: name, form: form, id: id}
}

// Two lowerings of every conformance case give each behavior one canonical form, byte
// for byte, and that form validates against the published schema and decodes.
func TestCanonicalFormDeterministic(t *testing.T) {
	t.Parallel()
	conformanceDir := filepath.Join("testdata", "conformance")
	cases, err := fixtures.Cases(conformanceDir)
	if err != nil {
		t.Fatalf("list the conformance cases: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("no conformance case to encode")
	}
	for _, caseName := range cases {
		t.Run(caseName, func(t *testing.T) {
			t.Parallel()
			first := closedFormsOf(t, conformanceDir, caseName)
			second := closedFormsOf(t, conformanceDir, caseName)
			if len(first) != len(second) {
				t.Fatalf("lowered %d behaviors, then %d", len(first), len(second))
			}
			for i := range first {
				a, b := first[i], second[i]
				if a.name != b.name || a.fails != b.fails || a.id != b.id || !bytes.Equal(a.form, b.form) {
					t.Errorf("%s: the two lowerings differ\n%s\n---\n%s", a.name, a.form, b.form)
				}
			}
		})
	}
}
