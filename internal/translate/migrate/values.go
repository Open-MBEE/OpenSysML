package migrate

import (
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// valueExpr writes a UML value specification as a v2 expression. ok is false
// when it has no v2 form; note explains an approximation or the refusal.

// The note fragments the writer repeats.
const (
	notValueOf = " is not a value of "
	whichNote  = ", which "
)

func (m *migration) valueExpr(v, scope *sysmlv1.Element) (expr string, ok bool, note string) {
	return m.valueExprAs(v, scope, wanted{})
}

// valueExprAs writes a value specification yielding what want asks for: an
// opaque body in the translated subset is translated, else copied when it is
// already v2 whose names resolve from scope; a literal is checked to spell a
// value of the wanted scalar, and an instance refused when a scalar is wanted.
func (m *migration) valueExprAs(v, scope *sysmlv1.Element, want wanted) (expr string, ok bool, note string) {
	expr, ok, note = m.directValue(v, scope, want)
	if !ok || want.scalar == "" {
		return expr, ok, note
	}
	if v.Type == "InstanceValue" {
		inst := m.model.Ref(v, "instance")
		kind := "instance"
		if inst.Type == "EnumerationLiteral" {
			kind = "literal"
		}
		for _, c := range m.model.Refs(inst, "classifier") {
			if m.scalarBase(c) == want.scalar {
				return expr, ok, note
			}
		}
		return "", false, "the " + kind + " " + qualifiedName(inst) + notValueOf + want.scalar + whichNote + want.holder
	}
	kind, text := literalKind(v, expr)
	value, ok, lnote := m.literalAs(kind, expr, text, scope, want)
	if !ok {
		return "", false, lnote
	}
	return value, true, joinNotes(note, lnote)
}

// literalAs is literalAs stating a number of a wanted quantity in its unit; an expression
// that is no literal (kind "") is kept, and noted when it holds a number in no unit.
func (m *migration) literalAs(kind, expr, text string, scope *sysmlv1.Element, want wanted) (value string, ok bool, note string) {
	if kind == "" {
		if want.quantity != "" && hasBareNumber(expr) {
			note = "the numbers in " + expr + " are copied without a unit of " + want.quantity
		}
		return expr, true, note
	}
	value, ok, note = literalAs(kind, expr, text, want)
	if !ok || want.quantity == "" {
		return value, ok, note
	}
	if want.unit == "" {
		return "", false, "the number " + value + notValueOf + want.quantity + " without a unit, and the unit of its type is not kept"
	}
	return inUnit(value, m.libraryRef(want.unit, scope)), true, note
}

// numberInExpr finds the number literals of an expression, each with the
// character before it.
var numberInExpr = regexp.MustCompile(`(?:^|[^\w.'])\d[\w.]*`)

// hasBareNumber reports whether expr holds a number literal stated in no unit.
func hasBareNumber(expr string) bool {
	for _, at := range numberInExpr.FindAllStringIndex(expr, -1) {
		if !strings.HasPrefix(strings.TrimSpace(expr[at[1]:]), "[") {
			return true
		}
	}
	return false
}

// literalKind names the literal kind of v — integer, real, boolean or string, as
// scalarLiteral takes them — with its source text; "" for anything else. An opaque
// expression is a literal when expr, what it was written as, is one.
func literalKind(v *sysmlv1.Element, expr string) (kind, text string) {
	switch v.Type {
	case "LiteralInteger", "LiteralUnlimitedNatural":
		return "integer", strings.TrimSpace(v.Attrs["value"])
	case "LiteralReal":
		return "real", strings.TrimSpace(v.Attrs["value"])
	case "LiteralBoolean":
		return "boolean", strings.TrimSpace(v.Attrs["value"])
	case "LiteralString":
		return "string", strings.TrimSpace(v.Attrs["value"])
	case "OpaqueExpression":
		return exprLiteral(expr)
	}
	return "", ""
}

// literalAs writes a literal of kind, written expr with source text, as the
// value want asks for: a scalar it spells is written as that scalar, one it
// does not spell is refused; with no scalar wanted it is kept as written.
func literalAs(kind, expr, text string, want wanted) (value string, ok bool, note string) {
	if want.scalar == "" {
		return expr, true, ""
	}
	value, spelled := scalarLiteral(kind, expr, text, want.scalar)
	switch {
	case !spelled:
		return "", false, "the " + kind + " " + expr + notValueOf + want.scalar + whichNote + want.holder
	case value != expr:
		return value, true, "the " + kind + " " + expr + " is written as the " + want.scalar + " " + want.holder
	}
	return expr, true, ""
}

// directValue writes a value specification as valueExprAs does, before the
// wanted type is checked against a literal or instance it yields.
func (m *migration) directValue(v, scope *sysmlv1.Element, want wanted) (expr string, ok bool, note string) {
	switch v.Type {
	case "LiteralInteger", "LiteralUnlimitedNatural":
		val := v.Attrs["value"]
		if val == "" {
			val = "0"
		}
		if val == "*" {
			return "", false, "an unlimited natural value has no v2 expression outside a multiplicity"
		}
		return val, true, ""
	case "LiteralReal":
		val := v.Attrs["value"]
		if val == "" {
			val = "0.0"
		}
		f, err := strconv.ParseFloat(val, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "", false, "real literal " + strconv.Quote(val) + " is not a finite number"
		}
		if !strings.ContainsAny(val, ".eE") {
			val += ".0"
		}
		return val, true, ""
	case "LiteralBoolean":
		switch v.Attrs["value"] {
		case "true", "1":
			return "true", true, ""
		case "false", "0", "":
			return "false", true, ""
		}
		return "", false, "boolean literal " + strconv.Quote(v.Attrs["value"]) + " is not a boolean"
	case "LiteralString":
		return source.StandardStringText(v.Attrs["value"]), true, ""
	case "LiteralNull":
		return "null", true, ""
	case "InstanceValue":
		return m.instanceValue(v, scope)
	case "OpaqueExpression":
		return m.opaqueValue(v, scope, want)
	case "Expression", "StringExpression":
		return m.expressionTree(v, scope, want)
	case "TimeExpression", "Duration":
		return "", false, "a UML " + v.Type + " has no v2 form: v2 has no value bound to a time or duration observation"
	case "Interval", "TimeInterval", "DurationInterval":
		return "", false, "a UML " + v.Type + " has no v2 form: v2 has no interval value"
	}
	return "", false, "no v2 form for a UML " + v.Type
}

// instanceValue writes an instance value: an enumeration literal by qualified
// name, a value by reference, nothing else.
func (m *migration) instanceValue(v, scope *sysmlv1.Element) (expr string, ok bool, note string) {
	inst := m.model.Ref(v, "instance")
	if inst == nil {
		if len(v.RefIDs("instance")) == 0 {
			return "", false, "the instance value names no instance"
		}
		return "", false, "the instance value refers to nothing in the document"
	}
	if inst.Type == "EnumerationLiteral" && inst.Parent != nil {
		return m.ref(inst.Parent, scope) + "::" + writeName(m.nameFor(inst)), true, ""
	}
	if cat, _ := m.classify(inst); cat == catInstance && m.written(inst) {
		return m.ref(inst, scope), true, ""
	}
	return "", false, "instance value of a " + inst.Type + " has no v2 expression"
}

// opaqueValue writes an opaque expression: translated when its language is a
// known dialect, else copied verbatim once its references are visible.
func (m *migration) opaqueValue(v, scope *sysmlv1.Element, want wanted) (expr string, ok bool, note string) {
	body, lang := opaqueBody(v)
	if body == "" {
		return "", false, "opaque expression has no body"
	}
	if dialectOf(lang) != dialectNone {
		expr, note, refused := m.translatedExpr(body, lang, scope, want)
		if refused == nil {
			m.noted(valueOwner(v, scope), note)
			return expr, true, ""
		}
		if refused.final(lang) {
			return "", false, refused.note()
		}
	}
	refs, ok := exprRefs(body)
	if !ok {
		return "", false, "opaque expression is not v2 expression syntax" + langNote(lang)
	}
	if problem := m.invisible(refs, scope); problem != "" {
		return "", false, "opaque expression " + problem + langNote(lang)
	}
	body = m.renamedReferences(body, refs, scope)
	if m.selfContext(scope) != nil {
		// Inside a def the classifier's features read through its context parameter.
		refs, _ = exprRefs(body)
		body = m.qualifySelf(body, refs, scope)
	}
	return body, true, "opaque expression copied verbatim" + langNote(lang)
}

func langNote(lang string) string {
	if lang == "" {
		return ""
	}
	return " (language " + lang + ")"
}

// defaultInstance returns the instance an instance-value default of p names,
// written as a usage, or nil when its default is anything else.
func (m *migration) defaultInstance(p *sysmlv1.Element) *sysmlv1.Element {
	dv := firstOwned(p, "defaultValue")
	if dv == nil || dv.Type != "InstanceValue" {
		return nil
	}
	inst := m.model.Ref(dv, "instance")
	if inst == nil || inst.IsProxy() {
		return nil
	}
	if cat, _ := m.classify(inst); cat != catInstance {
		return nil
	}
	return inst
}

// defaultInstanceNote says why the instance p's default names cannot be the
// default of the kw usage p is written as: it is of another kind, or no
// instance of p's type; "" when it can, or the default is no instance.
func (m *migration) defaultInstanceNote(p *sysmlv1.Element, kw string) string {
	inst := m.defaultInstance(p)
	if inst == nil {
		return ""
	}
	kind, types, subsets, _ := m.instanceKind(inst)
	if !instanceFits(kind, kw) {
		return "the default value " + describe(inst) + isWrittenAs + kwArticle(kind.usageKeyword()) + ", which cannot be the default of " + article(kw) + kw
	}
	if t := m.model.Ref(p, "type"); t != nil && !m.instanceOf(append(types, subsets...), t) {
		return "the default value " + describe(inst) + " is not an instance of " + qualifiedName(t) + ", the type of " + p.Name
	}
	return ""
}

// valueOwner is the element whose report entry describes value v: the element
// holding it, else the scope it is read in.
func valueOwner(v, scope *sysmlv1.Element) *sysmlv1.Element {
	if v.Parent != nil {
		return v.Parent
	}
	return scope
}

// featureValue writes value v of feature f. A literal of another kind that
// spells a value of f's scalar type, as tools store a typed-in default,
// becomes that value: a string spelling a number, a whole real for an integer.
// A literal that spells no value of that type is refused, not copied.
func (m *migration) featureValue(v, f, scope *sysmlv1.Element) (expr string, ok bool, note string) {
	t := m.model.Ref(f, "type")
	expr, ok, note = m.valueExprAs(v, scope, m.wantedOf(f))
	if !ok {
		return expr, ok, note
	}
	note = joinNotes(note, m.mixedTypesNote(f))
	if v.Type == "InstanceValue" && t != nil {
		inst := m.model.Ref(v, "instance")
		if inst.Type == "InstanceSpecification" {
			// The classifiers the instance is written with, an inferred snapshot classifier included.
			_, types, subsets, _ := m.instanceKind(inst)
			if !m.instanceOf(append(types, subsets...), t) {
				return "", false, "the instance " + qualifiedName(inst) + " is not a " + qualifiedName(t) + whichNote + featureHolds
			}
		}
		if inst.Type == "EnumerationLiteral" && inst.Parent != t && m.written(t) {
			return "", false, "the literal " + qualifiedName(inst) + " is not a " + qualifiedName(t) + whichNote + featureHolds
		}
	}
	if m.scalarBase(t) == "" && strings.HasPrefix(v.Type, "Literal") && v.Type != "LiteralNull" && (m.structuredValueType(t) || m.written(t)) {
		return "", false, "the literal " + expr + notValueOf + qualifiedName(t) + ", which has no scalar base"
	}
	return expr, ok, note
}

// scalarLiteral rewrites a literal of the given kind — integer, real, boolean
// or string, written expr with source text — as the value of scalar type sv it
// spells; spelled is false when it spells none.
func scalarLiteral(kind, expr, text, sv string) (value string, spelled bool) {
	numeric := sv == "Real" || sv == "Rational" || sv == "Number" || sv == "Complex"
	whole := sv == "Integer" || sv == "Natural"
	switch kind {
	case "integer":
		return expr, numeric || sv == "Integer" || (sv == "Natural" && !strings.HasPrefix(expr, "-"))
	case "real":
		if numeric {
			return expr, true
		}
		if !whole {
			return "", false
		}
		// Exact, so a whole real beyond float64's integers keeps its digits.
		r, ok := new(big.Rat).SetString(expr)
		if !ok || !r.IsInt() || (sv == "Natural" && r.Sign() < 0) {
			return "", false
		}
		return r.Num().String(), true
	case "boolean":
		return expr, sv == "Boolean"
	case "string":
		switch {
		case sv == "String":
			return expr, true
		case numeric && decimal(text):
			if _, ok := new(big.Rat).SetString(text); !ok {
				return "", false
			}
			if !strings.ContainsAny(text, ".eE") {
				text += ".0"
			}
			return text, true
		case whole && decimal(text):
			if _, ok := new(big.Int).SetString(text, 10); !ok || (sv == "Natural" && text[0] == '-') {
				return "", false
			}
			return text, true
		case sv == "Boolean" && (text == "true" || text == "false"):
			return text, true
		}
		return "", false
	}
	return expr, true
}

// decimal reports whether text is spelled as a decimal number, with an
// optional sign, fraction and exponent.
func decimal(text string) bool {
	return text != "" && strings.Trim(text, "0123456789.+-eE") == "" && strings.ContainsAny(text, "0123456789")
}

// opaqueBody returns the first body of an opaque expression and its language.
func opaqueBody(v *sysmlv1.Element) (body, lang string) {
	return strings.TrimSpace(v.Attrs["body"]), strings.TrimSpace(v.Attrs["language"])
}

type opaqueBodyPair struct {
	body     string
	language string
}

func opaqueBodyPairs(v *sysmlv1.Element) []opaqueBodyPair {
	bodies := opaqueTexts(v, "body")
	languages := opaqueTexts(v, "language")
	n := max(len(bodies), len(languages))
	pairs := make([]opaqueBodyPair, n)
	for i := range pairs {
		if i < len(bodies) {
			pairs[i].body = bodies[i]
		}
		if i < len(languages) {
			pairs[i].language = languages[i]
		}
	}
	return pairs
}

// opaqueTexts lists the values of a body or language property: each as written,
// a language trimmed; a single empty value, as an attribute states one, is none.
func opaqueTexts(v *sysmlv1.Element, role string) []string {
	texts := v.Values(role)
	if role == "language" {
		for i, t := range texts {
			texts[i] = strings.TrimSpace(t)
		}
	}
	if len(texts) == 1 && texts[0] == "" {
		return nil
	}
	return texts
}

func opaqueBodiesEmpty(v *sysmlv1.Element) bool {
	for _, pair := range opaqueBodyPairs(v) {
		if strings.TrimSpace(pair.body) != "" {
			return false
		}
	}
	return true
}

// reference is one name an expression refers to: the segments of a qualified
// name, then the members feature chains select from it (chain is true). A
// chain on a name the expression's own body declares (local) starts from that
// local's declared type instead, whose segments are the first typed steps.
type reference struct {
	global bool
	local  string
	typed  int
	steps  []step
	// start is the offset of the first step in the expression text,
	// firstLen its byte length as the text spells it.
	start    int
	firstLen int
}

type step struct {
	name  string
	chain bool
	start int
	len   int
}

// text writes the reference's first n steps as the expression spells them.
func (r reference) text(n int) string {
	var b strings.Builder
	steps := r.steps[:n]
	if r.local != "" && n > r.typed {
		b.WriteString(writeName(r.local))
		steps = steps[r.typed:]
	} else if r.global {
		b.WriteString("$")
	}
	for i, s := range steps {
		switch {
		case s.chain:
			b.WriteString(".")
		case i > 0 || r.global:
			b.WriteString("::")
		}
		b.WriteString(writeName(s.name))
	}
	return b.String()
}

// locals maps the names a body declares to the type each is declared with;
// nil for none.
type locals map[string]*ast.QualifiedName

func (l locals) has(n string) bool {
	_, ok := l[n]
	return ok
}

// exprRefs parses text as one v2 expression and returns every model name it
// refers to with its path; ok is false if it is not one, or has unread members.
func exprRefs(text string) (refs []reference, ok bool) {
	value, ok := parseExpr(text)
	if !ok {
		return nil, false
	}
	var c refCollector
	c.expr(value, nil)
	if c.unread {
		return nil, false
	}
	for i := range c.refs {
		c.refs[i].start -= len(exprProbePrefix)
		for j := range c.refs[i].steps {
			c.refs[i].steps[j].start -= len(exprProbePrefix)
		}
	}
	return c.refs, true
}

// parseExpr parses text as one v2 expression, leaving no diagnostic.
func parseExpr(text string) (ast.Node, bool) {
	src := source.New("probe.sysml", []byte(exprProbePrefix+text+";"))
	p := parser.New(src)
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 || len(root.Members) != 1 {
		return nil, false
	}
	mem, ok := root.Members[0].(*ast.Membership)
	if !ok {
		return nil, false
	}
	u, ok := mem.Member.(*ast.Usage)
	if !ok || u.Value == nil || u.HasBody || len(u.Members) != 0 {
		return nil, false
	}
	return u.Value, true
}

// exprLiteral reports the kind of literal text is (integer, real, string or boolean,
// as featureValue names them) with its value text, or "" when it is not one.
func exprLiteral(text string) (kind, value string) {
	switch v, _ := parseExpr(text); lit := v.(type) {
	case *ast.LiteralInteger:
		return "integer", lit.Value
	case *ast.LiteralReal:
		return "real", lit.Value
	case *ast.LiteralString:
		return "string", strings.Trim(lit.Value, `"`)
	case *ast.LiteralBool:
		return "boolean", strconv.FormatBool(lit.Value)
	case *ast.OperatorExpr:
		// A negated number is one literal, as a LiteralReal of value -3.0 is.
		if lit.Operator == ast.OpNeg && len(lit.Operands) == 1 {
			switch n := lit.Operands[0].(type) {
			case *ast.LiteralInteger:
				return "integer", "-" + n.Value
			case *ast.LiteralReal:
				return "real", "-" + n.Value
			}
		}
	}
	return "", ""
}

// exprProbePrefix precedes an expression parsed on its own as an attribute's value.
const exprProbePrefix = "attribute probe = "

// featureHolds is what wants a feature's value, in the notes a refused or rewritten literal carries.
const featureHolds = "the feature holds"

// refCollector gathers the names an expression refers to beyond its local
// ones; unread is set when a member of a kind the walk does not read is met.
type refCollector struct {
	refs   []reference
	unread bool
}

func (c *refCollector) name(q *ast.QualifiedName, local locals) {
	if r, ok := qualifiedRef(q); ok && !local.has(r.first()) {
		c.refs = append(c.refs, r)
	}
}

// chain records a feature chain; one on a body-local name is rerooted at the
// local's declared type, or left with no type steps when it declares none.
func (c *refCollector) chain(r reference, local locals) {
	if !local.has(r.first()) {
		c.refs = append(c.refs, r)
		return
	}
	chain := r.steps[1:]
	for _, s := range chain {
		if !s.chain {
			return // a qualified name under a local, which v2 cannot spell
		}
	}
	rooted := reference{local: r.steps[0].name}
	if t, ok := qualifiedRef(local[r.first()]); ok && !local.has(t.first()) {
		rooted.global, rooted.typed, rooted.steps = t.global, len(t.steps), t.steps
	}
	rooted.steps = append(rooted.steps, chain...)
	c.refs = append(c.refs, rooted)
}

// expr walks one expression; a feature chain on a name extends it, on anything
// else only the operand counts.
func (c *refCollector) expr(n ast.Node, local locals) {
	switch e := n.(type) {
	case *ast.QualifiedName:
		c.name(e, local)
	case *ast.FeatureReference:
		c.name(e.Name, local)
	case *ast.FeatureChainExpr:
		if r, ok := chainRef(e); ok {
			c.chain(r, local)
		} else {
			c.expr(e.Operand, local)
		}
	case *ast.OperatorExpr:
		for _, o := range e.Operands {
			c.expr(o, local)
		}
		c.name(e.TypeRef, local)
	case *ast.IndexExpr:
		c.expr(e.Operand, local)
		c.expr(e.Index, local)
	case *ast.InvocationExpr:
		c.expr(e.Operand, local)
		c.name(e.Type, local)
		for _, a := range e.Args {
			c.expr(a, local)
		}
		for _, a := range e.NamedArgs {
			c.expr(a.Value, local)
		}
	case *ast.CollectExpr:
		c.expr(e.Operand, local)
		c.expr(e.Body, local)
	case *ast.SelectExpr:
		c.expr(e.Operand, local)
		c.expr(e.Body, local)
	case *ast.ConstructorExpr:
		c.name(e.Type, local)
		for _, a := range e.Args {
			c.expr(a, local)
		}
		for _, a := range e.NamedArgs {
			c.expr(a.Value, local)
		}
	case *ast.BodyExpr:
		c.body(e, local)
	case *ast.SequenceExpr:
		for _, el := range e.Elements {
			c.expr(el, local)
		}
	case *ast.MetadataAccessExpr:
		c.name(e.Ref, local)
	case *ast.CastExpr:
		c.name(e.TargetType, local)
		c.multiplicity(e.Multiplicity, local)
	}
}

// body walks a body expression; its parameters and members are in scope
// throughout the body.
func (c *refCollector) body(e *ast.BodyExpr, outer locals) {
	local := scope(outer, e.Members)
	for _, p := range e.Params {
		local[p.Name] = p.Type
	}
	for _, p := range e.Params {
		c.name(p.Type, local)
		c.multiplicity(p.Multiplicity, local)
		c.relationships(p.Relationships, local)
		c.expr(p.Value, local)
		c.members(p.Members, local)
	}
	c.declarations(e.Members, local)
	c.expr(e.Result, local)
}

// members walks the declarations of a usage's or parameter's body, which are
// in scope throughout that body.
func (c *refCollector) members(members []ast.Node, outer locals) {
	if len(members) == 0 {
		return
	}
	c.declarations(members, scope(outer, members))
}

// declarations walks each member's references with its body's scope in force.
func (c *refCollector) declarations(members []ast.Node, local locals) {
	for _, m := range members {
		if mem, ok := m.(*ast.Membership); ok {
			m = mem.Member
		}
		switch e := m.(type) {
		case *ast.Usage:
			c.usage(e, local)
		case *ast.Definition:
			c.relationships(e.Relationships, local)
			c.multiplicity(e.Multiplicity, local)
			c.members(e.Members, local)
		case *ast.ConstraintMember:
			c.expr(e.Expression, local)
			c.members(e.Body, local)
		case *ast.Comment, *ast.Documentation, *ast.TextualRepresentation:
		default:
			c.unread = true
		}
	}
}

func endScope(local locals, ends []*ast.ConnectorEnd) locals {
	var scoped locals
	for _, end := range ends {
		if end == nil {
			continue
		}
		id, declares := end.DeclaredName()
		if !declares {
			continue
		}
		if scoped == nil {
			scoped = scope(local, nil)
		}
		scoped[id.Name] = nil
	}
	if scoped == nil {
		return local
	}
	return scoped
}

func (c *refCollector) usage(e *ast.Usage, local locals) {
	c.relationships(e.Relationships, local)
	c.multiplicity(e.Multiplicity, local)
	c.expr(e.Value, local)
	if e.CrossFeature != nil {
		c.unread = true
	}
	for _, end := range e.ConnectorEnds {
		if end == nil {
			continue
		}
		redefines, others := ast.SplitRedefinitions(end.Relationships)
		if len(redefines) != 0 {
			c.unread = true
		}
		c.relationships(others, local)
		c.multiplicity(end.Multiplicity, local)
		if _, declares := end.DeclaredName(); !declares {
			c.expr(end.Target, local)
		}
		c.expr(end.Reference, local)
	}
	if e.FlowEnds != nil {
		c.expr(e.FlowEnds.From, local)
		c.expr(e.FlowEnds.To, local)
		if e.FlowEnds.PayloadDecl != nil {
			c.unread = true
		} else {
			c.expr(e.FlowEnds.Payload, local)
		}
		c.multiplicity(e.FlowEnds.PayloadMultiplicity, local)
	}
	c.members(e.Members, endScope(local, e.ConnectorEnds))
}

func (c *refCollector) relationships(rels []*ast.Relationship, local locals) {
	for _, rel := range rels {
		c.expr(rel.Target, local)
		c.multiplicity(rel.Multiplicity, local)
	}
}

func (c *refCollector) multiplicity(m *ast.Multiplicity, local locals) {
	if m == nil {
		return
	}
	c.expr(m.Lower, local)
	c.expr(m.Upper, local)
}

// scope returns outer extended by the names members declare, each with the
// one type a usage is declared with.
func scope(outer locals, members []ast.Node) locals {
	local := make(locals, len(outer)+len(members))
	for n, t := range outer {
		local[n] = t
	}
	for _, m := range members {
		if mem, ok := m.(*ast.Membership); ok {
			m = mem.Member
		}
		var id ast.Identification
		var t *ast.QualifiedName
		switch e := m.(type) {
		case *ast.Usage:
			id, t = e.Ident, soleType(e.Relationships)
		case *ast.Definition:
			id = e.Ident
		case *ast.ConstraintMember:
			id.Name = e.Name
		}
		if id.Name != "" {
			local[id.Name] = t
		}
		if id.ShortName != "" {
			local[id.ShortName] = t
		}
	}
	return local
}

// soleType returns the one type a usage's relationships name, or nil when it
// names none, several, or one by an expression.
func soleType(rels []*ast.Relationship) *ast.QualifiedName {
	var t *ast.QualifiedName
	for _, rel := range rels {
		if rel.Kind != ast.RelTyping {
			continue
		}
		q, ok := rel.Target.(*ast.QualifiedName)
		if !ok || t != nil {
			return nil
		}
		t = q
	}
	return t
}

// first is the name a reference starts from; "" for a global one.
func (r reference) first() string {
	if r.global || len(r.steps) == 0 {
		return ""
	}
	return r.steps[0].name
}

// qualifiedRef returns the reference a qualified name spells.
func qualifiedRef(q *ast.QualifiedName) (reference, bool) {
	if q == nil || len(q.Parts) == 0 {
		return reference{}, false
	}
	r := reference{global: q.Global, start: q.Parts[0].Span.Offset, firstLen: q.Parts[0].Span.Len}
	for _, p := range q.Parts {
		r.steps = append(r.steps, step{name: p.Text, start: p.Span.Offset, len: p.Span.Len})
	}
	return r, true
}

// chainRef returns the reference a feature chain spells when its operand is a
// name or another such chain, extended by the chain's member.
func chainRef(e *ast.FeatureChainExpr) (reference, bool) {
	var r reference
	var ok bool
	switch o := e.Operand.(type) {
	case *ast.FeatureReference:
		r, ok = qualifiedRef(o.Name)
	case *ast.QualifiedName:
		r, ok = qualifiedRef(o)
	case *ast.FeatureChainExpr:
		r, ok = chainRef(o)
	}
	if !ok || e.Member == nil || len(e.Member.Parts) == 0 {
		return reference{}, false
	}
	for i, p := range e.Member.Parts {
		r.steps = append(r.steps, step{name: p.Text, chain: i == 0, start: p.Span.Offset, len: p.Span.Len})
	}
	return r, true
}

// seeingScope is the scope a note names what scope sees from: a rule declares
// no names, so it sees what its owner sees.
func seeingScope(scope *sysmlv1.Element) *sysmlv1.Element {
	if ruleDef(scope) {
		return scope.Parent
	}
	return scope
}

// invisible says why the references cannot all be seen from scope: the first that
// resolves to nothing, or reaches through an untyped local. "" if all resolve.
func (m *migration) invisible(refs []reference, scope *sysmlv1.Element) string {
	if len(refs) == 0 {
		return ""
	}
	visible, _ := m.visibleFrom(scope)
	for _, r := range refs {
		e, _, missing := m.resolve(r, visible, nil)
		if missing != "" {
			if r.local != "" && r.typed == 0 {
				return "reaches " + missing + " through " + writeName(r.local) + ", whose type it does not declare"
			}
			return "names " + missing + ", which nothing visible from " + qualifiedName(seeingScope(scope)) + " is called"
		}
		if kw := m.notAValue(e); kw != "" {
			return "names " + r.text(len(r.steps)) + ", which is " + kw + " " + qualifiedName(e) + ", not a value an expression can read"
		}
	}
	return ""
}

// viaRenamedRoot returns the root avoidLibraryRoots renamed whose source name
// r's first step spells, when nothing nearer answers to it and the rest of r
// resolves through that root. missing spells the prefix through the step that
// fails when a source child of the failing element claims the name but is
// itself unwritten — the path is then the user's, not the library's.
func (m *migration) viaRenamedRoot(r reference, visible, hidden map[string]*sysmlv1.Element) (root *sysmlv1.Element, missing string) {
	if len(r.steps) == 0 || r.steps[0].chain {
		return nil, ""
	}
	name := r.steps[0].name
	if !r.global && visible[name] != nil {
		return nil, ""
	}
	if r.global && m.rootMember(name) != nil {
		return nil, ""
	}
	ce := m.clashBySource[name]
	if ce == nil || !m.written(ce) {
		return nil, ""
	}
	e := ce
	for i, s := range r.steps[1:] {
		kind := chainKind(s.chain)
		if r.local != "" && i+1 == r.typed {
			kind = memberFeature
		}
		next, private := m.memberNamed(e, s.name, kind)
		if next == nil && private != nil && hidden != nil {
			next = private
		}
		if next == nil {
			for _, c := range e.Children {
				if c.Name == s.name {
					return nil, r.text(i + 2)
				}
			}
			return nil, ""
		}
		e = next
	}
	return ce, ""
}

// renamedReferences spells renamed roots and interaction members from their source references.
func (m *migration) renamedReferences(text string, refs []reference, scope *sysmlv1.Element) string {
	visible, _ := m.visibleFrom(scope)
	type replacement struct {
		start, end int
		name       string
	}
	byStart := map[int]replacement{}
	for _, r := range refs {
		if r.local != "" && r.typed == 0 {
			continue
		}
		if root, _ := m.viaRenamedRoot(r, visible, nil); root != nil && r.firstLen != 0 {
			byStart[r.start] = replacement{r.start, r.start + r.firstLen, writeName(m.nameOf(root))}
		}
		for i, part := range r.steps {
			prefix := r
			prefix.steps = r.steps[:i+1]
			e, _, missing := m.resolve(prefix, visible, nil)
			if missing != "" || e == nil || e.Parent == nil || e.Parent.Type != "Interaction" || part.len == 0 {
				continue
			}
			if name := m.nameOf(e); name != part.name {
				byStart[part.start] = replacement{part.start, part.start + part.len, writeName(name)}
			}
		}
	}
	var replacements []replacement
	for _, rp := range byStart {
		replacements = append(replacements, rp)
	}
	sort.Slice(replacements, func(i, j int) bool { return replacements[i].start > replacements[j].start })
	for _, rp := range replacements {
		text = text[:rp.start] + rp.name + text[rp.end:]
	}
	return text
}

// notAValue names the kind of declaration e becomes when an expression cannot
// read it: an operation or behavior written as an action or state def.
func (m *migration) notAValue(e *sysmlv1.Element) string {
	if e == nil || (e.Type != "Operation" && !isBehavior(e)) {
		return ""
	}
	switch cat, _ := m.classify(e); cat {
	case catActionDef:
		return "the action def"
	case catStateDef:
		return "the state def"
	}
	return ""
}

// resolve follows a reference from the names visible in its scope through the
// members each step selects; hidden collects the private features it passes
// through, and missing spells the reference up to the step that resolves to
// nothing (when hidden is nil, a private feature is such a step). A name no
// written element answers is looked up in the standard library; e is nil then.
func (m *migration) resolve(r reference, visible, hidden map[string]*sysmlv1.Element) (e *sysmlv1.Element, reached []*sysmlv1.Element, missing string) {
	if r.local != "" && r.typed == 0 {
		return nil, nil, r.text(len(r.steps))
	}
	var lib string
	start := 0
	if ce, miss := m.viaRenamedRoot(r, visible, hidden); ce != nil {
		e = ce
		start = 1
	} else if miss != "" {
		return nil, nil, miss
	}
	for i := start; i < len(r.steps); i++ {
		s := r.steps[i]
		var next *sysmlv1.Element
		var private *sysmlv1.Element
		switch {
		case lib != "":
			if lib = m.libraryMember(lib, s.name, s.chain); lib == "" {
				return nil, nil, r.text(i + 1)
			}
			continue
		case i == 0 && r.global:
			next = m.rootMember(s.name)
		case i == 0:
			next, private = visible[s.name], hidden[s.name]
		case r.local != "" && i == r.typed:
			next, private = m.memberNamed(e, s.name, memberFeature)
		default:
			next, private = m.memberNamed(e, s.name, chainKind(s.chain))
		}
		if next == nil && private != nil && hidden != nil {
			next = private
			reached = append(reached, private)
		}
		if next == nil && i == 0 && !s.chain && m.libraryPackage(s.name) {
			lib = s.name
			continue
		}
		if next == nil {
			return nil, nil, r.text(i + 1)
		}
		e = next
	}
	return e, reached, ""
}

// libraryPackage reports whether n names a top-level package of the standard
// library, which a v2 model reaches without importing it.
func (m *migration) libraryPackage(n string) bool {
	for _, sym := range m.libraryIndex().LookupQualified(n) {
		if _, ok := sym.Decl.(*ast.Package); ok {
			return true
		}
	}
	return false
}

// libraryMember returns the qualified name of the library member of fqn named n,
// or ""; a feature chain also selects members inherited from fqn's supertypes.
func (m *migration) libraryMember(fqn, n string, chain bool) string {
	idx := m.libraryIndex()
	if !chain {
		if len(idx.LookupDirectChildrenNamed(fqn, n)) != 0 {
			return fqn + "::" + n
		}
		return ""
	}
	seen := map[string]bool{}
	queue := []string{fqn}
	for len(queue) != 0 {
		t := queue[0]
		queue = queue[1:]
		if seen[t] {
			continue
		}
		seen[t] = true
		if len(idx.LookupDirectChildrenNamed(t, n)) != 0 {
			return t + "::" + n
		}
		queue = append(queue, librarySupers(idx, t)...)
	}
	return ""
}

// librarySupers returns the qualified names of the direct supertypes the
// library records for fqn.
func librarySupers(idx *symbols.Index, fqn string) []string {
	var out []string
	for _, sym := range idx.LookupLibrary(fqn) {
		if sym.Facts != nil {
			for _, super := range sym.Facts.Supers {
				out = append(out, super.FQN)
			}
		}
	}
	return out
}

// memberKind says which members of an element a step of a reference selects.
type memberKind int

const (
	memberAny     memberKind = iota // a qualified name: any member of a namespace or a feature's type
	memberChained                   // a feature chain: a feature of a feature's type
	memberFeature                   // a feature chain on a typed local: a feature of the type itself
)

func chainKind(chain bool) memberKind {
	if chain {
		return memberChained
	}
	return memberAny
}

// rootMember returns the written root element named n: a member of the global
// namespace, which the document's root Models and Packages fill.
func (m *migration) rootMember(n string) *sysmlv1.Element {
	for _, root := range m.model.Roots {
		if m.nameOf(root) == n && m.written(root) {
			return root
		}
	}
	return nil
}

// memberNamed returns the written member of e named n that a step of the given
// kind selects, reached from outside e. private is the private feature the
// name would otherwise reach.
func (m *migration) memberNamed(e *sysmlv1.Element, n string, kind memberKind) (member, private *sysmlv1.Element) {
	visible, hidden := m.membersOf(e, kind)
	return visible[n], hidden[n]
}

// membersOf maps the names of the written members of e, seen from outside it:
// a namespace's own and inherited members, a feature's (a parameter's too) or
// instance's the members of its type or classifiers, restricted as kind says. Private
// features are hidden, as v2 neither inherits nor reaches them.
func (m *migration) membersOf(e *sysmlv1.Element, kind memberKind) (visible, hidden map[string]*sysmlv1.Element) {
	visible = map[string]*sysmlv1.Element{}
	hidden = map[string]*sysmlv1.Element{}
	seen := map[*sysmlv1.Element]bool{}
	features := kind != memberAny
	var walk func(t *sysmlv1.Element)
	walk = func(t *sysmlv1.Element) {
		if t == nil || t.IsProxy() || seen[t] {
			return
		}
		seen[t] = true
		m.ownMembers(t, features, visible, hidden)
		for _, g := range t.Owned("generalization") {
			walk(m.model.Ref(g, "general"))
		}
		for _, c := range m.model.Refs(t, "classifier") {
			walk(c)
		}
	}
	switch {
	case e.Type == "Property" || e.Type == "Port" || e.Type == "Parameter":
		if kind != memberFeature {
			walk(m.model.Ref(e, "type"))
		}
	case kind == memberChained:
		// Only a feature has a feature chain.
	default:
		walk(e)
	}
	return visible, hidden
}

// ownMembers files t's own named members under visible or hidden, the first of a name winning, then an
// interaction's members by their written name, the last winning.
func (m *migration) ownMembers(t *sysmlv1.Element, features bool, visible, hidden map[string]*sysmlv1.Element) {
	for _, c := range t.Children {
		n := m.nameOf(c)
		if n == "" || (!m.sequenceFeature(c) && !m.written(c)) || (features && c.Type != "Property" && c.Type != "Port") {
			continue
		}
		if m.hiddenFromHeirs(c) {
			if hidden[n] == nil {
				hidden[n] = c
			}
			continue
		}
		if visible[n] == nil {
			visible[n] = c
		}
	}
	for _, c := range t.Children {
		if t.Type == "Interaction" && c.Name != "" && (m.sequenceFeature(c) || m.written(c)) && (!features || c.Type == "Property" || c.Type == "Port") {
			if m.hiddenFromHeirs(c) {
				hidden[c.Name] = c
			} else {
				visible[c.Name] = c
			}
		}
	}
}

// visibleFrom maps each name an expression in scope can resolve to the written
// element it means: a member of scope or an enclosing namespace, a feature
// scope inherits — as a classifier from its generals, as an instance from its
// classifiers — or a member of a package one of them imports (every packaged
// element is written public). Private inherited features are not visible
// unless exposed; the hidden map holds those an expression would otherwise resolve to.
func (m *migration) visibleFrom(scope *sysmlv1.Element) (visible, hidden map[string]*sysmlv1.Element) {
	v := &visibility{
		m:       m,
		visible: map[string]*sysmlv1.Element{},
		hidden:  map[string]*sysmlv1.Element{},
		seen:    map[*sysmlv1.Element]bool{},
	}
	for cur := scope; cur != nil; cur = cur.Parent {
		v.members(cur, false)
		for _, p := range m.importedPackages(cur) {
			v.imported(p)
		}
	}
	return v.visible, v.hidden
}

// visibility collects the elements the names in a scope resolve to; the first
// element found under a name, nearest scope first, keeps it.
type visibility struct {
	m               *migration
	visible, hidden map[string]*sysmlv1.Element
	seen            map[*sysmlv1.Element]bool
}

// members adds e's written members, then those it inherits from its generals
// and, as an instance, from its classifiers.
func (v *visibility) members(e *sysmlv1.Element, inherited bool) {
	if e == nil || v.seen[e] {
		return
	}
	v.seen[e] = true
	for _, c := range e.Children {
		v.member(c, inherited)
	}
	for _, g := range e.Owned("generalization") {
		v.members(v.m.model.Ref(g, "general"), true)
	}
	for _, c := range v.m.model.Refs(e, "classifier") {
		v.members(c, true)
	}
}

func (v *visibility) member(c *sysmlv1.Element, inherited bool) {
	n := v.m.nameOf(c)
	if c.Parent != nil && c.Parent.Type == "Interaction" && c.Name != "" {
		n = c.Name
	}
	if n == "" || (!v.m.sequenceFeature(c) && !v.m.written(c)) {
		return
	}
	if inherited && v.m.hiddenFromHeirs(c) {
		if v.hidden[n] == nil {
			v.hidden[n] = c
		}
		return
	}
	if v.visible[n] == nil {
		v.visible[n] = c
	}
}

// imported adds the written members of an imported package under the names
// nothing nearer has taken.
func (v *visibility) imported(p *sysmlv1.Element) {
	for _, c := range p.Children {
		n := v.m.nameOf(c)
		if n != "" && v.m.written(c) && v.visible[n] == nil {
			v.visible[n] = c
		}
	}
}

// importedPackages returns the packages whose members ns imports and the
// migration writes as `public import P::*`: those in the document outside a library.
func (m *migration) importedPackages(ns *sysmlv1.Element) []*sysmlv1.Element {
	var out []*sysmlv1.Element
	for _, imp := range ns.Owned("packageImport") {
		if imp.Type != "PackageImport" {
			continue
		}
		if p := m.model.Ref(imp, "importedPackage"); p != nil && !p.IsProxy() && !m.isLibrary(p) {
			out = append(out, p)
		}
	}
	return out
}

// hiddenFromHeirs reports whether feature f is written private, which v2 does
// not inherit: a private or package property that nothing exposes and that is
// not a constraint parameter.
func (m *migration) hiddenFromHeirs(f *sysmlv1.Element) bool {
	if f.Type != "Property" && f.Type != "Port" {
		return false
	}
	if vis := f.Attrs["visibility"]; vis != "private" && vis != "package" {
		return false
	}
	if m.exposed[f] != "" {
		return false
	}
	kw, _, _ := m.featureKeyword(f, m.classifyParent(f))
	return !(m.classifyParent(f) == catConstraintDef && kw == "attribute")
}

// exposeNamed marks the private features an opaque expression in scope
// reaches, inherited or through a chain, so its v2 copy can resolve them.
func (m *migration) exposeNamed(v, scope *sysmlv1.Element) {
	body, _ := opaqueBody(v)
	refs, ok := exprRefs(body)
	if body == "" || !ok {
		return
	}
	visible, hidden := m.visibleFrom(scope)
	var reached []*sysmlv1.Element
	for _, r := range refs {
		_, through, missing := m.resolve(r, visible, hidden)
		if missing != "" {
			return
		}
		reached = append(reached, through...)
	}
	for _, f := range reached {
		m.expose(f, "an expression in "+qualifiedName(scope)+" names it")
	}
}

var blankLines = regexp.MustCompile(`\n{3,}`)

// commentText prepares a v1 comment body for a v2 comment with no model to
// resolve its cross-references in: some tools store documentation as HTML,
// whose tags are dropped and entities decoded, and a cross-reference prints
// the text the tool cached for it. See migration.proseText for the resolved form.
func commentText(body string) string {
	return proseText(parseProse(body), cachedText)
}

// commentLines writes a v2 comment body over one or more lines, closing any
// comment terminator the text itself contains.
func commentLines(text string) []string {
	text = strings.ReplaceAll(text, "*/", "* /")
	lines := strings.Split(text, "\n")
	if len(lines) == 1 {
		return []string{"/* " + lines[0] + " */"}
	}
	out := make([]string, 0, len(lines)+1)
	for i, l := range lines {
		l = strings.TrimRight(l, " \t")
		switch {
		case i == 0:
			out = append(out, "/* "+l)
		default:
			out = append(out, " * "+l)
		}
	}
	out = append(out, " */")
	return out
}

func opaqueRepresentationCommentLines(text string) []string {
	text = strings.ReplaceAll(text, "*/", "* /")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	comment, _ := source.CommentText(text, "")
	return strings.Split(comment, "\n")
}
