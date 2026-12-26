package hygiene

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// pipLocked asks scripts/pip-locked.py for the locked closure of a request.
func pipLocked(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("python3", append([]string{pipLockScript}, args...)...) // #nosec G204 -- a script of this repository
	cmd.Dir = "../.."
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestPipLockAnswersEveryRequest: every package CI or a script installs, with all it depends on, is
// in scripts/pip-lock.txt with its digests, so a pin moved without `make pip-lock` fails here.
func TestPipLockAnswersEveryRequest(t *testing.T) {
	entry := regexp.MustCompile(`^[A-Za-z0-9._-]+(\[[a-z,]+\])?==\S+(; .+?)?( --hash=sha256:[0-9a-f]{64})+$`)
	check := func(where string, args []string) {
		out, err := pipLocked(t, args...)
		if err != nil {
			t.Errorf("%s: %s", where, out)
			return
		}
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if !entry.MatchString(line) {
				t.Errorf("%s: the lock answers %q, not a pin with its digests", where, line[:min(len(line), 120)])
			}
		}
	}
	for request, where := range pipRequests(t) {
		args := strings.Fields(request.packages)
		for _, file := range strings.Fields(request.requirements) {
			args = append(args, "--requirements="+file)
		}
		for _, project := range strings.Fields(request.projects) {
			args = append(args, "--project="+project)
		}
		if strings.Contains(strings.Join(args, " "), "${{") {
			continue
		}
		check(where, args)
	}
	for script, pins := range pipScripts(t) {
		check(script, pins)
	}
	out, err := pipLocked(t, "weasyprint==0.0.1")
	if err == nil || !strings.Contains(out, "make pip-lock") {
		t.Errorf("a pin the lock does not hold is answered %q, %v; want it refused", out, err)
	}
}

// TestCircleCIInstallsPythonToolingFromTheLock: no CircleCI step installs a named package around the
// lock, except into the throwaway environments that check what a user's own pip installs.
func TestCircleCIInstallsPythonToolingFromTheLock(t *testing.T) {
	raw, err := os.ReadFile("../../.circleci/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), pipInstallScript); n < 5 {
		t.Errorf("found %d uses of %s; the scan no longer finds them", n, pipInstallScript)
	}
	install := regexp.MustCompile(`(^|\s)pip3? install\b`)
	for i, line := range strings.Split(string(raw), "\n") {
		code := strings.TrimSpace(line)
		if !install.MatchString(code) || strings.HasPrefix(code, "#") || strings.HasPrefix(code, "assert ") || strings.HasPrefix(code, "/tmp/verify-") {
			continue
		}
		t.Errorf(".circleci/config.yml:%d installs around %s: %s", i+1, pipInstallScript, code)
	}
}

// TestDistributionsBuildFromTheLockedBackend: python -m build installs the build backend itself, so each
// step building a distribution reads the wheels alone, and the backend is asked for among them.
func TestDistributionsBuildFromTheLockedBackend(t *testing.T) {
	builds := regexp.MustCompile(`(?m)^\s*(python -m build |scripts/build-jupyter-kernel-dist\.sh |"\$KERNEL_DIST_SCRIPT" )`)
	raw, err := os.ReadFile("../../.circleci/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, step := range strings.Split(string(raw), "- run:") {
		if !builds.MatchString(step) {
			continue
		}
		found++
		if !strings.Contains(step, `export PIP_NO_INDEX=1 PIP_FIND_LINKS="$HOME/pip-wheels"`) {
			t.Errorf(".circleci/config.yml builds a distribution against PyPI:\n%s", step)
		}
	}
	for _, project := range []string{"client/python", "client/jupyter-kernel", "packaging/pypi-pysysml"} {
		if !strings.Contains(string(raw), pipInstallScript+" --project "+project+" ") {
			t.Errorf(".circleci/config.yml provides no wheels for building %s", project)
		}
	}
	for _, path := range actionsFiles(t) {
		for where, steps := range actionsSteps(t, path) {
			for _, step := range steps {
				if !builds.MatchString(step.Run) {
					continue
				}
				found++
				if step.Env["PIP_NO_INDEX"] != "1" || step.Env["PIP_FIND_LINKS"] == "" {
					t.Errorf("%s step %q builds a distribution against PyPI", where, step.Name)
				}
			}
		}
	}
	if found < 5 {
		t.Errorf("found %d steps building a distribution; the scan no longer finds them", found)
	}
}

// TestDocumentConvertersInstallFromLockfiles: the PDF toolchain's npm packages come from committed
// lockfiles that give every package a digest, and no script resolves one afresh.
func TestDocumentConvertersInstallFromLockfiles(t *testing.T) {
	const script = "../../scripts/download-doc-pdf-toolchain.sh"
	raw, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`npm (install|i)\b`).Match(raw) {
		t.Errorf("%s runs npm install, which resolves afresh; use npm ci over a committed lockfile", script)
	}
	workflow, err := os.ReadFile("../../.github/workflows/pr.yml")
	if err != nil {
		t.Fatal(err)
	}
	key := regexp.MustCompile(`key: doc-pdf-toolchain-.*`).FindString(string(workflow))
	for _, name := range []string{"asciidoc", "katex", "mermaid"} {
		if !strings.Contains(key, "'scripts/"+name+"/**'") {
			t.Errorf("the PDF toolchain's cache key does not cover scripts/%s: %s", name, key)
		}
		path := filepath.Join("../../scripts", name, "package-lock.json")
		data, err := os.ReadFile(path) // #nosec G304 -- a file of this repository
		if err != nil {
			t.Error(err)
			continue
		}
		var lock struct {
			Packages map[string]struct{ Integrity string }
		}
		if err := json.Unmarshal(data, &lock); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(lock.Packages) < 2 {
			t.Errorf("%s locks no package", path)
		}
		for name, pkg := range lock.Packages {
			if name != "" && !strings.HasPrefix(pkg.Integrity, "sha512-") {
				t.Errorf("%s: %s has no sha512 digest", path, name)
			}
		}
	}
}
