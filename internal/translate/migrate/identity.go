package migrate

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// elementIDShape is the id an ElementId annotation may state.
var elementIDShape = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// CheckProjectID refuses a project id that names no project: an empty or blank one, or one
// holding a control character such as a line break.
func CheckProjectID(id string) error {
	blank, control := true, !utf8.ValidString(id)
	for _, r := range id {
		blank = blank && unicode.IsSpace(r)
		control = control || unicode.IsControl(r)
	}
	if blank || control {
		return errors.New("a project id is the repository project's id: at least one character that is not a space, and no control character such as a tab or a line break")
	}
	return nil
}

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
	}
	return m.privateLocals[e]
}

// localIdentity writes, beside its declaration in a node's body, the identity of a variable
// written private there; an activity's own are written with its other hidden members.
func (m *migration) localIdentity(v *sysmlv1.Element, name string) {
	if m.projectID == "" || !m.privateLocals[v] || (v.Type == "Variable" && v.Parent != nil && v.Parent.Type == "Activity") {
		return
	}
	if _, ok := m.identified(v); ok {
		m.identityLine(v, name)
	}
}

// identified returns the top-level qualified name of the v2 declaration that takes e's
// xmi:id as its identity; ok is false, with a note where the id is lost, when none does.
func (m *migration) identified(e *sysmlv1.Element) (string, bool) {
	// A private local is declared by the body that asks, whatever its own kind writes.
	if e.ID == "" || m.surviving(e) != e || !(m.written(e) || m.privateLocals[e]) {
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
	m.identifiedBy[e.ID] = e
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

// distinctIdentities takes back each identity written into notation that the ids the
// conversion derives for the other elements cannot stand beside, noting the element it leaves.
func (m *migration) distinctIdentities(notation []byte) []byte {
	// Taking one identity back gives its element a derived id, which may meet another: once more.
	for len(m.identifiedBy) > 0 {
		clashes := m.identityClashes(notation)
		if len(clashes) == 0 {
			break
		}
		lines := strings.SplitAfter(string(notation), "\n")
		kept := lines[:0]
		for _, line := range lines {
			if id, ok := m.identityOf(line); ok && clashes[id] != "" {
				continue
			}
			kept = append(kept, line)
		}
		notation = []byte(strings.Join(kept, ""))
		for id, why := range clashes {
			m.note(m.identifiedBy[id], "its xmi:id is not written as its identity: "+why)
			delete(m.identifiedBy, id)
		}
	}
	return notation
}

// identityOf is the id a written line states as an element's identity.
func (m *migration) identityOf(line string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(line), "metadata : "+m.identityPrefix()+identity.ElementIdFQN+" about ")
	if !ok {
		return "", false
	}
	if i := strings.LastIndex(rest, ` { id = "`); i >= 0 {
		if id, ok := strings.CutSuffix(rest[i+len(` { id = "`):], `"; }`); ok && m.identifiedBy[id] != nil {
			return id, true
		}
	}
	return "", false
}

// identityClashes names, for each written identity the notation's id space cannot hold,
// what it meets there: another element's id, an id derived under one, or no declaration at all.
func (m *migration) identityClashes(notation []byte) map[string]string {
	const doc = "<migrated>"
	p := parser.New(source.New(doc, notation))
	root := p.ParseFile()
	idx := symbols.NewOverlay(m.libraryIndex())
	idx.AddDocument(doc, root)
	idx.ExpandWildcardImports()
	res := resolve.New(idx)
	model := semantics.NewModel(res)
	res.SetModel(model)
	table := identity.Build(model, res, idx.DocumentRoot(doc))
	byID := map[string][]*identity.Info{}
	for _, sym := range table.Symbols() {
		if info, ok := table.Info(sym); ok {
			byID[info.EffectiveID] = append(byID[info.EffectiveID], info)
		}
	}
	clashes := map[string]string{}
	for id := range m.identifiedBy {
		// Withdrawn below unless a declaration is found to carry it.
		clashes[id] = "no name written at its annotation reaches the declaration written for it"
	}
	for _, sym := range table.Symbols() {
		info, _ := table.Info(sym)
		if info == nil || !info.Declared || m.identifiedBy[info.DeclaredID] == nil {
			continue
		}
		delete(clashes, info.DeclaredID)
		for _, other := range byID[info.EffectiveID] {
			if other.Symbol != info.Symbol && clashes[info.DeclaredID] == "" {
				clashes[info.DeclaredID] = "it is the id of " + other.FQN + " as well"
			}
		}
		for _, space := range identity.DerivedSpaces(info.DeclaredID) {
			for _, owner := range byID[space.Base] {
				if owner.Symbol != info.Symbol && clashes[info.DeclaredID] == "" {
					clashes[info.DeclaredID] = "it is " + space.Space + " of " + owner.FQN
				}
			}
		}
	}
	return clashes
}
