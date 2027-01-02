package grpc

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ApplyEdits edits the source a model was parsed from and returns the edited
// notation, so a client can change a model and write it back with its comments
// and layout intact. A model of several documents is edited as one, for a
// request that accepts documents: the operations target the document the
// request names, a rename or cascade delete follows references into every
// other, and the response carries each document the edits rewrote, or none
// when they were refused. A request not accepting documents is refused on such
// a model, since it reads only content. Argument faults fail the call; an edit
// the engine refuses is reported in the response's error, failure kind and
// diagnostics. Without the edit_documents capability the service answers as one
// predating documents: a model of several is refused, a named document is
// refused with UNIMPLEMENTED, and the response carries content alone.
func (s *Service) ApplyEdits(ctx context.Context, req *pb.ApplyEditsRequest) (*pb.ApplyEditsResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityApplyEdits); err != nil {
		return nil, err
	}
	if err := s.requireEditCapabilities(req.Operations); err != nil {
		return nil, err
	}
	documents := s.capabilities.has(CapabilityEditDocuments)
	if req.Document != "" && !documents {
		return nil, s.requireCapability(CapabilityEditDocuments)
	}
	if req.ModelHash == "" {
		return nil, statusError(connect.CodeInvalidArgument, "model_hash is required")
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound,
			"model %s is no longer cached: parse it again before editing it", req.ModelHash)
	}

	ops, err := editOperations(req.Operations)
	if err != nil {
		return nil, err
	}
	if !documents && len(cached.Documents) != 1 {
		return nil, statusErrorf(connect.CodeFailedPrecondition,
			"the model has %d documents, and this service edits one alone: it lacks the %s capability",
			len(cached.Documents), CapabilityEditDocuments)
	}
	if err := acceptsDocuments(cached, req.AcceptDocuments); err != nil {
		return nil, err
	}
	edited, err := editedDocument(cached, req.Document)
	if err != nil {
		return nil, err
	}

	result, err := edit.Apply(s.editModel(ctx, cached, edited), ops)
	if gone := ctx.Err(); gone != nil {
		return nil, gone
	}
	if err != nil {
		resp, err := s.editRefusal(err, edited.Source)
		return withoutDocuments(resp, documents), err
	}
	resp := editResultToProto(result, edited.Source.Name(), len(cached.Documents) == 1)
	return withoutDocuments(resp, documents), nil
}

// requireEditCapabilities refuses operations the service was started without the
// capability for: each authoring form is advertised on its own.
func (s *Service) requireEditCapabilities(operations []*pb.EditOperation) error {
	if requestsAuthoring(operations) {
		if err := s.requireCapability(CapabilityAuthoring); err != nil {
			return err
		}
	}
	if requestsConnectionAuthoring(operations) {
		if err := s.requireCapability(CapabilityConnectionAuthoring); err != nil {
			return err
		}
	}
	if requestsSatisfyAuthoring(operations) {
		if err := s.requireCapability(CapabilitySatisfyAuthoring); err != nil {
			return err
		}
	}
	if requestsRequirementConstraintAuthoring(operations) {
		if err := s.requireCapability(CapabilityRequirementConstraintAuthoring); err != nil {
			return err
		}
	}
	if requestsTransitionAuthoring(operations) {
		if err := s.requireCapability(CapabilityTransitionAuthoring); err != nil {
			return err
		}
	}
	if requestsVerificationObjectiveAuthoring(operations) {
		if err := s.requireCapability(CapabilityVerificationObjectiveAuthoring); err != nil {
			return err
		}
	}
	if requestsMetadataAuthoring(operations) {
		if err := s.requireCapability(CapabilityMetadataAuthoring); err != nil {
			return err
		}
	}
	if requestsMetadataPrefixAuthoring(operations) {
		if err := s.requireCapability(CapabilityMetadataPrefixAuthoring); err != nil {
			return err
		}
	}
	if requestsSequenceAuthoring(operations) {
		if err := s.requireCapability(CapabilitySequenceAuthoring); err != nil {
			return err
		}
	}
	if requestsActionBodyStatementAuthoring(operations) {
		if err := s.requireCapability(CapabilityActionBodyStatementAuthoring); err != nil {
			return err
		}
	}
	if requestsImportAuthoring(operations) {
		if err := s.requireCapability(CapabilityImportAuthoring); err != nil {
			return err
		}
	}
	if requestsMemberModifiers(operations) {
		if err := s.requireCapability(CapabilityMemberModifiers); err != nil {
			return err
		}
	}
	if requestsImplicitParameters(operations) {
		if err := s.requireCapability(CapabilityImplicitParameters); err != nil {
			return err
		}
	}
	if requestsConstraintBodyAuthoring(operations) {
		if err := s.requireCapability(CapabilityConstraintBodyAuthoring); err != nil {
			return err
		}
	}
	if requestsStateActionAuthoring(operations) {
		if err := s.requireCapability(CapabilityStateActionAuthoring); err != nil {
			return err
		}
	}
	if requestsDocumentationAuthoring(operations) {
		if err := s.requireCapability(CapabilityDocumentationAuthoring); err != nil {
			return err
		}
	}
	if requestsCommentAuthoring(operations) {
		if err := s.requireCapability(CapabilityCommentAuthoring); err != nil {
			return err
		}
	}
	return nil
}

