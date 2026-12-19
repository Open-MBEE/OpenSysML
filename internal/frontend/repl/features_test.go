package repl

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The reported shape: a context of twelve stations whose counters sit two levels
// down. The default listing is bounded and says how to lift the bound; `all`
// lifts it and reads out the whole tree, counters included.
func TestFeaturesAllListsTheWholeTree(t *testing.T) {
	s := loadFixture(t, "testdata/large_instance_tree.sysml")
	run(t, s, "%instantiate Plant::Context")

	bounded := run(t, s, "%features Plant::Context")
	wants(t, bounded, "… (listing truncated; %features Plant::Context all shows it whole")
	if n := strings.Count(bounded, "\n"); n > maxFeatureValueLines+10 {
		t.Errorf("default listing ran to %d lines, want it bounded near %d", n, maxFeatureValueLines)
	}

	whole := run(t, s, "%features Plant::Context all")
	rejects(t, whole, "listing truncated", "not expanded")
	if n := strings.Count(whole, "scrapped = 0"); n != 24 {
		t.Errorf("counters read out %d times, want one per infeed and outfeed of twelve stations:\n%.400s", n, whole)
	}
}

// A depth asked for bounds nesting at that depth and nothing else: everything
// above it is listed, and what is below is named as unexpanded rather than cut.
func TestFeaturesDepthBoundsNestingOnly(t *testing.T) {
	s := loadFixture(t, "testdata/large_instance_tree.sysml")
	run(t, s, "%instantiate Plant::Context")

	got := run(t, s, "%features Plant::Context depth 1")
	wants(t, got, `name = "station"`, "machine : Machine (not expanded: depth 1)")
	rejects(t, got, "listing truncated", "scrapped = 0")
	if n := strings.Count(got, `name = "station"`); n != 12 {
		t.Errorf("listed %d stations, want all 12 within the depth asked for:\n%.400s", n, got)
	}

	// Depth 0 is the object's own features, with nothing expanded under them.
	shallow := run(t, s, "%features Plant::Context depth 0")
	wants(t, shallow, "stations : Station (not expanded: depth 0)")
	rejects(t, shallow, `name = "station"`)
}

// The whole graph is available as the JSON the API's Instantiate returns, so a
// client reads one shape whether it asked the service or the REPL.
func TestFeaturesJSONMatchesTheAPIShape(t *testing.T) {
	s := loadFixture(t, "testdata/large_instance_tree.sysml")
	run(t, s, "%instantiate Plant::Context")

	var resp struct {
		Instance struct {
			ID            string                     `json:"id"`
			TypeSymbolID  string                     `json:"typeSymbolId"`
			FeatureValues map[string]json.RawMessage `json:"featureValues"`
		} `json:"instance"`
		Instances []struct {
			ID            string `json:"id"`
			FeatureValues map[string]struct {
				FeatureName string `json:"featureName"`
			} `json:"featureValues"`
		} `json:"instances"`
		Diagnostics []struct {
			Severity string `json:"severity"`
			Message  string `json:"message"`
		} `json:"diagnostics"`
	}
	got := run(t, s, "%features Plant::Context all json")
	if err := json.Unmarshal([]byte(got), &resp); err != nil {
		t.Fatalf("json listing does not parse: %v\n%.400s", err, got)
	}
	if resp.Instance.TypeSymbolID != "Plant::Context" {
		t.Errorf("instance.typeSymbolId = %q, want the object's type", resp.Instance.TypeSymbolID)
	}
	if _, ok := resp.Instance.FeatureValues["stations"]; !ok {
		t.Errorf("root instance carries no stations feature value:\n%.400s", got)
	}
	// Root, twelve stations, a machine each and two counter parts per machine.
	if len(resp.Instances) != 1+12*4 {
		t.Errorf("instances = %d, want the whole graph (49)", len(resp.Instances))
	}
	if len(resp.Diagnostics) != 0 {
		t.Errorf("diagnostics = %v, want none for a graph that fit", resp.Diagnostics)
	}
	var counters int
	for _, inst := range resp.Instances {
		if _, ok := inst.FeatureValues["scrapped"]; ok {
			counters++
		}
	}
	if counters != 24 {
		t.Errorf("counter objects = %d, want one per infeed and outfeed of twelve stations", counters)
	}
}

// A JSON graph the object bound cuts short reports it as a warning diagnostic,
// since what came back is a real answer about part of the run.
func TestFeaturesJSONReportsTruncation(t *testing.T) {
	s := NewSession()
	s.Submit("part def Leaf { attribute v = 1.0; } part def Mid { part leaves : Leaf[40]; } part def Top { part mids : Mid[40]; }")
	run(t, s, "%instantiate Top")

	var resp struct {
		Instances   []json.RawMessage `json:"instances"`
		Diagnostics []struct {
			Severity string `json:"severity"`
			Message  string `json:"message"`
		} `json:"diagnostics"`
	}
	got := run(t, s, "%features Top json")
	if err := json.Unmarshal([]byte(got), &resp); err != nil {
		t.Fatalf("json listing does not parse: %v\n%.400s", err, got)
	}
	if len(resp.Instances) > maxFeatureGraphInstances() {
		t.Errorf("instances = %d, want the default graph bound of %d", len(resp.Instances), maxFeatureGraphInstances())
	}
	if len(resp.Diagnostics) != 1 || resp.Diagnostics[0].Severity != "warning" ||
		!strings.Contains(resp.Diagnostics[0].Message, "%features Top all") {
		t.Fatalf("diagnostics = %v, want one warning saying how to see the whole graph", resp.Diagnostics)
	}
	if msg := resp.Diagnostics[0].Message; !strings.HasPrefix(msg, "graph truncated at 1000 objects: 41 objects not expanded: mids[25].leaves[15] -> #") ||
		!strings.Contains(msg, ", and 33 more; ") {
		t.Errorf("warning = %q, want the bound, the count and the first references left out", msg)
	}

	// `all` lifts the bound, so the whole graph comes back with no warning.
	resp.Instances, resp.Diagnostics = nil, nil
	if err := json.Unmarshal([]byte(run(t, s, "%features Top all json")), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Instances) != 1+40+40*40 || len(resp.Diagnostics) != 0 {
		t.Errorf("all: %d instances, diagnostics %v, want the whole graph and no warning", len(resp.Instances), resp.Diagnostics)
	}
}

