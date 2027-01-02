package export

import (
	"cmp"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// nameKey identifies the references written in one declaration to one element:
// the qualified names of the declaring member and of the element referenced.
type nameKey struct {
	member, target string
}

// firstUnreadReference is the wanted reference no occurrence was read for, the first in
// member then target order, so that the one reported does not vary between runs.
func firstUnreadReference(wanted map[nameKey]wantedReference, occurrences map[nameKey][]resolve.Reference) (nameKey, bool) {
	var first nameKey
	found := false
	for key := range wanted {
		if _, read := occurrences[key]; read {
			continue
		}
		if !found || key.member < first.member || key.member == first.member && key.target < first.target {
			first, found = key, true
		}
	}
	return first, found
}

// nameChoices is the spelling chosen for each reference and chain segment: one
// that resolves, from where it is written, to the element the graph names.
type nameChoices struct {
	references map[nameKey]string
	// segments holds the segments that need more than their element's own name.
	segments map[segmentKey]string
	// namedDones holds the `done` features `then done;` does not reach in an owner (member), written by name.
	namedDones map[nameKey]bool
}

// segmentKey identifies the chain segments of one name written in one
// declaration after one operand ("" for none) to name one element.
type segmentKey struct {
	member, operand, name, target string
}

// written is the key of the segments spelled as name in the same place,
// whatever they name.
func (k segmentKey) written(name string) segmentKey {
	return segmentKey{member: k.member, operand: k.operand, name: name}
}

// wanted is what one rendering notes for chooseNames: the references to spell
// and the names read in an operand or body to check.
type wanted struct {
	// references holds, per reference, its fully qualified spelling and the
	// spelling the rendering wrote.
	references map[nameKey]wantedReference
	// segments holds the chain segments written, each naming its element.
	segments map[segmentKey]bool
	// starts holds the member each `first` names, keyed by the initial node.
	starts map[string]string
	// variants holds the feature each `variant x;` names, keyed by the variant.
	variants map[string]string
	// dones holds the `done` features the `then done;` successions of an owner (member) are to reach.
	dones map[nameKey]bool
	// successions holds, per body, the features the graph states each succession it owns relates, in order.
	successions map[string][]wantedSuccession
	// named holds the usages that take the name of the feature they reference, by qualified name.
	named map[string]bool
}

// wantedSuccession is what a graph states of a succession's ends: the name of its source and of its target
// where it states them, and how many features it relates where it states those (-1 where it does not).
type wantedSuccession struct {
	source, target string
	related        int
	// unresolved holds the ends the graph derives a feature for and relates no element by: the writer
	// states one so where the name written for it reaches more than one element.
	unresolved [2]bool
	// undecided holds such an end whose document does not show whether it relates an element.
	undecided [2]bool
	// twice holds a document that lists one feature as both related features: the writer states a
	// succession so where its ends name their feature as a `first` of the body names its member.
	twice bool
}

type wantedReference struct {
	qualified, written string
	// count is how many times the rendering wrote the reference.
	count int
	// qualifiedOnly holds a reference only a qualified name may spell: the
	// one-segment spelling reads back as a declared name (`variant x;`).
	qualifiedOnly bool
}

func newWanted() *wanted {
	return &wanted{
		references:  map[nameKey]wantedReference{},
		segments:    map[segmentKey]bool{},
		starts:      map[string]string{},
		variants:    map[string]string{},
		dones:       map[nameKey]bool{},
		successions: map[string][]wantedSuccession{},
		named:       map[string]bool{},
	}
}

func (w *wanted) empty() bool {
	return len(w.references) == 0 && len(w.segments) == 0 && len(w.starts) == 0 && len(w.variants) == 0 && len(w.dones) == 0 && len(w.successions) == 0 && len(w.named) == 0
}

// onlySuccessions reports that nothing but the ends of successions is to be checked.
func (w *wanted) onlySuccessions() bool {
	return len(w.references) == 0 && len(w.segments) == 0 && len(w.starts) == 0 && len(w.variants) == 0 && len(w.dones) == 0
}

// chooseNames reads a rendering as the language name says, in the place of the
// bundled library document it is a version of if any, and picks each reference
// and chain segment the shortest spelling that resolves to its target there,
// never shorter than what previous chose; none is a refusal. changed reports
// whether any choice differs from the spelling the rendering wrote.
func chooseNames(name, library string, text []byte, want *wanted, previous *nameChoices, snapshot *Library) (names *nameChoices, changed bool, err error) {
	names = &nameChoices{references: map[nameKey]string{}, segments: map[segmentKey]string{}, namedDones: map[nameKey]bool{}}
	if previous != nil {
		maps.Copy(names.namedDones, previous.namedDones)
	}
	if want.empty() {
		return names, false, nil
	}
	// A rendering that cannot be read back leaves every spelling unchecked, so
	// none is chosen by guess.
	file, root, ok := readNotation(name, text)
	if !ok && want.onlySuccessions() {
		// A succession's ends are checked against the notation read back; one that does not parse
		// leaves them as unchecked as they are without the check.
		return names, false, nil
	}
	if !ok {
		return nil, false, &UnsupportedError{
			What:     "the references the graph links",
			Note:     "the notation written for them does not parse, so no spelling can be checked to reach its element\n" + string(text),
			unparsed: true,
		}
	}
	e, err := newEncoderWithLibrary(file, root, library, IDQualifiedName, snapshot)
	if err != nil {
		return nil, false, &UnsupportedError{
			What: "the references the graph links",
			Note: fmt.Sprintf("the notation written for them cannot be read back (%v), so no spelling can be checked to reach its element", err),
		}
	}
	declared := make(map[string]ast.Node, len(e.names.FQN))
	for node, fqn := range e.names.FQN {
		declared[fqn] = node
	}
	memberAliases, targetAliases := parserAliases(want.references)
	written := writtenKeys(want.references)
	writtenAs := writtenSegments(want.segments, previous)
	occurrences := map[nameKey][]resolve.Reference{}
	// roots are the first segments of end chains (`connect t.fuel to …`, a
	// flow end), which read back as plain references and are spelled as
	// segments with no operand.
	roots := map[segmentKey][]resolve.Reference{}
	var chains, misread []resolve.Reference
	for _, ref := range resolve.References(root, e.res.Index().DocumentRoot(file.Name())) {
		if ref.QN == nil || ref.Member == nil {
			continue
		}
		if ref.Chain != nil {
			chains = append(chains, ref)
			continue
		}
		target := e.writtenTarget(ref)
		if alias, ok := targetAliases[target]; ok && alias != "" {
			target = alias
		}
		memberGroups := e.memberOfCandidates(ref)
		var key nameKey
		matched := false
		for _, members := range memberGroups {
			var matches []nameKey
			seen := map[nameKey]bool{}
			for _, member := range members {
				if alias, ok := memberAliases[member]; ok && alias != "" {
					member = alias
				}
				candidate := nameKey{member: member, target: target}
				if _, ok := want.references[candidate]; ok && !seen[candidate] {
					matches = append(matches, candidate)
					seen[candidate] = true
				}
			}
			if len(matches) > 1 {
				return nil, false, &UnsupportedError{
					What: fmt.Sprintf("the reference to %s from %s", target, e.memberOf(ref)),
					Note: "the member's qualified name matches multiple graph references, so its spelling cannot be checked unambiguously",
				}
			}
			if len(matches) == 1 {
				key, matched = matches[0], true
				break
			}
		}
		if matched {
			occurrences[key] = append(occurrences[key], ref)
			continue
		}
		rootMatched := false
		for _, members := range memberGroups {
			for _, member := range members {
				if alias, ok := memberAliases[member]; ok && alias != "" {
					member = alias
				}
				as := segmentKey{member: member, name: qualifiedText(ref.QN)}
				if len(writtenAs[as]) > 0 {
					roots[as] = append(roots[as], ref)
					rootMatched = true
					break
				}
			}
			if rootMatched {
				break
			}
		}
		if rootMatched {
			continue
		}
		misread = append(misread, ref)
	}
	// A spelling read as another element is still an occurrence of the reference
	// written that way, unless every writing of it already read back correctly.
	for _, ref := range misread {
		found := false
		for _, members := range e.memberOfCandidates(ref) {
			for _, member := range members {
				if alias, ok := memberAliases[member]; ok && alias != "" {
					member = alias
				}
				key, ok := written[nameKey{member: member, target: qualifiedText(ref.QN)}]
				if !ok || len(occurrences[key]) >= want.references[key].count {
					continue
				}
				occurrences[key] = append(occurrences[key], ref)
				found = true
				break
			}
			if found {
				break
			}
		}
	}
	if err := e.checkStarts(want.starts, declared); err != nil {
		return nil, false, err
	}
	if err := e.checkVariants(want.variants, declared); err != nil {
		return nil, false, err
	}
	if len(want.dones) > 0 {
		owners := make(map[string]ast.Node, len(e.names.FQN))
		for node, fqn := range e.names.FQN {
			if _, edge := node.(*ast.SuccessionEdge); edge {
				continue
			}
			if _, members := naming.DeclaredNameAndMembers(node); len(members) > 0 {
				owners[fqn] = node
			}
		}
		for key := range want.dones {
			if !e.donesReach(owners[key.member], key.target) {
				names.namedDones[key] = true
				changed = true
			}
		}
	}
	if key, unread := firstUnreadReference(want.references, occurrences); unread {
		// A reference written but never read back cannot be checked to reach
		// its element, so it is not spelled by guess.
		return nil, false, &UnsupportedError{
			What: fmt.Sprintf("the reference to %s from %s", key.target, key.member),
			Note: "the notation written for it does not read back as a reference, so the spelling cannot be checked",
		}
	}
	chosen := map[*ast.QualifiedName]string{}
	for key, refs := range occurrences {
		if _, ok := declared[key.target]; !ok && !e.ids.libraryName(key.target) {
			continue
		}
		ref := want.references[key]
		spellings := referenceSpellings(ref.qualified)
		if ref.qualifiedOnly {
			spellings = qualifiedSpellings(spellings)
		}
		if previous != nil {
			spellings = fromWritten(spellings, ref.written)
		}
		spelling, ok := e.spellingFor(refs, spellings, key.target)
		if !ok {
			return nil, false, &UnsupportedError{
				What: fmt.Sprintf("the reference to %s from %s", key.target, key.member),
				Note: "no spelling of the name resolves to that element from where it is written, so the notation cannot state it",
			}
		}
		names.references[key] = spelling
		changed = changed || spelling != ref.written
		for _, r := range refs {
			chosen[r.QN] = spelling
		}
	}
	for as, refs := range roots {
		for _, key := range writtenAs[as] {
			spelling, rootChanged, err := e.chooseRoot(key, as.name, refs, previous, names.segments)
			if err != nil {
				return nil, false, err
			}
			changed = changed || rootChanged
			for _, r := range refs {
				chosen[r.QN] = spelling
			}
		}
	}
	// A chain reads from its root, so its segments are spelled once the root is:
	// what a segment reaches depends on the operand before it.
	segments := map[segmentKey][]resolve.Reference{}
	kept, keptRefs := keptSegments(want.segments, previous), map[segmentKey][]resolve.Reference{}
	for _, ref := range chains {
		read := ref
		read.Chain = respelled(ref.Chain, chosen)
		read.QN = read.Chain.Member
		as := segmentKey{member: e.memberOf(ref), name: qualifiedText(ref.QN)}
		operands := e.operandKeys(read)
		for _, operand := range operands {
			as.operand = operand
			if _, ok := kept[as]; ok {
				keptRefs[as] = append(keptRefs[as], read)
			}
		}
		for _, operand := range operands {
			as.operand = operand
			if _, ok := writtenAs[as]; ok {
				segments[as] = append(segments[as], ref)
				break
			}
		}
	}
	for as, keys := range kept {
		// A segment written as it was last spelled is checked as that spelling.
		kept[as] = slices.DeleteFunc(keys, func(key segmentKey) bool {
			return len(segments[key.written(previous.segments[key])]) > 0
		})
	}
	if err := e.keptSegmentsRead(kept, keptRefs); err != nil {
		return nil, false, err
	}
	unsettled := map[*ast.QualifiedName]bool{}
	// A segment reads from the segments before it, so the nearer the root the sooner it is spelled.
	for _, as := range slices.SortedFunc(maps.Keys(segments), func(a, b segmentKey) int {
		return cmp.Or(cmp.Compare(chainDepth(segments[a][0].Chain), chainDepth(segments[b][0].Chain)),
			cmp.Compare(a.member, b.member), cmp.Compare(a.operand, b.operand), cmp.Compare(a.name, b.name))
	}) {
		refs := slices.Clone(segments[as])
		// Segments written alike for several elements are told apart only once respelled, so what
		// is read after them waits for the next rendering.
		if slices.ContainsFunc(refs, func(ref resolve.Reference) bool { return readsAfter(ref.Chain.Operand, unsettled) }) {
			for _, ref := range refs {
				unsettled[ref.QN] = true
			}
			changed = true
			continue
		}
		if len(writtenAs[as]) > 1 {
			for _, ref := range refs {
				unsettled[ref.QN] = true
			}
		}
		for i, ref := range refs {
			refs[i].Chain = respelled(ref.Chain, chosen)
			refs[i].QN = refs[i].Chain.Member
		}
		for _, key := range writtenAs[as] {
			segmentChanged, err := e.chooseSegment(key, as.name, refs, previous, names.segments)
			if err != nil {
				return nil, false, err
			}
			changed = changed || segmentChanged
			if spelling, ok := names.segments[key]; ok && len(writtenAs[as]) == 1 {
				for _, ref := range segments[as] {
					chosen[ref.QN] = spelling
				}
			}
		}
	}
	if !changed && len(want.successions)+len(want.named) > 0 {
		// The spellings are settled, so what the writer states of the notation read back is what it
		// states; a notation the writer refuses states nothing to compare, and reading it back reports that.
		encoded := e.encodeDocument(root) == nil
		if encoded {
			if err := e.checkSuccessions(want.successions, declared); err != nil {
				return nil, false, err
			}
		}
		for _, fqn := range slices.Sorted(maps.Keys(want.named)) {
			if _, ok := declared[fqn]; !ok || encoded && !e.namedByReference(fqn) {
				return nil, false, &UnsupportedError{
					What: fmt.Sprintf("the usage %s", fqn),
					Note: "it takes its name from the feature it references, and the notation written for it reads back under another name",
				}
			}
		}
	}
	return names, changed, nil
}

func parserAliases(references map[nameKey]wantedReference) (map[string]string, map[string]string) {
	members := map[string]string{}
	targets := map[string]string{}
	for key := range references {
		addParserAlias(members, mappingQualifiedNameFromSpec(key.member), key.member)
		addParserAlias(targets, mappingQualifiedNameFromSpec(key.target), key.target)
	}
	return members, targets
}

func addParserAlias(aliases map[string]string, parsed, identity string) {
	if previous, ok := aliases[parsed]; ok && previous != identity {
		aliases[parsed] = ""
		return
	}
	aliases[parsed] = identity
}

// memberOf is the qualified name of the member a reference is written in: the
// declaration itself, or the one whose expression body declares that declaration.
func (e *encoder) memberOf(ref resolve.Reference) string {
	if ref.Within != nil {
		// A named node's statement is keyed as the node, inside a body as outside one.
		if member := e.triggerMembers[ref.Within]; member != "" {
			return member
		}
		return e.names.FQN[ref.Within]
	}
	if member := e.triggerMembers[ref.Member]; member != "" {
		return member
	}
	// The type of `flow of T` is the typing of the payload feature the flow
	// owns, which the graph states it from.
	if u, ok := ref.Member.(*ast.Usage); ok && u.FlowEnds != nil && u.FlowEnds.PayloadDecl == nil &&
		ref.QN != nil && ast.Node(ref.QN) == u.FlowEnds.Payload {
		if payload := e.names.PayloadOf(u); payload != nil {
			return e.names.FQN[payload]
		}
	}
	return e.names.FQN[ref.Member]
}

// memberOfCandidates are the names a graph may key the member of a reference by, in the order
// to try them: an earlier release's name for it comes last, so it never contends with today's.
func (e *encoder) memberOfCandidates(ref resolve.Reference) [][]string {
	groups := e.currentMemberOfCandidates(ref)
	member := ref.Member
	if ref.Within != nil {
		member = ref.Within
	}
	if e.triggerMembers[member] == "" {
		for _, earlier := range e.names.Earlier[member] {
			groups = append(groups, []string{earlier})
		}
	}
	return groups
}

func (e *encoder) currentMemberOfCandidates(ref resolve.Reference) [][]string {
	if ref.Within != nil {
		if member := e.triggerMembers[ref.Within]; member != "" {
			return [][]string{{member}}
		}
		return [][]string{e.memberNameCandidates(ref.Within)}
	}
	if member := e.triggerMembers[ref.Member]; member != "" {
		return [][]string{{member}}
	}
	if u, ok := ref.Member.(*ast.Usage); ok && u.FlowEnds != nil && u.FlowEnds.PayloadDecl == nil &&
		ref.QN != nil && ast.Node(ref.QN) == u.FlowEnds.Payload {
		if payload := e.names.PayloadOf(u); payload != nil {
			return [][]string{e.memberNameCandidates(payload), e.memberNameCandidates(ref.Member)}
		}
	}
	return [][]string{e.memberNameCandidates(ref.Member)}
}

// memberNameCandidates are the names a graph may key a member's references by:
// the qualified name the encoder writes, or the one a graph stating no effective names gives it.
func (e *encoder) memberNameCandidates(node ast.Node) []string {
	fqn := e.names.FQN[node]
	if positional, ok := e.names.Positional[node]; ok {
		return []string{fqn, positional}
	}
	return []string{fqn}
}

// writtenKeys indexes the wanted references by the member and the spelling
// they were written as; a spelling two targets share in one member is left out.
func writtenKeys(references map[nameKey]wantedReference) map[nameKey]nameKey {
	written := map[nameKey]nameKey{}
	shared := map[nameKey]bool{}
	for key, ref := range references {
		// A spelling through an anonymous member reads back with that member's place quoted.
		for _, spelling := range slices.Compact([]string{ref.written, mappingQualifiedNameFromSpec(ref.written)}) {
			as := nameKey{member: key.member, target: spelling}
			if _, dup := written[as]; dup {
				shared[as] = true
				continue
			}
			written[as] = key
		}
	}
	for as := range shared {
		delete(written, as)
	}
	return written
}

// keptSegments indexes, by the name each is written under, the wanted segments previous spelled
// otherwise: one the rendering still writes by its own name was not respelled.
func keptSegments(segments map[segmentKey]bool, previous *nameChoices) map[segmentKey][]segmentKey {
	kept := map[segmentKey][]segmentKey{}
	if previous == nil {
		return kept
	}
	for key := range segments {
		if spelling, ok := previous.segments[key]; ok && spelling != key.name {
			as := key.written(key.name)
			kept[as] = append(kept[as], key)
		}
	}
	return kept
}

// keptSegmentsRead refuses a segment a chain kept as text writes by its own name, where another
// spelling was chosen for it, unless that name as it stands reads as its element.
func (e *encoder) keptSegmentsRead(kept map[segmentKey][]segmentKey, refs map[segmentKey][]resolve.Reference) error {
	for _, as := range slices.SortedFunc(maps.Keys(kept), compareSegmentKeys) {
		keys := slices.SortedFunc(slices.Values(kept[as]), compareSegmentKeys)
		for _, key := range keys {
			if len(refs[as]) > 0 && !slices.ContainsFunc(refs[as], func(ref resolve.Reference) bool {
				node, reached, ok := e.reads(ref)
				return ok && e.namedBy(node, reached, key.target)
			}) {
				return &UnsupportedError{
					What: fmt.Sprintf("the feature chain in %s reaching %s", key.member, key.target),
					Note: fmt.Sprintf("the graph states the chain as text naming its segment %s, which reads as another element there", key.name),
				}
			}
		}
	}
	return nil
}

func compareSegmentKeys(a, b segmentKey) int {
	return cmp.Or(cmp.Compare(a.member, b.member), cmp.Compare(a.operand, b.operand),
		cmp.Compare(a.name, b.name), cmp.Compare(a.target, b.target))
}

// writtenSegments indexes the wanted segments by the spelling the rendering
// wrote for each: what previous chose, else the segment's own name.
func writtenSegments(segments map[segmentKey]bool, previous *nameChoices) map[segmentKey][]segmentKey {
	written := make(map[segmentKey][]segmentKey, len(segments))
	for key := range segments {
		name := key.name
		if previous != nil {
			if spelling, ok := previous.segments[key]; ok {
				name = spelling
			}
		}
		as := key.written(name)
		written[as] = append(written[as], key)
	}
	return written
}

// chooseSegment spells the segments of key the shortest way that reads as their
// element from every occurrence written alike there (refs); none is a refusal.
func (e *encoder) chooseSegment(key segmentKey, written string, refs []resolve.Reference, previous *nameChoices, spelled map[segmentKey]string) (bool, error) {
	spellings := segmentSpellings(key.name, key.target)
	if previous != nil {
		spellings = fromWritten(spellings, written)
	}
	for _, spelling := range spellings {
		if e.segmentReads(refs, spelling, key.target) {
			if spelling != key.name {
				spelled[key] = spelling
			}
			return spelling != written, nil
		}
	}
	return false, &UnsupportedError{
		What: fmt.Sprintf("the feature chain in %s reaching %s", key.member, key.target),
		Note: "no spelling of the segment reads as the element the graph names from the operand it is written after, so the notation cannot state it",
	}
}

// chooseRoot spells the first segment of an end chain the shortest way that
// reads as its element from every occurrence written alike (refs), as a
// reference is spelled. A root no spelling reaches is refused, unless it is an
// unnamed member, whose chain is written by position.
func (e *encoder) chooseRoot(key segmentKey, written string, refs []resolve.Reference, previous *nameChoices, spelled map[segmentKey]string) (string, bool, error) {
	spellings := referenceSpellings(key.target)
	if previous != nil {
		spellings = fromWritten(spellings, written)
	}
	for _, spelling := range spellings {
		reads := true
		for _, ref := range refs {
			trial := ref
			trial.QN = spelledName(spelling)
			if node, reached, ok := e.reads(trial); !ok || !e.namedBy(node, reached, key.target) {
				reads = false
				break
			}
		}
		if reads {
			if spelling != key.name {
				spelled[key] = spelling
			}
			return spelling, spelling != written, nil
		}
	}
	// An unnamed member (`@0`) has no name to read as it; its chain is written by
	// position, unchecked, as it always has been. A named root no spelling
	// reaches cannot be stated: writing its name would name something else.
	last := key.target
	if i := strings.LastIndex(last, "::"); i >= 0 {
		last = last[i+len("::"):]
	}
	if strings.HasPrefix(last, "@") {
		return written, false, nil
	}
	return "", false, &UnsupportedError{
		What: fmt.Sprintf("the end chain in %s starting at %s", key.member, key.target),
		Note: "no spelling of its first segment reads as that element from where the chain is written, so the notation cannot state it",
	}
}

// segmentReads reports whether spelling, written as the segment of every one
// of refs after its operand, reads as target.
func (e *encoder) segmentReads(refs []resolve.Reference, spelling, target string) bool {
	for _, ref := range refs {
		trial := ref
		if !trial.Redefines {
			// The referrer's own bindings hide the name it borrows, not the
			// feature a chain's operand names (getOperandSymbol hides none).
			trial.Referrer, trial.Subsetting = nil, nil
		}
		trial.QN = spelledName(spelling)
		trial.Chain = &ast.FeatureChainExpr{Operand: ref.Chain.Operand, Member: trial.QN}
		if node, reached, ok := e.reads(trial); !ok || !e.namedBy(node, reached, target) {
			return false
		}
	}
	return true
}

// namedBy reports whether target names the element read as node under fqn: by that name, or by the
// place a graph stating no effective names gives a member that declares none (memberNameCandidates).
func (e *encoder) namedBy(node ast.Node, fqn, target string) bool {
	if fqn == target {
		return true
	}
	positional, ok := e.names.Positional[node]
	return ok && positional == target
}

// referenceSpellings are the spellings tried for a reference written fully
// qualified as qname: its qualifications shortest first, then its global form.
func referenceSpellings(qname string) []string {
	return append(qualifications(naming.Segments(qname)), "$::"+qname)
}

// qualifications are the ways of naming the last of parts through some of the
// namespaces before it, fewest first and a suffix before a skipping form, so an
// element reached through a namespace's import is named the way it is imported.
func qualifications(parts []string) []string {
	last := len(parts) - 1
	if last > maxSkippedQualifiers {
		spellings := make([]string, 0, len(parts))
		for i := last; i >= 0; i-- {
			spellings = append(spellings, strings.Join(parts[i:], "::"))
		}
		return spellings
	}
	var spellings []string
	for n := 0; n <= last; n++ {
		var picks func(from, left int, chosen []string)
		picks = func(from, left int, chosen []string) {
			if left == 0 {
				spellings = append(spellings, strings.Join(append(chosen, parts[last]), "::"))
				return
			}
			for i := last - left; i >= from; i-- {
				picks(i+1, left-1, append(chosen[:len(chosen):len(chosen)], parts[i]))
			}
		}
		picks(0, n, nil)
	}
	return spellings
}

// maxSkippedQualifiers bounds the namespaces a spelling may skip between, past
// which only suffixes are tried.
const maxSkippedQualifiers = 8

// segmentSpellings are the spellings tried for a chain segment naming target:
// the name as written, then target's qualifications shortest first, then its
// global form.
func segmentSpellings(name, target string) []string {
	spellings := []string{name}
	parts := naming.Segments(target)
	if last := len(parts) - 1; last >= 0 && naming.PositionalSegment(parts[last]) {
		// An unnamed element is named through its namespaces by the name it answers to (`f::payload`).
		parts = append(slices.Clone(parts[:last]), naming.Segment(name))
	}
	for _, spelling := range qualifications(parts) {
		if spelling != name {
			spellings = append(spellings, spelling)
		}
	}
	return append(spellings, "$::"+target)
}

// fromWritten is spellings from the one written on: kept first, then only the
// longer ones, so a choice checked in its own rendering never shortens again.
// qualifiedSpellings are the spellings of more than one segment.
func qualifiedSpellings(spellings []string) []string {
	var out []string
	for _, spelling := range spellings {
		if len(naming.Segments(strings.TrimPrefix(spelling, "$::"))) > 1 || strings.HasPrefix(spelling, "$::") {
			out = append(out, spelling)
		}
	}
	return out
}

func fromWritten(spellings []string, written string) []string {
	for i, spelling := range spellings {
		if spelling == written {
			return spellings[i:]
		}
	}
	return spellings
}

// operandKeys are the operands a chain segment may be noted after: the element the operand reads
// as, by name and by place (memberNameCandidates), then the operand as written.
func (e *encoder) operandKeys(ref resolve.Reference) []string {
	operand := ref
	if inner, ok := ref.Chain.Operand.(*ast.FeatureChainExpr); ok {
		operand.Chain, operand.QN = inner, inner.Member
	} else {
		operand.Chain, operand.QN = nil, ast.AsQualifiedName(ref.Chain.Operand)
	}
	if operand.QN == nil {
		return []string{""}
	}
	node, fqn, _ := e.reads(operand)
	keys := []string{fqn}
	if positional, ok := e.names.Positional[node]; ok {
		keys = append(keys, positional)
	}
	return append(keys, qualifiedText(operand.QN))
}

// reads is the element a reference reads as where it is written.
func (e *encoder) reads(ref resolve.Reference) (ast.Node, string, bool) {
	sym, ok := e.res.ProbeReference(ref)
	if fqn, implied := e.impliedMemberKey(sym, ok); implied {
		return sym.Decl, fqn, true
	}
	return e.linkedElement(ref.QN, sym, ok)
}

// impliedMemberKey names the feature its owner's notation implies (a flow's end, a transition's
// link) as the owner's member of the name it answers to, which is how a rendering notes it.
func (e *encoder) impliedMemberKey(sym *symbols.Symbol, ok bool) (string, bool) {
	if !ok || sym == nil || sym.Named() {
		return "", false
	}
	var owner ast.Node
	if implied, ok := symbols.ImpliedDeclOf(sym); ok {
		if _, end := symbols.ImpliedFlowEndIndex(sym); !end {
			return "", false
		}
		owner = implied.Of
	} else if sym.Expr != nil && sym.Expr.Owner != nil && (sym.Expr.Role == symbols.ExpressionTransitionLink ||
		sym.Expr.Role == symbols.ExpressionTransitionLinkParameter && sym.Expr.Index == 0) {
		owner = sym.Expr.Owner.Decl
	}
	in := e.declaringEncoderOf(owner)
	if in == nil {
		return "", false
	}
	name := e.ids.model.EffectiveNameOf(sym)
	fqn, declared := in.names.FQN[owner]
	return fqn + "::" + naming.Segment(name), declared && name != ""
}

// respelled is chain with its root written as chosen, on fresh nodes so the
// resolver's memo of the first spelling is kept; chain itself when unchanged.
func respelled(chain *ast.FeatureChainExpr, chosen map[*ast.QualifiedName]string) *ast.FeatureChainExpr {
	operand, changed := respelledOperand(chain.Operand, chosen)
	if !changed {
		return chain
	}
	return &ast.FeatureChainExpr{Operand: operand, Member: spelledName(qualifiedText(chain.Member))}
}

// readsAfter reports whether the operand node is read through a segment in segments.
func readsAfter(node ast.Node, segments map[*ast.QualifiedName]bool) bool {
	switch n := node.(type) {
	case *ast.FeatureChainExpr:
		return segments[n.Member] || readsAfter(n.Operand, segments)
	case *ast.IndexExpr:
		return readsAfter(n.Operand, segments)
	}
	return false
}

// chainDepth is how many segments chain's last one is read after.
func chainDepth(chain *ast.FeatureChainExpr) int {
	depth := 1
	for inner, ok := chain.Operand.(*ast.FeatureChainExpr); ok; inner, ok = inner.Operand.(*ast.FeatureChainExpr) {
		depth++
	}
	return depth
}

func respelledOperand(node ast.Node, chosen map[*ast.QualifiedName]string) (ast.Node, bool) {
	switch n := node.(type) {
	case *ast.FeatureChainExpr:
		inner := respelled(n, chosen)
		if spelling, ok := chosen[n.Member]; ok {
			return &ast.FeatureChainExpr{Operand: inner.Operand, Member: spelledName(spelling)}, true
		}
		return inner, inner != n
	case *ast.IndexExpr:
		operand, changed := respelledOperand(n.Operand, chosen)
		if !changed {
			return n, false
		}
		return &ast.IndexExpr{Operand: operand, Index: n.Index, Bracket: n.Bracket}, true
	case *ast.FeatureReference:
		if spelling, ok := chosen[n.Name]; ok {
			return &ast.FeatureReference{Name: spelledName(spelling)}, true
		}
	case *ast.QualifiedName:
		if spelling, ok := chosen[n]; ok {
			return spelledName(spelling), true
		}
	}
	return node, false
}

// checkStarts refuses a `first` whose start does not read as the member the
// graph names in the body it is written in.
func (e *encoder) checkStarts(starts map[string]string, declared map[string]ast.Node) error {
	for fqn, target := range starts {
		switch initial := declared[fqn].(type) {
		case *ast.InitialNode:
			if _, reached, ok := e.linked(e.res.InitialSymbol(initial)); ok && reached == target {
				continue
			}
			return &UnsupportedError{
				What: fmt.Sprintf("the initial node %s", fqn),
				Note: fmt.Sprintf("`first %s` does not name %s in the body it is written in, so the notation cannot state it", nameText(initial.Name()), target),
			}
		case *ast.Usage:
			if initial.Kind == ast.UsageSuccession && len(initial.ConnectorEnds) == 2 {
				if source, ok := initial.ConnectorEnds[0].Target.(*ast.QualifiedName); ok {
					if _, reached, ok := e.linked(e.res.EndSymbol(source)); ok {
						if reached == target {
							continue
						}
						return &UnsupportedError{
							What: fmt.Sprintf("the initial node %s", fqn),
							Note: fmt.Sprintf("`first %s` does not name %s in the body it is written in, so the notation cannot state it", qualifiedText(source), target),
						}
					}
				}
			}
		default:
			return &UnsupportedError{
				What: fmt.Sprintf("the initial node %s", fqn),
				Note: "the notation written for it does not read back as an initial node, so its start cannot be checked",
			}
		}
		return &UnsupportedError{
			What: fmt.Sprintf("the initial node %s", fqn),
			Note: "the notation written for it does not read back as an initial node, so its start cannot be checked",
		}
	}
	return nil
}

// checkSuccessions refuses a body with a succession whose notation, as the writer states it read back,
// relates other features than the graph states; a body's successions are paired in the order it owns them.
func (e *encoder) checkSuccessions(successions map[string][]wantedSuccession, declared map[string]ast.Node) error {
	written := map[string][]ast.Node{}
	for fqn, node := range declared {
		at := strings.LastIndex(fqn, "::")
		if at < 0 {
			continue
		}
		if e.graph.Type(e.ids.subjectForNode(node, fqn)) != e.sysml(mSuccession).Value {
			continue
		}
		// A body owned through a member that declares no name is keyed by that member's place.
		owners := []string{fqn[:at]}
		if place, placed := e.names.Positional[node]; placed {
			if at := strings.LastIndex(place, "::"); at >= 0 && place[:at] != owners[0] {
				owners = append(owners, place[:at])
			}
		}
		for _, owner := range owners {
			if _, wanted := successions[owner]; wanted {
				written[owner] = append(written[owner], node)
			}
		}
	}
	for _, owner := range slices.Sorted(maps.Keys(successions)) {
		nodes := written[owner]
		slices.SortFunc(nodes, func(a, b ast.Node) int { return cmp.Compare(a.Span().Offset, b.Span().Offset) })
		// Another number of successions pairs none of them.
		if len(nodes) != len(successions[owner]) {
			continue
		}
		for at, want := range successions[owner] {
			fqn := e.names.FQN[nodes[at]]
			subject := e.ids.subjectForNode(nodes[at], fqn)
			for i, end := range []struct{ property, wanted string }{{pSourceFeature, want.source}, {pTargetFeature, want.target}} {
				stated := firstIRI(e.graph, subject, end.property)
				if want.unresolved[i] && len(e.graph.ObjectsView(subject, e.sysml([]string{pSource, pTarget}[i]).Value)) > 0 {
					note := "the graph relates no element by one of its ends, and the notation written for it reads back as relating one"
					if want.undecided[i] {
						note = "the document does not show whether one of its ends relates an element: it leaves out the end's element beside an end naming nothing declared, as the complete document of a succession written with a name a `first` of the body states does, which relates none, and the notation written for it reads back as relating one"
					}
					return &UnsupportedError{What: fmt.Sprintf("the succession %s", fqn), Note: note}
				}
				if stated.Value == "" || end.wanted == "" {
					continue
				}
				reached, ok := addressOf(e.graph, stated)
				if !ok || placeNamed(reached) || reached == end.wanted {
					continue
				}
				if placeNamed(end.wanted) {
					// A member named by its place is the one read back there, whatever name it takes.
					if place, placed := e.names.Positional[declared[reached]]; !placed || place == end.wanted {
						continue
					}
				}
				return &UnsupportedError{
					What: fmt.Sprintf("the succession %s", fqn),
					Note: fmt.Sprintf("the notation written for it reads back as sequencing %s where the graph states %s", reached, end.wanted),
				}
			}
			if source, ok := e.graph.Object(subject, e.sysml(pSourceFeature).Value); want.twice && ok && source.IsIRI() {
				return &UnsupportedError{
					What: fmt.Sprintf("the succession %s", fqn),
					Note: "the document lists one feature as both of its related features, and the notation written for it reads back listing it once",
				}
			}
			if related := len(e.graph.ObjectsView(subject, e.sysml(pRelatedFeature).Value)); want.related >= 0 && want.related != related {
				return &UnsupportedError{
					What: fmt.Sprintf("the succession %s", fqn),
					Note: fmt.Sprintf("the notation written for it reads back relating %d features where the graph states %d", related, want.related),
				}
			}
		}
	}
	return nil
}

// namedByReference reports whether a usage read back under fqn references a feature by a stated subsetting.
func (e *encoder) namedByReference(fqn string) bool {
	for node, name := range e.names.FQN {
		if name != fqn {
			continue
		}
		for _, relationship := range e.graph.ObjectsView(e.ids.subjectForNode(node, fqn), e.sysml(pOwnedRelationship).Value) {
			if e.graph.Type(relationship) == e.sysml(mReferenceSubsetting).Value && !e.graph.BoolValue(relationship, e.sysml(pIsImplied).Value) {
				return true
			}
		}
	}
	return false
}

// placeNamed reports a qualified name whose last segment names a member by its place.
func placeNamed(qname string) bool {
	segments := naming.Segments(qname)
	return len(segments) > 0 && naming.PositionalSegment(segments[len(segments)-1])
}

// positionalName reports a qualified name with a segment naming a member by its place.
func positionalName(qname string) bool {
	return strings.Contains(qname, "::@")
}

// donesReach reports whether every `then done;` among owner's members, read back, reaches the feature
// target names: the `done` owner inherits, which is not every library feature of that name.
func (e *encoder) donesReach(owner ast.Node, target string) bool {
	if owner == nil {
		return false
	}
	_, members := naming.DeclaredNameAndMembers(owner)
	for _, member := range members {
		edge, ok := member.(*ast.SuccessionEdge)
		if !ok || !thenDone(edge) {
			continue
		}
		related := e.ids.model.ConnectorRelatedFeaturesByEnd(e.ids.declSym[edge])
		if len(related) != 2 {
			return false
		}
		if _, reached, ok := e.linked(related[1], true); !ok || reached != target {
			return false
		}
	}
	return true
}

// thenDone reports whether edge is written `then done;`, with or without multiplicities.
func thenDone(edge *ast.SuccessionEdge) bool {
	if _, final := edge.TargetMember.(*ast.FinalNode); final {
		return true
	}
	name := edge.Target
	return name != nil && len(name.Parts) == 1 && name.Parts[0].Text == "done"
}

// checkVariants refuses a `variant x;` written for a variant whose x does not
// reach, from the variation, the feature the variant references.
func (e *encoder) checkVariants(variants map[string]string, declared map[string]ast.Node) error {
	for fqn, target := range variants {
		usage, ok := declared[fqn].(*ast.Usage)
		if !ok || !usage.IsVariantReference() || referencesFeature(usage) {
			return &UnsupportedError{
				What: fmt.Sprintf("the variant %s", fqn),
				Note: "the notation written for it does not read back as a variant reference, so the feature it names cannot be checked",
			}
		}
		if sym := e.ids.declSym[usage]; sym != nil {
			if _, reached, ok := e.linked(e.ids.model.ReferencedFeature(sym), true); ok && reached == target {
				continue
			}
		}
		return &UnsupportedError{
			What: fmt.Sprintf("the variant %s", fqn),
			Note: fmt.Sprintf("`variant %s` does not name %s from the variation it is written in, so the notation cannot state it", nameText(usage.Ident.Name), target),
		}
	}
	return nil
}

// writtenTarget is the qualified name of the element a written reference names:
// the alias it is written through, else what it resolves to, else its text.
func (e *encoder) writtenTarget(ref resolve.Reference) string {
	if alias, ok := e.res.PartAlias(ref.QN, len(ref.QN.Parts)-1); ok {
		if fqn, ok := e.names.FQN[alias.Decl]; ok {
			return fqn
		}
	}
	if _, fqn, ok := e.linked(e.res.ProbeReference(ref)); ok {
		return fqn
	}
	return qualifiedText(ref.QN)
}

// readNotation parses text as the language name's extension says, or as an
// extensionless buffer when it has none.
func readNotation(name string, text []byte) (*source.SourceFile, *ast.RootNamespace, bool) {
	file := source.New(name, text)
	p := parser.New(file)
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		return nil, nil, false
	}
	return file, root, true
}

