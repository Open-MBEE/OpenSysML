package fmi

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	execfmi "github.com/Open-MBEE/OpenSysML/internal/exec/fmi"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

var update = flag.Bool("update", false, "rewrite the golden files from the current import")

// notationOf parses the fixture's model description and imports it.
func notationOf(t *testing.T, fixture string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "exec", "fmi", "testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	d, err := execfmi.ParseModelDescription(data)
	if err != nil {
		t.Fatalf("ParseModelDescription: %v", err)
	}
	out, err := Notation(d, Options{URI: "file:///opt/fmus/" + strings.TrimSuffix(fixture, ".xml") + ".fmu"})
	if err != nil {
		t.Fatalf("Notation: %v", err)
	}
	return out
}

func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the import output (run with -update after reviewing):\n%s", path, got)
	}
}

func TestGoldenNotationFMI1(t *testing.T) {
	checkGolden(t, "testdata/legacy-1.0.golden.sysml", notationOf(t, "legacy-1.0.xml"))
}

func TestGoldenNotationFMI2(t *testing.T) {
	checkGolden(t, "testdata/bouncingball-2.0.golden.sysml", notationOf(t, "bouncingball-2.0.xml"))
}

func TestGoldenNotationFMI3(t *testing.T) {
	checkGolden(t, "testdata/mixed-3.0.golden.sysml", notationOf(t, "mixed-3.0.xml"))
}

// TestImportedNotationAnalysesClean: the notation the importer writes must
// survive the workspace's own checks against the bundled standard library.
func TestImportedNotationAnalysesClean(t *testing.T) {
	for _, fixture := range []string{"legacy-1.0.xml", "bouncingball-2.0.xml", "mixed-3.0.xml"} {
		t.Run(fixture, func(t *testing.T) {
			ws := model.NewWorkspace()
			name := fixture + ".sysml"
			ws.Open(name, notationOf(t, fixture), 1)
			var errs []string
			for _, d := range ws.Diagnostics(name) {
				if d.Severity == diag.SeverityError {
					errs = append(errs, fmt.Sprint(d))
				}
			}
			if len(errs) > 0 {
				t.Errorf("imported notation has %d error(s): %v", len(errs), errs)
			}
		})
	}
}

func TestNotationRequiresURI(t *testing.T) {
	d := &execfmi.Description{ModelName: "X"}
	if _, err := Notation(d, Options{}); err == nil {
		t.Fatal("a missing URI must fail")
	}
}

// TestNamingCollisions covers the identifier rules: sanitizing, keyword names,
// and a model variable colliding with a reserved experiment name.
func TestNamingCollisions(t *testing.T) {
	d := &execfmi.Description{
		FMIVersion: execfmi.Version2,
		ModelName:  "2-stroke",
		Variables: []execfmi.Variable{
			{Name: "in", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal},
			{Name: "stopTime", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal},
			{Name: "weird-name", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal},
			{Name: "weird_name", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal},
			{Name: "h", Causality: execfmi.CausalityOutput, Kind: execfmi.KindReal},
		},
	}
	out, err := Notation(d, Options{URI: "file:///x.fmu"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{
		"package _2_stroke", "calc def _2_stroke",
		"in in_ : Real[1]", "in stopTime_2 : Real[1]", "in weird_name : Real[1]", "in weird_name_2 : Real[1]",
		"in stopTime : Real[1]", // the reserved experiment parameter claims its name first
	} {
		if !bytes.Contains([]byte(text), []byte(want)) {
			t.Errorf("notation lacks %q:\n%s", want, text)
		}
	}
}

// TestNoOutputsReturnsTime: an FMU with no output still yields a result.
func TestNoOutputsReturnsTime(t *testing.T) {
	d := &execfmi.Description{FMIVersion: execfmi.Version2, ModelName: "Empty"}
	out, err := Notation(d, Options{URI: "file:///x.fmu"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(`return time : Real[1] { @ToolVariable { name = "fmi:time"; } }`)) {
		t.Errorf("notation lacks the fmi:time return:\n%s", out)
	}
}

// TestSkipsDocumented: structural parameters, arrays and unsupported kinds are
// skipped with a comment rather than imported.
func TestSkipsDocumented(t *testing.T) {
	d := &execfmi.Description{
		FMIVersion: execfmi.Version3,
		ModelName:  "Mixed",
		Variables: []execfmi.Variable{
			{Name: "n", Causality: execfmi.CausalityStructuralParameter, Kind: execfmi.KindInteger},
			{Name: "grid", Causality: execfmi.CausalityOutput, Kind: execfmi.KindReal,
				Dimensions: []execfmi.Dimension{{HasVR: true, ValueReference: 5}}},
			{Name: "tick", Causality: execfmi.CausalityInput, Kind: execfmi.KindClock},
			{Name: "blob", Causality: execfmi.CausalityLocal, Kind: execfmi.KindBinary},
			{Name: "y", Causality: execfmi.CausalityOutput, Kind: execfmi.KindReal},
		},
	}
	out, err := Notation(d, Options{URI: "file:///x.fmu"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{
		"// structural parameter n not imported",
		"// array grid with a structural dimension not imported",
		"// tick Clock not imported",
		"return y : Real[1]",
	} {
		if !bytes.Contains([]byte(text), []byte(want)) {
			t.Errorf("notation lacks %q:\n%s", want, text)
		}
	}
}

// TestLineCommentsHoldNoLineTerminator: a model identifier, name, unit or description
// with a line terminator stays inside its `//` comment and declares nothing.
func TestLineCommentsHoldNoLineTerminator(t *testing.T) {
	for _, nl := range []string{"\n", "\r", "\r\n", "\u2028", "\u2029", "\u0085", "\v", "\f"} {
		inject := nl + "part def Injected {}" + nl
		d := &execfmi.Description{
			FMIVersion:   execfmi.Version3,
			ModelName:    "Hostile",
			CoSimulation: &execfmi.Interface{ModelIdentifier: "x" + inject},
			Variables: []execfmi.Variable{
				{Name: "n" + inject, Causality: execfmi.CausalityStructuralParameter, Kind: execfmi.KindInteger},
				{Name: "u", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal, Unit: "m" + inject, Description: "d" + inject},
				{Name: "y", Causality: execfmi.CausalityOutput, Kind: execfmi.KindReal, Description: "out" + inject},
			},
		}
		out, err := Notation(d, Options{URI: "file:///x.fmu"})
		if err != nil {
			t.Fatal(err)
		}
		injected := 0
		for _, line := range strings.FieldsFunc(string(out), func(r rune) bool { return strings.ContainsRune("\n\r\v\f\u0085\u2028\u2029", r) }) {
			if before, _, found := strings.Cut(line, "part def Injected"); found {
				injected++
				if !strings.Contains(before, "//") {
					t.Errorf("%q: the injected text is outside a comment: %q", nl, line)
				}
			}
		}
		if injected == 0 {
			t.Errorf("%q: the hostile text is not in the notation at all:\n%s", nl, out)
		}
	}
}
