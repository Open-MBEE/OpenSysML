package model

import (
	"context"
	"fmt"
	"testing"
)

// A removed document leaves neither its change count nor its analysis stamp
// behind, where a host opening and removing many names grew both without bound.
func TestRemoveDropsTheChangeCountAndTheStamp(t *testing.T) {
	ws := NewWorkspace()
	for i := range 50 {
		name := fmt.Sprintf("m%d.sysml", i)
		ws.Open(name, []byte(fmt.Sprintf("package M%d { part def A; }", i)), 1)
		ws.Diagnostics(name)
		if ws.AnalysisStamp(name) == 0 {
			t.Fatalf("%s was analyzed and should carry a stamp", name)
		}
		if i%2 == 0 {
			ws.Remove(name)
		} else {
			ws.Close(name)
		}
	}
	if len(ws.changes) != 0 || len(ws.stamps) != 0 {
		t.Fatalf("after every document was removed the workspace still counts %d names and stamps %d", len(ws.changes), len(ws.stamps))
	}
}

// A name removed while a batch parses keeps its count until the batch is in,
// which is what tells the batch not to install over the removal.
func TestRemoveUnderABatchKeepsTheCountUntilItCommits(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("d.sysml", []byte("package D { part def Old; }"), 1)
	ws.Diagnostics("d.sysml")
	inputs := []Input{{Name: "d.sysml", Content: []byte("package D { part def Batch; }"), Version: 2}}
	outer := ws.reserveBatch(inputs)
	inner := ws.reserveBatch(inputs)
	ws.Remove("d.sysml")
	doc := func() []batchDoc {
		return []batchDoc{{doc: newDocument("d.sysml", inputs[0].Content, 2, inputs[0].Kind)}}
	}
	ws.commitBatch(context.Background(), inner, doc(), true)
	if len(ws.changes) != 1 {
		t.Fatalf("a batch is still reserved, so d.sysml's count should stand, got %v", ws.changes)
	}
	ws.commitBatch(context.Background(), outer, doc(), true)
	if ws.Document("d.sysml") != nil {
		t.Error("d.sysml was removed while the batches parsed and should stay removed")
	}
	if len(ws.changes) != 0 || len(ws.stamps) != 0 || len(ws.removed) != 0 {
		t.Fatalf("with no batch left the removed name should be forgotten, got counts %v, stamps %v, removed %v", ws.changes, ws.stamps, ws.removed)
	}
}
