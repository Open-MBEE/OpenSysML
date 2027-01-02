package metaops

const librarySelf = "Base::Anything::self"

// unbounded is the value an UnlimitedNatural `*` is written as.
const unbounded = -1

func init() {
	// KerML 8.3.4.8.3 Expression.
	define("Expression", "checkCondition", func(c *call, self Element, a Arguments) []Value {
		results := c.elementsOp(self, "evaluate", args("target", a["target"]))
		if len(results) != 1 || !isKind(results[0], "LiteralBoolean") {
			return flagOf(false)
		}
		return flagOf(c.flag(results[0], "value"))
	})
	define("Expression", "evaluate", func(c *call, self Element, a Arguments) []Value {
		for _, membership := range selectKind(c.elements(self, "ownedFeatureMembership"), "ResultExpressionMembership") {
			if result, ok := c.element(membership, "ownedResultExpression"); ok {
				return c.invoke(result, "evaluate", a)
			}
		}
		return nil
	})
	define("Expression", "modelLevelEvaluable", func(c *call, self Element, a Arguments) []Value {
		for _, specialization := range c.elements(self, "ownedSpecialization") {
			if !c.flag(specialization, "isImplied") {
				return flagOf(false)
			}
		}
		result, hasResult := c.element(self, "result")
		for _, feature := range c.elements(self, "ownedFeature") {
			direction, _ := c.textOp(self, "directionOf", args("feature", feature))
			_, valued := c.valueOf(feature)
			if (direction == directionIn || hasResult && feature.ID == result.ID) &&
				len(c.elements(feature, "ownedFeature")) == 0 && !valued {
				continue
			}
			membership, ok := c.element(feature, "owningFeatureMembership")
			if ok && isKind(membership, "ResultExpressionMembership") && isKind(feature, "Expression") &&
				c.flagOp(feature, "modelLevelEvaluable", a) {
				continue
			}
			return flagOf(false)
		}
		return flagOf(true)
	})

	// KerML 8.3.4.8: the kinds of Expression that redefine the operations.
	define("ConstructorExpression", "modelLevelEvaluable", func(c *call, self Element, a Arguments) []Value {
		return flagOf(c.argumentsEvaluable(self, a))
	})
	define("InvocationExpression", "modelLevelEvaluable", func(c *call, self Element, a Arguments) []Value {
		function, ok := c.element(self, "function")
		return flagOf(c.argumentsEvaluable(self, a) && ok && c.flag(function, "isModelLevelEvaluable"))
	})
	define("InvocationExpression", "evaluate", func(c *call, self Element, _ Arguments) []Value {
		return c.unsupported("applying the function of an %s at model level is not evaluated", self.Metaclass)
	})
	for _, class := range []string{"LiteralExpression", "NullExpression", "MetadataAccessExpression"} {
		define(class, "modelLevelEvaluable", func(*call, Element, Arguments) []Value { return flagOf(true) })
	}
	define("LiteralExpression", "evaluate", func(_ *call, self Element, _ Arguments) []Value { return one(self) })
	define("NullExpression", "evaluate", func(*call, Element, Arguments) []Value { return nil })
	define("MetadataAccessExpression", "metaclassFeature", func(c *call, _ Element, _ Arguments) []Value {
		return c.unsupported("the MetadataFeature reflecting an element's metaclass is not an element of the model")
	})
	define("MetadataAccessExpression", "evaluate", func(c *call, self Element, _ Arguments) []Value {
		return c.invoke(self, "metaclassFeature", nil)
	})
	define("FeatureChainExpression", "sourceTargetFeature", func(c *call, self Element, _ Arguments) []Value {
		for _, feature := range c.elements(self, "ownedFeature") {
			if direction, _ := c.text(feature, "direction"); direction == directionIn {
				owned := c.elements(feature, "ownedFeature")
				if len(owned) == 0 {
					return nil
				}
				return one(owned[0])
			}
		}
		return nil
	})
	define("FeatureReferenceExpression", "evaluate", func(c *call, self Element, a Arguments) []Value {
		target, ok := a.element("target")
		referent, hasReferent := c.element(self, "referent")
		if !ok || !hasReferent || !isKind(target, "Type") {
			return nil
		}
		value, valued := Element{}, false
		redefining := false
		for _, feature := range c.elements(target, "feature") {
			if includes(c.allRedefinedFeatures(feature), referent) {
				redefining = true
				if value, valued = c.valueOf(feature); valued {
					break
				}
			}
		}
		if !redefining && len(c.elements(referent, "featuringType")) == 0 {
			value, valued = c.valueOf(referent)
		}
		switch {
		case valued:
			return c.invoke(value, "evaluate", a)
		case !isKind(referent, "Expression"):
			return one(referent)
		}
		return nil
	})
	define("FeatureReferenceExpression", "modelLevelEvaluable", func(c *call, self Element, a Arguments) []Value {
		referent, ok := c.element(self, "referent")
		if !ok {
			return flagOf(false)
		}
		if self, ok := c.globalMember(librarySelf); ok && c.specializes(referent, self) {
			return flagOf(true)
		}
		visited := a.elements("visited")
		if includes(visited, referent) {
			return flagOf(false)
		}
		visiting := args("visited", union(visited, []Element{referent}))
		if isKind(referent, "Expression") && c.flagOp(referent, "modelLevelEvaluable", visiting) {
			return flagOf(true)
		}
		if owner, ok := c.element(referent, "owningType"); ok && (isKind(owner, "Metaclass") || isKind(owner, "MetadataFeature")) {
			return flagOf(true)
		}
		if len(c.elements(referent, "featuringType")) > 0 {
			return flagOf(false)
		}
		value, valued := c.valueOf(referent)
		return flagOf(!valued || c.flagOp(value, "modelLevelEvaluable", visiting))
	})
	define("InstantiationExpression", "instantiatedType", func(c *call, self Element, _ Arguments) []Value {
		for _, membership := range c.elements(self, "ownedMembership") {
			if isKind(membership, "FeatureMembership") {
				continue
			}
			if member, ok := c.element(membership, "memberElement"); ok && isKind(member, "Type") {
				return one(member)
			}
			return nil
		}
		return nil
	})
	define("OperatorExpression", "instantiatedType", func(c *call, self Element, _ Arguments) []Value {
		operator, ok := c.text(self, "operator")
		if !ok {
			return nil
		}
		for _, library := range []string{"BaseFunctions", "DataFunctions", "ControlFunctions"} {
			if function, ok := c.globalMember(library + "::'" + operator + "'"); ok && isKind(function, "Type") {
				return one(function)
			}
		}
		return nil
	})

	// KerML 8.3.4.11.2 MultiplicityRange.
	define("MultiplicityRange", "valueOf", func(c *call, self Element, a Arguments) []Value {
		bound, ok := a.element("bound")
		if !ok {
			return nil
		}
		return integer(c.boundValue(self, bound))
	})
	define("MultiplicityRange", "hasBounds", func(c *call, self Element, a Arguments) []Value {
		return flagOf(c.hasBounds(self, a.integer("lower"), a.integer("upper")))
	})
}

