package naming

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Table is the qualified-name side table of one document: the name of every
// member node, by which the export, the query API and the symbol facts address it.
type Table struct {
	// FQN is the qualified name of each member node, which is how a succession
	// end the notation leaves unnamed addresses the member it binds.
	FQN map[ast.Node]string
	// Positional is the name a graph stating no effective names gives a member
	// (a declared name claimed among declared names, else its position).
	Positional map[ast.Node]string
	// Earlier are the names a graph of a release through 0.12 gives a member where they are
	// neither of the others: its effective name under its owner's positional name, and, stating
	// no name, its position under its owner's name.
	Earlier map[ast.Node][]string
	// Declared holds every qualified name a member of the document claimed.
	Declared map[string]bool
	// Absorbed marks the FinalNode a member-attached `then` introduces: the
	// target end of the following succession, written as that edge, not itself.
	Absorbed map[ast.Node]bool
	// TargetTransitions marks the `then x;` edges of state bodies that are TargetTransitionUsages
	// (ast.IsStateTargetTransition): a TransitionUsage owning the succession, not the succession itself.
	TargetTransitions map[ast.Node]bool
	// Preceding is the member a `then` after each member sequences from: the last
	// member before it that is not itself an edge, as the parser reads it.
	Preceding map[ast.Node]ast.Node
	// Introduced is the member a member-attached `then` sequences to: the one
	// written right after the keyword, whose edge follows it in the body.
	Introduced map[ast.Node]ast.Node
	// Payloads holds the PayloadFeature each flow's `of` clause declares, keyed
	// by the flow: the declared feature of `of p : T`, or one made up for `of T`.
	Payloads        map[*ast.Usage]*ast.Usage
	PayloadFeatures map[*ast.Usage]bool

	positionalTaken map[string]bool
	consumed        map[ast.Node]bool
	declSym         map[ast.Node]*symbols.Symbol
	model           *semantics.Model
	file            *source.SourceFile
	// document owns the root members named by position: the document's segment
	// in a model of several documents (BuildInModel), and nothing otherwise.
	document string
}

// PayloadCollision is the error of a flow payload identified as a body member
// is too, which no naming can tell apart.
type PayloadCollision struct {
	Payload *ast.Usage
	Name    string
}

func (e *PayloadCollision) Error() string {
	return fmt.Sprintf("the payload at offset %d is identified as %s, which a body member is named too", e.Payload.Span().Offset, e.Name)
}

// Build names every member of root. The identity table says which annotations
// were consumed into element ids, which then take no position among members.
func Build(file *source.SourceFile, root *ast.RootNamespace, model *semantics.Model, ids *identity.Table) (*Table, error) {
	return build(file, root, model, ids, "")
}

// BuildInModel is Build for a document of a model of several: a root member named by its
// position is named under its document (DocumentSegment), every document having that position.
func BuildInModel(file *source.SourceFile, root *ast.RootNamespace, model *semantics.Model, ids *identity.Table) (*Table, error) {
	return build(file, root, model, ids, DocumentSegment(file.Name()))
}

func build(file *source.SourceFile, root *ast.RootNamespace, model *semantics.Model, ids *identity.Table, document string) (*Table, error) {
	t := &Table{
		document:          document,
		FQN:               map[ast.Node]string{},
		Positional:        map[ast.Node]string{},
		Earlier:           map[ast.Node][]string{},
		Declared:          map[string]bool{},
		Absorbed:          map[ast.Node]bool{},
		Preceding:         map[ast.Node]ast.Node{},
		Introduced:        map[ast.Node]ast.Node{},
		TargetTransitions: map[ast.Node]bool{},
		Payloads:          map[*ast.Usage]*ast.Usage{},
		PayloadFeatures:   map[*ast.Usage]bool{},
		positionalTaken:   map[string]bool{},
		consumed:          map[ast.Node]bool{},
		declSym:           map[ast.Node]*symbols.Symbol{},
		model:             model,
		file:              file,
	}
	if ids != nil {
		for _, sym := range ids.Symbols() {
			info, ok := ids.Info(sym)
			if !ok {
				continue
			}
			if sym.Decl != nil {
				t.declSym[sym.Decl] = sym
			}
			if info.Annotated {
				for _, d := range info.Declarations {
					t.consumed[d.Node] = true
				}
			}
			if info.Scope != nil {
				for _, d := range info.Scope.Declarations {
					t.consumed[d.Node] = true
				}
			}
		}
	}
	if err := t.collect(root.Members, "", ""); err != nil {
		return nil, err
	}
	return t, nil
}

