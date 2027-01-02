package migrate

import (
	"cmp"
	"errors"
	"maps"
	"regexp"
	"slices"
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
	bind := func(root string) {
		if !bound[root] {
			bound[root] = true
			m.w.line(m.metadataAbout(identity.ProjectRefFQN) + root +
				" { projectId = " + source.StandardStringText(m.projectID) + "; }")
		}
	}
	// A root may hold identities only inside its bodies, which need its binding as well.
	for _, root := range m.identityRoots {
		bind(root)
	}
	var visit func(e *sysmlv1.Element)
	visit = func(e *sysmlv1.Element) {
		if m.hiddenMember(e) || m.statedInline[e] {
			// No path from the top level reaches it: its owner's body, or its own, states its identity.
			return
		}
		own, standing := m.identified(e)
		if standing {
			bind(rootSegment(own))
			m.identityLine(e, own)
		}
		m.alsoIdentified(e, standing, func(_ alsoDeclared, name, id string) {
			bind(rootSegment(name))
			m.identityLineOf(e, name, id)
		})
		for _, c := range e.Children {
			visit(c)
		}
	}
	for _, root := range m.model.Roots {
		visit(root)
	}
	m.diagramCount = map[string]int{}
	for i := range m.model.Diagrams {
		m.diagramCount[m.model.Diagrams[i].ID]++
	}
	for i := range m.model.Diagrams {
		if v := m.viewOf[&m.model.Diagrams[i]]; v != nil {
			m.viewIdentity(v, bind)
		}
	}
}

// viewIdentity writes a diagram's xmi:id as the identity of the view written for it, binding
// the view's root; its report entry says why when the id is not written.
func (m *migration) viewIdentity(v *view, bind func(root string)) {
	if v.entry == nil || v.entry.Target == "" {
		return
	}
	lost := func(why string) {
		m.noteView(v, identityNotWritten+why)
	}
	id := v.d.ID
	m.inSource(id)
	switch other, held := m.sourceSpaces[id]; {
	case id == "":
		lost("the diagram has none")
	case !elementIDShape.MatchString(id):
		lost("an element id holds only letters, digits, _ and -")
	case m.model.Lookup(id) != nil || m.diagramCount[id] > 1:
		// The documents of an archive may each write the id.
		lost("another element or diagram of the model writes that xmi:id as well")
	case held:
		lost("the xmi:id " + other + " of another element is an id derived of it")
	default:
		name := writeName(v.name)
		if v.host != nil {
			name = m.memberRef(v.host, nil) + "::" + name
		}
		if first, taken := m.identities[name]; taken {
			lost(name + " is identified by " + first.ID)
			return
		}
		bind(rootSegment(name))
		m.identifiedViews[id] = v
		m.w.line(m.elementIDLine(name, id))
		m.tableIdentity(v)
	}
}

// tableIdentity identifies, by ids made of identified view v's xmi:id, the Document, Table and
// row query of its one table definition, then the Table's calculation and the query's parameter.
func (m *migration) tableIdentity(v *view) {
	// A Document at the top level is a root of its own, which the view's id does not bind.
	if len(v.tables) != 1 || !v.tables[0].written() || v.host == nil {
		return
	}
	td, host := v.tables[0], m.memberRef(v.host, nil)+"::"
	doc, query := host+writeName(td.doc), host+writeName(td.query)
	mades := []madeOfView{
		{doc, "document", ""}, {doc + "::rows", "table", ""}, {query, queryRole, ""},
		{doc + "::rows::rows", "table-rows", "table"},
	}
	if parameter := soleParameter(td.l.rows, m.queryPrefix(v.host)); parameter != "" {
		mades = append(mades, madeOfView{query + "::" + parameter, queryRole + "-" + parameter, queryRole})
	}
	for _, made := range mades {
		id := v.d.ID + "-" + made.role
		lost := func(why string) {
			m.noteView(v, noIdentityWritten+made.name+": "+why)
		}
		// A made id gives way to the xmi:ids the document writes, as an element's does.
		switch other, held := m.sourceSpaces[id]; {
		case made.within != "" && m.identifiedViews[v.d.ID+"-"+made.within] != v:
		case m.inSource(id):
			lost(id + " is the xmi:id of another element")
		case held:
			lost("the xmi:id " + other + " of another element is an id derived of " + id)
		case m.identities[made.name] != nil:
			lost("it is identified by " + m.identities[made.name].ID)
		default:
			m.identifiedViews[id] = v
			if made.within != "" {
				m.besideOwn[id] = v.d.ID + "-" + made.within
			}
			m.w.line(m.elementIDLine(made.name, id))
		}
	}
}

// madeOfView is a declaration written for a view's diagram, the role of its identity, and
// the role of the one made for that diagram that must stand as well, "" when none need.
type madeOfView struct{ name, role, within string }

// queryRole is the role of the identity made for a row query.
const queryRole = "query"

// soleParameter names the one parameter the query of body is written with; "" when it has
// none or several, which are numbered in the order the expression meets them.
func soleParameter(body qx, prefix string) string {
	if _, parameters := hoistShared(body, prefix); len(parameters) == 1 {
		return parameters[0].name
	}
	return ""
}

// noteView adds a note to the report entry of the diagram v is written for.
func (m *migration) noteView(v *view, note string) {
	e := &m.report.Entries[v.row]
	e.Note = joinNotes(e.Note, note)
}

// wroteIdentity reports whether the migration wrote id as an identity.
func (m *migration) wroteIdentity(id string) bool {
	return m.identifiedBy[id] != nil || m.identifiedViews[id] != nil
}

