package grpc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// The properties SetElementProperty sets.
const (
	elementPropertyName          = "declaredName"
	elementPropertyValue         = "value"
	elementPropertyDocumentation = "documentation"
)

// EditElements makes a transaction of element changes on a cached model, all or none.
// A check caches nothing; a commit caches the edited model under the hash it answers.
func (s *Service) EditElements(ctx context.Context, req *pb.EditElementsRequest) (*pb.EditElementsResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityElementEdits); err != nil {
		return nil, err
	}
	if err := s.elementChangesError(req); err != nil {
		return nil, err
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound,
			"model %s is no longer cached: parse it again before editing it", req.ModelHash)
	}
	documents := s.capabilities.has(CapabilityEditDocuments)
	if !documents && len(cached.Documents) != 1 {
		return nil, statusErrorf(connect.CodeFailedPrecondition,
			"the model has %d documents, and this service edits one alone: it lacks the %s capability",
			len(cached.Documents), CapabilityEditDocuments)
	}
	if err := acceptsDocuments(cached, req.AcceptDocuments); err != nil {
		return nil, err
	}

	tx := newElementTransaction(cached)
	for i, change := range req.Changes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := tx.lower(i, change); err != nil {
			var refusal *edit.Error
			if errors.As(err, &refusal) {
				return s.elementEditRefusal(refusal, cached.Primary().Source), nil
			}
			return nil, err
		}
	}
	edited, resp, err := s.applyElementChanges(ctx, cached, tx)
	if err != nil || resp.Error != "" {
		return resp, err
	}
	if !documents {
		for _, applied := range resp.TextEdits {
			applied.Document = ""
		}
	}
	resp.Removed = tx.removed
	resp.Created = tx.createdElements(edited.model)
	resp.Findings = s.modelDiagnostics(edited.model)
	if req.Check {
		return resp, nil
	}
	current := s.cache.Add(edited.hash, edited.model)
	resp.ModelHash = edited.hash
	resp.Documents = changedDocuments(cached, current)
	if len(cached.Documents) == 1 && len(resp.Documents) == 1 {
		resp.Content = resp.Documents[0].Content
	}
	if !documents {
		resp.Documents = nil
	}
	return resp, nil
}

// elementChangesError is the argument error of a transaction, or nil: a change
// that states nothing, or states what no change can be made of.
func (s *Service) elementChangesError(req *pb.EditElementsRequest) error {
	if req.ModelHash == "" {
		return statusError(connect.CodeInvalidArgument, "model_hash is required")
	}
	if len(req.Changes) == 0 {
		return statusError(connect.CodeInvalidArgument, "changes is required: state at least one change")
	}
	handles := make(map[string]bool)
	var creates []*pb.EditOperation
	for i, change := range req.Changes {
		switch c := change.GetChange().(type) {
		case *pb.ElementChange_Set:
			if err := elementRefError(i, "set.element", c.Set.GetElement(), handles); err != nil {
				return err
			}
			switch c.Set.GetProperty() {
			case elementPropertyName, elementPropertyValue, elementPropertyDocumentation:
			default:
				return statusErrorf(connect.CodeInvalidArgument,
					"changes[%d].set.property %q cannot be set: the properties set are %s, %s and %s",
					i, c.Set.GetProperty(), elementPropertyName, elementPropertyValue, elementPropertyDocumentation)
			}
		case *pb.ElementChange_Create:
			create := c.Create
			if create.GetMember() == nil {
				return statusErrorf(connect.CodeInvalidArgument, "changes[%d].create.member is required: it states the element", i)
			}
			if create.GetMember().GetOwner() != "" {
				return statusErrorf(connect.CodeInvalidArgument,
					"changes[%d].create.member.owner must be unset: create.owner names the owner", i)
			}
			if create.GetOwner() != nil {
				if create.GetDocument() != "" {
					return statusErrorf(connect.CodeInvalidArgument,
						"changes[%d].create.document must be unset with an owner: the element is created in its owner's document", i)
				}
				if err := elementRefError(i, "create.owner", create.GetOwner(), handles); err != nil {
					return err
				}
			}
			if handle := create.GetHandle(); handle != "" {
				if handles[handle] {
					return statusErrorf(connect.CodeInvalidArgument,
						"changes[%d].create.handle %q is already the handle of an earlier change", i, handle)
				}
				handles[handle] = true
			}
			creates = append(creates, &pb.EditOperation{Operation: &pb.EditOperation_AddMember{AddMember: create.GetMember()}})
		case *pb.ElementChange_Remove:
			if err := elementRefError(i, "remove.element", c.Remove.GetElement(), handles); err != nil {
				return err
			}
		default:
			return statusErrorf(connect.CodeInvalidArgument, "changes[%d] states no change: set, create or remove is required", i)
		}
	}
	return s.requireEditCapabilities(creates)
}

