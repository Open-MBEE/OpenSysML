package migrate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

const reportSchemaFile = "../../docs/reference/migration-report.schema.json"

// contractModes are the forms of the migration the compatibility contract covers.
var contractModes = []struct {
	name string
	opts migrate.Options
}{
	{"default", migrate.Options{}},
	{"portable", migrate.Options{Portable: true}},
	{"strict", migrate.Options{Strict: true}},
}

// xmiFixtures names every XMI document under testdata/xmi.
func xmiFixtures(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob("testdata/xmi/*.xmi")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no XMI fixture under testdata/xmi: %v", err)
	}
	return paths
}

// raceFixtures are the documents the repeatability check migrates under the
// race detector, one per area of the mapping; the plain run migrates them all.
var raceFixtures = []string{
	"vehicle.xmi",         // structure, ports, requirements
	"loops.xmi",           // activities
	"plant_states.xmi",    // state machines
	"diagrams.xmi",        // diagram layout
	"org_profile.xmi",     // a user profile
	"documents.xmi",       // documents and tables
	"montecarlo.xmi",      // run configurations
	"root_models_two.xmi", // more than one root
}

// repeatabilityFixtures is every XMI fixture, or raceFixtures under the race detector.
func repeatabilityFixtures(t *testing.T) []string {
	t.Helper()
	all := xmiFixtures(t)
	if !raceBuild {
		return all
	}
	var subset []string
	for _, name := range raceFixtures {
		path := filepath.Join("testdata", "xmi", name)
		if !slices.Contains(all, path) {
			t.Fatalf("no fixture %s", name)
		}
		subset = append(subset, path)
	}
	return subset
}

// outputs is what one migration writes: the notation and both report forms.
type outputs struct{ notation, text, json []byte }

// migrateOutputs migrates data as the command line does, or returns false when the mode refuses it.
func migrateOutputs(t *testing.T, name string, data []byte, opts migrate.Options) (outputs, bool) {
	t.Helper()
	r, err := convert.Migrate(context.Background(), name, data, convert.FormatSysML, opts)
	if err != nil {
		return outputs{}, false
	}
	var text, doc bytes.Buffer
	if err := r.Report.WriteText(&text); err != nil {
		t.Fatal(err)
	}
	if err := r.Report.WriteJSON(&doc); err != nil {
		t.Fatal(err)
	}
	return outputs{r.Output, text.Bytes(), doc.Bytes()}, true
}

func compileReportSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	file, err := os.ReadFile(reportSchemaFile)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("migration-report.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("migration-report.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func conforms(t *testing.T, schema *jsonschema.Schema, doc []byte) error {
	t.Helper()
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	return schema.Validate(instance)
}

// The same document under the same options is written as the same bytes, the
// notation and both forms of the report, and its JSON report conforms to the
// schema the documentation publishes, in every mode the contract covers.
func TestMigrationIsRepeatableAndItsReportConformsToTheSchema(t *testing.T) {
	t.Parallel()
	schema := compileReportSchema(t)
	var checked [3]atomic.Int32
	t.Run("fixtures", func(t *testing.T) {
		for _, path := range repeatabilityFixtures(t) {
			t.Run(filepath.Base(path), func(t *testing.T) {
				t.Parallel()
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				for i, mode := range contractModes {
					first, ok := migrateOutputs(t, filepath.Base(path), data, mode.opts)
					second, again := migrateOutputs(t, filepath.Base(path), data, mode.opts)
					if ok != again {
						t.Errorf("%s: migrated once and refused once", mode.name)
					}
					if !ok || !again {
						continue
					}
					if !bytes.Equal(first.notation, second.notation) {
						t.Errorf("%s: the notation differs between two runs", mode.name)
					}
					if !bytes.Equal(first.text, second.text) {
						t.Errorf("%s: the text report differs between two runs", mode.name)
					}
					if !bytes.Equal(first.json, second.json) {
						t.Errorf("%s: the JSON report differs between two runs", mode.name)
					}
					if err := conforms(t, schema, first.json); err != nil {
						t.Errorf("%s: the report does not conform to its schema: %v", mode.name, err)
					}
					checked[i].Add(1)
				}
			})
		}
	})
	for i, mode := range contractModes {
		if checked[i].Load() == 0 {
			t.Errorf("no %s migration was checked", mode.name)
		}
	}
}

// The schema refuses a report a reader could not rely on, admits one with a
// property added later, and describes the layout summary of a laid-out migration.
func TestMigrationReportSchemaRefusesWhatAReaderCannotRelyOn(t *testing.T) {
	t.Parallel()
	schema := compileReportSchema(t)
	entry := `{"id":"_1","kind":"Block","name":"M::B","verdict":"mapped"}`
	for name, bad := range map[string]string{
		"another format version": `{"formatVersion":2,"source":"m.xmi","entries":[` + entry + `]}`,
		"no format version":      `{"source":"m.xmi","entries":[` + entry + `]}`,
		"no entries":             `{"formatVersion":1,"source":"m.xmi"}`,
		"an unknown verdict":     `{"formatVersion":1,"source":"m.xmi","entries":[{"id":"_1","kind":"Block","name":"M::B","verdict":"dropped"}]}`,
		"an entry with no id":    `{"formatVersion":1,"source":"m.xmi","entries":[{"kind":"Block","name":"M::B","verdict":"mapped"}]}`,
		"a digest that is none":  `{"formatVersion":1,"source":"m.xmi","entries":[` + entry + `],"input":{"sha256":"abc","bytes":3}}`,
	} {
		if conforms(t, schema, []byte(bad)) == nil {
			t.Errorf("the schema accepts %s", name)
		}
	}
	later := `{"formatVersion":1,"source":"m.xmi","entries":[` + entry + `],"addedLater":true}`
	if err := conforms(t, schema, []byte(later)); err != nil {
		t.Errorf("the schema refuses a report with a property added later: %v", err)
	}
	for name, r := range map[string]*migrate.Result{"layout": migrateLayoutFixture(t), "edges": migrateLaidOut(t, "diagram_edges")} {
		var doc bytes.Buffer
		if err := r.Report.WriteJSON(&doc); err != nil {
			t.Fatal(err)
		}
		if r.Report.Layout == nil {
			t.Fatalf("the %s report carries no layout summary", name)
		}
		if err := conforms(t, schema, doc.Bytes()); err != nil {
			t.Errorf("%s: the report does not conform to its schema: %v", name, err)
		}
	}
}

// The schema describes exactly the properties the report writes: one added to
// the report without the schema, or the other way round, fails here.
func TestMigrationReportSchemaDescribesEveryProperty(t *testing.T) {
	t.Parallel()
	file, err := os.ReadFile(reportSchemaFile)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		object
		Defs map[string]object `json:"$defs"`
	}
	if err := json.Unmarshal(file, &schema); err != nil {
		t.Fatal(err)
	}
	if v := schema.Properties["formatVersion"]["const"]; v != float64(migrate.ReportFormatVersion) {
		t.Errorf("the schema is of format version %v, the report of %d", v, migrate.ReportFormatVersion)
	}
	delete(schema.Properties, "formatVersion")
	schema.Required = slices.DeleteFunc(schema.Required, func(s string) bool { return s == "formatVersion" })
	for name, described := range map[string]struct {
		object
		written reflect.Type
	}{
		"the report":  {schema.object, reflect.TypeFor[migrate.Report]()},
		"entry":       {schema.Defs["entry"], reflect.TypeFor[migrate.Entry]()},
		"fingerprint": {schema.Defs["fingerprint"], reflect.TypeFor[migrate.Fingerprint]()},
		"layout":      {schema.Defs["layout"], reflect.TypeFor[migrate.LayoutSummary]()},
		"routeKind":   {schema.Defs["routeKind"], reflect.TypeFor[migrate.RouteKind]()},
		"libraries":   {schema.Defs["libraries"], reflect.TypeFor[migrate.LibrarySummary]()},
	} {
		var properties, required []string
		for i := range described.written.NumField() {
			tag, options, _ := strings.Cut(described.written.Field(i).Tag.Get("json"), ",")
			properties = append(properties, tag)
			if options != "omitempty" {
				required = append(required, tag)
			}
		}
		var stated []string
		for property := range described.Properties {
			stated = append(stated, property)
		}
		sort.Strings(properties)
		sort.Strings(required)
		sort.Strings(stated)
		sort.Strings(described.Required)
		if !slices.Equal(stated, properties) {
			t.Errorf("%s: the schema describes %v, the report writes %v", name, stated, properties)
		}
		if !slices.Equal(described.Required, required) {
			t.Errorf("%s: the schema requires %v, the report always writes %v", name, described.Required, required)
		}
	}
	if len(schema.Defs) != 5 {
		t.Errorf("the schema defines %d objects, 5 are compared", len(schema.Defs))
	}
}

// object is the part of a JSON Schema object the property comparison reads.
type object struct {
	Required   []string                  `json:"required"`
	Properties map[string]map[string]any `json:"properties"`
}

// A report nothing was entered in still conforms: its entries are an empty list, not null.
func TestMigrationReportWithNoEntriesConformsToTheSchema(t *testing.T) {
	var buf bytes.Buffer
	if err := (&migrate.Report{}).WriteJSON(&buf); err != nil {
		t.Fatal(err)
	}
	if err := conforms(t, compileReportSchema(t), buf.Bytes()); err != nil {
		t.Errorf("an empty report does not conform: %v\n%s", err, buf.Bytes())
	}
}
