package migrate

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

const (
	theParameter = "the parameter "
)

// stmtNote and durNote open the diagnostics statements and durations repeat.
const (
	stmtNote = "the statement "
	durNote  = "the duration "
)

// classifyBehavior decides the v2 declaration a UML behavior becomes: action def,
// state def, calc def for an expression body, or an occurrence def for an interaction's sequence.

// The note fragments the writer repeats.
const (
	methodNote = "the method "
)

const performActionKeyword = "perform action "

func (m *migration) classifyBehavior(e *sysmlv1.Element) (category, string) {
	switch e.Type {
	case "Activity":
		return catActionDef, ""
	case "StateMachine":
		return catStateDef, ""
	case "OpaqueBehavior", "FunctionBehavior":
		if m.deciding[e] {
			return catActionDef, ""
		}
		m.deciding[e] = true
		_, ok, _ := m.calcExpr(e)
		delete(m.deciding, e)
		if ok {
			return catCalcDef, ""
		}
		return catActionDef, ""
	case "Interaction":
		// While its sequence is being resolved, its own members are taken as written.
		if m.deciding[e] {
			return catOccurrenceDef, ""
		}
		if note := m.interactionNote(e); note != "" {
			return catUnmapped, note
		}
		return catOccurrenceDef, ""
	}
	return catUnmapped, "no v2 form for a UML " + e.Type
}

// behaviorCategory reports whether cat is written by the behavior writers.
func behaviorCategory(cat category) bool {
	return cat == catActionDef || cat == catCalcDef || cat == catStateDef
}

// isBehavior reports whether e is a UML behavior.
func isBehavior(e *sysmlv1.Element) bool {
	switch e.Type {
	case "Activity", "StateMachine", "OpaqueBehavior", "FunctionBehavior", "Interaction":
		return true
	}
	return false
}

// behaviorWritesMember reports whether the body of behavior b declares its member c: what the
// owner writes for any behavior, else an activity's or a state machine's nested members and graph.
func (m *migration) behaviorWritesMember(b, c *sysmlv1.Element) bool {
	if ownerWritten(c.Role) {
		return true
	}
	switch c.Role {
	case "ownedBehavior", "nestedClassifier", "ownedAttribute", "ownedRule":
		return m.writesActivityBody(b) || b.Type == "StateMachine"
	case "ownedParameterSet":
		return true
	case "node", "edge", "group":
		return m.writesActivityBody(b)
	case "variable":
		return m.declaresVariable(b)
	case "ownedOperation", "connectionPoint":
		return b.Type == "StateMachine"
	case "lifeline", "message":
		return b.Type == "Interaction"
	}
	return false
}

// writesActivityBody reports whether b is an activity whose graph and members its v2
// body declares: every one but a test case, of which only the verified requirements are.
func (m *migration) writesActivityBody(b *sysmlv1.Element) bool {
	if b.Type != "Activity" {
		return false
	}
	cat, _ := m.classify(b)
	return cat != catVerificationDef
}

// declaresVariable reports whether b's v2 body declares its variable children
// as private features — the condition declareVariables writes them under: a
// structured node's inner action, an activity whose graph an operation's body
// hosts, or an activity written as an action or state def.
func (m *migration) declaresVariable(b *sysmlv1.Element) bool {
	switch {
	case isStructured(b):
		return true
	case b.Type != "Activity":
		return false
	case m.methodOf[b] != nil:
		return true
	}
	cat, _ := m.classify(b)
	return cat == catActionDef || cat == catStateDef
}

// unwrittenMembers reports the members of behavior b that its body neither declares nor
// accounts for otherwise, as it does the accounted roles.
func (m *migration) unwrittenMembers(b *sysmlv1.Element, accounted ...string) {
	body := "parameters and code"
	switch b.Type {
	case "Interaction":
		body = "lifelines and messages"
	case "Activity":
		body = "parameters and flow"
	case "StateMachine":
		body = "parameters and states"
	}
	for _, c := range b.Children {
		if m.behaviorWritesMember(b, c) || slices.Contains(accounted, c.Role) {
			continue
		}
		m.unmapped(c, "owned by a "+b.Type+", whose v2 body is its "+body+", not a place for a "+kindOf(c))
	}
}

// behaviorBody writes the body of a behavior or operation declaration.
func (m *migration) behaviorBody(e *sysmlv1.Element, cat category) {
	saved := m.scope
	m.scope = e
	m.comments(e)
	// Views open the body: a calc def's must end in its result expression. An
	// interaction's follow its lifelines, which its sequence view lays out.
	if e.Type != "Interaction" {
		m.views(e)
	}
	switch {
	case m.contextLeads(e, cat):
		if e.Type == "Operation" {
			m.contextIdentity(e, m.bodyWithContext(e, func() { m.operationBody(e) }))
		} else {
			m.contextIdentity(e, m.bodyWithContext(e, func() { m.calcBody(e) }))
		}
	case cat == catStateDef:
		m.stateMachineBody(e)
	case e.Type == "Interaction":
		m.interactionBody(e)
		m.views(e)
	case e.Type == "Activity":
		m.parameters(e, e)
		m.contextIdentity(e, m.bodyWithContext(e, func() { m.activityBody(e, e) }))
	default:
		m.parameters(e, e)
		m.contextIdentity(e, m.bodyWithContext(e, func() { m.opaqueBehaviorBody(e, e) }))
	}
	m.stereotypeAnnotations(e)
	m.w.markMadeUp()
	m.scope = saved
}

// methodBehavior accounts for a behavior that is the method of an operation:
// it is written as that operation's body, not as a declaration of its own.
func (m *migration) methodBehavior(e, op *sysmlv1.Element) {
	m.add(e, Mapped, m.v2Name(op), "written as the body of the operation "+qualifiedName(op)+", whose method it is")
}

// classifierBehavior writes the usage that performs or exhibits the behavior
// a class names as its classifier behavior, so an object of it runs it.
func (m *migration) classifierBehavior(c *sysmlv1.Element) {
	b, name, cat := m.classifierBehaviorUsage(c)
	if b == nil || m.asUsage[b] {
		return
	}
	ins, _ := m.contextIns(m.contextOf(b), c)
	switch cat {
	case catStateDef:
		head := "exhibit state " + writeName(name) + " : " + m.ref(b, c)
		if ins != "" {
			m.w.line(head + " { " + strings.Join(m.contextBody(b, ins), "; ") + "; }")
		} else {
			m.w.line(head + ";")
		}
	case catActionDef:
		head := performActionKeyword + writeName(name) + " : " + m.ref(b, c)
		if ins != "" {
			m.w.line(head + " { " + strings.Join(m.contextBody(b, ins), "; ") + "; }")
		} else {
			m.w.line(head + ";")
		}
	default:
		return
	}
	m.declaresBeside(b, c, writeName(name), "usage")
	m.downgrade(b, "the classifier behavior is run by every object of "+qualifiedName(c)+" as its usage "+name)
}

