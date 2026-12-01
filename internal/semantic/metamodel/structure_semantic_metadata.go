package metamodel

// The library metaclass whose specializations make an annotated element specialize
// their baseType, and the feature that names it (KerML 9.2.16, SysML v2 7.27.3).
const (
	semanticMetadataFQN = "Metaobjects::SemanticMetadata"
	semanticBaseTypeFQN = semanticMetadataFQN + "::baseType"
)

// semanticMetadataWalk is one derivation of implied bases: the depth of each type being
// answered, and the shallowest of them a nested question came back to.
type semanticMetadataWalk struct {
	active map[ElementKey]int
	cut    int
}

// noSemanticMetadataCut is the cut of a walk that came back to no type being answered.
const noSemanticMetadataCut = int(^uint(0) >> 1)

// structureSemanticMetadataBases lists what the semantic metadata a type owns makes it
// specialize with no relationship stated (SysML v2 7.27.3).
func (e *Evaluator) structureSemanticMetadataBases(element Element) ([]Element, bool) {
	return e.structureSemanticMetadataBasesWithin(element, &semanticMetadataWalk{
		active: map[ElementKey]int{}, cut: noSemanticMetadataCut,
	})
}

// structureSemanticMetadataBasesWithin answers while the types active in walk are being
// answered: one of them implies nothing more. An answer that came back to no type above
// its own is kept, so a chain of metadata types is derived once a type, not once a path.
func (e *Evaluator) structureSemanticMetadataBasesWithin(element Element, walk *semanticMetadataWalk) ([]Element, bool) {
	if element.IsMembership || e.resolver == nil || e.resolver.Index() == nil ||
		!e.structureKnows(element) || e.structureLibrarySymbol(element) != nil {
		return nil, true
	}
	if isType, known := e.isMetaclass(element, "Type"); !known || !isType {
		return nil, known
	}
	metadata, ok := e.structureOwnedMetadataFeatures(element)
	if !ok || len(metadata) == 0 {
		return nil, ok
	}
	self := e.structureFeatureKey(element)
	if depth, answering := walk.active[self]; answering {
		walk.cut = min(walk.cut, depth)
		return nil, true
	}
	e.mu.Lock()
	entry, done := e.structureSemanticBases[self]
	e.mu.Unlock()
	if done {
		return entry.elements, entry.ok
	}
	depth, outer := len(walk.active), walk.cut
	walk.active[self], walk.cut = depth, noSemanticMetadataCut
	bases, ok := e.computeStructureSemanticMetadataBases(element, self, metadata, walk)
	delete(walk.active, self)
	if walk.cut >= depth {
		e.mu.Lock()
		e.structureSemanticBases[self] = structureElementsCacheEntry{elements: bases, ok: ok}
		e.mu.Unlock()
		walk.cut = outer
	} else {
		walk.cut = min(walk.cut, outer)
	}
	return bases, ok
}

func (e *Evaluator) computeStructureSemanticMetadataBases(
	element Element, self ElementKey, metadata []Element, walk *semanticMetadataWalk,
) ([]Element, bool) {
	semantic := e.resolver.Index().LookupQualified(semanticMetadataFQN)
	baseType := e.resolver.Index().LookupQualified(semanticBaseTypeFQN)
	if len(semantic) == 0 || len(baseType) == 0 {
		// Without the standard library no metadata is semantic.
		return nil, true
	}
	isFeature, known := e.isMetaclass(element, "Feature")
	if !known {
		return nil, false
	}
	semanticKey, baseTypeKey := ElementOf(semantic[0]).Key(), ElementOf(baseType[0]).Key()
	var bases []Element
	for _, annotation := range metadata {
		types, handled, ok := e.structureFeatureTypes(annotation)
		if !handled || !ok {
			// An annotation whose type is not resolved is a diagnostic and implies nothing.
			continue
		}
		for _, typ := range types.Values {
			if typ.Kind != ElementValue {
				return nil, false
			}
			base, bound, ok := e.structureSemanticBaseType(typ.Element, element, semanticKey, baseTypeKey, walk)
			if !ok {
				return nil, false
			}
			if !bound {
				continue
			}
			generals, ok := e.structureBaseTypeGenerals(base, isFeature)
			if !ok {
				return nil, false
			}
			for _, general := range generals {
				if e.structureFeatureKey(general) != self {
					bases = append(bases, general)
				}
			}
		}
	}
	return bases, true
}

