package edit

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

const drawioAuthored = `package Demo {
	part def Engine;
	part def Wheel;
	part def Vehicle {
		part engine : Engine {
			port shaft;
		}
		part wheel : Wheel {
			port hub;
		}
		part spare : Wheel;
		connection drive connect engine.shaft to wheel.hub;
		state def Mode {
			state off;
			state on;
			transition go first off then on;
		}
	}
	view vehicleView {
		expose Vehicle::**;
	}
}
`

// drawioDropCell removes a cell and the labels it holds from an exported document, as deleting it in draw.io does.
func drawioDropCell(t *testing.T, document, id string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)\s*<object id="` + regexp.QuoteMeta(id) + `".*?</object>`)
	if !re.MatchString(document) {
		t.Fatalf("no cell %s in the export", id)
	}
	labels := regexp.MustCompile(`(?s)\s*<mxCell id="[^"]*"[^>]* parent="` + regexp.QuoteMeta(id) + `">.*?</mxCell>`)
	return labels.ReplaceAllString(re.ReplaceAllString(document, ""), "")
}

// drawioAuthor is drawioImport with the file authoring the model.
func drawioAuthor(t *testing.T, importer *view.DrawioImporter, viewName, document string) (*view.DrawioFile, *view.DrawioImport) {
	t.Helper()
	file, err := view.ReadDrawio([]byte(document), viewName)
	if err != nil {
		t.Fatal(err)
	}
	imp, err := importer.Author(file)
	if err != nil {
		t.Fatal(err)
	}
	return file, imp
}

// drawioDelete removes a shape and the lines attached to it, as deleting it in draw.io does.
func drawioDelete(t *testing.T, document string, exported *view.DrawioFile, id string) string {
	t.Helper()
	document = drawioDropCell(t, document, id)
	for i := range exported.Cells {
		if c := &exported.Cells[i]; c.Edge && (c.Source == id || c.Target == id) {
			document = drawioDropCell(t, document, c.ID)
		}
	}
	return document
}

// drawioDraw adds cells to an exported document, as drawing them in draw.io does.
func drawioDraw(document string, cells ...string) string {
	return strings.Replace(document, "</root>", strings.Join(cells, "\n")+"\n</root>", 1)
}

func drawioShapeCell(id, label, parent string) string {
	return `<mxCell id="` + id + `" value="` + label + `" style="rounded=1;html=1;" vertex="1" parent="` + parent + `"><mxGeometry x="400" y="90" width="80" height="40" as="geometry"/></mxCell>`
}

func drawioLineCell(id, label, from, to string) string {
	return `<mxCell id="` + id + `" value="` + label + `" style="html=1;" edge="1" parent="1" source="` + from + `" target="` + to + `"><mxGeometry relative="1" as="geometry"/></mxCell>`
}

// drawioAuthoredFile is the vehicle view's export with a part, a state, a connection and a transition drawn in
// and the spare part deleted with the line that joined it to its owner.
func drawioAuthoredFile(t *testing.T) (Model, *view.DrawioImporter, string) {
	t.Helper()
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	vehicle := drawioCellOf(t, exported, "part def", "Demo::Vehicle")
	engine := drawioCellOf(t, exported, "part", "Demo::Vehicle::engine")
	mode := drawioCellOf(t, exported, "state def", "Demo::Vehicle::Mode")
	on := drawioCellOf(t, exported, "state", "Demo::Vehicle::Mode::on")
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	edited := drawioDraw(drawioDelete(t, document, exported, spare.ID),
		drawioShapeCell("u1", "«part» battery", vehicle.ID),
		drawioShapeCell("u2", "state idle", mode.ID),
		drawioLineCell("u3", "power", "u1", engine.ID),
		drawioLineCell("u4", "", on.ID, "u2"),
	)
	return m, drawioImporter(t, rendering, options), edited
}

func TestDrawioImportLeavesStructureAloneByDefault(t *testing.T) {
	_, importer, edited := drawioAuthoredFile(t)
	_, imp := drawioImport(t, importer, "Demo::vehicleView", edited)
	if imp.Authored || len(imp.Structure) != 0 || imp.Planned() != len(imp.Edits) {
		t.Fatalf("a layout-only import plans structure %v", imp.Structure)
	}
	for _, e := range imp.Edits {
		if e.Kind == view.DrawioEditRename {
			t.Errorf("unexpected edit %+v", e)
		}
	}
	var unknown []string
	for _, c := range imp.Unknown {
		unknown = append(unknown, c.ID)
	}
	if !slices.Equal(unknown, []string{"u1", "u2", "u3", "u4"}) {
		t.Errorf("unknown = %v, want the four drawn cells reported", unknown)
	}
	if !slices.Contains(imp.Deleted, "Demo::Vehicle::spare") {
		t.Errorf("deleted = %v, want the spare reported", imp.Deleted)
	}
	for _, op := range DrawioOperations(imp, false) {
		switch op.Kind {
		case OpAddMember, OpAddConnection, OpAddTransition, OpDelete:
			t.Errorf("a layout-only import makes the structural operation %+v", op)
		}
	}
}

