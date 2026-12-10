package cellmerge

import (
	"errors"
	"strings"
	"testing"
)

// agreement is a ratchet of tests/corpus/testdata/element_properties_agreement as its recorder
// writes it: a header, then class, count and clause key, sorted by class.
const agreement = "# value disagreements, counted per metamodel property.\n" +
	"# Tab-separated: class, count, key of the clause in clauses.txt\n" +
	"ActionUsage::type\t275\tsymbol-19\n" +
	"Feature::type\t7281\tsymbol-19\n" +
	"ItemUsage::definition\t47\tsymbol-37\n" +
	"ItemUsage::type\t47\tsymbol-19\n" +
	"PartUsage::type\t155\t?\n"

func mergeAgreement(t *testing.T, base, ours, theirs string, ofClauses bool) *Result {
	t.Helper()
	result, err := MergeAgreement([]byte(base), []byte(ours), []byte(theirs), ofClauses)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func requireAgreementConflict(t *testing.T, base, ours, theirs string, ofClauses bool, reason string) {
	t.Helper()
	for _, sides := range [][2]string{{ours, theirs}, {theirs, ours}} {
		_, err := MergeAgreement([]byte(base), []byte(sides[0]), []byte(sides[1]), ofClauses)
		var conflict *Conflict
		if !errors.As(err, &conflict) || !strings.Contains(conflict.Reason, reason) {
			t.Fatalf("got %v, want a conflict naming %q", err, reason)
		}
	}
}

func agreementWith(replacements ...string) string {
	return strings.NewReplacer(replacements...).Replace(agreement)
}

// Two branches that each move, add or drop rows of their own merge to what one recording of both writes.
func TestAgreementRowsEachSideMovedMerge(t *testing.T) {
	for _, c := range []struct{ name, ours, theirs, want string }{
		{
			"counts of neighbouring rows",
			agreementWith("Feature::type\t7281", "Feature::type\t7269"),
			agreementWith("ItemUsage::definition\t47", "ItemUsage::definition\t56"),
			agreementWith("Feature::type\t7281", "Feature::type\t7269", "ItemUsage::definition\t47", "ItemUsage::definition\t56"),
		},
		{
			"a row added beside a row the other side moved",
			agreementWith("Feature::type\t7281", "Feature::type\t7269"),
			agreementWith("ItemUsage::definition\t", "Flow::type\t3\tsymbol-19\nItemUsage::definition\t"),
			agreementWith("Feature::type\t7281", "Feature::type\t7269", "ItemUsage::definition\t", "Flow::type\t3\tsymbol-19\nItemUsage::definition\t"),
		},
		{
			"rows both sides added in one place sort by class",
			agreementWith("ItemUsage::definition\t", "FlowUsage::type\t1\t?\nItemUsage::definition\t"),
			agreementWith("ItemUsage::definition\t", "Flow::type\t3\tsymbol-19\nItemUsage::definition\t"),
			agreementWith("ItemUsage::definition\t", "Flow::type\t3\tsymbol-19\nFlowUsage::type\t1\t?\nItemUsage::definition\t"),
		},
		{
			"a row that no longer differs beside a row the other side moved",
			agreementWith("ItemUsage::definition\t47\tsymbol-37\n", ""),
			agreementWith("ItemUsage::type\t47", "ItemUsage::type\t40"),
			agreementWith("ItemUsage::definition\t47\tsymbol-37\n", "", "ItemUsage::type\t47", "ItemUsage::type\t40"),
		},
		{
			"a clause keyed on a row beside a row the other side moved",
			agreementWith("PartUsage::type\t155\t?", "PartUsage::type\t155\tsymbol-88"),
			agreementWith("ItemUsage::type\t47", "ItemUsage::type\t40"),
			agreementWith("PartUsage::type\t155\t?", "PartUsage::type\t155\tsymbol-88", "ItemUsage::type\t47", "ItemUsage::type\t40"),
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, sides := range [][2]string{{c.ours, c.theirs}, {c.theirs, c.ours}} {
				result := merge(t, agreement, sides[0], sides[1])
				if string(result.Content) != c.want || len(result.Summed) != 0 {
					t.Fatalf("got %q (summed %v), want %q", result.Content, result.Summed, c.want)
				}
			}
		})
	}
}

