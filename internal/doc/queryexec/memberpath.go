package queryexec

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// parseMemberPath reads a member path: two or more `.`-joined names, each a basic or a
// 'quoted name', the last also an "@" spelling of a built-in; anything else is no member path.
func parseMemberPath(property string) ([]string, bool) {
	if prefix, alias, ok := query.SplitBuiltinAlias(property); ok && prefix != "" {
		if segments, ok := source.MemberPathSegments(prefix); ok {
			return append(segments, alias), true
		}
	}
	segments, ok := source.MemberPathSegments(property)
	return segments, ok && len(segments) >= 2
}

// endsInBuiltinAlias reports a member path whose last segment is an unquoted "@" spelling, which
// names the built-in and never a feature of that name.
func endsInBuiltinAlias(property string) bool {
	prefix, _, ok := query.SplitBuiltinAlias(property)
	if !ok || prefix == "" {
		return false
	}
	_, ok = source.MemberPathSegments(prefix)
	return ok
}

// memberPathStep resolves one inner segment on an element: the member it names, own members
// first, else the elements of the metaclass feature it names; known is false where it names neither.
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
func (e *executor) memberPathValues(sym *symbols.Symbol, segments []string, explicit bool) ([]Value, pathReach, *memberOverflow, error) {
	values, reach, _, overflow, _, err := e.memberPathValuesWithSource(sym, segments, explicit, false)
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

// memberPathValuesWithSource walks the path; explicit marks a last segment spelled as a built-in alias, and
// settled a built-in read of the element reached, which no other reading of the path may replace.
func (e *executor) memberPathValuesWithSource(sym *symbols.Symbol, segments []string, explicit, evidence bool) (values []Value, reach pathReach, sources []valueSource, overflow *memberOverflow, settled bool, err error) {
	reached := []*symbols.Symbol{sym}
	for _, segment := range segments[:len(segments)-1] {
		var next []*symbols.Symbol
		known := false
		for _, current := range reached {
			elements, ok := e.memberPathStep(current, segment)
			known = known || ok
			next = append(next, elements...)
		}
		if len(next) == 0 {
			if known {
				return nil, pathVacant, nil, nil, false, nil
			}
			return nil, pathAbsent, nil, nil, false, nil
		}
		reached = next
	}
	last := segments[len(segments)-1]
	present, vacant := false, false
	for _, current := range reached {
		var found []Value
		var ok bool
		var err error
		source := sourceBuiltin
		if !explicit {
			found, ok, err = e.declaredFeatureValues(current, last)
			source = e.shadowFeatureSource(current, last)
		}
		if err != nil {
			return nil, pathAbsent, nil, nil, false, err
		}
		if ok {
			if m, _ := e.context.Model.LookupMember(current, last); m != nil && overflow == nil && e.exceedsMultiplicity(m, len(found)) {
				overflow = &memberOverflow{member: m, count: len(found)}
			}
		} else {
			if !explicit {
				found, ok, err = e.metaclassSegmentValues(current, last)
				if err != nil {
					return nil, pathAbsent, nil, nil, false, err
				}
				source = e.memberPathSegmentSource(current, last)
			}
			if !ok {
				var served bool
				found, ok, served, err = e.builtinSegmentValues(current, last, evidence)
				if err != nil {
					return nil, pathAbsent, nil, nil, false, err
				}
				vacant = vacant || served
				source = sourceBuiltin
			}
		}
		if ok {
			present = true
			values = append(values, found...)
			sources = append(sources, sourcesOf(len(found), source)...)
		}
	}
	if !present {
		if vacant {
			return nil, pathVacant, nil, nil, true, nil
		}
		return nil, pathAbsent, nil, nil, false, nil
	}
	return values, pathPresent, sources, overflow, false, nil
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
func (e *executor) memberPathStop(sym *symbols.Symbol, segments []string) (*symbols.Symbol, string) {
	current := sym
	for _, segment := range segments {
		next, _ := e.memberPathStep(current, segment)
		if len(next) == 0 {
			return current, segment
		}
		current = next[0]
	}
	return current, segments[len(segments)-1]
}
