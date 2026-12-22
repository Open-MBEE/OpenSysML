package queryexec

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/suggest"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// rowKey identifies a row for traversal: an element by identity, an object by
// its session identity.
type rowKey struct {
	element symbols.ElementKey
	object  int64
}

func keyOfRow(row Value) rowKey {
	if inst, _, ok := row.Object(); ok {
		return rowKey{object: inst.ID}
	}
	sym, _ := row.Element()
	return rowKey{element: symbols.KeyOf(sym)}
}

// valueSource names the layer that supplied a compared value. Declared values stay
// strict; built-ins, shadows and computed cells may defer when their read allows it.
type valueSource uint8

const (
	sourceModel valueSource = iota
	sourceBuiltin
	sourceColumn
	sourceProjectedModel
	sourceProjectedBuiltin
	sourceShadow
	sourceProjectedShadow
)

// sourcesOf repeats one source for every value of a read.
func sourcesOf(count int, source valueSource) []valueSource {
	out := make([]valueSource, count)
	for i := range out {
		out[i] = source
	}
	return out
}

// ownedRows returns the rows a row owns: the members of an element's scope and the statement
// nodes the scope registers no symbol for, or the objects an object's features hold.
func (e *executor) ownedRows(expression queryplan.Expression, row Value) ([]Value, error) {
	if _, _, ok := row.Object(); ok {
		return e.heldObjects(expression, row)
	}
	sym, _ := row.Element()
	nodes := e.context.Model.StatementNodes(sym)
	owned := make([]*symbols.Symbol, 0, len(nodes))
	scopes := []*symbols.Scope{sym.Scope}
	if body := semantics.BodyScope(sym); body != sym.Scope {
		// A node written as its statement keeps its `#` prefixes in its own scope, ahead of its statement's.
		scopes = append(scopes, body)
	}
	for _, scope := range scopes {
		for _, member := range scope.AllMembers() {
			// A loop shares its scope with its body: the loop owns the variable declared there, the body the rest.
			if owner := e.context.Model.StatementOwner(member); owner != nil && owner != sym {
				continue
			}
			owned = append(owned, member)
		}
	}
	if len(nodes) > 0 {
		// A statement node stands where its statement is written among the body's declared members.
		owned = append(owned, nodes...)
		sort.SliceStable(owned, func(i, j int) bool { return owned[i].DeclSpan.Offset < owned[j].DeclSpan.Offset })
	}
	out := make([]Value, 0, len(owned))
	for _, member := range owned {
		out = append(out, ElementValue(member))
	}
	return out, nil
}

// ownedRelationshipRows returns the rows an element row owns as KerML 8.3.2.1 defines ownership:
// its ownedRelationship, and for a relationship its ownedRelatedElement; an object's held objects.
func (e *executor) ownedRelationshipRows(expression queryplan.Expression, row Value) ([]Value, error) {
	if _, _, ok := row.Object(); ok {
		return e.heldObjects(expression, row)
	}
	sym, _ := row.Element()
	var out []Value
	for _, rel := range e.context.Model.OwnedRelationships(sym) {
		out = append(out, ElementValue(rel))
	}
	if related, ok := e.context.Model.StatedReflectiveElements(sym, "ownedRelatedElement"); ok {
		for _, elem := range related {
			out = append(out, ElementValue(elem))
		}
	}
	return out, nil
}

// relationshipsArgument reads Descendants' relationships flag: false when omitted.
func (e *executor) relationshipsArgument(expression queryplan.Expression) (bool, error) {
	if !hasArgument(expression, "relationships") {
		return false, nil
	}
	return e.booleanArgument(expression, "relationships")
}

// ownerRow returns the row owning a row: the statement node owning an element or the owner of
// its scope, or the object holding an object.
func (e *executor) ownerRow(row Value) (Value, bool) {
	if _, _, ok := row.Object(); ok {
		return e.objectOwner(row)
	}
	sym, _ := row.Element()
	if owner := e.context.Model.StatementOwner(sym); owner != nil {
		return ElementValue(owner), true
	}
	if sym.OwnerScope == nil {
		return Value{}, false
	}
	owner := sym.OwnerScope.Owner()
	if owner == nil {
		return Value{}, false
	}
	return ElementValue(owner), true
}

func (e *executor) evaluateOwned(expression queryplan.Expression) (sequence, error) {
	source, err := e.ownershipArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	var result sequence
	seen := make(map[rowKey]struct{})
	for _, value := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		owned, err := e.ownedRows(expression, value)
		if err != nil {
			return sequence{}, err
		}
		for _, member := range owned {
			key := keyOfRow(member)
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			if err := e.spend(expression); err != nil {
				return sequence{}, err
			}
			seen[key] = struct{}{}
			result.values = append(result.values, member)
		}
	}
	return result, nil
}

// depthLimit is a maxDepth argument: so many levels, or unbounded when the
// argument is null or omitted.
type depthLimit struct {
	bounded bool
	levels  int64
}

// reached reports whether a row at depth is not to be walked past.
func (d depthLimit) reached(depth int64) bool { return d.bounded && depth >= d.levels }

// depthArgument reads an operation's maxDepth: a non-negative integer, or
// unbounded when null or omitted.
func (e *executor) depthArgument(expression queryplan.Expression) (depthLimit, error) {
	if !hasArgument(expression, "maxDepth") {
		return depthLimit{}, nil
	}
	value, err := e.argument(expression, "maxDepth")
	if err != nil {
		return depthLimit{}, err
	}
	switch len(value.values) {
	case 0:
		return depthLimit{}, nil
	case 1:
	default:
		return depthLimit{}, e.invalidArgument(expression, "maxDepth", strconv.Itoa(len(value.values)))
	}
	levels, ok := value.values[0].Integer()
	if !ok || levels < 0 {
		return depthLimit{}, e.invalidArgument(expression, "maxDepth", string(value.values[0].Kind()))
	}
	return depthLimit{bounded: true, levels: levels}, nil
}

func (e *executor) evaluateDescendants(expression queryplan.Expression) (sequence, error) {
	source, err := e.ownershipArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	maxDepth, err := e.depthArgument(expression)
	if err != nil {
		return sequence{}, err
	}
	relationships, err := e.relationshipsArgument(expression)
	if err != nil {
		return sequence{}, err
	}
	owned := e.ownedRows
	if relationships {
		owned = e.ownedRelationshipRows
	}
	type pending struct {
		row   Value
		depth int64
	}
	queue := make([]pending, 0, len(source.values))
	seen := make(map[rowKey]struct{})
	for _, value := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		seen[keyOfRow(value)] = struct{}{}
		queue = append(queue, pending{row: value})
	}
	var result sequence
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if maxDepth.reached(next.depth) {
			continue
		}
		rows, err := owned(expression, next.row)
		if err != nil {
			return sequence{}, err
		}
		for _, member := range rows {
			key := keyOfRow(member)
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			if err := e.spend(expression); err != nil {
				return sequence{}, err
			}
			seen[key] = struct{}{}
			result.values = append(result.values, member)
			queue = append(queue, pending{row: member, depth: next.depth + 1})
		}
	}
	return result, nil
}

func (e *executor) evaluateAncestors(expression queryplan.Expression) (sequence, error) {
	source, err := e.ownershipArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	maxDepth, err := e.depthArgument(expression)
	if err != nil {
		return sequence{}, err
	}
	type pending struct {
		row   Value
		depth int64
	}
	queue := make([]pending, 0, len(source.values))
	seen := make(map[rowKey]struct{})
	for _, value := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		seen[keyOfRow(value)] = struct{}{}
		queue = append(queue, pending{row: value})
	}
	var result sequence
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if maxDepth.reached(next.depth) {
			continue
		}
		owner, ok := e.ownerRow(next.row)
		if !ok {
			continue
		}
		key := keyOfRow(owner)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		if err := e.spend(expression); err != nil {
			return sequence{}, err
		}
		seen[key] = struct{}{}
		result.values = append(result.values, owner)
		queue = append(queue, pending{row: owner, depth: next.depth + 1})
	}
	return result, nil
}

// typeTest is one resolved name WhereType keeps rows conforming to.
type typeTest struct {
	name           string
	target         *symbols.Symbol
	classification string
}

func (e *executor) evaluateWhereType(expression queryplan.Expression) (sequence, error) {
	source, err := e.rowArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	typeNames, err := e.stringsArgument(expression, "type")
	if err != nil {
		return sequence{}, err
	}
	if len(typeNames) == 0 {
		return sequence{}, e.invalidArgument(expression, "type", "0")
	}
	exact := false
	if hasArgument(expression, "exact") {
		if exact, err = e.booleanArgument(expression, "exact"); err != nil {
			return sequence{}, err
		}
	}
	tests := make([]typeTest, len(typeNames))
	matched := make([]bool, len(typeNames))
	for i, typeName := range typeNames {
		tests[i] = typeTest{name: typeName, target: e.resolveType(typeName), classification: typeName}
		if tests[i].target != nil {
			tests[i].classification = symbols.FQNOf(tests[i].target)
		}
	}
	result := filtered(source)
	for i, value := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		for j, test := range tests {
			if (exact && e.valueIsExactly(value, test)) || (!exact && e.valueIsA(value, test)) {
				matched[j] = true
				appendSelected(&result, source, i)
				break
			}
		}
	}
	for j, test := range tests {
		if test.target == nil && !matched[j] && !query.IsMetamodelTypeName(test.name) {
			return sequence{}, &Error{
				Kind:      ErrorUnknownClassification,
				Query:     e.definition.Name(),
				Operation: expression.Operation(),
				Actual:    test.name,
				Origin:    expression.Origin(),
			}
		}
	}
	return result, nil
}