// elementRefError is the argument error of a reference, or nil: it must name an
// element, and a handle must be one an earlier change created under.
func elementRefError(i int, field string, ref *pb.EditElementRef, handles map[string]bool) error {
	switch r := ref.GetRef().(type) {
	case *pb.EditElementRef_QualifiedName:
		if r.QualifiedName != "" {
			return nil
		}
	case *pb.EditElementRef_ElementId:
		if r.ElementId != "" {
			return nil
		}
	case *pb.EditElementRef_Created:
		if !handles[r.Created] {
			return statusErrorf(connect.CodeInvalidArgument,
				"changes[%d].%s.created %q is not the handle of an earlier create of this transaction", i, field, r.Created)
		}
		return nil
	}
	return statusErrorf(connect.CodeInvalidArgument,
		"changes[%d].%s is required: name the element by qualified_name, element_id or created", i, field)
}

// elementTransaction lowers the changes of one transaction to source edits. An element is looked up in
// the model as parsed, then the renames and removals made since are applied to its name chain.
type elementTransaction struct {
	model *CachedModel
	own   map[string]bool
	// What the changes so far did to the names of the parsed model, in order.
	moves []elementMove
	// The chain and document of each created element still in the model, by handle.
	created map[string]*createdElement
	// The created elements in request order, those removed again included.
	order   []*createdElement
	removed []string
	ops     []elementOp
}

// elementMove is a rename of the element at from to the chain to, or its
// removal when to is nil; either carries everything from owns.
type elementMove struct {
	from, to []string
}

type createdElement struct {
	handle string
	// chain is nil for an element declaring no name; owner is its owner's chain.
	chain []string
	owner []string
	doc   string
	gone  bool
}

// elementOp is the source edit of one change and the document it is made in.
type elementOp struct {
	change int
	doc    string
	op     edit.Operation
}

func newElementTransaction(model *CachedModel) *elementTransaction {
	tx := &elementTransaction{model: model, own: make(map[string]bool, len(model.Documents)), created: make(map[string]*createdElement)}
	for _, doc := range model.Documents {
		tx.own[doc.Source.Name()] = true
	}
	return tx
}

// lower adds the source edit of change i, or refuses it with an *edit.Error.
func (tx *elementTransaction) lower(i int, change *pb.ElementChange) error {
	switch c := change.GetChange().(type) {
	case *pb.ElementChange_Set:
		chain, doc, _, err := tx.element(i, c.Set.GetElement())
		if err != nil {
			return err
		}
		target := source.QualifiedNameOf(chain)
		switch c.Set.GetProperty() {
		case elementPropertyName:
			tx.add(i, doc, edit.Rename(target, c.Set.GetValue()))
			renamed := append(slices.Clone(chain[:len(chain)-1]), declaredName(c.Set.GetValue()))
			tx.move(elementMove{from: chain, to: renamed})
		case elementPropertyValue:
			tx.add(i, doc, edit.SetValue(target, c.Set.GetValue()))
		case elementPropertyDocumentation:
			documentation := edit.AddDocumentation(target, c.Set.GetValue())
			documentation.ReplaceDoc = true
			tx.add(i, doc, documentation)
		}
	case *pb.ElementChange_Create:
		return tx.create(i, c.Create)
	case *pb.ElementChange_Remove:
		chain, doc, id, err := tx.element(i, c.Remove.GetElement())
		if err != nil {
			return err
		}
		tx.add(i, doc, edit.Delete(source.QualifiedNameOf(chain), false))
		if id != "" {
			tx.removed = append(tx.removed, id)
		}
		tx.move(elementMove{from: chain})
	}
	return nil
}

