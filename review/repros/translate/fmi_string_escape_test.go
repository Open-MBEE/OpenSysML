//go:build review_repro

package translate_repro_test

import (
	"strings"
	"testing"

	execfmi "github.com/Open-MBEE/OpenSysML/internal/exec/fmi"
	tfmi "github.com/Open-MBEE/OpenSysML/internal/translate/fmi"
)

// fmi.Notation writes String literals with Go's strconv.Quote, whose \a, \v,
// \xNN and \uXXXX escapes are not all escapes of KerML string literals; the
// reader keeps the letter/x/u text instead of the value, or flags BadEscape.
func TestFMIStringStartIsNotGoQuoted(t *testing.T) {
	d := &execfmi.Description{
		FMIVersion: "3.0",
		ModelName:  "M",
		Variables: []execfmi.Variable{{
			Name:      "label",
			Kind:      execfmi.KindString,
			Causality: execfmi.CausalityInput,
			HasStart:  true,
			Start:     "a\u2028b\x01c",
		}},
	}
	out, err := tfmi.Notation(d, tfmi.Options{URI: "file:///x.fmu"})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("notation:\n%s", out)
	if strings.Contains(string(out), `\u2028`) || strings.Contains(string(out), `\x01`) {
		t.Fatalf("FMI notation used Go-only escapes in a KerML string literal")
	}
}
