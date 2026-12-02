package queryexec

import (
	"reflect"
	"testing"
)

const annotationsMemberPathFixture = `
private import DocumentQueries::*;
private import ScalarValues::*;
metadata def Tag { attribute label : String; }
part host {
	part child { @Tag { label = "x"; } }
}
calc def ThroughMember :> Query {
	in root : Element;
	Project(source = Named(qualifiedName = "Observatory::host"),
		properties = ("name", "child.name", "child.annotations", "child.@annotations"))
}
calc def Direct :> Query {
	in root : Element;
	Project(source = Named(qualifiedName = "Observatory::host::child"),
		properties = ("name", "@annotations", "annotations"))
}
`

// annotations read through a declared member path report what the member's own row reports, in both spellings.
func TestQueryReadsAnnotationsThroughAMemberPath(t *testing.T) {
	fixture := loadExecutionFixture(t, annotationsMemberPathFixture)
	run := func(name string) *RowSet {
		t.Helper()
		result, err := Execute(fixture.program(t, name), fixture.context(), Bindings{
			"root": {ElementValue(fixture.symbol(t, "host"))},
		}, Options{})
		if err != nil {
			t.Fatalf("execute %s: %v", name, err)
		}
		return result
	}
	want := [][]string{{"Observatory::Tag::label=x"}}
	direct := run("Direct")
	through := run("ThroughMember")
	for _, cell := range []struct {
		result *RowSet
		column string
	}{
		{direct, "annotations"}, {direct, "@annotations"},
		{through, "child.annotations"}, {through, "child.@annotations"},
	} {
		if got := cellStrings(t, cell.result, cell.column); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %q, want %q", cell.column, got, want)
		}
	}
	if got := cellStrings(t, through, "child.name"); !reflect.DeepEqual(got, [][]string{{"child"}}) {
		t.Errorf("child.name = %q", got)
	}
}

const annotationsMemberPathEdgesFixture = `
private import DocumentQueries::*;
private import ScalarValues::*;
metadata def Tag { attribute label : String; }
part def Host {
	part child { @Tag { label = "inherited"; } }
}
part host : Host {
	part bare;
	part shadowed {
		attribute annotations : String = "feature";
		@Tag { label = "built-in"; }
	}
	part 'dotted.name' { @Tag { label = "quoted"; } }
	part outer { part inner { @Tag { label = "nested"; } } }
}
calc def Edges :> Query {
	in root : Element;
	Project(source = Named(qualifiedName = "Observatory::host"), properties = (
		"child.annotations", "bare.annotations", "bare.@annotations", "bare.isActive",
		"shadowed.annotations", "shadowed.@annotations",
		"'dotted.name'.@annotations", "outer.inner.@annotations"))
}
calc def Filter :> Query {
	in root : Element;
	WhereFeature(source = Named(qualifiedName = "Observatory::host"),
		'feature' = "outer.inner.@annotations", operator = "=", value = "Observatory::Tag::label=nested")
}
calc def Unknown :> Query {
	in root : Element;
	Project(source = Named(qualifiedName = "Observatory::host"), properties = ("absent.@annotations"))
}
`

// The built-in at the end of a member path reads the member reached: inherited, unannotated,
// shadowed by a feature of the bare name, quoted and nested; a member the row lacks stays an error.
func TestQueryMemberPathAnnotationsEdges(t *testing.T) {
	fixture := loadExecutionFixture(t, annotationsMemberPathEdgesFixture)
	bindings := Bindings{"root": {ElementValue(fixture.symbol(t, "host"))}}
	result, err := Execute(fixture.program(t, "Edges"), fixture.context(), bindings, Options{})
	if err != nil {
		t.Fatalf("execute Edges: %v", err)
	}
	for column, want := range map[string][]string{
		"child.annotations":          {"Observatory::Tag::label=inherited"},
		"bare.annotations":           {},
		"bare.@annotations":          {},
		"bare.isActive":              {},
		"shadowed.annotations":       {"feature"},
		"shadowed.@annotations":      {"Observatory::Tag::label=built-in"},
		"'dotted.name'.@annotations": {"Observatory::Tag::label=quoted"},
		"outer.inner.@annotations":   {"Observatory::Tag::label=nested"},
	} {
		if got := cellStrings(t, result, column); !reflect.DeepEqual(got, [][]string{want}) {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}
	filtered, err := Execute(fixture.program(t, "Filter"), fixture.context(), bindings, Options{})
	if err != nil {
		t.Fatalf("execute Filter: %v", err)
	}
	if got := len(filtered.Rows()); got != 1 {
		t.Errorf("filter kept %d rows, want 1", got)
	}
	if _, err := Execute(fixture.program(t, "Unknown"), fixture.context(), bindings, Options{}); err == nil {
		t.Error("absent.@annotations read without error")
	}
}
