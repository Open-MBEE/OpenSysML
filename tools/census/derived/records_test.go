package derived

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordsRoundTripThroughTheCommittedLayout(t *testing.T) {
	report := &Report{Roots: []RootReport{
		{Name: "training", Dir: "a", Files: 2, Rules: map[string]RuleCounts{
			"Usage::nestedPart": {Ours: Counts{Carriers: 5, Value: 3, Empty: 2}, Pilot: Counts{Carriers: 5, Value: 3, Empty: 1, Nondeterministic: 1}},
			"Feature::type":     {Ours: Counts{Carriers: 1, NotDerived: 1}, Pilot: Counts{Carriers: 1, Value: 1}},
		}},
		{Name: "examples", Dir: "b", Files: 1, Rules: map[string]RuleCounts{
			"Feature::type": {Ours: Counts{Carriers: 7, Value: 7}, Pilot: Counts{Carriers: 7, Value: 7}},
		}},
	}}
	encoded := string(encodeRecords(report))
	lines := strings.Split(strings.TrimSpace(encoded), "\n")
	var records []string
	for _, line := range lines {
		if !strings.HasPrefix(line, "#") {
			records = append(records, line)
		}
	}
	want := []string{
		"Feature::type\ttraining\t1\t0\t0\t1\t1\t1\t0\t0\t0",
		"Usage::nestedPart\ttraining\t5\t3\t2\t0\t5\t3\t1\t0\t1",
		"Feature::type\texamples\t7\t7\t0\t0\t7\t7\t0\t0\t0",
	}
	if strings.Join(records, "\n") != strings.Join(want, "\n") {
		t.Fatalf("records:\n%s\nwant:\n%s", strings.Join(records, "\n"), strings.Join(want, "\n"))
	}
	head, err := committedHeader(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(head), `"rules"`) || strings.Contains(string(head), `"totals"`) || strings.Contains(string(head), `"summary"`) {
		t.Errorf("header carries what the records or the reader derive:\n%s", head)
	}
	decoded := Report{Roots: []RootReport{{Name: "training"}, {Name: "examples"}}}
	if err := decodeRecords([]byte(encoded), &decoded); err != nil {
		t.Fatal(err)
	}
	for i, root := range report.Roots {
		for name, counts := range root.Rules {
			if decoded.Roots[i].Rules[name] != counts {
				t.Errorf("%s %s decoded as %+v, want %+v", root.Name, name, decoded.Roots[i].Rules[name], counts)
			}
		}
		if len(decoded.Roots[i].Rules) != len(root.Rules) {
			t.Errorf("%s decoded %d rules, want %d", root.Name, len(decoded.Roots[i].Rules), len(root.Rules))
		}
	}
	if err := decodeRecords([]byte("Feature::type\tunknown\t1\t0\t0\t0\t1\t0\t0\t0\t0\n"), &decoded); err == nil {
		t.Error("a record naming a root the header lacks decoded")
	}
	if err := decodeRecords([]byte("Feature::type\ttraining\t1\t0\t0\t0\t1\t0\t0\t0\n"), &decoded); err == nil {
		t.Error("a record without the pilot's nondeterministic count decoded")
	}
	if err := decodeRecords([]byte("Feature::type\ttraining\t1\n"), &decoded); err == nil {
		t.Error("a short record decoded")
	}
}

