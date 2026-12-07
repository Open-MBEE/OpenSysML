package convert

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// readChecked converts an included export to `to` under the check and returns its reports and error.
func readChecked(t *testing.T, exported []byte, from, to Format, in InclusionInput) ([]InclusionReport, error) {
	t.Helper()
	var reports []InclusionReport
	in.Report = func(report InclusionReport) { reports = append(reports, report) }
	opts := Options{Tool: "sysml", ToolVersion: "1.2.3", Inclusion: &in}
	name := map[Format]string{FormatTurtle: "m.ttl", FormatAPIJSON: "m.json"}[from]
	_, err := ConvertWith(name, exported, from, to, opts)
	return reports, err
}

// withoutElement is a Turtle export with every statement of one element taken out.
func withoutElement(t *testing.T, exported []byte, iri string) []byte {
	t.Helper()
	graph, err := rdf.ParseTurtle(exported)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		if triple.Subject.Value == iri {
			found = true
			return false
		}
		return true
	})
	if !found {
		t.Fatalf("the export states nothing of <%s>", iri)
	}
	return rdf.WriteTurtle(graph)
}

var checkedFormats = []Format{FormatTurtle, FormatAPIJSON}

// An input whose record vouches for it is read without a report, to every form.
func TestInclusionCheckAcceptsACurrentRecord(t *testing.T) {
	for _, from := range checkedFormats {
		for _, to := range []Format{FormatSysML, FormatTurtle, FormatAPIJSON} {
			t.Run(from.String()+" to "+to.String(), func(t *testing.T) {
				exported, record := includedWithRecord(t, recordedModel, from, Options{})
				for _, refuse := range []bool{false, true} {
					reports, err := readChecked(t, exported, from, to, InclusionInput{Record: record, Refuse: refuse})
					if err != nil || len(reports) != 0 {
						t.Errorf("refuse %v: reports %v, error %v; want neither", refuse, reports, err)
					}
				}
			})
		}
	}
}

// An input without a record is analyzed again: the model implies what the input includes, in either id form.
func TestInclusionCheckRecomputesWithoutARecord(t *testing.T) {
	for _, from := range checkedFormats {
		for _, form := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			if from == FormatAPIJSON && form == export.IDUUID {
				// The element form in uuid ids does not read back as notation, with or without inclusion.
				continue
			}
			for _, to := range []Format{FormatSysML, FormatTurtle} {
				exported, _ := includedWithRecord(t, recordedModel, from, Options{ID: form})
				reports, err := readChecked(t, exported, from, to, InclusionInput{})
				if err != nil {
					t.Fatal(err)
				}
				if len(reports) != 1 {
					t.Fatalf("%s to %s: %d reports, want one", from, to, len(reports))
				}
				report := reports[0]
				if !errors.Is(report.Unverified, export.ErrNoInclusionRecord) || report.Unrecomputed != nil || !report.Differences.Empty() {
					t.Errorf("%s to %s, id form %d: report %+v, want no record and no differences", from, to, form, report)
				}
			}
		}
	}
}

// The option refuses an input with no record, or one that does not read, and names the input.
func TestInclusionCheckRefusesAnUnverifiedInput(t *testing.T) {
	for _, from := range checkedFormats {
		exported, _ := includedWithRecord(t, recordedModel, from, Options{})
		for name, record := range map[string][]byte{"none": nil, "unreadable": []byte("not a record"), "empty": {}} {
			reports, err := readChecked(t, exported, from, FormatTurtle, InclusionInput{Record: record, Refuse: true})
			var refused *UnverifiedInclusionError
			if !errors.As(err, &refused) || len(reports) != 0 {
				t.Fatalf("%s, record %s: reports %v, error %v; want a refusal alone", from, name, reports, err)
			}
			if !strings.HasPrefix(refused.Error(), "m.") {
				t.Errorf("the refusal does not name the input: %v", refused)
			}
			if (record == nil) != errors.Is(err, export.ErrNoInclusionRecord) {
				t.Errorf("%s, record %s: refused for %v", from, name, refused.Reason)
			}
		}
	}
}

