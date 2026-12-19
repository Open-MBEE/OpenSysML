// Package libs loads SysML/KerML standard-library files (bundled via embed.FS
// or overridden on disk) and maintains a persistent cache of their indexed
// symbols. See spec section 10.
package libs

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	extensionslibrary "github.com/Open-MBEE/OpenSysML-Extensions-Library"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/envvar"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs/errata"
)

//go:embed stdlib
var stdlibFS embed.FS

// ExtensionsDir is the directory the Extensions Library module's files are
// served under, beside the OMG library embedded from stdlib/.
const ExtensionsDir = "OpenSysML Libraries"

// extensionsContract is the one module file served under ExtensionsDir that
// the module keeps outside its libraries/ directory.
const extensionsContract = "engine-contract.json"

// extensionsPath maps a Source name to its path in the Extensions Library
// module, false for a name outside ExtensionsDir.
func extensionsPath(name string) (string, bool) {
	rel, ok := strings.CutPrefix(name, ExtensionsDir+"/")
	if !ok {
		return "", false
	}
	if rel == extensionsContract {
		return rel, true
	}
	return "libraries/" + rel, true
}

// Source yields standard-library file contents by relative path
// (e.g. "Kernel Libraries/Kernel Data Type Library/ScalarValues.kerml").
type Source interface {
	// List returns the relative paths of available library files, sorted.
	List() []string
	// Read returns the bytes of the named library file, or an error.
	Read(name string) ([]byte, error)
}

// LibraryPathEnvVar names the directory to load the standard library from
// instead of the embedded copy. The legacy SYSML_LIBRARY_PATH name remains
// accepted; the OPENSYSML_ name wins when both are set.
const LibraryPathEnvVar = "OPENSYSML_LIBRARY_PATH"

// DefaultSource returns the source LibraryPathEnvVar names when that
// environment variable is set and non-empty — a directory of library files, a
// project interchange archive, or a directory of archives — otherwise
// BundledSource. An override is read as it stands: its text is the caller's
// to correct.
func DefaultSource() Source {
	if path := envvar.Lookup(LibraryPathEnvVar); path != "" {
		return libraryPathSource(path)
	}
	return BundledSource()
}

// LibraryPath is the directory LibraryPathEnvVar names, "" when the bundled
// library is in use: the directory the names of DefaultSource's files are
// relative to.
func LibraryPath() string { return envvar.Lookup(LibraryPathEnvVar) }

// EmbeddedSource returns the standard library exactly as OMG published it,
// whatever LibraryPathEnvVar says. It is the text the declared errata are
// verified against; BundledSource is what a process loads.
func EmbeddedSource() Source {
	return &embedSource{}
}

// BundledSource returns the standard library a process loads when no directory
// overrides it: the published text with the corrections declared in the errata
// package beside it applied on read. The embedded snapshot is generated from it.
// A registry that fails to load makes every read fail rather than serve the
// published text uncorrected.
func BundledSource() Source {
	overlay, err := errata.Library()
	if err != nil {
		return &failingSource{published: EmbeddedSource(), err: err}
	}
	return overlay.LibrarySource(EmbeddedSource())
}

// failingSource lists the published files and fails to read any of them.
type failingSource struct {
	published Source
	err       error
}

func (s *failingSource) List() []string { return s.published.List() }

func (s *failingSource) Read(name string) ([]byte, error) {
	return nil, fmt.Errorf("libs: %s: errata registry: %w", name, s.err)
}

// NewDirSource returns a Source that reads .kerml/.sysml files from dir.
func NewDirSource(dir string) Source {
	return &dirSource{dir: dir}
}

// isModelFile reports whether a library path names a KerML or SysML file.
func isModelFile(path string) bool {
	return strings.HasSuffix(path, ".kerml") || strings.HasSuffix(path, ".sysml")
}

type embedSource struct{}

func (s *embedSource) List() []string {
	var out []string
	// The walk function returns errors only to stop the walk; an unreadable
	// embedded FS is a build-time impossibility.
	_ = fs.WalkDir(stdlibFS, "stdlib", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		// Only include .kerml and .sysml files, skip LICENSE/NOTICE
		if isModelFile(path) {
			// Strip "stdlib/" prefix to get relative path
			relPath := strings.TrimPrefix(path, "stdlib/")
			out = append(out, relPath)
		}
		return nil
	})
	units, _ := fs.ReadDir(extensionslibrary.FS(), "libraries")
	for _, unit := range units {
		if name := unit.Name(); isModelFile(name) {
			out = append(out, ExtensionsDir+"/"+name)
		}
	}
	sort.Strings(out)
	return out
}

func (s *embedSource) Read(name string) ([]byte, error) {
	if path, ok := extensionsPath(name); ok {
		return fs.ReadFile(extensionslibrary.FS(), path)
	}
	return stdlibFS.ReadFile("stdlib/" + name)
}

type dirSource struct{ dir string }

func (s *dirSource) List() []string {
	var out []string
	// A directory that cannot be walked yields no library files, which callers
	// handle as an empty source.
	_ = filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		// Only include .kerml and .sysml files
		if isModelFile(path) {
			// Get relative path from base dir
			relPath, err := filepath.Rel(s.dir, path)
			if err == nil {
				out = append(out, relPath)
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// resolvedDir is dir, absolute and with its symbolic links followed. A relative dir is
// taken from the working directory as the system resolves it, not as $PWD spells it.
func resolvedDir(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		if wd, err = filepath.EvalSymlinks(wd); err != nil {
			return "", err
		}
		if fromWorkingDirectory(dir) {
			// Joined uncleaned: a ".." after a link must leave the link's target.
			dir = wd + string(filepath.Separator) + dir
		} else if dir, err = filepath.Abs(dir); err != nil {
			return "", err
		}
	}
	return filepath.EvalSymlinks(dir)
}

// fromWorkingDirectory reports whether a path that is not absolute starts at the working
// directory; on Windows one naming a drive or starting at a drive's root does not.
func fromWorkingDirectory(dir string) bool {
	return filepath.VolumeName(dir) == "" && (dir == "" || !os.IsPathSeparator(dir[0]))
}

func (s *dirSource) Read(name string) ([]byte, error) {
	// Subdirectories are allowed; escaping the base directory is not, by a ".."
	// element or by a symbolic link that leads out of it.
	if !filepath.IsLocal(name) {
		return nil, fmt.Errorf("libs: invalid library file path %q", name)
	}
	// A root confines the read by itself, and opens the directory as the system
	// resolves it, so the common file is read without resolving any path here.
	data, err := readInRoot(s.dir, name)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return data, err
	}
	// A root also refuses a link that stays inside it by an absolute target or a
	// "..": resolving the directory and the file first reads through those.
	dir, err := resolvedDir(s.dir)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(dir, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("libs: library file %q is outside the library directory", name)
	}
	return readInRoot(dir, rel)
}

// readInRoot reads the file a local name names under dir, following no link out of dir.
func readInRoot(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(name)
}
