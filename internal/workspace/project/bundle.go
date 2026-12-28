package project

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// archiveEpoch is the modification time every member of a written archive
// carries — the earliest ZIP can hold, as the OMG's archives do — so the bytes
// written depend on the content alone.
var archiveEpoch = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// Metamodel IRIs the metadata file names (§10.3, Table 13), the KerML one
// being what an archive without the field is read as.
const (
	MetamodelKerML = "https://www.omg.org/spec/KerML/20250201"
	MetamodelSysML = "https://www.omg.org/spec/SysML/20250201"
)

// checkProjectDir reports a dir that does not exist, is not a directory or
// holds no project interchange file; other failures are left to the read.
func checkProjectDir(dir string) error {
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("no such directory")
	case errors.Is(err, syscall.ENOTDIR), err == nil && !info.IsDir():
		return errors.New("not a directory")
	case err != nil:
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, ProjectFile)); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the directory holds no %s, so it is not a project", ProjectFile)
	}
	return nil
}

// Bundle archives the project directory dir as a project interchange archive
// (KerML 1.0 §10.3) and returns its bytes with the project they hold. A
// .meta.json the directory has is kept and decides the members: the two
// manifests and exactly the files it records (checksum keys and index
// targets), each of which must exist. Without one, the members are what §10.3
// says an archive holds — the model files under dir, outside hidden entries,
// library directories and nested projects — and a .meta.json written from
// them. The archive is deterministic: members sorted, each with the same
// fixed time.
func Bundle(dir string) ([]byte, *Interchange, error) {
	if err := checkProjectDir(dir); err != nil {
		return nil, nil, err
	}
	project, err := ReadInterchange(dir)
	if err != nil {
		return nil, nil, err
	}
	members, err := bundleMembers(dir)
	if err != nil {
		return nil, nil, err
	}
	if _, ok := members[MetaFile]; !ok {
		meta, err := generateMeta(members)
		if err != nil {
			return nil, nil, err
		}
		members[MetaFile] = meta
	}
	names := make([]string, 0, len(members))
	for name := range members {
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range names {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: archiveEpoch}
		h.SetMode(0o644)
		f, err := w.CreateHeader(h)
		if err != nil {
			return nil, nil, err
		}
		if _, err := f.Write(members[name]); err != nil {
			return nil, nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, nil, err
	}
	// The archive is read back as a consumer would, so a .meta.json the
	// directory kept is checked against the files it describes.
	if _, err := ParseArchive(dir, buf.Bytes()); err != nil {
		var ae *ArchiveError
		if errors.As(err, &ae) {
			err = ae.Err
		}
		return nil, nil, err
	}
	return buf.Bytes(), project, nil
}

// bundleMembers reads the files of dir that an archive of it holds, keyed by
// their slash-separated path under dir: the files its .meta.json records, or
// its model files when it has none.
func bundleMembers(dir string) (map[string][]byte, error) {
	tree, err := openTree(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tree.root.Close() }()
	path := filepath.Join(tree.path, MetaFile)
	meta, err := tree.readFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return modelMembers(tree)
	}
	if err != nil {
		info, lerr := os.Lstat(path)
		return nil, unfollowed(MetaFile, lerr == nil && info.Mode()&fs.ModeSymlink != 0, err)
	}
	return recordedMembers(tree, meta)
}

// tree is a project directory being archived: its path, absolute with links
// resolved, and a handle on it that no read leaves.
type tree struct {
	path string
	root *os.Root
}

func openTree(dir string) (*tree, error) {
	// Absolute, as a link's absolute target resolves, so the two compare.
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	path, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	return &tree{path: path, root: root}, nil
}

// errOutside reports a path whose links lead out of the directory being archived.
var errOutside = errors.New("resolves outside the project directory")

// within resolves the links of path and returns it relative to the tree.
func (t *tree) within(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(t.path, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s %w", path, errOutside)
	}
	return rel, nil
}

// readFile reads path through the handle, so a link put in its way after
// within resolved it still cannot lead the read outside.
func (t *tree) readFile(path string) ([]byte, error) {
	rel, err := t.within(path)
	if err != nil {
		return nil, err
	}
	return t.root.ReadFile(rel)
}

// readDir lists path as readFile reads one.
func (t *tree) readDir(path string) ([]fs.DirEntry, error) {
	rel, err := t.within(path)
	if err != nil {
		return nil, err
	}
	d, err := t.root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	entries, err := d.ReadDir(-1)
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, err
}

// unfollowed names the member a read failed on when a link, or one on the way to it, is why.
func unfollowed(member string, link bool, err error) error {
	if link || errors.Is(err, errOutside) {
		return fmt.Errorf("%s is a link the archive cannot follow: %w", member, err)
	}
	return err
}

// recordedMembers reads the files the directory's .meta.json content records, with the two manifests;
// a recorded file missing, not regular, or reached through a link leading outside is an error naming it.
func recordedMembers(t *tree, content []byte) (map[string][]byte, error) {
	meta, err := ParseMeta(content)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", MetaFile, err)
	}
	recorded := append([]string{ProjectFile}, sortedKeys(meta.Checksum)...)
	for _, name := range sortedKeys(meta.Index) {
		recorded = append(recorded, meta.Index[name])
	}
	members := map[string][]byte{MetaFile: content}
	for _, name := range recorded {
		member, err := normalizeMemberPath(name)
		if err != nil {
			return nil, fmt.Errorf("%s records %q: %w", MetaFile, name, err)
		}
		if _, done := members[member]; done {
			continue
		}
		// Joined to the tree's own path, absolute as its reads compare.
		path := filepath.Join(t.path, filepath.FromSlash(member))
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s records %s, which is not in the directory", MetaFile, member)
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s records %s, which is not a regular file", MetaFile, member)
		}
		if err := confinedTo(t.path, filepath.Dir(path)); err != nil {
			return nil, fmt.Errorf("%s records %s, which %w", MetaFile, member, err)
		}
		content, err := t.readFile(path)
		if errors.Is(err, errOutside) {
			return nil, fmt.Errorf("%s records %s, which %w", MetaFile, member, err)
		}
		if err != nil {
			return nil, err
		}
		members[member] = content
	}
	return members, nil
}