// valueIsA reports whether a row is an object or declaration of the type.
// valueIsExactly is WhereType's exact = true: the row's own metaclass (Model.MetaclassOf, so
// a transition is a TransitionUsage) is the named one, by identity; a type of the model never is.
func (e *executor) valueIsExactly(value Value, test typeTest) bool {
	meta := e.exactMetaclass(test)
	if inst, _, isObject := value.Object(); isObject {
		for _, typ := range objectTypes(inst) {
			if e.isExactly(typ, test, meta) {
				return true
			}
		}
		return false
	}
	sym := value.Declaration()
	return sym != nil && e.isExactly(sym, test, meta)
}

// isExactly: the metaclass reflection derives for sym (a chain Feature, a conjugated port
// definition) decides where the library states it; the kind's @type decides only where it does not.
func (e *executor) isExactly(sym *symbols.Symbol, test typeTest, meta *symbols.Symbol) bool {
	if meta != nil {
		return symbols.SameElement(e.context.Model.MetaclassOf(sym), meta)
	}
	return e.context.Model.MetaclassNameOf(sym) == test.name
}

// exactMetaclass is the metaclass a WhereType name denotes — simple or qualified — and nil
// for a type of the model, which an exact test never keeps.
func (e *executor) exactMetaclass(test typeTest) *symbols.Symbol {
	if test.target == nil {
		return nil
	}
	if meta := e.context.Model.Metaclass(test.target.Name); meta != nil && symbols.SameElement(meta, test.target) {
		return meta
	}
	return nil
}

func (e *executor) valueIsA(value Value, test typeTest) bool {
	if _, _, isObject := value.Object(); isObject {
		return e.objectIsA(value, test.name, test.target)
	}
	sym := value.Declaration()
	if sym == nil {
		return false
	}
	if e.context.Model.MetaclassNameOf(sym) == test.name {
		return true
	}
	return test.target != nil &&
		(e.context.Model.MetaclassConforms(sym, test.classification) ||
			symbols.SameElement(sym, test.target) ||
			e.context.Model.Conforms(sym, test.target))
}

func (e *executor) evaluateWhereMetadata(expression queryplan.Expression) (sequence, error) {
	source, err := e.rowArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	names, err := e.stringsArgument(expression, "metadata")
	if err != nil {
		return sequence{}, err
	}
	if len(names) == 0 {
		return sequence{}, e.invalidArgument(expression, "metadata", "0")
	}
	targets := make([]*symbols.Symbol, len(names))
	for i, name := range names {
		if targets[i] = e.resolveClassification(name); targets[i] == nil {
			return sequence{}, &Error{
				Kind:      ErrorUnknownClassification,
				Query:     e.definition.Name(),
				Operation: expression.Operation(),
				Actual:    name,
				Origin:    expression.Origin(),
			}
		}
	}
	result := filtered(source)
	for i, value := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		sym := value.Declaration()
		for _, annotation := range e.context.Model.AnnotationFactsOf(sym) {
			types := e.context.Index.LookupQualified(annotation.TypeFQN)
			matches := false
			for _, actual := range types {
				for _, target := range targets {
					if symbols.SameElement(actual, target) || e.context.Model.Conforms(actual, target) {
						matches = true
					}
				}
			}
			if matches {
				appendSelected(&result, source, i)
				break
			}
		}
	}
	return result, nil
}

func (e *executor) evaluateWhereName(expression queryplan.Expression) (sequence, error) {
	source, err := e.rowArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	operator, err := e.stringArgument(expression, "operator")
	if err != nil {
		return sequence{}, err
	}
	expected, err := e.stringArgument(expression, "value")
	if err != nil {
		return sequence{}, err
	}
	comparison, compareErr := newTextComparison(operator, expected)
	if compareErr != nil {
		if compareErr != errComparison {
			return sequence{}, e.invalidArgument(expression, "value", expected)
		}
		return sequence{}, e.operatorError(expression, operator)
	}
	result := filtered(source)
	for i, value := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		names, _, nameErr := e.propertyValues(value, query.PropertyName)
		if nameErr != nil {
			return sequence{}, nameErr
		}
		if len(names) == 0 {
			continue
		}
		name, _ := names[0].String()
		match, compareErr := comparison.text(name)
		if compareErr != nil {
			return sequence{}, e.operatorError(expression, operator)
		}
		if match {
			appendSelected(&result, source, i)
		}
	}
	return result, nil
}

func (e *executor) evaluateWhereFeature(expression queryplan.Expression) (sequence, error) {
	source, err := e.rowArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	property, err := e.stringArgument(expression, "feature")
	if err != nil {
		return sequence{}, err
	}
	filter, err := e.newFeatureFilter(expression, property)
	if err != nil {
		return sequence{}, err
	}
	if len(source.values) == 0 {
		return source, nil
	}
	seen := newCandidates()
	columnIndex := projectedColumn(source, property)
	// Operand evidence comes from the query's starting rows, so conjunction
	// term order cannot change an operand's verdict.
	filter.evidence = e.builtinShadowEvidence(source, property, filter.comparison, columnIndex)
	if filter.evidence.interrupted != nil {
		return sequence{}, filter.evidence.interrupted
	}
	result, err := filter.selected(source, columnIndex, seen)
	if err != nil {
		return sequence{}, err
	}
	if filter.known.unknown() {
		if err := e.unknownUnlessDeclared(expression, property, seen); err != nil {
			return sequence{}, err
		}
	}
	if err := joinMissing(filter.missing); err != nil {
		return sequence{}, err
	}
	return result, nil
}

// newFeatureFilter reads the operator, value and tolerance a where-feature filter states.
func (e *executor) newFeatureFilter(expression queryplan.Expression, property string) (*featureFilter, error) {
	operator, err := e.stringArgument(expression, "operator")
	if err != nil {
		return nil, err
	}
	expected, err := e.stringArgument(expression, "value")
	if err != nil {
		return nil, err
	}
	comparison, compareErr := newFeatureComparison(operator, expected)
	if compareErr != nil {
		return nil, e.comparisonError(expression, operator, expected, compareErr)
	}
	tolerate, err := e.tolerateArgument(expression)
	if err != nil {
		return nil, err
	}
	return &featureFilter{e: e, expression: expression, property: property, operator: operator, expected: expected,
		comparison: comparison, tolerate: tolerate}, nil
}

// comparisonError is the query error for an operand a comparison refused: an operator
// that does not apply, else a value that is not one.
func (e *executor) comparisonError(expression queryplan.Expression, operator, expected string, compareErr error) error {
	if compareErr != errComparison {
		return e.invalidArgument(expression, "value", expected)
	}
	return e.operatorError(expression, operator)
}

// featureFilter compares the values a where-feature filter reads with its operand.
type featureFilter struct {
	e                            *executor
	expression                   queryplan.Expression
	property, operator, expected string
	comparison                   comparison
	// tolerate reads a feature a row does not have as absent rather than missing.
	tolerate bool
	evidence builtinShadowEvidence
	// known is how far the rows reached the feature, missing the rows that lack it.
	known   pathEvidence
	missing []*Error
	// columnErr is the first refusal of a computed column's cell; columnComparable
	// reports that some value of the selected column took the operand.
	columnErr        error
	columnComparable bool
}

// selected keeps the rows of source one of whose values satisfies the comparison, noting
// each row read in seen.
func (f *featureFilter) selected(source sequence, columnIndex int, seen *candidates) (sequence, error) {
	e := f.e
	result := filtered(source)
	for i := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		e.note(seen, source.values[i])
		values, origins, err := f.read(source, i, columnIndex)
		if err != nil {
			return sequence{}, err
		}
		match, err := f.matches(values, origins)
		if err != nil {
			return sequence{}, err
		}
		if match {
			appendSelected(&result, source, i)
		}
	}
	if f.columnErr != nil && !f.columnComparable {
		return sequence{}, e.comparisonError(f.expression, f.operator, f.expected, f.columnErr)
	}
	return result, nil
}

// read reads the feature's values on row i and the layer each comes from, noting how far
// the row reached it.
func (f *featureFilter) read(source sequence, i, columnIndex int) ([]Value, []valueSource, error) {
	e := f.e
	values, reach, origins, valueErr := e.featureValues(f.expression, source, i, f.property, columnIndex)
	if valueErr != nil {
		if !f.tolerate || !unserved(valueErr) {
			return nil, nil, valueErr
		}
		// A property the evaluator does not derive is absent, as tolerated.
		values, reach, origins = nil, pathAbsent, nil
	}
	if reach == pathAbsent && !f.tolerate {
		if m := e.missingFeature(f.expression, f.property, source.values[i]); m != nil {
			f.missing = append(f.missing, m)
		}
	}
	f.known.note(reach)
	return values, origins, nil
}

// matches reports whether one of a row's values, each read from the layer origins names,
// satisfies the comparison.
func (f *featureFilter) matches(values []Value, origins []valueSource) (bool, error) {
	for j, actual := range values {
		origin := sourceModel
		if j < len(origins) {
			origin = origins[j]
		}
		match, compareErr := f.e.compareValue(actual, f.comparison)
		if compareErr != nil {
			if err := f.refused(origin, compareErr); err != nil {
				return false, err
			}
			continue
		}
		// Any successful comparison in the selected column shows its
		// operand is valid, whatever layer supplied the value.
		f.columnComparable = true
		if match {
			return true, nil
		}
	}
	return false, nil
}

// refused decides a value the comparison refused: nil where the value's layer excuses it,
// else the query's error.
func (f *featureFilter) refused(origin valueSource, compareErr error) error {
	evidence := f.evidence
	switch {
	case origin == sourceColumn:
		// A computed column is heterogeneous: an incompatible cell
		// does not hide a comparable one, whether it matches or not.
		if f.columnErr == nil {
			f.columnErr = compareErr
		}
		return nil
	case (origin == sourceBuiltin || origin == sourceProjectedBuiltin) && evidence.shadowed && evidence.comparable:
		// A built-in defers only to a shadow that can take the
		// operand; a filtered-out, incompatible shadow cannot.
		return nil
	case (origin == sourceShadow || origin == sourceProjectedShadow) && evidence.comparable:
		// A value read from a feature shadowing a built-in name
		// follows the shadow's operand, whatever the term order.
		return nil
	}
	if compareErr == errComparison && evidenceCanExcuse(origin) && evidence.unavailable != nil {
		// Evidence could not finish reading, so the operand's
		// verdict is not the reason a deferring value failed.
		return evidence.unavailable
	}
	return f.e.comparisonError(f.expression, f.operator, f.expected, compareErr)
}

