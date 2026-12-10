package passes

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// CodeNonstandardNotation marks notation OpenSysML accepts that no production of
// the pinned SysML v2 grammars admits.
const CodeNonstandardNotation = "nonstandard-notation"

// CodeKerMLNotation marks KerML notation used in a SysML file, where the SysML
// grammar has no production for it. Strict mode rejects it too: the pinned
// SysML grammar admits it nowhere.
const CodeKerMLNotation = "kerml-notation"

// CodeTypingKeyword marks a typing a SysML file spells `typed by`, which
// SysML spells `:` or `defined by`; analysis rejects it in every mode.
const CodeTypingKeyword = "typing-keyword"

// CodeSysMLNotation marks SysML notation used in a KerML file, which the pinned
// KerML grammar admits nowhere.
const CodeSysMLNotation = "sysml-notation"

// CodeReservedKeywordName marks a recovered declared name spelled as a
// reserved keyword, which analysis rejects in every mode.
const CodeReservedKeywordName = "reserved-keyword-name"

// NonstandardNotationPass reports extension notation and recoverable grammar
// violations without gating later semantic analysis.
type NonstandardNotationPass struct{}

// Level reports the syntax level: the written notation is all it reads.
func (NonstandardNotationPass) Level() PassLevel { return LevelSyntax }

// Run walks the document for extension and language-specific notation, and under
// strict conformance escalates the parser's nonstandard-notation warnings to errors.
func (NonstandardNotationPass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	// A document of no known kind — the REPL and CLI buffer — reads as SysML,
	// the notation its prompt takes; the REPL drops the finding for a snippet it
	// loaded from a .kerml file.
	w := &notationWalker{
		sysml:       ctx.Kind != source.KindKerML,
		severity:    strictSeverity(ctx.Options.Conformance),
		keywordName: keywordNameSpans(ctx.ParseDiagnostics),
		doc:         name,
		lookup:      ctx.Source,
		root:        ctx.Index.DocumentRoot(name),
		resolver:    ctx.Resolver(),
	}
	if w.lookup == nil && ctx.Batch != nil {
		w.lookup = ctx.Batch.Source
	}
	w.bodies = append(w.bodies, bodyFrame{members: root.Members, namespaceish: true})
	w.walk(root.Members)
	w.bodies = w.bodies[:0]
	// The member walk reaches every `typed by` but a body expression's; the
	// document counts its spellings, so the expression sweep runs only when
	// one is left to find.
	if w.typedByReported < root.TypedBy {
		w.typedByInExpressions(root)
	}
	// A misplaced comment and a nonstandard escape are the parser's own warnings, which
	// strict conformance escalates; the escalated finding replaces the warning.
	if ctx.Options.Conformance.IsStrict() {
		for _, d := range ctx.ParseDiagnostics {
			if d.Severity == diag.SeverityWarning && d.Code == CodeNonstandardNotation {
				d.Severity = diag.SeverityError
				w.diags = append(w.diags, d)
			}
		}
	}
	// Notation errors describe the writing, not the recovered model's meaning.
	for i := range w.diags {
		w.diags[i].Notation = true
	}
	return w.diags
}

// notationWalker accumulates the diagnostics of one document.
type notationWalker struct {
	sysml bool
	// severity applies to mode-sensitive extension findings.
	severity diag.Severity
	diags    []diag.Diagnostic
	// inActionBody records that the body being walked admits ActionBodyItem
	// members (SysML.xtext:1367).
	inActionBody bool
	// inStateBody records that the body being walked is a state body, whose
	// one-name `then <target>;` is a target transition rather than a target
	// succession (SysML.xtext TargetTransitionUsage).
	inStateBody bool
	// inKerMLDeclaration counts the enclosing declarations already reported as
	// KerML notation; their members move with them, so are not reported again.
	inKerMLDeclaration int
	// typedByReported counts the `typed by` findings, against RootNamespace.TypedBy.
	typedByReported int
	// keywordName holds the offsets where the parser recovered a keyword written as
	// a name, the only spans keywordAsName escalates.
	keywordName map[int]bool
	// doc names the document being walked; lookup reads its text when the run
	// carries a source lookup, which an indent-preserving fix needs.
	doc    string
	lookup source.Lookup
	// bodies stacks the member lists enclosing the member being walked, so a
	// fix can see the imports already written and where a new one belongs.
	bodies []bodyFrame
	// root and resolver read whether the name `StateMachines` still reaches the
	// library package, nil where the run carries no index.
	root     *symbols.Scope
	resolver *resolve.Resolver
}

// bodyFrame is one enclosing member list: the members it declares and whether
// it is the body of a namespace or package, where a fix places an import.
type bodyFrame struct {
	members      []ast.Node
	namespaceish bool
}

// keywordNameSpans collects where the parser recovered a keyword written as a name,
// which is the parser's own reading of the text rather than a re-derivation of it.
func keywordNameSpans(diags []diag.Diagnostic) map[int]bool {
	spans := map[int]bool{}
	for _, d := range diags {
		if d.Code == CodeReservedKeywordName {
			spans[d.Span.Offset] = true
		}
	}
	return spans
}

// hasParseError reports whether the parser errored on the document.
func hasParseError(diags []diag.Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == diag.SeverityError {
			return true
		}
	}
	return false
}

