package grpc

import (
	"context"
	"errors"
	"slices"
	"strings"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// msgFileNotFound is the NotFound message for a source path that does not read.
const msgFileNotFound = "file not found: %v"

// Convert writes a model in another representation, so a client can save a model
// it read rather than only inspect it. Argument faults fail the call; a model
// the converter refuses is reported in the response's error and diagnostics.
func (s *Service) Convert(ctx context.Context, req *pb.ConvertRequest) (*pb.ConvertResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityConvert); err != nil {
		return nil, err
	}
	if err := s.checkConvertDocuments(req); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if out, done, err := s.convertModelOfDocuments(ctx, req); done {
		return out, err
	}
	if name, v1 := namesV1(req.FromFormat, req.GetFilePath()); v1 {
		refused := &convert.NotMigratedError{Name: name, Remedy: "call Migrate with the same source"}
		return nil, statusError(connect.CodeInvalidArgument, refused.Error())
	}
	name, data, grammar, err := s.convertSource(req)
	if err != nil {
		return nil, err
	}
	from, err := convertFrom(req, name)
	if err != nil {
		return nil, err
	}
	to, err := targetFormat(req.ToFormat, false)
	if err != nil {
		return nil, err
	}
	opts, err := s.convertOptions(req, from, to)
	if err != nil {
		return nil, err
	}
	if err := s.checkConvertCheckDiagnostics(req, from); err != nil {
		return nil, err
	}
	opts.Grammar = grammar

	if s.userLibrary != nil && from == convert.FormatSysML && (to == convert.FormatAPIJSON || to == convert.FormatTurtle) {
		model, err := s.convertSourceModel(ctx, req, name, data)
		if err != nil {
			return nil, err
		}
		return s.convertGraph(ctx, req, model, to, opts)
	}

	if (from == convert.FormatSysML || from == convert.FormatFMU) && (to == convert.FormatAPIJSON || to == convert.FormatTurtle) ||
		from == convert.FormatTurtle && to != convert.FormatTurtle || from == convert.FormatAPIJSON {
		if cached, ok := s.cache.Peek(req.GetModelHash()); ok {
			opts.Library = cached.exportLibrary()
		} else {
			opts.Library = s.exportLibrary()
		}
	}

	resp := newConvertResponse(from, to)
	opts.LibraryReferences = s.libraryReferencesReceiver(resp)
	out, syntax, err := convertModel(name, data, from, to, req.TolerateSyntaxErrors, opts)
	if err != nil {
		if bad := projectionArgumentError(err); bad != nil {
			return nil, bad
		}
		resp.Error = err.Error()
		var broken *convert.SyntaxError
		if errors.As(err, &broken) {
			resp.Diagnostics = s.filterDiagnosticCapabilities(syntaxDiagnostics(broken))
			return resp, nil
		}
	} else {
		resp.Content = string(out)
		resp.Diagnostics = s.filterDiagnosticCapabilities(syntaxDiagnostics(syntax))
	}
	// The passes run on a model that parsed whole, so a tolerated syntax error
	// leaves the parse's diagnostics as the report, as ParseFile's would be; a
	// conversion the writer refused still reports what the check found.
	if req.IncludeCheckDiagnostics && syntax == nil {
		checked, err := s.convertCheckDiagnostics(ctx, req, name, data)
		if err != nil {
			return nil, err
		}
		resp.Diagnostics = append(resp.Diagnostics, checked...)
	}
	return resp, nil
}

func (s *Service) exportLibrary() *export.Library {
	idx, src := s.libIndexes.get()
	return export.LibraryOf(idx.Base(), src)
}

// checkConvertCheckDiagnostics refuses include_check_diagnostics for a source
// that is not notation: the passes analyze a parse, and a graph has none.
func (s *Service) checkConvertCheckDiagnostics(req *pb.ConvertRequest, from convert.Format) error {
	if !req.IncludeCheckDiagnostics {
		return nil
	}
	if err := s.requireCapability(CapabilityConvertCheckDiagnostics); err != nil {
		return err
	}
	if from != convert.FormatSysML {
		return statusError(connect.CodeInvalidArgument,
			"include_check_diagnostics applies to notation sources, which are the ones the semantic check analyzes")
	}
	return nil
}