// create adds the source edit declaring an element in its owner, or in the root
// of the document the change names.
func (tx *elementTransaction) create(i int, create *pb.CreateElement) error {
	var owner []string
	doc := create.GetDocument()
	switch {
	case create.GetOwner() != nil:
		var err error
		if owner, doc, _, err = tx.element(i, create.GetOwner()); err != nil {
			return err
		}
	case doc == "" && len(tx.model.Documents) == 1:
		doc = tx.model.Primary().Source.Name()
	case doc == "":
		return statusErrorf(connect.CodeInvalidArgument,
			"changes[%d].create.document is required: the model has %d documents, and an element without an owner is created in the root of one",
			i, len(tx.model.Documents))
	case !tx.own[doc]:
		return statusErrorf(connect.CodeInvalidArgument, "changes[%d].create.document %q is not one of the model's", i, doc)
	}
	member := create.GetMember()
	tx.add(i, doc, addMemberOperation(source.QualifiedNameOf(owner), member))
	element := &createdElement{handle: create.GetHandle(), doc: doc, owner: slices.Clone(owner)}
	if member.GetName() != "" {
		element.chain = append(slices.Clone(owner), declaredName(member.GetName()))
	}
	tx.order = append(tx.order, element)
	if element.handle != "" {
		tx.created[element.handle] = element
	}
	return nil
}

func (tx *elementTransaction) add(change int, doc string, op edit.Operation) {
	tx.ops = append(tx.ops, elementOp{change: change, doc: doc, op: op})
}

// move records a rename or removal, and follows it in the created elements.
func (tx *elementTransaction) move(m elementMove) {
	tx.moves = append(tx.moves, m)
	for _, element := range tx.order {
		if element.gone {
			continue
		}
		if len(element.owner) > 0 {
			element.owner, element.gone = m.apply(element.owner)
		}
		if !element.gone && element.chain != nil {
			element.chain, element.gone = m.apply(element.chain)
		}
		if element.gone {
			delete(tx.created, element.handle)
		}
	}
}

// apply is chain after the move, and whether the move removed its element.
func (m elementMove) apply(chain []string) ([]string, bool) {
	if len(chain) < len(m.from) || !slices.Equal(chain[:len(m.from)], m.from) {
		return chain, false
	}
	if m.to == nil {
		return nil, true
	}
	return append(slices.Clone(m.to), chain[len(m.from):]...), false
}

// declaredName is the name a declared-name token states: a quoted name without
// its quotes, anything else as written.
func declaredName(written string) string {
	if names, ok := source.QualifiedNameSegments(written); ok && len(names) == 1 {
		return names[0]
	}
	return written
}

