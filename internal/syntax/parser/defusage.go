package parser

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// definitionKindKeywords maps a single kind keyword to its DefinitionKind.
// The two-word `use case` is handled separately in parseDefUsage.
var definitionKindKeywords = map[string]ast.DefinitionKind{
	"part":      ast.DefPart,
	"attribute": ast.DefAttribute,
	"datatype":  ast.DefAttribute,
	"feature":   ast.DefAttribute,
	// Tier A.
	"item":       ast.DefItem,
	"occurrence": ast.DefOccurrence,
	"individual": ast.DefIndividual,
	"metaclass":  ast.DefMetaclass,
	"metadata":   ast.DefMetadata,
	"enum":       ast.DefEnumeration,
	"view":       ast.DefView,
	"viewpoint":  ast.DefViewpoint,
	"rendering":  ast.DefRendering,
	"concern":    ast.DefConcern,
	// Tier B.
	"connection": ast.DefConnection,
	"flow":       ast.DefFlow,
	"message":    ast.DefFlow, // message is synonym for flow
	"port":       ast.DefPort,
	"interface":  ast.DefInterface,
	"allocation": ast.DefAllocation,
	"binding":    ast.DefBinding,
	// Tier C.
	"action":       ast.DefAction,
	"state":        ast.DefState,
	"calc":         ast.DefCalc,
	"function":     ast.DefCalc, // synonym for calc
	"constraint":   ast.DefConstraint,
	"requirement":  ast.DefRequirement,
	"case":         ast.DefCase,
	"analysis":     ast.DefAnalysisCase,
	"verification": ast.DefVerificationCase,
	// KerML structural.
	"behavior":      ast.DefBehavior,
	"assoc":         ast.DefAssoc,
	"struct":        ast.DefStruct,
	"class":         ast.DefClass,
	"classifier":    ast.DefClass, // synonym for class
	"subclassifier": ast.DefClass, // subtyping context synonym for classifier
	"predicate":     ast.DefPredicate,
	"bool":          ast.DefBool,
}

// compoundDefKinds are the two-keyword kinds, where the second keyword names
// the kind rather than the declaration. Every other pair of kind keywords is a
// kind followed by a name. The two-word `use case` is handled separately in
// parseDefUsage.
var compoundDefKinds = map[[2]string]bool{
	{"assoc", "struct"}:      true,
	{"analysis", "case"}:     true,
	{"verification", "case"}: true,
}

// isCaseKindCompound reports `analysis case` / `verification case`, parsed as
// the first word's kind (SysML v2 8.2.2.23, 8.2.2.24) and reported as notation.
func isCaseKindCompound(first, second string) bool {
	return second == "case" && (first == "analysis" || first == "verification")
}

// kindPrefixKeywords are keywords that qualify a following kind keyword rather
// than naming the declaration, even when no name follows the kind:
// `assert constraint { ... }` is an asserted anonymous constraint, not a
// declaration named `constraint`.
var kindPrefixKeywords = map[string]bool{
	"assert":  true,
	"assume":  true,
	"require": true,
	"var":     true,
}

// notKindPrefixKeywords are keywords that are never a prefix of a following
// kind keyword, because they are a kind of their own with dedicated parsing
// (`satisfy requirement r by x`) or a direction that the kind carries
// (`in item x`). A following kind keyword belongs to their own declaration.
var notKindPrefixKeywords = map[string]bool{
	"subject": true, "objective": true, "succession": true, "inv": true,
	"connector": true, "satisfy": true, "verify": true, "step": true,
	"expr": true, "interaction": true, "stakeholder": true, "frame": true,
	"actor": true, "expose": true, "render": true, "perform": true,
	"include": true, "exhibit": true, "variant": true, "event": true,
	"timeslice": true, "snapshot": true, "transition": true, "bind": true,
	"binding": true, "member": true,
	// `not satisfy r by p` negates the satisfaction; the prefix path would drop
	// the `not` (SysML.xtext:2118, SatisfyRequirementUsage isNegated).
	"not": true,
	// `individual part p` keeps the modifier; the prefix path would drop it.
	"individual": true,
	"in":         true, "out": true, "inout": true,
	// An annotation ends with its comment body, so a kind keyword after
	// `doc /* … */` opens the next member rather than being qualified by it.
	"doc": true, "comment": true, "rep": true, "locale": true,
}

// usageKindKeywords maps a single kind keyword to its UsageKind.
var usageKindKeywords = map[string]ast.UsageKind{
	"part":      ast.UsagePart,
	"attribute": ast.UsageAttribute,
	"datatype":  ast.UsageAttribute,
	"feature":   ast.UsageAttribute,
	// Tier A.
	"item":       ast.UsageItem,
	"occurrence": ast.UsageOccurrence,
	"event":      ast.UsageOccurrence, // event creates occurrence usage (event-driven)
	"individual": ast.UsageIndividual,
	"snapshot":   ast.UsageOccurrence, // snapshot occurrence usage
	"timeslice":  ast.UsageOccurrence, // timeslice occurrence usage (temporal slice)
	"metadata":   ast.UsageMetadata,
	"enum":       ast.UsageEnumeration,
	"view":       ast.UsageView,
	"viewpoint":  ast.UsageViewpoint,
	"rendering":  ast.UsageRendering,
	"concern":    ast.UsageConcern,
	// Tier B.
	"connection":  ast.UsageConnection,
	"connector":   ast.UsageConnector,
	"succession":  ast.UsageSuccession,
	"flow":        ast.UsageFlow,
	"message":     ast.UsageFlow, // message is synonym for flow
	"port":        ast.UsagePort,
	"interface":   ast.UsageInterface,
	"interaction": ast.UsageInteraction,
	"allocation":  ast.UsageAllocation,
	// `allocate` introduces a ConnectorPart, never a definition
	// (AllocationUsageDeclaration, SysML.xtext:1219-1222).
	"allocate": ast.UsageAllocation,
	"binding":  ast.UsageBinding,
	"actor":    ast.UsageActor,         // actor of a requirement, use case or viewpoint
	"render":   ast.UsageViewRendering, // rendering a view body names
	"bind":     ast.UsageBinding,       // shorthand for binding
	// Tier C.
	"action":       ast.UsageAction,
	"perform":      ast.UsageAction, // perform keyword creates action usage
	"state":        ast.UsageState,
	"exhibit":      ast.UsageState, // exhibit references state usage (state exhibition)
	"transition":   ast.UsageTransition,
	"step":         ast.UsageStep,
	"calc":         ast.UsageCalc,
	"expr":         ast.UsageExpr, // expression parameter (lambda/closure)
	"function":     ast.UsageCalc, // synonym for calc
	"constraint":   ast.UsageConstraint,
	"inv":          ast.UsageConstraint, // synonym for constraint (invariant)
	"require":      ast.UsageConstraint, // synonym for constraint (required condition)
	"assert":       ast.UsageConstraint, // assert creates constraint usage (assertion)
	"assume":       ast.UsageConstraint, // assume creates constraint usage (assumption)
	"requirement":  ast.UsageRequirement,
	"satisfy":      ast.UsageSatisfy,
	"verify":       ast.UsageSatisfy, // verify is alias for satisfy
	"include":      ast.UsageUseCase, // include creates use case usage with includes relationship
	"subject":      ast.UsageSubject,
	"objective":    ast.UsageObjective,
	"stakeholder":  ast.UsageStakeholder,
	"frame":        ast.UsageFramedConcern,
	"case":         ast.UsageCase,
	"analysis":     ast.UsageAnalysisCase,
	"verification": ast.UsageVerificationCase,
	"variant":      ast.UsagePart, // variant keyword creates variant membership
	// KerML structural.
	"behavior":  ast.UsageBehavior,
	"assoc":     ast.UsageAssoc,
	"struct":    ast.UsageStruct,
	"class":     ast.UsageClass,
	"predicate": ast.UsagePredicate,
	"bool":      ast.UsageBool,
}

var featureModifierKeywords = map[string]bool{
	"abstract":   true,
	"variation":  true,
	"ref":        true,
	"end":        true,
	"constant":   true,
	"const":      true, // KerML spelling (KerML.xtext BasicFeaturePrefix)
	"event":      true, // event-driven occurrence modifier
	"individual": true, // individual occurrence/part modifier
	"snapshot":   true, // snapshot occurrence/part modifier
	"in":         true,
	"out":        true,
	"inout":      true,
	"composite":  true,
	"portion":    true,
	"derived":    true,
	"ordered":    true,
	"nonunique":  true,
	"public":     true,
	"protected":  true,
	"private":    true,
	"readonly":   true,
}

// IsPrefixModifierKeyword reports whether kw is a feature/usage prefix modifier the parser reads before a declaration's kind keyword.
func IsPrefixModifierKeyword(kw string) bool { return featureModifierKeywords[kw] }

type featureMods struct {
	isAbstract    bool
	isVariation   bool
	isVariant     bool
	isReference   bool
	isVariable    bool
	isEnd         bool
	isChain       bool
	isConstant    bool
	constantSeen  bool            // a constant prefix in the file kind's own spelling was read
	isEvent       bool            // event modifier for occurrences
	isIndividual  bool            // individual modifier for individuals/snapshots
	individual    lexer.Token     // the `individual` token read
	portion       ast.PortionKind // 'snapshot' / 'timeslice' portion prefix
	isNegated     bool            // `not` of `assert not <kind>`: the conditions are asserted to be false
	prefixKeyword string          // keyword qualifying the kind that follows it: the `assert` of `assert constraint c`
	visibility    ast.Visibility
	direction     ast.FeatureDirection
	isComposite   bool
	isPortion     bool
	isDerived     bool
	isReadonly    bool
	isOrdered     bool
	isNonunique   bool
	isTerminate   bool                    // `terminate` closing an action usage head: a terminate action usage
	terminated    *ast.TerminateStatement // the occurrence a terminate action usage names, nil for its own container
	cross         *ast.CrossFeatureMember // the cross feature declared right after `end`
	defPrefix     lexer.Token             // first abstract/variation/individual definition prefix
	basicPrefix   lexer.Token             // the `abstract` or `variation` token read
	usageOnly     lexer.Token             // first prefix keyword only a usage prefix admits (`ref`, a direction, …)
	order         prefixOrder             // the latest-placed usage prefix keyword read
}

// checkConstantSpelling rejects the constant prefix of the other notation, reporting
// whether t is admitted: KerML spells it `const` (BasicFeaturePrefix), SysML `constant` (RefPrefix).
func (p *Parser) checkConstantSpelling(t lexer.Token) bool {
	kerml := p.src.Kind() == source.KindKerML
	switch {
	case kerml && t.KeywordID == "constant":
		p.error(t.Span, "`constant` is SysML notation: the KerML grammar spells the prefix `const`, "+
			"so write `const` here or move the declaration to a .sysml file")
		return false
	case !kerml && t.KeywordID == "const":
		p.error(t.Span, "`const` is KerML notation: the SysML grammar spells the prefix `constant`, "+
			"so write `constant` here or move the declaration to a .kerml file")
		return false
	}
	return true
}

// checkVariationNotation rejects `variation` in a KerML file: the prefix is
// SysML.xtext BasicDefinitionPrefix/RefPrefix only, absent from KerML.xtext.
func (p *Parser) checkVariationNotation(t lexer.Token) {
	if p.src.Kind() == source.KindKerML {
		p.error(t.Span, "`variation` is SysML notation: the KerML grammar has no such prefix, "+
			"so move the declaration to a .sysml file")
	}
}

// prefixConflict reports t written after a prefix keyword the grammar makes it an
// alternative of (SysML.xtext BasicDefinitionPrefix/RefPrefix, KerML.xtext BasicFeaturePrefix).
func (p *Parser) prefixConflict(t lexer.Token, prior, alternatives string) {
	p.error(t.Span, fmt.Sprintf("'%s' cannot follow '%s': a prefix says %s, not both", t.KeywordID, prior, alternatives))
}

// repeatedPrefix reports a prefix keyword written twice: every `?=` flag of the
// prefix productions admits its keyword at most once.
func (p *Parser) repeatedPrefix(t lexer.Token) {
	p.error(t.Span, fmt.Sprintf("'%s' is repeated: a prefix admits it once", t.KeywordID))
}

// noteUsageOnly remembers the first prefix keyword no DefinitionPrefix admits,
// so a definition written after it can be rejected at that keyword.
func (m *featureMods) noteUsageOnly(t lexer.Token) {
	if m.usageOnly.Span.Len == 0 {
		m.usageOnly = t
	}
}

func (m *featureMods) noteDefinitionPrefix(t lexer.Token) {
	if m.defPrefix.Span.Len == 0 {
		m.defPrefix = t
	}
}

// The alternatives a prefix conflict names: each pair's keywords exclude one another.
const (
	abstractOrVariationPair = "'abstract' or 'variation'"
	compositeOrPortionPair  = "'composite' or 'portion'"
)

// checkDefinitionPrefix rejects the usage-only prefix a definition was written with:
// DefinitionPrefix admits `abstract`/`variation` (SysML.xtext:498), TypePrefix `abstract` (KerML.xtext:313).
func (p *Parser) checkDefinitionPrefix(mods featureMods) {
	if mods.usageOnly.Span.Len == 0 {
		return
	}
	admitted := abstractOrVariationPair
	if p.src.Kind() == source.KindKerML {
		admitted = "'abstract'"
	}
	p.error(mods.usageOnly.Span, fmt.Sprintf("'%s' is a usage prefix: a definition prefix admits only %s",
		p.src.Text(mods.usageOnly.Span), admitted))
}

// checkDefinitionKindPrefix rejects the prefixes a SysML definition's production omits:
// MetadataDefinition admits 'abstract' alone, DefinitionPrefix has no 'individual'.
func (p *Parser) checkDefinitionKindPrefix(kind ast.DefinitionKind, mods featureMods) {
	if p.src.Kind() != source.KindSysML {
		return
	}
	switch kind {
	case ast.DefMetadata:
		const admits = "a metadata definition: a metadata def admits only 'abstract'"
		if mods.isVariation {
			p.prefixNotAdmitted(mods.basicPrefix, admits)
		}
		if mods.isIndividual {
			p.prefixNotAdmitted(mods.individual, admits)
		}
	case ast.DefAttribute, ast.DefPort:
		if mods.isIndividual {
			p.prefixNotAdmitted(mods.individual, fmt.Sprintf("%s %s definition: only an occurrence definition admits 'individual'",
				diag.IndefiniteArticle(kind.String()), kind))
		}
	}
}

// checkMetadataUsagePrefix rejects 'abstract', 'variation' and 'individual' before a
// SysML metadata usage, whose production reads extension keywords alone (SysML.xtext:140).
func (p *Parser) checkMetadataUsagePrefix(kind ast.UsageKind, mods featureMods) {
	if kind != ast.UsageMetadata || p.src.Kind() != source.KindSysML {
		return
	}
	const admits = "a metadata usage: a metadata usage admits no 'abstract', 'variation' or 'individual'"
	if mods.isAbstract || mods.isVariation {
		p.prefixNotAdmitted(mods.basicPrefix, admits)
	}
	if mods.isIndividual {
		p.prefixNotAdmitted(mods.individual, admits)
	}
}

func (p *Parser) prefixNotAdmitted(t lexer.Token, what string) {
	if t.Span.Len == 0 {
		return
	}
	p.error(t.Span, fmt.Sprintf("'%s' cannot prefix %s", p.src.Text(t.Span), what))
}

// abstractOrVariation names the prefix keyword of the pair already read.
func (m *featureMods) abstractOrVariation() string {
	return abstractOrVariationWord(m.isVariation)
}

func abstractOrVariationWord(isVariation bool) string {
	if isVariation {
		return "variation"
	}
	return "abstract"
}

// compositeOrPortionWord names the prefix keyword of the pair already read; a portion is composite too.
func compositeOrPortionWord(isPortion bool) string {
	if isPortion {
		return "portion"
	}
	return "composite"
}

// directionOf maps a FeatureDirection keyword to its kind.
func directionOf(kw string) ast.FeatureDirection {
	switch kw {
	case "in":
		return ast.DirIn
	case "out":
		return ast.DirOut
	}
	return ast.DirInOut
}

// tryParseCrossFeature parses the cross feature an end declares ahead of its kind
// keyword, `end var x1 : Sub1 [0..1] :> g feature x` (KerML.xtext OwnedCrossingFeature),
// consuming nothing otherwise; a bare prefix (`end ref attribute e`) is the end's.
func (p *Parser) tryParseCrossFeature() *ast.CrossFeatureMember {
	cp := p.checkpoint()
	defer p.release()
	start := p.peek().Span.Offset
	cross := &ast.CrossFeatureMember{}
	p.parseCrossFeaturePrefix(cross)
	if p.atName() || p.at(lexer.Lt) {
		cross.Ident = p.parseIdentification()
	}
	cross.Relationships = p.parseRelationships(declFeature)
	if p.parseCrossMultiplicityPart(cross) {
		cross.Relationships = append(cross.Relationships, p.parseRelationships(declFeature)...)
	}
	declared := cross.Ident.Name != "" || cross.Ident.ShortName != "" ||
		len(cross.Relationships) > 0 || cross.Multiplicity != nil || cross.IsOrdered || cross.IsNonunique
	// `end a_cross[1] ref a[1] : A;`: the end's own usage may be a ReferenceUsage,
	// whose `ref` follows the EndUsagePrefix (SysML.xtext ReferenceUsage).
	if !declared || !(p.isKindKeyword(p.peek()) || p.atKeyword("ref")) {
		p.restore(cp)
		// `end [2] nonunique ref e : C`: the multiplicity part alone is still the crossing one.
		if p.at(lexer.LBracket) {
			cross = &ast.CrossFeatureMember{}
			p.parseCrossMultiplicityPart(cross)
			cross.NodeSpan = source.Span{Offset: start, Len: p.lastEnd() - start}
			return cross
		}
		return nil
	}
	cross.NodeSpan = p.spanFrom(start)
	return cross
}

// parseCrossMultiplicityPart reads `[mult]` and the `ordered`/`nonunique` after it
// onto cross (KerML.xtext MultiplicityPart), reporting whether any was present.
func (p *Parser) parseCrossMultiplicityPart(cross *ast.CrossFeatureMember) bool {
	present := false
	if p.at(lexer.LBracket) {
		cross.Multiplicity = p.parseMultiplicity()
		present = true
	}
	for {
		switch {
		case p.atKeyword("ordered") && !cross.IsOrdered:
			cross.IsOrdered = true
		case p.atKeyword("nonunique") && !cross.IsNonunique:
			cross.IsNonunique = true
		default:
			return present
		}
		p.advance()
		present = true
	}
}

// parseCrossFeaturePrefix reads the modifiers a cross feature is declared with
// (KerML.xtext BasicFeaturePrefix, SysML.xtext BasicUsagePrefix) onto cross.
func (p *Parser) parseCrossFeaturePrefix(cross *ast.CrossFeatureMember) {
	constantSeen := false // a constant prefix in the file kind's own spelling was read
	var order prefixOrder
	for {
		t := p.peek()
		if p.atVarWord() {
			if !p.crossVarIsPrefix() {
				return
			}
			if cross.IsVariable {
				p.error(t.Span, "'var' is repeated: a prefix admits it once")
			}
			cross.IsVariable = true
			p.advance()
			continue
		}
		if t.Kind != lexer.Keyword || !p.applyCrossPrefixKeyword(cross, t, &constantSeen) {
			return
		}
		p.checkPrefixOrder(&order, t)
		p.advance()
	}
}

// crossVarIsPrefix reports whether the `var` at the cursor is a cross feature's
// prefix: KerML reserves the word; in SysML it is the feature's name unless a
// name or another modifier follows (`end var [1] item x`).
func (p *Parser) crossVarIsPrefix() bool {
	if p.src.Kind() == source.KindKerML {
		return true
	}
	next := p.peekN(1)
	switch next.Kind {
	case lexer.Identifier, lexer.UnrestrictedName, lexer.Lt:
		return true
	case lexer.Keyword:
		return featureModifierKeywords[next.KeywordID] || !p.reservedWord(next.KeywordID)
	}
	return false
}

// applyCrossPrefixKeyword records the prefix keyword t on cross, reporting
// whether t was one; a keyword that is not a prefix ends the prefix.
func (p *Parser) applyCrossPrefixKeyword(cross *ast.CrossFeatureMember, t lexer.Token, constantSeen *bool) bool {
	switch t.KeywordID {
	case "in", "out", "inout":
		if cross.Direction != ast.DirNone {
			p.prefixConflict(t, cross.Direction.String(), "one direction ('in', 'out' or 'inout')")
		}
		cross.Direction = directionOf(t.KeywordID)
	case "derived":
		if cross.IsDerived {
			p.repeatedPrefix(t)
		}
		cross.IsDerived = true
	case "abstract":
		if cross.IsAbstract || cross.IsVariation {
			p.prefixConflict(t, abstractOrVariationWord(cross.IsVariation), abstractOrVariationPair)
		}
		cross.IsAbstract = true
	case "variation":
		p.checkVariationNotation(t)
		if cross.IsAbstract || cross.IsVariation {
			p.prefixConflict(t, abstractOrVariationWord(cross.IsVariation), abstractOrVariationPair)
		}
		cross.IsVariation = true
	case "composite":
		if cross.IsComposite || cross.IsPortion {
			p.prefixConflict(t, compositeOrPortionWord(cross.IsPortion), compositeOrPortionPair)
		}
		cross.IsComposite = true
	case "portion":
		if cross.IsComposite || cross.IsPortion {
			p.prefixConflict(t, compositeOrPortionWord(cross.IsPortion), compositeOrPortionPair)
		}
		cross.IsComposite = true
		cross.IsPortion = true
	case "constant", "const":
		if p.checkConstantSpelling(t) {
			if *constantSeen {
				p.repeatedPrefix(t)
			}
			*constantSeen = true
		}
		cross.IsConstant = true
	case "ref":
		if cross.IsReference {
			p.repeatedPrefix(t)
		}
		cross.IsReference = true
	default:
		return false
	}
	return true
}

// applyFeatureMods transfers modifiers that were consumed before a declaration's
// kind keyword onto the declaration itself, as in `ref part a : V`. Only
// modifiers that were present are applied, so a flag the declaration parsed for
// itself is never cleared.
func applyFeatureMods(decl ast.Node, mods featureMods) {
	switch d := decl.(type) {
	case *ast.Usage:
		if mods.isAbstract {
			d.IsAbstract = true
		}
		if mods.isVariation {
			d.IsVariation = true
		}
		if mods.isVariant {
			d.IsVariant = true
		}
		if mods.isReference {
			d.IsReference = true
		}
		if mods.isVariable {
			d.IsVariable = true
		}
		if mods.isEnd {
			d.IsEnd = true
		}
		if mods.isChain {
			d.IsChain = true
		}
		if mods.isConstant {
			d.IsConstant = true
		}
		if mods.isEvent {
			d.IsEvent = true
		}
		if mods.isIndividual {
			d.IsIndividual = true
			d.IndividualKeyword = mods.individual.Span
		}
		if mods.portion != ast.PortionNone {
			d.Portion = mods.portion
		}
		if mods.isNegated {
			d.IsNegated = true
		}
		if mods.isComposite {
			d.IsComposite = true
		}
		if mods.isPortion {
			d.IsPortion = true
		}
		if mods.isDerived {
			d.IsDerived = true
		}
		if mods.isOrdered {
			d.IsOrdered = true
		}
		if mods.isNonunique {
			d.IsNonunique = true
		}
		if mods.direction != ast.DirNone {
			d.Direction = mods.direction
		}
		if mods.visibility != ast.VisibilityDefault {
			d.Visibility = mods.visibility
		}
		if mods.cross != nil && d.CrossFeature == nil {
			d.CrossFeature = mods.cross
		}
		if mods.prefixKeyword != "" && d.PrefixKeyword == "" {
			d.PrefixKeyword = mods.prefixKeyword
		}
	case *ast.Definition:
		if mods.isAbstract {
			d.IsAbstract = true
		}
		if mods.isVariation {
			d.IsVariation = true
		}
		if mods.isConstant {
			d.IsConstant = true
		}
		if mods.isEvent {
			d.IsEvent = true
		}
		if mods.visibility != ast.VisibilityDefault {
			d.Visibility = mods.visibility
		}
	}
}

// varPrefixWord marks a variable feature (KerML.xtext BasicFeaturePrefix,
// `isVariable ?= 'var'`). That is the only position where it is a keyword, so it
// is matched contextually like `point` and names a feature everywhere else.
const varPrefixWord = "var"

// useCaseKind is the declaration kind a use case definition or usage carries.
const useCaseKind = "use case"

// atVarWord reports whether the cursor is at the word `var`.
func (p *Parser) atVarWord() bool {
	t := p.peek()
	return t.Kind == lexer.Identifier && p.src.Text(t.Span) == varPrefixWord
}

// atVarPrefix reports whether the cursor is at the `var` prefix of a declaration
// rather than at a feature named `var`.
func (p *Parser) atVarPrefix() bool {
	if !p.atVarWord() {
		return false
	}
	next := p.peekN(1)
	return p.isKindKeyword(next) || next.Kind == lexer.Hash ||
		(next.Kind == lexer.Keyword && featureModifierKeywords[next.KeywordID])
}

// atVarDeclaration reports whether the cursor is at a `var`-prefixed
// declaration, whose kind keyword may be left out (`var x : Integer;`). A
// following name or `#M` prefix cannot continue an expression, so `var` there
// is the prefix; `var#(1)` indexes a feature named `var`.
func (p *Parser) atVarDeclaration() bool {
	if !p.atVarWord() {
		return false
	}
	next := p.peekN(1).Kind
	return p.isKindKeyword(p.peekN(1)) || next == lexer.Identifier || next == lexer.UnrestrictedName ||
		(next == lexer.Hash && p.peekN(2).Kind != lexer.LParen)
}

// kindPrefixWord returns the word at the cursor that may qualify a following
// kind keyword, or "" when the cursor is at no such word.
func (p *Parser) kindPrefixWord() string {
	if p.at(lexer.Keyword) {
		return p.peek().KeywordID
	}
	if p.atVarPrefix() {
		return varPrefixWord
	}
	return ""
}

// atKindPrefix reports whether the current keyword qualifies the kind keyword
// after it instead of being the kind itself, as in `var feature x` or
// `item part Shape`. When it does not, the second keyword names the declaration
// (`action flow { ... }` is an action named `flow`).
func (p *Parser) atKindPrefix() bool {
	kw := p.kindPrefixWord()
	if kw == "" || notKindPrefixKeywords[kw] {
		return false
	}
	// A feature modifier qualifies the declaration itself (`variation part v`),
	// so it is parsed as a modifier rather than dropped as a kind prefix.
	if featureModifierKeywords[kw] {
		return false
	}
	// `use case` is one kind spelled in two words, not a prefix and a kind.
	if p.atUseCase() {
		return false
	}
	if kw == varPrefixWord && (p.peekN(1).Kind == lexer.Hash ||
		p.peekN(1).Kind == lexer.Keyword && featureModifierKeywords[p.peekN(1).KeywordID]) {
		return true
	}
	if !p.isKindKeywordAfter(kw, p.peekN(1)) {
		return false
	}
	return kindPrefixKeywords[kw] || !namesDeclaration(p.peekN(2))
}

// atSecondaryKind reports whether the current kind keyword belongs to the kind
// of the declaration whose first kind keyword was already consumed, rather than
// being that declaration's name.
func (p *Parser) atSecondaryKind(firstKeyword string) bool {
	if notKindPrefixKeywords[firstKeyword] || !p.isKindKeywordAfter(firstKeyword, p.peek()) {
		return false
	}
	if compoundDefKinds[[2]string{firstKeyword, p.peek().KeywordID}] || kindPrefixKeywords[firstKeyword] {
		return true
	}
	return !namesDeclaration(p.peekN(1))
}

// atPortionedKind reports whether the current token is the kind keyword of the
// usage a portion prefix portions (`timeslice item : Cargo`). A kind keyword
// there is always the kind, never the portion's name, since the portion keyword
// itself is the only kind a bare portion usage declares.
func (p *Parser) atPortionedKind(portion string) bool {
	if !p.at(lexer.Keyword) || !p.isKindKeywordAfter(portion, p.peek()) {
		return false
	}
	_, ok := p.usageKind(p.peek().KeywordID)
	return ok
}

// isKindKeywordAfter reports whether t continues the kind the keyword first opened. A word
// the file's language does not reserve names it instead (SysML v2 8.2.2.1.2): `action behavior`.
func (p *Parser) isKindKeywordAfter(first string, t lexer.Token) bool {
	if !p.isKindKeyword(t) {
		return false
	}
	return !p.reservedWord(first) || p.reservedWord(t.KeywordID)
}

// isKindKeyword reports whether the token is a def or usage kind keyword.
func (p *Parser) isKindKeyword(t lexer.Token) bool {
	if t.Kind != lexer.Keyword {
		return false
	}
	_, isDef := p.definitionKind(t.KeywordID)
	_, isUsage := p.usageKind(t.KeywordID)
	return isDef || isUsage
}

// namesDeclaration reports whether a kind keyword followed by this token is the
// name of the declaration rather than its kind. A declaration that ends there
// (`;`), opens a body (`{`) or is typed (`:`) has nothing else to take its name
// from, so the kind keyword before it is the name; anything else — a name, a
// `def`, a redefinition — belongs to a declaration of that kind.
func namesDeclaration(t lexer.Token) bool {
	switch t.Kind {
	case lexer.Semicolon, lexer.LBrace, lexer.Colon:
		return true
	}
	return false
}

// atAssertedReference reports whether an `assert` names an existing constraint:
// only `assert constraint` declares one (SysML v2 7.20.3, 8.2.2.20.2).
func (p *Parser) atAssertedReference() bool {
	return p.namesReference(0) && !p.isKindKeywordAfter("assert", p.peek())
}

