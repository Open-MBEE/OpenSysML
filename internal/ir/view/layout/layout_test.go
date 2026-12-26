package layout

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The positions-only graph: a leaf a fixed box in inches, a container a
// cluster whose label reserves its header and whose anchor point an edge
// may end at, no routing, the gaps as nodesep and ranksep.
func TestGraphDOT(t *testing.T) {
	g := Graph{Direction: "LR", Gap: 72, Pad: 16,
		Nodes: []Node{
			{ID: "site", Width: 100, Height: 42, Children: []Node{{ID: "s", Width: 54, Height: 37}, {ID: "a", Width: 54, Height: 37}}},
			{ID: "lone", Width: 20, Height: 20},
		},
		Edges: []Edge{{From: "s", To: "a"}, {From: "site", To: "lone"}, {From: "s", To: "nowhere"}},
	}
	want := `digraph layout {
  graph [splines=none, nodesep=1, ranksep=1, rankdir=LR];
  node [shape=box, fixedsize=true, label=""];
  subgraph "cluster_site" {
    label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="0"><tr><td fixedsize="true" width="100" height="42"></td></tr></table>>;
    margin=16;
    "site" [shape=point, style=invis, width=0, height=0];
    "s" [width=0.75, height=0.5138888888888888];
    "a" [width=0.75, height=0.5138888888888888];
  }
  "lone" [width=0.2777777777777778, height=0.2777777777777778];
  "s" -> "a";
  "site" -> "lone";
}
`
	if got := g.dot(); got != want {
		t.Errorf("dot():\n%s\nwant:\n%s", got, want)
	}
	g.RankGap = 108
	if got, apart := g.dot(), "nodesep=1, ranksep=1.5,"; !strings.Contains(got, apart) {
		t.Errorf("dot() with a rank gap:\n%s\nwant %s", got, apart)
	}
}

// A container with a sibling stands in an unseen cluster whose margin is half its Room, and the
// ranks stand a Room further apart for it; a container alone among its siblings has none.
func TestGraphDOTKeepsRoomRoundAContainerWithSiblings(t *testing.T) {
	g := Graph{Gap: 72, Pad: 16, Room: 48,
		Nodes: []Node{{ID: "all", Width: 100, Height: 42, Children: []Node{
			{ID: "site", Width: 100, Height: 42, Children: []Node{{ID: "s", Width: 72, Height: 36}}},
			{ID: "lone", Width: 72, Height: 36},
		}}},
	}
	want := `digraph layout {
  graph [splines=none, nodesep=1, ranksep=1.6666666666666667];
  node [shape=box, fixedsize=true, label=""];
  subgraph "cluster_all" {
    label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="0"><tr><td fixedsize="true" width="100" height="42"></td></tr></table>>;
    margin=16;
    subgraph "clusterroom_site" {
      label="";
      margin=24;
      subgraph "cluster_site" {
        label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="0"><tr><td fixedsize="true" width="100" height="42"></td></tr></table>>;
        margin=16;
        "s" [width=1, height=0.5];
      }
    }
    "lone" [width=1, height=0.5];
  }
}
`
	if got := g.dot(); got != want {
		t.Errorf("dot():\n%s\nwant:\n%s", got, want)
	}
}

// A leaf keeping room Beside it is laid out wider by it on each side, whichever way the ranks run, and read
// back at its own size; a container keeps the room as the margin of its unseen cluster.
func TestGraphKeepsRoomBesideANode(t *testing.T) {
	g := Graph{Gap: 72, Pad: 16, Room: 48,
		Nodes: []Node{
			{ID: "leaf", Width: 72, Height: 36, Beside: 36},
			{ID: "site", Width: 100, Height: 42, Beside: 60, Children: []Node{{ID: "s", Width: 72, Height: 36}}},
		},
	}
	for direction, want := range map[string][]string{
		"":   {`"leaf" [width=2, height=0.5];`, "margin=60;", "ranksep=2.6666666666666665"},
		"BT": {`"leaf" [width=2, height=0.5];`},
		"LR": {`"leaf" [width=2, height=0.5];`},
		"RL": {`"leaf" [width=2, height=0.5];`},
	} {
		g.Direction = direction
		got := g.dot()
		for _, line := range want {
			if !strings.Contains(got, line) {
				t.Errorf("dot() running %q:\n%s\nwant %s", direction, got, line)
			}
		}
	}
	g.Direction = "TB"
	answer := `{"bb": "0,0,400,100", "objects": [{"name": "leaf", "pos": "100,50", "width": "2", "height": "0.5"}]}`
	boxes, err := parse([]byte(answer), g.containers(), g.leaves())
	if err != nil {
		t.Fatal(err)
	}
	if want := (Box{X: 64, Y: 32, Width: 72, Height: 36}); boxes["leaf"] != want {
		t.Errorf("parse()[leaf] = %v, want %v", boxes["leaf"], want)
	}
}

