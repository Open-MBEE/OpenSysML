package queryexec

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

const quotedPathSegmentsModel = `
private import DocumentQueries::*;
private import ScalarValues::*;
metadata def Tag { attribute label : String; }
metadata def 'M.k' { attribute 'type' : String; }
part host {
	@'M.k' { 'type' = "meta"; }
	attribute 'type' : String = "host-type";
	part child {
		@Tag { label = "x"; }
		attribute 'type' : String = "child-type";
		attribute 'name' : String = "child-name";
		attribute '@annotations' : String = "child-annotations";
	}
	part outer {
		part '@annotations' {
			@Tag { label = "inner"; }
			attribute x : String = "through-annotations";
		}
		part 'type' { attribute x : String = "through-type"; }
	}
	part 'it\'s' {
		attribute 'type' : String = "escaped";
		part 'a.b' { attribute v : String = "deep"; }
	}
	part plain;
}
`

// quotedPathCell is one path and what it reads of host: the cell's values, on an object row those
// of object where it differs, or an unknown property; elementOnly is a path no object row carries.
type quotedPathCell struct {
	path        string
	want        []string
	object      []string
	unknown     bool
	elementOnly bool
}

var quotedPathCells = []quotedPathCell{
	// first position
	{path: `'type'`, want: []string{"host-type"}},
	{path: `'child'.'type'`, want: []string{"child-type"}},
	{path: `'name'`, want: []string{"host"}},
	{path: `'@annotations'`, want: []string{"Observatory::M.k::type=meta"}},
	// last position, after `.`
	{path: `child.'type'`, want: []string{"child-type"}},
	{path: `child.type`, want: []string{"child-type"}, object: []string{"Observatory::host::child"}},
	{path: `child.'name'`, want: []string{"child-name"}},
	{path: `child.'@annotations'`, want: []string{"child-annotations"}},
	{path: `child.@annotations`, want: []string{"Observatory::Tag::label=x"}},
	// no feature declared: the built-in, as the unquoted name
	{path: `plain.'type'`, want: []string{"Parts::Part"}, object: []string{"Observatory::host::plain"}},
	{path: `plain.'name'`, want: []string{"plain"}},
	{path: `plain.'@annotations'`, want: []string{}},
	{path: `plain.'absent'`, unknown: true},
	{path: `'symbolKind'`, want: []string{"partUsage"}},
	{path: `child.'symbolKind'`, unknown: true, object: []string{"partUsage"}},
	// middle position
	{path: `outer.'@annotations'.x`, want: []string{"through-annotations"}},
	{path: `outer.'@annotations'.@annotations`, want: []string{"Observatory::Tag::label=inner"}},
	{path: `outer.'type'.x`, want: []string{"through-type"}},
	{path: `outer.'type'.'name'`, want: []string{"type"}, object: []string{"'type'"}},
	// escaped quotes and a dot inside a quoted name
	{path: `'it\'s'.'type'`, want: []string{"escaped"}},
	{path: `'it\'s'.'a.b'.v`, want: []string{"deep"}},
	// after `::`
	{path: `Observatory::'M.k'::'type'`, want: []string{"meta"}, elementOnly: true},
}