func TestDrawioImportAuthorsShapesLinesAndDeletions(t *testing.T) {
	m, importer, edited := drawioAuthoredFile(t)
	_, imp := drawioAuthor(t, importer, "Demo::vehicleView", edited)
	var planned []string
	for _, s := range imp.Structure {
		planned = append(planned, s.String())
	}
	want := []string{
		"delete Demo::Vehicle::spare",
		"add part battery to Demo::Vehicle",
		"add state idle to Demo::Vehicle::Mode",
		"add connection power from battery to engine in Demo::Vehicle",
		"add transition from on to idle in Demo::Vehicle::Mode",
	}
	if !slices.Equal(planned, want) {
		t.Fatalf("structure = %q, want %q", planned, want)
	}
	if len(imp.Unknown)+len(imp.Deleted)+len(imp.Unmatched) != 0 {
		t.Errorf("authored import still reports unknown %v deleted %v unmatched %v", imp.Unknown, imp.Deleted, imp.Unmatched)
	}
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("apply: %v (notices %q)", err, imp.Notices)
	}
	content := string(res.Content)
	for _, line := range []string{"part battery;", "state idle;", "connection power connect battery to engine;", "transition first on then idle;"} {
		if !strings.Contains(content, line) {
			t.Errorf("authored model lacks %q:\n%s", line, content)
		}
	}
	if strings.Contains(content, "spare") {
		t.Errorf("authored model keeps the deleted spare:\n%s", content)
	}
	// What was authored is what the view now draws: importing its fresh export changes nothing.
	_, redrawn, reoptions := drawioModel(t, content, "Demo::vehicleView")
	document, re := drawioExport(t, redrawn, reoptions)
	drawioCellOf(t, re, "part", "Demo::Vehicle::battery")
	drawioCellOf(t, re, "state", "Demo::Vehicle::Mode::idle")
	_, again := drawioAuthor(t, drawioImporter(t, redrawn, reoptions), "Demo::vehicleView", document)
	if again.Planned() != 0 {
		t.Errorf("the re-export imports %v %v", again.Structure, again.Edits)
	}
}

func TestDrawioImportAuthorsADeletedLine(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	line := drawioFirst(exported, func(c *view.DrawioCell) bool { return c.Edge && c.Kind == "connection" })
	if line == nil {
		t.Fatal("the export draws no connection")
	}
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDropCell(t, document, line.ID))
	if len(imp.Structure) != 1 || imp.Structure[0].Kind != view.DrawioDelete || imp.Structure[0].Target != "Demo::Vehicle::drive" {
		t.Fatalf("structure = %+v notices %q, want the connection deleted", imp.Structure, imp.Notices)
	}
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatal(err)
	}
	if content := string(res.Content); strings.Contains(content, "drive") || !strings.Contains(content, "port shaft;") {
		t.Errorf("model after deleting the line:\n%s", content)
	}
	// A line the declaration of one of its ends states is not a declaration to delete.
	composition := drawioFirst(exported, func(c *view.DrawioCell) bool { return c.Edge && c.Kind == "composition" })
	_, imp = drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDropCell(t, document, composition.ID))
	if len(imp.Structure) != 0 || len(imp.Notices) != 1 || !strings.Contains(imp.Notices[0], "nothing is deleted") {
		t.Errorf("deleting a composition line: structure %v notices %q", imp.Structure, imp.Notices)
	}
}

func TestDrawioImportReportsTheStructureItCannotAuthor(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	vehicle := drawioCellOf(t, exported, "part def", "Demo::Vehicle")
	on := drawioCellOf(t, exported, "state", "Demo::Vehicle::Mode::on")
	edited := drawioDraw(drawioDelete(t, document, exported, on.ID),
		drawioShapeCell("u1", "a remark about the vehicle", vehicle.ID),
		drawioShapeCell("u2", "«widget» thing", vehicle.ID),
		drawioShapeCell("u3", "«part» wheel", vehicle.ID),
		drawioShapeCell("u4", "«part» fine", vehicle.ID),
		drawioLineCell("u5", "", "u4", ""),
		drawioLineCell("u6", "", "u4", vehicle.ID),
	)
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(imp.Structure) != 1 || imp.Structure[0].Name != "fine" {
		t.Errorf("applied structure = %v, want the one legal shape", imp.Structure)
	}
	content := string(res.Content)
	if !strings.Contains(content, "part fine;") || !strings.Contains(content, "state on;") {
		t.Errorf("model:\n%s", content)
	}
	notices := strings.Join(imp.Notices, "\n")
	for _, want := range []string{
		`kind "a remark about the" is not legal`, // free text declares nothing
		`kind "widget" is not legal`,             // no such keyword
		`already declares "wheel"`,               // the name is taken
		"cell u5: a line is imported when",       // a dangling line
		"cell u6: a line is imported between usages one body can refer to; Demo::Vehicle::fine is a definition or package, or is reached through one", // no feature to connect
		"delete Demo::Vehicle::Mode::on: ", // the transition still refers to the state
	} {
		if !strings.Contains(notices, want) {
			t.Errorf("notices lack %q:\n%s", want, notices)
		}
	}
}

func TestDrawioImportAuthorsARetypedCopy(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	object := regexp.MustCompile(`(?s)<object id="` + regexp.QuoteMeta(spare.ID) + `".*?</object>`).FindString(document)
	copied := strings.Replace(object, `id="`+spare.ID+`"`, `id="copy"`, 1)
	// Pasted and left as it is, the copy names the element already drawn: nothing is added.
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDraw(document, copied))
	if len(imp.Structure) != 0 || !slices.Contains(imp.Unmatched, "Demo::Vehicle::spare") {
		t.Fatalf("an unedited copy: structure %v unmatched %v", imp.Structure, imp.Unmatched)
	}
	_, imp = drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDraw(document, strings.Replace(copied, "spare\"", "reserve\"", 1)))
	if len(imp.Structure) != 1 || imp.Structure[0].String() != "add part reserve to Demo::Vehicle" || len(imp.Unmatched) != 0 {
		t.Fatalf("a retyped copy: structure %v unmatched %v notices %q", imp.Structure, imp.Unmatched, imp.Notices)
	}
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Content), "part reserve;") {
		t.Errorf("model:\n%s", res.Content)
	}
}

