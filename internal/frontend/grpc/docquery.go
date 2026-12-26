package grpc

import (
	"context"
	"errors"
	"google.golang.org/protobuf/reflect/protoreflect"
	"slices"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docset"
	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/suggest"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

const (
	bindingFormat = "binding %s: %v"
)

// RunDocumentQuery runs a named document query, or a query expression written
// in place of a name, with parameter bindings: the answer %run-query gives, as
// typed rows rather than formatted lines.
func (s *Service) RunDocumentQuery(ctx context.Context, req *pb.RunDocumentQueryRequest) (*pb.RunDocumentQueryResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityDocumentQuery); err != nil {
		return nil, err
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}
	switch {
	case req.QueryId == "" && req.InlineQuery == "":
		return nil, statusError(connect.CodeInvalidArgument, "a document query to run must be named in query_id or written in inline_query")
	case req.QueryId != "" && req.InlineQuery != "":
		return nil, statusError(connect.CodeInvalidArgument, "a document query is named in query_id or written in inline_query, not both")
	case req.InlineQuery != "":
		if err := s.requireCapability(CapabilityInlineDocumentQuery); err != nil {
			return nil, err
		}
	}
	if req.AsView {
		if err := s.requireCapability(CapabilityQueryResultView); err != nil {
			return nil, err
		}
	}
	// The query runs over the model's runtime and the objects it holds, as
	// %run-query runs over the session's; Objects answers no rows while none are held.
	held := s.reading(ctx, cached)
	defer held.lock(ctx)()
	qctx := held.queryContext(ctx)
	var (
		program *queryplan.Program
		inline  *queryplan.Inline
		err     error
	)
	queryName := req.QueryId
	spec := resultViewSpec(cached, req.ModelHash, queryexec.DefaultResultViewName, req.InlineQuery)
	if req.InlineQuery != "" {
		queryName = "the inline query"
		inline, program, qctx, err = cached.inlineQuery(qctx, req.InlineQuery)
		if err != nil {
			return nil, documentStatus(err)
		}
	} else {
		var fqn string
		program, fqn, err = namedQuery(cached, qctx, req.QueryId)
		if err != nil {
			return nil, err
		}
		spec = resultViewSpec(cached, req.ModelHash, queryexec.ResultViewName(fqn), bindingsText(fqn, req.Bindings))
	}
	if slices.ContainsFunc(req.Bindings, bindingHoldsBigInt) {
		if err := s.requireCapability(CapabilityBigIntValues); err != nil {
			return nil, err
		}
	}
	if slices.ContainsFunc(req.Bindings, bindingHoldsRational) {
		if err := s.requireCapability(CapabilityRationalValues); err != nil {
			return nil, err
		}
	}
	bindings, err := documentBindings(cached, qctx.Model, held, req.Bindings)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := queryexec.Execute(program, qctx, bindings, queryexec.Options{Stop: ctx.Err})
	if gone := callerGone(ctx, err); gone != nil {
		return nil, gone
	}
	if err != nil {
		status := held.documentStatus(queryexec.LocateInline(inline, err))
		if req.AsView {
			status = withResultView(status, failedResultView(spec, qctx, err))
		}
		return nil, status
	}
	response, err := rowSetResponse(ctx, qctx, result)
	if err != nil {
		return nil, err
	}
	// The objects a query answers are the held population's, so a later binding can name it.
	stampGeneration(response.ProtoReflect(), held.generation)
	if req.AsView {
		response.ResultView, _ = spec.Write(qctx, result, nil)
	}
	// A caller gone during the writing gets no answer.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !s.capabilities.has(CapabilityBigIntValues) && slices.ContainsFunc(response.Rows, rowHoldsBigInt) {
		// DocumentValue has no unsupported arm to stand in for a wide Integer.
		return nil, statusErrorf(connect.CodeUnimplemented,
			"capability %q is unavailable: query %s answers an Integer beyond int64", CapabilityBigIntValues, queryName)
	}
	if !s.capabilities.has(CapabilityRationalValues) && slices.ContainsFunc(response.Rows, rowHoldsRational) {
		return nil, statusErrorf(connect.CodeUnimplemented,
			"capability %q is unavailable: query %s answers an exact Rational", CapabilityRationalValues, queryName)
	}
	return response, nil
}

