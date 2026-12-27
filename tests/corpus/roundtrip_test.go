package corpus

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/corpussubset"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

var updateCorpusRoundTrip = flag.Bool("update-corpus-roundtrip", false,
	"rewrite testdata/corpus_roundtrip_expected.txt from the current results")

var updateAPIJSONReadBack = flag.Bool("update-api-json-readback", false,
	"regenerate testdata/api_json_readback_expected.txt from the current behaviour")

var updateAPIJSONRoundTrip = flag.Bool("update-api-json-roundtrip", false,
	"rewrite testdata/api_json_roundtrip_expected.txt from the current results")

const (
	corpusRoundTripExamples  = "../../examples"
	corpusRoundTripExpected  = "testdata/corpus_roundtrip_expected.txt"
	apiJSONRoundTripExpected = "testdata/api_json_roundtrip_expected.txt"
	apiJSONReadBackExpected  = "testdata/api_json_readback_expected.txt"

	// Byte-identical to the committed file's header, so regenerating without a
	// movement rewrites it unchanged.
	corpusRoundTripHeader = "# Round-trip verdict for every model under examples/, as \"<verdict>\\t<path>\":\n" +
		"# notation -> Turtle (hop 1) -> notation -> Turtle (hop 2), then the two\n" +
		"# Turtle graphs compared as triple sets. Verdicts: stable (hop 2 is\n" +
		"# byte-identical), whitespace-only (bytes differ, triple sets equal once the\n" +
		"# whitespace inside sysx:sourceText literals is normalised and every element\n" +
		"# states the same sysx:Note texts), graph-diff, unwritable (Turtle -> notation refused), unparseable (the written notation\n" +
		"# no longer converts) and refused:<class> (notation -> Turtle refused). This\n" +
		"# is a per-file ratchet, not a claim that any verdict is right; see\n" +
		"# docs/project/rdf-corpus-roundtrip.md. Regenerate with:\n" +
		"#   go test ./tests/corpus -run TestExamplesSweep -update-corpus-roundtrip\n"

	apiJSONRoundTripHeader = "# Round-trip verdict for every model under examples/, as \"<verdict>\\t<path>\":\n" +
		"# notation -> the API's JSON element form (hop 1) -> notation -> the JSON\n" +
		"# element form (hop 2), then the two graphs compared as triple sets.\n" +
		"# Verdicts: stable (hop 2 is byte-identical), whitespace-only (bytes\n" +
		"# differ, triple sets equal once the whitespace inside sysx:sourceText\n" +
		"# literals is normalised and every element states the same sysx:Note\n" +
		"# texts), graph-diff, unwritable (the JSON form -> notation refused), unparseable (the written notation no longer\n" +
		"# converts) and refused:<class> (notation -> the JSON form refused).\n" +
		"# This is a per-file ratchet, not a claim that any verdict is right;\n" +
		"# see docs/project/rdf-corpus-roundtrip.md. Regenerate with:\n" +
		"#   go test ./tests/corpus -run TestExamplesSweep -update-api-json-roundtrip\n"
)

// Byte-identical to the committed file's header, as the round-trip headers are.
const apiJSONReadBackHeader = "# Read-back verdict for every model under examples/, as \"<verdict>\t<path>\":\n" +
	"# notation -> the API's JSON in the interchange form, which holds no sysx: key\n" +
	"# (hop 1) -> notation -> the interchange form (hop 2). The reader has only what\n" +
	"# the normative schema states, as it has for JSON another tool wrote.\n" +
	"# Verdicts: stable (hop 2 is byte-identical), graph-diff (the model read back\n" +
	"# states something else), unwritable (the reader refused hop 1), unparseable\n" +
	"# (the notation it wrote no longer converts) and refused:<class> (notation ->\n" +
	"# the interchange form refused).\n" +
	"# This is a per-file ratchet, not a claim that any verdict is right;\n" +
	"# see docs/project/rdf-corpus-roundtrip.md. Regenerate with:\n" +
	"#   go test ./tests/corpus -run TestExamplesSweep -update-api-json-readback\n"

// roundTripGate is one per-file ratchet over the corpus: an expectation file and its comparison,
// differing only in the hop format; TestExamplesSweep measures both on one load of each model.
type roundTripGate struct {
	name       string // the gate's name in the summary line CI greps
	updateFlag string // the flag regeneration messages name
	update     *bool
	expected   string
	header     string
}

