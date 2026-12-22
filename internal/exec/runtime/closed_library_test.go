package runtime

import (
	"flag"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/tests/fixtures"
)

var closedLibraryCorpusParity = flag.Bool("closed-library-corpus-parity", false, "compare every linked form with an independently produced full local closure")

func TestClosedLibraryCorpusParity(t *testing.T) {
	if !*closedLibraryCorpusParity {
		t.Skip("full local closure is intentionally not part of the coverage shard; pass -closed-library-corpus-parity")
	}
	t.Parallel()
	dir := filepath.Join("testdata", "conformance")
	cases, err := fixtures.Cases(dir)
	if err != nil || len(cases) == 0 {
		t.Fatalf("list conformance corpus: %v (%d cases)", err, len(cases))
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkClosedLibraryCaseParity(t, dir, name)
		})
	}
}

func TestClosedLibrarySynthesizedLoopBodyParity(t *testing.T) {
	checkClosedLibraryCaseParity(t, filepath.Join("testdata", "conformance"), "stub_action_output_holds_no_value")
}

func TestClosedLibraryDefaultExpressionScopeParity(t *testing.T) {
	checkClosedLibraryCaseParity(t, filepath.Join("testdata", "conformance"), "action_quantity_dimension_scaled")
}

func checkClosedLibraryCaseParity(t *testing.T, dir, name string) {
	t.Helper()
	model, root := closedCase(t, dir, name)
	other, otherRoot := closedCase(t, dir, name)
	checkClosedLibraryParity(t, NewContext(model, DefaultMaxSteps), root, NewContext(other, DefaultMaxSteps), otherRoot)
}

func TestClosedLibraryOverlayParity(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		shadow     bool
	}{
		{"about", `package T { metadata def Reviewed; metadata Reviewed about ScalarValues::Integer;
			part def Machine { attribute count : ScalarValues::Integer; action def Run {} } }`, false},
		{"featuring", `package T { classifier Machine;
			featuring Ports::Port::subports by Machine; }`, false},
		{"shadow", `package ScalarValues { attribute def Integer; }
			package T { part def Machine { attribute count : ScalarValues::Integer; action def Run {} } }`, true},
		{"specialization", `package T { attribute def Count :> ScalarValues::Integer;
			part def Machine { attribute count : Count; action def Run {} } }`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			build := func() (*Context, *symbols.Scope) {
				if tc.name != "featuring" {
					return documentContextOver(t, tc.text)
				}
				idx := libs.NewModelIndex()
				for path, text := range map[string]string{"featuring.kerml": tc.text, "run.sysml": "package Run { part def P { port p : Ports::Port; action def A {} } }"} {
					src := source.New(path, []byte(text))
					p := parser.New(src)
					idx.AddDocument(path, p.ParseFile())
					if len(p.Diagnostics) != 0 {
						t.Fatalf("%s: %v", path, p.Diagnostics)
					}
				}
				idx.ExpandWildcardImports()
				resolver := resolve.New(idx)
				return NewContext(typedModel(semantics.NewModel(resolver), resolver), DefaultMaxSteps), idx.DocumentRoot("run.sysml")
			}
			ctx, root := build()
			other, otherRoot := build()
			if tc.name == "featuring" {
				targets := ctx.model.semantics.WorkspaceFeaturedSymbols()
				if len(targets) != 1 || symbols.FQNOf(targets[0]) != "Ports::Port::subports" {
					t.Fatalf("expected a standalone featuring of Ports::Port::subports, got %v", targets)
				}
				lib := ctx.closedLibrary(ctx.Resolver().Index().Base())
				if lib.ids.ID(targets[0]) == "" || !lib.tainted(ctx.Resolver().Index(), ctx.model.semantics)[targets[0]] {
					t.Fatal("library feature targeted by standalone featuring is not tainted")
				}
			}
			got := checkClosedLibraryParity(t, ctx, root, other, otherRoot)
			if tc.shadow && got.Library != nil {
				t.Error("a workspace root shadowing the library did not stay local")
			}
			if tc.name == "specialization" && got.Library == nil {
				t.Error("specialization without an overlay contribution should use the snapshot")
			}
		})
	}
}