// namesReference reports whether the token at n can name a referenced usage —
// `assert c;`, `assert not $::P::c;` — rather than beginning an expression.
func (p *Parser) namesReference(n int) bool {
	if p.peekN(n).Kind == lexer.Dollar && p.peekN(n+1).Kind == lexer.ColonColon {
		n += 2
	}
	t := p.peekN(n)
	switch t.Kind {
	case lexer.Identifier, lexer.UnrestrictedName:
		return true
	case lexer.Keyword:
		return !p.reservedWord(t.KeywordID)
	}
	return false
}

// atFeatureSpecialization reports whether the current token begins a feature
// specialization — typing, subsetting, reference, crossing or redefinition
// (SysML.xtext FeatureSpecialization). Both spellings of each clause answer
// here (`:`/`defined by`, `:>`/`subsets`, `::>`/`references`, `=>`/`crosses`,
// `:>>`/`redefines`), so neither can be read differently from the other.
// `specializes` is excluded: it relates two types (SubclassificationPart).
func (p *Parser) atFeatureSpecialization() bool { return p.featureSpecializationAt(0) }

// featureSpecializationAt is atFeatureSpecialization at the token i ahead.
func (p *Parser) featureSpecializationAt(i int) bool {
	t := p.peekN(i)
	switch t.Kind {
	case lexer.Colon, lexer.ColonGt, lexer.ColonGtGt, lexer.ColonColonGt, lexer.EqGt:
		return true
	case lexer.Keyword:
		switch t.KeywordID {
		case "subsets", "references", "crosses", "redefines", "default":
			return true
		case "defined", "typed":
			n := p.peekN(i + 1)
			return n.Kind == lexer.Keyword && n.KeywordID == "by"
		}
	}
	return false
}

// beginsDeclarationTail reports whether the token after a name continues a
// keyword-less usage declaration (SysML.xtext DefaultReferenceUsage): a
// specialization or a feature value, e.g. `T1 = 10.0;`, `x :> y = e;`.
func beginsDeclarationTail(t, t2 lexer.Token) bool {
	switch t.Kind {
	case lexer.Eq, lexer.ColonEq, lexer.ColonGt, lexer.ColonGtGt, lexer.ColonColonGt, lexer.EqGt:
		return true
	case lexer.Colon:
		// A typing (`kpl : DerivedUnit = km / L;`) names its type next.
		return t2.Kind == lexer.Identifier || t2.Kind == lexer.UnrestrictedName
	case lexer.Keyword:
		switch t.KeywordID {
		case "subsets", "references", "crosses", "redefines", "default":
			return true
		case "defined", "typed":
			return t2.Kind == lexer.Keyword && t2.KeywordID == "by"
		}
	}
	return false
}

// keywordlessFeatureAt reports whether the tokens at offset off declare a feature with
// no kind keyword: an identification (`<s>`? name?) followed by a declaration tail.
func (p *Parser) keywordlessFeatureAt(off int) bool {
	// `[2] ordered : T;`: a declaration may begin with its MultiplicityPart
	// (SysML.xtext FeatureSpecializationPart).
	if p.peekN(off).Kind == lexer.LBracket {
		return true
	}
	if p.peekN(off).Kind == lexer.Lt {
		if !p.atNameAt(off+1) || p.peekN(off+2).Kind != lexer.Gt {
			return false
		}
		off += 3
		if !p.atNameAt(off) {
			return p.keywordlessDeclarationTailAt(off)
		}
	}
	t := p.peekN(off)
	if !p.atNameAt(off) {
		return false
	}
	// KerML reserves `var`, so it prefixes a declaration and never names one.
	if t.Kind == lexer.Identifier && p.src.Kind() == source.KindKerML &&
		p.src.Text(t.Span) == varPrefixWord {
		return false
	}
	return p.keywordlessDeclarationTailAt(off + 1)
}

// keywordlessDeclarationTailAt reports whether the token off positions ahead
// continues a keyword-less feature declaration after its identification.
func (p *Parser) keywordlessDeclarationTailAt(off int) bool {
	switch next := p.peekN(off); next.Kind {
	case lexer.LBracket, lexer.Semicolon, lexer.LBrace:
		return true
	default:
		// `orderedContent ordered :>> content;`: a MultiplicityPart is its
		// `ordered`/`nonunique` alone when no bracketed multiplicity precedes them.
		return isPostModifierKeyword(next) || beginsDeclarationTail(next, p.peekN(off+1))
	}
}

// atKindlessFeatureTyping reports whether a name is declared with no kind
// keyword and states a specialization or multiplicity (`mass : MassValue;`),
// the unambiguous half of a keyword-less declaration.
func (p *Parser) atKindlessFeatureTyping() bool {
	if t := p.peek(); t.Kind != lexer.Identifier && t.Kind != lexer.UnrestrictedName {
		return false
	}
	next := p.peekN(1)
	if next.Kind == lexer.LBracket {
		return true
	}
	if next.Kind == lexer.Eq || next.Kind == lexer.ColonEq || next.Kind == lexer.EqGt {
		return false
	}
	return beginsDeclarationTail(next, p.peekN(2))
}

// atEnumeratedValueDeclaration reports whether the enum-body member ahead is an
// EnumeratedValue the body loop reads itself: prefixed, anonymous or keywordless.
func (p *Parser) atEnumeratedValueDeclaration() bool {
	off := 0
	if t := p.peek(); t.Kind == lexer.Keyword {
		switch t.KeywordID {
		case "public", "private", "protected":
			off = 1
		}
	}
	end := p.prefixMetadataEndAt(off)
	prefixed := end > off
	off = end
	if t := p.peekN(off); t.Kind == lexer.Keyword && t.KeywordID == "enum" {
		if prefixed {
			return true
		}
		off++
		return p.peekN(off).Kind == lexer.Eq || p.peekN(off).Kind == lexer.ColonEq
	}
	// `ordered;`: an enumerated value that is its MultiplicityPart alone.
	if isPostModifierKeyword(p.peekN(off)) {
		return true
	}
	switch t := p.peekN(off); t.Kind {
	case lexer.Eq, lexer.ColonEq, lexer.Lt:
		return true
	case lexer.Semicolon, lexer.LBrace:
		return prefixed
	}
	if p.atNameAt(off) {
		off++
		if endsEnumeratedValueName(p.peekN(off)) {
			return true
		}
	}
	return p.atFeatureSpecializationPartAt(off)
}

// atNameAt reports whether the token off positions ahead can begin a name
// segment, as atName does for the current token.
func (p *Parser) atNameAt(off int) bool {
	t := p.peekN(off)
	switch t.Kind {
	case lexer.Identifier, lexer.UnrestrictedName:
		return true
	case lexer.Keyword:
		return !p.reservedWord(t.KeywordID)
	}
	return false
}

// endsEnumeratedValueName reports whether t follows the name of an enumerated
// value that states no specialization: its value, body or `;`.
func endsEnumeratedValueName(t lexer.Token) bool {
	switch t.Kind {
	case lexer.Semicolon, lexer.LBrace, lexer.Eq, lexer.ColonEq:
		return true
	case lexer.Keyword:
		return t.KeywordID == "default"
	}
	return false
}

// prefixMetadataEndAt returns the offset just past the `#Name` prefixes that
// begin off tokens ahead, reading each name as parseQualifiedName does.
func (p *Parser) prefixMetadataEndAt(off int) int {
	for p.peekN(off).Kind == lexer.Hash {
		off++
		if p.peekN(off).Kind == lexer.Dollar && p.peekN(off+1).Kind == lexer.ColonColon {
			off += 2
		}
		for {
			if !p.atNameAt(off) {
				return off
			}
			off++
			if p.peekN(off).Kind != lexer.ColonColon {
				break
			}
			off++
		}
	}
	return off
}

// atFeatureSpecializationPartAt reports whether the token off positions ahead
// opens a FeatureSpecializationPart (KerML.xtext): a specialization or a
// multiplicity. Only such tokens are looked past, since reading beyond a `doc`
// or `;` would pull the trivia that follows into the current member.
func (p *Parser) atFeatureSpecializationPartAt(off int) bool {
	t := p.peekN(off)
	switch t.Kind {
	case lexer.LBracket, lexer.ColonGt, lexer.ColonGtGt, lexer.ColonColonGt, lexer.EqGt:
		return true
	case lexer.Colon:
		off++
		if p.peekN(off).Kind == lexer.Dollar && p.peekN(off+1).Kind == lexer.ColonColon {
			off += 2
		}
		return p.atNameAt(off)
	case lexer.Keyword:
		switch t.KeywordID {
		case "subsets", "references", "crosses", "redefines", "default":
			return true
		case "defined", "typed":
			n := p.peekN(off + 1)
			return n.Kind == lexer.Keyword && n.KeywordID == "by"
		}
	}
	return false
}

// extendedUsageDeclarationAt reports whether the token off positions ahead can
// begin the Usage of an ExtendedUsage, whose declaration, value and body are each optional.
func (p *Parser) extendedUsageDeclarationAt(off int) bool {
	switch t := p.peekN(off); t.Kind {
	case lexer.Identifier, lexer.UnrestrictedName, lexer.Lt, lexer.LBracket,
		lexer.Eq, lexer.ColonEq, lexer.Semicolon, lexer.LBrace:
		return true
	}
	return p.featureSpecializationAt(off)
}

// atKeywordlessFeature reports whether the cursor is at such a feature, either
// directly or behind a `var` prefix (`var p : Real;`).
func (p *Parser) atKeywordlessFeature() bool {
	if p.atVarPrefixedFeature() {
		return true
	}
	return p.keywordlessFeatureAt(0)
}

// atVarPrefixedFeature reports whether `var` prefixes a keyword-less feature
// rather than naming one. `var` is a prefix only in KerML (KerML.xtext:520).
func (p *Parser) atVarPrefixedFeature() bool {
	return p.src.Kind() == source.KindKerML && p.atVarWord() && p.keywordlessFeatureAt(1)
}

// atTextualRepresentationStart matches the KerML TextualRepresentation head
// (`rep` Identification? `language` String), including its language-only spelling.
func (p *Parser) atTextualRepresentationStart() bool {
	if p.atKeyword("rep") {
		next := p.peekN(1)
		return next.Kind == lexer.Identifier ||
			next.Kind == lexer.UnrestrictedName ||
			next.Kind == lexer.Lt || // a short name, `rep <ocl> language "ocl"`
			(next.Kind == lexer.Keyword && next.KeywordID == "language")
	}
	return p.atKeyword("language") && p.peekN(1).Kind == lexer.String
}

// atDefUsageStart reports whether the current token begins a def/usage
// declaration: a feature specialization stated in place of a name, a
// conjugation, a feature-modifier keyword or a kind keyword.
func (p *Parser) atDefUsageStart() bool {
	t := p.peek()
	if p.atFeatureSpecialization() || t.Kind == lexer.Tilde {
		return true
	}
	if p.atTextualRepresentationStart() {
		return true
	}
	if p.atVarPrefixedFeature() || p.atVarPrefix() {
		return true
	}
	if t.Kind != lexer.Keyword {
		return false
	}
	if featureModifierKeywords[t.KeywordID] {
		return true
	}
	if t.KeywordID == "use" {
		return p.atUseCase()
	}
	// `connect` starts an anonymous connection usage without being a kind
	// keyword: `connection c connect a to b` states it after the kind.
	if t.KeywordID == "connect" {
		return true
	}
	if t.KeywordID == "not" {
		return p.atNegatedSatisfy()
	}
	_, isDef := p.definitionKind(t.KeywordID)
	_, isUsage := p.usageKind(t.KeywordID)
	return isDef || isUsage
}

// atNegatedSatisfy reports whether the cursor is at `not satisfy`, the
// satisfaction negated without an `assert` before it. `verify` has no negated
// form (SysML.xtext:2118 is the only production spelling `isNegated`).
func (p *Parser) atNegatedSatisfy() bool {
	if !p.atKeyword("not") {
		return false
	}
	n := p.peekN(1)
	return n.Kind == lexer.Keyword && n.KeywordID == "satisfy"
}

// atUseCase reports whether the current token is `use` immediately followed by
// `case` (the two-word use-case kind keyword).
func (p *Parser) atUseCase() bool {
	if !p.atKeyword("use") {
		return false
	}
	n := p.peekN(1)
	return n.Kind == lexer.Keyword && n.KeywordID == "case"
}

// isModifierOrKindKeyword checks if keyword is a modifier or def/usage kind keyword
func (p *Parser) isModifierOrKindKeyword(kw string) bool {
	_, isMod := featureModifierKeywords[kw]
	_, isDef := p.definitionKind(kw)
	_, isUsage := p.usageKind(kw)
	return isMod || isDef || isUsage
}

// atDirectionKeyword reports whether the cursor is at a feature direction.
func (p *Parser) atDirectionKeyword() bool {
	if !p.at(lexer.Keyword) {
		return false
	}
	switch p.peek().KeywordID {
	case "in", "out", "inout":
		return true
	}
	return false
}

// chainWord marks a feature chain declaration (`attribute chain a.b;`). It is
// a modifier only when a name follows it; otherwise it names the feature.
const chainWord = "chain"

// atChainWord reports whether the cursor is at the word `chain`.
func (p *Parser) atChainWord() bool {
	t := p.peek()
	return t.Kind == lexer.Identifier && p.src.Text(t.Span) == chainWord
}

// atChainModifier reports whether the cursor is at the `chain` modifier of a
// declaration rather than at a feature named `chain`: what follows must spell a
// name (atName), so a word this grammar reserves — `ordered`, `specializes`,
// `default`, `about`, … — leaves `chain` as the name.
func (p *Parser) atChainModifier() bool {
	if !p.atChainWord() {
		return false
	}
	next := p.peekN(1)
	switch next.Kind {
	case lexer.Identifier, lexer.UnrestrictedName, lexer.ColonColon, lexer.Lt:
		return true
	case lexer.Keyword:
		return !p.reservedWord(next.KeywordID)
	}
	return false
}

func (p *Parser) parseFeatureModifiers() featureMods {
	var m featureMods
	p.parseMoreFeatureModifiers(&m)
	p.checkNameAfterMultiplicityPart()
	return m
}

// checkSecondMultiplicityPart reports a multiplicity part written after the specializations of a
// declaration that opener, an `ordered` or `nonunique`, began: only FeatureSpecialization* follows
// a leading MultiplicityPart (SysML.xtext FeatureSpecializationPart).
func (p *Parser) checkSecondMultiplicityPart(opener lexer.Token) {
	if !isPostModifierKeyword(opener) || p.src.Kind() == source.KindKerML {
		return
	}
	if p.at(lexer.LBracket) || isPostModifierKeyword(p.peek()) {
		p.error(p.peek().Span, "a declaration has one multiplicity part, and '"+opener.KeywordID+"' opened it")
	}
}

// checkNameAfterMultiplicityPart reports a name written after the `ordered` or `nonunique`
// that opens a declaration: a MultiplicityPart follows the Identification (SysML.xtext FeatureDeclaration).
func (p *Parser) checkNameAfterMultiplicityPart() {
	last, ok := p.lastToken()
	if !ok || !isPostModifierKeyword(last) || p.src.Kind() == source.KindKerML {
		return
	}
	if p.at(lexer.Identifier) || p.at(lexer.UnrestrictedName) || p.at(lexer.Lt) {
		p.error(p.peek().Span, "a name cannot follow '"+last.KeywordID+"': write the name before '"+last.KeywordID+"'")
	}
}

// parseMoreFeatureModifiers adds the modifier keywords at the cursor to m.
func (p *Parser) parseMoreFeatureModifiers(m *featureMods) {
	for {
		t := p.peek()
		if p.atChainWord() {
			if p.atChainModifier() {
				m.isChain = true
				p.advance()
				continue
			}
			return
		}
		// `composite` or `portion` closes the feature prefix in SysML, where
		// `readonly` is reserved; in KerML the word is a valid feature name.
		if m.isComposite && p.src.Kind() != source.KindKerML &&
			t.Kind == lexer.Identifier && p.src.Text(t.Span) == "readonly" {
			p.error(t.Span, "'readonly' cannot follow '"+compositeOrPortionWord(m.isPortion)+
				"': a prefix says "+compositeOrPortionPair+", not both")
			return
		}
		if t.Kind == lexer.Identifier && p.src.Text(t.Span) == varPrefixWord {
			next := p.peekN(1)
			// KerML FeaturePrefix puts prefix metadata after `var`: `var #M feature f`.
			isModifier := p.isKindKeyword(next) || next.Kind == lexer.Hash ||
				(next.Kind == lexer.Keyword && featureModifierKeywords[next.KeywordID]) ||
				p.atVarPrefixedFeature()
			if isModifier {
				m.isVariable = true
				m.prefixKeyword = varPrefixWord
				m.noteUsageOnly(t)
				p.advance()
				continue
			}
			return
		}
		if t.Kind != lexer.Keyword {
			return
		}
		// `composite`/`portion` closes the prefix to all but `ordered`, `nonunique` and
		// KerML `const`; in KerML a trailing `ordered` is the feature's name.
		kerml := p.src.Kind() == source.KindKerML
		if m.isComposite && kerml &&
			(t.KeywordID == "ordered" || t.KeywordID == "nonunique") &&
			p.peekN(1).Kind == lexer.Identifier {
			p.error(p.peekN(1).Span, fmt.Sprintf("'%s' cannot follow '%s'",
				p.src.Text(p.peekN(1).Span), t.KeywordID))
		}
		if m.isComposite && featureModifierKeywords[t.KeywordID] &&
			t.KeywordID != "ordered" && t.KeywordID != "nonunique" &&
			t.KeywordID != "end" && t.KeywordID != "composite" && t.KeywordID != "portion" &&
			!(kerml && t.KeywordID == "const") {
			p.prefixConflict(t, compositeOrPortionWord(m.isPortion), compositeOrPortionPair)
		}
		p.checkPrefixOrder(&m.order, t)
		switch t.KeywordID {
		case "abstract":
			if m.isAbstract || m.isVariation {
				p.prefixConflict(t, m.abstractOrVariation(), abstractOrVariationPair)
			}
			m.noteDefinitionPrefix(t)
			m.basicPrefix = t
			m.isAbstract = true
		case "variation":
			p.checkVariationNotation(t)
			if m.isAbstract || m.isVariation {
				p.prefixConflict(t, m.abstractOrVariation(), abstractOrVariationPair)
			}
			m.noteDefinitionPrefix(t)
			m.basicPrefix = t
			m.isVariation = true
		case "ref":
			if m.isReference {
				p.repeatedPrefix(t)
			}
			m.isReference = true
			m.noteUsageOnly(t)
		case "end":
			if m.isEnd {
				p.repeatedPrefix(t)
			}
			m.isEnd = true
			m.noteUsageOnly(t)
			p.advance() // consume "end"
			m.cross = p.tryParseCrossFeature()
			continue
		case "constant", "const":
			if p.checkConstantSpelling(t) {
				if m.constantSeen {
					p.repeatedPrefix(t)
				}
				m.constantSeen = true
			}
			m.isConstant = true
			m.noteUsageOnly(t)
		case "event":
			// Check if standalone usage: event <name>; (no typing/body)
			// If followed by identifier/qualified name (not keyword), it's usage keyword
			nextTok := p.peekN(1)
			if nextTok.Kind == lexer.Identifier || (nextTok.Kind == lexer.Keyword && !p.isModifierOrKindKeyword(nextTok.KeywordID)) {
				// Treat as usage keyword, stop consuming modifiers
				return
			}
			if m.isEvent {
				p.repeatedPrefix(t)
			}
			m.isEvent = true
			m.noteUsageOnly(t)
		case "individual":
			// `individual` is a modifier orthogonal to the kind keyword (SysML v2
			// §8.3.9.11), except before `def` or a typing/specialization token,
			// where it is the declaration's own keyword.
			nextTok := p.peekN(1)
			if nextTok.Kind == lexer.Colon || nextTok.Kind == lexer.ColonGt || nextTok.Kind == lexer.ColonGtGt {
				// individual : Type → anonymous usage
				return
			}
			if nextTok.Kind == lexer.Keyword && nextTok.KeywordID == "def" {
				// individual def → DefIndividual keyword
				return
			}
			if m.isIndividual {
				p.repeatedPrefix(t)
			}
			m.noteDefinitionPrefix(t)
			m.isIndividual = true
			m.individual = t
		case "snapshot", "timeslice":
			// The portion loop in parseDefUsage reads a portion prefix the same way
			// for either keyword; only another modifier after it is handled here.
			nextTok := p.peekN(1)
			if nextTok.Kind != lexer.Keyword || !featureModifierKeywords[nextTok.KeywordID] {
				return
			}
			m.portion = ast.PortionSnapshot
			if t.KeywordID == "timeslice" {
				m.portion = ast.PortionTimeslice
			}
			m.noteUsageOnly(t)
		case "public", "protected", "private":
			if !p.misplacedVisibility() {
				m.visibility = visibilityOf(t.KeywordID)
			}
		case "in", "out", "inout":
			if m.direction != ast.DirNone {
				p.prefixConflict(t, m.direction.String(), "one direction ('in', 'out' or 'inout')")
			}
			m.direction = directionOf(t.KeywordID)
			m.noteUsageOnly(t)
		case "composite":
			if m.isComposite || m.isPortion {
				p.prefixConflict(t, compositeOrPortionWord(m.isPortion), compositeOrPortionPair)
			}
			m.isComposite = true
			m.noteUsageOnly(t)
		case "portion":
			if m.isComposite || m.isPortion {
				p.prefixConflict(t, compositeOrPortionWord(m.isPortion), compositeOrPortionPair)
			}
			// A portion is composite in addition to being a portion.
			m.isComposite = true
			m.isPortion = true
			m.noteUsageOnly(t)
		case "readonly":
			if m.isReadonly {
				p.repeatedPrefix(t)
			}
			m.isReadonly = true
			m.noteUsageOnly(t)
		case "derived":
			if m.isDerived {
				p.repeatedPrefix(t)
			}
			m.isDerived = true
			m.noteUsageOnly(t)
		case "ordered":
			if m.isOrdered {
				p.repeatedPrefix(t)
			}
			m.isOrdered = true
			m.noteUsageOnly(t)
		case "nonunique":
			if m.isNonunique {
				p.repeatedPrefix(t)
			}
			m.isNonunique = true
			m.noteUsageOnly(t)
		default:
			return
		}
		p.advance()
	}
}

// prefixOrder is the latest-placed usage prefix keyword read so far, by usagePrefixRank.
type prefixOrder struct {
	rank int
	word string
}

// usagePrefixRank places kw in the SysML usage prefix (SysML.xtext RefPrefix, BasicUsagePrefix,
// OccurrenceUsagePrefix): direction, `derived`, `abstract`/`variation`, `constant`, `ref`, then occurrence words.
func usagePrefixRank(kw string) int {
	switch kw {
	case "in", "out", "inout":
		return 1
	case "derived":
		return 2
	case "abstract", "variation":
		return 3
	case "constant":
		return 4
	case "ref":
		return 5
	case "individual", "snapshot", "timeslice", "event":
		return 6
	}
	return 0
}

// checkPrefixOrder reports the SysML usage prefix keyword t written after one the
// grammar places later, and otherwise records it in o. KerML orders its prefix otherwise.
func (p *Parser) checkPrefixOrder(o *prefixOrder, t lexer.Token) {
	rank := usagePrefixRank(t.KeywordID)
	if rank == 0 || p.src.Kind() == source.KindKerML {
		return
	}
	if rank < o.rank {
		p.error(t.Span, fmt.Sprintf(
			"`%s` must come before `%s`: a usage prefix is written direction, `derived`, `abstract` or `variation`, `constant`, then `ref` (SysML.xtext RefPrefix, BasicUsagePrefix)",
			t.KeywordID, o.word,
		))
		return
	}
	o.rank, o.word = rank, t.KeywordID
}

// misplacedVisibility reports a visibility keyword at the cursor after another visibility, a prefix
// keyword or `return`: a member states one visibility, before any other prefix (SysML.xtext MemberPrefix).
func (p *Parser) misplacedVisibility() bool {
	last, ok := p.lastToken()
	if !ok {
		return false
	}
	t := p.peek()
	switch {
	case last.Kind == lexer.Keyword && isVisibilityKeyword(last.KeywordID):
		p.error(t.Span, "a member states one visibility, and '"+last.KeywordID+"' already gave it")
	case last.Kind == lexer.Keyword && (featureModifierKeywords[last.KeywordID] || last.KeywordID == "return"),
		last.Kind == lexer.Identifier && p.src.Text(last.Span) == varPrefixWord:
		p.error(t.Span, "a visibility comes first: write '"+t.KeywordID+"' before '"+p.src.Text(last.Span)+"'")
	default:
		return false
	}
	return true
}

// isPostModifierKeyword checks if token is a post-multiplicity modifier keyword
func isPostModifierKeyword(tok lexer.Token) bool {
	if tok.Kind != lexer.Keyword {
		return false
	}
	return tok.KeywordID == "ordered" || tok.KeywordID == "nonunique"
}

// parsePostModifiers parses the modifiers that follow a multiplicity part:
// `ordered`, `nonunique`, and on an action usage the `terminate` of a terminate
// action usage (SysML.xtext TerminateNode), which closes the declaration; any
// other kind has it diagnosed.
func (p *Parser) parsePostModifiers(kind ast.UsageKind) featureMods {
	var m featureMods
	for {
		t := p.peek()
		if t.Kind != lexer.Keyword {
			return m
		}
		switch t.KeywordID {
		case "ordered":
			if m.isOrdered {
				p.error(t.Span, "duplicate `ordered`")
			}
			m.isOrdered = true
			p.advance()
		case "nonunique":
			if m.isNonunique {
				p.error(t.Span, "duplicate `nonunique`")
			}
			m.isNonunique = true
			p.advance()
		case "terminate":
			if p.parseTerminateClose(kind, &m) {
				return m
			}
		default:
			return m
		}
	}
}

// parseTerminateClose reads the `terminate` closing an action usage's declaration
// into m and reports whether it closed one; any other kind has it diagnosed.
func (p *Parser) parseTerminateClose(kind ast.UsageKind, m *featureMods) bool {
	t := p.advance()
	if p.referenceMember != "" {
		// A TerminateNode declares its own action (SysML.xtext TerminateNode).
		p.error(t.Span, "'terminate' closes an action usage that declares its action: a '"+p.referenceMember+"' reference names an existing one")
		return false
	}
	if kind != ast.UsageAction {
		p.error(t.Span, "'terminate' closes an action usage: a "+kind.String()+" usage is no terminate action usage")
		return false
	}
	m.isTerminate = true
	m.terminated = p.parseTerminatedOccurrence(t)
	return true
}

// parseTerminatedOccurrence reads the occurrence the `terminate` at kw names
// (SysML.xtext TerminateNode's NodeParameterMember); nil when the usage
// terminates the occurrence containing it.
func (p *Parser) parseTerminatedOccurrence(kw lexer.Token) *ast.TerminateStatement {
	if p.at(lexer.Semicolon) || p.at(lexer.LBrace) || p.at(lexer.RBrace) || p.atEOF() {
		return nil
	}
	if !p.atUnaryExprStart() || isPostModifierKeyword(p.peek()) || p.atKeyword("terminate") {
		p.error(p.peek().Span, msgTerminateClause)
		for !p.at(lexer.Semicolon) && !p.at(lexer.LBrace) && !p.at(lexer.RBrace) && !p.atEOF() {
			p.advance()
		}
		return nil
	}
	ts := &ast.TerminateStatement{Target: p.ParseExpression()}
	ts.NodeSpan = p.spanFrom(kw.Span.Offset)
	return ts
}

// msgTerminateClause diagnoses a clause after `terminate` that is no occurrence
// expression: the marker closes the declaration (SysML.xtext TerminateNode).
const msgTerminateClause = "'terminate' closes the declaration of a terminate action usage: the occurrence it terminates (`terminate process`) or only its body follows"

// modifierImpliedKind gives the kind an occurrence modifier declares with no kind
// keyword after it (SysML.xtext IndividualUsage, PortionUsage, EventOccurrenceUsage).
func modifierImpliedKind(mods featureMods) (ast.UsageKind, string) {
	switch {
	case mods.isIndividual:
		return ast.UsageIndividual, "individual"
	case mods.portion == ast.PortionSnapshot:
		return ast.UsageOccurrence, "snapshot"
	case mods.portion == ast.PortionTimeslice:
		return ast.UsageOccurrence, "timeslice"
	case mods.isEvent:
		return ast.UsageOccurrence, "event"
	}
	return ast.UsageAttribute, ""
}

// parsePortionPrefix reads a `snapshot`/`timeslice` prefix (SysML v2 8.3.9.11) into
// mods and returns the usage itself when no kind keyword follows (`timeslice t;`).
func (p *Parser) parsePortionPrefix(start int, mods *featureMods, prefixes *[]*ast.PrefixMetadata) *ast.Usage {
	for p.atKeyword("snapshot") || p.atKeyword("timeslice") {
		p.checkPrefixOrder(&mods.order, p.peek())
		tok := p.advance()
		portion := ast.PortionSnapshot
		if tok.KeywordID == "timeslice" {
			portion = ast.PortionTimeslice
		}
		if mods.portion != ast.PortionNone {
			p.error(tok.Span, "a usage declares at most one portion kind ('snapshot' or 'timeslice')")
		}
		mods.portion = portion
		mods.noteUsageOnly(tok)
		// The portion kind is part of the usage prefix, so prefix metadata may
		// still follow it: `snapshot #Classified part s;`.
		*prefixes = append(*prefixes, p.parsePrefixMetadata()...)
		if !p.atPortionedKind(tok.KeywordID) {
			isAll := p.acceptSufficientAll()
			return p.parseUsage(start, ast.UsageOccurrence, tok.KeywordID, *mods, isAll)
		}
	}
	return nil
}

// parseDefUsage parses a definition or usage declaration. The caller has
// already established (via atDefUsageStart) that a def/usage begins here.
func (p *Parser) parseDefUsage(start int) ast.Node {
	return p.parseDefUsageAfter(start, false)
}

