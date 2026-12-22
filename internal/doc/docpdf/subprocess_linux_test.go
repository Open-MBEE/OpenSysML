//go:build linux

package docpdf

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/doc/docrender"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/processtest"
)

func TestConverterBoundsStderr(t *testing.T) {
	t.Setenv(WeasyPrintEnv, processtest.Script(t, processtest.NoisyFailure))
	_, err := Render(plainDocument(t), "weasyprint", Options{})
	var failure *Error
	if !errors.As(err, &failure) || failure.Kind != ErrorToolFailed {
		t.Fatalf("got %v, want tool failure", err)
	}
	if len(failure.Detail) > stderrLimit || !strings.HasSuffix(failure.Detail, "final diagnostic") {
		t.Fatalf("diagnostic length %d, want bounded tail ending with the final diagnostic", len(failure.Detail))
	}
	if got := tail(strings.Repeat("old\n", 10) + strings.Repeat("new\n", 7) + "last"); got != strings.Repeat("new\n", 7)+"last" {
		t.Fatalf("tail = %q, want eight final lines", got)
	}
}

func TestRenderContextStopsConverterTree(t *testing.T) {
	path := processtest.Script(t, processtest.Hanging)
	t.Setenv(WeasyPrintEnv, path)
	doc := plainDocument(t)
	processtest.CheckCancellation(t, path, func(ctx context.Context) error {
		_, err := RenderContext(ctx, doc, "weasyprint", Options{})
		return err
	})
}

func TestDrawSVGContextStopsGraphvizTree(t *testing.T) {
	path := processtest.Script(t, processtest.Hanging)
	t.Setenv(DotEnv, path)
	processtest.CheckCancellation(t, path, func(ctx context.Context) error {
		_, err := DrawSVGContext(ctx, []docrender.Diagram{{Form: view.FormDot, Source: "digraph {}"}})
		return err
	})
}

func TestPlantUMLRejectsOversizedSVG(t *testing.T) {
	path := processtest.Script(t, "head -c 33554433 /dev/zero\n")
	dir := t.TempDir()
	source := "diagram"
	err := (&plantumlRasterizer{java: path}).draw(context.Background(), dir, &source, "out.svg")
	var failure *Error
	if !errors.As(err, &failure) || !strings.Contains(failure.Detail, "SVG output exceeds") {
		t.Fatalf("got %v, want output overflow", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "out.svg")); !os.IsNotExist(err) {
		t.Fatalf("overflow wrote a diagram: stat returned %v", err)
	}
}
