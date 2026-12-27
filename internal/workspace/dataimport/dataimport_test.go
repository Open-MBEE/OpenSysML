package dataimport_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/ingest"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/dataimport"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

const fleet = `package Fleet {
	part def Vehicle { attribute seats : ScalarValues::Integer; attribute label : ScalarValues::String; }
	part car : Vehicle { attribute doors : ScalarValues::Integer; }
}
`

// lower reads data as a CSV file and lowers it against the Fleet model.
func lower(t *testing.T, data string) ([]dataimport.Assignment, dataimport.Summary, error) {
	t.Helper()
	rows, err := dataimport.Read("fleet.csv", []byte(data), dataimport.Options{})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return lowerRows(t, rows)
}

func lowerRows(t *testing.T, rows []ingest.Row) (ops []dataimport.Assignment, sum dataimport.Summary, err error) {
	t.Helper()
	ws := model.NewWorkspace()
	ws.Open("fleet.sysml", []byte(fleet), 1)
	own := func(doc string) bool { return doc == "fleet.sysml" }
	readErr := ws.Read(func(r *model.Reading) error {
		r.Query("fleet.sysml", func(resolver *resolve.Resolver, sem *semantics.Model) {
			ops, sum, err = dataimport.Lower(r.Index(), resolver, sem, own, rows)
		})
		return nil
	})
	if readErr != nil {
		t.Fatal(readErr)
	}
	return ops, sum, err
}

// A feature the element declares has its value set where it is declared; one it
// inherits is redefined in the element's body with the value.
func TestLowerSetsDeclaredAndRedefinesInherited(t *testing.T) {
	ops, sum, err := lower(t, "element,doors,seats,label\nFleet::car,4,5,Runabout\n")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, op := range ops {
		if op.Doc != "fleet.sysml" || op.Where == "" {
			t.Errorf("%s: edits %q from %q, want fleet.sysml and the cell it came from", op.Description(), op.Doc, op.Where)
		}
		got = append(got, op.Description())
	}
	want := []string{
		"Fleet::car::doors = 4",
		"Fleet::car::seats = 5 (redefines Fleet::Vehicle::seats)",
		`Fleet::car::label = "Runabout" (redefines Fleet::Vehicle::label)`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("assignments:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if sum != (dataimport.Summary{Values: 3, Elements: 1}) {
		t.Errorf("summary %+v, want 3 values on 1 element", sum)
	}
}

// What an import cannot set is refused with the row or cell it came from, and
// nothing is lowered.
func TestLowerRefusals(t *testing.T) {
	for _, tc := range []struct{ name, data, want string }{
		{"unknown element", "element,doors\nFleet::truck,4\n", "no element named Fleet::truck"},
		{"unknown feature", "element,wings\nFleet::car,2\n", "Fleet::car has no feature named wings"},
		{"library element", "element,x\nScalarValues::Integer,1\n", "is a library element, which an import does not change"},
		{"mistyped value", "element,doors\nFleet::car,four\n", "four"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, sum, err := lower(t, tc.data)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "fleet.csv") {
				t.Fatalf("Lower = %v, want a refusal naming fleet.csv and %q", err, tc.want)
			}
			if ops != nil || sum != (dataimport.Summary{}) {
				t.Errorf("a refused import lowered %d edits, summary %+v", len(ops), sum)
			}
		})
	}
}

// Two rows naming one element by different spellings still set a feature once.
func TestLowerRefusesAFeatureSetTwice(t *testing.T) {
	cell := func(where string) []ingest.Cell {
		return []ingest.Cell{{Feature: "doors", Text: "4", Where: where}}
	}
	_, _, err := lowerRows(t, []ingest.Row{
		{Element: "Fleet::car", Where: "row 1", Cells: cell("cell 1")},
		{Element: "Fleet::'car'", Where: "row 2", Cells: cell("cell 2")},
	})
	if err == nil || err.Error() != "cell 2: Fleet::car::doors is already set at cell 1" {
		t.Fatalf("Lower = %v, want the second cell refused naming the first", err)
	}
}

func TestLowerWithoutAModel(t *testing.T) {
	if _, _, err := dataimport.Lower(nil, nil, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "no model is loaded") {
		t.Fatalf("Lower over no index = %v, want the no-model refusal", err)
	}
}