// walk reports the extension notation in a member list and descends into the
// bodies its members carry.
func (w *notationWalker) walk(members []ast.Node) {
	var previous ast.Node
	for i, member := range members {
		unwrapped := kit.UnwrapMembership(member)
		w.targetSuccession(unwrapped, previous)
		w.doneAfterSubaction(unwrapped, members[:i])
		if !isMemberAttachedSuccession(unwrapped) {
			previous = unwrapped
		}
		switch n := unwrapped.(type) {
		case *ast.Namespace:
			w.kermlNamespace(n)
			w.keywordAsName(n.Ident)
			w.walkPackageMembers(n.Members)
		case *ast.Package:
			w.keywordAsName(n.Ident)
			w.walkPackageMembers(n.Members)
		case *ast.Definition:
			reported := w.kermlDeclaration(n, n.Keyword)
			w.kermlRelationships(n.Relationships)
			w.typedByPrefixes(n.Prefixes)
			w.sysmlDeclaration(n, n.Keyword)
			w.prefixBeforeIndividual(n.Prefixes, n.IndividualKeyword)
			w.caseKeyword(n, n.Keyword, n.HasDefKeyword)
			w.keywordAsName(n.Ident)
			w.walkDeclaration(n.Members, n)
			w.leaveKerMLDeclaration(reported)
		case *ast.Usage:
			reported := w.kermlDeclaration(n, n.Keyword)
			w.kermlRelationships(n.Relationships)
			if n.CrossFeature != nil {
				w.kermlRelationships(n.CrossFeature.Relationships)
			}
			w.typedByPrefixes(n.Prefixes)
			w.sysmlDeclaration(n, n.Keyword)
			w.prefixBeforeIndividual(n.Prefixes, n.IndividualKeyword)
			w.caseKeyword(n, n.Keyword, false)
			w.keywordAsName(n.Ident)
			w.indexedEnds(n)
			w.walkDeclaration(n.Members, n)
			w.leaveKerMLDeclaration(reported)
		case *ast.Import:
			w.stateActivityImport(n)
			w.walk(n.Body)
		// An alias and a named multiplicity are the remaining members that parse
		// with a keyword for a name; the rest do not parse at all, so no span reaches here.
		case *ast.Alias:
			w.keywordAsName(n.Ident)
			w.walk(n.Body)
		case *ast.PrefixMetadata:
			w.typedByPrefixes([]*ast.PrefixMetadata{n})
			w.walkActionBody(ast.NodeBodyMembers(n))
		case *ast.MultiplicityDecl:
			reported := w.kermlDeclaration(n, "multiplicity")
			w.keywordAsName(n.Ident)
			w.walk(n.Members)
			w.leaveKerMLDeclaration(reported)
		case *ast.ConstraintMember:
			if i == len(members)-1 {
				w.conditionTerminator(n)
			}
			w.walk(n.Body)
		case *ast.SubjectMember:
			w.kermlRelationships(n.Relationships)
			w.walkActionBody(ast.NodeBodyMembers(n))
		case *ast.AssumeMember:
			w.kermlRelationships(n.Relationships)
			w.walk(n.Body)
		case *ast.RequireMember:
			w.kermlRelationships(n.Relationships)
			w.walk(n.Body)
		case *ast.StateNode:
			w.stateNode(n)
		case *ast.PseudostateNode:
			w.pseudostate(n)
		case *ast.InitialNode:
			// `first a then b { … }` ends in the succession's UsageBody (SysML.xtext:1698).
			w.walkDeclaration(n.Members, n)
		case *ast.DecisionNode:
			w.walkActionBody(n.Members)
		case *ast.TransitionMember:
			w.transition(n)
			w.transitionEffect(n)
			w.walkActionBody(n.Effect)
			w.walkActionBody(n.Members)
		case *ast.SuccessionEdge:
			// `then b { … }` ends in the succession's UsageBody (SysML.xtext:1698).
			w.walkDeclaration(n.Members, n)
		case *ast.EntryMember:
			w.walkActionBody(n.Actions)
		case *ast.DoMember:
			w.walkActionBody(n.Actions)
		case *ast.ExitMember:
			w.walkActionBody(n.Actions)
		case *ast.IfActionNode:
			for _, branch := range n.Branches() {
				w.walkActionBody(branch.Body)
			}
		case *ast.WhileLoopActionNode:
			w.kermlRelationships(n.VariableRelationships)
			w.walkActionBody(n.Body)
		default:
			w.walkActionBody(ast.NodeBodyMembers(n))
		}
	}
}

// walkDeclaration walks the body of a declaration under the body kind that
// declaration opens.
func (w *notationWalker) walkDeclaration(members []ast.Node, declaration ast.Node) {
	action, state := w.inActionBody, w.inStateBody
	w.inActionBody = admitsActionBodyItems(declaration)
	w.inStateBody = isStateDeclaration(declaration)
	w.bodies = append(w.bodies, bodyFrame{members: members})
	w.walk(members)
	w.bodies = w.bodies[:len(w.bodies)-1]
	w.inActionBody, w.inStateBody = action, state
}

// walkPackageMembers walks a namespace or package body, the member lists a fix
// may add an import to; such a body admits no action or state items.
func (w *notationWalker) walkPackageMembers(members []ast.Node) {
	action, state := w.inActionBody, w.inStateBody
	w.inActionBody, w.inStateBody = false, false
	w.bodies = append(w.bodies, bodyFrame{members: members, namespaceish: true})
	w.walk(members)
	w.bodies = w.bodies[:len(w.bodies)-1]
	w.inActionBody, w.inStateBody = action, state
}

// walkActionBody walks the body of an action node, which is an ActionBody
// wherever the node itself is written.
func (w *notationWalker) walkActionBody(members []ast.Node) {
	if len(members) == 0 {
		return
	}
	action := w.inActionBody
	w.inActionBody = true
	w.walk(members)
	w.inActionBody = action
}

// walkStateBody walks a state body's members, where a one-name `then
// <target>;` spells the target of an entry transition.
func (w *notationWalker) walkStateBody(members []ast.Node) {
	if len(members) == 0 {
		return
	}
	action, state := w.inActionBody, w.inStateBody
	w.inActionBody, w.inStateBody = false, true
	w.walk(members)
	w.inActionBody, w.inStateBody = action, state
}