// parseDefUsageAfter parses a definition or usage declaration. After `return` a usage is
// written with one kind keyword, where elsewhere a second one after it is read past.
func (p *Parser) parseDefUsageAfter(start int, returned bool) ast.Node {
	// Parse optional `#MetadataType` prefixes (user-defined keywords)
	h := &declHead{p: p, start: start, prefixes: p.parsePrefixMetadata()}

	// A specialization where the name would go declares an unnamed usage of the
	// default kind (`:>> x`, `redefines x`), whichever spelling it was written in.
	if p.atFeatureSpecialization() {
		u := p.parseUsage(start, ast.UsageAttribute, "", featureMods{}, false)
		return h.finish(u)
	}

	h.mods = p.parseFeatureModifiers()

	// A satisfaction is negated with no `assert` before it: `not satisfy r by p;`
	// (SysML.xtext:2118, SatisfyRequirementUsage `'assert'? isNegated ?= 'not'?`).
	if p.atNegatedSatisfy() {
		h.mods.isNegated = true
		p.advance() // 'not'
	}

	// UsagePrefix ends in UsageExtensionKeyword* (SysML.xtext:582), so prefix
	// metadata may follow the modifiers: `abstract #Classified z;`.
	h.prefixes = append(h.prefixes, p.parsePrefixMetadata()...)

	// `abstract #M ordered;`: the declaration after the keywords is its MultiplicityPart alone.
	if isPostModifierKeyword(p.peek()) {
		p.parseMoreFeatureModifiers(&h.mods)
		p.checkNameAfterMultiplicityPart()
	}

	if u := p.parsePortionPrefix(start, &h.mods, &h.prefixes); u != nil {
		return h.finish(u)
	}

	// Two-word `use case` kind keyword.
	if p.atUseCase() {
		p.advance() // 'use'
		p.advance() // 'case'
		if p.atKeyword("def") {
			p.advance() // 'def'
			return h.finish(p.parseDefinition(start, ast.DefUseCase, useCaseKind, h.mods, false, true))
		}
		return h.finish(p.parseUsage(start, ast.UsageUseCase, useCaseKind, h.mods, false))
	}

	t := p.peek()
	kw := ""
	if t.Kind == lexer.Keyword {
		kw = t.KeywordID
	}

	// Special case: perform action <name> (declaration form)
	// Pattern: perform action generateTorque: GenerateTorque;
	// Skip "perform" and parse as regular "action" usage
	if kw == "perform" && p.peekN(1).Kind == lexer.Keyword && p.peekN(1).KeywordID == "action" {
		p.advance() // consume 'perform'
		// The prefix says the action is performed by whatever declares it, which
		// the kind keyword alone would lose (PerformActionUsage, SysML v2 §7.17.6).
		h.mods.prefixKeyword = "perform"
		kw = "action" // treat as regular action keyword
		// Continue to dual-keyword path (don't enter usage-only block)
	} else if isUsageOnlyKeyword(kw) {
		return p.parseUsageOnlyMember(h, kw, t)
	}

	// Special case: if current token is 'def' (after prefixes/modifiers), parse as generic definition
	// This handles patterns like `#scenario def X` where prefix acts as semantic annotation
	if p.atKeyword("def") {
		p.advance() // consume 'def'
		// `individual #Tag def F` is an IndividualDefinition, not a generic class: the
		// metadata sits between the two words (SysML.xtext IndividualDefinition).
		if h.mods.isIndividual {
			return h.finish(p.parseDefinition(start, ast.DefIndividual, "individual", h.mods, false, true))
		}
		// Use generic definition kind (or could extract from prefix)
		return h.finish(p.parseDefinition(start, ast.DefClass, "", h.mods, false, true))
	}

	defKind, ok := p.definitionKind(kw)
	if !ok {
		return p.parseKeywordlessUsage(h)
	}
	return p.parseKindedDeclaration(h, kw, t, defKind, returned)
}

// declHead is what parseDefUsageAfter has read of a declaration when its kind keyword decides the rest.
type declHead struct {
	p        *Parser
	start    int
	mods     featureMods
	prefixes []*ast.PrefixMetadata
	// misplaced replaces the declaration once parsed, when the body does not own such a member.
	misplaced *ast.ErrorNode
}

// finish gives the parsed declaration its prefix metadata, or returns the error node standing in for it.
func (h *declHead) finish(node ast.Node) ast.Node {
	if h.misplaced != nil {
		h.misplaced.NodeSpan = h.p.spanFrom(h.start)
		return h.misplaced
	}
	if len(h.prefixes) == 0 {
		return node
	}
	if u, ok := node.(*ast.Usage); ok {
		u.Prefixes = append(h.prefixes, u.Prefixes...)
	} else if d, ok := node.(*ast.Definition); ok {
		d.Prefixes = append(h.prefixes, d.Prefixes...)
	}
	return node
}

// isUsageOnlyKeyword reports whether kw is a usage-only keyword, one that never has a def form.
func isUsageOnlyKeyword(kw string) bool {
	return kw == "subject" || kw == "objective" || kw == "succession" || kw == "inv" || kw == "connect" || kw == "connector" || kw == "bind" || kw == "satisfy" || kw == "verify" || kw == "include" || kw == "step" || kw == "expr" || kw == "interaction" || kw == "require" || kw == "transition" || kw == "perform" || kw == "exhibit" || kw == "variant" || kw == "assert" || kw == "assume" || kw == "event" || kw == "stakeholder" || kw == "frame" || kw == "actor" || kw == "expose" || kw == "render" || kw == "allocate"
}

// parseUsageOnlyMember parses the declaration a usage-only keyword begins; t is that keyword, not yet consumed.
func (p *Parser) parseUsageOnlyMember(h *declHead, kw string, t lexer.Token) ast.Node {
	if node, done := p.parseUnprefixedKeywordForm(h, kw); done {
		return node
	}

	if len(h.prefixes) > 0 && prefixMetadataFollowsKeyword(kw) {
		p.reportMisplacedPrefixMetadata(h.prefixes, t)
		p.recoverComments(h.prefixes[0].Span().Offset, t)
	}

	// A member the body does not own is parsed as itself and then replaced by an ErrorNode. `assume` and
	// `require` also spell a constraint usage (`require x { }`); atKindPrefix reports their prefix form.
	if !p.bodyAdmitsMember(kw) && kw != "assume" && kw != "require" {
		h.misplaced = p.misplacedMember(t)
	}

	p.advance() // consume the kind keyword
	if prefixMetadataFollowsKeyword(kw) {
		h.prefixes = append(h.prefixes, p.parsePrefixMetadata()...)
	}
	if kw == "variant" {
		if node, done := p.parseVariantElement(h, kw, t); done {
			return node
		}
	}
	isAll := p.acceptSufficientAll()
	switch kw {
	case "render", "frame":
		return p.parseRenderOrFrameMember(h, kw, isAll)
	case "exhibit":
		// Only `exhibit state` declares a state; every other exhibit names an existing one through an
		// OwnedReferenceSubsetting (SysML.xtext ExhibitStateUsage; SysML v2 §8.3.17).
		if p.acceptKeyword("state") {
			return h.finish(p.parseUsage(h.start, ast.UsageState, "exhibit state", h.mods, isAll))
		}
		return h.finish(p.parseReferenceMemberUsage(
			h.start, ast.UsageState, kw, "state", h.mods, p.parseStateBody, true))
	case "include":
		if p.atUseCase() {
			return p.parseIncludedUseCaseDeclaration(h, isAll)
		}
		return p.parseIncludedUseCaseReference(h)
	case "succession":
		if node, done := p.parseSuccessionForm(h, kw, isAll); done {
			return node
		}
	case "event":
		// `event m.start;` names an existing occurrence rather than declaring one, and takes a value part
		// like any usage (SysML.xtext EventOccurrenceUsage).
		if !p.atKeyword("occurrence") && !p.at(lexer.Colon) {
			u := p.parseReferenceMemberUsage(
				h.start, ast.UsageOccurrence, kw, "occurrence", h.mods, p.parseDefUsageBodyMembers, true)
			u.IsEvent = true
			return h.finish(u)
		}
	}
	return p.parseKindPrefixedUsage(h, kw, isAll)
}

// parseUnprefixedKeywordForm parses the forms of a usage-only keyword that are decided before the keyword
// is consumed. It reports false when the keyword is still to be read as a member keyword.
func (p *Parser) parseUnprefixedKeywordForm(h *declHead, kw string) (ast.Node, bool) {
	// Special case: perform <ref>; (shorthand without action keyword)
	// Must check BEFORE consuming keyword token
	if kw == "perform" && !p.atKeyword("action") {
		p.advance() // consume 'perform'
		return h.finish(p.parsePerformedActionReference(h.start, h.mods, "perform")), true
	}

	// A member keyword can also be an ordinary name (KerML has no `frame` or `render` keyword; the library
	// writes `in frame : SpatialFrame[1]`): it is the name unless what follows can begin the member form.
	if memberKeywordNames[kw] && !p.atMemberKeywordUsedAsKeyword(kw) {
		return h.finish(p.parseUsage(h.start, ast.UsageAttribute, "", h.mods, false)), true
	}

	// `connect a to b { … }` is a connection usage whose ends the keyword
	// introduces; it declares nothing of its own (SysML.xtext ConnectionUsage).
	if kw == "connect" {
		p.advance() // consume 'connect'
		return h.finish(p.parseUsage(h.start, ast.UsageConnection, "connect", h.mods, false)), true
	}

	// `inv true v { … }` and `inv false v { … }`: the truth keyword is the
	// invariant's polarity, not its name (KerML.xtext Invariant, isNegated ?= 'false').
	if kw == "inv" && (p.peekN(1).KeywordID == "true" || p.peekN(1).KeywordID == "false") {
		p.advance() // 'inv'
		h.mods.isNegated = p.peek().KeywordID == "false"
		p.advance()
		return h.finish(p.parseUsage(h.start, ast.UsageConstraint, "inv", h.mods, false)), true
	}
	return nil, false
}

// parseVariantElement reads what follows `variant`, which declares a variant of the variation that owns it
// (VariantMembership, SysML v2 §7.20). It reports false when the declaration is still to be parsed.
func (p *Parser) parseVariantElement(h *declHead, kw string, t lexer.Token) (ast.Node, bool) {
	h.mods.isVariant = true
	h.mods.noteUsageOnly(t)
	// The variant element carries its own usage prefix (SysML.xtext
	// VariantUsageElement → OccurrenceUsagePrefix): `variant ref port a;`.
	beforeModifiers := p.peek().Span.Offset
	p.parseMoreFeatureModifiers(&h.mods)
	prefixed := p.peek().Span.Offset != beforeModifiers
	h.prefixes = append(h.prefixes, p.parsePrefixMetadata()...)
	if u := p.parsePortionPrefix(h.start, &h.mods, &h.prefixes); u != nil {
		return h.finish(u), true
	}
	// `variant part def D;`: a VariantUsageElement is a usage (SysML.xtext:700),
	// so the definition is read and rejected at `variant`.
	if p.isKindKeywordAfter(kw, p.peek()) && p.peekN(1).Kind == lexer.Keyword && p.peekN(1).KeywordID == "def" {
		defKw := p.advance().KeywordID
		p.advance() // 'def'
		return h.finish(p.parseDefinition(h.start, p.definitionKindOf(defKw), defKw, h.mods, false, true)), true
	}
	// `variant P::x;` and `variant a.b;` name the feature they reference (SysML-textual-bnf VariantReference
	// :343-345); a lone `variant x;` declares x, and a VariantReference takes no usage prefix.
	if !prefixed && p.atQualifiedOrChainedName() {
		u := p.parseReferenceMemberUsage(h.start, ast.UsagePart, "variant", "feature", h.mods, p.parseDefUsageBodyMembers, false)
		u.IsVariant = true
		return h.finish(u), true
	}
	return nil, false
}

// parseRenderOrFrameMember parses `render`, the rendering a view uses, or `frame`, the concern a requirement
// frames: a reference, or a declaration after `rendering` or `concern` (SysML v2 §8.3.20, §8.3.26).
func (p *Parser) parseRenderOrFrameMember(h *declHead, kw string, isAll bool) ast.Node {
	declKeyword, noun, body := "rendering", "rendering", p.parseDefUsageBodyMembers
	if kw == "frame" {
		declKeyword, noun, body = "concern", "concern", p.parseRequirementBody
	}
	if p.acceptKeyword(declKeyword) {
		return h.finish(p.parseUsage(h.start, p.usageKindOf(kw), kw, h.mods, isAll))
	}
	return h.finish(p.parseReferenceMemberUsage(h.start, p.usageKindOf(kw), kw, noun, h.mods, body, false))
}

// parseIncludedUseCaseDeclaration parses the full form `include use case <name>`, at `use`.
func (p *Parser) parseIncludedUseCaseDeclaration(h *declHead, isAll bool) ast.Node {
	p.advance() // consume 'use'
	p.advance() // consume 'case'
	// The prefix says the use case is included, which the kind keyword alone
	// would lose (IncludeUseCaseUsage, SysML v2 §7.23.4).
	h.mods.prefixKeyword = "include"
	u := p.parseUsage(h.start, ast.UsageUseCase, useCaseKind, h.mods, isAll)
	if u != nil {
		// `include use case <name> : Type` is a use case usage typed by Type that includes it.
		if len(u.Relationships) > 0 && u.Relationships[0].Kind == ast.RelTyping {
			// Insert includes relationship pointing to typing target
			typing := u.Relationships[0].Target
			u.Relationships = append([]*ast.Relationship{
				{Kind: ast.RelIncludes, Target: typing},
			}, u.Relationships...)
		}
	}
	return h.finish(u)
}

// parseIncludedUseCaseReference parses the shorthand `include <ref>[mult] { body };`, a use case usage
// with an includes relationship.
func (p *Parser) parseIncludedUseCaseReference(h *declHead) ast.Node {
	u := &ast.Usage{
		Kind:        ast.UsageUseCase,
		IsAbstract:  h.mods.isAbstract,
		IsReference: h.mods.isReference,
		IsVariable:  h.mods.isVariable,
		IsEnd:       h.mods.isEnd,
		Visibility:  h.mods.visibility,
		Direction:   h.mods.direction,
		IsComposite: h.mods.isComposite,
		IsPortion:   h.mods.isPortion,
	}
	u.NodeBase.NodeSpan = p.spanFrom(h.start)

	// Parse reference target
	target := p.parseRelationshipTarget()
	if target != nil {
		// Add as includes relationship
		u.Relationships = append(u.Relationships, &ast.Relationship{
			Kind:   ast.RelIncludes,
			Target: target,
		})
	} else {
		// The reference form of `include` subsets an existing use case, so it
		// names one (SysML.xtext:2300 IncludeUseCaseUsage).
		p.error(p.peek().Span, "expected a use case reference after 'include'")
	}

	// FeatureSpecializationPart? ValuePart? (SysML.xtext:2300)
	p.parseFeatureSpecializationPart(u)
	p.parseUsageValue(u)

	// Expect semicolon or body
	if p.accept2(lexer.Semicolon) {
		u.HasBody = false
	} else if p.at(lexer.LBrace) {
		p.advance() // consume '{'
		u.Members = p.parseIncludedUseCaseBody()
		u.HasBody = true
	} else {
		p.expectBodyOrEnd("include")
	}

	u.NodeSpan = p.spanFrom(h.start)
	return h.finish(u)
}

// parseIncludedUseCaseBody parses the members of an `include <ref> { … }` body, after its `{`.
func (p *Parser) parseIncludedUseCaseBody() []ast.Node {
	var members []ast.Node
	leave := p.pushBodyContext(usageBodyContext(ast.UsageUseCase))
	for !p.at(lexer.RBrace) && !p.atEOF() {
		members = append(members, p.memberStart()...)
		m := p.parseBodyMember()
		if m != nil {
			members = append(p.markAttached(m, members), p.takeRecovered()...)
			members = append(members, m)
		}
	}
	leave()
	members = append(members, p.closeComments()...)
	p.expect(lexer.RBrace, msgExpectedBodyClose)
	return members
}

// parseSuccessionForm parses the two successions that are not a plain usage, a guarded one and a
// succession flow. It reports false for any other.
func (p *Parser) parseSuccessionForm(h *declHead, kw string, isAll bool) (ast.Node, bool) {
	// A guard between the ends makes the succession a transition
	// (SysML.xtext:1719 GuardedSuccession returns TransitionUsage): `succession S first a if g then b;`.
	if p.atGuardedSuccession() {
		node := p.parseTransitionMember(h.start)
		if tm, ok := node.(*ast.TransitionMember); ok {
			tm.IsSuccession = true
		}
		return h.finish(node), true
	}

	// `succession flow from X to Y` is a flow that is also a succession
	// (SysML.xtext:1278 SuccessionFlowUsage); the prefix keeps it apart.
	if p.atKeyword("flow") {
		// Its `all` belongs to the FlowDeclaration, after `flow` (KerML.xtext:1001).
		if isAll {
			p.error(p.peek().Span, "'all' follows 'flow' in a succession flow: write `succession flow all`")
		}
		p.advance()
		h.mods.prefixKeyword = kw
		return h.finish(p.parseUsage(h.start, ast.UsageFlow, "flow", h.mods, p.acceptSufficientAll() || isAll)), true
	}
	return nil, false
}

// acceptKindPrefixNegation reads the `not` after `assert`, `assume` or `require` when it negates the
// declaration (Invariant::isNegated, SysML.xtext:2008); a `not` with nothing after it is the node returned.
func (p *Parser) acceptKindPrefixNegation(h *declHead, kw string) *ast.ErrorNode {
	if !kindPrefixKeywords[kw] {
		return nil
	}
	// `assert not c { … }` negates the reference form too, where `assert not (x > 1);` negates an expression.
	if p.atKeyword("not") &&
		(p.isKindKeywordAfter(kw, p.peekN(1)) || p.namesReference(1)) {
		h.mods.isNegated = true
		p.advance()
	}

	// A `not` with nothing after it negates neither a declaration nor an
	// expression, so the assertion states no condition at all.
	if p.atKeyword("not") {
		switch p.peekN(1).Kind {
		case lexer.Semicolon, lexer.RBrace, lexer.EOF:
			p.advance() // 'not'
			return p.errorNodeSkip(h.start, "expected a condition after 'not'")
		}
	}
	return nil
}

// parseKindPrefixedUsage parses the usage after a usage-only keyword that may prefix a kind:
// `assert constraint { … }` is an anonymous constraint, not one named `constraint`.
func (p *Parser) parseKindPrefixedUsage(h *declHead, kw string, isAll bool) ast.Node {
	if en := p.acceptKindPrefixNegation(h, kw); en != nil {
		return en
	}

	// `assert c;` and `assert c : C;` name an existing constraint and take
	// no ValuePart (SysML v2 8.2.2.20.2, AssertConstraintUsage).
	if kw == "assert" && p.atAssertedReference() {
		u := p.parseReferenceMemberUsage(
			h.start, ast.UsageConstraint, kw, "constraint", h.mods, p.parseConstraintBody, false)
		u.IsNegated = h.mods.isNegated
		return h.finish(u)
	}

	// A prefix keyword qualifies a two-word kind as well as a one-word one: `variant use case uc11;`
	// is a use case usage (SysML.xtext:700, VariantUsageElement).
	if (kindPrefixKeywords[kw] || kw == "variant") && p.atUseCase() {
		p.advance() // 'use'
		p.advance() // 'case'
		if kindPrefixKeywords[kw] {
			h.mods.prefixKeyword = kw
		}
		return h.finish(p.parseUsage(h.start, ast.UsageUseCase, useCaseKind, h.mods, isAll))
	}

	// `variant` prefixes a kind when a name follows it (`variant attribute diameterSmall = 70[mm];`);
	// with no name, the second keyword is the variant's own name.
	kindKeyword := kw
	if p.isKindKeywordAfter(kw, p.peek()) &&
		(kindPrefixKeywords[kw] || (kw == "variant" && !namesDeclaration(p.peekN(1)))) {
		kindKeyword = p.peek().KeywordID
		// `variant` is a modifier of the declaration it prefixes, recorded
		// as isVariant; a prefix keyword says what the declaration is for.
		if kindPrefixKeywords[kw] {
			h.mods.prefixKeyword = kw
		}
		p.advance()
	}
	return h.finish(p.parseUsage(h.start, p.usageKindOf(kindKeyword), kindKeyword, h.mods, isAll))
}

// parseKeywordlessUsage parses a declaration that has no kind keyword, such as a parameter in a calc
// or action body (`in x: Integer;`, `in seq[1..*] ordered;`), or returns nil when nothing declares one.
func (p *Parser) parseKeywordlessUsage(h *declHead) ast.Node {
	// An `end` whose declaration is omitted entirely is only an interface
	// default end or an `end ref` (SysML v2 8.2.2.14.1).
	if h.mods.isEnd && (p.at(lexer.Semicolon) || p.at(lexer.LBrace)) {
		return h.finish(p.parseAnonymousEndUsage(h.start, h.mods))
	}

	// `ordered;`, `ordered nonunique : T;`: a declaration may be its MultiplicityPart
	// alone (SysML.xtext FeatureSpecializationPart).
	hasModifiers := h.mods.direction != ast.DirNone || h.mods.isReference || h.mods.isEnd ||
		h.mods.isComposite || h.mods.isDerived || h.mods.isIndividual || h.mods.isEvent ||
		h.mods.portion != ast.PortionNone || h.mods.isOrdered || h.mods.isNonunique
	hasNameWithMultOrMods := p.atNameOrKeyword() && (p.peekN(1).Kind == lexer.LBracket || p.peekN(1).Kind == lexer.Colon || isPostModifierKeyword(p.peekN(1)))
	// A DefaultReferenceUsage needs no keyword at all (SysML.xtext:632):
	// `T1 = 10.0;`, `distancePerVolume :> scalarQuantities = d / v;`.
	keywordlessDecl := p.atKeywordlessFeature()
	// SysML v2 §7.27.4: a user-defined keyword may declare a usage without any language-defined keyword
	// (`#cause 'battery old' { ... }`); its kind comes from the metadata, not the syntax.
	keywordOnlyUsage := len(h.prefixes) > 0 && p.extendedUsageDeclarationAt(0)
	if hasModifiers || hasNameWithMultOrMods || keywordOnlyUsage || keywordlessDecl {
		kind, keyword := modifierImpliedKind(h.mods)
		return h.finish(p.parseUsage(h.start, kind, keyword, h.mods, false))
	}
	return h.finish(nil)
}

// parseKindedDeclaration parses the definition or usage the kind keyword kw begins; t is the token
// parseDefUsageAfter read the kind from, and the kind keyword is not yet consumed.
func (p *Parser) parseKindedDeclaration(h *declHead, kw string, t lexer.Token, defKind ast.DefinitionKind, returned bool) ast.Node {
	p.advance() // consume the kind keyword

	// `individual : T` is an anonymous individual occurrence usage; `snapshot` is
	// handled with the usage-only keywords above.
	if kw == "individual" {
		h.mods.isIndividual = true
		h.mods.individual = t
	}

	// Parse 'all' modifier if present (appears after keyword, before name)
	isAll := p.acceptSufficientAll()

	if p.atChainModifier() {
		h.mods.isChain = true
		p.advance()
	}

	// A secondary kind keyword makes a compound kind (`assoc struct`) or is prefixed by the first
	// (`item part Shape`); any other kind keyword is the name (`attribute item : Integer`) and stays.
	kindKeyword := kw
	var secondary lexer.Token
	if p.atSecondaryKind(kw) {
		secondary = p.peek()
		kindKeyword = p.peek().KeywordID
		defKind = p.definitionKindOf(kindKeyword)
		// `analysis case` keeps the kind its first word declares and both words
		// as the keyword written: the production spells `analysis` alone.
		if isCaseKindCompound(kw, kindKeyword) {
			kindKeyword = kw + " " + kindKeyword
			defKind = p.definitionKindOf(kw)
		}
		p.advance() // consume secondary keyword
	}

	if p.atKeyword("def") {
		p.advance() // consume 'def'
		return h.finish(p.parseDefinition(h.start, defKind, kindKeyword, h.mods, isAll, true))
	}

	// A definition-only keyword (metaclass, struct, class, predicate, bool) needs no `def` suffix
	// and has no usage form.
	_, hasUsageForm := p.usageKind(kw)
	if !hasUsageForm {
		// Definition-only keyword - parse as definition directly
		return h.finish(p.parseDefinition(h.start, defKind, kindKeyword, h.mods, isAll, false))
	}

	// 'datatype' is parsed uniformly as a usage keyword; the symbol builder and the semantics passes,
	// which see relationships and body structure, classify it as a definition or a usage.

	// A secondary keyword refines a definition's kind (`individual item def`); a usage keeps the first
	// keyword's kind and keyword (`item part Shape` is an item usage), and `assoc struct` keeps both words.
	keyword := kw
	if kw == "assoc" && kindKeyword == "struct" {
		keyword = "assoc struct"
	}
	if strings.Contains(kindKeyword, " ") {
		keyword = kindKeyword
	}
	if returned && keyword == kw && secondary.Span.Len > 0 {
		p.reportSecondKindOfReturn(kw, secondary)
	}
	// A KerML classifier is read as a usage and classified later, but its
	// prefix is still TypePrefix (KerML.xtext:313).
	if p.src.Kind() == source.KindKerML && isKerMLClassifierDefinitionKeyword(kw) {
		p.checkDefinitionPrefix(h.mods)
	}
	return h.finish(p.parseUsage(h.start, p.usageKindOf(kw), keyword, h.mods, isAll))
}

// reportSecondKindOfReturn refuses the keyword written after the kind keyword of a return
// parameter: a prefix word stands before the kind, and no second kind follows it.
func (p *Parser) reportSecondKindOfReturn(kind string, second lexer.Token) {
	if usagePrefixRank(second.KeywordID) > 0 {
		p.error(second.Span, "a usage prefix comes before the kind keyword: write '"+second.KeywordID+"' before '"+kind+"'")
		return
	}
	p.error(second.Span, "'"+second.KeywordID+"' cannot follow '"+kind+"': a return parameter is declared with one kind keyword")
}

// parseDefinition parses a definition. keyword is the kind keyword as consumed
// from the token stream, kept so a synonym spelling can be told from the
// canonical one. defKeywordConsumed distinguishes SysML <kind> def from
// KerML classifier declarations, which share DefinitionKind values.
func (p *Parser) parseDefinition(start int, kind ast.DefinitionKind, keyword string, mods featureMods, isAll, defKeywordConsumed bool) *ast.Definition {
	p.checkDefinitionPrefix(mods)
	if kind == ast.DefEnumeration && defKeywordConsumed && mods.defPrefix.Span.Len > 0 {
		p.error(mods.defPrefix.Span, fmt.Sprintf("'%s' cannot prefix an enumeration definition: an enum def admits no definition prefix and is always a variation",
			p.src.Text(mods.defPrefix.Span)))
	}
	if defKeywordConsumed {
		p.checkDefinitionKindPrefix(kind, mods)
	}
	def := &ast.Definition{
		Kind:          kind,
		Keyword:       keyword,
		HasDefKeyword: defKeywordConsumed,
		IsAbstract:    mods.isAbstract,
		IsVariation:   mods.isVariation,
		IsAll:         isAll,
		IsConstant:    mods.isConstant,
		IsEvent:       mods.isEvent,
		IsIndividual:  mods.isIndividual,
		Visibility:    mods.visibility,
		Ident:         p.parseIdentification(),
	}
	if mods.isIndividual {
		def.IndividualKeyword = mods.individual.Span
	}
	if !defKeywordConsumed && isKerMLClassifierDefinitionKeyword(keyword) && p.at(lexer.LBracket) {
		def.Multiplicity = p.parseMultiplicity()
	}
	def.Relationships = p.parseRelationships(declClassifierDef)

	defer p.pushBodyContext(defBodyContext(kind))()
	def.Members, def.HasBody = p.parseDefinitionBody(def)
	def.NodeSpan = p.spanFrom(start)
	return def
}

// parseDefinitionBody parses a definition's body, or the `;` ending a bodiless
// one, in the notation its kind declares members in.
func (p *Parser) parseDefinitionBody(def *ast.Definition) ([]ast.Node, bool) {
	p.skipParameterList()
	switch def.Kind {
	case ast.DefAction, ast.DefOccurrence:
		// Action/occurrence def bodies: mixed (declarations + behavioral statements)
		// Occurrence defs support temporal ordering of messages/events (interactions)
		return p.parseBodyOrSemicolon(p.parseActionBodyMixed)
	case ast.DefCalc:
		// Calculation def bodies: mixed (parameters + return statements)
		return p.parseBodyOrSemicolon(p.parseCalcBody)
	case ast.DefConstraint:
		// Constraint def bodies: always use parseConstraintBody (handles assert/assume/bare expressions)
		return p.parseBodyOrSemicolon(p.parseConstraintBody)
	case ast.DefRequirement, ast.DefConcern, ast.DefViewpoint:
		// Requirement def bodies: a requirement member may appear anywhere in the
		// body, not only first, so the whole body is parsed as a requirement body
		// (which falls back to general body members). A concern definition is a
		// requirement definition and a viewpoint definition a concern definition
		// (SysML v2 §7.19), so all three carry require/assume/subject/actor.
		return p.parseBodyOrSemicolon(p.parseRequirementBody)
	case ast.DefState:
		// State def bodies are state bodies, like state usage bodies: what the
		// first member happens to be does not change what the rest may be, and
		// the generic body member parser knows nothing of regions or transitions.
		// `parallel` marks the substates orthogonal, and only a body may follow it
		// (SysML.xtext StateDefBody).
		if p.atKeyword("parallel") {
			def.IsParallel = true
			p.advance()
			if _, ok := p.expect(lexer.LBrace, "expected '{' after 'parallel'"); ok {
				return p.parseStateBody(), true
			}
			return nil, false
		}
		return p.parseBodyOrSemicolon(p.parseStateBody)
	case ast.DefCase, ast.DefAnalysisCase, ast.DefVerificationCase, ast.DefUseCase:
		// Case bodies may end in a ResultExpressionMember (SysML.xtext
		// CalculationBodyPart): `vehicle.mass` as the last member.
		return p.parseBodyOrSemicolon(p.parseCaseBody)
	case ast.DefEnumeration:
		// Enumeration bodies hold EnumeratedValues, whose keyword and
		// declaration are both optional (SysML.xtext EnumeratedValue): `= 60.0;`.
		return p.parseBodyOrSemicolon(func() []ast.Node { return p.parseEnumBody(def) })
	default:
		return p.parseDefUsageBody()
	}
}

