package parser

import (
	"strings"
	"testing"
)

// Assignments whose bodies open with a parameter and nest one in another are each read once:
// forty levels parse at once, where reading every level twice would not finish.
func TestNestedAssignmentBodiesParseOnce(t *testing.T) {
	const depth = 40
	src := "package R { action def A { attribute x : ScalarValues::Integer; " +
		strings.Repeat("assign x := x { in p; action a { ", depth) + "action z;" +
		strings.Repeat(" } }", depth) + " } }"
	p := newParser(src)
	p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("got diagnostics %v, want none", p.Diagnostics)
	}
}

// A body ending in documentation is the assignment's own: `doc` is not the result of a body the
// value's last name is invoked with.
func TestAssignmentBodyEndingInDocumentation(t *testing.T) {
	p := newParser("package R { action def A { attribute x; attribute y; assign y := x { in p; doc /* note */ } } }")
	p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("got diagnostics %v, want none", p.Diagnostics)
	}
}
