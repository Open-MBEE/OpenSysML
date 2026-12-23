package solve

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

// verifiedBackends are the backend versions the extension is supported against:
// the ones the gates run, which the compliance page and the install guide state.
var verifiedBackends = map[string]string{"z3": "4.8.12", "cvc5": "1.3.4"}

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
	want, verified := verifiedBackends[solver.Name]
	if !verified {
		if testgate.Required(solverRequiredEnv) {
			t.Fatalf("%s is not a verified backend: a run that requires a solver must use z3 or cvc5", solver.Name)
		}
		t.Skipf("%s is not a verified backend, so no version of it is promised", solver.Name)
	}
	got := backendVersion(t, solver.Path)
	if got == want {
		return
	}
	if testgate.Required(solverRequiredEnv) {
		t.Fatalf("%s is %s, but the supported version the gates verify is %s: install that one, or move verifiedBackends and the support statement together", solver.Name, got, want)
	}
	t.Logf("%s is %s, not the verified %s: the solver gates ran against an unverified version", solver.Name, got, want)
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
