package queryexec

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
)

const computedBody = `
part def Subsystem {
	attribute mass : Real;
	attribute alloc : Real;
	attribute count : Integer;
}
part system {
	part a : Subsystem {
		attribute redefines mass = 2.5;
		attribute redefines alloc = 4.0;
		attribute redefines count = 3;
	}
	part b : Subsystem {
		attribute redefines mass = 1.5;
		attribute redefines count = 2;
	}
}
`

func computedFixture(t *testing.T, query string) executionFixture {
	t.Helper()
	return loadExecutionFixture(t, computedBody+query)
}

func computedRows(t *testing.T, fixture executionFixture, query string) *RowSet {
	t.Helper()
	result, err := fixture.execute(t, query, Bindings{
		"root": {ElementValue(fixture.symbol(t, "system"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute %s: %v", query, err)
	}
	return result
}

func TestExecuteComputedArithmeticAndConcatenation(t *testing.T) {
	fixture := computedFixture(t, `
calc def Margins :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		properties = ("name"),
		columns = (
			Column(name = "margin", expression = (Subsystem::alloc ?? 0.0) - Subsystem::mass),
			Column(name = "double", expression = Subsystem::count * 2),
			Column(name = "label", expression = "sub: " + Element::name)
		)
	)
}
`)
	result := computedRows(t, fixture, "Margins")
	var names []string
	for _, column := range result.Columns() {
		names = append(names, column.Name())
	}
	if !slices.Equal(names, []string{"name", "margin", "double", "label"}) {
		t.Fatalf("columns = %v", names)
	}
	rows := result.Rows()
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	margins := make([]float64, 0, 2)
	doubles := make([]int64, 0, 2)
	labels := make([]string, 0, 2)
	for _, row := range rows {
		cells := row.Cells()
		margin, ok := cells[1].Values()[0].Real()
		if !ok {
			t.Fatalf("margin cell = %+v", cells[1].Values())
		}
		double, ok := cells[2].Values()[0].Integer()
		if !ok {
			t.Fatalf("double cell = %+v", cells[2].Values())
		}
		label, ok := cells[3].Values()[0].String()
		if !ok {
			t.Fatalf("label cell = %+v", cells[3].Values())
		}
		margins = append(margins, margin)
		doubles = append(doubles, double)
		labels = append(labels, label)
		if !cells[1].Origin().Located() {
			t.Fatal("computed cells must retain provenance")
		}
	}
	if !slices.Equal(margins, []float64{1.5, -1.5}) {
		t.Fatalf("margins = %v", margins)
	}
	if !slices.Equal(doubles, []int64{6, 4}) {
		t.Fatalf("doubles = %v", doubles)
	}
	if !slices.Equal(labels, []string{"sub: a", "sub: b"}) {
		t.Fatalf("labels = %v", labels)
	}
}

func TestExecuteComputedIntegerDivision(t *testing.T) {
	fixture := computedFixture(t, `
calc def Ratios :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (
			Column(name = "ratio", expression = Subsystem::count / 3),
			Column(name = "zero", cell = { in row : Subsystem; row.count / 3 == 0 })
		)
	)
}
`)
	result := computedRows(t, fixture, "Ratios")
	if got := cellBooleans(t, result, "zero"); !slices.EqualFunc(got, [][]bool{{false}, {false}}, slices.Equal) {
		t.Errorf("zero = %v, want false for both 3/3 and 2/3", got)
	}
	if got := cellTexts(t, result, 0); !slices.Equal(got, []string{"1.0", "2/3"}) {
		t.Errorf("ratios = %v, want [1.0 2/3]", got)
	}
}

func TestExecuteComputedDecimalEquality(t *testing.T) {
	fixture := computedFixture(t, `
calc def Comparisons :> Query {
	in root : Element;
	Project(source = Descendants(source = root, maxDepth = 1), columns = (
		Column(name = "rounded", cell = { in row : Subsystem; row.count / 3 == 0.6666666666666666 }),
		Column(name = "member", cell = { in row : Subsystem;
			(row.count / 3)->SequenceFunctions::includes(0.6666666666666666)
		}),
		Column(name = "exact", expression = 0.2 == Subsystem::count / 10),
		Column(name = "bare", expression = (Subsystem::alloc ?? 0.10000000000000001) == 0.1),
		Column(name = "signed", expression = (Subsystem::alloc ?? +0.10000000000000001) == 0.1)
	))
}
`)
	result := computedRows(t, fixture, "Comparisons")
	for _, name := range []string{"rounded", "member", "bare", "signed"} {
		if got := cellBooleans(t, result, name); !slices.EqualFunc(got, [][]bool{{false}, {false}}, slices.Equal) {
			t.Errorf("%s = %v, want false for both rows", name, got)
		}
	}
	if got := cellBooleans(t, result, "exact"); !slices.EqualFunc(got, [][]bool{{false}, {true}}, slices.Equal) {
		t.Errorf("exact = %v, want only 2/10 to equal 0.2", got)
	}
}

func TestDecimalCollectionComparisons(t *testing.T) {
	fixture := computedFixture(t, `
calc def Comparisons :> Query {
	in root : Element;
	Project(source = Descendants(source = root, maxDepth = 1), columns = (
		Column(name = "found", cell = { in row : Subsystem;
			(0.6666666666666666)->ControlFunctions::exists { in x; x == row.count / 3 }
		}),
		Column(name = "removed", cell = { in row : Subsystem;
			(row.count / 3)->SequenceFunctions::excluding(0.6666666666666666)->SequenceFunctions::isEmpty()
		}),
		Column(name = "unique", cell = { in row : Subsystem;
			(row.count / 3)->SequenceFunctions::including(0.6666666666666666)->Distinct()->SequenceFunctions::size()
		}),
		Column(name = "walk", cell = { in row : Element;
			Descendants(source = row, maxDepth = 2, relationships = 2 / 3 == 0.6666666666666666)->SequenceFunctions::size()
		}),
		Column(name = "elements", cell = { in row : Element;
			Descendants(source = row, maxDepth = 2)->SequenceFunctions::size()
		})
	))
}
`)
	result := computedRows(t, fixture, "Comparisons")
	for _, name := range []string{"found", "removed"} {
		if got := cellBooleans(t, result, name); !slices.EqualFunc(got, [][]bool{{false}, {false}}, slices.Equal) {
			t.Errorf("%s = %v, want no match", name, got)
		}
	}
	for _, row := range result.Rows() {
		cells := row.Cells()
		if n, _ := cells[2].Values()[0].Integer(); n != 2 {
			t.Errorf("distinct count = %d, want 2", n)
		}
		got, _ := cells[3].Values()[0].Integer()
		want, _ := cells[4].Values()[0].Integer()
		if got != want {
			t.Errorf("walk counted %d descendants, want %d elements", got, want)
		}
	}
}

func TestColumnDecimalProjection(t *testing.T) {
	fixture := computedFixture(t, `
calc def Decimals :> Query {
	in root : Element;
	Project(source = root, columns = (
		Column(name = "zero", expression = (-0.0 + -0.0) * 2),
		Column(name = "large", expression = 1.0e400 == 1.0e401),
		Column(name = "sum", cell = { in row : Element;
			(0.1)->ControlFunctions::exists { in x; x + 0.2 == 0.3 }
		})
	))
}
calc def Overflow :> Query {
	in root : Element;
	Project(source = root, columns = (Column(name = "huge", expression = 1.0e400)))
}
`)
	cells := computedRows(t, fixture, "Decimals").Rows()[0].Cells()
	if v, ok := cells[0].Values()[0].Real(); !ok || v != 0 || !math.Signbit(v) {
		t.Errorf("zero = %v, want a negative Real zero", v)
	}
	for i, want := range []bool{false, true} {
		if v, ok := cells[i+1].Values()[0].Boolean(); !ok || v != want {
			t.Errorf("comparison %d = %v, want %v", i, v, want)
		}
	}
	_, err := fixture.execute(t, "Overflow", Bindings{"root": {ElementValue(fixture.symbol(t, "system"))}}, Options{})
	var failure *Error
	if !errors.As(err, &failure) || failure.Kind != ErrorInvalidArgument {
		t.Errorf("projecting an overflowing decimal: got %v, want invalid argument", err)
	}
}

func TestExecuteOrdersAndGroupsByComputedColumns(t *testing.T) {
	fixture := computedFixture(t, `
calc def Ordered :> Query {
	in root : Element;
	OrderBy(
		source = Project(
			source = Descendants(source = root, maxDepth = 1),
			properties = ("name"),
			columns = (Column(name = "margin", expression = (Subsystem::alloc ?? 0.0) - Subsystem::mass))
		),
		property = "margin",
		direction = "ascending",
		missing = "last",
		multiple = "error"
	)
}
`)
	result := computedRows(t, fixture, "Ordered")
	rows := result.Rows()
	var names []string
	for _, row := range rows {
		name, _ := row.Cells()[0].Values()[0].String()
		names = append(names, name)
	}
	if !slices.Equal(names, []string{"b", "a"}) {
		t.Fatalf("ordered names = %v", names)
	}
}

func TestExecuteComputedColumnsAreDeterministic(t *testing.T) {
	fixture := computedFixture(t, `
calc def Margins :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (Column(name = "margin", expression = (Subsystem::alloc ?? 0.0) - Subsystem::mass))
	)
}
`)
	first := computedRows(t, fixture, "Margins")
	second := computedRows(t, fixture, "Margins")
	for i, row := range first.Rows() {
		left, _ := row.Cells()[0].Values()[0].Real()
		right, _ := second.Rows()[i].Cells()[0].Values()[0].Real()
		if left != right {
			t.Fatalf("row %d: %v != %v", i, left, right)
		}
	}
}

func TestExecuteComputedResultsAreImmutableToCallers(t *testing.T) {
	fixture := computedFixture(t, `
calc def Margins :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (Column(name = "margin", expression = Subsystem::count * 2))
	)
}
`)
	result := computedRows(t, fixture, "Margins")
	rows := result.Rows()
	rows[0] = Row{}
	values := result.Rows()[0].Cells()[0].Values()
	if _, ok := values[0].Integer(); !ok {
		t.Fatal("row set must be immutable to callers")
	}
}

func TestExecuteComputedBareAbsentFeatureIsTyped(t *testing.T) {
	fixture := computedFixture(t, `
calc def Bad :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (Column(name = "alloc", expression = Subsystem::alloc))
	)
}`)
	_, err := fixture.execute(t, "Bad", Bindings{
		"root": {ElementValue(fixture.symbol(t, "system"))},
	}, Options{})
	var executionError *Error
	if !errors.As(err, &executionError) || executionError.Kind != ErrorColumnAbsent {
		t.Fatalf("error = %v", err)
	}
	if executionError.Property != "alloc" || executionError.Target == "" {
		t.Fatalf("error provenance = %+v", executionError)
	}
	if !executionError.Origin.Located() {
		t.Fatal("absent column errors must retain source provenance")
	}
}

func TestExecuteComputedColumnSkipsUnrelatedSameNamedFeatures(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Tank {
	attribute mass : Real;
}
part def Report {
	attribute mass : String;
}
part mixed {
	part tank : Tank {
		attribute redefines mass = 3.5;
	}
	part report : Report {
		attribute redefines mass = "heavy";
	}
}
calc def Masses :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		properties = ("name"),
		columns = (Column(name = "m", expression = Tank::mass ?? 0.0))
	)
}`)
	result, err := fixture.execute(t, "Masses", Bindings{
		"root": {ElementValue(fixture.symbol(t, "mixed"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute Masses: %v", err)
	}
	values := make(map[string]Value)
	for _, row := range result.Rows() {
		name, _ := row.Cells()[0].Values()[0].String()
		values[name] = row.Cells()[1].Values()[0]
	}
	if mass, ok := values["tank"].Real(); !ok || mass != 3.5 {
		t.Fatalf("tank mass = %+v", values["tank"])
	}
	// Report::mass is unrelated to Tank::mass; the ?? default must apply.
	if mass, ok := values["report"].Real(); !ok || mass != 0.0 {
		t.Fatalf("report mass = %+v", values["report"])
	}
}

func TestExecuteComputedDefaultsWhenNoRowConforms(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Tank {
	attribute level : Real;
}
part def Crate;
part yard {
	part a : Crate;
	part b : Crate;
}
calc def Levels :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		properties = ("name"),
		columns = (Column(name = "level", expression = Tank::level ?? 0.0))
	)
}`)
	result, err := fixture.execute(t, "Levels", Bindings{
		"root": {ElementValue(fixture.symbol(t, "yard"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute Levels: %v", err)
	}
	for _, row := range result.Rows() {
		if level, ok := row.Cells()[1].Values()[0].Real(); !ok || level != 0.0 {
			t.Fatalf("level cell = %+v", row.Cells()[1].Values())
		}
	}
}

// A column reading a multi-valued parameter holds every bound value, in order.
func TestExecuteComputedMultiValuedParameterFillsCell(t *testing.T) {
	fixture := computedFixture(t, `
calc def Factors :> Query {
	in root : Element;
	in factors : Real[0..*];
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (Column(name = "f", expression = factors))
	)
}`)
	result, err := fixture.execute(t, "Factors", Bindings{
		"root":    {ElementValue(fixture.symbol(t, "system"))},
		"factors": {RealValue(1.0), RealValue(2.0)},
	}, Options{})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got := cellReals(t, result, "f"); !slices.EqualFunc(got, [][]float64{{1, 2}, {1, 2}}, slices.Equal) {
		t.Fatalf("f cells = %v, want both factors in order per row", got)
	}
}

// cellReals reads every real value of the named column, one slice per row; a
// row's slice is nil where the cell is empty.
func cellReals(t *testing.T, result *RowSet, column string) [][]float64 {
	t.Helper()
	position := slices.IndexFunc(result.Columns(), func(c Column) bool { return c.Name() == column })
	if position < 0 {
		t.Fatalf("no column %s in %v", column, result.Columns())
	}
	var out [][]float64
	for _, row := range result.Rows() {
		var reals []float64
		for _, value := range row.Cells()[position].Values() {
			number, ok := value.Real()
			if !ok {
				t.Fatalf("%s cell = %+v, want reals", column, row.Cells()[position].Values())
			}
			reals = append(reals, number)
		}
		out = append(out, reals)
	}
	return out
}

func TestExecuteComputedMetaclassFeatureReadsDeclaration(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Widget;
part floor {
	abstract part a : Widget;
	attribute tag : String;
}
calc def Abstracts :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		properties = ("name"),
		columns = (Column(name = "abs", expression = SysML::PartUsage::isAbstract ?? false))
	)
}`)
	result, err := fixture.execute(t, "Abstracts", Bindings{
		"root": {ElementValue(fixture.symbol(t, "floor"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute Abstracts: %v", err)
	}
	values := make(map[string]bool)
	for _, row := range result.Rows() {
		name, _ := row.Cells()[0].Values()[0].String()
		abs, ok := row.Cells()[1].Values()[0].Boolean()
		if !ok {
			t.Fatalf("abs cell for %s = %+v", name, row.Cells()[1].Values())
		}
		values[name] = abs
	}
	if !values["a"] {
		t.Fatal("abstract part must read isAbstract = true")
	}
	// The attribute's metaclass is not a PartUsage; the ?? default applies.
	if values["tag"] {
		t.Fatal("non-conforming row must take the ?? default")
	}
}

func TestExecuteComputedMetaclassModifierFlags(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Widget;
part floor {
	variation part v : Widget;
	ref part r : Widget;
	part p : Widget;
	attribute tag : String;
}
calc def Flags :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		properties = ("name"),
		columns = (
			Column(name = "variation", expression = SysML::Usage::isVariation ?? false),
			Column(name = "reference", expression = SysML::Usage::isReference ?? false)
		)
	)
}`)
	result, err := fixture.execute(t, "Flags", Bindings{
		"root": {ElementValue(fixture.symbol(t, "floor"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute Flags: %v", err)
	}
	type flags struct{ variation, reference bool }
	values := make(map[string]flags)
	for _, row := range result.Rows() {
		name, _ := row.Cells()[0].Values()[0].String()
		variation, ok := row.Cells()[1].Values()[0].Boolean()
		if !ok {
			t.Fatalf("variation cell for %s = %+v", name, row.Cells()[1].Values())
		}
		reference, ok := row.Cells()[2].Values()[0].Boolean()
		if !ok {
			t.Fatalf("reference cell for %s = %+v", name, row.Cells()[2].Values())
		}
		values[name] = flags{variation, reference}
	}
	want := map[string]flags{
		"v": {variation: true},
		"r": {reference: true},
		"p": {},
		// Attribute usages are implicitly referential.
		"tag": {reference: true},
	}
	for name, expected := range want {
		if values[name] != expected {
			t.Fatalf("%s flags = %+v, want %+v", name, values[name], expected)
		}
	}
}

func TestExecuteTypedMetaclassFeatureIncludesAnonymousMembers(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def T {
	in item;
}
calc def Owned :> Query {
	in root : Element;
	Project(
		source = Named(qualifiedName = "Observatory::T"),
		properties = ("name"),
		columns = (Column(name = "owned", expression = KerML::Root::Namespace::ownedMember))
	)
}`)
	result, err := fixture.execute(t, "Owned", Bindings{
		"root": {ElementValue(fixture.symbol(t, "T"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute Owned: %v", err)
	}
	if rows := result.Rows(); len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	typeSymbol := fixture.symbol(t, "T")
	owned, ok := fixture.model.ReflectiveElements(typeSymbol, "ownedMember")
	if !ok || len(owned) != 1 || owned[0].Name != "" {
		t.Fatalf("T.ownedMember = %v (supported %t), want its anonymous input parameter", owned, ok)
	}
	values := result.Rows()[0].Cells()[1].Values()
	if len(values) != 1 {
		t.Fatalf("owned cell = %v, want the anonymous input parameter", values)
	}
	got, ok := values[0].Element()
	if !ok || got != owned[0] {
		t.Fatalf("owned cell value = %v, want anonymous parameter %p", values[0], owned[0])
	}
}

// An enumeration definition reads isVariation = true without declaring the
// modifier, as the metamodel derives it.
func TestExecuteComputedEnumerationVariationFlag(t *testing.T) {
	fixture := loadExecutionFixture(t, `
package Palette {
	enum def Color { red; green; }
	attribute def Plain;
}
calc def Variations :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		properties = ("name"),
		columns = (Column(name = "variation", expression = SysML::Definition::isVariation ?? false))
	)
}`)
	result, err := fixture.execute(t, "Variations", Bindings{
		"root": {ElementValue(fixture.symbol(t, "Palette"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute Variations: %v", err)
	}
	values := make(map[string]bool)
	for _, row := range result.Rows() {
		name, _ := row.Cells()[0].Values()[0].String()
		value, ok := row.Cells()[1].Values()[0].Boolean()
		if !ok {
			t.Fatalf("variation cell for %s = %+v", name, row.Cells()[1].Values())
		}
		values[name] = value
	}
	if !values["Color"] || values["Plain"] {
		t.Fatalf("isVariation = %+v, want Color true and Plain false", values)
	}
}

// A column reading a `[0..*]` feature holds the row's values in declaration
// order, and is empty for a row that binds none.
func TestExecuteComputedMultiValuedFeatureFillsCell(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Box {
	attribute sizes : Real[0..*];
}
part shed {
	part b : Box {
		attribute redefines sizes = (1.0, 2.0);
	}
	part c : Box;
}
calc def Sizes :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		properties = ("name"),
		columns = (Column(name = "s", expression = Box::sizes))
	)
}`)
	result, err := fixture.execute(t, "Sizes", Bindings{
		"root": {ElementValue(fixture.symbol(t, "shed"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got := cellReals(t, result, "s"); !slices.EqualFunc(got, [][]float64{{1, 2}, nil}, slices.Equal) {
		t.Fatalf("s cells = %v, want both sizes for b and an empty cell for c", got)
	}
}

// A feature declared without a multiplicity holds exactly one value, so a row
// binding two fails the column with the declared bound in the error.
func TestExecuteComputedScalarFeatureRejectsSeveralValues(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Box {
	attribute size : Real;
}
part shed {
	part b : Box {
		attribute redefines size = (1.0, 2.0);
	}
}
calc def Bad :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (Column(name = "s", expression = Box::size))
	)
}`)
	_, err := fixture.execute(t, "Bad", Bindings{
		"root": {ElementValue(fixture.symbol(t, "shed"))},
	}, Options{})
	var executionError *Error
	if !errors.As(err, &executionError) || executionError.Kind != ErrorColumnCardinality {
		t.Fatalf("error = %v", err)
	}
	if executionError.Property != "s" || executionError.Actual != "2" || executionError.Expected != "[1..1]" {
		t.Fatalf("error provenance = %+v", executionError)
	}
	if !executionError.Origin.Located() {
		t.Fatal("cardinality errors must retain source provenance")
	}
	if !strings.Contains(err.Error(), "produced 2 values") || !strings.Contains(err.Error(), "[1..1]") {
		t.Fatalf("error text = %q, want the count and the declared multiplicity", err)
	}
}

// A `null` literal declares an empty cell: on its own, and as the `??`
// default of a `[1]` feature a row leaves unbound.
func TestExecuteComputedNullLiteralIsEmptyCell(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Box {
	attribute size : Real[1];
}
part shed {
	part b : Box;
}
calc def Blank :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (Column(name = "none", expression = null), Column(name = "s", expression = Box::size ?? null))
	)
}`)
	result, err := fixture.execute(t, "Blank", Bindings{
		"root": {ElementValue(fixture.symbol(t, "shed"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	rows := result.Rows()
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want one", len(rows))
	}
	for i, cell := range rows[0].Cells() {
		if len(cell.Values()) != 0 {
			t.Fatalf("cell %d = %+v, want an empty cell", i, cell.Values())
		}
	}
}

// A `[1]` feature a row leaves unbound is absent, not an empty cell.
func TestExecuteComputedRequiredFeatureRejectsNoValue(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Box {
	attribute size : Real[1];
}
part shed {
	part b : Box;
}
calc def Bad :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (Column(name = "s", expression = Box::size))
	)
}`)
	_, err := fixture.execute(t, "Bad", Bindings{
		"root": {ElementValue(fixture.symbol(t, "shed"))},
	}, Options{})
	var executionError *Error
	if !errors.As(err, &executionError) || executionError.Kind != ErrorColumnAbsent {
		t.Fatalf("error = %v, want %v", err, ErrorColumnAbsent)
	}
	if executionError.Property != "s" {
		t.Fatalf("error provenance = %+v", executionError)
	}
}

func TestExecuteComputedUserFeatureNamedLikeMetadata(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Widget {
	attribute name : String;
}
part shelf {
	part gadget : Widget {
		attribute redefines name = "custom label";
	}
}
calc def Labels :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		properties = ("name"),
		columns = (Column(name = "label", expression = Widget::name))
	)
}`)
	result, err := fixture.execute(t, "Labels", Bindings{
		"root": {ElementValue(fixture.symbol(t, "shelf"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute Labels: %v", err)
	}
	rows := result.Rows()
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	cells := rows[0].Cells()
	metadata, _ := cells[0].Values()[0].String()
	label, ok := cells[1].Values()[0].String()
	if !ok || label != "custom label" {
		t.Fatalf("label cell = %+v", cells[1].Values())
	}
	if metadata == label {
		t.Fatalf("metadata name %q must stay distinct from the declared feature", metadata)
	}
}

func TestExecuteComputedColumnFailuresAreTyped(t *testing.T) {
	cases := []struct {
		name  string
		query string
		kind  ErrorKind
	}{
		{
			name: "division by zero",
			kind: ErrorColumnDivisionByZero,
			query: `
calc def Bad :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (Column(name = "bad", expression = Subsystem::count / 0))
	)
}`,
		},
		{
			name: "absent operand without default",
			kind: ErrorColumnOperand,
			query: `
calc def Bad :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 1),
		columns = (Column(name = "bad", expression = Subsystem::alloc - Subsystem::mass))
	)
}`,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fixture := computedFixture(t, test.query)
			_, err := fixture.execute(t, "Bad", Bindings{
				"root": {ElementValue(fixture.symbol(t, "system"))},
			}, Options{})
			var executionError *Error
			if !errors.As(err, &executionError) || executionError.Kind != test.kind {
				t.Fatalf("error = %v", err)
			}
			if executionError.Property != "bad" || executionError.Target == "" {
				t.Fatalf("error provenance = %+v", executionError)
			}
			if !executionError.Origin.Located() {
				t.Fatal("computed column errors must retain source provenance")
			}
		})
	}
}

func TestExecuteWhereFeatureIsIndividualOverUnboundedDescendants(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Wheel;
part def SpareWheel :> Wheel;
package Config {
	package Nested {
		individual part def FrontLeft :> Wheel;
	}
	individual part def Spare :> SpareWheel;
}
calc def Instances :> Query {
	in root : Element;
	Project(
		source = WhereFeature(
			source = WhereType(source = Descendants(source = root), type = "Wheel"),
			'feature' = "isIndividual",
			operator = "=",
			value = "true"
		),
		properties = ("name")
	)
}`)
	result, err := fixture.execute(t, "Instances", Bindings{
		"root": {ElementValue(fixture.symbol(t, "Config"))},
	}, Options{})
	if err != nil {
		t.Fatalf("execute Instances: %v", err)
	}
	// Nested is two levels down, so a bounded depth of 1 would miss FrontLeft;
	// SpareWheel is a plain subdefinition and is not an individual.
	if names := rowNames(result); !equalStrings(names, []string{"Observatory::Config::Spare", "Observatory::Config::Nested::FrontLeft"}) {
		t.Fatalf("rows = %v", names)
	}
}

func TestColumnMixedRealRange(t *testing.T) {
	fixture := computedFixture(t, `
calc def Product :> Query {
	in root : Element;
	in factor : Real;
	Project(source = root, columns = (Column(name = "x", expression = 1.0e400 * factor)))
}
`)
	for _, factor := range []float64{0, 1} {
		_, err := fixture.execute(t, "Product", Bindings{
			"root":   {ElementValue(fixture.symbol(t, "system"))},
			"factor": {RealValue(factor)},
		}, Options{})
		var failure *Error
		if !errors.As(err, &failure) || failure.Kind != ErrorInvalidArgument {
			t.Errorf("factor %v: got %v, want invalid argument", factor, err)
		}
	}
}
