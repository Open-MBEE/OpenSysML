package metaops

const (
	directionIn  = "in"
	directionOut = "out"
)

func init() {
	// KerML 8.3.3.1.10 Type.
	define("Type", "allRedefinedFeaturesOf", func(c *call, _ Element, a Arguments) []Value {
		membership, ok := a.element("membership")
		if !ok {
			return nil
		}
		return valuesOf(c.allRedefinedFeaturesOf(membership))
	})
	define("Type", "allSupertypes", func(c *call, self Element, _ Arguments) []Value {
		return valuesOf(c.allSupertypes(self))
	})
	define("Type", "directionOf", func(c *call, self Element, a Arguments) []Value {
		return c.invoke(self, "directionOfExcluding", args("feature", a["feature"]))
	})
	define("Type", "directionOfExcluding", func(c *call, self Element, a Arguments) []Value {
		feature, ok := a.element("feature")
		if !ok {
			return nil
		}
		if owner, ok := c.element(feature, "owningType"); ok && owner.ID == self.ID {
			return enum(c.text(feature, "direction"))
		}
		excluding := union(a.elements("excluded"), []Element{self})
		for _, supertype := range c.supertypes(self, false) {
			if c.excludes(excluding, supertype) {
				continue
			}
			direction, ok := c.textOp(supertype, "directionOfExcluding", args("feature", feature, "excluded", excluding))
			if !ok {
				continue
			}
			if c.flag(self, "isConjugated") {
				switch direction {
				case directionIn:
					direction = directionOut
				case directionOut:
					direction = directionIn
				}
			}
			return enum(direction, true)
		}
		return nil
	})
	define("Type", "inheritableMemberships", func(c *call, self Element, a Arguments) []Value {
		excludingSelf := union(a.elements("excludedTypes"), []Element{self})
		of := args("excludedNamespaces", a["excludedNamespaces"], "excludedTypes", excludingSelf, "excludeImplied", a.flag("excludeImplied"))
		var out []Element
		for _, supertype := range c.supertypes(self, a.flag("excludeImplied")) {
			if !c.excludes(excludingSelf, supertype) {
				out = append(out, c.elementsOp(supertype, "nonPrivateMemberships", of)...)
			}
		}
		return valuesOf(unique(out))
	})
	define("Type", "inheritedMemberships", typeInheritedMemberships)
	define("Type", "isCompatibleWith", func(c *call, self Element, a Arguments) []Value {
		return c.invoke(self, "specializes", args("supertype", a["otherType"]))
	})
	define("Type", "multiplicities", func(c *call, self Element, _ Arguments) []Value {
		if multiplicity, ok := c.element(self, "multiplicity"); ok {
			return one(multiplicity)
		}
		generals := func(t Element) []Element { return c.through(c.elements(t, "ownedSpecialization"), "general") }
		reached := c.closure(generals(self), func(t Element) []Element {
			if _, ok := c.element(t, "multiplicity"); ok {
				return nil
			}
			return generals(t)
		})
		return valuesOf(unique(c.through(reached, "multiplicity")))
	})
	define("Type", "nonPrivateMemberships", func(c *call, self Element, a Arguments) []Value {
		public := c.elementsOp(self, "membershipsOfVisibility",
			Arguments{"visibility": enum(visibilityPublic, true), "excluded": a["excludedNamespaces"]})
		protected := c.elementsOp(self, "membershipsOfVisibility",
			Arguments{"visibility": enum(visibilityProtected, true), "excluded": a["excludedNamespaces"]})
		return valuesOf(union(public, protected, elementsOf(typeInheritedMemberships(c, self, a))))
	})
	define("Type", "removeRedefinedFeatures", func(c *call, self Element, a Arguments) []Value {
		return valuesOf(c.removeRedefinedFeatures(self, a.elements("memberships")))
	})
	define("Type", "specializes", func(c *call, self Element, a Arguments) []Value {
		supertype, ok := a.element("supertype")
		if !ok {
			return flagOf(false)
		}
		return flagOf(c.specializes(self, supertype))
	})
	define("Type", "specializesFromLibrary", func(c *call, self Element, a Arguments) []Value {
		name, _ := a.text("libraryTypeName")
		library, ok := c.globalMember(name)
		return flagOf(ok && isKind(library, "Type") && c.specializes(self, library))
	})
	define("Type", "supertypes", typeSupertypes)
	define("Type", "visibleMemberships", func(c *call, self Element, a Arguments) []Value {
		visible := elementsOf(namespaceVisibleMemberships(c, self, a))
		inherited := c.elementsOp(self, "inheritedMemberships", args(
			"excludedNamespaces", union(a.elements("excluded"), []Element{self}), "excludeImplied", a.flag("isRecursive")))
		for _, membership := range inherited {
			if visibility, _ := c.text(membership, "visibility"); a.flag("includeAll") || visibility == visibilityPublic {
				visible = append(visible, membership)
			}
		}
		return valuesOf(unique(visible))
	})
}