// terminalProperty is the name a dotted read finally resolves: the property
// whose evaluator kind a comparison may defer to the row.
func terminalProperty(property string) string {
	// A quoted last name is the name it delimits.
	if segments, ok := parsePathSegments(property); ok && len(segments) > 0 {
		return segments[len(segments)-1].Name
	}
	if i := strings.LastIndexByte(property, '.'); i >= 0 {
		return property[i+1:]
	}
	return property
}

// builtinShadowEvidence reports whether a shadowing feature was read and can take
// the operand, from the values the filter reads, not an unused model path.
type builtinShadowEvidence struct {
	shadowed   bool
	comparable bool
	// unavailable is why a preview could not finish reading evidence.
	unavailable error
	// interrupted is a cancellation, which ends the query wherever it surfaced.
	interrupted error
}

// evidenceUnavailable is the typed failure that kept a preview from finishing;
// other read failures leave the operand's own verdict to the filter.
func evidenceUnavailable(err error) error {
	if err != nil && (errors.Is(err, runtime.ErrStepLimitExceeded) ||
		errors.Is(err, runtime.ErrElementLimitExceeded)) {
		return err
	}
	return nil
}

// evidenceCanExcuse reports whether a value's layer may defer to a shadow, so
// an unfinished preview could decide its operand; a literal model feature may not.
func evidenceCanExcuse(origin valueSource) bool {
	switch origin {
	case sourceBuiltin, sourceProjectedBuiltin, sourceShadow, sourceProjectedShadow:
		return true
	default:
		return false
	}
}

func (e *executor) builtinShadowEvidence(source sequence, property string, comparison comparison, columnIndex int) builtinShadowEvidence {
	if _, ok := e.deferredBuiltin(terminalProperty(property)); !ok {
		return builtinShadowEvidence{}
	}
	var evidence builtinShadowEvidence
	noteFailure := func(err error) {
		if errors.Is(err, runtime.ErrInterrupted) {
			if evidence.interrupted == nil {
				evidence.interrupted = err
			}
			return
		}
		if evidence.unavailable == nil {
			evidence.unavailable = evidenceUnavailable(err)
		}
	}
	note := func(values []Value, origins []valueSource) bool {
		for i, value := range values {
			origin := sourceModel
			if i < len(origins) {
				origin = origins[i]
			}
			if origin != sourceShadow && origin != sourceProjectedShadow {
				continue
			}
			evidence.shadowed = true
			if _, err := e.compareValue(value, comparison); err == nil {
				evidence.comparable = true
			}
		}
		return evidence.comparable
	}
	if columnIndex >= 0 {
		// A projected column supplies its own cells, including those of the
		// starting rows: a feature hidden beneath a computed cell is not read.
		for _, cell := range e.startingColumnCells(source, columnIndex, noteFailure) {
			if note(cell.Values(), cell.sources) {
				return evidence
			}
		}
		return evidence
	}
	// Direct reads take evidence from the starting rows, so term order cannot
	// change the verdict; a built-in's own scan is not evidence for itself.
	for _, row := range startingRows(source) {
		values, _, origins, err := e.shadowEvidenceReach(row, property)
		noteFailure(err)
		if err == nil && note(values, origins) {
			return evidence
		}
	}
	return evidence
}

// startingColumnCells supplies one column of a sequence's starting rows,
// leaving an excluded row's other projected properties unread.
func (e *executor) startingColumnCells(source sequence, columnIndex int, noteFailure func(error)) []Cell {
	if source.starting != nil {
		return source.starting.cellsForColumn(e, columnIndex, noteFailure)
	}
	var out []Cell
	for _, cells := range startingCells(source) {
		if columnIndex < len(cells) {
			out = append(out, cells[columnIndex])
		}
	}
	return out
}

// cellsForColumn reuses read cells and asks for missing rows one column at a
// time, so a failing sibling cannot erase this column's evidence.
func (s *startingEvidence) cellsForColumn(e *executor, columnIndex int, noteFailure func(error)) []Cell {
	out := make([]Cell, 0, len(s.rows))
	if s.projection == nil || columnIndex < 0 || columnIndex >= len(s.projection.properties) {
		return out
	}
	q := s.projection
	for i, row := range s.rows {
		if i < len(s.cells) && columnIndex < len(s.cells[i]) {
			out = append(out, s.cells[i][columnIndex])
			continue
		}
		cell, err := q.startingCell(row, columnIndex)
		noteFailure(err)
		if err == nil && cell != nil {
			out = append(out, *cell)
		}
	}
	return out
}

// shadowFeatureSource labels a feature read of a shadowable built-in name; a
// literal dotted or explicitly selected feature stays strict.
func (e *executor) shadowFeatureSource(sym *symbols.Symbol, property string) valueSource {
	if e.context.Features[property] {
		return sourceModel
	}
	if _, ok := e.deferredBuiltin(property); !ok {
		return sourceModel
	}
	if _, present, err := e.shadowingFeatureValues(sym, property); err == nil && present {
		return sourceShadow
	}
	return sourceModel
}

// deferredBuiltin names the evaluator property a terminal spelling leaves to
// the row: only an unqualified name the request did not select as a built-in.
func (e *executor) deferredBuiltin(segment string) (string, bool) {
	canonical, ok := query.BuiltinProperty(segment)
	if !ok || query.IsBuiltinAlias(segment) || e.context.Builtins[segment] || e.context.Builtins[canonical] {
		return "", false
	}
	return canonical, true
}

func (e *executor) evaluateOrderBy(expression queryplan.Expression) (sequence, error) {
	source, err := e.rowArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	property, err := e.stringArgument(expression, "property")
	if err != nil {
		return sequence{}, err
	}
	direction, err := e.stringArgument(expression, "direction")
	if err != nil {
		return sequence{}, err
	}
	missing, err := e.stringArgument(expression, "missing")
	if err != nil {
		return sequence{}, err
	}
	multiple, err := e.stringArgument(expression, "multiple")
	if err != nil {
		return sequence{}, err
	}
	if direction != "ascending" && direction != "descending" {
		return sequence{}, e.operatorError(expression, direction)
	}
	if missing != "first" && missing != "last" && missing != "error" {
		return sequence{}, e.operatorError(expression, missing)
	}
	if multiple != "first" && multiple != "last" && multiple != "error" {
		return sequence{}, e.operatorError(expression, multiple)
	}
	if len(source.values) == 0 {
		return source, nil
	}
	type sortable struct {
		value Value
		cells []Cell
		depth int64
		key   Value
		set   bool
	}
	columnIndex := projectedColumn(source, property)
	items := make([]sortable, len(source.values))
	var known pathEvidence
	seen := newCandidates()
	var firstKey Value
	for i, value := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		e.note(seen, value)
		values, reach, _, valueErr := e.featureValues(expression, source, i, property, columnIndex)
		if valueErr != nil {
			if missing == "error" || !unserved(valueErr) {
				return sequence{}, valueErr
			}
			// A property the evaluator does not derive is a missing key.
			values, reach = nil, pathAbsent
		}
		known.note(reach)
		items[i].value = value
		items[i].depth = source.depthAt(i)
		if i < len(source.cells) {
			items[i].cells = cloneCells(source.cells[i])
		}
		switch len(values) {
		case 0:
			if missing == "error" {
				return sequence{}, e.featureError(expression, property, value)
			}
		case 1:
			items[i].key = values[0]
			items[i].set = true
		default:
			if multiple == "error" {
				return sequence{}, e.featureError(expression, property, value)
			}
			index := 0
			if multiple == "last" {
				index = len(values) - 1
			}
			items[i].key = values[index]
			items[i].set = true
		}
		if items[i].set {
			if firstKey.Kind() == "" {
				firstKey = items[i].key
			} else if !e.orderedKeysCompatible(firstKey, items[i].key) {
				return sequence{}, e.invalidOrder(expression, property, firstKey, items[i].key)
			}
		}
	}
	if known.unknown() {
		if err := e.unknownUnlessDeclared(expression, property, seen); err != nil {
			return sequence{}, err
		}
	}
	var sortErr error
	var sortKeys [2]Value
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if left.set != right.set {
			if missing == "first" {
				return !left.set
			}
			return left.set
		}
		if !left.set {
			return false
		}
		comparison, err := e.compareOrdered(left.key, right.key)
		if err != nil {
			sortErr = err
			sortKeys = [2]Value{left.key, right.key}
			return false
		}
		if direction == "descending" {
			comparison = -comparison
		}
		return comparison < 0
	})
	if sortErr != nil {
		return sequence{}, e.invalidOrder(expression, property, sortKeys[0], sortKeys[1])
	}
	result := sequence{
		columns:         append([]Column(nil), source.columns...),
		unfiltered:      source.unfiltered,
		unfilteredCells: source.unfilteredCells,
		starting:        source.starting,
	}
	if len(source.depths) > 0 {
		result.depths = make([]int64, 0, len(items))
	}
	for _, item := range items {
		result.values = append(result.values, item.value)
		result.cells = append(result.cells, item.cells)
		if result.depths != nil {
			result.depths = append(result.depths, item.depth)
		}
	}
	return result, nil
}

// projectedColumn is the index of the projected column named property, or -1;
// a feature naming a projected column reads its cells, so computed and
// relationship-derived columns are filterable and orderable by name.
func projectedColumn(source sequence, property string) int {
	for i, column := range source.columns {
		if column.name == property {
			return i
		}
	}
	return -1
}