// dot's answer is read back as whole pixels from the top-left corner: a node's centre and inches become a box, a
// cluster's bb its container's box; the anchor point inside a cluster and the room round one are no boxes.
func TestParse(t *testing.T) {
	answer := `{"name": "layout", "bb": "0,0,210,244.55", "objects": [
	  {"name": "clusterroom_site", "bb": "0,0,210,244.55"},
	  {"name": "cluster_site", "bb": "8,8,202,236.55"},
	  {"name": "site", "pos": "24,132", "width": "0.01", "height": "0.01"},
	  {"name": "s", "pos": "114,132", "width": "2", "height": "0.8"},
	  {"name": "a", "pos": "114,45.6", "width": "1", "height": "0.59999"}
	]}`
	got, err := parse([]byte(answer), map[string]bool{"site": true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Box{
		"site": {X: 8, Y: 8, Width: 194, Height: 229},
		"s":    {X: 42, Y: 84, Width: 144, Height: 58},
		"a":    {X: 78, Y: 178, Width: 72, Height: 43},
	}
	if len(got) != len(want) {
		t.Fatalf("parse() = %v, want %v", got, want)
	}
	for id, box := range want {
		if got[id] != box {
			t.Errorf("parse()[%s] = %v, want %v", id, got[id], box)
		}
	}
	for _, bad := range []string{`not json`, `{"bb": "0,0,1"}`, `{"bb": "0,0,1,1", "objects": [{"name": "x", "pos": "1"}]}`, `{"bb": "0,0,1,1", "objects": [{"name": "cluster_x", "bb": "a,b,c,d"}]}`} {
		if _, err := parse([]byte(bad), nil, nil); err == nil {
			t.Errorf("parse(%s) found no fault", bad)
		}
	}
}

// Locate finds the dot OPENSYSML_DOT names ahead of PATH, and names what it
// looked for when there is none to find.
func TestLocate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake dot is a shell script")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "dot")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho 'dot - graphviz version 16.1.0 (20260904.0139)' >&2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvVar, fake)
	path, err := Locate()
	if err != nil || path != fake {
		t.Fatalf("Locate() = %q, %v; want the override %s", path, err, fake)
	}
	version, err := Version(t.Context(), path)
	if err != nil || version != "16.1.0" {
		t.Errorf("Version() = %q, %v; want 16.1.0", version, err)
	}

	t.Setenv(EnvVar, filepath.Join(dir, "missing"))
	_, err = Locate()
	var notFound *NotFoundError
	if !errors.As(err, &notFound) || !strings.Contains(err.Error(), "no Graphviz dot at OPENSYSML_DOT="+filepath.Join(dir, "missing")) {
		t.Errorf("Locate() with a missing override: %v", err)
	}

	t.Setenv(EnvVar, "")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/nonexistent")
	if path, err := Locate(); err != nil || path != fake {
		t.Errorf("Locate() from PATH = %q, %v; want %s", path, err, fake)
	}
	t.Setenv("PATH", "/nonexistent")
	_, err = Locate()
	if !errors.As(err, &notFound) || err.Error() != "no Graphviz dot on PATH; install Graphviz or set OPENSYSML_DOT" {
		t.Errorf("Locate() with no dot: %v", err)
	}

	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho 'something else'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Version(t.Context(), fake); err == nil || !strings.Contains(err.Error(), "not a graphviz version") {
		t.Errorf("Version() of a stranger: %v", err)
	}
}

// A dot that fails is reported with what it said.
func TestPlaceFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake dot is a shell script")
	}
	fake := filepath.Join(t.TempDir(), "dot")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho 'Error: broken' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Place(t.Context(), fake, Graph{Nodes: []Node{{ID: "a", Width: 10, Height: 10}}})
	var failed *Error
	if !errors.As(err, &failed) || !strings.Contains(err.Error(), "Error: broken") {
		t.Errorf("Place() with a failing dot: %v", err)
	}
}

// A caller that gives up stops a dot that has not answered, and is told it gave up.
func TestPlaceStopsDot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake dot is a shell script")
	}
	fake := filepath.Join(t.TempDir(), "dot")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, err := Place(ctx, fake, Graph{Nodes: []Node{{ID: "a", Width: 10, Height: 10}}})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Place() past its deadline: %v", err)
	}
	if waited := time.Since(began); waited > 10*time.Second {
		t.Errorf("Place() answered after %v, not when its caller gave up", waited)
	}
}

func TestSnapshotStopsDotWhenCallerCancels(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake dot is a shell script")
	}
	fake := filepath.Join(t.TempDir(), "dot")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := Snapshot(ctx, fake, "digraph G { a }", false, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Snapshot error = %v, want deadline exceeded", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("Snapshot returned after %v rather than the caller deadline", elapsed)
	}
}
