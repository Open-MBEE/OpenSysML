package model

import (
	"fmt"
	"maps"
	"slices"

	checkws "github.com/Open-MBEE/OpenSysML/internal/check/workspace"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// WorkspaceFindings reports what holds of the workspace as a whole, each finding attached to the
// document it is reported in: a library package declared twice, and one a loaded document replaces.
func (w *Workspace) WorkspaceFindings() []checkws.Finding {
	findings, dependencies := w.workspaceFindings()
	if dependencies == nil {
		return slices.Clone(findings)
	}
	// A project the loaded ones use is the copy its usage asks for: not reported as a replacement.
	installed := dependencies()
	return slices.DeleteFunc(slices.Clone(findings), func(f checkws.Finding) bool {
		return f.Diagnostic.Code == checkws.CodeLibraryReplaced && installed[f.Document]
	})
}

// SetDependencies states how to list the documents read from the installed projects the
// loaded ones use. It is called with no lock of the workspace held.
func (w *Workspace) SetDependencies(documents func() map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dependencies = documents
}

func (w *Workspace) workspaceFindings() ([]checkws.Finding, func() map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.findingsGen == w.generation && w.findingsKnown {
		return w.findings, w.dependencies
	}
	w.findings = append(checkws.Findings(w.index, w.textDigestLocked), w.standInFindingsLocked()...)
	libraryPath := libs.LibraryPath()
	for i := range w.findings {
		// A workspace document standing in for a bundled file carries the
		// library's mark in the index, but its text is the workspace's own.
		f := &w.findings[i]
		f.Library = w.docs[f.Document] == nil
		if f.Library && libraryPath != "" {
			// Library files are named relative to the directory they were loaded from.
			f.Diagnostic.Message += fmt.Sprintf("; the paths are relative to %s, %s", libs.LibraryPathEnvVar, libraryPath)
		}
	}
	w.findingsGen, w.findingsKnown = w.generation, true
	return w.findings, w.dependencies
}

// textDigestLocked is the text digest of the named workspace document, "" when none is held.
func (w *Workspace) textDigestLocked(name string) string {
	if doc := w.docs[name]; doc != nil {
		return symbols.TextDigest(doc.Content)
	}
	return ""
}

// standInFindingsLocked reports each root package of a document standing in for a
// bundled library file, which the index no longer holds. Caller holds the lock.
func (w *Workspace) standInFindingsLocked() []checkws.Finding {
	var out []checkws.Finding
	for _, name := range slices.Sorted(maps.Keys(w.standIns)) {
		library, root := w.standIns[name], w.index.DocumentRoot(name)
		if library == name || root == nil {
			continue
		}
		same := checkws.CompareDigests(w.textDigestLocked(name), w.displaced[library].Digest)
		root.ForEachMember(func(sym *symbols.Symbol) bool {
			if sym.Named() && sym.Kind == symbols.SymbolPackage {
				out = append(out, checkws.Replacement(sym, library, same))
			}
			return true
		})
	}
	return out
}

// FindingsOn reports the workspace findings attached to the named document.
func (w *Workspace) FindingsOn(name string) []checkws.Finding {
	var out []checkws.Finding
	for _, f := range w.WorkspaceFindings() {
		if f.Document == name {
			out = append(out, f)
		}
	}
	return out
}