var corpusRoundTripGate = roundTripGate{
	name:       "corpus round trip",
	updateFlag: "-update-corpus-roundtrip",
	update:     updateCorpusRoundTrip,
	expected:   corpusRoundTripExpected,
	header:     corpusRoundTripHeader,
}

var apiJSONRoundTripGate = roundTripGate{
	name:       "api-json corpus round trip",
	updateFlag: "-update-api-json-roundtrip",
	update:     updateAPIJSONRoundTrip,
	expected:   apiJSONRoundTripExpected,
	header:     apiJSONRoundTripHeader,
}

var apiJSONReadBackGate = roundTripGate{
	name:       "api-json interchange read-back",
	updateFlag: "-update-api-json-readback",
	update:     updateAPIJSONReadBack,
	expected:   apiJSONReadBackExpected,
	header:     apiJSONReadBackHeader,
}

// corpusRoundTripRoot is one downloaded corpus under examples/. The committed
// models are everything under examples/ outside these roots.
type corpusRoundTripRoot struct {
	name       string // slash-separated path relative to examples/
	requireEnv string
	fetch      string
}

const corpusRoundTripCommitted = "committed"

var corpusRoundTripRoots = []corpusRoundTripRoot{
	{
		name:       "sysml-v2-training",
		requireEnv: "OPENSYSML_REQUIRE_TRAINING_CORPUS",
		fetch:      "./scripts/download-training-examples.sh",
	},
	{
		name:       "pilot-corpora/kerml-examples",
		requireEnv: "OPENSYSML_REQUIRE_PILOT_CORPORA",
		fetch:      "./scripts/download-pilot-corpora.sh",
	},
	{
		name:       "pilot-corpora/sysml-examples",
		requireEnv: "OPENSYSML_REQUIRE_PILOT_CORPORA",
		fetch:      "./scripts/download-pilot-corpora.sh",
	},
	{
		name:       "pilot-corpora/sysml-validation",
		requireEnv: "OPENSYSML_REQUIRE_PILOT_CORPORA",
		fetch:      "./scripts/download-pilot-corpora.sh",
	},
	{
		name:       "spec-examples/kerml",
		requireEnv: "OPENSYSML_REQUIRE_SPEC_EXAMPLES",
		fetch:      "./scripts/download-spec-examples.sh",
	},
	{
		name:       "spec-examples/sysml",
		requireEnv: "OPENSYSML_REQUIRE_SPEC_EXAMPLES",
		fetch:      "./scripts/download-spec-examples.sh",
	},
}

// absent mirrors corpusGate.skip for one ratchet root: fail when the require-env is set,
// announce on stderr otherwise. The sweep's other properties still run over what is present.
func (r corpusRoundTripRoot) absent(t *testing.T, reason string) {
	t.Helper()
	hint := fmt.Sprintf("examples/%s not downloaded (run %s)", r.name, r.fetch)
	if testgate.Required(r.requireEnv) {
		t.Fatalf("%s=%s but %s: %s", r.requireEnv, testgate.Value(r.requireEnv), reason, hint)
	}
	name, _, _ := strings.Cut(t.Name(), "/")
	fmt.Fprint(os.Stderr, r.absentBanner(name, reason, hint))
}

func (r corpusRoundTripRoot) absentBanner(gate, reason, hint string) string {
	return fmt.Sprintf("\n!!! GATE NOT RUN: %s over examples/%s SKIPPED - %s.\n"+
		"!!! The corpus is absent, so this run proves nothing about it; %s\n"+
		"!!! Fetch it with %s and re-run\n"+
		"!!!   go test -count=1 ./tests/corpus -run '^%s$'\n"+
		"!!! CI sets %s=1, where an absent corpus fails instead of skipping.\n\n",
		gate, r.name, reason, hint, r.fetch, gate, r.requireEnv)
}

// The banner names the gate that is not run and the command that runs it, whichever gate asked.
func TestAbsentRootBannerNamesTheGate(t *testing.T) {
	root := corpusRoundTripRoots[0]
	banner := root.absentBanner("TestConstructCover", "it is missing", "download it")
	for _, want := range []string{
		"GATE NOT RUN: TestConstructCover over examples/" + root.name,
		"-run '^TestConstructCover$'", root.fetch, root.requireEnv + "=1",
	} {
		if !strings.Contains(banner, want) {
			t.Errorf("banner %q lacks %q", banner, want)
		}
	}
	if strings.Contains(banner, "TestExamplesSweep") {
		t.Errorf("banner %q names another gate", banner)
	}
}