// Skip reports whether node is an identity annotation consumed into element
// ids rather than a member of the model.
func (t *Table) Skip(node ast.Node) bool { return t.consumed[node] }

// Kept filters members to the ones that take a position: every member but a
// consumed identity annotation.
func (t *Table) Kept(members []ast.Node) []ast.Node {
	out := make([]ast.Node, 0, len(members))
	for _, member := range members {
		if node, _ := UnwrapMember(member); node != nil && t.Skip(node) {
			continue
		}
		out = append(out, member)
	}
	return out
}

// EffectiveName is MemberName completed by the model: a feature its clause
// leaves nameless is named by the feature it implicitly redefines (KerML 1.1 §8.3.3.3).
func (t *Table) EffectiveName(node ast.Node) Name {
	if name := MemberName(node); name.Named {
		return name
	}
	// Only a usage or a subject is so identified: a Membership (`first start;`) names nothing,
	// a chain-referencing `require q.k;` stays positional, a body's node keys its parameter.
	switch node.(type) {
	case *ast.Usage, *ast.SubjectMember:
	default:
		return Name{}
	}
	// An action node's parameter is identified by position: the redefinition naming it is an implied one.
	if sym := t.declSym[node]; sym != nil && sym.IsFeature() && t.model != nil && !t.model.NamedByNodeParameterRole(sym) {
		name, named := t.model.EffectiveNamed(sym)
		return Name{Text: name, Named: named}
	}
	return Name{}
}

// statedName is the name a graph stating no effective names addresses node by:
// the one it declares, else its short name.
func statedName(node ast.Node, declared Name) Name {
	if declared.Named {
		return declared
	}
	if id, ok := symbols.DeclIdent(node); ok && id.HasShortName() {
		return Name{Text: id.ShortName, Named: true}
	}
	return declared
}

func (t *Table) collect(members []ast.Node, owner, position string) error {
	return t.collectFrom(members, 0, owner, position)
}

// collectFrom is collect with the members' positions starting at offset (MemberOffset).
func (t *Table) collectFrom(members []ast.Node, offset int, owner, position string) error {
	kept := t.Kept(members)
	// last and beforeLast are the latest members a `then` sequences from; a member-attached
	// `then` follows its target prev, so its source is the latest of them before prev.
	var last, beforeLast, prev ast.Node
	for at, member := range kept {
		i := at + offset
		node, _ := UnwrapMember(member)
		if node == nil {
			continue
		}
		t.sequence(node, last, beforeLast, prev)
		if ast.IsSuccessionSource(node) {
			last, beforeLast = node, last
		}
		prev = node
		if at+1 < len(kept) {
			t.absorbFinal(node, kept[at+1])
		}
		declared, children := DeclaredNameAndMembers(node)
		t.markTargetTransitions(node, children)
		name := t.EffectiveName(node)
		fqn := t.qualify(owner, name, i)
		if fqn == "" {
			continue
		}
		// A member whose own name is taken is identified by its position.
		if name.Named && t.Declared[fqn] {
			fqn = t.positionalIn(owner, i)
		}
		t.FQN[node] = fqn
		positional := t.qualify(position, statedName(node, declared), i)
		if statedName(node, declared).Named && t.positionalTaken[positional] {
			positional = t.positionalIn(position, i)
		}
		t.positionalTaken[positional] = true
		if positional != fqn {
			t.Positional[node] = positional
		}
		earlierNames := []string{t.qualify(position, name, i)}
		if !statedName(node, declared).Named {
			earlierNames = append(earlierNames, t.positionalIn(owner, i))
		}
		for _, earlier := range earlierNames {
			if earlier != fqn && earlier != positional && !slices.Contains(t.Earlier[node], earlier) {
				t.Earlier[node] = append(t.Earlier[node], earlier)
			}
		}
		t.nameTriggerPayload(node, fqn)
		t.Declared[fqn] = true
		if err := t.collectFrom(children, MemberOffset(node), fqn, positional); err != nil {
			return err
		}
		if err := t.collectPrefixes(node, fqn, positional, t.PrefixIndex(node)); err != nil {
			return err
		}
		t.collectCrossFeature(node, fqn)
		if err := t.collectPayload(node, fqn); err != nil {
			return err
		}
	}
	return nil
}