// isStateDeclaration reports whether the declaration opens a state body.
func isStateDeclaration(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.Definition:
		return n.Kind == ast.DefState
	case *ast.Usage:
		return n.Kind == ast.UsageState
	}
	return false
}

// admitsActionBodyItems reports whether the body a declaration opens is an
// ActionBody (SysML.xtext:1361) or one that includes ActionBodyItem: a
// CalculationBody (:1947) or a CaseBody (:2183).
func admitsActionBodyItems(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.Definition:
		switch n.Kind {
		case ast.DefAction, ast.DefCalc, ast.DefConstraint, ast.DefBehavior, ast.DefPredicate:
			return true
		case ast.DefCase, ast.DefAnalysisCase, ast.DefVerificationCase, ast.DefUseCase:
			return true
		}
	case *ast.Usage:
		switch n.Kind {
		case ast.UsageAction, ast.UsageStep, ast.UsageCalc, ast.UsageExpr, ast.UsageConstraint:
			return true
		case ast.UsageCase, ast.UsageAnalysisCase, ast.UsageVerificationCase, ast.UsageUseCase:
			return true
		case ast.UsageTransition, ast.UsagePredicate, ast.UsageBehavior:
			return true
		}
	}
	return false
}

// targetSuccession reports a one-name `then <target>;`, `if <guard> then
// <target>;` or `else <target>;` whose preceding member the grammar admits no
// target succession after. ActionBodyItem (SysML.xtext:1367) hangs
// TargetSuccessionMember off an ActionNodeMember, a BehaviorUsageMember or an
// InitialNodeMember alone, so after a `succession`, a comment or a structural
// usage the pilot has no production for it and its source is unstated.
func (w *notationWalker) targetSuccession(n, previous ast.Node) {
	keyword := targetSuccessionKeyword(n)
	if keyword == "" || !w.sysml {
		return
	}
	notation := "`" + keyword + " <target>;`"
	if keyword == "if" {
		notation = "`if <guard> then <target>;`"
	}
	// TargetSuccessionMember is an ActionBodyItem (SysML.xtext:1367), and a
	// state body reads the same notation as a target transition; anywhere else
	// the member sequences nothing the grammar admits.
	if !w.inActionBody && !w.inStateBody {
		w.extension(keywordSpan(n, keyword), notation+" outside an action or state body",
			"a target succession sequences members of an action, calculation or case body, "+
				"and a state body reads it as a target transition; this body admits neither")
		return
	}
	if kind := subactionWithoutTransition(previous); kind != "" {
		// StateBodyItem (SysML.xtext:1766-1769) hangs EntryTransitionMember off an EntryActionMember alone.
		w.extension(keywordSpan(n, keyword), notation+" after a state's `"+kind+"` action",
			"a state body sequences a target from its `entry` action or from a state before it, "+
				"and no member may sequence from its `do` or `exit` action")
		return
	}
	if previous == nil || admitsTargetSuccession(previous) {
		return
	}
	w.extension(keywordSpan(n, keyword), notation+" after a member that is not an action node",
		"a target succession sequences from the member written right before it, so only an action node, "+
			"a behavior usage, a one-ended `first <node>;` or another target succession may precede it")
}

// doneAfterSubaction reports the `then done;` written right after a state's `do` or `exit` action, which the
// parser reads as a succession to a done node: the same form StateBodyItem admits no production for.
func (w *notationWalker) doneAfterSubaction(n ast.Node, before []ast.Node) {
	edge, ok := n.(*ast.SuccessionEdge)
	if !ok || !w.sysml || !w.inStateBody || !isMemberAttachedSuccession(n) || edge.SourceMember == nil || len(before) == 0 {
		return
	}
	// The done node is the keywordless usage the parser adds right before its succession.
	if done, ok := kit.UnwrapMembership(before[len(before)-1]).(*ast.Usage); !ok || done.Keyword != "" || done.Ident.Name != ast.DoneFeature {
		return
	}
	if kind := subactionWithoutTransition(kit.UnwrapMembership(edge.SourceMember)); kind != "" {
		w.extension(keywordSpan(n, "then"), "`then <target>;` after a state's `"+kind+"` action",
			"a state body sequences a target from its `entry` action or from a state before it, "+
				"and no member may sequence from its `do` or `exit` action")
	}
}

// subactionWithoutTransition is the keyword of a state's `do` or `exit` action, which the grammar admits no
// transition after, "" for any other member.
func subactionWithoutTransition(previous ast.Node) string {
	switch previous.(type) {
	case *ast.DoMember:
		return "do"
	case *ast.ExitMember:
		return "exit"
	}
	return ""
}

// isMemberAttachedSuccession reports the edge a member-attached `then` (`then
// action a;`) desugars to, which is no member the author wrote between the two
// it sequences.
func isMemberAttachedSuccession(n ast.Node) bool {
	edge, ok := n.(*ast.SuccessionEdge)
	return ok && edge.SourceImplied && edge.TargetImplied
}

// targetSuccessionKeyword is the keyword that opens a one-name target succession,
// "" for any other member: an edge naming both ends, or the edge a
// member-attached `then` desugars to, states its own source.
func targetSuccessionKeyword(n ast.Node) string {
	switch edge := n.(type) {
	case *ast.SuccessionEdge:
		if edge.TargetImplied || !(edge.SourceImplied || edge.SourceMember != nil) {
			return ""
		}
		return "then"
	case *ast.ControlFlowEdge:
		if edge.TargetImplied || !(edge.SourceImplied || edge.SourceMember != nil) {
			return ""
		}
		if edge.IsElse {
			return "else"
		}
		return "if"
	}
	return ""
}

