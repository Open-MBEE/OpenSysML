package reference

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ecore"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// RemoteEnvVar, set to 1 or true, lets the reference tools fetch a release
// the build does not carry from the OMG submission team's repository.
const RemoteEnvVar = "OPENSYSML_REFERENCE_REMOTE"

// archiveURL is where GitHub serves the tree of a tag as one archive.
const archiveURL = "https://codeload.github.com/Systems-Modeling/SysML-v2-Pilot-Implementation/tar.gz/refs/tags/"

// The bounds on one fetched release. The pilot's archive is about 20 MB and
// the files kept from it about 3 MB.
const (
	maxArchiveBytes = 256 << 20
	// maxExpandedBytes bounds what the archive decompresses to, skipped entries included.
	maxExpandedBytes = 2 << 30
	maxFileBytes     = 16 << 20
	maxKeptBytes     = 64 << 20
	maxKeptFiles     = 4096
	fetchTimeout     = 5 * time.Minute
)

// releaseTag is the forms of the pilot's tags, whole: 2025-12, 2025-09.1,
// 2021-02a, 2026-05-pre, 2021-08-internal.
var releaseTag = regexp.MustCompile(`\A\d{4}-\d{2}(\.\d{1,3}|[a-z])?(-pre|-internal)?\z`)

var commitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// The files of a release as the cache directory holds them.
const (
	cachedMetamodel = "SysML.ecore"
	cachedCommit    = "commit"
	cachedLibrary   = "library"
	// cachedContents records how many library files and bytes the directory holds when whole.
	cachedContents = "contents"
)

// Remote fetches releases from the pilot repository, keeping each under a
// cache directory so it is downloaded once.
type Remote struct {
	// dir holds one directory per release; empty keeps fetched releases in memory only.
	dir    string
	url    string
	client *http.Client
}

