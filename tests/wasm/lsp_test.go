package wasm

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lspRawBudget bounds the raw js sysml-lsp the gate links: the lean core
// (-tags sysml_lsp_core), all packages without inlining, the library snapshot
// embedded, as `make build-wasm` builds it, so a larger embedded artifact
// cannot hide behind the gzip ratio.
const lspRawBudget = 38000000

// lspGzipBudget bounds the gzipped js sysml-lsp under the same build.
const lspGzipBudget = 8000000

// TestLSPDependencies keeps the language server off the backends a
// WebAssembly build cannot use, and off the sync machinery a language server
// never runs, so a new import cannot silently grow the module.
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
