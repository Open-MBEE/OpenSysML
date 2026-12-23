package view

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// drawioGoldenImport imports a draw.io document back against the rendering
// its golden case was exported from.
func drawioGoldenImport(t *testing.T, c struct {
	name string
	file string
	view string
	kind Kind
}, document string) *DrawioImport {
	t.Helper()
	rendering, options := renderWithSites(t, c.file, c.view)
	file, err := ReadDrawio([]byte(document), c.view)
	if err != nil {
		t.Fatalf("read %s: %v", c.name, err)
	}
	imp, err := rendering.ImportDrawio(file, options)
	if err != nil {
		t.Fatalf("import %s: %v", c.name, err)
	}
	return imp
}

// TestDrawioImportUntouchedGoldenIsNoEdit is the round trip's contract: a file
// the writer emitted, imported as is, changes nothing and reports nothing.
func TestDrawioImportUntouchedGoldenIsNoEdit(t *testing.T) {
	for _, c := range plantumlGoldenCases {
		if !c.kind.SupportsForm(FormDrawio) {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			golden, err := os.ReadFile(filepath.Join("testdata", c.name+".drawio.golden"))
			if err != nil {
				t.Fatal(err)
			}
			imp := drawioGoldenImport(t, c, string(golden))
			if len(imp.Edits) != 0 {
				t.Errorf("edits = %+v, want none", imp.Edits)
			}
			if len(imp.Unmatched)+len(imp.Unknown)+len(imp.Deleted)+len(imp.Notices) != 0 {
				t.Errorf("unmatched %v unknown %d deleted %v notices %v, want nothing reported", imp.Unmatched, len(imp.Unknown), imp.Deleted, imp.Notices)
			}
		})
	}
}

func TestDrawioImportUntouchedPrePolishExportIsNoEdit(t *testing.T) {
	c := struct {
		name, file, view string
		kind             Kind
	}{"typed-action", "typed-behavior.sysml", "TypedViews::cycleView", KindAction}
	document, err := os.ReadFile(filepath.Join("testdata", "typed-action.pre-polish.drawio"))
	if err != nil {
		t.Fatal(err)
	}
	imp := drawioGoldenImport(t, c, string(document))
	for _, edit := range imp.Edits {
		t.Errorf("unexpected %s edit on %s: %+v", edit.Kind, edit.Cell, edit.Route)
	}
	edited := mutateCell(t, string(document), "e0", func(cell string) string {
		return strings.ReplaceAll(cell, `x="111"`, `x="113"`)
	})
	edit := onlyEdit(t, drawioGoldenImport(t, c, edited), DrawioEditRoute)
	want := []semantics.Waypoint{{X: 113, Y: 152}, {X: 113, Y: 151}}
	if edit.Route == nil || !reflect.DeepEqual(edit.Route.Points, want) {
		t.Errorf("route = %+v, want %v", edit.Route, want)
	}
}

// layoutCase is the placed interconnection view with a Layout, a Route, a
// Canvas, a Style, a note and a picture: every annotation the import writes.
var layoutCase = plantumlGoldenCases[7]

// drawioCellXML is the <mxCell> of the cell id, with its geometry.
func drawioCellXML(t *testing.T, document, id string) (whole, inner string) {
	t.Helper()
	re := regexp.MustCompile(`(?s)<object id="` + regexp.QuoteMeta(id) + `"[^>]*>\s*(<mxCell.*?</mxCell>)\s*</object>|<mxCell id="` + regexp.QuoteMeta(id) + `".*?(?:</mxCell>|/>)`)
	m := re.FindStringSubmatch(document)
	if m == nil {
		t.Fatalf("no cell %s in the document", id)
	}
	if m[1] != "" {
		return m[0], m[1]
	}
	return m[0], m[0]
}