// skipParameterList reports and skips a `( ... )` after a declaration head, so the kind's
// body parser reads what follows; parameters are body features (KerML.xtext ParameterMember).
func (p *Parser) skipParameterList() {
	if !p.at(lexer.LParen) {
		return
	}
	open := p.advance()
	// A list that closes before the body is skipped whole, semicolons inside
	// included; one that never closes ends at the first terminator.
	closes := p.parenGroupCloses()
	depth := 1
	for depth > 0 && !p.atEOF() && !p.at(lexer.LBrace) && !p.at(lexer.RBrace) && !(p.at(lexer.Semicolon) && !closes) {
		switch p.advance().Kind {
		case lexer.LParen:
			depth++
		case lexer.RParen:
			depth--
		}
	}
	p.error(open.Span, "a declaration takes no parenthesised parameter list: declare each parameter as a directed feature of the body, `in <name> : <Type>;`")
}

// parenGroupCloses reports whether the `(` just consumed is matched by a `)`
// before a brace or the end of the file.
func (p *Parser) parenGroupCloses() bool {
	depth := 1
	for off := 0; depth > 0; off++ {
		switch p.peekN(off).Kind {
		case lexer.EOF, lexer.LBrace, lexer.RBrace:
			return false
		case lexer.LParen:
			depth++
		case lexer.RParen:
			depth--
		}
	}
	return true
}

// parseBodyOrSemicolon accepts the `;` of a bodiless declaration, else parses
// the body that must follow with parseBody.
func (p *Parser) parseBodyOrSemicolon(parseBody func() []ast.Node) ([]ast.Node, bool) {
	if p.accept2(lexer.Semicolon) {
		return nil, false
	}
	if p.expectBodyOrEnd("declaration") {
		return parseBody(), true
	}
	return nil, false
}

// isKerMLClassifierDefinitionKeyword identifies keyword forms using KerML's
// ClassifierDeclaration (and the shared TypeDeclaration) multiplicity slot.
func isKerMLClassifierDefinitionKeyword(keyword string) bool {
	switch keyword {
	case "type", "classifier", "class", "datatype", "struct", "assoc", "behavior",
		"function", "predicate", "interaction", "metaclass":
		return true
	default:
		return false
	}
}

// defBodyContext returns the body notation a definition of the given kind
// declares its members in.
func defBodyContext(kind ast.DefinitionKind) bodyContext {
	switch kind {
	case ast.DefInterface:
		return bodyInterface
	case ast.DefAction, ast.DefBehavior:
		return bodyAction
	case ast.DefState:
		return bodyState
	case ast.DefCalc, ast.DefConstraint: // ConstraintDefinition opens a CalculationBody (SysML.xtext)
		return bodyCalc
	case ast.DefCase, ast.DefAnalysisCase, ast.DefVerificationCase, ast.DefUseCase:
		return bodyCase
	case ast.DefRequirement, ast.DefConcern, ast.DefViewpoint:
		return bodyRequirement
	case ast.DefView:
		return bodyViewDef
	}
	return bodyOther
}

// usageBodyContext returns the body notation a usage of the given kind declares
// its members in.
func usageBodyContext(kind ast.UsageKind) bodyContext {
	switch kind {
	case ast.UsageInterface:
		return bodyInterface
	case ast.UsageAction, ast.UsageTransition, ast.UsageStep, ast.UsageBehavior:
		return bodyAction
	case ast.UsageState:
		return bodyState
	case ast.UsageCalc, ast.UsageConstraint:
		return bodyCalc
	case ast.UsageCase, ast.UsageAnalysisCase, ast.UsageVerificationCase, ast.UsageUseCase:
		return bodyCase
	case ast.UsageRequirement, ast.UsageConcern, ast.UsageViewpoint,
		ast.UsageFramedConcern, ast.UsageObjective, ast.UsageSatisfy:
		return bodyRequirement
	case ast.UsageView:
		return bodyView
	}
	return bodyOther
}

// bodyAdmitsMember reports whether the innermost body offers the member kw
// introduces; a word the file's language does not reserve is a name instead.
func (p *Parser) bodyAdmitsMember(kw string) bool {
	m, ok := ownedMembers[kw]
	if !ok || !p.reservedWord(kw) {
		return true
	}
	return slices.Contains(m.bodies, p.bodyContext())
}

// ownedMember describes a member notation that only certain body kinds offer.
type ownedMember struct {
	role   string // what the member declares, for the diagnostic
	owner  string // the kind of element whose body offers it
	bodies []bodyContext
	code   string // the diagnostic code, named after the owning-type constraint
}

// stateSubactionOwningType is the rule a misplaced entry, do or exit action breaks.
const stateSubactionOwningType = "state-subaction-membership-owning-type"

// requirementOrCase names the bodies that offer the members shared by both.
const requirementOrCase = "requirement or case"

var ownedMembers = map[string]ownedMember{
	"subject":     {"the subject of a requirement or case", requirementOrCase, []bodyContext{bodyRequirement, bodyCase}, "subject-membership-owning-type"},
	"actor":       {"an actor of a requirement or case", requirementOrCase, []bodyContext{bodyRequirement, bodyCase}, "actor-membership-owning-type"},
	"stakeholder": {"a stakeholder of a requirement", "requirement", []bodyContext{bodyRequirement}, "stakeholder-membership-owning-type"},
	"objective":   {"the objective of a case", "case", []bodyContext{bodyCase}, "objective-membership-owning-type"},
	// RequirementConstraintMember (SysML.xtext:2039) is a requirement or case
	// body's production alone, so the `assume`/`require` prefix is body-owned.
	"assume":  {"a constraint assumption", requirementOrCase, []bodyContext{bodyRequirement, bodyCase}, "requirement-constraint-membership-owning-type"},
	"require": {"a required constraint", requirementOrCase, []bodyContext{bodyRequirement, bodyCase}, "requirement-constraint-membership-owning-type"},
	"entry":   {"the entry action of a state", "state", []bodyContext{bodyState}, stateSubactionOwningType},
	"do":      {"the do action of a state", "state", []bodyContext{bodyState}, stateSubactionOwningType},
	"exit":    {"the exit action of a state", "state", []bodyContext{bodyState}, stateSubactionOwningType},
	"render":  {"the rendering of a view", "view", []bodyContext{bodyViewDef, bodyView}, "view-rendering-membership-owning-type"},
	// FramedConcernMember is a RequirementBodyItem only (SysML.xtext): a view
	// frames nothing, which the conformance rules now reflect too.
	"frame": {"the concern a requirement or viewpoint frames", "requirement", []bodyContext{bodyRequirement}, "framed-concern-membership-owning-type"},
	// ElementFilterMember is a PackageBodyElement, a ViewDefinitionBodyItem and
	// a ViewBodyItem (SysML.xtext), so a package, the root or a view admits it.
	"filter": {"an element filter", "package or view", []bodyContext{bodyPackage, bodyViewDef, bodyView}, "element-filter-membership-owning-type"},
	// TransitionUsageMember is a StateBodyItem only (SysML.xtext); a transition between
	// action nodes is an extension the notation pass reports, so those bodies read it too.
	"transition": {"a transition between states", "state", []bodyContext{bodyState, bodyAction, bodyCalc, bodyCase}, "transition-membership-owning-type"},
	// Expose is a ViewBodyItem only (SysML.xtext): a view def body does not offer it.
	"expose": {"what a view usage exposes", "view usage", []bodyContext{bodyView}, "expose-owning-namespace"},
}

// MemberOwner names the body kind that alone offers the member keyword kw
// introduces ("requirement or case" for `subject`), or "" when every body does.
// kw may be the whole notation of a member (`entry action`); its first word decides.
func MemberOwner(kw string) string {
	return ownedMembers[memberKeyword(kw)].owner
}

// memberKeyword is the keyword a member notation opens with: `entry` of `entry action`.
// The `abstract`/`variation`/`variant` modifiers qualify the keyword that follows rather than open a member.
func memberKeyword(notation string) string {
	kw, _, _ := strings.Cut(ast.NotationKeyword(notation), " ")
	return kw
}

// BodyAdmitsMember reports whether the body of owner — a Definition or Usage;
// a package or the document root opens a package body, anything else a plain
// namespace body — offers the member keyword kw introduces; as for MemberOwner,
// kw may be a notation.
func BodyAdmitsMember(owner ast.Node, kw string) bool {
	m, ok := ownedMembers[memberKeyword(kw)]
	if !ok {
		return true
	}
	return slices.Contains(m.bodies, declarationBodyContext(owner))
}

// BodyIsCalculation reports whether owner opens a calculation or case body,
// including constraint bodies, which use CalculationBody.
func BodyIsCalculation(owner ast.Node) bool {
	return declarationBodyContext(owner) == bodyCalc ||
		declarationBodyContext(owner) == bodyCase
}

// BodyAdmitsBehaviorUsage reports whether owner’s body production admits a
// BehaviorUsageElement such as `satisfy`.
func BodyAdmitsBehaviorUsage(owner ast.Node) bool {
	switch d := owner.(type) {
	case *ast.Definition:
		return d.Kind != ast.DefEnumeration
	case *ast.Usage:
		return d.Kind != ast.UsageMetadata
	case *ast.SubstateMember:
		return true
	default:
		return true
	}
}

// BodyIsRequirement reports whether owner opens a requirement body.
func BodyIsRequirement(owner ast.Node) bool {
	return declarationBodyContext(owner) == bodyRequirement
}

func declarationBodyContext(owner ast.Node) bodyContext {
	body := bodyOther
	switch d := owner.(type) {
	case *ast.Definition:
		body = defBodyContext(d.Kind)
	case *ast.Usage:
		body = usageBodyContext(d.Kind)
	case *ast.SubstateMember:
		body = usageBodyContext(ast.UsageState)
	case *ast.Package, *ast.RootNamespace:
		body = bodyPackage
	}
	return body
}

// parseMisplacedStateSubaction reads an entry/do/exit member outside a state body
// into one ErrorNode; nil when the cursor is not on one. A state body reads them itself.
func (p *Parser) parseMisplacedStateSubaction(start int, trivia []ast.Trivia) ast.Node {
	tok := p.peek()
	if tok.Kind != lexer.Keyword || !isStateSubactionKeyword(tok.KeywordID) || p.bodyAdmitsMember(tok.KeywordID) {
		return nil
	}
	kind := stateSubactionKind(tok.KeywordID)
	en := p.misplacedMember(tok)
	p.advance()
	p.parseStateSubaction(start, kind)
	en.NodeSpan = p.spanFrom(start)
	en.SetLeadingTrivia(trivia)
	return en
}

// misplacedMember reports a member written outside the body kind that owns it and
// returns the ErrorNode standing in for it; the caller parses the member and spans the node.
func (p *Parser) misplacedMember(kw lexer.Token) *ast.ErrorNode {
	m := ownedMembers[kw.KeywordID]
	msg := fmt.Sprintf("'%s' declares %s and is only allowed in a %s body; move it into the %s it belongs to",
		kw.KeywordID, m.role, m.owner, m.owner)
	p.errorWithCode(kw.Span, msg, m.code)
	return &ast.ErrorNode{Message: msg}
}

// isBehavioralKeyword checks if next token is a behavioral keyword
func (p *Parser) isBehavioralKeyword() bool {
	if !p.at(lexer.Keyword) {
		// `done;` and the other unreserved node words, in the node shape only.
		_, ok := p.atActionNodeWord()
		return ok
	}
	kw := p.peek().KeywordID
	switch kw {
	case "first", "fork", "join", "merge", "decide", "action", "then",
		"assign", "perform", "while", "loop", "if", "send", "terminate", "for",
		// `else <target>;` is a DefaultTargetSuccession member (SysML.xtext).
		"else":
		return true
	}
	return false
}

// isResultKeyword checks if next token is 'return'
func (p *Parser) isResultKeyword() bool {
	return p.at(lexer.Keyword) && p.peek().KeywordID == "return"
}

// stepNameKeyword is `do`, which names a step (`step do[1] subsets middle;` in
// StatePerformances.kerml) though it continues every other declaration.
const stepNameKeyword = "do"

// metadataStopKeyword is `about`, which ends a metadata declaration (SysML.xtext
// MetadataUsage), so an unnamed `metadata : M about x;` is not named "about".
const metadataStopKeyword = "about"

// parseUsageIdentification parses the identification of a usage of kind: `do`
// names a step and nothing else, `about` names nothing in a metadata usage.
func (p *Parser) parseUsageIdentification(kind ast.UsageKind) ast.Identification {
	if kind == ast.UsageStep && p.atKeyword(stepNameKeyword) {
		tok := p.advance()
		return ast.Identification{
			Name: tok.KeywordID,
		}
	}
	if kind == ast.UsageMetadata {
		return p.parseIdentificationStopping(metadataStopKeyword)
	}
	if p.src.Kind() != source.KindKerML {
		// `part ordered;`: the words are the MultiplicityPart of a nameless declaration.
		return p.parseIdentificationStopping("ordered", "nonunique")
	}
	return p.parseIdentification()
}

// atGuardedSuccession reports whether the succession being read states a guard
// between its ends (`succession [name] first a if g then b`), which is the
// GuardedSuccession production and so a transition, not a connector. The scan
// stops at the member's end, however long its source end is.
func (p *Parser) atGuardedSuccession() bool {
	i := 0
	if p.peek().Kind == lexer.Identifier || p.peek().Kind == lexer.UnrestrictedName {
		i = 1
	}
	if !p.peekIsKeyword(i, "first") {
		return false
	}
	for depth := 0; ; i++ {
		tok := p.peekN(i)
		switch tok.Kind {
		case lexer.EOF, lexer.Semicolon, lexer.LBrace, lexer.RBrace:
			return false
		case lexer.LParen, lexer.LBracket:
			depth++
		case lexer.RParen, lexer.RBracket:
			depth--
		case lexer.Keyword:
			if depth == 0 && tok.KeywordID == "then" {
				return false
			}
			if depth == 0 && tok.KeywordID == "if" {
				return true
			}
		}
	}
}

// parseUsage parses a usage. keyword is the kind keyword as consumed from the
// token stream, kept for the same reason as in parseDefinition.
func (p *Parser) parseUsage(start int, kind ast.UsageKind, keyword string, mods featureMods, isAll bool) *ast.Usage {
	// `ordered : T`: the modifiers closed with the declaration's MultiplicityPart.
	opener, _ := p.lastToken()
	p.checkMetadataUsagePrefix(kind, mods)
	u := &ast.Usage{
		Kind:              kind,
		Keyword:           keyword,
		PrefixKeyword:     mods.prefixKeyword,
		IsNegated:         mods.isNegated,
		IsAbstract:        mods.isAbstract,
		IsVariation:       mods.isVariation,
		IsVariant:         mods.isVariant,
		IsReference:       mods.isReference,
		IsVariable:        mods.isVariable,
		IsAll:             isAll,
		IsEnd:             mods.isEnd,
		IsChain:           mods.isChain,
		IsConstant:        mods.isConstant,
		IsEvent:           mods.isEvent,
		IsIndividual:      mods.isIndividual,
		IndividualKeyword: mods.individual.Span,
		Portion:           mods.portion,
		Visibility:        mods.visibility,
		Direction:         mods.direction,
		IsComposite:       mods.isComposite,
		IsPortion:         mods.isPortion,
		IsDerived:         mods.isDerived,
		IsOrdered:         mods.isOrdered,
		IsNonunique:       mods.isNonunique,
	}

	u.CrossFeature = mods.cross

	// Handle UsageSatisfy special syntax:
	// Full form: satisfy [requirement] <name> by <name> { body }
	// Short form: satisfy/verify <name>;
	if kind == ast.UsageSatisfy {
		// The declaration form is a full UsageDeclaration, so it may state a
		// type as well as a name (`satisfy requirement r : Req1 by v;`), while
		// the reference form names an existing requirement usage and declares
		// nothing.
		if p.acceptKeyword("requirement") {
			u.DeclaresRequirement = true
			// The UsageDeclaration is optional, and `by` introduces the subject
			// rather than naming the satisfaction (`satisfy requirement by v;`).
			if !p.atKeyword("by") {
				u.Ident = p.parseUsageIdentification(kind)
			}
			p.parseFeatureSpecializationPart(u)
		} else if reqName := p.parseChainedName(); reqName != nil {
			// SysML.xtext:2119's OwnedReferenceSubsetting reaches a nested feature
			// through a '.' chain (KerML.xtext:699).
			u.Relationships = append(u.Relationships, &ast.Relationship{
				Kind:   ast.RelReferences,
				Target: reqName,
			})
			// A satisfaction takes a FeatureSpecializationPart, multiplicity included
			// (SysML.xtext:2119); a verification `FeatureSpecialization*` (:2272).
			if keyword == "verify" {
				u.Relationships = append(u.Relationships, p.parseRelationships(declFeature)...)
			} else {
				p.parseFeatureSpecializationPart(u)
			}
		}

		// ValuePart? — a satisfy usage may bind a value like any usage.
		p.parseUsageValue(u)

		// Check for optional "by" clause. Per SatisfyRequirementUsage the `by`
		// operand names the subject of the satisfaction, never the usage itself,
		// so it is always recorded as a subject relationship.
		if p.acceptKeyword("by") {
			p.parseSatisfactionSubject(u)
		}

		// A satisfy usage is a requirement usage (SysML v2 §7.20), so its body
		// carries requirement members.
		if p.accept2(lexer.Semicolon) {
			u.HasBody = false
		} else if p.expectBodyOrEnd("declaration") {
			leave := p.pushBodyContext(usageBodyContext(kind))
			u.Members = p.parseRequirementBody()
			leave()
			u.HasBody = true
		}
		u.NodeSpan = p.spanFrom(start)
		return u
	}

	// A binding connector states an optional declaration and two connector ends,
	// each read by parseConnectorEnd like a succession's or a connector's.
	if kind == ast.UsageBinding {
		p.parseBindingDeclaration(u, keyword)
		leave := p.pushBodyContext(usageBodyContext(kind))
		members, hasBody := p.parseDefUsageBody()
		leave()
		u.Members = members
		u.HasBody = hasBody
		u.NodeSpan = p.spanFrom(start)
		return u
	}

	// Handle succession/connector/flow with multiplicity before name/first keyword
	// Pattern: `succession [mult] name first [mult] x then [mult] y`
	// Pattern: `succession [mult] first [mult] x then [mult] y` (anonymous)
	// Pattern: `connector [mult] name from [mult] x to [mult] y`
	// Check for anonymous succession BEFORE consuming multiplicity
	var earlyMultiplicity *ast.Multiplicity
	var isAnonymous bool
	switch kind {
	case ast.UsageSuccession:
		// A name may only precede `first` (KerML.xtext:891), so `first` or an end
		// followed by `then` — past any leading multiplicity — means there is none.
		isAnonymous = p.peekIsKeyword(p.pastBracketed(0), "first") || p.atConnectorBinaryEnds("then")
	case ast.UsageConnector:
		isAnonymous = p.atConnectorBinaryEnds("to")
	}
	anonymousConnector := kind == ast.UsageConnector && isAnonymous
	// `succession [mult] a then b` declares no connector, so the multiplicity is the
	// first end's (KerML.xtext:891); `succession [mult] first a then b` keeps its own.
	leadingEndMultiplicity := kind == ast.UsageSuccession && p.at(lexer.LBracket) && p.atConnectorBinaryEnds("then")
	if (kind == ast.UsageSuccession || kind == ast.UsageConnector || kind == ast.UsageFlow) && !anonymousConnector && !leadingEndMultiplicity && p.at(lexer.LBracket) {
		earlyMultiplicity = p.parseMultiplicity()
	}

	// A declaration stating a specialization before its name has no name to state
	// (SysML.xtext FeatureDeclaration): `part redefines wheel` is the same unnamed
	// usage as `part :>> wheel`. The name it answers to is its redefinition's, and
	// the symbol layer derives that (KerML 7.3.4.5, symbols.effectiveIdent).
	var seen relClauseState
	preRels := p.parsePreNameRelationships(p.usageDeclShape(keyword), &seen)
	// A bare flow shorthand `flow x to y` and anonymous succession `succession x then y` have no declaration name
	// Anonymous connector starts with 'from' keyword (e.g., `connector : X from y to z`)
	// A connection or interface stating ends where its name would go declares
	// nothing of its own either: `interface b1.p to b2.p`.
	skipIdentification := (kind == ast.UsageFlow && (p.atFlowShorthand() || p.atKeyword("from"))) ||
		(kind == ast.UsageSuccession && isAnonymous) ||
		(kind == ast.UsageAllocation && p.atAllocateShorthand()) ||
		(kind == ast.UsageConnector && p.atKeyword("from")) || anonymousConnector ||
		((kind == ast.UsageConnection || kind == ast.UsageInterface) &&
			(keyword == "connect" || p.atConnectorShorthandEnds()))
	atGlobalName := p.at(lexer.Dollar) && p.peekN(1).Kind == lexer.ColonColon
	if kind == ast.UsageMetadata && !skipIdentification && (atGlobalName || p.atName() && !p.atMetadataIdentification()) {
		// `metadata M about x;` states the typing M and no name of its own
		// (SysML.xtext MetadataUsageDeclaration).
		skipIdentification = true
		if metaType := p.parseQualifiedName(); metaType != nil {
			preRels = append(preRels, &ast.Relationship{Kind: ast.RelTyping, Target: metaType})
		}
	}
	// FeatureDeclaration: `Identification FeatureSpecializationPart? | FeatureSpecializationPart`,
	// so a part begun ahead of the name leaves no name: `:>> values ordered` continues the part.
	if !skipIdentification && len(preRels) == 0 {
		u.Ident = p.parseUsageIdentification(kind)
	}

	// Parse post-identification relationships (e.g., : Type)
	postIdRels := p.parseRelationshipsInto(p.usageDeclShape(keyword), &seen)
	u.Relationships = append(preRels, postIdRels...)

	// For anonymous succession/flow, skip multiplicity parsing - it belongs to connector ends
	// UNLESS earlyMultiplicity was already parsed (e.g., `succession [mult] first ...`)
	// In the shorthand forms a multiplicity here is the first end's.
	// A succession stating a specialization instead of a name still has a
	// declaration of its own, so the multiplicity is the declaration's
	// (KerML.xtext:891, SuccessionDeclaration's FeatureDeclaration alternative).
	p.checkSecondMultiplicityPart(opener)
	declared := u.Ident.Name != "" || u.Ident.ShortName != "" || len(u.Relationships) > 0
	skipMultiplicity := ((kind == ast.UsageSuccession || kind == ast.UsageFlow) && !declared && earlyMultiplicity == nil) ||
		((kind == ast.UsageConnection || kind == ast.UsageInterface) && skipIdentification) ||
		anonymousConnector
	if !skipMultiplicity {
		if earlyMultiplicity != nil {
			u.Multiplicity = earlyMultiplicity
		} else {
			// A KerML classifier's OwnedMultiplicity sits ahead of its
			// specialization part, not after it (KerML.xtext
			// ClassifierDeclaration).
			if p.usageDeclShape(keyword) != declFeature && len(u.Relationships) > 0 && p.at(lexer.LBracket) {
				p.error(p.peek().Span, "multiplicity precedes the specialization list in a classifier declaration")
			}
			u.Multiplicity = p.parseMultiplicity()
		}
	}

	p.parseSpecializationsAfterMultiplicity(u, &seen)
	// A multiplicity trailing the specialization list is misplaced the same way
	// one between the name and the list is (`class X [2] :> A [3]`).
	if p.usageDeclShape(keyword) != declFeature && len(u.Relationships) > 0 && p.at(lexer.LBracket) {
		p.error(p.peek().Span, "multiplicity precedes the specialization list in a classifier declaration")
		u.Multiplicity = p.parseMultiplicity()
		// Whatever clauses follow the stray multiplicity still belong to the
		// declaration (`class X [2] :> A [3] :> B` declares a second list).
		u.Relationships = append(u.Relationships, p.parseRelationshipsInto(p.usageDeclShape(keyword), &seen)...)
	}
	p.checkTypeDeclarationSpecialization(u, keyword)

	p.parseUsageValue(u)
	p.parseTierBEnds(u, kind)
	p.parseUsageBody(u, kind, start)
	u.NodeSpan = p.spanFrom(start)
	return u
}

// parseUsageBody reads the body a usage of kind ends in, or the `;` of a
// bodiless one, in the notation its kind declares members in; start is the
// offset the usage's declaration began at.
func (p *Parser) parseUsageBody(u *ast.Usage, kind ast.UsageKind, start int) {
	p.skipParameterList()
	var members []ast.Node
	var hasBody bool
	defer p.pushBodyContext(usageBodyContext(kind))()
	switch kind {
	case ast.UsageAction:
		// Action usage bodies: mixed (declarations + behavioral statements)
		// Support THREE forms:
		// 1. action name; (no body)
		// 2. action name { in item x; action nested {...}; first ...; } (braced mixed body)
		// 3. action name \n statements (inline behavioral body without braces)
		if p.atTransitionEffectStatement(start) && p.atEffectEnd() {
			// 4. action written as a transition's effect: no body of its own, and
			// the transition owns the ';' (`do action alarm : Alarm;`).
			hasBody = false
		} else if p.accept2(lexer.Semicolon) {
			hasBody = false
		} else if p.at(lexer.LBrace) {
			// Braced body - use mixed parser (handles declarations + behavioral)
			_, ok := p.expect(lexer.LBrace, "expected '{'")
			if ok {
				members = p.parseActionBodyMixed()
				hasBody = true
			}
		} else if p.isBehavioralKeyword() {
			// Inline behavioral body without braces: action name\n assign ...;
			// The body is a single statement plus any 'then'-chained continuations;
			// a following statement that is not chained belongs to the enclosing body.
			// EXCEPT: a 'then' chaining to a declaration is namespace-level
			// succession, not behavioral succession - stop parsing body
			//
			// An unbraced body written as a transition's effect ends where the
			// transition does, so the transition owns its statement's ';'.
			inEffect := p.atTransitionEffectStatement(start)
			savedEffectStmtStart := p.effectStmtStart
			for !p.atEOF() && !p.atNamespaceSuccession() {
				members = append(members, p.memberStart()...)
				if inEffect {
					p.effectStmtStart = p.peek().Span.Offset
				}
				member := p.parseActionMember()
				members = append(p.markAttached(member, members), p.takeRecovered()...)
				members = append(members, member)
				// Only an inline statement continues the body; a succession names
				// members of the enclosing body.
				if !p.atKeyword("then") || !startsInlineSuccessionStatement(p.peekN(1)) {
					break
				}
			}
			p.effectStmtStart = savedEffectStmtStart
			hasBody = true
			u.IsActionNode = true
		} else {
			p.expectBodyOrEnd("action declaration")
		}
	case ast.UsageCalc:
		// Calculation usage bodies: mixed (parameters + return statements)
		if p.accept2(lexer.Semicolon) {
			hasBody = false
		} else if p.expectBodyOrEnd("declaration") {
			members = p.parseCalcBody()
			hasBody = true
		}
	case ast.UsageBool:
		// Bool usage bodies: can be calc-style (with return) OR constraint-style (single expression)
		// Lookahead: if body starts with 'in' or 'return' → calcBody, otherwise → constraint-style expression
		if p.accept2(lexer.Semicolon) {
			hasBody = false
		} else if p.expectBodyOrEnd("declaration") {
			// Peek at first token in body
			firstTok := p.peek()
			if firstTok.Kind == lexer.Keyword && (firstTok.KeywordID == "in" || firstTok.KeywordID == "return") {
				// Structured calc body with parameters/return
				members = p.parseCalcBody()
			} else {
				// Single expression body (constraint-style)
				members = p.parseConstraintBody()
			}
			hasBody = true
		}
	case ast.UsageConstraint, ast.UsagePredicate:
		// Constraint bodies: { assert/assume expr; ... }
		// Bool and predicate usages also use constraint-style bodies with expressions
		// Special case: if body starts with 'in' or 'return' keyword, parse as calc body (structured parameters)
		if p.accept2(lexer.Semicolon) {
			hasBody = false
		} else if p.at(lexer.LBrace) {
			// Check if this is a typed predicate with input/return parameters
			// Peek ahead past the '{' and any 'doc' keywords to see if body has 'in' or 'return'
			hasCalcBody := false
			for i := 1; i < 10; i++ { // Look ahead up to 10 tokens
				tok := p.peekN(i)
				if tok.KeywordID == "doc" {
					continue // Skip doc keywords
				}
				if tok.KeywordID == "in" || tok.KeywordID == "return" {
					hasCalcBody = true
				}
				break // Stop at first non-doc keyword
			}

			p.advance() // {
			if hasCalcBody {
				// Parse as calc body with structured parameters
				members = p.parseConstraintCalcBody()
			} else {
				members = p.parseConstraintBody()
			}
			hasBody = true
		} else {
			p.expectBodyOrEnd("declaration")
		}
	case ast.UsageRequirement, ast.UsageConcern, ast.UsageViewpoint, ast.UsageFramedConcern, ast.UsageObjective:
		// Requirement bodies: { subject/assume/require/actor ... }. A concern
		// usage is a requirement usage and a viewpoint usage a concern usage
		// (SysML v2 §7.19), so they carry the same members; a framed concern is
		// a concern usage and its declaration form ends in a RequirementBody
		// (SysML.xtext FramedConcernUsage). An objective is a requirement usage
		// too (SysML.xtext ObjectiveRequirementUsage).
		if p.accept2(lexer.Semicolon) {
			hasBody = false
		} else if p.expectBodyOrEnd("declaration") {
			members = p.parseRequirementBody()
			hasBody = true
		}
	case ast.UsageExpr, ast.UsageCase, ast.UsageAnalysisCase, ast.UsageVerificationCase, ast.UsageUseCase:
		// Expression bodies end in the expression they compute (KerML.xtext Expression);
		// case bodies may end in a ResultExpressionMember (SysML.xtext CalculationBodyPart).
		if p.accept2(lexer.Semicolon) {
			hasBody = false
		} else if p.expectBodyOrEnd("declaration") {
			members = p.parseCaseBody()
			hasBody = true
		}
	case ast.UsageState:
		// State usage bodies: always use parseStateBody (it handles both state-specific and generic members)
		// `parallel` marks the substates orthogonal, and only a body may follow it
		// (SysML.xtext StateUsageBody).
		if p.atKeyword("parallel") {
			u.IsParallel = true
			p.advance()
			if _, ok := p.expect(lexer.LBrace, "expected '{' after 'parallel'"); ok {
				members = p.parseStateBody()
				hasBody = true
			}
			break
		}
		if p.accept2(lexer.Semicolon) {
			hasBody = false
		} else if p.expectBodyOrEnd("declaration") {
			members = p.parseStateBody()
			hasBody = true
		}
	default:
		members, hasBody = p.parseDefUsageBody()
	}

	// A flow's `of name : Type` clause contributes a member before the body is
	// parsed, so the body members are appended rather than replacing it.
	u.Members = append(u.Members, members...)
	u.HasBody = hasBody
}

