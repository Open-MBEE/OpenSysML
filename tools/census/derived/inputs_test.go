package derived

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// stubInputs are the stub checkout's own inputs: each file, the input it belongs to and its line.
var stubInputs = []struct{ path, field string }{
	{"tests/testdata/a.sysml", "inputs[testdata].files[a.sysml]"},
	{"tests/testdata/sub/b.sysml", "inputs[testdata].files[sub/b.sysml]"},
	{"libs/L.sysml", "inputs[opensysml-libraries].files[L.sysml]"},
}

// spaced appends a blank line to a file of the stub checkout: its digest moves and no count does.
func spaced(t *testing.T, opts options, rel string) {
	t.Helper()
	path := filepath.Join(opts.repo, filepath.FromSlash(rel))
	content, err := os.ReadFile(path) // #nosec G304 -- the stub checkout's model
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFile(path, string(content)+"\n"); err != nil {
		t.Fatal(err)
	}
}

// The pilot's column was exported over the recorded files: an edit to any one of them, in a root or
// in the libraries, fails the check that reuses the column and names the file.
func TestCheckFailsOnAnEditedInputFile(t *testing.T) {
	for _, input := range stubInputs {
		opts := recordStub(t)
		spaced(t, opts, input.path)
		opts.check, opts.recordedPilot = true, true
		if err := run(opts); err == nil || !strings.Contains(err.Error(), input.field) || !strings.Contains(err.Error(), refreshCommand) {
			t.Errorf("%s: the edited file reproduces, or the failure does not name it: %v", input.path, err)
		}
	}
}

func TestCheckFailsOnAnAddedOrRemovedInputFile(t *testing.T) {
	opts := recordStub(t)
	added := filepath.Join(opts.repo, "tests", "testdata", "c.sysml")
	if err := writeFile(added, "package C;\n"); err != nil {
		t.Fatal(err)
	}
	opts.check, opts.recordedPilot = true, true
	if err := run(opts); err == nil || !strings.Contains(err.Error(), "inputs[testdata].files[c.sysml]") {
		t.Errorf("a file the pilot's column never read reproduces: %v", err)
	}
	if err := os.Remove(added); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(opts.repo, "tests", "testdata", "sub", "b.sysml")); err != nil {
		t.Fatal(err)
	}
	if err := run(opts); err == nil || !strings.Contains(err.Error(), "inputs[testdata].files[sub/b.sysml]") {
		t.Errorf("a removed file reproduces: %v", err)
	}
}

// A recorded digest that is not the file's is as stale as an edited file, whichever of the two moved.
func TestCheckFailsOnAWrongRecordedDigest(t *testing.T) {
	opts := recordStub(t)
	path := inputsPath(committedPath(opts))
	content, err := os.ReadFile(path) // #nosec G304 -- the stub checkout's inputs
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(content), "\n")
	lines[1] += "0"
	if err := writeFile(path, strings.Join(lines, "\n")); err != nil {
		t.Fatal(err)
	}
	opts.check, opts.recordedPilot = true, true
	if err := run(opts); err == nil || !strings.Contains(err.Error(), stubInputs[0].field) {
		t.Errorf("a wrong recorded digest reproduces: %v", err)
	}
	for _, broken := range []string{"<<<<<<< ours\n" + string(content), string(content) + lines[2] + "\n"} {
		if err := writeFile(path, broken); err != nil {
			t.Fatal(err)
		}
		if err := run(opts); err == nil || !strings.Contains(err.Error(), CommittedInputs) {
			t.Errorf("an inputs file a merge broke reproduces: %v", err)
		}
	}
}

// Re-recording our side keeps the pilot's column, so it is refused over a file edited since the export.
func TestRecordedPilotUpdateRefusesAnEditedInputFile(t *testing.T) {
	opts := recordStub(t)
	path := inputsPath(committedPath(opts))
	recorded, err := os.ReadFile(path) // #nosec G304 -- the stub checkout's inputs
	if err != nil {
		t.Fatal(err)
	}
	spaced(t, opts, stubInputs[0].path)
	opts.update, opts.recordedPilot = true, true
	if err := run(opts); err == nil || !strings.Contains(err.Error(), stubInputs[0].field) || !strings.Contains(err.Error(), "cannot be reused") {
		t.Fatalf("the column was reused over an edited file: %v", err)
	}
	if kept, err := os.ReadFile(path); err != nil || string(kept) != string(recorded) { // #nosec G304 -- the stub checkout's inputs
		t.Errorf("the refused update rewrote the inputs (%v)", err)
	}
}

// The header states nothing two branches both rewrite when each edits a model of ours: no digest
// of a whole input, no count of its files and no date.
func TestHeaderStatesNoLineEveryInputEditRewrites(t *testing.T) {
	opts := recordStub(t)
	before, err := os.ReadFile(committedPath(opts)) // #nosec G304 -- the stub checkout's baseline
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(before), `"recorded"`) || strings.Contains(string(before), `"digest"`) {
		t.Errorf("the header dates the record or digests an input of ours:\n%s", before)
	}
	spaced(t, opts, stubInputs[0].path)
	opts.update = true
	if err := run(opts); err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(committedPath(opts)); err != nil || string(after) != string(before) { // #nosec G304 -- the stub checkout's baseline
		t.Errorf("an edit that moves no count rewrote the header (%v):\n%s", err, after)
	}
}

