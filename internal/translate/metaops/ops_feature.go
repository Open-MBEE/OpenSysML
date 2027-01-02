package metaops

const (
	libraryAnything   = "Base::Anything"
	libraryOccurrence = "Occurrences::Occurrence"
	librarySnapshots  = "Occurrences::Occurrence::snapshots"
)

func init() {
	// KerML 8.3.3.3.4 Feature.
	define("Feature", "allRedefinedFeatures", func(c *call, self Element, _ Arguments) []Value {
		return valuesOf(c.allRedefinedFeatures(self))
	})
	define("Feature", "asCartesianProduct", func(c *call, self Element, _ Arguments) []Value {
		return valuesOf(c.asCartesianProduct(self, 0))
	})
	define("Feature", "canAccess", func(c *call, self Element, a Arguments) []Value {
		feature, ok := a.element("feature")
		if !ok {
			return flagOf(false)
		}
		return flagOf(c.canAccess(self, feature))
	})
	define("Feature", "directionFor", func(c *call, self Element, a Arguments) []Value {
		typ, ok := a.element("type")
		if !ok {
			return nil
		}
		return c.invoke(typ, "directionOf", args("feature", self))
	})
	define("Feature", "effectiveName", func(c *call, self Element, _ Arguments) []Value {
		return c.effectiveFeatureName(self, "declaredName", "effectiveName")
	})
	define("Feature", "effectiveShortName", func(c *call, self Element, _ Arguments) []Value {
		return c.effectiveFeatureName(self, "declaredShortName", "effectiveShortName")
	})
	define("Feature", "isCartesianProduct", func(c *call, self Element, _ Arguments) []Value {
		return flagOf(c.isCartesianProduct(self, 0))
	})
	define("Feature", "isCompatibleWith", func(c *call, self Element, a Arguments) []Value {
		other, ok := a.element("otherType")
		if !ok {
			return flagOf(false)
		}
		if c.specializes(self, other) {
			return flagOf(true)
		}
		if !isKind(other, "Feature") || len(c.elements(self, "ownedFeature")) > 0 || len(c.elements(other, "ownedFeature")) > 0 {
			return flagOf(false)
		}
		var redefined []Element
		for _, feature := range c.redefinedFeatures(self) {
			redefined = append(redefined, c.allRedefinedFeatures(feature)...)
		}
		shared := false
		theirs := c.allRedefinedFeatures(other)
		for _, feature := range redefined {
			shared = shared || includes(theirs, feature)
		}
		return flagOf(shared && c.canAccess(self, other))
	})
	define("Feature", "isFeaturedWithin", func(c *call, self Element, a Arguments) []Value {
		typ, stated := a.element("type")
		featuring := c.elements(self, "featuringType")
		if !stated {
			anything, ok := c.globalMember(libraryAnything)
			for _, f := range featuring {
				if !ok || f.ID != anything.ID {
					return flagOf(false)
				}
			}
			return flagOf(true)
		}
		all := true
		for _, f := range featuring {
			all = all && c.flagOp(typ, "isCompatibleWith", args("otherType", f))
		}
		if all {
			return flagOf(true)
		}
		if owner, ok := c.element(self, "owningType"); ok && c.flag(self, "isVariable") && c.specializes(typ, owner) {
			return flagOf(true)
		}
		if chain := c.elements(self, "chainingFeature"); len(chain) > 0 && c.flag(chain[0], "isVariable") {
			if owner, ok := c.element(chain[0], "owningType"); ok {
				return flagOf(c.specializes(typ, owner))
			}
		}
		return flagOf(false)
	})
	define("Feature", "isFeaturingType", func(c *call, self Element, a Arguments) []Value {
		typ, stated := a.element("type")
		owner, ok := c.element(self, "owningType")
		if !ok || !stated {
			return flagOf(false)
		}
		if !c.flag(self, "isVariable") {
			return flagOf(typ.ID == owner.ID)
		}
		if occurrence, ok := c.globalMember(libraryOccurrence); ok && occurrence.ID == owner.ID {
			snapshots, ok := c.globalMember(librarySnapshots)
			return flagOf(ok && typ.ID == snapshots.ID)
		}
		return flagOf(isKind(typ, "Feature") && includes(c.elements(typ, "featuringType"), owner) &&
			c.flagOp(typ, "redefinesFromLibrary", args("libraryFeatureName", librarySnapshots)))
	})
	define("Feature", "isOwnedCrossFeature", func(c *call, self Element, _ Arguments) []Value {
		owner, ok := c.element(self, "owningNamespace")
		if !ok || !isKind(owner, "Feature") {
			return flagOf(false)
		}
		cross, ok := c.elementOp(owner, "ownedCrossFeature", nil)
		return flagOf(ok && cross.ID == self.ID)
	})
	define("Feature", "namingFeature", featureNamingFeature)
	define("Feature", "ownedCrossFeature", func(c *call, self Element, _ Arguments) []Value {
		if _, owned := c.element(self, "owningType"); !owned || !c.flag(self, "isEnd") {
			return nil
		}
		for _, member := range selectKind(c.elements(self, "ownedMember"), "Feature") {
			if isKind(member, "Multiplicity") || isKind(member, "MetadataFeature") || isKind(member, "BindingConnector") {
				continue
			}
			membership, ok := c.element(member, "owningMembership")
			if ok && (isKind(membership, "FeatureMembership") || isKind(membership, "FeatureValue")) {
				continue
			}
			return one(member)
		}
		return nil
	})
	define("Feature", "redefines", func(c *call, self Element, a Arguments) []Value {
		redefined, ok := a.element("redefinedFeature")
		return flagOf(ok && includes(c.redefinedFeatures(self), redefined))
	})
	define("Feature", "redefinesFromLibrary", func(c *call, self Element, a Arguments) []Value {
		name, _ := a.text("libraryFeatureName")
		library, ok := c.globalMember(name)
		return flagOf(ok && isKind(library, "Feature") && includes(c.redefinedFeatures(self), library))
	})
	define("Feature", "subsetsChain", func(c *call, self Element, a Arguments) []Value {
		first, hasFirst := a.element("first")
		second, hasSecond := a.element("second")
		if !hasFirst || !hasSecond {
			return flagOf(false)
		}
		for _, supertype := range selectKind(c.allSupertypes(self), "Feature") {
			chain := c.elements(supertype, "chainingFeature")
			if n := len(chain); n >= 2 && chain[n-2].ID == first.ID && chain[n-1].ID == second.ID {
				return flagOf(true)
			}
		}
		return flagOf(false)
	})
	define("Feature", "supertypes", func(c *call, self Element, a Arguments) []Value {
		supertypes := elementsOf(typeSupertypes(c, self, a))
		if target, ok := c.element(self, "featureTarget"); ok && target.ID != self.ID {
			supertypes = union(supertypes, []Element{target})
		}
		return valuesOf(supertypes)
	})
	define("Feature", "typingFeatures", func(c *call, self Element, _ Arguments) []Value {
		if c.flag(self, "isConjugated") {
			conjugator, ok := c.element(self, "ownedConjugator")
			if !ok {
				return nil
			}
			if original, ok := c.element(conjugator, "originalType"); ok && isKind(original, "Feature") {
				return one(original)
			}
			return nil
		}
		var subsetted []Element
		for _, subsetting := range c.elements(self, "ownedSubsetting") {
			if !isKind(subsetting, "CrossSubsetting") {
				subsetted = append(subsetted, c.elements(subsetting, "subsettedFeature")...)
			}
		}
		subsetted = unique(subsetted)
		if chain := c.elements(self, "chainingFeature"); len(chain) > 0 && !includes(subsetted, chain[len(chain)-1]) {
			subsetted = append(subsetted, chain[len(chain)-1])
		}
		return valuesOf(subsetted)
	})

	// KerML 8.3.4.6.4 ParameterMembership and 8.3.4.7.10 ReturnParameterMembership.
	define("ParameterMembership", "parameterDirection", func(*call, Element, Arguments) []Value {
		return enum(directionIn, true)
	})
	define("ReturnParameterMembership", "parameterDirection", func(*call, Element, Arguments) []Value {
		return enum(directionOut, true)
	})
}

