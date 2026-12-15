package export_test

import (
	"testing"
)

// TestSequenceOfThreeNestsItsCommaOperator pins `(a, b, c)` as the binary `,` of a and the `,`
// of b and c (KerML 8.2.5.8.2), read back in one pair of parentheses with and without source text.
func TestSequenceOfThreeNestsItsCommaOperator(t *testing.T) {
	t.Parallel()
	src := `package S {
    attribute s = (1, 2, 3);
    attribute n = (1, (2, 3));
    attribute f = (1, 2, 3, 4);
}
`
	turtle := roundTripsExactly(t, src)
	if back := toNotation(t, withoutSourceText(t, turtle)); back != src {
		t.Errorf("without source text the notation reads back as:\n%s", back)
	}
	commas := 0
	for id, element := range apiJSONOf(t, src) {
		if element["@type"] != "OperatorExpression" || element["operator"] != "," {
			continue
		}
		commas++
		if arguments, _ := element["argument"].([]any); len(arguments) != 2 {
			t.Errorf("the `,` %s has %d arguments, want 2", id, len(arguments))
		}
	}
	if commas != 7 {
		t.Errorf("%d `,` operator expressions, want 7", commas)
	}
}