// namedQuery plans the document query the model declares under id, and answers its qualified name.
func namedQuery(cached *CachedModel, qctx queryexec.Context, id string) (*queryplan.Program, string, error) {
	sym, err := documentSymbol(cached, id)
	if err != nil {
		return nil, "", err
	}
	if !queryplan.IsQueryDefinition(qctx.Index, qctx.Model, sym) {
		return nil, "", statusErrorf(connect.CodeInvalidArgument,
			"%s is not a document query: one is a calc def specializing DocumentQueries::Query", id)
	}
	program, err := queryplan.Compile(qctx.Index, qctx.Model, qctx.Resolver, sym)
	if err != nil {
		return nil, "", documentStatus(err)
	}
	return program, symbols.FQNOf(sym), nil
}

// inlineQuery plans text as a query definition of its own over the model, in an
// index beside the model's, and answers the context the plan executes in.
func (m *CachedModel) inlineQuery(qctx queryexec.Context, text string) (*queryplan.Inline, *queryplan.Program, queryexec.Context, error) {
	inline, err := queryplan.ParseInline(qctx.Index, text)
	if err != nil {
		return nil, nil, qctx, err
	}
	resolver := resolve.New(inline.Index)
	sem := passes.NewTypedModel(resolver)
	sem.SetSourceText(cachedSourceText(m))
	program, err := queryplan.Compile(inline.Index, sem, resolver, inline.Entry)
	if err != nil {
		return inline, nil, qctx, queryexec.LocateInline(inline, err)
	}
	qctx.Index, qctx.Resolver, qctx.Model = inline.Index, resolver, sem
	return inline, program, qctx, nil
}

func bindingHoldsRational(binding *pb.DocumentQueryBinding) bool {
	return slices.ContainsFunc(binding.GetValues(), protoconv.DocumentValueHoldsRational)
}

func rowHoldsRational(row *pb.DocumentQueryRow) bool {
	return protoconv.DocumentValueHoldsRational(row.GetElement()) ||
		slices.ContainsFunc(row.GetCells(), func(cell *pb.DocumentQueryCell) bool {
			return slices.ContainsFunc(cell.GetValues(), protoconv.DocumentValueHoldsRational)
		})
}

func bindingHoldsBigInt(binding *pb.DocumentQueryBinding) bool {
	return slices.ContainsFunc(binding.GetValues(), protoconv.DocumentValueHoldsBigInt)
}

func rowHoldsBigInt(row *pb.DocumentQueryRow) bool {
	return protoconv.DocumentValueHoldsBigInt(row.GetElement()) ||
		slices.ContainsFunc(row.GetCells(), func(cell *pb.DocumentQueryCell) bool {
			return slices.ContainsFunc(cell.GetValues(), protoconv.DocumentValueHoldsBigInt)
		})
}

// RenderDocument renders a named document to Markdown, HTML or AsciiDoc, as
// -render-document does.
func (s *Service) RenderDocument(ctx context.Context, req *pb.RenderDocumentRequest) (*pb.RenderDocumentResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityRenderDocument); err != nil {
		return nil, err
	}
	form := docset.Form(req.Form)
	if form == "" {
		form = docset.FormMarkdown
	}
	switch form {
	case docset.FormMarkdown:
	case docset.FormHTML:
		if err := s.requireCapability(CapabilityRenderDocumentHTML); err != nil {
			return nil, err
		}
	case docset.FormAsciiDoc:
		if err := s.requireCapability(CapabilityRenderDocumentAsciiDoc); err != nil {
			return nil, err
		}
	default:
		return nil, statusError(connect.CodeInvalidArgument, (&docset.UnknownFormError{Form: req.Form}).Error())
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}
	if req.DocumentId == "" {
		return nil, statusError(connect.CodeInvalidArgument, "a document to render must be named in document_id")
	}
	// A document reads the objects the model holds, as -render-document reads
	// the ones -instantiate created beside it.
	held := s.reading(ctx, cached)
	defer held.lock(ctx)()
	qctx := held.queryContext(ctx)
	sym, err := documentSymbol(cached, req.DocumentId)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rendered, err := docset.RenderContext(ctx, qctx, sym, cachedSourceText(cached), docset.Options{Form: form})
	// A caller gone during the render gets no answer, written or refused.
	if gone := ctx.Err(); gone != nil {
		return nil, gone
	}
	if err != nil {
		return nil, held.documentStatus(err)
	}
	resp := &pb.RenderDocumentResponse{}
	// The file a rendered set writes the document to is answered under the
	// render_document_file_name capability.
	if s.capabilities.has(CapabilityRenderDocumentFileName) {
		resp.FileName = rendered.FileName
	}
	switch form {
	case docset.FormHTML:
		resp.Html = rendered.Text
	case docset.FormAsciiDoc:
		resp.Asciidoc = rendered.Text
	default:
		resp.Markdown = rendered.Text
	}
	return resp, nil
}