// admitsTargetSuccession reports whether the grammar admits a target succession
// right after the member: an action node, a behavior usage, a one-ended
// `first <node>;` or a target succession continuing the same chain.
func admitsTargetSuccession(previous ast.Node) bool {
	switch n := previous.(type) {
	case *ast.InitialNode:
		return n.Successor == nil
	case *ast.SuccessionEdge, *ast.ControlFlowEdge:
		return targetSuccessionKeyword(n) != ""
	case *ast.TransitionMember:
		// A sourceless transition is a TargetTransitionUsage or an entry
		// transition, which chains like a target succession.
		return n.Source == nil
	case *ast.Usage:
		return isBehaviorUsage(n.Kind)
	case *ast.ForkNode, *ast.JoinNode, *ast.MergeNode, *ast.DecisionNode, *ast.ActionExecutionNode,
		*ast.AssignmentActionNode, *ast.PerformActionNode, *ast.WhileLoopActionNode, *ast.IfActionNode,
		*ast.SendStatement, *ast.TerminateStatement, *ast.AcceptActionUsage,
		*ast.StateNode, *ast.SubstateMember, *ast.EntryMember, *ast.PseudostateNode:
		return true
	}
	return false
}

// isBehaviorUsage reports whether a usage of the kind is a BehaviorUsageElement
// (SysML.xtext:679), the usages an action body sequences by position.
func isBehaviorUsage(kind ast.UsageKind) bool {
	switch kind {
	case ast.UsageAction, ast.UsageCalc, ast.UsageState, ast.UsageConstraint, ast.UsageRequirement,
		ast.UsageConcern, ast.UsageFramedConcern, ast.UsageViewpoint, ast.UsageSatisfy, ast.UsageObjective,
		ast.UsageCase, ast.UsageAnalysisCase, ast.UsageVerificationCase, ast.UsageUseCase,
		ast.UsageStep, ast.UsageExpr, ast.UsageBehavior, ast.UsagePredicate, ast.UsageBool:
		return true
	}
	return false
}

// stateActivityImport reports an import of the StateActivity extension library:
// `x.isActive` resolves only by OpenSysML's reading of a feature `featured by`
// a type as a member of the type's usages, which no production of SysML v2 gives.
func (w *notationWalker) stateActivityImport(n *ast.Import) {
	if n.IsExpose || n.Imported == nil || w.root == nil || w.resolver == nil {
		return
	}
	sym, ok := w.resolver.ReadQualified(w.root, n.Imported).Symbol()
	if !ok || sym == nil || w.resolver.Index().LibraryTier(sym) != symbols.TierOpenSysML {
		return
	}
	fqn := symbols.FQNOf(sym)
	if fqn != semantics.StateActivityPackage && !strings.HasPrefix(fqn, semantics.StateActivityPackage+"::") {
		return
	}
	w.extension(n.Imported.Span(), "an import of the `StateActivity` library",
		"neither States.sysml nor StatePerformances.kerml declares `isActive` on a state usage, so a conforming tool leaves `x.isActive` unresolved")
}

// transition reports a `transition` in an action body: only `succession … if …`
// is standard there (SysML.xtext GuardedSuccession); TransitionUsageMember is a StateBodyItem.
func (w *notationWalker) transition(n *ast.TransitionMember) {
	if !w.inActionBody || n.IsSuccession {
		return
	}
	w.extension(keywordSpan(n, "transition"), "`transition` in an action body",
		"only a state body admits TransitionUsageMember; an action body writes a guarded `succession … if … then …`")
}

// transitionEffect reports a transition effect that is no EffectBehaviorUsage
// (SysML v2 8.2.2.18.3): a bare `do { … }` or a written `perform`.
func (w *notationWalker) transitionEffect(n *ast.TransitionMember) {
	if len(n.Effect) != 1 {
		return
	}
	effect, ok := kit.UnwrapMembership(n.Effect[0]).(*ast.Usage)
	if !ok || effect.Kind != ast.UsageAction {
		return
	}
	switch {
	case effect.Keyword == "" && effect.PrefixKeyword == "" && effect.HasBody && !effect.Ident.Declared():
		span := effect.Span()
		span.Len = min(span.Len, 1)
		w.extension(span, "a braced transition effect `do { … }`",
			"EffectBehaviorUsage is empty or a declared perform, accept, send or assignment action; write `do action { … }`")
	case effect.IsPerformedAction() && !effect.PerformKeywordImplied():
		w.extension(keywordSpan(effect, "perform"), "`perform` in a transition effect",
			"the `do` of a transition performs the action PerformActionUsageDeclaration names; write `do a` or `do action a`")
	}
}

// stateNode descends into the members of a state.
func (w *notationWalker) stateNode(n *ast.StateNode) {
	w.walkActionBody(n.Entry)
	w.walkActionBody(n.Do)
	w.walkActionBody(n.Exit)
	w.walkStateBody(n.Substates)
	for _, region := range n.Regions {
		w.walkStateBody(region.States)
	}
}

// pseudostate reports the pseudostates that are ours. `fork` and `join` are not
// among them: both are action node literals a state body admits.
func (w *notationWalker) pseudostate(n *ast.PseudostateNode) {
	switch n.Kind {
	case ast.PseudostateFork, ast.PseudostateJoin:
		return
	}
	annotation, ok := pseudostateAnnotations[n.Kind]
	if !ok {
		return
	}
	name := source.NameText(n.Name)
	written := fmt.Sprintf("`%s %s;`", n.Keyword, name)
	replacement := fmt.Sprintf("#%s state %s;", annotation, name)
	needsImport := true
	switch {
	case w.shadowsStateMachines():
		// A `StateMachines` member hides the library package, so the
		// metadata is spelled from the root and no import is needed.
		replacement = fmt.Sprintf("#$::StateMachines::%s state %s;", annotation, name)
		needsImport = false
	case n.Name == annotation || w.shadowsAnnotation(annotation):
		// A member named like the annotation would shadow it, so the
		// metadata is spelled qualified and no import is needed.
		replacement = fmt.Sprintf("#StateMachines::%s state %s;", annotation, name)
		needsImport = false
	}
	importNote := ""
	if needsImport {
		importNote = " (with `private import StateMachines::*;`)"
	}
	w.extensionFix(keywordSpan(n, n.Keyword), fmt.Sprintf(
		"%s is an OpenSysML extension; write `%s`%s",
		written, replacement, importNote), annotation+"Metadata", needsImport,
		diag.Replace(n.Span(), replacement))
}