// qualify is Qualify, an unnamed root member named as positionalIn names it.
func (t *Table) qualify(owner string, name Name, index int) string {
	if !name.Named {
		return t.positionalIn(owner, index)
	}
	return Qualify(owner, name, index)
}

// positionalIn is Positional, a root member's position taken under its document.
func (t *Table) positionalIn(owner string, index int) string {
	if owner == "" {
		owner = t.document
	}
	return Positional(owner, index)
}

// absorbFinal records a final node the member after it, a succession targeting it, absorbs.
func (t *Table) absorbFinal(node, following ast.Node) {
	if _, done := node.(*ast.FinalNode); !done {
		return
	}
	next, _ := UnwrapMember(following)
	if edge, ok := next.(*ast.SuccessionEdge); ok && edge.TargetMember == node {
		t.Absorbed[node] = true
	}
}

// markTargetTransitions records the successions among node's children that are transitions targeting a state.
func (t *Table) markTargetTransitions(node ast.Node, children []ast.Node) {
	for _, child := range children {
		if edge, ok := child.(*ast.SuccessionEdge); ok && ast.IsStateTargetTransition(node, edge) {
			t.TargetTransitions[edge] = true
		}
	}
}

// nameTriggerPayload names a transition's trigger payload: a parameter of the transition's trigger action.
func (t *Table) nameTriggerPayload(node ast.Node, fqn string) {
	transition, ok := node.(*ast.TransitionMember)
	if !ok {
		return
	}
	if payload := TriggerPayload(t.file, transition); payload != nil && payload == transition.Trigger {
		t.FQN[payload] = Qualify(fqn+"::"+TriggerSegment, ParamName(payload), 0)
	}
}

// sequence records what a `then` at node sequences from (Preceding) and, for a
// member-attached one, the member it follows (Introduced).
func (t *Table) sequence(node, last, beforeLast, prev ast.Node) {
	preceding := last
	if edge, ok := node.(*ast.SuccessionEdge); ok && edge.TargetImplied && prev != nil {
		t.Introduced[node] = prev
		if prev == last {
			preceding = beforeLast
		}
	}
	if preceding != nil {
		t.Preceding[node] = preceding
	}
}

// collectPayload names the payload feature a flow's `of` clause declares, which
// the flow owns after its body members and prefixes; `of T` is named by position.
func (t *Table) collectPayload(node ast.Node, owner string) error {
	u, ok := node.(*ast.Usage)
	if !ok {
		return nil
	}
	payload := t.PayloadOf(u)
	if payload == nil {
		return nil
	}
	index := t.CrossFeatureIndex(u)
	fqn := Qualify(owner, identName(payload.Ident), index)
	// A payload whose name a body member took first is identified by its position.
	if payload.Ident.HasName() && t.Declared[fqn] {
		fqn = Positional(owner, index)
	}
	if t.Declared[fqn] {
		return &PayloadCollision{Payload: payload, Name: fqn}
	}
	t.FQN[payload] = fqn
	t.Declared[fqn] = true
	return nil
}

