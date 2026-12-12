package derived

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/gobuild"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/cellmerge"
)

// mergeDriver builds the baseline merge driver .gitattributes names.
func mergeDriver(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "baseline-merge")
	build := exec.Command("go", gobuild.Args(binary)...) // #nosec G204 -- builds this module's own command
	build.Dir = filepath.Join("..", "..", "cmd", "baseline-merge")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building baseline-merge: %v\n%s", err, out)
	}
	return binary
}

// stubGit runs git in the stub checkout and returns its output.
func stubGit(opts options, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", opts.repo, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...) // #nosec G204 -- fixed git subcommands over the test's own repository
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func mustStubGit(t *testing.T, opts options, args ...string) {
	t.Helper()
	if out, err := stubGit(opts, args...); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// exported re-records the stub checkout as an export that changed its pilot column would.
func exported(t *testing.T, opts options, change func(rules map[string]RuleCounts)) {
	t.Helper()
	report, err := readCommitted(committedPath(opts))
	if err != nil {
		t.Fatal(err)
	}
	change(report.Roots[0].Rules)
	if err := recordBaseline(opts, committedPath(opts), report); err != nil {
		t.Fatal(err)
	}
}

// pilotBranches commits the recorded stub checkout, attributes its baseline to the merge driver as
// .gitattributes does, and commits each change to the pilot column on a branch of its own.
func pilotBranches(t *testing.T, changes map[string]func(rules map[string]RuleCounts)) options {
	t.Helper()
	opts := recordStub(t)
	exported(t, opts, func(rules map[string]RuleCounts) {
		rules["Recorded::first"] = RuleCounts{Pilot: Counts{Carriers: 4, Value: 4}}
		rules["Recorded::second"] = RuleCounts{Pilot: Counts{Carriers: 6, Value: 5, Empty: 1}}
	})
	if err := writeFile(filepath.Join(opts.repo, ".gitattributes"), CommittedBaseline+" merge=opensysml-cells\n"+CommittedRecords+" merge=opensysml-cells\n"); err != nil {
		t.Fatal(err)
	}
	mustStubGit(t, opts, "init", "-q", "-b", "base")
	mustStubGit(t, opts, "add", "-A")
	mustStubGit(t, opts, "commit", "-q", "-m", "base")
	for branch, change := range changes {
		mustStubGit(t, opts, "checkout", "-q", "-b", branch, "base")
		exported(t, opts, change)
		mustStubGit(t, opts, "commit", "-q", "-a", "-m", branch)
	}
	mustStubGit(t, opts, "checkout", "-q", "ours")
	return opts
}

// checkRecorded is -check -recorded-pilot over the stub checkout, the exporter never run.
func checkRecorded(t *testing.T, opts options) error {
	t.Helper()
	opts.launcher, opts.update, opts.check, opts.recordedPilot = stubBridge(t, "Error: the exporter ran", 78), false, true, true
	return run(opts)
}

// Two exports that each add a rule and move another rule's pilot count rewrite one digest, which
// git's merge conflicts on and the driver merges into the digest of both: no re-record follows.
func TestPilotRecordsOfTwoExportsMergeThroughTheDriver(t *testing.T) {
	opts := pilotBranches(t, map[string]func(map[string]RuleCounts){
		"ours": func(rules map[string]RuleCounts) {
			rules["Added::ours"] = RuleCounts{Pilot: Counts{Carriers: 3, Value: 2, NotDerived: 1}}
			rules["Recorded::first"] = RuleCounts{Pilot: Counts{Carriers: 5, Value: 5}}
		},
		"theirs": func(rules map[string]RuleCounts) {
			rules["Added::theirs"] = RuleCounts{Pilot: Counts{Carriers: 7, Nondeterministic: 7}}
			rules["Recorded::second"] = RuleCounts{Pilot: Counts{Carriers: 6, Value: 6}}
		},
	})
	if out, err := stubGit(opts, "merge", "--no-edit", "theirs"); err == nil || !strings.Contains(out, CommittedBaseline) {
		t.Fatalf("git's line merge no longer conflicts on the digest, so the test proves nothing: %v\n%s", err, out)
	}
	mustStubGit(t, opts, "merge", "--abort")
	mustStubGit(t, opts, "config", "merge.opensysml-cells.driver", "'"+mergeDriver(t)+"' %O %A %B %P")
	mustStubGit(t, opts, "merge", "--no-edit", "theirs")
	if err := checkRecorded(t, opts); err != nil {
		t.Fatalf("the merged pilot column does not reproduce: %v", err)
	}
	merged, err := readCommitted(committedPath(opts))
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"Added::ours", "Added::theirs"} {
		if _, ok := merged.Roots[0].Rules[rule]; !ok {
			t.Errorf("the merged records lack %s", rule)
		}
	}
	// The merged digest still pins every pilot cell it states.
	moveCell(t, recordsPath(committedPath(opts)), pilotField)
	if err := checkRecorded(t, opts); err == nil || !strings.Contains(err.Error(), "pilotRecords") {
		t.Errorf("a pilot cell moved after the merge reproduces: %v", err)
	}
}

// A pilot count both exports moved merges to the sum of the movements, which no export measured:
// the merged digest is not that line's, so the check refuses it and the update does not restate it.
func TestAPilotCountBothExportsMovedFailsTheMergedDigest(t *testing.T) {
	opts := pilotBranches(t, map[string]func(map[string]RuleCounts){
		"ours": func(rules map[string]RuleCounts) {
			rules["Recorded::first"] = RuleCounts{Pilot: Counts{Carriers: 5, Value: 5}}
		},
		"theirs": func(rules map[string]RuleCounts) {
			rules["Recorded::first"] = RuleCounts{Pilot: Counts{Carriers: 9, Value: 9}}
		},
	})
	mustStubGit(t, opts, "config", "merge.opensysml-cells.driver", "'"+mergeDriver(t)+"' %O %A %B %P")
	mustStubGit(t, opts, "merge", "--no-edit", "theirs")
	if err := checkRecorded(t, opts); err == nil || !strings.Contains(err.Error(), "pilotRecords") {
		t.Fatalf("a summed pilot cell reproduces: %v", err)
	}
	opts.update, opts.recordedPilot = true, true
	if err := run(opts); err == nil || !strings.Contains(err.Error(), "pilotRecords") {
		t.Errorf("a summed pilot cell was re-recorded as the pilot's: %v", err)
	}
}

// A rule both exports added alike is one line of the merged column, counted twice in neither digest.
func TestARuleBothExportsAddedAlikeMergesWithItsDigest(t *testing.T) {
	added := func(rules map[string]RuleCounts) {
		rules["Added::both"] = RuleCounts{Pilot: Counts{Carriers: 3, Value: 3}}
	}
	opts := pilotBranches(t, map[string]func(map[string]RuleCounts){"ours": added, "theirs": added})
	mustStubGit(t, opts, "config", "merge.opensysml-cells.driver", "'"+mergeDriver(t)+"' %O %A %B %P")
	mustStubGit(t, opts, "merge", "--no-edit", "theirs")
	if err := checkRecorded(t, opts); err != nil {
		t.Errorf("the merged pilot column does not reproduce: %v", err)
	}
}

// The digest of a column is the XOR of its lines', whatever order the rules are read in.
func TestPilotRecordsDigestIsTheSumOfItsLines(t *testing.T) {
	root := func(rules map[string]RuleCounts) RootReport {
		return RootReport{Name: "testdata", PilotElements: 3, Rules: rules}
	}
	first, second := RuleCounts{Pilot: Counts{Carriers: 2, Value: 2}}, RuleCounts{Pilot: Counts{Carriers: 4, Empty: 4}}
	sum := func(digests ...string) string {
		out := make([]byte, sha256.Size)
		for _, digest := range digests {
			decoded, err := hex.DecodeString(strings.TrimPrefix(digest, cellmerge.SumScheme))
			if err != nil || len(decoded) != len(out) {
				t.Fatalf("%s is no digest of the scheme: %v", digest, err)
			}
			for i := range out {
				out[i] ^= decoded[i]
			}
		}
		return cellmerge.SumScheme + hex.EncodeToString(out)
	}
	base := pilotRecordsDigest(root(map[string]RuleCounts{}))
	ours := pilotRecordsDigest(root(map[string]RuleCounts{"A::x": first}))
	theirs := pilotRecordsDigest(root(map[string]RuleCounts{"B::y": second}))
	both := pilotRecordsDigest(root(map[string]RuleCounts{"A::x": first, "B::y": second}))
	if got := sum(base, ours, theirs); got != both {
		t.Errorf("base ^ ours ^ theirs = %s, want the digest of both rules %s", got, both)
	}
	if moved := pilotRecordsDigest(root(map[string]RuleCounts{"A::x": second, "B::y": first})); moved == both {
		t.Error("two rules that swapped their counts digest as before")
	}
}

// formerDigest is what the scheme before the merging one states for formerRoot.
const formerDigest = "sha256:0b045ee502c248175172d62f21a38c806fbdc6b1b13d6b7b2df00bc0b10bd57f"

var formerRoot = RootReport{Name: "testdata", PilotElements: 3, PilotImplied: 1, Rules: map[string]RuleCounts{
	"Feature::type": {Ours: Counts{Carriers: 9}, Pilot: Counts{Carriers: 2, Value: 2}},
	"Element::name": {Pilot: Counts{Carriers: 4, Value: 3, Empty: 1}},
}}

func TestFormerPilotRecordsDigestIsTheOneBaselinesStated(t *testing.T) {
	if got := formerPilotRecordsDigest(formerRoot); got != formerDigest {
		t.Errorf("got %s, want %s", got, formerDigest)
	}
}

// formerly restates the stub baseline's digest in the scheme before the merging one.
func formerly(t *testing.T, opts options) {
	t.Helper()
	recorded, err := readCommitted(committedPath(opts))
	if err != nil {
		t.Fatal(err)
	}
	head, err := os.ReadFile(committedPath(opts)) // #nosec G304 -- the stub checkout's baseline
	if err != nil {
		t.Fatal(err)
	}
	stated := regexp.MustCompile(`"pilotRecords": "[^"]*"`).ReplaceAllString(string(head), `"pilotRecords": "`+formerPilotRecordsDigest(recorded.Roots[0])+`"`)
	if err := writeFile(committedPath(opts), stated); err != nil {
		t.Fatal(err)
	}
}

// A baseline recorded before the merging scheme is refused with the command that restates it, and
// reproduces once restated, the exporter never run.
func TestRestateRewritesADigestOfTheFormerScheme(t *testing.T) {
	opts := recordStub(t)
	want, err := os.ReadFile(committedPath(opts)) // #nosec G304 -- the stub checkout's baseline
	if err != nil {
		t.Fatal(err)
	}
	formerly(t, opts)
	if err := checkRecorded(t, opts); err == nil || !strings.Contains(err.Error(), restateCommand) {
		t.Fatalf("the check does not name the restatement: %v", err)
	}
	update := opts
	update.update, update.recordedPilot = true, true
	if err := run(update); err == nil || !strings.Contains(err.Error(), restateCommand) {
		t.Fatalf("the update does not name the restatement: %v", err)
	}
	opts.launcher, opts.restate = stubBridge(t, "Error: the exporter ran", 78), true
	for range 2 {
		if err := run(opts); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(committedPath(opts)); err != nil || string(got) != string(want) { // #nosec G304 -- the stub checkout's baseline
			t.Fatalf("the restated baseline is not the one an export records (%v):\n%s", err, got)
		}
	}
	opts.restate = false
	if err := checkRecorded(t, opts); err != nil {
		t.Errorf("the restated baseline does not reproduce: %v", err)
	}
}

// Restating verifies before it writes: a column moved since its export, or one exported over other
// inputs than the checkout's, keeps the digest it has.
func TestRestateRefusesAColumnItsDigestDoesNotVerify(t *testing.T) {
	for name, stale := range map[string]func(t *testing.T, opts options){
		"a moved pilot cell": func(t *testing.T, opts options) { moveCell(t, recordsPath(committedPath(opts)), pilotField) },
		"an edited input":    func(t *testing.T, opts options) { spaced(t, opts, stubInputs[0].path) },
		"a moved cell, restated once": func(t *testing.T, opts options) {
			opts.restate = true
			if err := run(opts); err != nil {
				t.Fatal(err)
			}
			moveCell(t, recordsPath(committedPath(opts)), pilotField)
		},
	} {
		t.Run(name, func(t *testing.T) {
			opts := recordStub(t)
			formerly(t, opts)
			stale(t, opts)
			before, err := os.ReadFile(committedPath(opts)) // #nosec G304 -- the stub checkout's baseline
			if err != nil {
				t.Fatal(err)
			}
			opts.restate = true
			if err := run(opts); err == nil {
				t.Fatal("the stale column was restated")
			}
			if after, err := os.ReadFile(committedPath(opts)); err != nil || string(after) != string(before) { // #nosec G304 -- the stub checkout's baseline
				t.Errorf("the refused restatement rewrote the baseline (%v)", err)
			}
		})
	}
}

func TestMainRunsRestateAlone(t *testing.T) {
	for _, with := range []string{"-check", "-update", "-recorded-pilot", "-require-exporter", "-roots=testdata"} {
		var stderr strings.Builder
		if code := Main([]string{"-restate", with}, &stderr, &stderr); code != 2 || !strings.Contains(stderr.String(), "-restate runs alone") {
			t.Errorf("%s: code %d: %s", with, code, stderr.String())
		}
	}
}

// The digest pins the column's lines, not the files they were exported over, which the inputs
// record file by file: a rule one branch exported merges with the other's re-export over an edited
// model, and the nightly re-export is what holds such a line to the merged inputs.
func TestAColumnMergesWithAReexportOverAnEditedInput(t *testing.T) {
	opts := pilotBranches(t, map[string]func(map[string]RuleCounts){
		"ours": func(rules map[string]RuleCounts) {
			rules["Added::ours"] = RuleCounts{Pilot: Counts{Carriers: 3, Value: 3}}
		},
		"theirs": func(rules map[string]RuleCounts) {
			rules["Added::theirs"] = RuleCounts{Pilot: Counts{Carriers: 7, Value: 7}}
		},
	})
	mustStubGit(t, opts, "checkout", "-q", "theirs")
	spaced(t, opts, stubInputs[0].path)
	report, err := readCommitted(committedPath(opts))
	if err != nil {
		t.Fatal(err)
	}
	if _, report.inputs, err = provenance(opts.repo, opts.libraries); err != nil {
		t.Fatal(err)
	}
	if err := recordBaseline(opts, committedPath(opts), report); err != nil {
		t.Fatal(err)
	}
	mustStubGit(t, opts, "commit", "-q", "-a", "-m", "an edited model, re-exported")
	mustStubGit(t, opts, "checkout", "-q", "ours")
	mustStubGit(t, opts, "config", "merge.opensysml-cells.driver", "'"+mergeDriver(t)+"' %O %A %B %P")
	mustStubGit(t, opts, "merge", "--no-edit", "theirs")
	if err := checkRecorded(t, opts); err != nil {
		t.Errorf("the merged pilot column does not reproduce: %v", err)
	}
}

// A line both exports wrote alike beside lines they wrote apart is in both digests, so the XOR drops
// it where the records keep it once: the merged column fails closed and is re-exported.
func TestALineBothExportsWroteBesideTheirOwnFailsTheMergedDigest(t *testing.T) {
	shared := RuleCounts{Pilot: Counts{Carriers: 3, Value: 3}}
	opts := pilotBranches(t, map[string]func(map[string]RuleCounts){
		"ours": func(rules map[string]RuleCounts) {
			rules["Added::both"], rules["Added::ours"] = shared, RuleCounts{Pilot: Counts{Carriers: 2, Value: 2}}
		},
		"theirs": func(rules map[string]RuleCounts) {
			rules["Added::both"], rules["Added::theirs"] = shared, RuleCounts{Pilot: Counts{Carriers: 7, Empty: 7}}
		},
	})
	mustStubGit(t, opts, "config", "merge.opensysml-cells.driver", "'"+mergeDriver(t)+"' %O %A %B %P")
	mustStubGit(t, opts, "merge", "--no-edit", "theirs")
	if err := checkRecorded(t, opts); err == nil || !strings.Contains(err.Error(), "pilotRecords") {
		t.Errorf("a digest that drops a line the records keep reproduces: %v", err)
	}
}

// cutBeforeTheScheme is a stub checkout whose base states the former scheme, with a develop that
// restated it and re-exported a rule, and on ours a branch that re-exported another before the scheme.
func cutBeforeTheScheme(t *testing.T) (opts, restated options) {
	t.Helper()
	opts = recordStub(t)
	exported(t, opts, func(rules map[string]RuleCounts) {
		rules["Recorded::first"] = RuleCounts{Pilot: Counts{Carriers: 4, Value: 4}}
	})
	formerly(t, opts)
	if err := writeFile(filepath.Join(opts.repo, ".gitattributes"), CommittedBaseline+" merge=opensysml-cells\n"+CommittedRecords+" merge=opensysml-cells\n"); err != nil {
		t.Fatal(err)
	}
	mustStubGit(t, opts, "init", "-q", "-b", "base")
	mustStubGit(t, opts, "add", "-A")
	mustStubGit(t, opts, "commit", "-q", "-m", "base")
	restated = opts
	restated.restate = true

	mustStubGit(t, opts, "checkout", "-q", "-b", "develop", "base")
	if err := run(restated); err != nil {
		t.Fatal(err)
	}
	exported(t, opts, func(rules map[string]RuleCounts) {
		rules["Added::develop"] = RuleCounts{Pilot: Counts{Carriers: 7, Empty: 7}}
	})
	mustStubGit(t, opts, "commit", "-q", "-a", "-m", "the scheme and a re-export")

	mustStubGit(t, opts, "checkout", "-q", "-b", "ours", "base")
	exported(t, opts, func(rules map[string]RuleCounts) {
		rules["Added::ours"] = RuleCounts{Pilot: Counts{Carriers: 3, Value: 3}}
	})
	formerly(t, opts)
	mustStubGit(t, opts, "commit", "-q", "-a", "-m", "a re-export before the scheme")
	mustStubGit(t, opts, "config", "merge.opensysml-cells.driver", "'"+mergeDriver(t)+"' %O %A %B %P")
	return opts, restated
}

// A branch cut before the scheme shares with develop an ancestor that states the former one, so the
// driver leaves the digest both re-exported in conflict whether the branch restated first or not.
// -restate in that merge states the digest of both over the ancestor's records: no re-export follows.
func TestRestateMergesABranchCutBeforeTheScheme(t *testing.T) {
	for name, restateFirst := range map[string]bool{"restated before the merge": true, "merged as recorded": false} {
		t.Run(name, func(t *testing.T) {
			opts, restated := cutBeforeTheScheme(t)
			if restateFirst {
				if err := run(restated); err != nil {
					t.Fatal(err)
				}
				mustStubGit(t, opts, "commit", "-q", "-a", "-m", "restated")
			}
			if out, err := stubGit(opts, "merge", "--no-edit", "develop"); err == nil || !strings.Contains(out, CommittedBaseline) {
				t.Fatalf("want the digest left in conflict, got %v:\n%s", err, out)
			}
			if err := run(restated); err != nil {
				t.Fatal(err)
			}
			mustStubGit(t, opts, "add", CommittedBaseline)
			mustStubGit(t, opts, "commit", "-q", "--no-edit")
			if err := checkRecorded(t, opts); err != nil {
				t.Fatalf("the restated merge does not reproduce: %v", err)
			}
			report, err := readCommitted(committedPath(opts))
			if err != nil {
				t.Fatal(err)
			}
			for _, rule := range []string{"Recorded::first", "Added::develop", "Added::ours"} {
				if _, ok := report.Roots[0].Rules[rule]; !ok {
					t.Errorf("the merged column holds no %s", rule)
				}
			}
		})
	}
}

// The ancestor's digest is restated only once the ancestor's own records verify it.
func TestRestateRefusesAMergeOverAnAncestorItsDigestDoesNotVerify(t *testing.T) {
	opts, restated := cutBeforeTheScheme(t)
	mustStubGit(t, opts, "checkout", "-q", "base")
	head, err := os.ReadFile(committedPath(opts)) // #nosec G304 -- the stub checkout's baseline
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFile(committedPath(opts), strings.Replace(string(head), `"pilotRecords": "sha256:`, `"pilotRecords": "sha256:0`, 1)); err != nil {
		t.Fatal(err)
	}
	mustStubGit(t, opts, "commit", "-q", "-a", "-m", "an edited digest")
	for _, branch := range []string{"develop", "ours"} {
		mustStubGit(t, opts, "checkout", "-q", branch)
		mustStubGit(t, opts, "merge", "-q", "-s", "ours", "--no-edit", "base")
	}
	if _, err := stubGit(opts, "merge", "--no-edit", "develop"); err == nil {
		t.Fatal("want the digest left in conflict")
	}
	if err := run(restated); err == nil || !strings.Contains(err.Error(), "moved the column") {
		t.Errorf("want the ancestor's column refused, got %v", err)
	}
}

// A baseline the developer resolved in the merge is theirs: -restate reads it as it stands and does
// not write the merge of the three commits over it.
func TestRestateLeavesABaselineResolvedInTheMerge(t *testing.T) {
	opts, restated := cutBeforeTheScheme(t)
	if err := run(restated); err != nil {
		t.Fatal(err)
	}
	mustStubGit(t, opts, "commit", "-q", "-a", "-m", "restated")
	if _, err := stubGit(opts, "merge", "--no-edit", "develop"); err == nil {
		t.Fatal("want the digest left in conflict")
	}
	mustStubGit(t, opts, "checkout", "--ours", CommittedBaseline)
	mustStubGit(t, opts, "add", CommittedBaseline)
	resolved, err := os.ReadFile(committedPath(opts)) // #nosec G304 -- the stub checkout's baseline
	if err != nil {
		t.Fatal(err)
	}
	if err := run(restated); err == nil || !strings.Contains(err.Error(), "moved the column") {
		t.Errorf("want the resolved baseline held to the merged column, got %v", err)
	}
	if after, err := os.ReadFile(committedPath(opts)); err != nil || string(after) != string(resolved) { // #nosec G304 -- the stub checkout's baseline
		t.Errorf("the resolved baseline was rewritten (%v)", err)
	}
}
