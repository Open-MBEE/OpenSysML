package reference

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// DefaultSearchLimit and MaxSearchLimit bound the hits a search returns.
const (
	DefaultSearchLimit = 50
	MaxSearchLimit     = 500
)

// Answer is everything a name names in a release: a name may be a metaclass
// and the library declaration that reflects it at once.
type Answer struct {
	Release      Release       `json:"release"`
	Name         string        `json:"name"`
	Metaclass    *Metaclass    `json:"metaclass,omitempty"`
	Property     *Property     `json:"property,omitempty"`
	Enumeration  *Enumeration  `json:"enumeration,omitempty"`
	Declarations []Declaration `json:"declarations"`
	// Unread names library files the release could not supply.
	Unread []string `json:"unread,omitempty"`
}

// NotFoundError reports a name that names nothing in a release.
type NotFoundError struct {
	Name    string
	Release string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("%s names no metamodel element and no standard library declaration in release %s", e.Name, e.Release)
}

// Lookup answers what a name names in the release: a metaclass or enumeration,
// a metamodel property as Class::property, and the library declarations.
func (s *Set) Lookup(name string) (Answer, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Answer{}, fmt.Errorf("name is empty")
	}
	segments := symbols.SegmentsOf(name)
	a := Answer{Release: s.release, Name: source.QualifiedNameOf(segments), Declarations: []Declaration{}}
	if local, ok := s.metamodelName(segments); ok {
		if m, ok := s.Metaclass(local); ok {
			a.Metaclass = &m
		}
		if e, ok := s.Enumeration(local); ok {
			a.Enumeration = &e
		}
	}
	if n := len(segments); n >= 2 {
		if class, ok := s.metamodelName(segments[:n-1]); ok {
			if p, ok := s.Property(class, segments[n-1]); ok {
				a.Property = &p
			}
		}
	}
	decls, err := s.Declarations(segments)
	metamodel := a.Metaclass != nil || a.Property != nil || a.Enumeration != nil
	if err != nil && !metamodel {
		return Answer{}, err
	}
	if err != nil {
		a.Unread = []string{err.Error()}
	} else {
		a.Declarations = append(a.Declarations, decls...)
		a.Unread, _ = s.Unread()
	}
	if !metamodel && len(a.Declarations) == 0 {
		return Answer{}, &NotFoundError{Name: a.Name, Release: s.release.ID}
	}
	return a, nil
}

// Hit is one result of a search.
type Hit struct {
	// Kind is "metaclass", "enumeration" or "declaration".
	Kind          string `json:"kind"`
	QualifiedName string `json:"qualifiedName"`
	// DeclarationKind is the kind of a library declaration.
	DeclarationKind string `json:"declarationKind,omitempty"`
	Source          Source `json:"source"`
}

// Results are a search's hits, best first, and how many matched in all.
type Results struct {
	Release Release  `json:"release"`
	Hits    []Hit    `json:"hits"`
	Total   int      `json:"total"`
	Unread  []string `json:"unread,omitempty"`
}

// Search finds the metamodel and library names containing query, ignoring case,
// exact then prefix then the rest; a "::" query matches qualified names.
func (s *Set) Search(query string, limit int) (Results, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return Results{}, fmt.Errorf("query is empty")
	}
	if limit <= 0 {
		limit = DefaultSearchLimit
	}
	if limit > MaxSearchLimit {
		limit = MaxSearchLimit
	}
	found := searchHits{query: query, qualified: strings.Contains(query, "::")}
	s.searchMetamodel(&found)
	res := Results{Release: s.release, Hits: []Hit{}}
	d, err := s.load()
	if err != nil {
		res.Unread = []string{err.Error()}
	} else {
		res.Unread = d.unread
		for _, decl := range d.all {
			found.addDeclaration(decl)
		}
	}
	sort.SliceStable(found.ranked, func(i, j int) bool {
		if found.ranked[i].rank != found.ranked[j].rank {
			return found.ranked[i].rank < found.ranked[j].rank
		}
		return found.ranked[i].hit.QualifiedName < found.ranked[j].hit.QualifiedName
	})
	res.Total = len(found.ranked)
	for _, f := range found.ranked[:min(limit, len(found.ranked))] {
		res.Hits = append(res.Hits, f.hit)
	}
	return res, nil
}

// rankedHit is a hit and how well its name matches the query.
type rankedHit struct {
	hit  Hit
	rank int
}

// searchHits gathers the hits whose names match a lower-cased query, which matches qualified
// names where it is qualified.
type searchHits struct {
	query     string
	qualified bool
	ranked    []rankedHit
}

// add keeps hit where one of names matches the query, ranked by the best match.
func (f *searchHits) add(hit Hit, names ...string) {
	rank := noMatch
	for _, name := range names {
		rank = min(rank, matchRank(name, f.query))
	}
	if rank < noMatch {
		f.ranked = append(f.ranked, rankedHit{hit, rank})
	}
}

// addDeclaration keeps a library declaration matching by its name or short name.
func (f *searchHits) addDeclaration(decl Declaration) {
	segments := symbols.SegmentsOf(decl.QualifiedName)
	names := []string{segments[len(segments)-1]}
	if f.qualified {
		names[0] = decl.QualifiedName
	}
	if decl.ShortName != "" {
		short := decl.ShortName
		if f.qualified {
			short = source.QualifiedNameOf(append(segments[:len(segments)-1:len(segments)-1], short))
		}
		names = append(names, short)
	}
	f.add(Hit{Kind: "declaration", QualifiedName: decl.QualifiedName, DeclarationKind: decl.Kind, Source: decl.Source}, names...)
}

// searchMetamodel keeps the metaclasses and enumerations matching the query.
func (s *Set) searchMetamodel(found *searchHits) {
	var held reflective
	if found.qualified {
		held = s.reflective()
	}
	for _, name := range s.names {
		kind := "metaclass"
		if _, ok := s.classes[name]; !ok {
			kind = "enumeration"
		}
		names := []string{name}
		if found.qualified {
			names = held.names(name)
		}
		found.add(Hit{Kind: kind, QualifiedName: name, Source: s.metamodelSource()}, names...)
	}
}

const noMatch = 3

// matchRank orders how well name matches the lower-cased query: 0 equal,
// 1 prefix, 2 substring, noMatch otherwise.
func matchRank(name, query string) int {
	name = strings.ToLower(name)
	switch {
	case name == query:
		return 0
	case strings.HasPrefix(name, query):
		return 1
	case strings.Contains(name, query):
		return 2
	}
	return noMatch
}