func TestDrawioImportDropsWhatARefusedShapeHolds(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	vehicle := drawioCellOf(t, exported, "part def", "Demo::Vehicle")
	engine := drawioCellOf(t, exported, "part", "Demo::Vehicle::engine")
	// The drawn wheel takes a name the vehicle already declares: its port and its line are not the existing wheel's.
	edited := drawioDraw(document,
		drawioShapeCell("u1", "«part» wheel", vehicle.ID),
		drawioShapeCell("u2", "«port» axle", "u1"),
		drawioShapeCell("u3", "«part» bolt", "u2"),
		drawioLineCell("u4", "torque", engine.ID, "u1"),
		drawioShapeCell("u5", "«part» seat", vehicle.ID),
	)
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(imp.Structure) != 1 || imp.Structure[0].Name != "seat" {
		t.Errorf("applied structure = %v, want only the seat", imp.Structure)
	}
	content := string(res.Content)
	for _, unwanted := range []string{"axle", "bolt", "torque"} {
		if strings.Contains(content, unwanted) {
			t.Errorf("the model gained %q on the existing wheel:\n%s", unwanted, content)
		}
	}
	notices := strings.Join(imp.Notices, "\n")
	for _, want := range []string{
		`add part wheel to Demo::Vehicle: Demo::Vehicle already declares "wheel"`,
		"add port axle to Demo::Vehicle::wheel: it is drawn in or attached to cell u1, which is not imported",
		"add part bolt to Demo::Vehicle::wheel::axle: it is drawn in or attached to cell u2, which is not imported",
		"add connection torque from engine to wheel in Demo::Vehicle: it is drawn in or attached to cell u1, which is not imported",
	} {
		if !strings.Contains(notices, want) {
			t.Errorf("notices lack %q:\n%s", want, notices)
		}
	}
}

func TestDrawioImportKeepsAReattachedLine(t *testing.T) {
	_, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	line := drawioFirst(exported, func(c *view.DrawioCell) bool { return c.Edge && c.Kind == "connection" })
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	if line == nil {
		t.Fatal("the export draws no connection")
	}
	object := regexp.MustCompile(`(?s)<object id="` + regexp.QuoteMeta(line.ID) + `".*?</object>`).FindString(document)
	moved := strings.Replace(object, `target="`+line.Target+`"`, `target="`+spare.ID+`"`, 1)
	if moved == object {
		t.Fatalf("the connection's cell names no target to move:\n%s", object)
	}
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, strings.Replace(document, object, moved, 1))
	if len(imp.Structure) != 0 {
		t.Errorf("re-attaching a line plans %v", imp.Structure)
	}
	if notices := strings.Join(imp.Notices, "\n"); !strings.Contains(notices, "a re-attached line is not imported, and nothing is deleted") {
		t.Errorf("notices do not say the line is kept:\n%s", notices)
	}
}

func TestDrawioImportSurvivesShapesNestedInACycle(t *testing.T) {
	_, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, _ := drawioExport(t, rendering, options)
	// Cells with no geometry: the reader checks the parents of the cells it places, and these it does not place.
	bare := func(id, label, parent string) string {
		return `<mxCell id="` + id + `" value="` + label + `" style="rounded=1;html=1;" vertex="1" parent="` + parent + `"/>`
	}
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDraw(document, bare("u1", "«part» a", "u2"), bare("u2", "«part» b", "u1")))
	if len(imp.Structure) != 0 || !strings.Contains(strings.Join(imp.Notices, "\n"), "cell u1 (part a)") {
		t.Errorf("shapes that hold each other plan %v, notices %q", imp.Structure, imp.Notices)
	}
}

func TestDrawioImportDeletesNothingAnExportMayHaveOmitted(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	missing := drawioDelete(t, document, exported, spare.ID)
	for name, c := range map[string]struct{ document, notice string }{
		// A file an earlier version wrote, or one whose cells lost the record, names no options.
		"no record": {strings.ReplaceAll(missing, ` render="depth=0"`, ""), "the file does not record the options it was exported with"},
		// A file exported with -render-depth 1 never drew what lies deeper.
		"cut by depth": {strings.ReplaceAll(missing, ` render="depth=0"`, ` render="depth=1"`), `the file was exported with "depth=1" and is imported against the view rendered with "depth=0"`},
	} {
		t.Run(name, func(t *testing.T) {
			if c.document == missing {
				t.Fatal("the export records no render options to change")
			}
			_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDraw(c.document, drawioShapeCell("u1", "«part» seat", drawioCellOf(t, exported, "part def", "Demo::Vehicle").ID)))
			if len(imp.Structure) != 1 || imp.Structure[0].Kind != view.DrawioAddMember {
				t.Fatalf("structure = %v, want the drawn seat alone", imp.Structure)
			}
			if !slices.Contains(imp.Deleted, "Demo::Vehicle::spare") {
				t.Errorf("deleted = %v, want the spare still reported", imp.Deleted)
			}
			if notices := strings.Join(imp.Notices, "\n"); !strings.Contains(notices, c.notice) || !strings.Contains(notices, "nothing is deleted") {
				t.Errorf("notices do not say why nothing is deleted:\n%s", notices)
			}
			res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
			if err != nil {
				t.Fatal(err)
			}
			if content := string(res.Content); !strings.Contains(content, "part spare : Wheel;") || !strings.Contains(content, "part seat;") {
				t.Errorf("model:\n%s", content)
			}
		})
	}
	// An export that drew elements the caller included is not the rendering an import compares against either.
	r, sem := m.resolver()
	viewSym, err := m.viewNamed(0, "Demo::vehicleView", "", "no view")
	if err != nil {
		t.Fatal(err)
	}
	renderer := view.NewRenderer(sem, r, nil)
	renderer.SetIncluded(m.declared("Demo::Engine"))
	including, err := renderer.Render(viewSym)
	if err != nil {
		t.Fatal(err)
	}
	included, err := including.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(included, ` render="depth=0 include=1"`) {
		t.Errorf("an export with an included element does not record it:\n%s", included)
	}
	// The record is of the options that decide what is drawn, the caller's depth among them.
	if !strings.Contains(document, ` render="depth=0"`) {
		t.Errorf("the export does not record its render options on its cells")
	}
}

