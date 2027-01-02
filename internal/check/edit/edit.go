// Package edit rewrites the source a model was parsed from. An operation names
// an element the way symbols name it, the spans of the parse say which bytes
// carry that element's value or name, and only those bytes are replaced — so
// comments, blank lines and indentation come back byte-identical. The edited
// notation is re-parsed and re-analyzed before it is returned: an edit that
// would make the model unreadable is refused rather than written.
package edit

import (
	"fmt"
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// OpKind is which source-preserving change an Operation makes.
type OpKind int

const (
	// OpSetValue sets the value of a feature that already exists.
	OpSetValue OpKind = iota
	// OpRename rewrites the name token of a declaration and the references to it.
	OpRename
	// OpAddMember inserts a declaration into a namespace.
	OpAddMember
	// OpDelete removes a declaration and its owned trivia.
	OpDelete
	// OpAddConnection inserts a connector-like usage joining two features.
	OpAddConnection
	// OpMove re-parents a declaration: the span OpDelete removes is written
	// where OpAddMember inserts, and the references it breaks are respelled.
	OpMove
	// OpSetLayout writes, updates or clears a DiagramLayout annotation.
	OpSetLayout
	// OpAddSatisfy inserts a satisfy requirement usage.
	OpAddSatisfy
	// OpAddRequirementConstraint inserts a requirement constraint.
	OpAddRequirementConstraint
	// OpAddTransition inserts a transition usage into a state body.
	OpAddTransition
	// OpAddVerify inserts a requirement verification into a verification objective.
	OpAddVerify
	// OpAddMetadata inserts a metadata usage.
	OpAddMetadata
	// OpAddMetadataPrefix adds prefix metadata to an existing declaration.
	OpAddMetadataPrefix
	// OpAddSequence inserts a `first`/`then` sequencing member into an action body.
	OpAddSequence
	// OpAddImport inserts an import declaration into a namespace body or the
	// document root.
	OpAddImport
	// OpAddDocumentation adds a `doc` to an existing declaration, or rewrites
	// the one it owns.
	OpAddDocumentation
	// OpAddComment inserts a `comment` element into Owner.
	OpAddComment
	// OpAddNote writes a `//` line note above Target's declaration.
	OpAddNote
	// OpSetAnnotationValue rewrites the value an annotation usage binds to one
	// of its metadata features, leaving the metadata definition's default intact.
	OpSetAnnotationValue
	// OpExtractDefinition rewrites a usage as a definition carrying its types and
	// body, followed by the usage defined by it.
	OpExtractDefinition
	// OpInlineDefinition gives the one usage a definition defines that definition's
	// generals and body, and removes the definition.
	OpInlineDefinition
)

// Operation is one change to make to a model's source.
type Operation struct {
	Kind OpKind
	// Target is the element to edit, by FQN, as symbols name it. An OpSetLayout
	// may give Declaration instead, the span the element is declared at, for an
	// element no qualified name reaches: an unnamed one, or one declared inside
	// an unnamed one. DeclarationDoc names the document the element is declared
	// in — the one the span is of, or the one Target must resolve to a declaration
	// of; empty means the edited document for a span and any for a Target.
	Target         string
	Declaration    source.Span
	DeclarationDoc string
	// OwnerAnywhere lets an add operation write its member in another document, the one
	// declaring Owner, when the edited one does not; see OwnedAnywhere.
	OwnerAnywhere bool
	// Value is the new value in SysML notation, for OpSetValue.
	Value string
	// NewName is the new declared name, for OpRename, and the name of the
	// definition an OpExtractDefinition writes; empty, the usage's capitalized.
	NewName string
	// Owner is the namespace receiving an authoring operation; empty means the
	// root.
	Owner string
	// Declaration details for OpAddMember and OpAddConnection.
	MemberKind   string
	MemberName   string
	Type         string
	Multiplicity string
	Specializes  []string
	IsAbstract   bool
	Redefines    []string
	IsDefault    bool
	Direction    string
	// MetadataPrefixes are metadata types annotating a new member.
	MetadataPrefixes []string
	// BodyExpression is the condition a constraint-kind member states in its body.
	BodyExpression string
	// From and To are the ends of an OpAddConnection, written as the notation
	// references features (`a.p`, `A::b`).
	From    string
	To      string
	Cascade bool
	// Requirement and SatisfyingFeature are the feature references of an
	// OpAddSatisfy. The latter is optional.
	Requirement       string
	SatisfyingFeature string
	Asserted          bool
	Negated           bool
	// ConstraintKind, Expression and ConstraintName describe an
	// OpAddRequirementConstraint.
	ConstraintKind string
	Expression     string
	ConstraintName string
	// TransitionSource, TransitionTarget, TransitionName and the optional
	// trigger, guard and effect describe an OpAddTransition.
	TransitionName   string
	TransitionSource string
	TransitionTarget string
	Trigger          string
	Guard            string
	Effect           string
	Initial          bool
	// MetadataType, MetadataName, About, MetadataValues and Shorthand describe
	// an OpAddMetadata. MetadataType also describes OpAddMetadataPrefix.
	// About names elements annotated by OpAddMetadata or OpAddComment.
	// Requirement is the requirement verified by OpAddVerify.
	MetadataType   string
	MetadataName   string
	About          []string
	MetadataValues []MetadataValue
	Shorthand      bool
	// AnnotationFeature names the metadata feature an annotation edit rewrites.
	// MetadataName disambiguates several usages of one type on one element.
	AnnotationFeature string
	// SequenceKeyword ("first" or "then"), SequenceRef (the node a bare
	// `then`/`first` names) and After (the member an OpAddSequence follows)
	// describe an OpAddSequence; a `then` declaring a member reuses MemberKind,
	// MemberName and Type.
	SequenceKeyword   string
	SequenceRef       string
	SequenceCondition string
	SequenceValue     string
	SequenceTarget    string
	SequenceVia       string
	SequenceUntil     string
	SequenceParameter string
	SequenceBody      []Operation
	SequenceElse      []Operation
	After             string
	// Doc is the plain body text of a `doc`: the first body member of the
	// declaration an OpAddMember writes, or the documentation an
	// OpAddDocumentation adds to Target. DocName and DocLocale are the
	// latter's optional identification and locale, and ReplaceDoc has it
	// rewrite the one documentation Target owns rather than refuse.
	// An OpAddComment writes Doc as its body and DocName and DocLocale as its
	// identification and locale.
	Doc        string
	DocName    string
	DocLocale  string
	ReplaceDoc bool
	// ImportVisibility, ImportTarget, ImportRecursive, ImportAll and
	// ImportFilters describe an OpAddImport.
	ImportVisibility string
	ImportTarget     string
	ImportRecursive  bool
	ImportAll        bool
	ImportFilters    []string
	// Note is the one line of text an OpAddNote writes after `// `.
	Note string
	// NewOwner is the namespace an OpMove moves Target into; empty means the root.
	NewOwner string
	// Annotation is the DiagramLayout metadata an OpSetLayout writes, by FQN
	// (semantics.LayoutFQN, RouteFQN, CanvasFQN, StyleFQN, NoteFQN or PictureFQN).
	// View names the view whose body states it about Target; empty, the
	// annotation is inline on Target and applies in every view. A Note or a
	// Picture may be stated many times over one element, so Declaration names
	// the annotation itself, not the element, when one of those is rewritten.
	Annotation string
	View       string
	// Within names the nodes a swimlane placed by a Layout about its performer is drawn
	// in, by FQN and outermost first, a node with none by an empty one: which lane the operation moved.
	Within []string
	// Rendering names the view, or the pseudo-view (`#<kind>` or `#<kind>:<fqn>`) of the
	// edited document, an inline operation, one without View, was read from: the rendering a
	// swimlane was moved in, and the view whose own statement about Target is rewritten instead.
	Rendering string
	// ImportedFrom names the view an inline Layout, Route or Style was read from the drawing of:
	// one that view's body already states about Target is rewritten instead, as it is what the view draws.
	ImportedFrom string
	// Declared is the name Target's element is declared by, which an inline annotation the
	// view of ImportedFrom does not state is written about instead: the one in the element's body.
	Declared string
	// Copies are the nodes the drawing an operation was read from draws of Target's element,
	// when more than one: those one annotation is about are edited alike or not at all.
	Copies []view.DrawioCopy
	// Dragged marks an operation read from a node the drawing's file moved, not one pinned with it.
	Dragged bool
	// Drawn marks an operation read from a drawing, inline or not: it edits the node as the view draws it.
	Drawn bool
	// repeats marks an operation on an annotation an earlier one of the request already edits alike:
	// clearing what that one cleared is no failure.
	repeats bool
	// apart marks an operation whose request states another value for the same member by another
	// name: each is the statement of the node it names, not one about every usage's.
	apart bool
	// clearedBeside marks an operation whose request also edits the annotation that is about its node
	// beside the one it writes.
	clearedBeside bool
	// generalStated marks a clear of a specialization's own Route or Style whose request states its
	// general's: the node would follow that one, so its own is emptied whatever the operations' order.
	generalStated bool
	// The geometry to write, the one Annotation names; all nil clears the
	// annotation. NoteBox is the Note annotation, Note the text an OpAddNote adds.
	Layout  *semantics.Layout
	Route   *semantics.Route
	Canvas  *semantics.Canvas
	Style   *semantics.Style
	NoteBox *semantics.Note
	Picture *semantics.Picture
}

// InLane names the nodes the swimlane a Layout operation about a performer moved is drawn in.
func (op Operation) InLane(within ...string) Operation {
	op.Within = within
	return op
}

// MovedIn names the view or pseudo-view an inline operation was read from.
func (op Operation) MovedIn(rendering string) Operation {
	op.Rendering = rendering
	return op
}

// DrawnWith names every node drawn of the operation's element, its own among them, in the drawing it was read from.
func (op Operation) DrawnWith(copies []view.DrawioCopy) Operation {
	op.Copies = copies
	return op
}

// ReadFrom names the view an inline annotation operation was read from the drawing of.
func (op Operation) ReadFrom(view string) Operation {
	op.ImportedFrom = view
	return op
}

// DeclaredAs names the element an inline annotation operation read from a drawing falls back to.
func (op Operation) DeclaredAs(name string) Operation {
	op.Declared = name
	return op
}

// SetValue is an operation setting target's value to the expression value.
func SetValue(target, value string) Operation {
	return Operation{Kind: OpSetValue, Target: target, Value: value}
}

// Rename is an operation rewriting target's declared name to newName.
func Rename(target, newName string) Operation {
	return Operation{Kind: OpRename, Target: target, NewName: newName}
}

// ExtractDefinition extracts the usage target into a definition named name, or,
// with no name, named as the usage with its initial in upper case.
func ExtractDefinition(target, name string) Operation {
	return Operation{Kind: OpExtractDefinition, Target: target, NewName: name}
}

// InlineDefinition inlines the definition target into the one usage it defines.
func InlineDefinition(target string) Operation {
	return Operation{Kind: OpInlineDefinition, Target: target}
}

// AddMember creates an operation inserting a declaration into owner.
func AddMember(owner, kind, name string) Operation {
	return Operation{Kind: OpAddMember, Owner: owner, MemberKind: kind, MemberName: name}
}

// Delete creates an operation removing target, optionally including referrers.
func Delete(target string, cascade bool) Operation {
	return Operation{Kind: OpDelete, Target: target, Cascade: cascade}
}

// AddConnection creates an operation inserting into owner a connector-like
// usage of kind (`connection`, `flow`, `succession`, …) joining from to to.
// name may be empty for an anonymous connection.
func AddConnection(owner, kind, from, to, name string) Operation {
	return Operation{Kind: OpAddConnection, Owner: owner, MemberKind: kind, From: from, To: to, MemberName: name}
}

// AddSatisfy creates an operation inserting a satisfy usage.
func AddSatisfy(owner, requirement, by string, asserted, negated bool) Operation {
	return Operation{
		Kind: OpAddSatisfy, Owner: owner, Requirement: requirement,
		SatisfyingFeature: by, Asserted: asserted, Negated: negated,
	}
}

// AddRequirementConstraint creates an operation inserting a requirement constraint.
func AddRequirementConstraint(owner, kind, expression, name string) Operation {
	return Operation{
		Kind: OpAddRequirementConstraint, Owner: owner, ConstraintKind: kind,
		Expression: expression, ConstraintName: name,
	}
}

// Transition describes the transition an AddTransition inserts: an entry
// transition names its target alone; any other names its source and target,
// and optionally a name, trigger, guard and effect.
type Transition struct {
	Name, From, To         string
	Trigger, Guard, Effect string
	Initial                bool
}

// AddTransition inserts a state transition, or an entry transition when initial.
func AddTransition(owner string, t Transition) Operation {
	return Operation{
		Kind: OpAddTransition, Owner: owner, TransitionName: t.Name,
		TransitionSource: t.From, TransitionTarget: t.To, Trigger: t.Trigger,
		Guard: t.Guard, Effect: t.Effect, Initial: t.Initial,
	}
}

// AddVerify creates an operation inserting a requirement verification.
func AddVerify(owner, requirement string) Operation {
	return Operation{Kind: OpAddVerify, Owner: owner, Requirement: requirement}
}

// AddMetadata creates an operation inserting a metadata usage.
func AddMetadata(owner, metadataType, name string, about []string, values []MetadataValue, shorthand bool) Operation {
	return Operation{
		Kind: OpAddMetadata, Owner: owner, MetadataType: metadataType,
		MetadataName: name, About: about, MetadataValues: values, Shorthand: shorthand,
	}
}

// AddMetadataPrefix annotates an existing declaration with a metadata prefix.
func AddMetadataPrefix(target, metadataType string) Operation {
	return Operation{Kind: OpAddMetadataPrefix, Target: target, MetadataType: metadataType}
}

// SetAnnotationValue rewrites the value bound to feature in the annotation of
// type metadataType on about, rather than the metadata definition's default.
func SetAnnotationValue(about, metadataType, feature, value string) Operation {
	return Operation{
		Kind: OpSetAnnotationValue, About: []string{about}, MetadataType: metadataType,
		AnnotationFeature: feature, Value: value,
	}
}

// AddFirst inserts `first <ref>;` into an action body (SysML.xtext:1384 InitialNodeMember; formal/2026-03-02).
func AddFirst(owner, ref string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "first", SequenceRef: ref}
}

