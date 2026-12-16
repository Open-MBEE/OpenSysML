// Package reference looks up one OMG SysML v2 release's metamodel and standard
// library, each answer with the release it was read from and its upstream source.
package reference

import (
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// PilotRepository is the repository OMG's SysML v2 Submission Team publishes
// the metamodel and the standard library in, tagged once per release.
const PilotRepository = "https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation"

// MetamodelPath and LibraryPath are where a release keeps the metamodel and
// the standard library, relative to the repository root.
const (
	MetamodelPath = "org.omg.sysml/model/SysML.ecore"
	LibraryPath   = "sysml.library"
)

// ExtensionCommit is the commit go.mod requires the Extensions Library module
// at, which bundles the OpenSysML Libraries, and extensionPath their directory at it.
const (
	ExtensionCommit = "4c250978b694ed65b73e2b25a696f03ed16a8c0c"
	extensionPath   = "libraries"
)

// metamodelNamespace is the namespace the metamodel version is the last segment of.
const metamodelNamespace = "https://www.omg.org/spec/SysML/"

// Release identifies one published release of the metamodel and the library.
type Release struct {
	// ID is the release's tag in PilotRepository ("2026-10").
	ID string `json:"id"`
	// Metamodel is the OMG metamodel version its namespace URI ends in: a date
	// ("20250201"), or "2.0" in the releases before 2023-02.
	Metamodel string `json:"metamodel"`
	// MetamodelURI is the metamodel's namespace URI.
	MetamodelURI string `json:"metamodelUri"`
	// Repository is the repository the release is a tag of.
	Repository string `json:"repository"`
	// Commit is the commit the tag names, when known.
	Commit string `json:"commit,omitempty"`
	// Bundled reports the release this build carries and analyzes models against.
	Bundled bool `json:"bundled"`
}

// Source says where an answer was read from.
type Source struct {
	// Release is the ID of the release the file belongs to; empty for a file
	// that is no part of an OMG release.
	Release string `json:"release,omitempty"`
	// Repository is the repository holding the file.
	Repository string `json:"repository"`
	// Path is the file, relative to the repository root.
	Path string `json:"path,omitempty"`
	// Line is the 1-based line of the declaration, when the answer has one.
	Line int `json:"line,omitempty"`
	// URL opens the file at the release, at Line when there is one.
	URL string `json:"url"`
}

// Set is the reference content of one release.
type Set struct {
	release Release
	classes map[string]ontology.Class
	enums   map[string]ontology.Enumeration
	// props holds each class's own properties in the metamodel's order.
	props map[string][]ontology.Property
	names []string

	library libs.Source
	once    sync.Once
	decls   *declarations
	err     error
}

// BundledRelease is the release this build was generated from.
func BundledRelease() Release {
	return Release{
		ID:           ontology.SourceTag,
		Metamodel:    ontology.Version,
		MetamodelURI: metamodelNamespace + ontology.Version,
		Repository:   PilotRepository,
		Commit:       ontology.SourceCommit,
		Bundled:      true,
	}
}

var bundled = sync.OnceValue(func() *Set {
	return NewSet(BundledRelease(), ontology.Classes(), ontology.Properties(), ontology.Enumerations(), libs.EmbeddedSource())
})

// Bundled is the reference content this build carries: the generated metamodel
// table and the embedded library as published, whatever library a process loads.
func Bundled() *Set { return bundled() }

// NewSet assembles the reference content of a release from its metamodel
// tables and the source of its library files.
func NewSet(release Release, classes []ontology.Class, properties []ontology.Property, enums []ontology.Enumeration, library libs.Source) *Set {
	s := &Set{
		release: release,
		classes: make(map[string]ontology.Class, len(classes)),
		enums:   make(map[string]ontology.Enumeration, len(enums)),
		props:   map[string][]ontology.Property{},
		library: library,
	}
	for _, c := range classes {
		s.classes[c.Name] = c
		s.names = append(s.names, c.Name)
	}
	for _, e := range enums {
		s.enums[e.Name] = e
		s.names = append(s.names, e.Name)
	}
	for _, p := range properties {
		s.props[p.DefiningClass] = append(s.props[p.DefiningClass], p)
	}
	sort.Strings(s.names)
	return s
}

// Release is the release the set answers about.
func (s *Set) Release() Release { return s.release }

// metamodelSource is the metamodel file of the set's release.
func (s *Set) metamodelSource() Source {
	return Source{
		Release:    s.release.ID,
		Repository: s.release.Repository,
		Path:       MetamodelPath,
		URL:        blobURL(s.release, MetamodelPath, 0),
	}
}

// librarySource locates a line of a library file: in the release for an OMG
// file, in the extension libraries' repository for one of this implementation's.
func (s *Set) librarySource(name string, line int) Source {
	if isExtension(name) {
		repo := strings.TrimSuffix(identity.ExtensionPrefix, "/")
		upstream := extensionPath + "/" + path.Base(name)
		u := repo + "/blob/" + ExtensionCommit + "/" + escapePath(upstream)
		if line > 0 {
			u += fmt.Sprintf("#L%d", line)
		}
		return Source{Repository: repo, Path: upstream, Line: line, URL: u}
	}
	file := LibraryPath + "/" + name
	return Source{
		Release:    s.release.ID,
		Repository: s.release.Repository,
		Path:       file,
		Line:       line,
		URL:        blobURL(s.release, file, line),
	}
}

// isExtension reports a library file that is one of the OpenSysML extension
// libraries, which no OMG release contains.
func isExtension(name string) bool {
	return libs.TierOf(name) == symbols.TierOpenSysML
}

// blobURL is the page of a release file, at a line when line is positive.
func blobURL(release Release, file string, line int) string {
	u := release.Repository + "/blob/" + url.PathEscape(release.ID) + "/" + escapePath(file)
	if line > 0 {
		u += fmt.Sprintf("#L%d", line)
	}
	return u
}

// escapePath escapes each segment of a slash-separated path for a URL.
func escapePath(file string) string {
	segs := strings.Split(file, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	return strings.Join(segs, "/")
}
