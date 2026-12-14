package runtimetools

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const plantModel = `package Plant {
	part def Pump;
	part def Tank;
	part def Loop {
		part pump : Pump;
		part tank : Tank;
		connection supply connect pump to tank;
	}
}

package PlantViews {
	private import Views::*;
	private import StandardViewDefinitions::*;

	view loopView : InterconnectionView {
		expose Plant::Loop;
	}
}
`

// A draw.io export with a dragged cell imports into the model as layout: a dry
// run answers the plan, and the import the model of the edited text, unwritten.
func TestImportModelDiagramWritesAMovedCellIntoTheModel(t *testing.T) {
	h := attach(t, newService(t))
	path := filepath.Join(h.root, "plant.sysml")
	if err := os.WriteFile(path, []byte(plantModel), 0o600); err != nil {
		t.Fatal(err)
	}
	model := map[string]any{"paths": []string{"plant.sysml"}}
	var view pb.RenderViewResponse
	h.ok("render_model_view", map[string]any{"paths": model["paths"], "view": "PlantViews::loopView", "form": "drawio"}, &view)

	var untouched pb.ImportDiagramResponse
	h.ok("import_model_diagram", map[string]any{"paths": model["paths"], "content": view.GetText()}, &untouched)
	if len(untouched.GetEdits()) != 0 || untouched.GetView() != "PlantViews::loopView" {
		t.Errorf("an untouched export: view %q, edits %v", untouched.GetView(), untouched.GetEdits())
	}

	cell := regexp.MustCompile(`(?s)(<object id="[^"]*" [^>]*fqn="Plant::Loop::tank"[^>]*>.*?<mxGeometry x="[^"]*" y=")([^"]*)(")`)
	m := cell.FindStringSubmatch(view.GetText())
	if m == nil {
		t.Fatalf("no cell of Plant::Loop::tank in the export:\n%s", view.GetText())
	}
	y, _ := strconv.ParseFloat(m[2], 64)
	moved := cell.ReplaceAllString(view.GetText(), "${1}"+strconv.FormatFloat(y+70, 'f', -1, 64)+"${3}")

	var plan pb.ImportDiagramResponse
	_, out := h.ok("import_model_diagram", map[string]any{"modelHash": untouched.GetModelHash(), "content": moved, "dryRun": true}, &plan)
	if len(plan.GetEdits()) == 0 || plan.GetModelHash() != "" || !strings.Contains(plan.GetContent(), "DiagramLayout") {
		t.Errorf("dry run: edits %v, hash %q, content:\n%s", plan.GetEdits(), plan.GetModelHash(), plan.GetContent())
	}
	if !strings.Contains(out, "PlantViews::loopView: ") || !strings.Contains(out, "Plant::Loop::tank") {
		t.Errorf("dry-run text:\n%s", out)
	}

	var applied pb.ImportDiagramResponse
	h.ok("import_model_diagram", map[string]any{"modelHash": untouched.GetModelHash(), "content": moved}, &applied)
	if len(applied.GetEdits()) != len(plan.GetEdits()) || applied.GetModelHash() == "" || applied.GetModelHash() == untouched.GetModelHash() || !strings.Contains(applied.GetContent(), "DiagramLayout") {
		t.Errorf("import: edits %v, hash %q, content:\n%s", applied.GetEdits(), applied.GetModelHash(), applied.GetContent())
	}
	var byPath pb.ImportDiagramResponse
	h.ok("import_model_diagram", map[string]any{"paths": model["paths"], "content": moved}, &byPath)
	if byPath.GetModelHash() != applied.GetModelHash() {
		t.Errorf("an import by paths answers hash %q, the imported model is %q", byPath.GetModelHash(), applied.GetModelHash())
	}
	var planned pb.ImportDiagramResponse
	h.ok("import_model_diagram", map[string]any{"paths": model["paths"], "content": moved, "dryRun": true}, &planned)
	if planned.GetModelHash() != "" {
		t.Errorf("a dry run by paths answers hash %q, and imports no model", planned.GetModelHash())
	}
	if onDisk, err := os.ReadFile(path); err != nil || string(onDisk) != plantModel {
		t.Errorf("the import wrote the document (%v):\n%s", err, onDisk)
	}

	if msg := h.fails("import_model_diagram", map[string]any{"paths": model["paths"], "content": ""}); !strings.Contains(msg, "INVALID_ARGUMENT") {
		t.Errorf("empty content: %s", msg)
	}
}

