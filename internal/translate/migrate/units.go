package migrate

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// unitLibraries are the standard-library packages a v1 unit is looked up in, in order.
var unitLibraries = []string{"SI", "USCustomaryUnits"}

// quantityKindLibrary is the package whose quantity features a v1 quantity kind names.
const quantityKindLibrary = "ISQ"

const writtenAsReal = "is written as ScalarValues::Real"

// librarySem is the semantic model over the library this migration reads.
func (m *migration) librarySem() libraryAnswers {
	if m.library == nil {
		return &library
	}
	if m.librarySemantics == nil {
		m.librarySemantics = newLibrarySemantics(m.library)
	}
	return libraryModel{m.librarySemantics}
}

// libraryRef names the library element fqn from scope, from the global
// namespace when a member on the way shadows its root package.
func (m *migration) libraryRef(fqn string, scope *sysmlv1.Element) string {
	if m.shadowsLibrary(pathRoot(fqn), scope) {
		return "$::" + fqn
	}
	return fqn
}

// standardUnit is the library unit a v1 «Unit» stands for.
type standardUnit struct {
	// ref spells the unit by its symbol, qualified by its package: SI::kg.
	ref string
	// values are the quantity value definitions measured in the unit.
	values []*symbols.Symbol
}

// libraryUnit resolves v1 unit u to the library unit its symbol or name
// spells; why names the refusal when it spells none or two different ones.
func (m *migration) libraryUnit(u *sysmlv1.Element) (unit *standardUnit, why string) {
	if cached, ok := m.units[u]; ok {
		return cached.unit, cached.why
	}
	unit, why = m.resolveUnit(u)
	if m.units == nil {
		m.units = map[*sysmlv1.Element]resolvedUnit{}
	}
	m.units[u] = resolvedUnit{unit, why}
	return unit, why
}

type resolvedUnit struct {
	unit *standardUnit
	why  string
}

func (m *migration) resolveUnit(u *sysmlv1.Element) (*standardUnit, string) {
	symbol := ""
	if s := stereo(u, "Unit"); s != nil {
		symbol = s.Tag("symbol")
	}
	libs := strings.Join(unitLibraries, " or ")
	var found *symbols.Symbol
	foundAs := ""
	switch {
	case symbol != "":
		found, foundAs = m.unitNamed(symbol), "symbol "+symbol
	case u.Name != "":
		found, foundAs = m.unitNamed(u.Name), "name "+u.Name
		if found == nil {
			found = m.unitSpelled(u.Name)
		}
	default:
		return nil, "the unit " + describe(u) + " has neither a symbol nor a name to find a library unit by"
	}
	if found == nil {
		return nil, "the unit " + describe(u) + " is not migrated as a library unit: its " + foundAs +
			" names no one unit of the " + libs + " library"
	}
	// The name must be that same unit's, in full: a qualifier tells units of one name apart.
	if symbol != "" && u.Name != "" && u.Name != symbol && unitNameKey(u.Name) != unitNameKey(found.Name) {
		why := "the unit " + describe(u) + " is " + symbols.FQNOf(found) + " by its " + foundAs + ", but "
		if other := m.unitNamed(u.Name); other != nil && other != found {
			return nil, why + symbols.FQNOf(other) + " by its name, so which unit it is cannot be told"
		}
		return nil, why + "its name is not that unit's name " + writeName(found.Name) + ", so which unit it is cannot be told"
	}
	if own := m.definingSlots(u); len(own) != 0 {
		return nil, "the unit " + describe(u) + " states " + strings.Join(own, ", ") + " of its own, which " +
			symbols.FQNOf(found) + " is not known to share"
	}
	unit := &standardUnit{ref: unitSpelling(found), values: m.valuesMeasuredIn(found)}
	if len(unit.values) == 0 {
		return nil, "the library declares no quantity value measured in " + unit.ref
	}
	return unit, ""
}