// PayloadOf returns the PayloadFeature a flow's `of` clause declares, or nil:
// `of T` and `of T[1]` state only its typing, so a feature is made up to carry them.
func (t *Table) PayloadOf(u *ast.Usage) *ast.Usage {
	if u.FlowEnds == nil || u.FlowEnds.Payload == nil && u.FlowEnds.PayloadDecl == nil {
		return nil
	}
	if payload, ok := t.Payloads[u]; ok {
		return payload
	}
	payload := u.FlowEnds.PayloadDecl
	if payload == nil {
		payload = u.FlowEnds.ImpliedPayload()
	}
	t.Payloads[u] = payload
	t.PayloadFeatures[payload] = true
	return payload
}

// collectCrossFeature names the cross feature an end declares ahead of itself
// (`end x1 [m] feature x`), which it owns after its prefixes.
func (t *Table) collectCrossFeature(node ast.Node, owner string) {
	u, ok := node.(*ast.Usage)
	if !ok || u.CrossFeature == nil {
		return
	}
	cross := u.CrossFeature
	fqn := Qualify(owner, identName(cross.Ident), t.CrossFeatureIndex(u))
	if t.Declared[fqn] {
		fqn = Positional(owner, t.CrossFeatureIndex(u))
	}
	t.FQN[cross] = fqn
	t.Declared[fqn] = true
}

// CrossFeatureIndex is the position an end's cross feature takes among the
// members it owns: after its kept body members and its prefix annotations.
func (t *Table) CrossFeatureIndex(u *ast.Usage) int {
	index := len(t.Kept(BodyMembers(u)))
	for _, prefix := range u.Prefixes {
		if prefix != nil && !t.Skip(prefix) {
			index++
		}
	}
	return index
}

// PrefixIndex is the position a declaration's first `#M` prefix annotation takes among the members it
// owns: after its kept members, which follow the arguments a send node owns as parameters.
func (t *Table) PrefixIndex(node ast.Node) int {
	_, children := DeclaredNameAndMembers(node)
	return MemberOffset(node) + len(t.Kept(children))
}

// MemberOffset is the position node's first body member takes among the members it owns: after the
// arguments a send node owns as parameters (SysML.xtext SendNode), and first in any other declaration.
func MemberOffset(node ast.Node) int {
	send, ok := node.(*ast.SendStatement)
	if usage, named := node.(*ast.Usage); named {
		send, ok = NodeStatement(usage).(*ast.SendStatement)
	}
	if !ok {
		return 0
	}
	offset := 0
	_, written := SendArguments(send)
	for _, stated := range written {
		if stated {
			offset++
		}
	}
	return offset
}

// SendArguments are a send's payload, sender and receiver in parameter order, and which of the three slots
// its head states: a `to` alone states an empty sender slot, a `via` or `to` with no message an empty payload
// slot, and a head with neither no slot at all (SysML.xtext SendNode, SenderReceiverPart).
func SendArguments(send *ast.SendStatement) (arguments [3]ast.Node, written [3]bool) {
	arguments[0], written[0] = send.Message, send.Message != nil || send.Target != nil
	switch {
	case send.IsVia:
		arguments[1], written[1] = send.Target, true
		if send.Receiver != nil {
			arguments[2], written[2] = send.Receiver, true
		}
	case send.Target != nil:
		written[1] = true
		arguments[2], written[2] = send.Target, true
	}
	return arguments, written
}

// collectPrefixes names a declaration's `#M` prefix annotations, which take the
// positions after its kept body members, and the members of their bodies.
func (t *Table) collectPrefixes(node ast.Node, owner, position string, index int) error {
	for _, prefix := range DeclaredPrefixes(node) {
		if prefix == nil || t.Skip(prefix) {
			continue
		}
		fqn := Positional(owner, index)
		t.FQN[prefix] = fqn
		if position != owner {
			t.Earlier[prefix] = []string{Positional(position, index)}
		}
		t.Declared[fqn] = true
		if err := t.collect(prefix.Body, fqn, fqn); err != nil {
			return err
		}
		index++
	}
	return nil
}
