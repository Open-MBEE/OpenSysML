package reference

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testCommit = "0123456789abcdef0123456789abcdef01234567"
	testEcore  = `<?xml version="1.0" encoding="UTF-8"?>
<ecore:EPackage xmi:version="2.0" xmlns:xmi="http://www.omg.org/XMI" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
    xmlns:ecore="http://www.eclipse.org/emf/2002/Ecore" name="sysml" nsURI="https://www.omg.org/spec/SysML/20240201" nsPrefix="sysml">
  <eClassifiers xsi:type="ecore:EClass" name="Element" abstract="true">
    <eStructuralFeatures xsi:type="ecore:EReference" name="owner" eType="#//Element" derived="true"/>
  </eClassifiers>
  <eClassifiers xsi:type="ecore:EClass" name="Old" eSuperTypes="#//Element"/>
</ecore:EPackage>
`
)

type entry struct {
	name, body string
	kind       byte
}

// archive is a gzipped tar as GitHub serves a tag: a global header naming the
// commit, then the entries under one top-level directory.
func archive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	write := func(hdr *tar.Header, body string) {
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	write(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": testCommit}}, "")
	for _, e := range entries {
		kind := e.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		hdr := &tar.Header{Typeflag: kind, Name: "Pilot-x/" + e.name, Mode: 0o644, Size: int64(len(e.body))}
		if kind == tar.TypeSymlink {
			hdr.Linkname, hdr.Size = e.body, 0
			write(hdr, "")
			continue
		}
		write(hdr, e.body)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// serve is a Remote over a server holding the archives by tag, and the count
// of requests it answered.
func serve(t *testing.T, dir string, archives map[string][]byte) (*Remote, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.URL.Path == "/tags/moved" {
			http.Redirect(w, req, "/tags/2024-07", http.StatusFound)
			return
		}
		data, ok := archives[strings.TrimPrefix(req.URL.Path, "/tags/")]
		if !ok {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	r := NewRemote(dir)
	r.url = srv.URL + "/tags/"
	return r, &requests
}

func goodArchive(t *testing.T) []byte {
	return archive(t,
		entry{name: "README.md", body: "pilot"},
		entry{name: MetamodelPath, body: testEcore},
		entry{name: "sysml.library/Systems Library/Lib.sysml", body: "package Lib {\n\tpart def P;\n}\n"},
		entry{name: "sysml.library/.project", body: "<projectDescription/>"},
		entry{name: "sysml.library/link.sysml", body: "/etc/passwd", kind: tar.TypeSymlink},
		entry{name: "sysml.library/../escape.sysml", body: "package Escape;"},
		entry{name: "other/sysml.library/Not.sysml", body: "package Not;"},
	)
}

func TestRemoteFetchesAReleaseOnceAndCachesIt(t *testing.T) {
	dir := t.TempDir()
	r, requests := serve(t, dir, map[string][]byte{"2024-07": goodArchive(t)})
	for range 2 {
		// A second Remote over the directory stands for the next process.
		again := *r
		s, err := again.Set(t.Context(), "2024-07")
		if err != nil {
			t.Fatal(err)
		}
		want := Release{ID: "2024-07", Metamodel: "20240201", MetamodelURI: "https://www.omg.org/spec/SysML/20240201", Repository: PilotRepository, Commit: testCommit}
		if s.Release() != want {
			t.Errorf("release = %+v, want %+v", s.Release(), want)
		}
		if got := s.library.List(); len(got) != 1 || got[0] != "Systems Library/Lib.sysml" {
			t.Errorf("library = %v", got)
		}
		a, err := s.Lookup("Lib::P")
		if err != nil || len(a.Declarations) != 1 || len(a.Unread) != 0 ||
			a.Declarations[0].Source.URL != PilotRepository+"/blob/2024-07/sysml.library/Systems%20Library/Lib.sysml#L2" {
			t.Errorf("Lib::P = %+v, %v", a, err)
		}
		if p, ok := s.Property("Old", "owner"); !ok || p.DefiningClass != "Element" || !p.Derived || p.Type != "Element" {
			t.Errorf("Old::owner = %+v, %v", p, ok)
		}
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("%d requests for one release, want 1", n)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "2024-07" {
		t.Errorf("cache directory holds %v, %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.sysml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an entry escaped the cache directory: %v", err)
	}
}

func TestRemoteFetchesAgainOverACacheThatNoLongerReads(t *testing.T) {
	dir := t.TempDir()
	r, requests := serve(t, dir, map[string][]byte{"2024-07": goodArchive(t)})
	if _, err := r.Set(t.Context(), "2024-07"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2024-07", cachedMetamodel), []byte("truncated"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := r.Set(t.Context(), "2024-07")
	if err != nil || requests.Load() != 2 {
		t.Fatalf("Set over a damaged cache = %v after %d requests", err, requests.Load())
	}
	if _, ok := s.Metaclass("Old"); !ok {
		t.Error("the fetched release does not answer")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "2024-07", cachedMetamodel)); err != nil || string(data) != testEcore {
		t.Errorf("the cache was not rewritten: %v", err)
	}
}

func TestRemoteRewritesACacheThatLostAFile(t *testing.T) {
	for _, lost := range []string{cachedLibrary, cachedMetamodel, cachedContents, cachedLibrary + "/Systems Library/Lib.sysml"} {
		dir := t.TempDir()
		r, requests := serve(t, dir, map[string][]byte{"2024-07": goodArchive(t)})
		if _, err := r.Set(t.Context(), "2024-07"); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(dir, "2024-07", filepath.FromSlash(lost))); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Set(t.Context(), "2024-07"); err != nil || requests.Load() != 2 {
			t.Fatalf("without %s: Set = %v after %d requests", lost, err, requests.Load())
		}
		// The next start reads the release without the network.
		s, err := r.Set(t.Context(), "2024-07")
		if err != nil || requests.Load() != 2 {
			t.Fatalf("without %s: the cache was not rewritten: %v after %d requests", lost, err, requests.Load())
		}
		if a, err := s.Lookup("Lib::P"); err != nil || len(a.Declarations) != 1 {
			t.Errorf("without %s: Lib::P = %+v, %v", lost, a, err)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
			t.Errorf("without %s: cache directory holds %v, %v", lost, entries, err)
		}
	}
}

func TestRemoteWithoutACacheDirectoryAnswersFromMemory(t *testing.T) {
	r, requests := serve(t, "", map[string][]byte{"2024-07": goodArchive(t)})
	c := NewCatalog(r)
	first, err := c.Set(t.Context(), "2024-07")
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.Set(t.Context(), "2024-07")
	if err != nil || first != second || requests.Load() != 1 {
		t.Errorf("second Set = %p (first %p), %v after %d requests", second, first, err, requests.Load())
	}
	if !c.Remote() || NewCatalog(nil).Remote() {
		t.Error("a catalog reports remote exactly when it has one")
	}
}

func TestCatalogHoldsABoundedNumberOfFetchedReleases(t *testing.T) {
	archives := map[string][]byte{}
	ids := []string{"2024-01", "2024-02", "2024-03", "2024-04", "2024-05"}
	for _, id := range ids {
		archives[id] = goodArchive(t)
	}
	r, requests := serve(t, "", archives)
	c := NewCatalog(r)
	for _, id := range ids {
		if _, err := c.Set(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.loaded) != maxLoaded || len(c.order) != maxLoaded {
		t.Errorf("catalog holds %d releases (%v), want %d", len(c.loaded), c.order, maxLoaded)
	}
	if _, err := c.Set(t.Context(), ids[0]); err != nil || requests.Load() != int32(len(ids))+1 {
		t.Errorf("the evicted release was not fetched again: %v after %d requests", err, requests.Load())
	}
}

func TestCatalogDoesNotHoldOneReleaseBehindAnother(t *testing.T) {
	hung, release := make(chan struct{}), make(chan struct{})
	good := goodArchive(t)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if strings.HasSuffix(req.URL.Path, "/2024-01") {
			hung <- struct{}{}
			select {
			case <-release:
			case <-req.Context().Done():
				return
			}
		}
		_, _ = w.Write(good)
	}))
	t.Cleanup(srv.Close)
	r := NewRemote("")
	r.url = srv.URL + "/tags/"
	c := NewCatalog(r)

	first, cancelFirst := context.WithCancel(t.Context())
	results := make(chan error, 2)
	go func() { _, err := c.Set(first, "2024-01"); results <- err }()
	<-hung
	if _, err := c.Set(t.Context(), "2024-02"); err != nil {
		t.Fatalf("another release behind a hung fetch = %v", err)
	}
	// A second call for the hung release waits for it, and stops with its own call.
	waiting, cancelWaiting := context.WithCancel(t.Context())
	cancelWaiting()
	if _, err := c.Set(waiting, "2024-01"); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled wait = %v", err)
	}
	// One that outlives the first call's cancellation fetches for itself.
	go func() { _, err := c.Set(t.Context(), "2024-01"); results <- err }()
	cancelFirst()
	if err := <-results; !errors.Is(err, context.Canceled) {
		t.Errorf("the cancelled fetch = %v", err)
	}
	<-hung
	close(release)
	if err := <-results; err != nil {
		t.Errorf("the call that waited = %v", err)
	}
	if n := requests.Load(); n != 3 {
		t.Errorf("%d requests, want 3", n)
	}
}

func TestCatalogDownloadsABoundedNumberOfReleasesAtOnce(t *testing.T) {
	hung, release := make(chan struct{}), make(chan struct{})
	good := goodArchive(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hung <- struct{}{}
		<-release
		_, _ = w.Write(good)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	r := NewRemote("")
	r.url = srv.URL + "/tags/"
	c := NewCatalog(r)

	results := make(chan error, maxFetching+1)
	for i := range maxFetching {
		go func() { _, err := c.Set(t.Context(), fmt.Sprintf("2024-%02d", i+1)); results <- err }()
		<-hung
	}
	// Every slot is taken: one release more waits without a request, and stops with its call.
	past, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := c.Set(past, "2025-01"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a release past the bound = %v", err)
	}
	select {
	case <-hung:
		t.Fatal("a release past the bound was requested")
	default:
	}
	// A slot that frees is taken by the next release.
	go func() { _, err := c.Set(t.Context(), "2025-02"); results <- err }()
	release <- struct{}{}
	if err := <-results; err != nil {
		t.Fatal(err)
	}
	<-hung
}

// TestReleaseTagIsTheFormsThePilotUses holds the pattern to the forms of the
// pilot repository's tags, each with the tags that have it.
func TestReleaseTagIsTheFormsThePilotUses(t *testing.T) {
	for form, tags := range map[string][]string{
		"yyyy-mm":          {"2018-11", "2022-12", "2026-10"},
		"yyyy-mm.n":        {"2021-06.1", "2024-04.1", "2025-09.1"},
		"yyyy-mm<letter>":  {"2019-12a", "2021-02a", "2021-02b", "2021-05a"},
		"yyyy-mm-pre":      {"2026-05-pre"},
		"yyyy-mm-internal": {"2021-08-internal"},
	} {
		for _, tag := range tags {
			if !releaseTag.MatchString(tag) {
				t.Errorf("%s: %q is refused", form, tag)
			}
		}
	}
	for _, other := range []string{
		"2021-08-rc1", "2021-08-Internal", "2021-08-pre-internal", "2021-08internal", "2021-08-", "2021-08.", "2021-08.1234",
		"2021-08ab", "2021-08A", "2021-8", "21-08", "v2021-08", "2021_08", "2021-08 ", "2021-08\n", "2021-08\r\n", "\n2021-08",
	} {
		if releaseTag.MatchString(other) {
			t.Errorf("%q is accepted, and is no form of a pilot tag", other)
		}
	}
}

func TestRemoteRefusesWhatIsNotARelease(t *testing.T) {
	big := strings.Repeat("x", maxFileBytes+1)
	r, requests := serve(t, t.TempDir(), map[string][]byte{
		"2024-01": []byte("not gzip"),
		"2024-02": archive(t, entry{name: "sysml.library/Lib.sysml", body: "package Lib;"}),
		"2024-03": archive(t, entry{name: MetamodelPath, body: "<ecore:EPackage"}),
		"2024-04": archive(t, entry{name: MetamodelPath, body: strings.Replace(testEcore, "SysML/20240201", "Other", 1)}),
		"2024-05": archive(t, entry{name: MetamodelPath, body: testEcore}, entry{name: "sysml.library/Big.sysml", body: big}),
		"2024-06": goodArchive(t)[:200],
		"2019-12": archive(t, entry{name: MetamodelPath, body: strings.Replace(testEcore, `name="owner"`, `name="owner_comp"`, 1)}),
	})
	for id, want := range map[string]string{
		"2024-01": "the archive is not gzip",
		"2024-02": "the archive holds no org.omg.sysml/model/SysML.ecore",
		"2024-03": "org.omg.sysml/model/SysML.ecore: ",
		"2024-04": "is not https://www.omg.org/spec/SysML/<yyyymmdd>",
		"2024-05": "a file over",
		"2024-06": "read the archive",
		"2019-12": `release 2019-12: org.omg.sysml/model/SysML.ecore: Element::owner_comp: feature name "owner_comp" cannot form`,
		"2024-09": "release 2024-09 is not a tag of " + PilotRepository,
		"moved":   `release "moved" is not a release tag`,
	} {
		if _, err := r.Set(t.Context(), id); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Set(%s) = %v, want an error naming %q", id, err, want)
		}
	}
	before := requests.Load()
	for _, id := range []string{"../2024-07", "2024-07/../../x", "main", "2024-07?x=1", "20240-07", "", "2024-07\n", " 2024-07", "2024-07\n2024-08"} {
		if _, err := r.Set(t.Context(), id); err == nil || !strings.Contains(err.Error(), "is not a release tag") {
			t.Errorf("Set(%q) = %v, want it refused as no release tag", id, err)
		}
	}
	if requests.Load() != before {
		t.Error("a name that is no release tag reached the server")
	}
	if entries, _ := os.ReadDir(r.dir); len(entries) != 0 {
		t.Errorf("a refused release was cached: %v", entries)
	}
}

func TestRemoteRefusesAnArchiveThatExpandsPastTheBound(t *testing.T) {
	data := archive(t, entry{name: "skipped.bin", body: strings.Repeat("\x00", 1<<20)}, entry{name: MetamodelPath, body: testEcore})
	if len(data) > 1<<16 {
		t.Fatalf("the archive is %d bytes compressed, want it small", len(data))
	}
	if _, err := readArchive(bytes.NewReader(data), 1<<19); err == nil || !strings.Contains(err.Error(), "decompresses to more than") {
		t.Errorf("readArchive = %v, want the expansion refused", err)
	}
	kept := archive(t, entry{name: MetamodelPath, body: testEcore + strings.Repeat(" ", 1<<20)})
	if _, err := readArchive(bytes.NewReader(kept), 1<<19); err == nil || !strings.Contains(err.Error(), "decompresses to more than") {
		t.Errorf("readArchive = %v, want the expansion refused inside a kept file", err)
	}
	if _, err := readArchive(bytes.NewReader(data), 2<<20); err != nil {
		t.Errorf("an archive within the bound: %v", err)
	}
}

func TestRemoteReadsAReleaseOlderThanTheDatedNamespace(t *testing.T) {
	old := strings.Replace(testEcore, "https://www.omg.org/spec/SysML/20240201", "http://www.omg.org/spec/SysML/2.0", 1)
	r, _ := serve(t, t.TempDir(), map[string][]byte{"2021-02a": archive(t, entry{name: MetamodelPath, body: old})})
	s, err := r.Set(t.Context(), "2021-02a")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Release(); got.Metamodel != "2.0" || got.MetamodelURI != "http://www.omg.org/spec/SysML/2.0" {
		t.Errorf("release = %+v", got)
	}
	if _, ok := s.Metaclass("Old"); !ok {
		t.Error("the metamodel of the older release was not read")
	}
}

func TestRemoteDoesNotFollowARedirect(t *testing.T) {
	r, _ := serve(t, "", map[string][]byte{"2024-07": goodArchive(t)})
	r.url = strings.TrimSuffix(r.url, "/") + "/moved?"
	var fetch *FetchError
	if _, err := r.Set(t.Context(), "2024-07"); !errors.As(err, &fetch) || !strings.Contains(err.Error(), "302") {
		t.Errorf("a redirected fetch = %v, want it refused with the status", err)
	}
}

func TestRemoteStopsWhenTheCallIsCancelled(t *testing.T) {
	r, _ := serve(t, "", map[string][]byte{"2024-07": goodArchive(t)})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.Set(ctx, "2024-07"); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled fetch = %v", err)
	}
}

func TestCatalogFromEnvironmentFetchesOnlyWhenAsked(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for value, want := range map[string]bool{"": false, "0": false, "no": false, "1": true, "true": true, "TRUE": true} {
		t.Setenv(RemoteEnvVar, value)
		if got := CatalogFromEnvironment().Remote(); got != want {
			t.Errorf("%s=%q: remote = %v, want %v", RemoteEnvVar, value, got, want)
		}
	}
	t.Setenv(RemoteEnvVar, "1")
	c := CatalogFromEnvironment()
	if CatalogFromEnvironment() != c {
		t.Error("one environment yielded two catalogs, each holding its own fetched releases")
	}
	if want := filepath.Join(os.Getenv("XDG_CACHE_HOME"), "sysml-ls", "reference"); c.remote.dir != want {
		t.Errorf("cache directory = %q, want %q", c.remote.dir, want)
	}
}