// usSpelling maps the US spelling of a unit's name onto the library's: meter, liter.
var usSpelling = strings.NewReplacer("meter", "metre", "liter", "litre")

// unitNameKey is a unit's name as two spellings of it agree: in any case, US or not.
func unitNameKey(name string) string {
	return usSpelling.Replace(strings.ToLower(name))
}

// unitNamed is the one measurement unit the unit libraries declare under
// name n, by its name or its symbol; nil when none or more than one does.
func (m *migration) unitNamed(n string) *symbols.Symbol {
	if strings.Contains(n, "::") {
		return nil
	}
	lib := m.librarySem()
	var found *symbols.Symbol
	for _, pkg := range unitLibraries {
		for _, sym := range m.libraryIndex().LookupDirectChildrenNamed(pkg, n) {
			if !lib.IsMeasurementUnit(sym) || sym == found {
				continue
			}
			if found != nil {
				return nil
			}
			found = sym
		}
	}
	return found
}

// unitSpelled is the one measurement unit whose name is n in another case or in
// its US spelling; nil when none or more than one is.
func (m *migration) unitSpelled(n string) *symbols.Symbol {
	lib := m.librarySem()
	key := unitNameKey(n)
	var found *symbols.Symbol
	for _, pkg := range unitLibraries {
		for _, sym := range m.libraryIndex().LookupDirectChildren(pkg) {
			if sym == found || unitNameKey(sym.Name) != key || !lib.IsMeasurementUnit(sym) {
				continue
			}
			if found != nil {
				return nil
			}
			found = sym
		}
	}
	return found
}

// unitSpelling spells library unit sym as a v2 model refers to it: by its
// short name, the unit's symbol, when it has one.
func unitSpelling(sym *symbols.Symbol) string {
	name := sym.Name
	if sym.ShortName != "" {
		name = sym.ShortName
	}
	fqn := symbols.FQNOf(sym)
	return strings.TrimSuffix(fqn, sym.Name) + writeName(name)
}

// valuesMeasuredIn lists the quantity value definitions whose measurement
// reference is a unit definition typing unit: MassValue for a MassUnit.
func (m *migration) valuesMeasuredIn(unit *symbols.Symbol) []*symbols.Symbol {
	lib := m.librarySem()
	idx := m.libraryIndex()
	var values []*symbols.Symbol
	for _, def := range lib.FeatureTypes(unit) {
		stem, isUnit := strings.CutSuffix(symbols.FQNOf(def), "Unit")
		if !isUnit {
			continue
		}
		for _, value := range idx.LookupQualified(stem + "Value") {
			for _, ref := range idx.LookupDirectChildrenNamed(symbols.FQNOf(value), "mRef") {
				if slices.Contains(lib.FeatureTypes(ref), def) && !slices.Contains(values, value) {
					values = append(values, value)
				}
			}
		}
	}
	return values
}

// libraryQuantityKind is the ISQ quantity feature v1 quantity kind k names,
// with the quantity value definitions typing it; nil when it names none.
func (m *migration) libraryQuantityKind(k *sysmlv1.Element) (*symbols.Symbol, []*symbols.Symbol) {
	if k == nil {
		return nil, nil
	}
	return m.quantityKindNamed(k.Name)
}

// quantityKindNamed is libraryQuantityKind for a quantity kind known by its name alone.
func (m *migration) quantityKindNamed(kindName string) (*symbols.Symbol, []*symbols.Symbol) {
	if kindName == "" || strings.Contains(kindName, "::") {
		return nil, nil
	}
	lib := m.librarySem()
	scalar := m.libraryIndex().LookupQualified("Quantities::ScalarQuantityValue")
	for _, name := range []string{kindName, camelCase(kindName)} {
		for _, sym := range m.libraryIndex().LookupQualified(quantityKindLibrary + "::" + name) {
			if !sym.IsFeature() || len(scalar) != 1 {
				continue
			}
			var values []*symbols.Symbol
			for _, t := range lib.FeatureTypes(sym) {
				if lib.Conforms(t, scalar[0]) {
					values = append(values, t)
				}
			}
			if len(values) != 0 {
				return sym, values
			}
		}
	}
	return nil, nil
}