// featureValues reads a projected cell when columnIndex names one, else the
// row's property, and reports which layer supplied each value.
func (e *executor) featureValues(
	expression queryplan.Expression,
	source sequence,
	row int,
	property string,
	columnIndex int,
) ([]Value, pathReach, []valueSource, error) {
	if columnIndex >= 0 && row < len(source.cells) {
		cell := source.cells[row][columnIndex]
		values := cell.Values()
		sources := cell.sources
		if len(sources) != len(values) {
			sources = sourcesOf(len(values), sourceProjectedModel)
		}
		return values, pathPresent, sources, nil
	}
	value := source.values[row]
	values, reach, origins, err := e.propertyReachWithSource(value, property)
	if err != nil {
		return nil, pathAbsent, nil, e.unevaluable(expression, property, value, err)
	}
	return values, reach, origins, nil
}

// WildcardProperty among a Project's properties stands for every property the
// source rows could name — those of the element rows' metaclasses the evaluator
// serves, the evaluator's own, the features of the object rows — sorted;
// `path.*` for those of the elements a property path reaches. A column no row
// carries is left out.
const WildcardProperty = "*"

func (e *executor) evaluateProject(expression queryplan.Expression) (sequence, error) {
	source, err := e.rowArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	p, err := e.newProjection(expression)
	if err != nil {
		return sequence{}, err
	}
	if err := p.expandWildcards(source); err != nil {
		return sequence{}, err
	}
	total := len(p.properties) + len(p.computed)
	result := sequence{
		values:     append([]Value(nil), source.values...),
		columns:    make([]Column, total),
		cells:      make([][]Cell, len(source.values)),
		depths:     append([]int64(nil), source.depths...),
		unfiltered: source.unfiltered,
	}
	for i, property := range p.properties {
		result.columns[i] = Column{name: property, origin: expression.Origin()}
	}
	for i, column := range p.computed {
		result.columns[len(p.properties)+i] = Column{name: column.name, origin: column.origin.Origin()}
	}
	for row, value := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		if result.cells[row], err = p.cells(value); err != nil {
			return sequence{}, err
		}
	}
	p.pruneWildcards(&result)
	if len(source.values) > 0 {
		if err := p.checkProperties(); err != nil {
			return sequence{}, err
		}
	}
	// Keep the pre-filter rows for evidence, but do not read a dropped row's
	// features until a later filter asks for the column it compares.
	rows := source.unfiltered
	if rows == nil {
		rows = source.values
	}
	if len(rows) > 0 && len(p.properties) > 0 {
		result.starting = p.startingEvidence(rows, source, result)
	}
	return result, nil
}

// startingEvidence records the columns already read for kept rows; the other
// pre-filter rows are read on demand with fresh bookkeeping.
func (p *projection) startingEvidence(rows []Value, source, result sequence) *startingEvidence {
	q := *p
	q.known = make([]pathEvidence, len(p.properties))
	q.missing = make([][]*Error, len(p.properties))
	q.seen = newCandidates()
	evidence := &startingEvidence{
		rows:       append([]Value(nil), rows...),
		projection: &q,
		cells:      make([][]Cell, len(rows)),
	}
	kept := 0
	for i, row := range rows {
		if kept >= len(source.values) || row != source.values[kept] {
			continue
		}
		if kept < len(result.cells) && len(result.cells[kept]) >= len(p.properties) {
			evidence.cells[i] = append([]Cell(nil), result.cells[kept][:len(p.properties)]...)
		}
		kept++
	}
	return evidence
}

// wildcardPrefix is the path a wildcard property reads through, "" for the
// rows themselves; ok reports a wildcard.
func wildcardPrefix(property string) (prefix string, ok bool) {
	if property == WildcardProperty {
		return "", true
	}
	if prefix, ok := strings.CutSuffix(property, "."+WildcardProperty); ok && prefix != "" {
		return prefix, true
	}
	return "", false
}

// expandWildcards replaces each wildcard among the properties with the
// properties the source rows could name there, in its place, leaving out
// one the properties already list.
func (p *projection) expandWildcards(source sequence) error {
	if !slices.ContainsFunc(p.properties, func(property string) bool { _, ok := wildcardPrefix(property); return ok }) {
		return nil
	}
	listed := map[string]bool{}
	for _, property := range p.properties {
		if _, ok := wildcardPrefix(property); !ok {
			listed[property] = true
		}
	}
	for _, column := range p.computed {
		listed[column.name] = true
	}
	var properties []string
	var wildcard []bool
	for _, property := range p.properties {
		prefix, ok := wildcardPrefix(property)
		if !ok {
			properties = append(properties, property)
			wildcard = append(wildcard, false)
			continue
		}
		seen := newCandidates()
		for _, value := range source.values {
			if prefix == "" {
				p.e.note(seen, value)
				continue
			}
			related, _, err := p.e.relatedElements(value, strings.Split(prefix, "."))
			if err != nil {
				return p.e.unevaluable(p.expression, prefix, value, err)
			}
			for _, value := range related {
				p.e.note(seen, value)
			}
		}
		for _, name := range p.e.names(seen) {
			column := name
			if prefix != "" {
				column = prefix + "." + name
			}
			if listed[column] {
				continue
			}
			listed[column] = true
			properties = append(properties, column)
			wildcard = append(wildcard, true)
		}
	}
	p.properties, p.wildcard = properties, wildcard
	p.known = make([]pathEvidence, len(properties))
	p.missing = make([][]*Error, len(properties))
	return nil
}

// pruneWildcards drops the wildcard columns no row carried, from the result
// and from the projection's own account of its properties.
func (p *projection) pruneWildcards(result *sequence) {
	if p.wildcard == nil {
		return
	}
	total := len(result.columns)
	kept := make([]bool, total)
	var properties []string
	var known []pathEvidence
	var missing [][]*Error
	for i := range total {
		kept[i] = i >= len(p.properties) || !p.wildcard[i] || p.known[i].present
		if kept[i] && i < len(p.properties) {
			properties = append(properties, p.properties[i])
			known = append(known, p.known[i])
			missing = append(missing, p.missing[i])
		}
	}
	if len(properties) == len(p.properties) {
		return
	}
	result.columns = keepIndexed(result.columns, kept)
	for row := range result.cells {
		result.cells[row] = keepIndexed(result.cells[row], kept)
	}
	p.properties, p.known, p.missing = properties, known, missing
}

// keepIndexed is items at the kept indexes, in order.
func keepIndexed[T any](items []T, kept []bool) []T {
	out := make([]T, 0, len(items))
	for i, item := range items {
		if kept[i] {
			out = append(out, item)
		}
	}
	return out
}

// projection is one project operation's columns and what reading its rows
// learnt of them: which properties any row carried and which rows lacked one.
type projection struct {
	e          *executor
	expression queryplan.Expression
	properties []string
	computed   []computedColumn
	tolerate   bool
	// tolerateUnevaluable names the properties whose cell stays empty when a feature cannot be evaluated.
	tolerateUnevaluable map[string]bool
	tracker             *propertyTracker
	known               []pathEvidence
	missing             [][]*Error
	// wildcard marks the properties a wildcard expanded to, which a row may
	// lack and no row need carry.
	wildcard []bool
	// seen is what the rows read could have named, for an unknown
	// property's candidates.
	seen *candidates
}

// newProjection reads the operation's properties and computed columns, at
// least one in all and each named once.
func (e *executor) newProjection(expression queryplan.Expression) (*projection, error) {
	p := &projection{e: e, expression: expression, seen: newCandidates()}
	var err error
	if hasArgument(expression, "properties") {
		if p.properties, err = e.stringsArgument(expression, "properties"); err != nil {
			return nil, err
		}
	}
	if columnsValue, ok := argumentValue(expression, "columns"); ok {
		if p.computed, err = e.computedColumns(expression, columnsValue); err != nil {
			return nil, err
		}
	}
	total := len(p.properties) + len(p.computed)
	if total == 0 {
		return nil, e.invalidArgument(expression, "properties", "empty")
	}
	if p.tolerate, err = e.tolerateArgument(expression); err != nil {
		return nil, err
	}
	if hasArgument(expression, queryplan.ArgumentTolerateUnevaluable) {
		names, err := e.stringsArgument(expression, queryplan.ArgumentTolerateUnevaluable)
		if err != nil {
			return nil, err
		}
		p.tolerateUnevaluable = make(map[string]bool, len(names))
		for _, name := range names {
			p.tolerateUnevaluable[name] = true
		}
	}
	seen := make(map[string]bool, total)
	for _, property := range p.properties {
		seen[property] = true
	}
	for _, column := range p.computed {
		if seen[column.name] {
			return nil, e.invalidArgument(expression, "columns", column.name)
		}
		seen[column.name] = true
	}
	p.tracker = newPropertyTracker()
	p.known = make([]pathEvidence, len(p.properties))
	p.missing = make([][]*Error, len(p.properties))
	return p, nil
}

// cells reads one row's columns, noting the properties it carries and lacks.
func (p *projection) cells(value Value) ([]Cell, error) {
	cells, err := p.propertyCells(value)
	if err != nil {
		return nil, err
	}
	for _, column := range p.computed {
		values, err := p.e.evaluateColumnCell(column, value, p.tracker)
		if err != nil {
			return nil, err
		}
		cells = append(cells, Cell{values: values, sources: sourcesOf(len(values), sourceColumn), origin: value.Origin()})
	}
	return cells, nil
}