func checkClosedLibraryParity(t *testing.T, ctx *Context, root *symbols.Scope, other *Context, otherRoot *symbols.Scope) *bir.Model {
	t.Helper()
	local, elements, err := other.closeModel([]*symbols.Scope{otherRoot}, false)
	if err != nil {
		t.Fatal(err)
	}
	form, err := ctx.ClosedModel(root)
	if err != nil {
		t.Fatal(err)
	}
	if form.Library == nil {
		if !reflect.DeepEqual(form, local) {
			t.Error("full local forms differ")
		}
		return form
	}
	data, err := bir.EncodeModel(form)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := bir.DecodeModel(data, form.ResolvedLibrary())
	if err != nil {
		t.Fatal(err)
	}
	a, b := bir.NewReader(local), bir.NewReader(decoded)
	matched := make(map[bir.ElementRef]bir.ElementRef, len(elements))
	inverse := make(map[bir.ElementRef]bir.ElementRef, len(elements))
	var pending []bir.ElementRef
	match := func(x, y bir.ElementRef) bool {
		if x == 0 || y == 0 {
			return x == y
		}
		if ref := matched[x]; ref != 0 {
			if ref != y {
				t.Logf("reference %d (%+v) already matched %d, not %d", x, a.Element(x), ref, y)
			}
			return ref == y
		}
		if inverse[y] != 0 {
			t.Logf("linked reference %d (%+v) already matched %d, not %d", y, b.Element(y), inverse[y], x)
			return false
		}
		if !reflect.DeepEqual(a.Element(x), b.Element(y)) {
			t.Logf("elements differ: %+v / %+v", a.Element(x), b.Element(y))
			return false
		}
		matched[x], inverse[y] = y, x
		pending = append(pending, x)
		return true
	}
	p := recordParity{element: match, local: a, linked: b, scopes: map[[2]bir.ScopeRef]bool{}, expressions: map[[2]bir.ExprRef]bool{}}
	equal := func(a, b any) bool { return p.equal(reflect.ValueOf(a), reflect.ValueOf(b)) }
	if !equal(local.Units, decoded.Units) || !equal(local.Flows, decoded.Flows) {
		t.Fatal("behavior or flow records differ")
	}
	compareTable := func(table uint32) {
		if table == 0 {
			return
		}
		if len(local.Expressions[table-1]) != len(decoded.Expressions[table-1]) {
			t.Fatalf("behavior expression table %d differs in length", table)
		}
		for i := range local.Expressions[table-1] {
			ref := bir.ExprRef{Table: table, ID: uint32(i + 1)}
			if !p.expression(ref, ref) {
				t.Fatalf("behavior expression %v differs", ref)
			}
		}
	}
	for _, flow := range local.Flows {
		compareTable(flow.Expressions)
	}
	for _, unit := range local.Units {
		if unit.Machine != nil {
			compareTable(unit.Machine.Expressions)
		}
	}
	for i := 0; i < len(pending); i++ {
		x, y := pending[i], matched[pending[i]]
		for _, record := range []struct {
			name          string
			local, linked any
		}{
			{"shape", a.Shape(x), b.Shape(y)},
			{"relations", a.Relations(x), b.Relations(y)},
			{"traits", a.Traits(x), b.Traits(y)},
			{"connector", a.Connector(x), b.Connector(y)},
			{"metadata", a.Metadata(x), b.Metadata(y)},
			{"supertypes", a.Supertypes(x), b.Supertypes(y)},
			{"redefined", a.Redefined(x), b.Redefined(y)},
		} {
			if !equal(record.local, record.linked) {
				t.Fatalf("%s differs for %q (%v/%v): %+v / %+v", record.name, a.Element(x).QualifiedName, x, y, record.local, record.linked)
			}
		}
		for _, name := range other.model.semantics.MemberNames(elements[x-1]) {
			want, ok := a.Member(x, name)
			got, found := b.Member(y, name)
			if ok != found || !match(want, got) {
				t.Fatalf("member %q of %q differs", name, a.Element(x).QualifiedName)
			}
		}
	}
	if len(matched) != len(elements) {
		t.Errorf("compared %d of %d reached elements", len(matched), len(elements))
		for i, sym := range elements {
			if matched[bir.ElementRef(i+1)] == 0 {
				t.Logf("unmatched element %d: %s (%s)", i+1, symbols.FQNOf(sym), sym.Kind)
			}
		}
	}
	return form
}