// structureBaseTypeGenerals is what an annotated definition or usage specializes for a
// baseType: the baseType of its own kind, or for a definition the types of a usage.
func (e *Evaluator) structureBaseTypeGenerals(base Element, annotatedIsFeature bool) ([]Element, bool) {
	baseIsFeature, known := e.isMetaclass(base, "Feature")
	if !known {
		return nil, false
	}
	if annotatedIsFeature == baseIsFeature {
		return []Element{base}, true
	}
	if annotatedIsFeature {
		return nil, true
	}
	types, handled, ok := e.structureFeatureTypes(base)
	if !handled || !ok {
		return nil, false
	}
	var generals []Element
	for _, typ := range types.Values {
		if typ.Kind != ElementValue {
			return nil, false
		}
		if isFeature, known := e.isMetaclass(typ.Element, "Feature"); !known {
			return nil, false
		} else if !isFeature {
			generals = append(generals, typ.Element)
		}
	}
	return generals, true
}

// baseTypeBinder is a metadata type that binds baseType: in the structure by the values
// its redefinitions state, in a library by the type the semantic model reads from them.
type baseTypeBinder struct {
	typ     Element
	values  []Element
	library Element
	bound   bool
}

// structureSemanticBaseType is the type the metadata type def binds baseType to for
// annotated, and whether it is semantic metadata that binds one.
func (e *Evaluator) structureSemanticBaseType(
	def, annotated Element, semantic, baseType ElementKey, walk *semanticMetadataWalk,
) (Element, bool, bool) {
	supertypes := func(typ Element) ([]Element, bool) { return e.structureMetadataSupertypes(typ, walk) }
	conforms, ok := e.structureConformsThrough(def, semantic, map[ElementKey]bool{}, supertypes)
	if !ok || !conforms {
		return Element{}, false, ok
	}
	binders, ok := e.structureBaseTypeBinders(def, baseType, supertypes)
	if !ok {
		return Element{}, false, false
	}
	for at, binder := range binders {
		rebound, ok := e.structureBaseTypeRebound(binders, at, supertypes)
		if !ok {
			return Element{}, false, false
		}
		if rebound {
			continue
		}
		if binder.bound {
			return binder.library, true, true
		}
		for _, value := range binder.values {
			base, found, ok := e.structureBaseTypeValue(value, annotated)
			if !ok || found {
				return base, found, ok
			}
		}
		return Element{}, false, true
	}
	return Element{}, false, true
}

// structureMetadataSupertypes lists what a metadata type in the structure specializes by
// clause and through its own semantic metadata. A type whose bases are being answered
// specializes nothing yet, as in the semantic model, so its annotation by a subtype implies none.
func (e *Evaluator) structureMetadataSupertypes(typ Element, walk *semanticMetadataWalk) ([]Element, bool) {
	if depth, answering := walk.active[e.structureFeatureKey(typ)]; answering {
		walk.cut = min(walk.cut, depth)
		return nil, true
	}
	stated, ok := e.structureSpecializedGeneralTypes(typ)
	if !ok {
		return nil, false
	}
	implied, ok := e.structureSemanticMetadataBasesWithin(typ, walk)
	if !ok {
		return nil, false
	}
	return append(stated[:len(stated):len(stated)], implied...), true
}

