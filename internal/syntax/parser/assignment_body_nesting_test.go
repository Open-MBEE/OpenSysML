package parser

import (
	"strings"
	"testing"
)

// Assignment bodies that open with a parameter and nest, through a plain action or a named
// assignment, are each read once: forty levels parse, where reading each twice would not finish.
func TestNestedAssignmentBodiesParseOnce(t *testing.T) {
	const depth = 40
	for name, nested := range map[string]string{
		"plain action": strings.Repeat("assign x := x { in p; action a { ", depth) + "action z;" + strings.Repeat(" } }", depth),
		"named assignment": strings.Repeat("assign y := x { in p; action n ", depth) + "assign y := x { in p; }" +
			strings.Repeat(" }", depth),
	} {
		t.Run(name, func(t *testing.T) {
			p := newParser("package R { action def A { attribute x : ScalarValues::Integer; " +
				"attribute y : ScalarValues::Integer; " + nested + " } }")
			p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("got diagnostics %v, want none", p.Diagnostics)
			}
		})
	}
}
