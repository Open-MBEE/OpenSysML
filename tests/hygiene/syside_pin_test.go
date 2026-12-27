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
			copied := sysideCheckout(t, root)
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

// sysideCheckout gives root the driver and a copy of the script, and returns the copy's path.
func sysideCheckout(t *testing.T, root string) string {
	t.Helper()
	script, err := os.ReadFile(sysideScript)
	if err != nil {
		t.Fatal(err)
	}
	writeSysideFile(t, filepath.Join(root, "scripts", "syside-validator", "validate-syside.cjs"), "")
	copied := filepath.Join(root, "scripts", "download-syside.sh")
	writeSysideFile(t, copied, string(script))
	return copied
}

func writeSysideFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// An existing build is reused only when its stamp names every requested pin.
func TestSysIDEReusesOnlyABuildOfTheRequestedPin(t *testing.T) {
	for _, tool := range []string{"bash", "git", "node", "pnpm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	const commit, stdlibCommit = "0123456789abcdef0123456789abcdef01234567", "89abcdef0123456789abcdef0123456789abcdef"
	stamp := func(version, commit, spec, stdlib string) string {
		return "SYSIDE_VERSION=" + version + "\nSYSIDE_COMMIT=" + commit + "\nSYSIDE_SPEC=" + spec + "\nSYSIDE_STDLIB_COMMIT=" + stdlib + "\n"
	}
	for _, tc := range []struct {
		name, stamp string
		reused      bool
	}{
		{"the requested pin", stamp("9.9.9", commit, "2099-01", stdlibCommit), true},
		{"another version", stamp("0.0.0", commit, "2099-01", stdlibCommit), false},
		{"another commit", stamp("9.9.9", stdlibCommit, "2099-01", stdlibCommit), false},
		{"another specification", stamp("9.9.9", commit, "1999-01", stdlibCommit), false},
		{"another library commit", stamp("9.9.9", commit, "2099-01", commit), false},
		{"an empty stamp", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			script := sysideCheckout(t, root)
			built := filepath.Join(root, "build", "syside")
			writeSysideFile(t, filepath.Join(built, "validate-syside"), "")
			writeSysideFile(t, filepath.Join(built, "sysml.library", "Base.kerml"), "")
			writeSysideFile(t, filepath.Join(built, "syside-pin.txt"), tc.stamp)
			command := exec.Command("bash", script)
			// No repository answers, so a build that is not reused stops at the first clone.
			command.Env = append(os.Environ(), "SYSIDE_TAG=9.9.9", "SYSIDE_SPEC=2099-01", "SYSIDE_COMMIT="+commit,
				"SYSIDE_STDLIB_COMMIT="+stdlibCommit, "SYSIDE_REPO=file://"+filepath.Join(root, "absent"))
			out, err := command.CombinedOutput()
			if reused := err == nil && strings.Contains(string(out), "already built"); reused != tc.reused {
				t.Errorf("reused = %t, want %t (exit: %v)\n%s", reused, tc.reused, err, out)
			}
			if !tc.reused && !strings.Contains(string(out), "built from another pin") {
				t.Errorf("the rebuild does not say why:\n%s", out)
			}
		})
	}
}
