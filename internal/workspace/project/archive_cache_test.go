package project

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestArchiveCacheEvictsTheLeastRecentlyRead(t *testing.T) {
	dir := t.TempDir()
	paths := make([]string, 3)
	for i := range paths {
		paths[i] = writeArchive(t, filepath.Join(dir, fmt.Sprintf("p%d.kpar", i)),
			[2]string{"Probe.sysml", probeModel}, [2]string{".project.json", probeProject}, [2]string{".meta.json", probeMeta})
		if _, err := openCached(paths[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := openCached(paths[0]); err != nil { // p1 is now the least recently read
		t.Fatal(err)
	}

	archives.mu.Lock()
	defer archives.mu.Unlock()
	one := archives.open[paths[0]].bytes
	if one == 0 {
		t.Fatal("a cached archive accounts for no bytes")
	}
	before := archives.bytes
	evictArchives(paths[2], before-1)
	if _, ok := archives.open[paths[1]]; ok {
		t.Error("the least recently read archive was kept")
	}
	for _, kept := range []string{paths[0], paths[2]} {
		if _, ok := archives.open[kept]; !ok {
			t.Errorf("%s was evicted though one eviction met the budget", filepath.Base(kept))
		}
	}
	if archives.bytes != before-one {
		t.Errorf("the cache accounts for %d bytes, want %d", archives.bytes, before-one)
	}
	evictArchives(paths[2], 0)
	if _, ok := archives.open[paths[2]]; !ok {
		t.Error("the archive being read was evicted")
	}
}

// TestArchiveCacheDropsAnOverBudgetArchiveOnceAnotherIsRead pins that an archive larger than
// the bound is cached only while it is the one being read, as the WebAssembly bound relies on.
func TestArchiveCacheDropsAnOverBudgetArchiveOnceAnotherIsRead(t *testing.T) {
	dir := t.TempDir()
	members := [][2]string{{"Probe.sysml", probeModel}, {".project.json", probeProject}, {".meta.json", probeMeta}}
	big := writeArchive(t, filepath.Join(dir, "big.kpar"), members...)
	next := writeArchive(t, filepath.Join(dir, "next.kpar"), members...)
	cached := func(path string) bool {
		archives.mu.Lock()
		defer archives.mu.Unlock()
		_, ok := archives.open[path]
		return ok
	}
	const budget = 1 // every archive is over the bound
	for range 2 {
		if _, err := openCachedWithin(big, budget); err != nil {
			t.Fatal(err)
		}
		if !cached(big) {
			t.Fatal("the over-budget archive being read was not kept")
		}
	}
	if _, err := openCachedWithin(next, budget); err != nil {
		t.Fatal(err)
	}
	if cached(big) {
		t.Error("the over-budget archive stayed cached after another archive was read")
	}
	if !cached(next) {
		t.Error("the archive being read was evicted")
	}
	archives.mu.Lock()
	defer archives.mu.Unlock()
	if want := archives.open[next].bytes; archives.bytes != want {
		t.Errorf("the cache accounts for %d bytes, want the %d of the archive being read", archives.bytes, want)
	}
}