// mutateCell rewrites the cell id's <mxCell> through edit.
func mutateCell(t *testing.T, document, id string, edit func(cell string) string) string {
	t.Helper()
	whole, inner := drawioCellXML(t, document, id)
	edited := strings.Replace(whole, inner, edit(inner), 1)
	if edited == whole {
		t.Fatalf("mutation of %s changed nothing", id)
	}
	return strings.Replace(document, whole, edited, 1)
}

// setGeometryAttr sets one attribute of the cell's own mxGeometry.
func setGeometryAttr(t *testing.T, cell, name, value string) string {
	t.Helper()
	re := regexp.MustCompile(`<mxGeometry\b[^>]*`)
	loc := re.FindStringIndex(cell)
	if loc == nil {
		t.Fatalf("no geometry in %s", cell)
	}
	geometry := cell[loc[0]:loc[1]]
	attr := regexp.MustCompile(` ` + name + `="[^"]*"`)
	if attr.MatchString(geometry) {
		geometry = attr.ReplaceAllString(geometry, ` `+name+`="`+value+`"`)
	} else {
		geometry = strings.Replace(geometry, "<mxGeometry", `<mxGeometry `+name+`="`+value+`"`, 1)
	}
	return cell[:loc[0]] + geometry + cell[loc[1]:]
}

// editOf is the one edit of kind on the cell; a container the model does not
// place is pinned beside a moved child, so other Layouts may accompany it.
func editOf(t *testing.T, imp *DrawioImport, kind DrawioEditKind, cell string) DrawioEdit {
	t.Helper()
	var found *DrawioEdit
	for i := range imp.Edits {
		e := &imp.Edits[i]
		if e.Kind != kind {
			t.Fatalf("edit %+v, want only %s edits", *e, kind)
		}
		if e.Cell == cell {
			if found != nil {
				t.Fatalf("two %s edits of %s", kind, cell)
			}
			found = e
		}
	}
	if found == nil {
		t.Fatalf("edits = %+v, want a %s of %s", imp.Edits, kind, cell)
	}
	return *found
}

func onlyEdit(t *testing.T, imp *DrawioImport, kind DrawioEditKind) DrawioEdit {
	t.Helper()
	if len(imp.Edits) != 1 {
		t.Fatalf("edits = %+v, want one %s", imp.Edits, kind)
	}
	if imp.Edits[0].Kind != kind {
		t.Fatalf("edit kind = %s, want %s", imp.Edits[0].Kind, kind)
	}
	return imp.Edits[0]
}

func TestDrawioImportMovedNodeIsALayout(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	document := mutateCell(t, string(golden), "n2", func(cell string) string {
		return setGeometryAttr(t, setGeometryAttr(t, cell, "x", "533"), "y", "71.5")
	})
	edit := editOf(t, drawioGoldenImport(t, layoutCase, document), DrawioEditLayout, "n2")
	// The tank's cell is relative to the loop's; a Layout states absolute coordinates.
	exported, err := ReadDrawio(golden, layoutCase.view)
	if err != nil {
		t.Fatal(err)
	}
	loop := exported.Cell("n0").Geometry
	if edit.FQN != "Plant::Loop::tank" || edit.Layout.X != loop.X+533 || edit.Layout.Y != loop.Y+71.5 || edit.Layout.Collapsed {
		t.Errorf("layout = %s %+v", edit.FQN, edit.Layout)
	}
	if edit.Origin.Doc != "layout.sysml" {
		t.Errorf("origin = %+v, want the tank's declaration", edit.Origin)
	}
}

func TestDrawioImportMoveWithinToleranceIsNoEdit(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	_, inner := drawioCellXML(t, string(golden), "n2")
	x := regexp.MustCompile(`<mxGeometry x="([\d.]+)"`).FindStringSubmatch(inner)
	if x == nil {
		t.Fatalf("tank has no x: %s", inner)
	}
	document := mutateCell(t, string(golden), "n2", func(cell string) string {
		return setGeometryAttr(t, cell, "x", x[1]+".4")
	})
	if imp := drawioGoldenImport(t, layoutCase, document); len(imp.Edits) != 0 {
		t.Errorf("edits = %+v, want none for a move under half a pixel", imp.Edits)
	}
}

