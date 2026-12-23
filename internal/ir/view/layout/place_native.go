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
	answer, diagnostics, err := runDOT(ctx, path, g.dot(), nil)
	if err != nil {
		return nil, err
	}
	boxes, err := parse(answer, g.containers(), g.leaves())
	if err != nil {
		return nil, &Error{Path: path, Err: err, Stderr: diagnostics}
	}
	return boxes, nil
}

func runDOT(ctx context.Context, path, source string, flags []string) ([]byte, string, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.Command(path, append([]string{"-Tjson0"}, flags...)...) // #nosec G204 -- flags are fixed Graphviz options; DOT is passed on stdin.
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
		return nil, "", &Error{Path: path, Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	return stdout.Bytes(), strings.TrimSpace(stderr.String()), nil
}

// Snapshot resolves the geometry of DOT with the requested engine and flags.
func Snapshot(ctx context.Context, path, source string, positioned, routed bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	var flags []string
	switch {
	case positioned && routed:
		flags = []string{"-Kneato", "-n2"}
	case positioned:
		flags = []string{"-Kneato", "-n"}
	}
	answer, _, err := runDOT(ctx, path, source, flags)
	return answer, err
}
