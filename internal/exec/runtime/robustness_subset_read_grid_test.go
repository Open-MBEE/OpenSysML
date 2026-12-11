package runtime

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

var updateSubsetReadGrid = flag.Bool("update-subset-read-grid", false, "rewrite testdata/subset_read_grid.golden from this run")

// subsetGridCell is one model of the grid: the cell it belongs to, the form it writes the cell in, and its source.
type subsetGridCell struct{ group, form, src string }

// subsetGridAttributeCells is the attribute half of the grid: each state of `w`, each multiplicity of `v` and
// each `r`, written in the four forms.
func subsetGridAttributeCells() []subsetGridCell {
	forms := []struct{ name, v, tail string }{
		{"plain", "attribute v : Integer %s :> w;", ""},
		{"stated", "attribute v : Integer %s :> w = r;", ""},
		{"bind", "attribute v : Integer %s :> w;", "bind v = r;"},
		{"ref", "ref attribute v : Integer %s :> w;", "bind v = r;"},
	}
	states := [][2]string{
		{"unset", "attribute w : Integer;"}, {"undet", "attribute w : Integer = k + 1;"}, {"fixed", "attribute w : Integer = 3;"},
		{"wider", "attribute w : Real = 2.5;"}, {"widerok", "attribute w : Real = 3;"}, {"coll", "attribute w : Integer [*] = (1, k);"},
		{"collall", "attribute w : Integer [*] = (k, k);"}, {"self", "attribute w : Integer = v;"}, {"selfx", "attribute w : Integer = v + 0;"},
		{"default", "attribute w : Integer default 5;"},
	}
	var cells []subsetGridCell
	for _, state := range states {
		for _, mult := range []string{"[1]", "", "[0..1]"} {
			for _, r := range []string{"", " = 3", " = 4"} {
				for _, form := range forms {
					src := "package M { private import ScalarValues::*; part def Box { attribute k : Integer; attribute r : Integer" + r + "; " +
						state[1] + " " + fmt.Sprintf(form.v, mult) + " " + form.tail + " } part h : Box; }"
					cells = append(cells, subsetGridCell{group: state[0] + "|" + mult + "|r" + r, form: form.name, src: src})
				}
			}
		}
	}
	return cells
}

// subsetGridFileCells is the rest of the grid: the part cells in both declaration orders, the Integer-sourced
// part cells, and the shapes outside those axes, one model a line as cell, form and source.
func subsetGridFileCells(t *testing.T) []subsetGridCell {
	t.Helper()
	raw, err := os.ReadFile("testdata/subset_read_grid_models.txt")
	if err != nil {
		t.Fatal(err)
	}
	var cells []subsetGridCell
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			t.Fatalf("malformed grid model line %q", line)
		}
		cells = append(cells, subsetGridCell{group: fields[0], form: fields[1], src: fields[2]})
	}
	return cells
}

var (
	subsetGridDeclared   = regexp.MustCompile(`(?:attribute|part) ([a-z]\d?)\b`)
	subsetGridOpenReason = regexp.MustCompile(`<undetermined>: [\w.]+ has no value in the model`)
	subsetGridObject     = regexp.MustCompile(`Instance\(ID: \d+\)|instance\(\d+\)|#\d+`)
)

// subsetGridReading reads the features of `h` in the given order, as model-level expressions of one context,
// and gives what each read printed, objects named in the order met.
func subsetGridReading(src string, names, order []string) (string, error) {
	probe := "\npackage probe {\n"
	for _, name := range order {
		probe += "\tattribute " + name + "Read = M::h." + name + ";\n"
	}
	model, resolver, root, err := buildLibraryModel(src + probe + "}")
	if err != nil {
		return "", err
	}
	pkg, ok := root.LookupLocal("probe")
	if !ok || pkg == nil || pkg.Scope == nil {
		return "", errors.New("package probe has no scope")
	}
	ctx := NewContext(typedModel(model, resolver), 10000)
	got := map[string]string{}
	for _, name := range order {
		sym, ok := pkg.Scope.LookupLocal(name + "Read")
		if !ok || sym == nil {
			return "", fmt.Errorf("probe of %s not found", name)
		}
		val, err := newEvalContext(ctx, pkg.Scope).Eval(sym.Decl.(*ast.Usage).Value)
		switch {
		case err != nil:
			got[name] = "error: " + err.Error()
		case val.Kind == ValUndetermined:
			got[name] = "<undetermined>: " + val.Undetermined().Reason()
		default:
			got[name] = FormatValue(val)
		}
	}
	var text []string
	for _, name := range names {
		text = append(text, name+" = "+got[name])
	}
	objects := map[string]string{}
	return subsetGridObject.ReplaceAllStringFunc(strings.Join(text, "; "), func(id string) string {
		if objects[id] == "" {
			objects[id] = fmt.Sprintf("object %c", 'A'+len(objects))
		}
		return objects[id]
	}), nil
}

