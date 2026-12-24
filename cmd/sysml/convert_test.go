package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// cliBuildFlags are extra `go build` flags for the binary, as a tagged test build's tags.
var cliBuildFlags []string

// needs skips a test of feature groups the build under test leaves out; re_test.go
// holds what such a build answers instead.
func needs(t *testing.T, groups ...*feature) {
	t.Helper()
	for _, group := range groups {
		if !group.linked {
			t.Skipf("built without %s", group.name)
		}
	}
}

// leftOut reports whether a command line uses a flag, a flag value or a marker
// of a feature group the build under test leaves out.
func leftOut(args ...string) bool {
	line := strings.Join(args, " ")
	for _, group := range features {
		if group.linked {
			continue
		}
		if group.mentionedIn(line) {
			return true
		}
		for name, values := range group.values {
			for i, arg := range args[:max(len(args)-1, 0)] {
				if arg == "-"+name && slices.Contains(values, args[i+1]) {
					return true
				}
			}
		}
	}
	return false
}

// needsArgs skips a case whose command line a build without a feature group refuses.
func needsArgs(t *testing.T, args ...string) {
	t.Helper()
	if leftOut(args...) {
		t.Skipf("the build leaves out a feature group of %v", args)
	}
}

// buildCLI builds the sysml binary once per test binary so the tests exercise the
// real command line, flag parsing included.
func buildCLI(t *testing.T) string {
	t.Helper()
	path, err := testBuilds.Build("sysml", ".", cliBuildFlags...)
	if err != nil {
		t.Fatalf("building sysml: %v", err)
	}
	return path
}

const sampleModel = `package Demo {
    part def Engine;
    part def Vehicle {
        attribute mass : Real = 1200.0;
        part engine : Engine[1];
    }
}
`

// refusedModel contains a non-constant ElementId value the RDF mapping cannot
// carry back from the graph.
const refusedModel = `package Demo {
    @IdentityMetadata::ProjectRef { projectId = "proj-1"; }
    attribute origin = "el-";
    part def A {
        @IdentityMetadata::ElementId { id = origin; }
    }
}
`

// duplicateModel declares one name twice in a namespace: the mapping keeps
// both, the later one identified by its position.
const duplicateModel = `package P {
 private import ScalarValues::*;
 part def A { attribute x : Real; }
 part def A { attribute y : Real; }
}
`

func TestConvertRoundTripThroughCLI(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "model.sysml")
	turtle := filepath.Join(dir, "model.ttl")
	back := filepath.Join(dir, "back.sysml")
	if err := os.WriteFile(model, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}

	run(t, binary, model, "-convert", "ttl", "-o", turtle)
	data, err := os.ReadFile(turtle)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"@prefix sysml:", "elmt:Demo__Vehicle", "a sysml:PartDefinition"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("Turtle output is missing %q:\n%s", want, data)
		}
	}

	run(t, binary, turtle, "-convert", "sysml", "-o", back)
	got, err := os.ReadFile(back)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(strings.Fields(string(got)), " ") != strings.Join(strings.Fields(sampleModel), " ") {
		t.Errorf("round trip changed the model:\n%s", got)
	}
}

func TestConvertToStdout(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "model.sysml")
	if err := os.WriteFile(model, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}
	// With no -o, the conversion is written to stdout.
	out := run(t, binary, model, "-convert", "ttl")
	if !strings.Contains(out, "@prefix sysml:") {
		t.Errorf("expected Turtle on stdout, got:\n%s", out)
	}
}

func TestConvertAPIJSONLibraryFallbackWarnsOnStderr(t *testing.T) {
	binary := buildCLI(t)
	data, err := os.ReadFile(filepath.Join("..", "..", "tests", "export", "testdata", "interchange", "library_identity.toolkit.full.json"))
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "library.json")
	if err := os.WriteFile(input, data, 0o644); err != nil {
		t.Fatal(err)
	}
	result := runCommand(t, exec.Command(binary, input, "-from", "api-json", "-convert", "sysml"))
	if result.status != 0 {
		t.Fatalf("conversion exited %d:\n%s%s", result.status, result.stdout, result.stderr)
	}
	if !strings.Contains(result.stderr, "warning: the library element") ||
		!strings.Contains(result.stderr, "resolved by its qualified name ScalarValues::Real") {
		t.Errorf("the library identity warning was not written to stderr:\n%s", result.stderr)
	}
	if strings.Contains(result.stdout, "warning:") || !strings.Contains(result.stdout, "library package DocumentLibrary") {
		t.Errorf("stdout contains the wrong conversion output:\n%s", result.stdout)
	}
}

func TestConvertRecordedReportsAPIJSONWarning(t *testing.T) {
	stdout, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdout.Close() })
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stderr.Close() })
	oldStdout, oldStderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = stdout, stderr
	defer func() {
		os.Stdout, os.Stderr = oldStdout, oldStderr
	}()

	status, err := convertRecorded(apiJSONFixture(t, "library_identity.toolkit.full.json"), convert.FormatSysML)
	if err != nil || status != 0 {
		t.Fatalf("recorded conversion returned status %d, error %v", status, err)
	}
	if err := stderr.Sync(); err != nil {
		t.Fatal(err)
	}
	warnings, err := os.ReadFile(stderr.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(warnings), "warning: the library element") {
		t.Fatalf("recorded conversion omitted the library warning:\n%s", warnings)
	}
}

// TestConvertFlagOrder checks that the model may be named before or after the
// flags that apply to it, since Go's flag package stops at the first file name
// unless the arguments are reordered.
func TestConvertFlagOrder(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "model.sysml")
	if err := os.WriteFile(model, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}

	orders := map[string][]string{
		"model first":  {model, "-convert", "ttl"},
		"flags first":  {"-convert", "ttl", model},
		"model middle": {"-from", "sysml", model, "-convert", "ttl"},
	}
	for name, args := range orders {
		t.Run(name, func(t *testing.T) {
			if out := run(t, binary, args...); !strings.Contains(out, "@prefix sysml:") {
				t.Errorf("expected Turtle on stdout, got:\n%s", out)
			}
		})
	}
}