// graphWarnings runs a `%features ... json` listing and returns its instance
// count and its diagnostics as `severity code: message`.
func graphWarnings(t *testing.T, s *Session, line string) (int, []string) {
	t.Helper()
	var resp struct {
		Instances   []json.RawMessage `json:"instances"`
		Diagnostics []struct {
			Severity string `json:"severity"`
			Code     string `json:"code"`
			Message  string `json:"message"`
		} `json:"diagnostics"`
	}
	got := run(t, s, line)
	if err := json.Unmarshal([]byte(got), &resp); err != nil {
		t.Fatalf("%s does not parse: %v\n%.400s", line, err, got)
	}
	var out []string
	for _, d := range resp.Diagnostics {
		out = append(out, d.Severity+" "+d.Code+": "+d.Message)
	}
	return len(resp.Instances), out
}

// A JSON graph the depth bound cuts reports the references it left unexpanded,
// under `depth <n>` and under the default depth alike.
func TestFeaturesJSONReportsDepthCut(t *testing.T) {
	s := NewSession()
	var b strings.Builder
	b.WriteString("part def L10 { attribute v = 1; }")
	for i := 9; i >= 0; i-- {
		fmt.Fprintf(&b, " part def L%d { part down : L%d; }", i, i+1)
	}
	s.Submit(b.String())
	run(t, s, "%instantiate L0")

	n, got := graphWarnings(t, s, "%features L0 depth 1 json")
	want := "warning graph-depth-bound: graph cut at depth 1: 1 object not expanded: down.down -> #3; " +
		"%features L0 all shows it whole, %features L0 depth <n> to a depth"
	if n != 2 || len(got) != 1 || got[0] != want {
		t.Errorf("depth 1: %d instances, diagnostics %q, want 2 and %q", n, got, want)
	}
	n, got = graphWarnings(t, s, "%features L0 json")
	if n != 9 || len(got) != 1 || !strings.HasPrefix(got[0], "warning graph-depth-bound: graph cut at depth 8: 1 object not expanded: "+
		strings.TrimSuffix(strings.Repeat("down.", 9), ".")+" -> #10; ") {
		t.Errorf("default: %d instances, diagnostics %q, want 9 and the reference below depth 8", n, got)
	}
	if n, got = graphWarnings(t, s, "%features L0 all json"); n != 11 || len(got) != 0 {
		t.Errorf("all: %d instances, diagnostics %q, want the whole chain and no warning", n, got)
	}
}

// A recursive type stops the JSON graph whatever the bounds: `all` lifts the
// depth and object bounds but not this stop, and the warning says so.
func TestFeaturesJSONReportsRecursiveTypeStop(t *testing.T) {
	s := NewSession()
	s.Submit("part def Node { attribute v = 1; part next : Node; }")
	run(t, s, "%instantiate Node")

	want := "warning graph-recursive-type: graph stops at a recursive type: 1 object not expanded: " +
		"next -> #2 (a Node within a Node); no option expands it, %features Node.<path> reads on from a reference"
	for _, line := range []string{"%features Node json", "%features Node all json", "%features Node depth 3 json"} {
		if n, got := graphWarnings(t, s, line); n != 1 || len(got) != 1 || got[0] != want {
			t.Errorf("%s: %d instances, diagnostics %q, want 1 and %q", line, n, got, want)
		}
	}
	// The reference the warning names reads on from the object it left out.
	if n, got := graphWarnings(t, s, "%features Node.next json"); n != 1 || len(got) != 1 ||
		!strings.Contains(got[0], "next -> #3 (a Node within a Node)") {
		t.Errorf("Node.next: %d instances, diagnostics %q, want the next Node and its own stop", n, got)
	}
}

// Options the listing cannot honor are reported with the usage rather than
// silently taken as a default or read as an object name.
func TestFeaturesRejectsBadOptions(t *testing.T) {
	s := loadFixture(t, "testdata/large_instance_tree.sysml")
	run(t, s, "%instantiate Plant::Context")

	for _, tc := range []struct{ line, want string }{
		{"%features Plant::Context depth", "depth needs a number"},
		{"%features Plant::Context depth x", `depth "x" is not a non-negative integer`},
		{"%features Plant::Context depth -1", `depth "-1" is not a non-negative integer`},
		{"%features Plant::Context all depth 2", "all and depth <n> cannot both be given"},
		{"%features Plant::Context depth 2 all", "all and depth <n> cannot both be given"},
		{"%features Plant::Context json json", "json is given twice"},
		{"%features Plant::Context deep", `unknown option "deep"`},
	} {
		got := run(t, s, tc.line)
		wants(t, got, tc.want, featuresUsage)
		rejects(t, got, "Features:")
	}
}