const drawioTernary = `package Nary {
	part def Hub;
	part def Spoke;
	connection def Triad {
		end hub : Hub [1];
		end left : Spoke [1];
		end right : Spoke [1];
	}
	part def Wheel {
		part hub : Hub;
		part leftSpoke : Spoke;
		part rightSpoke : Spoke;
		connection spokes : Triad connect (hub ::> hub, left ::> leftSpoke, right ::> rightSpoke);
	}
}

package NaryViews {
	private import Views::*;
	private import StandardViewDefinitions::*;

	view wheelLinks : InterconnectionView {
		expose Nary::Wheel;
	}
}
`

func TestDrawioImportKeepsAConnectionOtherLinesStillDraw(t *testing.T) {
	_, rendering, options := drawioModel(t, drawioTernary, "NaryViews::wheelLinks")
	document, exported := drawioExport(t, rendering, options)
	var segments []string
	for i := range exported.Cells {
		if c := &exported.Cells[i]; c.Edge && c.Kind == "connection" {
			segments = append(segments, c.ID)
		}
	}
	if len(segments) != 3 {
		t.Fatalf("the ternary connection is drawn as %d lines, want 3", len(segments))
	}
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDropCell(t, document, segments[0]))
	if len(imp.Structure) != 0 {
		t.Errorf("deleting one of three segments plans %v", imp.Structure)
	}
	if notices := strings.Join(imp.Notices, "\n"); !strings.Contains(notices, "its declaration draws other lines the file kept, so nothing is deleted") {
		t.Errorf("notices do not say the connection is kept:\n%s", notices)
	}
}

func TestDrawioImportReportsALineTheModelDoesNotValidate(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	vehicle := drawioCellOf(t, exported, "part def", "Demo::Vehicle")
	engine := drawioCellOf(t, exported, "part", "Demo::Vehicle::engine")
	wheel := drawioCellOf(t, exported, "part", "Demo::Vehicle::wheel")
	// A flow between two parts names no feature the payload flows from: the editor writes it and the model is not valid.
	edited := drawioDraw(document,
		drawioShapeCell("u1", "«part» seat", vehicle.ID),
		drawioLineCell("u2", "flow f1", engine.ID, wheel.ID),
		drawioShapeCell("u3", "«part» belt", vehicle.ID),
	)
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("one line the model does not validate holds the import back: %v", err)
	}
	content := string(res.Content)
	if !strings.Contains(content, "part seat;") || !strings.Contains(content, "part belt;") || strings.Contains(content, "f1") {
		t.Errorf("model:\n%s", content)
	}
	if notices := strings.Join(imp.Notices, "\n"); !strings.Contains(notices, "not imported: add flow f1 from engine to wheel in Demo::Vehicle: ") {
		t.Errorf("notices do not report the flow:\n%s", notices)
	}
}

func TestDrawioImportReadsALineLeftDanglingAsDeletedWithItsEnd(t *testing.T) {
	_, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	engine := drawioCellOf(t, exported, "part", "Demo::Vehicle::engine")
	wheel := drawioCellOf(t, exported, "part", "Demo::Vehicle::wheel")
	// draw.io deletes the shape and leaves the line that joined it to its owner with a loose end.
	edited := drawioDropCell(t, document, spare.ID)
	loose := strings.ReplaceAll(strings.ReplaceAll(edited, ` target="`+spare.ID+`"`, ""), ` source="`+spare.ID+`"`, "")
	if loose == edited {
		t.Fatal("no line of the export ends at the spare")
	}
	label := `<mxCell id="u2" value="power" style="edgeLabel;html=1;" vertex="1" connectable="0" parent="u1"><mxGeometry relative="1" as="geometry"/></mxCell>`
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDraw(loose, drawioLineCell("u1", "", engine.ID, wheel.ID), label))
	var planned []string
	for _, s := range imp.Structure {
		planned = append(planned, s.String())
	}
	if want := []string{"delete Demo::Vehicle::spare", "add connection power from engine to wheel in Demo::Vehicle"}; !slices.Equal(planned, want) {
		t.Fatalf("structure = %q, want %q", planned, want)
	}
	if notices := strings.Join(imp.Notices, "\n"); strings.Contains(notices, "re-attached") || strings.Contains(notices, "nothing is deleted") {
		t.Errorf("the notices contradict the deletion:\n%s", notices)
	}
	if len(imp.Unknown) != 0 {
		t.Errorf("unknown = %v, want the label of the authored line covered by it", imp.Unknown)
	}
	if len(imp.Unmatched) != 0 {
		t.Errorf("unmatched = %q, want the loose line covered by the deletion of its end", imp.Unmatched)
	}
}