// corpusRoundTripRootOf names the root a path relative to examples/ belongs to.
func corpusRoundTripRootOf(rel string) string {
	for _, root := range corpusRoundTripRoots {
		if strings.HasPrefix(rel, root.name+"/") {
			return root.name
		}
	}
	return corpusRoundTripCommitted
}

// corpusRoundTripFiles returns every model of the part under examples/ as sorted slash-separated relative
// paths, the file count per root, and whether every root is present so the ratchets can be checked.
func corpusRoundTripFiles(t *testing.T, part sweepPart) (files []string, totals map[string]int, ratchet bool) {
	t.Helper()

	missing := map[string]bool{}
	for _, root := range corpusRoundTripRoots {
		if !part.corpora {
			break
		}
		dir := filepath.Join(corpusRoundTripExamples, filepath.FromSlash(root.name))
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			root.absent(t, dir+" is missing")
			missing[root.name] = true
		}
	}

	err := filepath.WalkDir(corpusRoundTripExamples, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		switch source.KindOf(path) {
		case source.KindSysML, source.KindKerML:
		default:
			return nil
		}
		rel, err := filepath.Rel(corpusRoundTripExamples, path)
		if err != nil {
			return err
		}
		if part.holds(filepath.ToSlash(rel)) {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan %s: %v", corpusRoundTripExamples, err)
	}
	sort.Strings(files)

	totals = make(map[string]int, len(corpusRoundTripRoots)+1)
	for _, rel := range files {
		totals[corpusRoundTripRootOf(rel)]++
	}
	if part.committed && totals[corpusRoundTripCommitted] == 0 {
		t.Fatalf("%s holds no committed model files", corpusRoundTripExamples)
	}
	// An empty directory is a broken download or a bad cache restore, not a corpus.
	for _, root := range corpusRoundTripRoots {
		if part.corpora && !missing[root.name] && totals[root.name] == 0 {
			root.absent(t, "examples/"+root.name+" holds no model files")
			missing[root.name] = true
		}
	}
	return files, totals, len(missing) == 0
}

// corpusRoundTripVerdict classifies one model's notation -> Turtle -> notation -> Turtle trip from
// its hop 1 (the Turtle written, or the refusal). An error means the harness failed, never a verdict.
func corpusRoundTripVerdict(rel string, hop1 []byte, hop1Err error) (string, error) {
	if hop1Err != nil {
		return "refused:" + refusalClass(rel, hop1Err), nil
	}
	back, err := convert.Convert(rel+".ttl", hop1, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		return "unwritable", nil
	}
	hop2, err := convert.Convert(rel, back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		return "unparseable", nil
	}
	if bytes.Equal(hop1, hop2) {
		return "stable", nil
	}
	first, err := rdf.ParseTurtle(hop1)
	if err != nil {
		return "", fmt.Errorf("hop 1 Turtle does not parse: %w", err)
	}
	second, err := rdf.ParseTurtle(hop2)
	if err != nil {
		return "", fmt.Errorf("hop 2 Turtle does not parse: %w", err)
	}
	if sameTriples(first, second) && sameNotes(first, second) {
		return "whitespace-only", nil
	}
	return "graph-diff", nil
}

// apiJSONRoundTripVerdict classifies notation -> api-json -> notation -> api-json from its hop 1;
// the hops parse back to graphs so whitespace-only compares what the JSON states, not key order.
func apiJSONRoundTripVerdict(rel string, hop1 []byte, hop1Err error) (string, error) {
	if hop1Err != nil {
		return "refused:" + refusalClass(rel, hop1Err), nil
	}
	back, err := convert.Convert(rel+".json", hop1, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		return "unwritable", nil
	}
	hop2, err := convert.Convert(rel, back, convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		return "unparseable", nil
	}
	if bytes.Equal(hop1, hop2) {
		return "stable", nil
	}
	first, err := export.ReadAPIJSON(hop1)
	if err != nil {
		return "", fmt.Errorf("hop 1 api-json does not parse: %w", err)
	}
	second, err := export.ReadAPIJSON(hop2)
	if err != nil {
		return "", fmt.Errorf("hop 2 api-json does not parse: %w", err)
	}
	if sameTriples(first, second) && sameNotes(first, second) {
		return "whitespace-only", nil
	}
	return "graph-diff", nil
}