// One row's count moved by both sides is summed and reported: the ratchet's check decides whether it stands.
func TestAnAgreementCountBothSidesMovedIsSummedAndReported(t *testing.T) {
	ours := agreementWith("ItemUsage::type\t47", "ItemUsage::type\t56")
	theirs := agreementWith("ItemUsage::type\t47", "ItemUsage::type\t40")
	result := merge(t, agreement, ours, theirs)
	if want := agreementWith("ItemUsage::type\t47", "ItemUsage::type\t49"); string(result.Content) != want {
		t.Fatalf("got %q, want %q", result.Content, want)
	}
	if len(result.Summed) != 1 || result.Summed[0] != "ItemUsage::type\t49\tsymbol-19" {
		t.Fatalf("summed = %q, want the one row", result.Summed)
	}
}

// The merge cannot tell one movement both sides took from two movements that end alike: the count
// stays below the cases of both, which the ratchet's check fails until the row is re-recorded.
func TestAnAgreementCountBothSidesMovedAlikeIsNotSummed(t *testing.T) {
	moved := agreementWith("ItemUsage::type\t47", "ItemUsage::type\t49")
	if result := merge(t, agreement, moved, moved); string(result.Content) != moved || len(result.Summed) != 0 {
		t.Fatalf("got %q (summed %v), want each side's 49, where two cases a side are 51", result.Content, result.Summed)
	}
}

// A sum is the count only where the movements are of different cases: a fix on one side that also
// covers the cases the other side added leaves it too high, which the check passes, and it is reported.
func TestAnAgreementSumOfAFixAndNewCasesIsReported(t *testing.T) {
	added := agreementWith("Feature::type\t7281", "Feature::type\t7339")
	fixed := agreementWith("Feature::type\t7281", "Feature::type\t6465")
	result := merge(t, agreement, added, fixed)
	if want := agreementWith("Feature::type\t7281", "Feature::type\t6523"); string(result.Content) != want {
		t.Fatalf("got %q, want %q: 58 above the 6465 a fix covering the added cases leaves", result.Content, want)
	}
	if len(result.Summed) != 1 || result.Summed[0] != "Feature::type\t6523\tsymbol-19" {
		t.Fatalf("summed = %q, want the one row", result.Summed)
	}
}

// What two branches did to one row, other than moving its count, is a conflict.
func TestAgreementRowsBothSidesChangedConflict(t *testing.T) {
	for _, c := range []struct{ name, ours, theirs, reason string }{
		{
			"dropped by one side, its count moved by the other",
			agreementWith("ItemUsage::type\t47\tsymbol-19\n", ""),
			agreementWith("ItemUsage::type\t47", "ItemUsage::type\t40"),
			"removed",
		},
		{
			"keyed by one side, its count moved by the other",
			agreementWith("PartUsage::type\t155\t?", "PartUsage::type\t155\tsymbol-88"),
			agreementWith("PartUsage::type\t155", "PartUsage::type\t150"),
			"removed",
		},
		{
			"keyed by each side to another clause",
			agreementWith("PartUsage::type\t155\t?", "PartUsage::type\t155\tsymbol-88"),
			agreementWith("PartUsage::type\t155\t?", "PartUsage::type\t155\texport-71"),
			"each with its own text",
		},
		{
			"added by each side with another count",
			agreementWith("ItemUsage::definition\t", "Flow::type\t3\tsymbol-19\nItemUsage::definition\t"),
			agreementWith("ItemUsage::definition\t", "Flow::type\t5\tsymbol-19\nItemUsage::definition\t"),
			"different counts",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			requireConflict(t, agreement, c.ours, c.theirs, c.reason)
			requireConflict(t, agreement, c.theirs, c.ours, c.reason)
		})
	}
}

