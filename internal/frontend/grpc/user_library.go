package grpc

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/buildinfo"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// CapabilityUserLibrary advertises the independent user-library diagnostics target.
const CapabilityUserLibrary = "user_library"

// WithUserLibraryPath adds the directory to the service's immutable library base.
func WithUserLibraryPath(path string) Option {
	return func(o *serviceOptions) { o.userLibraryPath = path }
}

type userLibrary struct {
	identity string
	files    map[string][]byte
	analyses map[diag.ConformanceMode]*userLibraryAnalysis
}

type userLibraryAnalysis struct {
	gathers  *passes.Gathers
	model    *CachedModel
	bindings *userLibraryBindingCheck
}

type userLibrarySource struct {
	positions *symbolfacts.Positional
	documents []*CachedDocument
	libs.Source
	files map[string][]byte
}

// Read includes user files while List enumerates only standard documents.
func (s userLibrarySource) Read(name string) ([]byte, error) {
	if data, ok := s.files[name]; ok {
		return slices.Clone(data), nil
	}
	return s.Source.Read(name)
}

func (s *Service) loadUserLibrary(path string) error {
	if err := s.requireCapability(CapabilityUserLibrary); err != nil {
		return err
	}
	inputs, err := readUserLibrary(path)
	if err != nil {
		return err
	}
	idx, src, err := libs.MutableLibrary()
	if err != nil {
		return err
	}
	// Only a possible binding conflict needs a separate standard-only index.
	// Both modes must compare against the original bytes, even after an edit.
	standard := sync.OnceValue(func() *symbols.Index {
		base, _ := libs.FrozenLibraryFrom(src)
		return base
	})
	user := &userLibrary{files: make(map[string][]byte), analyses: make(map[diag.ConformanceMode]*userLibraryAnalysis)}
	key := newModelKey()
	key.field(s.version)
	build := buildinfo.Resolve(buildinfo.Stamps{})
	key.field(build.Commit)
	key.field(build.BuildTime)
	key.field(build.GoVersion)
	for _, name := range src.List() {
		data, err := src.Read(name)
		if err != nil {
			return fmt.Errorf("standard library %q: %w", name, err)
		}
		key.field(name)
		key.field(string(data))
	}
	docs := make([]*CachedDocument, 0, len(inputs))
	for _, input := range inputs {
		if idx.DocumentRoot(input.name) != nil {
			return fmt.Errorf("user library document %q conflicts with the standard library", input.name)
		}
		doc, _ := s.parseDocument(input)
		docs = append(docs, doc)
		idx.AddDocumentWithKind(input.name, doc.Root, input.kind)
		user.files[input.name] = doc.Source.Bytes()
		key.field(input.name)
		key.field(input.language)
		key.field(input.content)
	}
	user.identity = key.sum()
	idx.ExpandWildcardImports()
	combined := &userLibrarySource{Source: src, files: user.files, documents: docs}
	baseModel := &CachedModel{Index: idx, Documents: docs}
	combined.positions = symbolfacts.NewPositional(idx, baseModel.positionalDocuments)
	for _, strict := range []bool{false, true} {
		mode := diag.ConformanceModeOf(strict)
		user.analyses[mode] = analyzeUserLibrary(standard, idx, combined, docs, mode)
	}
	idx.Freeze()
	s.libIndexes = newLibraryBase(func() (*symbols.Index, libs.Source) { return idx, combined })
	s.userLibrary = user
	return nil
}