// subsetGridCellReading reads one cell in every order of its features: the reading of the first order, and each
// later order that read otherwise.
func subsetGridCellReading(cell subsetGridCell) (reading string, disagreements []string, err error) {
	box := cell.src[strings.Index(cell.src, "part def Box"):]
	box = box[:strings.Index(box, "} part h")]
	var names []string
	for _, match := range subsetGridDeclared.FindAllStringSubmatch(box, -1) {
		if match[1] != "k" && !slices.Contains(names, match[1]) {
			names = append(names, match[1])
		}
	}
	for i, order := range readOrders(names) {
		got, err := subsetGridReading(cell.src, names, order)
		if err != nil {
			return "", nil, fmt.Errorf("%s %s read %v: %w", cell.group, cell.form, order, err)
		}
		// An undetermined value names the feature left open as the read reached it, `w` or `h.w`.
		got = strings.ReplaceAll(got, "<undetermined>: h.", "<undetermined>: ")
		if i == 0 {
			reading = got
		} else if got != reading {
			disagreements = append(disagreements, fmt.Sprintf("%s %s read %v:\n  %s\nread %v:\n  %s", cell.group, cell.form, names, reading, order, got))
		}
	}
	return reading, disagreements, nil
}

// subsetGridBasis names what a cell's expected reading rests on: the pilot where it evaluates the cell, the
// clause otherwise.
func subsetGridBasis(cell subsetGridCell) string {
	state, _, _ := strings.Cut(cell.group, "|")
	switch {
	case state == "fixed" && strings.HasSuffix(cell.group, "= 4"), cell.group == "n3", cell.group == "F3two":
		return "KerML 8.3.3.3.10 (the pilot reads both values and checks none)"
	case state == "wider", state == "widerok", strings.Contains(cell.group, "||"):
		return "SysML 7.6.3"
	default:
		return "KerML 7.3.4.4, SysML 7.6.3"
	}
}

// TestRuntimeRobustnessSubsetReadGrid reads every cell of the grid in every order of its features: a cell
// reads the same in each order, its stated, bound and referential forms read `w`, `v` and `u` alike, and each
// reading is the one recorded.
func TestRuntimeRobustnessSubsetReadGrid(t *testing.T) {
	t.Parallel()
	cells := append(subsetGridAttributeCells(), subsetGridFileCells(t)...)
	// The cells share nothing, so they are read side by side: one cell alone is a model built per order.
	type cellReading struct {
		reading       string
		disagreements []string
		err           error
	}
	readings := make([]cellReading, len(cells))
	next := make(chan int)
	var readers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		readers.Go(func() {
			for i := range next {
				r := &readings[i]
				r.reading, r.disagreements, r.err = subsetGridCellReading(cells[i])
			}
		})
	}
	for i := range cells {
		next <- i
	}
	close(next)
	readers.Wait()
	var lines []string
	forms := map[string]map[string]string{}
	for i, cell := range cells {
		if readings[i].err != nil {
			t.Fatal(readings[i].err)
		}
		for _, disagreement := range readings[i].disagreements {
			t.Error(disagreement)
		}
		reading := readings[i].reading
		lines = append(lines, strings.Join([]string{cell.group, cell.form, subsetGridBasis(cell), reading}, "\t"))
		if cell.form == "plain" {
			continue
		}
		// What the source `r` reads is the form's own: a binding is symmetric, a stated value one-way. So is the
		// feature an undetermined value names as left open: the source a stated value reads, the feature itself bound.
		var alike []string
		for _, part := range strings.Split(reading, "; ") {
			if !strings.HasPrefix(part, "r = ") && !strings.HasPrefix(part, "p = ") && !strings.HasPrefix(part, "q = ") {
				alike = append(alike, subsetGridOpenReason.ReplaceAllString(part, "<undetermined>"))
			}
		}
		if forms[cell.group] == nil {
			forms[cell.group] = map[string]string{}
		}
		forms[cell.group][cell.form] = strings.Join(alike, "; ")
	}
	for group, byForm := range forms {
		for form, reading := range byForm {
			for other, otherReading := range byForm {
				if form < other && reading != otherReading {
					t.Errorf("%s reads differently by form:\n  %s: %s\n  %s: %s", group, form, reading, other, otherReading)
				}
			}
		}
	}
	// One stating no multiplicity below a feature of one value inherits that one's, so reads as its `[1]` twin.
	twins := map[string]string{}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if group, ok := strings.CutPrefix(fields[0], "wider|"); ok {
			mult, r, _ := strings.Cut(group, "|")
			if twin, seen := twins[r+fields[1]]; mult != "[0..1]" && seen && twin != fields[3] {
				t.Errorf("wider %s %s reads by multiplicity:\n  [1]: %s\n  none: %s", r, fields[1], twin, fields[3])
			}
			twins[r+fields[1]] = fields[3]
		}
	}
	got := strings.Join(lines, "\n") + "\n"
	const golden = "testdata/subset_read_grid.golden"
	if *updateSubsetReadGrid {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		wantLines := strings.Split(string(want), "\n")
		for i, line := range strings.Split(got, "\n") {
			if i >= len(wantLines) || line != wantLines[i] {
				t.Errorf("cell %d reads\n  %s\nrecorded\n  %s", i+1, line, append(wantLines, "")[min(i, len(wantLines))])
			}
		}
	}
}