// structureBaseTypeBinders lists def, else its nearest supertypes, that bind baseType,
// breadth-first and not looking past a binder.
func (e *Evaluator) structureBaseTypeBinders(
	def Element, baseType ElementKey, supertypes func(Element) ([]Element, bool),
) ([]baseTypeBinder, bool) {
	var binders []baseTypeBinder
	visited := map[ElementKey]bool{}
	for frontier := []Element{def}; len(frontier) > 0; {
		var next []Element
		for _, current := range frontier {
			key := e.structureFeatureKey(current)
			if visited[key] {
				continue
			}
			visited[key] = true
			if symbol := e.structureLibrarySymbol(current); symbol != nil {
				// The semantic model answers for a library type and what it inherits.
				if e.model == nil {
					return nil, false
				}
				if base := e.model.SemanticMetadataBaseType(symbol, nil); base != nil {
					binders = append(binders, baseTypeBinder{typ: current, library: ElementOf(base), bound: true})
				}
				continue
			}
			values, ok := e.structureBaseTypeBindings(current, baseType)
			if !ok {
				return nil, false
			}
			if len(values) != 0 {
				binders = append(binders, baseTypeBinder{typ: current, values: values})
				continue
			}
			bases, ok := supertypes(current)
			if !ok {
				return nil, false
			}
			next = append(next, bases...)
		}
		frontier = next
	}
	return binders, true
}

// structureBaseTypeBindings lists the values the features typ owns bind baseType to.
func (e *Evaluator) structureBaseTypeBindings(typ Element, baseType ElementKey) ([]Element, bool) {
	owned, handled, ok := e.structureOwnedFeatures(typ)
	if !handled || !ok {
		return nil, false
	}
	var bound []Element
	for _, feature := range owned.Values {
		if feature.Kind != ElementValue {
			return nil, false
		}
		redefines, ok := e.structureRedefines(feature.Element, baseType, map[ElementKey]bool{})
		if !ok {
			return nil, false
		}
		if !redefines {
			continue
		}
		values, handled, ok := e.structureOwnedFilter(feature.Element, "FeatureValue", true)
		if !handled || !ok {
			return nil, false
		}
		for _, value := range values.Values {
			expressions, ok := e.structureMembershipMembers(Element{Membership: value.Membership, IsMembership: true})
			if !ok {
				return nil, false
			}
			bound = append(bound, expressions...)
		}
	}
	return bound, true
}

// structureBaseTypeRebound reports whether another of binders specializes the one at
// index at, so its binding replaces that one's.
func (e *Evaluator) structureBaseTypeRebound(
	binders []baseTypeBinder, at int, supertypes func(Element) ([]Element, bool),
) (bool, bool) {
	key := e.structureFeatureKey(binders[at].typ)
	for other, binder := range binders {
		if other == at {
			continue
		}
		conforms, ok := e.structureConformsThrough(binder.typ, key, map[ElementKey]bool{}, supertypes)
		if !ok || conforms {
			return conforms, ok
		}
	}
	return false, true
}

// structureBaseTypeValue is the type a baseType binding names for annotated: a reference,
// the operand of a `meta` or `as` cast, or the branch a conditional on annotatedElement takes.
func (e *Evaluator) structureBaseTypeValue(value, annotated Element) (Element, bool, bool) {
	class, known := e.options.Structure.Metaclass(value)
	if !known {
		return Element{}, false, false
	}
	if class == "OperatorExpression" {
		operator, ok := e.options.Structure.Attribute(value, "operator")
		if !ok || operator.Kind != StringValue {
			return Element{}, false, false
		}
		operands, ok := e.structureOperandExpressions(value)
		if !ok {
			return Element{}, false, false
		}
		switch {
		case operator.String == "if" && len(operands) == 3:
			holds, decided, ok := e.structureAnnotatedElementTest(operands[0], annotated)
			if !ok || !decided {
				return Element{}, false, ok
			}
			if holds {
				return e.structureBaseTypeValue(operands[1], annotated)
			}
			return e.structureBaseTypeValue(operands[2], annotated)
		case (operator.String == "meta" || operator.String == "as") && len(operands) == 1:
			value = operands[0]
			if class, known = e.options.Structure.Metaclass(value); !known {
				return Element{}, false, false
			}
		}
	}
	if class != "FeatureReferenceExpression" {
		return Element{}, false, true
	}
	referent, found, ok := e.structureReferencedElement(value)
	if !ok || !found {
		return Element{}, false, ok
	}
	isType, known := e.isMetaclass(referent, "Type")
	return referent, isType, known
}

