package queryexec

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// parsePathSegments is the one reading of a dotted path: `.`-joined names, each basic or 'quoted',
// the last also an unquoted "@" spelling of a built-in. A quoted name stays marked as quoted.
func parsePathSegments(property string) ([]source.PathName, bool) {
	if prefix, alias, ok := query.SplitBuiltinAlias(property); ok && prefix != "" {
		if segments, ok := source.MemberPathNames(prefix); ok {
			return append(segments, source.PathName{Name: alias}), true
		}
	}
	return source.MemberPathNames(property)
}

// parseMemberPath reads a path of two or more segments; anything else is no member path.
func parseMemberPath(property string) ([]source.PathName, bool) {
	segments, ok := parsePathSegments(property)
	return segments, ok && len(segments) >= 2
}

// segmentNames are the names of a path's segments.
func segmentNames(segments []source.PathName) []string {
	names := make([]string, len(segments))
	for i, segment := range segments {
		names[i] = segment.Name
	}
	return names
}

// shadowsEvaluatorProperty reports a name the evaluator answers itself: a built-in, a spelling
// of one, or a queryable property. Quoted, such a name reads the declared feature first.
func shadowsEvaluatorProperty(name string) bool {
	_, builtin := query.BuiltinProperty(name)
	return builtin || isQueryableProperty(name)
}

// quotedSegmentValues reads a quoted name of a row: the feature so named that the row declares
// or holds, else what the unquoted name reads.
func (e *executor) quotedSegmentValues(row Value, name string, evidence bool) ([]Value, bool, []valueSource, error) {
	if !shadowsEvaluatorProperty(name) {
		return e.propertyValuesBeforeMemberPathWithSourceMode(row, name, evidence)
	}
	var values []Value
	var present bool
	var err error
	if _, _, isObject := row.Object(); isObject {
		if evidence {
			values, present, err = e.objectFeatureValuesEvidence(row, name)
		} else {
			values, present, err = e.objectFeatureValues(row, name)
		}
	} else if sym := declaringSymbol(row); sym != nil {
		values, present, err = e.declaredFeatureValues(sym, name)
	}
	if err != nil || present {
		// A feature under a built-in's name shadows it, as the unquoted name's read does.
		origin := sourceModel
		if _, deferred := e.deferredBuiltin(name); deferred {
			origin = sourceShadow
		}
		return values, present, sourcesOf(len(values), origin), err
	}
	return e.propertyValuesBeforeMemberPathWithSourceMode(row, name, evidence)
}

// declaringSymbol is the declaration a row's features are read from: an element row's element, a state row's state.
func declaringSymbol(row Value) *symbols.Symbol {
	if sym, isElement := row.Element(); isElement {
		return sym
	}
	if state, isState := row.State(); isState {
		return state.symbol
	}
	return nil
}

// segmentValues reads one segment of a row, a quoted one as quotedSegmentValues does.
func (e *executor) segmentValues(row Value, segment source.PathName, evidence bool) ([]Value, bool, []valueSource, error) {
	if segment.Quoted {
		return e.quotedSegmentValues(row, segment.Name, evidence)
	}
	return e.propertyValuesBeforeMemberPathWithSourceMode(row, segment.Name, evidence)
}

// memberPathStep resolves one inner segment on an element: the member it names, own members first, else
// the elements of the metaclass feature it names; known is false where it names neither.
func (e *executor) memberPathStep(current *symbols.Symbol, segment string) (elements []*symbols.Symbol, known bool) {
	if member, ok := e.context.Model.LookupMember(current, segment); ok && member != nil {
		return []*symbols.Symbol{member}, true
	}
	return e.context.Model.StatedReflectiveElements(current, segment)
}

// pathReach is how far a row carries a property path: not at all, to a step it has that holds no element, or to its end.
type pathReach int

const (
	pathAbsent pathReach = iota
	pathVacant
	pathPresent
)

// reachOf is the reach of a property read that is either present or absent.
func reachOf(present bool) pathReach {
	if present {
		return pathPresent
	}
	return pathAbsent
}

// pathEvidence is what the rows of one read say of a property: carried, cut short at an empty step, lacked.
type pathEvidence struct{ present, vacant, absent bool }

func (p *pathEvidence) note(reach pathReach) {
	p.present = p.present || reach == pathPresent
	p.vacant = p.vacant || reach == pathVacant
	p.absent = p.absent || reach == pathAbsent
}

// unknown reports a property no row carried, unless empty steps alone kept every row from its end.
func (p pathEvidence) unknown() bool {
	return !p.present && (p.absent || !p.vacant)
}

// memberOverflow names a declared member a path reached holding more values than its multiplicity admits.
type memberOverflow struct {
	member *symbols.Symbol
	count  int
}

// memberPathValues walks a member path from the row element. A segment naming neither a member nor a metaclass
// feature makes the path absent, one holding no element leaves it vacant. The first overfull member is reported.
func (e *executor) memberPathValues(sym *symbols.Symbol, segments []source.PathName) ([]Value, pathReach, *memberOverflow, error) {
	values, reach, _, overflow, _, err := e.memberPathValuesWithSource(sym, segments, false)
	return values, reach, overflow, err
}

// memberPathSegmentSource tells a built-in read at the end of a member path
// from a declared feature of the same name.
func (e *executor) memberPathSegmentSource(sym *symbols.Symbol, segment string) valueSource {
	canonical, ok := query.BuiltinProperty(segment)
	if !ok || e.context.Builtins[segment] || e.context.Builtins[canonical] || e.context.Features[segment] {
		return sourceModel
	}
	if _, present, err := e.shadowingFeatureValues(sym, canonical); err == nil && present {
		return sourceModel
	}
	return sourceBuiltin
}