func analyzeUserLibrary(standard func() *symbols.Index, idx *symbols.Index, src libs.Source, docs []*CachedDocument, mode diag.ConformanceMode) *userLibraryAnalysis {
	ctx := context.Background()
	model := &CachedModel{Index: idx, Library: src, Mode: mode}
	names := make([]string, 0, len(docs))
	clean := true
	for _, d := range docs {
		names = append(names, d.Source.Name())
		clean = clean && len(d.ParseDiags) == 0
		model.Documents = append(model.Documents, newCachedDocument(d.Root, d.Source, d.ParseDiags, diag.Clone(d.Diagnostics), d.Warnings))
	}
	result := &userLibraryAnalysis{model: model}
	if !clean {
		return result
	}
	text := documentSourceText(model.Documents, src)
	batch := &passes.Batch{Documents: names, Gathers: passes.NewGathers(), Source: text, Record: true}
	result.gathers = batch.Gathers
	uses := make(symbols.SegmentUses)
	observed := idx.RecordingSegmentUses(uses)
	passes.PrepareBatch(observed, batch)
	reads := make(map[string]*resolve.Reads, len(docs))
	for _, d := range model.Documents {
		d.Unfiltered, reads[d.Source.Name()], _ = passes.AnalyzeInBatch(d.Source.Name(), d.Source.Kind(), d.Root, d.Diagnostics, observed, passes.Options{Conformance: mode, Context: ctx, ModelHygiene: true, UnusedDefinitions: true}, batch)
		d.Diagnostics = passes.WithoutLints(d.Unfiltered, nil, nil)
		if slices.ContainsFunc(d.Diagnostics, diag.Diagnostic.Blocking) {
			clean = false
		}
	}
	model.Findings = modelFindings(idx, model.Documents)
	if !clean {
		return result
	}
	result.bindings = newUserLibraryBindingCheck(standard, docs, mode, text, idx, reads, uses)
	return result
}

func (s *Service) validateLibraryInputs(inputs []sourceInput, mode diag.ConformanceMode) error {
	if s.userLibrary == nil {
		return nil
	}
	if s.userLibrary.analyses[mode].bindings == nil {
		return statusError(connect.CodeFailedPrecondition, "user library has errors; request its diagnostics with GetDiagnostics")
	}
	for _, input := range inputs {
		if _, ok := s.userLibrary.files[input.name]; ok {
			return statusErrorf(connect.CodeInvalidArgument, "document %q conflicts with the user library", input.name)
		}
	}
	return nil
}

func (s *Service) checkLibraryBindings(ctx context.Context, m *CachedModel, delta *symbols.Changes) error {
	if s.userLibrary == nil {
		return nil
	}
	bindings := s.userLibrary.analyses[m.Mode].bindings
	check := bindings.check
	if delta != nil {
		ok, err := bindings.unchanged(ctx, m.Index, *delta, m.Documents)
		if ok || err != nil {
			return err
		}
		check = bindings.compare
	}
	findings, err := check(ctx, m.Documents, documentSourceText(m.Documents, m.Library))
	if err != nil {
		return err
	}
	if len(findings) > 0 {
		return statusError(connect.CodeInvalidArgument, findings[0].Message)
	}
	return nil
}

func (s *Service) diagnosticsTarget(req *pb.DiagnosticsRequest) (*CachedModel, error) {
	if req.UserLibrary {
		if err := s.requireCapability(CapabilityUserLibrary); err != nil {
			return nil, err
		}
		if req.ModelHash != "" {
			return nil, statusError(connect.CodeInvalidArgument, "choose a model or the user library")
		}
		if s.userLibrary == nil {
			return nil, statusError(connect.CodeFailedPrecondition, "no user library configured")
		}
		if req.StrictConformance {
			if err := s.requireCapability(CapabilityStrictConformance); err != nil {
				return nil, err
			}
		}
		return s.userLibrary.analyses[diag.ConformanceModeOf(req.StrictConformance)].model, nil
	}
	if req.StrictConformance {
		return nil, statusError(connect.CodeInvalidArgument, "strict_conformance requires user_library")
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}
	return cached, nil
}

func (s *Service) projectGathers(mode diag.ConformanceMode) *passes.Gathers {
	if s.userLibrary == nil {
		return passes.NewGathers()
	}
	return s.userLibrary.analyses[mode].gathers.Overlay()
}