// withoutDocuments strips the fields the edit_documents capability advertises
// from a response of a service withholding it.
func withoutDocuments(resp *pb.ApplyEditsResponse, documents bool) *pb.ApplyEditsResponse {
	if documents || resp == nil {
		return resp
	}
	resp.Documents = nil
	resp.Referrers = nil
	for _, applied := range resp.Applied {
		applied.Document = ""
	}
	return resp
}

// acceptsDocuments refuses a model of several documents for a request that did not say it
// reads the response's documents: it reads content alone, which such a model leaves empty.
func acceptsDocuments(cached *CachedModel, accept bool) error {
	if accept || len(cached.Documents) == 1 {
		return nil
	}
	return statusErrorf(connect.CodeFailedPrecondition,
		"the model has %d documents, and the request reads only content: "+
			"set accept_documents to have each edited document answered in documents", len(cached.Documents))
}

// editedDocument is the document a request's operations target: the one it
// names, or the model's first when it names none.
func editedDocument(cached *CachedModel, name string) (*CachedDocument, error) {
	if name == "" {
		return cached.Primary(), nil
	}
	for _, doc := range cached.Documents {
		if doc.Source.Name() == name {
			return doc, nil
		}
	}
	names := make([]string, 0, len(cached.Documents))
	for _, doc := range cached.Documents {
		names = append(names, doc.Source.Name())
	}
	return nil, statusErrorf(connect.CodeInvalidArgument,
		"document %q is not one of the model's: it has %s", name, strings.Join(names, ", "))
}

// editModel is the cached model as the edit engine reads it: edited is the
// document the operations target, and every other is one a rename or delete
// may rewrite.
func (s *Service) editModel(ctx context.Context, cached *CachedModel, edited *CachedDocument) edit.Model {
	others := make([]*CachedDocument, 0, len(cached.Documents)-1)
	for _, doc := range cached.Documents {
		if doc != edited {
			others = append(others, doc)
		}
	}
	return edit.Model{
		Source:     edited.Source,
		Root:       edited.Root,
		Index:      cached.Index,
		ParseDiags: edited.ParseDiags,
		SemDiags:   edited.Diagnostics,
		// Validating the edit stops with ctx.
		Analysis: passes.Options{Conformance: cached.Mode, Context: ctx},
		Text:     cachedSourceText(cached),
		// The edited notation is analyzed in an index of its own, over the
		// libraries and every document of the model the edit did not rewrite.
		NewIndex: func() *symbols.Index {
			idx, _ := s.libIndexes.get()
			for _, doc := range others {
				idx.AddDocumentWithKind(doc.Source.Name(), doc.Root, doc.Source.Kind())
			}
			idx.ExpandWildcardImports()
			return idx
		},
		Other: func(name string) (edit.Document, bool) {
			for _, doc := range others {
				if doc.Source.Name() == name {
					return edit.Document{Source: doc.Source, ParseDiags: doc.ParseDiags, SemDiags: doc.Diagnostics}, true
				}
			}
			return edit.Document{}, false
		},
	}
}

