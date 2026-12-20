package convert

import (
	"bytes"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

const recordedModel = `package P {
    part def Vehicle {
        attribute mass = 1;
    }
    part v : Vehicle {
        attribute redefines mass = 3;
        part wheel;
    }
    action def Drive {
        action start;
        action stop;
        first start then stop;
    }
}
`

// includedWithRecord converts text including its implied relationships and returns the output and its record.
func includedWithRecord(t *testing.T, text string, to Format, opts Options) (exported, record []byte) {
	t.Helper()
	opts.IncludeImplied, opts.Tool, opts.ToolVersion = true, "sysml", "1.2.3"
	calls := 0
	opts.InclusionRecord = func(written []byte) error {
		calls++
		record = written
		return nil
	}
	exported, err := ConvertWith("m.sysml", []byte(text), FormatSysML, to, opts)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("the inclusion record was handed over %d times, want once", calls)
	}
	return exported, record
}

func parsedRecord(t *testing.T, record []byte) *export.InclusionRecord {
	t.Helper()
	parsed, err := export.ParseInclusionRecord(record)
	if err != nil {
		t.Fatalf("%v\n%s", err, record)
	}
	return parsed
}

// The record is one PROV activity that used the written model, the library and the specifications,
// and generated a set holding every implied relationship of the export with the constraint requiring it.
func TestInclusionRecordDescribesTheRun(t *testing.T) {
	for _, to := range []Format{FormatTurtle, FormatAPIJSON} {
		t.Run(to.String(), func(t *testing.T) {
			exported, record := includedWithRecord(t, recordedModel, to, Options{})
			parsed := parsedRecord(t, record)
			if err := parsed.Verify(exported); err != nil {
				t.Fatal(err)
			}
			want := export.InclusionRun{
				Tool: "sysml", ToolVersion: "1.2.3", Format: to.String(), LibraryVersion: libs.Version(),
				Sources: []export.InclusionSource{{Name: "m.sysml", Digest: export.SourceDigest([]byte(recordedModel))}},
			}
			if !reflect.DeepEqual(parsed.InclusionRun, want) {
				t.Errorf("the record states the run %+v, want %+v", parsed.InclusionRun, want)
			}
			if parsed.ExportDigest != export.SourceDigest(exported) {
				t.Errorf("the record states the export digest %s, want that of the output's bytes", parsed.ExportDigest)
			}
			graph, err := rdf.ParseTurtle(record)
			if err != nil {
				t.Fatal(err)
			}
			activities := 0
			for _, subject := range graph.Subjects() {
				for _, class := range graph.Objects(subject, rdf.RDFType) {
					if class.Value == "http://www.w3.org/ns/prov#Activity" {
						activities++
					}
				}
			}
			if activities != 1 {
				t.Errorf("the record states %d activities, want the one run", activities)
			}

			read, err := rdf.ParseTurtle(exported)
			if to == FormatAPIJSON {
				read, err = export.ReadAPIJSON(exported)
			}
			if err != nil {
				t.Fatal(err)
			}
			entries := map[string]export.InclusionEntry{}
			for _, entry := range parsed.Relationships {
				if (entry.Constraint == "") == (entry.Clause == "") || entry.Constrained == "" || entry.ID != rdf.LocalName(entry.Element) {
					t.Errorf("incomplete entry %+v", entry)
				}
				if entry.Specification != "KerML" && entry.Specification != "SysML" || !strings.HasSuffix(entry.SpecificationVersion, "Beta 2") {
					t.Errorf("%s: specification %q %q", entry.Element, entry.Specification, entry.SpecificationVersion)
				}
				entries[entry.Element] = entry
			}
			if len(entries) != len(parsed.Relationships) {
				t.Errorf("%d entries name %d relationships", len(parsed.Relationships), len(entries))
			}
			kinds := map[string]string{}
			for _, subject := range read.Subjects() {
				if !read.BoolValue(subject, rdf.SysML+"isImplied") {
					continue
				}
				entry, ok := entries[subject.Value]
				if !ok {
					t.Errorf("the record has no entry for the implied relationship <%s>", subject.Value)
					continue
				}
				kinds[rdf.LocalName(read.Type(subject))] = entry.Constraint
			}
			for metaclass, constraint := range map[string]string{
				"Subclassification": "checkPartDefinitionSpecialization",
				"Subsetting":        "checkPartUsageSubpartSpecialization",
				"Redefinition":      "checkFeatureEndRedefinition",
				"TypeFeaturing":     "",
				"BindingConnector":  "checkFeatureValueBindingConnector",
			} {
				got, ok := kinds[metaclass]
				if !ok || (constraint != "" && !hasConstraint(parsed, read, metaclass, constraint)) {
					t.Errorf("no implied %s recorded under %s (one is under %q)", metaclass, constraint, got)
				}
			}
		})
	}
}

