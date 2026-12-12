package semantics

import (
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Kernel-library members frame every object (`Occurrence::self`, `portions`) and stay
// out of its shape; Systems, Domain and OpenSysML members describe it and are kept.

// fqnAnythingSelf is the feature every thing has of itself ([KerML] Base::Anything::self).
const fqnAnythingSelf = "Base::Anything::self"

// frameRoots names the Kernel features whose restatements stay in the frame: the
// object's identity, its history (time slices, snapshots, start and end) and the
// transfers it takes part in and their sorting, which the runtime tracks itself.
var frameRoots = map[string]bool{
	fqnAnythingSelf:                                 true,
	"Occurrences::Occurrence::timeSlices":           true,
	"Occurrences::Occurrence::incomingTransfers":    true,
	"Occurrences::Occurrence::outgoingTransfers":    true,
	"Occurrences::Occurrence::incomingTransferSort": true,
}

// ShapeFeature is one feature of an object's shape: the name it is held under
// and the declaration whose value it holds, which for a redefined name is the
// redefinition's target (a redefinition shares its target's value).
type ShapeFeature struct {
	Name string
	// Symbol is the last declaration of Name in the type's members, own then inherited.
	Symbol *symbols.Symbol
	// Declared is the first: the model's own restatement where it has one.
	Declared *symbols.Symbol
}

// ShapeFeatures returns the features an object of typ carries, in shape order:
// its own then its inherited members, less what is no feature, what frames every
// object, and the variants a variation offers.
func (m *Model) ShapeFeatures(typ *symbols.Symbol) []ShapeFeature {
	if m == nil || typ == nil {
		return nil
	}
	defer m.own(typ).LeaveDoc()
	if cached, ok := m.shapes[typ]; ok {
		return cached
	}
	out := m.shapeFeatures(typ, IsShapeFeature, func(member *symbols.Symbol) bool {
		return !m.FrameFeature(member) || m.DescribesReference(typ, member)
	})
	if m.MemberSourcesStable(typ) && m.computingRedefinedFeatures == 0 {
		journal(m, m.shapes, typ, typ.Decl)
		m.shapes[typ] = out
	}
	return out
}

// shapeFeatures collects typ's features of the kinds kind admits in shape order,
// keeping the members keep admits.
func (m *Model) shapeFeatures(typ *symbols.Symbol, kind, keep func(*symbols.Symbol) bool) []ShapeFeature {
	if typ == nil {
		return nil
	}
	var order []string
	byName := make(map[string]*ShapeFeature)
	seen := make(map[*symbols.Symbol]bool)
	for _, member := range m.MembersOfIncludingRedefined(typ) {
		if seen[member] {
			continue
		}
		seen[member] = true
		if !kind(member) || !keep(member) || m.VariationPointOwning(member) != nil {
			continue
		}
		// A parameter an action node's notation states unnamed is run from the node's lowered statement.
		if m.NamedByNodeParameterRole(member) {
			continue
		}
		// A parameter named by the one its position redefines holds that name (KerML 8.2.4).
		name := member.Name
		if effective := m.EffectiveNameOf(member); effective != "" {
			name = effective
		}
		if f, ok := byName[name]; ok {
			f.Symbol = member
			continue
		}
		byName[name] = &ShapeFeature{Name: name, Symbol: member, Declared: member}
		order = append(order, name)
	}
	out := make([]ShapeFeature, 0, len(order))
	for _, name := range order {
		out = append(out, m.inheritedNamesake(typ, *byName[name], kind, keep))
	}
	return m.withAnonymousShapeFeatures(typ, out, keep, byName)
}

// withAnonymousShapeFeatures adds typ's unnamed constraint usages and subrequirements, own and inherited, each
// under its positional address `Owner::@N` where its owner's features sit in the shape.
func (m *Model) withAnonymousShapeFeatures(typ *symbols.Symbol, out []ShapeFeature, keep func(*symbols.Symbol) bool, byName map[string]*ShapeFeature) []ShapeFeature {
	sources := m.MemberSources(typ)
	rank := make(map[*symbols.Symbol]int, len(sources)+1)
	rank[typ] = 0
	for i, src := range sources {
		rank[src] = i + 1
	}
	collect := func(source *symbols.Symbol, inherited bool) {
		if source.Scope == nil {
			return
		}
		for _, member := range source.Scope.AnonymousMembers() {
			if !m.anonymousShapeMember(member) || !keep(member) || m.VariationPointOwning(member) != nil ||
				ownedThroughAnnotation(source, member) || (inherited && !Inheritable(member)) {
				continue
			}
			name := m.PositionalNameOf(member)
			if _, taken := byName[name]; name == "" || taken {
				continue
			}
			byName[name] = &ShapeFeature{Name: name, Symbol: member, Declared: member}
			out = insertByDeclaration(out, *byName[name], source, rank)
		}
	}
	collect(typ, false)
	for _, src := range sources {
		collect(src, true)
	}
	return out
}

// insertByDeclaration places f after the last feature that precedes it in shape order: one
// an earlier source (typ, then its member sources in order) owns, or one source declares before it.
func insertByDeclaration(out []ShapeFeature, f ShapeFeature, source *symbols.Symbol, rank map[*symbols.Symbol]int) []ShapeFeature {
	index := declarationIndex(source, f.Declared)
	at := 0
	for i, g := range out {
		if g.Declared == nil {
			continue
		}
		owner := g.Declared.Owner()
		if r, ok := rank[owner]; ok && (r < rank[source] || (owner == source && declarationIndex(source, g.Declared) < index)) {
			at = i + 1
		}
	}
	out = append(out, ShapeFeature{})
	copy(out[at+1:], out[at:])
	out[at] = f
	return out
}

// declarationIndex is sym's position among owner's body members, -1 when owner declares none.
func declarationIndex(owner, sym *symbols.Symbol) int {
	if owner == nil || sym == nil || sym.Decl == nil {
		return -1
	}
	for i, member := range ast.DeclMembers(owner.Decl) {
		if ms, ok := member.(*ast.Membership); ok {
			member = ms.Member
		}
		if member == sym.Decl {
			return i
		}
	}
	return -1
}

// AnonymousShapeMember reports a held constraint usage declared without a name (`require
// constraint { … }`, `constraint { … }`); an `assert`ed one or an `inv` is checked, not held.
func AnonymousShapeMember(sym *symbols.Symbol) bool {
	if sym == nil || sym.Kind != symbols.SymbolConstraintUsage || sym.Named() || sym.ShortName != "" ||
		sym.Naming != symbols.NamedByDeclaration || sym.Implied() || isAssertedConstraint(sym) {
		return false
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return !ok || usage.Keyword != "inv"
}

// anonymousShapeMember reports an unnamed member an object holds: a constraint usage (AnonymousShapeMember)
// or a subrequirement (`requirement : R;`, `requirement { … }`, SysML v2 §7.21.2).
func (m *Model) anonymousShapeMember(sym *symbols.Symbol) bool {
	if AnonymousShapeMember(sym) {
		return true
	}
	if sym == nil || sym.Named() || sym.ShortName != "" || sym.Naming != symbols.NamedByDeclaration || sym.Implied() {
		return false
	}
	return (sym.Kind == symbols.SymbolRequirementUsage || sym.Kind == symbols.SymbolConcernUsage) && m.IsSubrequirement(sym)
}

// PositionalNameOf is the address of a member no name reaches, `Owner::@N` (0-based, the
// RDF mapping's sysx:positionalName spelling); "" for a named member or a bodiless owner.
func (m *Model) PositionalNameOf(sym *symbols.Symbol) string {
	if m == nil || sym == nil || sym.Decl == nil || m.QualifiedNameOf(sym) != "" {
		return ""
	}
	owner := sym.Owner()
	index := declarationIndex(owner, sym)
	if index < 0 {
		return ""
	}
	name := "@" + strconv.Itoa(index)
	if ownerName := m.QualifiedNameOf(owner); ownerName != "" {
		return ownerName + "::" + name
	}
	return symbols.FQNOf(owner) + "::" + name
}

// inheritedNamesake is f, or the namesake typ still inherits under f.Name when
// a redefinition removed f's declaration (KerML 8.3.3.1.10 removeRedefinedFeatures).
func (m *Model) inheritedNamesake(typ *symbols.Symbol, f ShapeFeature, kind, keep func(*symbols.Symbol) bool) ShapeFeature {
	if !m.InheritanceMasked(typ, f.Symbol) {
		return f
	}
	surviving, ok := m.LookupMember(typ, f.Name)
	if !ok || surviving == nil || surviving == f.Symbol || !kind(surviving) || !keep(surviving) || m.NamedByNodeParameterRole(surviving) {
		return f
	}
	return ShapeFeature{Name: f.Name, Symbol: surviving, Declared: surviving}
}

// ConstructibleFeatures returns the features a constructor's positional
// arguments bind, in order: the public features of the constructed type, its own
// then the inherited ones, a library's included (KerML 8.3.4.8.3
// checkConstructorExpressionResultFeatureRedefinition).
// A redefinition and its target are one feature, so they take one position.
func (m *Model) ConstructibleFeatures(typ *symbols.Symbol) []*symbols.Symbol {
	return m.constructorSlots(typ).features
}

// ConstructibleFeatureFor returns the constructible feature of typ standing for
// feature (itself, or one it redefines or is redefined by); nil when none does.
func (m *Model) ConstructibleFeatureFor(typ, feature *symbols.Symbol) *symbols.Symbol {
	return m.constructorSlots(typ).slotOf[feature]
}

// constructorSlots is a type's constructible features and, for every declaration
// of one of them under any name, the feature listed for it.
type constructorSlots struct {
	features []*symbols.Symbol
	slotOf   map[*symbols.Symbol]*symbols.Symbol
}

// holdsConstructorPosition reports whether sym is a kind of feature a positional argument
// binds: one an object carries a value of, or an expression (KerML `bool`/`expr`, SysML `calc`).
func holdsConstructorPosition(sym *symbols.Symbol) bool {
	if IsShapeFeature(sym) {
		return true
	}
	switch sym.Kind {
	case symbols.SymbolCalcUsage, symbols.SymbolAnalysisCaseUsage, symbols.SymbolVerificationCaseUsage:
		return true
	default:
		return false
	}
}

// constructorSlots computes typ's constructor slots. Memoized.
func (m *Model) constructorSlots(typ *symbols.Symbol) constructorSlots {
	if m == nil || typ == nil || m.resolver == nil || m.resolver.Index() == nil {
		return constructorSlots{}
	}
	defer m.own(typ).LeaveDoc()
	if cached, ok := m.ctorSlots[typ]; ok {
		return cached
	}
	slots := m.computeConstructorSlots(typ)
	if m.computingRedefinedFeatures == 0 {
		journal(m, m.ctorSlots, typ, typ.Decl)
		m.ctorSlots[typ] = slots
	}
	return slots
}

func (m *Model) computeConstructorSlots(typ *symbols.Symbol) constructorSlots {
	var declared []*symbols.Symbol
	for _, f := range m.shapeFeatures(typ, holdsConstructorPosition, func(member *symbols.Symbol) bool { return symbols.VisibleOutside(member.Visibility) }) {
		// A positional argument binds a feature a name reaches, never an anonymous one.
		if f.Declared.DeclaresUsage() && !m.anonymousShapeMember(f.Declared) {
			declared = append(declared, f.Declared)
		}
	}
	// Union-find over declarations: the earliest positioned one leads its group;
	// one holding no position (masked, or not public) never does.
	position := make(map[*symbols.Symbol]int, len(declared))
	for i, decl := range declared {
		position[decl] = i
	}
	leader := make(map[*symbols.Symbol]*symbols.Symbol, len(declared))
	var find func(*symbols.Symbol) *symbols.Symbol
	find = func(decl *symbols.Symbol) *symbols.Symbol {
		next, ok := leader[decl]
		if !ok || next == decl {
			leader[decl] = decl
			return decl
		}
		root := find(next)
		leader[decl] = root
		return root
	}
	for _, decl := range declared {
		for _, redefined := range m.redefinedTransitively(decl) {
			if _, known := position[redefined]; !known {
				position[redefined] = len(position)
			}
			a, b := find(decl), find(redefined)
			switch {
			case a == b:
			case position[a] < position[b]:
				leader[b] = a
			default:
				leader[a] = b
			}
		}
	}
	features := make([]*symbols.Symbol, 0, len(declared))
	for _, decl := range declared {
		if find(decl) == decl {
			features = append(features, decl)
		}
	}
	slotOf := make(map[*symbols.Symbol]*symbols.Symbol, len(position))
	for decl := range position {
		slotOf[decl] = find(decl)
	}
	return constructorSlots{features: features, slotOf: slotOf}
}

// redefinedTransitively returns every feature sym redefines, by clause or by
// position (an end, a subject or objective), and those they redefine in turn.
func (m *Model) redefinedTransitively(sym *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	seen := map[*symbols.Symbol]bool{sym: true}
	for queue := []*symbols.Symbol{sym}; len(queue) > 0; {
		cur := queue[0]
		queue = queue[1:]
		for _, redefined := range [][]*symbols.Symbol{
			m.RedefinedFeatures(cur), m.ImplicitEndRedefinitions(cur), m.ImplicitRoleRedefinitions(cur),
		} {
			for _, target := range redefined {
				if target == nil || seen[target] {
					continue
				}
				seen[target] = true
				out = append(out, target)
				queue = append(queue, target)
			}
		}
	}
	return out
}

// IsShapeFeature reports whether sym is a kind of feature an object carries a
// value of (an attribute, part, port, action…), as opposed to a nested type,
// a calculation or an enumeration.
func IsShapeFeature(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch sym.Kind {
	case symbols.SymbolAttributeUsage, symbols.SymbolReferenceUsage, symbols.SymbolPartUsage, symbols.SymbolItemUsage,
		symbols.SymbolPortUsage, symbols.SymbolConnectionUsage, symbols.SymbolActionUsage,
		symbols.SymbolAcceptActionUsage, symbols.SymbolAssignmentActionUsage, symbols.SymbolPerformActionUsage,
		symbols.SymbolIfActionUsage, symbols.SymbolWhileLoopActionUsage, symbols.SymbolForLoopActionUsage,
		symbols.SymbolTerminateActionUsage, symbols.SymbolSendActionUsage,
		symbols.SymbolStateUsage, symbols.SymbolConstraintUsage, symbols.SymbolRequirementUsage,
		symbols.SymbolOccurrenceUsage, symbols.SymbolIndividualUsage,
		symbols.SymbolInterfaceUsage, symbols.SymbolFlowUsage, symbols.SymbolSuccessionFlowUsage, symbols.SymbolBindingUsage,
		// An allocation usage is a connection usage of the allocation library
		// (SysML v2 §8.3.19), so an object carries it as a feature.
		symbols.SymbolAllocationUsage,
		// Cases, views and their concerns are occurrence usages of their owner
		// (SysML v2 §7.21–7.26), an enumeration usage an attribute; an analysis or
		// verification usage stays a calc the chain runs.
		symbols.SymbolCaseUsage, symbols.SymbolUseCaseUsage, symbols.SymbolSatisfyRequirementUsage,
		symbols.SymbolViewUsage, symbols.SymbolViewpointUsage, symbols.SymbolConcernUsage,
		symbols.SymbolRenderingUsage, symbols.SymbolEnumerationUsage:
		return true
	default:
		return false
	}
}

// IsValueType reports whether sym is a type whose instances are values rather
// than objects: an attribute or enumeration definition or usage.
func IsValueType(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch sym.Kind {
	case symbols.SymbolAttributeDef, symbols.SymbolEnumerationDef,
		symbols.SymbolAttributeUsage, symbols.SymbolReferenceUsage, symbols.SymbolEnumerationUsage:
		return true
	default:
		return false
	}
}

// describedReferenceRoots are the value types whose library members describe
// the value an object of them is: a frame's axes and transformation, a scale's
// unit and mapping, a transformation's placement. A unit stays a scalar value.
var describedReferenceRoots = []string{
	"MeasurementReferences::VectorMeasurementReference",
	"MeasurementReferences::CoordinateTransformation",
	"MeasurementReferences::TranslationOrRotation",
	"MeasurementReferences::QuantityValueMapping",
	"MeasurementReferences::DefinitionalQuantityValue",
}

// referenceSelfRoots are the described-reference members that name the featuring
// frame itself (`transformation { :>> target = that; }`), which the runtime
// supplies as that frame rather than reads from the object.
var referenceSelfRoots = map[string]bool{
	"MeasurementReferences::CoordinateFrame::transformation::target": true,
}

// IsDescribedReference reports whether objects of typ carry their library
// members: a coordinate frame, a measurement scale, a coordinate transformation
// or a definitional value, but not a measurement unit.
func (m *Model) IsDescribedReference(typ *symbols.Symbol) bool {
	if m == nil || typ == nil {
		return false
	}
	if unit := m.libSymbol(fqnMeasurementUnit); unit != nil && m.Conforms(typ, unit) {
		return false
	}
	for _, fqn := range describedReferenceRoots {
		if root := m.libSymbol(fqn); root != nil && m.Conforms(typ, root) {
			return true
		}
	}
	return false
}

// DescribesReference reports whether member, a library attribute of a described
// reference type, is kept in typ's shape although a value type declares it.
func (m *Model) DescribesReference(typ, member *symbols.Symbol) bool {
	if member == nil || !member.Kind.IsAttributeLike() || IsParameter(member) {
		return false
	}
	// The Kernel Semantic Library (Anything::that) frames a reference as it does
	// every object; the Collections and domain members describe it.
	if tier := m.libraryTier(member); tier == symbols.TierKernelSemantic || tier == symbols.TierLibrary {
		return false
	}
	if m.restatesRoot(member, frameRootSet) || m.NamesFeaturingReference(member) {
		return false
	}
	// A usage nested in a described reference (a transformation's rotationMatrix)
	// describes it too.
	for cur := typ; cur != nil; cur = cur.Owner() {
		if m.IsDescribedReference(cur) {
			return true
		}
		if !cur.Kind.IsAttributeLike() {
			return false
		}
	}
	return false
}

// FrameFeature reports whether a library-declared member frames the object
// rather than describing it, so that the shape leaves it out.
func (m *Model) FrameFeature(sym *symbols.Symbol) bool {
	tier := m.libraryTier(sym)
	switch {
	case !tier.Library():
		return false
	case tier.Frame():
		return true
	case m.HeldByValue(sym):
		return true
	case IsParameter(sym):
		return true
	default:
		return m.restatesRoot(sym, frameRootSet) || m.NamesFeaturingReference(sym)
	}
}

// FrameRoot reports a Kernel member of typ the runtime answers itself rather than from the shape:
// a restatement of a frame root, a frame featuring, or what a frame root restates (`portions`).
func (m *Model) FrameRoot(typ, sym *symbols.Symbol) bool {
	if m.restatesRoot(sym, frameRootSet) || m.NamesFeaturingReference(sym) {
		return true
	}
	for fqn := range frameRoots {
		root, found := m.LookupMember(typ, fqn[strings.LastIndex(fqn, "::")+2:])
		if found && root != nil && m.restatesAny(root, func(s *symbols.Symbol) bool { return s == sym }) {
			return true
		}
	}
	return false
}

// NamesFeaturingReference reports a member restating one of referenceSelfRoots:
// the frame featuring a transformation, which its value answers rather than its object.
func (m *Model) NamesFeaturingReference(sym *symbols.Symbol) bool {
	return m != nil && m.restatesRoot(sym, referenceSelfRootSet)
}

// RestatesFeaturingReference reports whether typ's member for feature is one
// NamesFeaturingReference accepts: `target` read through a frame's transformation.
func (m *Model) RestatesFeaturingReference(typ, feature *symbols.Symbol) bool {
	if m == nil || typ == nil || feature == nil || !IsShapeFeature(feature) {
		return false
	}
	for _, member := range m.MembersOfIncludingRedefined(typ) {
		if IsShapeFeature(member) && m.restates(member, feature) && m.NamesFeaturingReference(member) {
			return true
		}
	}
	return false
}

// HeldByValue reports a member the value of a value-held library type carries itself (`num`,
// `mRefs`, a constraint); a stated (`isBound default false`) or record-typed one is its object's.
func (m *Model) HeldByValue(sym *symbols.Symbol) bool {
	if sym == nil || sym.OwnerScope == nil || !m.ValueHeld(sym.OwnerScope.Owner()) {
		return false
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || (!sym.Kind.IsAttributeLike() && sym.Kind != symbols.SymbolEnumerationUsage) {
		return true
	}
	return usage.Value == nil && m.ValueHeld(sym)
}

// ValueHeld reports whether sym is held as a value, not an object: a scalar, an enumeration, or
// a TensorQuantityValue/TensorMeasurementReference by specialization (frames and scales included).
func (m *Model) ValueHeld(sym *symbols.Symbol) bool {
	if m == nil || sym == nil {
		return false
	}
	switch sym.Kind {
	case symbols.SymbolEnumerationDef, symbols.SymbolEnumerationUsage:
		return true
	}
	if m.PrimTypeOf(sym) != PrimUnknown {
		return true
	}
	for _, fqn := range []string{fqnTensorQuantityValue, fqnTensorMeasurementReference} {
		if root := m.libSymbol(fqn); root != nil && m.Conforms(sym, root) {
			return true
		}
	}
	return false
}

// libraryTier reports the tier of the library that declares sym, TierNone for a
// declaration of the model under evaluation.
func (m *Model) libraryTier(sym *symbols.Symbol) symbols.LibraryTier {
	if m == nil || m.resolver == nil || m.resolver.Index() == nil {
		return symbols.TierNone
	}
	return m.resolver.Index().LibraryTier(sym)
}

// IsParameter reports whether sym is a directed or result parameter of a behavior.
func IsParameter(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Recorded() {
		return sym.DeclaresUsage() &&
			(sym.Facts.Direction != ast.DirNone || sym.Facts.Modifiers.Has(symbols.ModResult))
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && (usage.Direction != ast.DirNone || usage.IsResult)
}

// IsOutputParameter reports whether sym is a parameter a behavior answers with: an
// `out` or `inout` parameter, or a `return` result.
func IsOutputParameter(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Recorded() {
		return sym.DeclaresUsage() &&
			(sym.Facts.Direction == ast.DirOut || sym.Facts.Direction == ast.DirInOut || sym.Facts.Modifiers.Has(symbols.ModResult))
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && (usage.Direction == ast.DirOut || usage.Direction == ast.DirInOut || usage.IsResult)
}

// IsBehaviorParameter reports whether sym is a parameter a behavior or step owns; a
// port's directed feature (`in item cmd`) is a flow item of the port, not a parameter.
func IsBehaviorParameter(sym *symbols.Symbol) bool {
	return IsParameter(sym) && behaviorLike(sym.Owner())
}

// IsDataKind reports whether sym is a value-kind usage: an attribute or an
// enumeration usage holds data, never an object of its own, regardless of typing.
func IsDataKind(sym *symbols.Symbol) bool {
	return sym.Kind.IsAttributeLike() || sym.Kind == symbols.SymbolEnumerationUsage
}

// ReferentialParameter reports whether a behavior parameter holds no object of
// its own: an object flows into it, so nothing below it is owned. A data-typed
// parameter — an attribute or enumeration usage, or one typed by a data type —
// keeps the value bound to it and is not referential.
func (m *Model) ReferentialParameter(sym *symbols.Symbol) bool {
	if !IsBehaviorParameter(sym) {
		return false
	}
	if cached, ok := m.referential[sym]; ok {
		return cached
	}
	result := !IsDataKind(sym)
	if result {
		for _, typ := range m.FeatureTypes(sym) {
			if m.IsDataType(typ) {
				result = false
				break
			}
		}
	}
	journal(m, m.referential, sym, sym.Decl)
	m.referential[sym] = result
	return result
}

// IsSelf reports whether sym is a thing's `self` feature: Base::Anything::self or a
// feature restating it, such as DataValue::self or a definition's own redefinition.
func (m *Model) IsSelf(sym *symbols.Symbol) bool {
	return m != nil && sym != nil && m.restatesAny(sym, namesFQN(fqnAnythingSelf))
}

// namesFQN accepts the symbol whose qualified name is fqn.
func namesFQN(fqn string) func(*symbols.Symbol) bool {
	return func(sym *symbols.Symbol) bool { return symbols.FQNOf(sym) == fqn }
}

// rootSet names one of the library root sets restatesRoot asks about.
type rootSet int

const (
	frameRootSet rootSet = iota
	referenceSelfRootSet
)

// restatesRoot reports whether sym redefines or subsets one of the roots, directly or
// through the features those name; the answer is kept per symbol (every shape asks it).
func (m *Model) restatesRoot(sym *symbols.Symbol, set rootSet) bool {
	if sym == nil {
		return false
	}
	roots, table := frameRoots, m.restatesFrameRoot
	if set == referenceSelfRootSet {
		roots, table = referenceSelfRoots, m.restatesReferenceRoot
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := table[sym]; ok {
		return cached
	}
	m.resolver.Enter()
	out := m.restatesAny(sym, func(sym *symbols.Symbol) bool { return roots[symbols.FQNOf(sym)] })
	// A walk cut short by a guard may have missed a target, so it is not memoized.
	if !m.resolver.Leave() {
		return out
	}
	journal(m, table, sym, sym.Decl)
	table[sym] = out
	return out
}

// restatesAny reports whether sym, or a feature it redefines or subsets transitively,
// is one the predicate accepts.
func (m *Model) restatesAny(sym *symbols.Symbol, root func(*symbols.Symbol) bool) bool {
	if sym == nil {
		return false
	}
	seen := map[*symbols.Symbol]bool{sym: true}
	for queue := []*symbols.Symbol{sym}; len(queue) > 0; {
		cur := queue[0]
		queue = queue[1:]
		if root(cur) {
			return true
		}
		for _, rel := range RelationshipsOf(cur) {
			if rel == nil || (rel.Kind != ast.RelRedefines && rel.Kind != ast.RelSubsets) {
				continue
			}
			if named := m.relationshipTarget(cur, rel); named != nil && !seen[named] {
				seen[named] = true
				queue = append(queue, named)
			}
		}
	}
	return false
}
