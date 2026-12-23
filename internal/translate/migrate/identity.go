package migrate

import (
	"regexp"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// elementIDShape is the id an ElementId annotation may state.
var elementIDShape = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// identityProject is the project whose identity annotations are written: none under
// -strict, which admits no annotation the pinned productions do not.
func identityProject(opts Options) string {
	if opts.Strict {
		return ""
	}
	return opts.ProjectID
}

// identityNotes writes, at the document's top level, the project binding of each root
// and the xmi:id of every v1 element as the identity of the v2 declaration written for it.
func (m *migration) identityNotes() {
	if m.projectID == "" {
		return
	}
	bound := map[string]bool{}
	var visit func(e *sysmlv1.Element)
	visit = func(e *sysmlv1.Element) {
		if m.hiddenMember(e) {
			// No path from the top level reaches it: its owner's body states its identity.
			if e.Type == "Variable" && e.Parent != nil && e.Parent.Type != "Activity" && m.written(e) {
				m.note(e, "its xmi:id is not written as its identity: it is private to "+describe(e.Parent)+", a node no annotation is written in")
			}
			return
		}
		if name, ok := m.identified(e); ok {
			if root := rootSegment(name); !bound[root] {
				bound[root] = true
				m.w.line("metadata : " + m.identityPrefix() + identity.ProjectRefFQN + " about " + root +
					" { projectId = " + source.StandardStringText(m.projectID) + "; }")
			}
			m.identityLine(e, name)
		}
		for _, c := range e.Children {
			visit(c)
		}
	}
	for _, root := range m.model.Roots {
		visit(root)
	}
}

// hiddenIdentity writes, inside owner's body, the identity of the members written private
// or protected there and of what they hold, which only a name in that body reaches.
func (m *migration) hiddenIdentity(owner *sysmlv1.Element) {
	var visit func(e *sysmlv1.Element)
	visit = func(e *sysmlv1.Element) {
		if _, ok := m.identified(e); ok {
			m.identityLine(e, m.qualifiedRef(e, owner))
		}
		for _, c := range e.Children {
			visit(c)
		}
	}
	for _, c := range owner.Children {
		if m.hiddenMember(c) {
			visit(c)
		}
	}
}

// hiddenMember reports whether e is written as a private or protected feature.
func (m *migration) hiddenMember(e *sysmlv1.Element) bool {
	switch e.Type {
	case "Property", "Port":
		return m.written(e) && m.writtenHidden(e)
	case "Variable":
		return m.adjunctExposure(e) == ""
	}
	return false
}

// identified returns the top-level qualified name of the v2 declaration that takes e's
// xmi:id as its identity; ok is false, with a note where the id is lost, when none does.
func (m *migration) identified(e *sysmlv1.Element) (string, bool) {
	if e.ID == "" || m.surviving(e) != e || !m.written(e) {
		return "", false
	}
	if v, ok := m.verdicts[e]; !ok || (v != Mapped && v != Approximated) {
		return "", false
	}
	if !elementIDShape.MatchString(e.ID) {
		m.note(e, "its xmi:id is not written as its identity: an element id holds only letters, digits, _ and -")
		return "", false
	}
	if i, ok := m.indexed[e.ID]; !ok || m.report.Entries[i].Target == "" {
		// The element is accounted for but nothing is declared for it.
		return "", false
	}
	if op := m.methodOf[e]; op != nil {
		m.note(e, "its xmi:id is not written as its identity: it is written as the body of "+
			qualifiedName(op)+", which carries that operation's")
		return "", false
	}
	if m.pins[e].inherited {
		// The pin is the definition's parameter, which carries that parameter's identity.
		return "", false
	}
	if e.Name == "" && !m.synthesized[e] {
		m.note(e, "its xmi:id is not written as its identity: its declaration is written without a name to refer to it by")
		return "", false
	}
	name := m.qualifiedRef(e, nil)
	if first, taken := m.identities[name]; taken && first != e {
		m.note(e, "its xmi:id is not written as its identity: "+name+" is identified by "+first.ID)
		return "", false
	}
	m.identities[name] = e
	return name, true
}

// identityLine writes e's xmi:id as the identity of the declaration name refers to.
func (m *migration) identityLine(e *sysmlv1.Element, name string) {
	m.w.line("metadata : " + m.identityPrefix() + identity.ElementIdFQN + " about " + name +
		" { id = " + source.StandardStringText(e.ID) + "; }")
}

// identityPrefix reaches the library's IdentityMetadata past a model package of that name.
func (m *migration) identityPrefix() string {
	if m.shadowsLibrary(rootSegment(identity.ElementIdFQN), nil) {
		return "$::"
	}
	return ""
}

// rootSegment is the first segment of a written qualified name.
func rootSegment(qualified string) string {
	quoted := false
	for i := 0; i < len(qualified); i++ {
		switch c := qualified[i]; {
		case c == '\\' && quoted:
			i++
		case c == '\'':
			quoted = !quoted
		case c == ':' && !quoted:
			return qualified[:i]
		}
	}
	return qualified
}