// apiJSONReadBackVerdict classifies notation -> interchange api-json -> notation -> interchange
// api-json from its hop 1, read as the service reads a graph a client sends (convert.ModelNotation).
func apiJSONReadBackVerdict(rel string, hop1 []byte, hop1Err error) (string, error) {
	if hop1Err != nil {
		return "refused:" + refusalClass(rel, hop1Err), nil
	}
	back, language, err := convert.ModelNotation(rel+".json", hop1, convert.FormatAPIJSON, nil)
	if err != nil {
		return "unwritable", nil
	}
	hop2, err := convert.ConvertWith("readback."+language, back, convert.FormatSysML, convert.FormatAPIJSON,
		convert.Options{Interchange: true})
	if err != nil {
		return "unparseable", nil
	}
	if bytes.Equal(hop1, hop2) {
		return "stable", nil
	}
	return "graph-diff", nil
}

// sameNotes reports whether every element states the same notes, by text and
// in order, in both graphs: a note lost or moved to another element on the
// second hop is a difference, though the notes are layout for sameTriples.
func sameNotes(a, b *rdf.Graph) bool {
	notes := func(g *rdf.Graph) map[string][]string {
		out := map[string][]string{}
		for _, triple := range g.Triples() {
			if triple.Predicate.Value != rdf.OpenSysML+"note" {
				continue
			}
			text, _ := g.Lexical(triple.Object, rdf.OpenSysML+"noteText")
			out[triple.Subject.Value] = append(out[triple.Subject.Value], text)
		}
		return out
	}
	first, second := notes(a), notes(b)
	if len(first) != len(second) {
		return false
	}
	for owner, texts := range first {
		if !slices.Equal(texts, second[owner]) {
			return false
		}
	}
	return true
}

// sameTriples compares two graphs as sets, ignoring triple order, the
// whitespace inside sysx:sourceText literals and the notes, which are layout too.
func sameTriples(a, b *rdf.Graph) bool {
	set := func(g *rdf.Graph) map[rdf.Triple]bool {
		sourceText := rdf.OpenSysMLTerm("sourceText")
		out := make(map[rdf.Triple]bool, len(g.Triples()))
		for _, triple := range g.Triples() {
			// Where a declaration is written is layout, as its text's whitespace is.
			if export.IsSourceRangeProperty(triple.Predicate.Value) || export.IsNoteProperty(triple.Predicate.Value) ||
				g.Type(triple.Subject) == rdf.OpenSysML+"Note" {
				continue
			}
			if triple.Predicate == sourceText && triple.Object.IsLiteral() {
				triple.Object.Value = strings.Join(strings.Fields(triple.Object.Value), " ")
			}
			out[triple] = true
		}
		return out
	}
	first, second := set(a), set(b)
	if len(first) != len(second) {
		return false
	}
	for triple := range first {
		if !second[triple] {
			return false
		}
	}
	return true
}

// refusalLocation matches the " at <file>:<line>:<column>" tail of a What.
var refusalLocation = regexp.MustCompile(`^(.*?) at .*:\d+:\d+$`)

// refusalIdentifier matches the element a What names ("of Pkg::x", an IRI).
var refusalIdentifier = regexp.MustCompile(` (of|on) .*$|<[^>]*>`)

var refusalSlug = regexp.MustCompile(`[^a-z0-9]+`)

// refusalClass reduces a refusal to a stable class: the construct kind without
// location or identifiers, "syntax" for a parse failure, "error" otherwise.
func refusalClass(name string, err error) string {
	var unsupported *export.UnsupportedError
	var syntax *convert.SyntaxError
	switch {
	case errors.As(err, &unsupported):
		what := unsupported.What
		if i := strings.Index(what, " at "+name+":"); i >= 0 {
			what = what[:i]
		} else if m := refusalLocation.FindStringSubmatch(what); m != nil {
			what = m[1]
		}
		what = refusalIdentifier.ReplaceAllString(what, "")
		what = strings.TrimPrefix(strings.TrimSpace(what), "the ")
		return strings.Trim(refusalSlug.ReplaceAllString(strings.ToLower(what), "-"), "-")
	case errors.As(err, &syntax):
		return "syntax"
	default:
		return "error"
	}
}