// clauses is the adjudications the rows are keyed to: key, side, clause.
const clauses = "# Tab-separated: key, the side that is correct, the clause it rests on.\n" +
	"export-01\texport\tKerML 8.3.3.3.5 Feature::type of a chained endpoint\n" +
	"symbol-19\tsymbol\tKerML 8.3.3.1.10 Type::feature, 2 of them inherited\n"

func TestAgreementClausesEachSideAddedMerge(t *testing.T) {
	ours := clauses + "symbol-88\tsymbol\tSysML 8.3.6.4 Usage::definition\n"
	theirs := clauses + "export-71\texport\tKerML 8.3.2.1 Element::owner\n"
	want := clauses + "export-71\texport\tKerML 8.3.2.1 Element::owner\nsymbol-88\tsymbol\tSysML 8.3.6.4 Usage::definition\n"
	for _, sides := range [][2]string{{ours, theirs}, {theirs, ours}} {
		if result := merge(t, clauses, sides[0], sides[1]); string(result.Content) != want {
			t.Fatalf("got %q, want %q", result.Content, want)
		}
	}
}

func TestAnAgreementClauseBothSidesRewordedConflicts(t *testing.T) {
	ours := strings.Replace(clauses, "chained endpoint", "chained end", 1)
	theirs := strings.Replace(clauses, "chained endpoint", "conjugated endpoint", 1)
	requireConflict(t, clauses, ours, theirs, "each with its own text")
}

// What merges cell by cell into a file no recording writes is a conflict of the agreement, as
// its reader fails on it: a row twice, a row with no disagreement left, a number neither side wrote.
func TestAgreementMergesNoRecordingWritesConflict(t *testing.T) {
	t.Run("a class each side added under another clause", func(t *testing.T) {
		ours := agreementWith("ItemUsage::definition\t", "Flow::type\t3\tsymbol-19\nItemUsage::definition\t")
		theirs := agreementWith("ItemUsage::definition\t", "Flow::type\t3\texport-71\nItemUsage::definition\t")
		requireAgreementConflict(t, agreement, ours, theirs, false, "a row of Flow::type")
	})
	t.Run("a clause each side added under one key", func(t *testing.T) {
		ours := clauses + "symbol-88\tsymbol\tSysML 8.3.6.4 Usage::definition\n"
		theirs := clauses + "symbol-88\tsymbol\tKerML 8.3.2.1 Element::owner\n"
		requireAgreementConflict(t, clauses, ours, theirs, true, "a row of symbol-88")
	})
	t.Run("a count the fixes of both sides bring to nothing", func(t *testing.T) {
		ours := agreementWith("ItemUsage::type\t47", "ItemUsage::type\t20")
		theirs := agreementWith("ItemUsage::type\t47", "ItemUsage::type\t27")
		requireAgreementConflict(t, agreement, ours, theirs, false, "leave ItemUsage::type no disagreement")
	})
	t.Run("a number of a clause each side rewrote", func(t *testing.T) {
		ours := strings.Replace(clauses, "2 of them", "3 of them", 1)
		theirs := strings.Replace(clauses, "2 of them", "5 of them", 1)
		requireAgreementConflict(t, clauses, ours, theirs, true, "rewrote a number")
	})
}

// The rows of the agreement merge as any count baseline's where the result is one a recording writes.
func TestAgreementMergesARecordingWritesStand(t *testing.T) {
	ours := agreementWith("ItemUsage::type\t47", "ItemUsage::type\t56")
	theirs := agreementWith("ItemUsage::type\t47", "ItemUsage::type\t40")
	if result := mergeAgreement(t, agreement, ours, theirs, false); string(result.Content) != agreementWith("ItemUsage::type\t47", "ItemUsage::type\t49") {
		t.Fatalf("got %q, want the sum of 49", result.Content)
	}
	reworded := strings.Replace(clauses, "2 of them", "3 of them", 1)
	added := clauses + "symbol-88\tsymbol\tSysML 8.3.6.4 Usage::definition\n"
	if result := mergeAgreement(t, clauses, reworded, added, true); string(result.Content) != reworded+"symbol-88\tsymbol\tSysML 8.3.6.4 Usage::definition\n" {
		t.Fatalf("got %q, want the rewording and the added clause", result.Content)
	}
}
