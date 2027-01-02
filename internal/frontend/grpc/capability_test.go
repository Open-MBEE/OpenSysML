package grpc

import (
	"context"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
)

// availableService is a service that supplies the capability: the default one, except
// that engines_external is what starting with -serve-external-engines grants.
func availableService(t *testing.T, capability string) *Service {
	t.Helper()
	if capability != CapabilityEnginesExternal {
		return mustNewService(t, 10)
	}
	srv, err := NewService(10, "test", ServeExternalEngines(analysis.ServeAll))
	if err != nil {
		t.Fatalf("NewService serving all: %v", err)
	}
	return srv
}

func TestCapabilityAvailabilityDrivesAdvertisementAndRefusal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, capability := range Capabilities() {
		t.Run(capability, func(t *testing.T) {
			available := availableService(t, capability)
			closeAtEnd(t, available)
			info, err := available.GetServerInfo(ctx, &pb.ServerInfoRequest{})
			if err != nil {
				t.Fatalf("GetServerInfo available: %v", err)
			}
			if !slices.Contains(info.Capabilities, capability) {
				t.Fatalf("available service does not advertise %q", capability)
			}
			if err := available.requireCapability(capability); err != nil {
				t.Errorf("advertised capability %q was refused: %v", capability, err)
			}

			unavailable := mustNewServiceWithout(t, capability)
			info, err = unavailable.GetServerInfo(ctx, &pb.ServerInfoRequest{})
			if err != nil {
				t.Fatalf("GetServerInfo unavailable: %v", err)
			}
			if slices.Contains(info.Capabilities, capability) {
				t.Fatalf("unavailable service advertises %q", capability)
			}
			err = unavailable.requireCapability(capability)
			if connect.CodeOf(err) != connect.CodeUnimplemented || !strings.Contains(err.Error(), capability) {
				t.Errorf("refusal = %v, want UNIMPLEMENTED naming %q", err, capability)
			}
		})
	}
}

func TestUnavailableCapabilityMustBeKnown(t *testing.T) {
	t.Parallel()
	if _, err := NewServiceWithUnavailableCapabilitiesForTesting(10, "test", []string{"not-a-capability"}); err == nil {
		t.Fatal("unknown unavailable capability was accepted")
	}
}

func TestCapabilityGatedRequestsAreRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name       string
		capability string
		call       func(*Service) error
	}{
		{"convert", CapabilityConvert, func(s *Service) error {
			_, err := s.Convert(ctx, &pb.ConvertRequest{})
			return err
		}},
		{"migrate", CapabilityMigrate, func(s *Service) error {
			_, err := s.Migrate(ctx, &pb.MigrateRequest{})
			return err
		}},
		{"query", CapabilityQuery, func(s *Service) error {
			_, err := s.Query(ctx, &pb.QueryRequest{})
			return err
		}},
		{"query order by", CapabilityQueryOrderBy, func(s *Service) error {
			_, err := s.Query(ctx, &pb.QueryRequest{
				ModelHash: "any", Query: &pb.Query{OrderBy: []string{"name"}},
			})
			return err
		}},
		{"oslc query", CapabilityOSLCQuery, func(s *Service) error {
			_, err := s.Query(ctx, &pb.QueryRequest{OslcQuery: "oslc.where=rdf:type=\"PartUsage\""})
			return err
		}},
		{"apply edits", CapabilityApplyEdits, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{})
			return err
		}},
		{"authoring", CapabilityAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addMemberOp("", "part def", "P")},
			})
			return err
		}},
		{"connection authoring", CapabilityConnectionAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addConnectionOp("", "flow", "a", "b", "", "")},
			})
			return err
		}},
		{"satisfy authoring", CapabilitySatisfyAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addSatisfyOp("P::r", "P::r", "", false, false)},
			})
			return err
		}},
		{"requirement constraint authoring", CapabilityRequirementConstraintAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addRequirementConstraintOp("P::r", "require", "true", "")},
			})
			return err
		}},
		{"transition authoring", CapabilityTransitionAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addTransitionOp(&pb.AddTransitionEdit{Owner: "P::S", Source: "idle", Target: "idle"})},
			})
			return err
		}},
		{"metadata prefix authoring", CapabilityMetadataPrefixAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addMetadataPrefixOp("P::A", "P::M")},
			})
			return err
		}},
		{"sequence authoring", CapabilitySequenceAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addSequenceOp("P::A", "then", "done", "", "", "", "")},
			})
			return err
		}},
		{"action-body statement authoring", CapabilityActionBodyStatementAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{{
					Operation: &pb.EditOperation_AddSequence{AddSequence: &pb.AddSequenceEdit{
						Owner: "P::A", Keyword: "then", MemberKind: "assign",
						Target: "x", Value: "1",
					}},
				}},
			})
			return err
		}},
		{"implicit parameters", CapabilityImplicitParameters, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{{
					Operation: &pb.EditOperation_AddMember{AddMember: &pb.AddMemberEdit{
						Owner: "P", Kind: "", Name: "x", Direction: "in",
					}},
				}},
			})
			return err
		}},
		{"constraint body authoring", CapabilityConstraintBodyAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{{
					Operation: &pb.EditOperation_AddMember{AddMember: &pb.AddMemberEdit{
						Owner: "P", Kind: "constraint", Name: "c", BodyExpression: "true",
					}},
				}},
			})
			return err
		}},
		{"state action authoring", CapabilityStateActionAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addMemberOp("P::S", "do action", "a")},
			})
			return err
		}},
		{"import authoring", CapabilityImportAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addImportOp("P", "", "ScalarValues::*", false, false, nil)},
			})
			return err
		}},
		{"member modifiers", CapabilityMemberModifiers, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{{
					Operation: &pb.EditOperation_AddMember{AddMember: &pb.AddMemberEdit{
						Owner: "P", Kind: "part def", Name: "X", IsAbstract: true,
					}},
				}},
			})
			return err
		}},
		{"documentation authoring", CapabilityDocumentationAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addDocumentationOp("P", "Text.", false)},
			})
			return err
		}},
		{"comment authoring", CapabilityCommentAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addCommentOp("P", "Text.")},
			})
			return err
		}},
		{"note authoring", CapabilityCommentAuthoring, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{
				Operations: []*pb.EditOperation{addNoteOp("P", "Text.")},
			})
			return err
		}},
		{"edit documents", CapabilityEditDocuments, func(s *Service) error {
			_, err := s.ApplyEdits(ctx, &pb.ApplyEditsRequest{Document: "q.sysml"})
			return err
		}},
		{"convert documents", CapabilityConvertDocuments, func(s *Service) error {
			_, err := s.Convert(ctx, &pb.ConvertRequest{
				Source:     &pb.ConvertRequest_Content{Content: "package P;"},
				FromFormat: "sysml",
				ToFormat:   "api-json",
				Documents:  []string{"p.sysml"},
			})
			return err
		}},
		{"convert compact", CapabilityConvertCompact, func(s *Service) error {
			_, err := s.Convert(ctx, &pb.ConvertRequest{
				Source:     &pb.ConvertRequest_Content{Content: "package P;"},
				FromFormat: "sysml",
				ToFormat:   "api-json",
				Compact:    true,
			})
			return err
		}},
		{"convert check diagnostics", CapabilityConvertCheckDiagnostics, func(s *Service) error {
			_, err := s.Convert(ctx, &pb.ConvertRequest{
				Source:                  &pb.ConvertRequest_Content{Content: "package P;"},
				FromFormat:              "sysml",
				ToFormat:                "api-json",
				IncludeCheckDiagnostics: true,
			})
			return err
		}},
		{"parse sources affected", CapabilityParseSourcesAffected, func(s *Service) error {
			_, err := s.ParseSources(ctx, &pb.ParseSourcesRequest{
				Documents:     inlineDocuments("p.sysml", "package P;"),
				BaseModelHash: "base",
			})
			return err
		}},
		{"parse sources keep", CapabilityParseSourcesKeep, func(s *Service) error {
			keep := false
			_, err := s.ParseSources(ctx, &pb.ParseSourcesRequest{
				Documents: inlineDocuments("p.sysml", "package P;"),
				Keep:      &keep,
			})
			return err
		}},
		{"inline language", CapabilityInlineLanguage, func(s *Service) error {
			_, err := s.ParseFile(ctx, &pb.ParseFileRequest{
				Source:   &pb.ParseFileRequest_Content{Content: "package P;"},
				Language: "sysml",
			})
			return err
		}},
		{"strict conformance", CapabilityStrictConformance, func(s *Service) error {
			_, err := s.ParseFile(ctx, &pb.ParseFileRequest{
				Source:            &pb.ParseFileRequest_Content{Content: "package P;"},
				StrictConformance: true,
			})
			return err
		}},
		{"evaluate subject", CapabilityEvaluateSubject, func(s *Service) error {
			_, err := s.Evaluate(ctx, &pb.EvaluateRequest{SubjectSymbolId: "P"})
			return err
		}},
		{"verify constraint", CapabilityVerification, func(s *Service) error {
			_, err := s.VerifyConstraint(ctx, &pb.VerifyConstraintRequest{})
			return err
		}},
		{"verify requirement", CapabilityVerification, func(s *Service) error {
			_, err := s.VerifyRequirement(ctx, &pb.VerifyRequirementRequest{})
			return err
		}},
		{"verify satisfaction", CapabilityVerification, func(s *Service) error {
			_, err := s.VerifySatisfaction(ctx, &pb.VerifySatisfactionRequest{})
			return err
		}},
		{"validate instance", CapabilityVerification, func(s *Service) error {
			_, err := s.ValidateInstance(ctx, &pb.ValidateInstanceRequest{})
			return err
		}},
		{"evaluate calc", CapabilityVerification, func(s *Service) error {
			_, err := s.EvaluateCalc(ctx, &pb.EvaluateCalcRequest{})
			return err
		}},
		{"run analysis", CapabilityVerification, func(s *Service) error {
			_, err := s.RunAnalysis(ctx, &pb.RunAnalysisRequest{})
			return err
		}},
		{"execute action schedule", CapabilitySchedule, func(s *Service) error {
			_, err := s.ExecuteAction(ctx, &pb.ExecuteActionRequest{Schedule: "declared"})
			return err
		}},
		{"execute state schedule", CapabilitySchedule, func(s *Service) error {
			_, err := s.ExecuteState(ctx, &pb.ExecuteStateRequest{Schedule: "declared"})
			return err
		}},
		{"run analysis schedule", CapabilitySchedule, func(s *Service) error {
			_, err := s.RunAnalysis(ctx, &pb.RunAnalysisRequest{Schedule: "declared"})
			return err
		}},
		{"execute action performer", CapabilityPerformer, func(s *Service) error {
			_, err := s.ExecuteAction(ctx, &pb.ExecuteActionRequest{PerformerSymbolId: "Wire::pair.craft"})
			return err
		}},
		{"execute state performer", CapabilityPerformer, func(s *Service) error {
			_, err := s.ExecuteState(ctx, &pb.ExecuteStateRequest{PerformerSymbolId: "Wire::pair.craft"})
			return err
		}},
		{"export graphs", CapabilityExportGraphs, func(s *Service) error {
			_, err := s.ExportGraphs(ctx, &pb.ExportGraphsRequest{ModelHash: "any", Subject: "Any"})
			return err
		}},
		{"check behavior", CapabilityCheck, func(s *Service) error {
			_, err := s.CheckBehavior(ctx, &pb.CheckBehaviorRequest{ModelHash: "any", ActionSymbolId: "Any"})
			return err
		}},
		{"render document html", CapabilityRenderDocumentHTML, func(s *Service) error {
			_, err := s.RenderDocument(ctx, &pb.RenderDocumentRequest{
				ModelHash: "any", DocumentId: "Any", Form: "html",
			})
			return err
		}},
		{"render document asciidoc", CapabilityRenderDocumentAsciiDoc, func(s *Service) error {
			_, err := s.RenderDocument(ctx, &pb.RenderDocumentRequest{
				ModelHash: "any", DocumentId: "Any", Form: "asciidoc",
			})
			return err
		}},
		{"render view form", CapabilityRenderViewForm, func(s *Service) error {
			_, err := s.RenderView(ctx, &pb.RenderViewRequest{ModelHash: "any", View: "Any", Form: "dot"})
			return err
		}},
		{"render view roles", CapabilityRenderViewRoles, func(s *Service) error {
			_, err := s.RenderView(ctx, &pb.RenderViewRequest{ModelHash: "any", View: "Any", Roles: "shared"})
			return err
		}},
		{"user library diagnostics", CapabilityUserLibrary, func(s *Service) error {
			_, err := s.GetDiagnostics(ctx, &pb.DiagnosticsRequest{UserLibrary: true})
			return err
		}},
		{"render view writer option", CapabilityRenderViewForm, func(s *Service) error {
			_, err := s.RenderView(ctx, &pb.RenderViewRequest{ModelHash: "any", View: "Any", Palette: "okabe-ito"})
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.call(mustNewServiceWithout(t, test.capability))
			if connect.CodeOf(err) != connect.CodeUnimplemented {
				t.Fatalf("status = %s, want UNIMPLEMENTED: %v", connect.CodeOf(err), err)
			}
			if !strings.Contains(err.Error(), test.capability) {
				t.Errorf("message = %q, want capability %q", err.Error(), test.capability)
			}
		})
	}
}