type recordParity struct {
	element       func(bir.ElementRef, bir.ElementRef) bool
	local, linked *bir.Reader
	scopes        map[[2]bir.ScopeRef]bool
	expressions   map[[2]bir.ExprRef]bool
}

func (p *recordParity) equal(a, b reflect.Value) bool {
	switch a.Type() {
	case reflect.TypeFor[bir.ElementRef]():
		return p.element(a.Interface().(bir.ElementRef), b.Interface().(bir.ElementRef))
	case reflect.TypeFor[bir.ScopeRef]():
		pair := [2]bir.ScopeRef{a.Interface().(bir.ScopeRef), b.Interface().(bir.ScopeRef)}
		if pair[0] == 0 || pair[1] == 0 {
			return pair[0] == pair[1]
		}
		if p.scopes[pair] {
			return true
		}
		p.scopes[pair] = true
		return p.equal(reflect.ValueOf(p.local.Scope(pair[0])), reflect.ValueOf(p.linked.Scope(pair[1])))
	case reflect.TypeFor[bir.ExprRef]():
		return p.expression(a.Interface().(bir.ExprRef), b.Interface().(bir.ExprRef))
	}
	switch a.Kind() {
	case reflect.Pointer:
		return a.IsNil() == b.IsNil() && (a.IsNil() || p.equal(a.Elem(), b.Elem()))
	case reflect.Slice:
		if a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !p.equal(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for i := range a.NumField() {
			if !p.equal(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(a.Interface(), b.Interface())
	}
}

func (p *recordParity) expression(a, b bir.ExprRef) bool {
	if a.ID == 0 || b.ID == 0 {
		return a.ID == b.ID
	}
	pair := [2]bir.ExprRef{a, b}
	if p.expressions[pair] {
		return true
	}
	p.expressions[pair] = true
	l, r := p.local.Expression(a), p.linked.Expression(b)
	if l == nil || r == nil || len(l.Args) != len(r.Args) {
		return false
	}
	for i, id := range l.Args {
		if !p.expression(bir.ExprRef{Table: a.Table, ID: uint32(id)}, bir.ExprRef{Table: b.Table, ID: uint32(r.Args[i])}) {
			return false
		}
	}
	if !p.expression(bir.ExprRef{Table: a.Table, ID: uint32(l.Result)}, bir.ExprRef{Table: b.Table, ID: uint32(r.Result)}) {
		return false
	}
	x, y := *l, *r
	x.Args, x.Result, y.Args, y.Result = nil, 0, nil, 0
	return p.equal(reflect.ValueOf(x), reflect.ValueOf(y))
}

func TestClosedLibraryLookupThroughCyclicGenerals(t *testing.T) {
	ctx, root := documentContextOver(t, `package test { state def Machine { entry; then s; state s; } }`)
	local, elements, err := ctx.closeModel([]*symbols.Scope{root}, false)
	if err != nil {
		t.Fatal(err)
	}
	model, err := ctx.ClosedModel(root)
	if err != nil {
		t.Fatal(err)
	}
	ids := identity.SnapshotOf(ctx.Resolver().Index().Base())
	full, external := bir.NewReader(local), bir.NewReader(model)
	ends := 0
	for i, sym := range elements {
		if symbols.FQNOf(sym) != "ControlPerformances::LoopPerformance::loopBack::" {
			continue
		}
		ends++
		ref := external.LibraryRef(ids.ID(sym))
		for _, lookup := range []struct {
			reader *bir.Reader
			ref    bir.ElementRef
		}{{full, bir.ElementRef(i + 1)}, {external, ref}} {
			got, ok := lookup.reader.Member(lookup.ref, "self2")
			if !ok || lookup.reader.Element(got).QualifiedName != "Links::SelfLink::sameThing::self2" {
				t.Errorf("reader has %d under self2 for element %d", got, lookup.ref)
			}
		}
	}
	if ends != 2 {
		t.Fatalf("local closure reached %d loopBack ends, want two", ends)
	}
}