// A row assigning nothing names no element to change, so it is not resolved.
func TestLowerPassesOverARowWithoutCells(t *testing.T) {
	ops, sum, err := lowerRows(t, []ingest.Row{{Element: "Fleet::nothing", Where: "fleet.csv line 2"}})
	if err != nil || len(ops) != 0 || sum != (dataimport.Summary{}) {
		t.Fatalf("Lower = %d edits, %+v, %v; want nothing", len(ops), sum, err)
	}
}

// The format is the one asked for, else the mapping's, else the extension's.
func TestReadChoosesTheFormat(t *testing.T) {
	const tsv = "element\tdoors\nFleet::car\t4\n"
	for _, tc := range []struct {
		name, file string
		opts       dataimport.Options
	}{
		{"extension", "fleet.tsv", dataimport.Options{}},
		{"asked", "fleet.dat", dataimport.Options{Format: "tsv"}},
		{"mapping", "fleet.dat", dataimport.Options{Mapping: []byte(`{"format": "tsv"}`)}},
		{"asked over mapping", "fleet.csv", dataimport.Options{Format: "tsv", Mapping: []byte(`{"format": "csv"}`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := dataimport.Read(tc.file, []byte(tsv), tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].Element != "Fleet::car" || len(rows[0].Cells) != 1 || rows[0].Cells[0].Feature != "doors" {
				t.Fatalf("rows %+v, want Fleet::car with its doors", rows)
			}
		})
	}
}

func TestReadRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, file, want string
		opts             dataimport.Options
	}{
		{"no format", "fleet.dat", "fleet.dat: the extension names no data format", dataimport.Options{}},
		{"unknown format", "fleet.csv", "xml", dataimport.Options{Format: "xml"}},
		{"bad mapping", "fleet.csv", "mapping: ", dataimport.Options{Mapping: []byte(`{`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := dataimport.Read(tc.file, []byte("element,doors\nFleet::car,4\n"), tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Read = %v, want a refusal holding %q", err, tc.want)
			}
		})
	}
}

// ReadFile reads the data and its mapping from disk, naming the data by the
// name given and a refused mapping by its own path.
func TestReadFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	data := write("fleet.csv", "id;doors\ncar;4\n")
	mapping := write("map.json", `{"delimiter": ";", "element": {"column": "id", "prefix": "Fleet::"}}`)
	broken := write("broken.json", `{`)

	rows, err := dataimport.ReadFile(data, "shown.csv", mapping, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Element != "Fleet::car" || !strings.HasPrefix(rows[0].Where, "shown.csv") {
		t.Fatalf("rows %+v, want Fleet::car located in shown.csv", rows)
	}
	if _, err := dataimport.ReadFile(data, "shown.csv", broken, ""); err == nil || !strings.HasPrefix(err.Error(), broken+": ") {
		t.Errorf("a refused mapping = %v, want it named by its path %s", err, broken)
	}
	if _, err := dataimport.ReadFile(data, "shown.csv", filepath.Join(dir, "absent.json"), ""); !os.IsNotExist(err) {
		t.Errorf("a missing mapping = %v, want not-exist", err)
	}
	if _, err := dataimport.ReadFile(filepath.Join(dir, "absent.csv"), "shown.csv", "", ""); !os.IsNotExist(err) {
		t.Errorf("a missing data file = %v, want not-exist", err)
	}
}

func TestAssignmentDescription(t *testing.T) {
	for _, tc := range []struct {
		a    dataimport.Assignment
		want string
	}{
		{dataimport.Assignment{Element: "P::a", Feature: "m", Value: "1"}, "P::a::m = 1"},
		{dataimport.Assignment{Element: "P::a", Feature: "m", Value: "1", Redefines: "P::A::m"}, "P::a::m = 1 (redefines P::A::m)"},
		{dataimport.Assignment{Element: "P::a", Feature: "sub", Redefines: "P::A::sub"}, "P::a::sub (redefines P::A::sub)"},
	} {
		if got := tc.a.Description(); got != tc.want {
			t.Errorf("Description() = %q, want %q", got, tc.want)
		}
	}
}