// startingCell reads one direct property of a pre-filter row through a probe,
// so a failure leaves only this column absent without erasing its siblings.
func (p *projection) startingCell(value Value, column int) (*Cell, error) {
	if p == nil || column < 0 || column >= len(p.properties) {
		return nil, nil
	}
	property := p.properties[column]
	values, _, readSources, err := p.e.shadowEvidenceReach(value, property)
	if err != nil || len(values) == 0 {
		return nil, err
	}
	sources := make([]valueSource, len(values))
	for i, source := range readSources {
		switch source {
		case sourceBuiltin:
			sources[i] = sourceProjectedBuiltin
		case sourceShadow:
			sources[i] = sourceProjectedShadow
		default:
			sources[i] = sourceProjectedModel
		}
	}
	if len(readSources) != len(values) {
		sources = sourcesOf(len(values), sourceProjectedModel)
	}
	return &Cell{values: values, sources: sources, origin: value.Origin()}, nil
}

// propertyCells reads a row's direct property columns with their filter sources;
// it does not evaluate computed columns, whose hidden features supply no evidence.
func (p *projection) propertyCells(value Value) ([]Cell, error) {
	p.e.note(p.seen, value)
	cells := make([]Cell, len(p.properties))
	for column, property := range p.properties {
		values, reach, readSources, err := p.e.propertyReachWithSource(value, property)
		if err != nil {
			if (p.tolerate || (p.wildcard != nil && p.wildcard[column])) && unserved(err) {
				// A wildcard projects what the evaluator serves; tolerated, an
				// unserved property is an empty cell.
				values, reach, readSources, err = nil, pathAbsent, nil, nil
			} else if p.tolerateUnevaluable[property] && unevaluableFeature(err) {
				values, reach, readSources, err = nil, pathAbsent, nil, nil
			} else {
				return nil, p.e.unevaluable(p.expression, property, value, err)
			}
		}
		if reach == pathAbsent && !p.tolerate && !(p.wildcard != nil && p.wildcard[column]) {
			if m := p.e.missingFeature(p.expression, property, value); m != nil {
				p.missing[column] = append(p.missing[column], m)
			}
		}
		p.known[column].note(reach)
		sources := make([]valueSource, len(values))
		for i, source := range readSources {
			switch source {
			case sourceBuiltin:
				sources[i] = sourceProjectedBuiltin
			case sourceShadow:
				sources[i] = sourceProjectedShadow
			default:
				sources[i] = sourceProjectedModel
			}
		}
		if len(readSources) != len(values) {
			sources = sourcesOf(len(values), sourceProjectedModel)
		}
		cells[column] = Cell{values: values, sources: sources, origin: value.Origin()}
	}
	return cells, nil
}

// unserved reports the path error of a metaclass property the evaluator
// does not derive.
func unserved(err error) bool {
	var failure *Error
	return errors.As(err, &failure) && failure.Kind == ErrorUnservedProperty
}

// unevaluableFeature reports the error of a feature the model declares whose
// value could not be evaluated.
func unevaluableFeature(err error) bool {
	var failure *Error
	return errors.As(err, &failure) && failure.Kind == ErrorUnevaluableFeature
}

// checkProperties reports, once every row is read, a property no row carried
// and no metaclass declares as unknown, then the rows that lacked one.
func (p *projection) checkProperties() error {
	for i, property := range p.properties {
		if p.known[i].unknown() {
			if err := p.e.unknownUnlessDeclared(p.expression, property, p.seen); err != nil {
				return err
			}
		}
	}
	// A property some rows carry and an element row lacks is a path error
	// about that element, unless tolerated; one no row carries is unknown.
	for _, column := range p.missing {
		if err := joinMissing(column); err != nil {
			return err
		}
	}
	if property, missing := p.tracker.missing(); missing {
		return p.e.unknownPropertyAmong(p.expression, property, p.e.names(p.seen))
	}
	return nil
}

// propertyValues reads a property of a row: of the session for an object row,
// of the check, state or trace record for a verdict, state or event row, of
// the model for an element row. A dotted name reads a declared feature of that
// own name first, falling back to the member path.
func (e *executor) propertyValues(row Value, property string) ([]Value, bool, error) {
	values, reach, err := e.propertyReach(row, property)
	return values, reach != pathAbsent, err
}

// propertyReach is propertyValues telling a path the row lacks from one an empty step of it cut short,
// which reads as an empty cell where no property path reaches further.
func (e *executor) propertyReach(row Value, property string) ([]Value, pathReach, error) {
	values, reach, _, err := e.propertyReachWithSource(row, property)
	return values, reach, err
}

// propertyReachWithSource also reports which layer supplied each value, in the
// order the values were read, so a filter can tell a built-in from a feature.
func (e *executor) propertyReachWithSource(row Value, property string) ([]Value, pathReach, []valueSource, error) {
	return e.propertyReachWithSourceMode(row, property, false)
}

// shadowEvidenceReach reports a real read's shadow sources for operand evidence
// without evaluating a built-in; one probe covers every dotted segment it reads.
func (e *executor) shadowEvidenceReach(row Value, property string) (values []Value, reach pathReach, sources []valueSource, err error) {
	read := func() error {
		values, reach, sources, err = e.propertyReachWithSourceMode(row, property, true)
		return err
	}
	if e.context.Runtime == nil {
		err = read()
		return values, reach, sources, err
	}
	err = e.context.Runtime.ProbeEvidence(read)
	return values, reach, sources, err
}

func (e *executor) propertyReachWithSourceMode(row Value, property string, evidence bool) ([]Value, pathReach, []valueSource, error) {
	// A quoted name the evaluator answers itself reads the declared feature first.
	if segments, ok := parsePathSegments(property); ok && len(segments) == 1 && segments[0].Quoted && shadowsEvaluatorProperty(segments[0].Name) {
		values, present, origins, err := e.quotedSegmentValues(row, segments[0].Name, evidence)
		return values, reachOf(present), origins, err
	}
	values, present, origins, err := e.propertyValuesBeforeMemberPathWithSourceMode(row, property, evidence)
	if present || err != nil {
		return values, reachOf(present), origins, err
	}
	sym, isElement := row.Element()
	if !isElement {
		if _, _, isObject := row.Object(); isObject {
			// An object's member path reads the objects its features hold.
			values, present, origins, err = e.propertyPathValuesWithSourceMode(row, property, evidence)
			return values, reachOf(present), origins, err
		}
		return nil, pathAbsent, nil, nil
	}
	reach := pathAbsent
	segments, ok := parseMemberPath(property)
	if ok && len(segments) > 1 {
		var overflow *memberOverflow
		var settled bool
		values, reach, origins, overflow, settled, err = e.memberPathValuesWithSource(sym, segments, evidence)
		if err == nil && overflow != nil {
			err = fmt.Errorf("%s holds %d values, more than its multiplicity admits", property, overflow.count)
		}
		if reach == pathPresent || settled || err != nil {
			return values, reach, origins, err
		}
	}
	values, present, origins, err = e.propertyPathValuesWithSourceMode(row, property, evidence)
	if present || err != nil {
		return values, reachOf(present), origins, err
	}
	return nil, reach, nil, nil
}

// propertyPathSegments reads a dotted path's segments; a path that is no member path splits at every dot.
func propertyPathSegments(property string) []source.PathName {
	if segments, ok := parsePathSegments(property); ok {
		return segments
	}
	var segments []source.PathName
	for _, name := range strings.Split(property, ".") {
		segments = append(segments, source.PathName{Name: name})
	}
	return segments
}

// propertyPathValuesWithSourceMode reads a dotted path of properties from an
// element row: each segment but the last is read as a property holding
// elements, whose own property the next segment names. A segment absent on
// every element it is read of makes the path absent on this row.
func (e *executor) propertyPathValuesWithSourceMode(row Value, property string, evidence bool) ([]Value, bool, []valueSource, error) {
	segments := propertyPathSegments(property)
	if len(segments) < 2 {
		return nil, false, nil, nil
	}
	for _, segment := range segments {
		if segment.Name == "" && !segment.Quoted {
			return nil, false, nil, nil
		}
	}
	current, reached, err := e.relatedSegmentElements(row, segments[:len(segments)-1], evidence)
	if !reached || err != nil {
		return nil, false, nil, err
	}
	var out []Value
	var origins []valueSource
	present := false
	for _, value := range current {
		values, found, sources, err := e.segmentValues(value, segments[len(segments)-1], evidence)
		if err != nil {
			return nil, false, nil, err
		}
		present = present || found
		out = append(out, values...)
		origins = append(origins, sources...)
	}
	return out, present, origins, nil
}

// relatedElements follows the property path's segments from the row to the
// elements or objects it reaches, a reader property naming an element by
// qualified name included; present is false when a segment is a property of
// none of the way.
func (e *executor) relatedElements(row Value, segments []string) ([]Value, bool, error) {
	return e.relatedElementsMode(row, segments, false)
}

func (e *executor) relatedElementsMode(row Value, names []string, evidence bool) ([]Value, bool, error) {
	segments := make([]source.PathName, len(names))
	for i, name := range names {
		segments[i] = source.PathName{Name: name}
	}
	return e.relatedSegmentElements(row, segments, evidence)
}

// relatedSegmentElements follows the segments as relatedElements does, a quoted one read as quotedSegmentValues reads it.
func (e *executor) relatedSegmentElements(row Value, segments []source.PathName, evidence bool) ([]Value, bool, error) {
	current := []Value{row}
	for _, segment := range segments {
		var next []Value
		present := false
		for _, value := range current {
			values, found, _, err := e.segmentValues(value, segment, evidence)
			if err != nil {
				return nil, false, err
			}
			present = present || found
			for _, held := range values {
				if _, _, isObject := held.Object(); isObject {
					next = append(next, held)
				} else if _, ok := held.Element(); ok {
					next = append(next, held)
				} else if name, ok := held.String(); ok {
					if targets := e.context.Index.LookupQualified(name); len(targets) == 1 {
						next = append(next, ElementValue(targets[0]))
					}
				}
			}
		}
		if !present {
			return nil, false, nil
		}
		current = next
	}
	return current, true, nil
}