func featureNamingFeature(c *call, self Element, _ Arguments) []Value {
	redefinitions := c.elements(self, "ownedRedefinition")
	if len(redefinitions) == 0 {
		return nil
	}
	return optional(c.element(redefinitions[0], "redefinedFeature"))
}

// effectiveFeatureName is the declared name, else the naming feature's effective one.
func (c *call) effectiveFeatureName(self Element, declared, operation string) []Value {
	_, hasName := c.text(self, "declaredName")
	_, hasShort := c.text(self, "declaredShortName")
	if hasName || hasShort {
		return text(c.text(self, declared))
	}
	naming, ok := c.elementOp(self, "namingFeature", nil)
	if !ok {
		return nil
	}
	return c.invoke(naming, operation, nil)
}

// ownedBy reports whether the element's owner is the given one.
func (c *call) ownedBy(element, owner Element) bool {
	have, ok := c.element(element, "owner")
	return ok && have.ID == owner.ID
}

func (c *call) asCartesianProduct(self Element, depth int) []Element {
	if depth > maxDepth {
		c.unsupported("the featuring types nest deeper than %d", maxDepth)
		return nil
	}
	var outer, nested []Element
	for _, t := range c.elements(self, "featuringType") {
		if !c.ownedBy(t, self) {
			outer = append(outer, t)
		} else if isKind(t, "Feature") {
			nested = append(nested, c.asCartesianProduct(t, depth+1)...)
		}
	}
	return union(outer, nested, c.elements(self, "type"))
}

func (c *call) isCartesianProduct(self Element, depth int) bool {
	if depth > maxDepth {
		c.unsupported("the featuring types nest deeper than %d", maxDepth)
		return false
	}
	featuring := c.elements(self, "featuringType")
	if len(c.elements(self, "type")) != 1 || len(featuring) != 1 {
		return false
	}
	if !c.ownedBy(featuring[0], self) {
		return true
	}
	return isKind(featuring[0], "Feature") && c.isCartesianProduct(featuring[0], depth+1)
}

func (c *call) canAccess(self, feature Element) bool {
	anything, hasAnything := c.globalMember(libraryAnything)
	all := c.closure(c.elements(self, "featuringType"), func(t Element) []Element {
		if !isKind(t, "Feature") {
			return nil
		}
		if featuring := c.elements(t, "featuringType"); len(featuring) > 0 || !hasAnything {
			return featuring
		}
		return []Element{anything}
	})
	for _, t := range all {
		if c.flagOp(feature, "isFeaturedWithin", args("type", t)) {
			return true
		}
	}
	return false
}