// documentSymbol resolves the query or document a request names, failing with
// NOT_FOUND when the model does not declare it.
func documentSymbol(cached *CachedModel, id string) (*symbols.Symbol, error) {
	syms := cached.LookupDeclared(id)
	if len(syms) == 0 {
		return nil, statusErrorf(connect.CodeNotFound, "symbol not found: %s", id)
	}
	return syms[0], nil
}

// documentBindings converts a request's typed bindings into the engine's, an object
// one against the objects held. Repeated parameters append, as %run-query's do.
func documentBindings(cached *CachedModel, sem *semantics.Model, held *heldObjects, bindings []*pb.DocumentQueryBinding) (queryexec.Bindings, error) {
	if len(bindings) == 0 {
		return nil, nil
	}
	out := make(queryexec.Bindings, len(bindings))
	for _, binding := range bindings {
		if binding.GetParameter() == "" {
			return nil, statusError(connect.CodeInvalidArgument, "a binding must name the parameter it binds")
		}
		for _, value := range binding.GetValues() {
			bound, err := boundValue(cached, sem, held, binding.GetParameter(), value)
			if err != nil {
				return nil, err
			}
			out[binding.Parameter] = append(out[binding.Parameter], bound)
		}
	}
	return out, nil
}

// boundValue converts one request value. An element is bound by qualified name
// and an object by id or path among those held; infinity and verdicts are only
// ever answered, so binding them is refused.
func boundValue(cached *CachedModel, sem *semantics.Model, held *heldObjects, parameter string, value *pb.DocumentValue) (queryexec.Value, error) {
	switch kind := value.GetKind().(type) {
	case *pb.DocumentValue_Object:
		inst, label, err := held.resolve(parameter, kind.Object)
		if err != nil {
			return queryexec.Value{}, err
		}
		return queryexec.ObjectValue(inst, label), nil
	case *pb.DocumentValue_ElementId:
		syms := cached.LookupDeclared(kind.ElementId)
		if len(syms) == 0 {
			if err := cached.UnrecordedID(kind.ElementId); err != nil {
				return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument,
					"binding %s names an element by an id it is not reported under: %w", parameter, err)
			}
			return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument,
				"binding %s names an element the model does not have: %q", parameter, kind.ElementId)
		}
		return queryexec.ElementValue(syms[0]), nil
	case *pb.DocumentValue_StringValue:
		return queryexec.StringValue(kind.StringValue), nil
	case *pb.DocumentValue_IntValue:
		return queryexec.IntegerValue(kind.IntValue), nil
	case *pb.DocumentValue_BigIntValue:
		integer, err := protoconv.ProtoToBigInteger(kind.BigIntValue)
		if err != nil {
			return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument, bindingFormat, parameter, err)
		}
		return queryexec.IntegerOf(integer), nil
	case *pb.DocumentValue_RationalValue:
		rational, err := protoconv.ProtoToRational(kind.RationalValue)
		if err != nil {
			return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument, bindingFormat, parameter, err)
		}
		return queryexec.RationalOf(rational), nil
	case *pb.DocumentValue_RealValue:
		return queryexec.RealValue(kind.RealValue), nil
	case *pb.DocumentValue_BoolValue:
		return queryexec.BooleanValue(kind.BoolValue), nil
	case *pb.DocumentValue_Infinity:
		return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument,
			"binding %s: infinity is answered by queries, not bound to them", parameter)
	case *pb.DocumentValue_Verdict:
		return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument,
			"binding %s: a verdict is answered by queries, not bound to them", parameter)
	case *pb.DocumentValue_State:
		return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument,
			"binding %s: a state row is answered by queries, not bound to them", parameter)
	case *pb.DocumentValue_Event:
		return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument,
			"binding %s: an event row is answered by queries, not bound to them", parameter)
	case *pb.DocumentValue_Quantity:
		bound, err := protoconv.ProtoToQuantity(kind.Quantity, cached.Index, sem)
		if err != nil {
			return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument, bindingFormat, parameter, err)
		}
		quantity := bound.Quantity()
		if quantity == nil {
			return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument, "binding %s carries no quantity", parameter)
		}
		return queryexec.QuantityHeldAs(*quantity, bound.QuantityKind()), nil
	default:
		return queryexec.Value{}, statusErrorf(connect.CodeInvalidArgument,
			"binding %s carries no value", parameter)
	}
}