// hiddenIdentity writes, inside owner's body, the identity of the members written private
// or protected there and of what they hold, which only a name in that body reaches.
func (m *migration) hiddenIdentity(owner *sysmlv1.Element) {
	var visit func(e *sysmlv1.Element)
	visit = func(e *sysmlv1.Element) {
		top, standing := m.identified(e)
		if standing {
			m.identityLine(e, m.qualifiedRef(e, owner))
			m.identityRoot(top)
		}
		m.alsoIdentified(e, standing, func(d alsoDeclared, top, id string) {
			m.identityLineOf(e, m.qualifiedRef(d.under, owner)+"::"+d.name, id)
			m.identityRoot(top)
		})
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

// inlineIdentity writes, inside the body of inline action b, the identities of b and of what
// it holds where no name from the top level reaches them: an unnamed transition owns b.
func (m *migration) inlineIdentity(b *sysmlv1.Element) {
	if m.inlineWritten(b) {
		return
	}
	m.statedInline[b] = true
	m.stating = b
	defer func() { m.stating = nil }()
	var visit func(e *sysmlv1.Element)
	visit = func(e *sysmlv1.Element) {
		if m.privateLocals[e] && !(e.Type == "Variable" && e.Parent == b) {
			// The body that declares it has stated it; b's own variables it leaves: see localIdentity.
			return
		}
		// Its xmi:id, written here first, gives way to an xmi:id that is an id derived of it.
		m.givesWay[e] = true
		top, standing := m.identified(e)
		if standing {
			m.identityLineAt(e, top, m.withinInline(top, b), e.ID)
			m.identityRoot(top)
		}
		m.alsoIdentified(e, standing, func(_ alsoDeclared, top, id string) {
			m.identityLineAt(e, top, m.withinInline(top, b), id)
			m.identityRoot(top)
		})
		for _, c := range e.Children {
			visit(c)
		}
	}
	visit(b)
}

// withinInline is the name that reaches the declaration the report names top from inside
// inline action b's body: none for b itself, whose name a declaration of its body may share.
func (m *migration) withinInline(top string, b *sysmlv1.Element) string {
	rest, within := strings.CutPrefix(top, m.qualifiedRef(b, nil))
	if !within {
		return top
	}
	return strings.TrimPrefix(rest, "::")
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
	if top, ok := m.identified(v); ok {
		m.identityLine(v, name)
		m.identityRoot(top)
	}
}

// identityRoot records the root of a name whose identity a body states, for its project binding.
func (m *migration) identityRoot(top string) {
	if root := rootSegment(top); !slices.Contains(m.identityRoots, root) {
		m.identityRoots = append(m.identityRoots, root)
	}
}

// identified returns the top-level qualified name of the v2 declaration that takes e's
// xmi:id as its identity; ok is false, with a note where the id is lost, when none does.
func (m *migration) identified(e *sysmlv1.Element) (string, bool) {
	// A private local is declared by the body that asks, whatever its own kind writes.
	if e.ID == "" || m.surviving(e) != e || !(m.written(e) || m.privateLocals[e] || m.inlineWritten(e)) {
		return "", false
	}
	// A placeholder is declared for its node whatever its verdict: it keeps the node's place and pins.
	if v, ok := m.verdicts[e]; !ok || (v != Mapped && v != Approximated && !m.placeholders[e]) {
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
	if m.givesWay[e] {
		m.inSource(e.ID)
		if other, held := m.sourceSpaces[e.ID]; held {
			m.note(e, "its xmi:id is not written as its identity: the xmi:id "+other+" of another element is an id derived of it")
			return "", false
		}
		// A node that is not migrated leaves an xmi:id written twice to the other element.
		if m.placeholders[e] && m.sourceShared[e.ID] {
			m.note(e, "its xmi:id is not written as its identity: it is the xmi:id of another element as well")
			return "", false
		}
	}
	name := m.qualifiedRef(e, nil)
	if first, taken := m.identities[name]; taken && first != e {
		m.note(e, identityNotWritten+name+" is identified by "+first.ID)
		return "", false
	}
	m.identities[name] = e
	return name, true
}

// identityLine writes e's xmi:id as the identity of the declaration name refers to.
func (m *migration) identityLine(e *sysmlv1.Element, name string) {
	m.identityLineOf(e, name, e.ID)
}

// identityLineOf writes id, which comes of e's xmi:id, as the identity of the declaration name refers to.
func (m *migration) identityLineOf(e *sysmlv1.Element, name, id string) {
	m.identityLineAt(e, name, name, id)
}

// identityLineAt is identityLineOf for a declaration the notes call name and the line reaches
// as local, or annotates as the owner of the body it is written in where local is empty.
func (m *migration) identityLineAt(e *sysmlv1.Element, name, local, id string) {
	m.identifiedBy[id] = e
	line := m.elementIDLine(local, id)
	if local == "" {
		// The body it is written in is the declaration's own.
		line = m.ownIDLine(id)
	}
	// A message named after what it does took no id before: another declaration of the id keeps it.
	own := id == e.ID && e.Type == "Message" && m.givesWay[e]
	m.madeLines[id] = append(m.madeLines[id], madeLine{e: e, name: name, line: line, own: own})
	m.w.line(line)
}

// madeLine is one annotation written for an id: the element it comes of and the name it is about.
type madeLine struct {
	e          *sysmlv1.Element
	name, line string
	// yields marks one that gives way to any other written for the id; beside is its besideOwn.
	yields bool
	beside string
	// gives marks one that gives way to every other written for the id, a yielding one included.
	gives bool
	// own marks one for an xmi:id of the source that gives way to any other written for the id.
	own bool
}

// settledIdentities takes out of notation each annotation that gives way to another written
// for its id, and all of an id only such annotations are written for, noting each element.
func (m *migration) settledIdentities(notation []byte) []byte {
	dropped := map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(m.madeLines)) {
		var yielding, standing, giving, own []madeLine
		for _, l := range m.madeLines[id] {
			switch {
			case l.own:
				own = append(own, l)
			case l.gives:
				giving = append(giving, l)
			case l.yields:
				yielding = append(yielding, l)
			default:
				standing = append(standing, l)
			}
		}
		view := m.identifiedViews[id] != nil
		m.settleOwn(id, own, slices.Concat(standing, yielding, giving), view, dropped)
		m.settleGiving(id, giving, standing, yielding, view, dropped)
		m.settleYielding(id, yielding, standing, view, dropped)
	}
	if len(dropped) == 0 {
		return notation
	}
	lines := strings.SplitAfter(string(notation), "\n")
	kept := lines[:0]
	for _, line := range lines {
		if !dropped[strings.TrimSpace(line)] {
			kept = append(kept, line)
		}
	}
	return []byte(strings.Join(kept, ""))
}

// settleOwn drops the annotations of a source xmi:id that give way to another written for
// it, and with a message's own those made beside it, noting which declaration keeps the id.
func (m *migration) settleOwn(id string, own, others []madeLine, view bool, dropped map[string]bool) {
	// several tells that parameters alone share the id, which none of them then keeps.
	several := false
	if len(others) == 0 && !view {
		// Only such annotations are written for it: a message's yields to the parameters'.
		for _, l := range own {
			if l.e.ID != id {
				others = append(others, l)
			}
		}
		if len(others) == 0 {
			return
		}
		own = slices.DeleteFunc(slices.Clone(own), func(l madeLine) bool { return l.e.ID != id })
		several = len(others) > 1
	}
	if len(own) == 0 {
		return
	}
	holder := m.identityHolder(id, others)
	if several {
		names := make([]string, len(others))
		for i, l := range others {
			names[i] = l.name
		}
		slices.Sort(names)
		holder = strings.Join(names, " and ")
	}
	for _, l := range own {
		dropped[l.line] = true
		if l.e.ID != id {
			m.gaveWay = append(m.gaveWay, gaveWay{l.e, id, noIdentityWritten + l.name, holder, several})
			m.standsWithout(id, l.e)
			continue
		}
		m.gaveWay = append(m.gaveWay, gaveWay{l.e, id, "its xmi:id is not written as its identity", holder, several})
		m.dropBeside(id, l.e, dropped)
	}
}

// dropBeside drops the annotations made for e under every xmi:id but id, passing each such
// id on to the declaration still written with it.
func (m *migration) dropBeside(id string, e *sysmlv1.Element, dropped map[string]bool) {
	for made, lines := range m.madeLines {
		if made == id {
			continue
		}
		m.madeLines[made] = slices.DeleteFunc(lines, func(beside madeLine) bool {
			if beside.e != e {
				return false
			}
			dropped[beside.line] = true
			return true
		})
		m.standsWithout(made, e)
		if m.identifiedBy[made] != e {
			continue
		}
		// Another declaration written with the id keeps it, and is the one identified by it.
		if delete(m.identifiedBy, made); len(m.madeLines[made]) > 0 {
			m.identifiedBy[made] = m.madeLines[made][len(m.madeLines[made])-1].e
		}
	}
}

// gaveWay is an annotation of a source xmi:id dropped for the declaration holder names.
type gaveWay struct {
	e                *sysmlv1.Element
	id, lead, holder string
	// several tells that holder names the declarations written with the id, none keeping it.
	several bool
}

// noteGaveWay notes each annotation that gave way, naming the declaration that keeps the id
// or, where that one's was taken back afterwards, why the id is written for none.
func (m *migration) noteGaveWay() {
	for _, g := range m.gaveWay {
		note := g.lead + ": " + g.id + " is the xmi:id of another element as well, "
		if why, taken := m.takenBack[g.id]; g.several {
			note = g.lead + ": " + g.id + " is the xmi:id of other elements as well, and is written for none: " +
				g.holder + " are each written with it"
		} else if taken {
			note += "and is written for none: the identity of " + g.holder + " is not written: " + why
		} else {
			note += "the identity of " + g.holder
		}
		m.note(g.e, note)
	}
	m.gaveWay = nil
}

// standsWithout forgets that id stands only where an identity made of e's xmi:id does.
func (m *migration) standsWithout(id string, e *sysmlv1.Element) {
	if beside := m.besideOwn[id]; beside == e.ID || strings.HasPrefix(beside, e.ID+"-") {
		delete(m.besideOwn, id)
	}
}

// settleGiving drops the giving annotations of id that give way to another written for it.
func (m *migration) settleGiving(id string, giving, standing, yielding []madeLine, view bool, dropped map[string]bool) {
	switch others := append(slices.Clone(standing), yielding...); {
	case len(giving) == 0:
	case len(others) == 0 && !view:
		m.besideOwn[id] = giving[0].beside
	case len(standing) == 0 && !view && len(yielding) > 1:
		// The yielding ones are written for none below; neither is this one.
		for _, l := range giving {
			dropped[l.line] = true
			m.note(l.e, "the identity "+id+" made of its xmi:id is not written: it is the id of "+yielding[0].name+" as well")
		}
	default:
		m.dropFor(id, giving, m.identityHolder(id, others), dropped)
	}
}

// settleYielding drops the yielding annotations of id that give way to another, or to each other.
func (m *migration) settleYielding(id string, yielding, standing []madeLine, view bool, dropped map[string]bool) {
	switch {
	case len(yielding) == 0:
	case len(yielding) == 1 && len(standing) == 0 && !view:
		m.besideOwn[id] = yielding[0].beside
	case len(standing) > 0 || view:
		m.dropFor(id, yielding, m.identityHolder(id, standing), dropped)
	default:
		for i, l := range yielding {
			dropped[l.line] = true
			other := yielding[(i+1)%len(yielding)].name
			m.note(l.e, "the identity "+id+" made of its xmi:id is not written: it is the id of "+other+" as well")
		}
		delete(m.identifiedBy, id)
	}
}

// identityHolder names what id stays the identity of, and records the last of others as identified by it.
func (m *migration) identityHolder(id string, others []madeLine) string {
	if len(others) == 0 {
		delete(m.identifiedBy, id)
		return "a declaration written for a diagram"
	}
	m.identifiedBy[id] = others[len(others)-1].e
	return others[0].name
}

// dropFor drops each of lines, noting on its element that id is the identity of other.
func (m *migration) dropFor(id string, lines []madeLine, other string, dropped map[string]bool) {
	for _, l := range lines {
		dropped[l.line] = true
		m.note(l.e, noIdentityWritten+l.name+": "+id+" is the identity of "+other)
	}
}

// alsoDeclared is a named declaration written for a v1 element beside the one that
// takes its xmi:id, or in its place: the member name of the declaration written for under.
type alsoDeclared struct {
	under *sysmlv1.Element
	name  string
	// role tells the declaration from the element's others; "" takes the xmi:id itself.
	role string
	// besideOwn marks a declaration identified only where the element's own identity stands.
	besideOwn bool
	// within is the role of the element's made declaration whose identity must stand as well.
	within string
	// yields marks one whose id gives way to any other declaration the id is written for.
	yields bool
	// source is the element whose own xmi:id the declaration takes in place of a made one.
	source *sysmlv1.Element
	// gives marks one made beside e's own whose id gives way to a yielding one as well.
	gives bool
	// withOwn marks one made beside the declaration of role "" that takes the xmi:id itself.
	withOwn bool
}

// alsoIdentified calls write for each declaration of e's that takes an identity, in order:
// one made beside e's own only where that is written (standing, or for a yielding one its role "").
func (m *migration) alsoIdentified(e *sysmlv1.Element, standing bool, write func(d alsoDeclared, name, id string)) {
	stood := map[string]bool{}
	for _, d := range m.alsoDeclared[e] {
		// The element's xmi:id is written for one of these declarations, of role "".
		own := standing || ((d.yields || d.withOwn) && stood[""])
		if d.besideOwn && !own {
			continue
		}
		if d.within != "" && !stood[d.within] {
			if d.source != nil {
				m.note(e, noIdentityWritten+m.qualifiedRef(d.under, nil)+"::"+d.name+": none is written for the declaration it is a member of")
			}
			continue
		}
		name, id, ok := m.identifiedAlso(e, d)
		if !ok {
			continue
		}
		stood[d.role] = true
		write(d, name, id)
		if d.source != nil {
			// The documents of an archive may each write the id: see settleOwn.
			m.madeLines[id][len(m.madeLines[id])-1].own = true
		}
		switch {
		case d.gives:
			// Settled once every identity is written: see settledIdentities.
			last := &m.madeLines[id][len(m.madeLines[id])-1]
			last.gives, last.beside = true, e.ID
		case d.yields:
			last := &m.madeLines[id][len(m.madeLines[id])-1]
			last.yields, last.beside = true, e.ID
		case d.within != "":
			m.besideOwn[id] = e.ID + "-" + d.within
		case d.besideOwn:
			m.besideOwn[id] = e.ID
		}
	}
}

// declares records that the member name of under's declaration is written for e as well.
func (m *migration) declares(e, under *sysmlv1.Element, name, role string) {
	if m.projectID != "" {
		m.alsoDeclared[e] = append(m.alsoDeclared[e], alsoDeclared{under: under, name: name, role: role})
	}
}

// declaresBeside records, as declares does, a member identified only beside e's own identity.
func (m *migration) declaresBeside(e, under *sysmlv1.Element, name, role string) {
	if m.projectID != "" {
		m.alsoDeclared[e] = append(m.alsoDeclared[e], alsoDeclared{under: under, name: name, role: role, besideOwn: true})
	}
}

// declaresGiving records, as declaresBeside does, a member whose id gives way to every other
// declaration of it; withOwn has it identified only where e's role "" declaration takes e's xmi:id.
func (m *migration) declaresGiving(e, under *sysmlv1.Element, name, role string, withOwn bool) {
	if m.projectID != "" {
		m.alsoDeclared[e] = append(m.alsoDeclared[e], alsoDeclared{under: under, name: name, role: role, besideOwn: true, withOwn: withOwn, gives: true})
	}
}

// declaresWithin records, as declaresBeside does, a member identified only where the
// declaration of e under role within is.
func (m *migration) declaresWithin(e, under *sysmlv1.Element, name, role, within string) {
	if m.projectID != "" {
		m.alsoDeclared[e] = append(m.alsoDeclared[e], alsoDeclared{under: under, name: name, role: role, besideOwn: true, within: within})
	}
}

// declaresAs records, as declaresWithin does, a member that takes the xmi:id of source, an
// element of e's with no declaration of its own.
func (m *migration) declaresAs(e, under *sysmlv1.Element, name string, source *sysmlv1.Element, within string) {
	if m.projectID != "" && source.ID != "" {
		m.alsoDeclared[e] = append(m.alsoDeclared[e], alsoDeclared{under: under, name: name, role: source.ID, besideOwn: true, within: within, source: source})
	}
}

// documentIdentity records the Document definition named name in host's body as made of its
// «Document» class; one at the top level, which alone would bind a root, takes none.
func (m *migration) documentIdentity(class, host *sysmlv1.Element, name string) {
	if host != nil {
		m.declaresBeside(class, host, writeName(name), documentRole)
	}
}

// documentRole is the role of the identity made for the Document of a «Document» class.
const documentRole = "document"

// planBlockIdentities makes the role of the identity of each section, block and anchor of dp:
// the Document's, then the xmi:id of each source element on the way to it and what it is of it.
func (m *migration) planBlockIdentities(dp *docPlan) {
	if m.projectID == "" || dp.host == nil {
		return
	}
	var walk func(sec *sectionPlan, within string)
	walk = func(sec *sectionPlan, within string) {
		for _, cp := range sec.content {
			if cp.refused != "" {
				continue
			}
			cp.made = m.madeRole(dp, within, cp.links()...)
			if calc := cp.calc(); calc != "" {
				cp.madeCalc = m.madeRole(dp, cp.made, calc)
			}
			if cp.query != "" && cp.table == nil {
				cp.madeQuery = m.madeRole(dp, cp.made, queryRole)
				if parameter := soleParameter(cp.rows, m.queryPrefix(dp.host)); parameter != "" {
					cp.madeParameter = m.madeRole(dp, cp.madeQuery, parameter)
				}
			}
			if cp.section != nil {
				walk(cp.section, cp.made)
			}
		}
		for _, child := range sec.children {
			child.made = m.madeRole(dp, within, child.v.Property.ID, "section")
			walk(child, child.made)
		}
	}
	walk(dp.root, documentRole)
	for _, a := range dp.anchors {
		a.made = m.madeRole(dp, documentRole, a.def.ID, anchorRole)
	}
}

// anchorRole ends the identity made for a Document's reference usage of a definition.
const anchorRole = "reference"

// links are the xmi:ids that tell a block from every other of its section, then its role.
func (cp *contentPlan) links() []string {
	if cp.node == nil {
		return []string{""}
	}
	links := append(slices.Clone(cp.via), cp.node.ID)
	if cp.of != nil {
		links = append(links, cp.of.ID)
	}
	if td := cp.definition; td != nil && len(td.v.tables) > 1 {
		// A diagram of several table definitions shows one Table, and its caption, for each.
		links = append(links, td.t.Application.ID)
	}
	role := cp.role
	if role == "" {
		role = strings.ToLower(cp.kind)
	}
	return append(links, role)
}

// calc names the calculation a block holds for the query it shows, "" when it holds none.
func (cp *contentPlan) calc() string {
	switch {
	case cp.kind == "Table":
		return "rows"
	case cp.kind == "List":
		return "items"
	case cp.kind == "Paragraph" && cp.query != "":
		return "values"
	}
	return ""
}

// madeRole extends the role within with links and counts the id it makes of dp's class;
// "" when within is, or a link is no id an identity may hold.
func (m *migration) madeRole(dp *docPlan, within string, links ...string) string {
	if within == "" {
		return ""
	}
	for _, link := range links {
		if !elementIDShape.MatchString(link) {
			return ""
		}
	}
	role := within + "-" + strings.Join(links, "-")
	m.madeBlockIDs[dp.d.Class.ID+"-"+role]++
	return role
}

// blockIdentity records target in dp's Document as made of its «Document» class under role,
// standing only where the one under within does; an id made twice is written for neither.
func (m *migration) blockIdentity(dp *docPlan, target, role, within string) {
	m.madeIdentity(dp, writeName(dp.root.name)+strings.TrimPrefix(target, dp.target), target, role, within)
}

// queryIdentity records the row query written beside dp's Document for block cp, and the
// query's one parameter, as made of the «Document» class under the block's role.
func (m *migration) queryIdentity(dp *docPlan, cp *contentPlan) {
	name := writeName(cp.query)
	shown := m.qualified(append(m.segments(dp.host), cp.query))
	m.madeIdentity(dp, name, shown, cp.madeQuery, cp.made)
	parameter := "::" + strings.TrimPrefix(cp.madeParameter, cp.madeQuery+"-")
	m.madeIdentity(dp, name+parameter, shown+parameter, cp.madeParameter, cp.madeQuery)
}

// madeIdentity records the member name of dp's host, noted as shown, as made of its
// «Document» class under role, standing only where the one under within does.
func (m *migration) madeIdentity(dp *docPlan, name, shown, role, within string) {
	class := dp.d.Class
	if role == "" {
		return
	}
	if id := class.ID + "-" + role; m.madeBlockIDs[id] != 1 {
		m.note(class, noIdentityWritten+shown+": "+id+" is made of another section or block as well")
		return
	}
	m.alsoDeclared[class] = append(m.alsoDeclared[class], alsoDeclared{under: dp.host, name: name, role: role, besideOwn: true, within: within})
}

// contextIdentity records the context parameter written in the definition of behavior b,
// which is no v1 element of its own, as a declaration made of b.
func (m *migration) contextIdentity(b *sysmlv1.Element, parameter string) {
	if parameter != "" {
		m.declares(b, b, writeName(parameter), "context")
	}
}

// identifiedAlso returns the top-level qualified name of d, written for e, and the
// identity it takes: e's xmi:id, followed by d's role where another declaration has it.
func (m *migration) identifiedAlso(e *sysmlv1.Element, d alsoDeclared) (name, id string, ok bool) {
	if e.ID == "" || !elementIDShape.MatchString(e.ID) {
		return "", "", false
	}
	if i, indexed := m.indexed[e.ID]; !indexed || m.report.Entries[i].Target == "" {
		return "", "", false
	}
	if v, known := m.verdicts[e]; !known || (v != Mapped && v != Approximated) {
		return "", "", false
	}
	if d.under != e {
		if d.under == nil || !m.reaches(d.under) {
			return "", "", false
		}
	}
	name = m.qualifiedRef(d.under, nil) + "::" + d.name
	id = e.ID
	switch {
	case d.source != nil:
		id = d.source.ID
		if !elementIDShape.MatchString(id) {
			m.note(e, noIdentityWritten+name+": an element id holds only letters, digits, _ and -")
			return "", "", false
		}
	case d.role != "":
		id += "-" + d.role
	}
	// A made id gives way to the xmi:ids the document writes: one that is the made id,
	// and one that would be an id derived under it.
	if m.inSource(id) && d.role != "" && d.source == nil {
		m.note(e, noIdentityWritten+name+": "+id+" is the xmi:id of another element")
		return "", "", false
	}
	if other, held := m.sourceSpaces[id]; held && (d.role != "" || m.givesWay[e]) {
		m.note(e, noIdentityWritten+name+": the xmi:id "+other+" of another element is an id derived of "+id)
		return "", "", false
	}
	if first, taken := m.identities[name]; taken {
		// Its own declaration, already identified, is the one a companion names again.
		if first != e {
			m.note(e, "its xmi:id is not written as the identity of "+name+", which is identified by "+first.ID)
		}
		return "", "", false
	}
	m.identities[name] = e
	return name, id, true
}

// inSource reports whether the document writes id as an xmi:id: of an element, a
// stereotype application, a diagram or a diagram's symbol.
func (m *migration) inSource(id string) bool {
	if m.sourceIDs == nil {
		m.sourceIDs, m.sourceSpaces, m.sourceShared = map[string]bool{}, map[string]string{}, map[string]bool{}
		add := func(id string) {
			if id == "" || m.sourceIDs[id] {
				m.sourceShared[id] = id != ""
				return
			}
			m.sourceIDs[id] = true
			for _, space := range identity.DerivedSpaces(id) {
				if _, held := m.sourceSpaces[space.Base]; !held {
					m.sourceSpaces[space.Base] = id
				}
			}
		}
		var visit func(e *sysmlv1.Element)
		visit = func(e *sysmlv1.Element) {
			add(e.ID)
			for _, c := range e.Children {
				visit(c)
			}
		}
		for _, root := range m.model.Roots {
			visit(root)
		}
		for _, s := range m.model.Stereotypes {
			add(s.ID)
		}
		for i := range m.model.Diagrams {
			add(m.model.Diagrams[i].ID)
			for _, sym := range m.model.Diagrams[i].Symbols {
				add(sym.ID)
			}
		}
	}
	return m.sourceIDs[id]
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
	notation = m.settledIdentities(notation)
	// Taking one identity back gives its element a derived id, which may meet another: once more.
	for len(m.identifiedBy)+len(m.identifiedViews) > 0 {
		clashes, held := m.identityClashes(notation)
		if len(clashes) == 0 {
			break
		}
		yields := m.viewsGivingWay(clashes, held)
		if len(yields) > 0 {
			clashes = yields
		}
		// The ids made beside a view's or an element's own go with it, and its note says why.
		followers, order := m.identityFollowers()
		following := map[string]*identityClash{}
		followClashes(order, followers, following, clashes)
		markWaiting(clashes, following, held, len(yields) == 0)
		followClashes(order, followers, following, clashes)
		if slices.ContainsFunc(slices.Collect(maps.Values(clashes)), func(c *identityClash) bool { return !c.waits }) {
			maps.DeleteFunc(clashes, func(_ string, c *identityClash) bool { return c.waits })
		} else {
			keepAwaited(clashes, held)
		}
		followClashes(order, followers, following, clashes)
		notation = m.withoutIdentities(notation, clashes, held)
		m.noteUnwritten(clashes)
	}
	m.noteGaveWay()
	return notation
}

// identityFollowers are the ids made beside a view's or an element's own, in the order they follow it.
func (m *migration) identityFollowers() (map[string]string, []string) {
	followers := map[string]string{}
	for id, v := range m.identifiedViews {
		if v.d.ID != id {
			followers[id] = v.d.ID
		}
	}
	for id, own := range m.besideOwn {
		if m.identifiedBy[id] != nil || m.identifiedViews[id] != nil {
			followers[id] = own
		}
	}
	// A made id's own clash is looked at again in a pass that leaves its element's identity;
	// one made beside a made id follows that, so the ids nearest an own id go first.
	order := slices.SortedFunc(maps.Keys(followers), func(a, b string) int {
		return cmp.Or(cmp.Compare(followDepth(followers, a), followDepth(followers, b)), cmp.Compare(a, b))
	})
	return followers, order
}

// followClashes gives each follower the clash of the id it follows, and withdraws one that id no longer has.
func followClashes(order []string, followers map[string]string, following, clashes map[string]*identityClash) {
	for _, id := range order {
		if clash := clashes[followers[id]]; clash != nil {
			following[id] = &identityClash{waits: clash.waits}
			clashes[id] = following[id]
		} else if following[id] != nil && clashes[id] == following[id] {
			delete(clashes, id)
		}
	}
}

// unbindsRoot reports whether none of a root's identities stand, so it loses its binding.
func unbindsRoot(held map[*symbols.Symbol][]string, clashes map[string]*identityClash, root *symbols.Symbol) bool {
	return !slices.ContainsFunc(held[root], func(id string) bool { return clashes[id] == nil })
}

// markWaiting marks the clashes that meet only what this pass takes out of their project.
func markWaiting(clashes, following map[string]*identityClash, held map[*symbols.Symbol][]string, noYields bool) {
	for id, clash := range clashes {
		if following[id] == clash {
			continue
		}
		clash.waits = noYields && len(clash.with)+len(clash.roots) > 0 && !slices.ContainsFunc(clash.with, func(other string) bool {
			return other == id || clashes[other] == nil
		}) && !slices.ContainsFunc(clash.roots, func(root *symbols.Symbol) bool {
			return root == nil || !unbindsRoot(held, clashes, root)
		})
	}
}

// withoutIdentities drops the lines that write a clashing identity or bind a root left with none.
func (m *migration) withoutIdentities(notation []byte, clashes map[string]*identityClash, held map[*symbols.Symbol][]string) []byte {
	unbound := map[string]bool{}
	for root := range held {
		if unbindsRoot(held, clashes, root) {
			unbound[root.Name] = true
		}
	}
	lines := strings.SplitAfter(string(notation), "\n")
	kept := lines[:0]
	for _, line := range lines {
		if id, ok := m.identityOf(line); ok && clashes[id] != nil {
			continue
		}
		if root, ok := m.bindingOf(line); ok && unbound[root] {
			continue
		}
		kept = append(kept, line)
	}
	return []byte(strings.Join(kept, ""))
}

// clashReason is why id clashes, or why the id it is written beside does where it only follows that.
func (m *migration) clashReason(clashes map[string]*identityClash, id string) string {
	if clashes[id].why != "" {
		return clashes[id].why
	}
	seen := map[string]bool{id: true}
	for beside := m.besideOwn[id]; clashes[beside] != nil && !seen[beside]; beside = m.besideOwn[beside] {
		if seen[beside] = true; clashes[beside].why != "" {
			return "the identity " + beside + " it follows is not written: " + clashes[beside].why
		}
	}
	return "the identity it follows is not written"
}

// noteUnwritten notes why each clashing identity is not written and forgets it.
func (m *migration) noteUnwritten(clashes map[string]*identityClash) {
	for _, id := range slices.Sorted(maps.Keys(clashes)) {
		clash := clashes[id]
		m.takenBack[id] = m.clashReason(clashes, id)
		if v := m.identifiedViews[id]; v != nil && v.d.ID != id {
			if clash.why != "" {
				m.noteView(v, "the identity "+id+" made of its xmi:id is not written: "+clash.why)
			}
		} else if v != nil {
			m.noteView(v, identityNotWritten+clash.why)
		} else if e := m.identifiedBy[id]; e.ID == id {
			m.note(e, identityNotWritten+clash.why)
		} else if clash.why != "" {
			m.note(e, "the identity "+id+" made of its xmi:id is not written: "+clash.why)
		}
		delete(m.identifiedBy, id)
		delete(m.identifiedViews, id)
	}
}

// followDepth counts the ids id follows in turn, up to the own id none of them is made of.
func followDepth(followers map[string]string, id string) int {
	depth := 0
	for own, ok := followers[id]; ok && depth <= len(followers); own, ok = followers[own] {
		depth++
	}
	return depth
}

// viewsGivingWay names the views whose identities alone take an element's away: an element
// keeps its xmi:id where it meets only a view's, or an id derived in a root only views bind.
func (m *migration) viewsGivingWay(clashes map[string]*identityClash, held map[*symbols.Symbol][]string) map[string]*identityClash {
	isView := func(id string) bool { return m.identifiedViews[id] != nil }
	yields := map[string]*identityClash{}
	for id, clash := range clashes {
		if isView(id) || len(clash.with)+len(clash.roots) == 0 || !sliceAll(clash.with, isView) {
			continue
		}
		views := slices.Clone(clash.with)
		for _, root := range clash.roots {
			if root == nil || len(held[root]) == 0 || !sliceAll(held[root], isView) {
				views = nil
				break
			}
			views = append(views, held[root]...)
		}
		for _, view := range views {
			yields[view] = &identityClash{why: "the xmi:id " + id + " of another element stands only where this one is not written"}
		}
	}
	return yields
}

// sliceAll reports whether every element of s satisfies ok.
func sliceAll[T any](s []T, ok func(T) bool) bool {
	return !slices.ContainsFunc(s, func(v T) bool { return !ok(v) })
}

// keepAwaited leaves, of clashes that all wait on one another, those another waits on: the
// circles, taken back in this pass, while what only waits on them is looked at again.
func keepAwaited(clashes map[string]*identityClash, held map[*symbols.Symbol][]string) {
	circles := maps.Clone(clashes)
	for {
		awaited := map[string]bool{}
		for _, clash := range circles {
			for _, id := range clash.with {
				awaited[id] = true
			}
			for _, root := range clash.roots {
				for _, id := range held[root] {
					awaited[id] = true
				}
			}
		}
		before := len(circles)
		maps.DeleteFunc(circles, func(id string, _ *identityClash) bool { return !awaited[id] })
		if len(circles) == before {
			break
		}
	}
	// Waiting on a root that holds no identity makes no circle: all are taken back then.
	if len(circles) != 0 {
		maps.DeleteFunc(clashes, func(id string, _ *identityClash) bool { return circles[id] == nil })
	}
}

// The two openings of a note on an identity the migrator does not write.
const (
	identityNotWritten = "its xmi:id is not written as its identity: "
	noIdentityWritten  = "no identity is written for "
)

// metadataAbout opens the line annotating an element with the identity metadata of the given name.
func (m *migration) metadataAbout(fqn string) string {
	return "metadata : " + m.identityPrefix() + fqn + " about "
}

// elementIDLine is the line stating id as the identity of the named element.
func (m *migration) elementIDLine(name, id string) string {
	return m.metadataAbout(identity.ElementIdFQN) + name + " { id = " + source.StandardStringText(id) + "; }"
}

// ownIDLine is the line stating id as the identity of the element whose body holds it.
func (m *migration) ownIDLine(id string) string {
	return "metadata : " + m.identityPrefix() + identity.ElementIdFQN + " { id = " + source.StandardStringText(id) + "; }"
}

// identityOf is the id a written line states as an element's identity.
func (m *migration) identityOf(line string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(line), "metadata : "+m.identityPrefix()+identity.ElementIdFQN)
	if !ok {
		return "", false
	}
	if i := strings.LastIndex(rest, ` { id = "`); i >= 0 {
		if id, ok := strings.CutSuffix(rest[i+len(` { id = "`):], `"; }`); ok && m.wroteIdentity(id) {
			return id, true
		}
	}
	return "", false
}

// bindingOf is the name of the root a written line binds to the project.
func (m *migration) bindingOf(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, m.metadataAbout(identity.ProjectRefFQN))
	if !ok {
		return "", false
	}
	root, _, ok := strings.Cut(rest, " { projectId = ")
	if segments := symbols.SegmentsOf(root); ok && len(segments) == 1 {
		return segments[0], true
	}
	return "", false
}