// convertCheckDiagnostics is the semantic check's report on one document of
// notation, as ParseFile reports it: a model_hash's cached analysis, else the
// very bytes the conversion read, analyzed as a parse analyzes them, without
// caching a model the client did not ask to hold.
func (s *Service) convertCheckDiagnostics(ctx context.Context, req *pb.ConvertRequest, name string, data []byte) ([]*pb.Diagnostic, error) {
	if src, ok := req.Source.(*pb.ConvertRequest_ModelHash); ok {
		if cached, ok := s.cache.Get(src.ModelHash); ok {
			return s.modelDiagnostics(cached), nil
		}
		return nil, statusErrorf(connect.CodeNotFound,
			"model %s is no longer cached: parse it again, or convert its file_path or content", src.ModelHash)
	}
	model, err := s.convertSourceModel(ctx, req, name, data)
	if err != nil {
		return nil, err
	}
	return s.modelDiagnostics(model), nil
}

// convertSourceModel resolves the exact bytes read for this conversion without
// inserting a model into the client's cache or promoting a cached entry.
func (s *Service) convertSourceModel(ctx context.Context, req *pb.ConvertRequest, name string, data []byte) (*CachedModel, error) {
	// The converter parses by the name's extension, as the parse RPCs do; inline
	// content and a name with neither extension read as SysML unless kerml is asked.
	kind := source.KindOf(name)
	if kind == source.KindUnknown {
		kind = source.KindSysML
		if strings.EqualFold(req.FromFormat, "kerml") {
			kind = source.KindKerML
		}
	}
	input := sourceInput{name: name, content: string(data), kind: kind}
	_, model, err := s.parseModelKeeping(ctx, []sourceInput{input}, diag.ConformanceModeOf(false), false, false)
	if err != nil {
		return nil, err
	}
	return model, nil
}

// cachedCheckDiagnostics is the check's report on the documents of a cached
// model that a request writes: the documents it names, or all of them.
func (s *Service) cachedCheckDiagnostics(req *pb.ConvertRequest, cached *CachedModel) []*pb.Diagnostic {
	var pbDiags []*pb.Diagnostic
	for _, doc := range cached.Documents {
		if len(req.Documents) == 0 || slices.Contains(req.Documents, doc.Source.Name()) {
			pbDiags = append(pbDiags, doc.protoDiagnostics(s.documentDiagnostics)...)
		}
	}
	return pbDiags
}

// namesV1 reports whether a request names a SysML v1 model — by from_format,
// or by the extension of the file it names — and how to call the model in a
// refusal. It is answered before the file is read, so a v1 file that does not
// exist is refused for being v1, as the command refuses it.
func namesV1(fromFormat, filePath string) (string, bool) {
	name := filePath
	if name == "" {
		name = "inline content"
	}
	if fromFormat != "" {
		from, err := convert.ParseFormat(fromFormat)
		return name, err == nil && from == convert.FormatXMI
	}
	if filePath == "" {
		return name, false
	}
	from, err := convert.FormatOfPath(filePath)
	return name, err == nil && from == convert.FormatXMI
}

// targetFormat reads to_format, which must name a format that is written;
// migrating says which verb the refusal of a read-only format names.
func targetFormat(toFormat string, migrating bool) (convert.Format, error) {
	if toFormat == "" {
		return 0, statusError(connect.CodeInvalidArgument, "to_format is required: expected "+convert.FormatList)
	}
	to, err := convert.ParseFormat(toFormat)
	if err != nil {
		return 0, statusError(connect.CodeInvalidArgument, err.Error())
	}
	if !to.Writable() {
		return 0, statusError(connect.CodeInvalidArgument, (&convert.NotWritableError{Format: to, Migrating: migrating}).Error())
	}
	return to, nil
}

