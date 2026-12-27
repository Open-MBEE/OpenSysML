//go:build unix

package model

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A batch reads the record cache without the workspace's lock: while a read of
// one record stalls, the workspace still answers a reader and takes an edit. The
// lock used to be held, exclusively, across every read of the batch.
func TestBatchReadsTheRecordCacheOutsideTheLock(t *testing.T) {
	base := t.TempDir()
	cache, err := libs.NewCacheIn(base)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorkspace(WithRecordCache(cache))
	w.Open("held.sysml", []byte("package Held { part def A; }\n"), 1)
	slow := Input{Name: "slow.sysml", Content: []byte("package Slow { part def B; }\n"), Version: 1}

	// The record's file is a FIFO: opening it to read blocks until it is written to.
	w.mu.RLock()
	key, ok := w.recordKeyLocked(slow.Name, slow.Content)
	w.mu.RUnlock()
	if !ok {
		t.Fatal("the workspace files no records: its library has no identity")
	}
	fifo := filepath.Join(base, "sysml-ls", "libs", key+".idx")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	batch := make(chan struct{})
	go func() {
		defer close(batch)
		w.OpenAll([]Input{slow})
	}()
	// A write end opens only once the batch is blocked reading.
	var writer *os.File
	deadline := time.Now().Add(30 * time.Second)
	for writer == nil {
		fd, err := syscall.Open(fifo, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
		switch {
		case err == nil:
			writer = os.NewFile(uintptr(fd), fifo)
		case time.Now().After(deadline):
			t.Fatalf("the batch never read the record of %s: %v", slow.Name, err)
		default:
			time.Sleep(time.Millisecond)
		}
	}
	answered := make(chan bool)
	go func() {
		held := w.Document("held.sysml") != nil
		w.Update("held.sysml", []byte("package Held { part def A; part def C; }\n"), 2)
		answered <- held
	}()
	select {
	case held := <-answered:
		if !held {
			t.Error("held.sysml is not in the workspace")
		}
	case <-time.After(10 * time.Second):
		t.Error("the workspace is locked while the batch reads the record cache")
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-batch:
	case <-time.After(30 * time.Second):
		t.Fatal("the batch did not finish once the record read ended")
	}
	// The empty record is a miss, so the document is parsed as without a cache.
	plain := NewWorkspace()
	plain.OpenAll([]Input{slow})
	doc := w.Document(slow.Name)
	if doc == nil || doc.Recorded() || string(doc.Content) != string(slow.Content) {
		t.Fatalf("slow.sysml after the batch = %+v, want it parsed from its text", doc)
	}
	if got, want := messagesOf(w.Diagnostics(slow.Name)), messagesOf(plain.Diagnostics(slow.Name)); len(got) != len(want) {
		t.Errorf("slow.sysml reports %v over the cache, %v without", got, want)
	}
	if got := w.Document("held.sysml"); got == nil || got.Version != 2 {
		t.Errorf("held.sysml after the batch = %+v, want the edit made during it", got)
	}
}
