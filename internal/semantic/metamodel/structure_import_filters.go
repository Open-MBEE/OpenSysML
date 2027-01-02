package metamodel

import (
	"slices"
	"sync"
)

// importedMembershipNames are the names a membership binds (KerML 8.3.2.4.3 memberName and
// memberShortName), read from the structure or, for a library membership, from its symbol.
func (e *Evaluator) importedMembershipNames(membership Membership) ([]string, bool) {
	handle := Element{Membership: membership, IsMembership: true}
	var names []string
	if !e.structureKnows(handle) {
		member := membership.Member
		if member == nil {
			return nil, false
		}
		if member.Named() {
			names = append(names, member.Name)
		}
		if member.HasShortName() {
			names = append(names, member.ShortName)
		}
		return names, true
	}
	for _, property := range [][2]string{{"memberName", "name"}, {"memberShortName", "shortName"}} {
		value, handled, ok := e.structureMemberName(handle, property[0], property[1])
		if !handled || !ok {
			return nil, false
		}
		if value.Kind == StringValue && value.String != "" {
			names = append(names, value.String)
		}
	}
	return names, true
}

// importedMember is the one element a membership names.
func (e *Evaluator) importedMember(membership Membership) (Element, bool) {
	members, ok := e.structureMembershipMemberElements(Element{Membership: membership, IsMembership: true})
	if !ok || len(members) != 1 {
		return Element{}, false
	}
	return members[0], true
}

func (e *Evaluator) importedMetaclassName(element Element) (string, bool) {
	if name, ok := e.options.Structure.Metaclass(element); ok {
		return name, true
	}
	if symbol := e.structureElementSymbol(element); symbol != nil && e.model != nil {
		if metaclass := e.model.MetaclassOf(symbol); metaclass != nil {
			return metaclass.Name, true
		}
	}
	return "", false
}

// importedDistinguishableByMetaclass is the metaclass clause of Membership::isDistinguishableFrom
// (KerML 8.3.2.4.3): neither element's metaclass conforms to the other's.
func (e *Evaluator) importedDistinguishableByMetaclass(a, b Element) (bool, bool) {
	nameA, ok := e.importedMetaclassName(a)
	if !ok {
		return false, false
	}
	nameB, ok := e.importedMetaclassName(b)
	if !ok {
		return false, false
	}
	aIsB, known := e.isMetaclass(a, nameB)
	if !known {
		return false, false
	}
	bIsA, known := e.isMetaclass(b, nameA)
	if !known {
		return false, false
	}
	return !aIsB && !bIsA, true
}

// namedMembership is a membership with what Membership::isDistinguishableFrom reads of it.
type namedMembership struct {
	names  []string
	member Element
}

func (e *Evaluator) namedMembership(membership Membership) (namedMembership, bool) {
	names, ok := e.importedMembershipNames(membership)
	if !ok || len(names) == 0 {
		return namedMembership{}, ok
	}
	member, ok := e.importedMember(membership)
	return namedMembership{names: names, member: member}, ok
}

// structureHideImportCollisions drops the imports a name collision hides (KerML 7.2.5.4,
// 8.3.2.4.3): an owned or inherited membership stays, two colliding imports both go.
func (e *Evaluator) structureHideImportCollisions(
	namespace Element,
	entries []importedEntry,
	inherited []Value,
) ([]importedEntry, bool) {
	if len(entries) == 0 {
		return entries, true
	}
	hiders, ok := e.structureMembershipHiders(namespace, inherited)
	if !ok {
		return nil, false
	}
	hidden := make([]bool, len(entries))
	members := make([]Element, len(entries))
	byName := make(map[string][]int)
	var order []string
	for i, entry := range entries {
		named, ok := e.namedMembership(entry.membership.Membership)
		if !ok {
			return nil, false
		}
		members[i] = named.member
		for _, name := range named.names {
			for _, hider := range hiders[name] {
				distinguishable, ok := e.importedDistinguishableByMetaclass(named.member, hider)
				if !ok {
					return nil, false
				}
				hidden[i] = hidden[i] || !distinguishable
			}
			if _, seen := byName[name]; !seen {
				order = append(order, name)
			}
			byName[name] = append(byName[name], i)
		}
	}
	for _, name := range order {
		if !e.hideIndistinguishable(byName[name], members, hidden) {
			return nil, false
		}
	}
	kept := entries[:0:0]
	for i, entry := range entries {
		if !hidden[i] {
			kept = append(kept, entry)
		}
	}
	return kept, true
}