// summary is the per-verdict count line CI greps for.
func (g roundTripGate) summary(files []string, got map[string]string) string {
	counts := make(map[string]int)
	for _, rel := range files {
		verdict := got[rel]
		if strings.HasPrefix(verdict, "refused:") {
			verdict = "refused"
		}
		counts[verdict]++
	}
	var parts []string
	for _, verdict := range []string{"stable", "whitespace-only", "graph-diff", "unwritable", "unparseable", "refused"} {
		parts = append(parts, fmt.Sprintf("%d %s", counts[verdict], verdict))
	}
	return fmt.Sprintf("%s: %d files: %s", g.name, len(files), strings.Join(parts, ", "))
}

func (g roundTripGate) readExpected(t *testing.T) (map[string]int, map[string]string) {
	t.Helper()

	content, err := os.ReadFile(g.expected)
	if err != nil {
		t.Fatalf("read %s: %v", g.expected, err)
	}

	// A root's size is the number of records under it: every file has a record,
	// so no header line restates a count two branches adding files would both move.
	totals := make(map[string]int)
	want := make(map[string]string)
	for i, line := range strings.Split(string(content), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		verdict, path, found := strings.Cut(line, "\t")
		if !found || verdict == "" || path == "" {
			t.Fatalf("%s:%d: want \"<verdict>\\t<path>\", got %q", g.expected, i+1, line)
		}
		if _, dup := want[path]; dup {
			t.Fatalf("%s:%d: %s is recorded twice", g.expected, i+1, path)
		}
		want[path] = verdict
		totals[corpusRoundTripRootOf(path)]++
	}
	return totals, want
}

// writeExpected records the part's verdicts and keeps the other part's records as they are.
func (g roundTripGate) writeExpected(t *testing.T, part sweepPart, files []string, got map[string]string) {
	t.Helper()

	_, records := g.readExpected(t)
	for path := range records {
		if part.holds(path) {
			delete(records, path)
		}
	}
	for _, rel := range files {
		records[rel] = got[rel]
	}
	var b strings.Builder
	b.WriteString(g.header)
	for _, rel := range sortedStringKeys(records) {
		fmt.Fprintf(&b, "%s\t%s\n", records[rel], rel)
	}
	if err := os.WriteFile(g.expected, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("write %s: %v", g.expected, err)
	}
}

// check takes the sweep's verdict of every visited file (files, the subset of the part's corpus) and
// either regenerates the part's records or fails on any movement from them.
func (g roundTripGate) check(t *testing.T, subset corpussubset.Subset, part sweepPart, corpus, files []string, totals map[string]int, got map[string]string) {
	t.Helper()
	t.Log(g.summary(files, got))

	if *g.update {
		if err := subset.Recording(g.updateFlag); err != nil {
			t.Fatal(err)
		}
		g.writeExpected(t, part, files, got)
		t.Logf("wrote %s: %d file(s)", g.expected, len(files))
		return
	}

	wantTotals, want := g.readExpected(t)
	for _, root := range append([]string{corpusRoundTripCommitted}, rootNames()...) {
		if part.holdsRoot(root) && wantTotals[root] != totals[root] {
			t.Errorf("%s holds %d model file(s), expectations were recorded against %d; "+
				"re-download the pinned corpus or regenerate with %s",
				root, totals[root], wantTotals[root], g.updateFlag)
		}
	}

	unchecked, recorded := 0, 0
	exists := make(map[string]bool, len(corpus))
	for _, path := range corpus {
		exists[path] = true
	}
	for _, path := range sortedStringKeys(want) {
		if !part.holds(path) {
			continue
		}
		recorded++
		switch verdict, ok := got[path]; {
		case !exists[path]:
			t.Errorf("%s: recorded %s but the file is gone; regenerate with %s",
				path, want[path], g.updateFlag)
		case !ok:
			unchecked++
		case verdict != want[path]:
			t.Errorf("%s: %s, expected %s; adjudicate the change, then regenerate with %s",
				path, verdict, want[path], g.updateFlag)
		}
	}
	announceUnchecked(t, g.name, subset, unchecked, recorded, "files")
	for _, path := range files {
		if _, ok := want[path]; !ok {
			t.Errorf("%s: %s but the file is not recorded; regenerate with %s",
				path, got[path], g.updateFlag)
		}
	}
}