// AddThen inserts `then <ref>;` into an action body (SysML.xtext:1703 TargetSuccession; formal/2026-03-02).
func AddThen(owner, ref string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then", SequenceRef: ref}
}

// AddAccept inserts an accept node, optionally typed and associated with a port (SysML.xtext:1442 AcceptNode; formal/2026-03-02).
func AddAccept(owner, payload, typ, via string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then", MemberKind: "accept",
		SequenceParameter: payload, Type: typ, SequenceVia: via}
}

// AddSend inserts a send node with a payload and optional receiver and port (SysML.xtext:1499 SendNode; formal/2026-03-02).
func AddSend(owner, payload, to, via string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then", MemberKind: "send",
		SequenceValue: payload, SequenceTarget: to, SequenceVia: via}
}

// AddAssign inserts an assignment action (SysML.xtext:1535 AssignmentNode; formal/2026-03-02).
func AddAssign(owner, target, value string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then", MemberKind: "assign",
		SequenceTarget: target, SequenceValue: value}
}

// AddIf inserts a conditional action with optional else-body items (SysML.xtext:1596 IfNode, 1607 ActionBodyParameter; formal/2026-03-02).
func AddIf(owner, condition string, body, elseBody []Operation) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then", MemberKind: "if",
		SequenceCondition: condition, SequenceBody: body, SequenceElse: elseBody}
}

