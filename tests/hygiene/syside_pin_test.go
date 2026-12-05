package hygiene

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const sysideScript = "../../scripts/download-syside.sh"

// A tag and a branch are mutable refs, so the script that builds SysIDE names
// the commit each of its two clones must be at.
func TestSysIDEClonesArePinnedByCommit(t *testing.T) {
	raw, err := os.ReadFile(sysideScript)
	if err != nil {
		t.Fatal(err)
	}
	for _, variable := range []string{"SYSIDE_COMMIT", "SYSIDE_STDLIB_COMMIT"} {
		pin := regexp.MustCompile(`(?m)^` + variable + `="\$\{` + variable + `:-([^}]*)\}"$`).FindSubmatch(raw)
		if pin == nil {
			t.Errorf("%s declares no %s", sysideScript, variable)
			continue
		}
		if !regexp.MustCompile(`^[0-9a-f]{40}$`).Match(pin[1]) {
			t.Errorf("%s pins %s at %q, not a full commit", sysideScript, variable, pin[1])
		}
	}
}

// sysideGit runs git in dir with an identity of its own and returns its output.
func sysideGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// sysideUpstream commits files to a new repository on the named branch and returns its URL and commit.
func sysideUpstream(t *testing.T, branch string, files map[string]string) (url, commit string) {
	t.Helper()
	dir := t.TempDir()
	sysideGit(t, dir, "init", "--quiet", "--initial-branch", branch)
	// A partial clone over file:// is refused unless the served repository allows the filter.
	sysideGit(t, dir, "config", "uploadpack.allowFilter", "true")
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sysideGit(t, dir, "add", "--all")
	sysideGit(t, dir, "commit", "--quiet", "--message", "upstream")
	return "file://" + dir, sysideGit(t, dir, "rev-parse", "HEAD")
}

// Each clone is refused when its ref no longer names the pinned commit, before build/syside exists.
func TestSysIDERefusesARefThatMoved(t *testing.T) {
	for _, tool := range []string{"bash", "git", "node", "pnpm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	script, err := os.ReadFile(sysideScript)
	if err != nil {
		t.Fatal(err)
	}
	const moved = "0123456789abcdef0123456789abcdef01234567"

	sysideURL, sysideCommit := sysideUpstream(t, "main", map[string]string{
		"package.json": `{"version": "0.9.1"}`,
		"packages/syside-base/src/stdlib.ts": "export const STDLIB = {\n    version: \"2024-12\",\n" +
			"    url: \"https://example.invalid/SysML-v2-Release/release/2024-12/sysml.library/\",\n    files: [],\n};\n",
	})
	sysideGit(t, strings.TrimPrefix(sysideURL, "file://"), "tag", "0.9.1")
	stdlibURL, stdlibCommit := sysideUpstream(t, "release/2024-12", map[string]string{"sysml.library/Base.kerml": "package Base;\n"})

	cases := []struct {
		name, variable string
		env            []string
	}{
		{"the SysIDE tag", "SYSIDE_COMMIT", []string{"SYSIDE_COMMIT=" + moved, "SYSIDE_STDLIB_COMMIT=" + stdlibCommit}},
		{"the standard library branch", "SYSIDE_STDLIB_COMMIT", []string{"SYSIDE_COMMIT=" + sysideCommit, "SYSIDE_STDLIB_COMMIT=" + moved}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			driver := filepath.Join(root, "scripts", "syside-validator", "validate-syside.cjs")
			if err := os.MkdirAll(filepath.Dir(driver), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(driver, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			copied := filepath.Join(root, "scripts", "download-syside.sh")
			if err := os.WriteFile(copied, script, 0o755); err != nil {
				t.Fatal(err)
			}
			command := exec.Command("bash", copied, "--force")
			command.Env = append(os.Environ(), "SYSIDE_REPO="+sysideURL, "SYSIDE_STDLIB_REPO="+stdlibURL)
			command.Env = append(command.Env, tc.env...)
			out, err := command.CombinedOutput()
			if err == nil {
				t.Fatalf("the script accepted a ref that is not at the pinned commit:\n%s", out)
			}
			if !strings.Contains(string(out), "this script pins "+moved) || !strings.Contains(string(out), "re-pinning "+tc.variable) {
				t.Errorf("the refusal does not name the %s pin:\n%s", tc.variable, out)
			}
			if _, err := os.Stat(filepath.Join(root, "build", "syside")); !os.IsNotExist(err) {
				t.Errorf("build/syside exists after a refused pin (stat: %v)", err)
			}
		})
	}
}