func TestUnsetCapabilityGatedFieldsKeepWorking(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	source := &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: "package P;"},
	}
	for _, capability := range []string{CapabilityStrictConformance, CapabilityInlineLanguage} {
		srv := mustNewServiceWithout(t, capability)
		if _, err := srv.ParseFile(ctx, source); err != nil {
			t.Errorf("ParseFile without %s field: %v", capability, err)
		}
	}

	srv := mustNewServiceWithout(t, CapabilityEvaluateSubject)
	parsed, err := srv.ParseFile(ctx, source)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if _, err := srv.Evaluate(ctx, &pb.EvaluateRequest{
		ModelHash:  parsed.ModelHash,
		Expression: "2 + 2",
	}); err != nil {
		t.Errorf("Evaluate without subject: %v", err)
	}

	srv = mustNewServiceWithout(t, CapabilityOSLCQuery)
	_, err = srv.Query(ctx, &pb.QueryRequest{ModelHash: "missing", Query: &pb.Query{}})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("structured Query status = %s, want NOT_FOUND: %v", connect.CodeOf(err), err)
	}

	srv = mustNewServiceWithout(t, CapabilityAuthoring)
	_, err = srv.ApplyEdits(ctx, &pb.ApplyEditsRequest{
		ModelHash: "missing",
		Operations: []*pb.EditOperation{{Operation: &pb.EditOperation_Rename{
			Rename: &pb.RenameEdit{Target: "P", NewName: "Q"},
		}}},
	})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("non-authoring edit status = %s, want NOT_FOUND: %v", connect.CodeOf(err), err)
	}
}