// AddWhile inserts a while loop with an optional until condition (SysML.xtext:1615 WhileLoopNode, 1607 ActionBodyParameter; formal/2026-03-02).
func AddWhile(owner, condition string, body []Operation, until string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then", MemberKind: "while",
		SequenceCondition: condition, SequenceBody: body, SequenceUntil: until}
}

// AddLoop inserts a loop with an optional until condition (SysML.xtext:1615 WhileLoopNode, 1607 ActionBodyParameter; formal/2026-03-02).
func AddLoop(owner string, body []Operation, until string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then", MemberKind: "loop",
		SequenceBody: body, SequenceUntil: until}
}

// AddFor inserts an iteration over a collection with an optional type (SysML.xtext:1624 ForLoopNode, 1607 ActionBodyParameter; formal/2026-03-02).
func AddFor(owner, variable, typ, collection string, body []Operation) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then", MemberKind: "for",
		SequenceParameter: variable, Type: typ, SequenceValue: collection, SequenceBody: body}
}

// AddTerminate inserts a terminate action with an optional occurrence (SysML.xtext:1641 TerminateNode; formal/2026-03-02).
func AddTerminate(owner, occurrence string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then", MemberKind: "terminate",
		SequenceValue: occurrence}
}

// AddGuardedThen inserts a guarded target succession (SysML.xtext:1708 GuardedTargetSuccession; formal/2026-03-02).
func AddGuardedThen(owner, guard, ref string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "if",
		SequenceCondition: guard, SequenceRef: ref}
}

