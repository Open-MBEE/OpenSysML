package parser

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Assignment bodies that open with a parameter and nest, through a plain action or a named
// assignment, are each read once: reading each twice doubles the work per level and misses the bound.
func TestNestedAssignmentBodiesParseOnce(t *testing.T) {
	const bound = 10 * time.Second
	shapes := map[string]func(depth int) string{
		"plain action": func(depth int) string {
			return strings.Repeat("assign x := x { in p; action a { ", depth) + "action z;" + strings.Repeat(" } }", depth)
		},
		"named assignment": func(depth int) string {
			return strings.Repeat("assign y := x { in p; action n ", depth) + "assign y := x { in p; }" + strings.Repeat(" }", depth)
		},
	}
	for name, nested := range shapes {
		for _, depth := range []int{16, 20, 40} {
			t.Run(fmt.Sprintf("%s, depth %d", name, depth), func(t *testing.T) {
				p := newParser("package R { action def A { attribute x : ScalarValues::Integer; " +
					"attribute y : ScalarValues::Integer; " + nested(depth) + " } }")
				done := make(chan struct{})
				go func() {
					defer close(done)
					p.ParseFile()
				}()
				select {
				case <-done:
				case <-time.After(bound):
					t.Fatalf("parsing %d nested bodies took over %v", depth, bound)
				}
				if len(p.Diagnostics) != 0 {
					t.Fatalf("got diagnostics %v, want none", p.Diagnostics)
				}
			})
		}
	}
}