// parseSuccessionAsUsage parses a succession stated without the `succession`
// keyword (SysML v2 8.2.2.13.3): `first a then b;`.
func (p *Parser) parseSuccessionAsUsage(start int) ast.Node {
	u := &ast.Usage{Kind: ast.UsageSuccession}
	p.parseConnectorEnds(u, "")
	u.Members, u.HasBody = p.parseGenericBody()
	u.NodeSpan = p.spanFrom(start)
	return u
}

// parseGenericBody parses the body of a member whose kind offers no members of
// its own (SysML.xtext UsageBody), so it does not inherit the body around it.
func (p *Parser) parseGenericBody() (members []ast.Node, hasBody bool) {
	defer p.pushBodyContext(bodyOther)()
	return p.parseDefUsageBody()
}

// parseDefUsageBody parses a definition/usage body: `;` (no body) or
// `{ member* }`. Body members may be nested def/usage declarations or ordinary
// namespace members, each carrying optional visibility.
func (p *Parser) parseDefUsageBody() (members []ast.Node, hasBody bool) {
	if p.accept2(lexer.Semicolon) || !p.expectBodyOrEnd("declaration") {
		return nil, false
	}
	return p.parseDefUsageBodyMembers(), true
}

// parseDefUsageBodyMembers parses the members of a definition/usage body up to
// and including its closing brace, with the opening brace already consumed.
func (p *Parser) parseDefUsageBodyMembers() []ast.Node {
	body := p.newBodyBuilder()
	for !p.at(lexer.RBrace) && !p.atEOF() {
		body.start()
		before := p.peek().Span.Offset
		// A member-attached `then` sequences the members either side of it, so
		// the keyword is taken here and the member it prefixes read next time
		// round (see succession.go).
		if body.atSuccession() {
			body.takeSuccession()
			continue
		}
		// `succession first a then b;` names two members of this body, which is
		// the form used when writing a converted model back. DefinitionBodyItem
		// (SysML.xtext:516-524) has no TargetSuccessionMember, so it takes no body.
		if p.atKeyword("then") {
			body.add(p.parseSuccessionEdge(p.advance(), false))
			continue
		}
		body.add(p.parseBodyMember())
		if p.peek().Span.Offset == before && !p.at(lexer.RBrace) && !p.atEOF() {
			p.advance()
		}
	}
	body.close()
	p.expect(lexer.RBrace, msgExpectedBodyClose)
	return body.finish()
}

// parseCaseBody parses a case body's members, which may end in a result
// expression member (SysML.xtext CalculationBodyPart): `vehicle.mass`.
func (p *Parser) parseCaseBody() []ast.Node {
	body := p.newBodyBuilder()
	for !p.at(lexer.RBrace) && !p.atEOF() {
		body.start()
		before := p.peek().Span.Offset
		if body.atSuccession() {
			body.takeSuccession()
			continue
		}
		if p.atKeyword("then") {
			body.add(p.parseSuccessionEdge(p.advance(), true))
			continue
		}
		// A case body carries an action body's items — control nodes and behavioural
		// statements among them (SysML.xtext:2191 CaseBodyItem → … → ActionBodyItem).
		if p.atActionNodeMember() || p.atCalcStatement() {
			body.add(p.parseActionMember())
			continue
		}
		if p.atResultExpression() {
			body.add(p.ParseExpression())
			p.resultEnd()
			continue
		}
		body.add(p.parseBodyMember())
		if p.peek().Span.Offset == before && !p.at(lexer.RBrace) && !p.atEOF() {
			p.advance()
		}
	}
	body.close()
	p.expect(lexer.RBrace, msgExpectedBodyClose)
	return body.finish()
}

// atResultExpression reports whether the current token begins a bare result
// expression rather than a member declaration. Keyword-led members belong to
// the member parser, and a name whose next token continues a declaration is a
// declaration.
func (p *Parser) atResultExpression() bool {
	t := p.peek()
	if p.atPrefixOperator() {
		return true
	}
	if (t.Kind == lexer.Keyword && !exprStartKeywords[t.KeywordID]) || t.Kind == lexer.LBrace {
		return false
	}
	if !p.atExprStart() || p.atVarDeclaration() {
		return false
	}
	if !p.atName() {
		return true
	}
	next := p.peekN(1)
	if next.Kind == lexer.Keyword && wordBinaryOpKeywords[next.KeywordID] {
		return true
	}
	isDecl := next.Kind == lexer.Colon || next.Kind == lexer.Semicolon ||
		next.Kind == lexer.Keyword || next.Kind == lexer.LBracket ||
		next.Kind == lexer.LBrace ||
		beginsDeclarationTail(next, p.peekN(2))
	return !isDecl
}

// wordBinaryOpKeywords are the keyword binary operators (binaryOpFor); a name
// followed by one continues an expression, not a declaration.
var wordBinaryOpKeywords = map[string]bool{
	"implies": true,
	"or":      true,
	"xor":     true,
	"and":     true,
	"hastype": true,
	"istype":  true,
	"as":      true,
	"meta":    true,
}

// parseEnumBody parses an enumeration body, whose enumerated values may be
// anonymous (SysML.xtext EnumeratedValue): `= 60.0;`.
func (p *Parser) parseEnumBody(def *ast.Definition) []ast.Node {
	body := p.newBodyBuilder()
	for !p.at(lexer.RBrace) && !p.atEOF() {
		body.start()
		before := p.peek().Span.Offset
		// `= 60.0;`, `uncl : Level = 0;`, `<u> uncl;`, `: Level;` and `#M a;` are
		// enumerated values (SysML.xtext EnumeratedValue), not keyword-less attributes.
		if p.atEnumeratedValueDeclaration() {
			start := p.peek().Span.Offset
			trivia := p.takeTrivia()
			vis := p.parseVisibility()
			prefixes := p.parsePrefixMetadata()
			keyword := ""
			if p.acceptKeyword("enum") {
				keyword = "enum"
			}
			var u *ast.Usage
			if p.at(lexer.Eq) || p.at(lexer.ColonEq) {
				u = &ast.Usage{Kind: ast.UsageEnumeration, Keyword: keyword, Visibility: vis}
				p.parseUsageValue(u)
				p.expectSemicolon("enumerated value")
				u.NodeSpan = p.spanFrom(start)
			} else {
				u = p.parseUsage(start, ast.UsageEnumeration, keyword, featureMods{visibility: vis}, false)
			}
			u.Prefixes = prefixes
			m := &ast.Membership{Visibility: vis, Member: u}
			m.NodeSpan = p.spanFrom(start)
			m.SetLeadingTrivia(trivia)
			body.add(m)
			continue
		}
		outer := p.inEnumBody
		p.inEnumBody = true
		member := p.parseBodyMember()
		p.inEnumBody = outer
		if member != nil {
			p.checkEnumerationMember(def, member)
		}
		body.add(member)
		if p.peek().Span.Offset == before && !p.at(lexer.RBrace) && !p.atEOF() {
			p.advance()
		}
	}
	body.close()
	p.expect(lexer.RBrace, msgExpectedBodyClose)
	return body.finish()
}

// checkEnumerationMember warns on a member EnumerationBody (SysML.xtext) does not
// admit; the member still reads, so the analysis escalates it without gating tiers.
func (p *Parser) checkEnumerationMember(def *ast.Definition, member ast.Node) {
	node := memberNode(member)
	switch node.(type) {
	case *ast.Usage, // a non-enumerated usage is the variation-membership constraint's finding
		*ast.Comment, *ast.Documentation, *ast.TextualRepresentation, *ast.PrefixMetadata, *ast.ErrorNode:
		return
	}
	owner, label := enumerationName(def), enumerationMemberLabel(node)
	p.warn(member.Span(), fmt.Sprintf("enumeration definition %s cannot own %s: an enumeration body holds only enumerated values and annotations (comments, documentation, textual representations, metadata); move %s out of %s",
		owner, label, label, owner), codeEnumerationBodyMember)
}

// enumerationName names def for a diagnostic.
func enumerationName(def *ast.Definition) string {
	if def.Ident.Name != "" {
		return "`" + def.Ident.Name + "`"
	}
	if def.Ident.ShortName != "" {
		return "`" + def.Ident.ShortName + "`"
	}
	return "this enumeration"
}

// enumerationMemberLabel describes an illegal enumeration member for a diagnostic.
func enumerationMemberLabel(node ast.Node) string {
	switch n := node.(type) {
	case *ast.Definition:
		kw := n.Keyword
		if kw == "" {
			kw = n.Kind.String()
		}
		if n.HasDefKeyword {
			kw += " def"
		}
		return labelNamed(kw, n.Ident)
	case *ast.Package:
		return labelNamed("package", n.Ident)
	case *ast.Namespace:
		return labelNamed("namespace", n.Ident)
	case *ast.Alias:
		return labelNamed("alias", n.Ident)
	case *ast.Import:
		if n.IsExpose {
			return "this expose"
		}
		return "this import"
	case *ast.Dependency:
		return "this dependency"
	case *ast.FilterMember:
		return "this filter"
	}
	return "this member"
}

// labelNamed is "<kind> `<name>`", or "this <kind>" when unnamed.
func labelNamed(kind string, id ast.Identification) string {
	if id.Name != "" {
		return kind + " `" + id.Name + "`"
	}
	if id.ShortName != "" {
		return kind + " `" + id.ShortName + "`"
	}
	return "this " + kind
}

func (p *Parser) parseTypeFeatureMember(start int, vis ast.Visibility, trivia []ast.Trivia) ast.Node {
	p.advance() // consume 'member'
	inner := p.parseDeclaration(start)
	if inner == nil {
		en := p.errorNodeSkip(start, "expected a body member after 'member'")
		en.SetLeadingTrivia(trivia)
		return en
	}
	m := &ast.Membership{
		Visibility:    vis,
		IsTypeFeature: true,
		Member:        inner,
	}
	m.NodeBase.NodeSpan = p.spanFrom(start)
	m.SetLeadingTrivia(trivia)
	return m
}

// parseBodyMember parses one body member: an optional visibility prefix
// followed by a declaration (which may be a nested def/usage). Import/Alias
// carry their own visibility and are returned directly; other declarations are
// wrapped in a Membership. Mirrors parseMember.
func (p *Parser) parseBodyMember() ast.Node {
	if !p.descend() {
		return p.nestingErrorNode()
	}
	defer p.ascend()
	start := p.peek().Span.Offset
	trivia := p.takeTrivia()
	visTok := p.peek()
	vis := p.parseVisibility()
	// The enumeration context names this member only; bodies nested in it hold
	// ordinary members, so it is consumed here rather than left set while they parse.
	enumValue := p.inEnumBody
	p.inEnumBody = false

	// A member-attached `then` is taken by the body loop, which owns the member
	// list the succession it desugars to is synthesised into (see
	// succession.go). One reaching here belongs to a body that keeps no such
	// list, so there is nowhere to put the succession: report it rather than
	// parse the member with the keyword dropped, which would silently sequence
	// nothing.
	if p.atKeyword("then") {
		tok := p.advance()
		p.error(tok.Span, "`then` cannot prefix a member here: a succession sequences two members of a definition, usage, action, state, calculation or requirement body")
		p.inEnumBody = enumValue
		return p.parseBodyMember()
	}

	if en := p.parseMisplacedStateSubaction(start, trivia); en != nil {
		return en
	}

	// Check for `#MetadataType` prefix (user-defined keyword)
	// Parse prefixes and then parse def/usage declaration
	if p.at(lexer.Hash) {
		if p.leadingPrefixIsActionNode(false) {
			return p.parseActionMember()
		}
		if p.leadingPrefixIsMisplacedActionNode() {
			p.error(p.peek().Span, msgExpectedBodyMember)
			p.skipStatement()
			en := &ast.ErrorNode{Message: msgExpectedBodyMember}
			en.NodeSpan = p.spanFrom(start)
			en.SetLeadingTrivia(trivia)
			return en
		}
		if p.leadingPrefixIsPackage() {
			m := &ast.Membership{Visibility: vis, Member: p.parsePackage(start)}
			m.NodeSpan = p.spanFrom(start)
			m.SetLeadingTrivia(trivia)
			return m
		}
		if p.atAcceptNodeAt(p.prefixLookahead()) {
			if !p.bodyContext().admitsAcceptNode() {
				en := p.errorNodeSkip(start, msgExpectedBodyMember)
				en.SetLeadingTrivia(trivia)
				return en
			}
			return p.parseAcceptNode(start, vis, trivia, p.parsePrefixMetadata())
		}
		// Delegate to parseDefUsage which handles prefixes; a prefixed
		// dependency keeps its prefixes the way a namespace member does.
		var inner ast.Node
		if p.leadingPrefixIsDependency() {
			inner = p.parseDependency(start)
		} else {
			inner = p.parseDefUsage(start)
		}
		if inner == nil {
			if p.at(lexer.RBrace) || p.atEOF() || p.atKeyword("import") {
				// The user keywords were read and nothing they could extend follows.
				en := p.errorNodeSkip(start, msgExpectedBodyMember)
				en.SetLeadingTrivia(trivia)
				return en
			}
			// The member after the keywords is read next.
			return nil
		}
		// Wrap in membership if not already wrapped
		if m, ok := inner.(*ast.Membership); ok {
			m.SetLeadingTrivia(trivia)
			return m
		}
		m := &ast.Membership{Visibility: vis, Member: inner}
		m.NodeSpan = p.spanFrom(start)
		m.SetLeadingTrivia(trivia)
		return m
	}

	// A metadata usage: `@Type;` or `@Type { prop = value; }`.
	if p.at(lexer.At) {
		pm := p.parseMetadataUsage(start)
		if pm == nil {
			return nil
		}
		pm.SetLeadingTrivia(trivia)
		m := &ast.Membership{Visibility: vis, Member: pm}
		m.NodeSpan = p.spanFrom(start)
		m.SetLeadingTrivia(trivia)
		return m
	}

	// A direction prefixes the feature it applies to, so a member that is only a
	// direction is that feature missing (SysML.xtext FeatureDirection).
	if dir := p.peek(); p.atDirectionKeyword() && p.peekN(1).Kind == lexer.Semicolon {
		p.advance() // consume the direction
		p.error(p.peek().Span, "expected a feature after '"+dir.KeywordID+"': write `"+dir.KeywordID+" <name> : <Type>`")
		p.advance() // consume ';'
		return nil
	}

	if p.atKeyword("import") {
		imp := p.parseImport(start, vis)
		imp.SetLeadingTrivia(trivia)
		return imp
	}
	if p.atKeyword("alias") {
		al := p.parseAlias(start, vis)
		al.SetLeadingTrivia(trivia)
		return al
	}
	if p.atTextualRepresentationStart() {
		inner := p.parseTextualRepresentation(start)
		m := &ast.Membership{Visibility: vis, Member: inner}
		m.NodeBase.NodeSpan = p.spanFrom(start)
		m.SetLeadingTrivia(trivia)
		return m
	}
	if p.atKeyword("member") {
		return p.parseTypeFeatureMember(start, vis, trivia)
	}

	// Check for timeslice usage keyword
	// Creates occurrence usage (temporal slice)
	if p.atKeyword("timeslice") {
		inner := p.parseDefUsage(start)
		if inner != nil {
			m := &ast.Membership{
				Visibility: vis,
				Member:     inner,
			}
			m.NodeSpan = p.spanFrom(start)
			m.SetLeadingTrivia(trivia)
			return m
		}
	}

	// Check for snapshot usage keyword
	// Creates occurrence usage (temporal instant)
	if p.atKeyword("snapshot") {
		inner := p.parseDefUsage(start)
		if inner != nil {
			m := &ast.Membership{
				Visibility: vis,
				Member:     inner,
			}
			m.NodeSpan = p.spanFrom(start)
			m.SetLeadingTrivia(trivia)
			return m
		}
	}

	// Check for behavioral statements in structural contexts (occurrence/part with temporal ordering)
	// These include: first/then succession edges for snapshot ordering
	if p.atKeyword("first") {
		// A structural body has no token flow, so `first a then b;` is a
		// SuccessionAsUsage over its members (SysML v2 8.2.2.13.3), never an
		// InitialNodeMember — which would declare a member shadowing end `a`.
		// The one-ended `first a;` stays an initial node (extension notation).
		if p.atChainedFirstSuccession() ||
			(!p.bodyContext().carriesActions() && p.atTwoEndedFirst()) {
			return p.parseSuccessionAsUsage(start)
		}
		firstTok := p.advance()
		return p.parseInitialNode(firstTok)
	}

	// Return parameters are admitted by calculation, constraint and case bodies, not requirement bodies.
	// parseResultMember reports a requirement-body return before parsing it for recovery.
	if p.isResultKeyword() {
		result := p.parseResultMember()
		if _, declared := result.(*ast.Usage); !declared || vis == ast.VisibilityDefault {
			return result
		}
		m := &ast.Membership{Visibility: vis, Member: result}
		m.NodeSpan = p.spanFrom(start)
		m.SetLeadingTrivia(trivia)
		return m
	}

	// A KerML relationship written keyword-first: `subset X subsets Y;`,
	// `disjoint X from Y;`.
	if p.atRelationshipMember() {
		return p.parseRelationshipMember(start, vis, trivia)
	}

	// Check for expose statement: expose <path>[::*|::**][filter];
	// Per SysML v2 8.3.26.2, an Expose is an Import: MembershipExpose
	// specializes MembershipImport and NamespaceExpose specializes
	// NamespaceImport, so the wildcard tail selects the import kind exactly as
	// it does for `import`. An Expose always imports all elements regardless of
	// visibility (isImportAll = true) and always has protected visibility.
	if p.atKeyword("expose") {
		// Only a view usage body offers Expose (SysML.xtext ViewBodyItem); the
		// member is still read so recovery resumes after its `;`.
		var misplaced *ast.ErrorNode
		if !p.bodyAdmitsMember("expose") {
			misplaced = p.misplacedMember(p.peek())
		}
		p.advance() // consume 'expose'
		// Expose (SysML.xtext) has no visibility prefix; the form still reads
		// unambiguously, so it is a warning the analysis escalates.
		if vis != ast.VisibilityDefault {
			p.warn(visTok.Span, msgExposeVisibility, codeExposeVisibility)
		}

		path := p.parseQualifiedName()
		if path == nil {
			p.error(p.peek().Span, "expected namespace path after 'expose'")
			return &ast.ErrorNode{Message: "expected namespace path"}
		}

		imp := &ast.Import{
			Visibility: ast.VisibilityProtected,
			IsAll:      true,
			Kind:       ast.ImportMembership,
			Imported:   path,
			IsExpose:   true,
		}
		p.parseImportTail(imp)
		imp.NodeBase.NodeSpan = p.spanFrom(start)
		imp.SetLeadingTrivia(trivia)

		// Expose ends in a RelationshipBody (SysML.xtext), as an import does.
		if p.at(lexer.LBrace) {
			imp.Body, imp.HasBody = p.parseNamespaceBody(bodyOther)
			imp.NodeSpan = p.spanFrom(start)
		} else {
			p.expectSemicolon("expose statement")
		}

		if misplaced != nil {
			misplaced.NodeSpan = imp.NodeSpan
			misplaced.SetLeadingTrivia(trivia)
			return misplaced
		}
		return imp
	}

	// An accept node (SysML.xtext `AcceptNode`):
	//
	//	action <name>? accept <payload> ('via' <port>)? (';' | '{' … '}')
	//
	// The payload says what the action waits for — a type (`accept scene :
	// Scene`), an event feature (`accept :> shutDown`) or a trigger expression
	// (`accept when x > 1`) — and is parsed by the one payload parser triggers
	// also use, so every spelling reaches lowering the same way.
	if p.atAcceptNode() {
		// AcceptNode is an ActionBodyItem (SysML.xtext): outside an
		// action-admitting body it stands where no member may, like the
		// behavioral keywords. A state body keeps reading it as today.
		if !p.bodyContext().admitsAcceptNode() {
			en := p.errorNodeSkip(start, msgExpectedBodyMember)
			en.SetLeadingTrivia(trivia)
			return en
		}
		return p.parseAcceptNode(start, vis, trivia, nil)
	}

	// A transition usage stating its ends (SysML.xtext `TransitionUsage`):
	//
	//	transition <name>? first <source> … then <target>;
	//	transition <name>? <source> to <target> …;
	//
	// One parser reads every transition, wherever it is written, so a named
	// transition carries the same trigger, guard and effect a nameless one does
	// and lowering sees one representation. A `transition` declaring no ends
	// (`transition t : Signalling;`) is an ordinary usage and parsed below.
	if p.atKeyword("transition") && p.atTransitionEnds() {
		// Only a state body offers TransitionUsageMember (SysML.xtext StateBodyItem).
		var misplaced *ast.ErrorNode
		if !p.bodyAdmitsMember("transition") {
			misplaced = p.misplacedMember(p.peek())
		}
		p.advance() // consume 'transition'
		node := p.parseTransitionMember(start)
		if misplaced != nil {
			misplaced.NodeSpan = node.Span()
			misplaced.SetLeadingTrivia(trivia)
			return misplaced
		}
		if tr, ok := node.(interface{ SetLeadingTrivia([]ast.Trivia) }); ok {
			tr.SetLeadingTrivia(trivia)
		}
		m := &ast.Membership{Visibility: vis, Member: node}
		m.NodeSpan = node.Span()
		m.SetLeadingTrivia(trivia)
		return m
	}

	// Check for anonymous feature pattern: [modifiers] [name] : Type OR [modifiers] :>> relationships
	// Examples: private thisClock : Clock :>> self; or ref stateSpace: StateSpace; or ref :>> x
	// This handles features with visibility but no usage kind keyword
	nextKind := p.peekN(1).Kind

	// Check for (visibility OR modifier) + (name + colon OR relationship) pattern
	hasVisibility := vis != ast.VisibilityDefault
	hasModifier := p.atKeyword("ref") || p.atKeyword("readonly") || p.atKeyword("derived") || p.atKeyword("composite") || p.atKeyword("portion") || p.atKeyword("end")

	if hasVisibility || hasModifier {
		mods := p.parseFeatureModifiers()
		// Merge visibility into mods if it was parsed earlier
		if hasVisibility {
			mods.visibility = vis
		}

		// An `end` with no declaration at all is an interface body's default
		// end (SysML v2 8.2.2.14 DefaultInterfaceEnd, `isEnd ?= 'end' Usage`
		// over an optional UsageDeclaration).
		if mods.isEnd && (p.at(lexer.Semicolon) || p.at(lexer.LBrace)) {
			return p.parseAnonymousEnd(start, trivia, vis, mods)
		}

		// Special case: end shortname [mult] feature name pattern
		// Example: end self2 [1] feature sameThing: Anything
		// Also: end [1] feature transferSource (no short name)
		// Also: end ref source; (no definition keyword, just anonymous feature)
		// This declares a feature with 'end' modifier, optional short name, and multiplicity
		// Prefix metadata may stand where the kind keyword would, after the
		// modifiers (SysML.xtext ExtendedUsage): `end #original r1 : Req1;`.
		if p.at(lexer.Hash) {
			if inner := p.parseDefUsage(start); inner != nil {
				applyFeatureMods(inner, mods)
				m := &ast.Membership{Visibility: vis, Member: inner}
				m.NodeSpan = p.spanFrom(start)
				m.SetLeadingTrivia(trivia)
				return m
			}
		}

		// The cross feature was read with the modifiers, so only the end's own
		// declaration remains; `end ref name;` is the anonymous form handled below.
		if mods.isEnd && p.isKindKeyword(p.peek()) {
			decl := p.parseDeclaration(start)
			if u, ok := decl.(*ast.Usage); ok {
				applyFeatureMods(u, mods)
				u.IsEnd = true
				u.Visibility = mods.visibility
			}
			mem := &ast.Membership{Visibility: vis, Member: decl}
			mem.NodeSpan = p.spanFrom(start)
			mem.SetLeadingTrivia(trivia)
			return mem
		}

		// A feature modifier can precede the kind keyword: `ref part a : V`,
		// `composite item i`, `derived attribute c`. The declaration is parsed
		// as usual and the modifiers already consumed are applied to it.
		if p.isKindKeyword(p.peek()) || p.atUseCase() || p.atKindPrefix() {
			// A keyword that only qualifies the kind after it is consumed first:
			// `derived var feature x` declares a feature, not a `var`.
			for p.atKindPrefix() && !p.isKindKeyword(p.peek()) {
				// A prefix saying what the declaration is for is part of it, whether
				// or not a modifier was written before it (`derived var feature x`).
				if w := p.kindPrefixWord(); kindPrefixKeywords[w] {
					mods.prefixKeyword = w
				}
				if p.kindPrefixWord() == varPrefixWord {
					mods.isVariable = true
				}
				p.advance()
			}
			decl := p.parseDeclaration(start)
			if decl == nil {
				en := p.errorNodeSkip(start, "expected a declaration after a feature modifier")
				en.SetLeadingTrivia(trivia)
				return en
			}
			applyFeatureMods(decl, mods)
			mem := &ast.Membership{Visibility: mods.visibility, Member: decl}
			mem.NodeSpan = p.spanFrom(start)
			mem.SetLeadingTrivia(trivia)
			return mem
		}

		// Check for name + colon (typed) OR direct relationship (anonymous) OR name + relationship OR name + semicolon OR name + multiplicity
		hasNameAndType := p.atName() && p.peekN(1).Kind == lexer.Colon
		hasRelationship := p.at(lexer.ColonGt) || p.at(lexer.ColonGtGt) || p.at(lexer.ColonColonGt) || p.atRelationshipKeyword()
		// Either spelling of a specialization, or a value, continues the
		// declaration: `ref x :> y`, `ref x subsets y`, `ref x = 5`, `ref x default = 5`.
		hasNameAndRelationship := p.atName() && beginsDeclarationTail(p.peekN(1), p.peekN(2))
		hasNameOnly := p.atName() && (p.peekN(1).Kind == lexer.Semicolon || p.peekN(1).Kind == lexer.RBrace)
		hasNameAndBody := p.atName() && p.peekN(1).Kind == lexer.LBrace
		hasNameAndMult := p.atName() && p.peekN(1).Kind == lexer.LBracket // name with multiplicity (e.g., ref payload [0..*])
		// `end [1] : A;` — an unnamed feature declaring only its type.
		hasTypeOnly := p.at(lexer.Colon)
		// A nameless declaration (`ref [1] = x;`, `ref;`): the multiplicity form stands
		// alone; the others need a feature-level modifier, and `end` admits none.
		nameless := p.at(lexer.LBracket)
		if p.at(lexer.LBrace) || p.at(lexer.Semicolon) || p.valueOperatorAt(0) {
			// `private ordered;`: the declaration is its MultiplicityPart alone.
			nameless = nameless || mods.isReference || mods.isReadonly || mods.isPortion ||
				(mods.isComposite && !p.at(lexer.LBrace)) || mods.isOrdered || mods.isNonunique
		}
		hasNamelessDecl := nameless && !mods.isEnd

		if hasNameAndType || hasTypeOnly || hasRelationship || hasNameAndRelationship || hasNameOnly || hasNameAndBody || hasNameAndMult || hasNamelessDecl {
			var id ast.Identification

			// `private ordered : T`: the modifiers closed with the declaration's MultiplicityPart.
			opener, _ := p.lastToken()

			// Parse optional name
			if hasNameAndType || hasNameAndRelationship || hasNameOnly || hasNameAndBody || hasNameAndMult {
				if seg, ok := p.parseNameSegmentRelaxed(); ok {
					id.Name = seg.Text
					id.NameSpan = seg.Span
				}
				if hasNameAndType {
					p.advance() // consume ':'
				}
			}

			// Parse as anonymous usage: the kind an occurrence modifier implies
			// (`ref individual v : V`), else an attribute.
			kind, keyword := modifierImpliedKind(mods)
			if keyword == "" {
				kind = p.anonymousUsageKind(mods)
			}
			u := &ast.Usage{
				Kind:              kind,
				Keyword:           keyword,
				Ident:             id,
				Visibility:        mods.visibility,
				IsAbstract:        mods.isAbstract,
				IsVariation:       mods.isVariation,
				IsVariant:         mods.isVariant,
				IsReference:       mods.isReference,
				IsIndividual:      mods.isIndividual,
				IndividualKeyword: mods.individual.Span,
				IsEvent:           mods.isEvent,
				Portion:           mods.portion,
				IsVariable:        mods.isVariable,
				IsConstant:        mods.isConstant,
				IsDerived:         mods.isDerived,
				IsComposite:       mods.isComposite,
				IsPortion:         mods.isPortion,
				IsEnd:             mods.isEnd,
				IsChain:           mods.isChain,
				Direction:         mods.direction,
				IsOrdered:         mods.isOrdered,
				IsNonunique:       mods.isNonunique,
			}

			if hasTypeOnly {
				p.advance() // consume ':'
			}

			// If we consumed a colon, parse typing relationship(s)
			// Support comma-separated types: : Type1, Type2, Type3
			if hasNameAndType || hasTypeOnly {
				u.Relationships = append(u.Relationships, p.parseTypingRelationships()...)
			}

			u.CrossFeature = mods.cross
			p.parseFeatureSpecializationPartAfter(u, opener)

			// Parse optional value (= expr or default expr)
			p.parseUsageValue(u)

			// Parse body or semicolon
			members, hasBody := p.parseGenericBody()
			u.Members = members
			u.HasBody = hasBody

			u.NodeSpan = p.spanFrom(start)
			mem := &ast.Membership{Visibility: vis, Member: u}
			mem.NodeSpan = p.spanFrom(start)
			mem.SetLeadingTrivia(trivia)
			return mem
		}
		// If not anonymous feature pattern, fallback to parseDeclaration below
	}

	// Check for anonymous feature pattern without modifiers: name : Type
	if p.atName() && nextKind == lexer.Colon {
		var id ast.Identification
		if seg, ok := p.parseNameSegmentRelaxed(); ok {
			id.Name = seg.Text
			id.NameSpan = seg.Span
		}

		// Parse as anonymous usage (attribute by default)
		u := &ast.Usage{
			Kind:  ast.UsageAttribute,
			Ident: id,
		}

		// Parse typing/relationships
		p.advance() // consume ':'
		u.Relationships = append(u.Relationships, p.parseTypingRelationships()...)
		p.parseFeatureSpecializationPart(u)

		// Parse optional value (= expr or default expr)
		p.parseUsageValue(u)

		// Parse body or semicolon
		members, hasBody := p.parseGenericBody()
		u.Members = members
		u.HasBody = hasBody

		u.NodeSpan = p.spanFrom(start)
		mem := &ast.Membership{Visibility: vis, Member: u}
		mem.NodeSpan = p.spanFrom(start)
		mem.SetLeadingTrivia(trivia)
		return mem
	}

	// Check for the bare-name pattern: identifier = expr; OR identifier; OR identifier { body }
	// In an enumeration body it is an enumerated value (low = 0.25; pass; open { doc });
	// in any other body a default reference usage (SysML.xtext DefaultReferenceUsage).
	// But exclude usage-only keywords (inv, subject, etc.) - they're declarations, not enum literal names
	// Also exclude constraint (has both def/usage forms but shouldn't be enum literal name)
	isUsageOnlyKwForEnum := p.at(lexer.Keyword) && (p.peek().KeywordID == "subject" || p.peek().KeywordID == "objective" ||
		p.peek().KeywordID == "succession" || p.peek().KeywordID == "inv" || p.peek().KeywordID == "connector" ||
		// `connect` introduces a connection usage's ends, so `connect;` is that
		// usage missing them rather than a literal named `connect`.
		p.peek().KeywordID == "connect" ||
		p.peek().KeywordID == "satisfy" || p.peek().KeywordID == "verify" || p.peek().KeywordID == "step" || p.peek().KeywordID == "expr" || p.peek().KeywordID == "constraint" ||
		p.peek().KeywordID == "interaction" || p.peek().KeywordID == "bool" || p.peek().KeywordID == "assoc" || p.peek().KeywordID == "struct" ||
		p.peek().KeywordID == "class" || p.peek().KeywordID == "predicate" ||
		// A view or viewpoint member keyword names no literal either: `render;`
		// and `frame;` are members missing the reference they are written with
		// (ViewRenderingUsage, FramedConcernUsage), diagnosed as such.
		p.peek().KeywordID == "render" || p.peek().KeywordID == "frame" ||
		// `include` states the use case it includes, so `include;` is that
		// member missing its reference (SysML.xtext IncludeUseCaseUsage).
		p.peek().KeywordID == "include" ||
		p.peek().KeywordID == "stakeholder" || p.peek().KeywordID == "actor")
	// A relationship keyword is not a literal's name either: `redefines;` and
	// `redefines = 5;` are specializations missing their target, diagnosed as
	// such, exactly as `:>>;` and `:>> = 5;` are.
	// A kind keyword before a body or `;` declares an anonymous usage of that
	// kind (`action { … }`, `exit action;`), not a literal named by it: a name
	// spelling a reserved keyword must be an unrestricted name (KerML §7.2.4).
	anonKindDecl := (nextKind == lexer.LBrace || nextKind == lexer.Semicolon) && p.isKindKeyword(p.peek())
	// `ordered;` is a declaration that is its MultiplicityPart alone, not a literal named `ordered`.
	if !isUsageOnlyKwForEnum && !anonKindDecl && !isPostModifierKeyword(p.peek()) && !p.atFeatureSpecialization() && p.atNameOrKeyword() && (nextKind == lexer.Eq || nextKind == lexer.Semicolon || nextKind == lexer.LBrace) {
		seg, _ := p.parseNameSegmentRelaxed()
		id := ast.Identification{Name: seg.Text, NameSpan: seg.Span}

		var value ast.Node
		var valueOperatorSpan source.Span
		if op, ok := p.accept(lexer.Eq); ok {
			valueOperatorSpan = op.Span
			value = p.ParseExpression()
		}

		kind := ast.UsageAttribute
		if enumValue {
			kind = ast.UsageEnumeration
		}
		members, hasBody := p.parseGenericBody()

		u := &ast.Usage{
			Kind:              kind,
			Ident:             id,
			Value:             value,
			ValueOperatorSpan: valueOperatorSpan,
			Members:           members,
			HasBody:           hasBody,
		}
		u.NodeSpan = p.spanFrom(start)

		mem := &ast.Membership{Visibility: vis, Member: u}
		mem.NodeSpan = p.spanFrom(start)
		mem.SetLeadingTrivia(trivia)
		return mem
	}

	// A keyword before a kind keyword qualifies the declaration rather than
	// naming it (`var feature x`, `assert constraint { ... }`), so it is consumed
	// and the declaration keeps the name it declares for itself. A keyword that
	// is not such a prefix is the declaration's own kind, and the keyword after
	// it is its name (`action flow { ... }` is an action named `flow`); that is
	// parsed below, which reads the name instead of dropping it.
	if p.atKindPrefix() {
		prefix := p.kindPrefixWord()
		// `assume`/`require` prefix a kind keyword the same bodies own that
		// offer the member itself (SysML.xtext:2039).
		var misplaced *ast.ErrorNode
		if !p.bodyAdmitsMember(prefix) {
			misplaced = p.misplacedMember(p.peek())
		}
		p.advance() // consume the prefix keyword
		inner := p.parseDeclaration(start)
		if inner == nil {
			en := p.errorNodeSkip(start, msgExpectedBodyMember)
			en.SetLeadingTrivia(trivia)
			return en
		}
		// A prefix that says what the declaration is for is part of it
		// (`assert constraint c` is an AssertConstraintUsage).
		if u, ok := inner.(*ast.Usage); ok && kindPrefixKeywords[prefix] && u.PrefixKeyword == "" {
			u.PrefixKeyword = prefix
		}
		if u, ok := inner.(*ast.Usage); ok && prefix == varPrefixWord {
			u.IsVariable = true
		}
		if misplaced != nil {
			misplaced.NodeSpan = p.spanFrom(start)
			misplaced.SetLeadingTrivia(trivia)
			return misplaced
		}
		mem := &ast.Membership{Visibility: vis, Member: inner}
		mem.NodeSpan = p.spanFrom(start)
		mem.SetLeadingTrivia(trivia)
		return mem
	}

	inner := p.parseDeclaration(start)
	if inner == nil {
		en := p.errorNodeSkip(start, p.noBodyMemberMessage())
		en.SetLeadingTrivia(trivia)
		return en
	}
	mem := &ast.Membership{Visibility: vis, Member: inner}
	mem.NodeSpan = p.spanFrom(start)
	mem.SetLeadingTrivia(trivia)
	return mem
}

