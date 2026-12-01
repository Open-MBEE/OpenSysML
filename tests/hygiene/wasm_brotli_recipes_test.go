package hygiene

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// dryRunWasmBuild is what `make -n` prints for a WebAssembly build target under the given variables.
func dryRunWasmBuild(t *testing.T, target string, variables ...string) string {
	t.Helper()
	cmd := exec.Command("make", append([]string{"-n", "-C", "../..", target}, variables...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make -n %s %v: %v\n%s", target, variables, err, out)
	}
	return string(out)
}

// TestWasmBuildCompressesOnlyTheLanguageServerItBuilt fails when a build narrowed by
// WASM_COMMANDS still compresses sysml-lsp.wasm, a module it never linked.
func TestWasmBuildCompressesOnlyTheLanguageServerItBuilt(t *testing.T) {
	for _, target := range []string{"build-wasm-js", "build-wasm-wasip1"} {
		if out := dryRunWasmBuild(t, target, "WASM_COMMANDS=sysml-engine"); strings.Contains(out, "sysml-lsp.wasm.br") {
			t.Errorf("%s WASM_COMMANDS=sysml-engine compresses a language server it does not build:\n%s", target, out)
		}
		if out := dryRunWasmBuild(t, target); !strings.Contains(out, "sysml-lsp.wasm.br") {
			t.Errorf("%s no longer writes the language server's Brotli form", target)
		}
	}
}

// TestWasmBuildCompressesWhereAnAbsoluteOutputDirectoryPutsTheModule fails when the
// Brotli step looks under the checkout for a module WASM_DIR placed elsewhere.
func TestWasmBuildCompressesWhereAnAbsoluteOutputDirectoryPutsTheModule(t *testing.T) {
	outside := t.TempDir()
	for target, module := range map[string]string{
		"build-wasm-js":      "/js/sysml-lsp.wasm",
		"build-wasm-wasip1":  "/wasip1/sysml-lsp.wasm",
		"build-release-wasm": "/release/sysml-wasm.wasm",
	} {
		out := dryRunWasmBuild(t, target, "WASM_DIR="+outside)
		if want := " -o " + outside + module + ".br " + outside + module; !strings.Contains(out, want) {
			t.Errorf("%s WASM_DIR=%s does not compress the module where it was built (want %q):\n%s", target, outside, want, out)
		}
	}
}

// TestNightlyPublishesBrotliFormsOnlyWhenTheCommitBuiltThem fails when the nightly requires the
// Brotli assets of a green commit whose own build script predates them, which stops publication.
func TestNightlyPublishesBrotliFormsOnlyWhenTheCommitBuiltThem(t *testing.T) {
	raw, err := os.ReadFile("../../.github/workflows/nightly.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(raw), "if [[ -f dist/wasm/sysml-wasm.wasm.br ]]; then\n            assets+=(")
	if !found {
		t.Fatal("nightly.yml no longer guards the Brotli assets on the commit having built them")
	}
	guarded, _, _ := strings.Cut(rest, ")")
	for _, asset := range []string{"sysml-wasm.wasm.br", "sysml-prod.wasm.br", "sysml-wasm.wasm.br.sha256", "sysml-prod.wasm.br.sha256"} {
		if !strings.Contains(guarded, "dist/wasm/"+asset+"\n") {
			t.Errorf("the guarded block does not publish %s", asset)
		}
		if strings.Count(string(raw), "dist/wasm/"+asset+"\n") != 1 {
			t.Errorf("%s is also required outside the guard", asset)
		}
	}
}
