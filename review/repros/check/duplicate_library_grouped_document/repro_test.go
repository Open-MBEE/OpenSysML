//go:build review_repro

package repro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

func TestDuplicateLibraryGroupedAcrossFiles(t *testing.T) {
	ws := model.NewWorkspace()
	ws.Open("/ws/used/P.sysml", []byte("library package P { part def A; }"), 1)
	ws.Open("/ws/used/Q.sysml", []byte("library package Q { part def B; }"), 1)
	ws.Open("/ws/copy/P.sysml", []byte("library package P { part def A; }"), 1)
	ws.Open("/ws/copy/Q.sysml", []byte("library package Q { part def B; }"), 1)
	got := ws.WorkspaceFindings()
	if len(got) != 1 {
		t.Fatalf("findings = %+v, want one grouped finding", got)
	}
	f := got[0]
	t.Logf("finding attached to %s (span %+v) listing packages %v: %s", f.Document, f.Diagnostic.Span, f.Packages, f.Diagnostic.Message)
	if len(f.Packages) != 1 {
		t.Errorf("finding on %s lists %d packages %v although the document declares one", f.Document, len(f.Packages), f.Packages)
	}
	ws.Remove(f.Document)
	if again := ws.WorkspaceFindings(); len(again) != 0 {
		t.Errorf("removing the flagged document %s did not resolve the finding: %d finding(s) remain: %+v", f.Document, len(again), again)
	}
}
