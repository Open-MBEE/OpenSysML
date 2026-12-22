package semantics

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

// classificationOf parses cond as a classification written at the document root
// of src, the way a value evaluator hands one over.
func classificationOf(t *testing.T, src, cond string) (*Model, *ast.OperatorExpr, *symbols.Scope) {
	t.Helper()
	m, root := buildModel(t, src)
	p := parser.New(source.New("<classification>", []byte(cond)))
	expr := p.ParseExpression()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("failed to parse %q: %v", cond, p.Diagnostics)
	}
	op, ok := expr.(*ast.OperatorExpr)
	if !ok {
		t.Fatalf("%q parsed as %T, want an operator expression", cond, expr)
	}
	return m, op, root
}

// TestClassificationAgreesWithAFilterVerdict is the agreement this feature rests
// on: `@`/`@@` decided for a subject at runtime answers what the same condition
// decides as an element filter at name-resolution time.
func TestClassificationAgreesWithAFilterVerdict(t *testing.T) {
	const src = metadataModel + `
		metadata def Safety2 :> Safety;
		#Safety2 part def Harness;
		part def SeatBeltKind :> Belt;
	`
	conds := []string{"@Safety", "@CrashSafety", "@Comfort", "@@Safety", "@Safety2"}
	names := []string{"Belt", "seatBelt", "airBag", "radio", "keylessEntry", "Harness", "SeatBeltKind", "Safety"}
	for _, cond := range conds {
		for _, name := range names {
			m, op, root := classificationOf(t, src, cond)
			f := symbols.ElementFilter{Expr: op, Scope: root, Span: op.Span()}
			elem := sym(t, root, name)

			atFilter, filterErr := m.EvalElementFilter(f, elem)
			atRuntime, runtimeErr := m.EvalClassification(root, op, elem)
			if (filterErr == nil) != (runtimeErr == nil) {
				t.Fatalf("%q for %s: filter err=%v, evaluator err=%v", cond, name, filterErr, runtimeErr)
			}
			if filterErr == nil && atFilter != atRuntime {
				t.Fatalf("%q for %s: filter says %v, evaluator says %v", cond, name, atFilter, atRuntime)
			}
		}
	}
}

// `@` holds for an annotation whose metadata type specializes the classifying
// one, which is how a classification reaches an annotation through inheritance.
func TestClassificationThroughAnAnnotationSubtype(t *testing.T) {
	m, op, root := classificationOf(t, metadataModel, "@Safety")
	got, err := m.EvalClassification(root, op, sym(t, root, "airBag"))
	if err != nil || !got {
		t.Fatalf("airBag is annotated CrashSafety :> Safety, so `@Safety` should hold: %v err=%v", got, err)
	}
}

// A specializing element does not carry its supertype's metadata: an annotation
// is stated about one element (KerML 8.4.4), so specialization does not copy it.
func TestClassificationIsNotInheritedByASubtype(t *testing.T) {
	const src = metadataModel + "\npart def SeatBeltKind :> Belt;"
	m, op, root := classificationOf(t, src, "@Safety")
	got, err := m.EvalClassification(root, op, sym(t, root, "SeatBeltKind"))
	if err != nil || got {
		t.Fatalf("`@Safety` should not hold for a subtype of an annotated type: %v err=%v", got, err)
	}
}

// Both `@` and `@@` classify the element's metadata, its annotations and its own
// metaclass alike (KerML 1.0 §7.4.9.2: `x @@ T` tests `x.metadata`).
func TestClassificationMetaclassVersusAnnotation(t *testing.T) {
	const src = `
		metadata def Safety;
		metadata def Other;
		metadata def PartDefinition;
		#Safety part def Belt;
	`
	for _, tc := range []struct {
		cond string
		want bool
	}{
		{"@Safety", true},
		{"@@Safety", true},
		{"@Other", false},
		{"@@Other", false},
		{"@PartDefinition", true},
		{"@@PartDefinition", true},
	} {
		m, op, root := classificationOf(t, src, tc.cond)
		got, err := m.EvalClassification(root, op, sym(t, root, "Belt"))
		if err != nil {
			t.Fatalf("%q: unexpected error %v", tc.cond, err)
		}
		if got != tc.want {
			t.Errorf("%q for Belt = %v, want %v", tc.cond, got, tc.want)
		}
	}
}