func TestConvertExplicitFormats(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	// An extension the tool does not recognize, so the formats must be named.
	model := filepath.Join(dir, "model.txt")
	if err := os.WriteFile(model, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}
	out := run(t, binary, model, "-convert", "turtle", "-from", "sysml")
	if !strings.Contains(out, "@prefix sysml:") {
		t.Errorf("expected Turtle on stdout, got:\n%s", out)
	}
}

func TestConvertSameFormatReformats(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "model.sysml")
	// Badly indented, with a comment that a re-print from the AST would lose.
	if err := os.WriteFile(model, []byte("package P {\n// keep me\npart def Q;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := run(t, binary, model, "-convert", "sysml")
	if !strings.Contains(out, "// keep me") {
		t.Errorf("the comment was dropped:\n%s", out)
	}
	if !strings.Contains(out, "    part def Q;") {
		t.Errorf("the output was not re-indented:\n%s", out)
	}
}

func TestConvertErrors(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()

	model := filepath.Join(dir, "model.sysml")
	if err := os.WriteFile(model, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}
	unknownExt := filepath.Join(dir, "model.txt")
	if err := os.WriteFile(unknownExt, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.sysml")
	if err := os.WriteFile(broken, []byte("part def {"), 0o644); err != nil {
		t.Fatal(err)
	}
	badTurtle := filepath.Join(dir, "bad.ttl")
	if err := os.WriteFile(badTurtle, []byte("_:blank <urn:p> \"v\" ."), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := map[string]struct {
		args []string
		want string
	}{
		"missing input":       {[]string{filepath.Join(dir, "absent.sysml"), "-convert", "ttl"}, "absent.sysml"},
		"no input":            {[]string{"-convert", "ttl"}, "no model to convert"},
		"unknown extension":   {[]string{unknownExt, "-convert", "ttl"}, "cannot tell the format"},
		"unknown format":      {[]string{model, "-convert", "xml"}, "unknown format"},
		"file as format":      {[]string{"-convert", model}, "-convert names the format"},
		"several to notation": {[]string{model, model, "-convert", "sysml"}, "converts to ttl or api-json"},
		"several to a branch": {[]string{model, model, "-convert", "ttl", "-o", "flexo://p/main"}, "is written to a file"},
		"forgotten value":     {[]string{model, "-convert", "ttl", "-o"}, "flag needs an argument: -o"},
		"syntax error":        {[]string{broken, "-convert", "ttl"}, "syntax error"},
		"unsupported rdf":     {[]string{badTurtle, "-convert", "sysml"}, "blank node"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			needsArgs(t, tc.args...)
			cmd := exec.Command(binary, tc.args...)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("expected a non-zero exit, got:\n%s", out)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Errorf("expected %q in the error, got:\n%s", tc.want, out)
			}
		})
	}
}

// TestConvertIDFormMisuse checks -id is refused, as a usage error, on every
// conversion but SysML notation to an RDF form.
func TestConvertIDFormMisuse(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "model.sysml")
	if err := os.WriteFile(model, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"without convert":       {model, "-id", "uuid"},
		"to notation":           {model, "-convert", "sysml", "-id", "uuid"},
		"from interchange json": {model, "-from", "api-json", "-convert", "api-json", "-id", "uuid"},
		"with migrate":          {model, "-from", "xmi", "-migrate", "sysml", "-id", "uuid"},
	} {
		t.Run(name, func(t *testing.T) {
			needsArgs(t, args...)
			res := runCommand(t, exec.Command(binary, args...))
			if res.status != 2 || !strings.Contains(res.stderr, "-id") {
				t.Errorf("%v: status %d, stderr:\n%s", args, res.status, res.stderr)
			}
		})
	}
}

// TestConvertRDFIsMarkedExperimental checks every RDF conversion says so on
// stderr — including one the mapping refuses — and that the notice never lands
// in the converted model on stdout.
func TestConvertRDFIsMarkedExperimental(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "model.sysml")
	positionalName := filepath.Join(dir, "positional-name.sysml")
	positionalTurtle := filepath.Join(dir, "positional-name.ttl")
	positionalBack := filepath.Join(dir, "positional-name-back.sysml")
	behavior := filepath.Join(dir, "refused.sysml")
	if err := os.WriteFile(model, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(positionalName, []byte("package P { part def A; part def '@2'; part def A; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(behavior, []byte(refusedModel), 0o644); err != nil {
		t.Fatal(err)
	}

	to := runCommand(t, exec.Command(binary, model, "-convert", "ttl"))
	if to.status != 0 {
		t.Fatalf("converting to Turtle failed: %s%s", to.stdout, to.stderr)
	}
	if !strings.Contains(to.stderr, "RDF conversion — Turtle and the API's JSON element form alike — is experimental") {
		t.Errorf("no experimental notice on stderr:\n%s", to.stderr)
	}
	converted := runCommand(t, exec.Command(binary, positionalName, "-convert", "ttl", "-o", positionalTurtle))
	if converted.status != 0 {
		t.Fatalf("converting the positional-name model failed: %s%s", converted.stdout, converted.stderr)
	}
	turtle, err := os.ReadFile(positionalTurtle)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(turtle), `sysml:qualifiedName "P::'@2'"`) {
		t.Errorf("Turtle lacks the quoted name identity:\n%s", turtle)
	}
	back := runCommand(t, exec.Command(binary, positionalTurtle, "-convert", "sysml", "-o", positionalBack))
	if back.status != 0 {
		t.Fatalf("converting back from the positional-name graph failed: %s%s", back.stdout, back.stderr)
	}
	notation, err := os.ReadFile(positionalBack)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(notation), "part def A") != 2 || !strings.Contains(string(notation), "part def '@2'") {
		t.Errorf("the positional-name model did not come back:\n%s", notation)
	}
	if strings.Contains(to.stdout, "experimental") {
		t.Errorf("the notice landed in the converted model:\n%s", to.stdout)
	}

	positionalTurtleFile := filepath.Join(dir, "model.ttl")
	run(t, binary, model, "-convert", "ttl", "-o", positionalTurtleFile)
	from := runCommand(t, exec.Command(binary, positionalTurtleFile, "-convert", "sysml"))
	if !strings.Contains(from.stderr, "RDF conversion — Turtle and the API's JSON element form alike — is experimental") {
		t.Errorf("reading RDF is experimental too, but was not marked:\n%s", from.stderr)
	}

	positionalNotation := runCommand(t, exec.Command(binary, model, "-convert", "sysml"))
	if strings.Contains(positionalNotation.output(), "experimental") {
		t.Errorf("a notation conversion is stable, but was marked:\n%s", positionalNotation.output())
	}

	refused := runCommand(t, exec.Command(binary, behavior, "-convert", "ttl"))
	if refused.status == 0 {
		t.Fatalf("expected the mapping to refuse a non-constant ElementId:\n%s", refused.stdout)
	}
	if !strings.Contains(refused.stderr, "RDF conversion — Turtle and the API's JSON element form alike — is experimental") {
		t.Errorf("a refusal is the experimental behavior, but was not marked:\n%s", refused.stderr)
	}
}