// structureMembershipHiders is the members namespace owns or inherits, by each name they go by.
func (e *Evaluator) structureMembershipHiders(namespace Element, inherited []Value) (map[string][]Element, bool) {
	owned, handled, ok := e.structureOwnedFilter(namespace, "Membership", true)
	if !handled || !ok {
		return nil, false
	}
	hiders := make(map[string][]Element)
	for _, value := range append(slicesClone(owned.Values), inherited...) {
		if value.Kind != MembershipValue {
			return nil, false
		}
		named, ok := e.namedMembership(value.Membership)
		if !ok {
			return nil, false
		}
		for _, name := range named.names {
			hiders[name] = append(hiders[name], named.member)
		}
	}
	return hiders, true
}

// hideIndistinguishable marks hidden each pair of the entries sharing a name that their metaclasses do not tell apart.
func (e *Evaluator) hideIndistinguishable(sharing []int, members []Element, hidden []bool) bool {
	for x, i := range sharing {
		for _, j := range sharing[x+1:] {
			if i == j {
				continue
			}
			distinguishable, ok := e.importedDistinguishableByMetaclass(members[i], members[j])
			if !ok {
				return false
			}
			if !distinguishable {
				hidden[i], hidden[j] = true, true
			}
		}
	}
	return true
}

// structureFilterImported is Package::importedMemberships (KerML 8.3.4.13.4): the imported
// memberships whose member element meets every filterCondition (includeAsMember).
func (e *Evaluator) structureFilterImported(namespace Element, entries []importedEntry) ([]importedEntry, bool) {
	if len(entries) == 0 {
		return entries, true
	}
	isPackage, known := e.isMetaclass(namespace, "Package")
	if !known {
		return nil, false
	}
	if !isPackage {
		return entries, true
	}
	filters, handled, ok := e.structureOwnedFilter(namespace, "ElementFilterMembership", true)
	if !handled || !ok {
		return nil, false
	}
	if len(filters.Values) == 0 {
		return entries, true
	}
	var conditions []Element
	for _, filter := range filters.Values {
		members, ok := e.structureMembershipMembers(Element{Membership: filter.Membership, IsMembership: true})
		if !ok || len(members) != 1 {
			return nil, false
		}
		conditions = append(conditions, members[0])
	}
	kept := entries[:0:0]
	for _, entry := range entries {
		member, ok := e.importedMember(entry.membership.Membership)
		if !ok {
			return nil, false
		}
		included, ok := e.structureIncludeAsMember(member, conditions)
		if !ok {
			e.recordUnsupportedReason(namespace, "Namespace", "importedMembership", Reason{
				Category: ReasonIncompleteStructure,
				Detail:   "Package::filterCondition is not evaluable over the structure",
			})
			return nil, false
		}
		if included {
			kept = append(kept, entry)
		}
	}
	return kept, true
}

// candidateMetadata reads the metadata features of the element a condition is evaluated
// for, once, when a condition first asks for them.
type candidateMetadata func() ([]Element, bool)

// IncludeAsMember reports whether element meets every filter condition, as Package::includeAsMember
// and ViewUsage::includeAsExposed state it; ok is false where a condition has no model-level value.
func (e *Evaluator) IncludeAsMember(element Element, conditions []Element) (met, ok bool) {
	return e.structureIncludeAsMember(element, conditions)
}

// structureIncludeAsMember is Package::includeAsMember (KerML 8.3.4.13.4) and
// ViewUsage::includeAsExposed (SysML 8.3.26.11): every condition holds for element given its metadata.
func (e *Evaluator) structureIncludeAsMember(element Element, conditions []Element) (bool, bool) {
	// A condition that tests only the metaclass reads no metadata, which a library element may not give.
	metadata := candidateMetadata(sync.OnceValues(func() ([]Element, bool) {
		return e.structureMetadataFeatures(element)
	}))
	for _, condition := range conditions {
		value, ok := e.structureFilterBoolean(condition, element, metadata)
		if !ok {
			return false, false
		}
		if value.kind != filterValueBoolean || !value.boolean {
			return false, true
		}
	}
	return true, true
}