// A classification the model cannot judge — a metadata type that does not
// resolve — is reported, never answered false.
func TestClassificationOutsideTheEvaluableSubset(t *testing.T) {
	m, op, root := classificationOf(t, metadataModel, "@Nonexistent")
	got, err := m.EvalClassification(root, op, sym(t, root, "Belt"))
	if !errors.Is(err, ErrFilterUnevaluable) {
		t.Fatalf("an unresolved metadata type should report ErrFilterUnevaluable, got %v err=%v", got, err)
	}
}

// A subject that denotes no element is reported the same way, so a caller cannot
// mistake "cannot judge" for "does not hold".
func TestClassificationWithoutAnElement(t *testing.T) {
	m, op, root := classificationOf(t, metadataModel, "@Safety")
	if _, err := m.EvalClassification(root, op, nil); !errors.Is(err, ErrFilterUnevaluable) {
		t.Fatalf("classifying no element should report ErrFilterUnevaluable, got %v", err)
	}
	if _, err := m.EvalClassification(root, nil, sym(t, root, "Belt")); !errors.Is(err, ErrFilterUnevaluable) {
		t.Fatalf("classifying without a condition should report ErrFilterUnevaluable, got %v", err)
	}
}

// A classification writes its subject explicitly at runtime. A filter condition reads the
// same node at the model level, where `seatBelt` is the feature itself, which no type
// classifies (KerML 8.4.4.9.8 rule 3, 7.4.9.2).
func TestClassificationWithAnExplicitSubjectIsFalseAsAFilterCondition(t *testing.T) {
	m, op, root := classificationOf(t, metadataModel, "seatBelt @ Safety")
	f := symbols.ElementFilter{Expr: op, Scope: root, Span: op.Span()}
	if kept, err := m.EvalElementFilter(f, sym(t, root, "seatBelt")); err != nil || kept {
		t.Fatalf("a filter condition classifies the feature, not its values, so it should not hold: %v err=%v", kept, err)
	}
	got, err := m.EvalClassification(root, op, sym(t, root, "seatBelt"))
	if err != nil || !got {
		t.Fatalf("the evaluator supplies the subject, so `seatBelt @ Safety` should hold: %v err=%v", got, err)
	}
}

// A workspace that reindexes holds one element as a symbol per generation, and a
// subject reaches the evaluator from whichever generation its scope came from.
// The verdict is the element's, so it must not depend on which symbol it is.
func TestClassificationOfASubjectFromAnotherIndexGeneration(t *testing.T) {
	const src = metadataModel + "\nmetadata def Safety2 :> Safety;\n#Safety2 part def Harness;"
	_, older := buildModel(t, src)
	cases := []struct {
		name string
		cond string
		want bool
	}{
		{"Belt", "@Safety", true},
		{"seatBelt", "@Safety", true},
		{"airBag", "@Safety", true},
		// Comfort is stated `about` radio, which does not own it (KerML 8.3.4.8.15).
		{"radio", "@Comfort", false},
		{"Harness", "@Safety", true},
		{"keylessEntry", "@Safety", false},
		{"Belt", "@Comfort", false},
	}
	for _, tc := range cases {
		m, op, root := classificationOf(t, src, tc.cond)
		stale := sym(t, older, tc.name)
		if stale == sym(t, root, tc.name) {
			t.Fatalf("%s: the two generations should hold distinct symbols", tc.name)
		}
		got, err := m.EvalClassification(root, op, stale)
		if err != nil || got != tc.want {
			t.Fatalf("%q for a %s of an earlier generation = %v (err=%v), want %v", tc.cond, tc.name, got, err, tc.want)
		}
	}
}