// identityClash is why a written identity cannot stand, and the written identities it meets;
// roots are the bound roots of the derived ids it meets outside its own, nil for one inside.
type identityClash struct {
	why   string
	with  []string
	roots []*symbols.Symbol
	waits bool
}

// identityClashes names, for each written identity the notation's id space cannot hold,
// what it meets there: another element's id, an id derived under one, or no declaration at all;
// and, for each bound root, the written identities that stand under it.
func (m *migration) identityClashes(notation []byte) (map[string]*identityClash, map[*symbols.Symbol][]string) {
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
	// Ids meet only within one project: the unbound elements are a space of their own.
	type key struct{ project, id string }
	byID := map[key][]*identity.Info{}
	held := map[*symbols.Symbol][]string{}
	for _, sym := range table.Symbols() {
		if info, ok := table.Info(sym); ok {
			k := key{info.ProjectKey(), info.EffectiveID}
			byID[k] = append(byID[k], info)
			if info.Scope != nil {
				held[info.Scope.Symbol] = append(held[info.Scope.Symbol], m.writtenIdentity(info)...)
			}
		}
	}
	clashes := map[string]*identityClash{}
	// Withdrawn below unless a declaration is found to carry it.
	for id := range m.identifiedBy {
		clashes[id] = &identityClash{why: "no name written at its annotation reaches the declaration written for it"}
	}
	for id := range m.identifiedViews {
		clashes[id] = &identityClash{why: "no name written at its annotation reaches the declaration written for it"}
	}
	for _, sym := range table.Symbols() {
		info, _ := table.Info(sym)
		if info == nil || !info.Declared || !m.wroteIdentity(info.DeclaredID) {
			continue
		}
		delete(clashes, info.DeclaredID)
		project := info.ProjectKey()
		for _, other := range byID[key{project, info.EffectiveID}] {
			if other.Symbol != info.Symbol {
				m.meetIdentity(clashes, info, other, "it is the id of "+other.FQN+" as well")
			}
		}
		for _, space := range identity.DerivedSpaces(info.DeclaredID) {
			for _, owner := range byID[key{project, space.Base}] {
				if owner.Symbol != info.Symbol {
					m.meetIdentity(clashes, info, owner, "it is "+space.Space+" of "+owner.FQN)
				}
			}
		}
	}
	return clashes, held
}

// meetIdentity records that a declared identity meets another element, by its written ids or by its root.
func (m *migration) meetIdentity(clashes map[string]*identityClash, info, other *identity.Info, why string) {
	clash := clashes[info.DeclaredID]
	if clash == nil {
		clash = &identityClash{why: why, with: []string{}}
		clashes[info.DeclaredID] = clash
	}
	if written := m.writtenIdentity(other); len(written) != 0 {
		clash.with = append(clash.with, written...)
		return
	}
	// An element that derives its id keeps it while its root is in this identity's project.
	var root *symbols.Symbol
	if other.Scope != nil && info.Scope != nil && other.Scope.Symbol != info.Scope.Symbol {
		root = other.Scope.Symbol
	}
	clash.roots = append(clash.roots, root)
}

// writtenIdentity is the xmi:id the migration wrote as info's identity, if it wrote one.
func (m *migration) writtenIdentity(info *identity.Info) []string {
	if info.Declared && m.wroteIdentity(info.DeclaredID) {
		return []string{info.DeclaredID}
	}
	return nil
}