// editResultToProto reports the documents the edits rewrote, the edited one
// first when it is among them, then the others in name order. content repeats
// the notation for a single-document model alone, so a client reading it alone
// never writes one document's notation over another's.
func editResultToProto(result *edit.Result, edited string, sole bool) *pb.ApplyEditsResponse {
	resp := &pb.ApplyEditsResponse{}
	if sole || len(result.Applied) > 0 {
		resp.Documents = append(resp.Documents, &pb.EditedDocument{Name: edited, Content: string(result.Content)})
		resp.Applied = append(resp.Applied, appliedToProto(result.Applied, edited)...)
	}
	for _, other := range result.Others {
		resp.Documents = append(resp.Documents, &pb.EditedDocument{Name: other.Name, Content: string(other.Content)})
		resp.Applied = append(resp.Applied, appliedToProto(other.Applied, other.Name)...)
	}
	if sole {
		resp.Content = string(result.Content)
	}
	return resp
}

func requestsAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		switch operation.GetOperation().(type) {
		case *pb.EditOperation_AddMember, *pb.EditOperation_AddConnection,
			*pb.EditOperation_AddSatisfy, *pb.EditOperation_AddRequirementConstraint,
			*pb.EditOperation_AddTransition, *pb.EditOperation_AddVerify,
			*pb.EditOperation_AddMetadata, *pb.EditOperation_AddMetadataPrefix,
			*pb.EditOperation_AddSequence,
			*pb.EditOperation_AddImport,
			*pb.EditOperation_AddDocumentation, *pb.EditOperation_AddComment,
			*pb.EditOperation_AddNote,
			*pb.EditOperation_Delete, *pb.EditOperation_Move:
			return true
		}
	}
	return false
}

func requestsMemberModifiers(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		add := operation.GetAddMember()
		if add != nil && (add.GetIsAbstract() || len(add.GetRedefines()) > 0 ||
			add.GetIsDefault() || add.GetDirection() != "" ||
			add.GetKind() == "ref" || add.GetKind() == "return") {
			return true
		}
	}
	return false
}

// requestsImplicitParameters reports whether any add-member operation names
// no kind: an implicit directed usage (`in x : T;`).
func requestsImplicitParameters(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		add := operation.GetAddMember()
		if add != nil && add.GetKind() == "" {
			return true
		}
	}
	return false
}

func requestsConstraintBodyAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		add := operation.GetAddMember()
		if add != nil && (add.GetBodyExpression() != "" ||
			add.GetKind() == "assert" || add.GetKind() == "assert not" ||
			add.GetKind() == "assert constraint" || add.GetKind() == "assert not constraint") {
			return true
		}
	}
	return false
}

func requestsStateActionAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		add := operation.GetAddMember()
		if add == nil {
			continue
		}
		switch add.GetKind() {
		case "exhibit state", "exhibit", "entry action", "do action", "exit action":
			return true
		}
	}
	return false
}

func requestsConnectionAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddConnection); ok {
			return true
		}
	}
	return false
}

func requestsSatisfyAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddSatisfy); ok {
			return true
		}
	}
	return false
}

func requestsRequirementConstraintAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddRequirementConstraint); ok {
			return true
		}
	}
	return false
}

func requestsTransitionAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddTransition); ok {
			return true
		}
	}
	return false
}

func requestsVerificationObjectiveAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddVerify); ok {
			return true
		}
		add := operation.GetAddMember()
		if add != nil && add.GetKind() == "objective" && add.GetName() == "" {
			return true
		}
	}
	return false
}

func requestsMetadataAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddMetadata); ok {
			return true
		}
		if add := operation.GetAddMember(); add != nil && len(add.GetMetadataPrefixes()) > 0 {
			return true
		}
	}
	return false
}

func requestsMetadataPrefixAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddMetadataPrefix); ok {
			return true
		}
	}
	return false
}

func requestsSequenceAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddSequence); ok {
			return true
		}
	}
	return false
}

func requestsActionBodyStatementAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		add, ok := operation.GetOperation().(*pb.EditOperation_AddSequence)
		if ok && sequenceNeedsActionBodyStatementAuthoring(add.AddSequence, 0) {
			return true
		}
	}
	return false
}

func sequenceNeedsActionBodyStatementAuthoring(add *pb.AddSequenceEdit, depth int) bool {
	if add == nil || depth > 128 {
		return false
	}
	if add.GetCondition() != "" || add.GetValue() != "" || add.GetTarget() != "" ||
		add.GetVia() != "" || add.GetUntil() != "" || add.GetMultiplicity() != "" ||
		add.GetParameter() != "" || len(add.GetBody()) > 0 || len(add.GetElseBody()) > 0 ||
		add.GetKeyword() == "if" || add.GetKeyword() == "else" ||
		(add.GetKeyword() == "" && add.GetMemberKind() != "") {
		return true
	}
	switch add.GetMemberKind() {
	case "accept", "send", "assign", "if", "while", "loop", "for", "terminate":
		return true
	}
	for _, child := range add.GetBody() {
		if sequenceNeedsActionBodyStatementAuthoring(child, depth+1) {
			return true
		}
	}
	for _, child := range add.GetElseBody() {
		if sequenceNeedsActionBodyStatementAuthoring(child, depth+1) {
			return true
		}
	}
	return false
}

func requestsImportAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddImport); ok {
			return true
		}
	}
	return false
}

func requestsDocumentationAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		if _, ok := operation.GetOperation().(*pb.EditOperation_AddDocumentation); ok {
			return true
		}
		if operation.GetAddMember().GetDoc() != "" {
			return true
		}
	}
	return false
}

func requestsCommentAuthoring(operations []*pb.EditOperation) bool {
	for _, operation := range operations {
		switch operation.GetOperation().(type) {
		case *pb.EditOperation_AddComment, *pb.EditOperation_AddNote:
			return true
		}
	}
	return false
}