// element is the name chain a reference's element has by now, the document declaring it,
// and the id the parsed model reports it under ("" for one the transaction created).
func (tx *elementTransaction) element(i int, ref *pb.EditElementRef) (chain []string, doc, id string, err error) {
	var syms []*symbols.Symbol
	var stated string
	switch r := ref.GetRef().(type) {
	case *pb.EditElementRef_Created:
		element, ok := tx.created[r.Created]
		switch {
		case !ok:
			return nil, "", "", elementRefusal(i, edit.FailureUnknownTarget,
				"the element created as %q was removed by an earlier change of this transaction", r.Created)
		case element.chain == nil:
			return nil, "", "", elementRefusal(i, edit.FailureNotNamed,
				"the element created as %q declares no name, so no later change can name it", r.Created)
		}
		return element.chain, element.doc, "", nil
	case *pb.EditElementRef_QualifiedName:
		stated, syms = r.QualifiedName, tx.model.ResolveQualifiedName(r.QualifiedName)
	case *pb.EditElementRef_ElementId:
		stated, syms = r.ElementId, tx.model.LookupElementID(r.ElementId)
	}
	switch len(syms) {
	case 0:
		return nil, "", "", elementRefusal(i, edit.FailureUnknownTarget, "no element %q in the model", stated)
	case 1:
	default:
		return nil, "", "", elementRefusal(i, edit.FailureAmbiguousTarget, "%q names %d elements of the model", stated, len(syms))
	}
	sym := syms[0]
	if !tx.own[sym.DocName] {
		return nil, "", "", elementRefusal(i, edit.FailureUnknownTarget,
			"%q is declared in %s, not in a document of this model", stated, sym.DocName)
	}
	if sym.Name == "" {
		return nil, "", "", elementRefusal(i, edit.FailureNotNamed,
			"%q declares no name, and an element is edited by the name the notation gives it", stated)
	}
	chain = symbols.NameChain(sym)
	for _, m := range tx.moves {
		var gone bool
		if chain, gone = m.apply(chain); gone {
			return nil, "", "", elementRefusal(i, edit.FailureUnknownTarget,
				"%q was removed by an earlier change of this transaction", stated)
		}
	}
	sc := tx.model.SymbolContext()
	unlock := sc.Lock()
	id = sc.Identity(sym)
	unlock()
	return chain, sym.DocName, id, nil
}

func elementRefusal(i int, failure edit.Failure, format string, args ...any) *edit.Error {
	return &edit.Error{Failure: failure, OperationIndex: i, Message: fmt.Sprintf(format, args...)}
}

// createdElements reports the created elements the transaction left in edited.
func (tx *elementTransaction) createdElements(edited *CachedModel) []*pb.CreatedElement {
	var out []*pb.CreatedElement
	for _, element := range tx.order {
		if element.gone {
			continue
		}
		created := &pb.CreatedElement{Handle: element.handle}
		if element.chain != nil {
			// A member written as a reference (`perform P::run`) declares no element of that name.
			name := source.QualifiedNameOf(element.chain)
			if syms := edited.ResolveQualifiedName(name); len(syms) == 1 {
				created.QualifiedName = name
				sc := edited.SymbolContext()
				unlock := sc.Lock()
				created.ElementId = sc.Identity(syms[0])
				unlock()
			}
		}
		out = append(out, created)
	}
	return out
}

// parsedEdit is a model the transaction's edits made, parsed but not cached.
type parsedEdit struct {
	hash  string
	model *CachedModel
}