// camelCase joins the words of a spaced name as the ISQ library names its
// quantities: "thermodynamic temperature" is thermodynamicTemperature.
func camelCase(name string) string {
	words := strings.Fields(name)
	for i, w := range words[min(1, len(words)):] {
		r, size := utf8.DecodeRuneInString(w)
		words[i+1] = string(unicode.ToUpper(r)) + w[size:]
	}
	return strings.Join(words, "")
}

// quantityValueName names quantity value definition value through the ISQ
// package, which re-exports every part of the system of quantities.
func (m *migration) quantityValueName(value *symbols.Symbol) string {
	short := quantityKindLibrary + "::" + value.Name
	if slices.Contains(m.libraryIndex().LookupQualified(short), value) {
		return short
	}
	return symbols.FQNOf(value)
}

// standardCounterpart is the library element a «Unit» or «QuantityKind»
// instance stands for, which is then not declared again; "" when it has none.
func (m *migration) standardCounterpart(e *sysmlv1.Element) string {
	if has(e, "Unit") {
		if unit, _ := m.libraryUnit(e); unit != nil {
			return unit.ref
		}
		return ""
	}
	if kind, _ := m.libraryQuantityKind(e); kind != nil && has(e, "QuantityKind") {
		return symbols.FQNOf(kind)
	}
	return ""
}

// measure is how the values of a value type are written as quantities.
type measure struct {
	// value is the quantity value definition the type's values are, nil when
	// they are plain numbers.
	value *symbols.Symbol
	// unit is the unit a literal of the type is stated in, "" when unknown.
	unit string
	// own marks a type that specializes value itself rather than through a general.
	own bool
	// note names why a stated unit or quantity kind is not kept.
	note string
	// reduced is unit reduced over base units, not known where unit is "".
	reduced reduction
}

// consumeMeasureTags marks the «ValueType» tags of s that e's quantity form
// carries: the unit of its literals and the quantity kind its value is.
func (m *migration) consumeMeasureTags(e *sysmlv1.Element, s *sysmlv1.Stereotype, consumed map[string]bool) {
	if !appliesStandard(s, "ValueType") {
		return
	}
	measured := m.measureOf(e)
	if measured.unit == "" {
		return
	}
	consumed["unit"] = true
	if kind, _ := m.libraryQuantityKind(m.tagElement(e, "ValueType", "quantityKind")); kind != nil {
		consumed["quantityKind"] = true
	}
}

// tagElement is the element a reference-valued tag of e's stereotype names.
func (m *migration) tagElement(e *sysmlv1.Element, stereotype, tag string) *sysmlv1.Element {
	s := stereo(e, stereotype)
	if s == nil {
		return nil
	}
	for _, ref := range m.model.TagRefs(s, tag) {
		if ref.Element != nil {
			return ref.Element
		}
	}
	return nil
}

// measureOf decides how value type t is written as a quantity: over the ISQ
// quantity value its unit measures, with literals stated in that unit.
func (m *migration) measureOf(t *sysmlv1.Element) measure {
	if t == nil {
		return measure{}
	}
	library := m.quantityValueType(t)
	if !library && (t.IsProxy() || m.isLibrary(t)) {
		return measure{}
	}
	if cached, ok := m.measures[t]; ok {
		return cached
	}
	if m.measures == nil {
		m.measures = map[*sysmlv1.Element]measure{}
	}
	m.measures[t] = measure{} // a generalization cycle reads as no quantity
	result := m.libraryMeasure(t)
	if !library {
		result = m.decideMeasure(t)
	}
	result.reduced = m.reductionOf(result.unit)
	m.measures[t] = result
	return result
}