// A record written for another export, library, specification release or tool version is stale.
func TestInclusionCheckFindsAStaleRecord(t *testing.T) {
	exported, record := includedWithRecord(t, recordedModel, FormatTurtle, Options{})
	other, _ := includedWithRecord(t, strings.Replace(recordedModel, "part wheel;", "part wheel; part axle;", 1), FormatTurtle, Options{})
	parsed := parsedRecord(t, record)
	restated := func(change func(*export.InclusionRecord)) []byte {
		changed := *parsed
		changed.Relationships = append([]export.InclusionEntry(nil), parsed.Relationships...)
		change(&changed)
		return changed.Turtle()
	}
	jsonExport, jsonRecord := includedWithRecord(t, recordedModel, FormatAPIJSON, Options{})
	for _, tc := range []struct {
		name     string
		exported []byte
		from     Format
		record   []byte
		what     string
	}{
		{"another model", other, FormatTurtle, record, "the digest of the written model"},
		{"another relationship set", exported, FormatTurtle, restated(func(r *export.InclusionRecord) { r.RelationshipsDigest = r.ModelDigest }), "the digest of the implied relationships"},
		{"another member set", exported, FormatTurtle, restated(func(r *export.InclusionRecord) { r.Relationships = r.Relationships[1:] }), "the set of implied relationships"},
		{"another library", exported, FormatTurtle, restated(func(r *export.InclusionRecord) { r.LibraryVersion = "sha256:0" }), "the standard library"},
		{"another pilot release", exported, FormatTurtle, restated(func(r *export.InclusionRecord) { r.SpecificationTag = "2001-01" }), "the pilot release of the specifications"},
		{"another specification version", exported, FormatTurtle, bytes.ReplaceAll(bytes.ReplaceAll(record, []byte("1.1 Beta 2"), []byte("1.0")), []byte("1.1%20Beta%202"), []byte("1.0")), "the version of KerML"},
		{"another tool version", exported, FormatTurtle, restated(func(r *export.InclusionRecord) { r.ToolVersion = "1.2.2" }), "the tool"},
		{"another form", jsonExport, FormatAPIJSON, record, "the form of the export"},
		{"the record of the other form's export", exported, FormatTurtle, jsonRecord, "the form of the export"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reports, err := readChecked(t, tc.exported, tc.from, FormatTurtle, InclusionInput{Record: tc.record})
			if err != nil || len(reports) != 1 {
				t.Fatalf("reports %v, error %v; want one report", reports, err)
			}
			var mismatch *export.InclusionMismatchError
			if !errors.As(reports[0].Unverified, &mismatch) || !strings.HasPrefix(mismatch.What, tc.what) {
				t.Fatalf("unverified for %v, want a mismatch of %s", reports[0].Unverified, tc.what)
			}
			// The export is what the model implies, whatever its record says.
			if reports[0].Unrecomputed != nil || !reports[0].Differences.Empty() {
				t.Errorf("differences %+v, failure %v; want none", reports[0].Differences, reports[0].Unrecomputed)
			}
			_, err = readChecked(t, tc.exported, tc.from, FormatTurtle, InclusionInput{Record: tc.record, Refuse: true})
			var refused *UnverifiedInclusionError
			if !errors.As(err, &refused) || !errors.As(err, &mismatch) {
				t.Errorf("refusing reports %v, want the mismatch refused", err)
			}
		})
	}
}

// An input changed after it was written is reported element by element, and converted as it states.
func TestInclusionCheckReportsWhatDiffers(t *testing.T) {
	exported, record := includedWithRecord(t, recordedModel, FormatTurtle, Options{})
	members := parsedRecord(t, record).Relationships
	dropped, restated := members[0].Element, members[len(members)-1].Element
	changed := withoutElement(t, exported, dropped)
	graph, err := rdf.ParseTurtle(changed)
	if err != nil {
		t.Fatal(err)
	}
	const added = "urn:sysmlv2:element:P__Vehicle_impliedaddition"
	for _, triple := range graph.Triples() {
		if triple.Subject.Value == restated {
			graph.Add(rdf.IRI(added), triple.Predicate, triple.Object)
		}
	}
	graph.Add(rdf.IRI(restated), rdf.IRI(rdf.SysML+"declaredName"), rdf.String("renamed"))
	changed = rdf.WriteTurtle(graph)

	var reports []InclusionReport
	in := &InclusionInput{Record: record, Report: func(report InclusionReport) { reports = append(reports, report) }}
	out, err := ConvertWith("m.ttl", changed, FormatTurtle, FormatTurtle, Options{Inclusion: in})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, changed) {
		t.Error("the output is not the input as it states its implied relationships")
	}
	if len(reports) != 1 || reports[0].Unrecomputed != nil {
		t.Fatalf("reports %+v, want one that compared", reports)
	}
	got := reports[0].Differences
	want := export.InclusionDifferences{Missing: []string{dropped}, Unrequired: []string{added}, Changed: []string{restated}}
	for _, list := range []struct {
		name      string
		got, want []string
	}{{"missing", got.Missing, want.Missing}, {"unrequired", got.Unrequired, want.Unrequired}, {"changed", got.Changed, want.Changed}} {
		if strings.Join(list.got, " ") != strings.Join(list.want, " ") {
			t.Errorf("%s: %v, want %v", list.name, list.got, list.want)
		}
	}
	if lines := got.Lines(); len(lines) != 3 || got.Count() != 3 {
		t.Errorf("lines %q for %d differences, want three", lines, got.Count())
	}
}

