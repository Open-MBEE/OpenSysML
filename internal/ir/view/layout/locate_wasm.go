//go:build wasm

package layout

import "context"

// Locate reports that no host of this build starts Graphviz.
func Locate() (string, error) { return "", ErrUnavailable }

// Version reports that no host of this build runs Graphviz.
func Version(path string) (string, error) { return "", ErrUnavailable }

// VersionContext reports that no host of this build runs Graphviz.
func VersionContext(ctx context.Context, path string) (string, error) { return "", ErrUnavailable }
