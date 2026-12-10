package examples

import (
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const rootModule = "github.com/Open-MBEE/OpenSysML/"

// modulePackages lists the root module's packages under internal/ and cmd/.
func modulePackages(t *testing.T) map[string]bool {
	t.Helper()
	cmd := exec.Command("go", "list", "./internal/...", "./cmd/...")
	cmd.Dir = ".."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	listed := map[string]bool{}
	for _, line := range strings.Fields(string(out)) {
		listed[strings.TrimPrefix(line, rootModule)] = true
	}
	return listed
}

// TestSelfModelUnitsNameModulePackages checks every package of the module is the
// goPackage or entrypoint of a unit, and that a unit names no package the module lacks.
func TestSelfModelUnitsNameModulePackages(t *testing.T) {
	listed := modulePackages(t)
	named := map[string]bool{}
	implementedBy := regexp.MustCompile(`(?:goPackage|entrypoint) = "([^"]+)"`)
	for _, name := range selfModelFiles(t) {
		for _, m := range implementedBy.FindAllStringSubmatch(readRepoFile(t, "examples/"+selfModelDir+"/"+name), -1) {
			for _, pkg := range strings.Split(m[1], ", ") {
				if !strings.HasPrefix(pkg, "internal/") && !strings.HasPrefix(pkg, "cmd/") {
					continue
				}
				named[pkg] = true
				if !listed[pkg] {
					t.Errorf("%s names package %q, which is no package of the module", name, pkg)
				}
			}
		}
	}

	var unnamed []string
	for pkg := range listed {
		if !named[pkg] {
			unnamed = append(unnamed, pkg)
		}
	}
	sort.Strings(unnamed)
	if len(unnamed) > 0 {
		t.Errorf("%d of %d packages are named by no modelled unit; describe each as a unit with that goPackage:\n  %s", len(unnamed), len(listed), strings.Join(unnamed, "\n  "))
	}
}