// TestConvertDuplicateMemberNames converts a model declaring one name twice
// in a namespace: the later member is exported as its own element, identified
// by its position.
func TestConvertDuplicateMemberNames(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "model.sysml")
	if err := os.WriteFile(model, []byte(duplicateModel), 0o644); err != nil {
		t.Fatal(err)
	}
	res := runCommand(t, exec.Command(binary, model, "-convert", "json"))
	if res.status != 0 {
		t.Fatalf("the duplicate-name model was refused: %s%s", res.stdout, res.stderr)
	}
	var elements []map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &elements); err != nil {
		t.Fatalf("the JSON conversion did not parse: %v\n%s", err, res.stdout)
	}
	var defs []map[string]any
	for _, el := range elements {
		if el["@type"] == "PartDefinition" && el["declaredName"] == "A" {
			defs = append(defs, el)
		}
	}
	if len(defs) != 2 {
		t.Fatalf("got %d `part def A` elements, want 2:\n%s", len(defs), res.stdout)
	}
	if defs[0]["@id"] == defs[1]["@id"] {
		t.Errorf("the two `part def A` share an @id %v", defs[0]["@id"])
	}
	if defs[0]["qualifiedName"] != "P::A" {
		t.Errorf("first qualifiedName is %v, want P::A", defs[0]["qualifiedName"])
	}
	if _, hasQualifiedName := defs[1]["qualifiedName"]; hasQualifiedName {
		t.Errorf("second duplicate carries qualifiedName: %v", defs[1]["qualifiedName"])
	}
}