// rowSetResponse converts an executed row set, keeping the engine's order.
func rowSetResponse(ctx context.Context, qctx queryexec.Context, result *queryexec.RowSet) (*pb.RunDocumentQueryResponse, error) {
	columns := result.Columns()
	response := &pb.RunDocumentQueryResponse{
		Columns: make([]*pb.DocumentQueryColumn, 0, len(columns)),
	}
	for _, column := range columns {
		response.Columns = append(response.Columns, &pb.DocumentQueryColumn{Name: column.Name()})
	}
	response.Rows = make([]*pb.DocumentQueryRow, 0, result.Len())
	var pace cancellationPace
	for i := range result.Len() {
		if err := pace.step(ctx); err != nil {
			return nil, err
		}
		row := result.Row(i)
		cells := row.Cells()
		pbRow := &pb.DocumentQueryRow{
			Element: documentValue(qctx, row.Element()),
			Cells:   make([]*pb.DocumentQueryCell, 0, len(cells)),
		}
		for _, cell := range cells {
			values := cell.Values()
			pbCell := &pb.DocumentQueryCell{Values: make([]*pb.DocumentValue, 0, len(values))}
			for _, value := range values {
				pbCell.Values = append(pbCell.Values, documentValue(qctx, value))
			}
			pbRow.Cells = append(pbRow.Cells, pbCell)
		}
		response.Rows = append(response.Rows, pbRow)
	}
	return response, nil
}

// documentValue converts one engine value, naming an element by qualified name
// and metamodel type, a verdict by the assertion checked and its outcome, and
// a state or event row by the fields its query exposes as properties.
func documentValue(qctx queryexec.Context, value queryexec.Value) *pb.DocumentValue {
	switch value.Kind() {
	case queryexec.ValueElement:
		sym, ok := value.Element()
		if !ok {
			return &pb.DocumentValue{}
		}
		return elementValue(qctx, sym)
	case queryexec.ValueObject:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Object{Object: documentObject(qctx, value)}}
	case queryexec.ValueVerdict:
		verdict, _ := value.Verdict()
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Verdict{Verdict: documentVerdict(qctx, verdict)}}
	case queryexec.ValueState:
		state, _ := value.State()
		return &pb.DocumentValue{Kind: &pb.DocumentValue_State{State: documentState(qctx, state)}}
	case queryexec.ValueEvent:
		event, _ := value.Event()
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Event{Event: documentEvent(qctx, event)}}
	case queryexec.ValueString:
		text, _ := value.String()
		return &pb.DocumentValue{Kind: &pb.DocumentValue_StringValue{StringValue: text}}
	case queryexec.ValueInteger:
		integer, _ := value.IntegerConst()
		if n, fits := integer.Int64(); fits {
			return &pb.DocumentValue{Kind: &pb.DocumentValue_IntValue{IntValue: n}}
		}
		return &pb.DocumentValue{Kind: &pb.DocumentValue_BigIntValue{BigIntValue: integer.FormatInt()}}
	case queryexec.ValueRational:
		rational, _ := value.Rational()
		if f, exact := rational.BinaryExact(); exact {
			return &pb.DocumentValue{Kind: &pb.DocumentValue_RealValue{RealValue: f}}
		}
		return &pb.DocumentValue{Kind: &pb.DocumentValue_RationalValue{RationalValue: protoconv.RationalToProto(rational)}}
	case queryexec.ValueReal:
		realVal, _ := value.Real()
		return &pb.DocumentValue{Kind: &pb.DocumentValue_RealValue{RealValue: realVal}}
	case queryexec.ValueBoolean:
		boolean, _ := value.Boolean()
		return &pb.DocumentValue{Kind: &pb.DocumentValue_BoolValue{BoolValue: boolean}}
	case queryexec.ValueInfinity:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Infinity{Infinity: true}}
	case queryexec.ValueQuantity:
		quantity, _ := value.Quantity()
		wire := protoconv.QuantityToProto(&quantity, qctx.Index)
		if wire != nil {
			wire.ValueType = protoconv.QuantityValueTypeName(value.QuantityKind(), qctx.Index)
		}
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Quantity{Quantity: wire}}
	default:
		return &pb.DocumentValue{}
	}
}