func TestResponseCapabilitiesControlPopulationWithoutRefusing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewServiceWithout(t,
		CapabilityTypeFacts,
		CapabilitySymbolAttributes,
		CapabilityFeatureValues,
		CapabilityEnumValues,
		CapabilityUnsetValue,
	)
	parsed, err := srv.ParseFile(ctx, &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: `
enum def Color { red; }
part def P {
	attribute c : Color = Color::red;
	attribute n : Integer;
}
`},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	symbol, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{
		ModelHash: parsed.ModelHash,
		SymbolId:  "P::c",
	})
	if err != nil {
		t.Fatalf("GetSymbol: %v", err)
	}
	if symbol.Symbol.GetTypeInfo() != nil || symbol.Symbol.GetMultiplicity() != nil ||
		len(symbol.Symbol.GetSpecializations()) != 0 || len(symbol.Symbol.GetAttributes()) != 0 {
		t.Errorf("response-only facts were populated: %+v", symbol.Symbol)
	}
	instantiated, err := srv.Instantiate(ctx, &pb.InstantiateRequest{
		ModelHash: parsed.ModelHash,
		SymbolId:  "P",
	})
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if len(instantiated.Instance.GetFeatureValues()) != 0 {
		t.Errorf("feature_values = %v, want none", instantiated.Instance.GetFeatureValues())
	}
}

func TestRenderDocumentFileNameIsWithheldWithoutItsCapability(t *testing.T) {
	t.Parallel()
	srv := mustNewServiceWithout(t, CapabilityRenderDocumentFileName)
	hash := parseTelescope(t, srv)
	resp, err := srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{
		ModelHash: hash, DocumentId: "Observatory::MassReport",
	})
	if err != nil {
		t.Fatalf("RenderDocument: %v", err)
	}
	if resp.FileName != "" || resp.Markdown == "" {
		t.Errorf("file name = %q (want empty), markdown empty = %v", resp.FileName, resp.Markdown == "")
	}
}

// A capability is appended after every one before it: the newest ends the
// list, directly after the ones that were newest before it.
func TestElementOperationsCapabilityIsTheNewest(t *testing.T) {
	t.Parallel()
	all := Capabilities()
	want := []string{
		CapabilityInlineDocumentQuery, CapabilitySymbolNameResolution, CapabilityRenderViewForm,
		CapabilitySymbolAnnotatingMetadata, CapabilitySymbolLookupKind, CapabilitySymbolMemberDirection,
		CapabilityCoordinateFrameValues, CapabilityQueryResultView, CapabilityRenderNodeShape,
		CapabilityElementPropertiesImplied, CapabilityGraphCutoffWarnings, CapabilityUnitSystem,
		CapabilitySymbolWrittenFacts, CapabilitySymbolDerivedReads,
		CapabilityImportDiagramStructure,
		CapabilityRenderViewRoles,
		CapabilityParseGraphFormats,
		CapabilityUserLibrary,
		CapabilityElementOperations,
	}
	if len(all) < len(want) || !slices.Equal(all[len(all)-len(want):], want) {
		t.Errorf("capabilities %v do not end with %q, the newest last", all, want)
	}
}

func TestUnavailableValueCapabilitiesUseUnsupportedNull(t *testing.T) {
	t.Parallel()
	srv := mustNewServiceWithout(t, CapabilityEnumValues, CapabilityUnsetValue)
	enumValue := &pb.Value{Kind: &pb.Value_EnumLiteral{EnumLiteral: &pb.EnumLiteral{Name: "red"}}}
	unsetValue := &pb.Value{Kind: &pb.Value_Unset{Unset: true}}
	srv.filterValueCapabilities(enumValue)
	srv.filterValueCapabilities(unsetValue)
	if !strings.Contains(enumValue.GetNull(), "enumeration") {
		t.Errorf("enum value = %v, want unsupported null", enumValue)
	}
	if !strings.Contains(unsetValue.GetNull(), "unset") {
		t.Errorf("unset value = %v, want unsupported null", unsetValue)
	}
}