// reflectiveQueryableValues answers a queryable property of a row the reader does not describe — a
// relationship, implicit or keyword-first, or an expression — from its metaclass; a feature or type keeps the reader's answer.
func (e *executor) reflectiveQueryableValues(sym *symbols.Symbol, property string) ([]Value, error) {
	if sym == nil {
		return nil, nil
	}
	if _, declared := sym.RelationshipDecl(); sym.Implicit == nil && sym.Expr == nil && !declared {
		return nil, nil
	}
	if property == query.PropertyType {
		// The reader classifies by symbol kind, which such a symbol has none of.
		if name := e.metaclassOf(sym); name != "" {
			return []Value{valueAt(StringValue(name), ElementValue(sym).Origin())}, nil
		}
		return nil, nil
	}
	values, _, err := e.reflectiveValues(queryplan.Expression{}, sym, property)
	return values, err
}

func (e *executor) propertyValuesBeforeMemberPathWithSourceMode(row Value, property string, evidence bool) ([]Value, bool, []valueSource, error) {
	if _, _, isObject := row.Object(); isObject {
		return e.objectRowPropertyValues(row, property, evidence)
	}
	if _, isVerdict := row.Verdict(); isVerdict {
		return e.verdictPropertyValuesWithSourceMode(row, property, evidence)
	}
	if _, isState := row.State(); isState {
		return e.statePropertyValuesWithSourceMode(row, property, evidence)
	}
	if _, isEvent := row.Event(); isEvent {
		return e.eventPropertyValuesWithSourceMode(row, property, evidence)
	}
	sym, _ := row.Element()
	if values, present, sources, decided, err := e.builtinNameValues(sym, property, evidence); decided {
		return values, present, sources, err
	}
	if isQueryableProperty(property) && readsAnnotationProperty(sym, property) {
		return e.queryablePropertyValues(row, sym, property)
	}
	if property == PropertyValuation {
		values, err := e.valuationValues(sym)
		return values, true, sourcesOf(len(values), sourceModel), err
	}
	if values, present, err := e.declaredFeatureValues(sym, property); present || err != nil {
		return values, present, sourcesOf(len(values), sourceModel), err
	}
	if values, present, err := e.metadataPathValues(sym, property); present || err != nil {
		return values, present, sourcesOf(len(values), sourceModel), err
	}
	if values, present := e.verifyEndValues(sym, property); present {
		return values, true, sourcesOf(len(values), sourceModel), nil
	}
	values, present, err := e.metaclassPropertyValues(sym, property)
	return values, present, sourcesOf(len(values), sourceModel), err
}

// objectRowPropertyValues reads a property of an object row. An object is no feature: its
// valuation is absent unless it holds a member so named.
func (e *executor) objectRowPropertyValues(row Value, property string, evidence bool) ([]Value, bool, []valueSource, error) {
	values, present, source, err := e.objectPropertyValuesMode(row, property, evidence)
	if !present && err == nil && property == PropertyValuation {
		return nil, true, nil, nil
	}
	return values, present, sourcesOf(len(values), source), err
}

// builtinNameValues reads an element's property named as a built-in when the name decides
// it: explicitly a model feature or the built-in, or a bare name a declared feature takes.
func (e *executor) builtinNameValues(sym *symbols.Symbol, property string, evidence bool) (values []Value, present bool, sources []valueSource, decided bool, err error) {
	builtin, isBuiltin := query.BuiltinProperty(property)
	if !isBuiltin {
		return nil, false, nil, false, nil
	}
	explicitBuiltin := query.IsBuiltinAlias(property) || e.context.Builtins[property]
	explicitFeature := e.context.Features[property]
	if query.IsBuiltinAlias(property) && explicitFeature {
		values, present, err = e.shadowingFeatureValues(sym, builtin)
		return values, present, sourcesOf(len(values), sourceModel), true, err
	}
	if !explicitBuiltin && !explicitFeature {
		if values, present, err = e.shadowingFeatureValues(sym, builtin); present || err != nil {
			return values, present, sourcesOf(len(values), e.shadowFeatureSource(sym, builtin)), true, err
		}
	}
	if explicitFeature || evidence {
		return nil, false, nil, false, nil
	}
	if builtin == query.PropertyIsActive {
		values, present, err = e.stateActivityValues(sym)
	} else {
		values, present, err = e.annotationValues(sym)
	}
	return values, present, sourcesOf(len(values), sourceBuiltin), true, err
}

// queryablePropertyValues reads a queryable property the element's annotations state,
// else the reflective reading of it, typed as the property is.
func (e *executor) queryablePropertyValues(row Value, sym *symbols.Symbol, property string) ([]Value, bool, []valueSource, error) {
	values, present := e.reader.Values(sym, property)
	if property == query.PropertyElementID && e.elementIDErr != nil {
		return nil, true, nil, e.unevaluable(queryplan.Expression{}, property, row, e.elementIDErr)
	}
	if !present {
		values, err := e.reflectiveQueryableValues(sym, property)
		return values, true, sourcesOf(len(values), sourceModel), err
	}
	result := make([]Value, 0, len(values))
	for _, value := range values {
		result = append(result, e.typedPropertyValue(property, value, sym))
	}
	return result, true, sourcesOf(len(result), sourceModel), nil
}

// verifyEndValues reads verifiedRequirement or verifyingCase of a `verify`, whose own metaclass
// declares neither; present only for such a row with the end resolved.
func (e *executor) verifyEndValues(sym *symbols.Symbol, property string) ([]Value, bool) {
	if property != query.PropertyVerifiedRequirement && property != query.PropertyVerifyingCase {
		return nil, false
	}
	ends, ok := e.context.Model.VerifyEndsOf(sym)
	if !ok {
		return nil, false
	}
	end := ends.Case
	if property == query.PropertyVerifiedRequirement {
		end = ends.Requirement
	}
	if end == nil {
		return nil, false
	}
	return reflectiveElementValues(sym, []*symbols.Symbol{end}), true
}

// shadowingFeatureValues reads a model feature named like a built-in property.
// The StateActivity library's isActive is the built-in, not a shadowing feature.
func (e *executor) shadowingFeatureValues(sym *symbols.Symbol, property string) ([]Value, bool, error) {
	if sym == nil || e.context.Model == nil {
		return nil, false, nil
	}
	if member, ok := e.context.Model.LookupMember(sym, property); ok && semantics.IsStateActivity(member) {
		return nil, false, nil
	}
	return e.declaredFeatureValues(sym, property)
}

// declaredFeatureValues reads a declared (non-metadata) feature of a row.
func (e *executor) declaredFeatureValues(sym *symbols.Symbol, property string) ([]Value, bool, error) {
	values, present, err := e.context.Model.DeclaredFeatureValues(sym, property)
	if err != nil {
		return nil, false, err
	}
	if !present {
		return nil, false, nil
	}
	result := make([]Value, 0, len(values))
	for _, value := range values {
		converted, ok := e.filterValue(value, sym)
		if !ok {
			if value.Kind == symbols.FilterValueEmpty {
				continue
			}
			if value.Kind == symbols.FilterValueUnknown {
				if e.valuelessMemberYieldsMetaclassProperty(sym, property) {
					return nil, false, nil
				}
				derived, err := e.derivedFeatureValues(sym, property)
				return derived, true, err
			}
			return nil, true, e.featureError(queryplan.Expression{}, property, ElementValue(sym))
		}
		if quantity, ok := converted.Quantity(); ok {
			held := QuantityHeldAs(quantity, e.context.Model.DeclaredQuantityValueType(sym, property))
			converted = valueAt(held, converted.Origin())
		}
		result = append(result, converted)
	}
	if len(result) == 0 && e.valuelessMemberYieldsMetaclassProperty(sym, property) {
		return nil, false, nil
	}
	return result, true, nil
}

// valuelessMemberYieldsMetaclassProperty reports a metaclass property (Relationship::source)
// sharing its name with a valueless inherited member or owned connector end.
func (e *executor) valuelessMemberYieldsMetaclassProperty(sym *symbols.Symbol, property string) bool {
	if _, ok := e.metaclassPropertyOf(sym, property); !ok {
		return false
	}
	return e.context.Model.ValuelessMemberYields(sym, property)
}

// isAnnotationProperty reports a property of the annotating metaclasses alone
// (Comment::body, Comment::locale, TextualRepresentation::language).
func isAnnotationProperty(property string) bool {
	return property == query.PropertyBody || property == query.PropertyLocale || property == query.PropertyLanguage
}

// readsAnnotationProperty reports whether property is read as query metadata of
// sym: an annotation property only of a comment, doc or rep, so any other
// element reads a declared feature of that name.
func readsAnnotationProperty(sym *symbols.Symbol, property string) bool {
	if !isAnnotationProperty(property) {
		return true
	}
	if sym == nil {
		return false
	}
	switch sym.Kind {
	case symbols.SymbolComment, symbols.SymbolDocumentation, symbols.SymbolTextualRepresentation:
		return true
	}
	return false
}

func isQueryableProperty(property string) bool {
	switch property {
	case query.PropertyID,
		query.PropertyType,
		query.PropertyName,
		query.PropertyDeclaredName,
		query.PropertyShortName,
		query.PropertyDeclaredShortName,
		query.PropertyDocumentation,
		query.PropertyTextualRepresentation,
		query.PropertyBody,
		query.PropertyLocale,
		query.PropertyLanguage,
		query.PropertyQualifiedName,
		query.PropertyOwner,
		query.PropertyElementType,
		query.PropertyGeneral,
		query.PropertyIsAbstract,
		query.PropertyIsIndividual,
		query.PropertyMultiplicityLower,
		query.PropertyMultiplicityUpper,
		query.PropertyElementID,
		query.PropertySymbolKind, query.PropertyIsActive, query.PropertyAnnotations,
		query.PropertyBoundSubject, query.PropertyIsActiveBuiltin, query.PropertyAnnotationsBuiltin:
		return true
	default:
		return false
	}
}