// run executes the binary and returns everything it wrote, failing the test if
// it exits non-zero.
func run(t *testing.T, binary string, args ...string) string {
	t.Helper()
	out, err := exec.Command(binary, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

// TestConvertMigratesXMI drives a SysML v1 migration through the command line:
// the .xmi extension picks the input format, -migration-report writes text or
// JSON by extension, the summary goes to stderr otherwise, and XMI is never a
// target. -convert refuses the v1 model with the -migrate run that handles it,
// and -migrate refuses a v2 model with the -convert run.
func TestMigrateMigratesXMI(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	dir := t.TempDir()
	xmi := filepath.Join("..", "..", "tests", "migrate", "testdata", "xmi", "vehicle.xmi")
	model := filepath.Join(dir, "model.sysml")
	if err := os.WriteFile(model, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}

	migrated := runCommand(t, exec.Command(binary, xmi, "-migrate", "sysml"))
	if migrated.status != 0 {
		t.Fatalf("migrating failed: %s%s", migrated.stdout, migrated.stderr)
	}
	if !strings.Contains(migrated.stdout, "part def Vehicle") {
		t.Errorf("no migrated notation on stdout:\n%s", migrated.stdout)
	}
	if !strings.Contains(migrated.stderr, "migration: migrated") || strings.Contains(migrated.stdout, "migration:") {
		t.Errorf("the migration summary belongs on stderr:\nstdout: %s\nstderr: %s", migrated.stdout, migrated.stderr)
	}
	if !strings.Contains(migrated.stderr, "note: SysML v1 migration is experimental") || strings.Contains(migrated.stdout, "experimental") {
		t.Errorf("the experimental notice belongs on stderr:\nstdout: %s\nstderr: %s", migrated.stdout, migrated.stderr)
	}

	textReport := filepath.Join(dir, "report.txt")
	jsonReport := filepath.Join(dir, "report.json")
	layoutExport := filepath.Join(dir, "layout.xml")
	turtle := filepath.Join(dir, "model.ttl")
	run(t, binary, xmi, "-migrate", "ttl", "-o", turtle, "-migration-report", textReport)
	run(t, binary, xmi, "-from", "xmi", "-migrate", "sysml", "-o", model, "-migration-report", jsonReport)
	text, err := os.ReadFile(textReport)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "unmapped") || !strings.Contains(string(text), "Vehicle") {
		t.Errorf("text report lacks its verdicts:\n%s", text)
	}
	var report migrate.Report
	raw, err := os.ReadFile(jsonReport)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("JSON report does not decode: %v\n%s", err, raw)
	}
	if report.Exporter != "Example UML Tool" || len(report.Entries) == 0 {
		t.Errorf("JSON report is incomplete: exporter %q, %d entries", report.Exporter, len(report.Entries))
	}
	// The report is versioned and bound to the run: it names the bytes read and the bytes written.
	var stamp struct{ FormatVersion int }
	if err := json.Unmarshal(raw, &stamp); err != nil || stamp.FormatVersion != migrate.ReportFormatVersion {
		t.Errorf("JSON report format version %d (%v), want %d", stamp.FormatVersion, err, migrate.ReportFormatVersion)
	}
	for _, bound := range []struct {
		what string
		path string
		got  *migrate.Fingerprint
	}{{"input", xmi, report.Input}, {"output", model, report.Output}} {
		data, err := os.ReadFile(bound.path)
		if err != nil {
			t.Fatal(err)
		}
		if want := migrate.FingerprintOf(data); bound.got == nil || *bound.got != want {
			t.Errorf("JSON report %s fingerprint %v, want %v of %s", bound.what, bound.got, want, bound.path)
		}
	}
	// The written notation must be what the ttl was built from.
	run(t, binary, model, "-convert", "ttl")

	// A copy of the input, so a refused overwrite that slipped through could not touch testdata.
	source, err := os.ReadFile(xmi)
	if err != nil {
		t.Fatal(err)
	}
	v1 := filepath.Join(dir, "v1.xmi")
	if err := os.WriteFile(v1, source, 0o644); err != nil {
		t.Fatal(err)
	}
	hardLink := filepath.Join(dir, "v1-hard.xmi")
	if err := os.Link(v1, hardLink); err != nil {
		hardLink = v1
	}
	t.Cleanup(func() {
		if got, err := os.ReadFile(v1); err != nil || !bytes.Equal(got, source) {
			t.Errorf("the v1 model was modified (err %v)", err)
		}
	})

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"xmi as target":                                {[]string{model, "-convert", "xmi"}, "cannot write xmi"},
		"xmi as migration target":                      {[]string{xmi, "-migrate", "xmi"}, "cannot write xmi"},
		"report with convert":                          {[]string{model, "-convert", "ttl", "-migration-report", textReport}, "-migration-report accompanies -migrate"},
		"report without migrate":                       {[]string{model, "-migration-report", textReport}, "-migration-report accompanies -migrate"},
		"notation read as xmi":                         {[]string{model, "-from", "xmi", "-migrate", "sysml"}, "model.sysml"},
		"notation migrated":                            {[]string{model, "-migrate", "sysml"}, "is sysml input, which is converted, not migrated: only a SysML v1 model (xmi, uml or mdzip) is migrated; write `sysml " + model + " -convert sysml`"},
		"notation migrated by -from":                   {[]string{model, "-from", "sysml", "-migrate", "ttl"}, "write `sysml " + model + " -from sysml -convert ttl`"},
		"v1 converted":                                 {[]string{v1, "-convert", "sysml"}, v1 + " is a SysML v1 model, which is migrated, not converted: every element is mapped, approximated or left unmapped and reported element by element; write `sysml " + v1 + " -migrate sysml -o v1.sysml -migration-report v1.report.txt`"},
		"v1 converted to ttl by -from":                 {[]string{v1, "-from", "mdzip", "-convert", "ttl"}, "write `sysml " + v1 + " -from mdzip -migrate ttl -o v1.ttl -migration-report v1.report.txt`"},
		"convert and migrate":                          {[]string{v1, "-convert", "sysml", "-migrate", "sysml"}, "-convert and -migrate are mutually exclusive"},
		"migrate and query":                            {[]string{v1, "-migrate", "sysml", "-query", "Vehicle"}, "-migrate and -query are mutually exclusive"},
		"migrate and render":                           {[]string{v1, "-migrate", "sysml", "-render", "Demo::overview"}, "-migrate, -render and -render-document each write a document out"},
		"migrate and validate":                         {[]string{v1, "-migrate", "sysml", "-validate"}, "-migrate writes the migrated model out and decides nothing about it"},
		"migrate without a model":                      {[]string{"-migrate", "sysml"}, "no model to migrate"},
		"migrate several models":                       {[]string{v1, v1, "-migrate", "sysml"}, "-migrate migrates one SysML v1 model per run"},
		"id with migrate":                              {[]string{v1, "-migrate", "ttl", "-id", "uuid"}, "-id accompanies -convert"},
		"image base URL with convert":                  {[]string{model, "-convert", "ttl", "-image-base-url", "https://ve.example.org"}, "-image-base-url accompanies -migrate"},
		"portable with convert":                        {[]string{model, "-convert", "ttl", "-portable"}, "-portable accompanies -migrate"},
		"portable with validate":                       {[]string{model, "-validate", "-portable"}, "-portable accompanies -migrate"},
		"project id with convert":                      {[]string{model, "-convert", "ttl", "-project-id", "proj-1"}, "-project-id accompanies -migrate"},
		"empty project id":                             {[]string{v1, "-migrate", "sysml", "-project-id", ""}, `-project-id "" names no project: a project id is`},
		"blank project id":                             {[]string{v1, "-migrate", "sysml", "-project-id", " \t"}, `-project-id " \t" names no project`},
		"project id over two lines":                    {[]string{v1, "-migrate", "sysml", "-project-id", "a\nb"}, `-project-id "a\nb" names no project`},
		"project id with a control character":          {[]string{v1, "-migrate", "sysml", "-project-id", "a\x1bb"}, "no control character"},
		"report over the model":                        {[]string{xmi, "-migrate", "sysml", "-o", textReport, "-migration-report", textReport}, "-migration-report and -o both name"},
		"report over the model through dangling links": {[]string{xmi, "-migrate", "sysml", "-o", danglingLink(t, dir, "model-link", "shared.txt"), "-migration-report", danglingLink(t, dir, "report-link", "shared.txt")}, "-migration-report and -o both name"},
		"report over the input":                        {[]string{xmi, "-migrate", "sysml", "-migration-report", xmi}, "names the model being migrated"},
		"report over the input, spelled differently":   {[]string{xmi, "-migrate", "sysml", "-migration-report", filepath.Join(filepath.Dir(xmi), ".", filepath.Base(xmi))}, "names the model being migrated"},
		"report over the input through a link":         {[]string{xmi, "-migrate", "sysml", "-migration-report", symlinkTo(t, dir, "input-link", xmi)}, "names the model being migrated"},
		"report over the model, spelled differently":   {[]string{xmi, "-migrate", "sysml", "-o", filepath.Join(filepath.Dir(textReport), ".", filepath.Base(textReport)), "-migration-report", textReport}, "-migration-report and -o both name"},
		"output over the input":                        {[]string{v1, "-migrate", "sysml", "-o", v1}, "-o names the model being migrated"},
		"output over the input, spelled differently":   {[]string{v1, "-migrate", "sysml", "-o", filepath.Join(dir, ".", "v1.xmi")}, "-o names the model being migrated"},
		"output over the input through a link":         {[]string{v1, "-migrate", "sysml", "-o", symlinkTo(t, dir, "v1-link", v1)}, "-o names the model being migrated"},
		"output over the input through a hard link":    {[]string{v1, "-migrate", "sysml", "-o", hardLink}, "-o names the model being migrated"},
		"layout without migrate":                       {[]string{model, "-layout", layoutExport}, "-layout accompanies -migrate"},
		"layout with convert":                          {[]string{model, "-convert", "ttl", "-layout", layoutExport}, "-layout accompanies -migrate"},
		"layout over the model":                        {[]string{xmi, "-migrate", "sysml", "-o", layoutExport, "-layout", layoutExport}, "-layout and -o both name"},
		"layout over the report":                       {[]string{xmi, "-migrate", "sysml", "-migration-report", layoutExport, "-layout", layoutExport}, "-layout and -migration-report both name"},
		"layout over the input":                        {[]string{xmi, "-migrate", "sysml", "-layout", xmi}, "names the model being migrated"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := exec.Command(binary, tc.args...).CombinedOutput()
			if err == nil {
				t.Fatalf("expected a non-zero exit, got:\n%s", out)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Errorf("expected %q in the error, got:\n%s", tc.want, out)
			}
		})
	}
}

