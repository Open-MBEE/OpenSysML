package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// -include-implied writes a model's implied relationships to Turtle and API JSON, leaves the default
// output as it was, says what output in the notation leaves out, and is refused where it has no meaning.
func TestConvertIncludeImplied(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "p.sysml")
	const text = "package P {\n    part def A;\n    part a : A;\n}\n"
	if err := os.WriteFile(model, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	convertFile := func(file string, args ...string) (stdout, stderr string) {
		t.Helper()
		cmd := exec.Command(binary, append([]string{file}, args...)...)
		var out, errs bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errs
		if err := cmd.Run(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, errs.String())
		}
		return out.String(), errs.String()
	}
	convertTo := func(args ...string) (stdout, stderr string) {
		t.Helper()
		return convertFile(model, args...)
	}
	for _, form := range []struct{ format, implied, included string }{
		{"ttl", `sysml:isImplied "true"^^xsd:boolean`, `sysml:isImpliedIncluded "true"^^xsd:boolean`},
		{"api-json", `"isImplied": true`, `"isImpliedIncluded": true`},
	} {
		if plain, _ := convertTo("-convert", form.format); strings.Contains(plain, form.implied) || strings.Contains(plain, form.included) {
			t.Errorf("-convert %s states an implied relationship without -include-implied", form.format)
		}
		included, _ := convertTo("-convert", form.format, "-include-implied")
		if !strings.Contains(included, form.implied) || !strings.Contains(included, form.included) {
			t.Errorf("-convert %s -include-implied states no %s or no %s", form.format, form.implied, form.included)
		}
		// Read back, the included output is the model as written, and the reader says what it left out.
		saved := filepath.Join(dir, "included."+map[string]string{"ttl": "ttl", "api-json": "json"}[form.format])
		if err := os.WriteFile(saved, []byte(included), 0o644); err != nil {
			t.Fatal(err)
		}
		back, notes := convertFile(saved, "-convert", "sysml")
		if back != text {
			t.Errorf("the %s written with -include-implied reads back as\n%s\nwant\n%s", form.format, back, text)
		}
		if !strings.Contains(notes, convert.ImpliedOmittedNotice) {
			t.Errorf("reading the %s written with -include-implied said %q, want the notice that implied relationships are left out", form.format, notes)
		}
	}
	out, notes := convertTo("-convert", "sysml", "-include-implied")
	if out != text {
		t.Errorf("-convert sysml -include-implied wrote\n%s\nwant the model as written", out)
	}
	if !strings.Contains(notes, convert.ImpliedOmittedNotice) {
		t.Errorf("-convert sysml -include-implied said %q, want the notice that implied relationships are left out", notes)
	}
	if _, notes := convertTo("-convert", "sysml"); strings.Contains(notes, convert.ImpliedOmittedNotice) {
		t.Error("-convert sysml gives the notice without -include-implied")
	}

	ttl := filepath.Join(dir, "included.ttl")
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"without -convert", []string{model, "-include-implied"}, "-include-implied requires -convert"},
		{"of a graph", []string{ttl, "-convert", "api-json", "-include-implied"}, "-include-implied applies to a model in the textual notation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := exec.Command(binary, tc.args...).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 2 {
				t.Fatalf("exit = %v, want status 2\n%s", err, out)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Errorf("stderr = %q, want it to say %q", out, tc.want)
			}
		})
	}
}

// A conversion that records a run first says the same as a plain one: the notation it writes
// holds no implied relationship.
func TestRecordedConversionReportsImpliedOmitted(t *testing.T) {
	binary := buildCLI(t)
	source := writeRecordModel(t)
	run := func(args ...string) string {
		t.Helper()
		var notes bytes.Buffer
		cmd := exec.Command(binary, append([]string{source, "-record-run", "Demo::timed", "-convert", "sysml", "-o", filepath.Join(t.TempDir(), "out.sysml")}, args...)...)
		cmd.Stderr = &notes
		if err := cmd.Run(); err != nil {
			t.Fatalf("-record-run -convert sysml %v: %v\n%s", args, err, notes.String())
		}
		return notes.String()
	}
	if notes := run("-include-implied"); !strings.Contains(notes, convert.ImpliedOmittedNotice) {
		t.Errorf("-record-run -convert sysml -include-implied said %q, want the notice that implied relationships are left out", notes)
	}
	if notes := run(); strings.Contains(notes, convert.ImpliedOmittedNotice) {
		t.Errorf("-record-run -convert sysml without the option said %q", notes)
	}
}

