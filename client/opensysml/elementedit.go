package opensysml

import (
	"context"
	"strconv"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// ElementTarget names an element an ElementEdit changes: an element of the model,
// or one the edit created.
type ElementTarget struct {
	ref *pb.EditElementRef
}

// ElementNamed names an element of the model by its qualified name.
func ElementNamed(qualifiedName string) ElementTarget {
	return ElementTarget{&pb.EditElementRef{Ref: &pb.EditElementRef_QualifiedName{QualifiedName: qualifiedName}}}
}

// ElementWithID names an element of the model by the id the service reported it under (Symbol.ID).
func ElementWithID(id string) ElementTarget {
	return ElementTarget{&pb.EditElementRef{Ref: &pb.EditElementRef_ElementId{ElementId: id}}}
}

// The properties ElementEdit.Set sets.
const (
	// ElementPropertyDeclaredName renames the element and respells every reference to it.
	ElementPropertyDeclaredName = "declaredName"
	// ElementPropertyValue sets a feature's value expression, in notation.
	ElementPropertyValue = "value"
	// ElementPropertyDocumentation gives the element a documentation of this plain text.
	ElementPropertyDocumentation = "documentation"
)

// ElementEdit collects a transaction of element changes on a model; it is not safe for concurrent use.
// An element stays named as the model the transaction began on names it, whatever was renamed since.
type ElementEdit struct {
	c       *client
	hash    string
	err     error
	changes []*pb.ElementChange
	// The members created, for the capabilities stating them needs.
	members []Edit
	created int
}

// ElementEditReport is what a Check or a Commit of an ElementEdit answers.
type ElementEditReport struct {
	// TextEdits is the text each change replaced; Index is the change's
	// position in the transaction.
	TextEdits []AppliedEdit
	// Created are the elements the transaction created, in the order it did.
	Created []CreatedElement
	// Removed are the ids of the elements the transaction removed.
	Removed []string
	// Findings is every diagnostic of the edited model.
	Findings []Diagnostic
	// Documents is the notation of every document the commit rewrote, and of the one
	// document of a model either way; ModelHash is its hash. Both are empty for a Check.
	Documents []EditedDocument
	ModelHash string
}

// CreatedElement is one element a transaction created: the id and qualified
// name the edited model reports it under, the name empty for an unnamed element and both for a change that declared none.
type CreatedElement struct {
	ID            string
	QualifiedName string
}

// ElementEditError is a transaction the model refused: nothing was changed.
type ElementEditError struct {
	EditError
	// Change is the position in the transaction of the change refused, or -1
	// when the transaction was refused as a whole.
	Change int
}

// EditElements begins a transaction of element changes on the model
// (element_edits capability). Nothing is sent until Check or Commit.
func (c *client) EditElements(model *Model) *ElementEdit {
	hash, err := modelHash(model)
	return &ElementEdit{c: c, hash: hash, err: err}
}

// Set sets a property of an element: ElementPropertyDeclaredName, ElementPropertyValue or
// ElementPropertyDocumentation.
func (e *ElementEdit) Set(element ElementTarget, property, value string) {
	e.changes = append(e.changes, &pb.ElementChange{Change: &pb.ElementChange_Set{
		Set: &pb.SetElementProperty{Element: element.ref, Property: property, Value: value},
	}})
}

// Create creates the element member states, owned by owner, and answers the
// name later changes of this transaction know it by. member.Owner is not read.
func (e *ElementEdit) Create(owner ElementTarget, member AddMember) ElementTarget {
	return e.create(&pb.CreateElement{Owner: owner.ref}, member)
}

// CreateIn is Create in the declaration of owner that document holds, for a
// package several documents declare.
func (e *ElementEdit) CreateIn(owner ElementTarget, document string, member AddMember) ElementTarget {
	return e.create(&pb.CreateElement{Owner: owner.ref, Document: document}, member)
}

// CreateRoot creates the element member states in the root of a document,
// named as the parse named it; "" is the one document of a single-document model.
func (e *ElementEdit) CreateRoot(document string, member AddMember) ElementTarget {
	return e.create(&pb.CreateElement{Document: document}, member)
}

func (e *ElementEdit) create(create *pb.CreateElement, member AddMember) ElementTarget {
	e.created++
	create.Handle = "created" + strconv.Itoa(e.created)
	member.Owner = ""
	e.members = append(e.members, member)
	create.Member = addMemberToProto(member)
	e.changes = append(e.changes, &pb.ElementChange{Change: &pb.ElementChange_Create{Create: create}})
	return ElementTarget{&pb.EditElementRef{Ref: &pb.EditElementRef_Created{Created: create.Handle}}}
}

// Remove removes an element with everything it owns. What refers to it from outside is removed or
// rewritten by another change of the transaction, before this one or after: there is no cascade.
func (e *ElementEdit) Remove(element ElementTarget) {
	e.changes = append(e.changes, &pb.ElementChange{Change: &pb.ElementChange_Remove{
		Remove: &pb.RemoveElement{Element: element.ref},
	}})
}

// Pending is the number of changes collected and not yet committed or aborted.
func (e *ElementEdit) Pending() int { return len(e.changes) }

// Check reports what committing the collected changes would do and changes nothing.
// A transaction the model would refuse is an *ElementEditError.
func (e *ElementEdit) Check(ctx context.Context) (*ElementEditReport, error) {
	return e.send(ctx, true)
}

// Commit makes the collected changes, all or none, and moves the edit to the committed model.
// On an *ElementEditError nothing was changed and the changes stay collected.
func (e *ElementEdit) Commit(ctx context.Context) (*ElementEditReport, error) {
	report, err := e.send(ctx, false)
	if err != nil {
		return nil, err
	}
	e.hash = report.ModelHash
	e.Abort()
	return report, nil
}

// Abort drops the collected changes; the elements they created are gone, and
// the references Create answered for them name nothing.
func (e *ElementEdit) Abort() {
	e.changes, e.members = nil, nil
}

func (e *ElementEdit) send(ctx context.Context, check bool) (*ElementEditReport, error) {
	if e.err != nil {
		return nil, e.err
	}
	done, err := e.c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	// The notation is read from Documents, which only a service with the
	// edit_documents capability answers.
	needed := append(requiredCapabilities(e.members), CapabilityElementEdits, CapabilityEditDocuments)
	if err := e.c.requireCapabilities(ctx, needed...); err != nil {
		return nil, err
	}
	resp, err := e.c.caller.editElements(ctx, &pb.EditElementsRequest{
		ModelHash: e.hash, Changes: e.changes, Check: check, AcceptDocuments: true,
	})
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &ElementEditError{
			EditError: EditError{
				FailureError: FailureError{Op: "EditElements", Message: resp.Error, Diagnostics: diagnosticsFromProto(resp.Diagnostics)},
				Failure:      EditFailure(resp.Failure),
				Referrers:    referrersFromProto(resp.Referrers),
			},
			Change: int(resp.ChangeIndex),
		}
	}
	report := &ElementEditReport{
		TextEdits: appliedFromProto(resp.TextEdits),
		Removed:   append([]string(nil), resp.Removed...),
		Findings:  diagnosticsFromProto(resp.Findings),
		ModelHash: resp.ModelHash,
	}
	for _, created := range resp.Created {
		report.Created = append(report.Created, CreatedElement{ID: created.ElementId, QualifiedName: created.QualifiedName})
	}
	for _, doc := range resp.Documents {
		report.Documents = append(report.Documents, EditedDocument{Name: doc.Name, Content: doc.Content})
	}
	return report, nil
}