// toolOnlyXMI is a v1 document holding one element, a mockup of the tool's UI prototyping profile.
const toolOnlyXMI = `<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
         xmlns:uml="http://www.omg.org/spec/UML/20161101"
         xmlns:UI="http://www.magicdraw.com/schemas/UI_Prototyping_Profile.xmi">
  <uml:Class xmi:type="uml:Class" xmi:id="_b" name="Start button"/>
  <UI:Button xmi:id="_a_b" base_Class="_b"/>
</xmi:XMI>
`

// A migration that writes no element of a document holding some says so ahead
// of its summary and exits 3, the output and the report written all the same.
func TestMigrateThatWritesNothingExitsPartial(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	dir := t.TempDir()
	xmi := writeModel(t, dir, "mockup.xmi", toolOnlyXMI)
	out, report := filepath.Join(dir, "out.sysml"), filepath.Join(dir, "report.txt")

	got := runCommand(t, exec.Command(binary, xmi, "-migrate", "sysml", "-o", out, "-migration-report", report))
	const nothing = "nothing of the model was written: none of the 1 element(s) reported is mapped or approximated (0 unmapped, 1 skipped)"
	if got.status != 3 || !strings.Contains(got.stderr, nothing) {
		t.Fatalf("exit %d:\n%s%s", got.status, got.stdout, got.stderr)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("the output is not written: %v", err)
	}
	if text, err := os.ReadFile(report); err != nil || !strings.Contains(string(text), "Start button") {
		t.Errorf("the report is not written: %v\n%s", err, text)
	}

	vehicle := filepath.Join("..", "..", "tests", "migrate", "testdata", "xmi", "vehicle.xmi")
	written := runCommand(t, exec.Command(binary, vehicle, "-migrate", "sysml", "-o", out))
	if written.status != 0 || strings.Contains(written.stderr, "nothing of the model") {
		t.Errorf("a migration that wrote the model: exit %d:\n%s", written.status, written.stderr)
	}
}

func TestLoadingXMIDirectlyPointsAtMigration(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	xmi := filepath.Join("..", "..", "tests", "migrate", "testdata", "xmi", "vehicle.xmi")
	for _, args := range [][]string{
		{xmi, "-validate"},
		{xmi, "-eval", "1"},
		{xmi, "-query", "Vehicle"},
	} {
		res := runCommand(t, exec.Command(binary, args...))
		if res.status != 2 || !strings.Contains(res.stderr, "migrate it first") || strings.Contains(res.stderr, "expected a namespace member") {
			t.Errorf("%v: status %d, stderr:\n%s", args, res.status, res.stderr)
		}
	}
}

func TestMigrationReportRefusedBeforeEveryMode(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "model.sysml")
	if err := os.WriteFile(model, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "report.txt")
	for _, args := range [][]string{
		{model, "-migration-report", report},
		{model, "-validate", "-migration-report", report},
		{model, "-compile", "P::F", "-o", filepath.Join(dir, "f"), "-migration-report", report},
		{model, "-sync-diff", filepath.Join(dir, "g.ttl"), "-migration-report", report},
		{model, "-render-all", filepath.Join(dir, "views"), "-migration-report", report},
		{model, "-render-documents", filepath.Join(dir, "docs"), "-migration-report", report},
	} {
		if leftOut(args...) {
			continue
		}
		res := runCommand(t, exec.Command(binary, args...))
		if res.status != 2 || !strings.Contains(res.stderr, "-migration-report accompanies -migrate") {
			t.Errorf("%v: status %d, stderr:\n%s", args[1:], res.status, res.stderr)
		}
		if _, err := os.Stat(report); err == nil {
			t.Errorf("%v: report written", args[1:])
		}
	}
}

