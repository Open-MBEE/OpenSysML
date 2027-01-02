package metaops

func init() {
	// KerML 8.3.4.12.3 MetadataFeature.
	define("MetadataFeature", "evaluateFeature", func(c *call, self Element, a Arguments) []Value {
		base, ok := a.element("baseFeature")
		if !ok {
			return nil
		}
		for _, feature := range c.elements(self, "feature") {
			redefined := c.allRedefinedFeatures(feature)
			if !includes(redefined, base) {
				continue
			}
			for _, valued := range redefined {
				if value, ok := c.valueOf(valued); ok {
					return c.invoke(value, "evaluate", args("target", self))
				}
			}
			return nil
		}
		return nil
	})
	define("MetadataFeature", "isSemantic", func(c *call, self Element, _ Arguments) []Value {
		return c.invoke(self, "specializesFromLibrary", args("libraryTypeName", "Metaobjects::SemanticMetadata"))
	})
	define("MetadataFeature", "isSyntactic", func(c *call, self Element, _ Arguments) []Value {
		return c.invoke(self, "specializesFromLibrary", args("libraryTypeName", "KerML::Element"))
	})
	define("MetadataFeature", "syntaxElement", func(c *call, _ Element, _ Arguments) []Value {
		return c.unsupported("the abstract-syntax element a reflective MetadataFeature represents is not resolved")
	})

	// KerML 8.3.4.13 LibraryPackage and Package.
	define("LibraryPackage", "libraryNamespace", func(_ *call, self Element, _ Arguments) []Value { return one(self) })
	define("Package", "importedMemberships", func(c *call, self Element, a Arguments) []Value {
		var out []Element
		for _, membership := range c.importedMemberships(self, c.elements(self, "ownedImport"), a.elements("excluded")) {
			if member, ok := c.element(membership, "memberElement"); ok && c.meetsConditions(member, c.elements(self, "filterCondition")) {
				out = append(out, membership)
			}
		}
		return valuesOf(out)
	})
	define("Package", "includeAsMember", func(c *call, self Element, a Arguments) []Value {
		element, ok := a.element("element")
		if !ok {
			return c.unsupported("includeAsMember needs an element")
		}
		return flagOf(c.meetsConditions(element, c.elements(self, "filterCondition")))
	})

	// SysML 8.3.6 Usage and ReferenceUsage.
	define("Usage", "namingFeature", usageNamingFeature)
	define("Usage", "referencedFeatureTarget", func(c *call, self Element, _ Arguments) []Value {
		return optional(c.referencedFeatureTarget(self))
	})
	define("ReferenceUsage", "namingFeature", func(c *call, self Element, _ Arguments) []Value {
		if owner, ok := c.element(self, "owningType"); ok && isKind(owner, "TransitionUsage") {
			if second, ok := c.elementOp(owner, "inputParameter", Arguments{"i": integer(2, true)}); ok && second.ID == self.ID {
				return c.invoke(owner, "triggerPayloadParameter", nil)
			}
		}
		return usageNamingFeature(c, self, nil)
	})

	// SysML 8.3.12.3 ConjugatedPortDefinition.
	define("ConjugatedPortDefinition", "effectiveName", func(c *call, self Element, _ Arguments) []Value {
		original, ok := c.element(self, "originalPortDefinition")
		if !ok {
			return nil
		}
		name, ok := c.text(original, "name")
		return text("~"+name, ok)
	})

	// SysML 8.3.17 Actions.
	define("AcceptActionUsage", "isTriggerAction", func(c *call, self Element, _ Arguments) []Value {
		owner, ok := c.element(self, "owningType")
		return flagOf(ok && isKind(owner, "TransitionUsage") && includes(c.elements(owner, "triggerAction"), self))
	})
	define("ActionUsage", "inputParameters", func(c *call, self Element, _ Arguments) []Value {
		return valuesOf(c.inputParameters(self))
	})
	define("ActionUsage", "inputParameter", func(c *call, self Element, a Arguments) []Value {
		return optional(c.inputParameter(self, a.integer("i")))
	})
	define("ActionUsage", "argument", func(c *call, self Element, a Arguments) []Value {
		parameter, ok := c.inputParameter(self, a.integer("i"))
		if !ok {
			return nil
		}
		for _, membership := range selectKind(c.elements(parameter, "ownedMembership"), "FeatureValue") {
			return optional(c.element(membership, "value"))
		}
		return nil
	})
	define("ActionUsage", "isSubactionUsage", func(c *call, self Element, _ Arguments) []Value {
		owner, ok := c.element(self, "owningType")
		if !ok || !c.flag(self, "isComposite") || !isKind(owner, "ActionDefinition") && !isKind(owner, "ActionUsage") {
			return flagOf(false)
		}
		membership, ok := c.element(self, "owningFeatureMembership")
		if !ok || !isKind(membership, "StateSubactionMembership") {
			return flagOf(true)
		}
		kind, _ := c.text(membership, "kind")
		return flagOf(kind == "do")
	})
	define("ControlNode", "multiplicityHasBounds", func(c *call, _ Element, a Arguments) []Value {
		multiplicity, ok := a.element("mult")
		if !ok {
			return flagOf(false)
		}
		lower, upper := a.integer("lower"), a.integer("upper")
		if isKind(multiplicity, "MultiplicityRange") {
			return flagOf(c.hasBounds(multiplicity, lower, upper))
		}
		for _, supertype := range selectKind(c.allSupertypes(multiplicity), "MultiplicityRange") {
			if c.hasBounds(supertype, lower, upper) {
				return flagOf(true)
			}
		}
		return flagOf(false)
	})
	define("PerformActionUsage", "namingFeature", func(c *call, self Element, _ Arguments) []Value {
		if performed, ok := c.element(self, "performedAction"); ok && performed.ID != self.ID {
			return one(performed)
		}
		return usageNamingFeature(c, self, nil)
	})
	define("TriggerInvocationExpression", "instantiatedType", func(c *call, self Element, _ Arguments) []Value {
		function := "Triggers::TriggerAfter"
		switch kind, _ := c.text(self, "kind"); kind {
		case "when":
			function = "Triggers::TriggerWhen"
		case "at":
			function = "Triggers::TriggerAt"
		}
		member, ok := c.globalMember(function)
		return optional(member, ok && isKind(member, "Type"))
	})

	// SysML 8.3.18 States.
	define("StateUsage", "isSubstateUsage", func(c *call, self Element, a Arguments) []Value {
		owner, ok := c.element(self, "owningType")
		if !ok || !c.flag(self, "isComposite") || !isKind(owner, "StateDefinition") && !isKind(owner, "StateUsage") ||
			c.flag(owner, "isParallel") != a.flag("isParallel") {
			return flagOf(false)
		}
		membership, ok := c.element(self, "owningFeatureMembership")
		return flagOf(!ok || !isKind(membership, "StateSubactionMembership"))
	})
	define("TransitionUsage", "sourceFeature", func(c *call, self Element, _ Arguments) []Value {
		for _, membership := range c.elements(self, "ownedMembership") {
			if isKind(membership, "FeatureMembership") {
				continue
			}
			member, ok := c.element(membership, "memberElement")
			if !ok || !isKind(member, "Feature") {
				continue
			}
			if target, ok := c.element(member, "featureTarget"); ok && isKind(target, "ActionUsage") {
				return one(member)
			}
		}
		return nil
	})
	define("TransitionUsage", "triggerPayloadParameter", func(c *call, self Element, _ Arguments) []Value {
		triggers := c.elements(self, "triggerAction")
		if len(triggers) == 0 {
			return nil
		}
		return optional(c.element(triggers[0], "payloadParameter"))
	})

	// SysML 8.3.19-8.3.26: calculations, constraints, renderings and views.
	for _, class := range []string{"CalculationUsage", "ConstraintUsage"} {
		define(class, "modelLevelEvaluable", func(*call, Element, Arguments) []Value { return flagOf(false) })
	}
	define("ConstraintUsage", "namingFeature", func(c *call, self Element, _ Arguments) []Value {
		return c.roleNamingFeature(self, "RequirementConstraintMembership")
	})
	define("RenderingUsage", "namingFeature", func(c *call, self Element, _ Arguments) []Value {
		return c.roleNamingFeature(self, "ViewRenderingMembership")
	})
	define("ViewUsage", "includeAsExposed", func(c *call, self Element, a Arguments) []Value {
		element, ok := a.element("element")
		if !ok {
			return c.unsupported("includeAsExposed needs an element")
		}
		filters := selectKind(c.elements(self, "membership"), "ElementFilterMembership")
		return flagOf(c.meetsConditions(element, c.through(filters, "condition")))
	})
}