// structureMetadataFeatures lists the metadata features of element's ownedAnnotations
// (KerML 8.3.2.1): those it owns, and none an annotation states `about` it.
func (e *Evaluator) structureMetadataFeatures(element Element) ([]Element, bool) {
	if symbol := e.structureLibrarySymbol(element); symbol != nil {
		// A library element's own metadata is not in the structure.
		if e.model == nil || len(e.model.OwnedMetadataOf(symbol)) != 0 {
			return nil, false
		}
		return nil, true
	}
	candidates, ok := e.structureOwnedMetadataFeatures(element)
	if !ok {
		return nil, false
	}
	// A prefix on an element that is no namespace is an Annotation the element owns.
	annotations, ok := e.Property(element, "Element", "ownedAnnotation")
	if !ok {
		return nil, false
	}
	key := e.structureFeatureKey(element)
	for _, annotation := range annotations.Values {
		// An annotating element owns the Annotation of its `about` clause, which is not about it.
		annotated, ok := e.Property(annotation.Element, "Annotation", "annotatedElement")
		if !ok {
			return nil, false
		}
		// An `about` that names nothing leaves the Annotation about no element.
		if annotated.Kind == NullValue {
			continue
		}
		if annotated.Kind != ElementValue {
			return nil, false
		}
		if e.structureFeatureKey(annotated.Element) != key {
			continue
		}
		annotating, ok := e.Property(annotation.Element, "Annotation", "annotatingElement")
		if !ok || annotating.Kind != ElementValue {
			return nil, false
		}
		isMetadata, known := e.isMetaclass(annotating.Element, "MetadataFeature")
		if !known {
			return nil, false
		}
		if isMetadata && !slices.ContainsFunc(candidates, func(c Element) bool {
			return e.structureFeatureKey(c) == e.structureFeatureKey(annotating.Element)
		}) {
			candidates = append(candidates, annotating.Element)
		}
	}
	return candidates, true
}

// structureOwnedMetadataFeatures lists the metadata features element owns that annotate
// it, written as a prefix or in its body with no `about`.
func (e *Evaluator) structureOwnedMetadataFeatures(element Element) ([]Element, bool) {
	if !e.structureKnows(element) {
		return nil, false
	}
	owned, handled, ok := e.structureOwnedFilter(element, "OwningMembership", true)
	if !handled || !ok {
		return nil, false
	}
	var candidates []Element
	key := e.structureFeatureKey(element)
	for _, membership := range owned.Values {
		members, ok := e.structureMembershipMembers(Element{Membership: membership.Membership, IsMembership: true})
		if !ok {
			return nil, false
		}
		for _, member := range members {
			isMetadata, known := e.isMetaclass(member, "MetadataFeature")
			if !known {
				return nil, false
			}
			if !isMetadata {
				continue
			}
			annotated, ok := e.Property(member, "AnnotatingElement", "annotatedElement")
			if !ok {
				return nil, false
			}
			for _, value := range annotated.Values {
				if value.Kind == ElementValue && e.structureFeatureKey(value.Element) == key {
					candidates = append(candidates, member)
				}
			}
		}
	}
	return candidates, true
}

// structureOperandExpressions lists the expressions an operator expression binds its
// input parameters to, in parameter order, read from the stated parameter feature values.
func (e *Evaluator) structureOperandExpressions(expression Element) ([]Element, bool) {
	parameters, handled, ok := e.structureOwnedFilter(expression, "ParameterMembership", true)
	if !handled || !ok {
		return nil, false
	}
	var operands []Element
	for _, parameter := range parameters.Values {
		handle := Element{Membership: parameter.Membership, IsMembership: true}
		if result, known := e.isMetaclass(handle, "ReturnParameterMembership"); !known {
			return nil, false
		} else if result {
			continue
		}
		features, ok := e.structureMembershipMembers(handle)
		if !ok || len(features) != 1 {
			return nil, false
		}
		values, handled, ok := e.structureOwnedFilter(features[0], "FeatureValue", true)
		if !handled || !ok || len(values.Values) > 1 {
			return nil, false
		}
		if len(values.Values) == 0 {
			continue
		}
		bound, ok := e.structureMembershipMembers(Element{Membership: values.Values[0].Membership, IsMembership: true})
		if !ok || len(bound) != 1 {
			return nil, false
		}
		operands = append(operands, bound[0])
	}
	return operands, true
}