// A document named outside the workspace root does not carry a picture read
// there: the replaced picture is refused before its file is opened.
func TestImportModelDiagramReadsNoPictureOutsideTheRoot(t *testing.T) {
	h := attach(t, newService(t))
	outside := t.TempDir()
	for _, name := range []string{"site.png", "other.png"} {
		var data bytes.Buffer
		if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outside, name), data.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pictured := strings.Replace(plantModel, "expose Plant::Loop;", "expose Plant::Loop;\n\t\t@DiagramLayout::Picture { location = \"site.png\"; x = 10; y = 20; width = 40; height = 30; }", 1)
	// A document given as text and named outside the root has its pictures there: none is read.
	sources := []map[string]any{{"path": filepath.Join(outside, "plant.sysml"), "text": pictured}}
	var view pb.RenderViewResponse
	h.ok("render_model_view", map[string]any{"sources": sources, "view": "PlantViews::loopView", "form": "drawio"}, &view)
	if strings.Contains(view.GetText(), "image=") || !strings.Contains(view.GetText(), "the file is one this rendering may not read") {
		t.Fatalf("the export reads a picture outside the root, or does not say it is refused:\n%s", view.GetText())
	}
	// The cell an export of the same model outside the tool draws, its image replaced, is no picture of this one.
	cell := `<mxCell id="picture0" value="" style="shape=image;image=other.png;" vertex="1" parent="1"><mxGeometry x="10" y="20" width="40" height="30" as="geometry"/></mxCell>`
	edited := strings.Replace(view.GetText(), "</root>", cell+"</root>", 1)
	var resp pb.ImportDiagramResponse
	h.ok("import_model_diagram", map[string]any{"sources": sources, "content": edited, "dryRun": true}, &resp)
	if len(resp.GetEdits()) != 0 || resp.GetError() != "" {
		t.Errorf("a picture outside the root: edits %v, error %q", resp.GetEdits(), resp.GetError())
	}
	for _, notice := range resp.GetNotices() {
		if strings.Contains(notice, "does not read") || strings.Contains(notice, "not an image") || strings.Contains(notice, "not drawn") {
			t.Errorf("the import says what the file outside the root is: %q", notice)
		}
	}
}