// classifierBehaviorUsage names the usage by which an object of c runs its
// classifier behavior, and the behavior (or the operation it is the method of)
// with its category; nil when c has no written classifier behavior of its own.
// The name is fixed on the first ask, so a reference (a call on an object, a
// swimlane's performer) may precede the declaration.
func (m *migration) classifierBehaviorUsage(c *sysmlv1.Element) (b *sysmlv1.Element, name string, cat category) {
	b = m.model.Ref(c, "classifierBehavior")
	if b == nil || b.Parent != c || !m.written(b) {
		return nil, "", catNone
	}
	if op := m.methodOf[b]; op != nil {
		b, name = op, m.operationUsage(op)
	} else {
		name = m.behaviorUsage(b)
	}
	cat, _ = m.classify(b)
	return b, name, cat
}

// operationUsage names the action usage of an operation's owner that performs
// it, which a call on an object refers to as `obj.<usage>`; the first ask names it.
func (m *migration) operationUsage(op *sysmlv1.Element) string {
	if name, ok := m.opUsage[op]; ok {
		return name
	}
	name := m.freshName(op.Parent, lowerFirst(m.nameFor(op)))
	m.opUsage[op] = name
	return name
}

// operationDirection is the direction prefix of an operation's usage: that of
// its «DirectedFeature» application, or none.
func (m *migration) operationDirection(op *sysmlv1.Element) string {
	directed := stereo(op, "DirectedFeature")
	if directed == nil {
		return ""
	}
	switch directed.Tag("featureDirection") {
	case "provided":
		return "out "
	case "required":
		return "in "
	case "providedRequired":
		return "inout "
	}
	return ""
}

// operationFeature writes the action usage that makes an operation a feature of
// its owner, as a v1 operation is; the classifier behavior's own performance is that usage.
// In a port def, whose usages may not be composite, the action is referential.
func (m *migration) operationFeature(op *sysmlv1.Element) {
	if m.classifierBehaviorOperation(op.Parent) == op {
		return
	}
	usage := m.operationUsage(op)
	kw := actionKw
	if cat, _ := m.classify(op.Parent); cat == catPortDef {
		kw = "ref " + actionKw
	}
	line := m.operationDirection(op) + kw + writeName(usage) + " : " + m.ref(op, op.Parent)
	if ins, _ := m.contextIns(m.contextOf(op), op.Parent); ins != "" {
		line += " { " + ins + "; }"
	} else {
		line += ";"
	}
	m.w.line(line)
	m.add(op, Mapped, "", "its owner's usage "+usage+" performs it, as a call on an object does")
}

// classifierBehaviorOperation is the operation whose method c's classifier
// behavior is, when it is written as one; nil otherwise.
func (m *migration) classifierBehaviorOperation(c *sysmlv1.Element) *sysmlv1.Element {
	b := m.model.Ref(c, "classifierBehavior")
	if b == nil || b.Parent != c || !m.written(b) {
		return nil
	}
	return m.methodOf[b]
}

// parameters writes the owned parameters of a behavior or operation as the
// directed parameters of the v2 definition; scope is the definition written.
func (m *migration) parameters(e, scope *sysmlv1.Element) {
	for _, p := range e.Owned("ownedParameter") {
		m.parameter(p, scope, nil)
	}
	m.parameterSets(e)
}

// parameterSets writes the parameter sets of a behavior or operation after its
// parameters (ParameterSet_Mapping): `ref set { ref [m] = p; ... }`, one
// unnamed reference usage per parameter bound to the set, in the set's order.
func (m *migration) parameterSets(e *sysmlv1.Element) {
	for _, set := range e.Owned("ownedParameterSet") {
		m.parameterSet(set)
	}
}

// parameterSet writes one parameter set. A member parameter that was not
// written is left out with a note, which approximates the set; a set with no
// written member is unmapped. A set's condition has no target and is reported
// unmapped rather than dropped.
func (m *migration) parameterSet(set *sysmlv1.Element) {
	name := m.nameOf(set)
	decl := "ref"
	if name != "" {
		decl += " " + writeName(name)
	}
	var members []string
	var note string
	if n := len(m.model.Unresolved(set, "parameter")); n > 0 {
		note = joinNotes(note, fmt.Sprintf("%d parameter(s) of the set are not in the document and are not written", n))
	}
	for _, p := range m.model.Refs(set, "parameter") {
		if !m.written(p) {
			note = joinNotes(note, theParameter+describe(p)+" of the set is not written")
			continue
		}
		if m.shadowedParams[p] {
			note = joinNotes(note, theParameter+describe(p)+" shares its name with the operation's parameter and is not written separately")
			continue
		}
		// The feature the member binds is the operation's parameter a method
		// parameter realizes, so its name and shape come from there.
		bound := p
		if op := m.realizes[p]; op != nil {
			bound = op
		}
		pname := m.nameOf(bound)
		if pname == "" {
			pname = m.nameFor(bound)
		}
		members = append(members, "ref "+m.parameterShape(bound)+" = "+writeName(pname)+";")
	}
	for _, c := range set.Owned("ownedRule") {
		m.unmapped(c, "a parameter set's condition has no target in the transformation")
	}
	if len(members) == 0 {
		m.unmapped(set, joinNotes("the set binds no parameter that is written", note))
		return
	}
	m.w.block(decl, func() { m.w.lines(members) })
	m.add(set, verdictFor(note), m.v2Name(set), note)
}

// contextLeads reports whether e's definition declares `in ref context` before its own parameters.
// Operations and calc definitions write those parameters inside bodyWithContext.
func (m *migration) contextLeads(e *sysmlv1.Element, cat category) bool {
	return e != nil && (e.Type == "Operation" || cat == catCalcDef)
}

// realizeParameters pairs a method's parameters with its operation's by position:
// one agreeing in direction and type stands for the operation's and takes its name.
func (m *migration) realizeParameters(op, method *sysmlv1.Element) {
	ops := op.Owned("ownedParameter")
	for i, mp := range method.Owned("ownedParameter") {
		if i >= len(ops) {
			return
		}
		md, _ := parameterDirection(mp)
		od, _ := parameterDirection(ops[i])
		if md != od || !m.conform(m.model.Ref(mp, "type"), m.model.Ref(ops[i], "type")) {
			continue
		}
		m.realizes[mp] = ops[i]
		m.names[mp] = m.nameFor(ops[i])
	}
}