func TestMetaclassOfControlNodesAndEventOccurrences(t *testing.T) {
	const src = `
		package N {
			action def A2 {
				fork f2;
				join j2;
				merge m2;
				decide d2;
			}
			action def A3 {
				first start;
				then fork f;
			}
			part def Q { event occurrence e2; }
		}
	`
	m, root := buildModelWithStdlib(t, src)
	n := sym(t, root, "N")
	a2 := sym(t, n.Scope, "A2")
	a3 := sym(t, n.Scope, "A3")
	q := sym(t, n.Scope, "Q")
	for _, tc := range []struct {
		sym  *symbols.Symbol
		want string
	}{
		{sym(t, a2.Scope, "f2"), "ForkNode"},
		{sym(t, a2.Scope, "j2"), "JoinNode"},
		{sym(t, a2.Scope, "m2"), "MergeNode"},
		{sym(t, a2.Scope, "d2"), "DecisionNode"},
		{sym(t, a3.Scope, "f"), "ForkNode"},
		{sym(t, q.Scope, "e2"), "EventOccurrenceUsage"},
	} {
		meta := m.MetaclassOf(tc.sym)
		if meta == nil || meta.Name != tc.want {
			t.Errorf("%s metaclass = %v, want SysML::%s", tc.sym.Name, meta, tc.want)
		}
	}

	event := sym(t, q.Scope, "e2")
	if ref, ok := m.ReflectiveFeatureValue(event, "isReference"); !ok || !ref.Bool {
		t.Errorf("event occurrence isReference = %v (present %t), want true", ref, ok)
	}

	p := parser.New(source.New("<classification>", []byte("@SysML::ActionUsage")))
	filter, ok := p.ParseExpression().(*ast.OperatorExpr)
	if len(p.Diagnostics) != 0 || !ok {
		t.Fatalf("failed to parse action usage filter: %v", p.Diagnostics)
	}
	elementFilter := symbols.ElementFilter{Expr: filter, Scope: root, Span: filter.Span()}
	for _, name := range []string{"f2", "j2", "m2", "d2"} {
		if got, err := m.EvalElementFilter(elementFilter, sym(t, a2.Scope, name)); err != nil || !got {
			t.Errorf("@SysML::ActionUsage for %s = %t, err=%v; want true", name, got, err)
		}
	}
}

func TestKerMLFeatureMetaclassClassification(t *testing.T) {
	const inline = `package N {
		class Camera {
			feature timeSlices;
			portion focusedState: Camera subsets timeSlices;
		}
	}`
	m, root := buildModelWithStdlibNamedKind(t, "inline.kerml", source.KindKerML, inline)
	camera := nestedSym(t, root, "N::Camera")
	for _, name := range []string{"timeSlices", "focusedState"} {
		feature := sym(t, camera.Scope, name)
		meta := m.MetaclassOf(feature)
		if meta == nil || meta.Name != "Feature" {
			t.Errorf("KerML %s metaclass = %v, want KerML::Feature", name, meta)
		}
	}
	if got, ok := m.ReflectiveFeatureValue(sym(t, camera.Scope, "focusedState"), "isPortion"); !ok || !got.Bool {
		t.Errorf("KerML portion isPortion = %v (present %t), want true", got, ok)
	}

	path := filepath.Join("..", "..", "..", "examples", "pilot-corpora", "kerml-examples", "Vehicle Example", "VehicleUsages.kerml")
	data, err := os.ReadFile(path)
	if err != nil {
		if testgate.Required("OPENSYSML_REQUIRE_PILOT_CORPORA") {
			t.Fatalf("pilot corpora required but absent: %v", err)
		}
		t.Skipf("pilot corpora absent; run ./scripts/download-pilot-corpora.sh: %v", err)
	}
	vehicleModel, vehicleRoot := buildModelWithStdlibNamedKind(t, path, source.KindKerML, string(data))
	vehiclePackage := sym(t, vehicleRoot, "VehicleUsages")
	feature := sym(t, vehiclePackage.Scope, "T1")
	meta := vehicleModel.MetaclassOf(feature)
	if meta == nil || meta.Name != "Feature" {
		t.Errorf("VehicleUsages::T1 metaclass = %v, want KerML::Feature", meta)
	}
}