// AddElse inserts a default target succession (SysML.xtext:1714 DefaultTargetSuccession; formal/2026-03-02).
func AddElse(owner, ref string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "else",
		SequenceRef: ref}
}

// AddThenMember inserts `then <kind> <name> : <type>;` (SysML.xtext:1368 ActionNodeMember, 1703 TargetSuccession; formal/2026-03-02),
// declaring the member
// the `then` sequences to; kind is action, perform action, state, merge,
// decide, join or fork, and the control nodes take no type.
func AddThenMember(owner, kind, name, typ string) Operation {
	return Operation{Kind: OpAddSequence, Owner: owner, SequenceKeyword: "then",
		MemberKind: kind, MemberName: name, Type: typ}
}

// AddImport inserts an import declaration of target into owner: a membership
// import for a qualified name, a namespace import for one suffixed `::*`,
// recursive or importing non-public members when recursive or all are set, and
// filtered by the filter expressions, each written `[<expression>]`.
func AddImport(owner, visibility, target string, recursive, all bool, filters []string) Operation {
	return Operation{
		Kind: OpAddImport, Owner: owner, ImportVisibility: visibility,
		ImportTarget: target, ImportRecursive: recursive, ImportAll: all,
		ImportFilters: filters,
	}
}

// AddDocumentation creates an operation adding a `doc` with body text to target.
func AddDocumentation(target, body string) Operation {
	return Operation{Kind: OpAddDocumentation, Target: target, Doc: body}
}

// AddComment creates an operation adding a `comment` with body text to owner,
// "" for the root.
func AddComment(owner, body string) Operation {
	return Operation{Kind: OpAddComment, Owner: owner, Doc: body}
}

// AddNote creates an operation writing the line note `// text` above target.
func AddNote(target, text string) Operation {
	return Operation{Kind: OpAddNote, Target: target, Note: text}
}

// Move is an operation making target a member of newOwner, "" for the root.
func Move(target, newOwner string) Operation {
	return Operation{Kind: OpMove, Target: target, NewOwner: newOwner}
}

// SetLayout is an operation placing target in view — inline on target when
// view is empty — or clearing its position when layout is nil.
func SetLayout(target, view string, layout *semantics.Layout) Operation {
	return Operation{Kind: OpSetLayout, Target: target, View: view, Annotation: semantics.LayoutFQN, Layout: layout}
}

// SetLayoutAt is SetLayout of the element declared at decl in the document,
// which is how an element no qualified name reaches is placed.
func SetLayoutAt(decl source.Span, view string, layout *semantics.Layout) Operation {
	return Operation{Kind: OpSetLayout, Declaration: decl, View: view, Annotation: semantics.LayoutFQN, Layout: layout}
}

// DeclaredIn is op with its element declared in the named document: its
// Declaration a span of that document's text, its Target a name declared there.
func (op Operation) DeclaredIn(doc string) Operation {
	op.DeclarationDoc = doc
	return op
}

// OwnedAnywhere is an add operation whose owner may be declared in another document the edit may
// rewrite: the member is written there, in the body of the owner.
func (op Operation) OwnedAnywhere() Operation {
	op.OwnerAnywhere = true
	return op
}

// ownerModel is m read as the document declaring the owner of an OwnerAnywhere add, with that document's name:
// m itself, and no name, for an owner m's document declares or no one other document does (addOwner refuses that).
func (m Model) ownerModel(i int, op Operation) (Model, string, error) {
	if !op.OwnerAnywhere || op.Owner == "" {
		return m, "", nil
	}
	doc := ""
	for _, sym := range m.declared(op.Owner) {
		switch {
		case sym.DocName == m.Source.Name():
			return m, "", nil
		case doc != "" && sym.DocName != doc:
			return Model{}, "", &Error{Failure: FailureAmbiguousTarget, OperationIndex: i,
				Message: fmt.Sprintf("%q names declarations in several documents", op.Owner)}
		}
		doc = sym.DocName
	}
	if doc == "" {
		return m, "", nil
	}
	in, ok := m.inDocument(doc)
	if !ok {
		return Model{}, "", &Error{Failure: FailureOwnerUnknown, OperationIndex: i,
			Message: fmt.Sprintf("%q is declared in %s, which this edit cannot rewrite", op.Owner, docLabel(doc))}
	}
	return in, doc, nil
}

// SetRoute is an operation steering the edge target through route's waypoints in
// view — inline on target when view is empty — or clearing them when route is nil.
func SetRoute(target, view string, route *semantics.Route) Operation {
	return Operation{Kind: OpSetLayout, Target: target, View: view, Annotation: semantics.RouteFQN, Route: route}
}

// SetRouteAt is SetRoute of the edge declared at decl in the document, which is
// how an unnamed transition or succession is steered.
func SetRouteAt(decl source.Span, view string, route *semantics.Route) Operation {
	return Operation{Kind: OpSetLayout, Declaration: decl, View: view, Annotation: semantics.RouteFQN, Route: route}
}

