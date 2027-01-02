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

	tx, err := newElementTransaction(ctx, s, cached)
	if err != nil {
		return nil, statusErrorf(connect.CodeInternal, "edit elements: %v", err)
	}
	resp, err := s.applyElementChanges(ctx, tx, req.Changes)
	if err != nil || resp.Error != "" {
		return resp, err
	}
	edited := tx.current
	if !documents {
		for _, applied := range resp.TextEdits {
			applied.Document = ""
		}
	}
	resp.Removed = tx.removed
	resp.Created = tx.createdElements()
	resp.Findings = s.modelDiagnostics(edited.model)
	if req.Check {
		return resp, nil
	}
	current := s.cache.Add(edited.hash, edited.model)
	resp.ModelHash = edited.hash
	resp.Documents = changedDocuments(cached, current)
	if len(current.Documents) == 1 {
		// One document is answered whatever the changes left of its text, as ApplyEdits does.
		only := current.Documents[0].Source
		resp.Content = string(only.Bytes())
		resp.Documents = []*pb.EditedDocument{{Name: only.Name(), Content: resp.Content}}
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
	var authored []*pb.EditOperation
	for i, change := range req.Changes {
		switch c := change.GetChange().(type) {
		case *pb.ElementChange_Set:
			if err := elementRefError(i, "set.element", c.Set.GetElement(), handles); err != nil {
				return err
			}
			switch c.Set.GetProperty() {
			case elementPropertyName, elementPropertyValue:
			case elementPropertyDocumentation:
				authored = append(authored, &pb.EditOperation{Operation: &pb.EditOperation_AddDocumentation{AddDocumentation: &pb.AddDocumentationEdit{}}})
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
			authored = append(authored, &pb.EditOperation{Operation: &pb.EditOperation_AddMember{AddMember: create.GetMember()}})
		case *pb.ElementChange_Remove:
			if err := elementRefError(i, "remove.element", c.Remove.GetElement(), handles); err != nil {
				return err
			}
		default:
			return statusErrorf(connect.CodeInvalidArgument, "changes[%d] states no change: set, create or remove is required", i)
		}
	}
	return s.requireEditCapabilities(authored)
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

// elementTransaction makes the changes of one transaction in order, each on the notation the ones
// before it left. An element is followed by where it is declared, not by a name another may take.
type elementTransaction struct {
	svc      *Service
	ctx      context.Context
	original *CachedModel
	own      map[string]bool
	// session makes the changes, in whichever document each edits.
	session *edit.Session
	// current is the model the changes left, parsed once they were all made.
	current parsedEdit
	// edits are what the changes so far replaced in each document, in order.
	edits   map[string][]placeEdits
	created map[string]*createdElement
	// order lists the created elements in request order.
	order   []*createdElement
	removed []string
	text    []*pb.AppliedEdit
}

// elementPlace is where an element was declared once seen of its document's edits were made.
type elementPlace struct {
	doc    string
	offset int
	seen   int
}

// placeEdits are the ranges one change replaced in a document, the last first,
// as offsets into the notation the change found.
type placeEdits struct {
	removal bool
	ranges  []placeEdit
}

type placeEdit struct {
	at, old, new int
}

// createdElement is an element a change created. It is declared within written, ranges of doc once
// seen of its edits were made, and place is where, found when it is first asked for: nil when it declares none.
type createdElement struct {
	handle  string
	doc     string
	written []source.Span
	seen    int
	found   bool
	place   *elementPlace
	// removed is set when a change removed what was written before the element was asked for.
	removed bool
}

func newElementTransaction(ctx context.Context, s *Service, model *CachedModel) (*elementTransaction, error) {
	tx := &elementTransaction{
		svc: s, ctx: ctx, original: model, current: parsedEdit{model: model},
		own:     make(map[string]bool, len(model.Documents)),
		edits:   make(map[string][]placeEdits),
		created: make(map[string]*createdElement),
	}
	for _, doc := range model.Documents {
		tx.own[doc.Source.Name()] = true
	}
	session, err := edit.Begin(s.editModel(ctx, model, model.Primary()))
	if err != nil {
		return nil, err
	}
	tx.session = session
	return tx, nil
}

// follow is where the element at p is declared by now, and whether a change removed it.
func (tx *elementTransaction) follow(p elementPlace) (elementPlace, bool) {
	history := tx.edits[p.doc]
	for _, change := range history[p.seen:] {
		for _, e := range change.ranges {
			switch {
			case p.offset < e.at:
			case p.offset >= e.at+e.old:
				p.offset += e.new - e.old
			case p.offset == e.at && !change.removal:
				// A declaration starting with its name was renamed in place.
			default:
				return p, true
			}
		}
	}
	p.seen = len(history)
	return p, false
}

// place is where a reference's element is declared by now, what the reference states, and its
// id in the parsed model ("" for a created one). Among namesakes, document chooses one.
func (tx *elementTransaction) place(i int, ref *pb.EditElementRef, document string) (place elementPlace, stated, id string, err error) {
	var syms []*symbols.Symbol
	switch r := ref.GetRef().(type) {
	case *pb.EditElementRef_Created:
		element := tx.created[r.Created]
		if err := tx.find(element); err != nil {
			return place, "", "", err
		}
		if element.removed {
			return place, "", "", elementRefusal(i, edit.FailureUnknownTarget,
				"the element created as %q was removed by an earlier change of this transaction", r.Created)
		}
		if element.place == nil {
			return place, "", "", elementRefusal(i, edit.FailureNotNamed,
				"the element created as %q declares no element of its own, so no later change can name it", r.Created)
		}
		place, gone := tx.follow(*element.place)
		if gone {
			return place, "", "", elementRefusal(i, edit.FailureUnknownTarget,
				"the element created as %q was removed by an earlier change of this transaction", r.Created)
		}
		return place, "created " + r.Created, "", tx.declaredIn(i, place, "created "+r.Created, document)
	case *pb.EditElementRef_QualifiedName:
		stated, syms = r.QualifiedName, tx.original.ResolveQualifiedName(r.QualifiedName)
	case *pb.EditElementRef_ElementId:
		stated, syms = r.ElementId, tx.original.LookupElementID(r.ElementId)
	}
	if document != "" && len(syms) > 1 {
		syms = slices.DeleteFunc(slices.Clone(syms), func(sym *symbols.Symbol) bool { return sym.DocName != document })
	}
	switch len(syms) {
	case 0:
		return place, "", "", elementRefusal(i, edit.FailureUnknownTarget, "no element %q in the model", stated)
	case 1:
	default:
		return place, "", "", elementRefusal(i, edit.FailureAmbiguousTarget, "%q names %d elements of the model", stated, len(syms))
	}
	sym := syms[0]
	if !tx.own[sym.DocName] {
		return place, "", "", elementRefusal(i, edit.FailureUnknownTarget,
			"%q is declared in %s, not in a document of this model", stated, sym.DocName)
	}
	place, gone := tx.follow(elementPlace{doc: sym.DocName, offset: sym.DeclSpan.Offset})
	if gone {
		return place, "", "", elementRefusal(i, edit.FailureUnknownTarget,
			"%q was removed by an earlier change of this transaction", stated)
	}
	return place, stated, elementIdentity(tx.original, sym), tx.declaredIn(i, place, stated, document)
}

// declaredIn refuses an element declared in another document than the one a change states.
func (tx *elementTransaction) declaredIn(i int, place elementPlace, stated, document string) error {
	if document != "" && place.doc != document {
		return elementRefusal(i, edit.FailureUnknownTarget, "%q is declared in %s, not in %s as stated", stated, place.doc, document)
	}
	return nil
}

// change makes change i, or refuses it with an *edit.Error.
func (tx *elementTransaction) change(i int, change *pb.ElementChange) error {
	switch c := change.GetChange().(type) {
	case *pb.ElementChange_Set:
		place, stated, _, err := tx.place(i, c.Set.GetElement(), "")
		if err != nil {
			return err
		}
		var op edit.Operation
		switch c.Set.GetProperty() {
		case elementPropertyName:
			op = edit.Rename("", c.Set.GetValue())
		case elementPropertyValue:
			op = edit.SetValue("", c.Set.GetValue())
		case elementPropertyDocumentation:
			op = edit.AddDocumentation("", c.Set.GetValue())
			op.ReplaceDoc = true
		}
		_, err = tx.apply(i, place.doc, place.offset, stated, op, false)
		return err
	case *pb.ElementChange_Create:
		return tx.create(i, c.Create)
	case *pb.ElementChange_Remove:
		place, stated, id, err := tx.place(i, c.Remove.GetElement(), "")
		if err != nil {
			return err
		}
		if _, err := tx.apply(i, place.doc, place.offset, stated, edit.Delete("", false), true); err != nil {
			return err
		}
		if id != "" {
			tx.removed = append(tx.removed, id)
		}
	}
	return nil
}

// create declares an element in its owner, or in the root of the document the change names.
func (tx *elementTransaction) create(i int, create *pb.CreateElement) error {
	doc := create.GetDocument()
	if doc != "" && !tx.own[doc] {
		return statusErrorf(connect.CodeInvalidArgument, "changes[%d].create.document %q is not one of the model's", i, doc)
	}
	at, stated := edit.Unplaced, ""
	switch {
	case create.GetOwner() != nil:
		place, named, _, err := tx.place(i, create.GetOwner(), doc)
		if err != nil {
			return err
		}
		doc, at, stated = place.doc, place.offset, named
	case doc == "" && len(tx.original.Documents) == 1:
		doc = tx.original.Primary().Source.Name()
	case doc == "":
		return statusErrorf(connect.CodeInvalidArgument,
			"changes[%d].create.document is required: the model has %d documents, and an element without an owner is created in the root of one",
			i, len(tx.original.Documents))
	}
	written, err := tx.apply(i, doc, at, stated, addMemberOperation("", create.GetMember()), false)
	if err != nil {
		return err
	}
	element := &createdElement{handle: create.GetHandle(), doc: doc, written: written, seen: len(tx.edits[doc])}
	tx.order = append(tx.order, element)
	if element.handle != "" {
		tx.created[element.handle] = element
	}
	return nil
}

// find has element.place be where the first declaration within the ranges its change wrote starts
// by now: the notation is read as the changes so far left it, and only when an element is asked for.
func (tx *elementTransaction) find(element *createdElement) error {
	if element.found {
		return nil
	}
	idx, err := tx.session.Index()
	if err != nil {
		return err
	}
	content, err := tx.session.Content(element.doc)
	if err != nil {
		return err
	}
	element.found = true
	root := idx.DocumentRoot(element.doc)
	for _, span := range element.written {
		for at := span.Offset; at < span.Offset+span.Len; at++ {
			place, gone := tx.follow(elementPlace{doc: element.doc, offset: at, seen: element.seen})
			if gone || place.offset >= len(content) {
				element.removed = element.removed || gone
				continue
			}
			if at > span.Offset && place.offset > 0 && !strings.ContainsRune(" \t\r\n{", rune(content[place.offset-1])) {
				continue
			}
			if root.DeclaredFrom(place.offset) != nil {
				element.place = &place
				return nil
			}
		}
	}
	return nil
}

// apply makes op for change i on the element declared from at in doc (edit.Unplaced for the document
// itself), and returns the ranges it wrote in doc as offsets into the notation it left.
func (tx *elementTransaction) apply(i int, doc string, at int, stated string, op edit.Operation, removal bool) ([]source.Span, error) {
	results, err := tx.session.Apply(i, doc, at, op)
	if err != nil {
		var refusal *edit.Error
		if errors.As(err, &refusal) && refusal.Failure == edit.FailureUnknownTarget && at != edit.Unplaced {
			return nil, elementRefusal(i, edit.FailureUnknownTarget,
				"%q is no longer declared: an earlier change of this transaction rewrote it", stated)
		}
		return nil, err
	}
	var written []source.Span
	for _, result := range results {
		tx.text = append(tx.text, appliedToProto(result.Applied, result.Name)...)
		ranges := make([]placeEdit, 0, len(result.Applied))
		for _, a := range result.Applied {
			ranges = append(ranges, placeEdit{at: a.Span.Offset, old: a.Span.Len, new: len(a.NewText)})
		}
		slices.SortStableFunc(ranges, func(a, b placeEdit) int { return b.at - a.at })
		tx.edits[result.Name] = append(tx.edits[result.Name], placeEdits{removal: removal, ranges: ranges})
		if result.Name != doc {
			continue
		}
		shift := 0
		for j := len(ranges) - 1; j >= 0; j-- {
			written = append(written, source.Span{Offset: ranges[j].at + shift, Len: ranges[j].new})
			shift += ranges[j].new - ranges[j].old
		}
	}
	return written, nil
}

// finish judges what the changes left, once, and parses the model they made.
func (tx *elementTransaction) finish() error {
	results, err := tx.session.Finish()
	if gone := tx.ctx.Err(); gone != nil {
		return gone
	}
	if err != nil {
		return err
	}
	for _, element := range tx.order {
		if err := tx.find(element); err != nil {
			return err
		}
	}
	inputs, byName := modelInputs(tx.original)
	for _, result := range results {
		inputs[byName[result.Name]].content = string(result.Content)
	}
	hash, model, err := tx.svc.parseModelKeeping(tx.ctx, inputs, tx.original.Mode, true, false)
	if gone := callerGone(tx.ctx, err); gone != nil {
		return gone
	}
	if err != nil {
		return err
	}
	tx.current = parsedEdit{hash: hash, model: model}
	return nil
}

func elementRefusal(i int, failure edit.Failure, format string, args ...any) *edit.Error {
	return &edit.Error{Failure: failure, OperationIndex: i, Message: fmt.Sprintf(format, args...)}
}

// elementIdentity is the id model reports sym under.
func elementIdentity(model *CachedModel, sym *symbols.Symbol) string {
	sc := model.SymbolContext()
	unlock := sc.Lock()
	defer unlock()
	return sc.Identity(sym)
}

// createdElements reports the created elements the transaction left in the model.
func (tx *elementTransaction) createdElements() []*pb.CreatedElement {
	var out []*pb.CreatedElement
	model := tx.current.model
	for _, element := range tx.order {
		created := &pb.CreatedElement{Handle: element.handle}
		if element.removed {
			continue
		}
		if element.place != nil {
			place, gone := tx.follow(*element.place)
			if gone {
				continue
			}
			// A member written as a reference (`perform P::run`) may declare no name of its own: its id names it.
			if sym := model.Index.DocumentRoot(place.doc).DeclaredFrom(place.offset); sym != nil {
				if sym.Name != "" {
					created.QualifiedName = source.QualifiedNameOf(symbols.NameChain(sym))
				}
				created.ElementId = elementIdentity(model, sym)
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

// applyElementChanges makes the changes in order. The response carries the text
// edits, or the refusal when the model refuses a change.
func (s *Service) applyElementChanges(ctx context.Context, tx *elementTransaction, changes []*pb.ElementChange) (*pb.EditElementsResponse, error) {
	refused := func(err error) (*pb.EditElementsResponse, error) {
		var refusal *edit.Error
		if errors.As(err, &refusal) {
			return s.elementEditRefusal(refusal, tx.original.Primary().Source), nil
		}
		if gone := ctx.Err(); gone != nil {
			return nil, gone
		}
		var stated *connect.Error
		if errors.As(err, &stated) {
			return nil, err
		}
		return nil, statusErrorf(connect.CodeInternal, "edit elements: %v", err)
	}
	for i, change := range changes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := tx.change(i, change); err != nil {
			return refused(err)
		}
	}
	if err := tx.finish(); err != nil {
		return refused(err)
	}
	// The rewritten documents were judged together; the model as a whole is
	// refused for an error the changes raised in a document they did not rewrite.
	after := s.modelDiagnostics(tx.current.model)
	if problems := addedErrors(diagnosticErrorCounts(s.modelDiagnostics(tx.original)), after); len(problems) > 0 {
		return &pb.EditElementsResponse{
			Error:       "the changes make the model invalid: " + strings.Join(problems, "; "),
			Failure:     pb.EditFailure_EDIT_FAILURE_RESULT_INVALID,
			ChangeIndex: -1,
			Diagnostics: after,
		}, nil
	}
	return &pb.EditElementsResponse{TextEdits: tx.text}, nil
}

// elementEditRefusal reports a refused transaction, as editRefusal reports a
// refused edit; refusal.OperationIndex is the index of the refused change.
func (s *Service) elementEditRefusal(refusal *edit.Error, sf *source.SourceFile) *pb.EditElementsResponse {
	_, referrers := sortedReferrers(refusal)
	message := refusal.Message
	// A transaction has no cascade: what refers to an element is removed or rewritten by another change.
	if advised := strings.TrimSuffix(message, edit.StillReferencedAdvice); advised != message {
		message = advised + " when the transaction ends; remove or rewrite what refers to it in the same transaction"
	}
	resp := &pb.EditElementsResponse{
		Error:       message,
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