// structureMetadataClassified evaluates `@T` for element: metadata annotating it is typed
// by T or a specialization, or T is a metaclass of the abstract syntax element instantiates.
func (e *Evaluator) structureMetadataClassified(test, element Element, metadata candidateMetadata) (bool, bool) {
	tested, ok := e.structureTypeArgument(test)
	if !ok {
		return false, false
	}
	if symbol := e.reflectiveMetaclass(tested); symbol != nil {
		return e.isMetaclass(element, symbol.Name)
	}
	target := e.structureFeatureKey(tested)
	if e.structureLibrarySymbol(tested) != nil {
		// The last of the metadata is an instance of the element's metaclass (KerML 8.4.4.9.7),
		// which specializes library types such as Metaobjects::Metaobject.
		if conforms, ok := e.structureMetaclassConforms(element, target); !ok || conforms {
			return conforms, ok
		}
	}
	features, ok := metadata()
	if !ok {
		return false, false
	}
	for _, feature := range features {
		conforms, ok := e.structureMetadataConforms(feature, target)
		if !ok || conforms {
			return conforms, ok
		}
	}
	return false, true
}

// structureMetaclassConforms reports whether the reflective metaclass of element is target
// or specializes it.
func (e *Evaluator) structureMetaclassConforms(element Element, target ElementKey) (bool, bool) {
	name, ok := e.metaclassName(element)
	if !ok || e.model == nil {
		return false, false
	}
	if declared, renamed := kermlTypeUsageMetaclasses[name]; renamed {
		name = declared
	}
	metaclass := e.model.Metaclass(name)
	if metaclass == nil {
		return false, false
	}
	return e.structureConformsTo(ElementOf(metaclass), target, map[ElementKey]bool{})
}

// structureMetadataConforms reports whether a type of the metadata feature is target or
// specializes it.
func (e *Evaluator) structureMetadataConforms(metadata Element, target ElementKey) (bool, bool) {
	types, handled, ok := e.structureFeatureTypes(metadata)
	if !handled || !ok {
		return false, false
	}
	for _, value := range types.Values {
		if value.Kind != ElementValue {
			return false, false
		}
		conforms, ok := e.structureConformsTo(value.Element, target, map[ElementKey]bool{})
		if !ok || conforms {
			return conforms, ok
		}
	}
	return false, true
}

// structureConformsTo reports whether element is target or specializes it, directly or not.
func (e *Evaluator) structureConformsTo(element Element, target ElementKey, visited map[ElementKey]bool) (bool, bool) {
	return e.structureConformsThrough(element, target, visited, e.structureOwnedSupertypes)
}

// structureConformsThrough is structureConformsTo over the supertypes the caller reads
// for a type in the structure.
func (e *Evaluator) structureConformsThrough(
	element Element, target ElementKey, visited map[ElementKey]bool, supertypes func(Element) ([]Element, bool),
) (bool, bool) {
	key := e.structureFeatureKey(element)
	if key == target {
		return true, true
	}
	if visited[key] {
		return false, true
	}
	visited[key] = true
	if symbol := e.structureLibrarySymbol(element); symbol != nil {
		// The structure has no rows for a library type's specializations; the semantic
		// model states them.
		if e.model == nil || !e.completeSupertypes(symbol) {
			return false, false
		}
		for _, super := range e.model.AllSupertypes(symbol) {
			if ElementOf(super).Key() == target {
				return true, true
			}
		}
		return false, true
	}
	bases, ok := supertypes(element)
	if !ok {
		return false, false
	}
	for _, base := range bases {
		conforms, ok := e.structureConformsThrough(base, target, visited, supertypes)
		if !ok || conforms {
			return conforms, ok
		}
	}
	return false, true
}