func TestDrawioImportAuthorsAPastedCopyBesideItsOriginal(t *testing.T) {
	_, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	object := regexp.MustCompile(`(?s)<object id="` + regexp.QuoteMeta(spare.ID) + `".*?</object>`).FindString(document)
	// draw.io pastes onto the page's layer, whatever the copy is dropped on.
	pasted := regexp.MustCompile(` parent="[^"]*"`).ReplaceAllString(strings.Replace(strings.Replace(object, `id="`+spare.ID+`"`, `id="copy"`, 1), "spare\"", "reserve\"", 1), ` parent="1"`)
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDraw(document, pasted))
	if len(imp.Structure) != 1 || imp.Structure[0].String() != "add part reserve to Demo::Vehicle" {
		t.Fatalf("structure = %v notices %q, want the copy declared beside the spare", imp.Structure, imp.Notices)
	}
}

func TestDrawioImportPlacesWhatItAuthorsInAViewThatPlacesItsNodes(t *testing.T) {
	m, importer, edited := drawioAuthoredFile(t)
	// The file also moves the engine, so the import places every node: what it authors must be placed with them.
	geometry := regexp.MustCompile(`(fqn="Demo::Vehicle::engine"[^>]*>\s*<mxCell [^>]*>\s*<mxGeometry x=")([^"]*)(")`)
	moved := geometry.ReplaceAllStringFunc(edited, func(match string) string {
		parts := geometry.FindStringSubmatch(match)
		x, _ := strconv.ParseFloat(parts[2], 64)
		return parts[1] + strconv.FormatFloat(x+30, 'f', -1, 64) + parts[3]
	})
	if moved == edited {
		t.Fatalf("the engine's cell has no geometry to move:\n%s", edited)
	}
	file, imp := drawioAuthor(t, importer, "Demo::vehicleView", moved)
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("apply: %v (notices %q)", err, imp.Notices)
	}
	content := string(res.Content)
	for _, placed := range []string{"Layout about Demo::Vehicle::battery", "Layout about Demo::Vehicle::Mode::idle"} {
		if !strings.Contains(content, placed) {
			t.Errorf("the authored model lacks %q:\n%s", placed, content)
		}
	}
	// The view draws them as the file did: shapes and lines, not rows of a compartment.
	_, redrawn, reoptions := drawioModel(t, content, "Demo::vehicleView")
	_, re := drawioExport(t, redrawn, reoptions)
	for cell, fqn := range map[string]string{"u1": "Demo::Vehicle::battery", "u2": "Demo::Vehicle::Mode::idle"} {
		drawn, redrawn := file.Cell(cell), drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == fqn })
		if redrawn == nil {
			t.Errorf("%s is not redrawn as a shape", fqn)
		} else if redrawn.Geometry != drawn.Geometry {
			t.Errorf("%s is redrawn at %+v, want %+v where the file drew it", fqn, redrawn.Geometry, drawn.Geometry)
		}
	}
	battery, engine := drawioCellOf(t, re, "part", "Demo::Vehicle::battery"), drawioCellOf(t, re, "part", "Demo::Vehicle::engine")
	if drawioFirst(re, func(c *view.DrawioCell) bool {
		return c.Edge && c.Kind == "connection" && c.Source == battery.ID && c.Target == engine.ID
	}) == nil {
		t.Errorf("the power connection is not redrawn as a line")
	}
}

func TestDrawioImportKeepsALineReattachedFromADeletedEnd(t *testing.T) {
	_, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	line := drawioFirst(exported, func(c *view.DrawioCell) bool { return c.Edge && c.Kind == "connection" })
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	if line == nil {
		t.Fatal("the export draws no connection")
	}
	object := regexp.MustCompile(`(?s)<object id="` + regexp.QuoteMeta(line.ID) + `".*?</object>`).FindString(document)
	moved := strings.Replace(object, `target="`+line.Target+`"`, `target="`+spare.ID+`"`, 1)
	if moved == object {
		t.Fatalf("the connection's cell names no target to move:\n%s", object)
	}
	// The line is drawn to the spare and the end it left is deleted: it joins two cells, so it is no loose line.
	edited := drawioDropCell(t, strings.Replace(document, object, moved, 1), line.Target)
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, edited)
	for _, s := range imp.Structure {
		if s.Kind == view.DrawioDelete && s.Target == "Demo::Vehicle::drive" {
			t.Errorf("a line re-attached from a deleted end plans %v", s)
		}
	}
	if notices := strings.Join(imp.Notices, "\n"); !strings.Contains(notices, "a re-attached line is not imported, and nothing is deleted") {
		t.Errorf("notices do not say the line is kept:\n%s", notices)
	}
}

func TestDrawioImportPlacesNothingForARefusedShape(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	vehicle := drawioCellOf(t, exported, "part def", "Demo::Vehicle")
	edited := drawioDraw(document, drawioShapeCell("u1", "«part» wheel", vehicle.ID))
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, edited)
	applied := false
	_, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) {
		res, err := Apply(m, ops)
		applied = applied || err == nil
		return res, err
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied || imp.Planned() != 0 {
		t.Errorf("a file whose one new shape is refused still plans %v", imp.Edits)
	}
}