// applyElementChanges makes the source edits in order, one document run at a time, re-parsing between runs.
// The response carries the text edits, or the refusal when the model refuses a change.
func (s *Service) applyElementChanges(ctx context.Context, cached *CachedModel, tx *elementTransaction) (parsedEdit, *pb.EditElementsResponse, error) {
	resp := &pb.EditElementsResponse{}
	current := parsedEdit{model: cached}
	for start := 0; start < len(tx.ops); {
		// A value set twice is two runs: one run reads every value from the text it started with.
		end := start + 1
		valued := map[string]bool{}
		if tx.ops[start].op.Kind == edit.OpSetValue {
			valued[tx.ops[start].op.Target] = true
		}
		for end < len(tx.ops) && tx.ops[end].doc == tx.ops[start].doc {
			if op := tx.ops[end].op; op.Kind == edit.OpSetValue {
				if valued[op.Target] {
					break
				}
				valued[op.Target] = true
			}
			end++
		}
		run := tx.ops[start:end]
		start = end
		doc, err := editedDocument(current.model, run[0].doc)
		if err != nil {
			return parsedEdit{}, nil, err
		}
		ops := make([]edit.Operation, len(run))
		for j, op := range run {
			ops[j] = op.op
		}
		result, err := edit.Apply(s.editModel(ctx, current.model, doc), ops)
		if gone := ctx.Err(); gone != nil {
			return parsedEdit{}, nil, gone
		}
		var refusal *edit.Error
		switch {
		case errors.As(err, &refusal):
			at := *refusal
			if at.OperationIndex >= 0 && at.OperationIndex < len(run) {
				at.OperationIndex = run[at.OperationIndex].change
			} else {
				at.OperationIndex = -1
			}
			return parsedEdit{}, s.elementEditRefusal(&at, doc.Source), nil
		case err != nil:
			return parsedEdit{}, nil, statusErrorf(connect.CodeInternal, "edit elements: %v", err)
		}
		resp.TextEdits = append(resp.TextEdits, elementTextEdits(result.Applied, doc.Source.Name(), run)...)
		for _, other := range result.Others {
			resp.TextEdits = append(resp.TextEdits, elementTextEdits(other.Applied, other.Name, run)...)
		}
		inputs, byName := modelInputs(current.model)
		replaceEdited(inputs, byName, doc.Source.Name(), result)
		hash, model, err := s.parseModelKeeping(ctx, inputs, cached.Mode, true, false)
		if gone := callerGone(ctx, err); gone != nil {
			return parsedEdit{}, nil, gone
		}
		if err != nil {
			return parsedEdit{}, nil, err
		}
		current = parsedEdit{hash: hash, model: model}
	}
	// Each run was validated in its own document; the model as a whole is
	// refused for an error a run raised in another.
	after := s.modelDiagnostics(current.model)
	if problems := addedErrors(diagnosticErrorCounts(s.modelDiagnostics(cached)), after); len(problems) > 0 {
		return parsedEdit{}, &pb.EditElementsResponse{
			Error:       "the changes make the model invalid: " + strings.Join(problems, "; "),
			Failure:     pb.EditFailure_EDIT_FAILURE_RESULT_INVALID,
			ChangeIndex: -1,
			Diagnostics: after,
		}, nil
	}
	return current, resp, nil
}

// elementTextEdits reports what a run's edits replaced in one document, each
// under the index of the change it was lowered from.
func elementTextEdits(applied []edit.Applied, document string, run []elementOp) []*pb.AppliedEdit {
	out := appliedToProto(applied, document)
	for j, a := range applied {
		if a.OperationIndex >= 0 && a.OperationIndex < len(run) {
			out[j].OperationIndex = int32Clamp(run[a.OperationIndex].change)
		}
	}
	return out
}

// elementEditRefusal reports a refused transaction, as editRefusal reports a
// refused edit; refusal.OperationIndex is the index of the refused change.
func (s *Service) elementEditRefusal(refusal *edit.Error, sf *source.SourceFile) *pb.EditElementsResponse {
	_, referrers := sortedReferrers(refusal)
	resp := &pb.EditElementsResponse{
		Error:       refusal.Message,
		Failure:     editFailureToProto(refusal.Failure),
		ChangeIndex: int32Clamp(refusal.OperationIndex),
		Referrers:   referrers,
	}
	diagnosed := refusal.Diagnosed
	if diagnosed == nil {
		diagnosed = sf
	}
	for _, diag := range refusal.Diagnostics {
		resp.Diagnostics = append(resp.Diagnostics, DiagnosticToProto(diag, diagnosed))
	}
	s.filterDiagnosticCapabilities(resp.Diagnostics)
	if !s.capabilities.has(CapabilityEditDocuments) {
		resp.Referrers = nil
	}
	return resp
}