func TestKerMLConstantFeatureIsVariableButSysMLConstantIsNot(t *testing.T) {
	kerml, root := buildModelWithStdlibNamedKind(t, "constant.kerml", source.KindKerML,
		`package N { class C { const end feature b; } }`)
	feature := nestedSym(t, root, "N::C::b")
	for name, want := range map[string]bool{"isConstant": true, "isVariable": true, "isEnd": true} {
		got, ok := kerml.ReflectiveFeatureValue(feature, name)
		if !ok || got.Bool != want {
			t.Errorf("KerML C::b.%s = %v (present %t), want %t", name, got, ok, want)
		}
	}

	sysml, root := buildModelWithStdlib(t, `package N {
		part def T {
			constant attribute a;
			ref part borrowed;
		}
		attribute def A { constant attribute c; }
		constant attribute p;
	}`)
	for path, want := range map[string]struct {
		constant bool
		variable bool
	}{
		"N::T::a":        {constant: true, variable: true},
		"N::T::borrowed": {variable: true},
		"N::A::c":        {constant: true},
		"N::p":           {constant: true},
	} {
		attribute := nestedSym(t, root, path)
		for name, expected := range map[string]bool{"isConstant": want.constant, "isVariable": want.variable} {
			got, ok := sysml.ReflectiveFeatureValue(attribute, name)
			if !ok || got.Bool != expected {
				t.Errorf("%s.%s = %v (present %t), want %t", path, name, got, ok, expected)
			}
		}
	}
}

func TestKerMLCrossFeatureBooleanFlagsAreDerived(t *testing.T) {
	m, root := buildModelWithStdlibNamedKind(t, "cross.kerml", source.KindKerML,
		`package P {
			class A { in feature f; }
			class B conjugates A;
			feature g ~ B::f;
		}`)
	feature := nestedSym(t, root, "P::g")
	if got := m.MetaclassOf(feature); got == nil || got.Name != "Feature" {
		t.Fatalf("KerML cross feature metaclass = %v, want KerML::Feature", got)
	}
	for _, name := range []string{
		"isEnd", "isPortion", "isConstant", "isVariable", "isComposite",
		"isDerived", "isAbstract", "isOrdered", "isUnique",
	} {
		if _, ok := m.ReflectiveFeatureValue(feature, name); !ok {
			t.Errorf("KerML cross feature %s is underived (kind %s, declaration %T, feature %t)",
				name, feature.Kind, feature.Decl, feature.IsFeature())
		}
	}
}

func TestKerMLBodyExpressionParametersClassifyAsFeatures(t *testing.T) {
	const src = `package P {
		attribute values : Integer[*];
		attribute positives = values->select { in item : Integer; item > 0 };
	}`
	m, root := buildModelWithStdlibNamedKind(t, "body.kerml", source.KindKerML, src)
	param := bodyParameter(t, root, "item")
	assertKerMLBodyParameter(t, m, param)
}

func bodyParameter(t *testing.T, root *symbols.Scope, name string) *symbols.Symbol {
	t.Helper()
	var found *symbols.Symbol
	var walk func(*symbols.Scope)
	walk = func(scope *symbols.Scope) {
		for _, sym := range scope.Members() {
			if sym.Name == name {
				if _, ok := sym.Decl.(*ast.BodyExpr); ok {
					found = sym
					return
				}
			}
		}
		for _, child := range scope.Children() {
			walk(child)
			if found != nil {
				return
			}
		}
	}
	walk(root)
	if found == nil {
		t.Fatalf("body parameter %q not found", name)
	}
	return found
}

func assertKerMLBodyParameter(t *testing.T, m *Model, param *symbols.Symbol) {
	t.Helper()
	if got := m.MetaclassOf(param); got == nil || got.Name != "Feature" {
		t.Fatalf("KerML body parameter metaclass = %v, want KerML::Feature", got)
	}
	for _, name := range []string{
		"isEnd", "isPortion", "isConstant", "isVariable", "isComposite",
		"isDerived", "isAbstract", "isOrdered", "isUnique",
	} {
		if _, ok := m.ReflectiveFeatureValue(param, name); !ok {
			t.Errorf("KerML body parameter %s is underived", name)
		}
	}
}

