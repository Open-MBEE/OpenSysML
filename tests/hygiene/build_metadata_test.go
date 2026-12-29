package hygiene

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestNativeBuildsTrimTheBuilderPath fails when a native build or install recipe links
// without -trimpath, which embeds the builder's checkout path in the released binary.
func TestNativeBuildsTrimTheBuilderPath(t *testing.T) {
	out := dryRunWasmBuild(t, "build", "build-re", "build-engine", "build-core", "build-syntax", "build-sysml-wasm", "build-wasm", "build-release-wasm", "install")
	links := 0
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, " go build ") && !strings.Contains(line, " go install ") {
			continue
		}
		links++
		if n := strings.Count(line, " -trimpath "); n != 1 {
			t.Errorf("recipe passes -trimpath %d times, want once: %s", n, line)
		}
	}
	if links < 10 {
		t.Fatalf("the dry run printed %d go build/install recipes, so it no longer covers the native builds:\n%s", links, out)
	}
}

// wasmCommands is the Makefile's WASM_COMMANDS with COMMANDS expanded.
func wasmCommands(t *testing.T, makefile string) []string {
	t.Helper()
	value := func(name string) string {
		match := regexp.MustCompile(`(?m)^` + name + ` := (.*)$`).FindStringSubmatch(makefile)
		if match == nil {
			t.Fatalf("Makefile no longer defines %s", name)
		}
		return match[1]
	}
	return strings.Fields(strings.ReplaceAll(value("WASM_COMMANDS"), "$(COMMANDS)", value("COMMANDS")))
}

// TestWasmCommandCountIsStatedConsistently fails when the build-wasm help or the WebAssembly
// reference disagrees with WASM_COMMANDS on how many commands are built, or which.
func TestWasmCommandCountIsStatedConsistently(t *testing.T) {
	raw, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	makefile := string(raw)
	commands := wasmCommands(t, makefile)
	if len(commands) < 5 {
		t.Fatalf("WASM_COMMANDS expands to %v", commands)
	}
	words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"}
	stated := regexp.MustCompile(`(?i)\b(` + strings.Join(words, "|") + `|\d+) commands\b`)
	check := func(where, text string) {
		for _, match := range stated.FindAllStringSubmatch(text, -1) {
			n := slices.Index(words, strings.ToLower(match[1]))
			if n < 0 {
				n, _ = strconv.Atoi(match[1])
			}
			if n != len(commands) {
				t.Errorf("%s says %q, but WASM_COMMANDS builds %d: %v", where, match[0], len(commands), commands)
			}
		}
	}
	help := regexp.MustCompile(`(?m)^build-wasm[a-z0-9-]*:.*$`).FindAllString(makefile, -1)
	if len(help) == 0 {
		t.Fatal("Makefile has no build-wasm target")
	}
	check("Makefile", strings.Join(help, "\n"))

	reference, err := os.ReadFile("../../docs/reference/wasm.md")
	if err != nil {
		t.Fatal(err)
	}
	check("docs/reference/wasm.md", string(reference))
	list := regexp.MustCompile(`bin/wasm/\{js,wasip1\}/\{([^}]*)\}\.wasm`).FindSubmatch(reference)
	if list == nil {
		t.Fatal("docs/reference/wasm.md no longer lists the modules as bin/wasm/{js,wasip1}/{...}.wasm")
	}
	documented := strings.Split(string(list[1]), ",")
	if !slices.Equal(documented, commands) {
		t.Errorf("docs/reference/wasm.md lists %v, WASM_COMMANDS builds %v", documented, commands)
	}
}

// TestGitignorePatternsCarryNoInlineComment fails on a .gitignore pattern followed by
// " # ...": git reads the comment as part of the pattern, so the rule matches nothing.
func TestGitignorePatternsCarryNoInlineComment(t *testing.T) {
	raw, err := os.ReadFile("../../.gitignore")
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "#") && regexp.MustCompile(`\s#`).MatchString(line) {
			t.Errorf(".gitignore:%d: %q carries an inline comment; put it on its own line", i+1, line)
		}
	}
	cmd := exec.Command("git", "check-ignore", "--no-index", "-q", "src/foo.py")
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("the legacy src/ directory is not ignored: %v\n%s", err, out)
	}
}

// TestVSCodeNoticesNameTheLockedVersions fails when the extension's third-party notice
// names a version of a bundled package other than the one its lock file installs.
func TestVSCodeNoticesNameTheLockedVersions(t *testing.T) {
	notices, err := os.ReadFile("../../editors/vscode/THIRD_PARTY_NOTICES.md")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../editors/vscode/package-lock.json")
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(raw, &lock); err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile(`(?m)^- \*\*([^*]+)\*\* (\S+) `).FindAllSubmatch(notices, -1)
	if len(named) == 0 {
		t.Fatal("THIRD_PARTY_NOTICES.md names no package version")
	}
	for _, match := range named {
		name, version := string(match[1]), string(match[2])
		locked, ok := lock.Packages["node_modules/"+name]
		if !ok {
			t.Errorf("the notice names %s, which package-lock.json does not install", name)
		} else if locked.Version != version {
			t.Errorf("the notice names %s %s, package-lock.json installs %s", name, version, locked.Version)
		}
	}
}

// TestShippedLinksUseTheDocumentationSite fails when a packaged, deployed or built-in link
// points at the documentation's former GitHub Pages host instead of the site in docs/CNAME.
func TestShippedLinksUseTheDocumentationSite(t *testing.T) {
	cname, err := os.ReadFile("../../docs/CNAME")
	if err != nil {
		t.Fatal(err)
	}
	site := strings.TrimSpace(string(cname))
	const former = "open-mbee.github.io/OpenSysML"
	if site == "" || strings.Contains(former, site) {
		t.Fatalf("docs/CNAME names %q", site)
	}
	cmd := exec.Command("git", "ls-files", "-z", "--", "Dockerfile", "packaging", "deploy", "cmd", "editors", "client", "install.sh", "install.ps1")
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	files := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	if len(files) < 100 {
		t.Fatalf("git lists only %d shipped files", len(files))
	}
	for _, file := range files {
		raw, err := os.ReadFile(filepath.Join("../..", file))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, former) {
				t.Errorf("%s:%d links to %s; the documentation is served from %s", file, i+1, former, site)
			}
		}
	}
}

// TestMSIReadmeListsEveryFeature fails when the MSI README's feature ids differ from the
// features the installer source defines, which are the values ADDLOCAL and REMOVE accept.
func TestMSIReadmeListsEveryFeature(t *testing.T) {
	wxs, err := os.ReadFile("../../packaging/msi/opensysml.wxs")
	if err != nil {
		t.Fatal(err)
	}
	var defined []string
	for _, match := range regexp.MustCompile(`<Feature Id="([^"]+)"`).FindAllSubmatch(wxs, -1) {
		defined = append(defined, string(match[1]))
	}
	readme, err := os.ReadFile("../../packaging/msi/README.md")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^Feature ids: (.*)\.$`).FindSubmatch(readme)
	if line == nil {
		t.Fatal("packaging/msi/README.md no longer has its `Feature ids:` line")
	}
	var listed []string
	for _, match := range regexp.MustCompile("`([^`]+)`").FindAllSubmatch(line[1], -1) {
		listed = append(listed, string(match[1]))
	}
	if len(defined) == 0 || !slices.Equal(listed, defined) {
		t.Errorf("packaging/msi/README.md lists feature ids %v, opensysml.wxs defines %v", listed, defined)
	}
}