// pseudostateAnnotations names the StateMachines metadata definition a
// keyword-spelled pseudostate rewrites as.
var pseudostateAnnotations = map[ast.PseudostateKind]string{
	ast.PseudostateChoice:         "choice",
	ast.PseudostateJunction:       "junction",
	ast.PseudostateShallowHistory: "shallowHistory",
	ast.PseudostateDeepHistory:    "deepHistory",
}

// shadowsAnnotation reports whether a member of an enclosing body declares
// keyword as its name, which the written annotation would resolve to first.
func (w *notationWalker) shadowsAnnotation(keyword string) bool {
	for _, body := range w.bodies {
		for _, member := range body.members {
			if memberDeclaredName(kit.UnwrapMembership(member)) == keyword {
				return true
			}
		}
	}
	return false
}

// shadowsStateMachines reports whether a `StateMachines` member hides the
// library package the annotation spellings name: one declared in an enclosing
// body, or one the name resolves to that is not it.
func (w *notationWalker) shadowsStateMachines() bool {
	if w.shadowsAnnotation("StateMachines") {
		return true
	}
	if w.root == nil || w.resolver == nil {
		return false
	}
	sym, ok := w.resolver.ReadQualified(w.root, ast.QualifiedNameOf("StateMachines")).Symbol()
	return ok && sym != nil && symbols.FQNOf(sym) != "StateMachines"
}

// memberDeclaredName is the name a member declares, "" when it declares none.
func memberDeclaredName(member ast.Node) string {
	switch n := member.(type) {
	case *ast.Namespace:
		return n.Ident.Name
	case *ast.Package:
		return n.Ident.Name
	case *ast.Alias:
		return n.Ident.Name
	case *ast.PrefixMetadata:
		return n.Ident.Name
	case *ast.MultiplicityDecl:
		return n.Ident.Name
	case *ast.SubjectMember:
		return n.Ident.Name
	case *ast.CrossFeatureMember:
		return n.Ident.Name
	case *ast.AssumeMember:
		return n.Ident.Name
	case *ast.RequireMember:
		return n.Ident.Name
	case *ast.Definition:
		return n.Ident.Name
	case *ast.Usage:
		name, _ := ast.EffectiveName(n)
		return name
	case *ast.PseudostateNode:
		return n.Name
	case *ast.InitialNode:
		return n.Name()
	case *ast.SubstateMember:
		return n.Name
	case *ast.TransitionMember:
		return n.Name
	}
	return ""
}

// qualifiedNameText spells a qualified name as `A::B::c`, quoting each
// segment that cannot be written as a basic name.
func qualifiedNameText(qn *ast.QualifiedName) string {
	if qn == nil {
		return ""
	}
	parts := make([]string, 0, len(qn.Parts))
	for _, p := range qn.Parts {
		parts = append(parts, p.Text)
	}
	return source.QualifiedNameOf(parts)
}

// extensionFix reports one construct as an OpenSysML extension and attaches the
// fix rewriting it: the member's own replacement plus the library import when
// needsImport and no enclosing body already makes the metadata visible.
func (w *notationWalker) extensionFix(span source.Span, message, metadata string, needsImport bool, edits ...diag.Edit) {
	if needsImport {
		if edit, ok := w.stateMachinesImport(metadata); ok {
			edits = append(edits, edit)
		}
	}
	w.diags = append(w.diags, diag.Diagnostic{
		Severity: w.severity,
		Span:     span,
		Message:  message,
		Code:     CodeNonstandardNotation,
		Source:   "syntax",
		Fixes: []diag.Fix{{
			Title:     "Rewrite as standard `StateMachines` metadata notation",
			Edits:     edits,
			Preferred: true,
		}},
	})
}

// stateMachinesImport is the edit that inserts `private import StateMachines::*;`
// as the first member of the innermost enclosing namespace body, nil when an
// import already in scope covers the needed metadata definition.
func (w *notationWalker) stateMachinesImport(metadata string) (diag.Edit, bool) {
	for _, body := range w.bodies {
		for _, member := range body.members {
			imp, ok := kit.UnwrapMembership(member).(*ast.Import)
			if !ok || imp.IsExpose {
				continue
			}
			target := qualifiedNameText(imp.Imported)
			if target == "StateMachines" && (imp.Kind == ast.ImportNamespace || imp.IsRecursive) ||
				target == "StateMachines::"+metadata {
				return diag.Edit{}, false
			}
		}
	}
	for i := len(w.bodies) - 1; i >= 0; i-- {
		body := w.bodies[i]
		if !body.namespaceish || len(body.members) == 0 {
			continue
		}
		return diag.InsertLine(body.members[0].Span().Offset,
			"private import StateMachines::*;"), true
	}
	return diag.Edit{}, false
}

// kermlNamespace rejects a `namespace` declaration in a SysML file in every mode:
// no SysML production declares one (SysML 8.2.2.5.1 RootNamespace, 8.2.2.5.2).
func (w *notationWalker) kermlNamespace(n *ast.Namespace) {
	if !w.sysml {
		return
	}
	w.diags = append(w.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     w.declarationKeywordSpan(n, "namespace"),
		Message: "`namespace` is KerML notation: the SysML v2 grammar has no namespace declaration, " +
			"so write `package` here or move the declaration to a .kerml file",
		Code:   CodeKerMLNotation,
		Source: "syntax",
	})
}