// documentObject answers an object row: its id, the path it was reached by, and
// the usage or definition it stands for.
func documentObject(qctx queryexec.Context, value queryexec.Value) *pb.DocumentObject {
	inst, label, _ := value.Object()
	out := &pb.DocumentObject{InstanceId: inst.ID, Path: label}
	if decl := value.Declaration(); decl != nil {
		out.Element = elementValue(qctx, decl)
	}
	return out
}

// elementValue names an element by qualified name and metamodel type.
func elementValue(qctx queryexec.Context, sym *symbols.Symbol) *pb.DocumentValue {
	return &pb.DocumentValue{
		Kind:        &pb.DocumentValue_ElementId{ElementId: qctx.Index.GetFQN(sym)},
		ElementType: qctx.Model.MetaclassNameOf(sym),
	}
}

// documentVerdict converts a verdict row: the assertion checked, where, and
// how it came out. An anonymous assertion keeps its type but has no id.
func documentVerdict(qctx queryexec.Context, verdict queryexec.Verdict) *pb.DocumentVerdict {
	out := &pb.DocumentVerdict{
		Assertion: &pb.DocumentValue{},
		Kind:      string(verdict.Kind()),
		Text:      verdict.Text(),
		Path:      verdict.Path(),
		Verdict:   verdict.Status().String(),
		Condition: verdict.Condition(),
		Reason:    verdict.Reason(),
	}
	if sym := verdict.Assertion(); sym != nil {
		out.Assertion = &pb.DocumentValue{
			Kind:        &pb.DocumentValue_ElementId{ElementId: namedFQN(qctx.Index, sym)},
			ElementType: qctx.Model.MetaclassNameOf(sym),
		}
	}
	for _, kind := range verdict.Verification() {
		out.Verification = append(out.Verification, string(kind))
	}
	return out
}

// documentState converts a state row: the object, its machine and the active
// leaf with the composite states around it.
func documentState(qctx queryexec.Context, state queryexec.State) *pb.DocumentState {
	inst, label := state.Object()
	out := &pb.DocumentState{
		Object:    documentObject(qctx, queryexec.ObjectValue(inst, label)),
		Machine:   state.Machine(),
		Name:      state.Name(),
		StatePath: state.Path(),
		State:     &pb.DocumentValue{},
		Region:    state.Region(),
		Enclosing: state.Enclosing(),
	}
	if sym := state.Declaration(); sym != nil {
		out.State = elementValue(qctx, sym)
	}
	return out
}

// documentEvent converts an event row as the trace recorded it, the instant
// in the clock's unit as Events answers `time`.
func documentEvent(qctx queryexec.Context, event queryexec.Event) *pb.DocumentEvent {
	record := event.Record()
	out := &pb.DocumentEvent{
		Kind:    event.Kind(),
		Time:    documentValue(qctx, event.Time()),
		Machine: event.Machine(),
		State:   record.State,
		From:    record.From,
		To:      record.To,
		Event:   record.Event,
		Payload: event.Payload(),
		Text:    event.Text(),
		Token:   event.Token(),
		Step:    traceDroppedCountToInt32(int64(event.Step())),
	}
	if feature, _, ok := event.Assigned(); ok {
		out.Feature = feature
	}
	if inst, label := event.Object(); inst != nil {
		out.Object = documentObject(qctx, queryexec.ObjectValue(inst, label))
	}
	if inst, label := event.Target(); inst != nil {
		out.Target = documentObject(qctx, queryexec.ObjectValue(inst, label))
	}
	out.Alternatives = event.Alternatives()
	out.Taken = event.Taken()
	return out
}

