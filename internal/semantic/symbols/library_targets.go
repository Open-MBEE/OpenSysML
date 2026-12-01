package symbols

import (
	"maps"
	"slices"
)

// importReads is what resolving wildcard import targets read from the index, as
// a ReadRecorder is told it.
type importReads struct {
	names, segments map[string]bool
	// beyond reports a read of more than single names: a namespace's members, a
	// document, or every name.
	beyond bool
}

func (r *importReads) ReadName(fqn string)     { r.names[fqn] = true }
func (r *importReads) ReadSegment(name string) { r.segments[name] = true }
func (r *importReads) ReadNamespace(string)    { r.beyond = true }
func (r *importReads) ReadDocument(string)     { r.beyond = true }
func (r *importReads) ReadAllNames()           { r.beyond = true }

// libraryTargets is what the importers of a frozen index resolve their wildcard
// imports to over that index alone, with what resolving them read. An index
// over it that has changed none of that resolves them the same.
type libraryTargets struct {
	imports map[string][]resolvedImport
	// names are the qualified names read, and the ones the frozen index registers
	// under a last segment read; claims are the re-export claims on them.
	names    []string
	claims   []reexportKey
	segments []string
}

type libraryTargetsKey struct{}

// libraryTargets resolves every importer of the frozen index once, leaving out
// the ones whose resolution read more than single names.
func (idx *Index) libraryTargets() *libraryTargets {
	return idx.Derived(libraryTargetsKey{}, func() any {
		out := &libraryTargets{imports: map[string][]resolvedImport{}}
		read := importReads{names: map[string]bool{}, segments: map[string]bool{}}
		for _, importer := range idx.wildcardMeta.keys() {
			reads := importReads{names: map[string]bool{}, segments: map[string]bool{}}
			imports := idx.Recording(&reads).resolveImports(importer)
			if reads.beyond {
				continue
			}
			out.imports[importer] = imports
			maps.Copy(read.names, reads.names)
			maps.Copy(read.segments, reads.segments)
		}
		for segment := range read.segments {
			// bySegment omits root-level names.
			read.names[segment] = true
			for _, name := range idx.bySegment.at(segment) {
				read.names[name] = true
			}
		}
		out.names = slices.Sorted(maps.Keys(read.names))
		out.segments = slices.Sorted(maps.Keys(read.segments))
		for _, name := range out.names {
			for _, sym := range idx.fqn.at(name) {
				out.claims = append(out.claims, reexportKey{fqn: name, sym: sym})
			}
		}
		return out
	}).(*libraryTargets)
}

// libraryTargetsHeld returns what the importers of the library below idx resolve
// their imports to, when they resolve over idx as they do over the library
// alone: idx has restated no library namespace's imports or filters, changed what
// is registered under no name their resolution read, and registered no name under
// a last segment it read. Nil otherwise, and for an index over none.
func (idx *Index) libraryTargetsHeld() map[string][]resolvedImport {
	// A recorder is owed the reads, and a derivation afresh binds each import as
	// it goes.
	if idx.base == nil || idx.reads != nil || idx.leftToLookup != nil {
		return nil
	}
	if idx.wildcardMeta.restates() || idx.nsFilters.restates() {
		return nil
	}
	library := idx.base.libraryTargets()
	for _, name := range library.names {
		if idx.fqn.touches(name) || idx.reexported.touches(name) || idx.hidden.touches(name) {
			return nil
		}
	}
	for _, claim := range library.claims {
		if idx.reexportDocs.touches(claim) {
			return nil
		}
	}
	for _, segment := range library.segments {
		if idx.bySegment.touches(segment) || len(idx.pendingSegments[segment]) != 0 {
			return nil
		}
	}
	return library.imports
}
