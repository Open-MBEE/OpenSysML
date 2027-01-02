package lower

// FeaturePath is FeaturePath of the syntax the expression was lowered from: the feature it
// names as a dotted path, "" for no expression and for one naming no feature.
func (e *ExprEntry) FeaturePath() string {
	if e == nil {
		return ""
	}
	return FeaturePath(e.Tree)
}