// documentStatus maps a typed engine failure onto the status code for it,
// keeping the engine's own message and appending the source it names.
func documentStatus(err error) error {
	var inlineErr *queryplan.InlineError
	if errors.As(err, &inlineErr) {
		return inlineStatus(inlineErr)
	}
	status := statusWithOrigin(faultCode(docset.FaultOf(err)), err, docset.OriginOf(err))
	return withQueryOutcome(status, docset.QueryOutcomeOf(err))
}

// faultCode is the status a document fault is reported under: the caller's argument, the
// model's definitions as a failed precondition, a budget as exhausted, the pipeline's own as internal.
func faultCode(fault docset.Fault) connect.Code {
	switch fault {
	case docset.FaultArgument:
		return connect.CodeInvalidArgument
	case docset.FaultModel:
		return connect.CodeFailedPrecondition
	case docset.FaultBudget:
		return connect.CodeResourceExhausted
	default:
		return connect.CodeInternal
	}
}

// inlineStatus is the status a fault in an inline query reports as: text that
// does not parse or plan is the caller's argument; execution keeps its mapping.
func inlineStatus(inlineErr *queryplan.InlineError) error {
	var execErr *queryexec.Error
	if errors.As(inlineErr.Err, &execErr) {
		return withQueryOutcome(connect.NewError(faultCode(docset.FaultOf(execErr)), inlineErr), execErr.Outcome)
	}
	return connect.NewError(connect.CodeInvalidArgument, inlineErr)
}

// withQueryOutcome attaches the QVTS record behind a failed query to its status
// as a QueryOutcome detail, so a client reads the frontier and not just the message.
func withQueryOutcome(status error, outcome *queryexec.Outcome) error {
	if outcome == nil {
		return status
	}
	var connErr *connect.Error
	if !errors.As(status, &connErr) {
		return status
	}
	detail, err := connect.NewErrorDetail(queryOutcomeMessage(*outcome))
	if err != nil {
		return status
	}
	connErr.AddDetail(detail)
	return connErr
}

// queryOutcomeMessage is the record in its wire form, field for field.
func queryOutcomeMessage(outcome queryexec.Outcome) *pb.QueryOutcome {
	out := &pb.QueryOutcome{Kind: outcome.Kind(), Step: outcome.Step().Label()}
	if outcome.Path != nil {
		out.Failures = queryFailures(firstOf(outcome.Path.Failures, failureLimit))
		out.FailuresTotal = int32Clamp(len(outcome.Path.Failures))
	}
	if outcome.Model != nil {
		for _, f := range firstOf(outcome.Model.Findings, failureLimit) {
			out.Findings = append(out.Findings, &pb.QueryFinding{
				Step: f.Step.Label(), Element: f.Element, Constraint: string(f.Constraint), Observed: f.Observed,
			})
		}
		out.FindingsTotal = int32Clamp(len(outcome.Model.Findings))
		out.PathFailures = queryFailures(firstOf(outcome.Model.PathFailures, failureLimit))
		out.PathFailuresTotal = int32Clamp(len(outcome.Model.PathFailures))
	}
	return out
}

// failureLimit bounds the failures and findings a QueryOutcome carries on the
// wire: a fan-out records one per failing element, and the detail rides in a
// status trailer gRPC caps at 8 KiB.
const failureLimit = 8

func firstOf[T any](items []T, limit int) []T {
	if len(items) > limit {
		return items[:limit]
	}
	return items
}

// frontierLimit bounds each list a QueryFrontier carries on the wire: the
// detail rides in a status trailer, which gRPC caps at 8 KiB, and a
// metamodel-wide frontier names hundreds of properties.
const frontierLimit = 8