// modelMembers reads the project file and model files of a directory without a .meta.json (§10.3),
// less hidden entries, library directories and nested projects; links are followed inside it only.
func modelMembers(t *tree) (map[string][]byte, error) {
	members := map[string][]byte{}
	if err := t.walk(t.path, "", map[string]bool{}, members); err != nil {
		return nil, err
	}
	return members, nil
}

// walk adds to members the files modelMembers keeps under dir, whose slash-separated path
// under the tree is rel; visited holds the resolved directories dir is under, ending a link cycle.
func (t *tree) walk(dir, rel string, visited map[string]bool, members map[string][]byte) error {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if visited[resolved] {
		return nil
	}
	visited[resolved] = true
	defer delete(visited, resolved)
	entries, err := t.readDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		member := e.Name()
		if rel != "" {
			member = rel + "/" + e.Name()
		}
		// Hidden entries are no members, whatever they are or lead to.
		if strings.HasPrefix(e.Name(), ".") && member != ProjectFile {
			continue
		}
		named := member == ProjectFile || IsModelFile(member)
		link := e.Type()&fs.ModeSymlink != 0
		info, err := os.Stat(path) // resolves a link to what it points at
		if err != nil {
			// A link that names no member is passed over; so is a dangling one, with no file to archive.
			if link && (!named || errors.Is(err, fs.ErrNotExist)) {
				continue
			}
			return unfollowed(member, link, err)
		}
		switch {
		case info.IsDir():
			// A project nested in the directory is a project of its own, bundled on its own.
			if IsLibraryDir(dir, e.Name()) || IsProjectDir(path) {
				continue
			}
			if _, err := t.within(path); err != nil {
				return unfollowed(member, link, err)
			}
			if err := t.walk(path, member, visited, members); err != nil {
				return err
			}
		case info.Mode().IsRegular() && named:
			content, err := t.readFile(path)
			if err != nil {
				return unfollowed(member, link, err)
			}
			members[member] = content
		}
	}
	return nil
}

// generateMeta writes the .meta.json of a project directory that has none:
// the index of the top-level namespaces each model file declares, a SHA256
// checksum of every member, and the metamodel of the files' notation.
func generateMeta(members map[string][]byte) ([]byte, error) {
	meta := Meta{Index: map[string]string{}, Checksum: map[string]Checksums{}, Metamodel: MetamodelKerML}
	for _, name := range slices.Sorted(maps.Keys(members)) {
		content := members[name]
		if strings.HasSuffix(name, ".sysml") {
			meta.Metamodel = MetamodelSysML
		}
		if IsModelFile(name) {
			p := parser.New(source.New(name, content))
			root := p.ParseFile()
			// A file cut at the nesting bound was not read to its end, so its index would be partial.
			for _, d := range p.Diagnostics {
				if d.Code == parser.CodeNestingTooDeep {
					return nil, fmt.Errorf("%s nests deeper than the parser reads (%d levels), so its namespaces cannot be indexed", name, parser.MaxNestingDepth)
				}
			}
			for _, declared := range declaredNames(root.Members) {
				if other, dup := meta.Index[declared]; dup && other != name {
					return nil, fmt.Errorf("%s and %s both declare %s; a project's namespace is flat (KerML 1.0 §10.3)", other, name, declared)
				}
				meta.Index[declared] = name
			}
		}
		sum := sha256.Sum256(content)
		meta.Checksum[name] = Checksums{{Value: hex.EncodeToString(sum[:]), Algorithm: "SHA256"}}
	}
	meta.Created = createdTime().UTC().Format(time.RFC3339)
	return marshalMeta(meta)
}

// createdTime is the creation time a generated .meta.json records: the
// SOURCE_DATE_EPOCH of a reproducible build when set, else the archive epoch,
// since the clock would make two runs of the same directory differ.
func createdTime() time.Time {
	if seconds, err := strconv.ParseInt(os.Getenv("SOURCE_DATE_EPOCH"), 10, 64); err == nil && seconds >= 0 {
		return time.Unix(seconds, 0)
	}
	return archiveEpoch
}

// marshalMeta writes the metadata as the schema spells it, a checksum
// recorded once as one object.
func marshalMeta(meta Meta) ([]byte, error) {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Unbundle materializes the archive as a project directory at dir, which must
// not exist or be empty, so an archive never overwrites a file that was there.
// Members are written under their archive paths, which OpenArchive has already
// confined to the directory.
func Unbundle(a *Archive, dir string) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s exists and is not empty; unbundle into a new or empty directory", dir)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for _, name := range a.Names() {
		content, err := a.Read(name)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}
		if err := confinedTo(dir, filepath.Dir(path)); err != nil {
			return err
		}
		if err := writeNew(path, content); err != nil {
			return err
		}
	}
	return nil
}

// confinedTo fails unless parent, links resolved, still lies under dir, so a
// link planted among the directories being written cannot lead outside.
func confinedTo(dir, parent string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s resolves outside %s", parent, dir)
	}
	return nil
}

// writeNew creates path, refusing one that exists in any form, a link included.
func writeNew(path string, content []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a member path validated against the archive's directory.
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