// parameter writes one parameter; declared lists the names already written in
// the definition, so a method's parameter standing for its operation's is skipped.
func (m *migration) parameter(p, scope *sysmlv1.Element, declared map[string]bool) {
	name := m.nameOf(p)
	if name == "" {
		name = m.nameFor(p)
	}
	if op := m.realizes[p]; op != nil {
		m.add(p, Mapped, m.v2Name(op), "stands for the operation's parameter "+name+" at the same position, which is written once")
		return
	}
	dir, note := parameterDirection(p)
	if declared != nil {
		if declared[name] {
			m.shadowedParams[p] = true
			m.add(p, Mapped, m.v2Name(p), "shares the name of the operation's parameter, which is written once")
			return
		}
		declared[name] = true
		if p.Parent != scope {
			note = joinNotes(note, "the method's parameter matches none of the operation's by position, direction and type; it is declared after them, and a call binds it there")
		}
	}
	t := m.model.Ref(p, "type")
	typ, tnote := m.typeRef(t, scope)
	note = joinNotes(note, tnote)
	var b strings.Builder
	b.WriteString(dir + " " + writeName(name))
	if typ != "" {
		b.WriteString(" : " + typ)
	}
	mult, mnote := m.multiplicity(p)
	tm := m.typeModifier(p)
	if shape := tm.shape(false); shape != "" {
		mult, mnote = shape, ""
	} else {
		mult = shaped(mult, p, dir != "", false)
	}
	b.WriteString(mult)
	note = joinNotes(joinNotes(note, mnote), tm.note())
	var body []string
	bound, isBound := m.bound[p]
	if isBound {
		b.WriteString(" = " + bound)
	}
	if dv := firstOwned(p, "defaultValue"); dv != nil && isBound {
		note = joinNotes(note, "the default value "+describeValue(dv)+" gives way to the binding")
	} else if dv != nil {
		expr, ok, vnote := m.typedBehaviorValue(dv, p, scope)
		if ok {
			b.WriteString(" default = " + expr)
			note = joinNotes(note, vnote)
		} else {
			body = commentLines("default value not migrated: " + describeValue(dv) + " — " + vnote)
			note = joinNotes(note, "default value not migrated: "+vnote)
		}
	}
	v := verdictFor(note)
	if isBound {
		what := m.boundNote
		if what == "" {
			what = "the signal the transition accepts"
		}
		note = joinNotes("bound to "+bound+", "+what, note)
	}
	m.add(p, v, m.v2Name(p), note)
	m.madeUp(p, writeName(name))
	m.w.block(b.String(), func() {
		m.comments(p)
		m.w.lines(body)
		m.stereotypeAnnotations(p)
	})
}

// parameterDirection maps a UML parameter direction to a v2 one: a return
// parameter is an out parameter, since an action def has no return.
func parameterDirection(p *sysmlv1.Element) (string, string) {
	switch p.Attrs["direction"] {
	case "out":
		return "out", ""
	case "inout":
		return "inout", ""
	case "return":
		return "out", "the return parameter is written as an out parameter"
	}
	return "in", ""
}

// behaviorValue writes a value specification read inside a behavior: an opaque
// expression's names resolve from scope, the enclosing classifier's through `this`.
func (m *migration) behaviorValue(v, scope *sysmlv1.Element) (expr string, ok bool, note string) {
	if v.Type != "OpaqueExpression" {
		return m.valueExpr(v, scope)
	}
	body, lang := opaqueBody(v)
	return m.behaviorExpr(body, lang, scope)
}

// typedBehaviorValue writes v as the value of feature f, read inside scope: a
// translated body must yield what f holds, and a literal, opaque or not, is
// checked against that type.
func (m *migration) typedBehaviorValue(v, f, scope *sysmlv1.Element) (expr string, ok bool, note string) {
	if v.Type != "OpaqueExpression" {
		return m.featureValue(v, f, scope)
	}
	t := m.model.Ref(f, "type")
	body, lang := opaqueBody(v)
	expr, ok, note = m.behaviorExprAs(body, lang, scope, m.wantedOf(f))
	if !ok {
		return expr, ok, note
	}
	note = joinNotes(note, m.mixedTypesNote(f))
	if kind, _ := exprLiteral(expr); kind != "" && m.scalarBase(t) == "" && (m.structuredValueType(t) || m.written(t)) {
		return "", false, "the literal " + expr + " is not a value of " + qualifiedName(t) + ", which has no scalar base"
	}
	return expr, ok, note
}

// behaviorExpr writes text as a v2 expression read inside scope, or refuses
// with the reason: it is not expression syntax, or a name resolves to nothing.
func (m *migration) behaviorExpr(text, lang string, scope *sysmlv1.Element) (expr string, ok bool, note string) {
	return m.behaviorExprAs(text, lang, scope, wanted{})
}

// behaviorExprAs is behaviorExpr yielding what want asks for: a body in a
// language the translator reads is translated first, then read as v2 syntax.
func (m *migration) behaviorExprAs(text, lang string, scope *sysmlv1.Element, want wanted) (expr string, ok bool, note string) {
	expr, ok, note, _ = m.behaviorExprHow(text, lang, scope, want)
	return expr, ok, note
}

// behaviorExprHow is behaviorExprAs also reporting whether the translator
// wrote the expression, rather than the body being v2 syntax already. An
// expression that is one literal is checked to spell a value of the wanted scalar.
func (m *migration) behaviorExprHow(text, lang string, scope *sysmlv1.Element, want wanted) (expr string, ok bool, note string, translated bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false, "the expression has no body", false
	}
	if dialectOf(lang) != dialectNone {
		expr, note, refused := m.translatedExpr(text, lang, scope, want)
		if refused == nil {
			m.noted(scope, note)
			expr, ok, note = m.literalExprAs(expr, scope, want)
			return expr, ok, note, true
		}
		if refused.final(lang) {
			return "", false, refused.note(), false
		}
	}
	expr, ok, note = m.v2Expr(text, lang, scope, want)
	if !ok {
		return "", false, note, false
	}
	expr, ok, lnote := m.literalExprAs(expr, scope, want)
	return expr, ok, joinNotes(note, lnote), false
}

// literalExprAs writes expr as the value want asks for when it is one literal,
// and as it is otherwise.
func (m *migration) literalExprAs(expr string, scope *sysmlv1.Element, want wanted) (value string, ok bool, note string) {
	kind, text := exprLiteral(expr)
	return m.literalAs(kind, expr, text, scope, want)
}

// v2Expr writes text, already v2 expression syntax, read inside scope, or
// refuses with the reason: it is not expression syntax, or a name resolves to nothing.
func (m *migration) v2Expr(text, lang string, scope *sysmlv1.Element, want wanted) (expr string, ok bool, note string) {
	refs, ok, note := m.v2Refs(text, lang, scope)
	if !ok {
		return "", false, note
	}
	text, why, unchecked := m.measuredV2(text, refs, scope, want)
	if why != "" {
		return "", false, why + langNote(lang)
	}
	refs, _ = exprRefs(text)
	return m.v2Spelled(text, refs, scope), true, unchecked
}

// v2Refs lists what text, already v2 expression syntax, reads inside scope, or
// refuses with the reason: it is not expression syntax, or a name resolves to nothing.
func (m *migration) v2Refs(text, lang string, scope *sysmlv1.Element) (refs []reference, ok bool, note string) {
	refs, ok = exprRefs(text)
	if !ok {
		return nil, false, "not v2 expression syntax" + langNote(lang)
	}
	if missing := m.invisible(refs, scope); missing != "" {
		return nil, false, missing + langNote(lang)
	}
	return refs, true, ""
}