// noBodyMemberMessage reports why the current token starts no body member,
// naming the missing declaration when a relationship keyword that is not a
// feature specialization stands in place of one (SysML.xtext
// SubclassificationPart, TypeRelationshipPart, FeatureRelationshipPart).
func (p *Parser) noBodyMemberMessage() string {
	const base = msgExpectedBodyMember
	t := p.peek()
	if t.Kind != lexer.Keyword {
		return base
	}
	switch t.KeywordID {
	case "specializes":
		return base + ": 'specializes' relates two types; a member refines an inherited feature by subsetting it, written 'subsets' or ':>'"
	case "unions", "intersects", "chains", "inverse", "featured":
		return base + ": '" + t.KeywordID + "' relates the declaration written before it, so a member cannot begin with it"
	case "disjoint":
		if p.peekIsKeyword(1, "from") {
			return base + ": expected the disjoined type before 'from'"
		}
	}
	return base
}

// parsePerformedActionReference parses the reference form of a performed action
// usage — a feature reference with an optional body — which SysML.xtext spells
// `OwnedReferenceSubsetting FeatureSpecializationPart? ValuePart?` followed by
// an `ActionBody` (PerformActionUsageDeclaration; SysML v2 §7.17.6). The keyword
// that introduced it is already consumed; kw carries it for errors and to record
// which synonym was written.
func (p *Parser) parsePerformedActionReference(start int, mods featureMods, kw string) *ast.Usage {
	return p.parseReferenceMemberUsage(start, ast.UsageAction, kw, "action", mods, p.parseActionBodyMixed, true)
}

// atQualifiedOrChainedName reports a name at the cursor that a `::` or `.`
// continues, which no identification spells.
func (p *Parser) atQualifiedOrChainedName() bool {
	next := p.peekN(1).Kind
	if p.at(lexer.Dollar) {
		return next == lexer.ColonColon
	}
	return p.atName() && (next == lexer.ColonColon || next == lexer.Dot)
}

// memberKeywordNames are the SysML member keywords KerML does not reserve, so a
// KerML declaration may carry one as its name (`in frame : SpatialFrame[1]`).
var memberKeywordNames = map[string]bool{
	"frame": true, "render": true, "subject": true, "actor": true,
	"stakeholder": true, "objective": true,
}

// atMemberKeywordUsedAsKeyword reports whether the member keyword at the cursor
// introduces a member (a name or its kind keyword follows) or names a KerML feature.
func (p *Parser) atMemberKeywordUsedAsKeyword(kw string) bool {
	if p.src.Kind() != source.KindKerML {
		return true
	}
	next := p.peekN(1)
	switch next.Kind {
	case lexer.Identifier, lexer.UnrestrictedName:
		return true
	case lexer.Keyword:
		switch kw {
		case "frame":
			return next.KeywordID == "concern"
		case "render":
			return next.KeywordID == "rendering"
		}
	}
	return false
}

// prefixMetadataFollowsKeyword reports whether kw takes its prefix metadata after itself
// (`subject #M s;`, SysML.xtext `'keyword' UsageExtensionKeyword* …`), unlike `#B assert …`.
func prefixMetadataFollowsKeyword(kw string) bool {
	switch kw {
	case "subject", "actor", "stakeholder", "objective", "variant", "assume", "require",
		"verify", "frame", "render":
		return true
	}
	return false
}

// reportMisplacedPrefixMetadata reports prefix metadata written ahead of the keyword
// at the cursor that it must follow, with the edit that moves it there.
func (p *Parser) reportMisplacedPrefixMetadata(prefixes []*ast.PrefixMetadata, kw lexer.Token) {
	content := p.src.Bytes()
	texts := make([]string, 0, len(prefixes))
	edits := make([]diag.Edit, 0, len(prefixes)+1)
	var span source.Span
	for i, pm := range prefixes {
		// A node span runs to the next token, past any comment; the name's does not.
		sp := pm.Span()
		end := sp.Offset + len(strings.TrimRight(p.src.Text(sp), " \t\r\n"))
		if n := len(pm.Type.Parts); n > 0 {
			end = pm.Type.Parts[n-1].Span.End()
		}
		texts = append(texts, p.src.Text(source.Span{Offset: sp.Offset, Len: end - sp.Offset}))
		if i == 0 {
			span.Offset = sp.Offset
		}
		span.Len = end - span.Offset
		for end < kw.Span.Offset && (content[end] == ' ' || content[end] == '\t') {
			end++
		}
		edits = append(edits, diag.Replace(source.Span{Offset: sp.Offset, Len: end - sp.Offset}, ""))
	}
	run := strings.Join(texts, " ")
	edits = append(edits, diag.Insert(kw.Span.End(), " "+run))

	example := kw.KeywordID + " " + run
	switch next := p.peekN(1); next.Kind {
	case lexer.Identifier, lexer.UnrestrictedName, lexer.Keyword:
		example += " " + p.src.Text(next.Span)
	}
	p.errorWithFixes(span, "prefix metadata follows '"+kw.KeywordID+"': write `"+example+"`", diag.Fix{
		Title:     "move the prefix metadata after '" + kw.KeywordID + "'",
		Edits:     edits,
		Preferred: true,
	})
}

// parseReferenceMemberUsage parses the reference form that SysML.xtext spells
// `ownedRelationship += OwnedReferenceSubsetting FeatureSpecializationPart?
// ValuePart?` followed by the member's body: a performed action
// (PerformActionUsageDeclaration), the rendering a view names
// (ViewRenderingUsage) and the concern a requirement frames
// (FramedConcernUsage) are all written that way. Such a member names an
// existing feature and declares no name of its own, so the reference is
// recorded as a ReferenceSubsetting and the identification left empty; the name
// the member answers to is its reference's (KerML 7.3.4.5, ast.EffectiveName).
//
// The introducing keyword is already consumed; kw records which synonym was
// written, noun names the referenced element in diagnostics, parseBody parses
// the body members once '{' is consumed, and allowValue states whether the
// notation admits a `ValuePart`: a performed action does, the rendering a view
// names and the concern a requirement frames do not.
func (p *Parser) parseReferenceMemberUsage(start int, kind ast.UsageKind, kw, noun string, mods featureMods, parseBody func() []ast.Node, allowValue bool) *ast.Usage {
	u := &ast.Usage{
		Kind:              kind,
		Keyword:           kw,
		IsAbstract:        mods.isAbstract,
		IsVariation:       mods.isVariation,
		IsReference:       mods.isReference,
		IsVariable:        mods.isVariable,
		IsEnd:             mods.isEnd,
		IsConstant:        mods.isConstant,
		IsIndividual:      mods.isIndividual,
		IndividualKeyword: mods.individual.Span,
		Portion:           mods.portion,
		Visibility:        mods.visibility,
		Direction:         mods.direction,
		IsComposite:       mods.isComposite,
		IsPortion:         mods.isPortion,
		IsDerived:         mods.isDerived,
		IsOrdered:         mods.isOrdered,
		IsNonunique:       mods.isNonunique,
	}
	u.NodeBase.NodeSpan = p.spanFrom(start)

	var target ast.Node
	if p.atNameOrKeyword() || p.at(lexer.Dollar) && p.peekN(1).Kind == lexer.ColonColon {
		target = p.parseRelationshipTarget()
	}
	if target != nil {
		u.Relationships = append(u.Relationships, &ast.Relationship{
			Kind:   ast.RelReferences,
			Target: target,
		})
	} else {
		p.error(p.peek().Span, fmt.Sprintf("expected a %s reference after '%s'", noun, kw))
	}

	// FeatureSpecializationPart? ValuePart?; a VariantReference takes
	// `FeatureSpecialization*` (SysML.xtext:640).
	if kw == "variant" {
		if p.at(lexer.LBracket) {
			u.Multiplicity = p.parseMultiplicity()
		}
		u.Relationships = append(u.Relationships, p.parseRelationships(declFeature)...)
	} else {
		p.referenceMember = kw
		p.parseFeatureSpecializationPart(u)
		p.referenceMember = ""
	}
	if allowValue {
		p.parseUsageValue(u)
	}

	switch {
	case p.atTransitionEffectStatement(start) && p.atEffectEnd():
		// A performed action written as a transition's effect is ended by the
		// transition's next clause or by the ';' the transition itself consumes.
		u.HasBody = false
	case p.accept2(lexer.Semicolon):
		u.HasBody = false
	case p.at(lexer.LBrace):
		p.advance()
		leave := p.pushBodyContext(usageBodyContext(kind))
		u.Members = parseBody()
		leave()
		u.HasBody = true
	case allowValue && (p.atKeyword("then") || p.atKeyword("if") || p.atKeyword("do")):
		// A performed action written as a transition's effect is terminated by
		// the transition's next clause: `do perform notify then idle;`.
		u.HasBody = false
	case target != nil:
		p.expectBodyOrEnd(fmt.Sprintf("'%s' %s reference", kw, noun))
	}

	u.NodeSpan = p.spanFrom(start)
	return u
}

// parseBindingDeclaration parses a binding connector from after its kind keyword
// to its body: SysML `UsageDeclaration? 'bind' end '=' end` (SysML.xtext
// BindingConnectorAsUsage) or KerML `FeatureDeclaration ('of' end '=' end)? |
// 'of'? end '=' end` (KerML.xtext BindingConnectorDeclaration); either file
// kind takes either spelling.
func (p *Parser) parseBindingDeclaration(u *ast.Usage, keyword string) {
	if keyword == "bind" {
		p.parseBindingEnds(u)
		return
	}
	switch {
	case p.at(lexer.LBrace) || p.at(lexer.Semicolon):
		// `binding { end …; end …; }` states its ends as members.
	case p.acceptKeyword("of"), p.acceptKeyword("bind"), p.atBindingEnds():
		p.parseBindingEnds(u)
	default:
		p.parseBindingFeatureDeclaration(u)
		if p.acceptKeyword("of") || p.acceptKeyword("bind") {
			p.parseBindingEnds(u)
		}
	}
}

// parseBindingFeatureDeclaration parses the declaration a binding may state
// before its ends: `Identification? FeatureSpecializationPart?` (KerML.xtext
// FeatureDeclaration), as in `binding ab : AB [1] bind a = b`.
func (p *Parser) parseBindingFeatureDeclaration(u *ast.Usage) {
	if p.atName() || p.at(lexer.Lt) {
		u.Ident = p.parseIdentification()
	}
	p.parseFeatureSpecializationPart(u)
}

// atBindingEnds reports whether the cursor is at a whole ConnectorEnd followed
// by `=`, which states a KerML binding's ends where a declaration could stand
// (KerML.xtext:875): `binding a = b`, `binding [1] e ::> a = b`.
func (p *Parser) atBindingEnds() bool {
	from := p.pastBracketed(0)
	if p.endThenAt(from, lexer.Eq, "") {
		return true
	}
	if !p.atNameAt(from) {
		return false
	}
	if p.peekN(from+1).Kind == lexer.ColonColonGt || p.peekIsKeyword(from+1, "references") {
		return p.endThenAt(from+2, lexer.Eq, "")
	}
	return false
}

// parseBindingEnds parses the two ends of a binding, `end '=' end`, recording a
// diagnostic and stopping where an end or the `=` is missing.
func (p *Parser) parseBindingEnds(u *ast.Usage) {
	defer p.admitIndexedEnds(true)()
	first := p.parseBindingEnd()
	if first == nil {
		return
	}
	u.ConnectorEnds = append(u.ConnectorEnds, first)
	if !p.accept2(lexer.Eq) {
		p.error(p.peek().Span, "expected '=' between binding ends")
		return
	}
	if second := p.parseBindingEnd(); second != nil {
		u.ConnectorEnds = append(u.ConnectorEnds, second)
	}
}

// parseBindingEnd parses one binding end. A missing end or an expression written
// there is reported and kept as an ErrorNode target, so the end still counts.
func (p *Parser) parseBindingEnd() *ast.ConnectorEnd {
	start := p.peek().Span.Offset
	global := p.at(lexer.Dollar) && p.peekN(1).Kind == lexer.ColonColon
	if p.at(lexer.LBracket) || p.atNameOrKeyword() || global {
		if end, ok := p.parseFeatureEnd(); ok {
			return end
		}
	}
	end := &ast.ConnectorEnd{}
	if p.at(lexer.LBracket) {
		end.Multiplicity = p.parseMultiplicity()
	}
	if p.at(lexer.Semicolon) || p.at(lexer.LBrace) || p.at(lexer.RBrace) || p.atEOF() {
		const msg = "expected a binding end"
		p.error(p.peek().Span, msg)
		en := &ast.ErrorNode{Message: msg}
		en.NodeSpan = p.spanFrom(start)
		end.Target = en
	} else {
		end.Target = p.parseExpressionEndTarget(msgBindingEndExpression)
	}
	end.NodeSpan = p.spanFrom(start)
	return end
}

// parseExpressionEndTarget parses the expression written where an end should
// name a feature and reports it once as msg, kept as the end's ErrorNode target.
// A malformed expression — one that fails to parse, or stops short of an
// operator (`a ? b`) — is skipped up to the next end delimiter instead, so the
// one mistake yields the one diagnostic.
func (p *Parser) parseExpressionEndTarget(msg string) ast.Node {
	start := p.peek().Span.Offset
	cp := p.checkpoint()
	expr := p.ParseExpression()
	clean := expr != nil && len(p.Diagnostics) == cp.diagnosticLen && !p.atExpressionOperator()
	if !clean {
		p.restore(cp)
	}
	p.release()
	if !clean {
		p.skipToEndDelimiter()
	}
	en := &ast.ErrorNode{Message: msg}
	en.NodeSpan = p.spanFrom(start)
	p.error(en.NodeSpan, msg)
	return en
}

// skipToEndDelimiter skips the rest of a malformed connector end: up to the
// delimiter after an end (`to`, `then`, `=`, `,` or `)` outside any nesting)
// or the end of the declaration (`;`, `{`, `}`, EOF). A `to` or `then` inside
// nesting that never closes (`a#(1 to b;`) is the delimiter after all.
func (p *Parser) skipToEndDelimiter() {
	depth := 0
	var nested *parseCheckpoint
	defer func() {
		if nested != nil {
			if depth > 0 {
				p.restore(*nested)
			}
			p.release()
		}
	}()
	for !p.atEOF() && !p.at(lexer.Semicolon) && !p.at(lexer.LBrace) && !p.at(lexer.RBrace) {
		switch {
		case p.atKeyword("to"), p.atKeyword("then"):
			if depth == 0 {
				return
			}
			if nested == nil {
				cp := p.checkpoint()
				nested = &cp
			}
		case p.at(lexer.LParen), p.at(lexer.LBracket):
			depth++
		case p.at(lexer.RParen), p.at(lexer.RBracket):
			if depth == 0 {
				return
			}
			depth--
		case depth == 0 && (p.at(lexer.Comma) || p.at(lexer.Eq)):
			return
		}
		p.advance()
	}
}

// atExpressionOperator reports whether the current token continues the name
// before it into an expression, which a connector end never is.
func (p *Parser) atExpressionOperator() bool {
	return p.expressionOperatorAt(0)
}

// expressionOperatorAt reports whether the token at offset off is an operator
// that continues a name into an expression.
func (p *Parser) expressionOperatorAt(off int) bool {
	switch p.peekN(off).Kind {
	case lexer.Question, lexer.QuestionQ, lexer.Pipe, lexer.Amp, lexer.EqEq, lexer.NotEq,
		lexer.EqEqEq, lexer.NotEqEq, lexer.Lt, lexer.Gt, lexer.Le, lexer.Ge, lexer.Plus,
		lexer.Minus, lexer.Star, lexer.Slash, lexer.Percent, lexer.StarStar, lexer.Caret,
		lexer.LParen, lexer.LBracket, lexer.Hash, lexer.Arrow, lexer.DotQuestion, lexer.At, lexer.AtAt:
		return true
	case lexer.Keyword:
		switch p.peekN(off).KeywordID {
		case "and", "or", "xor", "implies", "as", "istype", "hastype", "meta":
			return true
		}
	}
	return false
}

// namesFeature reports whether a parsed expression names a feature, as a
// binding's right end (SysML.xtext ConnectorEndMember) and an assignment's
// target (SysML.xtext TargetParameter) must.
func namesFeature(n ast.Node) bool {
	switch n.(type) {
	case *ast.QualifiedName, *ast.FeatureReference, *ast.FeatureChainExpr:
		return true
	}
	return false
}

// parseRelationshipTarget parses a relationship target which can be either:
// - A qualified name (A::B::C)
// - A feature chain (A.B.C or A::B.C.D - mix of :: and .)
// Returns Node interface (either *QualifiedName or *FeatureChainExpr).
// Does NOT consume body expressions ({ in ... }) unlike ParseExpression().
func (p *Parser) parseRelationshipTarget() ast.Node {
	start := p.peek().Span.Offset

	// Start with qualified name (handles A::B::C)
	// Use parseQualifiedNameRelaxed to allow keywords like "do" in feature chains (e.g., do.startShot)
	base := p.parseQualifiedNameRelaxed()
	if base == nil {
		return nil
	}

	// Check for dot extensions (feature chain)
	if !p.at(lexer.Dot) && !p.at(lexer.DotDot) {
		return base // Just a qualified name
	}

	// Build feature chain expression
	var operand ast.Node = &ast.FeatureReference{Name: base}
	operand.(*ast.FeatureReference).NodeSpan = base.NodeSpan

	for p.at(lexer.Dot) || p.at(lexer.DotDot) {
		// `a..b` chains over an empty segment; report it where it is written and
		// read the rest of the chain, so recovery stays inside this reference.
		if p.at(lexer.DotDot) {
			p.error(p.peek().Span, "expected a name after '.'")
		}
		p.advance() // consume '.' or '..'
		// Each chaining feature of a chain is itself a qualified name
		// (KerML OwnedFeatureChaining: chainingFeature = [Feature|QualifiedName]).
		if !p.atNameOrKeyword() && !(p.at(lexer.Dollar) && p.peekN(1).Kind == lexer.ColonColon) {
			p.error(p.peek().Span, "expected a name after '.'")
			break
		}
		memberName := p.parseQualifiedNameRelaxed()
		if memberName == nil {
			break
		}

		chain := &ast.FeatureChainExpr{
			Operand: operand,
			Member:  memberName,
		}
		chain.NodeSpan = p.spanFrom(start)
		operand = chain
	}

	return operand
}

// parseSatisfactionSubject parses the operand of `by`, a feature reference or chain
// (SysML.xtext SatisfactionReferenceExpression); anything wider is one diagnostic.
func (p *Parser) parseSatisfactionSubject(u *ast.Usage) {
	// A reserved word names a feature only as a chain segment (`do.start`); alone
	// before more tokens it opens an expression (`new Sub()`), not a reference.
	keywordLed := p.at(lexer.Keyword) && !slices.Contains([]lexer.Kind{lexer.Dot, lexer.ColonColon, lexer.Semicolon, lexer.LBrace}, p.peekN(1).Kind)
	if keywordLed || (!p.atNameOrKeyword() && !(p.at(lexer.Dollar) && p.peekN(1).Kind == lexer.ColonColon)) {
		p.error(p.peek().Span, "expected a feature reference after 'by'")
		p.skipSatisfactionOperand()
		return
	}
	start := p.peek().Span.Offset
	if subjTarget := p.parseRelationshipTarget(); subjTarget != nil {
		rel := &ast.Relationship{Kind: ast.RelSubject, Target: subjTarget}
		rel.NodeSpan = p.spanFrom(start)
		u.Relationships = append(u.Relationships, rel)
	}
	if p.at(lexer.Semicolon) || p.at(lexer.LBrace) || p.at(lexer.RBrace) || p.atEOF() {
		return
	}
	if p.startsLaterLine() && !p.continuesExpression() {
		// The next member's line: the usage lacks its ';', which its end reports.
		return
	}
	p.error(p.peek().Span, "expected ';' or '{' after the satisfaction subject: 'by' takes a feature reference or feature chain, not an expression")
	p.skipSatisfactionOperand()
}

// continuesExpression reports a token that extends an operand into an expression
// (`+ b`, `#(1)`, `->first()`, `(a, b)`) rather than opening a member, whatever line it is on.
func (p *Parser) continuesExpression() bool {
	if _, ok := p.binaryOpFor(); ok {
		return true
	}
	return p.at(lexer.Hash) || p.at(lexer.Arrow) || p.at(lexer.LParen) || p.at(lexer.LBracket) || p.at(lexer.Question)
}

// skipSatisfactionOperand skips the rest of a `by` operand up to the usage's ';' or
// body; `to`/`then` cannot continue a satisfaction, so they are skipped too.
func (p *Parser) skipSatisfactionOperand() {
	for !p.atEOF() && !p.at(lexer.Semicolon) && !p.at(lexer.LBrace) && !p.at(lexer.RBrace) {
		p.advance()
	}
}

// startsLaterLine reports whether the next token begins a later line than the last
// token consumed.
func (p *Parser) startsLaterLine() bool {
	last, ok := p.lastToken()
	if !ok {
		return false
	}
	lines := p.src.Lines()
	return lines.PosAt(p.peek().Span.Offset).Line > lines.PosAt(last.Span.End()).Line
}

// parsePreNameRelationships parses the specializations a declaration may state
// where its name would go. A word the grammar does not reserve names the
// declaration instead, so only a reserved spelling begins a clause here.
func (p *Parser) parsePreNameRelationships(shape declShape, seen *relClauseState) []*ast.Relationship {
	if t := p.peek(); t.Kind == lexer.Keyword && !p.reservedWord(t.KeywordID) {
		return nil
	}
	return p.parseRelationshipsInto(shape, seen)
}

// parseFeatureSpecializationPart parses a usage's
// `FeatureSpecialization* MultiplicityPart? FeatureSpecialization*` (KerML.xtext:574) onto u.
func (p *Parser) parseFeatureSpecializationPart(u *ast.Usage) {
	p.parseFeatureSpecializationPartAfter(u, lexer.Token{})
}