// kermlRelationships reports a `featured by` clause in a SysML file: the
// featuring relationship is KerML.xtext:569 only, absent from SysML.xtext.
func (w *notationWalker) kermlRelationships(rels []*ast.Relationship) {
	if !w.sysml || w.inKerMLDeclaration > 0 {
		return
	}
	for _, rel := range rels {
		if rel == nil {
			continue
		}
		if rel.Kind == ast.RelTyping && rel.TypedBy.Len > 0 {
			w.typedBy(rel.TypedBy)
			continue
		}
		if rel.Kind == ast.RelFeaturedBy {
			w.diags = append(w.diags, diag.Diagnostic{
				Severity: w.severity,
				Span:     rel.Span(),
				Message: "`featured by` is KerML notation: the SysML v2 grammar has no featuring clause, " +
					"so move the declaration to a .kerml file",
				Code:   CodeKerMLNotation,
				Source: "syntax",
			})
			continue
		}
		if clause, ok := kermlRelationshipClauses[rel.Kind]; ok {
			w.diags = append(w.diags, diag.Diagnostic{
				Severity: w.severity,
				Span:     rel.Span(),
				Message: fmt.Sprintf("`%s` is KerML notation: the SysML v2 grammar has no %s clause, "+
					"so move the declaration to a .kerml file", clause.spelling, clause.name),
				Code:   CodeKerMLNotation,
				Source: "syntax",
			})
		}
	}
}

// typedByPrefixes reports the metadata usages among prefixes whose typing a
// SysML file spelled `typed by`.
func (w *notationWalker) typedByPrefixes(prefixes []*ast.PrefixMetadata) {
	if !w.sysml || w.inKerMLDeclaration > 0 {
		return
	}
	for _, prefix := range prefixes {
		if prefix != nil && prefix.TypedBy.Len > 0 {
			w.typedBy(prefix.TypedBy)
		}
	}
}

// typedByInExpressions reports `typed by` on a body expression's parameters, which
// the walk does not reach; a reported KerML-only declaration's subtree is skipped.
func (w *notationWalker) typedByInExpressions(root *ast.RootNamespace) {
	if !w.sysml {
		return
	}
	ast.Inspect(root, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Definition:
			return !isKerMLOnlyDeclarationKeyword(n.Keyword)
		case *ast.Usage:
			return !isKerMLOnlyDeclarationKeyword(n.Keyword)
		case *ast.BodyExpr:
			for i := range n.Params {
				w.typedByRelationships(n.Params[i].Relationships)
			}
		}
		return true
	})
}

func (w *notationWalker) typedByRelationships(rels []*ast.Relationship) {
	for _, rel := range rels {
		if rel != nil && rel.Kind == ast.RelTyping && rel.TypedBy.Len > 0 {
			w.typedBy(rel.TypedBy)
		}
	}
}

// typedBy rejects a typing spelled `typed by` in a SysML file (SysML v2 8.2.2.1.2 DEFINED_BY,
// 8.2.2.6.5 TypedBy; KerML 8.2.2.7 TYPED_BY); the fix rewrites the keyword alone.
func (w *notationWalker) typedBy(span source.Span) {
	w.typedByReported++
	w.diags = append(w.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     span,
		Message: "`typed by` is KerML notation: the SysML v2 grammar spells a typing `:` or `defined by`, " +
			"so write `defined by`",
		Code:   CodeTypingKeyword,
		Source: "syntax",
		Fixes: []diag.Fix{{
			Title:     "Write `defined by`",
			Edits:     []diag.Edit{diag.Replace(source.Span{Offset: span.Offset, Len: len("typed")}, "defined")},
			Preferred: true,
		}},
	})
}

// kermlRelationshipClauses names the FeatureRelationshipPart and
// TypeRelationshipPart clauses KerML.xtext admits and SysML.xtext does not, so
// a SysML file carrying one is KerML notation.
var kermlRelationshipClauses = map[ast.RelationshipKind]struct {
	spelling string
	name     string
}{
	ast.RelDisjoint:    {"disjoint from", "disjoining"},
	ast.RelUnions:      {"unions", "unioning"},
	ast.RelIntersects:  {"intersects", "intersecting"},
	ast.RelDifferences: {"differences", "differencing"},
	ast.RelChains:      {"chains", "chaining"},
	ast.RelInverseOf:   {"inverse of", "inverting"},
}

// kermlDeclarationAlternatives names the SysML v2 declaration that takes the
// place of a KerML-only one; a keyword outside the map (`interaction`,
// `multiplicity`) has no SysML spelling and can only move to a .kerml file.
var kermlDeclarationAlternatives = map[string]string{
	"assoc":         "`connection def`",
	"assoc struct":  "`connection def`",
	"behavior":      "`action def`",
	"bool":          "`constraint`",
	"class":         "`occurrence def`",
	"classifier":    "a `… def` form such as `part def`",
	"connector":     "`connection` or `connect` (or `binding` for a binding connector)",
	"datatype":      "`attribute def`",
	"expr":          "`calc`",
	"feature":       "a usage keyword such as `attribute`, `part` or `ref`",
	"function":      "`calc def`",
	"inv":           "`constraint` or `assert constraint`",
	"metaclass":     "`metadata def`",
	"predicate":     "`constraint def`",
	"step":          "`action`",
	"struct":        "`item def` or `part def`",
	"subclassifier": "`specializes` on the definition itself",
}

// isKerMLOnlyDeclarationKeyword reports whether a declaration keyword is a
// literal of the pinned KerML grammar that the pinned SysML grammar does not
// spell, read from the per-language keyword sets of source. A compound keyword
// (`assoc struct`) is classified by its leading word.
func isKerMLOnlyDeclarationKeyword(keyword string) bool {
	word, _, _ := strings.Cut(keyword, " ")
	return source.IsKeywordIn(word, source.KindKerML) && !source.IsKeywordIn(word, source.KindSysML)
}