func TestDrawioImportResizedNodeKeepsItsSize(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	document := mutateCell(t, string(golden), "n2", func(cell string) string {
		return setGeometryAttr(t, cell, "width", "260")
	})
	edit := editOf(t, drawioGoldenImport(t, layoutCase, document), DrawioEditLayout, "n2")
	if !edit.Layout.HasSize || edit.Layout.Width != 260 || edit.Layout.Height == 0 {
		t.Errorf("layout = %+v, want width 260 with the height kept", edit.Layout)
	}
}

func TestDrawioImportNestedChildResolvesAbsoluteCoordinates(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	file, err := ReadDrawio(golden, layoutCase.view)
	if err != nil {
		t.Fatal(err)
	}
	loop, pump := file.Cell("n0"), file.Cell("n1")
	if loop == nil || pump == nil || pump.Parent != "n0" {
		t.Fatalf("pump is not drawn inside the loop: %+v", pump)
	}
	_, inner := drawioCellXML(t, string(golden), "n1")
	rel := regexp.MustCompile(`<mxGeometry x="([\d.]+)" y="([\d.]+)"`).FindStringSubmatch(inner)
	if rel == nil {
		t.Fatalf("pump has no relative geometry: %s", inner)
	}
	x, _ := strconv.ParseFloat(rel[1], 64)
	y, _ := strconv.ParseFloat(rel[2], 64)
	if pump.Geometry.X != loop.Geometry.X+x || pump.Geometry.Y != loop.Geometry.Y+y {
		t.Errorf("pump at %+v, want the loop's %+v offset by (%v, %v)", pump.Geometry, loop.Geometry, x, y)
	}
	port := file.Cell("n1:n1.0")
	if port == nil || !port.Relative || port.Parent != pump.ID {
		t.Fatalf("port = %+v, want the pump's relative port", port)
	}
	if want := pump.Geometry.X + 0.5*pump.Geometry.Width + port.Offset.X; port.Geometry.X != want || port.Offset.X == 0 {
		t.Errorf("port at x=%v, want %v: its fraction of the pump's width plus its offset", port.Geometry.X, want)
	}
}

func TestDrawioImportReroutedEdgeIsARoute(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	document := mutateCell(t, string(golden), "e0", func(cell string) string {
		return regexp.MustCompile(`(?s)<Array as="points">.*?</Array>`).ReplaceAllString(cell,
			`<Array as="points"><mxPoint x="300" y="40"/><mxPoint x="420" y="40"/></Array>`)
	})
	edit := onlyEdit(t, drawioGoldenImport(t, layoutCase, document), DrawioEditRoute)
	want := []semantics.Waypoint{{X: 300, Y: 40}, {X: 420, Y: 40}}
	if edit.Route == nil || len(edit.Route.Points) != 2 || edit.Route.Points[0] != want[0] || edit.Route.Points[1] != want[1] {
		t.Errorf("route = %+v, want %v", edit.Route, want)
	}
	if edit.Edge == nil || edit.Edge.From != "Plant::Pump::outlet" || edit.Edge.To != "Plant::Tank::inlet" {
		t.Errorf("edge key = %+v", edit.Edge)
	}
}

// A port dragged onto another node stays on its owner; the move is a notice.
func TestDrawioImportReparentedPortIsANotice(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	document := mutateCell(t, string(golden), "n1:n1.0", func(cell string) string {
		return strings.Replace(cell, `parent="n1"`, `parent="n0"`, 1)
	})
	imp := drawioGoldenImport(t, layoutCase, document)
	if len(imp.Edits) != 0 || len(imp.Notices) != 1 || !strings.Contains(imp.Notices[0], "Plant::Pump::outlet: a port was moved to another cell") {
		t.Errorf("edits %+v, notices %q; want one notice of the moved port and no edit", imp.Edits, imp.Notices)
	}
}