// Two branches that each edit a different input and re-record merge as plain text, which is how
// GitHub merges them, and the merged record reproduces with no further re-record.
func TestBranchesEditingDifferentInputsMergeWithoutARerecord(t *testing.T) {
	opts := recordStub(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", opts.repo, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...) // #nosec G204 -- fixed git subcommands over the test's own repository
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	git("init", "-q", "-b", "base")
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	for branch, rel := range map[string]string{"model": stubInputs[0].path, "library": stubInputs[2].path} {
		git("checkout", "-q", "-b", branch, "base")
		spaced(t, opts, rel)
		opts.update, opts.check = true, false
		if err := run(opts); err != nil {
			t.Fatal(err)
		}
		git("commit", "-q", "-a", "-m", branch)
	}
	git("checkout", "-q", "model")
	git("merge", "-q", "--no-edit", "library")
	opts.launcher, opts.update, opts.check, opts.recordedPilot = stubBridge(t, "Error: the exporter ran", 78), false, true, true
	if err := run(opts); err != nil {
		t.Errorf("the merged record does not reproduce: %v", err)
	}
}

// Each root states the digest of its own pilot column, so a re-export that moves one root's
// column rewrites that root's line and no line a re-export of another root rewrites.
func TestPilotRecordsAreStatedPerRoot(t *testing.T) {
	report := &Report{Roots: []RootReport{
		{Name: "testdata", PilotElements: 3, Rules: map[string]RuleCounts{"Feature::type": {Pilot: Counts{Carriers: 2, Value: 2}}}},
		{Name: "examples", PilotElements: 5, Rules: map[string]RuleCounts{"Feature::type": {Pilot: Counts{Carriers: 4, Value: 4}}}},
	}}
	before := header(report).Roots
	row := report.Roots[1].Rules["Feature::type"]
	row.Pilot.Value++
	report.Roots[1].Rules["Feature::type"] = row
	after := header(report).Roots
	if before[0].PilotRecords == "" || before[0].PilotRecords != after[0].PilotRecords {
		t.Errorf("testdata's digest moved with a cell of examples: %q, then %q", before[0].PilotRecords, after[0].PilotRecords)
	}
	if before[1].PilotRecords == after[1].PilotRecords {
		t.Error("a moved pilot cell of examples left its digest unmoved")
	}
	report.Roots[0].PilotElements++
	if moved := header(report).Roots[0].PilotRecords; moved == after[0].PilotRecords {
		t.Error("a moved pilot total of testdata left its digest unmoved")
	}
}

// A run's reports identify the owned files it measured: the digests the JSON no longer carries are
// written beside it, and they are the ones an update records.
func TestRunWritesTheInputsItMeasured(t *testing.T) {
	opts := recordStub(t)
	written, err := os.ReadFile(filepath.Join(opts.out, toolName+"-inputs.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := os.ReadFile(inputsPath(committedPath(opts)))
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != string(recorded) {
		t.Errorf("the run's inputs differ from the recorded ones:\n%s\nwant:\n%s", written, recorded)
	}
	files, err := decodeInputs(written)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(stubInputs) {
		t.Errorf("want %d measured files, got %d", len(stubInputs), len(files))
	}
}

// A -roots run measures the named roots against the libraries, so its inputs file lists those
// files and no file of a root it skipped.
func TestRootsRunWritesOnlyTheInputsItMeasured(t *testing.T) {
	opts := stubRepo(t)
	if err := os.MkdirAll(filepath.Join(opts.repo, "examples"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(opts.repo, "examples", "e.sysml"), "package E { part def R; }\n"); err != nil {
		t.Fatal(err)
	}
	opts.launcher = stubBridge(t, "", 0, stubFiles...)
	for roots, want := range map[string][]string{
		"examples": {"examples\te.sysml", "opensysml-libraries\tL.sysml"},
		"testdata": {"testdata\ta.sysml", "testdata\tsub/b.sysml", "opensysml-libraries\tL.sysml"},
		"":         {"testdata\ta.sysml", "testdata\tsub/b.sysml", "examples\te.sysml", "opensysml-libraries\tL.sysml"},
	} {
		opts.roots = nil
		if roots != "" {
			opts.roots = []string{roots}
		}
		if err := run(opts); err != nil {
			t.Fatal(err)
		}
		written, err := os.ReadFile(filepath.Join(opts.out, toolName+"-inputs.tsv"))
		if err != nil {
			t.Fatal(err)
		}
		files, err := decodeInputs(written)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, file := range files {
			got = append(got, file.key())
		}
		if !slices.Equal(got, want) {
			t.Errorf("-roots %q wrote %q, want %q", roots, got, want)
		}
	}
}
