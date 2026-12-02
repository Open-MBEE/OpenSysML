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
	// last position, after `.`
	{path: `child.'type'`, want: []string{"child-type"}},
	{path: `child.type`, want: []string{"child-type"}, object: []string{"Observatory::host::child"}},
	{path: `child.'name'`, want: []string{"child-name"}},
	{path: `child.'@annotations'`, want: []string{"child-annotations"}},
	{path: `child.@annotations`, want: []string{"Observatory::Tag::label=x"}},
	{path: `plain.'type'`, unknown: true},
	{path: `plain.'@annotations'`, unknown: true},
	// middle position
	{path: `outer.'@annotations'.x`, want: []string{"through-annotations"}},
	{path: `outer.'@annotations'.@annotations`, want: []string{"Observatory::Tag::label=inner"}},
	{path: `outer.'type'.x`, want: []string{"through-type"}},
	{path: `outer.'type'.'name'`, unknown: true},
	// escaped quotes and a dot inside a quoted name
	{path: `'it\'s'.'type'`, want: []string{"escaped"}},
	{path: `'it\'s'.'a.b'.v`, want: []string{"deep"}},
	// after `::`
	{path: `Observatory::'M.k'::'type'`, want: []string{"meta"}, elementOnly: true},
}

// A quoted segment keeps its quoting in every position of a path, so a name the evaluator answers
// itself reads the declared feature; a property and a named column agree on element and object rows.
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
					if cell.unknown {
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

// hostCellStrings are the strings the row named host holds in a column.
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
			text, ok := value.String()
			if !ok {
				t.Fatalf("%s cell = %+v, want strings", column, value)
			}
			out = append(out, text)
		}
		return out
	}
	t.Fatal("no row named host")
	return nil
}

const quotedSegmentRowsFixture = `
private import DocumentQueries::*;
private import ScalarValues::*;
state def Machine {
	entry; then idle;
	state idle { attribute 'annotations' : String = "declared"; }
}
part def Device { exhibit state machine : Machine; }
part device : Device;
part host { part child; }
calc def Reflective :> Query {
	Project(source = Named(qualifiedName = "Observatory::host"),
		properties = ("ownedMember.name", "'ownedMember'.name"),
		columns = (Column(name = "quoted", path = "'ownedMember'.name")))
}
calc def StateFeature :> Query {
	in root : Element;
	Project(source = States(source = root), properties = ("name", "'annotations'"),
		columns = (Column(name = "quoted", path = "'annotations'")))
}
`

// A quoted name the evaluator does not answer reads as the unquoted one in a named column too, and
// a state row reads a quoted evaluator name from the features its state declares.
func TestQueryQuotedSegmentOnReflectiveAndStateRows(t *testing.T) {
	fixture := loadExecutionFixture(t, quotedSegmentRowsFixture)
	reflective, err := Execute(fixture.program(t, "Reflective"), fixture.context(), Bindings{}, Options{})
	if err != nil {
		t.Fatalf("execute Reflective: %v", err)
	}
	want := cellStrings(t, reflective, "ownedMember.name")
	if !reflect.DeepEqual(want, [][]string{{"child"}}) {
		t.Fatalf("ownedMember.name = %q", want)
	}
	for _, column := range []string{"'ownedMember'.name", "quoted"} {
		if got := cellStrings(t, reflective, column); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}

	ctx := runtime.NewContext(runtime.NewModel(fixture.model, fixture.resolver), runtime.DefaultMaxSteps)
	device, err := ctx.Instantiate(fixture.symbol(t, "device"))
	if err != nil {
		t.Fatalf("Instantiate device: %v", err)
	}
	if _, err := ctx.Advance(1); err != nil {
		t.Fatalf("advance: %v", err)
	}
	states, err := Execute(fixture.program(t, "StateFeature"), Context{
		Index: fixture.index, Resolver: fixture.resolver, Model: fixture.model, Runtime: ctx,
		Roots: []Root{{Label: "device", Object: device}},
	}, Bindings{"root": {ObjectValue(device, "device")}}, Options{})
	if err != nil {
		t.Fatalf("execute StateFeature: %v", err)
	}
	if got := cellStrings(t, states, "name"); !reflect.DeepEqual(got, [][]string{{"idle"}}) {
		t.Fatalf("state rows = %q, want idle", got)
	}
	for _, column := range []string{"'annotations'", "quoted"} {
		if got := cellStrings(t, states, column); !reflect.DeepEqual(got, [][]string{{"declared"}}) {
			t.Errorf("%s = %q, want the declared feature", column, got)
		}
	}
}
