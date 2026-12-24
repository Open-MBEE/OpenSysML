package solve

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

// verifiedBackends are the backend versions the extension is supported against:
// the ones the gates run, which the compliance page and the install guide state.
var verifiedBackends = map[string]string{"z3": "4.8.12", "cvc5": "1.3.4"}

// bundledZ3 is the z3 release the Windows MSI installs, which the solving
// suites were run against on Windows and the compliance page states as such.
const bundledZ3 = "5.1.0"

// verifiedVersions are the versions of a backend supported on an operating
// system: the gated one, and on Windows the z3 the MSI bundles.
func verifiedVersions(name, goos string) []string {
	gated, ok := verifiedBackends[name]
	if !ok {
		return nil
	}
	if name == "z3" && goos == "windows" {
		return []string{gated, bundledZ3}
	}
	return []string{gated}
}

var backendVersionPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)

// backendVersion asks an executable for its version, the first x.y.z it prints.
func backendVersion(t *testing.T, path string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output() // #nosec G204 -- the solver the test was pointed at
	if err != nil {
		t.Fatalf("%s --version: %v", path, err)
	}
	version := backendVersionPattern.FindString(string(out))
	if version == "" {
		t.Fatalf("%s --version states no version: %q", path, out)
	}
	return version
}

// TestPortabilityBackendIsAVerifiedVersion: where a solver is mandatory the gates
// must run the version the support statement names, so the statement is evidence.
func TestPortabilityBackendIsAVerifiedVersion(t *testing.T) {
	solver := requireSolver(t)
	want := verifiedVersions(solver.Name, runtime.GOOS)
	if len(want) == 0 {
		if testgate.Required(solverRequiredEnv) {
			t.Fatalf("%s is not a verified backend: a run that requires a solver must use z3 or cvc5", solver.Name)
		}
		t.Skipf("%s is not a verified backend, so no version of it is promised", solver.Name)
	}
	got := backendVersion(t, solver.Path)
	if slices.Contains(want, got) {
		return
	}
	if testgate.Required(solverRequiredEnv) {
		t.Fatalf("%s is %s, but the supported versions here are %s: install one, or move verifiedBackends and the support statement together", solver.Name, got, strings.Join(want, ", "))
	}
	t.Logf("%s is %s, not the verified %s: the solver gates ran against an unverified version", solver.Name, got, strings.Join(want, ", "))
}

// statedBackends is the header row each page states support under: the cells a
// reader takes the versions from, so a version elsewhere on the page is no match.
var statedBackends = map[string]string{
	"../../../docs/project/spec-compliance/16-constraint-solving.md": "| Surface | z3 %s | cvc5 %s | Bounds |",
	"../../../docs/guide/01-install.md":                              "| Feature | What is emitted | z3 %s | cvc5 %s |",
}

// TestVerifiedBackendsAreTheOnesStated: the pinned cvc5 install and the two pages
// stating support name exactly the versions verifiedBackends holds.
func TestVerifiedBackendsAreTheOnesStated(t *testing.T) {
	pin, err := os.ReadFile("../../../scripts/cvc5-pin.sh")
	if err != nil {
		t.Fatalf("read the cvc5 pin: %v", err)
	}
	if want := `CVC5_VERSION="${CVC5_VERSION:-` + verifiedBackends["cvc5"] + `}"`; !strings.Contains(string(pin), want) {
		t.Errorf("scripts/cvc5-pin.sh does not pin %s", want)
	}
	for page, header := range statedBackends {
		text, err := os.ReadFile(page) // #nosec G304 -- a page of this repository
		if err != nil {
			t.Fatalf("read %s: %v", page, err)
		}
		want := fmt.Sprintf(header, verifiedBackends["z3"], verifiedBackends["cvc5"])
		if !slices.Contains(strings.Split(string(text), "\n"), want) {
			t.Errorf("%s has no support table headed %q", page, want)
		}
	}
}

// TestBundledZ3IsVerifiedOnWindowsOnly: the z3 the MSI bundles counts as a
// verified version on Windows, where it was run, and nowhere else.
func TestBundledZ3IsVerifiedOnWindowsOnly(t *testing.T) {
	if got := verifiedVersions("z3", "windows"); !slices.Equal(got, []string{verifiedBackends["z3"], bundledZ3}) {
		t.Errorf("z3 on windows = %v, want the gated version and the bundled %s", got, bundledZ3)
	}
	for _, goos := range []string{"linux", "darwin"} {
		if got := verifiedVersions("z3", goos); !slices.Equal(got, []string{verifiedBackends["z3"]}) {
			t.Errorf("z3 on %s = %v, want only the gated version", goos, got)
		}
	}
	if got := verifiedVersions("cvc5", "windows"); !slices.Equal(got, []string{verifiedBackends["cvc5"]}) {
		t.Errorf("cvc5 on windows = %v, want only the gated version", got)
	}
	if got := verifiedVersions("yices", "windows"); got != nil {
		t.Errorf("an unverified backend has versions %v", got)
	}
}

// TestBundledZ3IsTheOneStated: the MSI pin and the pages stating support name
// the z3 the Windows run was made against, so a moved pin fails here.
func TestBundledZ3IsTheOneStated(t *testing.T) {
	pin, err := os.ReadFile("../../../packaging/msi/z3.pin")
	if err != nil {
		t.Fatalf("read the MSI z3 pin: %v", err)
	}
	if want := "Z3_VERSION=" + bundledZ3; !slices.Contains(strings.Split(string(pin), "\n"), want) {
		t.Errorf("packaging/msi/z3.pin does not pin %s", want)
	}
	stated := "z3 " + bundledZ3 + " on Windows"
	for _, page := range []string{
		"../../../docs/project/spec-compliance/16-constraint-solving.md",
		"../../../docs/guide/01-install.md",
		"../../../docs/guide/10-troubleshooting.md",
	} {
		text, err := os.ReadFile(page) // #nosec G304 -- a page of this repository
		if err != nil {
			t.Fatalf("read %s: %v", page, err)
		}
		if !strings.Contains(string(text), stated) {
			t.Errorf("%s does not state %q", page, stated)
		}
	}
}
