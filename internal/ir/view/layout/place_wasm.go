//go:build wasm

package layout

// Place reports that no host of this build starts Graphviz.
func Place(path string, g Graph) (map[string]Box, error) { return nil, ErrUnavailable }
