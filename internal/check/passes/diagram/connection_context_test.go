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