// hasConstraint reports an implied relationship of metaclass that the record attributes to constraint.
func hasConstraint(record *export.InclusionRecord, graph *rdf.Graph, metaclass, constraint string) bool {
	for _, entry := range record.Relationships {
		if entry.Constraint == constraint && rdf.LocalName(graph.Type(rdf.IRI(entry.Element))) == metaclass {
			return true
		}
	}
	return false
}

// The same model gives the same record, and both forms attribute the same relationships alike.
func TestInclusionRecordIsDeterministicAcrossForms(t *testing.T) {
	_, first := includedWithRecord(t, recordedModel, FormatTurtle, Options{})
	_, again := includedWithRecord(t, recordedModel, FormatTurtle, Options{})
	if !bytes.Equal(first, again) {
		t.Error("two runs over one model wrote different records")
	}
	_, json := includedWithRecord(t, recordedModel, FormatAPIJSON, Options{})
	turtle, element := parsedRecord(t, first), parsedRecord(t, json)
	if !reflect.DeepEqual(turtle.Relationships, element.Relationships) {
		t.Errorf("the Turtle record holds %d entries and the API JSON record %d, or they differ", len(turtle.Relationships), len(element.Relationships))
	}
	if turtle.ModelDigest == "" || turtle.RelationshipsDigest == "" || turtle.ModelDigest == turtle.RelationshipsDigest {
		t.Errorf("digests %q %q", turtle.ModelDigest, turtle.RelationshipsDigest)
	}
}

// Elements of two project scopes, whose expression elements the API's JSON names in its one id space, are recorded.
func TestInclusionRecordAcrossProjectScopes(t *testing.T) {
	var inputs []Input
	for name, project := range map[string]string{"P": "one", "Q": "two"} {
		text := "package " + name + " { @IdentityMetadata::ProjectRef { projectId = \"" + project + "\"; branch = \"main\"; } part def A { attribute x = 1; } }\n"
		inputs = append(inputs, Input{Name: name + ".sysml", Data: []byte(text)})
	}
	slices.SortFunc(inputs, func(a, b Input) int { return strings.Compare(a.Name, b.Name) })
	for _, form := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
		for _, to := range []Format{FormatTurtle, FormatAPIJSON} {
			var record []byte
			var out bytes.Buffer
			opts := Options{ID: form, IncludeImplied: true, InclusionRecord: func(written []byte) error { record = written; return nil }}
			if err := ConvertModelTo(&out, inputs, to, opts); err != nil {
				t.Errorf("%s: %v", to, err)
				continue
			}
			if err := parsedRecord(t, record).Verify(out.Bytes()); err != nil {
				t.Errorf("%s: %v", to, err)
			}
		}
	}
}

// A model of several files records each file, and its record verifies.
func TestInclusionRecordOfAModelOfSeveralFiles(t *testing.T) {
	inputs := []Input{
		{Name: "a.sysml", Data: []byte("package A {\n    part def V;\n}\n")},
		{Name: "b.sysml", Data: []byte("package B {\n    part v : A::V;\n}\n")},
	}
	for _, to := range []Format{FormatTurtle, FormatAPIJSON} {
		var record []byte
		var out bytes.Buffer
		opts := Options{IncludeImplied: true, InclusionRecord: func(written []byte) error { record = written; return nil }}
		if err := ConvertModelTo(&out, inputs, to, opts); err != nil {
			t.Fatal(err)
		}
		parsed := parsedRecord(t, record)
		if err := parsed.Verify(out.Bytes()); err != nil {
			t.Errorf("%s: %v", to, err)
		}
		if len(parsed.Sources) != 2 || parsed.Sources[0].Name != "a.sysml" || parsed.Sources[1].Digest != export.SourceDigest(inputs[1].Data) {
			t.Errorf("%s: sources %+v", to, parsed.Sources)
		}
		if len(parsed.Relationships) == 0 {
			t.Errorf("%s: the record holds no relationship", to)
		}
	}
}

