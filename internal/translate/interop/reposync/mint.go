package reposync

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// MintUUID returns a random RFC 4122 version 4 UUID, the id minted for an
// element that needs addressing but declares none.
func MintUUID() (string, error) { return identity.RandomUUID() }

// Suffixes through which a membership or expression node id derives from its
// element's, re-derived here so satellites follow a minted id.
const (
	membershipSuffix = "_om"
	expressionSuffix = "_p"
)

// WriteBack rewrites a local graph so each minted element declares its minted
// id: subjects and references move to the minted IRI, satellites re-derive,
// and the declaredId marker is set so converting the graph back to notation
// re-materializes the @ElementId annotation. It never runs implicitly: the
// caller asked to write annotations back into the model. Each collection
// annotation is restated from its minted typed triples, so the two agree.
func WriteBack(g *rdf.Graph, mints map[string]string) (*rdf.Graph, error) {
	g, err := rdf.ReconcileCollections(g)
	if err != nil {
		return nil, err
	}
	m := minter{mints: mints, satellites: satellitesOf(g)}
	typed := rdf.NewGraph()
	for _, triple := range g.Triples() {
		if !rdf.IsAnnotationJSON(triple.Predicate.Value) {
			typed.AddTriple(m.triple(triple))
		}
	}
	out := rdf.NewGraph()
	for _, triple := range g.Triples() {
		minted := m.triple(triple)
		if key, ok := strings.CutPrefix(triple.Predicate.Value, rdf.AnnotationJSON); ok {
			text, err := rdf.CollectionJSON(minted.Subject, typed.Objects(minted.Subject, rdf.SysML+key))
			if err != nil {
				return nil, fmt.Errorf("write back json:%s of %s: %w", key, minted.Subject, err)
			}
			minted.Object = rdf.String(text)
		}
		out.AddTriple(minted)
	}
	for _, old := range slices.Sorted(maps.Keys(mints)) {
		subject := rdf.IRI(rdf.Element + mints[old])
		if _, ok := g.Object(rdf.IRI(rdf.Element+old), rdf.RDFType); ok {
			out.Add(subject, rdf.IRI(rdf.OpenSysML+"declaredId"), rdf.Bool(true))
		}
	}
	return out, nil
}

// minter moves a graph's IRIs onto minted spellings.
type minter struct {
	mints      map[string]string
	satellites map[rdf.Term]rdf.Term // see satellitesOf
}

// satellitesOf maps each implied node onto what its id derives from: a membership's member, else the
// nearest owner the id extends by a suffix, a member's own following "__". A declared id is nobody's.
func satellitesOf(g *rdf.Graph) map[rdf.Term]rdf.Term {
	satellites := map[rdf.Term]rdf.Term{}
	owners := NewOwners(g)
	for _, subject := range g.Subjects() {
		if !subject.IsIRI() || !strings.HasPrefix(subject.Value, rdf.Element) && !strings.HasPrefix(subject.Value, rdf.Expression) ||
			g.BoolValue(subject, rdf.OpenSysML+"declaredId") {
			continue
		}
		member := rdf.IRI(strings.TrimSuffix(subject.Value, membershipSuffix))
		if member != subject && !g.HasProperty(subject, rdf.SysML+"qualifiedName") && g.HasProperty(member, rdf.RDFType) {
			satellites[subject] = member
			continue
		}
		seen := map[rdf.Term]bool{subject: true}
		for owner := owners.Of(subject); owner.Value != "" && !seen[owner]; owner = owners.Of(owner) {
			seen[owner] = true
			if suffix, ok := strings.CutPrefix(rdf.LocalName(subject.Value), rdf.LocalName(owner.Value)+"_"); ok && !strings.HasPrefix(suffix, "_") {
				satellites[subject] = owner
				break
			}
		}
	}
	return satellites
}

// triple moves one triple onto minted spellings, its subject and object
// alike, keeping a moved subject's elementId literal in step with its IRI.
func (m minter) triple(triple rdf.Triple) rdf.Triple {
	subject := m.term(triple.Subject)
	object := m.term(triple.Object)
	if triple.Predicate.Value == rdf.SysML+"elementId" && subject != triple.Subject {
		object = rdf.String(rdf.LocalName(subject.Value))
	}
	return rdf.Triple{Subject: subject, Predicate: triple.Predicate, Object: object}
}

// term maps an IRI onto its minted spelling: the element's, or that of a node deriving its id from
// one, told by ownership or else by suffix, never by a merely shared prefix.
func (m minter) term(term rdf.Term) rdf.Term {
	if !term.IsIRI() {
		return term
	}
	mints := m.mints
	if _, own := mints[rdf.LocalName(term.Value)]; !own && m.satellites[term].Value != "" {
		for owner, ok := m.satellites[term]; ok; owner, ok = m.satellites[owner] {
			if minted, exists := mints[rdf.LocalName(owner.Value)]; exists {
				id := rdf.LocalName(term.Value)
				return rdf.IRI(strings.TrimSuffix(term.Value, id) + minted + strings.TrimPrefix(id, rdf.LocalName(owner.Value)))
			}
		}
		return term
	}
	switch {
	case strings.HasPrefix(term.Value, rdf.Element):
		id := term.Value[len(rdf.Element):]
		if minted, ok := mints[id]; ok {
			return rdf.IRI(rdf.Element + minted)
		}
		// The element-namespace satellites are the owning membership and a
		// dependency prefix's annotation, each derived by its exact suffix;
		// any longer id is another element's.
		for _, suffix := range []string{membershipSuffix, export.AnnotationSuffix} {
			if owner, ok := strings.CutSuffix(id, suffix); ok {
				if minted, exists := mints[owner]; exists {
					return rdf.IRI(rdf.Element + minted + suffix)
				}
			}
		}
	case strings.HasPrefix(term.Value, rdf.Expression):
		id := term.Value[len(rdf.Expression):]
		if owner, rest := longestMintedOwner(id, mints); owner != "" {
			return rdf.IRI(rdf.Expression + mints[owner] + rest)
		}
	}
	return term
}

// longestMintedOwner finds the minted id an expression node derives from: the
// longest minted owner followed by the position separator, so a minted id that
// is a prefix of another never captures the other's nodes.
func longestMintedOwner(id string, mints map[string]string) (string, string) {
	best := ""
	for old := range mints {
		if len(old) <= len(best) {
			continue
		}
		if rest, ok := strings.CutPrefix(id, old); ok && strings.HasPrefix(rest, expressionSuffix) {
			best = old
		}
	}
	if best == "" {
		return "", ""
	}
	return best, id[len(best):]
}
