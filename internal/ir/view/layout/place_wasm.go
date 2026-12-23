//go:build wasm

package layout

import "context"

func Snapshot(ctx context.Context, path, source string, positioned, routed bool) ([]byte, error) {
	return nil, ErrUnavailable
}

// Place reports that no host of this build starts Graphviz.
func Place(path string, g Graph) (map[string]Box, error) { return nil, ErrUnavailable }

// PlaceContext reports that no host of this build starts Graphviz.
func PlaceContext(ctx context.Context, path string, g Graph) (map[string]Box, error) {
	return nil, ErrUnavailable
}
