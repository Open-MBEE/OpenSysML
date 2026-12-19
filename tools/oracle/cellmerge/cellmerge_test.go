package cellmerge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func merge(t *testing.T, base, ours, theirs string) *Result {
	t.Helper()
	result, err := Merge([]byte(base), []byte(ours), []byte(theirs))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func requireConflict(t *testing.T, base, ours, theirs, reason string) {
	t.Helper()
	_, err := Merge([]byte(base), []byte(ours), []byte(theirs))
	var conflict *Conflict
	if !errors.As(err, &conflict) || !strings.Contains(conflict.Reason, reason) {
		t.Fatalf("want a conflict naming %q, got %v", reason, err)
	}
}

const records = "# rule\troot\tours\tpilot\nA::x\ttraining\t1\t9\nB::y\ttraining\t2\t9\nC::z\ttraining\t3\t9\n"

// Counts moved on neighbouring lines, which git's line merge conflicts on, merge.
func TestNeighbouringLinesMovedByEachSideMerge(t *testing.T) {
	ours := strings.Replace(records, "A::x\ttraining\t1", "A::x\ttraining\t5", 1)
	theirs := strings.Replace(records, "B::y\ttraining\t2", "B::y\ttraining\t7", 1)
	result := merge(t, records, ours, theirs)
	want := "# rule\troot\tours\tpilot\nA::x\ttraining\t5\t9\nB::y\ttraining\t7\t9\nC::z\ttraining\t3\t9\n"
	if string(result.Content) != want || len(result.Summed) != 0 {
		t.Fatalf("got %q (summed %v), want %q", result.Content, result.Summed, want)
	}
}

// One count moved by both sides takes the sum of the movements and is reported for the check.
func TestACountBothSidesMovedIsSummedAndReported(t *testing.T) {
	ours := strings.Replace(records, "B::y\ttraining\t2", "B::y\ttraining\t4", 1)
	theirs := strings.Replace(records, "B::y\ttraining\t2", "B::y\ttraining\t7", 1)
	result := merge(t, records, ours, theirs)
	if !strings.Contains(string(result.Content), "B::y\ttraining\t9\t9\n") {
		t.Fatalf("want 4 + 7 - 2 = 9, got %q", result.Content)
	}
	if len(result.Summed) != 1 || !strings.HasPrefix(result.Summed[0], "B::y\ttraining\t9") {
		t.Fatalf("summed = %v, want the one line", result.Summed)
	}
}

func TestBothSidesMovingACountAlikeIsNotSummed(t *testing.T) {
	moved := strings.Replace(records, "B::y\ttraining\t2", "B::y\ttraining\t4", 1)
	if result := merge(t, records, moved, moved); string(result.Content) != moved || len(result.Summed) != 0 {
		t.Fatalf("got %q (summed %v)", result.Content, result.Summed)
	}
}

func TestLinesAddedAndRemovedByEitherSideMerge(t *testing.T) {
	ours := strings.Replace(records, "A::x\ttraining\t1\t9\n", "", 1) + "D::w\ttraining\t4\t9\n"
	theirs := strings.Replace(records, "B::y\ttraining\t2\t9\n", "B::y\ttraining\t2\t9\nBB::n\ttraining\t8\t9\n", 1)
	result := merge(t, records, ours, theirs)
	want := "# rule\troot\tours\tpilot\nB::y\ttraining\t2\t9\nBB::n\ttraining\t8\t9\nC::z\ttraining\t3\t9\nD::w\ttraining\t4\t9\n"
	if string(result.Content) != want {
		t.Fatalf("got %q, want %q", result.Content, want)
	}
}

func TestALineOneSideRemovedAndTheOtherMovedConflicts(t *testing.T) {
	removed := strings.Replace(records, "B::y\ttraining\t2\t9\n", "", 1)
	moved := strings.Replace(records, "B::y\ttraining\t2", "B::y\ttraining\t7", 1)
	requireConflict(t, records, removed, moved, "removed")
	requireConflict(t, records, moved, removed, "removed")
}

func TestALineBothSidesAddedWithDifferentCountsConflicts(t *testing.T) {
	requireConflict(t, records, records+"D::w\ttraining\t4\t9\n", records+"D::w\ttraining\t5\t9\n", "both sides added")
}

// The same field under two parents is two cells, and the elements of a list are told apart by position.
func TestIndentedDocumentsAreAddressedUnderTheirParents(t *testing.T) {
	base := "{\n  \"ours\": {\n    \"value\": 1\n  },\n  \"pilot\": {\n    \"value\": 1\n  },\n  \"roots\": [\n    {\n      \"files\": 3\n    },\n    {\n      \"files\": 3\n    }\n  ]\n}\n"
	ours := strings.Replace(base, "\"ours\": {\n    \"value\": 1", "\"ours\": {\n    \"value\": 2", 1)
	theirs := strings.Replace(base, "\"files\": 3\n    }\n  ]", "\"files\": 8\n    }\n  ]", 1)
	want := strings.Replace(ours, "\"files\": 3\n    }\n  ]", "\"files\": 8\n    }\n  ]", 1)
	if result := merge(t, base, ours, theirs); string(result.Content) != want {
		t.Fatalf("got %s, want %s", result.Content, want)
	}
}

// Several counts on one line are cells of their own.
func TestEveryCountOfALineIsACell(t *testing.T) {
	base := "root examples: models 56, skipped 0\n  A::x: equal 5, different 1, symbol-missing 0\n"
	ours := strings.Replace(base, "equal 5", "equal 6", 1)
	theirs := strings.Replace(strings.Replace(base, "different 1", "different 0", 1), "models 56", "models 57", 1)
	want := "root examples: models 57, skipped 0\n  A::x: equal 6, different 0, symbol-missing 0\n"
	if result := merge(t, base, ours, theirs); string(result.Content) != want {
		t.Fatalf("got %q, want %q", result.Content, want)
	}
}

// A digit inside a name, a version, a date or a digest is text: only a standing count is a cell.
func TestOnlyStandingCountsAreCells(t *testing.T) {
	for raw, want := range map[string]int{
		"A01-001\tpass":                   0,
		"\"pilotTag\": \"2026-09.1\",":    0,
		"\"digest\": \"sha256:07e537e5\"": 0,
		"\"files\": 100,":                 1,
		"Feature::type\ttraining\t1\t20":  2,
		"\"recorded\": \"2026-11-15\"":    0,
		"equal 5, different 1":            2,
		"\"ratio\": 0.5,":                 0,
		"\"padded\": 007,":                0,
	} {
		if got := len(split(raw).counts); got != want {
			t.Errorf("%q: %d counts, want %d", raw, got, want)
		}
		if got := split(raw).text(); got != raw {
			t.Errorf("%q does not round-trip: %q", raw, got)
		}
	}
}

// A digest or date both sides rewrote is not a count: keeping both lines is no version of the file.
func TestTextBothSidesReplacedConflicts(t *testing.T) {
	doc := func(date string) string {
		return "{\n  \"provenance\": {\n    \"pilotJava\": \"21\",\n    \"recorded\": \"" + date + "\"\n  },\n  \"files\": 3\n}\n"
	}
	requireConflict(t, doc("2026-11-14"), doc("2026-11-15"), doc("2026-11-16"), "2026-11-14")
	requireConflict(t, "\"digest\": \"sha256:aaa\"\n", "\"digest\": \"sha256:bbb\"\n", "\"digest\": \"sha256:ccc\"\n", "sha256:aaa")
	for _, sides := range [][2]string{{"2026-11-15", "2026-11-15"}, {"2026-11-15", "2026-11-14"}, {"2026-11-14", "2026-11-16"}} {
		want := sides[0]
		if want == "2026-11-14" {
			want = sides[1]
		}
		if got := string(merge(t, doc("2026-11-14"), doc(sides[0]), doc(sides[1])).Content); got != doc(want) {
			t.Errorf("ours %s, theirs %s: got %q, want %q", sides[0], sides[1], got, doc(want))
		}
	}
}

func TestAMergeOfUnmovedVersionsIsTheFile(t *testing.T) {
	for _, content := range []string{records, strings.TrimSuffix(records, "\n"), "", "{\n  \"a\": [\n    1,\n    1\n  ]\n}\n"} {
		if result := merge(t, content, content, content); string(result.Content) != content {
			t.Errorf("got %q, want %q", result.Content, content)
		}
	}
}

// rows is the shape of an api-json differential fragment: rows whose bracketed tallies are text, not cells.
const rows = "{\n  \"rows\": {\n    \"Feature.member\": [0,14,3],\n    \"Feature.name\": [9,0,8],\n    \"Feature.nestedMetadata\": [0,0,5],\n    \"Feature.output\": [0,0,8]\n  }\n}\n"

// A row theirs rewrote after a row ours rewrote lands in its place, not after the document's end.
func TestARowRewrittenAfterARowTheOtherSideRewroteKeepsItsPlace(t *testing.T) {
	ours := strings.Replace(rows, "\"Feature.name\": [9,0,8]", "\"Feature.name\": [17,0,0]", 1)
	theirs := strings.Replace(rows, "\"Feature.nestedMetadata\": [0,0,5]", "\"Feature.nestedMetadata\": [0,0,1]", 1)
	want := strings.Replace(ours, "\"Feature.nestedMetadata\": [0,0,5]", "\"Feature.nestedMetadata\": [0,0,1]", 1)
	if got := string(merge(t, rows, ours, theirs).Content); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := string(merge(t, rows, theirs, ours).Content); got != want {
		t.Errorf("sides swapped: got %s, want %s", got, want)
	}
}

// Merged lines that are no JSON document, where both sides are one, are a conflict rather than a result.
func TestAMergeThatBreaksAJSONDocumentConflicts(t *testing.T) {
	base := "{\n  \"a\": 1,\n  \"b\": 2,\n  \"c\": 3\n}\n"
	lastRemoved := "{\n  \"a\": 1,\n  \"b\": 2\n}\n"
	oneInserted := "{\n  \"a\": 1,\n  \"b\": 2,\n  \"bb\": 9,\n  \"c\": 3\n}\n"
	requireConflict(t, base, lastRemoved, oneInserted, "no JSON document")
	requireConflict(t, base, oneInserted, lastRemoved, "no JSON document")
}

// A row both sides added with different tallies is two rows of one name, which a reader takes for the later one.
func TestARowBothSidesAddedWithDifferentTalliesConflicts(t *testing.T) {
	const name, added = "\"Feature.name\": [9,0,8],", "\n    \"Feature.named\": "
	ours := strings.Replace(rows, name, name+added+"[1,0,0],", 1)
	theirs := strings.Replace(rows, name, name+added+"[0,2,0],", 1)
	requireConflict(t, rows, ours, theirs, "a member of a JSON object twice")
	requireConflict(t, rows, theirs, ours, "a member of a JSON object twice")
	// Nor where ours rewrote the row theirs added it after.
	ours = strings.Replace(ours, "[9,0,8]", "[17,0,0]", 1)
	requireConflict(t, rows, ours, theirs, "a member of a JSON object twice")
	requireConflict(t, rows, theirs, ours, "a member of a JSON object twice")
}

// A member named twice by a side already is that side's, not the merge's.
func TestAMemberASideNamedTwiceMerges(t *testing.T) {
	twice := strings.Replace(rows, "\"Feature.output\": [0,0,8]", "\"Feature.output\": [0,0,8],\n    \"Feature.output\": [0,0,8]", 1)
	theirs := strings.Replace(twice, "[9,0,8]", "[17,0,0]", 1)
	if got := string(merge(t, twice, twice, theirs).Content); got != theirs {
		t.Errorf("got %s, want %s", got, theirs)
	}
}

// A row both sides added with the same tallies is one row, also where ours rewrote the row before it.
func TestARowBothSidesAddedAlikeIsOneRow(t *testing.T) {
	const name, added = "\"Feature.name\": [9,0,8],", "\n    \"Feature.named\": [1,0,0],"
	theirs := strings.Replace(rows, name, name+added, 1)
	for _, ours := range []string{theirs, strings.Replace(theirs, "[9,0,8]", "[17,0,0]", 1)} {
		if got := string(merge(t, rows, ours, theirs).Content); got != ours {
			t.Errorf("got %s, want %s", got, ours)
		}
		if got := string(merge(t, rows, theirs, ours).Content); got != ours {
			t.Errorf("sides swapped: got %s, want %s", got, ours)
		}
	}
}

// Rows theirs added after each of two neighbouring rows ours rewrote follow the rewritten rows, each its own.
func TestRowsAddedAfterNeighbouringRowsTheOtherSideRewroteKeepTheirPlaces(t *testing.T) {
	const name, nested = "\"Feature.name\": [9,0,8],", "\"Feature.nestedMetadata\": [0,0,5],"
	const nameX, nestedX = "\n    \"Feature.nameX\": [1,0,0],", "\n    \"Feature.nestedMetadataX\": [2,0,0],"
	rewrite := strings.NewReplacer("[9,0,8]", "[17,0,0]", "[0,0,5]", "[0,0,1]")
	ours := rewrite.Replace(rows)
	theirs := strings.NewReplacer(name, name+nameX, nested, nested+nestedX).Replace(rows)
	want := rewrite.Replace(theirs)
	if got := string(merge(t, rows, ours, theirs).Content); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := string(merge(t, rows, theirs, ours).Content); got != want {
		t.Errorf("sides swapped: got %s, want %s", got, want)
	}
}

// shapes spells rows of a name, a text and a count as the baselines do: an api-json fragment, the
// tallies of which are text, a JSON document of counts, tab-separated records and an indented report.
var shapes = map[string]func(rows []row) string{
	"api-json": func(rows []row) string {
		return "{\n  \"rows\": {\n" + list(rows, "    %q: [%q,%d]", ",") + "  }\n}\n"
	},
	"json": func(rows []row) string {
		return "{\n  \"rows\": {\n" + list(rows, "    %q: {\"root\": %q, \"equal\": %d}", ",") + "  }\n}\n"
	},
	"tsv":  func(rows []row) string { return "property\troot\tequal\n" + list(rows, "%s\t%s\t%d", "") },
	"text": func(rows []row) string { return "Feature:\n" + list(rows, "  %s (%s): equal %d", "") },
}

type row struct {
	name, root string
	equal      int
}

func list(rows []row, format, separator string) string {
	var b strings.Builder
	for i, r := range rows {
		fmt.Fprintf(&b, format, r.name, r.root, r.equal)
		if i < len(rows)-1 {
			b.WriteString(separator)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// A row both sides added alike is one row where theirs also removed the row before it, which stays removed.
func TestARowBothSidesAddedAfterARowOneRemovedIsOneRow(t *testing.T) {
	a, b, x, c := row{"A", "spec", 1}, row{"B", "spec", 2}, row{"X", "spec", 0}, row{"C", "spec", 3}
	for name, spell := range shapes {
		t.Run(name, func(t *testing.T) {
			base, ours, theirs := spell([]row{a, b, c}), spell([]row{a, b, x, c}), spell([]row{a, x, c})
			if got := string(merge(t, base, ours, theirs).Content); got != theirs {
				t.Errorf("got %s, want %s", got, theirs)
			}
			if got := string(merge(t, base, theirs, ours).Content); got != theirs {
				t.Errorf("sides swapped: got %s, want %s", got, theirs)
			}
		})
	}
}

// A row both sides added alike goes where the side that kept the rows around it has it, the other
// having removed them.
func TestARowBothSidesAddedWhereOneRemovedTheRowsAroundItIsPlacedByTheOther(t *testing.T) {
	b, d, e, x, y, z := row{"B", "spec", 1}, row{"D", "spec", 2}, row{"E", "spec", 3}, row{"X", "spec", 0}, row{"Y", "spec", 0}, row{"Z", "spec", 0}
	for name, spell := range shapes {
		t.Run(name, func(t *testing.T) {
			base, ours, theirs, want := spell([]row{b, d, e}), spell([]row{b, x, d, z, e}), spell([]row{x, y, z, e}), spell([]row{x, y, z, e})
			if got := string(merge(t, base, ours, theirs).Content); got != want {
				t.Errorf("got %s, want %s", got, want)
			}
			if got := string(merge(t, base, theirs, ours).Content); got != want {
				t.Errorf("sides swapped: got %s, want %s", got, want)
			}
		})
	}
}

// A row theirs added after a row ours rewrote follows what ours wrote, however many rows that is.
func TestARowAddedAfterRowsTheOtherSideWroteAnewFollowsThem(t *testing.T) {
	a, b, c, d, x := row{"A", "spec", 1}, row{"B", "spec", 2}, row{"C", "spec", 3}, row{"D", "spec", 4}, row{"X", "spec", 0}
	for name, spell := range shapes {
		t.Run(name, func(t *testing.T) {
			base, theirs := spell([]row{a, b, c, d}), spell([]row{a, b, x, c, d})
			for ours, want := range map[string]string{
				spell([]row{a, {"BC", "spec", 5}, d}):                       spell([]row{a, {"BC", "spec", 5}, x, d}),
				spell([]row{a, {"B1", "spec", 2}, {"B2", "spec", 2}, c, d}): spell([]row{a, {"B1", "spec", 2}, {"B2", "spec", 2}, x, c, d}),
				spell([]row{{"0", "spec", 0}, a, {"B", "spec-v2", 2}, d}):   spell([]row{{"0", "spec", 0}, a, {"B", "spec-v2", 2}, x, d}),
			} {
				if got := string(merge(t, base, ours, theirs).Content); got != want {
					t.Errorf("got %s, want %s", got, want)
				}
				if got := string(merge(t, base, theirs, ours).Content); got != want {
					t.Errorf("sides swapped: got %s, want %s", got, want)
				}
			}
		})
	}
}

// versions lists what a side can make of base: each row kept, removed, given another text or
// another count, and a row added or not before each row and after the last.
func versions(base []row, text string, count int) [][]row {
	var all [][]row
	edits := 1
	for range base {
		edits *= 4
	}
	for edit := range edits {
		for adds := range 1 << (len(base) + 1) {
			var version []row
			for i, r := range append(base[:len(base):len(base)], row{name: "Z"}) {
				if adds&(1<<i) != 0 {
					version = append(version, row{r.name + "-", text, count})
				}
				if i == len(base) {
					break
				}
				switch edit >> (2 * i) & 3 {
				case 0:
					version = append(version, r)
				case 1:
					version = append(version, row{r.name, text, r.equal})
				case 2:
					version = append(version, row{r.name, r.root, r.equal + count})
				}
			}
			all = append(all, version)
		}
	}
	return all
}

// A row both sides added before a row one of them removed stays behind the rows that side added before it.
func TestARowBothSidesAddedBeforeARowOneRemovedKeepsTheRowsBeforeIt(t *testing.T) {
	a, b, c, p, x := row{"A", "spec", 1}, row{"B", "spec", 2}, row{"C", "spec", 3}, row{"P", "spec", 0}, row{"X", "spec", 0}
	for name, spell := range shapes {
		t.Run(name, func(t *testing.T) {
			base, ours, theirs := spell([]row{a, b, c}), spell([]row{a, p, x, c}), spell([]row{a, x, b, c})
			if got := string(merge(t, base, ours, theirs).Content); got != ours {
				t.Errorf("got %s, want %s", got, ours)
			}
			if got := string(merge(t, base, theirs, ours).Content); got != ours {
				t.Errorf("sides swapped: got %s, want %s", got, ours)
			}
		})
	}
}

// A row one side added before a row the other replaced with another is in one place with that
// other, so the two come in the order of their text, as the recorders sort their rows.
func TestARowAddedBeforeARowTheOtherSideReplacedSortsWithItsReplacement(t *testing.T) {
	a, d, m, p, z := row{"A", "spec", 1}, row{"D", "spec", 0}, row{"M", "spec", 0}, row{"P", "spec", 2}, row{"Z", "spec", 3}
	for name, spell := range shapes {
		t.Run(name, func(t *testing.T) {
			base, ours, theirs, want := spell([]row{a, p, z}), spell([]row{a, m, p, z}), spell([]row{a, d, z}), spell([]row{a, d, m, z})
			if got := string(merge(t, base, ours, theirs).Content); got != want {
				t.Errorf("got %s, want %s", got, want)
			}
			if got := string(merge(t, base, theirs, ours).Content); got != want {
				t.Errorf("sides swapped: got %s, want %s", got, want)
			}
		})
	}
}

// The elements of a list are told apart by their place, so one a side adds before others shifts
// them all, and the lines that close their lists with them. That is no conflict: the list is that
// side's, with the count the other side moved elsewhere. Reduced from the merges of the pilot
// differential baseline.
func TestAListElementAddedBeforeOthersMerges(t *testing.T) {
	file := func(path string, only, both []string) string {
		members := func(name string, values []string, last bool) string {
			end := map[bool]string{false: ",", true: ""}[last]
			if len(values) == 0 {
				return fmt.Sprintf("      %q: []%s\n", name, end)
			}
			return fmt.Sprintf("      %q: [\n        %q\n      ]%s\n", name, strings.Join(values, "\",\n        \""), end)
		}
		return fmt.Sprintf("      \"path\": %q,\n", path) + members("only", only, false) + members("agreement", nil, false) + members("both", both, false) + "      \"count\": 1\n"
	}
	doc := func(total int, files ...string) string {
		return fmt.Sprintf("{\n  \"total\": %d,\n  \"files\": [\n    {\n", total) + strings.Join(files, "    },\n    {\n") + "    }\n  ]\n}\n"
	}
	a, c, d := file("a", nil, nil), file("c", nil, []string{"y"}), file("d", []string{"z"}, nil)
	added := file("b", []string{"q"}, nil)
	base, ours, theirs, want := doc(3, a, c, d), doc(3, a, added, c, d), doc(4, a, c, d), doc(4, a, added, c, d)
	if got := string(merge(t, base, ours, theirs).Content); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := string(merge(t, base, theirs, ours).Content); got != want {
		t.Errorf("sides swapped: got %s, want %s", got, want)
	}
}

// A side may repeat a row, in every shape, and the merge keeps its repeats; a row the merged lines
// had oftener than either side would be a conflict.
func TestARowASideRepeatsMergesAndOneTheMergeRepeatsIsFound(t *testing.T) {
	named := func(names ...string) []row {
		var rows []row
		for _, name := range names {
			rows = append(rows, row{name, "spec", 1})
		}
		return rows
	}
	for shape, spell := range shapes {
		base := spell(named("A", "C"))
		ours := spell(named("A", "X", "X", "C"))
		theirs := spell(named("A", "X", "C", "D"))
		want := spell(named("A", "X", "X", "C", "D"))
		for _, sides := range [][2]string{{ours, theirs}, {theirs, ours}} {
			if got := string(merge(t, base, sides[0], sides[1]).Content); got != want {
				t.Errorf("%s: got %q, want %q", shape, got, want)
			}
		}
		mine, err := parse([]byte(ours))
		if err != nil {
			t.Fatal(err)
		}
		yours, err := parse([]byte(theirs))
		if err != nil {
			t.Fatal(err)
		}
		if l, found := oftener(mine, mine, yours); found {
			t.Errorf("%s: %q is found oftener in ours than in ours", shape, l.text())
		}
		thrice, err := parse([]byte(spell(named("A", "X", "X", "X", "C"))))
		if err != nil {
			t.Fatal(err)
		}
		if _, found := oftener(thrice, mine, yours); !found {
			t.Errorf("%s: a row written three times, which the sides have twice and once, is not found", shape)
		}
	}
}

// Whatever two sides do to a short file, they merge alike whichever is ours, and a merge that is no
// conflict is a document where the sides are, has every row once, each side's rows in its order
// and no row a side removed.
func TestEveryMergeOfAShortFileIsAConflictOrSound(t *testing.T) {
	base := []row{{"B", "spec", 1}, {"D", "spec", 2}}
	for shape, spell := range shapes {
		// A row is a member of its name in JSON, and elsewhere a line of its text whatever its counts.
		names := func(content string) []string {
			lines, err := parse([]byte(content))
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, l := range lines[1:] {
				switch {
				case !strings.Contains(shape, "json"):
					names = append(names, strings.Join(l.parts, "#"))
				case strings.HasPrefix(l.text(), `    "`):
					names = append(names, name(l))
				}
			}
			return names
		}
		for _, their := range []struct {
			text  string
			count int
		}{{"ours", 7}, {"theirs", 8}} {
			for _, mine := range versions(base, "ours", 7) {
				for _, yours := range versions(base, their.text, their.count) {
					b, ours, theirs := spell(base), spell(mine), spell(yours)
					fail := func(format string, args ...any) {
						t.Helper()
						t.Fatalf("%s: base %q, ours %q, theirs %q: %s", shape, b, ours, theirs, fmt.Sprintf(format, args...))
					}
					merged, err := Merge([]byte(b), []byte(ours), []byte(theirs))
					swapped, swappedErr := Merge([]byte(b), []byte(theirs), []byte(ours))
					if (err == nil) != (swappedErr == nil) {
						fail("%v, sides swapped %v", err, swappedErr)
					}
					if err != nil {
						continue
					}
					if !bytes.Equal(merged.Content, swapped.Content) {
						fail("got %q, sides swapped %q", merged.Content, swapped.Content)
					}
					if strings.Contains(shape, "json") && (!json.Valid(merged.Content) || twiceNamed(merged.Content)) {
						fail("got %q, which is no document of members named once", merged.Content)
					}
					got := names(string(merged.Content))
					at := make(map[string]int)
					for i, name := range got {
						if _, twice := at[name]; twice {
							fail("got %q, which has %s twice", merged.Content, name)
						}
						at[name] = i
					}
					dropped := make(map[string]bool)
					for _, side := range []string{ours, theirs} {
						has := make(map[string]bool)
						last := -1
						for _, name := range names(side) {
							has[name] = true
							i, kept := at[name]
							if kept && i < last {
								fail("got %q, which moves %s", merged.Content, name)
							}
							if kept {
								last = i
							}
						}
						for _, name := range names(b) {
							dropped[name] = dropped[name] || !has[name]
						}
					}
					for _, side := range []string{ours, theirs} {
						for _, name := range names(side) {
							if _, kept := at[name]; kept == dropped[name] {
								fail("got %q, in which %s is kept: %t", merged.Content, name, kept)
							}
						}
					}
				}
			}
		}
	}
}

func TestACountMovedInAListElementBehindOneTheOtherSideAddedStaysInItsElement(t *testing.T) {
	doc := func(files ...string) string {
		return "{\n  \"files\": [\n    {\n" + strings.Join(files, "    },\n    {\n") + "    }\n  ]\n}\n"
	}
	both := func(t *testing.T, base, ours, theirs string, check func(*testing.T, *Result, error)) {
		for _, sides := range [][2]string{{ours, theirs}, {theirs, ours}} {
			result, err := Merge([]byte(base), []byte(sides[0]), []byte(sides[1]))
			check(t, result, err)
		}
	}
	t.Run("an element named by its first member", func(t *testing.T) {
		file := func(path string, count int) string {
			return fmt.Sprintf("      \"path\": %q,\n      \"count\": %d\n", path, count)
		}
		base := doc(file("a", 1), file("c", 1), file("d", 1))
		added := doc(file("a", 1), file("b", 1), file("c", 1), file("d", 1))
		moved := doc(file("a", 1), file("c", 5), file("d", 1))
		want := doc(file("a", 1), file("b", 1), file("c", 5), file("d", 1))
		both(t, base, added, moved, func(t *testing.T, result *Result, err error) {
			if err != nil {
				t.Fatal(err)
			}
			if got := string(result.Content); got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	})
	t.Run("an element named by a number", func(t *testing.T) {
		// A number is a place in what was measured, so another recording may put another
		// element under it. Each case is one row of the outcomes for such a list.
		row := func(line int, kind string, count int) string {
			return fmt.Sprintf("      \"line\": %d,\n      \"kind\": %q,\n      \"count\": %d\n", line, kind, count)
		}
		base := doc(row(25, "a", 1), row(30, "a", 5))
		for _, c := range []struct {
			name, ours, theirs string
			want               string // "" for a conflict
		}{
			{"neither side has other elements", base, doc(row(25, "a", 1), row(30, "a", 8)), doc(row(25, "a", 1), row(30, "a", 8))},
			{"one side has other elements and the other the list as it was",
				doc(row(30, "a", 1), row(35, "a", 5)), base, doc(row(30, "a", 1), row(35, "a", 5))},
			{"one side renumbers", doc(row(30, "a", 1), row(35, "a", 5)), doc(row(25, "a", 1), row(30, "a", 8)), ""},
			{"one side adds an element", doc(row(20, "b", 1), row(25, "a", 1), row(30, "a", 5)), doc(row(25, "a", 1), row(30, "a", 8)), ""},
			{"one side removes an element", doc(row(30, "a", 5)), doc(row(25, "a", 1), row(30, "a", 8)), ""},
			{"one side renumbers and the other has the same numbers otherwise",
				doc(row(30, "a", 1), row(35, "a", 5)), doc(row(30, "a", 8), row(35, "a", 5)), ""},
			{"both sides renumber alike and one moves a count",
				doc(row(30, "a", 1), row(35, "a", 5)), doc(row(30, "a", 5), row(35, "a", 5)), ""},
			{"both sides are the same, renumbered",
				doc(row(30, "a", 8), row(35, "a", 5)), doc(row(30, "a", 8), row(35, "a", 5)), doc(row(30, "a", 8), row(35, "a", 5))},
			{"both sides are the same, with an element removed", doc(row(30, "a", 8)), doc(row(30, "a", 8)), doc(row(30, "a", 8))},
			{"both sides are the same, with an element added that reads as another",
				doc(row(20, "a", 1), row(25, "a", 1), row(30, "a", 8)), doc(row(20, "a", 1), row(25, "a", 1), row(30, "a", 8)),
				doc(row(20, "a", 1), row(25, "a", 1), row(30, "a", 8))},
			{"both sides add an element that reads as no other and one moves a count",
				doc(row(20, "b", 1), row(25, "a", 1), row(30, "a", 5)), doc(row(20, "b", 1), row(25, "a", 1), row(30, "a", 8)),
				doc(row(20, "b", 1), row(25, "a", 1), row(30, "a", 8))},
			{"both sides add an element that reads as no other and move counts",
				doc(row(20, "b", 1), row(25, "a", 3), row(30, "a", 5)), doc(row(20, "b", 1), row(25, "a", 1), row(30, "a", 8)),
				doc(row(20, "b", 1), row(25, "a", 3), row(30, "a", 8))},
			{"both sides add an element that reads as another and one moves a count",
				doc(row(20, "a", 1), row(25, "a", 1), row(30, "a", 5)), doc(row(20, "a", 1), row(25, "a", 1), row(30, "a", 8)), ""},
			{"both sides add an element behind that reads as another and one moves a count",
				doc(row(25, "a", 1), row(30, "a", 5), row(35, "a", 5)), doc(row(25, "a", 1), row(30, "a", 1), row(35, "a", 5)), ""},
			{"both sides add an element behind that reads as another and move counts",
				doc(row(25, "a", 3), row(30, "a", 5), row(35, "a", 5)), doc(row(25, "a", 1), row(30, "a", 1), row(35, "a", 5)), ""},
			{"both sides add an element under one number with other counts",
				doc(row(20, "b", 1), row(25, "a", 1), row(30, "a", 5)), doc(row(20, "b", 2), row(25, "a", 1), row(30, "a", 5)), ""},
			{"the sides add other elements at one place",
				doc(row(25, "a", 1), row(26, "b", 1), row(30, "a", 5)), doc(row(25, "a", 1), row(28, "c", 1), row(30, "a", 5)), ""},
		} {
			t.Run(c.name, func(t *testing.T) {
				both(t, base, c.ours, c.theirs, func(t *testing.T, result *Result, err error) {
					switch {
					case c.want == "" && !errors.As(err, new(*Conflict)):
						t.Errorf("want a conflict, got %v", err)
					case c.want != "" && err != nil:
						t.Error(err)
					case c.want != "" && string(result.Content) != c.want:
						t.Errorf("got %s, want %s", result.Content, c.want)
					}
				})
			})
		}
	})
	t.Run("an element told by its place alone", func(t *testing.T) {
		row := func(only string, count int) string {
			return fmt.Sprintf("      \"only\": [\n        %q\n      ],\n      \"count\": %d\n", only, count)
		}
		base := doc(row("a", 1), row("c", 1), row("d", 1))
		conflicts := func(t *testing.T, _ *Result, err error) {
			var conflict *Conflict
			if !errors.As(err, &conflict) || !strings.Contains(conflict.Reason, "only its place tells from the others") {
				t.Errorf("want a conflict naming the list, got %v", err)
			}
		}
		added := doc(row("a", 1), row("b", 1), row("c", 1), row("d", 1))
		both(t, base, added, doc(row("a", 1), row("c", 5), row("d", 1)), conflicts)
		both(t, base, added, doc(row("a", 1), row("c", 1), row("d", 5)), conflicts)
		removed := doc(row("a", 1), row("d", 1))
		both(t, base, removed, doc(row("a", 1), row("c", 1), row("d", 5)), func(t *testing.T, _ *Result, err error) {
			if !errors.As(err, new(*Conflict)) {
				t.Errorf("want a conflict, got %v", err)
			}
		})
	})
	t.Run("elements of one first member", func(t *testing.T) {
		type diagnostic struct {
			path     string
			category string
			count    int
		}
		list := func(diagnostics ...diagnostic) string {
			rows := make([]string, len(diagnostics))
			for i, d := range diagnostics {
				rows[i] = fmt.Sprintf("      \"path\": %q,\n      \"category\": %q,\n      \"count\": %d\n", d.path, d.category, d.count)
			}
			return doc(rows...)
		}
		gives := func(want string) func(*testing.T, *Result, error) {
			return func(t *testing.T, result *Result, err error) {
				if err != nil {
					t.Fatal(err)
				}
				if got := string(result.Content); got != want {
					t.Errorf("got %s, want %s", got, want)
				}
			}
		}
		units, typing, other := diagnostic{"a", "units", 1}, diagnostic{"a", "typing", 1}, diagnostic{"b", "units", 1}
		syntax, moved := diagnostic{"a", "syntax", 1}, diagnostic{"a", "typing", 8}
		// Two of one path differ in their category, so each is told by its own.
		base := list(units, typing, other)
		both(t, base, list(syntax, units, typing, other), list(units, moved, other), gives(list(syntax, units, moved, other)))
		both(t, base, list(typing, other), list(units, moved, other), gives(list(moved, other)))
		// Two alike are told by their place, which stands while neither side has more or fewer of them.
		alike := list(units, units, other)
		movedSecond, movedFirst := list(units, diagnostic{"a", "units", 8}, other), list(diagnostic{"a", "units", 8}, units, other)
		both(t, alike, list(syntax, units, units, other), movedSecond,
			gives(list(syntax, units, diagnostic{"a", "units", 8}, other)))
		conflicts := func(t *testing.T, _ *Result, err error) {
			var conflict *Conflict
			if !errors.As(err, &conflict) || !strings.Contains(conflict.Reason, "only its place tells from the others") {
				t.Errorf("want a conflict naming the list, got %v", err)
			}
		}
		for _, changed := range []string{list(units, units, units, other), list(units, other)} {
			both(t, alike, changed, movedSecond, conflicts)
			both(t, alike, changed, movedFirst, conflicts)
		}
	})
}

// sum is a digest of SumScheme whose every byte is b.
func sum(b byte) string { return SumScheme + strings.Repeat(fmt.Sprintf("%02x", b), 32) }

// sumRoots is a baseline's roots, each stating a count and the digest of its records.
func sumRoots(elements int, first, second string) string {
	return fmt.Sprintf("{\n  \"roots\": [\n    {\n      \"name\": \"training\",\n      \"pilotElements\": %d,\n      \"pilotRecords\": \"%s\"\n    },\n    {\n      \"name\": \"testdata\",\n      \"pilotElements\": 7,\n      \"pilotRecords\": \"%s\"\n    }\n  ]\n}\n", elements, first, second)
}

// A digest of SumScheme both sides rewrote is the XOR of the three, under the object that states
// it; one a single side rewrote is that side's, and a count beside it merges as counts do.
func TestASumBothSidesRewroteIsTheSumOfTheirRecords(t *testing.T) {
	base := sumRoots(3, sum(0x0f), sum(0x11))
	result := merge(t, base, sumRoots(5, sum(0x3c), sum(0x11)), sumRoots(3, sum(0x55), sum(0x22)))
	if want := sumRoots(5, sum(0x0f^0x3c^0x55), sum(0x22)); string(result.Content) != want {
		t.Fatalf("got %s, want %s", result.Content, want)
	}
	if len(result.Summed) != 0 {
		t.Errorf("a merged digest is reported as a summed count: %v", result.Summed)
	}
	alike := merge(t, base, sumRoots(3, sum(0x3c), sum(0x11)), sumRoots(3, sum(0x3c), sum(0x11)))
	if want := sumRoots(3, sum(0x3c), sum(0x11)); string(alike.Content) != want {
		t.Errorf("both sides stating one digest: got %s, want %s", alike.Content, want)
	}
}

// Only a whole lower-case digest of SumScheme is a sum: any other digest both sides rewrote, one
// of another scheme or length among them, conflicts as text does.
func TestADigestOfAnotherSchemeBothSidesRewroteConflicts(t *testing.T) {
	former := func(b byte) string { return "sha256:" + strings.Repeat(fmt.Sprintf("%02x", b), 32) }
	for name, digests := range map[string][3]string{
		"another scheme":   {former(1), former(2), former(3)},
		"a restated side":  {former(1), sum(2), former(3)},
		"both restated":    {former(1), sum(2), sum(3)},
		"too short":        {sum(1)[:70], sum(2)[:70], sum(3)[:70]},
		"too long":         {sum(1) + "0", sum(2) + "0", sum(3) + "0"},
		"upper case":       {strings.ToUpper(sum(0xa1)), strings.ToUpper(sum(0xa2)), strings.ToUpper(sum(0xa3))},
		"a digit not hex":  {sum(1)[:74] + "g", sum(2)[:74] + "g", sum(3)[:74] + "g"},
		"an upper digit":   {sum(1)[:74] + "A", sum(2)[:74] + "B", sum(3)[:74] + "C"},
		"one side shorter": {sum(1), sum(2)[:70], sum(3)},
	} {
		_, err := Merge([]byte(sumRoots(3, digests[0], sum(9))), []byte(sumRoots(3, digests[1], sum(9))), []byte(sumRoots(3, digests[2], sum(9))))
		var conflict *Conflict
		if !errors.As(err, &conflict) {
			t.Errorf("%s: want a conflict, got %v", name, err)
		}
	}
}