func usageNamingFeature(c *call, self Element, _ Arguments) []Value {
	if membership, ok := c.element(self, "owningMembership"); !ok || !isKind(membership, "VariantMembership") {
		return featureNamingFeature(c, self, nil)
	}
	subsetting, ok := c.element(self, "ownedReferenceSubsetting")
	if !ok {
		return nil
	}
	return optional(c.element(subsetting, "referencedFeature"))
}

// referencedFeatureTarget is the featureTarget of the feature the usage's reference subsetting names.
func (c *call) referencedFeatureTarget(self Element) (Element, bool) {
	subsetting, ok := c.element(self, "ownedReferenceSubsetting")
	if !ok {
		return Element{}, false
	}
	referenced, ok := c.element(subsetting, "referencedFeature")
	if !ok {
		return Element{}, false
	}
	return c.element(referenced, "featureTarget")
}

// roleNamingFeature names a usage owned through the role membership after what it references.
func (c *call) roleNamingFeature(self Element, role string) []Value {
	if membership, ok := c.element(self, "owningFeatureMembership"); ok && isKind(membership, role) {
		if _, ok := c.element(self, "ownedReferenceSubsetting"); ok {
			return optional(c.referencedFeatureTarget(self))
		}
	}
	return usageNamingFeature(c, self, nil)
}

func (c *call) inputParameters(self Element) []Element {
	var out []Element
	for _, input := range c.elements(self, "input") {
		if c.ownedBy(input, self) {
			out = append(out, input)
		}
	}
	return out
}

func (c *call) inputParameter(self Element, i int64) (Element, bool) {
	parameters := c.inputParameters(self)
	if i < 1 || int64(len(parameters)) < i {
		return Element{}, false
	}
	return parameters[i-1], true
}

// meetsConditions reports whether the element meets every filter condition: as the model checks them
// where it can (ConditionModel), else by checkCondition over the metadata annotating the element.
func (c *call) meetsConditions(element Element, conditions []Element) bool {
	if len(conditions) == 0 || c.err != nil {
		return c.err == nil
	}
	if model, ok := c.model.(ConditionModel); ok {
		met, err := model.MeetsConditions(element, conditions)
		if err != nil {
			c.unsupported("the filter conditions are not evaluated for %s: %v", describe(element), err)
		}
		return met
	}
	metadata := selectKind(c.through(c.elements(element, "ownedAnnotation"), "annotatingElement"), "MetadataFeature")
	for _, condition := range conditions {
		met := false
		for _, feature := range metadata {
			if c.flagOp(condition, "checkCondition", args("target", feature)) {
				met = true
				break
			}
		}
		if !met {
			return false
		}
	}
	return true
}
