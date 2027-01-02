package runtime

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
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
	model, root := closedCase(t, conformanceDir, caseName)
	return closedFormsUnder(t, model, root)
}

// closedFormsUnder is the canonical form of every behavior declared under root, then of the model.
func closedFormsUnder(t *testing.T, model *Model, root *symbols.Scope) []closedForm {
	t.Helper()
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
	walk(root)
	return append(forms, encodeClosedModel(t, NewContext(model, DefaultMaxSteps), root))
}

func closedCase(t *testing.T, conformanceDir, caseName string) (*Model, *symbols.Scope) {
	t.Helper()
	c := loadClosedCase(t, conformanceDir, caseName)
	return c.model, c.idx.DocumentRoot(c.path)
}

// loadedCase is a conformance case parsed and indexed afresh, nothing of it resolved yet.
type loadedCase struct {
	model    *Model
	resolver *resolve.Resolver
	idx      *symbols.Index
	path     string
	file     *ast.RootNamespace
	expected ExpectedOutcome
}

func loadClosedCase(t *testing.T, conformanceDir, caseName string) loadedCase {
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
	file := parser.New(src).ParseFile()
	idx, _ := indexCaseDocuments(t, conformanceDir, src, file, expected)
	resolver := resolve.New(idx)
	model := typedModel(semantics.NewModel(resolver), resolver)
	return loadedCase{model: model, resolver: resolver, idx: idx, path: path, file: file, expected: expected}
}

