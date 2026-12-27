package parser_test

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

var update = flag.Bool("update", false, "rewrite the golden files from the current parse")

// modelFixtures names the model files among entries. A `.kerml` fixture locks KerML notation,
// whose parse is file-kind sensitive: the name carries the extension into the parser.
func modelFixtures(entries []os.DirEntry) []string {
	var names []string
	for _, entry := range entries {
		if ext := filepath.Ext(entry.Name()); !entry.IsDir() && (ext == ".sysml" || ext == ".kerml") {
			names = append(names, entry.Name())
		}
	}
	return names
}

func TestModelFixturesSkipsGoldens(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.golden", "a.sysml", "b.kerml", "notes.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := modelFixtures(entries), []string{"a.sysml", "b.kerml"}; !slices.Equal(got, want) {
		t.Errorf("model fixtures = %v, want %v", got, want)
	}
}

// TestGolden verifies parser AST output matches golden snapshots.
func TestGolden(t *testing.T) {
	fixtures := filepath.Join("testdata", "parse")
	entries, err := os.ReadDir(fixtures)
	if err != nil {
		t.Fatalf("Failed to read fixtures dir %s: %v", fixtures, err)
	}

	names := modelFixtures(entries)
	if len(names) == 0 {
		t.Fatalf("%s holds no .sysml or .kerml fixture, so no golden was checked", fixtures)
	}
	for _, name := range names {
		ext := filepath.Ext(name)
		t.Run(name, func(t *testing.T) {
			sysmlPath := filepath.Join(fixtures, name)
			goldenPath := strings.TrimSuffix(sysmlPath, ext) + ".golden"

			// Parse
			data, err := os.ReadFile(sysmlPath)
			if err != nil {
				t.Fatalf("Failed to read %s: %v", sysmlPath, err)
			}

			sf := source.New(name, data)
			p := parser.New(sf)
			root := p.ParseFile()

			if len(p.Diagnostics) > 0 {
				t.Errorf("Parse errors in %s:", name)
				for _, d := range p.Diagnostics {
					t.Errorf("  %s", d.Message)
				}
			}

			// Generate AST dump
			actual := ast.Dump(root)

			if *update {
				// Update mode: write golden file
				if err := os.WriteFile(goldenPath, []byte(actual), 0644); err != nil {
					t.Fatalf("Failed to write golden %s: %v", goldenPath, err)
				}
				t.Logf("Updated golden: %s", goldenPath)
				return
			}

			// Verify mode: compare with golden
			expected, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("Failed to read golden %s (run with -update to create): %v", goldenPath, err)
			}

			if actual != string(expected) {
				t.Errorf("AST mismatch for %s\nRun 'go test -update' to regenerate golden", name)
				t.Logf("Expected:\n%s", string(expected))
				t.Logf("Actual:\n%s", actual)
			}
		})
	}
}