// convertModel runs the conversion, tolerating unreadable notation only when the
// request asked for it.
func convertModel(name string, data []byte, from, to convert.Format, tolerant bool, opts convert.Options) ([]byte, *convert.SyntaxError, error) {
	if tolerant {
		return convert.ConvertTolerantWith(name, data, from, to, opts)
	}
	out, err := convert.ConvertWith(name, data, from, to, opts)
	return out, nil, err
}

// convertOptions reads id_form as `sysml -id` reads its argument: how derived
// element ids are spelled when notation is written as a graph. It is refused
// for any other direction, and for a value that names no id form. It reads the
// compact form's fields the same way: only api-json from notation, and
// omit_derived and keep_derived only where they apply.
func (s *Service) convertOptions(req *pb.ConvertRequest, from, to convert.Format) (convert.Options, error) {
	if req.IncludeLibraryStubs {
		if err := s.requireCapability(CapabilityConvertLibraryStubs); err != nil {
			return convert.Options{}, err
		}
		if to != convert.FormatAPIJSON {
			return convert.Options{}, statusError(connect.CodeInvalidArgument, "include_library_stubs requires to_format api-json")
		}
	}
	if req.InheritedMembers {
		if err := s.requireCapability(CapabilityConvertInheritedMembers); err != nil {
			return convert.Options{}, err
		}
		if to != convert.FormatAPIJSON {
			return convert.Options{}, statusError(connect.CodeInvalidArgument, "inherited_members requires to_format api-json")
		}
	}
	opts := convert.Options{IncludeLibraryStubs: req.IncludeLibraryStubs, InheritedMembers: req.InheritedMembers}
	projection, err := s.projectionOptions(req, to)
	if err != nil {
		return opts, err
	}
	opts.Projection = projection
	if req.IdForm != "" {
		if from != convert.FormatSysML || (to != convert.FormatTurtle && to != convert.FormatAPIJSON) {
			return opts, statusError(connect.CodeInvalidArgument, "id_form applies to notation converted to ttl or api-json")
		}
		form, ok := export.ParseIDForm(req.IdForm)
		if !ok {
			return opts, statusErrorf(connect.CodeInvalidArgument, "id_form wants qualified or uuid, not %q", req.IdForm)
		}
		opts.ID = form
	}
	compact, err := s.compactOptions(req, from, to)
	if err != nil {
		return opts, err
	}
	opts.Compact = compact
	return opts, nil
}

func (s *Service) libraryReferencesReceiver(resp *pb.ConvertResponse) func([]export.APIJSONLibraryReference) {
	if !s.Supports(CapabilityConvertLibraryReferences) {
		return nil
	}
	return func(refs []export.APIJSONLibraryReference) {
		for _, ref := range refs {
			resp.LibraryReferences = append(resp.LibraryReferences, &pb.LibraryReference{Id: ref.ID, QualifiedName: ref.QualifiedName, Type: ref.Type, LibraryPath: ref.LibraryPath})
		}
	}
}

// projectionOptions reads the api-json projection, refusing it for any other
// target. An empty projection is the whole corpus, as before.
func (s *Service) projectionOptions(req *pb.ConvertRequest, to convert.Format) (*export.APIJSONProjection, error) {
	p := req.GetProjection()
	if p == nil || (len(p.QualifiedNames) == 0 && len(p.Metaclasses) == 0 && len(p.AnnotationTypes) == 0) {
		return nil, nil
	}
	if err := s.requireCapability(CapabilityConvertProjection); err != nil {
		return nil, err
	}
	if to != convert.FormatAPIJSON {
		return nil, statusError(connect.CodeInvalidArgument, "projection applies to api-json output")
	}
	return &export.APIJSONProjection{
		QualifiedNames:  slices.Clone(p.QualifiedNames),
		Metaclasses:     slices.Clone(p.Metaclasses),
		AnnotationTypes: slices.Clone(p.AnnotationTypes),
	}, nil
}

// projectionArgumentError maps an unmatched selector name to INVALID_ARGUMENT,
// so a misspelled name does not return a plausible empty reply.
func projectionArgumentError(err error) error {
	var unknown *export.APIJSONProjectionError
	if errors.As(err, &unknown) {
		return statusError(connect.CodeInvalidArgument, unknown.Error())
	}
	return nil
}