func TestDrawioImportAuthorsAShapeTheViewDoesNotDraw(t *testing.T) {
	const source = `package Demo {
	part def Wheel;
	part def Vehicle {
		part wheel : Wheel;
	}
	view vehicleView {
		expose Vehicle;
		expose Wheel;
	}
}
`
	m, rendering, options := drawioModel(t, source, "Demo::vehicleView")
	document, _ := drawioExport(t, rendering, options)
	// The view exposes its elements by name, so it does not draw a definition added beside them.
	edited := drawioDraw(document, drawioShapeCell("u1", "«part def» Battery", "1"), drawioShapeCell("u2", "«part» seat", drawioCellOf(t, mustDrawio(t, document, rendering.View), "part def", "Demo::Vehicle").ID))
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("apply: %v (notices %q)", err, imp.Notices)
	}
	content := string(res.Content)
	for _, want := range []string{"part def Battery;", "part seat;"} {
		if !strings.Contains(content, want) {
			t.Errorf("the authored model lacks %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "Layout about Demo::Battery") {
		t.Errorf("the model places Battery in a view that does not draw it:\n%s", content)
	}
	if notices := strings.Join(imp.Notices, "\n"); !strings.Contains(notices, "Demo::Battery is not placed") {
		t.Errorf("notices do not say Battery is left unplaced:\n%s", notices)
	}
}

func mustDrawio(t *testing.T, document, viewName string) *view.DrawioFile {
	t.Helper()
	file, err := view.ReadDrawio([]byte(document), viewName)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestDrawioImportAuthorsInTheFileThatDeclaresTheOwner(t *testing.T) {
	const parts = `package Parts {
	part def Engine;
	part def Vehicle {
		part engine : Engine;
	}
}
`
	const views = `package Views {
	private import Parts::*;
	view vehicleView {
		expose Parts::Vehicle::**;
	}
}
`
	m, rendering, options := drawioModelOf(t, loadEditableWorkspace(t, "views.sysml", views, map[string]string{"parts.sysml": parts}), "Views::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	vehicle := drawioCellOf(t, exported, "part def", "Parts::Vehicle")
	engine := drawioCellOf(t, exported, "part", "Parts::Vehicle::engine")
	edited := drawioDraw(document,
		drawioShapeCell("u1", "«part» battery", vehicle.ID),
		drawioLineCell("u2", "power", "u1", engine.ID),
	)
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("apply: %v (notices %q)", err, imp.Notices)
	}
	if len(imp.Structure) != 2 || res == nil {
		t.Fatalf("applied structure = %v (notices %q), want the battery and its line", imp.Structure, imp.Notices)
	}
	if len(res.Others) != 1 || res.Others[0].Name != "parts.sysml" {
		t.Fatalf("rewritten documents = %+v, want parts.sysml", res.Others)
	}
	other := string(res.Others[0].Content)
	for _, want := range []string{"\t\tpart battery;\n", "\t\tconnection power connect battery to engine;\n"} {
		if !strings.Contains(other, want) {
			t.Errorf("parts.sysml lacks %q:\n%s", want, other)
		}
	}
	if own := string(res.Content); strings.Contains(own, "part battery") || strings.Contains(own, "connection power") {
		t.Errorf("the declarations were written beside the view:\n%s", own)
	}
}

func TestDrawioImportDeletesEveryCellOfAFreshExport(t *testing.T) {
	const source = `package Demo {
	part def Wheel;
	view wheelView {
		expose Wheel;
	}
}
`
	_, rendering, options := drawioModel(t, source, "Demo::wheelView")
	document, exported := drawioExport(t, rendering, options)
	wheel := drawioCellOf(t, exported, "part def", "Demo::Wheel")
	// No semantic cell is left to carry the record of the export's options: the page carries it too.
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, drawioDelete(t, document, exported, wheel.ID))
	if len(imp.Structure) != 1 || imp.Structure[0].Kind != view.DrawioDelete || imp.Structure[0].Target != "Demo::Wheel" {
		t.Errorf("structure = %v (notices %q), want the wheel deleted", imp.Structure, imp.Notices)
	}
	// A file that records nothing still deletes nothing.
	legacy := regexp.MustCompile(` render="[^"]*"`).ReplaceAllString(drawioDelete(t, document, exported, wheel.ID), "")
	_, imp = drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, legacy)
	if len(imp.Structure) != 0 || !strings.Contains(strings.Join(imp.Notices, "\n"), "nothing is deleted") {
		t.Errorf("a file with no record plans %v (notices %q)", imp.Structure, imp.Notices)
	}
}

