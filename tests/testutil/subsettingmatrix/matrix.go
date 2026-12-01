// Package subsettingmatrix holds the models every surface reads to check what a subsetted feature and its
// subsetters hold: one table, read by the runtime, the REPL and the gRPC service in every read order.
package subsettingmatrix

import (
	"fmt"
	"slices"
	"strings"
)

// Case is one model body with the values its features hold in any read order.
type Case struct {
	Name string
	// Body is declared inside `part def Box` of Model.
	Body string
	// Nodes are the paths, relative to the Box, of plain parts: each holds one object of its own.
	Nodes []string
	// Want maps each feature under test, by its path, to the elements it holds: a path names the object that
	// node or single-valued feature holds, anything else is the element as written.
	Want map[string][]string
	// Unknown are the features under test the model gives no known value: the prompt, which reads the model
	// alone, prints each undetermined, where an object holds a value made for it.
	Unknown []string
	// Write, when set, assigns the object of path From to path To, before any read and after each first read.
	Write *Write
}

// Write is an assignment of the object one path holds to another path.
type Write struct{ To, From string }

// Model is the source declaring a Box with body, and the usage `test::b` of it.
func Model(body string) string {
	return "package test { private import ScalarValues::*; part def Node; part def A; part def B; part def Box { " + body + " } part b : Box; }"
}

// Known is c without the features the model gives no known value.
func (c Case) Known() Case {
	known := c
	known.Want = map[string][]string{}
	for path, want := range c.Want {
		if !slices.Contains(c.Unknown, path) {
			known.Want[path] = want
		}
	}
	return known
}

// Paths lists the paths of c in a fixed order: the features under test, then the nodes.
func (c Case) Paths() []string { return append(c.features(), c.Nodes...) }

func (c Case) features() []string {
	paths := make([]string, 0, len(c.Want))
	for path := range c.Want {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return paths
}

// Orders lists the orders the paths of c are read in: every order of the features under test, with the
// nodes read after them and read before them.
func (c Case) Orders() [][]string {
	var orders [][]string
	for _, order := range permutations(c.features()) {
		orders = append(orders, append(slices.Clone(order), c.Nodes...))
		if len(c.Nodes) != 0 {
			orders = append(orders, append(slices.Clone(c.Nodes), order...))
		}
	}
	return orders
}

func permutations(names []string) [][]string {
	if len(names) <= 1 {
		return [][]string{slices.Clone(names)}
	}
	var orders [][]string
	for i, first := range names {
		for _, rest := range permutations(slices.Delete(slices.Clone(names), i, i+1)) {
			orders = append(orders, append([]string{first}, rest...))
		}
	}
	return orders
}

// Mismatch describes where held, the elements a surface read at each path of c, differs from what c wants;
// it is empty when nothing differs.
func (c Case) Mismatch(held map[string][]string) string {
	var diffs []string
	for _, node := range c.Nodes {
		if len(held[node]) != 1 {
			diffs = append(diffs, fmt.Sprintf("%s holds %v, want one object", node, held[node]))
		}
	}
	for _, path := range c.features() {
		want := make([]string, 0, len(c.Want[path]))
		for _, element := range c.Want[path] {
			if of, named := c.Want[element]; slices.Contains(c.Nodes, element) || (named && len(of) == 1) {
				if len(held[element]) != 1 {
					diffs = append(diffs, fmt.Sprintf("%s holds %v, want one object", element, held[element]))
					continue
				}
				element = held[element][0]
			}
			want = append(want, element)
		}
		if !slices.Equal(held[path], want) {
			diffs = append(diffs, fmt.Sprintf("%s holds %v, want %v", path, held[path], want))
		}
	}
	return strings.Join(diffs, "; ")
}

// ReadsBeforeWrite lists how many paths of an order are read before the write of c: none and one, or only
// none for a case writing nothing.
func (c Case) ReadsBeforeWrite() []int {
	if c.Write == nil {
		return []int{0}
	}
	return []int{0, 1}
}