// kermlDeclaration reports a KerML-only declaration keyword in a SysML file as an error in either
// mode (SysML v2 §8.2.2.1.2), and whether it did, so the walk withholds what its members would repeat.
func (w *notationWalker) kermlDeclaration(n ast.Node, keyword string) bool {
	if !w.sysml || w.inKerMLDeclaration > 0 || keyword == "" || !isKerMLOnlyDeclarationKeyword(keyword) {
		return false
	}
	remedy := "move the declaration to a .kerml file"
	if alternative, ok := kermlDeclarationAlternatives[keyword]; ok {
		remedy = "write " + alternative + " here or " + remedy
	}
	w.diags = append(w.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     w.declarationKeywordSpan(n, keyword),
		Message: fmt.Sprintf("`%s` is KerML notation: the SysML v2 grammar has no %s declaration, so %s",
			keyword, keyword, remedy),
		Code:   CodeKerMLNotation,
		Source: "syntax",
	})
	w.inKerMLDeclaration++
	return true
}

// leaveKerMLDeclaration closes the scope kermlDeclaration opened when it reported.
func (w *notationWalker) leaveKerMLDeclaration(reported bool) {
	if reported {
		w.inKerMLDeclaration--
	}
}

// kermlDeclarationKeywords are the definition and usage keywords the pinned
// KerML grammar spells; a kind keyword outside the set is SysML-only.
var kermlDeclarationKeywords = map[string]bool{
	"assoc": true, "assoc struct": true, "behavior": true, "binding": true, "bool": true,
	"class": true, "classifier": true, "connector": true, "datatype": true,
	"dependency": true, "expr": true, "feature": true, "flow": true,
	"function": true, "interaction": true, "inv": true, "metaclass": true,
	"metadata": true, "multiplicity": true, "predicate": true, "step": true,
	"struct": true, "succession": true, "type": true,
}

// sysmlDeclaration rejects a declaration keyword no KerML production spells
// while retaining the parsed declaration for editor and analysis consumers.
func (w *notationWalker) sysmlDeclaration(n ast.Node, keyword string) {
	if w.sysml || keyword == "" || kermlDeclarationKeywords[keyword] {
		return
	}
	w.diags = append(w.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     w.declarationKeywordSpan(n, keyword),
		Message: fmt.Sprintf("`%s` is SysML notation: the KerML grammar has no such declaration keyword, "+
			"so move the declaration to a .sysml file", keyword),
		Code:   CodeSysMLNotation,
		Source: "syntax",
	})
}

// keywordAsName rejects a recovered declared name the ID terminal excludes.
// The parser keeps the declaration available to editors and later analysis.
func (w *notationWalker) keywordAsName(id ast.Identification) {
	if id.Name == "" || id.NameSpan.Len != len(id.Name) {
		return
	}
	if !w.keywordName[id.NameSpan.Offset] {
		return
	}
	w.diags = append(w.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     id.NameSpan,
		Message: fmt.Sprintf("%q is a reserved keyword, not a name the ID terminal admits; "+
			"write '%s' to use it as a name", id.Name, id.Name),
		Code:   CodeReservedKeywordName,
		Source: "syntax",
	})
}

// caseKeyword reports `analysis case` / `verification case`: SysML v2 8.2.2.23
// and 8.2.2.24 spell `analysis` / `verification` alone before `def` or the name.
func (w *notationWalker) caseKeyword(n ast.Node, keyword string, isDef bool) {
	first, second, _ := strings.Cut(keyword, " ")
	if !w.sysml || second != "case" || (first != "analysis" && first != "verification") {
		return
	}
	span := w.declarationKeywordSpan(n, keyword)
	written, standard, production := "`"+keyword+" <name>`", "`"+first+" <name>`", "OccurrenceUsagePrefix '"+first+"'"
	if isDef {
		written, standard, production = "`"+keyword+" def`", "`"+first+" def`", "OccurrenceDefinitionPrefix '"+first+"' 'def'"
	}
	d := diag.Diagnostic{
		Severity: w.severity,
		Span:     span,
		Message: fmt.Sprintf("%s is an OpenSysML extension with no SysML v2 production: the keyword is %s (%s), "+
			"so delete `case`", written, standard, production),
		Code:   CodeNonstandardNotation,
		Source: "syntax",
	}
	// The fix deletes the word `case` and the blank after it, leaving any
	// comment between the two words where it is; it needs the source text.
	if caseWord, ok := w.trailingWordSpan(span, second, n.Span().End()); ok {
		d.Fixes = []diag.Fix{{
			Title:     "Write the standard keyword " + standard,
			Edits:     []diag.Edit{diag.Replace(caseWord, "")},
			Preferred: true,
		}}
	}
	w.diags = append(w.diags, d)
}

// trailingWordSpan spans the last word of a keyword span plus the blanks after
// it up to limit, the declaration's end; false without the source text.
func (w *notationWalker) trailingWordSpan(span source.Span, word string, limit int) (source.Span, bool) {
	if w.lookup == nil {
		return source.Span{}, false
	}
	text := w.lookup(w.doc, span)
	lx := lexer.New(source.New(w.doc, []byte(text)))
	var at source.Span
	for tok := lx.Next(); tok.Kind != lexer.EOF; tok = lx.Next() {
		if tok.Kind == lexer.Keyword && tok.KeywordID == word {
			at = source.Span{Offset: span.Offset + tok.Span.Offset, Len: tok.Span.Len}
		}
	}
	if at.Len == 0 {
		return source.Span{}, false
	}
	for at.End() < limit {
		if after := w.lookup(w.doc, source.Span{Offset: at.End(), Len: 1}); after != " " && after != "\t" {
			break
		}
		at.Len++
	}
	return at, true
}