// The whole model, as the standard library is converted, reports its record in both forms: the
// output is the graph ModelGraph returns and the record verifies against it.
func TestInclusionRecordOfTheWholeModel(t *testing.T) {
	inputs := []Input{
		{Name: "a.sysml", Data: []byte("package A {\n    part def V { attribute m = 1; }\n}\n")},
		{Name: "b.sysml", Data: []byte("package B {\n    part v : A::V;\n}\n")},
	}
	for _, to := range []Format{FormatTurtle, FormatAPIJSON} {
		var record []byte
		var out bytes.Buffer
		opts := Options{IncludeImplied: true, InclusionRecord: func(written []byte) error { record = written; return nil }}
		if err := WholeModelTo(&out, inputs, to, opts); err != nil {
			t.Fatal(err)
		}
		if record == nil {
			t.Fatalf("%s: no record was reported", to)
		}
		if err := parsedRecord(t, record).Verify(out.Bytes()); err != nil {
			t.Errorf("%s: %v", to, err)
		}
		graph, err := ModelGraph(inputs, opts)
		if err != nil {
			t.Fatal(err)
		}
		want, err := FromGraphWith(graph, to, opts)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out.Bytes(), want) {
			t.Errorf("%s: the output is not the model's whole graph", to)
		}
		var plain bytes.Buffer
		if err := WholeModelTo(&plain, inputs, to, Options{InclusionRecord: func([]byte) error { return errors.New("called") }}); err != nil {
			t.Errorf("%s: a record was reported without inclusion: %v", to, err)
		}
	}
}

// Asking for the record changes no byte of the output, and without inclusion none is written.
func TestInclusionRecordLeavesTheOutputAlone(t *testing.T) {
	for _, to := range []Format{FormatTurtle, FormatAPIJSON} {
		exported, _ := includedWithRecord(t, recordedModel, to, Options{})
		plain, err := ConvertWith("m.sysml", []byte(recordedModel), FormatSysML, to, Options{IncludeImplied: true})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(exported, plain) {
			t.Errorf("%s: the output differs when its record is asked for", to)
		}
		refuse := func([]byte) error { return errors.New("called") }
		if _, err := ConvertWith("m.sysml", []byte(recordedModel), FormatSysML, to, Options{InclusionRecord: refuse}); err != nil {
			t.Errorf("%s: a record was written without -include-implied: %v", to, err)
		}
	}
	if _, err := ConvertWith("m.sysml", []byte(recordedModel), FormatSysML, FormatSysML, Options{IncludeImplied: true, InclusionRecord: func([]byte) error { return errors.New("called") }}); err != nil {
		t.Errorf("output in the notation, which holds no implied relationship, got a record: %v", err)
	}
}

// A failing sink fails the conversion.
func TestInclusionRecordSinkFailureFailsTheConversion(t *testing.T) {
	failure := errors.New("disk full")
	_, err := ConvertWith("m.sysml", []byte(recordedModel), FormatSysML, FormatTurtle, Options{IncludeImplied: true, InclusionRecord: func([]byte) error { return failure }})
	if !errors.Is(err, failure) {
		t.Errorf("got %v, want the sink's failure", err)
	}
}

// Verify tells which part of an export is not what the record was written for.
func TestInclusionRecordVerifyReportsWhatDiffers(t *testing.T) {
	exported, record := includedWithRecord(t, recordedModel, FormatTurtle, Options{})
	parsed := parsedRecord(t, record)
	graph, err := rdf.ParseTurtle(exported)
	if err != nil {
		t.Fatal(err)
	}
	var implied rdf.Term
	for _, subject := range graph.Subjects() {
		if graph.BoolValue(subject, rdf.SysML+"isImplied") && rdf.LocalName(graph.Type(subject)) == "Subclassification" {
			implied = subject
			break
		}
	}
	without := rdf.NewGraphOf(graph.Triples(), graph.Prefixes)
	without.RewriteTriples(func(t *rdf.Triple) bool {
		return t.Subject != implied || t.Predicate.Value != rdf.SysML+"elementId"
	})
	renamed := strings.Replace(string(exported), `"Vehicle"`, `"Vessel"`, 1)
	for _, c := range []struct {
		name, what string
		exported   []byte
	}{
		{"a changed written element", "the digest of the written model", []byte(renamed)},
		{"a changed implied relationship", "the digest of the implied relationships", rdf.WriteTurtle(without)},
		{"the same statements in other bytes", "the digest of the export", append([]byte("# copied\n"), exported...)},
	} {
		var mismatch *export.InclusionMismatchError
		if err := parsed.Verify(c.exported); !errors.As(err, &mismatch) || mismatch.What != c.what {
			t.Errorf("%s: got %v, want a mismatch of %s", c.name, err, c.what)
		}
	}
	other, _ := includedWithRecord(t, strings.Replace(recordedModel, "part wheel;", "part wheel; part axle;", 1), FormatTurtle, Options{})
	if err := parsed.Verify(other); err == nil {
		t.Error("the record verified the export of another model")
	}
	if _, err := export.ParseInclusionRecord(exported); err == nil {
		t.Error("a model's Turtle parsed as an inclusion record")
	}
}

