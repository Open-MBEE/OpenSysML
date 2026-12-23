package view

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/processtest"
)

func TestDOTSwimlanePlacementTimeoutKeepsDiagnosticsInComments(t *testing.T) {
	dot := installedDot(t)
	r := render(t, "action-swimlanes.sysml", "LaneShapes::assembleView")
	t.Setenv("TEST_GRAPHVIZ_DOT", dot)
	t.Setenv(layout.EnvVar, processtest.Script(t, `if [ "$*" != "-Tjson0" ]; then
	exec "$TEST_GRAPHVIZ_DOT" "$@"
fi
printf '%s\n' 'placement diagnostic' 'placement diagnostic continuation' >&2
exec sleep 30
`))
	defer func(d time.Duration) { layeredTimeout = d }(layeredTimeout)
	layeredTimeout = time.Second
	for _, style := range []DrawingStyle{"", StylePilot, StyleBlueprint, StyleEditorial} {
		name := string(style)
		if name == "" {
			name = "default"
		}
		t.Run(name, func(t *testing.T) {
			opts := Options{Style: style, Lines: LinesOrtho, Direction: DirectionLeftRight, Ports: PortsFull}
			source, err := r.dotContext(t.Context(), opts)
			if err != nil {
				t.Fatalf("placement timeout aborted export: %v", err)
			}
			cmd := exec.CommandContext(t.Context(), dot, "-Tsvg")
			cmd.Stdin = strings.NewReader(source)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("Graphviz rejected the fallback DOT: %v\n%s", err, output)
			}
			for _, want := range []string{"laid out on a grid", context.DeadlineExceeded.Error(),
				"placement diagnostic\n// not represented: placement diagnostic continuation\n"} {
				if !strings.Contains(source, want) {
					t.Errorf("expected fallback notice to contain %q", want)
				}
			}
		})
	}
}

func TestDOTSwimlaneSnapshotTimeoutFallsBack(t *testing.T) {
	dot := installedDot(t)
	r := render(t, "action-swimlanes.sysml", "LaneShapes::assembleView")
	for _, style := range []DrawingStyle{"", StyleBlueprint, StyleEditorial} {
		name := string(style)
		if name == "" {
			name = "default"
		}
		t.Run(name, func(t *testing.T) {
			wrapper := slowSwimlaneSnapshot(t, dot)
			opts := Options{Style: style, Lines: LinesOrtho, Direction: DirectionLeftRight, Ports: PortsFull}
			t.Setenv(layout.EnvVar, "no-such-dot")
			want, err := r.dotContext(t.Context(), opts)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(layout.EnvVar, wrapper)
			got, err := r.dotContext(t.Context(), opts)
			if err != nil {
				t.Fatalf("snapshot timeout aborted export: %v", err)
			}
			if _, err := os.Stat(wrapper + ".pid"); err != nil {
				t.Fatalf("positioned snapshot was not invoked: %v", err)
			}
			if !strings.Contains(got, "laid out on a grid") || !strings.Contains(got, context.DeadlineExceeded.Error()) {
				t.Fatalf("missing grid fallback notice: %s", got)
			}
			_, gotGraph, gotOK := strings.Cut(got, "\ndigraph ")
			_, wantGraph, wantOK := strings.Cut(want, "\ndigraph ")
			if !gotOK || !wantOK || gotGraph != wantGraph {
				t.Fatal("snapshot fallback did not render the same graph as grid placement")
			}
			cmd := exec.CommandContext(t.Context(), dot, "-Tsvg")
			cmd.Stdin = strings.NewReader(got)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("Graphviz rejected the fallback DOT: %v\n%s", err, output)
			}
			if !strings.Contains(got, "// not represented: snapshot diagnostic continuation") {
				t.Fatal("snapshot diagnostic continuation was not preserved as a comment")
			}
		})
	}
}

func TestDOTSwimlaneSnapshotHonorsCallerCancellation(t *testing.T) {
	wrapper := slowSwimlaneSnapshot(t, installedDot(t))
	r := render(t, "action-swimlanes.sysml", "LaneShapes::assembleView")
	t.Setenv(layout.EnvVar, wrapper)
	opts := Options{Lines: LinesOrtho, Direction: DirectionLeftRight, Ports: PortsFull}
	processtest.CheckCancellation(t, wrapper, func(ctx context.Context) error {
		dot, err := r.dotContext(ctx, opts)
		if dot != "" {
			t.Error("caller cancellation returned DOT")
		}
		return err
	})
}

func slowSwimlaneSnapshot(t *testing.T, dot string) string {
	t.Helper()
	t.Setenv("TEST_GRAPHVIZ_DOT", dot)
	return processtest.Script(t, `if [ "$*" != "-Tjson0 -Kneato -n2" ]; then
	exec "$TEST_GRAPHVIZ_DOT" "$@"
fi
printf '%s\n' 'snapshot diagnostic' 'snapshot diagnostic continuation' >&2
`+processtest.Hanging)
}