// v2Spelled writes text, whose names are refs, as read inside scope: its
// library roots renamed and its owner's features qualified.
func (m *migration) v2Spelled(text string, refs []reference, scope *sysmlv1.Element) string {
	text = m.renamedReferences(text, refs, scope)
	refs, _ = exprRefs(text)
	return m.qualifySelf(text, refs, scope)
}

// qualifySelf prefixes `this.` (or the subject's name, in a test case) to each name
// in text that resolves to a feature of the classifier enclosing scope.
func (m *migration) qualifySelf(text string, refs []reference, scope *sysmlv1.Element) string {
	visible, _ := m.visibleFrom(scope)
	var starts []int
	for _, r := range refs {
		if r.global || r.local != "" || len(r.steps) == 0 {
			continue
		}
		f := visible[r.steps[0].name]
		if f == nil || (f.Type != "Property" && f.Type != "Port") || !m.ownedByClassifier(f, scope) {
			continue
		}
		starts = append(starts, r.start)
	}
	if len(starts) == 0 {
		return text
	}
	// Inside a def a classifier feature spells through the context parameter;
	// inside a usage it resolves bare, so no prefix is inserted there.
	prefix := m.self + "."
	if m.self == "this" {
		prefix = m.selfPrefix(scope)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(starts)))
	for _, s := range starts {
		text = text[:s] + prefix + text[s:]
	}
	return text
}

// ownedByClassifier reports whether feature f belongs to a classifier that
// scope's behavior is written inside, rather than to the behavior itself.
func (m *migration) ownedByClassifier(f, scope *sysmlv1.Element) bool {
	owner := f.Parent
	if owner == nil {
		return false
	}
	cur := scope
	for ; cur != nil && !isBehavior(cur) && cur.Type != "Operation" && !ruleDef(cur); cur = cur.Parent {
		if cur == owner {
			return false
		}
	}
	for ; cur != nil; cur = cur.Parent {
		if cur == owner {
			return !behaviorScope(cur)
		}
		if !behaviorScope(cur) && !ruleDef(cur) {
			return m.inherits(cur, owner)
		}
	}
	return false
}

// behaviorScope reports whether `this` reaches through e to the classifier
// enclosing it: a behavior, an operation or a piece of a state machine.
func behaviorScope(e *sysmlv1.Element) bool {
	switch e.Type {
	case "Operation", "Region", "State", "Transition", "Pseudostate", "FinalState":
		return true
	}
	return isBehavior(e)
}

// assignment is one statement of an opaque body written as a v2 assignment.
var assignment = regexp.MustCompile(`^([\p{L}_][\p{L}\p{N}_ ]*)\s*(\+\+|--|[-+*/]?=)\s*(.*)$`)

// statements writes an opaque body as v2 assignments read inside scope: a body
// in a language the translator reads is translated first, then each statement
// is read as an assignment of a v2 expression; else refuses with the reason.
func (m *migration) statements(body, lang string, scope *sysmlv1.Element) (lines []string, ok bool, note string) {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, false, emptyBodyNote
	}
	if dialectOf(lang).script() {
		lines, note, otherwise, refused := m.translatedStatements(body, lang, scope)
		if refused == nil {
			m.noted(scope, note)
			m.notedAs(scope, Approximated, otherwise)
			return lines, true, ""
		}
		if refused.final(lang) {
			return nil, false, refused.note()
		}
	}
	return m.v2Statements(body, lang, scope)
}

// v2Statements writes an opaque body whose every statement assigns a v2
// expression to a visible feature, else refuses with the reason.
func (m *migration) v2Statements(body, lang string, scope *sysmlv1.Element) (lines []string, ok bool, note string) {
	assigns, ok, note := m.v2Assignments(body, lang, scope)
	if !ok {
		return nil, false, note
	}
	for _, a := range assigns {
		target := m.assignable(a.feature, a.name, scope)
		switch a.op {
		case "++", "--":
			lines = append(lines, "assign "+target+" := "+target+" "+a.op[:1]+" "+a.rhs+";")
			continue
		}
		expr := m.v2Spelled(a.rhs, a.refs, scope)
		if a.op != "=" {
			expr = target + " " + a.op[:1] + " (" + expr + ")"
		}
		lines = append(lines, "assign "+target+" := "+expr+";")
	}
	return lines, true, joinNotes("the "+langName(lang)+" body is written as v2 assignments", note)
}

// v2Assignment is one statement of an opaque body written as v2 assignments:
// the feature assigned by name, the operator, and the v2 expression assigned
// with the names it reads (none for `++` and `--`).
type v2Assignment struct {
	feature *sysmlv1.Element
	name    string
	op      string
	rhs     string
	refs    []reference
}

// v2Assignments reads an opaque body as assignments of v2 expressions to
// features visible from scope, else refuses with the reason.
func (m *migration) v2Assignments(body, lang string, scope *sysmlv1.Element) (assigns []v2Assignment, ok bool, note string) {
	if strings.ContainsAny(body, "{}") {
		return nil, false, "the body is not a sequence of assignments" + langNote(lang)
	}
	for _, st := range strings.Split(body, ";") {
		st = strings.TrimSpace(st)
		if st == "" {
			continue
		}
		mt := assignment.FindStringSubmatch(st)
		if mt == nil || strings.HasPrefix(mt[3], "=") {
			return nil, false, stmtNote + strconv.Quote(st) + " is not an assignment of a v2 expression" + langNote(lang)
		}
		a := v2Assignment{name: strings.TrimSpace(mt[1]), op: mt[2], rhs: strings.TrimSpace(mt[3])}
		if a.feature = m.assignableFeature(a.name, scope); a.feature == nil {
			return nil, false, "the statement assigns " + a.name + ", which nothing visible from " + qualifiedName(scope) + " is called" + langNote(lang)
		}
		switch a.op {
		case "++", "--":
			if a.rhs != "" {
				return nil, false, stmtNote + strconv.Quote(st) + " is not an assignment" + langNote(lang)
			}
			one, why, _, _ := m.measuredV2Assigned(a, scope)
			if why != "" {
				return nil, false, stmtNote + strconv.Quote(st) + " is not migrated: " + why + langNote(lang)
			}
			a.rhs = one
			assigns = append(assigns, a)
			continue
		}
		refs, ok, enote := m.v2Refs(a.rhs, lang, scope)
		if !ok {
			return nil, false, stmtNote + strconv.Quote(st) + " assigns a value whose expression is not migrated: " + enote
		}
		a.refs = refs
		rhs, why, unchecked, whole := m.measuredV2Assigned(a, scope)
		note = joinNotes(note, unchecked)
		if why != "" {
			return nil, false, stmtNote + strconv.Quote(st) + " assigns a value whose expression is not migrated: " + why + langNote(lang)
		}
		if whole {
			a.op = "="
		}
		a.rhs = rhs
		a.refs, _ = exprRefs(rhs)
		assigns = append(assigns, a)
	}
	if len(assigns) == 0 {
		return nil, false, emptyBodyNote
	}
	return assigns, true, note
}