// Refusal classes must carry no location or identifier, however spelt.
func TestRefusalClass(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"a/b.sysml", &export.UnsupportedError{What: "the `feature` declaration at a/b.sysml:69:9"}, "feature-declaration"},
		{"b.sysml", &export.UnsupportedError{What: "the duplicate declaration of \"transitionLink\" at b.sysml:21:5"}, "duplicate-declaration"},
		{"c.sysml", &export.UnsupportedError{What: "the succession at Some Dir/at home/c.sysml:12:3"}, "succession"},
		{"d.sysml", &export.UnsupportedError{What: "the expression <urn:x:e>"}, "expression"},
		{"e.sysml", &export.UnsupportedError{What: "the owning membership of Pkg::Part"}, "owning-membership"},
		{"e.sysml", &export.UnsupportedError{What: "the ElementId annotation on Pkg::Part"}, "elementid-annotation"},
		{"e.sysml", &export.UnsupportedError{What: "usage kind \"part\" at e.sysml:1:1"}, "usage-kind-part"},
		{"e.sysml", &export.UnsupportedError{What: "an empty document"}, "an-empty-document"},
		{"f.sysml", &convert.SyntaxError{Name: "f.sysml", Messages: []string{"f.sysml:1:1: unexpected token"}}, "syntax"},
		{"g.sysml", errors.New("boom"), "error"},
	}
	for _, c := range cases {
		if got := refusalClass(c.name, c.err); got != c.want {
			t.Errorf("refusalClass(%q, %v) = %q, want %q", c.name, c.err, got, c.want)
		}
	}
}

// Only sysx:sourceText whitespace and triple order are ignored.
func TestSameNotes(t *testing.T) {
	parse := func(turtle string) *rdf.Graph {
		g, err := rdf.ParseTurtle([]byte(turtle))
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	const prefixes = "@prefix sysx: <" + rdf.OpenSysML + "> .\n"
	const notes = "<urn:a> sysx:note <urn:n0>, <urn:n1> .\n<urn:n0> sysx:noteText \"// one\" .\n<urn:n1> sysx:noteText \"// two\" .\n"
	a := parse(prefixes + notes)
	if !sameTriples(a, parse(prefixes+"<urn:a> sysx:note <urn:n0> .\n<urn:n0> sysx:noteText \"// one\" .\n")) {
		t.Error("the notes are layout to sameTriples")
	}
	if !sameNotes(a, parse(prefixes+notes)) {
		t.Error("the same notes must compare equal")
	}
	if sameNotes(a, parse(prefixes+"<urn:a> sysx:note <urn:n0> .\n<urn:n0> sysx:noteText \"// one\" .\n")) {
		t.Error("a lost note must distinguish graphs")
	}
	if sameNotes(a, parse(prefixes+"<urn:a> sysx:note <urn:n1>, <urn:n0> .\n<urn:n0> sysx:noteText \"// one\" .\n<urn:n1> sysx:noteText \"// two\" .\n")) {
		t.Error("notes in another order must distinguish graphs")
	}
	if sameNotes(a, parse(prefixes+"<urn:b> sysx:note <urn:n0>, <urn:n1> .\n<urn:n0> sysx:noteText \"// one\" .\n<urn:n1> sysx:noteText \"// two\" .\n")) {
		t.Error("notes of another element must distinguish graphs")
	}
}

func TestSameTriples(t *testing.T) {
	parse := func(turtle string) *rdf.Graph {
		g, err := rdf.ParseTurtle([]byte(turtle))
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	const prefixes = "@prefix sysx: <" + rdf.OpenSysML + "> .\n@prefix sysml: <" + rdf.SysML + "> .\n"
	a := parse(prefixes + "<urn:a> sysx:sourceText \"part  x :\\n  P;\" ; sysml:declaredName \"x\" .\n")
	if !sameTriples(a, parse(prefixes+"<urn:a> sysml:declaredName \"x\" ; sysx:sourceText \"part x : P;\" .\n")) {
		t.Error("sourceText whitespace and triple order must not distinguish graphs")
	}
	if sameTriples(a, parse(prefixes+"<urn:a> sysx:sourceText \"part  x :\\n  P;\" ; sysml:declaredName \"x \" .\n")) {
		t.Error("whitespace in a literal other than sysx:sourceText must distinguish graphs")
	}
	if sameTriples(a, parse(prefixes+"<urn:a> sysx:sourceText \"part x : P;\" .\n")) {
		t.Error("a missing triple must distinguish graphs")
	}
}

func rootNames() []string {
	names := make([]string, 0, len(corpusRoundTripRoots))
	for _, root := range corpusRoundTripRoots {
		names = append(names, root.name)
	}
	return names
}

func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
