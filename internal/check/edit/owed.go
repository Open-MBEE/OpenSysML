package edit

import (
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
)

// owedRefs are the references a session's deletes left written to what they removed. Each is
// owed a later operation that rewrites or removes it, and is judged when the session ends.
type owedRefs struct {
	refs []owedRef
}

// owedRef is one reference to the element operation op removed: the byte its name starts at in
// doc as the operations so far left it, and the declaration it is written in.
type owedRef struct {
	op       int
	target   string
	doc      string
	offset   int
	referrer Referrer
}

// owe records the references the rewritable documents hold to first, which operation i removes.
func (m Model) owe(i int, label string, r *resolve.Resolver, first deletion) {
	set := []deletion{first}
	for _, doc := range m.workspaceDocuments() {
		root, rootScope, ok := m.documentRoot(doc)
		if _, rewritable := m.inDocument(doc); !ok || !rewritable {
			continue
		}
		for _, ref := range resolve.References(root, rootScope) {
			if ref.QN == nil {
				continue
			}
			r.ResolveReference(ref)
			for j, part := range ref.QN.Parts {
				seg, ok := r.PartSymbol(ref.QN, j)
				if !ok || isDeclaration(doc, part.Span, seg) || !coveredByAny(seg, set) {
					continue
				}
				referrer, ok := m.referrer(doc, ref, part.Span.Offset)
				if !ok || referrer.coveredBy(set) {
					continue
				}
				m.owed.refs = append(m.owed.refs, owedRef{
					op: i, target: label, doc: doc, offset: part.Span.Offset, referrer: referrer.referrer(),
				})
			}
		}
	}
}

// rebase moves the references past the splices one operation applied, each naming its document.
// A reference a splice reaches into was rewritten or removed, and is owed nothing more.
func (o *owedRefs) rebase(splices []splice) {
	kept := o.refs[:0]
	for _, ref := range o.refs {
		shift, settled := 0, false
		for _, sp := range splices {
			switch {
			case sp.doc != ref.doc || sp.span.Offset > ref.offset:
			case sp.span.End() <= ref.offset:
				shift += len(sp.text) - sp.span.Len
			default:
				settled = true
			}
		}
		if !settled {
			ref.offset += shift
			kept = append(kept, ref)
		}
	}
	o.refs = kept
}

// settle refuses the first delete whose element the operations left referred to.
func (o *owedRefs) settle(own string) error {
	if len(o.refs) == 0 {
		return nil
	}
	first := o.refs[0]
	for _, ref := range o.refs {
		if ref.op < first.op {
			first = ref
		}
	}
	var referrers []Referrer
	seen := map[Referrer]bool{}
	for _, ref := range o.refs {
		if ref.op == first.op && !seen[ref.referrer] {
			seen[ref.referrer] = true
			referrers = append(referrers, ref.referrer)
		}
	}
	sortReferrers(referrers)
	referring := referring(own, referrers)
	return &Error{
		Failure: FailureDeleteReferenced, OperationIndex: first.op, Referring: referring, Referrers: referrers,
		Message: first.target + " is referenced by " + strings.Join(referring, ", ") + StillReferencedAdvice,
	}
}

// StillReferencedAdvice ends the refusal of a session's delete whose element is still referred to at its end.
const StillReferencedAdvice = ", which the operations leave written"
