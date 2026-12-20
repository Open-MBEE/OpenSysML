package wasm

import (
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// lspRawBudget bounds the raw js sysml-lsp linked as `make build-wasm` builds it (the lean core, no
// inlining, the snapshot embedded), so a larger embedded artifact cannot hide behind the gzip ratio.
// Pinned to the 37,906,737 raw bytes the merge queue measured at develop 852e3117a4 plus 2,332,960: the gzip budget's 500,000 bytes
// of room scaled by the module's raw-to-gzip ratio there (37,906,737 / 8,124,154, about 4.666), so both budgets run out together.
// Re-pinned on 2026-12-17 for release 0.14.0 the same way: the 39,177,199 raw bytes measured at release/0.14.0 dfec755c7f with the 0.14.0 version bump on top, under go1.27.5, plus 2,334,943
// (500,000 scaled by 39,177,199 / 8,389,327, about 4.670).
const lspRawBudget = 41512142

// lspGzipBudget bounds the gzipped js sysml-lsp under the same build.
// Widened on 2026-12-05 to the size the merge queue measured at develop e821309354 plus 500,000 bytes: 8,042,444 gzipped, so lspGzipBudget = 8,542,444; every WebAssembly
// gzip budget is pinned this way, measured develop plus 500 KB, and re-pinned at each release.
// Re-pinned on 2026-12-17 for release 0.14.0 to the size measured at release/0.14.0 dfec755c7f with the 0.14.0 version bump on top, under go1.27.5, plus 500,000 bytes: 8,389,327 gzipped, so lspGzipBudget = 8,889,327.
const lspGzipBudget = 8889327

// TestLSPDependencies keeps the language server off the backends a WebAssembly build cannot use and
// the sync machinery a language server never runs, so a new import cannot silently grow the module.
func TestLSPDependencies(t *testing.T) {
	const module = "github.com/Open-MBEE/OpenSysML"
	required := []string{
		module + "/internal/frontend/lsp",
		module + "/internal/workspace/model",
		module + "/internal/workspace/libs",
		"go.lsp.dev/protocol",
	}
	checkWasmDependencies(t, "./cmd/sysml-lsp", required, func(dependency string) bool {
		for _, prefix := range []string{
			module + "/internal/doc/docpdf",
			module + "/internal/doc/docir",
			module + "/internal/doc/docrender",
			module + "/internal/doc/queryexec",
			module + "/internal/exec/runtime",
			module + "/internal/translate/export",
			module + "/internal/translate/interop/reposync",
			"os/exec",
		} {
			if hasDependencyPrefix(dependency, prefix) {
				return true
			}
		}
		return false
	}, "sysml_lsp_core")
}

// TestTheWASMLSPRecipePassesItsFlags proves `make build-wasm` links the language
// server with the flags the gate measures, so the budget bounds what it ships.
func TestTheWASMLSPRecipePassesItsFlags(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatalf("reading the Makefile: %v", err)
	}
	builds := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.Contains(line, `[ "$$cmd" = sysml-lsp ]`) {
			continue
		}
		builds++
		for _, want := range []string{"$(LSP_WASM_TAGS)", "$(LSP_WASM_GCFLAGS)"} {
			if !strings.Contains(line, want) {
				t.Errorf("the sysml-lsp recipe builds without %s, so it ships a module the gate did not measure:\n%s", want, line)
			}
		}
	}
	if builds == 0 {
		t.Error("no Makefile recipe builds sysml-lsp for WebAssembly; the pattern no longer matches it")
	}
}

// TestTheWASMLSPFitsItsSizeBudget holds the language server to the download a
// page pays for it. It links the js target the CLI page would fetch.
func TestTheWASMLSPFitsItsSizeBudget(t *testing.T) {
	path := linkCommand(t, wasmTarget{name: "js", goos: "js"}, "sysml-lsp")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	var compressed bytes.Buffer
	zw, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	if err != nil {
		t.Fatalf("creating the gzip writer: %v", err)
	}
	if _, err := zw.Write(data); err != nil {
		t.Fatalf("compressing %s: %v", path, err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("closing the gzip writer: %v", err)
	}
	if len(data) > lspRawBudget {
		t.Errorf("sysml-lsp.wasm is %d raw bytes, over the %d-byte budget", len(data), lspRawBudget)
	}
	if size := compressed.Len(); size > lspGzipBudget {
		t.Errorf("gzipped sysml-lsp.wasm is %d bytes, over the %d-byte budget: "+
			"the language server grew past its size bound (forbidden dependencies are caught by TestLSPDependencies)",
			size, lspGzipBudget)
	} else {
		t.Logf("sysml-lsp.wasm is %d raw bytes and %d bytes gzipped -9", len(data), size)
	}
}

// TestTheLeanLSPAdvertisesNoRenderNodeShape runs the lean build's own capability test, which no
// other suite builds: the native build advertises a rendering's node shape and the lean one must not.
func TestTheLeanLSPAdvertisesNoRenderNodeShape(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	const name = "TestTheLeanServerAdvertisesNoRenderNodeShapeCapability"
	cmd := exec.Command("go", "test", "-count=1", "-tags", "sysml_lsp_core",
		"-run", "^"+name+"$", "-v", "./internal/frontend/lsp")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go test -tags sysml_lsp_core: %v\n%s", err, out)
	}
	if !bytes.Contains(out, []byte("--- PASS: "+name)) {
		t.Fatalf("the lean build ran no %s:\n%s", name, out)
	}
}
