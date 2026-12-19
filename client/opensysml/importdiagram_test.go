package opensysml_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/client/opensysml"
)

const importDiagramPlant = `package Plant {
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

func TestImportDiagramAgainstService(t *testing.T) {
	client := newClient(t)
	model := parse(t, client, importDiagramPlant)
	ctx := context.Background()
	rendered, err := client.RenderView(ctx, model, "PlantViews::loopView", opensysml.WithForm(opensysml.ViewFormDrawio))
	if err != nil {
		t.Fatalf("RenderView: %v", err)
	}
	untouched, err := client.ImportDiagram(ctx, model, rendered.Text)
	if err != nil {
		t.Fatalf("ImportDiagram of the export: %v", err)
	}
	if untouched.View != "PlantViews::loopView" || len(untouched.Edits) != 0 || untouched.Content != "" || untouched.ModelHash == "" {
		t.Fatalf("the untouched export imports %+v, want nothing into the same model", untouched)
	}
	const label = `label="«part»&#xA;pump"`
	if !strings.Contains(rendered.Text, label) {
		t.Fatalf("the export does not label the pump %s:\n%s", label, rendered.Text)
	}
	renamed := strings.Replace(rendered.Text, label, `label="«part»&#xA;feedPump"`, 1)

	dry, err := client.ImportDiagram(ctx, model, renamed, opensysml.ImportDiagramDryRun(), opensysml.ImportDiagramView("PlantViews::loopView"))
	if err != nil {
		t.Fatalf("ImportDiagram dry run: %v", err)
	}
	if len(dry.Edits) != 1 || dry.Edits[0].Kind != "Rename" || dry.Edits[0].Target != "Plant::Loop::pump" || dry.Edits[0].NewName != "feedPump" || dry.Edits[0].Cell == "" {
		t.Fatalf("dry run edits %+v, want the pump renamed feedPump", dry.Edits)
	}
	if dry.ModelHash != "" || !strings.Contains(dry.Content, "part feedPump : Pump;") {
		t.Errorf("dry run answered model %q and content:\n%s\nwant no model and the renamed notation", dry.ModelHash, dry.Content)
	}

	made, err := client.ImportDiagram(ctx, model, renamed)
	if err != nil {
		t.Fatalf("ImportDiagram: %v", err)
	}
	if made.ModelHash == "" || made.Content != dry.Content || len(made.Documents) != 1 {
		t.Fatalf("import answered model %q, %d documents and content differing from the dry run's", made.ModelHash, len(made.Documents))
	}

	clash := strings.Replace(rendered.Text, label, `label="«part»&#xA;tank"`, 1)
	noticed, err := client.ImportDiagram(ctx, model, clash, opensysml.ImportDiagramInline())
	if err != nil {
		t.Fatalf("ImportDiagram of a refused rename: %v", err)
	}
	if len(noticed.Notices) != 1 || !strings.Contains(noticed.Notices[0], `not renamed to "tank"`) || len(noticed.Edits) != 0 {
		t.Errorf("a refused rename answered %+v, want one notice and no edit", noticed)
	}

	_, err = client.ImportDiagram(ctx, model, "")
	var status *opensysml.StatusError
	if !errors.As(err, &status) || status.Code != opensysml.CodeInvalidArgument {
		t.Errorf("an import without the file: %v, want INVALID_ARGUMENT", err)
	}
	_, err = client.ImportDiagram(ctx, model, rendered.Text, opensysml.ImportDiagramView("PlantViews::other"))
	if !errors.As(err, &status) || status.Code != opensysml.CodeInvalidArgument {
		t.Errorf("an import of a page the file lacks: %v, want INVALID_ARGUMENT", err)
	}
}

// A shape drawn in the file is reported and left alone, and declared once the import is asked to author.
func TestImportDiagramStructureAgainstService(t *testing.T) {
	client := newClient(t)
	model := parse(t, client, importDiagramPlant)
	ctx := context.Background()
	rendered, err := client.RenderView(ctx, model, "PlantViews::loopView", opensysml.WithForm(opensysml.ViewFormDrawio))
	if err != nil {
		t.Fatalf("RenderView: %v", err)
	}
	owner := regexp.MustCompile(`<object id="([^"]*)" [^>]*fqn="Plant::Loop"`).FindStringSubmatch(rendered.Text)
	if owner == nil {
		t.Fatalf("no cell of Plant::Loop in the export:\n%s", rendered.Text)
	}
	drawn := strings.Replace(rendered.Text, "</root>", `<mxCell id="u1" value="«part» valve" style="rounded=1;html=1;" vertex="1" parent="`+owner[1]+
		`"><mxGeometry x="300" y="90" width="80" height="40" as="geometry"/></mxCell></root>`, 1)

	plain, err := client.ImportDiagram(ctx, model, drawn)
	if err != nil {
		t.Fatalf("ImportDiagram: %v", err)
	}
	if len(plain.Edits) != 0 || len(plain.Unknown) != 1 || plain.Unknown[0] != "u1" {
		t.Fatalf("the layout-only import answers %+v, want the drawn cell unknown and no edit", plain)
	}
	made, err := client.ImportDiagram(ctx, model, drawn, opensysml.ImportDiagramStructure())
	if err != nil {
		t.Fatalf("ImportDiagram with structure: %v", err)
	}
	if len(made.Edits) == 0 || made.Edits[0].Kind != "add" || made.Edits[0].Target != "add part valve to Plant::Loop" || made.Edits[0].Cell != "u1" {
		t.Fatalf("edits %+v, want the valve added first", made.Edits)
	}
	if len(made.Unknown) != 0 || made.ModelHash == "" || !strings.Contains(made.Content, "part valve;") {
		t.Errorf("import answered unknown %v, model %q and content:\n%s", made.Unknown, made.ModelHash, made.Content)
	}
}