func TestRecordsReproduceNamesTheRecordsThatMoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records.tsv")
	committed := "# header\nA::x\ttraining\t1\t1\t0\t0\t1\t1\t0\t0\nB::y\ttraining\t2\t2\t0\t0\t2\t2\t0\t0\nC::z\ttraining\t3\t3\t0\t0\t3\t3\t0\t0\n"
	if err := writeFile(path, committed); err != nil {
		t.Fatal(err)
	}
	if err := recordsReproduce(path, []byte(committed)); err != nil {
		t.Fatalf("identical records do not reproduce: %v", err)
	}
	fresh := "# header\nA::x\ttraining\t1\t1\t0\t0\t1\t1\t0\t0\nB::y\ttraining\t2\t1\t1\t0\t2\t2\t0\t0\nD::w\ttraining\t4\t4\t0\t0\t4\t4\t0\t0\n"
	err := recordsReproduce(path, []byte(fresh))
	if err == nil {
		t.Fatal("moved records reproduce")
	}
	for _, want := range []string{"B::y\ttraining\t2\t1\t1\t0", "D::w\ttraining", "gone: C::z\ttraining", refreshCommand} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "A::x") {
		t.Errorf("error names an unmoved record:\n%v", err)
	}
	reordered := "# header\nB::y\ttraining\t2\t2\t0\t0\t2\t2\t0\t0\nA::x\ttraining\t1\t1\t0\t0\t1\t1\t0\t0\nC::z\ttraining\t3\t3\t0\t0\t3\t3\t0\t0\n"
	if err := recordsReproduce(path, []byte(reordered)); err == nil || !strings.Contains(err.Error(), "another order") {
		t.Errorf("the same records in another order: %v", err)
	}
}

// The records are written root by root, each under a line naming it, and by rule within a root.
func TestRecordsAreOrderedByRootThenRule(t *testing.T) {
	report := &Report{Roots: []RootReport{
		{Name: "training", Rules: map[string]RuleCounts{"B::y": {}, "A::x": {}}},
		{Name: "unmeasured"},
		{Name: "examples", Rules: map[string]RuleCounts{"C::z": {}, "A::x": {}}},
	}}
	var got []string
	for _, line := range strings.Split(strings.TrimPrefix(string(encodeRecords(report)), recordsHeader), "\n") {
		if fields := strings.Split(line, "\t"); len(fields) > 1 {
			line = fields[0] + " " + fields[1]
		}
		got = append(got, line)
	}
	want := []string{"# training", "A::x training", "B::y training", "# examples", "A::x examples", "C::z examples", ""}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Two branches that each move every count of a different root merge as plain text, which is how
// GitHub's merge queue merges them: no line one rewrote neighbours a line the other rewrote.
func TestBranchesMovingDifferentRootsMergeAsPlainText(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	version := func(moved string) string {
		report := &Report{}
		for _, root := range []string{"training", "testdata", "examples"} {
			rules := map[string]RuleCounts{}
			for _, rule := range []string{"A::x", "B::y", "C::z"} {
				counts := RuleCounts{Ours: Counts{Carriers: 4, Value: 4}, Pilot: Counts{Carriers: 4, Value: 4}}
				if root == moved {
					counts.Ours.Value, counts.Pilot.Value = 5, 5
				}
				rules[rule] = counts
			}
			report.Roots = append(report.Roots, RootReport{Name: root, Rules: rules})
		}
		path := filepath.Join(t.TempDir(), "records.tsv")
		if err := os.WriteFile(path, encodeRecords(report), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	base, ours, theirs := version(""), version("testdata"), version("examples")
	merged, err := exec.Command("git", "merge-file", "-p", ours, base, theirs).Output() // #nosec G204 -- a fixed git subcommand over the test's own files
	if err != nil {
		t.Fatalf("the plain-text merge conflicts: %v\n%s", err, merged)
	}
	decoded := Report{Roots: []RootReport{{Name: "training"}, {Name: "testdata"}, {Name: "examples"}}}
	if err := decodeRecords(merged, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, root := range decoded.Roots {
		for rule, counts := range root.Rules {
			if want := map[bool]int{false: 4, true: 5}[root.Name != "training"]; counts.Ours.Value != want || counts.Pilot.Value != want {
				t.Errorf("%s %s merged as %+v, want the value %d on both sides", rule, root.Name, counts, want)
			}
		}
		if len(root.Rules) != 3 {
			t.Errorf("%s merged with %d rules, want 3", root.Name, len(root.Rules))
		}
	}
}