// editOperations reads the operations a request carries, rejecting a request
// that names none of the forms: an unset operation is a client fault rather
// than a refused edit.
func editOperations(pbOps []*pb.EditOperation) ([]edit.Operation, error) {
	ops := make([]edit.Operation, 0, len(pbOps))
	for i, pbOp := range pbOps {
		switch op := pbOp.GetOperation().(type) {
		case *pb.EditOperation_SetValue:
			ops = append(ops, edit.SetValue(op.SetValue.GetTarget(), op.SetValue.GetValue()))
		case *pb.EditOperation_Rename:
			ops = append(ops, edit.Rename(op.Rename.GetTarget(), op.Rename.GetNewName()))
		case *pb.EditOperation_AddMember:
			ops = append(ops, addMemberOperation(op.AddMember.GetOwner(), op.AddMember))
		case *pb.EditOperation_AddConnection:
			add := op.AddConnection
			connection := edit.AddConnection(
				add.GetOwner(), add.GetKind(), add.GetFromEnd(), add.GetToEnd(), add.GetName(),
			)
			connection.Type = add.GetType()
			ops = append(ops, connection)
		case *pb.EditOperation_AddSatisfy:
			add := op.AddSatisfy
			ops = append(ops, edit.AddSatisfy(
				add.GetOwner(), add.GetRequirement(), add.GetSatisfyingFeature(),
				add.GetIsAsserted(), add.GetIsNegated(),
			))
		case *pb.EditOperation_AddRequirementConstraint:
			add := op.AddRequirementConstraint
			ops = append(ops, edit.AddRequirementConstraint(
				add.GetOwner(), add.GetKind(), add.GetExpression(), add.GetName(),
			))
		case *pb.EditOperation_AddTransition:
			add := op.AddTransition
			ops = append(ops, edit.AddTransition(add.GetOwner(), edit.Transition{
				Name: add.GetName(), From: add.GetSource(), To: add.GetTarget(),
				Trigger: add.GetTrigger(), Guard: add.GetGuard(), Effect: add.GetEffect(), Initial: add.GetInitial(),
			}))
		case *pb.EditOperation_AddVerify:
			ops = append(ops, edit.AddVerify(op.AddVerify.GetOwner(), op.AddVerify.GetRequirement()))
		case *pb.EditOperation_AddMetadata:
			add := op.AddMetadata
			values := make([]edit.MetadataValue, 0, len(add.GetValues()))
			for _, value := range add.GetValues() {
				values = append(values, edit.MetadataValue{Feature: value.GetFeature(), Value: value.GetValue()})
			}
			ops = append(ops, edit.AddMetadata(add.GetOwner(), add.GetMetadataType(), add.GetName(),
				append([]string(nil), add.GetAbout()...), values, add.GetShorthand()))
		case *pb.EditOperation_AddMetadataPrefix:
			add := op.AddMetadataPrefix
			ops = append(ops, edit.AddMetadataPrefix(add.GetTarget(), add.GetMetadataType()))
		case *pb.EditOperation_AddSequence:
			sequence, err := editSequenceOperation(op.AddSequence, 0)
			if err != nil {
				return nil, statusErrorf(connect.CodeInvalidArgument, "operation %d: %v", i, err)
			}
			ops = append(ops, sequence)
		case *pb.EditOperation_AddImport:
			add := op.AddImport
			ops = append(ops, edit.AddImport(
				add.GetOwner(), add.GetVisibility(), add.GetTarget(),
				add.GetIsRecursive(), add.GetIsImportAll(), add.GetFilters(),
			))
		case *pb.EditOperation_AddDocumentation:
			add := op.AddDocumentation
			doc := edit.AddDocumentation(add.GetTarget(), add.GetBody())
			doc.DocName = add.GetName()
			doc.DocLocale = add.GetLocale()
			doc.ReplaceDoc = add.GetReplace()
			ops = append(ops, doc)
		case *pb.EditOperation_AddComment:
			add := op.AddComment
			comment := edit.AddComment(add.GetOwner(), add.GetBody())
			comment.DocName = add.GetName()
			comment.About = append([]string(nil), add.GetAbout()...)
			comment.DocLocale = add.GetLocale()
			ops = append(ops, comment)
		case *pb.EditOperation_AddNote:
			ops = append(ops, edit.AddNote(op.AddNote.GetTarget(), op.AddNote.GetText()))
		case *pb.EditOperation_Delete:
			del := op.Delete
			ops = append(ops, edit.Delete(del.GetTarget(), del.GetCascade()))
		case *pb.EditOperation_Move:
			ops = append(ops, edit.Move(op.Move.GetTarget(), op.Move.GetOwner()))
		default:
			return nil, statusErrorf(connect.CodeInvalidArgument,
				"operation %d must name a supported edit operation", i)
		}
	}
	return ops, nil
}