// conditionTerminator reports the `;` after a body's closing condition, its
// ResultExpressionMember (SysML v2 8.2.2.19, KerML 8.2.5.7.1), which none ends.
func (w *notationWalker) conditionTerminator(n *ast.ConstraintMember) {
	if n.Keyword != "" || n.Expression == nil || n.Terminator.Len == 0 {
		return
	}
	// A `;` where the condition itself failed to parse is the parser's error.
	if _, failed := n.Expression.(*ast.ErrorNode); failed {
		return
	}
	w.diags = append(w.diags, diag.Diagnostic{
		Severity: w.severity,
		Span:     n.Terminator,
		Message: "`;` after a body's condition is an OpenSysML extension with no SysML v2 or KerML production: " +
			"a bare condition is the body's result expression (ResultExpressionMember), which no terminator follows, " +
			"so delete the `;`",
		Code:   CodeNonstandardNotation,
		Source: "syntax",
		Fixes: []diag.Fix{{
			Title:     "Delete the `;`",
			Edits:     []diag.Edit{diag.Replace(n.Terminator, "")},
			Preferred: true,
		}},
	})
}

// prefixBeforeIndividual reports prefix metadata written ahead of `individual`: the
// productions (SysML.xtext IndividualDefinition, IndividualUsage) put it after the keyword.
func (w *notationWalker) prefixBeforeIndividual(prefixes []*ast.PrefixMetadata, individual source.Span) {
	if !w.sysml || individual.Len == 0 {
		return
	}
	var before []*ast.PrefixMetadata
	for _, prefix := range prefixes {
		if prefix.Span().Offset < individual.Offset {
			before = append(before, prefix)
		}
	}
	if len(before) == 0 {
		return
	}
	first, last := before[0].Span(), before[len(before)-1].Span()
	tag := "#" + qualifiedNameText(before[0].Type)
	w.extension(source.Span{Offset: first.Offset, Len: last.End() - first.Offset},
		fmt.Sprintf("prefix metadata before `individual` (`%s individual …`)", tag),
		fmt.Sprintf("the metadata follows the keyword, so write `individual %s …`", tag))
}

// extension reports one construct as an OpenSysML extension.
func (w *notationWalker) extension(span source.Span, construct, standard string) {
	w.diags = append(w.diags, diag.Diagnostic{
		Severity: w.severity,
		Span:     span,
		Message: fmt.Sprintf("%s is an OpenSysML extension with no SysML v2 production: %s",
			construct, standard),
		Code:   CodeNonstandardNotation,
		Source: "syntax",
	})
}

// declarationKeywordSpan spans the kind keyword of a declaration: its first
// keyword tokens spelling the (possibly compound) keyword outside any prefix
// metadata, past modifiers (`abstract`, `in`), comments and prefix names that
// repeat it (`#'class' class C;`, `#M::class class C;`). Without the source
// text the span falls back to the word after the prefixes the declaration
// opens with.
func (w *notationWalker) declarationKeywordSpan(n ast.Node, keyword string) source.Span {
	sp := n.Span()
	prefixes, _, _ := ast.DeclaredMetadata(n)
	if w.lookup != nil {
		words := strings.Fields(keyword)
		lx := lexer.New(source.New(w.doc, []byte(w.lookup(w.doc, sp))))
		var span source.Span
		matched := 0
		for tok := lx.Next(); tok.Kind != lexer.EOF; tok = lx.Next() {
			if tok.IsTrivia() {
				continue
			}
			at := source.Span{Offset: sp.Offset + tok.Span.Offset, Len: tok.Span.Len}
			if tok.Kind != lexer.Keyword || tok.KeywordID != words[matched] || insidePrefixMetadata(prefixes, at) {
				matched = 0
				continue
			}
			if matched == 0 {
				span = at
			}
			if matched++; matched == len(words) {
				span.Len = at.End() - span.Offset
				return span
			}
		}
	}
	if len(prefixes) > 0 && prefixes[0].Span().Offset == sp.Offset {
		if end := prefixes[len(prefixes)-1].Span().End(); end < sp.End() {
			sp.Len = sp.End() - end
			sp.Offset = end
		}
	}
	return keywordSpan(&ast.NodeBase{NodeSpan: sp}, keyword)
}

func insidePrefixMetadata(prefixes []*ast.PrefixMetadata, word source.Span) bool {
	for _, pm := range prefixes {
		if pm.Span().Contains(word) {
			return true
		}
	}
	return false
}

// keywordSpan spans the notation that opens a node, so the diagnostic points at
// the word rather than the whole declaration.
func keywordSpan(n ast.Node, keyword string) source.Span {
	sp := n.Span()
	if sp.Len > len(keyword) {
		sp.Len = len(keyword)
	}
	return sp
}

// indexedEnds reports each end of a connector, binding or flow that selects one
// element of its feature with `#( index )`. A ConnectorEnd is a feature chain
// (SysML.xtext ConnectorEndMember, KerML.xtext ConnectorEndMember) and `#(` an
// expression operator (KerML.xtext IndexExpression), so neither grammar admits it.
func (w *notationWalker) indexedEnds(n *ast.Usage) {
	for _, end := range n.ConnectorEnds {
		if end != nil {
			w.indexedEnd(end.AttachedSelection())
		}
	}
	if n.FlowEnds != nil {
		w.indexedEnd(n.FlowEnds.From)
		w.indexedEnd(n.FlowEnds.To)
	}
}

func (w *notationWalker) indexedEnd(target ast.Node) {
	if _, index := ast.EndSelection(target); index == nil {
		return
	}
	w.extension(target.Span(), "an indexed connector end (`#( index )` selecting one element of the feature)",
		"a connector end is a feature chain, so the standard connects the whole feature; declare a feature holding the element and connect that")
}