// libraryMeasure decides how a value type of a quantity library is written. The
// library names each one by its quantity kind and the unit its numbers are in,
// `mass[kilogram]`, which is all a document that only refers to it says of it.
func (m *migration) libraryMeasure(t *sysmlv1.Element) measure {
	name := t.Name
	if i := strings.LastIndex(t.QualifiedName, "::"); name == "" && i >= 0 {
		name = t.QualifiedName[i+2:]
	}
	refuse := func(why string) measure {
		return measure{note: "the quantity value type " + qualifiedName(t) + " is written as ScalarValues::Real; its unit is not kept: " + why}
	}
	kindName, unitName, named := strings.Cut(strings.TrimSuffix(strings.TrimSpace(name), "]"), "[")
	kindName, unitName = strings.TrimSpace(kindName), strings.TrimSpace(unitName)
	if !named || !strings.HasSuffix(strings.TrimSpace(name), "]") || kindName == "" || unitName == "" {
		return refuse("its name is not a quantity kind with its unit in brackets")
	}
	libs := strings.Join(unitLibraries, " or ")
	found := m.unitNamed(unitName)
	if found == nil {
		found = m.unitSpelled(unitName)
	}
	if found == nil {
		return refuse("its unit " + unitName + " names no one unit of the " + libs + " library")
	}
	unit := unitSpelling(found)
	values := m.valuesMeasuredIn(found)
	if len(values) == 0 {
		return refuse("the library declares no quantity value measured in " + unit)
	}
	kind, kindValues := m.quantityKindNamed(kindName)
	if kind == nil {
		return refuse("its quantity kind " + kindName + " names no quantity of the " + quantityKindLibrary + " library")
	}
	values = intersect(values, kindValues)
	switch len(values) {
	case 0:
		return refuse("its unit " + unit + " does not measure its quantity kind " + symbols.FQNOf(kind) + ", which is " + fqns(kindValues))
	case 1:
		return measure{value: values[0], unit: unit}
	}
	return refuse("its unit " + unit + " measures " + fqns(values) + ", and its quantity kind does not say which")
}

func (m *migration) decideMeasure(t *sysmlv1.Element) measure {
	if cat, _ := m.classify(t); cat != catAttributeDef || len(t.Owned("ownedAttribute")) > 0 {
		return measure{}
	}
	inherited, blocker := m.inheritedMeasure(t)
	u := m.tagElement(t, "ValueType", "unit")
	k := m.tagElement(t, "ValueType", "quantityKind")
	if u == nil {
		if inherited.value == nil && k != nil {
			inherited.note = "its quantity kind " + describe(k) + " comes with no unit to state its numbers in, so it " + writtenAsReal
		}
		return inherited
	}
	refuse := func(why string) measure {
		// What a general makes of the values stands; only this type's unit is unknown.
		return measure{value: inherited.value, note: why}
	}
	unit, why := m.libraryUnit(u)
	if unit == nil {
		return refuse(why)
	}
	if k == nil {
		k = m.tagElement(u, "Unit", "quantityKind")
	}
	values := unit.values
	if kind, kindValues := m.libraryQuantityKind(k); kind != nil {
		values = intersect(values, kindValues)
		if len(values) == 0 {
			return refuse("its unit " + unit.ref + " measures " + fqns(unit.values) + ", not its quantity kind " +
				symbols.FQNOf(kind) + ", which is " + fqns(kindValues))
		}
	}
	if inherited.value != nil {
		if !slices.Contains(values, inherited.value) {
			return refuse("its unit " + unit.ref + " measures " + fqns(values) + ", not the " +
				symbols.FQNOf(inherited.value) + " its general is written as")
		}
		return measure{value: inherited.value, unit: unit.ref}
	}
	if blocker != "" {
		return refuse("its unit " + unit.ref + " is not kept: " + blocker)
	}
	if len(values) > 1 {
		return refuse("its unit " + unit.ref + " measures " + fqns(values) + ", and no quantity kind of the " +
			quantityKindLibrary + " library says which")
	}
	return measure{value: values[0], unit: unit.ref, own: true}
}