// assignableFeature is the feature an assignment to name read in scope writes:
// a parameter or local of the behavior, or a feature of its classifier; nil
// when nothing visible so named is one.
func (m *migration) assignableFeature(name string, scope *sysmlv1.Element) *sysmlv1.Element {
	visible, _ := m.visibleFrom(scope)
	f := visible[name]
	if f == nil {
		return nil
	}
	switch f.Type {
	case "Parameter", "Property", "Port":
		return f
	}
	return nil
}

// assignable writes the v2 target of an assignment to the feature f, called
// name in scope: a parameter or local of the behavior bare, a feature of its
// classifier through the context parameter in a def or bare inside the
// object's usages.
func (m *migration) assignable(f *sysmlv1.Element, name string, scope *sysmlv1.Element) string {
	if m.ownedByClassifier(f, scope) {
		return m.ownerPrefix(scope) + writeName(name)
	}
	return writeName(name)
}

// durationUnits scales a v1 duration's unit to seconds, spelled as the simulation toolkit
// spells the units of fixed length (plus `secs`, `mins`, `us`); none is its default, the millisecond.
var durationUnits = map[string]float64{
	"": 1e-3, "ms": 1e-3, "millisec": 1e-3, "millisecond": 1e-3, "milliseconds": 1e-3,
	"s": 1, "sec": 1, "secs": 1, "second": 1, "seconds": 1,
	"us": 1e-6, "µs": 1e-6, "microsec": 1e-6, "microsecond": 1e-6, "microseconds": 1e-6,
	"ns": 1e-9, "nsec": 1e-9, "nanosecond": 1e-9, "nanoseconds": 1e-9,
	"m": 60, "min": 60, "mins": 60, "minute": 60, "minutes": 60,
	"h": 3600, "hr": 3600, "hrs": 3600, "hour": 3600, "hours": 3600,
	"d": 86400, "day": 86400, "days": 86400,
	"wk": 604800, "week": 604800, "weeks": 604800,
}

// bareDurationNote says how a duration with no unit is read.
const bareDurationNote = " carries no unit and is read in milliseconds, the simulation toolkit's default"

