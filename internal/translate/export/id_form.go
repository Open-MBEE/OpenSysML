package export

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// IDForm is how the encoder spells the derived ids of elements, memberships
// and expression nodes that no ElementId annotation declares.
type IDForm int

const (
	// IDQualifiedName derives each id from the element's qualified name, so an
	// id reads where its element sits in the model. The default.
	IDQualifiedName IDForm = iota
	// IDUUID derives each id as a name-based uuid the way the SysML v2 library
	// convention does: the model's package namespace is
	// uuid5(NamespaceURL, elementIRI(root)), and every derived id under it is
	// uuid5(pkg, the qualified-name-derived local id it otherwise carries).
	IDUUID
)

// ParseIDForm reads the -id flag's argument.
func ParseIDForm(s string) (IDForm, bool) {
	switch s {
	case "qualified", "":
		return IDQualifiedName, true
	case "uuid":
		return IDUUID, true
	}
	return IDQualifiedName, false
}

// pkgFor returns the uuid namespace the root element IRI roots the uuid id
// form under — a scoped IRI where the document carries more than one scope,
// so same-named roots of different scopes derive different namespaces.
func (f *identityFacts) pkgFor(rootIRI string) string {
	if pkg, ok := f.pkg[rootIRI]; ok {
		return pkg
	}
	pkg := identity.NamespaceOf(rootIRI)
	f.pkg[rootIRI] = pkg
	return pkg
}

// minted applies the id form to a derived subject built from the parent's IRI
// plus suffix — an owning membership or materialized relationship — keeping
// the qualified form's term and minting uuid5(pkg, local) in uuid form.
func (f *identityFacts) minted(term, parent rdf.Term, suffix string) rdf.Term {
	if f.form != IDUUID {
		return term
	}
	pkg := f.pkgOf[parent.Value]
	if pkg == "" {
		return term
	}
	local := f.localOf[parent.Value] + suffix
	out := rdf.ElementIRIForID(identity.DerivedID(pkg, local))
	f.localOf[out.Value] = local
	f.pkgOf[out.Value] = pkg
	return out
}

// mintedNode applies the id form to a derived expression node under parent,
// whose node-local id is the parent's local id extended by path.
func (f *identityFacts) mintedNode(term, parent rdf.Term, path string) rdf.Term {
	if f.form != IDUUID {
		return term
	}
	pkg := f.pkgOf[parent.Value]
	if pkg == "" {
		return term
	}
	local := rdf.ExpressionNodeID(f.localOf[parent.Value], path)
	out := rdf.IRI(rdf.Expression + identity.DerivedID(pkg, local))
	f.localOf[out.Value] = local
	f.pkgOf[out.Value] = pkg
	return out
}

// record notes a subject's namespace uuid and name-derived local id for the
// derived ids minted under it.
func (f *identityFacts) record(subject rdf.Term, pkg, local string) {
	f.pkgOf[subject.Value] = pkg
	f.localOf[subject.Value] = local
}

// rootOf returns the qualified name of the document root qualifiedName sits
// under — the first of its segments.
func rootOf(qualifiedName string) string {
	segments := naming.Segments(qualifiedName)
	if len(segments) > 0 {
		return segments[0]
	}
	return qualifiedName
}

// uuidLength is the length of a uuid as an id spells it.
const uuidLength = 36

// canonicalID is id as the uuid form spells it: an id a uuid subject's was extended to names the
// element minted under that subject, uuid5 of its package namespace and its local id so extended.
func (f *identityFacts) canonicalID(id string) (string, bool) {
	if f.form != IDUUID || len(id) <= uuidLength {
		return "", false
	}
	parent, ok := f.parentIRI(id[:uuidLength])
	if !ok || f.pkgOf[parent] == "" {
		return "", false
	}
	if _, written := f.parentIRI(id); written {
		return id, true
	}
	pkg, local := f.pkgOf[parent], f.localOf[parent]+id[uuidLength:]
	minted := identity.DerivedID(pkg, local)
	if _, written := f.parentIRI(minted); !written {
		subject := rdf.ElementIRIForID(minted)
		f.record(subject, pkg, local)
		f.iriOf[minted] = subject.Value
		f.indexed = len(f.localOf)
	}
	return minted, true
}

// parentIRI is the subject written with id, among those ids are derived under.
func (f *identityFacts) parentIRI(id string) (string, bool) {
	if f.iriOf == nil || f.indexed != len(f.localOf) {
		f.iriOf = make(map[string]string, len(f.localOf))
		for iri := range f.localOf {
			f.iriOf[rdf.LocalName(iri)] = iri
		}
		f.indexed = len(f.localOf)
	}
	parent, ok := f.iriOf[id]
	return parent, ok
}