func editSequenceOperation(add *pb.AddSequenceEdit, depth int) (edit.Operation, error) {
	if add == nil {
		return edit.Operation{}, fmt.Errorf("add_sequence is empty")
	}
	if depth > 128 {
		return edit.Operation{}, fmt.Errorf("nested action-body items exceed the maximum depth")
	}
	sequence := edit.Operation{
		Kind: edit.OpAddSequence, Owner: add.GetOwner(),
		SequenceKeyword: add.GetKeyword(), SequenceRef: add.GetRef(),
		MemberKind: add.GetMemberKind(), MemberName: add.GetMemberName(),
		Type: add.GetType(), After: add.GetAfter(),
		SequenceCondition: add.GetCondition(), SequenceValue: add.GetValue(),
		SequenceTarget: add.GetTarget(), SequenceVia: add.GetVia(),
		SequenceUntil: add.GetUntil(), Multiplicity: add.GetMultiplicity(),
		SequenceParameter: add.GetParameter(),
	}
	for _, item := range add.GetBody() {
		child, err := editSequenceOperation(item, depth+1)
		if err != nil {
			return edit.Operation{}, err
		}
		sequence.SequenceBody = append(sequence.SequenceBody, child)
	}
	for _, item := range add.GetElseBody() {
		child, err := editSequenceOperation(item, depth+1)
		if err != nil {
			return edit.Operation{}, err
		}
		sequence.SequenceElse = append(sequence.SequenceElse, child)
	}
	return sequence, nil
}

// addMemberOperation is the member add states, declared in owner.
func addMemberOperation(owner string, add *pb.AddMemberEdit) edit.Operation {
	member := edit.AddMember(owner, add.GetKind(), add.GetName())
	member.Type = add.GetType()
	member.Multiplicity = add.GetMultiplicity()
	member.Value = add.GetValue()
	member.Specializes = append([]string(nil), add.GetSpecializes()...)
	member.IsAbstract = add.GetIsAbstract()
	member.Redefines = append([]string(nil), add.GetRedefines()...)
	member.IsDefault = add.GetIsDefault()
	member.Direction = add.GetDirection()
	member.MetadataPrefixes = append([]string(nil), add.GetMetadataPrefixes()...)
	member.BodyExpression = add.GetBodyExpression()
	member.Doc = add.GetDoc()
	return member
}

// editRefusal reports a refused edit as a response rather than a call failure:
// the request was well formed, and the answer is why the model was not edited.
func (s *Service) editRefusal(err error, sf *source.SourceFile) (*pb.ApplyEditsResponse, error) {
	var refusal *edit.Error
	if !errors.As(err, &refusal) {
		return nil, statusErrorf(connect.CodeInternal, "apply edits: %v", err)
	}
	referring, referrers := sortedReferrers(refusal)
	resp := &pb.ApplyEditsResponse{
		Error:             refusal.Message,
		Failure:           editFailureToProto(refusal.Failure),
		ReferringElements: referring,
		Referrers:         referrers,
	}
	// Diagnostic spans are offsets into what was diagnosed: the new value's text
	// or the edited notation, not the model as the client has it.
	diagnosed := refusal.Diagnosed
	if diagnosed == nil {
		diagnosed = sf
	}
	for _, diag := range refusal.Diagnostics {
		resp.Diagnostics = append(resp.Diagnostics, DiagnosticToProto(diag, diagnosed))
	}
	s.filterDiagnosticCapabilities(resp.Diagnostics)
	return resp, nil
}

// sortedReferrers reports a refusal's referrers in document then name order, the
// legacy spelling of each kept beside it, whichever order the engine found them in.
func sortedReferrers(refusal *edit.Error) ([]string, []*pb.Referrer) {
	if len(refusal.Referring) != len(refusal.Referrers) {
		return refusal.Referring, referrersToProto(refusal.Referrers)
	}
	order := make([]int, len(refusal.Referrers))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := refusal.Referrers[order[i]], refusal.Referrers[order[j]]
		if a.Document != b.Document {
			return a.Document < b.Document
		}
		return a.Name < b.Name
	})
	referring := make([]string, 0, len(order))
	referrers := make([]edit.Referrer, 0, len(order))
	for _, i := range order {
		referring = append(referring, refusal.Referring[i])
		referrers = append(referrers, refusal.Referrers[i])
	}
	return referring, referrersToProto(referrers)
}