// builtinSegmentValues reads a last segment naming a built-in as the reached element's own row does; served
// reports the built-in read, a value held or not. An evidence read evaluates no built-in.
func (e *executor) builtinSegmentValues(current *symbols.Symbol, last string, evidence bool) (values []Value, present, served bool, err error) {
	builtin, ok := query.BuiltinProperty(last)
	if !ok || evidence {
		return nil, false, false, nil
	}
	if builtin == query.PropertyIsActive {
		values, present, err = e.stateActivityValues(current)
	} else {
		values, present, err = e.annotationValues(current)
	}
	return values, present, err == nil, err
}

// memberPathValuesWithSource walks the path. A last segment spelled "@" unquoted reads the built-in alone; settled marks a built-in read of the element reached, which no other reading may replace.
func (e *executor) memberPathValuesWithSource(sym *symbols.Symbol, segments []source.PathName, evidence bool) (values []Value, reach pathReach, sources []valueSource, overflow *memberOverflow, settled bool, err error) {
	reached, reach := e.memberPathOwners(sym, segments[:len(segments)-1])
	if len(reached) == 0 {
		return nil, reach, nil, nil, false, nil
	}
	final := segments[len(segments)-1]
	last := final.Name
	explicit := !final.Quoted && query.IsBuiltinAlias(last)
	present, vacant := false, false
	for _, current := range reached {
		read, err := e.lastSegmentValues(current, last, explicit, evidence)
		if err != nil {
			return nil, pathAbsent, nil, nil, false, err
		}
		vacant = vacant || read.served
		if !read.ok {
			continue
		}
		if read.declared && overflow == nil {
			overflow = e.memberOverflowOf(current, last, len(read.values))
		}
		present = true
		values = append(values, read.values...)
		sources = append(sources, sourcesOf(len(read.values), read.source)...)
	}
	if !present {
		if vacant {
			return nil, pathVacant, nil, nil, true, nil
		}
		return nil, pathAbsent, nil, nil, false, nil
	}
	return values, pathPresent, sources, overflow, false, nil
}

// memberPathOwners walks every segment before the last: the elements reached, or none and
// whether a segment was known and empty (pathVacant) or unknown (pathAbsent).
func (e *executor) memberPathOwners(sym *symbols.Symbol, segments []source.PathName) ([]*symbols.Symbol, pathReach) {
	reached := []*symbols.Symbol{sym}
	for _, segment := range segments {
		var next []*symbols.Symbol
		known := false
		for _, current := range reached {
			elements, ok := e.memberPathStep(current, segment.Name)
			known = known || ok
			next = append(next, elements...)
		}
		if len(next) == 0 {
			if known {
				return nil, pathVacant
			}
			return nil, pathAbsent
		}
		reached = next
	}
	return reached, pathPresent
}

// lastSegmentRead is one element's reading of a path's last segment: its values and their
// source when ok, whether a declared feature gave them, whether the built-in served none.
type lastSegmentRead struct {
	values   []Value
	source   valueSource
	ok       bool
	declared bool
	served   bool
}

// lastSegmentValues reads a path's last segment on current: the declared feature, else the
// metaclass reading, else the built-in, which alone answers an explicit built-in alias.
func (e *executor) lastSegmentValues(current *symbols.Symbol, last string, explicit, evidence bool) (lastSegmentRead, error) {
	var read lastSegmentRead
	var err error
	if !explicit {
		read.values, read.ok, err = e.declaredFeatureValues(current, last)
		if err != nil {
			return read, err
		}
		if read.ok {
			read.declared, read.source = true, e.shadowFeatureSource(current, last)
			return read, nil
		}
		read.values, read.ok, err = e.metaclassSegmentValues(current, last)
		if err != nil {
			return read, err
		}
		if read.ok {
			read.source = e.memberPathSegmentSource(current, last)
			return read, nil
		}
	}
	read.values, read.ok, read.served, err = e.builtinSegmentValues(current, last, evidence)
	read.source = sourceBuiltin
	return read, err
}

// memberOverflowOf is the overflow of count values read for current's member of that name,
// nil when its multiplicity admits them.
func (e *executor) memberOverflowOf(current *symbols.Symbol, last string, count int) *memberOverflow {
	if m, _ := e.context.Model.LookupMember(current, last); m != nil && e.exceedsMultiplicity(m, count) {
		return &memberOverflow{member: m, count: count}
	}
	return nil
}

// exceedsMultiplicity reports whether count values are more than member's governing multiplicity admits.
func (e *executor) exceedsMultiplicity(member *symbols.Symbol, count int) bool {
	rng := e.context.Model.GoverningMultiplicityOf(member)
	return rng.Upper.Known && !rng.Upper.Infinite && int64(count) > rng.Upper.Value
}

// metaclassSegmentValues reads a last segment with no declared value: the metaclass property a
// valueless member yields to, else, where no member bears the name, the metaclass feature itself.
func (e *executor) metaclassSegmentValues(current *symbols.Symbol, last string) ([]Value, bool, error) {
	if e.valuelessMemberYieldsMetaclassProperty(current, last) {
		return e.metaclassPropertyValues(current, last)
	}
	if member, ok := e.context.Model.LookupMember(current, last); ok && member != nil {
		return nil, false, nil
	}
	return e.reflectiveValues(queryplan.Expression{}, current, last)
}

// memberPathStop walks a member path as memberPathValues does and reports where
// it stopped: the last element reached and the segment that names nothing there.
func (e *executor) memberPathStop(sym *symbols.Symbol, segments []source.PathName) (*symbols.Symbol, string) {
	current := sym
	for _, segment := range segments {
		next, _ := e.memberPathStep(current, segment.Name)
		if len(next) == 0 {
			return current, segment.Name
		}
		current = next[0]
	}
	return current, segments[len(segments)-1].Name
}