// writePNG writes a small picture file.
func writePNG(t *testing.T, path string) {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

const picturedPlant = "expose Plant::Loop;\n\t\t@DiagramLayout::Picture { location = \"site.png\"; x = 10; y = 20; width = 40; height = 30; }"

// A document given as text under a relative name has its pictures read from the server's
// working directory, so that is the file the root is asked about, not one of that name under it.
func TestRenderModelViewReadsNoPictureOfTheWorkingDirectoryOutsideTheRoot(t *testing.T) {
	h := attach(t, newService(t))
	outside := t.TempDir()
	writePNG(t, filepath.Join(outside, "site.png"))
	writePNG(t, filepath.Join(h.root, "site.png"))
	t.Chdir(outside)
	sources := []map[string]any{{"path": "plant.sysml", "text": strings.Replace(plantModel, "expose Plant::Loop;", picturedPlant, 1)}}
	var view pb.RenderViewResponse
	h.ok("render_model_view", map[string]any{"sources": sources, "view": "PlantViews::loopView", "form": "drawio"}, &view)
	if strings.Contains(view.GetText(), "image=") || !strings.Contains(view.GetText(), "the file is one this rendering may not read") {
		t.Fatalf("the export reads a picture of the working directory, outside the root:\n%s", view.GetText())
	}
}

// A root named through a symlink is the same workspace: a picture beside a model read by path is drawn.
func TestRenderModelViewDrawsAPictureUnderARootNamedByALink(t *testing.T) {
	workspace := t.TempDir()
	link := filepath.Join(t.TempDir(), "workspace")
	if err := os.Symlink(workspace, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	h := attachAt(t, newService(t), link)
	writePNG(t, filepath.Join(workspace, "site.png"))
	if err := os.WriteFile(filepath.Join(workspace, "plant.sysml"), []byte(strings.Replace(plantModel, "expose Plant::Loop;", picturedPlant, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	var view pb.RenderViewResponse
	h.ok("render_model_view", map[string]any{"paths": []string{"plant.sysml"}, "view": "PlantViews::loopView", "form": "drawio"}, &view)
	if !strings.Contains(view.GetText(), "image=") {
		t.Fatalf("the export draws no picture of a file under the root:\n%s", view.GetText())
	}
}

// refusedPicture renders the plant's view from text named name, its picture at location, and
// fails unless the export draws none and says the file is refused.
func refusedPicture(t *testing.T, h *harness, name, location string) {
	t.Helper()
	pictured := strings.Replace(picturedPlant, `"site.png"`, strconv.Quote(filepath.ToSlash(location)), 1)
	sources := []map[string]any{{"path": name, "text": strings.Replace(plantModel, "expose Plant::Loop;", pictured, 1)}}
	var view pb.RenderViewResponse
	h.ok("render_model_view", map[string]any{"sources": sources, "view": "PlantViews::loopView", "form": "drawio"}, &view)
	if strings.Contains(view.GetText(), "image=") || !strings.Contains(view.GetText(), "the file is one this rendering may not read") {
		t.Fatalf("the export reads %s, outside the root:\n%s", location, view.GetText())
	}
}

// A ".." after a link under the root leaves the link's target, not the root: the file judged is
// the one the operating system opens, whether or not it exists.
func TestRenderModelViewReadsNoPictureADotDotAfterALinkReaches(t *testing.T) {
	h := attach(t, newService(t))
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(outside, "deep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "deep"), filepath.Join(h.root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writePNG(t, filepath.Join(outside, "site.png"))
	// The text is named at the top of the file system, so its own directory holds every file.
	name := filepath.Join(filepath.VolumeName(h.root)+string(filepath.Separator), "plant.sysml")
	sep := string(filepath.Separator)
	refusedPicture(t, h, name, h.root+sep+"link"+sep+".."+sep+"site.png")
	refusedPicture(t, h, name, h.root+sep+"link"+sep+".."+sep+"absent.png")
}

// The workspace is the directory the root named when the server started: a link retargeted
// since leads out of it.
func TestRenderModelViewReadsNoPictureWhereARootLinkWasRetargeted(t *testing.T) {
	workspace, elsewhere := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "workspace")
	if err := os.Symlink(workspace, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	h := attachAt(t, newService(t), link)
	writePNG(t, filepath.Join(elsewhere, "site.png"))
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	refusedPicture(t, h, filepath.Join(link, "plant.sysml"), "site.png")
}

// With structure a shape drawn in the file is declared, where the default reports its cell and leaves the model alone.
func TestImportModelDiagramAuthorsTheModelOnlyWithStructure(t *testing.T) {
	h := attach(t, newService(t))
	sources := []map[string]any{{"path": "plant.sysml", "text": plantModel}}
	var view pb.RenderViewResponse
	h.ok("render_model_view", map[string]any{"sources": sources, "view": "PlantViews::loopView", "form": "drawio"}, &view)
	owner := regexp.MustCompile(`<object id="([^"]*)" [^>]*fqn="Plant::Loop"`).FindStringSubmatch(view.GetText())
	if owner == nil {
		t.Fatalf("no cell of Plant::Loop in the export:\n%s", view.GetText())
	}
	drawn := strings.Replace(view.GetText(), "</root>", `<mxCell id="u1" value="«part» valve" style="rounded=1;html=1;" vertex="1" parent="`+owner[1]+
		`"><mxGeometry x="300" y="90" width="80" height="40" as="geometry"/></mxCell></root>`, 1)

	var plain pb.ImportDiagramResponse
	h.ok("import_model_diagram", map[string]any{"sources": sources, "content": drawn}, &plain)
	if len(plain.GetEdits()) != 0 || len(plain.GetUnknown()) != 1 {
		t.Fatalf("layout-only import: edits %v, unknown %v", plain.GetEdits(), plain.GetUnknown())
	}
	var made pb.ImportDiagramResponse
	_, out := h.ok("import_model_diagram", map[string]any{"sources": sources, "content": drawn, "structure": true}, &made)
	if len(made.GetEdits()) == 0 || made.GetEdits()[0].GetKind() != "add" || !strings.Contains(made.GetContent(), "part valve;") || made.GetModelHash() == "" {
		t.Fatalf("import with structure: edits %v, hash %q, content:\n%s", made.GetEdits(), made.GetModelHash(), made.GetContent())
	}
	if !strings.Contains(out, "  add part valve to Plant::Loop\n") || strings.Contains(out, "add about") {
		t.Errorf("text:\n%s", out)
	}
}