func (e *executor) typedPropertyValue(property, value string, sym *symbols.Symbol) Value {
	var result Value
	switch property {
	case query.PropertyGeneral, query.PropertyBoundSubject:
		// A link to an element prints and links by that element's name.
		if targets := e.context.Index.LookupQualified(value); len(targets) == 1 {
			return valueAt(ElementValue(targets[0]), ElementValue(sym).Origin())
		}
		result = StringValue(value)
	case query.PropertyIsAbstract, query.PropertyIsIndividual:
		boolean, _ := strconv.ParseBool(value)
		result = BooleanValue(boolean)
	case query.PropertyMultiplicityLower, query.PropertyMultiplicityUpper:
		if value == "*" {
			result = Value{kind: ValueInfinity}
		} else {
			integer, _ := strconv.ParseInt(value, 10, 64)
			result = IntegerValue(integer)
		}
	default:
		result = StringValue(value)
	}
	return valueAt(result, ElementValue(sym).Origin())
}

// filterValue converts one bound value to a cell value: a reference to an
// element of the model becomes that element, so the cell prints its name and
// links; a reference the model does not resolve keeps the name as written.
func (e *executor) filterValue(value symbols.FilterValue, sym *symbols.Symbol) (Value, bool) {
	if value.Kind == symbols.FilterValueRef {
		if targets := e.context.Index.LookupQualified(value.RefFQN); len(targets) == 1 {
			return valueAt(ElementValue(targets[0]), ElementValue(sym).Origin()), true
		}
	}
	var result Value
	switch value.Kind {
	case symbols.FilterValueBool:
		result = BooleanValue(value.Bool)
	case symbols.FilterValueInt:
		result = IntegerOf(semantics.FilterInteger(value))
	case symbols.FilterValueRational:
		number, _ := semantics.FilterNumber(value)
		result = RationalOf(number)
	case symbols.FilterValueReal:
		result = RealValue(value.Real)
	case symbols.FilterValueString:
		result = StringValue(value.Str)
	case symbols.FilterValueRef:
		result = StringValue(value.RefFQN)
	case symbols.FilterValueQuantity:
		quantity, ok := semantics.QuantityOf(value)
		if !ok {
			return Value{}, false
		}
		result = QuantityValue(*quantity)
	default:
		return Value{}, false
	}
	return valueAt(result, ElementValue(sym).Origin()), true
}

// The hyphenated spellings of the text operators, accepted beside the camelCase ones.
const (
	opStartsWith = "starts-with"
	opEndsWith   = "ends-with"
)

// comparison is one written comparison, its `matches` pattern compiled once for every row.
type comparison struct {
	operator string
	expected string
	pattern  *regexp.Regexp
}

// newTextComparison reads a comparison of text; errComparison names an operator text does not take.
func newTextComparison(operator, expected string) (comparison, error) {
	c := comparison{operator: operator, expected: expected}
	switch operator {
	case "=", "==", "!=", "<>", "contains", "startsWith", opStartsWith, "endsWith", opEndsWith:
		return c, nil
	case "matches":
		pattern, err := regexp.Compile(expected)
		c.pattern = pattern
		return c, err
	default:
		return c, errComparison
	}
}

// newFeatureComparison reads a comparison of a feature's values, which also takes the ordering operators.
func newFeatureComparison(operator, expected string) (comparison, error) {
	switch operator {
	case "<", "<=", ">", ">=":
		_, err := ParseComparisonNumber(expected)
		return comparison{operator: operator, expected: expected}, err
	default:
		return newTextComparison(operator, expected)
	}
}

// text reports whether actual satisfies the comparison; an ordering operator holds of no text.
func (c comparison) text(actual string) (bool, error) {
	switch c.operator {
	case "=", "==":
		return actual == c.expected, nil
	case "!=", "<>":
		return actual != c.expected, nil
	case "contains":
		return strings.Contains(actual, c.expected), nil
	case "startsWith", opStartsWith:
		return strings.HasPrefix(actual, c.expected), nil
	case "endsWith", opEndsWith:
		return strings.HasSuffix(actual, c.expected), nil
	case "matches":
		return c.pattern.MatchString(actual), nil
	default:
		return false, errComparison
	}
}

var errComparison = &comparisonError{}

type comparisonError struct{}

func (*comparisonError) Error() string { return "unsupported comparison" }

// compareValue compares one value as WhereFeature does: an element by its cell name or,
// when the written value is qualified, its qualified name; an expression by its written text.
func (e *executor) compareValue(actual Value, c comparison) (bool, error) {
	sym, ok := actual.Element()
	// A parameter an action's notation states compares as it reads: as written, or by its name under its action.
	if text, written, stated := e.context.statedParameterText(sym); stated && (written || strings.Contains(c.expected, "::")) {
		return c.text(text)
	}
	if ok && (sym.Expr != nil || !strings.Contains(c.expected, "::")) {
		return c.text(e.valueText(actual))
	}
	return compareValue(actual, c)
}

func compareValue(actual Value, c comparison) (bool, error) {
	switch actual.Kind() {
	case ValueString:
		value, _ := actual.String()
		return c.text(value)
	case ValueBoolean:
		value, _ := actual.Boolean()
		want, err := strconv.ParseBool(c.expected)
		if err != nil {
			return false, err
		}
		switch c.operator {
		case "=", "==":
			return value == want, nil
		case "!=", "<>":
			return value != want, nil
		default:
			return false, errComparison
		}
	case ValueInteger, ValueRational, ValueReal, ValueInfinity:
		want, err := ParseComparisonNumber(c.expected)
		if err != nil {
			return false, err
		}
		return compareOrdinal(compareNumeric(actual, want), c.operator)
	case ValueQuantity:
		// A bare number compares against the magnitude in the quantity's own unit.
		magnitude, _ := actual.Magnitude()
		return compareValue(magnitude, c)
	case ValueElement:
		sym, _ := actual.Element()
		return c.text(symbols.FQNOf(sym))
	case ValueObject:
		// An object compares by the path it is held under.
		_, label, _ := actual.Object()
		return c.text(label)
	default:
		return false, errComparison
	}
}

// ParseComparisonNumber parses a numeric comparison operand, including * for an unbounded upper multiplicity.
func ParseComparisonNumber(text string) (Value, error) {
	if text == "*" {
		return Value{kind: ValueInfinity}, nil
	}
	text = strings.ReplaceAll(text, "_", "")
	if integer, ok := semantics.ParseInteger(text); ok {
		return IntegerOf(integer), nil
	}
	if rational, err := semantics.ParseRational(text, semantics.DefaultMaxIntegerBits); err == nil {
		return numberOf(rational), nil
	}
	realVal, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(realVal) || math.IsInf(realVal, 0) {
		return Value{}, strconv.ErrSyntax
	}
	return RealValue(realVal), nil
}

func compareOrdinal(comparison int, operator string) (bool, error) {
	switch operator {
	case "=", "==":
		return comparison == 0, nil
	case "!=", "<>":
		return comparison != 0, nil
	case "<":
		return comparison < 0, nil
	case "<=":
		return comparison <= 0, nil
	case ">":
		return comparison > 0, nil
	case ">=":
		return comparison >= 0, nil
	default:
		return false, errComparison
	}
}

// compareOrdered orders two keys orderedKeysCompatible admitted; quantities
// compare on the left key's reference, a point on a scale through its anchor.
func (e *executor) compareOrdered(left, right Value) (int, error) {
	if numericKind(left.Kind()) && numericKind(right.Kind()) {
		return compareNumeric(left, right), nil
	}
	if left.Kind() != right.Kind() {
		return strings.Compare(string(left.Kind()), string(right.Kind())), nil
	}
	switch left.Kind() {
	case ValueQuantity:
		l, _ := left.Quantity()
		r, _ := right.Quantity()
		return e.derived.get(e.context).CompareMagnitudes(l, r)
	case ValueString:
		l, _ := left.String()
		r, _ := right.String()
		return strings.Compare(l, r), nil
	case ValueElement:
		l, _ := left.Element()
		r, _ := right.Element()
		return strings.Compare(e.elementText(l), e.elementText(r)), nil
	case ValueObject:
		_, l, _ := left.Object()
		_, r, _ := right.Object()
		return strings.Compare(l, r), nil
	case ValueBoolean:
		l, _ := left.Boolean()
		r, _ := right.Boolean()
		if !l && r {
			return -1, nil
		}
		if l && !r {
			return 1, nil
		}
	}
	return 0, nil
}

func compareNumeric(left, right Value) int {
	if left.Kind() == ValueInfinity {
		if right.Kind() == ValueInfinity {
			return 0
		}
		return 1
	}
	if right.Kind() == ValueInfinity {
		return -1
	}
	if left.exactNumber() && right.exactNumber() {
		return semantics.CompareRat(left.integer, right.integer)
	}
	if left.exactNumber() && right.Kind() == ValueReal {
		r, _ := right.Real()
		return semantics.CompareReal(left.integer, r)
	}
	if left.Kind() == ValueReal && right.exactNumber() {
		l, _ := left.Real()
		return -semantics.CompareReal(right.integer, l)
	}
	switch left.Kind() {
	case ValueReal:
		l, _ := left.Real()
		r, _ := right.Real()
		return compareFloat(l, r)
	}
	return 0
}

func compareFloat(left, right float64) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

// orderedKeysCompatible reports whether two sort keys are comparable: values of
// one kind, numbers of any kind, or quantities the runtime can order.
func (e *executor) orderedKeysCompatible(left, right Value) bool {
	if left.Kind() == ValueQuantity && right.Kind() == ValueQuantity {
		l, _ := left.Quantity()
		r, _ := right.Quantity()
		_, err := e.derived.get(e.context).CompareMagnitudes(l, r)
		return err == nil
	}
	if left.Kind() == right.Kind() {
		return true
	}
	return numericKind(left.Kind()) && numericKind(right.Kind())
}