var (
	durationTerm     = regexp.MustCompile(`^([0-9]*\.?[0-9]+(?:[eE][-+]?[0-9]+)?)\s*([\p{L}µ]*)`)
	durationVariable = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]*\s*=\s*`)
)

// parseDuration reads a duration literal such as `1s`, `0.5 s`, `80ms`, `2 min`, `200`
// (bare: milliseconds) or `t = 1 minute 30 seconds` as seconds written as a v2 real literal.
func parseDuration(text string) (seconds string, bare, ok bool) {
	rest := durationVariable.ReplaceAllString(strings.TrimSpace(text), "")
	if rest == "" {
		return "", false, false
	}
	var total float64
	for terms := 0; rest != ""; terms++ {
		mt := durationTerm.FindStringSubmatch(rest)
		if mt == nil {
			return "", false, false
		}
		v, err := strconv.ParseFloat(mt[1], 64)
		if err != nil {
			return "", false, false
		}
		scale, known := durationUnits[strings.ToLower(mt[2])]
		if !known || (mt[2] == "" && terms > 0) {
			return "", false, false
		}
		bare = mt[2] == ""
		total += v * scale
		rest = strings.TrimSpace(rest[len(mt[0]):])
	}
	if math.IsInf(total, 0) || math.IsNaN(total) {
		return "", false, false
	}
	return computedLiteral(total), bare, true
}

// computedLiteral writes the result of arithmetic as a v2 real literal at 15
// significant digits, so the binary rounding noise of the arithmetic is not written.
func computedLiteral(v float64) string {
	if rounded, err := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 15, 64), 64); err == nil {
		v = rounded
	}
	return realLiteral(v)
}

// realLiteral writes a float as a v2 real literal, with a decimal point.
func realLiteral(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

// singleValue is the min of a duration interval whose max is a duration without
// an expression in a MagicDraw document, which is how that tool stores and shows
// a constraint written with one value, `{60s}`; ok is false for anything else.
func (m *migration) singleValue(spec *sysmlv1.Element, lo string, lok, hok bool) (bound, note string, ok bool) {
	if !lok || hok || !m.fromMagicDraw() {
		return "", "", false
	}
	v := m.model.Ref(spec, "max")
	if v == nil || v.Type != "Duration" && v.Type != "TimeExpression" {
		return "", "", false
	}
	for v != nil && (v.Type == "Duration" || v.Type == "TimeExpression") {
		v = firstOwned(v, "expr")
	}
	if v != nil {
		return "", "", false
	}
	return lo, "the max is a duration without an expression, MagicDraw's form of the one-valued constraint {" + lo + " s}", true
}

// fromMagicDraw reports whether MagicDraw or Cameo wrote the document, by the
// exporter it names or the extender of its tool-private extensions.
func (m *migration) fromMagicDraw() bool {
	tool := func(s string) bool {
		s = strings.ToLower(s)
		return strings.Contains(s, "magicdraw") || strings.Contains(s, "cameo")
	}
	if tool(m.model.Exporter) {
		return true
	}
	for _, ext := range m.model.Extensions {
		if tool(ext.Extender) {
			return true
		}
	}
	return false
}

// openInterval says why an interval lacking a usable bound is not written as a
// wait: open on one side, it admits every wait past the bound it has.
func (m *migration) openInterval(spec *sysmlv1.Element, lo string, lok bool, lnote, hi string, hok bool, hnote string) string {
	missing := func(role, note string) string {
		if m.model.Ref(spec, role) == nil {
			return "the interval has no " + role
		}
		return "the interval's " + role + " is not written: " + note
	}
	switch {
	case lok && !hok:
		return missing("max", hnote) + ", so the interval is open above and no one wait of at least " + lo + " s stands for it"
	case hok && !lok:
		return missing("min", lnote) + ", so the interval is open below and no one wait of at most " + hi + " s stands for it"
	}
	return joinNotes(missing("min", lnote), missing("max", hnote))
}

// durationExpr writes a UML duration value as a v2 expression in seconds: a scaled
// literal, a bare number, or an expression read in scope; else ok is false with why.
func (m *migration) durationExpr(v, scope *sysmlv1.Element) (expr string, ok bool, note string) {
	for v != nil && (v.Type == "Duration" || v.Type == "TimeExpression") {
		v = firstOwned(v, "expr")
	}
	if v == nil {
		return "", false, "the duration has no expression"
	}
	switch v.Type {
	case "LiteralString":
		if s, bare, ok := parseDuration(v.Attrs["value"]); ok {
			return s, true, literalDurationNote(v.Attrs["value"], bare)
		}
		expr, ok, note := m.symbolicDuration(v.Attrs["value"], "", scope)
		if !ok {
			return "", false, durNote + strconv.Quote(v.Attrs["value"]) + " is neither a number with a time unit nor an expression: " + note
		}
		return expr, true, note
	case "LiteralInteger", "LiteralReal", "LiteralUnlimitedNatural":
		if v.Type == "LiteralUnlimitedNatural" && v.Attrs["value"] == "*" {
			return "", false, "the duration * is unbounded"
		}
		expr, ok, note := m.valueExpr(v, scope)
		if !ok {
			return "", false, note
		}
		if s, _, ok := parseDuration(expr); ok {
			return s, true, durNote + expr + bareDurationNote
		}
		return "", false, durNote + expr + " is not a finite number"
	case "OpaqueExpression":
		body, lang := opaqueBody(v)
		if s, bare, ok := parseDuration(body); ok {
			return s, true, literalDurationNote(body, bare)
		}
		expr, ok, note := m.symbolicDuration(body, lang, scope)
		if !ok {
			return "", false, durNote + strconv.Quote(body) + " is neither a number with a time unit nor an expression: " + note
		}
		return expr, true, note
	}
	return "", false, "a UML " + v.Type + " has no v2 duration form"
}

// literalDurationNote notes a duration literal read with no unit; a unit needs none.
func literalDurationNote(text string, bare bool) string {
	if !bare {
		return ""
	}
	return durNote + strconv.Quote(strings.TrimSpace(text)) + bareDurationNote
}

// calcExpr returns the result expression of an opaque or function behavior,
// when its one body is a v2 expression whose names resolve from the behavior.
func (m *migration) calcExpr(e *sysmlv1.Element) (expr string, ok bool, note string) {
	expr, ok, note, _ = m.calcExprHow(e)
	return expr, ok, note
}

// calcExprHow is calcExpr also reporting whether the translator wrote the expression.
func (m *migration) calcExprHow(e *sysmlv1.Element) (expr string, ok bool, note string, translated bool) {
	bodies := e.Values("body")
	if len(bodies) > 1 {
		return "", false, "the behavior has " + strconv.Itoa(len(bodies)) + " bodies; only one can be the result expression", false
	}
	body, lang := opaqueBody(e)
	if body == "" {
		return "", false, "the behavior has no body", false
	}
	want, rnote := m.calcResult(e)
	if rnote != "" {
		return "", false, rnote, false
	}
	return m.behaviorExprHow(body, lang, e, want)
}

// calcResult is what a behavior's result expression must yield: the value of
// its one return or output parameter; a behavior with none wants any value,
// and with several the expression can stand for none of them.
func (m *migration) calcResult(e *sysmlv1.Element) (wanted, string) {
	var outs []*sysmlv1.Element
	for _, p := range e.Owned("ownedParameter") {
		if dir, _ := parameterDirection(p); dir != "in" {
			outs = append(outs, p)
		}
	}
	switch len(outs) {
	case 0:
		return wanted{}, ""
	case 1:
		return m.wantedOf(outs[0]), ""
	}
	return wanted{}, "the behavior has " + strconv.Itoa(len(outs)) + " output parameters; one result expression can stand for none of them"
}

// resultRefusal is why a body the translator reads whole as an expression is
// still no result expression for e: its type, or which parameter it would be.
func (m *migration) resultRefusal(e *sysmlv1.Element) string {
	body, lang := opaqueBody(e)
	if dialectOf(lang) == dialectNone {
		return ""
	}
	want, rnote := m.calcResult(e)
	_, _, err := m.translatedExpr(body, lang, e, want)
	switch {
	case err == nil:
		return rnote
	case err.kind == refusedType:
		return err.note()
	}
	return ""
}

// calcBody writes an opaque or function behavior's parameters and result expression.
func (m *migration) calcBody(e *sysmlv1.Element) {
	m.unwrittenMembers(e)
	m.parameters(e, e)
	expr, _, _, translated := m.calcExprHow(e)
	_, lang := opaqueBody(e)
	m.textualReps(e)
	m.w.line(expr)
	if lang != "" && !translated {
		m.downgrade(e, "the "+lang+" body is written verbatim as the result expression, since it is also v2 expression syntax")
	}
}

// opaqueBehaviorBody writes assignments when possible and keeps every body as text.
func (m *migration) opaqueBehaviorBody(e, scope *sysmlv1.Element) {
	m.unwrittenMembers(e)
	m.textualReps(e)
	body, lang := opaqueBody(e)
	lines, ok, note := m.statements(body, lang, scope)
	if !ok {
		if note == emptyBodyNote && opaqueBodiesEmpty(e) {
			return
		}
		if r := m.resultRefusal(e); r != "" && r != note {
			note = "as the result expression, " + r + "; as statements, " + note
		}
		m.opaqueBodyComments(e, note)
		keptAs := "a textual representation, which is not executed"
		if lang == "" {
			keptAs = "a comment"
		}
		m.downgrade(e, "the body is kept as "+keptAs+": "+note)
		return
	}
	name := m.freshName(scope, "body")
	m.w.line("first start then " + writeName(name) + ";")
	m.w.block(actionKw+writeName(name), func() { m.w.lines(lines) })
	m.w.line(firstKw + writeName(name) + " then done;")
	if note != "" {
		m.downgrade(e, note)
	}
}

func (m *migration) textualReps(e *sysmlv1.Element) {
	for _, pair := range opaqueBodyPairs(e) {
		if strings.TrimSpace(pair.body) != "" && pair.language != "" {
			m.w.lines(prefixFirst("rep language "+source.StandardStringText(pair.language)+" ", opaqueRepresentationCommentLines(pair.body)))
		}
	}
}

func (m *migration) opaqueBodyComments(e *sysmlv1.Element, note string) {
	for _, pair := range opaqueBodyPairs(e) {
		if pair.body != "" && pair.language == "" {
			m.opaqueComment(pair.body, "", note)
		}
	}
}

// opaqueComment keeps an opaque body the mapping cannot write as a comment.
func (m *migration) opaqueComment(body, lang, note string) {
	text := "body not migrated"
	if note != "" {
		text += " (" + note + ")"
	}
	if lang != "" {
		text += " {" + lang + "}"
	}
	if body != "" {
		text += ":\n" + body
	}
	m.w.lines(commentLines(text))
}

func langName(lang string) string {
	if lang == "" {
		return "opaque"
	}
	return lang
}

// operationBody writes an operation's parameters, conditions and method; the
// parameters are those actionParameters lists, so a call binds what is declared.
func (m *migration) operationBody(op *sysmlv1.Element) {
	declared := map[string]bool{}
	for _, p := range op.Owned("ownedParameter") {
		m.parameter(p, op, declared)
	}
	method := m.model.Ref(op, "method")
	if method != nil && method.Parent == op.Parent {
		for _, p := range method.Owned("ownedParameter") {
			m.parameter(p, op, declared)
		}
	}
	m.parameterSets(op)
	if method != nil && method.Parent == op.Parent {
		m.parameterSets(method)
	}
	m.operationConditions(op)
	switch {
	case method == nil:
		if len(m.model.Unresolved(op, "method")) > 0 {
			m.downgrade(op, "the method refers to nothing in the document; the operation is written abstract")
		}
	case method.Parent != op.Parent:
		m.downgrade(op, methodNote+qualifiedName(method)+" is owned elsewhere and written there; the operation is written abstract")
	case method.Type == "Activity":
		m.activityBody(method, op)
	case method.Type == "OpaqueBehavior" || method.Type == "FunctionBehavior":
		m.opaqueBehaviorBody(method, op)
	default:
		m.downgrade(op, "a "+method.Type+" method has no action body form")
	}
}

// abstractOperation reports whether an operation is written abstract: it has
// no method of its own to become its body.
func (m *migration) abstractOperation(op *sysmlv1.Element) bool {
	return op.Type == "Operation" && m.bodyMethod(op) == nil
}

// bodyMethod is the behavior written as op's body: its method, owned beside it; nil otherwise.
func (m *migration) bodyMethod(op *sysmlv1.Element) *sysmlv1.Element {
	if op.Type != "Operation" {
		return nil
	}
	if method := m.model.Ref(op, "method"); method != nil && method.Parent == op.Parent {
		return method
	}
	return nil
}

// operationConditions writes an operation's pre-, post- and body conditions
// as asserted constraints when they are v2 expressions, else as comments.
func (m *migration) operationConditions(op *sysmlv1.Element) {
	for _, role := range []string{"precondition", "postcondition", "bodyCondition"} {
		for _, c := range m.model.Refs(op, role) {
			spec := firstOwned(c, "specification")
			if spec == nil {
				m.unmapped(c, "the "+role+" has no specification")
				continue
			}
			expr, ok, note := m.behaviorValue(spec, op)
			if !ok {
				m.w.lines(commentLines(role + " not migrated: " + describeValue(spec) + " — " + note))
				m.add(c, Unmapped, "", note)
				continue
			}
			decl := "assert constraint"
			if m.nameOf(c) != "" {
				decl += " " + writeName(m.nameOf(c))
			}
			m.w.line(decl + " { " + expr + " }")
			m.add(c, verdictFor(note), m.v2Name(c), joinNotes("the "+role+" is asserted over the action", note))
		}
	}
	for _, r := range op.Owned("ownedRule") {
		if m.reported(r) {
			continue
		}
		m.rule(r)
	}
}

// reported says whether e already has a report entry.
func (m *migration) reported(e *sysmlv1.Element) bool {
	_, ok := m.indexed[e.ID]
	return ok
}

// reception writes a reception as an action def of its owner that accepts the signal, from the
// object and via each port it arrives at, performs the method and accepts again, performed from creation.
func (m *migration) reception(r *sysmlv1.Element) {
	sig := m.model.Ref(r, "signal")
	if sig == nil || !m.written(sig) {
		m.receptionComment(r, sig)
		return
	}
	owner := r.Parent
	name := m.nameFor(r)
	usage := m.freshName(owner, lowerFirst(name))
	ports, info := m.arrivalRoutes(owner, sig, "reception")
	method := m.model.Ref(r, "method")
	performed := method
	if op := m.methodOf[method]; op != nil {
		performed = op
	}
	route := receptionRoute{owner: owner, sig: sig, method: performed, used: map[string]bool{"start": true, "done": true}}
	if performed != nil && m.asUsage[performed] {
		route.used[m.nameFor(performed)] = true
	}
	spread := ""
	body := func() {
		from := "start"
		if len(ports) > 0 {
			from = freshIn(route.used, "spread")
			spread = from
			m.w.line("first start then " + from + ";")
			m.w.line("fork " + from + ";")
		}
		m.receptionLoop(r, &route, from, nil)
		for _, p := range ports {
			m.receptionLoop(r, &route, from, p)
		}
	}
	desc := "written as an action def accepting " + m.nameFor(sig)
	if m.blockOwner(owner) && (len(ports) > 0 || performed != nil && m.asUsage[performed]) {
		// The loop reaches the object's ports or usages, which only a usage of the block does.
		m.names[r], m.asUsage[r] = usage, true
		m.w.block(performActionKeyword+writeName(usage), body)
		m.declares(r, owner, writeName(usage), "")
		if spread != "" {
			m.declares(r, owner, writeName(usage)+"::"+spread, "spread")
		}
		m.declaresRoutes(r, &route, writeName(usage))
		desc = "written as an action usage accepting " + m.nameFor(sig)
	} else {
		parameter := ""
		m.w.block("action def "+writeName(name), func() { parameter = m.bodyWithContext(r, body) })
		m.declares(r, owner, writeName(usage), "")
		m.declares(r, owner, writeName(name), "def")
		if parameter != "" {
			m.declares(r, owner, writeName(name)+"::"+writeName(parameter), "context")
		}
		if spread != "" {
			m.declares(r, owner, writeName(name)+"::"+spread, "spread")
		}
		m.declaresRoutes(r, &route, writeName(name))
		ins, _ := m.contextIns(m.contextOf(r), owner)
		if ins == "" {
			m.w.line(performActionKeyword + writeName(usage) + " : " + writeName(name) + ";")
		} else {
			m.w.line(performActionKeyword + writeName(usage) + " : " + writeName(name) + " { " + ins + "; }")
		}
	}
	m.receptionParameters(r, sig)
	if route.performed {
		desc += " and performing its method " + qualifiedName(method)
		if performed != method {
			desc += " as the operation " + qualifiedName(performed) + ", whose body it is"
		}
	}
	m.add(r, verdictFor(route.note), m.v2Name(r), joinNotes(joinNotes(desc+", which its owner performs as "+usage+" from creation, accepting the signal again after each", route.note), info))
}

// receptionRoute is what every accept loop of one reception shares: the signal and the method
// as written (the operation whose body it is), the names taken, and whether it is performed.
type receptionRoute struct {
	owner, sig, method *sysmlv1.Element
	used               map[string]bool
	note               string
	performed          bool
	// made lists the members written for the accept loops, each with its role.
	made []alsoDeclared
}

// declaresRoutes records the members of reception r's accept loops, written within the declaration
// named within, as identified beside r's xmi:id by it and their roles, unless another is by that id.
func (m *migration) declaresRoutes(r *sysmlv1.Element, route *receptionRoute, within string) {
	for _, d := range route.made {
		if m.projectID != "" {
			m.alsoDeclared[r] = append(m.alsoDeclared[r], alsoDeclared{
				under: route.owner, name: within + "::" + d.name, role: d.role, besideOwn: true, yields: true,
			})
		}
	}
}

// receptionLoop writes one accept loop of reception r reached from node from: an accept of the
// signal from the object, or via port when given, the method performed when it can be, and the return.
func (m *migration) receptionLoop(r *sysmlv1.Element, route *receptionRoute, from string, port *sysmlv1.Element) {
	suffix, via, role := "", "", ""
	if port != nil {
		// A route via a port is told from the others by the port's xmi:id.
		role = "-via-" + port.ID
		suffix = " via " + m.nameFor(port)
		via = " via " + m.ownerPrefix(r) + writeName(m.nameFor(port))
	}
	trig := writeName(freshIn(route.used, "receive"+suffix))
	payload := writeName(freshIn(route.used, lowerFirst(m.nameFor(route.sig))+suffix))
	m.w.line(firstKw + from + thenKw + trig + ";")
	m.w.line(actionKw + trig + " accept " + payload + " : " + m.acceptSignalRef(route.sig, route.owner, payload) + via + ";")
	identified := port == nil || elementIDShape.MatchString(port.ID)
	if identified {
		route.made = append(route.made, alsoDeclared{name: trig, role: "receive" + role}, alsoDeclared{name: trig + "::" + payload, role: "payload" + role})
	}
	last := trig
	method := route.method
	switch {
	case method == nil:
		if len(m.model.Unresolved(r, "method")) > 0 {
			route.note = "the method refers to nothing in the document; the reception only accepts the signal"
		} else {
			route.note = "the reception has no method, so it only accepts the signal"
		}
	case !m.written(method) || !(method.Type == "Operation" || hasActionForm(method)):
		route.note = methodNote + qualifiedName(method) + " has no action def to perform; the reception only accepts the signal"
	default:
		args, refusal := m.receptionArguments(method, route.sig, trig+"."+payload)
		if refusal != "" {
			route.note = refusal + "; the reception only accepts the signal"
			break
		}
		run := writeName(freshIn(route.used, "run"+suffix))
		last, route.performed = run, true
		if identified {
			route.made = append(route.made, alsoDeclared{name: run, role: "run" + role})
		}
		m.w.line(firstKw + trig + thenKw + run + ";")
		decl := actionKw + run + " : " + m.ref(method, route.owner)
		if m.asUsage[method] {
			decl = "perform " + actionKw + run + " ::> " + m.ref(method, route.owner)
		}
		if len(args) == 0 {
			m.w.line(decl + ";")
		} else {
			m.w.line(decl + " { " + strings.Join(args, "; ") + "; }")
		}
	}
	m.w.line(firstKw + last + thenKw + trig + ";")
}

// receptionComment writes a reception whose signal has no v2 declaration as a
// comment, since nothing could accept it.
func (m *migration) receptionComment(r, sig *sysmlv1.Element) {
	text := "reception " + describe(r)
	var note string
	if sig == nil {
		note = m.dangling(r, "signal")
		if note == "" || len(m.model.Unresolved(r, "signal")) == 0 {
			note = joinNotes(note, "the reception names no signal")
		}
	} else {
		text += " accepts " + qualifiedName(sig)
		note = "the signal " + qualifiedName(sig) + " has no v2 declaration in the document"
	}
	m.w.lines(prefixFirst(commentPrefix, commentLines(text)))
	m.add(r, Unmapped, "", note)
}

// actionParameters lists the parameters the action def written for behavior b declares: an
// operation's own, then its method's that stand for none of them by position or name.
func (m *migration) actionParameters(b *sysmlv1.Element) []*sysmlv1.Element {
	params := b.Owned("ownedParameter")
	method := m.model.Ref(b, "method")
	if b.Type != "Operation" || method == nil || method.Parent != b.Parent {
		return params
	}
	declared := map[string]bool{}
	for _, p := range params {
		declared[m.nameFor(p)] = true
	}
	for _, p := range method.Owned("ownedParameter") {
		if m.realizes[p] != nil || declared[m.nameFor(p)] {
			continue
		}
		declared[m.nameFor(p)] = true
		params = append(params, p)
	}
	return params
}

// receptionArguments binds the method's in parameters to the accepted signal's attributes of the
// same name, conforming in type and multiplicity; one that does not, or is missing where a value
// is required, refuses the method.
func (m *migration) receptionArguments(method, sig *sysmlv1.Element, payload string) (args []string, refusal string) {
	attrs := map[string]*sysmlv1.Element{}
	for _, a := range m.signalAttributes(sig) {
		attrs[m.nameOf(a)] = a
	}
	for _, p := range m.actionParameters(method) {
		dir, _ := parameterDirection(p)
		if dir != "in" && dir != "inout" {
			continue
		}
		name := m.nameOf(p)
		a := attrs[name]
		if name == "" || a == nil {
			if requiresValue(p) {
				refusal = joinNotes(refusal, methodNote+qualifiedName(method)+"'s parameter "+m.nameFor(p)+" must hold a value that no attribute of the signal supplies")
			}
			continue
		}
		if why := m.bindingMismatch(a, p); why != "" {
			refusal = joinNotes(refusal, "the signal's attribute "+name+" "+why+" the method "+qualifiedName(method)+"'s parameter "+m.nameFor(p))
			continue
		}
		args = append(args, m.parameterBinding(p, name, payload+"."+writeName(name)))
	}
	return args, refusal
}

// parameterBinding writes the binding of parameter p, called name, in the body of an action
// usage of its behavior, keeping p's direction so an inout value is written back.
func (m *migration) parameterBinding(p *sysmlv1.Element, name, expr string) string {
	dir, _ := parameterDirection(p)
	return dir + " " + writeName(name) + m.parameterShape(p) + " = " + expr
}

// bindingMismatch says why feature a cannot be bound to parameter p: its type does not conform
// or its multiplicity does not lie within p's; "" when it can. Non-literal bounds are trusted.
func (m *migration) bindingMismatch(a, p *sysmlv1.Element) string {
	at, pt := m.model.Ref(a, "type"), m.model.Ref(p, "type")
	if !m.conform(at, pt) {
		return "is typed by " + qualifiedName(at) + ", which does not conform to the type " + qualifiedName(pt) + " of"
	}
	al, au, aok := bounds(a)
	pl, pu, pok := bounds(p)
	if aok && pok && (al < pl || (pu >= 0 && (au < 0 || au > pu))) {
		return "has multiplicity " + boundsText(al, au) + ", which does not lie within the " + boundsText(pl, pu) + " of"
	}
	return ""
}

// receptionParameters reports a reception's own parameters, which mirror the
// signal's attributes and are carried by the accepted payload.
func (m *migration) receptionParameters(r, sig *sysmlv1.Element) {
	attrs := map[string]*sysmlv1.Element{}
	for _, a := range m.signalAttributes(sig) {
		attrs[m.nameOf(a)] = a
	}
	for _, p := range r.Owned("ownedParameter") {
		if a := attrs[m.nameOf(p)]; a != nil {
			m.add(p, Mapped, m.v2Name(a), "stands for the signal's attribute "+m.nameOf(a)+", which the accepted payload carries")
			continue
		}
		m.add(p, Unmapped, "", theParameter+m.nameFor(p)+" matches no attribute of the signal, whose payload is all the accept carries")
	}
}

// event reports an event declared as a member: it is written as an accept clause
// where a trigger refers to it, and the triggers report those, in their own
// scope; one no trigger refers to is skipped, since no behavior would accept it.
func (m *migration) event(e *sysmlv1.Element) {
	if m.triggered[e] {
		return
	}
	m.add(e, Skipped, "", unreferencedNote+": no trigger refers to the event, so nothing would accept it")
}