// queryFailures converts the failures field for field, each frontier list
// bounded to the spellings nearest the step's argument with the whole count
// recorded, so the detail stays a status trailer whatever the model's size.
func queryFailures(failures []queryexec.Failure) []*pb.QueryFailure {
	out := make([]*pb.QueryFailure, 0, len(failures))
	for _, f := range failures {
		frontier := &pb.QueryFrontier{
			At: f.Frontier.At, Nearest: f.Frontier.Nearest,
			MembersTotal: int32Clamp(len(f.Frontier.Members)), FeaturesTotal: int32Clamp(len(f.Frontier.Features)), KindsTotal: int32Clamp(len(f.Frontier.Kinds)),
		}
		for _, m := range nearestItems(f.Step.Argument, f.Frontier.Members, func(m queryexec.Member) string { return m.Name }) {
			frontier.Members = append(frontier.Members, &pb.QueryFrontierMember{Name: m.Name, Metaclass: m.Metaclass})
		}
		for _, r := range nearestItems(f.Step.Argument, f.Frontier.Features, func(r queryexec.FeatureRef) string { return r.Name }) {
			frontier.Features = append(frontier.Features, &pb.QueryFrontierFeature{Name: r.Name, Type: r.Type})
		}
		frontier.Kinds = nearestFirst(f.Step.Argument, f.Frontier.Kinds)
		out = append(out, &pb.QueryFailure{Step: f.Step.Label(), Expected: f.Expected, Frontier: frontier})
	}
	return out
}

// nearestFirst is at most frontierLimit of names: the spellings nearest word
// first, then the rest in their given order; nil for none.
func nearestFirst(word string, names []string) []string {
	if len(names) == 0 {
		return nil
	}
	out := make([]string, 0, frontierLimit)
	seen := map[string]bool{}
	for _, name := range suggest.Nearest(word, names) {
		if len(out) == frontierLimit {
			return out
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, name := range names {
		if len(out) == frontierLimit {
			break
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// nearestItems is at most frontierLimit of items, those whose name is nearest
// word first; items sharing a name (a member declared under several
// metaclasses) are kept together, in their given order.
func nearestItems[T any](word string, items []T, name func(T) string) []T {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, name(item))
	}
	rank := map[string]int{}
	for i, n := range nearestFirst(word, names) {
		rank[n] = i + 1
	}
	out := make([]T, 0, frontierLimit)
	for _, item := range items {
		if rank[name(item)] > 0 {
			out = append(out, item)
		}
	}
	slices.SortStableFunc(out, func(a, b T) int { return rank[name(a)] - rank[name(b)] })
	return firstOf(out, frontierLimit)
}

// statusWithOrigin fails with the engine's message, naming the source
// declaration behind the failure when the engine reports one.
func statusWithOrigin(code connect.Code, err error, origin symbols.Origin) error {
	if !origin.Located() {
		return connect.NewError(code, err)
	}
	return statusErrorf(code, "%s (declared in %s)", err.Error(), origin.Doc)
}

// cachedSourceText reads notation from whichever of the model's documents a span
// belongs to, and behind them from the library files its index holds, for the
// labels a diagram rendering takes verbatim.
func cachedSourceText(model *CachedModel) view.SourceText {
	return documentSourceText(model.Documents, model.Library)
}

// documentSourceText reads the notation of documents and of the library they
// resolve against, or is nil when there is neither.
func documentSourceText(documents []*CachedDocument, library libs.Source) source.Lookup {
	sources := make(map[string]*source.SourceFile, len(documents))
	for _, doc := range documents {
		if doc.Source != nil {
			sources[doc.Source.Name()] = doc.Source
		}
	}
	if len(sources) == 0 && library == nil {
		return nil
	}
	return source.TextOf(sources, libs.Text(library))
}

// stampGeneration answers generation on every DocumentObject msg holds, at any depth.
func stampGeneration(msg protoreflect.Message, generation int64) {
	if object, ok := msg.Interface().(*pb.DocumentObject); ok {
		object.Generation = generation
	}
	msg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsList():
			if fd.Message() != nil {
				list := v.List()
				for i := 0; i < list.Len(); i++ {
					stampGeneration(list.Get(i).Message(), generation)
				}
			}
		case fd.IsMap():
			if fd.MapValue().Message() != nil {
				v.Map().Range(func(_ protoreflect.MapKey, value protoreflect.Value) bool {
					stampGeneration(value.Message(), generation)
					return true
				})
			}
		case fd.Message() != nil:
			stampGeneration(v.Message(), generation)
		}
		return true
	})
}