func TestDrawioImportStraightenedEdgeClearsItsRoute(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	document := mutateCell(t, string(golden), "e0", func(cell string) string {
		return regexp.MustCompile(`(?s)<Array as="points">.*?</Array>`).ReplaceAllString(cell, "")
	})
	if edit := onlyEdit(t, drawioGoldenImport(t, layoutCase, document), DrawioEditRoute); edit.Route != nil {
		t.Errorf("route = %+v, want nil to clear", edit.Route)
	}
}

func TestDrawioImportRecolouredNodeIsAStyle(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	document := mutateCell(t, string(golden), "n2", func(cell string) string {
		return strings.Replace(cell, `style="rounded=1;`, `style="rounded=1;fillColor=#ffcc00;`, 1)
	})
	edit := onlyEdit(t, drawioGoldenImport(t, layoutCase, document), DrawioEditStyle)
	if edit.Style == nil || edit.Style.Fill != "#FFCC00" {
		t.Errorf("style = %+v, want fill #FFCC00", edit.Style)
	}
}

func TestDrawioImportResizedPageIsACanvas(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	document := strings.Replace(string(golden), `pageWidth="1200" pageHeight="800"`, `pageWidth="1400" pageHeight="900"`, 1)
	edit := onlyEdit(t, drawioGoldenImport(t, layoutCase, document), DrawioEditCanvas)
	if edit.Canvas == nil || edit.Canvas.Width != 1400 || edit.Canvas.Height != 900 || edit.Canvas.Unit != "px" {
		t.Errorf("canvas = %+v", edit.Canvas)
	}
}

func TestDrawioImportMovedNoteIsANote(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	document := mutateCell(t, string(golden), "note0", func(cell string) string {
		return setGeometryAttr(t, cell, "y", "333")
	})
	edit := onlyEdit(t, drawioGoldenImport(t, layoutCase, document), DrawioEditNote)
	if edit.Note == nil || edit.Note.Y != 333 || edit.Note.Text == "" || edit.Origin.Doc == "" {
		t.Errorf("note = %+v at %+v", edit.Note, edit.Origin)
	}
}

func TestDrawioImportMovedPictureIsAPicture(t *testing.T) {
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local.png"), imageData.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	origin := Origin{Doc: "pictured.sysml", Span: source.Span{Offset: 7, Len: 40}}
	rendering := &Rendering{View: "Views::pictured", Kind: KindTree, Roots: []*Node{{ID: "n", Kind: "part", Name: "part"}},
		Pictures: []Picture{
			{Location: "local.png", Dir: dir, X: 10, Y: 20, Width: 40, Height: 30},
			{Location: "local.png", Dir: dir, X: 60, Y: 20, Width: 40, Height: 30, Above: true, Origin: origin},
		}}
	exported, err := rendering.Drawio()
	if err != nil {
		t.Fatal(err)
	}
	document := mutateCell(t, exported, "picture1", func(cell string) string {
		return setGeometryAttr(t, cell, "x", "715")
	})
	file, err := ReadDrawio([]byte(document), "")
	if err != nil {
		t.Fatal(err)
	}
	imp, err := rendering.ImportDrawio(file, Options{})
	if err != nil {
		t.Fatal(err)
	}
	edit := onlyEdit(t, imp, DrawioEditPicture)
	if edit.Picture == nil || edit.Picture.X != 715 || edit.Picture.Y != 20 || edit.Picture.Location != "local.png" || !edit.Picture.Above || edit.Origin != origin || edit.Index != 1 {
		t.Errorf("picture = %+v at %+v", edit.Picture, edit.Origin)
	}
}