// SetCanvas is an operation sizing the drawing surface of view, or clearing its
// size when canvas is nil.
func SetCanvas(view string, canvas *semantics.Canvas) Operation {
	return Operation{Kind: OpSetLayout, Target: view, Annotation: semantics.CanvasFQN, Canvas: canvas}
}

// SetStyle is an operation colouring target in view — inline on target when
// view is empty — or clearing its Style when style is nil.
func SetStyle(target, view string, style *semantics.Style) Operation {
	return Operation{Kind: OpSetLayout, Target: target, View: view, Annotation: semantics.StyleFQN, Style: style}
}

// SetStyleAt is SetStyle of the element declared at decl in the document.
func SetStyleAt(decl source.Span, view string, style *semantics.Style) Operation {
	return Operation{Kind: OpSetLayout, Declaration: decl, View: view, Annotation: semantics.StyleFQN, Style: style}
}

// SetNote is an operation adding a Note to target — in the body of view, or
// inline on target when view is empty; target may be the view itself, for a
// note about nothing in particular — or rewriting the first one it carries;
// a nil note clears that one.
func SetNote(target, view string, note *semantics.Note) Operation {
	return Operation{Kind: OpSetLayout, Target: target, View: view, Annotation: semantics.NoteFQN, NoteBox: note}
}

// SetNoteAt rewrites the Note annotation declared at annotation in the
// document, wherever it is stated, or clears it when note is nil.
func SetNoteAt(annotation source.Span, note *semantics.Note) Operation {
	return Operation{Kind: OpSetLayout, Declaration: annotation, Annotation: semantics.NoteFQN, NoteBox: note}
}

// SetPicture is an operation adding a Picture to the body of view, or
// rewriting the first one it states; a nil picture clears that one.
func SetPicture(view string, picture *semantics.Picture) Operation {
	return Operation{Kind: OpSetLayout, Target: view, Annotation: semantics.PictureFQN, Picture: picture}
}

// SetPictureAt rewrites the Picture annotation declared at annotation in the
// document, or clears it when picture is nil.
func SetPictureAt(annotation source.Span, picture *semantics.Picture) Operation {
	return Operation{Kind: OpSetLayout, Declaration: annotation, Annotation: semantics.PictureFQN, Picture: picture}
}

// Model is a parsed model to edit: the source that was read, its parse, and the
// index it was analyzed in.
type Model struct {
	Source *source.SourceFile
	Root   *ast.RootNamespace
	Index  *symbols.Index
	// ParseDiags and SemDiags are what the original was found to have, so a
	// refusal reports the errors an edit introduced and not ones it inherited.
	ParseDiags []parser.Diagnostic
	SemDiags   []diag.Diagnostic
	// NewIndex hands out an index carrying the libraries the model was analyzed
	// against and every other document of Index, but none under Source's name,
	// for analyzing the edited notation. Nil checks syntax alone.
	NewIndex func() *symbols.Index
	// Indexed, when set, is called after each document the edit adds to that index,
	// so the caller can keep the index's library marks as it keeps its own.
	Indexed func(idx *symbols.Index, sf *source.SourceFile, root *ast.RootNamespace)
	// Analysis is the options the edited notation is judged under, the same the
	// original's SemDiags came from; the zero value is the default mode.
	Analysis passes.Options
	// Text reads the notation of the libraries and of the documents the edit does
	// not rewrite; nil leaves the rewritten documents the only ones read.
	Text source.Lookup
	// Other hands out another document of Index whose notation the edit may
	// rewrite when a rename or delete reaches a reference in it, or false for one
	// it may not, which the edit then refuses to follow. Nil rewrites Source alone.
	Other func(name string) (Document, bool)
	// Documents names the other documents a reference to the edited one may be
	// written in; nil reads them as Index's unmarked documents.
	Documents []string
	// reindex is the one index an Apply call analyzes in, set by Apply.
	reindex *reindexer
	// deferred are the references the Apply call's operations wrote that are
	// judged against the model the whole batch leaves, set by Apply.
	deferred *deferredRefs
	tokens   *modelTokenCache
	// places follows the elements the Apply call's operations rename and move.
	places *relocations
	// located is the declaration a session found its operation's element at, which the
	// operation then edits whatever its Target or Owner names; owed is the session's.
	located *symbols.Symbol
	owed    *owedRefs
}

// Document is the source of another document of a Model's index, as Index was
// built from it, with what its original was found to have.
type Document struct {
	Source     *source.SourceFile
	ParseDiags []parser.Diagnostic
	SemDiags   []diag.Diagnostic
}

// inDocument is m read as the document named name: m itself for the edited one,
// else the other document as the edit may rewrite it, or false for one it may not.
func (m Model) inDocument(name string) (Model, bool) {
	if name == m.Source.Name() {
		return m, true
	}
	if m.Other == nil {
		return Model{}, false
	}
	doc, ok := m.Other(name)
	if !ok || doc.Source == nil {
		return Model{}, false
	}
	root, _, ok := m.documentRoot(name)
	if !ok {
		return Model{}, false
	}
	return Model{
		Source: doc.Source, Root: root, Index: m.Index,
		ParseDiags: doc.ParseDiags, SemDiags: doc.SemDiags,
		NewIndex: m.NewIndex, Indexed: m.Indexed, Analysis: m.Analysis, Text: m.Text, Other: m.Other, Documents: m.Documents, reindex: m.reindex,
		tokens: new(modelTokenCache),
	}, true
}

