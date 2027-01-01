package hygiene

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/asbuilt"
)

const modulePath = "github.com/Open-MBEE/OpenSysML/"

// selfModelDir holds the self-model; layers.sysml is the design and
// conformance.sysml the requirements that hold what is built to it.
const selfModelDir = "../../examples/self-model"

// conformance is the outcome of one conformance requirement over an as-built tree.
type conformance struct {
	holds bool
	// offenders is the value of the requirement's offender calculation as the prompt prints it.
	offenders string
	lines     []string
}

// evaluateConformance loads the design (layers.sysml unless another file is given), the
// requirements and the as-built package of pkgs, and evaluates every conformance requirement.
func evaluateConformance(t *testing.T, design string, pkgs []asbuilt.GoPackage) map[string]conformance {
	t.Helper()
	if design == "" {
		design = filepath.Join(selfModelDir, "layers.sysml")
	}

	built := filepath.Join(t.TempDir(), "as-built.sysml")
	if err := os.WriteFile(built, asbuilt.Render(pkgs), 0o644); err != nil {
		t.Fatal(err)
	}
	session := repl.NewSession()
	report, err := session.LoadPathsReport([]string{
		design,
		filepath.Join(selfModelDir, "conformance.sysml"),
		built,
	})
	if err != nil {
		t.Fatalf("load the self-model with the as-built package: %v", err)
	}
	if report.Errors || len(report.Found) > 0 {
		t.Fatalf("the self-model with the as-built package does not analyse cleanly:\n%s", strings.Join(report.Found, "\n"))
	}

	outcomes := map[string]conformance{}
	for _, req := range asbuilt.Requirements() {
		verdict := session.CheckRequirement(req.Name)
		if verdict.Status == repl.VerdictUnresolved {
			t.Fatalf("%s was not decided:\n%s", req.Name, strings.Join(verdict.Lines, "\n"))
		}
		offenders, err := session.Evaluate(req.Offenders)
		if err != nil {
			t.Fatalf("%s: %v", req.Offenders, err)
		}
		holds := verdict.Status == repl.VerdictHolds
		none := offenders.Value.Kind == runtime.ValNull ||
			(offenders.Value.Kind == runtime.ValSequence && offenders.Value.Sequence().Size() == 0)
		if none != holds {
			t.Fatalf("%s holds=%v, and %s = %s", req.Name, holds, req.Offenders, offenders.Text)
		}
		outcomes[req.Definition] = conformance{holds: holds, offenders: offenders.Text, lines: verdict.Lines}
	}
	return outcomes
}

// TestPackageLayering generates the as-built package from the import graph and holds it to
// the self-model's layers: every conformance requirement holds over what is built.
func TestPackageLayering(t *testing.T) {
	pkgs, err := asbuilt.List("../..")
	if err != nil {
		t.Fatal(err)
	}
	outcomes := evaluateConformance(t, "", pkgs)
	for _, req := range asbuilt.Requirements() {
		if outcome := outcomes[req.Definition]; !outcome.holds {
			t.Errorf("OpenSysMLConformance::%s is violated by %s\n  %s\n  edit examples/self-model/layers.sysml or the import: %s",
				req.Definition, outcome.offenders, strings.Join(outcome.lines, "\n  "), requirementDoc(t, req.Definition))
		}
	}
}