// compactOptions reads compact, omit_derived and keep_derived: nil when the
// request asks for none of them.
func (s *Service) compactOptions(req *pb.ConvertRequest, from, to convert.Format) (*export.CompactAPIJSONOptions, error) {
	if !req.Compact && !req.OmitDerived && len(req.KeepDerived) == 0 {
		return nil, nil
	}
	if err := s.requireCapability(CapabilityConvertCompact); err != nil {
		return nil, err
	}
	if !req.Compact {
		return nil, statusError(connect.CodeInvalidArgument, "omit_derived and keep_derived apply to the compact form: set compact")
	}
	if from != convert.FormatSysML || to != convert.FormatAPIJSON {
		return nil, statusError(connect.CodeInvalidArgument, "compact applies to notation converted to api-json")
	}
	if len(req.KeepDerived) > 0 && !req.OmitDerived {
		return nil, statusError(connect.CodeInvalidArgument, "keep_derived names what omit_derived still writes: set omit_derived")
	}
	for _, name := range req.KeepDerived {
		if !slices.ContainsFunc(ontology.LookupProperty(name), func(p ontology.Property) bool { return p.Derived }) {
			return nil, statusErrorf(connect.CodeInvalidArgument, "keep_derived names %q, which is not a derived property of the metamodel", name)
		}
	}
	return &export.CompactAPIJSONOptions{OmitDerived: req.OmitDerived, KeepDerived: slices.Clone(req.KeepDerived)}, nil
}

// convertSource reads the model the request names, and the name to report it by.
// A model_hash converts the source that parse read rather than the file as it
// stands now, so a model is written back out as the client inspected it.
func (s *Service) convertSource(req *pb.ConvertRequest) (string, []byte, source.Kind, error) {
	switch src := req.Source.(type) {
	case *pb.ConvertRequest_Content:
		return "<content>", []byte(src.Content), source.KindUnknown, nil
	case *pb.ConvertRequest_ModelHash:
		cached, ok := s.cache.Get(src.ModelHash)
		if !ok {
			return "", nil, source.KindUnknown, statusErrorf(connect.CodeNotFound,
				"model %s is no longer cached: parse it again, or convert its file_path or content",
				src.ModelHash)
		}
		// A model of several documents is converted whole (convertModelOfDocuments).
		doc, err := cached.SoleDocument()
		if err != nil {
			return "", nil, source.KindUnknown, err
		}
		return doc.Source.Name(), doc.Source.Bytes(), doc.Source.Kind(), nil
	case *pb.ConvertRequest_FilePath:
		data, err := s.readNamedFile(src.FilePath)
		if err != nil {
			return "", nil, source.KindUnknown, err
		}
		return s.namedFilePath(src.FilePath), data, source.KindUnknown, nil
	default:
		return "", nil, source.KindUnknown, statusError(connect.CodeInvalidArgument, "source must be model_hash, file_path or content")
	}
}

// convertFrom resolves the source format, inferring it from the file name when
// the request left it unset.
func convertFrom(req *pb.ConvertRequest, name string) (convert.Format, error) {
	if req.FromFormat != "" {
		from, err := convert.ParseFormat(req.FromFormat)
		if err != nil {
			return 0, statusError(connect.CodeInvalidArgument, err.Error())
		}
		return from, nil
	}
	if req.GetModelHash() != "" {
		// Parse reads notation, so a cached model is notation whatever it was
		// named — including one parsed from inline content, which has no name.
		return convert.FormatSysML, nil
	}
	if req.GetFilePath() == "" {
		return 0, statusError(connect.CodeInvalidArgument, "from_format is required for inline content: expected "+convert.FormatList)
	}
	from, err := convert.FormatOfPath(name)
	if err != nil {
		return 0, statusError(connect.CodeInvalidArgument, convert.Advise(err, "pass from_format, or "+convert.ExtensionAdvice).Error())
	}
	return from, nil
}