// reindexer holds the one index an Apply call reads its intermediate and final
// notation in: adding a document the index already holds drops the previous
// contributions first, so reuse leaves what a fresh build would.
type reindexer struct {
	newIndex func() *symbols.Index
	indexed  func(idx *symbols.Index, sf *source.SourceFile, root *ast.RootNamespace)
	idx      *symbols.Index
}

// newReindexer is the reindexer for m's index.
func newReindexer(m Model) *reindexer {
	return &reindexer{newIndex: m.NewIndex, indexed: m.Indexed}
}

// analyzedIn returns the index holding root as the document sf, building the
// call's index on first use.
func (r *reindexer) analyzedIn(sf *source.SourceFile, root *ast.RootNamespace) *symbols.Index {
	if r.idx == nil {
		if r.newIndex != nil {
			r.idx = r.newIndex()
		} else {
			r.idx = symbols.NewIndex()
		}
	}
	r.idx.AddDocumentWithKind(sf.Name(), root, sf.Kind())
	if r.indexed != nil {
		r.indexed(r.idx, sf, root)
	}
	r.idx.ExpandWildcardImports()
	return r.idx
}

// Applied describes one replacement. Batch spans use the original source;
// sequential spans use the intermediate source seen by that operation.
type Applied struct {
	OperationIndex int
	Target         string
	// Span is the range replaced; Len is 0 for an insertion.
	Span    source.Span
	OldText string
	NewText string
}

// Result is the edited notation and what each operation changed. Content and
// Applied are the edited document's; Others are the other documents a rename or
// delete followed a reference into, in name order, and none when it reached none.
type Result struct {
	Content []byte
	Applied []Applied
	Others  []DocumentResult
}

// DocumentResult is the edited notation of one other document and what changed in it.
type DocumentResult struct {
	Name    string
	Content []byte
	Applied []Applied
}

// rewrite is one document's notation as the operations so far have left it.
type rewrite struct {
	content []byte
	applied []Applied
}

// rewrites is every document the operations have rewritten, by name.
type rewrites map[string]*rewrite

// result presents the rewrites as the edited document's, named own, then the others.
func (rw rewrites) result(own string) *Result {
	out := &Result{}
	for _, name := range rw.names(own) {
		r := rw[name]
		if name == own {
			out.Content, out.Applied = r.content, r.applied
			continue
		}
		out.Others = append(out.Others, DocumentResult{Name: name, Content: r.content, Applied: r.applied})
	}
	return out
}