// symlinkTo makes a symbolic link in dir to an existing target.
func symlinkTo(t *testing.T, dir, name, target string) string {
	t.Helper()
	abs, err := filepath.Abs(target)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, name)
	if err := os.Symlink(abs, link); err != nil {
		t.Skipf("cannot make a symbolic link: %v", err)
	}
	return link
}

// danglingLink makes a symbolic link in dir to a target that does not exist.
func danglingLink(t *testing.T, dir, name, target string) string {
	t.Helper()
	link := filepath.Join(dir, name)
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot make a symbolic link: %v", err)
	}
	return link
}

// TestConvertLayoutAugment migrates the layout fixture with its MTIP export:
// the views carry the export's geometry as DiagramLayout metadata.
func TestConvertLayoutAugment(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	xmi := filepath.Join("..", "..", "tests", "migrate", "testdata", "xmi", "layout.xmi")
	layout := filepath.Join("..", "..", "tests", "migrate", "testdata", "xmi", "layout.layout.xml")
	out := runCommand(t, exec.Command(binary, xmi, "-migrate", "sysml", "-layout", layout))
	if out.status != 0 {
		t.Fatalf("migrating with -layout failed: %s%s", out.stdout, out.stderr)
	}
	// The notation is laid out one statement per line; compare its words.
	words := strings.Join(strings.Fields(out.stdout), " ")
	for _, want := range []string{
		"metadata DiagramLayout::Layout about engine { x = 20; y = 10; width = 100; :>> DiagramLayout::Layout::height = 40; }",
		"metadata DiagramLayout::Route about drive { points = (120, 30, 200, 30); }",
		`@DiagramLayout::Canvas { unit = "px";`,
	} {
		if !strings.Contains(words, want) {
			t.Errorf("migrated notation lacks %q:\n%s", want, out.stdout)
		}
	}
	if !strings.Contains(out.stderr, "laid out 2 of 2 diagrams") {
		t.Errorf("the layout summary belongs on stderr:\n%s", out.stderr)
	}
}

// TestConvertImageBaseURL resolves a comment's server-relative <img src>
// against -image-base-url in a migration, refuses the flag on unmigrated
// input, and refuses a base that is not an absolute http(s) URL.
func TestConvertImageBaseURL(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join("..", "..", "tests", "migrate", "testdata", "xmi", "documents.xmi"))
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(string(data), `body="First note."`,
		`body="&lt;p&gt;&lt;img src=&quot;/projects/y/png&quot;&gt;&lt;/p&gt;&lt;p&gt;Figure 1. Caption&lt;/p&gt;"`, 1)
	model := filepath.Join(dir, "documents.xmi")
	if err := os.WriteFile(model, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "documents.sysml")
	res := runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-o", out, "-image-base-url", "https://mms.example.org"))
	if res.status != 0 {
		t.Fatalf("migrating: %s%s", res.stdout, res.stderr)
	}
	migrated, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(migrated), `attribute redefines location = "https://mms.example.org/projects/y/png";`) {
		t.Errorf("notation lacks the resolved image:\n%s", migrated)
	}

	v2 := filepath.Join(dir, "model.sysml")
	if err := os.WriteFile(v2, []byte(sampleModel), 0o644); err != nil {
		t.Fatal(err)
	}
	res = runCommand(t, exec.Command(binary, v2, "-convert", "sysml", "-image-base-url", "https://mms.example.org"))
	if res.status == 0 || !strings.Contains(res.stderr, "-image-base-url accompanies -migrate of a SysML v1 model") {
		t.Errorf("v2 input: status %d, stderr:\n%s", res.status, res.stderr)
	}
	res = runCommand(t, exec.Command(binary, v2, "-migrate", "sysml", "-image-base-url", "https://mms.example.org"))
	if res.status == 0 || !strings.Contains(res.stderr, "is sysml input, which is converted, not migrated") {
		t.Errorf("v2 input migrated: status %d, stderr:\n%s", res.status, res.stderr)
	}
	res = runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-o", out, "-image-base-url", "ftp://x"))
	if res.status == 0 || !strings.Contains(res.stderr, "not an absolute http(s) URL") {
		t.Errorf("ftp base: status %d, stderr:\n%s", res.status, res.stderr)
	}
}

// TestConvertImagesLandBesideResolvedOutput a symlinked -o writes the
// migration's image files beside the model the link resolves to, and -o
// naming a directory fails rather than scattering images into its parent.
func TestConvertImagesLandBesideResolvedOutput(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "documents.mdzip")
	if err := os.WriteFile(model, documentsMdzip(t), 0o644); err != nil {
		t.Fatal(err)
	}

	models := filepath.Join(dir, "models")
	if err := os.MkdirAll(models, 0o755); err != nil {
		t.Fatal(err)
	}
	link := symlinkTo(t, dir, "out.sysml", filepath.Join(models, "report.sysml"))
	res := runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-from", "mdzip", "-o", link))
	if res.status != 0 {
		t.Fatalf("converting: %s%s", res.stdout, res.stderr)
	}
	if _, err := os.Stat(filepath.Join(models, "images", "fleet.png")); err != nil {
		t.Errorf("the image did not land beside the resolved output: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "images")); err == nil {
		t.Error("images were written beside the link, not its target")
	}
	if _, err := os.Stat(filepath.Join(models, "report.sysml")); err != nil {
		t.Errorf("the model did not land at the resolved output: %v", err)
	}

	outDir := filepath.Join(dir, "adir")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	res = runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-from", "mdzip", "-o", outDir))
	if res.status == 0 || !strings.Contains(res.stderr, "which is not a file") {
		t.Errorf("directory -o: status %d, stderr:\n%s", res.status, res.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "images")); err == nil {
		t.Error("a failed run still wrote images")
	}
}

