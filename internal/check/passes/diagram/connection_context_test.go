package diagram_test

import "testing"

// A ConnectionContext that follows nothing is reported where it is stated:
// outside a view, or in a view of another kind. One in the body of an interconnection view is not.
func TestConnectionContextThatFollowsNothingIsReported(t *testing.T) {
	const src = `package Model {
	private import OpenSysMLRenderings::*;
	private import StandardViewDefinitions::*;
	port def Plug;
	interface def Power {
		end supplier : Plug;
		end consumer : Plug;
	}
	part common {
		@ConnectionContext;
		part a;
	}
	view ok : InterconnectionView {
		@ConnectionContext { ref :>> connectionType : Power; }
		expose common;
	}
	view tree : GeneralView {
		@ConnectionContext;
		expose common;
	}
}`
	w8dWantLines(t, src, "view-connection-context", 10, 18)
}

// A ConnectionContext about a view of another document sits outside that
// view's body, and is reported in the document stating it.
func TestConnectionContextAboutAViewOfAnotherDocumentIsReported(t *testing.T) {
	const views = `package Views {
	part common;
	view v : StandardViewDefinitions::InterconnectionView {
		expose common;
	}
}`
	const notes = `package Notes {
	private import OpenSysMLRenderings::*;
	@ConnectionContext about Views::v;
}`
	inViews, inNotes := identityDiagsAcross(t, views, notes)
	if got := only(inViews, "view-connection-context"); len(got) != 0 {
		t.Errorf("document declaring the view: %v, want no finding", got)
	}
	got := only(inNotes, "view-connection-context")
	if len(got) != 1 || w8dLine(notes, got[0].Span) != 3 {
		t.Fatalf("document stating the annotation: %v, want one finding on line 3", got)
	}
}
