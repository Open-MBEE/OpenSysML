package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/client/opensysml"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// pkgClient runs scenarios through the public Go API, client/opensysml, so the
// suite holds the API to the wire contract rather than holding raw stubs to
// it. The "pkg" protocol answers in process; "pkg-connect" dials the started
// service through opensysml.Dial.
type pkgClient struct {
	name   string
	api    opensysml.Client
	models map[string]*opensysml.Model // hash → the handle later calls take
}

func newPkgClient(name string, api opensysml.Client) *pkgClient {
	return &pkgClient{name: name, api: api, models: map[string]*opensysml.Model{}}
}

// uncoveredError marks a call the public API's v1 surface cannot express,
// which the runner reports as a skip rather than hiding.
type uncoveredError struct{ reason string }

func (e *uncoveredError) Error() string { return e.reason }

// errNonNumericVector is the uncoveredError for a vector argument whose
// component is not a number.
var errNonNumericVector = &uncoveredError{reason: "the public Go API cannot send a vector with a non-numeric component"}

func (c *pkgClient) protocol() string { return c.name }

func (c *pkgClient) close() { _ = c.api.Close() }

func (c *pkgClient) call(ctx context.Context, method string, request protoreflect.Message) (protoreflect.Message, error) {
	response, err := c.dispatch(ctx, method, request)
	if err != nil {
		return nil, err
	}
	return response.ProtoReflect(), nil
}

// pkgCall makes one RPC through the public API.
type pkgCall func(ctx context.Context, request protoreflect.Message) (proto.Message, error)

// dispatch makes the call through the public API and rebuilds the wire
// response from what the API returned, so the comparison sees exactly what a
// Go caller was given.
func (c *pkgClient) dispatch(ctx context.Context, method string, request protoreflect.Message) (proto.Message, error) {
	if call, ok := c.lookup(method); ok {
		return call(ctx, request)
	}
	return nil, &uncoveredError{reason: fmt.Sprintf("the public Go API does not cover %s", method)}
}

// lookup finds the call the public API makes for an RPC, if it covers it.
func (c *pkgClient) lookup(method string) (pkgCall, bool) {
	for _, family := range []func(string) (pkgCall, bool){c.modelCall, c.runtimeCall, c.verificationCall, c.documentCall} {
		if call, ok := family(method); ok {
			return call, true
		}
	}
	return nil, false
}

// modelCall is the RPC reading or editing a model: the handshake, parsing,
// symbols, diagnostics, queries and edits.
func (c *pkgClient) modelCall(method string) (pkgCall, bool) {
	switch method {
	case "GetServerInfo":
		return func(ctx context.Context, _ protoreflect.Message) (proto.Message, error) { return c.serverInfo(ctx) }, true
	case "ListEngines":
		return c.listEngines, true
	case "ParseFile":
		return c.parseFile, true
	case "ParseSources":
		return c.parseSources, true
	case "GetSymbol":
		return c.getSymbol, true
	case "GetDiagnostics":
		return c.getDiagnostics, true
	case "Query":
		return c.query, true
	case "GetElementProperties":
		return c.getElementProperties, true
	case "InvokeElementOperation":
		return c.invokeElementOperation, true
	case "ApplyEdits":
		return c.applyEdits, true
	}
	return nil, false
}

// runtimeCall is the RPC running a model: evaluation, instantiation,
// execution, analyses and the data they read or record.
func (c *pkgClient) runtimeCall(method string) (pkgCall, bool) {
	switch method {
	case "Evaluate":
		return c.evaluate, true
	case "Instantiate":
		return c.instantiate, true
	case "InstancePaths":
		return c.instancePaths, true
	case "GetInstance":
		return c.getInstance, true
	case "ExecuteAction":
		return c.executeAction, true
	case "ExecuteState":
		return c.executeState, true
	case "CheckBehavior":
		return c.checkBehavior, true
	case "EvaluateCalc":
		return c.evaluateCalc, true
	case "RunAnalysis":
		return c.runAnalysis, true
	case "RunSweep":
		return c.runSweep, true
	case "RunRuns":
		return c.runRuns, true
	case "RecordRun":
		return c.recordRun, true
	case "ImportData":
		return c.importData, true
	case "ImportDiagram":
		return c.importDiagram, true
	}
	return nil, false
}

// verificationCall is the RPC passing a verdict: constraints, requirements,
// satisfaction, instance validation, the self-check and result comparison.
func (c *pkgClient) verificationCall(method string) (pkgCall, bool) {
	switch method {
	case "VerifyConstraint":
		return c.verifyConstraint, true
	case "VerifyRequirement":
		return c.verifyRequirement, true
	case "VerifySatisfaction":
		return c.verifySatisfaction, true
	case "ValidateInstance":
		return c.validateInstance, true
	case "SelfCheck":
		return c.selfCheck, true
	case "CompareResults":
		return c.compareResults, true
	}
	return nil, false
}

// documentCall is the RPC producing a document, diagram or translation.
func (c *pkgClient) documentCall(method string) (pkgCall, bool) {
	switch method {
	case "RunDocumentQuery":
		return c.runDocumentQuery, true
	case "RenderDocument":
		return c.renderDocument, true
	case "RenderView":
		return c.renderView, true
	case "ExportGraphs":
		return c.exportGraphs, true
	case "Convert":
		return c.convert, true
	case "Migrate":
		return c.migrate, true
	}
	return nil, false
}

func (c *pkgClient) serverInfo(ctx context.Context) (proto.Message, error) {
	info, err := c.api.ServerInfo(ctx)
	if err != nil {
		return nil, apiError(err)
	}
	return &pb.ServerInfoResponse{Version: info.Version, Capabilities: info.Capabilities}, nil
}

func (c *pkgClient) listEngines(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ListEnginesRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	var opts []opensysml.EngineOption
	if req.Probe {
		opts = append(opts, opensysml.Probe())
	}
	engines, err := c.api.ListEngines(ctx, opts...)
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.ListEnginesResponse{}
	for _, engine := range engines {
		response.Engines = append(response.Engines, &pb.EngineInfo{
			Name:         engine.Name,
			Authority:    engine.Authority,
			Answers:      engine.Answers,
			Bounds:       engine.Bounds,
			Process:      engine.Process,
			ProcessFound: engine.ProcessFound,
			Ready:        engine.Ready,
			Unavailable:  engine.Unavailable,
		})
	}
	return response, nil
}

func (c *pkgClient) parseFile(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ParseFileRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	var opts []opensysml.ParseOption
	if req.Language != "" {
		opts = append(opts, opensysml.WithLanguage(opensysml.Language(req.Language)))
	}
	if req.StrictConformance {
		opts = append(opts, opensysml.WithStrictConformance())
	}
	var model *opensysml.Model
	var err error
	switch source := req.Source.(type) {
	case *pb.ParseFileRequest_FilePath:
		model, err = c.api.ParseFile(ctx, source.FilePath, opts...)
	case *pb.ParseFileRequest_Content:
		model, err = c.api.ParseSource(ctx, source.Content, opts...)
	default:
		return nil, &uncoveredError{reason: "the public Go API cannot send a parse request naming no source"}
	}
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.ParseFileResponse{Error: failure.Message, Diagnostics: diagnosticsToProto(failure.Diagnostics)}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	c.models[model.Hash] = model
	return &pb.ParseFileResponse{
		ModelHash:   model.Hash,
		Root:        symbolToProto(model.Root),
		Diagnostics: diagnosticsToProto(model.Diagnostics),
	}, nil
}