// TestMigrateRefusedDestinationWritesNoSidecars a migration whose images no
// destination can take leaves neither report nor results behind: stdout and a
// directory -o are refused before the sidecars are written.
func TestMigrateRefusedDestinationWritesNoSidecars(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "documents.mdzip")
	if err := os.WriteFile(model, documentsMdzip(t), 0o644); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "report.txt")
	results := filepath.Join(dir, "results.json")

	res := runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-migration-report", report, "-migration-results", results))
	if res.status == 0 || !strings.Contains(res.stderr, "-o a local file path is required") {
		t.Errorf("images to stdout: status %d, stderr:\n%s", res.status, res.stderr)
	}
	for _, sidecar := range []string{report, results} {
		if _, err := os.Stat(sidecar); err == nil {
			t.Errorf("a refused run still wrote %s", filepath.Base(sidecar))
		}
	}

	outDir := filepath.Join(dir, "adir")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	res = runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-o", outDir, "-migration-report", report))
	if res.status == 0 || !strings.Contains(res.stderr, "which is not a file") {
		t.Errorf("directory -o: status %d, stderr:\n%s", res.status, res.stderr)
	}
	if _, err := os.Stat(report); err == nil {
		t.Error("a refused run still wrote the report")
	}

	out := filepath.Join(dir, "documents.sysml")
	res = runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-o", out, "-migration-report", report, "-migration-results", results))
	if res.status != 0 {
		t.Fatalf("migrating: %s%s", res.stdout, res.stderr)
	}
	for _, written := range []string{out, report, results} {
		if _, err := os.Stat(written); err != nil {
			t.Errorf("the accepted run did not write %s: %v", filepath.Base(written), err)
		}
	}
}

