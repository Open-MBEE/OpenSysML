package migrate

import (
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// actorLink is an association between a use case and an actor, written as a
// connection between the two usages rather than as member-end properties.
type actorLink struct {
	assoc, useCase, actor *sysmlv1.Element
	// end is the association's member end typed by the actor.
	end *sysmlv1.Element
	// conn is the connection written for the association, nil when no package holds it.
	conn *defConn
	// block marks a link to a block rather than a use case: its ends are the
	// parts the association already writes, so only the connection is added.
	block bool
	// owned is the use case's own property typed by the actor, written as its
	// actor parameter; nil when the use case body declares one for the link.
	owned *sysmlv1.Element
	// param is the name of the actor parameter the use case body declares for the link.
	param string
}

// defUsage is the usage a connection joins for a v1 classifier: the classifier
// itself when it is written as a usage, as an actor or use case is, else a
// usage of the definition written in a package, since a connection joins
// features, which a requirement or block definition is not.
type defUsage struct {
	def, host     *sysmlv1.Element
	keyword, name string
	// self marks def as itself the usage, written where it is in the model.
	self bool
}

// defConn is a connection written in a package between two definitions' usages,
// standing for an actor association or a «Refine» a diagram draws as a line.
type defConn struct {
	// of is the v1 relationship the connection is written for.
	of, host *sysmlv1.Element
	name     string
	from, to *defUsage
	// def is the association written as the connection def typing the connection, nil for an untyped one.
	def *sysmlv1.Element
	// doc is what the connection's body documents: where and when an extend applies.
	doc string
	// fromFeature and toFeature name the member of an end's usage the connection
	// joins, as the use case's actor parameter; "" for the usage itself.
	fromFeature, toFeature string
}

// target is the report target of the connection.
func (c *defConn) target(m *migration) string {
	return m.qualified(append(m.segments(c.host), c.name))
}

// refineConnectionNote is the note of a «Refine» written as a connection.
const refineConnectionNote = "written as a connection between usages of its ends, which a diagram draws; the standard Refinement metadata annotates only a dependency, so the connection's name says it refines"

// usageKeyword is the keyword of a usage of a written definition a connection
// may join, "" for an element that is no such definition.
func (m *migration) usageKeyword(def *sysmlv1.Element) string {
	if !m.written(def) || m.nestedAction(def) {
		return ""
	}
	cat, _ := m.classify(def)
	switch cat {
	case catPartDef:
		return "part"
	case catUseCase:
		return "use case"
	case catActor:
		return "part"
	case catRequirement:
		return "requirement"
	case catActionDef:
		return "action"
	case catOccurrenceDef:
		return "occurrence"
	case catItemDef:
		return "item"
	}
	return ""
}

// usageHost is the written package or model in or above e whose body holds the
// usages a connection written for e joins; nil when no ancestor is one.
func (m *migration) usageHost(e *sysmlv1.Element) *sysmlv1.Element {
	for p := e.Parent; p != nil; p = p.Parent {
		if (p.Type == "Package" || p.Type == "Model") && m.written(p) {
			return p
		}
	}
	return nil
}

// defUsageOf is the usage a connection in host's body joins for def: def
// itself when it is written as a usage, else a usage of it declared in host's
// body on first demand.
func (m *migration) defUsageOf(host, def *sysmlv1.Element, keyword string) *defUsage {
	if u := m.defUsages[host][def]; u != nil {
		return u
	}
	if m.defUsages[host] == nil {
		m.defUsages[host] = map[*sysmlv1.Element]*defUsage{}
	}
	if m.selfUsage(def) {
		u := &defUsage{def: def, host: def.Parent, keyword: keyword, name: m.nameOf(def), self: true}
		m.defUsages[host][def] = u
		return u
	}
	base := lowerFirst(def.Name)
	if base == "" {
		base = lowerFirst(m.nameFor(def))
	}
	u := &defUsage{def: def, host: host, keyword: keyword, name: m.freshName(host, base)}
	m.defUsages[host][def] = u
	m.declaresBeside(def, host, writeName(u.name), joinedRole)
	m.extras[host] = append(m.extras[host], func() {
		m.w.line(keyword + " " + writeName(u.name) + " : " + m.ref(def, host) + ";")
	})
	return u
}

// joinedRole is the role of the identity made for the usage of a definition a connection joins.
const joinedRole = "joined"

// selfUsage says whether def is written as a usage a connection joins directly.
func (m *migration) selfUsage(def *sysmlv1.Element) bool {
	cat, _ := m.classify(def)
	return cat == catUseCase || cat == catActor || cat == catRequirement
}

// usageIn is the one usage written for def, which a view draws for it; nil for none.
func (m *migration) usageIn(def *sysmlv1.Element) *defUsage {
	return m.defUsages[m.usageHost(def)][def]
}

// connectUsages writes, in host's body, a connection named after e between the
// usages of the two classifiers, and records it as the edge e is drawn as.
func (m *migration) connectUsages(e, host, from, to *sysmlv1.Element, fromKw, toKw, name string) *defConn {
	return m.connectTyped(e, nil, host, connectionEnds{from: from, to: to, fromKw: fromKw, toKw: toKw}, name)
}

// connectionEnds are the two classifiers a connection joins and the usage
// keywords each is written with.
type connectionEnds struct {
	from, to     *sysmlv1.Element
	fromKw, toKw string
}

// connectTyped is connectUsages with the connection typed by def, the
// connection def written for e, when def is not nil.
func (m *migration) connectTyped(e, def, host *sysmlv1.Element, ends connectionEnds, name string) *defConn {
	fu, tu := m.defUsageOf(m.usageHost(ends.from), ends.from, ends.fromKw), m.defUsageOf(m.usageHost(ends.to), ends.to, ends.toKw)
	// The usage's name is invented when e has none to give it, or a def keeps e's.
	invented := name == "" || def != nil
	if name == "" {
		name = spoken(writeName(fu.name)) + " to " + spoken(writeName(tu.name))
	}
	if def != nil {
		// The def keeps e's name; the usage must not.
		name = m.freshName(host, name)
	} else {
		name = m.claimName(e, host, name)
	}
	c := &defConn{of: e, host: host, name: name, from: fu, to: tu, def: def}
	if m.conns[e] == nil {
		m.conns[e] = c
		// The connection is e's own declaration, or its usage beside the def written for
		// it; a relationship written once per pair of ends has no one declaration.
		role := "usage"
		if def == nil {
			role, m.givesWay[e] = "", true
		}
		m.declares(e, host, writeName(name), role)
	} else {
		m.moreConns[e] = append(m.moreConns[e], c)
	}
	m.extras[host] = append(m.extras[host], func() {
		if invented {
			m.w.madeUp(writeName(name))
		}
		typed := ""
		if def != nil {
			typed = " : " + m.ref(def, host)
		}
		header := "connection " + writeName(name) + typed + " connect " + m.endRef(fu, c.fromFeature, host) + " to " + m.endRef(tu, c.toFeature, host)
		m.w.trailed(header, ";", func() {
			if def != nil {
				return // the connection def carries the association's metadata
			}
			if c.doc != "" {
				m.w.line("doc /* " + c.doc + " */")
			}
			saved := m.scope
			m.scope = host
			m.stereotypeAnnotations(e)
			m.scope = saved
		})
	})
	return c
}

// endRef writes a connection end from inside scope's body: usage u, or its member feature.
func (m *migration) endRef(u *defUsage, feature string, scope *sysmlv1.Element) string {
	ref := m.usageRef(u, scope)
	if feature != "" {
		ref += "." + writeName(feature)
	}
	return ref
}

// usageRef writes a reference to usage u from inside scope's body, as a
// connection end names it: a usage nested in a usage is reached by a chain.
func (m *migration) usageRef(u *defUsage, scope *sysmlv1.Element) string {
	if u.self {
		return m.ref(u.def, scope)
	}
	return m.hostedRef(u.host, u.name, scope)
}

// usageMemberRef writes a reference to usage u from inside scope's body as an
// expose or an annotation names its member: by qualified name alone, never a chain.
func (m *migration) usageMemberRef(u *defUsage, scope *sysmlv1.Element) string {
	if u.self {
		return m.memberRef(u.def, scope)
	}
	return m.hostedRef(u.host, u.name, scope)
}

// connectActor writes the connection a link's association is written as,
// between the actor's part usage and the use case's actor parameter, in the
// nearest package holding both, and reports the ends the association owns as
// its ends. A connection typed by the association's connection def joins the
// use case usage itself, as the def's end does.
func (m *migration) connectActor(link *actorLink) {
	host, ok := m.connHost(link.assoc, link.actor, link.useCase)
	if !ok {
		return
	}
	from, to, fromKw, toKw := link.actor, link.useCase, "part", m.usageKeyword(link.useCase)
	if ends := m.model.Refs(link.assoc, "memberEnd"); len(ends) > 0 && ends[0] != link.end {
		// The connection's ends follow the def's, so the use case end comes first.
		from, to, fromKw, toKw = to, from, toKw, fromKw
	}
	name := m.nameOf(link.assoc)
	var def *sysmlv1.Element
	if m.associationAsConnectionDef(link.assoc) {
		// The association is a connection def; its one usage is named like a usage.
		def, name = link.assoc, lowerFirst(name)
	}
	link.conn = m.connectTyped(link.assoc, def, host, connectionEnds{from: from, to: to, fromKw: fromKw, toKw: toKw}, name)
	if link.block {
		return
	}
	param := m.actorParameter(link)
	if param != "" && def == nil {
		if from == link.useCase {
			link.conn.fromFeature = param
		} else {
			link.conn.toFeature = param
		}
	}
	target := link.conn.target(m)
	for _, end := range m.model.Refs(link.assoc, "memberEnd") {
		if end.Parent != link.assoc {
			continue
		}
		var note string
		switch {
		case end == link.end:
			_, note = m.multiplicity(end)
			note = joinNotes(note, "the end at the actor is the connection's end at the actor's part usage")
			if link.owned == nil {
				note = joinNotes(note, "the use case declares the actor parameter "+param+" subsetting that usage")
			}
			if link.end.Parent == link.useCase {
				note = joinNotes(note, "the port that is the end stays a port")
			}
		case def != nil:
			note = "the end at the use case is the connection's end at the use case usage, as the connection def's end is; the use case's actor parameter " + param + " subsets the actor"
		default:
			note = "the end at the use case is the connection's end at the use case's actor parameter " + param
		}
		m.add(end, verdictFor(note), target, note)
	}
}

// actorParameter is the name of the use case's actor parameter for the link.
func (m *migration) actorParameter(link *actorLink) string {
	if link.owned == nil {
		return link.param
	}
	return m.nameOf(link.owned)
}

// actorParameters writes the actor parameter the use case declares for each
// link whose association owns the end at the actor: a parameter subsetting
// the actor's part usage, so the use case reaches its actors.
func (m *migration) actorParameters(e *sysmlv1.Element) {
	for _, link := range m.linkedActors[e] {
		if link.owned != nil {
			continue
		}
		name := m.claimName(link.end, e, link.param)
		if name != link.end.Name {
			m.w.madeUp(writeName(name))
		}
		mult, _ := m.multiplicity(link.end)
		if mult != "" {
			mult = " " + mult
		}
		m.w.line("actor " + writeName(name) + mult + " :> " + m.ref(link.actor, e) + ";")
	}
}

// usageConnection writes a relationship d between two classifiers as a
// connection between their usages in the nearest package holding both; nil
// when either end is no classifier a usage can be written of.
func (m *migration) usageConnection(d *sysmlv1.Element, name string, client, supplier *sysmlv1.Element) *defConn {
	ck, sk := m.usageKeyword(client), m.usageKeyword(supplier)
	if ck == "" || sk == "" {
		return nil
	}
	host, ok := m.connHost(d, client, supplier)
	if !ok {
		return nil
	}
	return m.connectUsages(d, host, client, supplier, ck, sk, name)
}

// connRefs are the references a view exposing e also exposes so the connection
// written for it is drawn: the connection and the two usages it joins.
func (m *migration) connRefs(e, scope *sysmlv1.Element) []string {
	var refs []string
	for _, c := range m.connsOf(e) {
		refs = append(refs, m.hostedRef(c.host, c.name, scope), m.usageMemberRef(c.from, scope), m.usageMemberRef(c.to, scope))
	}
	return refs
}

// connsOf are the connections written for e: one per pair of ends a
// dependency with several clients or suppliers joins.
func (m *migration) connsOf(e *sysmlv1.Element) []*defConn {
	c := m.conns[e]
	if c == nil {
		return nil
	}
	return append([]*defConn{c}, m.moreConns[e]...)
}

// pairConn is the connection written for d between client and supplier; nil for none.
func (m *migration) pairConn(d, client, supplier *sysmlv1.Element) *defConn {
	for _, c := range m.connsOf(d) {
		if c.from.def == client && c.to.def == supplier {
			return c
		}
	}
	return nil
}

// planConnections writes, before any view is, the connection each include,
// extend and «Refine» between classifiers is drawn as, so a view exposes the
// usages the connections join wherever in the model they are hosted. An
// unnamed relationship's connection is named by its kind, "A includes B": a
// comment would be a note to the tools that draw the connection.
func (m *migration) planConnections(rels []*sysmlv1.Element) {
	for _, r := range rels {
		switch r.Type {
		case "Include":
			to := m.model.Ref(r, "addition")
			if to != nil && m.written(to) {
				if cat, _ := m.classify(to); cat != catUseCase {
					continue
				}
			}
			m.planConnection(r, r.Parent, to, "includes")
		case "Extend":
			m.planConnection(r, r.Parent, m.model.Ref(r, "extendedCase"), "extends")
		default:
			// One connection per client–supplier pair, as the dependency is written.
			for _, client := range m.model.Refs(r, "client") {
				for _, supplier := range m.model.Refs(r, "supplier") {
					m.planConnection(r, client, supplier, "refines")
				}
			}
		}
	}
}

// planConnection plans the connection relationship r is drawn as between from and to.
func (m *migration) planConnection(r, from, to *sysmlv1.Element, verb string) {
	if from == nil || to == nil || !m.written(from) || !m.written(to) {
		return
	}
	c := m.kindConnection(r, m.nameOf(r), from, to, verb)
	if c == nil {
		return
	}
	if detail := m.extensionDetail(r); detail != "" {
		if c.doc == "" {
			c.doc = "extends"
		}
		c.doc += " " + detail
	}
}

// planAssociations writes, before any view is, the one usage of each
// association written as a connection def: a connection typed by it joining
// usages of its two end types, in the nearest package holding both. An actor's
// association is placed by placeActors instead, whether or not it is written.
func (m *migration) planAssociations(assocs []*sysmlv1.Element, links []*actorLink) {
	linked := map[*sysmlv1.Element]bool{}
	for _, link := range links {
		linked[link.assoc] = true
	}
	for _, e := range assocs {
		if linked[e] || !m.written(e) || !m.associationAsConnectionDef(e) {
			continue
		}
		ends := m.model.Refs(e, "memberEnd")
		if len(ends) != 2 {
			continue
		}
		for _, end := range ends {
			// A crossed property is reached from the def, so it cannot stay private.
			typ, _ := m.typeRef(m.model.Ref(end, "type"), e)
			if opp, _ := m.crossedProperty(e, end, typ); opp != nil {
				m.expose(end, "the connection def of the association "+describe(e)+" in "+qualifiedName(e.Parent)+" crosses it")
			}
		}
		from, to := m.model.Ref(ends[0], "type"), m.model.Ref(ends[1], "type")
		if from == nil || to == nil {
			continue
		}
		fromKw, toKw := m.usageKeyword(from), m.usageKeyword(to)
		if fromKw == "" || toKw == "" {
			continue
		}
		host, ok := m.connHost(e, from, to)
		if !ok {
			continue
		}
		m.connectTyped(e, e, host, connectionEnds{from: from, to: to, fromKw: fromKw, toKw: toKw}, lowerFirst(m.nameOf(e)))
	}
}

// kindConnection writes the connection a relationship of a kind is drawn as,
// named "A refines B" by its kind unless its author named it, when the kind
// is the connection's doc instead.
func (m *migration) kindConnection(r *sysmlv1.Element, name string, from, to *sysmlv1.Element, verb string) *defConn {
	kind := spoken(writeName(m.nameFor(from))) + " " + verb + " " + spoken(writeName(m.nameFor(to)))
	if m.nameOf(r) == "" {
		name = kind
	}
	c := m.usageConnection(r, name, from, to)
	if c != nil && name != kind {
		c.doc = kind
	}
	return c
}

// extendComment is the comment an extend's connection or dependency carries:
// the extension points and condition it applies.
func (m *migration) extendComment(ext *sysmlv1.Element) string {
	comment := "extends"
	if detail := m.extensionDetail(ext); detail != "" {
		comment += " " + detail
	}
	return comment
}

// connOf is the connection e is drawn as: the one written for e, or for the
// association e is a member end of; nil for none.
func (m *migration) connOf(e *sysmlv1.Element) *defConn {
	if c := m.conns[e]; c != nil {
		return c
	}
	if a := m.associationEnds[e]; a != nil {
		return m.conns[a]
	}
	return nil
}

// connHost is the package a connection between usages of a and b is written
// in (nil for the top level): the nearest package holding both, so each
// definition has one usage there however many relationships join it; else the
// package d is in. ok is false when there is none.
func (m *migration) connHost(d, a, b *sysmlv1.Element) (host *sysmlv1.Element, ok bool) {
	above := map[*sysmlv1.Element]bool{}
	for p := a.Parent; p != nil; p = p.Parent {
		above[p] = true
	}
	for p := b.Parent; p != nil; p = p.Parent {
		switch {
		case !above[p]:
		case (p.Type == "Package" || p.Type == "Model") && m.written(p):
			return p, true
		}
	}
	host = m.usageHost(d)
	return host, host != nil
}

// hostedRef refers from scope to name, declared in host's body (the top level for nil).
func (m *migration) hostedRef(host *sysmlv1.Element, name string, scope *sysmlv1.Element) string {
	return m.refMember(host, name, namespaces(append(m.segments(host), name)), scope, false)
}

// actorLink recognises an association linking a written use case to a written
// actor by an end the use case does not own itself; nil for any other association.
func (m *migration) actorLink(a *sysmlv1.Element) *actorLink {
	if a.Type != "Association" {
		return nil
	}
	ends := m.model.Refs(a, "memberEnd")
	if len(ends) != 2 {
		return nil
	}
	for i, end := range ends {
		actor := m.model.Ref(end, "type")
		useCase := m.model.Ref(ends[1-i], "type")
		if actor == nil || useCase == nil || actor.Type != "Actor" {
			continue
		}
		if useCase.Type != "UseCase" {
			if m.usageKeyword(useCase) == "part" && m.usageKeyword(actor) == "part" {
				return &actorLink{assoc: a, useCase: useCase, actor: actor, end: end, block: true}
			}
			continue
		}
		if !m.written(actor) || !m.written(useCase) {
			return nil
		}
		link := &actorLink{assoc: a, useCase: useCase, actor: actor, end: end}
		if end.Parent == useCase && end.Type != "Port" {
			// A port the use case owns stays a port; the use case gets a parameter besides.
			link.owned = end
		}
		return link
	}
	return nil
}

// placeActors writes the connection each link's association is written as,
// once every member of the use cases is named, and records the link, naming
// the actor parameter the use case declares for it: the end at the actor when
// the use case owns it, named after the actor if it is anonymous, else a new one.
func (m *migration) placeActors(links []*actorLink) {
	for _, link := range links {
		if link.block {
			m.connectActor(link)
			continue
		}
		m.actors[link.assoc] = link
		m.linkedActors[link.useCase] = append(m.linkedActors[link.useCase], link)
		base := m.nameOf(link.end)
		if base == "" {
			base = lowerFirst(m.nameFor(link.actor))
		}
		switch {
		case link.owned == nil && link.end.Parent == link.useCase:
			// The end is a port of the use case, which keeps its name: the
			// parameter is named after the actor, clear of the port.
			link.param = m.freshNameBut(nil, link.useCase, lowerFirst(m.nameFor(link.actor)))
			m.takenBy[link.useCase][link.param] = link.end
		case link.owned == nil:
			link.param = m.reserveNameFor(link.end, link.useCase, base)
		case m.nameOf(link.owned) == "":
			m.names[link.owned], m.synthesized[link.owned] = m.reserveNameFor(link.owned, link.useCase, base), true
		}
		m.connectActor(link)
	}
}

// useCaseBody writes the body of a use case usage: its subject, its members
// and inclusions, and its classifier behavior.
func (m *migration) useCaseBody(e *sysmlv1.Element) {
	saved := m.scope
	m.scope = e
	m.comments(e)
	m.subjects(e)
	m.actorParameters(e)
	m.members(e)
	m.classifierBehavior(e)
	m.interactionOccurrences(e)
	m.stereotypeMarkers(e)
	m.scope = saved
}

// subjects writes a use case's subject; v2 admits one per case, so any further
// subject is written as a reference usage of its kind. A subject that becomes
// a usage, as a view does, is subset rather than typed.
func (m *migration) subjects(e *sysmlv1.Element) {
	if d := m.dangling(e, "subject"); d != "" {
		m.downgrade(e, d)
	}
	first := true
	for _, s := range m.model.Refs(e, "subject") {
		if !m.written(s) {
			m.downgrade(e, "the subject "+qualifiedName(s)+" is not migrated and is not written")
			continue
		}
		if m.isUsage(s) {
			if note := m.featuredNote(s, e); note != "" {
				m.downgrade(e, "the subject is not written: "+note)
				continue
			}
		}
		name := m.freshName(e, lowerFirst(m.nameFor(s)))
		m.w.madeUp(writeName(name))
		if first {
			m.w.line("subject " + writeName(name) + m.typing(s) + m.ref(s, e) + ";")
			first = false
			continue
		}
		kw, note := m.typeKeyword(s)
		m.w.line("ref " + kw + " " + writeName(name) + m.typing(s) + m.ref(s, e) + ";")
		m.downgrade(e, joinNotes("v2 admits one subject per case, so the subject "+qualifiedName(s)+" is written as the reference usage "+name, note))
	}
	if first && m.hasActors(e) {
		m.w.line("subject;")
		m.add(e, Mapped, "", subjectNote("actors"))
	}
}

// hasActors reports whether an actor usage is written in the use case's body,
// for a property typed by an actor or an association to one.
func (m *migration) hasActors(useCase *sysmlv1.Element) bool {
	if len(m.linkedActors[useCase]) > 0 {
		return true
	}
	for _, p := range useCase.Owned("ownedAttribute") {
		t := m.model.Ref(p, "type")
		if p.Type != "Port" && t != nil && t.Type == "Actor" && m.written(t) {
			return true
		}
	}
	return false
}

// include writes a UML Include as an include use case usage of the including
// use case referring to the included one's usage.
func (m *migration) include(inc *sysmlv1.Element) {
	added := m.model.Ref(inc, "addition")
	switch {
	case added == nil:
		m.unmapped(inc, joinNotes("the included use case is not in the document", m.dangling(inc, "addition")))
		return
	case !m.written(added):
		_, why := m.classify(added)
		m.unmapped(inc, joinNotes("the included use case "+qualifiedName(added)+" is not migrated", why))
		return
	}
	if cat, _ := m.classify(added); cat != catUseCase {
		m.unmapped(inc, "the included element "+qualifiedName(added)+" becomes a "+cat.keyword()+", which an include use case cannot refer to")
		return
	}
	m.wroteEdge(inc, m.scope, "include", "")
	verdict, note := Mapped, ""
	if name := m.nameOf(inc); name != "" {
		verdict, note = Approximated, "an include referring to a use case usage has no name, so "+name+" is dropped"
	}
	if conn := m.conns[inc]; conn != nil {
		// The connection drawn for the include carries its annotations.
		m.w.line("include " + m.ref(added, m.scope) + ";")
		m.wroteEdgeAlso(inc, conn.host, "connection", nil, conn.name)
	} else {
		m.w.trailed("include "+m.ref(added, m.scope), ";", func() { m.stereotypeAnnotations(inc) })
	}
	m.add(inc, verdict, m.qualified(m.segments(inc.Parent)), note)
}

// extend writes a UML Extend as a dependency of the extending use case on the
// extended one, named by its kind, keeping the extension points and condition
// as its doc: v2 has no extend relationship.
func (m *migration) extend(ext *sysmlv1.Element) {
	extended := m.model.Ref(ext, "extendedCase")
	switch {
	case extended == nil:
		m.unmapped(ext, joinNotes("the extended use case is not in the document", m.dangling(ext, "extendedCase")))
		return
	case !m.written(extended) || !m.written(ext.Parent):
		m.unmapped(ext, "the extended use case "+qualifiedName(extended)+" or the extending one is not migrated")
		return
	}
	note := "v2 has no extend: the extension is written as a plain dependency on the extended use case"
	detail := m.extensionDetail(ext)
	if detail != "" {
		note += "; it applies " + detail + ", which only its doc keeps"
	}
	if conn := m.conns[ext]; conn != nil {
		m.wroteEdgeAlso(ext, conn.host, "connection", nil, conn.name)
		m.add(ext, Approximated, conn.target(m), strings.Replace(note, "a plain dependency on", "a connection between usages of the extending use case and", 1))
		return
	}
	from, to := m.ref(ext.Parent, m.scope), m.ref(extended, m.scope)
	qualifiedFrom, qualifiedTo := m.qualifiedRef(ext.Parent, m.scope), m.qualifiedRef(extended, m.scope)
	kind := spoken(from) + " extends " + spoken(to)
	name, doc := m.nameOf(ext), ""
	if name == "" {
		name = m.freshName(m.scope, kind)
		m.names[ext], m.synthesized[ext] = name, true
	} else {
		doc = kind
	}
	if detail != "" {
		doc = m.extendComment(ext)
	}
	m.wroteEdge(ext, m.scope, "dependency", name)
	m.madeUp(ext, writeName(name))
	m.w.trailed("dependency "+writeName(name)+" from "+qualifiedFrom+" to "+qualifiedTo, ";", func() {
		if doc != "" {
			m.w.line("doc /* " + doc + " */")
		}
		m.stereotypeAnnotations(ext)
	})
	m.add(ext, Approximated, m.v2Name(ext), note)
}

// extensionDetail says where and when an extension applies: at its extension
// points, when its condition holds; "" when it names neither.
func (m *migration) extensionDetail(ext *sysmlv1.Element) string {
	var parts []string
	var points []string
	for _, p := range m.model.Refs(ext, "extensionLocation") {
		points = append(points, describe(p))
	}
	for _, id := range m.model.Unresolved(ext, "extensionLocation") {
		points = append(points, id+" (not in the document)")
	}
	if len(points) > 0 {
		parts = append(parts, "at extension point(s) "+strings.Join(points, ", "))
	}
	if cond := firstOwned(ext, "condition"); cond != nil {
		if spec := firstOwned(cond, "specification"); spec != nil {
			parts = append(parts, "when "+describeValue(spec))
		}
	}
	return strings.Join(parts, " ")
}
