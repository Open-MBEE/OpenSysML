package cellmerge

import (
	"fmt"
	"strconv"
	"strings"
)

// MergeAgreement is Merge of a fixture of the element-property agreement, whose reader takes each
// row by its first field: a ratchet of class, count and clause key, or else the clauses themselves,
// of key, side and text. What Merge leaves that no recording writes is a conflict: a row twice, a
// count both sides brought to nothing, and a number in a clause that is the sum of two rewordings.
func MergeAgreement(base, ours, theirs []byte, clauses bool) (*Result, error) {
	result, err := Merge(base, ours, theirs)
	if err != nil {
		return nil, err
	}
	if clauses && len(result.Summed) > 0 {
		return nil, &Conflict{Reason: fmt.Sprintf("both sides rewrote a number of %q, each to its own", result.Summed[0])}
	}
	rows := make(map[string]bool)
	for row := range strings.SplitSeq(strings.TrimSuffix(string(result.Content), "\n"), "\n") {
		if row == "" || strings.HasPrefix(row, "#") {
			continue
		}
		fields := strings.Split(row, "\t")
		if rows[fields[0]] {
			return nil, &Conflict{Reason: fmt.Sprintf("both sides wrote a row of %s, each its own", fields[0])}
		}
		rows[fields[0]] = true
		if clauses || len(fields) < 2 {
			continue
		}
		if count, err := strconv.Atoi(fields[1]); err == nil && count <= 0 {
			return nil, &Conflict{Reason: fmt.Sprintf("the movements of both sides leave %s no disagreement, where its row goes", fields[0])}
		}
	}
	return result, nil
}
