//go:build !wasm

package layout

import (
	"bytes"
	"os/exec"
	"strings"
)

// Place lays g out with the dot at path and returns a box for every node,
// containers included, in pixels from the drawing's top-left corner.
func Place(path string, g Graph) (map[string]Box, error) {
	source := g.dot()
	cmd := exec.Command(path, "-Tjson0")
	cmd.Stdin = strings.NewReader(source)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, &Error{Path: path, Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	boxes, err := parse(stdout.Bytes(), g.containers())
	if err != nil {
		return nil, &Error{Path: path, Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	return boxes, nil
}
