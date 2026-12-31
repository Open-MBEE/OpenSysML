//go:build review_repro

package translate_repro_test

import (
	"strings"
	"testing"

	execfmi "github.com/Open-MBEE/OpenSysML/internal/exec/fmi"
	tfmi "github.com/Open-MBEE/OpenSysML/internal/translate/fmi"
)

// fmi.Notation copies a variable's start attribute into the generated SysML
// unbounded for Integer/Enumeration variables (and for a Real that ParseFloat
// rejects). A modelDescription.xml start attribute with a newline injects
// declarations into the generated calc def.
func TestFMIStartTextInjectsNotation(t *testing.T) {
	d := &execfmi.Description{
		FMIVersion: "3.0",
		ModelName:  "M",
		Variables: []execfmi.Variable{{
			Name:      "n",
			Kind:      execfmi.KindInteger,
			Causality: execfmi.CausalityInput,
			HasStart:  true,
			Start:     "0\n\t\tattribute injected : Integer = 1",
		}},
	}
	out, err := tfmi.Notation(d, tfmi.Options{URI: "file:///x.fmu"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "\n\t\tattribute injected") {
		t.Fatalf("unvalidated FMI start text injected raw notation:\n%s", out)
	}
}
