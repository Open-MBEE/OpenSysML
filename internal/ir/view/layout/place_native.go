//go:build !wasm

package layout

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/ir/subprocess"
)

const (
	defaultTimeout    = 15 * time.Second
	layoutOutputLimit = 32 << 20
	diagnosticLimit   = 16 << 10
)

// Place lays g out with the dot at path and returns a box for every node,
// containers included, in pixels from the drawing's top-left corner.
func Place(path string, g Graph) (map[string]Box, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultTimeout)
	defer cancel()
	return PlaceContext(ctx, path, g)
}

// PlaceContext is Place for a caller that gives up: dot is killed when ctx ends.
func PlaceContext(ctx context.Context, path string, g Graph) (map[string]Box, error) {
	source := g.dot()
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.Command(path, "-Tjson0")
	cmd.Stdin = strings.NewReader(source)
	stdout := subprocess.NewBoundedBuffer(layoutOutputLimit, cancel)
	stderr := subprocess.NewTail(diagnosticLimit)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := subprocess.Run(runCtx, cmd)
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if stdout.Over() {
		err = fmt.Errorf("layout output exceeds %d bytes", layoutOutputLimit)
	}
	if err != nil {
		return nil, &Error{Path: path, Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	boxes, err := parse(stdout.Bytes(), g.containers(), g.leaves())
	if err != nil {
		return nil, &Error{Path: path, Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	return boxes, nil
}