// encodeClosedModel closes the behaviors under root as one model and checks the published
// schema admits its form and that the form decodes to the same form.
func encodeClosedModel(t *testing.T, ctx *Context, root *symbols.Scope) closedForm {
	t.Helper()
	const name = "the model"
	closed, elements, err := ctx.closedModel([]*symbols.Scope{root})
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
	decoded, err := bir.DecodeModel(form, closed.ResolvedLibrary())
	if err != nil {
		t.Errorf("%s: decode its own form: %v", name, err)
		return closedForm{name: name, form: form}
	}
	checkRelationsAnswerAsTheModel(t, ctx, decoded, elements)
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

// checkRelationsAnswerAsTheModel checks the decoded model answers, of each type and feature
// it relates, what the semantic model answers of the element the record was written for:
// all it specializes, all it redefines, its member under each name it has one, and what it
// is declared or classified as.
func checkRelationsAnswerAsTheModel(t *testing.T, ctx *Context, decoded *bir.Model, elements []*symbols.Symbol) {
	t.Helper()
	sem := ctx.model.semantics
	refs := make(map[*symbols.Symbol]bir.ElementRef, len(elements))
	for i, sym := range elements {
		refs[sym] = bir.ElementRef(i + 1)
	}
	reader := bir.NewReader(decoded)
	var library *identity.LibrarySnapshot
	if decoded.Library != nil {
		library = identity.SnapshotOf(ctx.Resolver().Index().Base())
	}
	refOf := func(sym *symbols.Symbol) bir.ElementRef {
		if ref := refs[sym]; ref != 0 || library == nil {
			return ref
		}
		return reader.LibraryRef(library.ID(sym))
	}
	refsOf := func(syms []*symbols.Symbol) []bir.ElementRef {
		out := make([]bir.ElementRef, 0, len(syms))
		for _, sym := range syms {
			out = append(out, refOf(sym))
		}
		return out
	}
	failures := 0
	fail := func(format string, args ...any) {
		if failures++; failures <= 5 {
			t.Errorf(format, args...)
		}
	}
	// Metadata is stated of every element, a package or a namespace among them.
	var sameValues func(got []bir.AnnotationValue, want []semantics.MetadataBinding) bool
	sameValues = func(got []bir.AnnotationValue, want []semantics.MetadataBinding) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range want {
			if got[i].Feature != want[i].Feature || (got[i].Value == nil) != (want[i].Value == nil) ||
				(got[i].Scope == 0) != (want[i].Value == nil) || !sameValues(got[i].Nested, want[i].Nested) {
				return false
			}
		}
		return true
	}
	for i, sym := range elements {
		got, want := reader.Metadata(bir.ElementRef(i+1)), sem.ElementMetadataOf(sym)
		if len(got) != len(want) {
			fail("%s has %d annotations, the model answers %d", symbols.FQNOf(sym), len(got), len(want))
			continue
		}
		for j := range want {
			if got[j].Type != refOf(want[j].Type) || got[j].About != want[j].About || got[j].Owned != want[j].Owned ||
				!sameValues(got[j].Values, want[j].Bindings) {
				fail("%s has the annotation %+v, the model answers %+v", symbols.FQNOf(sym), got[j], want[j])
			}
		}
	}
	for _, rec := range decoded.Relations {
		sym := elements[rec.Element-1]
		name := symbols.FQNOf(sym)
		if got, want := reader.Supertypes(rec.Element), refsOf(sem.AllSupertypes(sym)); !slices.Equal(got, want) {
			fail("%s specializes %v, the model answers %v", name, got, want)
		}
		if got, want := reader.Redefined(rec.Element), refsOf(sem.AllRedefinedFeatures(sym)); !slices.Equal(got, want) {
			fail("%s redefines %v, the model answers %v", name, got, want)
		}
		ends := sem.ConnectorObjectEnds(sym)
		connector := reader.Connector(rec.Element)
		if (connector == nil) != (len(ends) == 0) || connector != nil && len(connector.Ends) != len(ends) {
			fail("%s attaches the ends %+v, the model answers %d", name, connector, len(ends))
		} else if connector != nil {
			if origin := sem.ConnectorEndsOrigin(sym); (connector.Scope == 0) != (origin.OwnerScope == nil) {
				fail("%s reads its ends in scope %d, the model answers %v", name, connector.Scope, origin.OwnerScope)
			}
			for i, end := range ends {
				got := connector.Ends[i]
				if got.Name != end.Name || got.Named != end.Named || got.Feature != refOf(end.EndFeature) || got.Declared != refOf(end.Declared) ||
					(got.Attachment == nil) != (end.Attachment == nil) || (got.Index == nil) != (end.Index == nil) ||
					(got.Selection == nil) != (end.Selection == nil) {
					fail("%s attaches at %d the end %+v, the model answers %+v", name, i+1, got, end)
				}
			}
		}
		traits := reader.Traits(rec.Element)
		if got, want := len(traits.Connectors), len(ctx.anonymousConnectors(sym)); got != want {
			fail("%s owns %d connectors of no name, the interpreter answers %d", name, got, want)
		}
		for _, owned := range traits.Connectors {
			if reader.Connector(owned) == nil {
				fail("%s owns the connector %d, which attaches no end", name, owned)
			}
		}
		if got, want := traits.Variants, refsOf(sem.VariantsOf(sym)); !slices.Equal(got, want) || slices.Contains(got, 0) {
			fail("%s offers the variants %v, the model answers %v", name, got, want)
		}
		if got, want := traits.Literals, refsOf(sem.EnumeratedValuesOf(sym)); !slices.Equal(got, want) || slices.Contains(got, 0) {
			fail("%s has the literals %v, the model answers %v", name, got, want)
		}
		if declared := traits.LiteralOf != 0 && semantics.LiteralValue(sym) != nil; (traits.LiteralValue != nil) != declared {
			fail("%s states a literal's value: %t, the model answers %t", name, traits.LiteralValue != nil, declared)
		}
		if traits.VariantOf != refOf(sem.VariationPointOwning(sym)) || traits.LiteralOf != refOf(semantics.EnumerationOwning(sym)) {
			fail("%s is a variant of %v and a literal of %v, which the model does not answer", name, traits.VariantOf, traits.LiteralOf)
		}
		if traits.Abstract != symbols.IsAbstract(sym) || traits.Variation != sem.IsVariationFeature(sym) ||
			traits.ConnectorObject != sem.IsConnectorObjectUsage(sym) {
			fail("%s has the traits %+v, which the model does not answer", name, traits)
		}
		if sym.IsFeature() {
			if got, want := traits.Types, refsOf(sem.FeatureTypes(sym)); !slices.Equal(got, want) || slices.Contains(got, 0) {
				fail("%s has the types %v, the model answers %v", name, got, want)
			}
			direction := sem.EffectiveDirection(sym.Owner(), sym)
			if (direction == ast.DirNone) != (traits.Direction == "") || direction != ast.DirNone && traits.Direction != direction.String() {
				fail("%s has the direction %q, the model answers %v", name, traits.Direction, direction)
			}
		} else if traits.Direction != "" || traits.Types != nil || traits.Held || traits.Parameter {
			fail("%s is no feature and has the traits %+v", name, traits)
		}
		// The names of its own members, and those of its generals' it may not inherit.
		named := append(slices.Clip(sem.MembersOf(sym)), sem.MembersOfIncludingRedefined(sym)...)
		for _, general := range sem.DirectSupertypes(sym) {
			named = append(slices.Clip(named), sem.MembersOf(general)...)
		}
		named = append(slices.Clip(named), sem.MembersOf(sem.ReferencedFeature(sym))...)
		names := sem.MemberNames(sym)
		for _, member := range named {
			names = append(names, symbols.LastSegment(member.Name), member.ShortName, symbols.LastSegment(sem.EffectiveNameOf(member)), sem.EffectiveShortNameOf(member))
		}
		asked := map[string]bool{"": true}
		for _, memberName := range names {
			if asked[memberName] {
				continue
			}
			asked[memberName] = true
			want, _ := sem.LookupMember(sym, memberName)
			if got, _ := reader.Member(rec.Element, memberName); got != refOf(want) {
				fail("%s has %v under %q, the model answers %v (%s)", name, got, memberName, refOf(want), symbols.FQNOf(want))
			}
		}
	}
}