// referrersToProto reports each referrer with the document declaring it.
func referrersToProto(referrers []edit.Referrer) []*pb.Referrer {
	out := make([]*pb.Referrer, 0, len(referrers))
	for _, r := range referrers {
		out = append(out, &pb.Referrer{Name: r.Name, Document: r.Document})
	}
	return out
}

// appliedToProto reports what each operation changed in the document named document.
func appliedToProto(applied []edit.Applied, document string) []*pb.AppliedEdit {
	out := make([]*pb.AppliedEdit, 0, len(applied))
	for _, a := range applied {
		out = append(out, &pb.AppliedEdit{
			OperationIndex: int32Clamp(a.OperationIndex),
			Target:         a.Target,
			Offset:         int32Clamp(a.Span.Offset),
			Length:         int32Clamp(a.Span.Len),
			OldText:        a.OldText,
			NewText:        a.NewText,
			Document:       document,
		})
	}
	return out
}

// editFailures maps every refusal kind to its wire value, so a client acts on
// the kind rather than on the message text.
var editFailures = map[edit.Failure]pb.EditFailure{
	edit.FailureNone:                pb.EditFailure_EDIT_FAILURE_UNSPECIFIED,
	edit.FailureNoOperations:        pb.EditFailure_EDIT_FAILURE_NO_OPERATIONS,
	edit.FailureUnknownTarget:       pb.EditFailure_EDIT_FAILURE_UNKNOWN_TARGET,
	edit.FailureAmbiguousTarget:     pb.EditFailure_EDIT_FAILURE_AMBIGUOUS_TARGET,
	edit.FailureNotValued:           pb.EditFailure_EDIT_FAILURE_NOT_VALUED,
	edit.FailureInvalidValue:        pb.EditFailure_EDIT_FAILURE_INVALID_VALUE,
	edit.FailureInvalidName:         pb.EditFailure_EDIT_FAILURE_INVALID_NAME,
	edit.FailureNotNamed:            pb.EditFailure_EDIT_FAILURE_NOT_NAMED,
	edit.FailureRenameReferenced:    pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED,
	edit.FailureOverlappingEdits:    pb.EditFailure_EDIT_FAILURE_OVERLAPPING_EDITS,
	edit.FailureResultInvalid:       pb.EditFailure_EDIT_FAILURE_RESULT_INVALID,
	edit.FailureOwnerUnknown:        pb.EditFailure_EDIT_FAILURE_OWNER_UNKNOWN,
	edit.FailureOwnerNotNamespace:   pb.EditFailure_EDIT_FAILURE_OWNER_NOT_NAMESPACE,
	edit.FailureIllegalKind:         pb.EditFailure_EDIT_FAILURE_ILLEGAL_KIND,
	edit.FailureMemberNameTaken:     pb.EditFailure_EDIT_FAILURE_MEMBER_NAME_TAKEN,
	edit.FailureDeleteReferenced:    pb.EditFailure_EDIT_FAILURE_DELETE_REFERENCED,
	edit.FailureOwnerInsideTarget:   pb.EditFailure_EDIT_FAILURE_OWNER_INSIDE_TARGET,
	edit.FailureMoveReferenced:      pb.EditFailure_EDIT_FAILURE_MOVE_REFERENCED,
	edit.FailureReferencedElsewhere: pb.EditFailure_EDIT_FAILURE_REFERENCED_ELSEWHERE,
}

func editFailureToProto(f edit.Failure) pb.EditFailure {
	if v, ok := editFailures[f]; ok {
		return v
	}
	return pb.EditFailure_EDIT_FAILURE_UNSPECIFIED
}