// parseFeatureSpecializationPartAfter is parseFeatureSpecializationPart for a declaration whose
// modifiers closed with opener.
func (p *Parser) parseFeatureSpecializationPartAfter(u *ast.Usage, opener lexer.Token) {
	var seen relClauseState
	u.Relationships = append(u.Relationships, p.parseRelationshipsInto(p.usageDeclShape(u.Keyword), &seen)...)
	p.checkSecondMultiplicityPart(opener)
	if p.at(lexer.LBracket) {
		u.Multiplicity = p.parseMultiplicity()
	}
	p.parseSpecializationsAfterMultiplicity(u, &seen)
}

// parseSpecializationsAfterMultiplicity parses a MultiplicityPart's modifier tail, the
// FeatureSpecialization* after it and a terminate action usage's closing `terminate` onto u.
func (p *Parser) parseSpecializationsAfterMultiplicity(u *ast.Usage, seen *relClauseState) {
	post := p.parsePostModifiers(u.Kind)
	u.IsOrdered = u.IsOrdered || post.isOrdered
	u.IsNonunique = u.IsNonunique || post.isNonunique
	u.IsTerminate = u.IsTerminate || post.isTerminate
	if post.terminated != nil {
		u.Terminates = post.terminated
	}
	trailing := p.parseRelationshipsInto(p.usageDeclShape(u.Keyword), seen)
	u.Relationships = append(u.Relationships, trailing...)
	// `terminate` closes the whole declaration, so it also stands after these
	// specializations (`action n[1] : T terminate;`).
	if len(trailing) > 0 && !u.IsTerminate && p.atKeyword("terminate") {
		var closing featureMods
		if p.parseTerminateClose(u.Kind, &closing) {
			u.IsTerminate = true
			u.Terminates = closing.terminated
		}
	}
	p.checkRepeatedMultiplicityPart(u)
}

// checkRepeatedMultiplicityPart reports a multiplicity part written after the specializations
// that follow u's own: FeatureSpecializationPart holds one MultiplicityPart (SysML.xtext).
func (p *Parser) checkRepeatedMultiplicityPart(u *ast.Usage) {
	if p.src.Kind() == source.KindKerML || p.usageDeclShape(u.Keyword) != declFeature {
		return
	}
	if u.Multiplicity == nil && !u.IsOrdered && !u.IsNonunique {
		return
	}
	if p.at(lexer.LBracket) || isPostModifierKeyword(p.peek()) {
		p.error(p.peek().Span, "a declaration has one multiplicity part, and it is already written")
		// Read past the repeated part so the one report stands alone.
		p.parseMultiplicity()
		p.parsePostModifiers(u.Kind)
	}
}

// declShape distinguishes the two declaration shapes a relationship clause may
// appear in. A feature declaration (KerML FeatureDeclaration, and every SysML
// usage) repeats specialization clauses freely; a classifier declaration
// (SysML DefinitionDeclaration, KerML ClassifierDeclaration) states a single
// specialization list ahead of its type-relationship clauses.
type declShape int

const (
	declFeature         declShape = iota
	declClassifierDef             // a *ast.Definition (SysML DefinitionDeclaration)
	declClassifierUsage           // a KerML classifier read through parseUsage
)

// usageDeclShape reports the declaration shape a usage's kind keyword selects.
// In a KerML file the classifier keywords declare a ClassifierDeclaration even
// though the parser reads them through the usage path; in a SysML file the
// same words keep their usage (feature) shape.
func (p *Parser) usageDeclShape(keyword string) declShape {
	// "assoc struct" is the compound keyword an association structure is
	// spelled with; isKerMLClassifierDefinitionKeyword sees the first word.
	if p.src.Kind() == source.KindKerML &&
		(isKerMLClassifierDefinitionKeyword(keyword) || keyword == "assoc struct") {
		return declClassifierUsage
	}
	return declFeature
}

func (s declShape) noun() string {
	if s == declClassifierDef {
		return "definition"
	}
	return "classifier"
}

// relClauseState records which clause groups a declaration has already stated,
// enforcing the order the grammars give them.
type relClauseState struct {
	spec       bool // specialization part (a `:>`/`specializes` list or conjugation) stated
	conj       bool // conjugation stated
	typeRel    bool // `disjoint from`/`unions`/`intersects`/`differences` stated
	featureRel bool // a FeatureRelationshipPart (the type-relationship clauses, `chains`, `inverse of`, `featured by`) stated
}

// relationshipClauseSpelling names a clause as a declaration writes it, for
// diagnostics.
func relationshipClauseSpelling(kind ast.RelationshipKind, conjugated bool) string {
	if conjugated {
		return "conjugates"
	}
	switch kind {
	case ast.RelTyping:
		return ":"
	case ast.RelSubsets:
		return "subsets"
	case ast.RelRedefines:
		return ":>>"
	case ast.RelReferences:
		return "::>"
	case ast.RelCrosses:
		return "=>"
	case ast.RelDisjoint:
		return "disjoint from"
	case ast.RelUnions:
		return "unions"
	case ast.RelIntersects:
		return "intersects"
	case ast.RelDifferences:
		return "differences"
	case ast.RelChains:
		return "chains"
	case ast.RelInverseOf:
		return "inverse of"
	case ast.RelFeaturedBy:
		return "featured by"
	default:
		return "specializes"
	}
}

// checkRelationshipClause diagnoses a clause the declaration's shape forbids or
// misorders, before its targets are read. The clause is still parsed, so the
// tree stays usable.
func (p *Parser) checkRelationshipClause(shape declShape, tok lexer.Token, kind ast.RelationshipKind, conjugated bool, seen *relClauseState) {
	featureRel := kind == ast.RelDisjoint || kind == ast.RelUnions || kind == ast.RelIntersects ||
		kind == ast.RelDifferences || kind == ast.RelChains || kind == ast.RelInverseOf || kind == ast.RelFeaturedBy

	if shape == declFeature {
		switch {
		case featureRel:
			seen.featureRel = true
		case seen.featureRel:
			p.error(tok.Span, fmt.Sprintf("`%s` is a specialization: specializations precede the `disjoint from`, `chains`, `inverse of` and `featured by` clauses of a feature declaration",
				relationshipClauseSpelling(kind, conjugated)))
			if conjugated {
				seen.conj = true
			} else {
				seen.spec = true
			}
		case conjugated && seen.spec:
			p.error(tok.Span, "`conjugates` is the alternative to a specialization list: a feature declaration admits one or the other")
			seen.conj = true
		case !conjugated && seen.conj:
			p.error(tok.Span, fmt.Sprintf("`%s` is a specialization: a feature declaration conjugates a type or specializes features, not both",
				relationshipClauseSpelling(kind, conjugated)))
			seen.spec = true
		case conjugated:
			// A second `~` on a feature is not a parse error:
			// passes/conjugator.go's at-most-one-conjugator check owns it.
			seen.conj = true
		default:
			seen.spec = true
		}
		return
	}

	switch kind {
	case ast.RelDisjoint, ast.RelUnions, ast.RelIntersects, ast.RelDifferences:
		seen.typeRel = true
	case ast.RelSpecializes:
		switch {
		case seen.typeRel:
			p.error(tok.Span, fmt.Sprintf("`%s` must precede the `disjoint from`, `unions`, `intersects` and `differences` clauses of a classifier declaration",
				relationshipClauseSpelling(kind, conjugated)))
		case seen.spec && !conjugated:
			p.error(tok.Span, "a classifier declares one specialization list: write `:> A, B` instead of a second `:>`")
		case seen.spec:
			p.error(tok.Span, "`conjugates` is the alternative to a specialization list: a classifier declaration admits one or the other")
		}
		seen.spec = true
	default:
		p.error(tok.Span, fmt.Sprintf("`%s` relates features: a %s declaration admits no `%s` clause",
			relationshipClauseSpelling(kind, conjugated), shape.noun(), relationshipClauseSpelling(kind, conjugated)))
	}
}

// parseRelationships parses zero or more relationship clauses against a fresh
// clause state. shape selects the declaration grammar they belong to —
// classifier or feature — which fixes the meaning of the symbolic `:>`
// operator (specializes on a classifier, subsets on a feature) and which
// clauses, counts and orders are admitted. Each clause may carry a
// comma-separated target list; every target becomes its own Relationship
// sharing the clause kind.
func (p *Parser) parseRelationships(shape declShape) (rels []*ast.Relationship) {
	var seen relClauseState
	return p.parseRelationshipsInto(shape, &seen)
}

// parseRelationshipsInto is parseRelationships over a caller-held clause
// state, so a declaration whose clauses a multiplicity interrupts —
// `class X [2] :> A [3] :> B` — is judged as one sequence rather than two.
func (p *Parser) parseRelationshipsInto(shape declShape, seen *relClauseState) (rels []*ast.Relationship) {
	for {
		clauseTok := p.peek()
		if p.atDeclarationConjugation() {
			p.checkRelationshipClause(shape, clauseTok, ast.RelSpecializes, true, seen)
			rels = append(rels, p.parseDeclarationConjugation())
			continue
		}
		kind, ok := p.relationshipClauseKind(shape == declFeature)
		if !ok {
			return rels
		}
		p.checkRelationshipClause(shape, clauseTok, kind, false, seen)
		typedBy := p.typedBySpan(clauseTok)
		for {
			r := p.parseRelationshipClauseTarget(kind)
			r.TypedBy, typedBy = typedBy, source.Span{}
			rels = append(rels, r)
			commaTok, ok := p.accept(lexer.Comma)
			if !ok {
				break
			}
			if msg := singleTargetClauseList(kind); msg != "" {
				p.error(commaTok.Span, msg)
				p.skipRelationshipClauseTargets(kind)
				break
			}
		}
	}
}

// singleTargetClauseList is the diagnostic for a comma after the one target a
// `chains` or `inverse of` clause takes; empty for a clause that lists targets.
func singleTargetClauseList(kind ast.RelationshipKind) string {
	switch kind {
	case ast.RelChains:
		return "`chains` takes one feature chain, its chaining features joined by `.` (`chains a.b`), not a comma-separated list (KerML 1.1 8.2.4.3.1 ChainingPart, 8.2.4.3.5 FeatureChain)"
	case ast.RelInverseOf:
		return "`inverse of` takes one feature, a qualified name or a feature chain, not a comma-separated list (KerML 1.1 8.2.4.3.1 InvertingPart, 8.2.4.3.6 OwnedFeatureInverting)"
	}
	return ""
}

// skipRelationshipClauseTargets reads the surplus targets of a misreported list,
// so the declaration still ends at its `;` or body.
func (p *Parser) skipRelationshipClauseTargets(kind ast.RelationshipKind) {
	for {
		p.parseRelationshipClauseTarget(kind)
		if !p.accept2(lexer.Comma) {
			return
		}
	}
}

// typedBySpan spans a typing clause spelled `typed by` — KerML notation the
// notation pass reports in a SysML file — from its first keyword to the `by`
// just consumed; zero for any other clause keyword.
func (p *Parser) typedBySpan(clauseTok lexer.Token) source.Span {
	if clauseTok.Kind != lexer.Keyword || clauseTok.KeywordID != "typed" {
		return source.Span{}
	}
	p.typedByCount++
	return p.spanFrom(clauseTok.Span.Offset)
}

// anonymousUsageKind returns the kind of a usage declared without a kind
// keyword. An interface body's default end is a port usage (SysML v2 8.2.2.14
// DefaultInterfaceEnd); anywhere else the kind-less form is a reference usage,
// which this parser represents as an attribute usage.
func (p *Parser) anonymousUsageKind(mods featureMods) ast.UsageKind {
	if mods.isEnd && p.bodyContext() == bodyInterface {
		return ast.UsagePort
	}
	return ast.UsageAttribute
}

// parseAnonymousEnd parses an `end` whose declaration is omitted entirely
// (`end ;`, `end { ... }`) as a body member.
func (p *Parser) parseAnonymousEnd(start int, trivia []ast.Trivia, vis ast.Visibility, mods featureMods) ast.Node {
	node := p.parseAnonymousEndUsage(start, mods)
	if en, ok := node.(*ast.ErrorNode); ok {
		en.SetLeadingTrivia(trivia)
		return en
	}
	mem := &ast.Membership{Visibility: vis, Member: node}
	mem.NodeSpan = node.Span()
	mem.SetLeadingTrivia(trivia)
	return mem
}

// parseAnonymousEndUsage parses an `end` whose declaration is omitted entirely.
// Only an interface body's default end (SysML v2 8.2.2.14.1) and an explicit
// `end ref` (8.2.2.7.2 ReferenceUsage) may omit it.
func (p *Parser) parseAnonymousEndUsage(start int, mods featureMods) ast.Node {
	kind := ast.UsageAttribute
	switch {
	case p.bodyContext() == bodyInterface:
		kind = ast.UsagePort
	case mods.isReference:
	default:
		return p.errorNodeSkip(start,
			"this `end` must declare a name, type or `ref` (write `end ref;`): only an interface body may declare a bare `end;` (SysML v2 8.2.2.14.1 DefaultInterfaceEnd)")
	}
	u := &ast.Usage{
		Kind:         kind,
		IsEnd:        true,
		Visibility:   mods.visibility,
		IsReference:  mods.isReference,
		IsDerived:    mods.isDerived,
		IsComposite:  mods.isComposite,
		IsPortion:    mods.isPortion,
		Direction:    mods.direction,
		CrossFeature: mods.cross,
	}
	u.Members, u.HasBody = p.parseGenericBody()
	u.NodeSpan = p.spanFrom(start)
	return u
}

// parseTypingRelationships parses the comma-separated target list of a typing
// clause whose ':' has already been consumed.
func (p *Parser) parseTypingRelationships() []*ast.Relationship {
	var rels []*ast.Relationship
	for {
		rels = append(rels, p.parseRelationshipClauseTarget(ast.RelTyping))
		if !p.accept2(lexer.Comma) {
			return rels
		}
	}
}

// parseRelationshipClauseTarget parses one target of a relationship clause,
// including the `~` of a conjugated port typing (SysML v2 8.2.2.12).
func (p *Parser) parseRelationshipClauseTarget(kind ast.RelationshipKind) *ast.Relationship {
	start := p.peek().Span.Offset
	p.reportReservedWordInTarget()
	tildeTok, conjugated := p.accept(lexer.Tilde)
	if conjugated && kind != ast.RelTyping {
		p.error(tildeTok.Span, "'~' conjugates a port type and is only allowed after ':' or 'defined by'")
	}
	// Handles both qualified names and feature chains, but not body expressions.
	target := p.parseRelationshipTarget()
	if target == nil && conjugated {
		p.error(p.peek().Span, "expected a port definition name after '~'")
	}
	// A conjugated port typing names its port definition by qualified name
	// only (SysML v2 8.2.2.12 ConjugatedQualifiedName); no feature chain follows '~'.
	if chain, isChain := target.(*ast.FeatureChainExpr); conjugated && isChain {
		p.error(chain.Span(), "'~' names a port definition by qualified name; a feature chain cannot be conjugated")
	}
	r := &ast.Relationship{Kind: kind, Target: target, Conjugated: conjugated && kind == ast.RelTyping}
	r.NodeSpan = p.spanFrom(start)
	return r
}

// parseTierBEnds parses the distinctive Tier B usage grammar following the
// declaration head: connector ends (connection/interface/allocation) and flow
// ends + payload (flow). Other kinds contribute nothing.
func (p *Parser) parseTierBEnds(u *ast.Usage, kind ast.UsageKind) {
	defer p.admitIndexedEnds(admitsIndexedEnd(kind, u.Keyword))()
	switch kind {
	case ast.UsageConnection, ast.UsageInterface:
		// `connection c connect a to b` states its ends after `connect`; `connect a
		// to b` and `interface a.p to b.p` state them after the kind keyword itself.
		switch {
		case p.atKeyword("connect"):
			p.parseConnectorEnds(u, "connect")
		case u.Keyword == "connect":
			// The keyword introduced the ends, so it is the ConnectorPart of the
			// grammar and states at least one end.
			p.parseConnectorEnds(u, "")
			if len(u.ConnectorEnds) == 0 {
				p.error(p.peek().Span, "expected connector end after 'connect'")
			}
		case p.atConnectorShorthandEnds():
			p.parseConnectorEnds(u, "")
		}
	case ast.UsageConnector:
		// Connector can use four syntaxes:
		// 1. "connect X to Y" - standard connector ends
		// 2. "[name] from X to Y" - from/to syntax
		// 3. "X to Y" - anonymous binary ends (KerML.xtext:836 BinaryConnectorDeclaration)
		// 4. "(X, Y, Z)" - n-ary end list (KerML.xtext:842 NaryConnectorDeclaration)
		if p.atKeyword("connect") {
			p.parseConnectorEnds(u, "connect")
		} else if p.at(lexer.LParen) {
			p.parseNaryConnectorEnds(u)
		} else if !declaresConnector(u) && p.atConnectorBinaryEnds("to") {
			p.parseConnectorEnds(u, "")
		} else {
			p.parseConnectorFromTo(u)
		}
	case ast.UsageSuccession:
		// A succession may state its ends as body members instead
		// (KerML.xtext SuccessionDeclaration:891): `succession { end ...; }`.
		if !p.at(lexer.LBrace) && !p.at(lexer.Semicolon) {
			p.parseConnectorEnds(u, "") // succession has no intermediate keyword
		}
	case ast.UsageAllocation:
		// `allocate` states a ConnectorPart, either as the kind keyword —
		// `allocate X to Y` — or after an `allocation` declaration —
		// `allocation al allocate X to Y`. Without it, `allocation al;` declares
		// a plain allocation usage (AllocationUsageDeclaration,
		// SysML.xtext:1219-1222).
		allocateStatesEnds := u.Keyword == "allocate" || p.acceptKeyword("allocate")

		if p.atKeyword("to") {
			// Single-end form: allocate to target
			p.advance() // consume "to"
			end := p.parseConnectorEnd()
			if end != nil {
				u.ConnectorEnds = append(u.ConnectorEnds, end)
			}
		} else if !p.at(lexer.LBrace) && !p.at(lexer.Semicolon) {
			// Binary form: allocate source to target
			// Only parse connector ends if NOT at body start
			p.parseConnectorEnds(u, "") // no intermediate keyword
		}
		if allocateStatesEnds && len(u.ConnectorEnds) == 0 {
			p.error(p.peek().Span, "expected connector end after 'allocate'")
		}
	case ast.UsageFlow:
		p.parseFlowEnds(u)
	case ast.UsageMetadata:
		// `about` names the elements the usage annotates, each a qualified name
		// (SysML.xtext AnnotatedElement: [Element|QualifiedName]).
		if p.acceptKeyword("about") {
			about := p.parseQualifiedNameList()
			if len(about) == 0 {
				p.error(p.peek().Span, "expected an annotated element after 'about'")
			}
			for _, target := range about {
				u.Relationships = append(u.Relationships, &ast.Relationship{
					Kind:   ast.RelAnnotates,
					Target: target,
				})
			}
		}
	case ast.UsageOccurrence:
		// Occurrence usage (message) syntax: message name of payload : Type from sender to receiver;
		// The 'from X to Y' connector ends specify sender and receiver
		if p.atKeyword("from") || p.atKeyword("to") {
			p.parseConnectorFromTo(u)
		}
	}
}

// parseConnectorEnds parses `<kw> end to end` (binary) or
// `<kw> ( end , end , ... )` (n-ary), where <kw> is `connect` or `allocate`.
// For succession, kw is empty and the pattern is directly `end then end`.
// Each end can optionally have a multiplicity: `[mult] end`.
// The connector clause is optional. On a malformed end, it records a diagnostic,
// keeps the ends parsed so far, and stops (the declaration remains a Usage).
func (p *Parser) parseConnectorEnds(u *ast.Usage, kw string) {
	// For connection/allocation, expect intermediate keyword ('connect'/'allocate')
	// For succession, no intermediate keyword (kw is empty)
	if kw != "" {
		if !p.acceptKeyword(kw) {
			return
		}
	}
	if p.at(lexer.LParen) {
		p.advance() // '('
		for {
			ce := p.parseConnectorEnd()
			if ce == nil {
				return // parseConnectorEnd recorded the diagnostic; keep partial ends
			}
			u.ConnectorEnds = append(u.ConnectorEnds, ce)
			if !p.accept2(lexer.Comma) {
				break
			}
		}
		p.expect(lexer.RParen, "expected ')' to close connector ends")
		return
	}
	// Binary form: end keyword end (where keyword is "to" for connection, "then" for succession).
	// For succession, support optional "first" keyword: first end then end
	if u.Kind == ast.UsageSuccession {
		p.acceptKeyword("first") // optional "first" before first end
	}

	// Determine expected keyword based on usage kind
	var expectedKeyword string
	switch u.Kind {
	case ast.UsageSuccession:
		expectedKeyword = "then"
	default:
		expectedKeyword = "to"
	}

	from, ok := p.firstConnectorEnd(expectedKeyword)
	if from != nil {
		u.ConnectorEnds = append(u.ConnectorEnds, from)
	}
	if !ok {
		return
	}
	to := p.parseConnectorEnd()
	if to == nil {
		return
	}
	u.ConnectorEnds = append(u.ConnectorEnds, to)

	// Check for optional "references" keyword after second end
	p.acceptReferencesClause(to)
}

// acceptReferencesClause consumes an optional `references <target>` clause
// after a connector end and records its target on the end.
// Pattern: end X references Y to end Z
func (p *Parser) acceptReferencesClause(ce *ast.ConnectorEnd) {
	if p.acceptKeyword("references") {
		refTarget := p.parseRelationshipTarget()
		if refTarget != nil {
			ce.Reference = refTarget
		}
	}
}

// firstConnectorEnd parses the end before delimiter kw and consumes kw. When the
// end is missing (the text starts with kw itself) it reports that and consumes kw.
// The second result reports whether the caller should go on to the second end.
func (p *Parser) firstConnectorEnd(kw string) (*ast.ConnectorEnd, bool) {
	if p.atKeyword(kw) {
		cp := p.checkpoint()
		defer p.release()
		from := p.parseConnectorEnd()
		if from != nil {
			p.acceptReferencesClause(from)
			if p.acceptKeyword(kw) && len(p.Diagnostics) == cp.diagnosticLen {
				return from, true
			}
		}
		p.restore(cp)
		p.error(p.peek().Span, fmt.Sprintf("expected a connector end before '%s'", kw))
		p.advance()
		return nil, true
	}
	from := p.parseConnectorEnd()
	if from == nil {
		return nil, false
	}
	p.acceptReferencesClause(from)
	if !p.acceptKeyword(kw) {
		p.error(p.peek().Span, fmt.Sprintf("expected '%s' between connector ends", kw))
		return from, false
	}
	return from, true
}

// parseConnectorEnd parses one connector end and its optional reference
// subsetting. An expression written as the end is reported once and kept as
// an ErrorNode target, so the ends after it still parse.
func (p *Parser) parseConnectorEnd() *ast.ConnectorEnd {
	start := p.peek().Span.Offset
	if end, ok := p.parseFeatureEnd(); ok {
		return end
	}
	end := &ast.ConnectorEnd{}
	if p.at(lexer.LBracket) {
		end.Multiplicity = p.parseMultiplicity()
	}
	end.Target = p.parseExpressionEndTarget(msgConnectorEndExpression)
	end.NodeSpan = p.spanFrom(start)
	return end
}

// parseFeatureEnd parses a connector end that names a feature. When the name
// continues into an expression it rewinds to the end's start and reports
// false, leaving the expression for the caller.
func (p *Parser) parseFeatureEnd() (*ast.ConnectorEnd, bool) {
	cp := p.checkpoint()
	defer p.release()
	end := p.parseNamedEnd()
	if end != nil && p.atExpressionOperator() {
		if len(end.Relationships) == 0 {
			if target, ok := p.parseEndIndex(end.Target); ok {
				end.Target = target
				end.NodeSpan = p.spanFrom(end.NodeSpan.Offset)
				return end, true
			}
		} else if p.at(lexer.LBracket) {
			// `hub ::> mainSwitch[1]`: a written end whose multiplicity trails the
			// feature it references, where ConnectorEnd admits none.
			p.error(p.peek().Span, msgConnectorEndTrailingMultiplicity)
			p.parseMultiplicity()
			end.NodeSpan = p.spanFrom(end.NodeSpan.Offset)
			return end, true
		}
		p.restore(cp)
		return nil, false
	}
	return end, true
}

// msgConnectorEndTrailingMultiplicity diagnoses a multiplicity after the feature a
// connector end references: an end's multiplicity opens it (SysML.xtext ConnectorEnd).
const msgConnectorEndTrailingMultiplicity = "a connector end's multiplicity precedes it, before the feature it references (`[1] hub ::> mainSwitch`); nothing follows that feature"

// admitsIndexedEnd reports whether a usage of the kind states the ends an
// indexed end may be written as: the connectors that attach to features. A
// succession's or a transition's ends name occurrences, never an element of
// one, and a message's name the events it relates.
func admitsIndexedEnd(kind ast.UsageKind, keyword string) bool {
	if keyword == "message" {
		return false
	}
	switch kind {
	case ast.UsageConnection, ast.UsageInterface, ast.UsageConnector, ast.UsageAllocation,
		ast.UsageBinding, ast.UsageFlow:
		return true
	}
	return false
}

// admitIndexedEnds sets whether the ends parsed next admit an index and returns
// the restore of the setting in force before.
func (p *Parser) admitIndexedEnds(admit bool) func() {
	previous := p.indexedEnds
	p.indexedEnds = admit
	return func() { p.indexedEnds = previous }
}

// parseEndIndex parses the `#( index )` an indexed end selects one element of
// the feature it names with — `connect s.y#(1) to k.u`, an OpenSysML extension
// over the feature chain a ConnectorEnd is (SysML v2 8.2.2.13.1) — and returns
// the IndexExpr over feature. It parses nothing and reports false where the
// ends admit no index, where the index is not the whole of the end (`#(1 to`,
// `#(1).v`, `#(1) + 1`) or where anything else than `#(` follows the feature,
// leaving the expression for the caller to report once.
func (p *Parser) parseEndIndex(feature ast.Node) (ast.Node, bool) {
	if !p.indexedEnds || feature == nil || !p.at(lexer.Hash) || p.peekN(1).Kind != lexer.LParen {
		return nil, false
	}
	cp := p.checkpoint()
	defer p.release()
	p.advance() // '#'
	p.advance() // '('
	index := p.parseSequenceExpr(lexer.RParen)
	whole := index != nil && p.accept2(lexer.RParen) && len(p.Diagnostics) == cp.diagnosticLen
	if !whole || p.atExpressionOperator() || p.at(lexer.Dot) {
		p.restore(cp)
		return nil, false
	}
	ix := &ast.IndexExpr{Operand: feature, Index: index}
	ix.NodeSpan = p.spanFrom(feature.Span().Offset)
	return ix, true
}

// parseNamedEnd parses `[mult]? chain` with the end's explicit relationships,
// or nothing when no name is there.
func (p *Parser) parseNamedEnd() *ast.ConnectorEnd {
	start := p.peek().Span.Offset
	ce := &ast.ConnectorEnd{}

	// Optional multiplicity
	if p.at(lexer.LBracket) {
		ce.Multiplicity = p.parseMultiplicity()
	}

	// A connector end has one target, unlike a general relationship clause.
	ce.Target = p.parseRelationshipTarget()
	if ce.Target == nil {
		return nil
	}

	// A named end uses ReferencesKeyword to state the feature it attaches to.
	// Keep explicit end redefinitions, but never consume comma-separated targets.
	for {
		var kind ast.RelationshipKind
		switch {
		case p.accept2(lexer.ColonColonGt):
			kind = ast.RelReferences
		case p.acceptKeyword("references"):
			kind = ast.RelReferences
		case p.accept2(lexer.ColonGtGt):
			kind = ast.RelRedefines
		default:
			ce.NodeSpan = p.spanFrom(start)
			return ce
		}
		rel := p.parseRelationshipClauseTarget(kind)
		if rel.Target == nil {
			p.error(p.peek().Span, "expected a relationship target for connector end")
		}
		ce.Relationships = append(ce.Relationships, rel)
	}

}

// parseNaryConnectorEnds parses the parenthesized end list a KerML connector
// declaration states without an introducing keyword; the grammar requires at
// least two ends there (KerML.xtext:842).
func (p *Parser) parseNaryConnectorEnds(u *ast.Usage) {
	before := len(u.ConnectorEnds)
	p.parseConnectorEnds(u, "")
	if len(u.ConnectorEnds)-before == 1 {
		p.error(u.ConnectorEnds[before].Span(),
			"expected at least two connector ends in a parenthesized end list")
	}
}

// parseConnectorFromTo parses the `from x to y` pattern for connector usages.
// Pattern: `from <end> [references <target>] to <end> [references <target>]` (binary form only).
func (p *Parser) parseConnectorFromTo(u *ast.Usage) {
	if !p.acceptKeyword("from") {
		return // Optional connector clause
	}

	from, ok := p.firstConnectorEnd("to")
	if from != nil {
		u.ConnectorEnds = append(u.ConnectorEnds, from)
	}
	if !ok {
		return
	}

	to := p.parseConnectorEnd()
	if to == nil {
		return
	}
	u.ConnectorEnds = append(u.ConnectorEnds, to)

	// Check for optional "references" keyword after to end
	p.acceptReferencesClause(to)
}

// declaresConnector reports whether a connector stated a declaration of its own
// (name, specialization or multiplicity), after which ends need `from`.
func declaresConnector(u *ast.Usage) bool {
	return u.Ident.Name != "" || u.Ident.ShortName != "" || len(u.Relationships) > 0 || u.Multiplicity != nil
}