func TestDrawioImportDeletesFromAnExportWhoseIncludeDrewNothingMore(t *testing.T) {
	const source = `package Demo {
	part def Wheel;
	part def Vehicle {
		part wheel : Wheel;
		part spare : Wheel;
	}
	view vehicleView {
		expose Vehicle;
	}
}
`
	m := loadContent(t, "model.sysml", source)
	_, plain, options := drawioModelOf(t, m, "Demo::vehicleView")
	r, sem := m.resolver()
	viewSym, err := m.viewNamed(0, "Demo::vehicleView", "", "no view")
	if err != nil {
		t.Fatal(err)
	}
	wheel := m.declared("Demo::Vehicle::wheel")
	if len(wheel) != 1 {
		t.Fatalf("wheel declarations = %d", len(wheel))
	}
	// The include names a part the view already draws under its owner: the export draws the cells it would without.
	renderer := view.NewRenderer(sem, r, nil)
	renderer.SetIncluded(wheel)
	including, err := renderer.Render(viewSym)
	if err != nil {
		t.Fatal(err)
	}
	document, exported := drawioExport(t, including, options)
	record := regexp.MustCompile(` render="[^"]*"`)
	if without, _ := drawioExport(t, plain, options); record.ReplaceAllString(document, "") != record.ReplaceAllString(without, "") {
		t.Fatalf("the include changed the cells of the export:\n%s\nwithout it:\n%s", document, without)
	}
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	_, imp := drawioAuthor(t, drawioImporter(t, plain, options), plain.View, drawioDelete(t, document, exported, spare.ID))
	if len(imp.Structure) != 1 || imp.Structure[0].Target != "Demo::Vehicle::spare" {
		t.Errorf("structure = %v (notices %q), want the spare deleted", imp.Structure, imp.Notices)
	}
}

func TestDrawioImportPinsNothingForAShapeTheViewDoesNotDraw(t *testing.T) {
	const source = `package Demo {
	part def Wheel;
	part def Vehicle {
		part wheel : Wheel;
	}
	view vehicleView {
		expose Vehicle;
		expose Wheel;
	}
}
`
	m, rendering, options := drawioModel(t, source, "Demo::vehicleView")
	document, _ := drawioExport(t, rendering, options)
	edited := drawioDraw(document, drawioShapeCell("u1", "«part def» Battery", "1"))
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("apply: %v (notices %q)", err, imp.Notices)
	}
	content := string(res.Content)
	if !strings.Contains(content, "part def Battery;") {
		t.Errorf("the authored model lacks Battery:\n%s", content)
	}
	// The file moved nothing: the nodes placed only to keep Battery company stay laid out automatically.
	if strings.Contains(content, "Layout") {
		t.Errorf("the model pins nodes the file did not move:\n%s", content)
	}
}

func TestDrawioImportDeletesNothingFromAnEmptiedPageOfAnotherView(t *testing.T) {
	const source = `package Demo {
	part def Wheel;
	part def Vehicle;
	view wheelView {
		expose Wheel;
	}
	view vehicleView {
		expose Vehicle;
	}
}
`
	_, rendering, options := drawioModel(t, source, "Demo::wheelView")
	document, exported := drawioExport(t, rendering, options)
	emptied := drawioDelete(t, document, exported, drawioCellOf(t, exported, "part def", "Demo::Wheel").ID)
	// The page name is all that names the view once the cells are gone, and anyone can retype it.
	renamed := strings.ReplaceAll(emptied, `name="Demo::wheelView"`, `name="Demo::vehicleView"`)
	if renamed == emptied {
		t.Fatalf("the page is not named after its view:\n%s", emptied)
	}
	var mismatch *view.DrawioViewError
	if file, err := view.ReadDrawioAuthoring([]byte(renamed), "Demo::vehicleView"); !errors.As(err, &mismatch) {
		t.Errorf("a page emptied for another view reads as %v (error %v), want it refused as no page of the view", file, err)
	}
	// Read for whatever view it holds, it is still the view it was exported from.
	file, err := view.ReadDrawioAuthoring([]byte(renamed), "")
	if err != nil || file.View != "Demo::wheelView" {
		t.Errorf("the renamed page reads as %v (error %v), want Demo::wheelView", file, err)
	}
}

func TestDrawioImportReadsARenamedEmptyPageByItsNameByDefault(t *testing.T) {
	const source = `package Demo {
	part def Wheel;
	part def Vehicle;
	view wheelView {
		expose Wheel;
	}
	view vehicleView {
		expose Vehicle;
	}
}
`
	_, rendering, options := drawioModel(t, source, "Demo::wheelView")
	document, exported := drawioExport(t, rendering, options)
	emptied := drawioDelete(t, document, exported, drawioCellOf(t, exported, "part def", "Demo::Wheel").ID)
	renamed := strings.ReplaceAll(emptied, `name="Demo::wheelView"`, `name="Demo::vehicleView"`)
	// The layout-only import reads the page as it did before the root cell recorded a view: by its name.
	for _, selector := range []string{"Demo::vehicleView", ""} {
		file, err := view.ReadDrawio([]byte(renamed), selector)
		if err != nil || file.View != "Demo::vehicleView" {
			t.Errorf("selected with %q, the renamed page reads as %v (error %v), want Demo::vehicleView", selector, file, err)
		}
	}
}

func TestDrawioExportRecordsAnIncludeThatDrawsOnlyALine(t *testing.T) {
	const source = `package Demo {
	part def Wheel;
	part def Vehicle {
		part front : Wheel;
		part rear : Wheel;
		connection axle connect front to rear;
	}
	view vehicleView {
		expose Vehicle;
	}
}
`
	m := loadContent(t, "model.sysml", source)
	_, plain, options := drawioModelOf(t, m, "Demo::vehicleView")
	r, sem := m.resolver()
	viewSym, err := m.viewNamed(0, "Demo::vehicleView", "", "no view")
	if err != nil {
		t.Fatal(err)
	}
	renderer := view.NewRenderer(sem, r, nil)
	renderer.SetIncluded(m.declared("Demo::Vehicle::axle"))
	including, err := renderer.Render(viewSym)
	if err != nil {
		t.Fatal(err)
	}
	document, _ := drawioExport(t, including, options)
	without, _ := drawioExport(t, plain, options)
	record := regexp.MustCompile(` render="[^"]*"`)
	if record.ReplaceAllString(document, "") == record.ReplaceAllString(without, "") {
		t.Fatal("the include draws nothing in this view")
	}
	if !strings.Contains(document, "include=1") {
		t.Errorf("an export the include changed does not record it:\n%s", document)
	}
}

