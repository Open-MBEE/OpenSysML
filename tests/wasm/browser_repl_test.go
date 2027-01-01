package wasm

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// replGzipBudget bounds the gzipped browser REPL build the CLI page downloads, as linkBrowserREPL links and `make build-release-wasm`
// ships it (-trimpath, stripped, library snapshot embedded, no inlining in the module's packages): 14,703,772 bytes under go1.27.4 on 2026-12-02 at develop e504913d2e,
// 14,917,161 with the NASASTD7009 library, 14,951,475 with package-declared connection routing.
// Widened on 2026-12-05 to the size the merge queue measured at develop e821309354 plus 500,000 bytes: 15,073,760 gzipped, so replGzipBudget = 15,573,760; every WebAssembly
// gzip budget is pinned this way, measured develop plus 500 KB, and re-pinned at each release.
// Raised on 2026-12-13 for the message event redefinitions: 15,557,395 at develop 1515e1ba5b, 15,592,953 with them.
// Raised on 2026-12-15 with develop at the budget: 15,650,771 at develop ed4921ccd8, 15,652,493 in the merge queue with the next runtime change on top.
// Raised 2026-12-16: 15,699,207 at develop e44ad7b5d6, 15,704,725 with the parser's nesting bound.
// Re-pinned on 2026-12-17 for release 0.14.0 to the size measured at release/0.14.0 dfec755c7f with the 0.14.0 version bump on top, under go1.27.5, plus 500,000 bytes: 15,742,975 gzipped, so replGzipBudget = 16,242,975.
// Raised on 2027-01-01 for runs of an action or state machine no object performs: 16,236,064 at develop 962eac19c4, 16,254,465 with them, under go1.27.5, so replGzipBudget = 16,736,064.
const replGzipBudget = 16736064

// linkBrowserREPL links the RE js sysml with the Makefile's REPL_WASM_GCFLAGS, which every
// Makefile recipe building that module for a page ($(GO_BUILD) -tags sysml_re) must pass too.
func linkBrowserREPL(t *testing.T) string {
	t.Helper()
	gcflags := makefileGCFlags(t, "REPL_WASM_GCFLAGS")
	raw, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatalf("reading the Makefile: %v", err)
	}
	builds := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.Contains(line, "$(GO_BUILD) -tags sysml_re") ||
			(!strings.Contains(line, "sysml-prod.wasm") && !strings.Contains(line, "sysml-repl.wasm")) {
			continue
		}
		builds++
		if !strings.Contains(line, "$(REPL_WASM_GCFLAGS)") {
			t.Errorf("a browser REPL recipe builds without $(REPL_WASM_GCFLAGS), so it ships a module the gate did not measure:\n%s", line)
		}
	}
	if builds == 0 {
		t.Error("no Makefile recipe builds the browser REPL; the pattern no longer matches it")
	}
	return link(t, wasmTarget{name: "js", goos: "js"}, "sysml", "sysml_re", gcflags)
}

// TestBrowserREPLWalkthroughs runs every walkthrough the CLI page offers
// (docs/assets/repl-walkthroughs.json) through the page's own host,
// docs/assets/sysml-repl.js, on the RE (sysml_re) js build the Makefile ships,
// and requires each step's output to say what the step's narration promises.
func TestBrowserREPLWalkthroughs(t *testing.T) {
	requireNode(t)
	bin := linkBrowserREPL(t)
	assets := filepath.Join("..", "..", "docs", "assets")
	toursFile := filepath.Join(assets, "repl-walkthroughs.json")
	raw, err := os.ReadFile(toursFile)
	if err != nil {
		t.Fatalf("reading the walkthroughs: %v", err)
	}
	var data struct {
		Tours []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Steps []struct {
				Title  string   `json:"title"`
				Text   string   `json:"text"`
				Input  []string `json:"input"`
				Expect []string `json:"expect"`
			} `json:"steps"`
		} `json:"tours"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("decoding the walkthroughs: %v", err)
	}
	if len(data.Tours) == 0 {
		t.Fatal("the walkthroughs file holds no walkthrough")
	}
	type key struct {
		tour string
		step int
	}
	want := map[key][]string{}
	for _, tour := range data.Tours {
		if tour.ID == "" || tour.Title == "" || len(tour.Steps) == 0 {
			t.Errorf("walkthrough %q needs an id, a title and steps", tour.ID)
		}
		for i, step := range tour.Steps {
			if step.Title == "" || step.Text == "" || len(step.Input) == 0 || len(step.Expect) == 0 {
				t.Errorf("%s step %d needs a title, text, input and what its output must say", tour.ID, i+1)
			}
			if _, dup := want[key{tour.ID, i}]; dup {
				t.Errorf("walkthrough id %q is used twice", tour.ID)
			}
			want[key{tour.ID, i}] = step.Expect
		}
	}

	abs := func(p string) string {
		a, err := filepath.Abs(p)
		if err != nil {
			t.Fatalf("resolving %s: %v", p, err)
		}
		return a
	}
	got := nodeRun(t, fixture(t, "browser-repl.mjs"), wasmExecJS(t), abs(filepath.Join(assets, "sysml-repl.js")),
		bin, abs(toursFile), abs(filepath.Join("..", "..", "examples", "runtime-showcase")))
	seen, interrupted := 0, ""
	for _, line := range strings.Split(got.output, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var step struct {
			Tour   string `json:"tour"`
			Step   int    `json:"step"`
			Output string `json:"output"`
		}
		if err := json.Unmarshal([]byte(line), &step); err != nil {
			t.Fatalf("decoding a step report: %v\n%s", err, line)
		}
		if step.Tour == "interrupt" {
			interrupted = step.Output
			continue
		}
		expect, ok := want[key{step.Tour, step.Step}]
		if !ok {
			t.Errorf("the host reported a step the walkthroughs do not have: %s %d", step.Tour, step.Step)
			continue
		}
		seen++
		for _, w := range expect {
			if !strings.Contains(step.Output, w) {
				t.Errorf("%s step %d output is missing %q:\n%s", step.Tour, step.Step+1, w, step.Output)
			}
		}
		if strings.Contains(step.Output, "panic:") {
			t.Errorf("%s step %d panicked:\n%s", step.Tour, step.Step+1, step.Output)
		}
	}
	if seen != len(want) {
		t.Errorf("the host ran %d of the %d walkthrough steps:\n%s", seen, len(want), got.output)
	}

	t.Run("Ctrl-C drops an unfinished declaration", func(t *testing.T) {
		if !strings.Contains(interrupted, "= 42") || !strings.HasSuffix(interrupted, "sysml> ") {
			t.Errorf("after an interrupt at the continuation prompt, 6 * 7 should evaluate at the primary prompt:\n%q", interrupted)
		}
	})

	t.Run("fits the browser REPL size budget", func(t *testing.T) {
		data, err := os.ReadFile(bin)
		if err != nil {
			t.Fatalf("reading %s: %v", bin, err)
		}
		var compressed bytes.Buffer
		w, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
		if err != nil {
			t.Fatalf("gzip writer: %v", err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatalf("compressing: %v", err)
		}
		if err := w.Close(); err != nil {
			t.Fatalf("compressing: %v", err)
		}
		if size := compressed.Len(); size > replGzipBudget {
			t.Errorf("gzipped RE sysml.wasm is %d bytes, over the %d-byte budget the CLI page downloads", size, replGzipBudget)
		} else {
			t.Logf("gzipped RE sysml.wasm is %d bytes, under the %d-byte budget", size, replGzipBudget)
		}
	})
}