// Two project scopes convert with implied relationships included whatever the id form.
func TestConvertIncludeImpliedAcrossProjectScopes(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	var files []string
	for name, project := range map[string]string{"P": "one", "Q": "two"} {
		file := filepath.Join(dir, name+".sysml")
		text := "package " + name + " { @IdentityMetadata::ProjectRef { projectId = \"" + project + "\"; branch = \"main\"; } part def A { attribute x = 1; } }\n"
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	for _, form := range [][]string{{"ttl"}, {"ttl", "-id", "uuid"}, {"api-json"}, {"api-json", "-id", "uuid"}} {
		var out, notes bytes.Buffer
		cmd := exec.Command(binary, append(append([]string{"-include-implied", "-convert"}, form...), files...)...)
		cmd.Stdout, cmd.Stderr = &out, &notes
		if err := cmd.Run(); err != nil {
			t.Errorf("-convert %v: %v\n%s", form, err, notes.String())
			continue
		}
		implied := `"isImplied": true`
		if form[0] == "ttl" {
			implied = `sysml:isImplied "true"^^xsd:boolean`
		}
		if !strings.Contains(out.String(), implied) {
			t.Errorf("-convert %v states no %s", form, implied)
		}
	}
}

// The interchange form carries no marker to read included implied relationships back by, so the
// two are refused together, for one document and for several, and nothing is written.
func TestConvertRefusesInterchangeIncludingImplied(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	var files []string
	for name, text := range map[string]string{
		"m4": "package M4 { part def A { part x; } part a : A { part y; } }\n",
		"m5": "package M5 { part def A; part a : A; }\n",
	} {
		file := filepath.Join(dir, name+".sysml")
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	for _, inputs := range [][]string{files[:1], files[1:], files} {
		var out, notes bytes.Buffer
		cmd := exec.Command(binary, append([]string{"-convert", "api-json", "-interchange", "-include-implied"}, inputs...)...)
		cmd.Stdout, cmd.Stderr = &out, &notes
		if err := cmd.Run(); err == nil {
			t.Errorf("-interchange -include-implied of %d document(s) is accepted", len(inputs))
		}
		if !strings.Contains(notes.String(), convert.ErrInterchangeIncludesImplied.Error()) || out.Len() != 0 {
			t.Errorf("-interchange -include-implied of %d document(s) wrote %d bytes and said %q", len(inputs), out.Len(), notes.String())
		}
		// Without the option the same documents convert.
		if err := exec.Command(binary, append([]string{"-convert", "api-json", "-interchange"}, inputs...)...).Run(); err != nil {
			t.Errorf("-interchange of %d document(s): %v", len(inputs), err)
		}
	}
}

func TestConvertRefusesInterchangeOfAnIncludedGraph(t *testing.T) {
	// Converting the included output again is the same document by two steps, so it is refused alike.
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "m.sysml")
	if err := os.WriteFile(model, []byte("package M4 { part def A { part x; } part a : A { part y; } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, form := range []string{"ttl", "api-json"} {
		ext := map[string]string{"ttl": ".ttl", "api-json": ".json"}[form]
		included, plain := filepath.Join(dir, "included"+ext), filepath.Join(dir, "plain"+ext)
		if err := exec.Command(binary, "-convert", form, "-include-implied", "-o", included, model).Run(); err != nil {
			t.Fatal(err)
		}
		if err := exec.Command(binary, "-convert", form, "-o", plain, model).Run(); err != nil {
			t.Fatal(err)
		}
		var out, notes bytes.Buffer
		cmd := exec.Command(binary, "-convert", "api-json", "-interchange", included)
		cmd.Stdout, cmd.Stderr = &out, &notes
		if err := cmd.Run(); err == nil {
			t.Errorf("-interchange of included %s is accepted", form)
		}
		if !strings.Contains(notes.String(), convert.ErrInterchangeIncludesImplied.Error()) || out.Len() != 0 {
			t.Errorf("-interchange of included %s wrote %d bytes and said %q", form, out.Len(), notes.String())
		}
		if err := exec.Command(binary, "-convert", "api-json", "-interchange", plain).Run(); err != nil {
			t.Errorf("-interchange of default %s: %v", form, err)
		}
	}
}

// -include-implied writes, beside the -o file, the record of what requires each included relationship;
// the record verifies against the file, and output with no file to sit beside says it has none.
func TestConvertIncludeImpliedWritesItsRecord(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	var files []string
	for name, text := range map[string]string{
		"a.sysml": "package A {\n    part def V { attribute m = 1; }\n}\n",
		"b.sysml": "package B {\n    part v : A::V;\n}\n",
	} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	slices.Sort(files)
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(binary, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	for _, tc := range []struct {
		name, format, file string
		inputs             []string
	}{
		{"ttl", "ttl", "one.ttl", files[:1]},
		{"api-json", "api-json", "one.json", files[:1]},
		{"model ttl", "ttl", "model.ttl", files},
		{"model api-json", "api-json", "model.json", files},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := filepath.Join(dir, tc.file)
			sidecar := output + export.InclusionRecordSuffix
			run(append(slices.Clone(tc.inputs), "-convert", tc.format, "-o", output)...)
			if _, err := os.Stat(sidecar); !os.IsNotExist(err) {
				t.Fatalf("a record was written without -include-implied (%v)", err)
			}
			notes := run(append(slices.Clone(tc.inputs), "-convert", tc.format, "-include-implied", "-o", output)...)
			if !strings.Contains(notes, sidecar) {
				t.Errorf("the run said %q, want it to name %s", notes, sidecar)
			}
			exported, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(sidecar)
			if err != nil {
				t.Fatal(err)
			}
			record, err := export.ParseInclusionRecord(data)
			if err != nil {
				t.Fatal(err)
			}
			if err := record.Verify(exported); err != nil {
				t.Error(err)
			}
			if record.Tool != "sysml" || record.ToolVersion == "" || len(record.Sources) != len(tc.inputs) || len(record.Relationships) == 0 {
				t.Errorf("record of %s %q over %d sources with %d relationships", record.Tool, record.ToolVersion, len(record.Sources), len(record.Relationships))
			}
		})
	}
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	notes := run(files[0], "-convert", "ttl", "-include-implied")
	if !strings.Contains(notes, convert.InclusionRecordOmittedNotice) {
		t.Errorf("output to stdout said nothing of its missing record")
	}
	if after, _ := os.ReadDir(dir); len(after) != len(before) {
		t.Errorf("output to stdout left %d files where there were %d", len(after), len(before))
	}
}

// The record is written beside the output, so a conversion whose record would land on a model
// input, the output or the -library-references table is refused before anything is written.
func TestConvertIncludeImpliedRefusesARecordOverAnotherFile(t *testing.T) {
	binary := buildCLI(t)
	const model = "package A {\n    part def V { attribute m = 1; }\n}\n"
	for _, tc := range []struct {
		name  string
		setup func(dir string) (args []string, kept string)
	}{
		{"model input", func(dir string) ([]string, string) {
			input := filepath.Join(dir, "out.ttl"+export.InclusionRecordSuffix)
			return []string{input, "-from", "sysml", "-convert", "ttl", "-include-implied", "-o", filepath.Join(dir, "out.ttl")}, input
		}},
		{"library references", func(dir string) ([]string, string) {
			input, output := filepath.Join(dir, "a.sysml"), filepath.Join(dir, "out.json")
			return []string{input, "-convert", "api-json", "-include-implied", "-o", output, "-library-references", output + export.InclusionRecordSuffix}, input
		}},
		{"output", func(dir string) ([]string, string) {
			input, output := filepath.Join(dir, "a.sysml"), filepath.Join(dir, "out.ttl")
			if err := os.WriteFile(output, []byte("# kept\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(output, output+export.InclusionRecordSuffix); err != nil {
				t.Skipf("no symbolic links here: %v", err)
			}
			return []string{input, "-convert", "ttl", "-include-implied", "-o", output}, output
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			args, kept := tc.setup(dir)
			if _, err := os.Stat(kept); err != nil {
				if err := os.WriteFile(kept, []byte(model), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if input := args[0]; input != kept {
				if err := os.WriteFile(input, []byte(model), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(kept)
			if err != nil {
				t.Fatal(err)
			}
			entries, _ := os.ReadDir(dir)
			out, err := exec.Command(binary, args...).CombinedOutput()
			if err == nil || !strings.Contains(string(out), "the record must not replace") {
				t.Fatalf("the conversion was not refused (%v):\n%s", err, out)
			}
			if after, _ := os.ReadFile(kept); !bytes.Equal(after, before) {
				t.Errorf("%s was replaced", kept)
			}
			if left, _ := os.ReadDir(dir); len(left) != len(entries) {
				t.Errorf("the refused conversion left %d files where there were %d", len(left), len(entries))
			}
		})
	}
}

// A conversion that cannot write its record or its library-reference table writes no output either.
func TestConvertWritesNoOutputItCannotComplete(t *testing.T) {
	binary := buildCLI(t)
	const model = "package A {\n    part def V { attribute m = 1; }\n}\n"
	for _, tc := range []struct {
		name string
		args func(input, output string) []string
	}{
		{"record", func(input, output string) []string {
			if err := os.Mkdir(output+export.InclusionRecordSuffix, 0o755); err != nil {
				t.Fatal(err)
			}
			return []string{input, "-convert", "ttl", "-include-implied", "-o", output}
		}},
		{"library references", func(input, output string) []string {
			table := filepath.Join(filepath.Dir(output), "refs")
			if err := os.Mkdir(table, 0o755); err != nil {
				t.Fatal(err)
			}
			return []string{input, "-convert", "api-json", "-o", output, "-library-references", table}
		}},
	} {
		for _, existing := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				input, output := filepath.Join(dir, "a.sysml"), filepath.Join(dir, "out")
				if err := os.WriteFile(input, []byte(model), 0o644); err != nil {
					t.Fatal(err)
				}
				if existing {
					if err := os.WriteFile(output, []byte("kept\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				out, err := exec.Command(binary, tc.args(input, output)...).CombinedOutput()
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 2 {
					t.Fatalf("the conversion ended with %v, want exit status 2:\n%s", err, out)
				}
				got, err := os.ReadFile(output)
				switch {
				case existing && string(got) != "kept\n":
					t.Errorf("the failed conversion replaced its output with %d bytes", len(got))
				case !existing && err == nil:
					t.Errorf("the failed conversion left an output of %d bytes", len(got))
				}
				if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) != 0 {
					t.Errorf("the failed conversion left %v", left)
				}
			})
		}
	}
}

// An output written without implied relationships keeps no record of an earlier one that included them.
func TestConvertRemovesTheRecordOfAReplacedOutput(t *testing.T) {
	binary := buildCLI(t)
	const model = "package A {\n    part def V { attribute m = 1; }\n}\n"
	for _, format := range []string{"ttl", "api-json", "sysml"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			input, output := filepath.Join(dir, "a.sysml"), filepath.Join(dir, "out")
			record := output + export.InclusionRecordSuffix
			if err := os.WriteFile(input, []byte(model), 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(binary, input, "-convert", "ttl", "-include-implied", "-o", output).CombinedOutput(); err != nil {
				t.Fatalf("%v:\n%s", err, out)
			}
			if _, err := os.Stat(record); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(binary, input, "-convert", format, "-o", output).CombinedOutput()
			if err != nil {
				t.Fatalf("%v:\n%s", err, out)
			}
			if _, err := os.Stat(record); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the record of the replaced output is still there (%v)", err)
			}
			if !strings.Contains(string(out), "removed "+record) {
				t.Errorf("the conversion does not say it removed the record:\n%s", out)
			}
		})
	}
	t.Run("another file", func(t *testing.T) {
		dir := t.TempDir()
		input, output := filepath.Join(dir, "a.sysml"), filepath.Join(dir, "out.ttl")
		other := output + export.InclusionRecordSuffix
		if err := os.WriteFile(input, []byte(model), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(other, []byte("@prefix ex: <urn:ex:> .\nex:a ex:b ex:c .\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(binary, input, "-convert", "ttl", "-o", output).CombinedOutput(); err != nil {
			t.Fatalf("%v:\n%s", err, out)
		}
		if _, err := os.Stat(other); err != nil {
			t.Errorf("a file that is no inclusion record was removed: %v", err)
		}
	})
}

// A conversion whose output cannot be written leaves what stands beside the output as it was.
func TestConvertThatCannotWriteItsOutputLeavesWhatIsBesideIt(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("no /dev/full to fail the output's write on")
	}
	binary := buildCLI(t)
	dir := t.TempDir()
	input, table := filepath.Join(dir, "a.sysml"), filepath.Join(dir, "refs.json")
	if err := os.WriteFile(input, []byte("package A {\n    part def V { attribute m = 1; }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(table, []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(binary, input, "-convert", "api-json", "-o", "/dev/full", "-library-references", table).CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("the conversion ended with %v, want exit status 2:\n%s", err, out)
	}
	if got, err := os.ReadFile(table); err != nil || string(got) != "kept\n" {
		t.Errorf("the failed conversion replaced the table beside its output with %d bytes (%v)", len(got), err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) != 0 {
		t.Errorf("the failed conversion left %v", left)
	}
}

// An included output written again keeps its record while it is the model the record describes, and
// loses it once it is another: the model and the relationship set, not the bytes, are what is compared.
func TestConvertKeepsTheRecordOfAnOutputWrittenAgain(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	output := filepath.Join(dir, "out.ttl")
	record := output + export.InclusionRecordSuffix
	include := func(name, model, to string) {
		t.Helper()
		input := filepath.Join(dir, name)
		if err := os.WriteFile(input, []byte(model), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(binary, input, "-convert", "ttl", "-include-implied", "-o", to).CombinedOutput(); err != nil {
			t.Fatalf("%v:\n%s", err, out)
		}
	}
	include("a.sysml", "package A {\n    part def V { attribute m = 1; }\n}\n", output)
	before, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(binary, output, "-convert", "ttl", "-o", output).CombinedOutput(); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	after, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("the record of an output written again as it was is gone: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the record of an output written again as it was changed")
	}
	parsed, err := export.ParseInclusionRecord(after)
	if err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := parsed.VerifyModel(written); err != nil {
		t.Errorf("the kept record does not describe the output: %v", err)
	}

	// Another model's included output written over it is not what the record describes.
	other := filepath.Join(dir, "other.ttl")
	include("b.sysml", "package B {\n    part def W { attribute n = 2; }\n    part w : W;\n}\n", other)
	out, err := exec.Command(binary, other, "-convert", "ttl", "-o", output).CombinedOutput()
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if _, err := os.Stat(record); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the record of an output replaced by another model is still there (%v)", err)
	}
	if !strings.Contains(string(out), "removed "+record) {
		t.Errorf("the conversion does not say it removed the record:\n%s", out)
	}
}

// A file beside the output too large to read as its record refuses the conversion, unread, whether
// the conversion would read it as the record it replaces or write its own record over it.
func TestConvertRefusesAnOversizedFileWhereItsRecordGoes(t *testing.T) {
	binary := buildCLI(t)
	for _, tc := range []struct {
		name   string
		args   []string
		linked bool
	}{
		{"read as the record replaced", nil, false},
		{"written over", []string{"-include-implied"}, false},
		{"behind a link where the record replaced would be", nil, true},
		{"written over through a link", []string{"-include-implied"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			input, output := filepath.Join(dir, "a.sysml"), filepath.Join(dir, "out.ttl")
			beside := output + export.InclusionRecordSuffix
			large := beside
			if tc.linked {
				large = filepath.Join(dir, "elsewhere")
				if err := os.Symlink(large, beside); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(input, []byte("package A {\n    part def V { attribute m = 1; }\n}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			file, err := os.Create(large)
			if err != nil {
				t.Fatal(err)
			}
			// Sparse: the size is what the conversion must refuse on.
			if err := file.Truncate(64<<20 + 1); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(binary, append([]string{input, "-convert", "ttl", "-o", output}, tc.args...)...).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 2 {
				t.Fatalf("the conversion ended with %v, want exit status 2:\n%s", err, out)
			}
			if !strings.Contains(string(out), beside+" is larger than 64 MiB, too large to read as the inclusion record") {
				t.Errorf("the refusal does not name the file and the cap:\n%s", out)
			}
			if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the refused conversion wrote its output (%v)", err)
			}
			if info, err := os.Stat(large); err != nil || info.Size() != 64<<20+1 {
				t.Errorf("the refused conversion changed the file beside its output (%v)", err)
			}
		})
	}
}

// An output file that takes no write fails where it is installed, after everything beside it was
// staged: the table beside it stays as it was.
func TestConvertThatCannotInstallItsOutputFileLeavesWhatIsBesideIt(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the superuser writes a read-only file")
	}
	binary := buildCLI(t)
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	input, table, output := filepath.Join(dir, "a.sysml"), filepath.Join(dir, "refs.json"), filepath.Join(locked, "out.json")
	for path, content := range map[string]string{input: "package A {\n    part def V { attribute m = 1; }\n}\n", table: "kept\n", output: "old\n"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(output, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	out, err := exec.Command(binary, input, "-convert", "api-json", "-o", output, "-library-references", table).CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("the conversion ended with %v, want exit status 2:\n%s", err, out)
	}
	for path, want := range map[string]string{table: "kept\n", output: "old\n"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("the failed conversion left %s as %q (%v), want %q", path, got, err, want)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) != 0 {
		t.Errorf("the failed conversion left %v", left)
	}
}

// A table or a record that is a writable file in a directory taking no new file is written in
// place, as the output is there.
func TestConvertWritesBesideItsOutputInADirectoryThatTakesNoNewFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the superuser writes a read-only directory")
	}
	binary := buildCLI(t)
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "a.sysml")
	table, output := filepath.Join(locked, "refs.json"), filepath.Join(locked, "out.ttl")
	record := output + export.InclusionRecordSuffix
	for path, content := range map[string]string{input: "package A {\n    part def V { attribute m = 1; }\n}\n", table: "old\n", output: "old\n", record: "old\n"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if out, err := exec.Command(binary, input, "-convert", "api-json", "-o", filepath.Join(dir, "out.json"), "-library-references", table).CombinedOutput(); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	var refs []export.APIJSONLibraryReference
	if data, err := os.ReadFile(table); err != nil || json.Unmarshal(data, &refs) != nil {
		t.Errorf("the table was not written in place: %q (%v)", data, err)
	}
	if out, err := exec.Command(binary, input, "-convert", "ttl", "-include-implied", "-o", output).CombinedOutput(); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	exported, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := export.ParseInclusionRecord(data)
	if err != nil {
		t.Fatalf("the record was not written in place: %v", err)
	}
	if err := parsed.Verify(exported); err != nil {
		t.Error(err)
	}
}