func typeInheritedMemberships(c *call, self Element, a Arguments) []Value {
	return valuesOf(c.removeRedefinedFeatures(self, c.elementsOp(self, "inheritableMemberships", a)))
}

func typeSupertypes(c *call, self Element, a Arguments) []Value {
	if c.flag(self, "isConjugated") {
		conjugator, ok := c.element(self, "ownedConjugator")
		if !ok {
			return nil
		}
		return optional(c.element(conjugator, "originalType"))
	}
	var generals []Element
	for _, specialization := range c.elements(self, "ownedSpecialization") {
		if a.flag("excludeImplied") && c.flag(specialization, "isImplied") {
			continue
		}
		generals = append(generals, c.elements(specialization, "general")...)
	}
	return valuesOf(generals)
}

func (c *call) supertypes(self Element, excludeImplied bool) []Element {
	return c.elementsOp(self, "supertypes", args("excludeImplied", excludeImplied))
}

func (c *call) allSupertypes(self Element) []Element {
	return c.closure([]Element{self}, func(t Element) []Element { return c.supertypes(t, false) })
}

func (c *call) specializes(self, supertype Element) bool {
	for range maxDepth {
		if !c.flag(self, "isConjugated") {
			return includes(c.allSupertypes(self), supertype)
		}
		conjugator, ok := c.element(self, "ownedConjugator")
		if !ok {
			return false
		}
		if self, ok = c.element(conjugator, "originalType"); !ok {
			return false
		}
	}
	c.unsupported("the conjugations of the type chain deeper than %d", maxDepth)
	return false
}

// redefinedFeatures are the features the feature's owned redefinitions name.
func (c *call) redefinedFeatures(feature Element) []Element {
	return c.through(c.elements(feature, "ownedRedefinition"), "redefinedFeature")
}

func (c *call) allRedefinedFeatures(feature Element) []Element {
	return union([]Element{feature}, c.closure(c.redefinedFeatures(feature), c.redefinedFeatures))
}

func (c *call) allRedefinedFeaturesOf(membership Element) []Element {
	member, ok := c.element(membership, "memberElement")
	if !ok || !isKind(member, "Feature") {
		return nil
	}
	return c.allRedefinedFeatures(member)
}

func (c *call) removeRedefinedFeatures(self Element, memberships []Element) []Element {
	redefined := make([][]Element, len(memberships))
	members := make([]Element, len(memberships))
	for i, membership := range memberships {
		redefined[i] = c.allRedefinedFeaturesOf(membership)
		members[i], _ = c.element(membership, "memberElement")
	}
	var owned []Element
	for _, feature := range c.elements(self, "ownedFeature") {
		owned = append(owned, c.redefinedFeatures(feature)...)
	}
	var out []Element
	for i, membership := range memberships {
		hidden := false
		for j := range memberships {
			if j != i && memberships[j].ID != membership.ID && includes(redefined[j], members[i]) {
				hidden = true
				break
			}
		}
		for _, feature := range redefined[i] {
			hidden = hidden || includes(owned, feature)
		}
		if !hidden {
			out = append(out, membership)
		}
	}
	return out
}