func TestDrawioImportReportsWhatItCannotImport(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	document := strings.Replace(string(golden), `fqn="Plant::Loop::tank"`, `fqn="Plant::Loop::reservoir"`, 1)
	document = strings.Replace(document, "</root>", `<mxCell id="hand" value="todo" style="rounded=1" vertex="1" parent="1"><mxGeometry x="900" y="700" width="80" height="40" as="geometry"/></mxCell></root>`, 1)
	imp := drawioGoldenImport(t, layoutCase, document)
	if len(imp.Unmatched) != 1 || imp.Unmatched[0] != "Plant::Loop::reservoir" {
		t.Errorf("unmatched = %v", imp.Unmatched)
	}
	if len(imp.Deleted) != 1 || imp.Deleted[0] != "Plant::Loop::tank" {
		t.Errorf("deleted = %v", imp.Deleted)
	}
	if len(imp.Unknown) != 1 || imp.Unknown[0].ID != "hand" {
		t.Errorf("unknown = %+v", imp.Unknown)
	}
	if len(imp.Edits) != 0 {
		t.Errorf("edits = %+v, want none", imp.Edits)
	}
}

// TestDrawioImporterSharesOneBaseline pins that an importer prepared once answers
// untouched and edited files as ImportDrawio does and refuses another view's page.
func TestDrawioImporterSharesOneBaseline(t *testing.T) {
	golden, _ := os.ReadFile(filepath.Join("testdata", layoutCase.name+".drawio.golden"))
	moved := mutateCell(t, string(golden), "n2", func(cell string) string {
		return setGeometryAttr(t, setGeometryAttr(t, cell, "x", "533"), "y", "71.5")
	})
	rendering, options := renderWithSites(t, layoutCase.file, layoutCase.view)
	importer, err := rendering.DrawioImporter(options)
	if err != nil {
		t.Fatal(err)
	}
	for i, document := range []string{string(golden), moved, string(golden)} {
		file, err := ReadDrawio([]byte(document), layoutCase.view)
		if err != nil {
			t.Fatal(err)
		}
		shared, err := importer.Import(file)
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := rendering.ImportDrawio(file, options)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(shared, fresh) {
			t.Errorf("shared baseline imported %+v, a fresh one %+v", shared, fresh)
		}
		if i != 1 {
			if len(shared.Edits) != 0 {
				t.Errorf("untouched import %d: edits = %+v, want none", i, shared.Edits)
			}
		} else if edit := editOf(t, shared, DrawioEditLayout, "n2"); edit.FQN != "Plant::Loop::tank" {
			t.Errorf("moved cell imported as %+v", edit)
		}
	}
	_, err = importer.Import(&DrawioFile{View: "Other"})
	var viewErr *DrawioViewError
	if !errors.As(err, &viewErr) || viewErr.View != layoutCase.view || !reflect.DeepEqual(viewErr.Pages, []string{"Other"}) {
		t.Errorf("another view's page imported with %v, want a DrawioViewError naming %s", err, layoutCase.view)
	}
}

func TestDrawioImportOfAPaletteExportTakesNoFillForAStyle(t *testing.T) {
	rendering, options := renderWithSites(t, layoutCase.file, layoutCase.view)
	filled := options
	filled.Palette = PaletteOkabeIto
	exported, err := rendering.WriteWith(FormDrawio, filled)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exported, `palette="okabe-ito"`) || !strings.Contains(exported, "fillColor=#") {
		t.Fatalf("the export states no palette or fills nothing:\n%s", exported)
	}
	for name, document := range map[string]string{
		"untouched": exported,
		"moved": mutateCell(t, exported, "n2", func(cell string) string {
			return setGeometryAttr(t, cell, "y", "171.5")
		}),
	} {
		file, err := ReadDrawio([]byte(document), layoutCase.view)
		if err != nil {
			t.Fatal(err)
		}
		imp, err := rendering.ImportDrawio(file, options)
		if err != nil {
			t.Fatal(err)
		}
		for _, edit := range imp.Edits {
			if edit.Kind == DrawioEditStyle {
				t.Errorf("%s: the palette's fill of %s is imported as a style", name, edit.FQN)
			}
		}
		if (name == "untouched") != (len(imp.Edits) == 0) {
			t.Errorf("%s: edits %+v", name, imp.Edits)
		}
	}
}
