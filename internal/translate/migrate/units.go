package migrate

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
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
func (m *migration) librarySem() *semantics.Model {
	if m.library == nil {
		return library()
	}
	if m.librarySemantics == nil {
		m.librarySemantics = newLibrarySemantics(m.library)
	}
	return m.librarySemantics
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

// unitNames are the names a v1 unit may be found under: its symbol, then its name.
func unitNames(u *sysmlv1.Element) []string {
	var names []string
	if s := stereo(u, "Unit"); s != nil && s.Tag("symbol") != "" {
		names = append(names, s.Tag("symbol"))
	}
	if u.Name != "" && !slices.Contains(names, u.Name) {
		names = append(names, u.Name)
	}
	return names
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
	names := unitNames(u)
	if len(names) == 0 {
		return nil, "the unit " + describe(u) + " has neither a symbol nor a name to find a library unit by"
	}
	var found *symbols.Symbol
	var foundAs string
	var unfound []string
	for _, n := range names {
		sym := m.unitNamed(n)
		switch {
		case sym == nil:
			unfound = append(unfound, n)
		case found == nil:
			found, foundAs = sym, n
		case found != sym:
			return nil, "the unit " + describe(u) + " is " + symbols.FQNOf(found) + " by " + foundAs +
				" and " + symbols.FQNOf(sym) + " by " + n + ", so which unit it is cannot be told"
		}
	}
	if found == nil {
		return nil, "the unit " + describe(u) + " (" + strings.Join(names, ", ") + ") is no unit of the " +
			strings.Join(unitLibraries, " or ") + " library"
	}
	// A spelling that names no library unit may be another unit's: an imperial gallon's gal.
	for _, n := range unfound {
		if !spells(n, found.Name) && !spells(n, found.ShortName) {
			return nil, "the unit " + describe(u) + " is " + symbols.FQNOf(found) + " by " + foundAs + ", but " + n +
				" names no unit of the " + strings.Join(unitLibraries, " or ") + " library, so which unit it is cannot be told"
		}
	}
	unit := &standardUnit{ref: unitSpelling(found), values: m.valuesMeasuredIn(found)}
	if len(unit.values) == 0 {
		return nil, "the library declares no quantity value measured in " + unit.ref
	}
	return unit, ""
}

// spells reports whether n is library name full in another case or without its
// parenthesized qualifier: pound for 'pound (avoirdupois)'.
func spells(n, full string) bool {
	if base, _, qualified := strings.Cut(full, " ("); qualified && strings.EqualFold(n, base) {
		return true
	}
	return strings.EqualFold(n, full)
}

// unitNamed is the measurement unit the unit libraries declare under name n.
func (m *migration) unitNamed(n string) *symbols.Symbol {
	if strings.Contains(n, "::") {
		return nil
	}
	lib := m.librarySem()
	for _, pkg := range unitLibraries {
		for _, sym := range m.libraryIndex().LookupDirectChildrenNamed(pkg, n) {
			if lib.IsMeasurementUnit(sym) {
				return sym
			}
		}
	}
	return nil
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
	if k == nil || k.Name == "" || strings.Contains(k.Name, "::") {
		return nil, nil
	}
	lib := m.librarySem()
	scalar := m.libraryIndex().LookupQualified("Quantities::ScalarQuantityValue")
	for _, name := range []string{k.Name, camelCase(k.Name)} {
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
	if t == nil || t.IsProxy() || m.isLibrary(t) {
		return measure{}
	}
	if cached, ok := m.measures[t]; ok {
		return cached
	}
	if m.measures == nil {
		m.measures = map[*sysmlv1.Element]measure{}
	}
	m.measures[t] = measure{} // a generalization cycle reads as no quantity
	result := m.decideMeasure(t)
	m.measures[t] = result
	return result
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
		if m.quantityValueType(general) || general.IsProxy() || m.isLibrary(general) {
			continue
		}
		if gm := m.measureOf(general); gm.value != nil {
			if inherited.value == nil {
				inherited = measure{value: gm.value, unit: gm.unit}
			}
			continue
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
	return general != nil && (m.scalarValue(general) == "Real" || m.quantityValueType(general))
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
		w.quantity, w.unit = symbols.FQNOf(ms.value), ms.unit
	}
	return w
}