func (c *pkgClient) parseSources(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ParseSourcesRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	documents := make([]opensysml.Document, 0, len(req.Documents))
	for _, document := range req.Documents {
		converted := opensysml.Document{Name: document.Name, Language: opensysml.Language(document.Language)}
		switch source := document.Source.(type) {
		case *pb.SourceDocument_FilePath:
			converted.Path = source.FilePath
		case *pb.SourceDocument_Content:
			converted.Content = source.Content
		}
		documents = append(documents, converted)
	}
	var opts []opensysml.ParseOption
	if req.StrictConformance {
		opts = append(opts, opensysml.WithStrictConformance())
	}
	model, err := c.api.ParseDocuments(ctx, documents, opts...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.ParseSourcesResponse{
			Error:       failure.Message,
			Diagnostics: diagnosticsToProto(failure.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	c.models[model.Hash] = model
	response := &pb.ParseSourcesResponse{
		ModelHash:   model.Hash,
		Diagnostics: diagnosticsToProto(model.Diagnostics),
	}
	for _, root := range model.Roots {
		response.Roots = append(response.Roots, symbolToProto(root))
	}
	return response, nil
}

func (c *pkgClient) getSymbol(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.GetSymbolRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	var opts []opensysml.SymbolOption
	if req.IncludeLibraryMembers {
		opts = append(opts, opensysml.WithLibraryMembers())
	}
	switch req.Lookup {
	case pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME:
		opts = append(opts, opensysml.ByQualifiedName())
	case pb.LookupKind_LOOKUP_KIND_ELEMENT_ID:
		opts = append(opts, opensysml.ByElementID())
	default:
		if !req.ResolveName {
			opts = append(opts, opensysml.ByReportedID())
		}
	}
	if len(req.Properties) > 0 {
		opts = append(opts, opensysml.WithProperties(req.Properties...))
	}
	if req.IncludeImplied {
		opts = append(opts, opensysml.WithImpliedProperties())
	}
	if req.AllSupertypes {
		opts = append(opts, opensysml.WithAllSupertypes())
	}
	symbol, err := c.api.LookupSymbol(ctx, c.model(req.ModelHash), req.SymbolId, opts...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.SymbolResponse{Error: failure.Message}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.SymbolResponse{Symbol: symbolToProto(symbol)}
	for _, excluded := range symbol.ExcludedDocuments {
		response.ExcludedDocuments = append(response.ExcludedDocuments, &pb.ExcludedDocument{
			Document: excluded.Document, Error: excluded.Error,
		})
	}
	return response, nil
}

func (c *pkgClient) getDiagnostics(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.DiagnosticsRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	diagnostics, err := c.api.Diagnostics(ctx, c.model(req.ModelHash),
		opensysml.DisableLint(req.DisableLint...), opensysml.EnableLint(req.EnableLint...))
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.DiagnosticsResponse{Error: failure.Message}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return &pb.DiagnosticsResponse{Diagnostics: diagnosticsToProto(diagnostics)}, nil
}

func (c *pkgClient) evaluate(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.EvaluateRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	var opts []opensysml.EvaluateOption
	if req.ContextSymbolId != "" {
		opts = append(opts, opensysml.WithContextSymbol(req.ContextSymbolId))
	}
	if req.SubjectSymbolId != "" {
		opts = append(opts, opensysml.WithSubject(req.SubjectSymbolId))
	}
	if req.UnitSystem != "" {
		opts = append(opts, opensysml.WithUnitSystem(req.UnitSystem))
	}
	value, err := c.api.Evaluate(ctx, c.model(req.ModelHash), req.Expression, opts...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.EvaluateResponse{Error: failure.Message, Diagnostics: diagnosticsToProto(failure.Diagnostics)}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return &pb.EvaluateResponse{Result: valueToProto(value), UnitSystem: req.UnitSystem}, nil
}

func (c *pkgClient) instantiate(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.InstantiateRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	instantiation, err := c.api.Instantiate(ctx, c.model(req.ModelHash), req.SymbolId)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.InstantiateResponse{Error: failure.Message, Diagnostics: diagnosticsToProto(failure.Diagnostics)}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.InstantiateResponse{
		Instance:    instanceToProto(instantiation.Root),
		Diagnostics: diagnosticsToProto(instantiation.Diagnostics),
	}
	for _, instance := range instantiation.Instances {
		response.Instances = append(response.Instances, instanceToProto(instance))
	}
	return response, nil
}

func (c *pkgClient) getInstance(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.GetInstanceRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	ref := opensysml.ObjectRef{InstanceID: req.GetObject().GetInstanceId(), Path: req.GetObject().GetPath()}
	graph, err := c.api.GetInstance(ctx, c.model(req.ModelHash), ref)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.GetInstanceResponse{Error: failure.Message, Diagnostics: diagnosticsToProto(failure.Diagnostics)}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.GetInstanceResponse{
		Instance:    instanceToProto(graph.Root),
		Diagnostics: diagnosticsToProto(graph.Diagnostics),
	}
	for _, instance := range graph.Instances {
		response.Instances = append(response.Instances, instanceToProto(instance))
	}
	return response, nil
}

func (c *pkgClient) instancePaths(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.InstancePathsRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	ref := opensysml.ObjectRef{InstanceID: req.GetObject().GetInstanceId(), Path: req.GetObject().GetPath()}
	paths, err := c.api.InstancePaths(ctx, c.model(req.ModelHash), ref)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.InstancePathsResponse{Error: failure.Message, Diagnostics: diagnosticsToProto(failure.Diagnostics)}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.InstancePathsResponse{Truncated: paths.Truncated}
	for _, path := range paths.Paths {
		converted := &pb.InstancePath{
			Root: &pb.InstanceRoot{InstanceId: path.RootInstanceID, SymbolId: path.RootSymbolID},
			Path: path.Path,
		}
		for _, step := range path.Steps {
			converted.Steps = append(converted.Steps, &pb.InstancePathStep{
				FeatureName:     step.FeatureName,
				FeatureSymbolId: step.FeatureSymbolID,
				Index:           int32Clamp(step.Index),
				InstanceId:      step.InstanceID,
			})
		}
		response.Paths = append(response.Paths, converted)
	}
	return response, nil
}

func (c *pkgClient) executeAction(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ExecuteActionRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	inputs := make(map[string]opensysml.Value, len(req.Inputs))
	for name, value := range req.Inputs {
		input, converted := valueFromProto(value)
		if !converted {
			return nil, errNonNumericVector
		}
		inputs[name] = input
	}
	run, err := c.api.ExecuteAction(ctx, c.model(req.ModelHash), req.ActionSymbolId, inputs, runOptions(
		req.Schedule, req.Advance, req.Seed, req.Draws, req.ClockStep)...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.ExecuteActionResponse{
			Error:       failure.Message,
			Diagnostics: diagnosticsToProto(failure.Diagnostics),
			FinalTime:   failure.FinalTime,
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return &pb.ExecuteActionResponse{
		Outputs:     valuesToProto(run.Outputs),
		Diagnostics: diagnosticsToProto(run.Diagnostics),
		FinalTime:   run.FinalTime,
	}, nil
}

// runOptions turns the run fields of an execute request into the public API's options.
func runOptions(schedule string, advance *float64, seed *uint64, draws string, clockStep float64) []opensysml.ExecuteOption {
	options := []opensysml.ExecuteOption{opensysml.WithSchedule(schedule)}
	if advance != nil {
		options = append(options, opensysml.WithAdvance(*advance))
	}
	if seed != nil {
		options = append(options, opensysml.WithSeed(*seed))
	}
	if draws != "" {
		options = append(options, opensysml.WithDraws(draws))
	}
	if clockStep != 0 {
		options = append(options, opensysml.WithClockStep(clockStep))
	}
	return options
}

func (c *pkgClient) executeState(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ExecuteStateRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	options := runOptions(req.Schedule, req.Advance, req.Seed, req.Draws, req.ClockStep)
	if req.Trace {
		options = append(options, opensysml.WithTrace())
	}
	run, err := c.api.ExecuteState(ctx, c.model(req.ModelHash), req.StateMachineSymbolId, req.Events, options...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		response := &pb.ExecuteStateResponse{
			FinalTime:    failure.FinalTime,
			Error:        failure.Message,
			Diagnostics:  diagnosticsToProto(failure.Diagnostics),
			TraceDropped: traceDroppedCountToInt32(failure.TraceDropped),
		}
		for _, event := range failure.Trace {
			record, err := documentEventToProto(event)
			if err != nil {
				return nil, err
			}
			response.Trace = append(response.Trace, record)
		}
		return response, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.ExecuteStateResponse{
		FinalTime:     run.FinalTime,
		StatesVisited: run.Visited,
		FinalContext:  valuesToProto(run.Context),
		Diagnostics:   diagnosticsToProto(run.Diagnostics),
		TraceDropped:  traceDroppedCountToInt32(run.TraceDropped),
	}
	for _, event := range run.Trace {
		record, err := documentEventToProto(event)
		if err != nil {
			return nil, err
		}
		response.Trace = append(response.Trace, record)
	}
	return response, nil
}

// int32Clamp saturates a count at the int32 bounds rather than wrapping.
func int32Clamp(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
}

func traceDroppedCountToInt32(dropped int) int32 {
	if dropped < 0 {
		return 0
	}
	if dropped > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(dropped)
}

func documentEventToProto(event opensysml.DocumentEvent) (*pb.DocumentEvent, error) {
	time := cellToProto(event.Time)
	if time == nil {
		return nil, fmt.Errorf("unsupported state trace time value %T", event.Time)
	}
	record := &pb.DocumentEvent{
		Kind:         event.Kind,
		Time:         time,
		Machine:      event.Machine,
		State:        event.State,
		From:         event.From,
		To:           event.To,
		Event:        event.Event,
		Payload:      append([]string(nil), event.Payload...),
		Alternatives: append([]string(nil), event.Alternatives...),
		Taken:        event.Taken,
		Text:         event.Text,
	}
	if event.Object != nil {
		record.Object = documentObjectToProto(*event.Object)
	}
	if event.Target != nil {
		record.Target = documentObjectToProto(*event.Target)
	}
	return record, nil
}

func (c *pkgClient) verifyConstraint(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.VerifyConstraintRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	verification, err := c.api.VerifyConstraint(ctx, c.model(req.ModelHash), req.SymbolId,
		opensysml.Against(req.SubjectSymbolId), opensysml.WithEngine(req.Engine),
		opensysml.Asking(req.Question))
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.VerifyConstraintResponse{
			Error:       failure.Message,
			Diagnostics: diagnosticsToProto(failure.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return &pb.VerifyConstraintResponse{
		Verdict:     verdictToProto(verification.Verdict),
		Instances:   instancesToProto(verification.Instances),
		Diagnostics: diagnosticsToProto(verification.Diagnostics),
	}, nil
}

func (c *pkgClient) verifyRequirement(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.VerifyRequirementRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	verification, err := c.api.VerifyRequirement(ctx, c.model(req.ModelHash), req.SymbolId,
		opensysml.Against(req.SubjectSymbolId), opensysml.WithEngine(req.Engine),
		opensysml.Asking(req.Question))
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.VerifyRequirementResponse{
			Error:       failure.Message,
			Diagnostics: diagnosticsToProto(failure.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return &pb.VerifyRequirementResponse{
		Verdict:              verdictToProto(verification.Verdict),
		Instances:            instancesToProto(verification.Instances),
		Diagnostics:          diagnosticsToProto(verification.Diagnostics),
		VerificationVerdicts: verificationVerdictsToProto(verification.Verifications),
	}, nil
}

func (c *pkgClient) verifySatisfaction(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.VerifySatisfactionRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	satisfaction, err := c.api.VerifySatisfaction(ctx, c.model(req.ModelHash), req.SymbolId,
		opensysml.WithEngine(req.Engine), opensysml.Asking(req.Question))
	var verifyErr *opensysml.VerifyError
	if errors.As(err, &verifyErr) {
		return &pb.VerifySatisfactionResponse{
			Error:         verifyErr.Message,
			FailureReason: pb.FailureReason(verifyErr.Reason),
			Diagnostics:   diagnosticsToProto(verifyErr.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.VerifySatisfactionResponse{
		Instances:            instancesToProto(satisfaction.Instances),
		Diagnostics:          diagnosticsToProto(satisfaction.Diagnostics),
		VerificationVerdicts: verificationVerdictsToProto(satisfaction.Verifications),
	}
	for i := range satisfaction.Verdicts {
		response.Verdicts = append(response.Verdicts, verdictToProto(&satisfaction.Verdicts[i]))
	}
	return response, nil
}

func (c *pkgClient) validateInstance(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ValidateInstanceRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	validation, err := c.api.ValidateInstance(ctx, c.model(req.ModelHash), req.SymbolId,
		opensysml.WithEngine(req.Engine))
	var verifyErr *opensysml.VerifyError
	if errors.As(err, &verifyErr) {
		return &pb.ValidateInstanceResponse{
			Error:         verifyErr.Message,
			FailureReason: pb.FailureReason(verifyErr.Reason),
			Diagnostics:   diagnosticsToProto(verifyErr.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.ValidateInstanceResponse{
		Summary:              verdictToProto(validation.Summary),
		Instances:            instancesToProto(validation.Instances),
		Diagnostics:          diagnosticsToProto(validation.Diagnostics),
		VerificationVerdicts: verificationVerdictsToProto(validation.Verifications),
		Bounded:              validation.Bounded,
	}
	for i := range validation.Verdicts {
		response.Verdicts = append(response.Verdicts, verdictToProto(&validation.Verdicts[i]))
	}
	return response, nil
}

func (c *pkgClient) evaluateCalc(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.EvaluateCalcRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	arguments := make([]opensysml.Value, 0, len(req.Arguments))
	for _, argument := range req.Arguments {
		converted, ok := valueFromProto(argument)
		if !ok {
			return nil, errNonNumericVector
		}
		arguments = append(arguments, converted)
	}
	calculation, err := c.api.Calculate(ctx, c.model(req.ModelHash), req.SymbolId,
		opensysml.CalcArguments(arguments...), opensysml.CalcEngine(req.Engine))
	var verifyErr *opensysml.VerifyError
	if errors.As(err, &verifyErr) {
		return &pb.EvaluateCalcResponse{
			Error:         verifyErr.Message,
			FailureReason: pb.FailureReason(verifyErr.Reason),
			Diagnostics:   diagnosticsToProto(verifyErr.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.EvaluateCalcResponse{
		Result:      valueToProto(calculation.Result),
		Diagnostics: diagnosticsToProto(calculation.Diagnostics),
		Engine:      calculation.Standing.Engine,
		Strength:    calculation.Standing.Strength,
		Bounds:      boundsToProto(calculation.Standing.Bounds),
	}
	for _, output := range calculation.Outputs {
		response.Outputs = append(response.Outputs, &pb.CalcOutput{
			Name:  output.Name,
			Value: valueToProto(output.Value),
		})
	}
	return response, nil
}

func (c *pkgClient) runAnalysis(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.RunAnalysisRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	opts := []opensysml.AnalysisOption{
		opensysml.Subject(req.SubjectSymbolId), opensysml.Schedule(req.Schedule), opensysml.Engine(req.Engine),
	}
	for _, argument := range req.Arguments {
		converted, ok := valueFromProto(argument)
		if !ok {
			return nil, errNonNumericVector
		}
		opts = append(opts, opensysml.Arguments(converted))
	}
	for _, name := range slices.Sorted(maps.Keys(req.NamedArguments)) {
		converted, ok := valueFromProto(req.NamedArguments[name])
		if !ok {
			return nil, errNonNumericVector
		}
		opts = append(opts, opensysml.Argument(name, converted))
	}
	analysis, err := c.api.RunAnalysis(ctx, c.model(req.ModelHash), req.SymbolId, opts...)
	var verifyErr *opensysml.VerifyError
	if errors.As(err, &verifyErr) {
		return &pb.RunAnalysisResponse{
			Error:         verifyErr.Message,
			FailureReason: pb.FailureReason(verifyErr.Reason),
			Diagnostics:   diagnosticsToProto(verifyErr.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return analysisToProto(analysis), nil
}

func analysisToProto(analysis *opensysml.Analysis) *pb.RunAnalysisResponse {
	response := &pb.RunAnalysisResponse{
		Instances:            instancesToProto(analysis.Instances),
		Diagnostics:          diagnosticsToProto(analysis.Diagnostics),
		VerificationVerdicts: verificationVerdictsToProto(analysis.Verifications),
		Engine:               analysis.Standing.Engine,
		Strength:             analysis.Standing.Strength,
		Bounds:               boundsToProto(analysis.Standing.Bounds),
		Outputs:              calcOutputsToProto(analysis.Outputs),
	}
	for i := range analysis.Verdicts {
		response.Verdicts = append(response.Verdicts, verdictToProto(&analysis.Verdicts[i]))
	}
	return response
}

func calcOutputsToProto(outputs []opensysml.CalcOutput) []*pb.CalcOutput {
	out := make([]*pb.CalcOutput, 0, len(outputs))
	for _, output := range outputs {
		out = append(out, &pb.CalcOutput{Name: output.Name, Value: valueToProto(output.Value)})
	}
	return out
}

func sweepRowsToProto(rows []opensysml.RunRow) []*pb.SweepRow {
	out := make([]*pb.SweepRow, 0, len(rows))
	for i := range rows {
		row := &pb.SweepRow{
			Inputs:        calcOutputsToProto(rows[i].Inputs),
			Outputs:       calcOutputsToProto(rows[i].Outputs),
			ElapsedMicros: rows[i].Elapsed.Microseconds(),
			Error:         rows[i].Error,
			FailureReason: pb.FailureReason(rows[i].Reason),
		}
		for _, evaluation := range rows[i].Evaluations {
			converted := &pb.CaseEvaluation{
				FunctionId: evaluation.FunctionID, Result: valueToProto(evaluation.Result),
				Error: evaluation.Error, Selected: evaluation.Selected, Tied: evaluation.Tied,
			}
			for _, argument := range evaluation.Arguments {
				converted.Arguments = append(converted.Arguments, valueToProto(argument))
			}
			row.Evaluations = append(row.Evaluations, converted)
		}
		for j := range rows[i].Verdicts {
			row.Verdicts = append(row.Verdicts, verdictToProto(&rows[i].Verdicts[j]))
		}
		out = append(out, row)
	}
	return out
}

func (c *pkgClient) runSweep(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.RunSweepRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	opts := []opensysml.SweepOption{
		opensysml.SweepSubject(req.SubjectSymbolId), opensysml.SweepSamples(req.Samples),
		opensysml.SweepSeed(req.Seed), opensysml.SweepEngine(req.Engine),
	}
	for _, value := range req.Arguments {
		converted, ok := valueFromProto(value)
		if !ok {
			return nil, errNonNumericVector
		}
		opts = append(opts, opensysml.SweepArguments(converted))
	}
	for _, name := range slices.Sorted(maps.Keys(req.NamedArguments)) {
		converted, ok := valueFromProto(req.NamedArguments[name])
		if !ok {
			return nil, errNonNumericVector
		}
		opts = append(opts, opensysml.SweepArgument(name, converted))
	}
	ranges := make([]opensysml.SweepRange, 0, len(req.Ranges))
	for _, r := range req.Ranges {
		converted := opensysml.SweepRange{Parameter: r.Parameter}
		for _, bound := range []struct {
			into *opensysml.Value
			from *pb.Value
		}{{&converted.Start, r.Start}, {&converted.End, r.End}, {&converted.Step, r.Step}} {
			if bound.from == nil {
				continue
			}
			value, ok := valueFromProto(bound.from)
			if !ok {
				return nil, errNonNumericVector
			}
			*bound.into = value
		}
		ranges = append(ranges, converted)
	}
	sweep, err := c.api.Sweep(ctx, c.model(req.ModelHash), req.SymbolId, ranges, opts...)
	var verifyErr *opensysml.VerifyError
	if errors.As(err, &verifyErr) {
		return &pb.RunSweepResponse{
			Error:         verifyErr.Message,
			FailureReason: pb.FailureReason(verifyErr.Reason),
			Diagnostics:   diagnosticsToProto(verifyErr.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return &pb.RunSweepResponse{
		Rows:        sweepRowsToProto(sweep.Rows),
		Parameters:  sweep.Parameters,
		Sampled:     sweep.Sampled,
		Seed:        sweep.Seed,
		Diagnostics: diagnosticsToProto(sweep.Diagnostics),
		Instances:   instancesToProto(sweep.Instances),
		Engine:      sweep.Engine,
		Strength:    sweep.Strength,
		Bounds:      boundsToProto(sweep.Bounds),
	}, nil
}

func (c *pkgClient) runRuns(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.RunRunsRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	inputs := make(map[string]opensysml.Value, len(req.Inputs))
	for name, value := range req.Inputs {
		input, converted := valueFromProto(value)
		if !converted {
			return nil, errNonNumericVector
		}
		inputs[name] = input
	}
	opts := []opensysml.RunsOption{
		opensysml.RunsInputs(inputs), opensysml.RunsPerformer(req.PerformerSymbolId),
		opensysml.RunsSubject(req.SubjectSymbolId), opensysml.RunsDraws(req.Draws),
		opensysml.RunsClockStep(req.ClockStep), opensysml.RunsObserve(req.Observe...),
		opensysml.RunsEngine(req.Engine),
	}
	if req.Seed != nil {
		opts = append(opts, opensysml.RunsSeed(*req.Seed))
	}
	for _, value := range req.Arguments {
		converted, ok := valueFromProto(value)
		if !ok {
			return nil, errNonNumericVector
		}
		opts = append(opts, opensysml.RunsArguments(converted))
	}
	for _, name := range slices.Sorted(maps.Keys(req.NamedArguments)) {
		converted, ok := valueFromProto(req.NamedArguments[name])
		if !ok {
			return nil, errNonNumericVector
		}
		opts = append(opts, opensysml.RunsArgument(name, converted))
	}
	var runs *opensysml.Runs
	var err error
	if req.AnalysisSymbolId != "" {
		runs, err = c.api.RunMonteCarlo(ctx, c.model(req.ModelHash), req.AnalysisSymbolId, req.Runs, opts...)
	} else {
		runs, err = c.api.RunAction(ctx, c.model(req.ModelHash), req.ActionSymbolId, req.Runs, opts...)
	}
	var verifyErr *opensysml.VerifyError
	if errors.As(err, &verifyErr) {
		return &pb.RunRunsResponse{
			Error:         verifyErr.Message,
			FailureReason: pb.FailureReason(verifyErr.Reason),
			Diagnostics:   diagnosticsToProto(verifyErr.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return runsToProto(runs), nil
}

func runsToProto(runs *opensysml.Runs) *pb.RunRunsResponse {
	out := &pb.RunRunsResponse{
		Rows:        sweepRowsToProto(runs.Rows),
		Observables: runs.Observables,
		Lines:       runs.Lines,
		Outputs:     calcOutputsToProto(runs.Outputs),
		Unconcluded: runs.Unconcluded,
		Instances:   instancesToProto(runs.Instances),
		Diagnostics: diagnosticsToProto(runs.Diagnostics),
		Engine:      runs.Standing.Engine,
		Strength:    runs.Standing.Strength,
		Bounds:      boundsToProto(runs.Standing.Bounds),
		Seed:        runs.Seed,
	}
	for i := range runs.Verdicts {
		out.Verdicts = append(out.Verdicts, verdictToProto(&runs.Verdicts[i]))
	}
	for _, d := range runs.Distributions {
		dist := &pb.RunDistribution{
			Name: d.Name, Unit: d.Unit, Count: d.Count, Numeric: d.Numeric, Deviation: d.Deviation,
		}
		if d.Numeric {
			dist.Min, dist.Max, dist.Mean = valueToProto(d.Min), valueToProto(d.Max), valueToProto(d.Mean)
		}
		for _, p := range d.Percentiles {
			dist.Percentiles = append(dist.Percentiles, &pb.RunPercentile{Percentile: p.Percentile, Value: valueToProto(p.Value)})
		}
		for _, b := range d.Histogram {
			dist.Histogram = append(dist.Histogram, &pb.RunHistogramBin{Low: valueToProto(b.Low), High: valueToProto(b.High), Count: b.Count})
		}
		for _, v := range d.Values {
			dist.Values = append(dist.Values, &pb.RunCountedValue{Value: valueToProto(v.Value), Count: v.Count})
		}
		out.Distributions = append(out.Distributions, dist)
	}
	return out
}

func (c *pkgClient) selfCheck(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.SelfCheckRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	check, err := c.api.SelfCheck(ctx, c.model(req.ModelHash), req.SelfCheckPackage...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.SelfCheckResponse{Error: failure.Message, Diagnostics: diagnosticsToProto(failure.Diagnostics)}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	out := &pb.SelfCheckResponse{
		Status: check.Status, Elements: check.Elements, Checks: check.Checks, Violations: check.Violations,
		Unevaluated: check.Unevaluated, EvaluationErrors: check.EvaluationErrors, Summary: check.Summary,
		Diagnostics: diagnosticsToProto(check.Diagnostics),
	}
	for _, f := range check.Findings {
		out.Findings = append(out.Findings, &pb.SelfCheckFinding{
			Status: f.Status, Subject: f.Subject, Location: f.Location, Constraint: f.Constraint,
			Element: f.Element, Message: f.Message, Line: f.Line,
		})
	}
	for _, name := range slices.Sorted(maps.Keys(check.Applications)) {
		out.Applications = append(out.Applications, &pb.SelfCheckApplication{Constraint: name, Count: check.Applications[name]})
	}
	return out, nil
}

func (c *pkgClient) recordRun(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.RecordRunRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	opts := []opensysml.RecordOption{
		opensysml.RecordSubject(req.SubjectSymbolId), opensysml.RecordInto(req.RecordInto), opensysml.RecordEngine(req.Engine),
	}
	for _, value := range req.Arguments {
		converted, ok := valueFromProto(value)
		if !ok {
			return nil, errNonNumericVector
		}
		opts = append(opts, opensysml.RecordArguments(converted))
	}
	for _, name := range slices.Sorted(maps.Keys(req.NamedArguments)) {
		converted, ok := valueFromProto(req.NamedArguments[name])
		if !ok {
			return nil, errNonNumericVector
		}
		opts = append(opts, opensysml.RecordArgument(name, converted))
	}
	for _, r := range req.Ranges {
		start, ok1 := valueFromProto(r.Start)
		end, ok2 := valueFromProto(r.End)
		step, ok3 := valueFromProto(r.Step)
		if !ok1 || !ok2 || !ok3 {
			return nil, errNonNumericVector
		}
		opts = append(opts, opensysml.RecordRange(r.Parameter, start, end, step))
	}
	if req.Runs > 0 {
		var seed uint64
		if req.Seed != nil {
			seed = *req.Seed
		}
		opts = append(opts, opensysml.RecordSample(req.Runs, seed))
	}
	recording, err := c.api.RecordRun(ctx, c.model(req.ModelHash), req.AnalysisSymbolId, opts...)
	var verifyErr *opensysml.VerifyError
	if errors.As(err, &verifyErr) {
		return &pb.RecordRunResponse{
			Error:         verifyErr.Message,
			FailureReason: pb.FailureReason(verifyErr.Reason),
			Diagnostics:   diagnosticsToProto(verifyErr.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	out := &pb.RecordRunResponse{
		Package: recording.Package, Definition: recording.Definition, Records: recording.Records,
		Source: recording.Source, Content: recording.Content, Skipped: recording.Skipped,
		Reasons: recording.Reasons, ModelHash: recording.ModelHash, Diagnostics: diagnosticsToProto(recording.Diagnostics),
	}
	switch {
	case recording.Run != nil:
		out.Run = analysisToProto(recording.Run)
	case recording.Sample != nil:
		out.Sample = runsToProto(recording.Sample)
	default:
		out.Sweep = &pb.RunSweepResponse{Rows: sweepRowsToProto(recording.Sweep)}
	}
	for _, d := range recording.Documents {
		out.Documents = append(out.Documents, &pb.EditedDocument{Name: d.Name, Content: d.Content})
	}
	return out, nil
}

func (c *pkgClient) query(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.QueryRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	model := c.model(req.ModelHash)
	var elements []opensysml.QueryElement
	var err error
	switch {
	case req.OslcQuery != "":
		elements, err = c.api.QueryOSLC(ctx, model, req.OslcQuery)
	default:
		query, converted := queryFromProto(req.Query)
		if !converted {
			return nil, &uncoveredError{reason: "the public Go API cannot send a query with no comparison operator"}
		}
		elements, err = c.api.Query(ctx, model, query)
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.QueryResponse{}
	for _, element := range elements {
		response.Elements = append(response.Elements, &pb.QueryResultElement{
			Id:         element.ID,
			Type:       element.Type,
			Properties: element.Properties,
		})
	}
	return response, nil
}

func (c *pkgClient) getElementProperties(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.GetElementPropertiesRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	var read *opensysml.ElementProperties
	var err error
	model, element := c.model(req.ModelHash), req.ElementId
	switch {
	case req.IncludeImplied && req.Lookup == pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME:
		read, err = c.api.ElementPropertiesByNameIncludingImplied(ctx, model, element, req.Properties...)
	case req.IncludeImplied && req.Lookup == pb.LookupKind_LOOKUP_KIND_ELEMENT_ID:
		read, err = c.api.ElementPropertiesByIDIncludingImplied(ctx, model, element, req.Properties...)
	case req.IncludeImplied:
		read, err = c.api.ElementPropertiesIncludingImplied(ctx, model, element, req.Properties...)
	case req.Lookup == pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME:
		read, err = c.api.ElementPropertiesByName(ctx, c.model(req.ModelHash), req.ElementId, req.Properties...)
	case req.Lookup == pb.LookupKind_LOOKUP_KIND_ELEMENT_ID:
		read, err = c.api.ElementPropertiesByID(ctx, c.model(req.ModelHash), req.ElementId, req.Properties...)
	default:
		read, err = c.api.ElementProperties(ctx, c.model(req.ModelHash), req.ElementId, req.Properties...)
	}
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.GetElementPropertiesResponse{Error: failure.Message}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.GetElementPropertiesResponse{Element: elementRefToProto(read.Element)}
	for _, property := range read.Properties {
		response.Properties = append(response.Properties, elementPropertyToProto(property))
	}
	return response, nil
}

func (c *pkgClient) invokeElementOperation(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.InvokeElementOperationRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	if req.Lookup != pb.LookupKind_LOOKUP_KIND_UNSPECIFIED {
		return nil, &uncoveredError{reason: "the public Go API invokes an operation on an element named by the legacy lookup only"}
	}
	arguments := make([]opensysml.OperationArgument, 0, len(req.Arguments))
	for _, argument := range req.Arguments {
		converted := opensysml.OperationArgument{Name: argument.Name}
		for _, value := range argument.Values {
			converted.Values = append(converted.Values, propertyValueFromProto(value))
		}
		arguments = append(arguments, converted)
	}
	result, err := c.api.InvokeOperation(ctx, c.model(req.ModelHash), req.ElementId, req.Operation, arguments...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.InvokeElementOperationResponse{Error: failure.Message}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.InvokeElementOperationResponse{
		Element: elementRefToProto(result.Element),
		Result: &pb.ElementOperationResult{
			Name: result.Name, DefiningClass: result.DefiningClass, Many: result.Many, Unsupported: result.Unsupported,
		},
	}
	for _, value := range result.Values {
		response.Result.Values = append(response.Result.Values, propertyValueToProto(value))
	}
	return response, nil
}

func elementPropertyToProto(property opensysml.ElementProperty) *pb.ElementProperty {
	converted := &pb.ElementProperty{
		Name:          property.Name,
		DefiningClass: property.DefiningClass,
		Many:          property.Many,
		Derived:       property.Derived,
		Unsupported:   property.Unsupported,
	}
	for _, value := range property.Values {
		converted.Values = append(converted.Values, propertyValueToProto(value))
	}
	return converted
}

func annotationsToProto(annotations []opensysml.Annotation) []*pb.AnnotationInfo {
	var out []*pb.AnnotationInfo
	for _, annotation := range annotations {
		out = append(out, &pb.AnnotationInfo{
			Id: annotation.ID, Body: annotation.Body, Locale: annotation.Locale, Language: annotation.Language,
		})
	}
	return out
}

func elementRefToProto(ref opensysml.ElementRef) *pb.ElementRef {
	return &pb.ElementRef{Id: ref.ID, QualifiedName: ref.QualifiedName, Metaclass: ref.Metaclass}
}

func propertyValueToProto(value opensysml.PropertyValue) *pb.ElementPropertyValue {
	switch {
	case value.Element != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_Element{Element: elementRefToProto(*value.Element)}}
	case value.String != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_StringValue{StringValue: *value.String}}
	case value.Bool != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_BoolValue{BoolValue: *value.Bool}}
	case value.Int != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_IntValue{IntValue: *value.Int}}
	case value.Real != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_RealValue{RealValue: *value.Real}}
	case value.Number != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_Number{Number: *value.Number}}
	}
	return &pb.ElementPropertyValue{}
}

func propertyValueFromProto(value *pb.ElementPropertyValue) opensysml.PropertyValue {
	switch v := value.GetValue().(type) {
	case *pb.ElementPropertyValue_Element:
		return opensysml.PropertyValue{Element: &opensysml.ElementRef{
			ID: v.Element.GetId(), QualifiedName: v.Element.GetQualifiedName(), Metaclass: v.Element.GetMetaclass(),
		}}
	case *pb.ElementPropertyValue_StringValue:
		return opensysml.PropertyValue{String: &v.StringValue}
	case *pb.ElementPropertyValue_BoolValue:
		return opensysml.PropertyValue{Bool: &v.BoolValue}
	case *pb.ElementPropertyValue_IntValue:
		return opensysml.PropertyValue{Int: &v.IntValue}
	case *pb.ElementPropertyValue_RealValue:
		return opensysml.PropertyValue{Real: &v.RealValue}
	case *pb.ElementPropertyValue_Number:
		return opensysml.PropertyValue{Number: &v.Number}
	}
	return opensysml.PropertyValue{}
}

func (c *pkgClient) runDocumentQuery(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.RunDocumentQueryRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	bindings := make([]opensysml.Binding, 0, len(req.Bindings))
	for _, binding := range req.Bindings {
		converted := opensysml.Binding{Parameter: binding.Parameter}
		for _, value := range binding.Values {
			converted.Values = append(converted.Values, cellFromProto(value))
		}
		bindings = append(bindings, converted)
	}
	var (
		rows *opensysml.Rows
		err  error
	)
	if req.InlineQuery != "" {
		rows, err = c.api.RunInlineDocumentQuery(ctx, c.model(req.ModelHash), req.InlineQuery, bindings...)
	} else {
		rows, err = c.api.RunDocumentQuery(ctx, c.model(req.ModelHash), req.QueryId, bindings...)
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.RunDocumentQueryResponse{}
	for _, column := range rows.Columns {
		response.Columns = append(response.Columns, &pb.DocumentQueryColumn{Name: column})
	}
	for _, row := range rows.Rows {
		converted := &pb.DocumentQueryRow{Element: cellToProto(row.Element)}
		if row.Verdict != nil {
			converted.Element = cellToProto(*row.Verdict)
		}
		if row.Object != nil {
			converted.Element = cellToProto(*row.Object)
		}
		if row.State != nil {
			converted.Element = cellToProto(*row.State)
		}
		if row.Event != nil {
			converted.Element = cellToProto(*row.Event)
		}
		for _, cell := range row.Cells {
			values := &pb.DocumentQueryCell{}
			for _, value := range cell {
				values.Values = append(values.Values, cellToProto(value))
			}
			converted.Cells = append(converted.Cells, values)
		}
		response.Rows = append(response.Rows, converted)
	}
	return response, nil
}

func (c *pkgClient) renderDocument(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.RenderDocumentRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	markdown, err := c.api.RenderDocument(ctx, c.model(req.ModelHash), req.DocumentId)
	if err != nil {
		return nil, apiError(err)
	}
	return &pb.RenderDocumentResponse{Markdown: markdown}, nil
}

func (c *pkgClient) exportGraphs(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ExportGraphsRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	graphs, err := c.api.ExportGraphs(ctx, c.model(req.ModelHash), req.Subject)
	if err != nil {
		return nil, apiError(err)
	}
	// #nosec G115 -- the version came off the wire as int32.
	return &pb.ExportGraphsResponse{
		Content: graphs.Content, Version: int32(graphs.Version), Subject: graphs.Subject,
	}, nil
}

func (c *pkgClient) importData(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ImportDataRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	imports := make([]opensysml.DataImport, 0, len(req.Imports))
	for _, item := range req.Imports {
		imports = append(imports, opensysml.DataImport{
			Name: item.Name, Content: item.Content, Format: item.ImportFormat, Map: item.ImportMap,
		})
	}
	var opts []opensysml.ImportOption
	if req.ImportDryRun {
		opts = append(opts, opensysml.ImportDryRun())
	}
	if req.AcceptDocuments {
		opts = append(opts, opensysml.ImportAcceptDocuments())
	}
	result, err := c.api.ImportData(ctx, c.model(req.ModelHash), imports, opts...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.ImportDataResponse{Error: failure.Message, Diagnostics: diagnosticsToProto(failure.Diagnostics)}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.ImportDataResponse{
		Content:     result.Content,
		ModelHash:   result.ModelHash,
		Diagnostics: diagnosticsToProto(result.Diagnostics),
	}
	for _, file := range result.Files {
		converted := &pb.ImportedFile{Name: file.Name, Values: file.Values, Elements: file.Elements}
		for _, a := range file.Assignments {
			converted.Assignments = append(converted.Assignments, &pb.ImportedValue{
				Element: a.Element, Feature: a.Feature, Value: a.Value,
				Redefines: a.Redefines, Where: a.Where, Description: a.Description,
			})
		}
		response.Files = append(response.Files, converted)
	}
	for _, doc := range result.Documents {
		response.Documents = append(response.Documents, &pb.EditedDocument{Name: doc.Name, Content: doc.Content})
	}
	return response, nil
}

func (c *pkgClient) importDiagram(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ImportDiagramRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	var opts []opensysml.ImportDiagramOption
	if req.View != "" {
		opts = append(opts, opensysml.ImportDiagramView(req.View))
	}
	if req.Inline {
		opts = append(opts, opensysml.ImportDiagramInline())
	}
	if req.DryRun {
		opts = append(opts, opensysml.ImportDiagramDryRun())
	}
	if req.AcceptDocuments {
		opts = append(opts, opensysml.ImportDiagramAcceptDocuments())
	}
	if req.Structure {
		opts = append(opts, opensysml.ImportDiagramStructure())
	}
	result, err := c.api.ImportDiagram(ctx, c.model(req.ModelHash), req.Content, opts...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.ImportDiagramResponse{Error: failure.Message, Diagnostics: diagnosticsToProto(failure.Diagnostics)}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.ImportDiagramResponse{
		View: result.View, Unmatched: result.Unmatched, Unknown: result.Unknown, Deleted: result.Deleted,
		Notices: result.Notices, Content: result.Content, ModelHash: result.ModelHash,
	}
	for _, e := range result.Edits {
		response.Edits = append(response.Edits, &pb.DiagramEdit{Kind: e.Kind, Target: e.Target, NewName: e.NewName, Label: e.Label, Cell: e.Cell})
	}
	for _, doc := range result.Documents {
		response.Documents = append(response.Documents, &pb.EditedDocument{Name: doc.Name, Content: doc.Content})
	}
	return response, nil
}

func (c *pkgClient) compareResults(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.CompareResultsRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	opts := []opensysml.CompareOption{
		opensysml.CompareActions(req.Actions...), opensysml.CompareRuns(req.Runs),
		opensysml.CompareDraws(req.Draws), opensysml.CompareEngine(req.Engine),
	}
	if req.Seed != nil {
		opts = append(opts, opensysml.CompareSeed(*req.Seed))
	}
	if req.ClockStep != nil {
		opts = append(opts, opensysml.CompareClockStep(*req.ClockStep))
	}
	for _, pair := range req.Observe {
		opts = append(opts, opensysml.CompareObserve(pair.Stored, pair.Feature))
	}
	comparison, err := c.api.CompareResults(ctx, c.model(req.ModelHash), req.Results, opts...)
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.CompareResultsResponse{Error: failure.Message, Diagnostics: diagnosticsToProto(failure.Diagnostics)}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.CompareResultsResponse{
		Source:      comparison.Source,
		Diagnostics: diagnosticsToProto(comparison.Diagnostics),
		Engine:      comparison.Standing.Engine,
		Strength:    comparison.Standing.Strength,
		Bounds:      boundsToProto(comparison.Standing.Bounds),
	}
	for i := range comparison.Configurations {
		response.Configurations = append(response.Configurations, configurationToProto(&comparison.Configurations[i]))
	}
	return response, nil
}

func configurationToProto(cfg *opensysml.ConfigurationComparison) *pb.ConfigurationComparison {
	out := &pb.ConfigurationComparison{
		Id: cfg.ID, Name: cfg.Name, Behavior: cfg.Behavior, Target: cfg.Target,
		ResultLocation: cfg.ResultLocation, Status: cfg.Status, Unresolved: cfg.Unresolved,
		StoredRuns: cfg.StoredRuns, StoredSnapshots: cfg.StoredSnapshots,
		Runs: cfg.Runs, Completed: cfg.Completed, Draws: cfg.Draws, Seed: cfg.Seed,
		ClockStep: cfg.ClockStep, Errors: cfg.Errors, Notes: cfg.Notes, Lines: cfg.Lines,
	}
	for _, row := range cfg.Rows {
		out.Rows = append(out.Rows, &pb.SweepRow{
			Inputs: namedValuesToProto(row.Inputs), Outputs: namedValuesToProto(row.Outputs), Error: row.Error,
		})
	}
	for i := range cfg.Observables {
		out.Observables = append(out.Observables, observableToProto(&cfg.Observables[i]))
	}
	return out
}

func namedValuesToProto(values map[string]opensysml.Value) []*pb.CalcOutput {
	out := make([]*pb.CalcOutput, 0, len(values))
	for _, name := range slices.Sorted(maps.Keys(values)) {
		out = append(out, &pb.CalcOutput{Name: name, Value: valueToProto(values[name])})
	}
	return out
}

func observableToProto(o *opensysml.ObservableComparison) *pb.ObservableComparison {
	out := &pb.ObservableComparison{
		Stored: o.Stored, Feature: o.Feature, Unit: o.Unit, Pooled: o.Pooled, Unstored: o.Unstored,
		Produced: o.Produced, Compared: o.Compared, Notes: o.Notes,
		Tool: distributionToProto(o.Tool), Run: distributionToProto(o.Run),
	}
	if o.Difference != nil {
		out.Difference = &pb.StatisticDifference{
			Min: o.Difference.Min, Mean: o.Difference.Mean, P50: o.Difference.P50, P90: o.Difference.P90, Max: o.Difference.Max,
		}
	}
	if o.Declared != nil {
		declared := &pb.CaseStatistics{Analysis: o.Declared.Analysis, Notes: o.Declared.Notes}
		for _, row := range o.Declared.Rows {
			declared.Rows = append(declared.Rows, &pb.CaseStatistic{
				Statistic: row.Statistic, Of: row.Of, Tool: row.Tool, Run: row.Run, Difference: row.Difference,
			})
		}
		out.Declared = declared
	}
	return out
}

func distributionToProto(d *opensysml.ComparedDistribution) *pb.ComparedDistribution {
	if d == nil {
		return nil
	}
	return &pb.ComparedDistribution{
		Count: d.Count, Min: d.Min, Mean: d.Mean, P50: d.P50, P90: d.P90, Max: d.Max, Deviation: d.Deviation,
	}
}

func (c *pkgClient) renderView(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.RenderViewRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	options := []opensysml.RenderViewOption{
		opensysml.WithShow(req.Show...), opensysml.WithDepth(int(req.Depth)), opensysml.WithCompartments(req.Compartments),
		opensysml.WithRoles(req.Roles),
		opensysml.WithForm(req.Form), opensysml.WithPalette(req.Palette), opensysml.WithStyle(req.Style),
		opensysml.WithLines(req.Lines), opensysml.WithDirection(req.Direction), opensysml.WithLink(req.Link),
		opensysml.WithUnplaced(req.Unplaced),
	}
	if req.Ports == "full" {
		options = append(options, opensysml.WithFullPorts())
	}
	rendered, err := c.api.RenderView(ctx, c.model(req.ModelHash), req.View, options...)
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.RenderViewResponse{
		View: rendered.View, Kind: rendered.Kind, Stated: rendered.Stated,
		Columns: rendered.Columns, Notices: rendered.Notices, Text: rendered.Text,
	}
	if rendered.Canvas != nil {
		response.Canvas = &pb.RenderCanvas{
			Unit: rendered.Canvas.Unit, Width: rendered.Canvas.Width, Height: rendered.Canvas.Height,
			HasSize: rendered.Canvas.HasSize,
		}
	}
	for _, node := range rendered.Nodes {
		origin, err := renderSpanToProto(node.Origin)
		if err != nil {
			return nil, fmt.Errorf("convert RenderView node %q origin: %w", node.Name, err)
		}
		converted := &pb.RenderNode{
			Id: node.ID, ElementId: node.ElementID, Kind: node.Kind, Name: node.Name, NameSynthesized: node.NameSynthesized,
			Type: node.Type, Detail: node.Detail, Text: node.Text, StandIn: node.StandIn, Parent: node.Parent,
			Shape: node.Shape, Origin: origin,
		}
		for _, port := range node.Ports {
			converted.Ports = append(converted.Ports, &pb.RenderPort{
				Id: port.ID, ElementId: port.ElementID, Name: port.Name, Type: port.Type, Direction: port.Direction,
			})
		}
		if node.Geometry != nil {
			converted.Geometry = &pb.RenderGeometry{
				X: node.Geometry.X, Y: node.Geometry.Y, Width: node.Geometry.Width, Height: node.Geometry.Height,
				HasSize: node.Geometry.HasSize, Collapsed: node.Geometry.Collapsed,
				KeywordHidden: node.Geometry.KeywordHidden,
			}
		}
		converted.Style = renderStyleToProto(node.Style)
		response.Nodes = append(response.Nodes, converted)
	}
	for _, edge := range rendered.Edges {
		origin, err := renderSpanToProto(edge.Origin)
		if err != nil {
			return nil, fmt.Errorf("convert RenderView edge %q origin: %w", edge.Name, err)
		}
		converted := &pb.RenderEdge{
			From: edge.From, To: edge.To, FromPort: edge.FromPort, ToPort: edge.ToPort,
			Label: edge.Label, Name: edge.Name, Kind: edge.Kind, ElementId: edge.ElementID, Origin: origin,
			Style: renderStyleToProto(edge.Style),
		}
		for _, point := range edge.Route {
			converted.Route = append(converted.Route, &pb.RenderPoint{X: point.X, Y: point.Y})
		}
		response.Edges = append(response.Edges, converted)
	}
	for _, row := range rendered.Rows {
		origin, err := renderSpanToProto(row.Origin)
		if err != nil {
			return nil, fmt.Errorf("convert RenderView row origin: %w", err)
		}
		response.Rows = append(response.Rows, &pb.RenderRow{
			Cells: row.Cells, Origin: origin,
		})
	}
	for _, note := range rendered.Notes {
		origin, err := renderSpanToProto(note.Origin)
		if err != nil {
			return nil, fmt.Errorf("convert RenderView note origin: %w", err)
		}
		response.Notes = append(response.Notes, &pb.RenderNote{
			Text: note.Text, Anchor: note.Anchor, EdgeFrom: note.EdgeFrom, EdgeTo: note.EdgeTo,
			X: note.X, Y: note.Y, Width: note.Width, Height: note.Height, HasSize: note.HasSize,
			Origin: origin,
		})
	}
	return response, nil
}

func renderSpanToProto(span *opensysml.Span) (*pb.Span, error) {
	if span == nil {
		return nil, nil
	}
	coordinates := [4]int{span.StartLine, span.StartCol, span.EndLine, span.EndCol}
	converted := [4]int32{}
	for i, coordinate := range coordinates {
		if coordinate < math.MinInt32 || coordinate > math.MaxInt32 {
			return nil, fmt.Errorf("span coordinate %d is outside the int32 range", coordinate)
		}
		converted[i] = int32(coordinate)
	}
	return &pb.Span{File: span.File, StartLine: converted[0], StartCol: converted[1], EndLine: converted[2], EndCol: converted[3]}, nil
}

func renderStyleToProto(style *opensysml.RenderStyle) *pb.RenderStyle {
	if style == nil {
		return nil
	}
	return &pb.RenderStyle{
		Fill: style.Fill, Line: style.Line, Text: style.Text, Font: style.Font, FontSize: style.FontSize,
		Bold: style.Bold, Italic: style.Italic, LineWidth: style.LineWidth,
	}
}

func (c *pkgClient) migrate(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.MigrateRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	var opts []opensysml.MigrateOption
	if req.FromFormat != "" {
		opts = append(opts, opensysml.WithV1Format(opensysml.Format(req.FromFormat)))
	}
	if req.Report {
		opts = append(opts, opensysml.WithMigrationReport())
	}
	if req.Results {
		opts = append(opts, opensysml.WithMigrationResults())
	}
	switch layout := req.Layout.(type) {
	case *pb.MigrateRequest_LayoutPath:
		opts = append(opts, opensysml.WithLayoutFile(layout.LayoutPath))
	case *pb.MigrateRequest_LayoutContent:
		opts = append(opts, opensysml.WithLayout(layout.LayoutContent))
	}
	if req.ImageBaseUrl != "" {
		opts = append(opts, opensysml.WithImageBaseURL(req.ImageBaseUrl))
	}
	if req.ProjectId != "" {
		opts = append(opts, opensysml.WithProjectID(req.ProjectId))
	}
	if req.Strict {
		opts = append(opts, opensysml.WithStrict())
	}
	var migration *opensysml.Migration
	var err error
	switch source := req.Source.(type) {
	case *pb.MigrateRequest_FilePath:
		migration, err = c.api.MigrateFile(ctx, source.FilePath, opensysml.Format(req.ToFormat), opts...)
	case *pb.MigrateRequest_Content:
		migration, err = c.api.MigrateSource(ctx, source.Content, opensysml.Format(req.ToFormat), opts...)
	default:
		return nil, &uncoveredError{reason: "the public Go API cannot send a migration naming no source"}
	}
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.MigrateResponse{Error: failure.Message}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.MigrateResponse{
		Content:            migration.Content,
		FromFormat:         string(migration.From),
		ToFormat:           string(migration.To),
		Stability:          stabilityOf(migration.Experimental),
		Experimental:       migration.Experimental,
		ExperimentalNotice: migration.ExperimentalNotice,
		Results:            migration.Results,
	}
	if report := migration.Report; report != nil {
		// #nosec G115 -- the counts came off the wire as int32.
		response.Report = &pb.MigrationReport{
			Source:       report.Source,
			Exporter:     report.Exporter,
			Summary:      report.Summary,
			Mapped:       int32(report.Mapped),
			Approximated: int32(report.Approximated),
			Unmapped:     int32(report.Unmapped),
			Skipped:      int32(report.Skipped),
			Text:         report.Text,
		}
		for _, entry := range report.Entries {
			response.Report.Entries = append(response.Report.Entries, &pb.MigrationEntry{
				Id: entry.ID, Kind: entry.Kind, Name: entry.Name,
				Target: entry.Target, Verdict: entry.Verdict, Note: entry.Note,
			})
		}
	}
	for _, path := range slices.Sorted(maps.Keys(migration.Files)) {
		response.Files = append(response.Files, &pb.MigrationFile{Path: path, Content: migration.Files[path]})
	}
	return response, nil
}

func (c *pkgClient) convert(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ConvertRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	var opts []opensysml.ConvertOption
	if req.FromFormat != "" {
		opts = append(opts, opensysml.WithFromFormat(opensysml.Format(req.FromFormat)))
	}
	if req.TolerateSyntaxErrors {
		opts = append(opts, opensysml.WithTolerateSyntaxErrors())
	}
	var conversion *opensysml.Conversion
	var err error
	switch source := req.Source.(type) {
	case *pb.ConvertRequest_ModelHash:
		if req.FromFormat != "" {
			return nil, &uncoveredError{
				reason: "the public Go API reads a parsed model as the notation the parse read",
			}
		}
		conversion, err = c.api.Convert(ctx, c.model(source.ModelHash), opensysml.Format(req.ToFormat), opts...)
	case *pb.ConvertRequest_FilePath:
		conversion, err = c.api.ConvertFile(ctx, source.FilePath, opensysml.Format(req.ToFormat), opts...)
	case *pb.ConvertRequest_Content:
		conversion, err = c.api.ConvertSource(ctx, source.Content, opensysml.Format(req.ToFormat), opts...)
	default:
		return nil, &uncoveredError{reason: "the public Go API cannot send a conversion naming no source"}
	}
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.ConvertResponse{
			Error:       failure.Message,
			Diagnostics: diagnosticsToProto(failure.Diagnostics),
		}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return &pb.ConvertResponse{
		Content:            conversion.Content,
		FromFormat:         string(conversion.From),
		ToFormat:           string(conversion.To),
		Experimental:       conversion.Experimental,
		ExperimentalNotice: conversion.ExperimentalNotice,
		Diagnostics:        diagnosticsToProto(conversion.Diagnostics),
	}, nil
}

func (c *pkgClient) applyEdits(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.ApplyEditsRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	edits := make([]opensysml.Edit, 0, len(req.Operations))
	for _, operation := range req.Operations {
		edit, converted := editFromProto(operation)
		if !converted {
			return nil, &uncoveredError{reason: "the public Go API cannot send an edit naming no operation"}
		}
		edits = append(edits, edit)
	}
	model := c.model(req.ModelHash)
	if !req.AcceptDocuments && len(model.Roots) > 1 {
		return nil, &uncoveredError{reason: "the public Go API always accepts documents, so it cannot send a legacy-shaped edit of a model of several"}
	}
	result, err := c.api.ApplyDocumentEdits(ctx, model, req.Document, edits...)
	var editErr *opensysml.EditError
	if errors.As(err, &editErr) {
		response := &pb.ApplyEditsResponse{
			Error:             editErr.Message,
			Failure:           pb.EditFailure(editErr.Failure),
			ReferringElements: editErr.Referring,
			Diagnostics:       diagnosticsToProto(editErr.Diagnostics),
		}
		for _, referrer := range editErr.Referrers {
			response.Referrers = append(response.Referrers, &pb.Referrer{
				Name: referrer.Name, Document: referrer.Document,
			})
		}
		return response, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	response := &pb.ApplyEditsResponse{Diagnostics: diagnosticsToProto(result.Diagnostics)}
	// The wire fills the sole-document content for a model of one document,
	// which the public API carries in Documents alone.
	if len(model.Roots) == 1 && len(result.Documents) == 1 {
		response.Content = result.Documents[0].Content
	}
	for _, document := range result.Documents {
		response.Documents = append(response.Documents, &pb.EditedDocument{
			Name: document.Name, Content: document.Content,
		})
	}
	for _, applied := range result.Applied {
		// #nosec G115 -- source offsets and lengths fit in int32.
		response.Applied = append(response.Applied, &pb.AppliedEdit{
			OperationIndex: int32(applied.Index),
			Target:         applied.Target,
			Offset:         int32(applied.Offset),
			Length:         int32(applied.Length),
			OldText:        applied.OldText,
			NewText:        applied.NewText,
			Document:       applied.Document,
		})
	}
	return response, nil
}

// model answers the handle a hash names: the parse this client made, or a bare
// handle so an unknown hash reaches the service and is refused there.
func (c *pkgClient) model(hash string) *opensysml.Model {
	if model, ok := c.models[hash]; ok {
		return model
	}
	return &opensysml.Model{Hash: hash}
}

// retype copies a dynamic request into its generated type.
func retype(request protoreflect.Message, into proto.Message) error {
	if request == nil {
		return nil
	}
	data, err := proto.Marshal(request.Interface())
	if err != nil {
		return err
	}
	return proto.Unmarshal(data, into)
}

// apiError maps the public API's StatusError back to the gRPC status the
// runner compares, so the documented mapping is itself under test.
func apiError(err error) error {
	var statusErr *opensysml.StatusError
	if errors.As(err, &statusErr) {
		return status.Error(codes.Code(statusErr.Code), statusErr.Message)
	}
	return err
}

// The rebuilds from public types to wire types. Their fidelity is part of what
// the suite checks: a public type that dropped a field would fail comparison.

func symbolToProto(symbol *opensysml.Symbol) *pb.SymbolInfo {
	if symbol == nil {
		return nil
	}
	out := &pb.SymbolInfo{
		Id:                        symbol.ID,
		Name:                      symbol.Name,
		Kind:                      symbol.Kind,
		Metadata:                  symbol.Metadata,
		ChildIds:                  symbol.ChildIDs,
		AnnotatingMetadataIds:     symbol.AnnotatingMetadataIDs,
		WithheldLibraryAttributes: int32(symbol.WithheldLibraryAttributes), // #nosec G115 -- attribute counts are small
		WithheldLibraryMembers:    int32(symbol.WithheldLibraryMembers),    // #nosec G115 -- member counts are small
		ShortName:                 symbol.ShortName,
		OwnerId:                   symbol.OwnerID,
		Metaclass:                 symbol.Metaclass,
		IsIndividual:              symbol.IsIndividual,
		IsComposite:               symbol.IsComposite,
		IsReference:               symbol.IsReference,
		IsEnd:                     symbol.IsEnd,
		Documentation:             annotationsToProto(symbol.Documentation),
		Comments:                  annotationsToProto(symbol.Comments),
		TextualRepresentations:    annotationsToProto(symbol.TextualRepresentations),
		AnnotatedElementIds:       symbol.AnnotatedElementIDs,
		Annotating:                symbol.Annotating,
	}
	if symbol.Value != nil {
		out.Value = &pb.FeatureValueInfo{
			IsDefault: symbol.Value.IsDefault, IsInitial: symbol.Value.IsInitial, ExpressionId: symbol.Value.ExpressionID,
		}
	}
	for _, property := range symbol.Properties {
		out.Properties = append(out.Properties, elementPropertyToProto(property))
	}
	for _, supertype := range symbol.AllSupertypes {
		out.AllSupertypes = append(out.AllSupertypes, &pb.TypeRef{Id: supertype.ID, Kind: supertype.Kind})
	}
	for _, member := range symbol.Members {
		out.Members = append(out.Members, &pb.MemberInfo{
			Id:            member.ID,
			Name:          member.Name,
			Kind:          member.Kind,
			Inherited:     member.Inherited,
			InheritedFrom: member.InheritedFrom,
			Library:       member.Library,
		})
	}
	for _, attribute := range symbol.Attributes {
		out.Attributes = append(out.Attributes, &pb.AttributeInfo{
			Name:  attribute.Name,
			Type:  attribute.Type,
			Value: valueToProto(attribute.Value),
			Unit:  attribute.Unit,
		})
	}
	if symbol.Type != nil {
		out.TypeInfo = &pb.TypeInfo{
			Declared:              symbol.Type.Declared,
			ResolvedId:            symbol.Type.ResolvedID,
			ResolvedQualifiedName: symbol.Type.ResolvedQualifiedName,
			ResolvedKind:          symbol.Type.ResolvedKind,
			Primitive:             symbol.Type.Primitive,
			PrimitiveSource:       symbol.Type.PrimitiveSource,
			Quantity:              symbol.Type.Quantity,
			Unit:                  symbol.Type.Unit,
		}
	}
	if symbol.Multiplicity != nil {
		out.Multiplicity = &pb.MultiplicityInfo{Lower: symbol.Multiplicity.Lower, Upper: symbol.Multiplicity.Upper}
	}
	for _, specialization := range symbol.Specializations {
		out.Specializations = append(out.Specializations, &pb.Specialization{
			Kind:                specialization.Kind,
			Declared:            specialization.Declared,
			TargetId:            specialization.TargetID,
			TargetQualifiedName: specialization.TargetQualifiedName,
			TargetKind:          specialization.TargetKind,
		})
	}
	return out
}

func diagnosticsToProto(diagnostics []opensysml.Diagnostic) []*pb.Diagnostic {
	var out []*pb.Diagnostic
	for _, diagnostic := range diagnostics {
		converted := &pb.Diagnostic{Severity: diagnostic.Severity, Message: diagnostic.Message, Code: diagnostic.Code}
		if diagnostic.Span != nil {
			// #nosec G115 -- line and column numbers fit in int32.
			converted.Span = &pb.Span{
				File:      diagnostic.Span.File,
				StartLine: int32(diagnostic.Span.StartLine),
				StartCol:  int32(diagnostic.Span.StartCol),
				EndLine:   int32(diagnostic.Span.EndLine),
				EndCol:    int32(diagnostic.Span.EndCol),
			}
		}
		out = append(out, converted)
	}
	return out
}

func valueToProto(value opensysml.Value) *pb.Value {
	switch v := value.(type) {
	case nil:
		return nil
	case opensysml.Int:
		return &pb.Value{Kind: &pb.Value_IntValue{IntValue: int64(v)}}
	case opensysml.BigInt:
		return &pb.Value{Kind: &pb.Value_BigIntValue{BigIntValue: v.String()}}
	case opensysml.Real:
		return &pb.Value{Kind: &pb.Value_RealValue{RealValue: float64(v)}}
	case opensysml.Complex:
		return &pb.Value{Kind: &pb.Value_Complex{Complex: &pb.Complex{Real: real(v), Imaginary: imag(v)}}}
	case opensysml.Bool:
		return &pb.Value{Kind: &pb.Value_BoolValue{BoolValue: bool(v)}}
	case opensysml.String:
		return &pb.Value{Kind: &pb.Value_StringValue{StringValue: string(v)}}
	case opensysml.InstanceID:
		return &pb.Value{Kind: &pb.Value_InstanceId{InstanceId: int64(v)}}
	case opensysml.Sequence:
		sequence := &pb.ValueSequence{}
		for _, element := range v {
			sequence.Elements = append(sequence.Elements, valueToProto(element))
		}
		return &pb.Value{Kind: &pb.Value_Sequence{Sequence: sequence}}
	case opensysml.Null:
		return &pb.Value{Kind: &pb.Value_Null{Null: string(v)}}
	case opensysml.Unset:
		return &pb.Value{Kind: &pb.Value_Unset{Unset: true}}
	case opensysml.Undetermined:
		return &pb.Value{Kind: &pb.Value_Undetermined{Undetermined: &pb.Undetermined{
			Reason: v.Reason,
			Count:  &pb.MultiplicityInfo{Lower: v.CountLower, Upper: v.CountUpper},
		}}}
	case opensysml.Quantity:
		return &pb.Value{Kind: &pb.Value_Quantity{Quantity: quantityToProto(v)}}
	case *opensysml.CoordinateFrame:
		return &pb.Value{Kind: &pb.Value_CoordinateFrame{CoordinateFrame: frameToProto(v)}}
	case *opensysml.CoordinateTransformation:
		return &pb.Value{Kind: &pb.Value_CoordinateTransformation{CoordinateTransformation: transformationToProto(v)}}
	case opensysml.EnumLiteral:
		return &pb.Value{Kind: &pb.Value_EnumLiteral{EnumLiteral: &pb.EnumLiteral{
			LiteralId:     v.LiteralID,
			EnumerationId: v.EnumerationID,
			Name:          v.Name,
		}}}
	case opensysml.Array:
		array := &pb.Array{Dimensions: append([]int64(nil), v.Dimensions...)}
		for _, element := range v.Elements {
			array.Elements = append(array.Elements, valueToProto(element))
		}
		return &pb.Value{Kind: &pb.Value_Array{Array: array}}
	case opensysml.Vector:
		vector := &pb.Vector{}
		for _, component := range v {
			vector.Components = append(vector.Components, valueToProto(component))
		}
		return &pb.Value{Kind: &pb.Value_Vector{Vector: vector}}
	case opensysml.VectorQuantity:
		vq := &pb.VectorQuantity{}
		for _, component := range v {
			vq.Components = append(vq.Components, quantityToProto(component))
		}
		return &pb.Value{Kind: &pb.Value_VectorQuantity{VectorQuantity: vq}}
	case opensysml.Set:
		set := &pb.ValueSet{}
		for _, element := range v {
			set.Elements = append(set.Elements, valueToProto(element))
		}
		return &pb.Value{Kind: &pb.Value_Set{Set: set}}
	case opensysml.TensorQuantity:
		tensor := &pb.TensorQuantity{Dimensions: append([]int64(nil), v.Dimensions...)}
		for _, component := range v.Components {
			tensor.Components = append(tensor.Components, quantityToProto(component))
		}
		return &pb.Value{Kind: &pb.Value_TensorQuantity{TensorQuantity: tensor}}
	case opensysml.MeasurementRef:
		return &pb.Value{Kind: &pb.Value_MeasurementRef{MeasurementRef: &pb.MeasurementRef{
			Unit:     v.Unit,
			UnitTerm: unitTermToProto(v.Term),
			UnitId:   v.UnitID,
		}}}
	case opensysml.Function:
		return &pb.Value{Kind: &pb.Value_Function{Function: &pb.Function{
			CalcId: v.CalcID,
			SelfId: int64(v.Self),
		}}}
	case opensysml.Metaobject:
		return &pb.Value{Kind: &pb.Value_Metaobject{Metaobject: &pb.Metaobject{
			ElementId:   v.ElementID,
			MetaclassId: v.MetaclassID,
		}}}
	default:
		return nil
	}
}

func valuesToProto(values map[string]opensysml.Value) map[string]*pb.Value {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]*pb.Value, len(values))
	for name, value := range values {
		out[name] = valueToProto(value)
	}
	return out
}

// valueFromProto reads a scenario's request value into the public type a call
// takes, so a request the suite states reaches the API as the API states it.
// It reports false for a value the public types cannot state, such as a vector
// with a non-numeric component.
func valueFromProto(value *pb.Value) (opensysml.Value, bool) {
	switch kind := value.GetKind().(type) {
	case *pb.Value_IntValue:
		return opensysml.Int(kind.IntValue), true
	case *pb.Value_BigIntValue:
		n, ok := new(big.Int).SetString(kind.BigIntValue, 10)
		if !ok {
			return nil, false
		}
		return opensysml.NewInteger(n), true
	case *pb.Value_RealValue:
		return opensysml.Real(kind.RealValue), true
	case *pb.Value_Complex:
		return opensysml.Complex(complex(kind.Complex.GetReal(), kind.Complex.GetImaginary())), true
	case *pb.Value_BoolValue:
		return opensysml.Bool(kind.BoolValue), true
	case *pb.Value_StringValue:
		return opensysml.String(kind.StringValue), true
	case *pb.Value_InstanceId:
		return opensysml.InstanceID(kind.InstanceId), true
	case *pb.Value_Null:
		return opensysml.Null(kind.Null), true
	case *pb.Value_Unset:
		return opensysml.Unset{}, true
	case *pb.Value_Undetermined:
		return opensysml.Undetermined{
			Reason:     kind.Undetermined.GetReason(),
			CountLower: kind.Undetermined.GetCount().GetLower(),
			CountUpper: kind.Undetermined.GetCount().GetUpper(),
		}, true
	case *pb.Value_Sequence:
		sequence := make(opensysml.Sequence, 0, len(kind.Sequence.GetElements()))
		for _, element := range kind.Sequence.GetElements() {
			converted, ok := valueFromProto(element)
			if !ok {
				return nil, false
			}
			sequence = append(sequence, converted)
		}
		return sequence, true
	case *pb.Value_Quantity:
		return quantityFromProto(kind.Quantity), true
	case *pb.Value_EnumLiteral:
		return opensysml.EnumLiteral{
			LiteralID:     kind.EnumLiteral.GetLiteralId(),
			EnumerationID: kind.EnumLiteral.GetEnumerationId(),
			Name:          kind.EnumLiteral.GetName(),
		}, true
	case *pb.Value_Array:
		array := opensysml.Array{Dimensions: append([]int64(nil), kind.Array.GetDimensions()...)}
		for _, element := range kind.Array.GetElements() {
			converted, ok := valueFromProto(element)
			if !ok {
				return nil, false
			}
			array.Elements = append(array.Elements, converted)
		}
		return array, true
	case *pb.Value_Vector:
		vector := make(opensysml.Vector, 0, len(kind.Vector.GetComponents()))
		for _, component := range kind.Vector.GetComponents() {
			converted, ok := valueFromProto(component)
			number, numeric := converted.(opensysml.Number)
			if !ok || !numeric {
				return nil, false
			}
			vector = append(vector, number)
		}
		return vector, true
	case *pb.Value_VectorQuantity:
		vq := make(opensysml.VectorQuantity, 0, len(kind.VectorQuantity.GetComponents()))
		for _, component := range kind.VectorQuantity.GetComponents() {
			vq = append(vq, quantityFromProto(component))
		}
		return vq, true
	case *pb.Value_Set:
		set := make(opensysml.Set, 0, len(kind.Set.GetElements()))
		for _, element := range kind.Set.GetElements() {
			converted, ok := valueFromProto(element)
			if !ok {
				return nil, false
			}
			set = append(set, converted)
		}
		return set, true
	case *pb.Value_TensorQuantity:
		tensor := opensysml.TensorQuantity{Dimensions: append([]int64(nil), kind.TensorQuantity.GetDimensions()...)}
		for _, component := range kind.TensorQuantity.GetComponents() {
			tensor.Components = append(tensor.Components, quantityFromProto(component))
		}
		return tensor, true
	case *pb.Value_MeasurementRef:
		return opensysml.MeasurementRef{
			Unit:   kind.MeasurementRef.GetUnit(),
			Term:   unitTermFromProto(kind.MeasurementRef.GetUnitTerm()),
			UnitID: kind.MeasurementRef.GetUnitId(),
		}, true
	case *pb.Value_Function:
		return opensysml.Function{
			CalcID: kind.Function.GetCalcId(),
			Self:   opensysml.InstanceID(kind.Function.GetSelfId()),
		}, true
	case *pb.Value_Metaobject:
		return opensysml.Metaobject{
			ElementID:   kind.Metaobject.GetElementId(),
			MetaclassID: kind.Metaobject.GetMetaclassId(),
		}, true
	default:
		return nil, true
	}
}

func quantityFromProto(quantity *pb.Quantity) opensysml.Quantity {
	out := opensysml.Quantity{Unit: quantity.GetUnit(), Term: unitTermFromProto(quantity.GetUnitTerm())}
	switch magnitude := quantity.GetMagnitude().(type) {
	case *pb.Quantity_IntMagnitude:
		out.Magnitude = opensysml.Int(magnitude.IntMagnitude)
	case *pb.Quantity_BigIntMagnitude:
		if n, ok := new(big.Int).SetString(magnitude.BigIntMagnitude, 10); ok {
			out.Magnitude = opensysml.NewInteger(n)
		}
	case *pb.Quantity_RealMagnitude:
		out.Magnitude = opensysml.Real(magnitude.RealMagnitude)
	}
	return out
}

func unitTermFromProto(term *pb.UnitTerm) *opensysml.UnitTerm {
	if term == nil {
		return nil
	}
	converted := &opensysml.UnitTerm{ScaleNum: term.GetScaleNum(), ScaleDen: term.GetScaleDen()}
	for _, factor := range term.GetFactors() {
		converted.Factors = append(converted.Factors, opensysml.UnitFactor{
			UnitID:   factor.GetUnitId(),
			Exponent: factor.GetExponent(),
		})
	}
	return converted
}

func instancesToProto(instances []*opensysml.Instance) []*pb.Instance {
	var out []*pb.Instance
	for _, instance := range instances {
		out = append(out, instanceToProto(instance))
	}
	return out
}

func verdictToProto(verdict *opensysml.Verdict) *pb.Verdict {
	if verdict == nil {
		return nil
	}
	return &pb.Verdict{
		Kind:           verdict.Kind,
		ElementId:      verdict.ElementID,
		Element:        verdict.Element,
		Holds:          verdict.Holds,
		Condition:      verdict.Condition,
		InstanceId:     verdict.InstanceID,
		InstanceTypeId: verdict.InstanceTypeID,
		Error:          verdict.Error,
		FailureReason:  pb.FailureReason(verdict.Reason),
		RequirementId:  verdict.RequirementID,
		InstancePath:   verdict.InstancePath,
		Question:       verdict.Question,
		Status:         verdict.Status,
		Witness:        witnessToProto(verdict.Witness),
		Notes:          notesToProto(verdict.Notes),
		Engine:         verdict.Standing.Engine,
		Strength:       verdict.Standing.Strength,
		Bounds:         boundsToProto(verdict.Standing.Bounds),
	}
}

func notesToProto(notes []opensysml.VerdictNote) []*pb.VerdictNote {
	if len(notes) == 0 {
		return nil
	}
	out := make([]*pb.VerdictNote, 0, len(notes))
	for _, n := range notes {
		out = append(out, &pb.VerdictNote{Kind: n.Kind, Subject: n.Subject, Text: n.Text})
	}
	return out
}

func witnessToProto(witness []opensysml.WitnessAssignment) []*pb.WitnessAssignment {
	if len(witness) == 0 {
		return nil
	}
	out := make([]*pb.WitnessAssignment, 0, len(witness))
	for _, assignment := range witness {
		out = append(out, &pb.WitnessAssignment{
			Feature: assignment.Feature,
			Value:   valueToProto(assignment.Value),
			Unit:    assignment.Unit,
			Exact:   assignment.Exact,
		})
	}
	return out
}

func verificationVerdictsToProto(verdicts []opensysml.VerificationVerdict) []*pb.VerificationVerdict {
	if len(verdicts) == 0 {
		return nil
	}
	out := make([]*pb.VerificationVerdict, 0, len(verdicts))
	for _, verdict := range verdicts {
		out = append(out, &pb.VerificationVerdict{
			CaseId:        verdict.CaseID,
			Kind:          string(verdict.Kind),
			Detail:        verdict.Detail,
			Subcase:       verdict.Subcase,
			RequirementId: verdict.RequirementID,
		})
	}
	return out
}

func boundsToProto(bounds []opensysml.Bound) []*pb.Bound {
	if len(bounds) == 0 {
		return nil
	}
	out := make([]*pb.Bound, 0, len(bounds))
	for _, bound := range bounds {
		out = append(out, &pb.Bound{Name: bound.Name, Limit: bound.Limit, Reached: bound.Reached})
	}
	return out
}

// queryFromProto reads a scenario's query into the public builders. It reports
// false for a query the builders cannot state, such as one naming no operator.
func queryFromProto(query *pb.Query) (opensysml.Query, bool) {
	out := opensysml.Query{Scope: query.GetScope(), Select: query.GetSelect(), OrderBy: query.GetOrderBy()}
	if query.GetWhere() == nil {
		return out, true
	}
	where, ok := conditionFromProto(query.GetWhere())
	if !ok {
		return out, false
	}
	out.Where = where
	return out, true
}

func conditionFromProto(constraint *pb.Constraint) (*opensysml.Condition, bool) {
	switch kind := constraint.GetConstraint().(type) {
	case *pb.Constraint_Primitive:
		primitive := kind.Primitive
		var condition *opensysml.Condition
		switch primitive.GetOperator() {
		case pb.PrimitiveOperator_PRIMITIVE_OPERATOR_EQUAL:
			condition = opensysml.Equals(primitive.GetProperty(), primitive.GetValue()...)
		case pb.PrimitiveOperator_PRIMITIVE_OPERATOR_GREATER:
			condition = opensysml.Greater(primitive.GetProperty(), firstValue(primitive.GetValue()))
		case pb.PrimitiveOperator_PRIMITIVE_OPERATOR_LESS:
			condition = opensysml.Less(primitive.GetProperty(), firstValue(primitive.GetValue()))
		case pb.PrimitiveOperator_PRIMITIVE_OPERATOR_GREATER_EQUAL:
			condition = opensysml.GreaterOrEqual(primitive.GetProperty(), firstValue(primitive.GetValue()))
		case pb.PrimitiveOperator_PRIMITIVE_OPERATOR_LESS_EQUAL:
			condition = opensysml.LessOrEqual(primitive.GetProperty(), firstValue(primitive.GetValue()))
		case pb.PrimitiveOperator_PRIMITIVE_OPERATOR_IN:
			condition = opensysml.In(primitive.GetProperty(), primitive.GetValue()...)
		case pb.PrimitiveOperator_PRIMITIVE_OPERATOR_INSTANCE_OF:
			if primitive.GetProperty() != "@type" {
				return nil, false
			}
			condition = opensysml.InstanceOf(primitive.GetValue()...)
		default:
			return nil, false
		}
		if primitive.GetInverse() {
			condition = condition.Not()
		}
		return condition, true
	case *pb.Constraint_Composite:
		operands := make([]*opensysml.Condition, 0, len(kind.Composite.GetConstraint()))
		for _, operand := range kind.Composite.GetConstraint() {
			converted, ok := conditionFromProto(operand)
			if !ok {
				return nil, false
			}
			operands = append(operands, converted)
		}
		switch kind.Composite.GetOperator() {
		case pb.CompositeOperator_COMPOSITE_OPERATOR_AND:
			return opensysml.All(operands...), true
		case pb.CompositeOperator_COMPOSITE_OPERATOR_OR:
			return opensysml.Any(operands...), true
		default:
			return nil, false
		}
	default:
		return nil, false
	}
}

func firstValue(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func cellFromProto(value *pb.DocumentValue) opensysml.Cell {
	switch kind := value.GetKind().(type) {
	case *pb.DocumentValue_ElementId:
		return opensysml.Element{ID: kind.ElementId, Type: value.GetElementType()}
	case *pb.DocumentValue_StringValue:
		return opensysml.String(kind.StringValue)
	case *pb.DocumentValue_IntValue:
		return opensysml.Int(kind.IntValue)
	case *pb.DocumentValue_BigIntValue:
		n, ok := new(big.Int).SetString(kind.BigIntValue, 10)
		if !ok {
			return nil
		}
		if n.IsInt64() {
			return opensysml.Int(n.Int64())
		}
		return opensysml.NewInteger(n).(opensysml.BigInt)
	case *pb.DocumentValue_RealValue:
		return opensysml.Real(kind.RealValue)
	case *pb.DocumentValue_BoolValue:
		return opensysml.Bool(kind.BoolValue)
	case *pb.DocumentValue_Quantity:
		return quantityFromProto(kind.Quantity)
	case *pb.DocumentValue_Infinity:
		return opensysml.Infinity{}
	case *pb.DocumentValue_Object:
		return documentObjectFromProto(kind.Object)
	case *pb.DocumentValue_Verdict:
		verdict := opensysml.DocumentVerdict{
			Kind:         kind.Verdict.GetKind(),
			Text:         kind.Verdict.GetText(),
			Path:         kind.Verdict.GetPath(),
			Status:       kind.Verdict.GetVerdict(),
			Condition:    kind.Verdict.GetCondition(),
			Reason:       kind.Verdict.GetReason(),
			Verification: append([]string(nil), kind.Verdict.GetVerification()...),
		}
		if assertion, ok := cellFromProto(kind.Verdict.GetAssertion()).(opensysml.Element); ok {
			verdict.Assertion = assertion
		}
		return verdict
	case *pb.DocumentValue_State:
		state := opensysml.DocumentState{
			Object:    documentObjectFromProto(kind.State.GetObject()),
			Machine:   kind.State.GetMachine(),
			Name:      kind.State.GetName(),
			Path:      kind.State.GetStatePath(),
			Region:    kind.State.GetRegion(),
			Enclosing: append([]string(nil), kind.State.GetEnclosing()...),
		}
		if declaration, ok := cellFromProto(kind.State.GetState()).(opensysml.Element); ok {
			state.State = declaration
		}
		return state
	case *pb.DocumentValue_Event:
		event := opensysml.DocumentEvent{
			Kind:         kind.Event.GetKind(),
			Time:         cellFromProto(kind.Event.GetTime()),
			Machine:      kind.Event.GetMachine(),
			State:        kind.Event.GetState(),
			From:         kind.Event.GetFrom(),
			To:           kind.Event.GetTo(),
			Event:        kind.Event.GetEvent(),
			Payload:      append([]string(nil), kind.Event.GetPayload()...),
			Alternatives: append([]string(nil), kind.Event.GetAlternatives()...),
			Taken:        kind.Event.GetTaken(),
			Text:         kind.Event.GetText(),
		}
		if kind.Event.GetObject() != nil {
			object := documentObjectFromProto(kind.Event.GetObject())
			event.Object = &object
		}
		if kind.Event.GetTarget() != nil {
			target := documentObjectFromProto(kind.Event.GetTarget())
			event.Target = &target
		}
		return event
	default:
		return nil
	}
}

func documentObjectFromProto(object *pb.DocumentObject) opensysml.Object {
	out := opensysml.Object{ID: object.GetInstanceId(), Path: object.GetPath()}
	if element, ok := cellFromProto(object.GetElement()).(opensysml.Element); ok {
		out.Element = element
	}
	return out
}

func documentObjectToProto(object opensysml.Object) *pb.DocumentObject {
	out := &pb.DocumentObject{InstanceId: object.ID, Path: object.Path}
	if object.Element.ID != "" {
		out.Element = cellToProto(object.Element)
	}
	return out
}

func cellToProto(cell opensysml.Cell) *pb.DocumentValue {
	switch value := cell.(type) {
	case opensysml.Element:
		return &pb.DocumentValue{
			Kind:        &pb.DocumentValue_ElementId{ElementId: value.ID},
			ElementType: value.Type,
		}
	case opensysml.String:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_StringValue{StringValue: string(value)}}
	case opensysml.Int:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_IntValue{IntValue: int64(value)}}
	case opensysml.BigInt:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_BigIntValue{BigIntValue: value.String()}}
	case opensysml.Real:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_RealValue{RealValue: float64(value)}}
	case opensysml.Bool:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_BoolValue{BoolValue: bool(value)}}
	case opensysml.Quantity:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Quantity{Quantity: quantityToProto(value)}}
	case opensysml.Infinity:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Infinity{Infinity: true}}
	case opensysml.Object:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Object{Object: documentObjectToProto(value)}}
	case opensysml.DocumentVerdict:
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Verdict{Verdict: &pb.DocumentVerdict{
			Assertion:    cellToProto(value.Assertion),
			Kind:         value.Kind,
			Text:         value.Text,
			Path:         value.Path,
			Verdict:      value.Status,
			Condition:    value.Condition,
			Reason:       value.Reason,
			Verification: value.Verification,
		}}}
	case opensysml.DocumentState:
		state := &pb.DocumentState{
			Object:    documentObjectToProto(value.Object),
			Machine:   value.Machine,
			Name:      value.Name,
			StatePath: value.Path,
			State:     &pb.DocumentValue{},
			Region:    value.Region,
			Enclosing: value.Enclosing,
		}
		if value.State.ID != "" {
			state.State = cellToProto(value.State)
		}
		return &pb.DocumentValue{Kind: &pb.DocumentValue_State{State: state}}
	case opensysml.DocumentEvent:
		event := &pb.DocumentEvent{
			Kind:         value.Kind,
			Time:         cellToProto(value.Time),
			Machine:      value.Machine,
			State:        value.State,
			From:         value.From,
			To:           value.To,
			Event:        value.Event,
			Payload:      value.Payload,
			Alternatives: value.Alternatives,
			Taken:        value.Taken,
			Text:         value.Text,
		}
		if value.Object != nil {
			event.Object = documentObjectToProto(*value.Object)
		}
		if value.Target != nil {
			event.Target = documentObjectToProto(*value.Target)
		}
		return &pb.DocumentValue{Kind: &pb.DocumentValue_Event{Event: event}}
	default:
		return nil
	}
}

func editFromProto(operation *pb.EditOperation) (opensysml.Edit, bool) {
	switch kind := operation.GetOperation().(type) {
	case *pb.EditOperation_SetValue:
		return opensysml.SetValue{Target: kind.SetValue.GetTarget(), Value: kind.SetValue.GetValue()}, true
	case *pb.EditOperation_Rename:
		return opensysml.Rename{Target: kind.Rename.GetTarget(), NewName: kind.Rename.GetNewName()}, true
	case *pb.EditOperation_AddMember:
		return opensysml.AddMember{
			Owner:            kind.AddMember.GetOwner(),
			Kind:             kind.AddMember.GetKind(),
			Name:             kind.AddMember.GetName(),
			Type:             kind.AddMember.GetType(),
			Multiplicity:     kind.AddMember.GetMultiplicity(),
			Value:            kind.AddMember.GetValue(),
			Specializes:      kind.AddMember.GetSpecializes(),
			IsAbstract:       kind.AddMember.GetIsAbstract(),
			Redefines:        kind.AddMember.GetRedefines(),
			IsDefault:        kind.AddMember.GetIsDefault(),
			Direction:        kind.AddMember.GetDirection(),
			MetadataPrefixes: kind.AddMember.GetMetadataPrefixes(),
			BodyExpression:   kind.AddMember.GetBodyExpression(),
			Doc:              kind.AddMember.GetDoc(),
		}, true
	case *pb.EditOperation_AddConnection:
		return opensysml.AddConnection{
			Owner: kind.AddConnection.GetOwner(),
			Kind:  kind.AddConnection.GetKind(),
			From:  kind.AddConnection.GetFromEnd(),
			To:    kind.AddConnection.GetToEnd(),
			Name:  kind.AddConnection.GetName(),
			Type:  kind.AddConnection.GetType(),
		}, true
	case *pb.EditOperation_AddSatisfy:
		return opensysml.AddSatisfy{
			Owner: kind.AddSatisfy.GetOwner(), Requirement: kind.AddSatisfy.GetRequirement(),
			By: kind.AddSatisfy.GetSatisfyingFeature(), Asserted: kind.AddSatisfy.GetIsAsserted(),
			Negated: kind.AddSatisfy.GetIsNegated(),
		}, true
	case *pb.EditOperation_AddRequirementConstraint:
		return opensysml.AddRequirementConstraint{
			Owner:      kind.AddRequirementConstraint.GetOwner(),
			Kind:       kind.AddRequirementConstraint.GetKind(),
			Expression: kind.AddRequirementConstraint.GetExpression(),
			Name:       kind.AddRequirementConstraint.GetName(),
		}, true
	case *pb.EditOperation_AddVerify:
		return opensysml.AddVerify{
			Owner:       kind.AddVerify.GetOwner(),
			Requirement: kind.AddVerify.GetRequirement(),
		}, true
	case *pb.EditOperation_AddMetadata:
		values := make([]opensysml.MetadataValue, 0, len(kind.AddMetadata.GetValues()))
		for _, value := range kind.AddMetadata.GetValues() {
			values = append(values, opensysml.MetadataValue{
				Feature: value.GetFeature(),
				Value:   value.GetValue(),
			})
		}
		return opensysml.AddMetadata{
			Owner:        kind.AddMetadata.GetOwner(),
			MetadataType: kind.AddMetadata.GetMetadataType(),
			Name:         kind.AddMetadata.GetName(),
			About:        kind.AddMetadata.GetAbout(),
			Values:       values,
			Shorthand:    kind.AddMetadata.GetShorthand(),
		}, true
	case *pb.EditOperation_AddMetadataPrefix:
		return opensysml.AddMetadataPrefix{
			Target:       kind.AddMetadataPrefix.GetTarget(),
			MetadataType: kind.AddMetadataPrefix.GetMetadataType(),
		}, true
	case *pb.EditOperation_AddSequence:
		return addSequenceFromProto(kind.AddSequence), true
	case *pb.EditOperation_AddImport:
		return opensysml.AddImport{
			Owner: kind.AddImport.GetOwner(), Visibility: kind.AddImport.GetVisibility(),
			Target: kind.AddImport.GetTarget(), Recursive: kind.AddImport.GetIsRecursive(),
			All: kind.AddImport.GetIsImportAll(), Filters: kind.AddImport.GetFilters(),
		}, true
	case *pb.EditOperation_Delete:
		return opensysml.Delete{Target: kind.Delete.GetTarget(), Cascade: kind.Delete.GetCascade()}, true
	default:
		return nil, false
	}
}

func addSequenceFromProto(sequence *pb.AddSequenceEdit) opensysml.AddSequence {
	if sequence == nil {
		return opensysml.AddSequence{}
	}
	result := opensysml.AddSequence{
		Owner: sequence.GetOwner(), Keyword: sequence.GetKeyword(),
		Ref: sequence.GetRef(), MemberKind: sequence.GetMemberKind(),
		MemberName: sequence.GetMemberName(), Type: sequence.GetType(),
		After: sequence.GetAfter(), Condition: sequence.GetCondition(),
		Value: sequence.GetValue(), Target: sequence.GetTarget(), Via: sequence.GetVia(),
		Until: sequence.GetUntil(), Parameter: sequence.GetParameter(),
		Multiplicity: sequence.GetMultiplicity(),
	}
	for _, child := range sequence.GetBody() {
		result.Body = append(result.Body, addSequenceFromProto(child))
	}
	for _, child := range sequence.GetElseBody() {
		result.Else = append(result.Else, addSequenceFromProto(child))
	}
	return result
}

func quantityToProto(quantity opensysml.Quantity) *pb.Quantity {
	out := &pb.Quantity{Unit: quantity.Unit}
	switch magnitude := quantity.Magnitude.(type) {
	case opensysml.Int:
		out.Magnitude = &pb.Quantity_IntMagnitude{IntMagnitude: int64(magnitude)}
	case opensysml.BigInt:
		out.Magnitude = &pb.Quantity_BigIntMagnitude{BigIntMagnitude: magnitude.String()}
	case opensysml.Real:
		out.Magnitude = &pb.Quantity_RealMagnitude{RealMagnitude: float64(magnitude)}
	}
	out.UnitTerm = unitTermToProto(quantity.Term)
	return out
}

func unitTermToProto(term *opensysml.UnitTerm) *pb.UnitTerm {
	if term == nil {
		return nil
	}
	out := &pb.UnitTerm{ScaleNum: term.ScaleNum, ScaleDen: term.ScaleDen}
	for _, factor := range term.Factors {
		out.Factors = append(out.Factors, &pb.UnitFactor{UnitId: factor.UnitID, Exponent: factor.Exponent})
	}
	return out
}

func instanceToProto(instance *opensysml.Instance) *pb.Instance {
	if instance == nil {
		return nil
	}
	out := &pb.Instance{Id: instance.ID, TypeSymbolId: instance.TypeSymbolID}
	if len(instance.FeatureValues) > 0 {
		out.FeatureValues = make(map[string]*pb.FeatureValue, len(instance.FeatureValues))
		for name, featureValue := range instance.FeatureValues {
			converted := &pb.FeatureValue{
				FeatureName:  featureValue.FeatureName,
				Value:        valueToProto(featureValue.Value),
				Materialized: featureValue.Materialized,
				Error:        featureValue.Error,
			}
			for _, element := range featureValue.Values {
				converted.Values = append(converted.Values, valueToProto(element))
			}
			out.FeatureValues[name] = converted
		}
	}
	if reach := instance.ReachedBy; reach != nil {
		out.ReachedBy = &pb.InstanceReach{
			InstanceId:      reach.InstanceID,
			FeatureName:     reach.FeatureName,
			FeatureSymbolId: reach.FeatureSymbolID,
			Index:           int32Clamp(reach.Index),
			Path:            reach.Path,
		}
	}
	return out
}

func (c *pkgClient) checkBehavior(ctx context.Context, request protoreflect.Message) (proto.Message, error) {
	req := &pb.CheckBehaviorRequest{}
	if err := retype(request, req); err != nil {
		return nil, err
	}
	inputs := make(map[string]opensysml.Value, len(req.Inputs))
	for name, value := range req.Inputs {
		input, converted := valueFromProto(value)
		if !converted {
			return nil, errNonNumericVector
		}
		inputs[name] = input
	}
	opts := []opensysml.CheckOption{
		opensysml.CheckInputs(inputs), opensysml.CheckPerformer(req.PerformerSymbolId),
		opensysml.CheckProperties(req.CheckProperty...), opensysml.CheckDiverge(req.CheckDiverge...),
		opensysml.CheckFreeInputs(req.CheckInput...), opensysml.CheckAssume(req.CheckAssume...),
		opensysml.CheckBounds(req.CheckDepth, req.CheckStates, req.CheckUnroll, req.CheckTimeout),
		opensysml.CheckEngine(req.Engine),
	}
	if req.CheckWitness {
		opts = append(opts, opensysml.CheckWitnessFiles())
	}
	var check *opensysml.Check
	var err error
	switch {
	case req.StateMachineSymbolId != "":
		check, err = c.api.CheckStateMachine(ctx, c.model(req.ModelHash), req.StateMachineSymbolId, opts...)
	default:
		check, err = c.api.CheckAction(ctx, c.model(req.ModelHash), req.ActionSymbolId, opts...)
	}
	var failure *opensysml.FailureError
	if errors.As(err, &failure) {
		return &pb.CheckBehaviorResponse{Verdict: "undecided", Error: failure.Message}, nil
	}
	if err != nil {
		return nil, apiError(err)
	}
	return checkToProto(check), nil
}

func checkToProto(check *opensysml.Check) *pb.CheckBehaviorResponse {
	out := &pb.CheckBehaviorResponse{
		Verdict:     check.Verdict,
		Lines:       check.Lines,
		Claim:       check.Claim,
		FreeInputs:  check.FreeInputs,
		Assumptions: check.Assumptions,
		Witness:     checkWitnessToProto(check.Witness),
		Contrast:    checkWitnessToProto(check.Contrast),
		Engine:      check.Standing.Engine,
		Strength:    check.Standing.Strength,
		Bounds:      boundsToProto(check.Standing.Bounds),
		Reason:      check.Reason,
	}
	if s := check.Search; s != nil {
		out.Search = &pb.CheckSearch{
			States: int32Clamp(s.States), Moves: int32Clamp(s.Moves), MaxDepth: int32Clamp(s.MaxDepth), BoundsHit: s.BoundsHit,
			Horizon: s.Horizon, HorizonSet: s.HorizonSet, MassBounded: s.MassBounded, Notes: s.Notes, Scope: s.Scope,
			Status: s.Status,
		}
	}
	for _, v := range check.Violations {
		out.Violations = append(out.Violations, &pb.CheckViolation{
			Kind: v.Kind, Property: v.Property, Error: v.Error, Depth: int32Clamp(v.Depth), Probability: v.Probability,
			Witness: checkWitnessToProto(v.Witness), Text: v.Text,
		})
	}
	for _, d := range check.Divergences {
		divergence := &pb.CheckDivergence{Feature: d.Feature}
		for _, value := range d.Values {
			divergence.Values = append(divergence.Values, &pb.CheckDivergentValue{Value: value.Value, Witness: checkWitnessToProto(value.Witness)})
		}
		out.Divergences = append(out.Divergences, divergence)
	}
	for _, f := range check.Finals {
		out.Finals = append(out.Finals, &pb.CheckFinal{Outcome: f.Outcome, Values: f.Values, Witness: checkWitnessToProto(f.Witness)})
	}
	return out
}

func checkWitnessToProto(w *opensysml.CheckWitness) *pb.CheckWitness {
	if w == nil {
		return nil
	}
	return &pb.CheckWitness{Schedule: w.Schedule, Draws: w.Draws, Choices: w.Choices, Inputs: w.Inputs, FileName: w.FileName, FileContent: w.FileContent}
}

// stabilityOf is the status the public API's reading of an answer amounts to: the API states
// one word, experimental or not, where the service states a status.
func stabilityOf(experimental bool) pb.StabilityStatus {
	if experimental {
		return pb.StabilityStatus_STABILITY_STATUS_EXPERIMENTAL
	}
	return pb.StabilityStatus_STABILITY_STATUS_STABLE
}
