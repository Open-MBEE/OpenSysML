//go:build linux

package layout

import (
	"context"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/processtest"
)

func TestGraphvizBoundsOutputAndStopsTree(t *testing.T) {
	for name, run := range map[string]func(context.Context, string) error{
		"place": func(ctx context.Context, path string) error {
			_, err := PlaceContext(ctx, path, Graph{})
			return err
		},
		"version": func(ctx context.Context, path string) error {
			_, err := VersionContext(ctx, path)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := run(t.Context(), processtest.Script(t, processtest.NoisyFailure))
			if err == nil || len(err.Error()) > diagnosticLimit+512 || !strings.HasSuffix(err.Error(), "final diagnostic") {
				t.Fatal("expected a bounded failure containing the final diagnostic")
			}
			err = run(t.Context(), processtest.Script(t, "head -c 33554433 /dev/zero\n"))
			if err == nil || !strings.Contains(err.Error(), "output exceeds") {
				t.Fatalf("got %v, want output overflow", err)
			}
			path := processtest.Script(t, processtest.Hanging)
			processtest.CheckCancellation(t, path, func(ctx context.Context) error { return run(ctx, path) })
		})
	}
}
