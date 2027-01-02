package opensysml_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/client/opensysml"
)

const elementEditSource = `package Demo {
	private import ScalarValues::*;
	part def Vehicle {
		attribute mass : Real = 1.0;
		part engine;
	}
	part car : Vehicle;
}
`

func parseElementEdit(t *testing.T, client opensysml.Client) *opensysml.Model {
	t.Helper()
	model, err := client.ParseSource(context.Background(), elementEditSource)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	return model
}

func TestElementEditChecksThenCommits(t *testing.T) {
	ctx := context.Background()
	client := newClient(t)
	edit := client.EditElements(parseElementEdit(t, client))
	edit.Set(opensysml.ElementNamed("Demo::Vehicle::mass"), opensysml.ElementPropertyValue, "2.5")
	seat := edit.Create(opensysml.ElementNamed("Demo::Vehicle"), opensysml.AddMember{Kind: "part", Name: "seat"})
	edit.Set(seat, opensysml.ElementPropertyDocumentation, "where the driver sits")
	edit.Remove(opensysml.ElementNamed("Demo::Vehicle::engine"))

	checked, err := edit.Check(ctx)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if checked.ModelHash != "" || len(checked.Documents) != 0 {
		t.Errorf("a check answered a model: hash %q, %d documents", checked.ModelHash, len(checked.Documents))
	}
	if len(checked.Created) != 1 || checked.Created[0].QualifiedName != "Demo::Vehicle::seat" {
		t.Errorf("check created = %+v, want Demo::Vehicle::seat", checked.Created)
	}
	if edit.Pending() != 4 {
		t.Fatalf("a check left %d changes pending, want 4", edit.Pending())
	}

	committed, err := edit.Commit(ctx)
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if committed.ModelHash == "" || len(committed.Documents) != 1 {
		t.Fatalf("commit answered hash %q and %d documents", committed.ModelHash, len(committed.Documents))
	}
	content := committed.Documents[0].Content
	for _, want := range []string{"= 2.5", "part seat", "where the driver sits"} {
		if !strings.Contains(content, want) {
			t.Errorf("committed notation lacks %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "engine") {
		t.Errorf("committed notation keeps the removed engine:\n%s", content)
	}
	if len(committed.Removed) != 1 || len(committed.TextEdits) == 0 {
		t.Errorf("commit removed %v with %d text edits", committed.Removed, len(committed.TextEdits))
	}
	if edit.Pending() != 0 {
		t.Errorf("a commit left %d changes pending", edit.Pending())
	}

	// The edit is now of the committed model.
	edit.Set(opensysml.ElementWithID(committed.Created[0].ID), opensysml.ElementPropertyDeclaredName, "chair")
	renamed, err := edit.Commit(ctx)
	if err != nil {
		t.Fatalf("second Commit: %v", err)
	}
	if !strings.Contains(renamed.Documents[0].Content, "part chair") {
		t.Errorf("second commit did not rename the created element:\n%s", renamed.Documents[0].Content)
	}
}

func TestElementEditRefusalChangesNothingAndAbortDrops(t *testing.T) {
	ctx := context.Background()
	client := newClient(t)
	edit := client.EditElements(parseElementEdit(t, client))
	edit.Set(opensysml.ElementNamed("Demo::Vehicle::mass"), opensysml.ElementPropertyValue, "2.5")
	edit.Remove(opensysml.ElementNamed("Demo::Vehicle"))

	_, err := edit.Commit(ctx)
	var refused *opensysml.ElementEditError
	if !errors.As(err, &refused) {
		t.Fatalf("err = %T (%v), want *ElementEditError", err, err)
	}
	if refused.Failure != opensysml.EditFailureDeleteReferenced || refused.Change != 1 {
		t.Errorf("refusal = %v at change %d, want a referenced delete at change 1", refused.Failure, refused.Change)
	}
	if len(refused.Referrers) != 1 || refused.Referrers[0].Name != "Demo::car" {
		t.Errorf("referrers = %+v, want Demo::car", refused.Referrers)
	}
	if edit.Pending() != 2 {
		t.Errorf("a refused commit left %d changes pending, want 2", edit.Pending())
	}

	edit.Abort()
	if edit.Pending() != 0 {
		t.Fatalf("an abort left %d changes pending", edit.Pending())
	}
	// Nothing of the refused transaction was made: the value is still 1.0.
	edit.Set(opensysml.ElementNamed("Demo::Vehicle::mass"), opensysml.ElementPropertyDocumentation, "kept")
	report, err := edit.Commit(ctx)
	if err != nil {
		t.Fatalf("Commit after Abort: %v", err)
	}
	if content := report.Documents[0].Content; !strings.Contains(content, "= 1.0") {
		t.Errorf("the refused value change was made:\n%s", content)
	}
}

func TestElementEditReplacesDocumentation(t *testing.T) {
	ctx := context.Background()
	client := newClient(t)
	model, err := client.ParseSource(ctx, "package D {\n\tpart def W {\n\t\tdoc /* old */\n\t}\n}\n")
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	edit := client.EditElements(model)
	edit.Set(opensysml.ElementNamed("D::W"), opensysml.ElementPropertyDocumentation, "first")
	edit.Set(opensysml.ElementNamed("D::W"), opensysml.ElementPropertyDocumentation, "second")
	made := edit.Create(opensysml.ElementNamed("D"), opensysml.AddMember{Kind: "part def", Name: "X", Doc: "born"})
	edit.Set(made, opensysml.ElementPropertyDocumentation, "grown")
	if _, err := edit.Commit(ctx); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	edit.Set(opensysml.ElementNamed("D::W"), opensysml.ElementPropertyDocumentation, "third")
	committed, err := edit.Commit(ctx)
	if err != nil {
		t.Fatalf("second Commit: %v", err)
	}
	content := committed.Documents[0].Content
	for _, gone := range []string{"old", "first", "second", "born"} {
		if strings.Contains(content, gone) {
			t.Errorf("the replaced documentation %q is kept:\n%s", gone, content)
		}
	}
	if strings.Count(content, "doc ") != 2 || !strings.Contains(content, "third") || !strings.Contains(content, "grown") {
		t.Errorf("want one documentation each, third and grown:\n%s", content)
	}
}

func TestElementEditFollowsTheElementARenameMoved(t *testing.T) {
	ctx := context.Background()
	client := newClient(t)
	model, err := client.ParseSource(ctx, "package D {\n\tpart def A {\n\t\tattribute n;\n\t}\n"+
		"\tpart def B :> A {\n\t\tattribute :>> n = 2;\n\t}\n}\n")
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	edit := client.EditElements(model)
	edit.Set(opensysml.ElementNamed("D::A::n"), opensysml.ElementPropertyDeclaredName, "num")
	edit.Create(opensysml.ElementNamed("D::B"), opensysml.AddMember{Kind: "attribute", Name: "n"})
	edit.Remove(opensysml.ElementNamed("D::B::n"))
	committed, err := edit.Commit(ctx)
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	content := committed.Documents[0].Content
	if strings.Contains(content, ":>> num") || !strings.Contains(content, "attribute n;") || len(committed.Created) != 1 {
		t.Errorf("the redefinition stays or the created attribute is gone (created %+v):\n%s", committed.Created, content)
	}
}

func TestElementEditAnswersTheDocumentItLeftAsItWas(t *testing.T) {
	ctx := context.Background()
	client := newClient(t)
	const source = "package D { attribute a = 1; }\n"
	model, err := client.ParseSource(ctx, source)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	edit := client.EditElements(model)
	edit.Set(opensysml.ElementNamed("D::a"), opensysml.ElementPropertyValue, "1")
	committed, err := edit.Commit(ctx)
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if len(committed.Documents) != 1 || committed.Documents[0].Content != source {
		t.Errorf("documents %+v; want the one document as it was", committed.Documents)
	}
}
