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