// TestPackageLayeringDetectsDrift drifts the import graph or the design once per requirement
// and checks that requirement, and no other, names what drifted.
func TestPackageLayeringDetectsDrift(t *testing.T) {
	pkgs, err := asbuilt.List("../..")
	if err != nil {
		t.Fatal(err)
	}
	withImport := func(importer, imported string) []asbuilt.GoPackage {
		out := append([]asbuilt.GoPackage(nil), pkgs...)
		for i := range out {
			if out[i].Path == importer {
				out[i].Imports = append(append([]string(nil), out[i].Imports...), imported)
				return out
			}
		}
		t.Fatalf("the module builds no %s", importer)
		return nil
	}
	without := func(drop func(pkg asbuilt.GoPackage, imported string) bool) []asbuilt.GoPackage {
		var out []asbuilt.GoPackage
		for _, pkg := range pkgs {
			if drop(pkg, "") {
				continue
			}
			kept := asbuilt.GoPackage{Path: pkg.Path}
			for _, imported := range pkg.Imports {
				if !drop(pkg, imported) {
					kept.Imports = append(kept.Imports, imported)
				}
			}
			out = append(out, kept)
		}
		return out
	}

	// twoLayers is the design with a package of the syntax layer named in the semantic layer too.
	twoLayers := filepath.Join(t.TempDir(), "layers.sysml")
	semantic := "part semanticLayer :> layers {\n"
	layers := readSelfModel(t, "layers.sysml")
	if strings.Count(layers, semantic) != 1 {
		t.Fatalf("layers.sysml does not declare %q once", strings.TrimSpace(semantic))
	}
	duplicated := strings.Replace(layers, semantic,
		semantic+`part 'internal/syntax/semtok' :> packages { :>> path = "internal/syntax/semtok"; }`+"\n", 1)
	if err := os.WriteFile(twoLayers, []byte(duplicated), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, violated, offender string
		design                   string
		pkgs                     []asbuilt.GoPackage
	}{
		{
			name: "a package no layer names", violated: "EveryBuiltPackageHasALayer", offender: "internal/syntax/unmodelled",
			pkgs: append(append([]asbuilt.GoPackage(nil), pkgs...), asbuilt.GoPackage{Path: "internal/syntax/unmodelled"}),
		},
		{
			name: "a package two layers name", violated: "NoPackageHasTwoLayers", offender: "internal/syntax/semtok",
			design: twoLayers, pkgs: pkgs,
		},
		{
			name: "a named package that is gone", violated: "EveryDesignedPackageIsBuilt", offender: "internal/syntax/semtok",
			pkgs: without(func(pkg asbuilt.GoPackage, imported string) bool {
				return pkg.Path == "internal/syntax/semtok" || imported == "internal/syntax/semtok"
			}),
		},
		{
			name: "an import up the layers", violated: "ImportsFollowTheLayers", offender: "internal/syntax/lexer -> internal/frontend/repl",
			pkgs: withImport("internal/syntax/lexer", "internal/frontend/repl"),
		},
		{
			name: "an import of test support", violated: "ImportsFollowTheLayers", offender: "internal/syntax/lexer -> tests/testutil/gobuild",
			pkgs: withImport("internal/syntax/lexer", "tests/testutil/gobuild"),
		},
		{
			name: "a removed import back", violated: "RemovedImportsStayRemoved", offender: "internal/frontend/repl -> internal/frontend/grpc",
			pkgs: withImport("internal/frontend/repl", "internal/frontend/grpc"),
		},
		{
			name: "a tolerated import gone", violated: "ToleratedImportsStillExist", offender: "internal/exec/runtime -> internal/workspace/envvar",
			pkgs: without(func(pkg asbuilt.GoPackage, imported string) bool {
				return pkg.Path == "internal/exec/runtime" && imported == "internal/workspace/envvar"
			}),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for definition, outcome := range evaluateConformance(t, tc.design, tc.pkgs) {
				switch {
				case definition != tc.violated && !outcome.holds:
					t.Errorf("%s is violated too, by %s", definition, outcome.offenders)
				case definition == tc.violated && outcome.holds:
					t.Errorf("%s holds", definition)
				case definition == tc.violated && !strings.Contains(outcome.offenders, `"`+tc.offender+`"`):
					t.Errorf("%s names %s, not %q", definition, outcome.offenders, tc.offender)
				}
			}
		})
	}
}

// TestPackageLayeringHoldsEveryRequirement checks the as-built package states a usage of every
// requirement conformance.sysml defines, and that each layer part is named by the path it states.
func TestPackageLayeringHoldsEveryRequirement(t *testing.T) {
	held := map[string]bool{}
	for _, req := range asbuilt.Requirements() {
		held[req.Definition] = true
	}
	text := readSelfModel(t, "conformance.sysml")
	defined := regexp.MustCompile(`(?m)^\s*requirement def (\w+)`).FindAllStringSubmatch(text, -1)
	if len(defined) == 0 {
		t.Fatal("conformance.sysml defines no requirement")
	}
	for _, m := range defined {
		if !held[m[1]] {
			t.Errorf("conformance.sysml defines %s, which tests/testutil/asbuilt does not hold the built tree to", m[1])
		}
		delete(held, m[1])
	}
	for definition := range held {
		t.Errorf("tests/testutil/asbuilt holds the built tree to %s, which conformance.sysml does not define", definition)
	}

	named := regexp.MustCompile(`part '([^']+)' :> packages \{ :>> path = "([^"]+)"; \}`).FindAllStringSubmatch(readSelfModel(t, "layers.sysml"), -1)
	if len(named) == 0 {
		t.Fatal("layers.sysml names no package")
	}
	for _, m := range named {
		if m[1] != m[2] {
			t.Errorf("layers.sysml names the part %q for the package %q", m[1], m[2])
		}
	}
}

// requirementDoc returns the documentation of a conformance requirement definition, which says what to do.
func requirementDoc(t *testing.T, definition string) string {
	t.Helper()

	m := regexp.MustCompile(`requirement def ` + definition + ` \{\s*doc /\* (.*?) \*/`).FindStringSubmatch(readSelfModel(t, "conformance.sysml"))
	if m == nil {
		t.Fatalf("conformance.sysml documents no requirement def %s", definition)
	}
	return m[1]
}

func readSelfModel(t *testing.T, name string) string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(selfModelDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