// structureReferencedElement is the element a reference expression names, a type as well
// as a feature: the member of its first owned membership that is no FeatureMembership.
func (e *Evaluator) structureReferencedElement(reference Element) (Element, bool, bool) {
	memberships, handled, ok := e.structureOwnedFilter(reference, "Membership", true)
	if !handled || !ok {
		return Element{}, false, false
	}
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			return Element{}, false, false
		}
		membership := MembershipElement(value.Membership)
		if owned, known := e.isMetaclass(membership, "FeatureMembership"); !known {
			return Element{}, false, false
		} else if owned {
			continue
		}
		members, ok := e.structureMembershipMembers(membership)
		if !ok || len(members) == 0 {
			return Element{}, false, false
		}
		return members[0], true, true
	}
	return Element{}, false, true
}

// structureAnnotatedElementTest evaluates `annotatedElement istype T` or `hastype T`
// against the metaclass of annotated, and whether the test is of that form.
func (e *Evaluator) structureAnnotatedElementTest(test, annotated Element) (holds, decided, ok bool) {
	if class, known := e.options.Structure.Metaclass(test); !known || class != "OperatorExpression" {
		return false, false, known
	}
	operator, ok := e.options.Structure.Attribute(test, "operator")
	if !ok || operator.Kind != StringValue {
		return false, false, false
	}
	if operator.String != "istype" && operator.String != "hastype" {
		return false, false, true
	}
	operands, ok := e.structureOperandExpressions(test)
	if !ok {
		return false, false, false
	}
	if len(operands) != 1 {
		return false, false, true
	}
	if class, known := e.options.Structure.Metaclass(operands[0]); !known || class != "FeatureReferenceExpression" {
		return false, false, known
	}
	read, handled, ok := e.structureFeatureReferenceReferent(operands[0])
	if !handled || !ok || read.Kind != ElementValue {
		return false, false, false
	}
	if reads, ok := e.structureIsAnnotatedElement(read.Element, map[ElementKey]bool{}); !ok || !reads {
		return false, false, ok
	}
	tested, ok := e.structureTypeArgument(test)
	if !ok {
		return false, false, false
	}
	metaclass := e.reflectiveMetaclass(tested)
	if metaclass == nil {
		return false, false, true
	}
	if operator.String == "hastype" {
		actual, known := e.options.Structure.Metaclass(annotated)
		return actual == metaclass.Name, known, known
	}
	holds, known := e.isMetaclass(annotated, metaclass.Name)
	return holds, known, known
}

// structureIsAnnotatedElement reports whether feature is the library's annotatedElement
// or a redefinition of it, which a metadata type states to narrow what it annotates.
func (e *Evaluator) structureIsAnnotatedElement(feature Element, visited map[ElementKey]bool) (bool, bool) {
	if symbol := e.structureLibrarySymbol(feature); symbol != nil {
		return symbol.Name == "annotatedElement", true
	}
	key := e.structureFeatureKey(feature)
	if visited[key] {
		return false, true
	}
	visited[key] = true
	redefinitions, handled, ok := e.structureOwnedFilter(feature, "Redefinition", false)
	if !handled || !ok {
		return false, false
	}
	for _, redefinition := range redefinitions.Values {
		redefined, ok := e.relationshipEndpoints(redefinition.Element, "redefinedFeature")
		if !ok {
			return false, false
		}
		for _, value := range redefined {
			if value.Kind != ElementValue {
				return false, false
			}
			if reads, ok := e.structureIsAnnotatedElement(value.Element, visited); !ok || reads {
				return reads, ok
			}
		}
	}
	return false, true
}