func TestEnumerationUsageIsReferentialAndNonComposite(t *testing.T) {
	const src = `
		package E {
			enum def Color { red; green; }
		}
	`
	m, root := buildModelWithStdlib(t, src)
	color := sym(t, sym(t, root, "E").Scope, "Color")
	for _, name := range []string{"red", "green"} {
		literal := sym(t, color.Scope, name)
		meta := m.MetaclassOf(literal)
		if meta == nil || meta.Name != "EnumerationUsage" {
			t.Errorf("%s metaclass = %v, want SysML::EnumerationUsage", name, meta)
		}
		for feature, want := range map[string]bool{"isComposite": false, "isReference": true} {
			got, ok := m.ReflectiveFeatureValue(literal, feature)
			if !ok || got.Bool != want {
				t.Errorf("%s.%s = %v (present %t), want %t", name, feature, got, ok, want)
			}
		}
	}
}

// A body-local declaration is judged as itself: its name is unqualified, so a
// top-level element of the same name must not answer for it.
func TestClassificationOfABodyLocalNamesakeOfAnAnnotatedElement(t *testing.T) {
	const src = `
		metadata def Safety;
		#Safety part def Belt;
		calc def C {
			attribute xs : Integer[*] = (1, 2);
			attribute kept : Integer[*] = xs.?{in Belt; Belt > 1};
			return : Integer = 1;
		}
	`
	m, op, root := classificationOf(t, src, "@Safety")
	local := bodyLocalMember(t, sym(t, root, "C"), "Belt")
	got, err := m.EvalClassification(root, op, local)
	if err != nil {
		t.Fatalf("EvalClassification of a body-local Belt: unexpected error %v", err)
	}
	if got {
		t.Fatalf("a body-local Belt is @Safety, so it was judged as the annotated top-level Belt")
	}
}

// bodyLocalMember is the member named name of a body scope under owner.
func bodyLocalMember(t *testing.T, owner *symbols.Symbol, name string) *symbols.Symbol {
	t.Helper()
	if owner.Scope == nil {
		t.Fatalf("%s declares no scope", owner.Name)
	}
	for _, scope := range owner.Scope.Children() {
		if !scope.BodyLocal() {
			continue
		}
		if member, ok := scope.LookupLocal(name); ok {
			return member
		}
	}
	t.Fatalf("no body-local %q under %s", name, owner.Name)
	return nil
}

func TestMetaclassOfExhibitAndIncludeUsages(t *testing.T) {
	const src = `
		package N {
			state def S;
			use case def U;
			part def P {
				exhibit state s1 : S;
				state s2 : S;
				exhibit s2;
			}
			use case def D {
				include use case u1 : U;
				use case u2 : U;
				include u2;
			}
		}
	`
	m, root := buildModelWithStdlib(t, src)
	n := sym(t, root, "N")
	p := sym(t, n.Scope, "P")
	d := sym(t, n.Scope, "D")
	for _, tc := range []struct {
		sym  *symbols.Symbol
		want string
	}{
		{sym(t, p.Scope, "s1"), "ExhibitStateUsage"},
		{sym(t, p.Scope, "s2"), "StateUsage"},
		{sym(t, d.Scope, "u1"), "IncludeUseCaseUsage"},
		{sym(t, d.Scope, "u2"), "UseCaseUsage"},
	} {
		meta := m.MetaclassOf(tc.sym)
		if meta == nil || meta.Name != tc.want {
			t.Errorf("%s metaclass = %v, want SysML::%s", tc.sym.Name, meta, tc.want)
		}
	}
}

// isPortion follows portionKind, a property of OccurrenceUsage alone (SysML 8.3.9).
func TestSnapshotAttributeIsNoPortion(t *testing.T) {
	m, root := buildModelWithStdlibNamedKind(t, "portion.sysml", source.KindSysML, `package A {
		part def Car {
			snapshot attribute stamp;
			snapshot part parked;
		}
	}`)
	car := nestedSym(t, root, "A::Car")
	for name, want := range map[string]bool{"stamp": false, "parked": true} {
		if got, ok := m.ReflectiveFeatureValue(sym(t, car.Scope, name), "isPortion"); !ok || got.Bool != want {
			t.Errorf("%s isPortion = %v (present %t), want %t", name, got.Bool, ok, want)
		}
	}
}