// inheritedMeasure is the measure t takes from the first general written as a
// quantity; blocker says why t's general rules out a quantity value of its own.
func (m *migration) inheritedMeasure(t *sysmlv1.Element) (inherited measure, blocker string) {
	for _, g := range t.Owned("generalization") {
		general := m.model.Ref(g, "general")
		if general == nil {
			continue
		}
		if sv := m.scalarValue(general); sv != "" {
			if sv != "Real" && blocker == "" {
				blocker = "its base ScalarValues::" + sv + " is not the Real a quantity value's number is"
			}
			continue
		}
		if !m.quantityValueType(general) && (general.IsProxy() || m.isLibrary(general)) {
			continue
		}
		if gm := m.measureOf(general); gm.value != nil {
			if inherited.value == nil {
				inherited = measure{value: gm.value, unit: gm.unit}
			}
			continue
		}
		if m.quantityValueType(general) {
			continue // written as the Real a quantity value of the type's own replaces
		}
		if cat, _ := m.classify(general); cat == catAttributeDef && blocker == "" {
			blocker = "its general " + qualifiedName(general) + " is not written as a quantity value"
		}
	}
	return inherited, blocker
}

// replacedByQuantity reports whether general, a base of a value type written
// over a quantity value of its own, is the plain number that value replaces.
func (m *migration) replacedByQuantity(general *sysmlv1.Element) bool {
	return general != nil && (m.scalarValue(general) == "Real" || (m.quantityValueType(general) && m.measureOf(general).value == nil))
}

func intersect(a, b []*symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, s := range a {
		if slices.Contains(b, s) {
			out = append(out, s)
		}
	}
	return out
}

func fqns(syms []*symbols.Symbol) string {
	names := make([]string, len(syms))
	for i, s := range syms {
		names[i] = symbols.FQNOf(s)
	}
	return strings.Join(names, " and ")
}

// inUnit states the number expr in unit: `[unit]` binds to the primary before
// it, so anything but a bare literal is parenthesized first.
func inUnit(expr, unit string) string {
	suffix := " [" + unit + "]"
	if v, ok := parseExpr(expr + suffix); ok {
		if ix, isIndex := v.(*ast.IndexExpr); isIndex && ix.Bracket {
			return expr + suffix
		}
	}
	return "(" + expr + ")" + suffix
}

// measuredAs is w wanting the quantity ms writes, when it writes one.
func (w wanted) measuredAs(ms measure) wanted {
	if ms.value != nil {
		w.quantity, w.unit, w.reduced = symbols.FQNOf(ms.value), ms.unit, ms.reduced
	}
	return w
}

// spelledAt is w with the unit of its quantity referred to from scope.
func (w wanted) spelledAt(m *migration, scope *sysmlv1.Element) wanted {
	if w.unit != "" {
		w.unitRef = m.libraryRef(w.unit, scope)
	}
	return w
}

// unitLabels are the slots of a v1 unit that describe it without defining its size.
var unitLabels = []string{"symbol", "name", "description", "definitionURI", "quantityKind"}

// definingSlots names the slots of v1 unit u that define it against other
// units, a conversion factor or a reference unit, which no library unit is checked against.
func (m *migration) definingSlots(u *sysmlv1.Element) []string {
	var names []string
	for _, slot := range u.Owned("slot") {
		if len(slot.Owned("value")) == 0 {
			continue
		}
		name := "a slot"
		if f := m.model.Ref(slot, "definingFeature"); f != nil && f.Name != "" {
			name = "a " + f.Name
		}
		if !slices.Contains(unitLabels, strings.TrimPrefix(name, "a ")) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}