// atConnectorBinaryEnds reports whether the cursor is at a whole ConnectorEnd
// (KerML.xtext:854: `[0..1]`? (`e ::>` | `e references`)? `$::`? chain) followed by
// the delimiter kw — `to` for a connector, `then` for a succession. A name may only
// precede `from`/`first` (KerML.xtext:836, :891), so such an end has no declaration
// before it: `connector [0..1] a to b`, `succession [1] e ::> a then b`.
func (p *Parser) atConnectorBinaryEnds(kw string) bool {
	from := p.pastBracketed(0)
	if p.endThenKeywordAt(from, kw) {
		return true
	}
	if !p.atNameAt(from) {
		return false
	}
	if p.peekN(from+1).Kind == lexer.ColonColonGt || p.peekIsKeyword(from+1, "references") {
		return p.endThenKeywordAt(from+2, kw)
	}
	return false
}

// atEndThenKeyword reports whether the cursor is at a connector end — a name or
// arbitrarily deep feature chain such as `differential.leftDiffPort` — followed
// by kw.
func (p *Parser) atEndThenKeyword(kw string) bool {
	return p.endThenKeywordAt(0, kw)
}

// endThenKeywordAt is atEndThenKeyword from the token at offset from.
func (p *Parser) endThenKeywordAt(from int, kw string) bool {
	return p.endThenAt(from, lexer.Keyword, kw)
}

// endThenAt reports whether a connector end — a name, feature chain or global
// `$::` path — starts at offset from and is followed by a token of kind k, or by
// the keyword kw where k is lexer.Keyword.
func (p *Parser) endThenAt(from int, k lexer.Kind, kw string) bool {
	if p.peekN(from).Kind == lexer.Dollar && p.peekN(from+1).Kind == lexer.ColonColon {
		from += 2
	}
	if !p.atNameAt(from) {
		return false
	}
	i := from + 1
	for p.peekN(i).Kind == lexer.Dot || p.peekN(i).Kind == lexer.ColonColon {
		switch p.peekN(i + 1).Kind {
		case lexer.Identifier, lexer.UnrestrictedName, lexer.Keyword:
			i += 2
		default:
			return false
		}
	}
	// An operator continuing the chain into an expression still marks an end,
	// ill-formed as it is; `[` and `(` may instead open a declared name's
	// multiplicity or a named connector's end list.
	if next := p.peekN(i).Kind; next != lexer.LBracket && next != lexer.LParen && p.expressionOperatorAt(i) {
		return true
	}
	if k == lexer.Keyword {
		return p.peekIsKeyword(i, kw)
	}
	return p.peekN(i).Kind == k
}

// atFlowShorthand reports whether the parser sits at a bare flow shorthand
// `x to y` (an end immediately followed by the `to` keyword), which has no
// declaration name (SysML.xtext `FlowDeclaration`, second alternative).
func (p *Parser) atFlowShorthand() bool {
	return p.atEndThenKeyword("to")
}

// atAllocateShorthand reports whether an allocation usage names its first
// connector end rather than itself: in `allocate torqueGenerator to powerTrain`
// both names are ends, while `allocate a1 : AllocDef` declares a named usage.
func (p *Parser) atAllocateShorthand() bool {
	return p.atEndThenKeyword("to")
}

// atConnectorShorthandEnds reports whether the cursor is at connector ends stated
// with no keyword of their own: `connect x.p to y.p`, `interface (a.p, b.p)`
// (SysML.xtext ConnectorPart, InterfacePart). A multiplicity written here is the
// first end's, so the ends are recognized past it.
func (p *Parser) atConnectorShorthandEnds() bool {
	if p.at(lexer.LParen) {
		return true
	}
	return p.endThenKeywordAt(p.pastBracketed(0), "to")
}

// pastBracketed returns the offset of the token after the balanced `[…]` group
// at offset from, or from itself where no group starts there.
func (p *Parser) pastBracketed(from int) int {
	if p.peekN(from).Kind != lexer.LBracket {
		return from
	}
	depth := 0
	for i := from; p.peekN(i).Kind != lexer.EOF; i++ {
		switch p.peekN(i).Kind {
		case lexer.LBracket:
			depth++
		case lexer.RBracket:
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return from
}

// atPayloadDeclaration reports whether the payload after `of` declares a feature of its own
// (`of p : T`, `of :>> payload`) rather than stating only its type (`of T`, `of [1] T`).
func (p *Parser) atPayloadDeclaration() bool {
	if p.atKeywordLedPayloadType() {
		return false
	}
	if p.at(lexer.Lt) || p.atFlowPayloadSpecializationAt(0) {
		// A short name or a specialization opens only a declared payload (SysML.xtext Payload).
		return true
	}
	at := 0
	if p.atNameAt(0) && !p.atPayloadFlagAt(0) {
		at = 1
	}
	// The multiplicity part, with its `ordered` and `nonunique`, may come before the specializations.
	at = p.pastBracketed(at)
	for p.atPayloadFlagAt(at) {
		at++
	}
	return p.peekN(at).Kind == lexer.Colon || p.atFlowPayloadSpecializationAt(at) ||
		p.atPayloadTypingKeywordAt(at) || p.atPayloadValueAt(at)
}

// atPayloadFlagAt reports whether the token i ahead is the `ordered` or `nonunique` of a multiplicity part.
func (p *Parser) atPayloadFlagAt(i int) bool {
	t := p.peekN(i)
	return t.Kind == lexer.Keyword && (t.KeywordID == "ordered" || t.KeywordID == "nonunique")
}

// atPayloadTypingKeywordAt reports whether the token i ahead opens a typing spelled `defined by` or `typed by`.
func (p *Parser) atPayloadTypingKeywordAt(i int) bool {
	t, by := p.peekN(i), p.peekN(i+1)
	return t.Kind == lexer.Keyword && (t.KeywordID == "defined" || t.KeywordID == "typed") &&
		by.Kind == lexer.Keyword && by.KeywordID == "by"
}

// atPayloadValueAt reports whether the token i ahead opens a payload's value part: `=`, `:=` or `default`.
func (p *Parser) atPayloadValueAt(i int) bool {
	t := p.peekN(i)
	return t.Kind == lexer.Eq || t.Kind == lexer.ColonEq || t.Kind == lexer.Keyword && t.KeywordID == "default"
}

// atKeywordLedPayloadType reports whether the payload after `of` states only a type whose first
// word is a clause keyword (`of subsets::Fuel`, `of [1] default from a to b`): no target or value follows it.
func (p *Parser) atKeywordLedPayloadType() bool {
	at := p.pastBracketed(0)
	if t := p.peekN(at); t.Kind != lexer.Keyword {
		return false
	} else if t.KeywordID != "default" && !p.atFlowPayloadSpecializationAt(at) {
		return false
	}
	next := p.peekN(at + 1)
	switch next.Kind {
	case lexer.ColonColon, lexer.Dot, lexer.LBracket, lexer.Semicolon:
		return true
	case lexer.LBrace:
		// A flow's body follows the type; a braced value (`of default {true} from a to b`) is followed by the ends.
		after := p.peekN(p.pastBraced(at + 1))
		return after.Kind != lexer.Keyword || after.KeywordID != "from" && after.KeywordID != "to"
	case lexer.Keyword:
		return (next.KeywordID == "from" || next.KeywordID == "to") && p.peekN(at+2).Kind != lexer.ColonColon
	}
	return false
}

// pastBraced returns the index after the `{ … }` group that opens at from, or from when none closes.
func (p *Parser) pastBraced(from int) int {
	depth := 0
	for i := from; p.peekN(i).Kind != lexer.EOF; i++ {
		switch p.peekN(i).Kind {
		case lexer.LBrace:
			depth++
		case lexer.RBrace:
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return from
}

// atFlowPayloadSpecializationAt reports whether the token i ahead opens a subsetting, redefinition,
// reference subsetting or cross subsetting of a declared payload; its typing opens with `:`.
func (p *Parser) atFlowPayloadSpecializationAt(i int) bool {
	t := p.peekN(i)
	switch t.Kind {
	case lexer.ColonGt, lexer.ColonGtGt, lexer.ColonColonGt, lexer.EqGt:
		return true
	case lexer.Keyword:
		switch t.KeywordID {
		case "subsets", "redefines", "references", "crosses":
			return true
		}
	}
	return false
}

// atFlowEndKeyword reports whether the cursor is at the `from` or `to` that opens a flow's
// ends: both are reserved, so neither names a payload or its type unless quoted.
func (p *Parser) atFlowEndKeyword() bool {
	return (p.atKeyword("from") || p.atKeyword("to")) && p.peekN(1).Kind != lexer.ColonColon
}

// parsePayloadType reads the type a payload states alone (`of T`), which the reserved
// `from` and `to` do not spell: they are reported and left to the ends.
func (p *Parser) parsePayloadType() ast.Node {
	if p.atFlowEndKeyword() {
		p.error(p.peek().Span, fmt.Sprintf("expected the payload's type before `%s`", p.peek().KeywordID))
		return nil
	}
	return p.parseRelationshipTarget() // a feature chain as well as a qualified name
}

// parsePayloadSpecializations reads the feature specializations of a declared payload at the
// cursor, and no other clause of a feature (SysML.xtext PayloadFeatureSpecializationPart).
func (p *Parser) parsePayloadSpecializations(u *ast.Usage) {
	for p.at(lexer.Colon) || p.atFlowPayloadSpecializationAt(0) || p.atPayloadTypingKeywordAt(0) {
		clauseTok := p.peek()
		kind, _ := p.relationshipClauseKind(true)
		typedBy := p.typedBySpan(clauseTok)
		for more := true; more; more = p.accept2(lexer.Comma) {
			if p.atFlowEndKeyword() {
				// The ends follow where a target is missing: `from` and `to` are left to open them.
				p.error(p.peek().Span, fmt.Sprintf("expected the target of `%s` before `%s`", relationshipClauseSpelling(kind, false), p.peek().KeywordID))
				break
			}
			r := p.parseRelationshipClauseTarget(kind)
			r.TypedBy, typedBy = typedBy, source.Span{}
			u.Relationships = append(u.Relationships, r)
		}
	}
}

// reportReservedWordInTarget reports, consuming nothing, the first unquoted reserved word among the target's
// names (KerML 8.2.2.3), but for the `accept` that ends an accept node's declaration.
func (p *Parser) reportReservedWordInTarget() {
	i := 0
	if p.at(lexer.Tilde) {
		i++
	}
	if p.peekN(i).Kind == lexer.Dollar && p.peekN(i+1).Kind == lexer.ColonColon {
		i += 2
	}
	for ; ; i += 2 {
		t := p.peekN(i)
		if t.Kind == lexer.Keyword && p.reservedWord(t.KeywordID) && !(p.acceptEndsDecl && t.KeywordID == "accept") {
			p.error(t.Span, fmt.Sprintf("`%s` is a reserved word and names nothing here: write it as an unrestricted name (`'%s'`)", t.KeywordID, t.KeywordID))
			return
		}
		if next := p.peekN(i + 1).Kind; t.Kind != lexer.Identifier && t.Kind != lexer.UnrestrictedName ||
			next != lexer.ColonColon && next != lexer.Dot {
			return
		}
	}
}

// parsePayloadFlags reads the `ordered` and `nonunique` of a declared payload's
// multiplicity part onto it, each at most once.
func (p *Parser) parsePayloadFlags(u *ast.Usage) {
	for {
		switch {
		case p.atKeyword("ordered") && !u.IsOrdered:
			u.IsOrdered = true
		case p.atKeyword("nonunique") && !u.IsNonunique:
			u.IsNonunique = true
		default:
			return
		}
		p.advance()
	}
}

// parseFlowEnds parses an optional `of <payload>` followed by either
// `from <x> to <y>` or the shorthand `<x> to <y>`. On a malformed end it records
// a diagnostic and keeps whatever ends were parsed so far.
func (p *Parser) parseFlowEnds(u *ast.Usage) {
	start := p.peek().Span.Offset
	var fe *ast.FlowEnds
	hasOf := p.acceptKeyword("of")
	if hasOf {
		fe = &ast.FlowEnds{}
		// Payload can be:
		// 1. Simple reference: of Type, of Type[1], of [1] Type
		// 2. Typed declaration: of name : Type, of name[1] : Type, of name : Type[1]
		// Check for (name + colon) pattern to distinguish
		if p.atPayloadDeclaration() {
			p.parsePayloadDeclaration(u, fe)
		} else if p.at(lexer.LBracket) {
			// `of [1] Publish` — the multiplicity may precede the typing
			// (SysML.xtext:1306).
			fe.PayloadMultiplicity = p.parseMultiplicity()
			fe.Payload = p.parsePayloadType()
		} else {
			// Simple reference
			fe.Payload = p.parsePayloadType()
			// `of Publish[1]` — an OwnedFeatureTyping may be followed by an
			// OwnedMultiplicity (SysML.xtext:1305).
			if p.at(lexer.LBracket) {
				fe.PayloadMultiplicity = p.parseMultiplicity()
			}
		}
	}

	switch {
	case p.acceptKeyword("from"):
		if fe == nil {
			fe = &ast.FlowEnds{}
		}
		fe.From = p.parseFlowEnd()
		p.parseFlowTo(fe)
	case !hasOf && (p.atName() || p.at(lexer.Dollar) && p.peekN(1).Kind == lexer.ColonColon):
		// Shorthand `x to y`, either end possibly a global name (`$::P::a`).
		fe = &ast.FlowEnds{}
		fe.From = p.parseFlowEnd()
		p.parseFlowTo(fe)
	}
	if fe != nil {
		fe.NodeSpan = p.spanFrom(start)
		u.FlowEnds = fe
	}
}

// parsePayloadDeclaration parses the typed payload declaration of a flow (`of name : Type`) as
// a member nested in the flow u, which fe names.
func (p *Parser) parsePayloadDeclaration(u *ast.Usage, fe *ast.FlowEnds) {
	payloadStart := p.peek().Span.Offset
	payloadUsage := &ast.Usage{
		Kind: ast.UsageAttribute, // default to attribute
	}
	// `ordered` and `nonunique` belong to the multiplicity part, so they do not name the payload.
	payloadUsage.Ident = p.parseIdentificationStopping("ordered", "nonunique")

	// The multiplicity part comes before the specializations or among them, once, with its
	// `ordered` and `nonunique` after it (SysML.xtext PayloadFeatureSpecializationPart).
	if p.at(lexer.LBracket) {
		payloadUsage.Multiplicity = p.parseMultiplicity()
	}
	p.parsePayloadFlags(payloadUsage)
	reported := len(p.Diagnostics)
	p.parsePayloadSpecializations(payloadUsage)
	if payloadUsage.Multiplicity == nil && p.at(lexer.LBracket) {
		payloadUsage.Multiplicity = p.parseMultiplicity()
	}
	p.parsePayloadFlags(payloadUsage)
	p.parsePayloadSpecializations(payloadUsage)
	p.parseUsageValue(payloadUsage)
	if len(payloadUsage.Relationships) == 0 && len(p.Diagnostics) == reported {
		p.checkPayloadStates(payloadUsage)
	}

	// The declaration is a member like any other, so it carries its own
	// span: the symbol built from it is what go-to-definition, hover and
	// rename identify a payload by.
	payloadUsage.NodeSpan = p.spanFrom(payloadStart)

	// Store payload usage as member (nested in flow)
	u.Members = append(u.Members, payloadUsage)
	fe.PayloadDecl = payloadUsage
	// The flow refers to a declared payload by its name; one declaring none (`of :>> payload`)
	// is reached through PayloadDecl, the feature it redefines being named once, there.
	if payloadUsage.Ident.HasName() {
		qn := &ast.QualifiedName{
			Parts: []ast.NameSegment{
				{Text: payloadUsage.Ident.Name, Span: payloadUsage.Ident.NameSpan},
			},
		}
		qn.NodeSpan = payloadUsage.Ident.NameSpan
		fe.Payload = qn
	}
}

// checkPayloadStates reports a payload declaration that states no specialization: one stating
// nothing, or a multiplicity part beside a value alone.
func (p *Parser) checkPayloadStates(payloadUsage *ast.Usage) {
	if payloadUsage.Value == nil {
		p.error(p.peek().Span, "expected what the payload is after its name: a typing (`of p : T`), a subsetting or redefinition (`of p :>> payload`) or a value (SysML.xtext Payload)")
	} else if payloadUsage.Multiplicity != nil || payloadUsage.IsOrdered || payloadUsage.IsNonunique {
		// The multiplicity part belongs to the specialization part, which a payload stating only a value has not.
		p.error(payloadUsage.ValueOperatorSpan, "a payload states a multiplicity, `ordered` or `nonunique` with a specialization: write its typing, subsetting or redefinition (`of p [1] : T = v`) or leave them out (SysML.xtext Payload, PayloadFeatureSpecializationPart)")
	}
}

// parseFlowTo consumes the `to <end>` tail of a flow, recording a diagnostic if
// `to` is absent.
func (p *Parser) parseFlowTo(fe *ast.FlowEnds) {
	if p.acceptKeyword("to") {
		fe.To = p.parseFlowEnd()
		return
	}
	p.error(p.peek().Span, "expected 'to' between flow ends")
}

// parseFlowEnd parses a flow end's feature chain (SysML.xtext FlowEndMember).
// An expression written there is reported once and kept as an ErrorNode.
func (p *Parser) parseFlowEnd() ast.Node {
	cp := p.checkpoint()
	defer p.release()
	end := p.parseRelationshipTarget()
	if end == nil || !p.atExpressionOperator() {
		return end
	}
	if indexed, ok := p.parseEndIndex(end); ok {
		return indexed
	}
	p.restore(cp)
	return p.parseExpressionEndTarget(msgFlowEndExpression)
}

// atTransitionEnds reports whether the `transition` at the cursor states its
// ends — `first <source>` or `<source> to <target>` — as opposed to declaring a
// transition feature without them (`transition t : Signalling;`). The
// transition's own name, when it has one, stands between the keyword and the
// ends.
func (p *Parser) atTransitionEnds() bool {
	// Only the `first` spelling can carry an identification of the transition's
	// own; in the `to` spelling the first name is the source itself.
	if p.peekIsKeyword(p.pastTransitionDeclaration(1), "first") {
		return true
	}
	i := 1
	// `<source> to <target>`, where the source may be a qualified name and, as a
	// state name, may be spelled with a keyword.
	for {
		switch p.peekN(i).Kind {
		case lexer.Identifier, lexer.UnrestrictedName, lexer.Keyword:
		default:
			return false
		}
		if p.peekN(i+1).Kind == lexer.ColonColon {
			i += 2
			continue
		}
		return p.peekIsKeyword(i+1, "to")
	}
}

// pastIdentification returns the offset past the identification starting at
// offset i — `<short>`, a name, or both — or i where none starts there.
func (p *Parser) pastIdentification(i int) int {
	if p.peekN(i).Kind == lexer.Lt && p.isName(p.peekN(i+1)) && p.peekN(i+2).Kind == lexer.Gt {
		i += 3
	}
	if p.isName(p.peekN(i)) {
		i++
	}
	return i
}

// pastTransitionDeclaration returns the offset past the UsageDeclaration (SysML v2 8.2.2.6) a
// transition states at offset i before its `first`, or past its identification alone if none closes it.
func (p *Parser) pastTransitionDeclaration(i int) int {
	end := p.pastIdentification(i)
	// After a short name a flag is the multiplicity part, not the name: `<t> ordered first a`.
	if short := i + 3; end == short+1 && p.peekN(i).Kind == lexer.Lt {
		if tok := p.peekN(short); tok.Kind == lexer.Keyword && (tok.KeywordID == "ordered" || tok.KeywordID == "nonunique") {
			end = short
		}
	}
	switch p.peekN(end).Kind {
	case lexer.Colon, lexer.ColonGt, lexer.ColonGtGt, lexer.ColonColonGt, lexer.LBracket:
	default:
		tok := p.peekN(end)
		flag := tok.Kind == lexer.Keyword && (tok.KeywordID == "ordered" || tok.KeywordID == "nonunique")
		if !flag && !p.relationshipKeywordAt(end) {
			return end
		}
	}
	depth := 0
	for j := end; ; j++ {
		switch tok := p.peekN(j); tok.Kind {
		case lexer.LBracket, lexer.LParen:
			depth++
		case lexer.RBracket, lexer.RParen:
			depth--
		case lexer.Semicolon, lexer.LBrace, lexer.RBrace, lexer.EOF:
			return end
		case lexer.Keyword:
			if depth > 0 {
				continue
			}
			if tok.KeywordID == "first" {
				return j
			}
			if p.transitionClauseAt(j) {
				return end
			}
		}
	}
}

// atTargetTransition reports whether the `transition` at the cursor states no `first`: a trigger,
// guard, effect or target follows it or a bare source (SysML.xtext TargetTransitionUsage).
func (p *Parser) atTargetTransition() bool {
	i := 1
	if !p.transitionClauseAt(i) {
		for {
			t := p.peekN(i)
			if t.Kind != lexer.Identifier && t.Kind != lexer.UnrestrictedName && t.Kind != lexer.Keyword {
				return false
			}
			if next := p.peekN(i + 1).Kind; next == lexer.ColonColon || next == lexer.Dot {
				i += 2
				continue
			}
			i++
			break
		}
	}
	return p.transitionClauseAt(i)
}

// transitionClauseAt reports whether the token at offset i opens a clause a
// transition carries after its source (see atTransitionClause).
func (p *Parser) transitionClauseAt(i int) bool {
	for _, kw := range []string{"accept", "when", "if", "do", "then"} {
		if p.peekIsKeyword(i, kw) {
			return true
		}
	}
	return false
}

// atRelationshipKeyword checks if current token is a relationship keyword (redefines, subsets, etc.).
func (p *Parser) atRelationshipKeyword() bool {
	return p.relationshipKeywordAt(0)
}

// relationshipKeywordAt is atRelationshipKeyword for the token at offset i.
func (p *Parser) relationshipKeywordAt(i int) bool {
	if t := p.peekN(i); t.Kind == lexer.Keyword {
		if _, ok := ast.RelationshipKeyword(t.KeywordID); ok {
			return true
		}
		// Special multi-word keywords
		if t.KeywordID == "defined" || t.KeywordID == "inverse" || t.KeywordID == "featured" {
			return true
		}
		// `typed` states a relationship only in `typed by`; elsewhere it is a name.
		if t.KeywordID == "typed" {
			n := p.peekN(i + 1)
			return n.Kind == lexer.Keyword && n.KeywordID == "by"
		}
	}
	return false
}

// relationshipClauseKind consumes the operator/keyword that begins a
// relationship clause and returns its kind. Reports ok=false (consuming
// nothing) when the current token does not begin a relationship clause.
func (p *Parser) relationshipClauseKind(isUsage bool) (ast.RelationshipKind, bool) {
	if t := p.peek(); t.Kind == lexer.Keyword {
		if k, ok := ast.RelationshipKeyword(t.KeywordID); ok {
			p.advance()
			// 'disjoint' requires 'from' keyword after it
			if k == ast.RelDisjoint {
				p.expect2Keyword("from")
			}
			return k, true
		}
		// `typed by` is the long spelling of ':' (KerML.xtext TypedBy:600).
		if t.KeywordID == "defined" ||
			(t.KeywordID == "typed" && p.peekN(1).KeywordID == "by") {
			p.advance()
			p.expect2Keyword("by")
			return ast.RelTyping, true
		}
		if t.KeywordID == "inverse" {
			p.advance()
			p.expect2Keyword("of")
			return ast.RelInverseOf, true
		}
		// `featured by T` states the types a feature is featured by, and is
		// reached from FeatureDeclaration alone (KerML.xtext:569, 659).
		if t.KeywordID == "featured" {
			p.advance()
			p.expect2Keyword("by")
			return ast.RelFeaturedBy, true
		}
	}
	switch p.peek().Kind {
	case lexer.Colon:
		p.advance()
		return ast.RelTyping, true
	case lexer.ColonGt:
		p.advance()
		if isUsage {
			return ast.RelSubsets, true
		}
		return ast.RelSpecializes, true
	case lexer.ColonGtGt:
		p.advance()
		return ast.RelRedefines, true
	case lexer.ColonColonGt:
		p.advance()
		return ast.RelReferences, true
	case lexer.EqGt:
		p.advance()
		return ast.RelCrosses, true
	}
	return 0, false
}

// parseMultiplicity parses `[ lower ( .. upper )? ]` when a `[` is present.
func (p *Parser) parseMultiplicity() *ast.Multiplicity {
	if p.peek().Kind != lexer.LBracket {
		return nil
	}
	start := p.peek().Span.Offset
	p.markRole(p.peek(), RoleMultiplicityOpen)
	p.advance() // '['
	m := &ast.Multiplicity{}
	m.Lower = p.parseMultiplicityBound()
	if p.accept2(lexer.DotDot) {
		m.IsRange = true
		m.Upper = p.parseMultiplicityBound()
	}
	closing, ok := p.expect(lexer.RBracket, "expected ']' to close multiplicity")
	if ok {
		m.NodeSpan = source.Span{Offset: start, Len: closing.Span.End() - start}
	} else {
		m.NodeSpan = p.spanFrom(start)
	}
	return m
}

// parseMultiplicityBound parses a single bound: `*` (infinity) or an expression
// above range precedence, so the multiplicity's own `..` is not read as a range.
func (p *Parser) parseMultiplicityBound() ast.Node {
	if p.peek().Kind == lexer.Star {
		star := p.peek()
		p.advance()
		inf := &ast.LiteralInfinity{}
		inf.NodeSpan = star.Span
		return inf
	}
	// MultiplicityExpressionMember (KerML.xtext) admits a literal or a feature
	// reference, so a prefix operator (`-1`) is a syntax error, not a negative bound.
	if p.atPrefixOperator() {
		op := p.peek()
		p.error(op.Span, fmt.Sprintf("a multiplicity bound cannot start with '%s': "+
			"a bound is a literal or a feature name (KerML.xtext MultiplicityExpressionMember)",
			p.src.Text(op.Span)))
		return p.parseBinary(precAdditive)
	}
	var openParen lexer.Token
	parenthesized := p.at(lexer.LParen)
	if parenthesized {
		openParen = p.peek()
	}
	bound := p.parseBinary(precAdditive)
	if bound != nil && (parenthesized || !isMultiplicityBoundForm(bound)) {
		sp := bound.Span()
		if parenthesized {
			sp = p.spanFrom(openParen.Span.Offset)
		}
		p.error(sp, "a multiplicity bound must be a literal or a feature name "+
			"(KerML.xtext MultiplicityExpressionMember)")
	}
	return bound
}

// isMultiplicityBoundForm reports whether a parsed bound is a LiteralExpression
// or a FeatureReferenceExpression, the two forms MultiplicityExpressionMember admits.
func isMultiplicityBoundForm(bound ast.Node) bool {
	switch bound.(type) {
	case *ast.LiteralInteger, *ast.LiteralReal, *ast.LiteralString, *ast.LiteralBool,
		*ast.LiteralInfinity, *ast.FeatureReference, *ast.ErrorNode:
		return true
	}
	return false
}

// atMetadataIdentification reports whether an identification is declared before
// the metadata typing, which the typing keyword (`:`, `defined by`, `typed by`)
// marks: `@ m : Meta;` names the usage where `@ Meta;` only types it.
func (p *Parser) atMetadataIdentification() bool {
	if p.at(lexer.Lt) {
		return true
	}
	off := 0
	switch p.peek().Kind {
	case lexer.Identifier, lexer.UnrestrictedName, lexer.Keyword:
		off = 1
	}
	switch t := p.peekN(off); t.Kind {
	case lexer.Colon:
		return true
	case lexer.Keyword:
		if t.KeywordID != "defined" && t.KeywordID != "typed" {
			return false
		}
		n := p.peekN(off + 1)
		return n.Kind == lexer.Keyword && n.KeywordID == "by"
	}
	return false
}

// parseMetadataUsage parses one `@` metadata usage (SysML v2 MetadataUsage):
// `@Type;`, or `@Type { prop = value; }` binding its features. Each is a member
// of its own rather than a prefix of the declaration after it.
func (p *Parser) parseMetadataUsage(start int) *ast.PrefixMetadata {
	p.advance() // '@'

	// A declared identification precedes the typing, and may be absent from it:
	// `@ m : Meta;`, `@ <sn> : Meta;`, `@ : Meta;`.
	var ident ast.Identification
	var typedBy source.Span
	if p.atMetadataIdentification() {
		ident = p.parseIdentification()
		if !p.accept2(lexer.Colon) {
			keyword := p.advance() // 'defined' | 'typed'
			p.advance()            // 'by'
			typedBy = p.typedBySpan(keyword)
		}
	}

	metaType := p.parseQualifiedName()
	if metaType == nil {
		p.error(p.peek().Span, "expected metadata type after '@'")
		return nil
	}
	pm := &ast.PrefixMetadata{Ident: ident, Type: metaType, TypedBy: typedBy}

	// `about` names the elements the usage annotates (SysML.xtext:145-147).
	if p.acceptKeyword("about") {
		pm.About = p.parseQualifiedNameList()
		if len(pm.About) == 0 {
			p.error(p.peek().Span, "expected an annotated element after 'about'")
		}
	}

	if p.at(lexer.LBrace) {
		p.advance() // '{'
		var body []ast.Node
		leave := p.pushBodyContext(bodyOther)
		for !p.at(lexer.RBrace) && !p.atEOF() {
			body = append(body, p.memberStart()...)
			if m := p.parseBodyMember(); m != nil {
				body = append(p.markAttached(m, body), p.takeRecovered()...)
				body = append(body, m)
				continue
			}
			expr := p.ParseExpression()
			p.accept2(lexer.Semicolon)
			body = append(body, expr)
		}
		leave()
		body = append(body, p.closeComments()...)
		p.expect(lexer.RBrace, "expected '}' after metadata body")
		pm.Body = body
		pm.HasBody = true
	} else {
		// A usage is a member of its own, so it ends here rather than annotating
		// whatever follows it — `#Type` is the prefix spelling.
		p.expectSemicolon("a metadata usage")
	}

	pm.NodeSpan = p.spanFrom(start)
	return pm
}