// syntaxDiagnostics reports a SyntaxError as diagnostics, with spans when the
// input was notation and a bare message when it was not.
func syntaxDiagnostics(syntax *convert.SyntaxError) []*pb.Diagnostic {
	if syntax == nil {
		return nil
	}
	if len(syntax.Diags) > 0 && syntax.File != nil {
		diags := make([]*pb.Diagnostic, 0, len(syntax.Diags))
		for _, diag := range syntax.Diags {
			diags = append(diags, ParserDiagnosticToProto(diag, syntax.File))
		}
		return diags
	}
	diags := make([]*pb.Diagnostic, 0, len(syntax.Messages))
	for _, message := range syntax.Messages {
		diags = append(diags, &pb.Diagnostic{
			Severity: "error",
			Message:  message,
			Code:     SyntaxDiagnosticCode,
			Span:     &pb.Span{File: syntax.Name},
		})
	}
	return diags
}

// checkConvertDocuments refuses documents the request cannot write: any for a
// source other than a model_hash, and a name the model does not hold. A model
// no longer cached is left to the conversion to report.
func (s *Service) checkConvertDocuments(req *pb.ConvertRequest) error {
	if len(req.Documents) == 0 {
		return nil
	}
	if err := s.requireCapability(CapabilityConvertDocuments); err != nil {
		return err
	}
	hash, ok := req.Source.(*pb.ConvertRequest_ModelHash)
	if !ok {
		return statusError(connect.CodeInvalidArgument,
			"documents names documents of a model_hash; a file_path or content is one document, converted whole")
	}
	cached, found := s.cache.Get(hash.ModelHash)
	if !found {
		return nil
	}
	held := make([]string, 0, len(cached.Documents))
	for _, doc := range cached.Documents {
		held = append(held, doc.Source.Name())
	}
	for _, name := range req.Documents {
		if !slices.Contains(held, name) {
			return statusErrorf(connect.CodeInvalidArgument,
				"documents names %q, which model %s does not hold; its documents are %s",
				name, hash.ModelHash, strings.Join(held, ", "))
		}
	}
	return nil
}

// convertModelOfDocuments converts a cached model of several documents as one
// graph, each reference from one document to an element another declares
// linked to it, to Turtle or the API's JSON element form; when the request
// names documents, the others are referenced, not written. done is false for
// any other request, which converts one document as before.
func (s *Service) convertModelOfDocuments(ctx context.Context, req *pb.ConvertRequest) (*pb.ConvertResponse, bool, error) {
	hash, ok := req.Source.(*pb.ConvertRequest_ModelHash)
	if !ok {
		return nil, false, nil
	}
	cached, found := s.cache.Get(hash.ModelHash)
	if !found || (len(cached.Documents) < 2 && s.userLibrary == nil) {
		return nil, false, nil
	}
	to, err := convert.ParseFormat(req.ToFormat)
	if err != nil {
		return nil, true, statusError(connect.CodeInvalidArgument, err.Error())
	}
	if len(cached.Documents) == 1 && to != convert.FormatTurtle && to != convert.FormatAPIJSON {
		return nil, false, nil
	}
	if req.FromFormat != "" {
		if from, err := convert.ParseFormat(req.FromFormat); err != nil || from != convert.FormatSysML {
			return nil, true, statusError(connect.CodeInvalidArgument, "a model parsed from several documents is notation; from_format must be empty or sysml")
		}
	}
	// id_form is judged first, as for one document: one given for a notation
	// target is INVALID_ARGUMENT, whatever else the model's target refuses.
	opts, err := s.convertOptions(req, convert.FormatSysML, to)
	if err != nil {
		return nil, true, err
	}
	if err := s.checkConvertCheckDiagnostics(req, convert.FormatSysML); err != nil {
		return nil, true, err
	}
	if to != convert.FormatTurtle && to != convert.FormatAPIJSON {
		return nil, true, statusErrorf(connect.CodeFailedPrecondition,
			"notation is written for one document, and this model has %d; convert it to %s or %s, or convert each document",
			len(cached.Documents), convert.FormatTurtle, convert.FormatAPIJSON)
	}
	out, err := s.convertGraph(ctx, req, cached, to, opts)
	return out, true, err
}

