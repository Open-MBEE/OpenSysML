package runtime

import (
	"context"
	"errors"
	"testing"
)

// A path search under a done context ends with the context's error, and one
// under a live context answers as a search with no context does.
func TestPathsToStopsWithItsContext(t *testing.T) {
	ctx, idx := contextForSource(t, reachModel)
	root, err := ctx.Instantiate(lookupOne(t, idx, "Fuel::vehicle"))
	if err != nil {
		t.Fatal(err)
	}
	var port *Instance
	for _, r := range ctx.Traverse(root, TraversalBounds{}).Reaches {
		if r.Path() == "fuelLine.supplier" {
			port = r.Object
		}
	}
	done, cancel := context.WithCancel(context.Background())
	cancel()
	for _, bounds := range []PathBounds{{}, {Depth: 2}} {
		if got := ctx.PathsTo(done, root, port, bounds); !errors.Is(got.Err, context.Canceled) || len(got.Steps) != 0 {
			t.Errorf("depth %d under a done context: %d paths, error %v", bounds.Depth, len(got.Steps), got.Err)
		}
	}
	live, release := context.WithCancel(context.Background())
	defer release()
	want := ctx.PathsTo(context.Background(), root, port, PathBounds{})
	got := ctx.PathsTo(live, root, port, PathBounds{})
	if got.Err != nil || len(got.Steps) != len(want.Steps) || got.Truncated != want.Truncated {
		t.Errorf("under a live context: %d paths, truncated %v, error %v; want %d, %v", len(got.Steps), got.Truncated, got.Err, len(want.Steps), want.Truncated)
	}
}