func integer(value int64, ok bool) []Value {
	if !ok {
		return nil
	}
	return []Value{{Kind: IntegerKind, Integer: value}}
}

func (c *call) argumentsEvaluable(self Element, a Arguments) bool {
	for _, argument := range c.elements(self, "argument") {
		if !c.flagOp(argument, "modelLevelEvaluable", a) {
			return false
		}
	}
	return true
}

// valueOf is the value Expression of the FeatureValue the feature owns.
func (c *call) valueOf(feature Element) (Element, bool) {
	for _, valuation := range selectKind(c.elements(feature, "ownedMembership"), "FeatureValue") {
		return c.element(valuation, "value")
	}
	return Element{}, false
}

// boundValue is MultiplicityRange::valueOf: the bound as an UnlimitedNatural, false for null.
func (c *call) boundValue(self, bound Element) (int64, bool) {
	if !c.flag(bound, "isModelLevelEvaluable") {
		return 0, false
	}
	owner, ok := c.element(self, "owningType")
	var target []Value
	if ok {
		target = one(owner)
	}
	results := c.elementsOp(bound, "evaluate", Arguments{"target": target})
	if len(results) != 1 {
		return 0, false
	}
	switch {
	case isKind(results[0], "LiteralInfinity"):
		return unbounded, true
	case isKind(results[0], "LiteralInteger"):
		values := c.get(results[0], "value")
		if len(values) == 1 && values[0].Kind == IntegerKind && values[0].Integer >= 0 {
			return values[0].Integer, true
		}
	}
	return 0, false
}

func (c *call) hasBounds(self Element, lower, upper int64) bool {
	upperBound, ok := c.element(self, "upperBound")
	if !ok {
		return false
	}
	if value, ok := c.boundValue(self, upperBound); !ok || value != upper {
		return false
	}
	if lowerBound, ok := c.element(self, "lowerBound"); ok {
		if value, ok := c.boundValue(self, lowerBound); ok {
			return value == lower
		}
	}
	return lower == upper || lower == 0 && upper == unbounded
}