// A relationship the specification requires in prose alone is attributed to that clause, which the record
// reads back and verifies with; an entry stating neither a constraint nor a clause, or both, is refused.
func TestInclusionRecordAttributesAClause(t *testing.T) {
	const model = `package P {
    action def Drive { action start; then action stop; }
    state def Machine { state s1; state s2; transition t first s1 then s2; }
}
`
	for _, to := range []Format{FormatTurtle, FormatAPIJSON} {
		exported, record := includedWithRecord(t, model, to, Options{})
		parsed := parsedRecord(t, record)
		if err := parsed.Verify(exported); err != nil {
			t.Fatalf("%s: %v", to, err)
		}
		read, err := rdf.ParseTurtle(exported)
		if to == FormatAPIJSON {
			read, err = export.ReadAPIJSON(exported)
		}
		if err != nil {
			t.Fatal(err)
		}
		// What the implied ReferenceSubsettings are attributed to, with the metaclass of the constrained element.
		got := map[string]bool{}
		for _, entry := range parsed.Relationships {
			if rdf.LocalName(read.Type(rdf.IRI(entry.Element))) != "ReferenceSubsetting" || !read.BoolValue(rdf.IRI(entry.Element), rdf.SysML+"isImplied") {
				continue
			}
			got[rdf.LocalName(read.Type(rdf.IRI(entry.Constrained)))+": "+entry.Specification+" "+entry.SpecificationVersion+" "+entry.Constraint+entry.Clause] = true
		}
		for _, want := range []string{
			"SuccessionAsUsage: SysML 2.1 Beta 2 7.17.4 Succession Shorthands",
			"TransitionUsage: SysML 2.1 Beta 2 checkTransitionUsageSuccessionSourceSpecialization",
		} {
			if !got[want] {
				t.Errorf("%s: no implied source reference is attributed %q among %v", to, want, slices.Sorted(maps.Keys(got)))
			}
		}
		if got["SuccessionAsUsage: SysML 2.1 Beta 2 checkTransitionUsageSuccessionSourceSpecialization"] {
			t.Errorf("%s: a succession no transition owns is recorded under the transition's rule", to)
		}
		for _, c := range []struct{ name, old, new string }{
			{"neither", `osprov:specificationClause "7.17.4 Succession Shorthands"`, `osprov:note "none"`},
			{"both", `osprov:specificationClause "7.17.4 Succession Shorthands"`, `osprov:specificationClause "7.17.4 Succession Shorthands" ; osprov:semanticConstraint "checkX"`},
		} {
			broken := strings.Replace(string(record), c.old, c.new, 1)
			if broken == string(record) {
				t.Fatalf("%s: the record states no clause to change:\n%s", to, record)
			}
			if _, err := export.ParseInclusionRecord([]byte(broken)); err == nil {
				t.Errorf("%s: a record whose entry states %s was read", to, c.name)
			}
		}
		for _, entry := range []export.InclusionEntry{{Constraint: ""}, {Constraint: "checkX", Clause: "7.17.4 Succession Shorthands"}} {
			unattributed := *parsed
			unattributed.Relationships = slices.Clone(parsed.Relationships)
			entry.Element = unattributed.Relationships[0].Element
			unattributed.Relationships[0] = entry
			if err := unattributed.Verify(exported); err == nil {
				t.Errorf("%s: an entry stating constraint %q and clause %q verified", to, entry.Constraint, entry.Clause)
			}
		}
	}
}

// An implied relationship of the export that nothing attributes is refused, not recorded in part.
func TestInclusionRecordRefusesAnUnattributedRelationship(t *testing.T) {
	exported, _ := includedWithRecord(t, recordedModel, FormatTurtle, Options{})
	var unsupported *export.UnsupportedError
	if _, err := export.NewInclusionRecord(exported, nil, export.InclusionRun{Format: export.InclusionFormatTurtle}); !errors.As(err, &unsupported) {
		t.Errorf("got %v, want a refusal", err)
	}
}