func TestDrawioImportDeletesFromAnExportWhoseIncludeIsALineTheViewDraws(t *testing.T) {
	const source = `package Demo {
	private import Views::*;
	part def Wheel;
	part def Vehicle {
		part front : Wheel;
		part rear : Wheel;
		part spare : Wheel;
		connection axle connect front to rear;
	}
	view vehicleView {
		expose Vehicle;
		render asInterconnectionDiagram;
	}
}
`
	m := loadContent(t, "model.sysml", source)
	_, plain, options := drawioModelOf(t, m, "Demo::vehicleView")
	r, sem := m.resolver()
	viewSym, err := m.viewNamed(0, "Demo::vehicleView", "", "no view")
	if err != nil {
		t.Fatal(err)
	}
	// The include names a connection the view already draws as a line: the export draws the cells it would without.
	renderer := view.NewRenderer(sem, r, nil)
	renderer.SetIncluded(m.declared("Demo::Vehicle::axle"))
	including, err := renderer.Render(viewSym)
	if err != nil {
		t.Fatal(err)
	}
	document, exported := drawioExport(t, including, options)
	record := regexp.MustCompile(` render="[^"]*"`)
	if without, _ := drawioExport(t, plain, options); record.ReplaceAllString(document, "") != record.ReplaceAllString(without, "") {
		t.Fatalf("the include changed the cells of the export:\n%s\nwithout it:\n%s", document, without)
	}
	if !strings.Contains(document, "axle") {
		t.Fatalf("the view does not draw the connection:\n%s", document)
	}
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	_, imp := drawioAuthor(t, drawioImporter(t, plain, options), plain.View, drawioDelete(t, document, exported, spare.ID))
	if len(imp.Structure) != 1 || imp.Structure[0].Target != "Demo::Vehicle::spare" {
		t.Errorf("structure = %v (notices %q), want the spare deleted", imp.Structure, imp.Notices)
	}
}

func TestDrawioImportDeletesFromAnExportWhoseIncludeDrewOnlyANotice(t *testing.T) {
	const source = `package Demo {
	private import Views::*;
	part def Wheel;
	part def Vehicle {
		part front : Wheel;
		part rear : Wheel;
		part spare : Wheel;
		connection axle connect front to rear;
	}
	view vehicleView {
		expose Vehicle::front;
		expose Vehicle::spare;
		render asInterconnectionDiagram;
	}
}
`
	m := loadContent(t, "model.sysml", source)
	_, plain, options := drawioModelOf(t, m, "Demo::vehicleView")
	r, sem := m.resolver()
	viewSym, err := m.viewNamed(0, "Demo::vehicleView", "", "no view")
	if err != nil {
		t.Fatal(err)
	}
	// The include names a connection with an end the view does not expose: it draws no line, and says so.
	renderer := view.NewRenderer(sem, r, nil)
	renderer.SetIncluded(m.declared("Demo::Vehicle::axle"))
	including, err := renderer.Render(viewSym)
	if err != nil {
		t.Fatal(err)
	}
	document, exported := drawioExport(t, including, options)
	record := regexp.MustCompile(` render="[^"]*"|<!-- notice: [^\n]*\n`)
	if without, _ := drawioExport(t, plain, options); record.ReplaceAllString(document, "") != record.ReplaceAllString(without, "") {
		t.Fatalf("the include changed the cells of the export:\n%s\nwithout it:\n%s", document, without)
	}
	if len(including.Notices) == len(plain.Notices) {
		t.Fatalf("the include is not reported: %q", including.Notices)
	}
	spare := drawioCellOf(t, exported, "part", "Demo::Vehicle::spare")
	_, imp := drawioAuthor(t, drawioImporter(t, plain, options), plain.View, drawioDelete(t, document, exported, spare.ID))
	if len(imp.Structure) != 1 || imp.Structure[0].Target != "Demo::Vehicle::spare" {
		t.Errorf("structure = %v (notices %q), want the spare deleted", imp.Structure, imp.Notices)
	}
}

func TestDrawioImportPlacesNothingForTwoRefusedShapes(t *testing.T) {
	m, rendering, options := drawioModel(t, drawioAuthored, "Demo::vehicleView")
	document, exported := drawioExport(t, rendering, options)
	vehicle := drawioCellOf(t, exported, "part def", "Demo::Vehicle")
	edited := drawioDraw(document, drawioShapeCell("u1", "part wheel", vehicle.ID), drawioShapeCell("u2", "part engine", vehicle.ID))
	_, imp := drawioAuthor(t, drawioImporter(t, rendering, options), rendering.View, edited)
	applied := false
	_, err := ImportDrawio(imp, false, func(ops []Operation) (*Result, error) {
		res, err := Apply(m, ops)
		applied = applied || err == nil
		return res, err
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied || imp.Planned() != 0 {
		t.Errorf("a file whose two new shapes are refused still plans %v (notices %q)", imp.Edits, imp.Notices)
	}
}