// names lists the rewritten documents, own first and the rest in name order.
func (rw rewrites) names(own string) []string {
	out := make([]string, 0, len(rw))
	for name := range rw {
		if name != own {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return append([]string{own}, out...)
}

// unedited is the rewrites before any operation: the edited document as read.
func unedited(m Model) rewrites {
	return rewrites{m.Source.Name(): &rewrite{content: append([]byte(nil), m.Source.Bytes()...)}}
}

// Apply applies every operation to m's source, or none of them, and returns the
// edited notation. Every refusal is an *Error naming its kind.
func Apply(m Model, ops []Operation) (*Result, error) {
	originalOps := append([]Operation(nil), ops...)
	result, _, err := apply(m, ops, false)
	if applyObserver != nil {
		applyObserver(m, originalOps, result, err)
	}
	return result, err
}

// applyObserver compares Apply with the sequential implementation in tests.
var applyObserver func(m Model, ops []Operation, res *Result, err error)

// apply runs operations sequentially or in independent segments.
func apply(m Model, ops []Operation, sequential bool) (*Result, []int, error) {
	if m.Source == nil || m.Root == nil || m.Index == nil {
		return nil, nil, &Error{Failure: FailureResultInvalid, Message: "no parsed model to edit"}
	}
	if len(ops) == 0 {
		return nil, nil, &Error{Failure: FailureNoOperations, Message: "no edit operations requested"}
	}
	m.reindex = newReindexer(m)
	m.deferred = new(deferredRefs)
	m.tokens = new(modelTokenCache)
	m.places = relocationsOf(ops)
	ops = append([]Operation(nil), ops...)
	if err := m.checkCopies(ops); err != nil {
		return nil, nil, err
	}
	if err := m.checkDragged(ops); err != nil {
		return nil, nil, err
	}
	if !needsSequential(ops) {
		result, err := applyBatch(m, ops)
		if err != nil {
			return nil, []int{0}, err
		}
		return result, []int{0}, nil
	}
	if !sequential {
		return applySegments(m, ops)
	}

	current := m
	edited := unedited(m)
	starts := make([]int, 0, len(ops))
	for i, op := range ops {
		starts = append(starts, i)
		splices, err := current.splicesFor(i, op)
		if err != nil {
			return nil, starts, err
		}
		if err := current.rewrite(edited, splices); err != nil {
			return nil, starts, err
		}
		m.deferred.rebase(m.Source.Name(), splices)
		if err := current.rebaseDeclarations(ops[i+1:], i+1, splices); err != nil {
			return nil, starts, err
		}
		current = reparseModel(m, edited)
		m.deferred.locate(current)
		if err := current.relocateDeclarations(ops[i+1:], i+1); err != nil {
			return nil, starts, err
		}
	}
	if err := m.validate(edited); err != nil {
		return nil, starts, err
	}
	return edited.result(m.Source.Name()), starts, nil
}

// needsSequential reports whether a request is not a pure set-value batch.
// Pure set-value requests still use applyBatch; mixed requests use segments.
func needsSequential(ops []Operation) bool {
	if len(ops) == 1 {
		return false
	}
	for _, op := range ops {
		if op.Kind != OpSetValue {
			return true
		}
	}
	return false
}

func applyBatch(m Model, ops []Operation) (*Result, error) {
	splices := make([]splice, 0, len(ops))
	for i, op := range ops {
		next, err := m.splicesFor(i, op)
		if err != nil {
			return nil, err
		}
		splices = append(splices, next...)
	}
	edited := unedited(m)
	if err := m.rewrite(edited, splices); err != nil {
		return nil, err
	}
	if err := m.validate(edited); err != nil {
		return nil, err
	}
	return edited.result(m.Source.Name()), nil
}

// rewrite applies splices to the documents they address, the edited one and the
// others, adding each result to out; overlapping splices in one document refuse.
func (m Model) rewrite(out rewrites, splices []splice) error {
	m.places.rewrote(m, splices)
	for _, name := range spliceDocuments(m.Source.Name(), splices) {
		doc, ok := m.inDocument(name)
		if !ok {
			return &Error{Failure: FailureReferencedElsewhere, OperationIndex: -1,
				Message: "the edit reaches " + name + ", which it cannot rewrite"}
		}
		var own []splice
		for _, sp := range splices {
			if sp.document(m.Source.Name()) == name {
				own = append(own, sp)
			}
		}
		if err := checkOverlap(own); err != nil {
			return err
		}
		r := out[name]
		if r == nil {
			r = &rewrite{}
			out[name] = r
		}
		r.content = doc.splice(own)
		for _, sp := range own {
			r.applied = append(r.applied, Applied{
				OperationIndex: sp.opIndex,
				Target:         sp.target,
				Span:           sp.span,
				OldText:        doc.Source.Text(sp.span),
				NewText:        sp.text,
			})
		}
	}
	return nil
}

// spliceDocuments names the documents splices address, own first and the rest in
// name order.
func spliceDocuments(own string, splices []splice) []string {
	seen := map[string]bool{}
	var others []string
	for _, sp := range splices {
		name := sp.document(own)
		if !seen[name] {
			seen[name] = true
			if name != own {
				others = append(others, name)
			}
		}
	}
	sort.Strings(others)
	if seen[own] {
		return append([]string{own}, others...)
	}
	return others
}

// reparseModel is the state the later operations locate their targets in: every
// rewritten document parsed and indexed, and not analyzed — an edit is judged by
// the original's diagnostics and the returned notation's, which validate takes.
func reparseModel(base Model, edited rewrites) Model {
	others := map[string]Document{}
	for _, name := range edited.names(base.Source.Name())[1:] {
		original, _ := base.Other(name)
		sf := source.NewWithKind(name, edited[name].content, original.Source.Kind())
		p := parser.New(sf)
		base.reindex.analyzedIn(sf, p.ParseFile())
		others[name] = Document{Source: sf, ParseDiags: p.Diagnostics}
	}
	sf := source.NewWithKind(base.Source.Name(), edited[base.Source.Name()].content, base.Source.Kind())
	p := parser.New(sf)
	root := p.ParseFile()
	idx := base.reindex.analyzedIn(sf, root)
	other := base.Other
	if len(others) > 0 {
		other = func(name string) (Document, bool) {
			if doc, ok := others[name]; ok {
				return doc, true
			}
			return base.Other(name)
		}
	}
	return Model{
		Source: sf, Root: root, Index: idx,
		ParseDiags: p.Diagnostics,
		NewIndex:   base.NewIndex, Indexed: base.Indexed, Analysis: base.Analysis, Other: other, Documents: base.Documents, reindex: base.reindex,
		deferred: base.deferred, places: base.places,
		tokens: new(modelTokenCache),
	}
}

// splice is one byte range of a document's source to replace with text.
type splice struct {
	span    source.Span
	text    string
	opIndex int
	target  string
	// doc names the other document the span is in; empty for the edited one.
	doc string
}

// document names the document the splice rewrites, own being the edited one.
func (sp splice) document(own string) string {
	if sp.doc == "" {
		return own
	}
	return sp.doc
}

// splicesFor turns one operation into the byte ranges it rewrites. A rename, a
// cascading delete and a move reach more than one span; every other operation
// reaches one.
func (m Model) splicesFor(i int, op Operation) ([]splice, error) {
	if op.Kind == OpMove {
		return m.moveSplices(i, op)
	}
	if op.Kind == OpExtractDefinition || op.Kind == OpInlineDefinition {
		if op.Declaration.Len > 0 {
			return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
				Message: "only a layout operation reaches its element by declaration; name the target"}
		}
		return m.refactorSplices(i, op)
	}
	if op.Kind == OpAddMember {
		in, doc, err := m.ownerModel(i, op)
		if err != nil {
			return nil, err
		}
		sp, err := in.addMemberSplice(i, op)
		if err != nil {
			return nil, err
		}
		sp.doc = doc
		return []splice{sp}, nil
	}
	if op.Kind == OpAddConnection {
		in, doc, err := m.ownerModel(i, op)
		if err != nil {
			return nil, err
		}
		sp, err := in.addConnectionSplice(i, op)
		if err != nil {
			return nil, err
		}
		sp.doc = doc
		return []splice{sp}, nil
	}
	if op.Kind == OpAddSatisfy {
		sp, err := m.addSatisfySplice(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpAddRequirementConstraint {
		sp, err := m.addRequirementConstraintSplice(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpAddTransition {
		in, doc, err := m.ownerModel(i, op)
		if err != nil {
			return nil, err
		}
		sp, err := in.addTransitionSplice(i, op)
		if err != nil {
			return nil, err
		}
		sp.doc = doc
		return []splice{sp}, nil
	}
	if op.Kind == OpAddVerify {
		sp, err := m.addVerifySplice(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpAddMetadata {
		sp, err := m.addMetadataSplice(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpSetAnnotationValue {
		sp, err := m.setAnnotationValueSplice(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpAddMetadataPrefix {
		sp, err := m.addMetadataPrefixSplice(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpAddSequence {
		sp, err := m.addSequenceSplice(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpAddImport {
		sp, err := m.addImportSplice(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpAddDocumentation {
		sp, err := m.addDocumentationSplice(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpAddComment || op.Kind == OpAddNote {
		add := m.addCommentSplice
		if op.Kind == OpAddNote {
			add = m.addNoteSplice
		}
		sp, err := add(i, op)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	}
	if op.Kind == OpSetLayout {
		return m.layoutSplices(i, op)
	}
	if op.Declaration.Len > 0 && m.located == nil {
		return nil, &Error{Failure: FailureInvalidValue, OperationIndex: i,
			Message: "only a layout operation reaches its element by declaration; name the target"}
	}
	if op.Kind == OpDelete {
		deletes, err := m.deleteSplices(i, op)
		if err != nil {
			return nil, err
		}
		if len(deletes) == 0 {
			return nil, &Error{Failure: FailureResultInvalid, OperationIndex: i,
				Message: "delete selected no declaration"}
		}
		return deletes, nil
	}
	sym, err := m.renameable(i, op)
	if err != nil {
		return nil, err
	}
	switch op.Kind {
	case OpSetValue:
		sp, err := m.valueSplice(i, op, sym)
		if err != nil {
			return nil, err
		}
		return []splice{sp}, nil
	case OpRename:
		return m.renameSplices(i, op, sym)
	default:
		return nil, &Error{
			Failure:        FailureResultInvalid,
			OperationIndex: i,
			Message:        fmt.Sprintf("unknown edit operation kind %d", op.Kind),
		}
	}
}

// splice rewrites the source, applying the ranges right-to-left so that each
// offset still names the bytes the parse of the original found there.
func (m Model) splice(splices []splice) []byte {
	ordered := make([]splice, len(splices))
	copy(ordered, splices)
	sort.SliceStable(ordered, func(a, b int) bool {
		if ordered[a].span.Offset != ordered[b].span.Offset {
			return ordered[a].span.Offset > ordered[b].span.Offset
		}
		// At one insertion point, apply later requests first so the result
		// retains request order.
		return ordered[a].opIndex > ordered[b].opIndex
	})

	src := m.Source.Bytes()
	out := make([]byte, len(src))
	copy(out, src)
	for _, sp := range ordered {
		edited := make([]byte, 0, len(out)-sp.span.Len+len(sp.text))
		edited = append(edited, out[:sp.span.Offset]...)
		edited = append(edited, sp.text...)
		edited = append(edited, out[sp.span.End():]...)
		out = edited
	}
	return out
}

// rebaseDeclarations moves the start of each later operation's Declaration,
// numbered from first, past the bytes splices insert or remove before it. A
// declaration a replacement covers is gone, so the operation is refused.
func (m Model) rebaseDeclarations(later []Operation, first int, splices []splice) error {
	for j := range later {
		decl := later[j].Declaration
		if decl.Len == 0 {
			continue
		}
		shift := 0
		for _, sp := range splices {
			switch {
			case sp.document(m.Source.Name()) != m.declarationDoc(later[j]):
				// Another document's bytes.
			case sp.span.End() <= decl.Offset:
				shift += len(sp.text) - sp.span.Len
			case sp.span.Offset <= decl.Offset:
				return m.declarationGone(first+j, later[j])
			}
		}
		later[j].Declaration.Offset += shift
	}
	return nil
}

// relocateDeclarations reads each later operation's Declaration afresh from the
// reparsed source, where its extent may have changed but its start has not.
func (m Model) relocateDeclarations(later []Operation, first int) error {
	for j := range later {
		decl := later[j].Declaration
		if decl.Len == 0 {
			continue
		}
		root, err := m.declarationRoot(first+j, later[j])
		if err != nil {
			return err
		}
		sym := root.DeclaredFrom(decl.Offset)
		if sym == nil {
			return m.declarationGone(first+j, later[j])
		}
		later[j].Declaration = sym.DeclSpan
	}
	return nil
}

func (m Model) declarationGone(i int, op Operation) error {
	return &Error{Failure: FailureUnknownTarget, OperationIndex: i,
		Message: fmt.Sprintf("an earlier operation rewrote the declaration at %s; nothing is declared there now", m.at(op))}
}

// checkOverlap refuses edits covering the same non-empty source bytes; an
// insertion at the first byte of another edit precedes it and is no overlap.
func checkOverlap(splices []splice) error {
	ordered := make([]splice, len(splices))
	copy(ordered, splices)
	sort.SliceStable(ordered, func(a, b int) bool {
		if ordered[a].span.Offset != ordered[b].span.Offset {
			return ordered[a].span.Offset < ordered[b].span.Offset
		}
		return ordered[a].span.Len == 0 && ordered[b].span.Len > 0
	})
	for i := 1; i < len(ordered); i++ {
		prev, cur := ordered[i-1], ordered[i]
		if cur.span.Offset < prev.span.End() && (cur.span.Len > 0 || prev.span.Len > 0) {
			return &Error{
				Failure:        FailureOverlappingEdits,
				OperationIndex: cur.opIndex,
				Message: fmt.Sprintf("edits to %s and %s cover the same source bytes",
					prev.target, cur.target),
			}
		}
	}
	return nil
}