// NewRemote fetches into cacheDir, or keeps releases in memory when it is empty.
func NewRemote(cacheDir string) *Remote {
	return &Remote{dir: cacheDir, url: archiveURL, client: &http.Client{
		Timeout: fetchTimeout,
		// The archive is served directly; a redirect would leave the one host fetched from.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// content is what one release contributes: its metamodel, its library files
// by name under sysml.library, and the commit the tag names.
type content struct {
	metamodel []byte
	commit    string
	library   memoryLibrary
}

// memoryLibrary is a library held in memory.
type memoryLibrary map[string][]byte

func (m memoryLibrary) List() []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (m memoryLibrary) Read(name string) ([]byte, error) {
	data, ok := m[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return data, nil
}

// Set yields the content of the release tagged id, from the cache or else
// fetched and cached.
func (r *Remote) Set(ctx context.Context, id string) (*Set, error) {
	if !releaseTag.MatchString(id) {
		return nil, fmt.Errorf("release %q is not a release tag such as 2025-12 or 2025-09.1", id)
	}
	// A cached release that no longer reads is fetched again, and store replaces it.
	if set, err := r.cachedSet(id); err == nil {
		return set, nil
	}
	c, err := r.fetch(ctx, id)
	if err != nil {
		return nil, err
	}
	set, err := c.set(id)
	if err != nil {
		return nil, err
	}
	r.store(id, c)
	return set, nil
}

func (r *Remote) cachedSet(id string) (*Set, error) {
	c, err := r.cached(id)
	if err != nil {
		return nil, err
	}
	return c.set(id)
}

func (c *content) set(id string) (*Set, error) {
	pkg, err := ecore.Read(c.metamodel)
	if err != nil {
		return nil, fmt.Errorf("release %s: %s: %w", id, MetamodelPath, err)
	}
	model, err := pkg.Model()
	if err != nil {
		return nil, fmt.Errorf("release %s: %s: %w", id, MetamodelPath, err)
	}
	classes := make([]ontology.Class, len(model.Classes))
	for i, c := range model.Classes {
		classes[i] = ontology.Class{Name: c.Name, Abstract: c.Abstract, Parents: c.Parents}
	}
	enums := make([]ontology.Enumeration, len(model.Enumerations))
	for i, e := range model.Enumerations {
		enums[i] = ontology.Enumeration{Name: e.Name, Literals: e.Literals}
	}
	properties := make([]ontology.Property, len(model.Properties))
	for i, p := range model.Properties {
		kind := ontology.DatatypeProperty
		if p.Kind == "ObjectProperty" {
			kind = ontology.ObjectProperty
		}
		properties[i] = ontology.Property{
			Name: p.Name, DefiningClass: p.DefiningClass, IRI: p.IRI, Kind: kind, Range: p.Range,
			Lower: p.Lower, Upper: p.Upper, Many: p.Many, Ordered: p.Ordered, Nonunique: p.Nonunique, Derived: p.Derived,
			Default: p.Default, HasDefault: p.HasDefault, Redefines: p.Redefines, Subsets: p.Subsets, Opposite: p.Opposite,
		}
	}
	release := Release{ID: id, Metamodel: model.Version, MetamodelURI: model.NsURI, Repository: PilotRepository, Commit: c.commit}
	return NewSet(release, classes, properties, enums, c.library), nil
}

// FetchError reports a release that could not be reached, as against one
// that does not exist or does not read.
type FetchError struct {
	Release string
	Err     error
}

func (e *FetchError) Error() string {
	return fmt.Sprintf("fetch release %s from %s: %v", e.Release, PilotRepository, e.Err)
}

func (e *FetchError) Unwrap() error { return e.Err }

// fetch downloads the archive of the tag and keeps the metamodel and the
// library files out of it.
func (r *Remote) fetch(ctx context.Context, id string) (*content, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url+id, nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, &FetchError{Release: id, Err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("release %s is not a tag of %s", id, PilotRepository)
	case resp.StatusCode != http.StatusOK:
		return nil, &FetchError{Release: id, Err: errors.New(resp.Status)}
	}
	c, err := readArchive(io.LimitReader(resp.Body, maxArchiveBytes+1), maxExpandedBytes)
	if err != nil {
		return nil, fmt.Errorf("release %s: %w", id, err)
	}
	return c, nil
}

// readArchive reads the kept files out of a gzipped tar laid out as GitHub
// archives a tag, decompressing no more than expanded bytes.
func readArchive(r io.Reader, expanded int64) (*content, error) {
	counted := &countingReader{r: r}
	gz, err := gzip.NewReader(counted)
	if err != nil {
		return nil, fmt.Errorf("the archive is not gzip: %w", err)
	}
	c := &content{library: memoryLibrary{}}
	kept := int64(0)
	plain := &countingReader{r: io.LimitReader(gz, expanded+1)}
	tr := tar.NewReader(plain)
	for {
		hdr, err := tr.Next()
		if counted.n > maxArchiveBytes {
			return nil, fmt.Errorf("the archive is larger than %d bytes", maxArchiveBytes)
		}
		if plain.n > expanded {
			return nil, fmt.Errorf("the archive decompresses to more than %d bytes", expanded)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read the archive: %w", err)
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			if sha := hdr.PAXRecords["comment"]; commitSHA.MatchString(sha) {
				c.commit = sha
			}
			continue
		}
		name, keep := keptName(hdr)
		if !keep {
			continue
		}
		if hdr.Size > maxFileBytes || kept+hdr.Size > maxKeptBytes || len(c.library) >= maxKeptFiles {
			return nil, fmt.Errorf("%s: the release holds more than %d files or %d bytes, or a file over %d bytes",
				hdr.Name, maxKeptFiles, maxKeptBytes, maxFileBytes)
		}
		data, err := io.ReadAll(io.LimitReader(tr, hdr.Size))
		if plain.n > expanded {
			return nil, fmt.Errorf("the archive decompresses to more than %d bytes", expanded)
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", hdr.Name, err)
		}
		kept += int64(len(data))
		if name == MetamodelPath {
			c.metamodel = data
		} else {
			c.library[strings.TrimPrefix(name, LibraryPath+"/")] = data
		}
	}
	if c.metamodel == nil {
		return nil, fmt.Errorf("the archive holds no %s", MetamodelPath)
	}
	return c, nil
}

// keptName is the entry's path below the archive's top-level directory when
// the entry is the metamodel or a model file of the library.
func keptName(hdr *tar.Header) (string, bool) {
	if hdr.Typeflag != tar.TypeReg {
		return "", false
	}
	_, name, ok := strings.Cut(hdr.Name, "/")
	if !ok || path.Clean(name) != name || !fs.ValidPath(name) {
		return "", false
	}
	if name == MetamodelPath {
		return name, true
	}
	return name, strings.HasPrefix(name, LibraryPath+"/") && isModelFile(name)
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// cached reads the release back from the cache directory.
func (r *Remote) cached(id string) (*content, error) {
	if r.dir == "" {
		return nil, fs.ErrNotExist
	}
	root, err := os.OpenRoot(filepath.Join(r.dir, id))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	c := &content{library: memoryLibrary{}}
	if c.metamodel, err = readBounded(root.FS(), cachedMetamodel); err != nil {
		return nil, err
	}
	if sha, err := readBounded(root.FS(), cachedCommit); err == nil && commitSHA.Match(sha) {
		c.commit = string(sha)
	}
	kept := int64(len(c.metamodel))
	err = fs.WalkDir(root.FS(), cachedLibrary, func(name string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !isModelFile(name) {
			return err
		}
		data, err := readBounded(root.FS(), name)
		if err != nil {
			return err
		}
		if kept += int64(len(data)); kept > maxKeptBytes || len(c.library) >= maxKeptFiles {
			return fmt.Errorf("%s holds more than a release does", cachedLibrary)
		}
		c.library[strings.TrimPrefix(name, cachedLibrary+"/")] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	want, err := readBounded(root.FS(), cachedContents)
	if err != nil {
		return nil, err
	}
	if string(want) != c.contents() {
		return nil, fmt.Errorf("the cached release holds %s, and was written holding %s", c.contents(), want)
	}
	return c, nil
}

// contents is the number of library files and the bytes of the metamodel and the library.
func (c *content) contents() string {
	size := len(c.metamodel)
	for _, data := range c.library {
		size += len(data)
	}
	return fmt.Sprintf("%d files, %d bytes", len(c.library), size)
}

func readBounded(fsys fs.FS, name string) ([]byte, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, fmt.Errorf("%s is over %d bytes", name, maxFileBytes)
	}
	return data, nil
}

// store writes the release under the cache directory, whole or not at all.
// A release that cannot be cached is still answered from memory.
func (r *Remote) store(id string, c *content) {
	if r.dir == "" {
		return
	}
	if err := os.MkdirAll(r.dir, 0o750); err != nil {
		return
	}
	tmp, err := os.MkdirTemp(r.dir, id+".tmp-")
	if err != nil {
		return
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := c.writeTo(tmp); err != nil {
		return
	}
	target := filepath.Join(r.dir, id)
	if os.Rename(tmp, target) == nil {
		return
	}
	// A release another process cached meanwhile is the same content; a
	// directory that does not read back is what was fetched over, and is replaced.
	if _, err := r.cachedSet(id); err != nil {
		_ = os.RemoveAll(target)
		_ = os.Rename(tmp, target)
	}
}

func (c *content) writeTo(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(cachedMetamodel, c.metamodel, 0o600); err != nil {
		return err
	}
	if err := root.WriteFile(cachedContents, []byte(c.contents()), 0o600); err != nil {
		return err
	}
	if c.commit != "" {
		if err := root.WriteFile(cachedCommit, []byte(c.commit), 0o600); err != nil {
			return err
		}
	}
	for name, data := range c.library {
		target := path.Join(cachedLibrary, name)
		if err := root.MkdirAll(path.Dir(target), 0o750); err != nil {
			return err
		}
		if err := root.WriteFile(target, data, 0o600); err != nil {
			return err
		}
	}
	return nil
}
