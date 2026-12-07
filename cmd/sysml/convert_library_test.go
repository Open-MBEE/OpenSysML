package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// The library written over an included output with -include-implied writes its own record over the
// one beside it, in both forms: the record there verifies against the output there.
func TestWriteLibraryIncludingImpliedWritesItsRecord(t *testing.T) {
	library := []convert.Input{
		{Name: "a.sysml", Data: []byte("package A {\n    part def V { attribute m = 1; }\n}\n")},
		{Name: "b.sysml", Data: []byte("package B {\n    part v : A::V;\n}\n")},
	}
	earlier := []convert.Input{{Name: "c.sysml", Data: []byte("package C {\n    part def W;\n    part w : W;\n}\n")}}
	oldOutput, oldImplied := outputPath, includeImplied
	t.Cleanup(func() { outputPath, includeImplied, conversionInclusionRecord = oldOutput, oldImplied, nil })
	for _, tc := range []struct {
		to   convert.Format
		file string
	}{{convert.FormatTurtle, "lib.ttl"}, {convert.FormatAPIJSON, "lib.json"}} {
		t.Run(tc.to.String(), func(t *testing.T) {
			outputPath, includeImplied = filepath.Join(t.TempDir(), tc.file), true
			record := outputPath + export.InclusionRecordSuffix
			written := func(inputs []convert.Input) *export.InclusionRecord {
				t.Helper()
				opts, err := convertOptions(convert.FormatSysML, tc.to)
				if err != nil {
					t.Fatal(err)
				}
				if err := writeLibrary(inputs, tc.to, opts); err != nil {
					t.Fatal(err)
				}
				exported, err := os.ReadFile(outputPath)
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(record)
				if err != nil {
					t.Fatalf("no record beside the library's output: %v", err)
				}
				parsed, err := export.ParseInclusionRecord(data)
				if err != nil {
					t.Fatal(err)
				}
				if err := parsed.Verify(exported); err != nil {
					t.Errorf("the record beside the library's output is not its own: %v", err)
				}
				return parsed
			}
			written(earlier)
			if got := written(library); len(got.Sources) != len(library) || len(got.Relationships) == 0 {
				t.Errorf("record over %d sources with %d relationships", len(got.Sources), len(got.Relationships))
			}
		})
	}
}