// newConvertResponse starts the answer to a conversion between two formats with its
// status marked, so a caller that let a format be inferred reads the mapping it got.
func newConvertResponse(from, to convert.Format) *pb.ConvertResponse {
	resp := &pb.ConvertResponse{
		FromFormat: from.String(),
		ToFormat:   to.String(),
		Stability:  pb.StabilityStatus_STABILITY_STATUS_STABLE,
	}
	if convert.IsExperimental(from, to) {
		resp.Experimental = true
		resp.ExperimentalNotice = convert.Notice(from, to)
		resp.Stability = pb.StabilityStatus_STABILITY_STATUS_EXPERIMENTAL
	}
	return resp
}

func (s *Service) convertGraph(ctx context.Context, req *pb.ConvertRequest, cached *CachedModel, to convert.Format, opts convert.Options) (*pb.ConvertResponse, error) {
	resp := newConvertResponse(convert.FormatSysML, to)
	opts.Library = cached.exportLibrary()
	opts.LibraryReferences = s.libraryReferencesReceiver(resp)
	// A document the parser could not read whole is refused, as one converted
	// alone is: the graph would silently miss what the parser skipped.
	var refused []string
	sources := cached.graphDocuments()
	documents := make([]export.ModelDocument, 0, len(sources))
	for _, doc := range sources {
		if syntax := convert.SyntaxErrorOf(doc.Source.Name(), doc.Source, doc.ParseDiags); syntax != nil {
			refused = append(refused, syntax.Error())
			resp.Diagnostics = append(resp.Diagnostics, syntaxDiagnostics(syntax)...)
			continue
		}
		referenced := len(req.Documents) > 0 && !slices.Contains(req.Documents, doc.Source.Name())
		documents = append(documents, export.ModelDocument{File: doc.Source, Root: doc.Root, Referenced: referenced})
	}
	if len(refused) > 0 {
		resp.Diagnostics = s.filterDiagnosticCapabilities(resp.Diagnostics)
		resp.Error = strings.Join(refused, "\n")
		return resp, nil
	}
	// A refusal of the graph still reports what the check found: the model parsed.
	if req.IncludeCheckDiagnostics {
		defer func() { resp.Diagnostics = append(resp.Diagnostics, s.cachedCheckDiagnostics(req, cached)...) }()
	}
	cached.exportOnce.Do(func() { cached.exportModel = export.PrepareModelWithLibrary(documents, opts.Library) })
	toGraph := cached.exportModel.ToRDF
	if to == convert.FormatAPIJSON && !opts.WritesLibraryStubs() {
		toGraph = cached.exportModel.ElementGraph
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	graph, err := toGraph(ctx, req.Documents, opts.ID)
	unselected := slices.ContainsFunc(documents, func(doc export.ModelDocument) bool { return doc.Referenced })
	if err == nil && unselected && !opts.Projection.Empty() {
		// Resolve against the whole model with this request's id form; the
		// document-filtered output still decides what is written.
		full, fullErr := cached.exportModel.ElementGraph(ctx, nil, opts.ID)
		if fullErr != nil {
			err = fullErr
		} else {
			opts.ProjectionGraph = full
		}
	}
	if gone := callerGone(ctx, err); gone != nil {
		return nil, gone
	}
	if err != nil {
		if bad := projectionArgumentError(err); bad != nil {
			return nil, bad
		}
		resp.Error = err.Error()
		return resp, nil
	}
	out, err := convert.FromGraphWith(graph, to, opts)
	// A caller gone during the writing gets no answer, and the check is not run for it.
	if gone := ctx.Err(); gone != nil {
		return nil, gone
	}
	if err != nil {
		if bad := projectionArgumentError(err); bad != nil {
			return nil, bad
		}
		resp.Error = err.Error()
		return resp, nil
	}
	resp.Content = string(out)
	return resp, nil
}