// documentsMdzip packs the documents fixture with its attached image as an
// mdzip in memory, so the migration has image files to write.
func documentsMdzip(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "tests", "migrate", "testdata", "xmi", "documents.xmi"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	// Entries in a fixed order so two calls yield byte-identical archives.
	for _, entry := range []struct {
		name    string
		content []byte
	}{
		{"com.nomagic.magicdraw.uml_model.model", data},
		{"attachments/fleet.png", []byte("\x89PNG\r\n\x1a\n fleet bytes")},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(entry.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestConvertImageSidecarCollision refuses to write a migration image over a
// path the run already uses, here the input model itself.
func TestConvertImageSidecarCollision(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(dir, "images", "fleet.png")
	if err := os.WriteFile(model, documentsMdzip(t), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "documents.sysml")
	res := runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-from", "mdzip", "-o", out))
	if res.status == 0 || !strings.Contains(res.stderr, "would replace "+model) {
		t.Errorf("colliding -o: status %d, stderr:\n%s", res.status, res.stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused run still wrote the model")
	}
	if got, err := os.ReadFile(model); err != nil || !bytes.Equal(got, documentsMdzip(t)) {
		t.Error("the input model was overwritten")
	}
}

// TestConvertImageSidecarIsTheModel refuses a -o an image would land on,
// here through an images/ link back to the model's directory.
func TestConvertImageSidecarIsTheModel(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "documents.mdzip")
	if err := os.WriteFile(model, documentsMdzip(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "images")); err != nil {
		t.Skip(err)
	}
	out := filepath.Join(dir, "fleet.png")
	res := runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-from", "mdzip", "-o", out))
	if res.status == 0 || !strings.Contains(res.stderr, "would replace "+out) {
		t.Errorf("-o at an image's path: status %d, stderr:\n%s", res.status, res.stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused run still wrote to the model's path")
	}
}

// TestConvertModelOutputIsAnInput a model of several files is not written
// over one of them, whether -o names the file or a link to it.
func TestConvertModelOutputIsAnInput(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	a := filepath.Join(dir, "a.sysml")
	b := filepath.Join(dir, "b.sysml")
	sources := map[string]string{a: "package A;\n", b: "package B { import A::*; }\n"}
	write := func(t *testing.T) {
		for path, src := range sources {
			if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(t)
	link := filepath.Join(dir, "link.sysml")
	if err := os.Symlink(b, link); err != nil {
		t.Skip(err)
	}
	for name, out := range map[string]string{"first input": a, "second input": b, "link to an input": link} {
		t.Run(name, func(t *testing.T) {
			write(t)
			res := runCommand(t, exec.Command(binary, a, b, "-convert", "ttl", "-o", out))
			if res.status == 0 || !strings.Contains(res.stderr, "would replace") {
				t.Errorf("-o at an input's path: status %d, stderr:\n%s", res.status, res.stderr)
			}
			for path, src := range sources {
				if got, err := os.ReadFile(path); err != nil || string(got) != src {
					t.Errorf("%s was replaced (%v):\n%s", path, err, got)
				}
			}
		})
	}
	write(t)
	beside := filepath.Join(dir, "model.ttl")
	res := runCommand(t, exec.Command(binary, a, b, "-convert", "ttl", "-o", beside))
	if res.status != 0 {
		t.Fatalf("-o beside the inputs: status %d, stderr:\n%s", res.status, res.stderr)
	}
	if _, err := os.Stat(beside); err != nil {
		t.Error(err)
	}
}

// TestConvertModelFailureKeepsImages a migration whose model cannot be saved
// leaves the images beside the previous model as they were: the model and its
// images are committed only once every one of them is written.
func TestConvertModelFailureKeepsImages(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "documents.mdzip")
	if err := os.WriteFile(model, documentsMdzip(t), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")
	images := filepath.Join(outDir, "images")
	if err := os.MkdirAll(images, 0o755); err != nil {
		t.Fatal(err)
	}
	old := []byte("the previous model's image")
	if err := os.WriteFile(filepath.Join(images, "fleet.png"), old, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(outDir, "report.sysml")
	if err := os.WriteFile(out, []byte("package Previous;\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(outDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(outDir, 0o700) })
	res := runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-from", "mdzip", "-o", out))
	if res.status == 0 {
		t.Fatalf("saving into a closed directory succeeded:\n%s", res.stderr)
	}
	if got, err := os.ReadFile(filepath.Join(images, "fleet.png")); err != nil || !bytes.Equal(got, old) {
		t.Errorf("the failed model save replaced the previous model's image (%v)", err)
	}
	if got, err := os.ReadFile(out); err != nil || string(got) != "package Previous;\n" {
		t.Errorf("the previous model was replaced (%v)", err)
	}
	entries, err := os.ReadDir(images)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("staged files were left behind in %s: %v", images, entries)
	}
}

// TestConvertImageFailureKeepsModel an image that cannot be written leaves the
// previous model in place too, rather than a model referring to an image that
// was never saved.
func TestConvertImageFailureKeepsModel(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "documents.mdzip")
	if err := os.WriteFile(model, documentsMdzip(t), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")
	images := filepath.Join(outDir, "images")
	if err := os.MkdirAll(images, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(outDir, "report.sysml")
	if err := os.WriteFile(out, []byte("package Previous;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(images, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(images, 0o700) })
	res := runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-from", "mdzip", "-o", out))
	if res.status == 0 {
		t.Fatalf("writing an image into a closed directory succeeded:\n%s", res.stderr)
	}
	if got, err := os.ReadFile(out); err != nil || string(got) != "package Previous;\n" {
		t.Errorf("the previous model was replaced although its image was not written (%v)", err)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("staged files were left behind in %s: %v", outDir, entries)
	}
}

// TestStrictConvertWritesNoExtensionNotation runs a strict migration through
// the command line: no OpenSysML extension statement is written.
func TestStrictConvertWritesNoExtensionNotation(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	xmi := filepath.Join("..", "..", "tests", "migrate", "testdata", "xmi", "plant_states.xmi")
	out := run(t, binary, xmi, "-strict", "-migrate", "sysml", "-from", "xmi")
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, kw := range []string{"defer ", "choice ", "junction ", "history ", "deep history "} {
			if strings.HasPrefix(trimmed, kw) {
				t.Fatalf("strict conversion wrote an extension statement %q:\n%s", trimmed, out)
			}
		}
	}
}

// TestConvertFMUOverTheArchive: -o naming the FMU being imported refuses, and
// the archive survives.
func TestConvertFMUOverTheArchive(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	fmu := filepath.Join(dir, "model.fmu")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entry, err := zw.Create("modelDescription.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(`<fmiModelDescription fmiVersion="2.0" modelName="M" guid="{m}"><ModelVariables/></fmiModelDescription>`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fmu, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(binary, fmu, "-convert", "sysml", "-o", fmu).CombinedOutput()
	if err == nil {
		t.Fatalf("expected a non-zero exit, got:\n%s", out)
	}
	if !strings.Contains(string(out), "names the FMU being imported") {
		t.Fatalf("output =\n%s\nwant the import's same-file refusal", out)
	}
	if got, err := os.ReadFile(fmu); err != nil || !bytes.Equal(got, buf.Bytes()) {
		t.Fatalf("the FMU archive was modified (err %v)", err)
	}
}

// TestConvertFMUCarriesNoNoticeOfItsOwn: importing an FMU is stable, so only a
// graph form asked of it brings the RDF mapping's notice.
func TestConvertFMUCarriesNoNoticeOfItsOwn(t *testing.T) {
	binary := buildCLI(t)
	fmu := filepath.Join(t.TempDir(), "model.fmu")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entry, err := zw.Create("modelDescription.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(`<fmiModelDescription fmiVersion="2.0" modelName="M" guid="{m}"><ModelVariables/></fmiModelDescription>`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fmu, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	notation := runCommand(t, exec.Command(binary, fmu, "-convert", "sysml"))
	if notation.status != 0 || !strings.Contains(notation.stdout, "calc def M") {
		t.Fatalf("importing the FMU failed: %s%s", notation.stdout, notation.stderr)
	}
	if strings.Contains(notation.stderr, "note:") || strings.Contains(notation.stderr, "experimental") {
		t.Errorf("a stable import wrote a notice:\n%s", notation.stderr)
	}
	for _, form := range []string{"ttl", "api-json"} {
		graph := runCommand(t, exec.Command(binary, fmu, "-convert", form))
		if graph.status != 0 {
			t.Fatalf("converting the FMU to %s failed: %s%s", form, graph.stdout, graph.stderr)
		}
		if strings.Count(graph.stderr, "note: ") != 1 || !strings.Contains(graph.stderr, "note: "+convert.ExperimentalNotice) {
			t.Errorf("%s: stderr = %q, want the RDF notice alone", form, graph.stderr)
		}
	}
}

// An FMU is converted through the notation, so its interchange form carries uuid ids.
func TestConvertFMUInterchangeIDsAreUUIDs(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	fmu := filepath.Join(dir, "model.fmu")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entry, err := zw.Create("modelDescription.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(`<fmiModelDescription fmiVersion="2.0" modelName="M" guid="{m}"><ModelVariables/></fmiModelDescription>`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fmu, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, "model.json")
	if out, err := exec.Command(binary, fmu, "-convert", "api-json", "-interchange", "-o", outPath).CombinedOutput(); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	written, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	ids := regexp.MustCompile(`"@id": "([^"]*)"`).FindAllSubmatch(written, -1)
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	if len(ids) == 0 {
		t.Fatalf("no element:\n%s", written)
	}
	for _, id := range ids {
		if !uuid.Match(id[1]) {
			t.Fatalf("@id %q is no uuid", id[1])
		}
	}
}
