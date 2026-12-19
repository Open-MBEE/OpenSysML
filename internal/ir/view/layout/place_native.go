//go:build !wasm

package layout

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
)

// Place lays g out with the dot at path and returns a box for every node,
// containers included, in pixels from the drawing's top-left corner.
func Place(path string, g Graph) (map[string]Box, error) {
	return PlaceContext(context.Background(), path, g)
}

// PlaceContext is Place for a caller that gives up: dot is killed when ctx ends.
func PlaceContext(ctx context.Context, path string, g Graph) (map[string]Box, error) {
	source := g.dot()
	cmd := exec.CommandContext(ctx, path, "-Tjson0")
	cmd.Stdin = strings.NewReader(source)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, &Error{Path: path, Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	boxes, err := parse(stdout.Bytes(), g.containers(), g.leaves())
	if err != nil {
		return nil, &Error{Path: path, Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	return boxes, nil
}
