package querytranslate

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
)

// An '&' inside a value of a where expression is part of that value, also when
// "oslc." follows it: the text is a where expression, not query parameters.
func TestParseOSLCKeepsAnAmpersandInsideAValue(t *testing.T) {
	for text, want := range map[string]string{
		`sysml:name="a&oslc.b"`:                      "a&oslc.b",
		`sysml:name="R&D& oslc.where=x"`:             "R&D& oslc.where=x",
		`sysml:name="say \"hi\"&oslc.select=y"`:      `say "hi"&oslc.select=y`,
		`sysml:name="a&oslc.b" and sysml:name="c"`:   "a&oslc.b",
		`sysml:name in ["x","a&oslc.orderBy=-name"]`: "x",
	} {
		q, err := ParseOSLC(text, nil)
		if err != nil {
			t.Errorf("ParseOSLC(%q): %v", text, err)
			continue
		}
		first := q.Where
		if all, ok := first.(Conjunction); ok {
			first = all.Terms[0]
		}
		if c, ok := first.(Comparison); !ok || c.Property != query.PropertyName || c.Values[0] != want {
			t.Errorf("ParseOSLC(%q) = %#v, want sysml:name compared with %q", text, q.Where, want)
		}
	}
}

// Parameters are still read as parameters, whichever comes first, and a
// parameter the implementation does not read is still named.
func TestParseOSLCStillReadsParametersAfterAnAmpersand(t *testing.T) {
	for _, text := range []string{
		`oslc.where=sysml%3Aname%3D%22x%22&oslc.select=sysml%3Aname`,
		`oslc.pageSize=5&oslc.where=sysml%3Aname%3D%22x%22&oslc.select=sysml%3Aname`,
	} {
		q, err := ParseOSLC(text, nil)
		if err != nil {
			t.Errorf("ParseOSLC(%q): %v", text, err)
			continue
		}
		if _, ok := q.Where.(Comparison); !ok || len(q.Select) != 1 {
			t.Errorf("ParseOSLC(%q) read the filter %#v and %d selections, want one comparison and one selection", text, q.Where, len(q.Select))
		}
	}
	_, err := ParseOSLC(`sysml:name="x"&oslc.bogus=1`, nil)
	kindOf(t, err, ErrMalformed)
}
