package examples

import (
	"os/exec"
	"path"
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

// layeringTable reads one table of tests/hygiene/layering_test.go as its entries.
func layeringTable(t *testing.T, source, name string, entry *regexp.Regexp) [][]string {
	t.Helper()
	body := regexp.MustCompile(`(?s)var ` + name + ` = .*?\n}`).FindString(source)
	if body == "" {
		t.Fatalf("tests/hygiene/layering_test.go declares no %s table", name)
	}
	return entry.FindAllStringSubmatch(body, -1)
}

// TestSelfModelLayersMatchModule checks layers.sysml names every package of the module
// once, in the layer the layering test assigns it, with the imports that test permits.
func TestSelfModelLayersMatchModule(t *testing.T) {
	idx, ctx := analyseSelfModel(t)
	codebase := instantiateSelfModel(t, idx, ctx, "layers.sysml", "OpenSysMLLayers", "LayeredCodebase")

	hygiene := readRepoFile(t, "tests/hygiene/layering_test.go")
	permitted := map[string]string{}
	for _, m := range layeringTable(t, hygiene, "permitted", regexp.MustCompile(`"(\w+)":\s+\{([^}]*)\}`)) {
		permitted[m[1]] = strings.Join(regexp.MustCompile(`\w+`).FindAllString(m[2], -1), ", ")
	}
	assigned := map[string]string{}
	for _, m := range layeringTable(t, hygiene, "packageLayer", regexp.MustCompile(`"((?:internal|cmd)/[^"]+)":\s+"(\w+)"`)) {
		assigned[m[1]] = m[2]
	}
	if len(permitted) == 0 || len(assigned) == 0 {
		t.Fatalf("read %d permitted layers and %d assigned packages from the layering test", len(permitted), len(assigned))
	}

	modelled := map[string]string{}
	for _, layer := range codebase.parts() {
		name := path.Base(layer.str("directory"))
		if want, ok := permitted[name]; !ok {
			t.Errorf("layers.sysml models layer %q, which the layering test does not have", name)
		} else if got := layer.str("mayImport"); got != want {
			t.Errorf("layers.sysml says %s may import %q, the layering test permits %q", name, got, want)
		}
		for pkg := range layer.parts() {
			if other, dup := modelled[pkg]; dup {
				t.Errorf("layers.sysml names %s in both %s and %s", pkg, other, name)
			}
			modelled[pkg] = name
		}
	}

	listed := modulePackages(t)
	for pkg := range listed {
		switch layer, ok := modelled[pkg]; {
		case !ok:
			t.Errorf("layers.sysml does not name %s; add it to the %s layer", pkg, assigned[pkg])
		case layer != assigned[pkg]:
			t.Errorf("layers.sysml places %s in %s, the layering test in %q", pkg, layer, assigned[pkg])
		}
	}
	for pkg := range modelled {
		if !listed[pkg] {
			t.Errorf("layers.sysml names %s, which is no package of the module", pkg)
		}
	}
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