// A model the notation cannot be written from is reported as not compared, and still converts.
func TestInclusionCheckReportsAModelItCannotAnalyzeAgain(t *testing.T) {
	exported, _ := includedWithRecord(t, recordedModel, FormatTurtle, Options{})
	graph, err := rdf.ParseTurtle(exported)
	if err != nil {
		t.Fatal(err)
	}
	graph.Add(rdf.IRI("urn:sysmlv2:element:P__Vehicle"), rdf.IRI(rdf.RDFType), rdf.IRI(rdf.SysML+"NoSuchMetaclass"))
	broken := rdf.WriteTurtle(graph)
	if _, err := ConvertWith("m.ttl", broken, FormatTurtle, FormatSysML, Options{}); err == nil {
		t.Fatal("the fixture converts to the notation, so it shows nothing")
	}
	reports, err := readChecked(t, broken, FormatTurtle, FormatTurtle, InclusionInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || reports[0].Unrecomputed == nil || !reports[0].Differences.Empty() {
		t.Fatalf("reports %+v, want one that could not compare", reports)
	}
}

// Inputs that include no implied relationship, and callers that ask for no check, convert as before.
func TestInclusionCheckLeavesOtherInputsAlone(t *testing.T) {
	for _, from := range checkedFormats {
		plain, err := ConvertWith("m.sysml", []byte(recordedModel), FormatSysML, from, Options{})
		if err != nil {
			t.Fatal(err)
		}
		included, record := includedWithRecord(t, recordedModel, from, Options{})
		for _, to := range []Format{FormatSysML, FormatTurtle, FormatAPIJSON} {
			unchecked, err := ConvertWith("m", plain, from, to, Options{})
			if err != nil {
				t.Fatal(err)
			}
			var reports []InclusionReport
			in := &InclusionInput{Record: record, Refuse: true, Report: func(report InclusionReport) { reports = append(reports, report) }}
			checked, err := ConvertWith("m", plain, from, to, Options{Inclusion: in})
			if err != nil || len(reports) != 0 || !bytes.Equal(checked, unchecked) {
				t.Errorf("%s to %s: a plain input converts differently under the check (error %v, reports %v)", from, to, err, reports)
			}
			if _, err := ConvertWith("m", included, from, to, Options{}); err != nil {
				t.Errorf("%s to %s: an included input with no check asked for: %v", from, to, err)
			}
		}
	}
}

// An export another writer made, which carries no mapping marker, is checked like one of this mapping's.
func TestInclusionCheckReadsAnotherWritersExport(t *testing.T) {
	exported, record := includedWithRecord(t, recordedModel, FormatTurtle, Options{})
	graph, err := rdf.ParseTurtle(exported)
	if err != nil {
		t.Fatal(err)
	}
	graph.RewriteTriples(func(triple *rdf.Triple) bool { return triple.Predicate.Value != rdf.OpenSysML+"statedDefaults" })
	foreign := rdf.WriteTurtle(graph)
	if export.IncludesImplied(graph) || !export.StatesImplied(graph) {
		t.Fatal("the fixture is not an unmarked export stating implied relationships")
	}
	reports, err := readChecked(t, foreign, FormatTurtle, FormatTurtle, InclusionInput{})
	if err != nil || len(reports) != 1 || !errors.Is(reports[0].Unverified, export.ErrNoInclusionRecord) {
		t.Fatalf("reports %+v, error %v; want one report of no record", reports, err)
	}
	if reports[0].Unrecomputed != nil || len(reports[0].Differences.Missing)+len(reports[0].Differences.Unrequired) != 0 {
		t.Errorf("report %+v, want the same elements compared", reports[0])
	}
	for _, with := range [][]byte{nil, record} {
		var refused *UnverifiedInclusionError
		if _, err := readChecked(t, foreign, FormatTurtle, FormatTurtle, InclusionInput{Record: with, Refuse: true}); !errors.As(err, &refused) {
			t.Errorf("refusing reports %v, want the input refused", err)
		}
	}
}