// A quoted segment keeps its quoting in every position of a path, so a name the evaluator answers itself reads the
// declared feature, else the built-in; a property and a named column agree on element and object rows.
func TestQueryQuotedPathSegments(t *testing.T) {
	var model strings.Builder
	model.WriteString(quotedPathSegmentsModel)
	sources := map[string]string{
		"Element": `Named(qualifiedName = "Observatory::host")`,
		"Object":  `Objects(type = "PartUsage")`,
	}
	for i, cell := range quotedPathCells {
		path := strings.ReplaceAll(cell.path, `\`, `\\`)
		for row, source := range sources {
			fmt.Fprintf(&model, "calc def %sProperty%d :> Query { Project(source = %s, properties = (\"name\", \"%s\")) }\n", row, i, source, path)
			fmt.Fprintf(&model, "calc def %sColumn%d :> Query { Project(source = %s, properties = (\"name\"), columns = (Column(name = \"cell\", path = \"%s\"))) }\n", row, i, source, path)
		}
	}
	fixture := loadExecutionFixture(t, model.String())
	ctx := runtime.NewContext(runtime.NewModel(fixture.model, fixture.resolver), runtime.DefaultMaxSteps)
	host, err := ctx.Instantiate(fixture.symbol(t, "host"))
	if err != nil {
		t.Fatalf("Instantiate host: %v", err)
	}
	for i, cell := range quotedPathCells {
		for _, row := range []string{"Element", "Object"} {
			for _, form := range []string{"Property", "Column"} {
				if cell.elementOnly && row == "Object" {
					continue
				}
				t.Run(fmt.Sprintf("%s/%s/%s", cell.path, row, form), func(t *testing.T) {
					context := fixture.context()
					if row == "Object" {
						context.Runtime, context.Roots = ctx, []Root{{Label: "host", Object: host}}
					}
					result, err := Execute(fixture.program(t, fmt.Sprintf("%s%s%d", row, form, i)), context, Bindings{}, Options{})
					if cell.unknown && (row == "Element" || cell.object == nil) {
						if err == nil || !strings.Contains(err.Error(), "unknown property") {
							t.Fatalf("err = %v, want an unknown property", err)
						}
						return
					}
					if err != nil {
						t.Fatalf("execute: %v", err)
					}
					column := cell.path
					if form == "Column" {
						column = "cell"
					}
					want := cell.want
					if row == "Object" && cell.object != nil {
						want = cell.object
					}
					if got := hostCellStrings(t, result, column); !reflect.DeepEqual(got, want) {
						t.Errorf("read %q, want %q", got, want)
					}
				})
			}
		}
	}
}

// hostCellStrings are the values, as text, the row named host holds in a column.
func hostCellStrings(t *testing.T, result *RowSet, column string) []string {
	t.Helper()
	position := map[string]int{}
	for i, c := range result.Columns() {
		position[c.Name()] = i
	}
	at, ok := position[column]
	if !ok {
		t.Fatalf("no column %s in %v", column, result.Columns())
	}
	for _, row := range result.Rows() {
		if name := row.Cells()[position["name"]].Values(); len(name) != 1 {
			continue
		} else if text, _ := name[0].String(); text != "host" {
			continue
		}
		out := []string{}
		for _, value := range row.Cells()[at].Values() {
			out = append(out, valueText(t, value))
		}
		return out
	}
	t.Fatal("no row named host")
	return nil
}

const quotedSegmentRowsModel = `
private import DocumentQueries::*;
private import ScalarValues::*;
state def Machine {
	entry; then idle;
	state idle { attribute 'annotations' : String = "declared"; }
}
part def Device { exhibit state machine : Machine; }
part device : Device;
part host { part child { part grand; } }
`

// quotedSegmentRowCells are quoted paths and what each reads: of the element row host through
// a metaclass feature, and of the state row of device, whose state declares 'annotations' alone.
var quotedSegmentRowCells = []struct {
	state bool
	path  string
	want  []string
}{
	{path: `'ownedMember'.name`, want: []string{"child"}},
	{path: `'ownedMember'.'name'`, want: []string{"child"}},
	{path: `'nestedPart'.name`, want: []string{"child"}},
	{path: `'owner'.name`, want: []string{"Observatory"}},
	{path: `'child'.'ownedMember'.name`, want: []string{"grand"}},
	{state: true, path: `'annotations'`, want: []string{"declared"}},
	{state: true, path: `'name'`, want: []string{"idle"}},
	{state: true, path: `'type'`, want: []string{}},
	{state: true, path: `'isActive'`, want: []string{"true"}},
}

// A quoted name with no feature declared under it reads as the unquoted one in a property and a named
// column, and a state row reads a quoted evaluator name from the features its state declares first.
func TestQueryQuotedSegmentOnReflectiveAndStateRows(t *testing.T) {
	var model strings.Builder
	model.WriteString(quotedSegmentRowsModel)
	for i, cell := range quotedSegmentRowCells {
		source := `Named(qualifiedName = "Observatory::host")`
		if cell.state {
			source = `States(source = Objects(type = "PartUsage"))`
		}
		fmt.Fprintf(&model, "calc def Property%d :> Query { Project(source = %s, properties = (\"%s\")) }\n", i, source, cell.path)
		fmt.Fprintf(&model, "calc def Column%d :> Query { Project(source = %s, properties = (\"name\"), columns = (Column(name = \"cell\", path = \"%s\"))) }\n", i, source, cell.path)
	}
	fixture := loadExecutionFixture(t, model.String())
	ctx := runtime.NewContext(runtime.NewModel(fixture.model, fixture.resolver), runtime.DefaultMaxSteps)
	device, err := ctx.Instantiate(fixture.symbol(t, "device"))
	if err != nil {
		t.Fatalf("Instantiate device: %v", err)
	}
	if _, err := ctx.Advance(1); err != nil {
		t.Fatalf("advance: %v", err)
	}
	for i, cell := range quotedSegmentRowCells {
		for _, form := range []string{"Property", "Column"} {
			t.Run(cell.path+"/"+form, func(t *testing.T) {
				context := fixture.context()
				if cell.state {
					context.Runtime, context.Roots = ctx, []Root{{Label: "device", Object: device}}
				}
				result, err := Execute(fixture.program(t, fmt.Sprintf("%s%d", form, i)), context, Bindings{}, Options{})
				if err != nil {
					t.Fatalf("execute: %v", err)
				}
				if len(result.Rows()) != 1 {
					t.Fatalf("%d rows, want one", len(result.Rows()))
				}
				cells := result.Rows()[0].Cells()
				got := []string{}
				for _, value := range cells[len(cells)-1].Values() {
					if flag, ok := value.Boolean(); ok {
						got = append(got, fmt.Sprint(flag))
						continue
					}
					got = append(got, valueText(t, value))
				}
				if !reflect.DeepEqual(got, cell.want) {
					t.Errorf("read %q, want %q", got, cell.want)
				}
			})
		}
	}
}

// TestQueryQuotedNameFilterDefersToItsShadow filters rows on a quoted built-in name that one row
// declares as a number: the rows without it defer to that feature, as under the unquoted name.
func TestQueryQuotedNameFilterDefersToItsShadow(t *testing.T) {
	const objects = `Objects(type = "PartUsage")`
	const elements = `OwnedElements(source = Named(qualifiedName = "Observatory::host"))`
	const filter = `calc def %s :> Query {
	Project(source = WhereFeature(source = %s,
		'feature' = "%s", operator = ">", value = "1"), properties = ("name"))
}
`
	fixture := loadExecutionFixture(t, `
private import DocumentQueries::*;
private import ScalarValues::*;
metadata def Tag { attribute label : String; }
part host {
	part plain;
	part numbered { attribute 'annotations' : Integer = 5; }
	part tagged { @Tag { label = "x"; } }
}
`+fmt.Sprintf(filter, "ObjectUnquoted", objects, "annotations")+fmt.Sprintf(filter, "ObjectQuoted", objects, "'annotations'")+
		fmt.Sprintf(filter, "ElementUnquoted", elements, "annotations")+fmt.Sprintf(filter, "ElementQuoted", elements, "'annotations'"))
	ctx := runtime.NewContext(runtime.NewModel(fixture.model, fixture.resolver), runtime.DefaultMaxSteps)
	host, err := ctx.Instantiate(fixture.symbol(t, "host"))
	if err != nil {
		t.Fatalf("Instantiate host: %v", err)
	}
	for _, name := range []string{"ObjectUnquoted", "ObjectQuoted", "ElementUnquoted", "ElementQuoted"} {
		t.Run(name, func(t *testing.T) {
			context := fixture.context()
			if strings.HasPrefix(name, "Object") {
				context.Runtime, context.Roots = ctx, []Root{{Label: "host", Object: host}}
			}
			result, err := Execute(fixture.program(t, name), context, Bindings{}, Options{})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if got, want := rowTexts(t, result), []string{"name=numbered"}; !reflect.DeepEqual(got, want) {
				t.Errorf("rows %q, want %q", got, want)
			}
		})
	}
}