func numericKind(kind ValueKind) bool {
	return kind == ValueInteger || kind == ValueRational || kind == ValueReal || kind == ValueInfinity
}

// resolveType resolves a type a filter names: a qualified name as the element
// written, a simple name as the metaclass of that name, else as the one element
// of the model bearing it.
func (e *executor) resolveType(name string) *symbols.Symbol {
	if strings.Contains(name, "::") {
		return e.resolveClassification(name)
	}
	if meta := e.context.Model.Metaclass(name); meta != nil {
		return meta
	}
	return e.resolveClassification(name)
}

// resolveClassification names a type by qualified name or by a name unique
// over the model, the spelling WhereType, WhereMetadata and metadata paths share.
func (e *executor) resolveClassification(name string) *symbols.Symbol {
	return e.context.Index.LookupUnique(name)
}

// filtered starts a filter's result, keeping the source's projected columns
// even when no row is selected.
func filtered(source sequence) sequence {
	return sequence{
		columns:         append([]Column(nil), source.columns...),
		unfiltered:      startingRows(source),
		unfilteredCells: source.unfilteredCells,
		starting:        source.starting,
	}
}

// appendSelected appends row index of source to result; once either side
// nests, result keeps a depth for every row, flat rows at 0.
func appendSelected(result *sequence, source sequence, index int) {
	result.values = append(result.values, source.values[index])
	if index < len(source.cells) {
		result.cells = append(result.cells, cloneCells(source.cells[index]))
	}
	if len(source.depths) == 0 && len(result.depths) == 0 {
		return
	}
	for len(result.depths) < len(result.values)-1 {
		result.depths = append(result.depths, 0)
	}
	result.depths = append(result.depths, source.depthAt(index))
	relevel(result.depths)
}

// relevel lowers the last depth so a row whose ancestors a filter dropped
// nests under the row before it: a depth never exceeds the previous one by
// more than a level.
func relevel(depths []int64) {
	last := len(depths) - 1
	var limit int64
	if last > 0 {
		limit = depths[last-1] + 1
	}
	if depths[last] > limit {
		depths[last] = limit
	}
}

// spend takes one visit from the budget, failing once the context is done or the budget is spent.
func (e *executor) spend(expression queryplan.Expression) error {
	if err := e.interrupt.step(); err != nil {
		return err
	}
	if e.budget.remaining <= 0 {
		return e.budgetError(expression)
	}
	e.budget.remaining--
	return nil
}

func (e *executor) budgetError(expression queryplan.Expression) error {
	return &Error{
		Kind:      ErrorVisitBudget,
		Query:     e.definition.Name(),
		Operation: expression.Operation(),
		Origin:    expression.Origin(),
	}
}

func (e *executor) operatorError(expression queryplan.Expression, operator string) error {
	return &Error{
		Kind:      ErrorInvalidOperator,
		Query:     e.definition.Name(),
		Operation: expression.Operation(),
		Actual:    operator,
		Origin:    expression.Origin(),
	}
}

// tolerateArgument reads Project's and WhereFeature's tolerate: by default an
// element lacking the feature is a path error; true keeps the cell empty.
func (e *executor) tolerateArgument(expression queryplan.Expression) (bool, error) {
	if !hasArgument(expression, "tolerate") {
		return false, nil
	}
	return e.booleanArgument(expression, "tolerate")
}

// missingFeature reports a feature the element row lacks, its own features as
// the frontier; nil for a non-element row or a metamodel property every element answers.
func (e *executor) missingFeature(expression queryplan.Expression, property string, row Value) *Error {
	sym, isElement := row.Element()
	name := property
	if segments, ok := parsePathSegments(property); ok && len(segments) == 1 {
		name = segments[0].Name
	}
	if !isElement || sym == nil || strings.Contains(property, "::") ||
		(isQueryableProperty(name) && readsAnnotationProperty(sym, name)) {
		// A metadata path names an annotation the element may simply not carry.
		return nil
	}
	reached, segment, nested := sym, property, ""
	if segments, ok := parseMemberPath(property); ok {
		reached, segment = e.memberPathStop(sym, segments)
		if reached != sym {
			nested = symbols.FQNOf(reached)
		}
	}
	features := e.features(reached)
	names := make([]string, 0, len(features))
	for _, f := range features {
		names = append(names, f.Name)
	}
	return &Error{
		Kind:       ErrorMissingFeature,
		Query:      e.definition.Name(),
		Operation:  expression.Operation(),
		Property:   property,
		Target:     symbols.FQNOf(sym),
		Actual:     nested,
		Candidates: names,
		Origin:     expression.Origin(),
		Outcome: &Outcome{Path: &PathError{Failures: []Failure{{
			Step:     Step{Kind: StepFeature, Argument: segment},
			Expected: "a feature named " + segment + " on the element",
			Frontier: Frontier{At: symbols.FQNOf(reached), element: reached, Features: features, Nearest: first(suggest.Nearest(segment, names))},
		}}}},
	}
}

// joinMissing is the fan-out of a missing feature: one error whose record carries
// every element's failure, the message naming the first element and counting the rest.
func joinMissing(errs []*Error) error {
	if len(errs) == 0 {
		return nil
	}
	head := *errs[0]
	failures := append([]Failure{}, head.Outcome.Path.Failures...)
	for _, other := range errs[1:] {
		failures = append(failures, other.Outcome.Path.Failures...)
		head.Also = append(head.Also, other.Target)
	}
	head.Outcome = &Outcome{Path: &PathError{Failures: failures}}
	return &head
}

// features lists, in name order, the features an element has from the model's own
// declarations (inherited ones included; library ones are noise) with their declared type.
func (e *executor) features(sym *symbols.Symbol) []FeatureRef {
	out := []FeatureRef{}
	for _, member := range e.context.Model.MembersOf(sym) {
		if member == nil || !member.IsFeature() || e.context.Index.IsLibraryDocument(member.DocName) {
			continue
		}
		name := symbols.LastSegment(member.Name)
		if name == "" {
			continue
		}
		ref := FeatureRef{Name: name}
		if types, ok := e.reader.Values(member, query.PropertyType); ok && len(types) > 0 {
			ref.Type = types[0]
		}
		out = append(out, ref)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return slices.CompactFunc(out, func(a, b FeatureRef) bool { return a.Name == b.Name })
}

// unknownPropertyAmong is unknownProperty naming what the rows' metaclasses
// do carry, so the message can offer the nearest.
func (e *executor) unknownPropertyAmong(expression queryplan.Expression, property string, candidates []string) error {
	step := Step{Kind: StepProject, Argument: property}
	if expression.Operation() == queryplan.OperationWhereFeature {
		step.Kind = StepWhereFeature
	}
	frontier := Frontier{Features: make([]FeatureRef, 0, len(candidates))}
	for _, candidate := range candidates {
		frontier.Features = append(frontier.Features, FeatureRef{Name: candidate})
	}
	if nearest := suggest.Nearest(property, candidates); len(nearest) > 0 {
		frontier.Nearest = nearest[0]
	}
	return &Error{
		Kind:       ErrorUnknownProperty,
		Query:      e.definition.Name(),
		Operation:  expression.Operation(),
		Property:   property,
		Origin:     expression.Origin(),
		Candidates: candidates,
		Outcome: &Outcome{Path: &PathError{Failures: []Failure{{
			Step: step, Expected: "a property of the rows", Frontier: frontier,
		}}}},
	}
}

// elementID is the reader's elementId of sym, through the context; a model
// that has none keeps the reason for the read that asked.
func (e *executor) elementID(sym *symbols.Symbol) string {
	if e.context.ElementID == nil {
		return ""
	}
	id, err := e.context.ElementID(sym)
	if err != nil && e.elementIDErr == nil {
		e.elementIDErr = err
	}
	return id
}

// invalidOrder reports sort keys that cannot be ordered; two quantity keys name
// their incommensurable units.
func (e *executor) invalidOrder(expression queryplan.Expression, property string, first, other Value) error {
	err := &Error{
		Kind:      ErrorInvalidOrder,
		Query:     e.definition.Name(),
		Operation: expression.Operation(),
		Property:  property,
		Origin:    expression.Origin(),
	}
	if l, ok := first.Quantity(); ok {
		if r, ok := other.Quantity(); ok {
			err.Expected = l.Unit.String()
			err.Actual = r.Unit.String()
		}
	}
	return err
}

func (e *executor) featureError(expression queryplan.Expression, property string, row Value) error {
	return e.unevaluable(expression, property, row, nil)
}

// unevaluable is featureError carrying the evaluator's reason, when one is known.
func (e *executor) unevaluable(expression queryplan.Expression, property string, row Value, cause error) error {
	var inner *Error
	if errors.As(cause, &inner) && inner.Kind == ErrorUnservedProperty {
		// The gap is the evaluator's, already named; the operation is added.
		inner.Operation = expression.Operation()
		inner.Origin = expression.Origin()
		return inner
	}
	if errors.As(cause, &inner) && inner.Kind == ErrorUnevaluableFeature {
		cause = inner.Cause
	}
	return &Error{
		Kind:      ErrorUnevaluableFeature,
		Query:     e.definition.Name(),
		Operation: expression.Operation(),
		Property:  property,
		Target:    rowTarget(row),
		Origin:    expression.Origin(),
		Cause:     cause,
	}
}

// rowTarget names a row in an error: an element by qualified name, an object
// by the label the session reaches it by, a verdict, state or event by its label.
func rowTarget(row Value) string {
	if _, label, ok := row.Object(); ok {
		return label
	}
	if verdict, ok := row.Verdict(); ok {
		return verdict.Label()
	}
	if state, ok := row.State(); ok {
		return state.Label()
	}
	if event, ok := row.Event(); ok {
		return event.Label()
	}
	sym, _ := row.Element()
	return symbols.FQNOf(sym)
}