// spellingFor is the first of spellings every occurrence resolves to the
// element target names.
func (e *encoder) spellingFor(refs []resolve.Reference, spellings []string, target string) (string, bool) {
	for _, spelling := range spellings {
		if e.resolvesTo(refs, spelling, target) {
			return spelling, true
		}
	}
	return "", false
}

// spelledName is the qualified name written as text, on a fresh node: the
// resolver memoizes by node.
func spelledName(text string) *ast.QualifiedName {
	qn := &ast.QualifiedName{}
	if rest, ok := strings.CutPrefix(text, "$::"); ok {
		qn.Global, text = true, rest
	}
	for _, segment := range naming.Segments(text) {
		qn.Parts = append(qn.Parts, ast.NameSegment{Text: identityName(segment)})
	}
	return qn
}

// resolvesTo reports whether every occurrence spelled that way reads as target;
// the spelling the rendering wrote is judged by how the rendering read it.
func (e *encoder) resolvesTo(refs []resolve.Reference, spelling, target string) bool {
	for _, ref := range refs {
		qn := spelledName(spelling)
		var sym *symbols.Symbol
		var ok bool
		if qualifiedText(ref.QN) == spelling {
			qn = ref.QN
			sym, ok = e.links[qn]
		} else {
			sym, ok = e.res.ProbeReference(ref.Spelled(qn))
		}
		if !ok || sym == nil {
			return false
		}
		if _, fqn, ok := e.linked(sym, true); ok && fqn == target {
			continue
		}
		// An element's own identity may already claim a normative target's
		// qualified name; linked refuses to repeat it, so ask the norm itself.
		if fqn := e.normativeFQN(sym); fqn != "" && fqn == target {
			continue
		}
		// The graph links a name written through an alias to that alias.
		if _, fqn, ok := e.linked(e.res.PartAlias(qn, len(qn.Parts)-1)); !ok || fqn != target {
			return false
		}
	}
	return true
}
