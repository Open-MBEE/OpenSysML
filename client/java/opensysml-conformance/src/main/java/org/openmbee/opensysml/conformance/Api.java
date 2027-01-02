package org.openmbee.opensysml.conformance;

import com.google.protobuf.Message;
import org.openmbee.opensysml.ActionRun;
import org.openmbee.opensysml.Analysis;
import org.openmbee.opensysml.AnalysisException;
import org.openmbee.opensysml.AnalysisOptions;
import org.openmbee.opensysml.DiagnosticsOptions;
import org.openmbee.opensysml.Calculation;
import org.openmbee.opensysml.Capabilities;
import org.openmbee.opensysml.CapabilityException;
import org.openmbee.opensysml.Condition;
import org.openmbee.opensysml.Connection;
import org.openmbee.opensysml.Lookup;
import org.openmbee.opensysml.Conversion;
import org.openmbee.opensysml.ConversionOptions;
import org.openmbee.opensysml.DocumentQueryResult;
import org.openmbee.opensysml.DocumentValue;
import org.openmbee.opensysml.DocumentForm;
import org.openmbee.opensysml.Edit;
import org.openmbee.opensysml.EditException;
import org.openmbee.opensysml.EditOptions;
import org.openmbee.opensysml.EditResult;
import org.openmbee.opensysml.ElementProperties;
import org.openmbee.opensysml.InstancePaths;
import org.openmbee.opensysml.ExecutionOptions;
import org.openmbee.opensysml.Exploration;
import org.openmbee.opensysml.Instantiation;
import org.openmbee.opensysml.Language;
import org.openmbee.opensysml.Migration;
import org.openmbee.opensysml.MigrationOptions;
import org.openmbee.opensysml.Model;
import org.openmbee.opensysml.ModelException;
import org.openmbee.opensysml.OperationResult;
import org.openmbee.opensysml.ParseOptions;
import org.openmbee.opensysml.Query;
import org.openmbee.opensysml.QueryElement;
import org.openmbee.opensysml.RenderedDocument;
import org.openmbee.opensysml.RenderedView;
import org.openmbee.opensysml.CheckOptions;
import org.openmbee.opensysml.CheckResult;
import org.openmbee.opensysml.Graphs;
import org.openmbee.opensysml.RenderViewPorts;
import org.openmbee.opensysml.RenderViewOptions;
import org.openmbee.opensysml.RenderViewRoles;
import org.openmbee.opensysml.Satisfaction;
import org.openmbee.opensysml.ServiceException;
import org.openmbee.opensysml.SourceDocument;
import org.openmbee.opensysml.StateRun;
import org.openmbee.opensysml.RecordOptions;
import org.openmbee.opensysml.Recording;
import org.openmbee.opensysml.RunsOptions;
import org.openmbee.opensysml.SweepOptions;
import org.openmbee.opensysml.SweepRange;
import org.openmbee.opensysml.Symbol;
import org.openmbee.opensysml.SymbolNotFoundException;
import org.openmbee.opensysml.SymbolOptions;
import org.openmbee.opensysml.TransportException;
import org.openmbee.opensysml.Validation;
import org.openmbee.opensysml.Value;
import org.openmbee.opensysml.Verification;
import org.openmbee.opensysml.VerifyOptions;
import org.openmbee.opensysml.internal.Protos;
import org.openmbee.opensysml.proto.ApplyEditsRequest;
import org.openmbee.opensysml.proto.ApplyEditsResponse;
import org.openmbee.opensysml.proto.CompositeConstraint;
import org.openmbee.opensysml.proto.Constraint;
import org.openmbee.opensysml.proto.ConvertRequest;
import org.openmbee.opensysml.proto.ConvertResponse;
import org.openmbee.opensysml.proto.DiagnosticsRequest;
import org.openmbee.opensysml.proto.DiagnosticsResponse;
import org.openmbee.opensysml.proto.EvaluateCalcRequest;
import org.openmbee.opensysml.proto.EvaluateCalcResponse;
import org.openmbee.opensysml.proto.EvaluateRequest;
import org.openmbee.opensysml.proto.EvaluateResponse;
import org.openmbee.opensysml.proto.ExecuteActionRequest;
import org.openmbee.opensysml.proto.ExecuteActionResponse;
import org.openmbee.opensysml.proto.ExecuteStateRequest;
import org.openmbee.opensysml.proto.ExecuteStateResponse;
import org.openmbee.opensysml.proto.DocumentObject;
import org.openmbee.opensysml.proto.GetElementPropertiesRequest;
import org.openmbee.opensysml.proto.GetElementPropertiesResponse;
import org.openmbee.opensysml.proto.InvokeElementOperationRequest;
import org.openmbee.opensysml.proto.InvokeElementOperationResponse;
import org.openmbee.opensysml.proto.GetInstanceRequest;
import org.openmbee.opensysml.proto.GetInstanceResponse;
import org.openmbee.opensysml.proto.GetSymbolRequest;
import org.openmbee.opensysml.proto.InstancePathsRequest;
import org.openmbee.opensysml.proto.InstancePathsResponse;
import org.openmbee.opensysml.proto.InstantiateRequest;
import org.openmbee.opensysml.proto.InstantiateResponse;
import org.openmbee.opensysml.proto.ListEnginesRequest;
import org.openmbee.opensysml.proto.MigrateRequest;
import org.openmbee.opensysml.proto.MigrateResponse;
import org.openmbee.opensysml.proto.ListEnginesResponse;
import org.openmbee.opensysml.proto.ParseFileRequest;
import org.openmbee.opensysml.proto.ParseFileResponse;
import org.openmbee.opensysml.proto.ParseSourcesRequest;
import org.openmbee.opensysml.proto.ParseSourcesResponse;
import org.openmbee.opensysml.proto.PrimitiveConstraint;
import org.openmbee.opensysml.proto.QueryRequest;
import org.openmbee.opensysml.proto.QueryResponse;
import org.openmbee.opensysml.proto.RenderDocumentRequest;
import org.openmbee.opensysml.proto.RenderDocumentResponse;
import org.openmbee.opensysml.CompareOptions;
import org.openmbee.opensysml.DataImport;
import org.openmbee.opensysml.DiagramImportOptions;
import org.openmbee.opensysml.proto.CompareResultsRequest;
import org.openmbee.opensysml.proto.CompareResultsResponse;
import org.openmbee.opensysml.proto.ImportDataRequest;
import org.openmbee.opensysml.proto.ImportDataResponse;
import org.openmbee.opensysml.proto.ImportDiagramRequest;
import org.openmbee.opensysml.proto.ImportDiagramResponse;
import java.util.OptionalDouble;
import java.util.OptionalLong;
import org.openmbee.opensysml.proto.CheckBehaviorRequest;
import org.openmbee.opensysml.proto.CheckBehaviorResponse;
import org.openmbee.opensysml.proto.ExportGraphsRequest;
import org.openmbee.opensysml.proto.ExportGraphsResponse;
import org.openmbee.opensysml.proto.RenderViewRequest;
import org.openmbee.opensysml.proto.RenderViewResponse;
import org.openmbee.opensysml.proto.RunAnalysisRequest;
import org.openmbee.opensysml.proto.RunAnalysisResponse;
import org.openmbee.opensysml.proto.RunDocumentQueryRequest;
import org.openmbee.opensysml.proto.RunDocumentQueryResponse;
import org.openmbee.opensysml.proto.RecordRunRequest;
import org.openmbee.opensysml.proto.RecordRunResponse;
import org.openmbee.opensysml.proto.RunRunsRequest;
import org.openmbee.opensysml.proto.RunRunsResponse;
import org.openmbee.opensysml.proto.RunSweepRequest;
import org.openmbee.opensysml.proto.RunSweepResponse;
import org.openmbee.opensysml.proto.SelfCheckRequest;
import org.openmbee.opensysml.proto.SelfCheckResponse;
import org.openmbee.opensysml.proto.ServerInfoRequest;
import org.openmbee.opensysml.proto.ServerInfoResponse;
import org.openmbee.opensysml.proto.SymbolResponse;
import org.openmbee.opensysml.proto.Sysml;
import org.openmbee.opensysml.proto.ValidateInstanceRequest;
import org.openmbee.opensysml.proto.ValidateInstanceResponse;
import org.openmbee.opensysml.proto.VerifyConstraintRequest;
import org.openmbee.opensysml.proto.VerifyConstraintResponse;
import org.openmbee.opensysml.proto.VerifyRequirementRequest;
import org.openmbee.opensysml.proto.VerifyRequirementResponse;
import org.openmbee.opensysml.proto.VerifySatisfactionRequest;
import org.openmbee.opensysml.proto.VerifySatisfactionResponse;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.function.Predicate;
import java.util.Set;
import java.util.TreeSet;

/**
 * Makes a scenario's call through the client's public API and writes the answer back as the
 * response message the scenario is stated against. An RPC the API does not cover is reported as such
 * rather than called over the transport, which is what the skipped count in a report counts.
 */
final class Api {

  private static final String RPC_EVALUATE = "Evaluate";
  private static final String RPC_EVALUATE_CALC = "EvaluateCalc";
  private static final String RPC_EXECUTE_ACTION = "ExecuteAction";
  private static final String RPC_EXECUTE_STATE = "ExecuteState";
  private static final String RPC_GET_DIAGNOSTICS = "GetDiagnostics";
  private static final String RPC_GET_SERVER_INFO = "GetServerInfo";
  private static final String RPC_GET_SYMBOL = "GetSymbol";
  private static final String RPC_GET_ELEMENT_PROPERTIES = "GetElementProperties";
  private static final String RPC_INVOKE_ELEMENT_OPERATION = "InvokeElementOperation";
  private static final String RPC_GET_INSTANCE = "GetInstance";
  private static final String RPC_INSTANCE_PATHS = "InstancePaths";
  private static final String RPC_INSTANTIATE = "Instantiate";
  private static final String RPC_LIST_ENGINES = "ListEngines";
  private static final String RPC_PARSE_FILE = "ParseFile";
  private static final String RPC_PARSE_SOURCES = "ParseSources";
  private static final String RPC_CONVERT = "Convert";
  private static final String RPC_MIGRATE = "Migrate";
  private static final String RPC_APPLY_EDITS = "ApplyEdits";
  private static final String RPC_QUERY = "Query";
  private static final String RPC_RUN_ANALYSIS = "RunAnalysis";
  private static final String RPC_RUN_SWEEP = "RunSweep";
  private static final String RPC_RUN_DOCUMENT_QUERY = "RunDocumentQuery";
  private static final String RPC_RENDER_DOCUMENT = "RenderDocument";
  private static final String RPC_EXPORT_GRAPHS = "ExportGraphs";
  private static final String RPC_RUN_RUNS = "RunRuns";
  private static final String RPC_SELF_CHECK = "SelfCheck";
  private static final String RPC_RECORD_RUN = "RecordRun";
  private static final String RPC_IMPORT_DATA = "ImportData";
  private static final String RPC_IMPORT_DIAGRAM = "ImportDiagram";
  private static final String RPC_COMPARE_RESULTS = "CompareResults";
  private static final String RPC_CHECK_BEHAVIOR = "CheckBehavior";
  private static final String RPC_RENDER_VIEW = "RenderView";
  private static final String RPC_VALIDATE_INSTANCE = "ValidateInstance";
  private static final String RPC_VERIFY_CONSTRAINT = "VerifyConstraint";
  private static final String RPC_VERIFY_REQUIREMENT = "VerifyRequirement";
  private static final String RPC_VERIFY_SATISFACTION = "VerifySatisfaction";

  /** The RPCs the public API covers, and so the ones a scenario can be run through it. */
  static final Set<String> COVERED =
      Set.of(
          RPC_GET_SERVER_INFO,
          RPC_LIST_ENGINES,
          RPC_PARSE_FILE,
          RPC_GET_SYMBOL,
          RPC_GET_ELEMENT_PROPERTIES,
          RPC_INVOKE_ELEMENT_OPERATION,
          RPC_GET_INSTANCE,
          RPC_INSTANCE_PATHS,
          RPC_GET_DIAGNOSTICS,
          RPC_EVALUATE,
          RPC_INSTANTIATE,
          RPC_EXECUTE_ACTION,
          RPC_EXECUTE_STATE,
          RPC_VERIFY_CONSTRAINT,
          RPC_VERIFY_REQUIREMENT,
          RPC_VERIFY_SATISFACTION,
          RPC_VALIDATE_INSTANCE,
          RPC_EVALUATE_CALC,
          RPC_RUN_ANALYSIS,
          RPC_QUERY,
          RPC_PARSE_SOURCES,
          RPC_CONVERT,
          RPC_MIGRATE,
          RPC_APPLY_EDITS,
          RPC_RUN_SWEEP,
          RPC_RUN_DOCUMENT_QUERY,
          RPC_RENDER_DOCUMENT,
          RPC_RENDER_VIEW,
          RPC_EXPORT_GRAPHS,
          RPC_RUN_RUNS,
          RPC_SELF_CHECK,
          RPC_RECORD_RUN,
          RPC_IMPORT_DATA,
          RPC_IMPORT_DIAGRAM,
          RPC_COMPARE_RESULTS,
          RPC_CHECK_BEHAVIOR);

  private final Connection connection;

  Api(Connection connection) {
    this.connection = connection;
  }

  /** What a call answered: a response, a refusal carrying a status, or nothing the API can do. */
  sealed interface Answer {
    /** The service answered. */
    record Answered(Message response) implements Answer {}

    /** The call was refused with a status. */
    record Refused(String status, String message) implements Answer {}

    /** The public API cannot make this call, so the scenario is skipped. */
    record Unsupported(String reason) implements Answer {}
  }

  /**
   * An empty request of the method's input type, which the scenario's protobuf JSON is merged into.
   *
   * @param method the bare method name
   * @return a builder of that method's request
   */
  static Message.Builder request(String method) {
    return switch (method) {
      case RPC_GET_SERVER_INFO -> ServerInfoRequest.newBuilder();
      case RPC_LIST_ENGINES -> ListEnginesRequest.newBuilder();
      case RPC_PARSE_FILE -> ParseFileRequest.newBuilder();
      case RPC_PARSE_SOURCES -> ParseSourcesRequest.newBuilder();
      case RPC_CONVERT -> ConvertRequest.newBuilder();
      case RPC_MIGRATE -> MigrateRequest.newBuilder();
      default -> modelRequest(method);
    };
  }

  /** An empty request of a method that is called on a model the connection already holds. */
  private static Message.Builder modelRequest(String method) {
    return switch (method) {
      case RPC_GET_SYMBOL -> GetSymbolRequest.newBuilder();
      case RPC_GET_ELEMENT_PROPERTIES -> GetElementPropertiesRequest.newBuilder();
      case RPC_INVOKE_ELEMENT_OPERATION -> InvokeElementOperationRequest.newBuilder();
      case RPC_GET_INSTANCE -> GetInstanceRequest.newBuilder();
      case RPC_INSTANCE_PATHS -> InstancePathsRequest.newBuilder();
      case RPC_GET_DIAGNOSTICS -> DiagnosticsRequest.newBuilder();
      case RPC_EVALUATE -> EvaluateRequest.newBuilder();
      case RPC_INSTANTIATE -> InstantiateRequest.newBuilder();
      case RPC_EXECUTE_ACTION -> ExecuteActionRequest.newBuilder();
      case RPC_EXECUTE_STATE -> ExecuteStateRequest.newBuilder();
      case RPC_VERIFY_CONSTRAINT -> VerifyConstraintRequest.newBuilder();
      case RPC_VERIFY_REQUIREMENT -> VerifyRequirementRequest.newBuilder();
      case RPC_VERIFY_SATISFACTION -> VerifySatisfactionRequest.newBuilder();
      case RPC_VALIDATE_INSTANCE -> ValidateInstanceRequest.newBuilder();
      case RPC_EVALUATE_CALC -> EvaluateCalcRequest.newBuilder();
      case RPC_RUN_ANALYSIS -> RunAnalysisRequest.newBuilder();
      case RPC_QUERY -> QueryRequest.newBuilder();
      case RPC_APPLY_EDITS -> ApplyEditsRequest.newBuilder();
      case RPC_RUN_SWEEP -> RunSweepRequest.newBuilder();
      case RPC_RUN_RUNS -> RunRunsRequest.newBuilder();
      case RPC_SELF_CHECK -> SelfCheckRequest.newBuilder();
      case RPC_RECORD_RUN -> RecordRunRequest.newBuilder();
      case RPC_RUN_DOCUMENT_QUERY -> RunDocumentQueryRequest.newBuilder();
      case RPC_RENDER_DOCUMENT -> RenderDocumentRequest.newBuilder();
      case RPC_RENDER_VIEW -> RenderViewRequest.newBuilder();
      case RPC_EXPORT_GRAPHS -> ExportGraphsRequest.newBuilder();
      case RPC_IMPORT_DATA -> ImportDataRequest.newBuilder();
      case RPC_IMPORT_DIAGRAM -> ImportDiagramRequest.newBuilder();
      case RPC_COMPARE_RESULTS -> CompareResultsRequest.newBuilder();
      case RPC_CHECK_BEHAVIOR -> CheckBehaviorRequest.newBuilder();
      default -> throw new IllegalArgumentException("no request type for " + method);
    };
  }

  /**
   * Whether the service declares an RPC at all, so a scenario naming one that does not exist is an
   * error in the suite rather than a skip.
   *
   * @param method the bare method name
   * @return whether {@code sysml.SysMLService} declares it
   */
  static boolean declared(String method) {
    return Sysml.getDescriptor().getServices().stream()
        .filter(service -> service.getFullName().equals("sysml.SysMLService"))
        .anyMatch(service -> service.findMethodByName(method) != null);
  }

  /**
   * Makes one call.
   *
   * @param method the bare method name
   * @param request the request the scenario named
   * @return what it answered
   */
  Answer call(String method, Message request) {
    if (!COVERED.contains(method)) {
      return new Answer.Unsupported("the public API does not cover " + method);
    }
    try {
      return new Answer.Answered(
          switch (method) {
            case RPC_GET_SERVER_INFO -> serverInfo();
            case RPC_LIST_ENGINES -> listEngines((ListEnginesRequest) request);
            case RPC_PARSE_FILE -> parse((ParseFileRequest) request);
            case RPC_PARSE_SOURCES -> parseSources((ParseSourcesRequest) request);
            case RPC_CONVERT -> convert((ConvertRequest) request);
            case RPC_MIGRATE -> migrate((MigrateRequest) request);
            default -> callModel(method, request);
          });
    } catch (Unsupported e) {
      return new Answer.Unsupported(e.getMessage());
    } catch (ServiceException e) {
      return new Answer.Refused(e.status().name(), e.serviceMessage());
    } catch (CapabilityException e) {
      // The client refuses a call whose behaviour the service does not advertise, since the
      // service would ignore the field rather than answer UNIMPLEMENTED.
      return new Answer.Refused("UNIMPLEMENTED", e.getMessage());
    }
  }

  /** Makes a call on a model the connection already holds. */
  private Message callModel(String method, Message request) {
    return switch (method) {
      case RPC_GET_SYMBOL -> symbol((GetSymbolRequest) request);
      case RPC_GET_ELEMENT_PROPERTIES -> elementProperties((GetElementPropertiesRequest) request);
      case RPC_INVOKE_ELEMENT_OPERATION -> invokeOperation((InvokeElementOperationRequest) request);
      case RPC_GET_INSTANCE -> getInstance((GetInstanceRequest) request);
      case RPC_INSTANCE_PATHS -> instancePaths((InstancePathsRequest) request);
      case RPC_GET_DIAGNOSTICS -> diagnostics((DiagnosticsRequest) request);
      case RPC_EVALUATE -> evaluate((EvaluateRequest) request);
      case RPC_INSTANTIATE -> instantiate((InstantiateRequest) request);
      case RPC_EXECUTE_ACTION -> executeAction((ExecuteActionRequest) request);
      case RPC_EXECUTE_STATE -> executeState((ExecuteStateRequest) request);
      case RPC_VERIFY_CONSTRAINT -> verifyConstraint((VerifyConstraintRequest) request);
      case RPC_VERIFY_REQUIREMENT -> verifyRequirement((VerifyRequirementRequest) request);
      case RPC_VERIFY_SATISFACTION ->
          verifySatisfaction((VerifySatisfactionRequest) request);
      case RPC_VALIDATE_INSTANCE -> validateInstance((ValidateInstanceRequest) request);
      case RPC_EVALUATE_CALC -> evaluateCalc((EvaluateCalcRequest) request);
      case RPC_RUN_ANALYSIS -> runAnalysis((RunAnalysisRequest) request);
      case RPC_QUERY -> query((QueryRequest) request);
      case RPC_APPLY_EDITS -> applyEdits((ApplyEditsRequest) request);
      case RPC_RUN_SWEEP -> runSweep((RunSweepRequest) request);
      case RPC_RUN_RUNS -> runRuns((RunRunsRequest) request);
      case RPC_SELF_CHECK -> selfCheck((SelfCheckRequest) request);
      case RPC_RECORD_RUN -> recordRun((RecordRunRequest) request);
      case RPC_RUN_DOCUMENT_QUERY ->
          runDocumentQuery((RunDocumentQueryRequest) request);
      case RPC_RENDER_DOCUMENT -> renderDocument((RenderDocumentRequest) request);
      case RPC_RENDER_VIEW -> renderView((RenderViewRequest) request);
      case RPC_EXPORT_GRAPHS -> exportGraphs((ExportGraphsRequest) request);
      case RPC_IMPORT_DATA -> importData((ImportDataRequest) request);
      case RPC_IMPORT_DIAGRAM -> importDiagram((ImportDiagramRequest) request);
      case RPC_COMPARE_RESULTS -> compareResults((CompareResultsRequest) request);
      case RPC_CHECK_BEHAVIOR -> checkBehavior((CheckBehaviorRequest) request);
      default -> throw new IllegalStateException(method);
    };
  }

  /** A call the public API has no way to make, thrown where the request is read. */
  private static final class Unsupported extends RuntimeException {
    private static final long serialVersionUID = 1L;

    Unsupported(String reason) {
      super(reason);
    }
  }

  private ServerInfoResponse serverInfo() {
    Capabilities capabilities = connection.capabilities();
    return ServerInfoResponse.newBuilder()
        .setVersion(capabilities.serviceVersion())
        .addAllCapabilities(new TreeSet<>(capabilities.names()))
        .build();
  }

  private ListEnginesResponse listEngines(ListEnginesRequest request) {
    return ListEnginesResponse.newBuilder()
        .addAllEngines(Rendering.engines(connection.listEngines(request.getProbe())))
        .build();
  }

  private ParseFileResponse parse(ParseFileRequest request) {
    ParseOptions options =
        new ParseOptions(Language.fromWireName(request.getLanguage()), request.getStrictConformance());
    Model model =
        switch (request.getSourceCase()) {
          case FILE_PATH -> connection.load(Path.of(request.getFilePath()), options);
          case CONTENT -> connection.parse(request.getContent(), options);
          case SOURCE_NOT_SET ->
              throw new Unsupported(
                  "the public API always names a source, so it cannot send a request naming none");
        };
    ParseFileResponse.Builder response =
        ParseFileResponse.newBuilder()
            .setModelHash(model.hash())
            .addAllDiagnostics(Rendering.diagnostics(model.parseDiagnostics()));
    model.root().ifPresent(root -> response.setRoot(Rendering.symbol(root)));
    return response.build();
  }

  private SymbolResponse symbol(GetSymbolRequest request) {
    Model model = connection.model(request.getModelHash());
    SymbolOptions options =
        SymbolOptions.defaults()
            .withLibraryMembers(request.getIncludeLibraryMembers())
            .byReportedId(!request.getResolveName())
            .lookup(Lookup.of(request.getLookup()))
            .withProperties(request.getPropertiesList())
            .withImplied(request.getIncludeImplied())
            .withAllSupertypes(request.getAllSupertypes())
            .asMemberOf(request.getMemberOf());
    try {
      Symbol symbol = model.symbol(request.getSymbolId(), options);
      SymbolResponse.Builder response =
          SymbolResponse.newBuilder().setSymbol(Rendering.symbol(symbol));
      for (ElementProperties.ExcludedDocument excluded : symbol.excludedDocuments()) {
        response.addExcludedDocuments(
            org.openmbee.opensysml.proto.ExcludedDocument.newBuilder()
                .setDocument(excluded.document())
                .setError(excluded.error()));
      }
      return response.build();
    } catch (ModelException e) {
      return SymbolResponse.newBuilder().setError(e.getMessage()).build();
    }
  }

  private GetElementPropertiesResponse elementProperties(GetElementPropertiesRequest request) {
    Model model = connection.model(request.getModelHash());
    try {
      Lookup lookup = Lookup.of(request.getLookup());
      String[] properties = request.getPropertiesList().toArray(String[]::new);
      ElementProperties read =
          request.getIncludeImplied()
              ? model.elementPropertiesWithImplied(lookup, request.getElementId(), properties)
              : model.elementProperties(lookup, request.getElementId(), properties);
      return Rendering.elementProperties(read);
    } catch (SymbolNotFoundException e) {
      // The service reports an unknown element in band; the client raises it, in its own words.
      return GetElementPropertiesResponse.newBuilder()
          .setError("element not found: " + e.name())
          .build();
    } catch (ModelException e) {
      return GetElementPropertiesResponse.newBuilder().setError(e.getMessage()).build();
    }
  }

  private InvokeElementOperationResponse invokeOperation(InvokeElementOperationRequest request) {
    Model model = connection.model(request.getModelHash());
    try {
      OperationResult.Argument[] arguments =
          request.getArgumentsList().stream()
              .map(Rendering::operationArgument)
              .toArray(OperationResult.Argument[]::new);
      return Rendering.operationResult(
          model.invokeOperation(
              Lookup.of(request.getLookup()),
              request.getElementId(),
              request.getOperation(),
              arguments));
    } catch (SymbolNotFoundException e) {
      // The service reports an unknown element in band; the client raises it, in its own words.
      return InvokeElementOperationResponse.newBuilder()
          .setError("element not found: " + e.name())
          .build();
    } catch (ModelException e) {
      return InvokeElementOperationResponse.newBuilder().setError(e.getMessage()).build();
    }
  }

  private InstancePathsResponse instancePaths(InstancePathsRequest request) {
    Model model = connection.model(request.getModelHash());
    DocumentObject object = request.getObject();
    try {
      InstancePaths paths =
          object.getPath().isEmpty()
              ? model.instancePaths(object.getInstanceId())
              : model.instancePaths(object.getPath());
      return Rendering.instancePaths(paths);
    } catch (ModelException e) {
      return InstancePathsResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private DiagnosticsResponse diagnostics(DiagnosticsRequest request) {
    Model model = connection.model(request.getModelHash());
    DiagnosticsOptions options =
        new DiagnosticsOptions(request.getDisableLintList(), request.getEnableLintList());
    try {
      return DiagnosticsResponse.newBuilder()
          .addAllDiagnostics(Rendering.diagnostics(model.diagnostics(options)))
          .build();
    } catch (ModelException e) {
      return DiagnosticsResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private EvaluateResponse evaluate(EvaluateRequest request) {
    Model model = unitSystem(connection.model(request.getModelHash()), request.getUnitSystem());
    boolean hasContext = !request.getContextSymbolId().isEmpty();
    boolean hasSubject = !request.getSubjectSymbolId().isEmpty();
    try {
      Value value;
      if (hasContext && hasSubject) {
        value =
            model.evalWithSubject(
                request.getExpression(), request.getContextSymbolId(), request.getSubjectSymbolId());
      } else if (hasSubject) {
        value = model.evalWithSubject(request.getExpression(), request.getSubjectSymbolId());
      } else if (hasContext) {
        value = model.evalInContext(request.getExpression(), request.getContextSymbolId());
      } else {
        value = model.eval(request.getExpression());
      }
      return EvaluateResponse.newBuilder().setResult(Rendering.value(value)).build();
    } catch (ModelException e) {
      return EvaluateResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private GetInstanceResponse getInstance(GetInstanceRequest request) {
    Model model = connection.model(request.getModelHash());
    DocumentObject object = request.getObject();
    try {
      Instantiation graph =
          object.getPath().isEmpty()
              ? model.getInstance(object.getInstanceId())
              : model.getInstance(object.getPath());
      return GetInstanceResponse.newBuilder()
          .setInstance(Rendering.instance(graph.root()))
          .addAllInstances(graph.reachable().stream().map(Rendering::instance).toList())
          .addAllDiagnostics(Rendering.diagnostics(graph.diagnostics()))
          .build();
    } catch (ModelException e) {
      return GetInstanceResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private InstantiateResponse instantiate(InstantiateRequest request) {
    Model model = connection.model(request.getModelHash());
    try {
      Instantiation instantiation = model.instantiate(request.getSymbolId());
      List<org.openmbee.opensysml.proto.Instance> reachable =
          instantiation.reachable().stream().map(Rendering::instance).toList();
      return InstantiateResponse.newBuilder()
          .setInstance(Rendering.instance(instantiation.root()))
          .addAllInstances(reachable)
          .addAllDiagnostics(Rendering.diagnostics(instantiation.diagnostics()))
          .build();
    } catch (ModelException e) {
      return InstantiateResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private ExecuteActionResponse executeAction(ExecuteActionRequest request) {
    Model model = unitSystem(connection.model(request.getModelHash()), request.getUnitSystem());
    ExecutionOptions options = execution(request);
    Map<String, Value> inputs = values(request.getInputsMap());
    try {
      if (options.explores()) {
        Exploration exploration = model.exploreAction(request.getActionSymbolId(), inputs, options);
        return ExecuteActionResponse.newBuilder()
            .addAllOutcomes(Rendering.outcomes(exploration))
            .setExploration(Rendering.exploration(exploration))
            .build();
      }
      ActionRun run = model.executeAction(request.getActionSymbolId(), inputs, options);
      ExecuteActionResponse.Builder response =
          ExecuteActionResponse.newBuilder()
              .putAllOutputs(Rendering.values(run.outputs()))
              .addAllDiagnostics(Rendering.diagnostics(run.diagnostics()))
              .putAllPerformerAttributes(Rendering.values(run.performer()));
      run.finalTime().ifPresent(response::setFinalTime);
      return response.build();
    } catch (ModelException e) {
      return ExecuteActionResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .setFinalTime(e.finalTime())
          .build();
    }
  }

  private ExecuteStateResponse executeState(ExecuteStateRequest request) {
    Model model = connection.model(request.getModelHash());
    ExecutionOptions options = execution(request);
    if (request.getTrace()) {
      options = options.withTrace();
    }
    try {
      if (options.explores()) {
        Exploration exploration =
            model.exploreState(
                request.getStateMachineSymbolId(), request.getEventsList(), options);
        return ExecuteStateResponse.newBuilder()
            .addAllOutcomes(Rendering.outcomes(exploration))
            .setExploration(Rendering.exploration(exploration))
            .build();
      }
      StateRun run =
          model.executeState(request.getStateMachineSymbolId(), request.getEventsList(), options);
      ExecuteStateResponse.Builder response =
          ExecuteStateResponse.newBuilder()
              .addAllStatesVisited(run.statesVisited())
              .putAllFinalContext(Rendering.values(run.finalContext()))
              .addAllDiagnostics(Rendering.diagnostics(run.diagnostics()));
      run.finalTime().ifPresent(response::setFinalTime);
      run.trace().stream()
          .map(event -> Protos.proto(event).getEvent())
          .forEach(response::addTrace);
      response.setTraceDropped(run.traceDropped());
      return response.build();
    } catch (ModelException e) {
      return ExecuteStateResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .addAllTrace(e.trace().stream().map(event -> Protos.proto(event).getEvent()).toList())
          .setTraceDropped(e.traceDropped())
          .setFinalTime(e.finalTime())
          .build();
    }
  }

  private VerifyConstraintResponse verifyConstraint(VerifyConstraintRequest request) {
    Model model = engine(connection.model(request.getModelHash()), request.getEngine());
    try {
      Verification verification =
          request.getSubjectSymbolId().isEmpty()
              ? model.verifyConstraint(
                  request.getSymbolId(), VerifyOptions.asking(request.getQuestion()))
              : model.verifyConstraint(
                  request.getSymbolId(),
                  request.getSubjectSymbolId(),
                  VerifyOptions.asking(request.getQuestion()));
      return VerifyConstraintResponse.newBuilder()
          .setVerdict(Rendering.verdict(verification.verdict()))
          .addAllInstances(Rendering.instances(verification.instances()))
          .addAllDiagnostics(Rendering.diagnostics(verification.diagnostics()))
          .build();
    } catch (ModelException e) {
      return VerifyConstraintResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private VerifyRequirementResponse verifyRequirement(VerifyRequirementRequest request) {
    Model model = engine(connection.model(request.getModelHash()), request.getEngine());
    try {
      Verification verification =
          request.getSubjectSymbolId().isEmpty()
              ? model.verifyRequirement(
                  request.getSymbolId(), VerifyOptions.asking(request.getQuestion()))
              : model.verifyRequirement(
                  request.getSymbolId(),
                  request.getSubjectSymbolId(),
                  VerifyOptions.asking(request.getQuestion()));
      return VerifyRequirementResponse.newBuilder()
          .setVerdict(Rendering.verdict(verification.verdict()))
          .addAllInstances(Rendering.instances(verification.instances()))
          .addAllDiagnostics(Rendering.diagnostics(verification.diagnostics()))
          .addAllVerificationVerdicts(
              Rendering.verificationVerdicts(verification.verifications()))
          .build();
    } catch (ModelException e) {
      return VerifyRequirementResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private VerifySatisfactionResponse verifySatisfaction(VerifySatisfactionRequest request) {
    Model model = engine(connection.model(request.getModelHash()), request.getEngine());
    try {
      Satisfaction satisfaction =
          request.getSymbolId().isEmpty()
              ? model.verifySatisfaction(VerifyOptions.asking(request.getQuestion()))
              : model.verifySatisfaction(
                  request.getSymbolId(), VerifyOptions.asking(request.getQuestion()));
      return VerifySatisfactionResponse.newBuilder()
          .addAllVerdicts(Rendering.verdicts(satisfaction.verdicts()))
          .addAllInstances(Rendering.instances(satisfaction.instances()))
          .addAllDiagnostics(Rendering.diagnostics(satisfaction.diagnostics()))
          .addAllVerificationVerdicts(
              Rendering.verificationVerdicts(satisfaction.verifications()))
          .build();
    } catch (ModelException e) {
      return VerifySatisfactionResponse.newBuilder()
          .setError(e.getMessage())
          .setFailureReason(Rendering.failureReason(e.failureReason()))
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private ValidateInstanceResponse validateInstance(ValidateInstanceRequest request) {
    Model model = engine(connection.model(request.getModelHash()), request.getEngine());
    try {
      Validation validation = model.validateInstance(request.getSymbolId());
      return ValidateInstanceResponse.newBuilder()
          .setSummary(Rendering.verdict(validation.summary()))
          .addAllVerdicts(Rendering.verdicts(validation.verdicts()))
          .addAllInstances(Rendering.instances(validation.instances()))
          .addAllDiagnostics(Rendering.diagnostics(validation.diagnostics()))
          .addAllVerificationVerdicts(Rendering.verificationVerdicts(validation.verifications()))
          .setBounded(validation.bounded())
          .build();
    } catch (ModelException e) {
      return ValidateInstanceResponse.newBuilder()
          .setError(e.getMessage())
          .setFailureReason(Rendering.failureReason(e.failureReason()))
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private EvaluateCalcResponse evaluateCalc(EvaluateCalcRequest request) {
    Model model =
        unitSystem(
            engine(connection.model(request.getModelHash()), request.getEngine()),
            request.getUnitSystem());
    try {
      Calculation calculation =
          model.evaluateCalc(request.getSymbolId(), values(request.getArgumentsList()));
      EvaluateCalcResponse.Builder response =
          EvaluateCalcResponse.newBuilder()
              .addAllOutputs(Rendering.outputs(calculation.outputs()))
              .addAllDiagnostics(Rendering.diagnostics(calculation.diagnostics()))
              .setEngine(calculation.standing().engine())
              .setStrength(calculation.standing().strength())
              .addAllBounds(Rendering.bounds(calculation.standing()));
      calculation.result().ifPresent(result -> response.setResult(Rendering.value(result)));
      return response.build();
    } catch (ModelException e) {
      return EvaluateCalcResponse.newBuilder()
          .setError(e.getMessage())
          .setFailureReason(Rendering.failureReason(e.failureReason()))
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private RunAnalysisResponse runAnalysis(RunAnalysisRequest request) {
    Model model =
        unitSystem(
            engine(connection.model(request.getModelHash()), request.getEngine()),
            request.getUnitSystem());
    AnalysisOptions options =
        AnalysisOptions.defaults()
            .withArguments(values(request.getArgumentsList()))
            .withNamedArguments(values(request.getNamedArgumentsMap()));
    if (!request.getSubjectSymbolId().isEmpty()) {
      options = options.withSubject(request.getSubjectSymbolId());
    }
    if (!request.getSchedule().isEmpty()) {
      options = options.withSchedule(request.getSchedule());
    }
    if (request.getToolDryRun()) {
      options = options.withToolDryRun();
    }
    try {
      if (options.explores()) {
        Exploration exploration = model.exploreAnalysis(request.getSymbolId(), options);
        return RunAnalysisResponse.newBuilder()
            .addAllOutcomes(Rendering.outcomes(exploration))
            .setExploration(Rendering.exploration(exploration))
            .build();
      }
      return analysis(model.runAnalysis(request.getSymbolId(), options)).build();
    } catch (AnalysisException e) {
      return e.partial()
          .map(Api::analysis)
          .orElseGet(
              () ->
                  RunAnalysisResponse.newBuilder()
                      .addAllDiagnostics(Rendering.diagnostics(e.diagnostics())))
          .setError(e.getMessage())
          .setFailureReason(Rendering.failureReason(e.failureReason()))
          .build();
    } catch (ModelException e) {
      return RunAnalysisResponse.newBuilder()
          .setError(e.getMessage())
          .setFailureReason(Rendering.failureReason(e.failureReason()))
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private static RunAnalysisResponse.Builder analysis(Analysis analysis) {
    RunAnalysisResponse.Builder response =
        RunAnalysisResponse.newBuilder()
            .addAllOutputs(Rendering.outputs(analysis.outputs()))
            .addAllVerdicts(Rendering.verdicts(analysis.verdicts()))
            .addAllInstances(Rendering.instances(analysis.instances()))
            .addAllDiagnostics(Rendering.diagnostics(analysis.diagnostics()))
            .addAllVerificationVerdicts(Rendering.verificationVerdicts(analysis.verifications()))
            .addAllEvaluations(Rendering.evaluations(analysis.evaluations()))
            .setEngine(analysis.standing().engine())
            .setStrength(analysis.standing().strength())
            .addAllBounds(Rendering.bounds(analysis.standing()));
    analysis.toolDryRun().map(Rendering::toolDryRun).ifPresent(response::setToolDryRun);
    return response;
  }

  private ParseSourcesResponse parseSources(ParseSourcesRequest request) {
    List<SourceDocument> documents =
        request.getDocumentsList().stream().map(Api::sourceDocument).toList();
    try {
      Model model =
          connection.parseSources(
              documents,
              new ParseOptions(Language.SYSML, request.getStrictConformance()));
      ParseSourcesResponse.Builder response =
          ParseSourcesResponse.newBuilder()
              .setModelHash(model.hash())
              .addAllDiagnostics(Rendering.diagnostics(model.parseDiagnostics()));
      model.roots().forEach(root -> response.addRoots(Rendering.symbol(root)));
      return response.build();
    } catch (ModelException e) {
      return ParseSourcesResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private static SourceDocument sourceDocument(
      org.openmbee.opensysml.proto.SourceDocument document) {
    SourceDocument read =
        switch (document.getSourceCase()) {
          case FILE_PATH -> SourceDocument.file(Path.of(document.getFilePath()));
          case CONTENT ->
              document.getName().isEmpty()
                  ? new SourceDocument(
                      Optional.empty(),
                      Optional.of(document.getContent()),
                      Optional.empty(),
                      Optional.empty())
                  : SourceDocument.inline(document.getName(), document.getContent());
          case SOURCE_NOT_SET ->
              throw new Unsupported(
                  "the public API always names a source, so it cannot send a document naming none");
        };
    return document.getLanguage().isEmpty()
        ? read
        : read.withLanguage(Language.fromWireName(document.getLanguage()));
  }

  private ConvertResponse convert(ConvertRequest request) {
    ConversionOptions options =
        ConversionOptions.defaults().withTolerateSyntaxErrors(request.getTolerateSyntaxErrors());
    if (!request.getFromFormat().isEmpty()) {
      options = options.withFromFormat(request.getFromFormat());
    }
    if (!request.getIdForm().isEmpty()) {
      options = options.withIdForm(request.getIdForm());
    }
    try {
      Conversion conversion =
          switch (request.getSourceCase()) {
            case FILE_PATH ->
                connection.convertFile(Path.of(request.getFilePath()), request.getToFormat(), options);
            case CONTENT ->
                connection.convert(request.getContent(), request.getToFormat(), options);
            case MODEL_HASH ->
                connection
                    .model(request.getModelHash())
                    .convert(request.getToFormat(), options);
            case SOURCE_NOT_SET ->
                throw new Unsupported(
                    "the public API always names a source, so it cannot send a request naming none");
          };
      return Rendering.conversion(conversion);
    } catch (ModelException e) {
      return ConvertResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private MigrateResponse migrate(MigrateRequest request) {
    MigrationOptions options =
        MigrationOptions.defaults()
            .withReport(request.getReport())
            .withResults(request.getResults())
            .withImageBaseUrl(request.getImageBaseUrl())
            .withStrict(request.getStrict())
            .withProjectId(request.getProjectId());
    if (!request.getFromFormat().isEmpty()) {
      options = options.withFromFormat(request.getFromFormat());
    }
    options =
        switch (request.getLayoutCase()) {
          case LAYOUT_PATH -> options.withLayoutFile(Path.of(request.getLayoutPath()));
          case LAYOUT_CONTENT -> options.withLayoutContent(request.getLayoutContent());
          case LAYOUT_NOT_SET -> options;
        };
    try {
      MigrationOptions chosen = options;
      Migration migration =
          switch (request.getSourceCase()) {
            case FILE_PATH ->
                connection.migrateFile(Path.of(request.getFilePath()), request.getToFormat(), chosen);
            case CONTENT ->
                connection.migrate(request.getContent().toByteArray(), request.getToFormat(), chosen);
            case SOURCE_NOT_SET ->
                throw new Unsupported(
                    "the public API always names a source, so it cannot send a request naming none");
          };
      return Rendering.migration(migration);
    } catch (ModelException e) {
      return MigrateResponse.newBuilder().setError(e.getMessage()).build();
    }
  }

  private ApplyEditsResponse applyEdits(ApplyEditsRequest request) {
    Model model = connection.model(request.getModelHash());
    List<Edit> edits = request.getOperationsList().stream().map(Api::edit).toList();
    EditOptions options =
        EditOptions.defaults().withAcceptDocuments(request.getAcceptDocuments());
    if (!request.getDocument().isEmpty()) {
      options = options.withDocument(request.getDocument());
    }
    try {
      EditResult result = model.applyEdits(edits, options);
      return ApplyEditsResponse.newBuilder()
          .setContent(result.content())
          .addAllApplied(Rendering.appliedEdits(result.applied()))
          .addAllDocuments(Rendering.editedDocuments(result.documents()))
          .addAllDiagnostics(Rendering.diagnostics(result.diagnostics()))
          .build();
    } catch (EditException e) {
      ApplyEditsResponse.Builder response =
          ApplyEditsResponse.newBuilder()
              .setError(e.getMessage())
              .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
              .addAllReferringElements(e.referringElements())
              .addAllReferrers(Rendering.referrers(e.referrers()));
      try {
        response.setFailure(org.openmbee.opensysml.proto.EditFailure.valueOf(e.failureName()));
      } catch (IllegalArgumentException unrecognized) {
        response.setFailureValue(
            Integer.parseInt(e.failureName().substring("EDIT_FAILURE_".length())));
      }
      return response.build();
    }
  }

  private static Edit edit(org.openmbee.opensysml.proto.EditOperation operation) {
    return switch (operation.getOperationCase()) {
      case SET_VALUE ->
          new Edit.SetValue(operation.getSetValue().getTarget(), operation.getSetValue().getValue());
      case RENAME ->
          new Edit.Rename(operation.getRename().getTarget(), operation.getRename().getNewName());
      case ADD_MEMBER -> addMember(operation.getAddMember());
      case ADD_DOCUMENTATION -> addDocumentation(operation.getAddDocumentation());
      case ADD_COMMENT -> addComment(operation.getAddComment());
      case ADD_NOTE -> new Edit.AddNote(operation.getAddNote().getTarget(), operation.getAddNote().getText());
      case ADD_CONNECTION -> addConnection(operation.getAddConnection());
      case ADD_SATISFY -> addSatisfy(operation.getAddSatisfy());
      case ADD_REQUIREMENT_CONSTRAINT -> addRequirementConstraint(operation.getAddRequirementConstraint());
      case ADD_TRANSITION -> addTransition(operation.getAddTransition());
      case ADD_VERIFY ->
          Edit.AddVerify.of(operation.getAddVerify().getOwner(), operation.getAddVerify().getRequirement());
      case ADD_METADATA -> addMetadata(operation.getAddMetadata());
      case ADD_METADATA_PREFIX ->
          Edit.addMetadataPrefix(
              operation.getAddMetadataPrefix().getTarget(),
              operation.getAddMetadataPrefix().getMetadataType());
      case ADD_SEQUENCE -> sequence(operation.getAddSequence());
      case ADD_IMPORT -> addImport(operation.getAddImport());
      case DELETE ->
          new Edit.Delete(operation.getDelete().getTarget(), operation.getDelete().getCascade());
      case MOVE ->
          new Edit.Move(operation.getMove().getTarget(), operation.getMove().getOwner());
      case OPERATION_NOT_SET ->
          throw new Unsupported("the public API cannot send an edit naming no operation");
    };
  }

  private static Edit addMember(org.openmbee.opensysml.proto.AddMemberEdit add) {
    Edit.AddMember member = Edit.AddMember.of(add.getOwner(), add.getKind(), add.getName());
    if (!add.getType().isEmpty()) {
      member = member.withType(add.getType());
    }
    if (!add.getMultiplicity().isEmpty()) {
      member = member.withMultiplicity(add.getMultiplicity());
    }
    if (!add.getValue().isEmpty()) {
      member = member.withValue(add.getValue());
    }
    if (add.getSpecializesCount() > 0) {
      member = member.withSpecializes(add.getSpecializesList());
    }
    if (add.getIsAbstract()) {
      member = member.withAbstract(true);
    }
    if (add.getRedefinesCount() > 0) {
      member = member.withRedefines(add.getRedefinesList());
    }
    if (add.getIsDefault()) {
      member = member.withDefault(true);
    }
    if (!add.getDirection().isEmpty()) {
      member = member.withDirection(add.getDirection());
    }
    if (add.getMetadataPrefixesCount() > 0) {
      member = member.withMetadataPrefixes(add.getMetadataPrefixesList());
    }
    if (!add.getBodyExpression().isEmpty()) {
      member = member.withBodyExpression(add.getBodyExpression());
    }
    if (!add.getDoc().isEmpty()) {
      member = member.withDoc(add.getDoc());
    }
    return member;
  }

  private static Edit addDocumentation(org.openmbee.opensysml.proto.AddDocumentationEdit add) {
    Edit.AddDocumentation documentation =
        Edit.AddDocumentation.of(add.getTarget(), add.getBody()).withReplace(add.getReplace());
    if (!add.getName().isEmpty()) {
      documentation = documentation.withName(add.getName());
    }
    if (!add.getLocale().isEmpty()) {
      documentation = documentation.withLocale(add.getLocale());
    }
    return documentation;
  }

  private static Edit addComment(org.openmbee.opensysml.proto.AddCommentEdit add) {
    Edit.AddComment comment =
        Edit.AddComment.of(add.getOwner(), add.getBody()).withAbout(add.getAboutList());
    if (!add.getName().isEmpty()) {
      comment = comment.withName(add.getName());
    }
    if (!add.getLocale().isEmpty()) {
      comment = comment.withLocale(add.getLocale());
    }
    return comment;
  }

  private static Edit addConnection(org.openmbee.opensysml.proto.AddConnectionEdit add) {
    Edit.AddConnection connection =
        Edit.AddConnection.of(add.getOwner(), add.getKind(), add.getFromEnd(), add.getToEnd());
    if (!add.getName().isEmpty()) {
      connection = connection.withName(add.getName());
    }
    if (!add.getType().isEmpty()) {
      connection = connection.withType(add.getType());
    }
    return connection;
  }

  private static Edit addSatisfy(org.openmbee.opensysml.proto.AddSatisfyEdit add) {
    Edit.AddSatisfy satisfy = Edit.AddSatisfy.of(add.getOwner(), add.getRequirement());
    if (!add.getSatisfyingFeature().isEmpty()) {
      satisfy = satisfy.withSatisfyingFeature(add.getSatisfyingFeature());
    }
    if (add.getIsAsserted()) {
      satisfy = satisfy.withAsserted(true);
    }
    if (add.getIsNegated()) {
      satisfy = satisfy.withNegated(true);
    }
    return satisfy;
  }

  private static Edit addRequirementConstraint(
      org.openmbee.opensysml.proto.AddRequirementConstraintEdit add) {
    Edit.AddRequirementConstraint constraint =
        Edit.AddRequirementConstraint.of(add.getOwner(), add.getKind(), add.getExpression());
    if (!add.getName().isEmpty()) {
      constraint = constraint.withName(add.getName());
    }
    return constraint;
  }

  private static Edit addTransition(org.openmbee.opensysml.proto.AddTransitionEdit add) {
    Edit.AddTransition transition =
        add.getInitial()
            ? Edit.AddTransition.entry(add.getOwner(), add.getTarget())
            : Edit.AddTransition.of(add.getOwner(), add.getSource(), add.getTarget());
    if (!add.getName().isEmpty()) {
      transition = transition.withName(add.getName());
    }
    if (!add.getTrigger().isEmpty()) {
      transition = transition.withTrigger(add.getTrigger());
    }
    if (!add.getGuard().isEmpty()) {
      transition = transition.withGuard(add.getGuard());
    }
    if (!add.getEffect().isEmpty()) {
      transition = transition.withEffect(add.getEffect());
    }
    return transition;
  }

  private static Edit addMetadata(org.openmbee.opensysml.proto.AddMetadataEdit add) {
    Edit.AddMetadata metadata = Edit.AddMetadata.of(add.getOwner(), add.getMetadataType());
    if (!add.getName().isEmpty()) {
      metadata = metadata.withName(add.getName());
    }
    if (add.getAboutCount() > 0) {
      metadata = metadata.withAbout(add.getAboutList());
    }
    if (add.getValuesCount() > 0) {
      metadata =
          metadata.withValues(
              add.getValuesList().stream()
                  .map(value -> new Edit.MetadataValue(value.getFeature(), value.getValue()))
                  .toList());
    }
    if (add.getShorthand()) {
      metadata = metadata.withShorthand(true);
    }
    return metadata;
  }

  private static Edit addImport(org.openmbee.opensysml.proto.AddImportEdit add) {
    Edit.AddImport in = Edit.AddImport.of(add.getOwner(), add.getTarget());
    if (!add.getVisibility().isEmpty()) {
      in = in.withVisibility(add.getVisibility());
    }
    if (add.getIsRecursive()) {
      in = in.withRecursive();
    }
    if (add.getIsImportAll()) {
      in = in.withAll();
    }
    if (!add.getFiltersList().isEmpty()) {
      in = in.withFilters(add.getFiltersList());
    }
    return in;
  }

  private static Edit.AddSequence sequence(org.openmbee.opensysml.proto.AddSequenceEdit add) {
    return new Edit.AddSequence(
        add.getOwner(),
        add.getKeyword(),
        optionalText(add.getRef()),
        optionalText(add.getMemberKind()),
        optionalText(add.getMemberName()),
        optionalText(add.getType()),
        optionalText(add.getAfter()),
        optionalText(add.getCondition()),
        optionalText(add.getValue()),
        optionalText(add.getTarget()),
        optionalText(add.getVia()),
        optionalText(add.getUntil()),
        add.getBodyList().stream().map(Api::sequence).toList(),
        add.getElseBodyList().stream().map(Api::sequence).toList(),
        optionalText(add.getMultiplicity()),
        optionalText(add.getParameter()));
  }

  private static Optional<String> optionalText(String value) {
    return value.isEmpty() ? Optional.empty() : Optional.of(value);
  }

  private RunSweepResponse runSweep(RunSweepRequest request) {
    Model model = engine(connection.model(request.getModelHash()), request.getEngine());
    SweepOptions options =
        SweepOptions.defaults()
            .withArguments(values(request.getArgumentsList()))
            .withNamedArguments(values(request.getNamedArgumentsMap()))
            .withSamples(request.getSamples())
            .withSeed(request.getSeed());
    if (!request.getSubjectSymbolId().isEmpty()) {
      options = options.withSubject(request.getSubjectSymbolId());
    }
    List<SweepRange> ranges = new ArrayList<>(request.getRangesCount());
    for (org.openmbee.opensysml.proto.SweepRange range : request.getRangesList()) {
      SweepRange read =
          SweepRange.of(
              range.getParameter(), value(range.getStart()), value(range.getEnd()));
      if (range.hasStep()) {
        read = read.withStep(value(range.getStep()));
      }
      ranges.add(read);
    }
    try {
      return Rendering.sweep(model.runSweep(request.getSymbolId(), ranges, options));
    } catch (ModelException e) {
      return RunSweepResponse.newBuilder()
          .setError(e.getMessage())
          .setFailureReason(Rendering.failureReason(e.failureReason()))
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private RunRunsResponse runRuns(RunRunsRequest request) {
    Model model = engine(connection.model(request.getModelHash()), request.getEngine());
    RunsOptions options =
        request.getAnalysisSymbolId().isEmpty()
            ? RunsOptions.action(request.getActionSymbolId(), request.getRuns())
            : RunsOptions.analysis(request.getAnalysisSymbolId(), request.getRuns());
    options =
        options
            .withClockStep(request.getClockStep())
            .withObserve(request.getObserveList().toArray(String[]::new))
            .withInputs(values(request.getInputsMap()))
            .withArguments(values(request.getArgumentsList()))
            .withNamedArguments(values(request.getNamedArgumentsMap()));
    if (request.hasSeed()) {
      options = options.withSeed(request.getSeed());
    }
    if (!request.getDraws().isEmpty()) {
      options = options.withDraws(request.getDraws());
    }
    if (!request.getPerformerSymbolId().isEmpty()) {
      options = options.withPerformer(request.getPerformerSymbolId());
    }
    if (!request.getSubjectSymbolId().isEmpty()) {
      options = options.withSubject(request.getSubjectSymbolId());
    }
    try {
      return Rendering.runs(model.runRuns(options));
    } catch (ModelException e) {
      return RunRunsResponse.newBuilder()
          .setError(e.getMessage())
          .setFailureReason(Rendering.failureReason(e.failureReason()))
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private SelfCheckResponse selfCheck(SelfCheckRequest request) {
    Model model = connection.model(request.getModelHash());
    try {
      return Rendering.selfCheck(model.selfCheck(request.getSelfCheckPackageList()));
    } catch (ModelException e) {
      return SelfCheckResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private RecordRunResponse recordRun(RecordRunRequest request) {
    Model model = engine(connection.model(request.getModelHash()), request.getEngine());
    RecordOptions options =
        RecordOptions.defaults()
            .withArguments(values(request.getArgumentsList()))
            .withNamedArguments(values(request.getNamedArgumentsMap()));
    if (!request.getSubjectSymbolId().isEmpty()) {
      options = options.withSubject(request.getSubjectSymbolId());
    }
    if (!request.getRecordInto().isEmpty()) {
      options = options.into(request.getRecordInto());
    }
    if (request.getRuns() > 0 && request.hasSeed()) {
      options = options.withRuns(request.getRuns(), request.getSeed());
    } else if (request.getRuns() > 0) {
      options =
          new RecordOptions(
              options.subject(),
              options.arguments(),
              options.namedArguments(),
              options.into(),
              options.ranges(),
              request.getRuns(),
              Optional.empty());
    }
    List<SweepRange> ranges = new ArrayList<>(request.getRangesCount());
    for (org.openmbee.opensysml.proto.SweepRange range : request.getRangesList()) {
      SweepRange read =
          SweepRange.of(
              range.getParameter(), value(range.getStart()), value(range.getEnd()));
      if (range.hasStep()) {
        read = read.withStep(value(range.getStep()));
      }
      ranges.add(read);
    }
    options = options.withRanges(ranges);
    try {
      Recording recording = model.recordRun(request.getAnalysisSymbolId(), options);
      RecordRunResponse.Builder response = Rendering.recording(recording);
      recording.run().ifPresent(run -> response.setRun(analysis(run)));
      return response.build();
    } catch (ModelException e) {
      return RecordRunResponse.newBuilder()
          .setError(e.getMessage())
          .setFailureReason(Rendering.failureReason(e.failureReason()))
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private RunDocumentQueryResponse runDocumentQuery(RunDocumentQueryRequest request) {
    Model model = connection.model(request.getModelHash());
    Map<String, List<DocumentValue>> bindings = new LinkedHashMap<>();
    for (org.openmbee.opensysml.proto.DocumentQueryBinding binding : request.getBindingsList()) {
      bindings.put(
          binding.getParameter(),
          binding.getValuesList().stream().map(Protos::documentValue).toList());
    }
    DocumentQueryResult result =
        request.getInlineQuery().isEmpty()
            ? model.runDocumentQuery(request.getQueryId(), bindings)
            : model.runInlineDocumentQuery(request.getInlineQuery(), bindings);
    return Rendering.documentQueryResult(result);
  }

  private RenderDocumentResponse renderDocument(RenderDocumentRequest request) {
    Model model = connection.model(request.getModelHash());
    RenderedDocument rendered =
        model.renderDocument(request.getDocumentId(), DocumentForm.fromWireName(request.getForm()));
    RenderDocumentResponse.Builder response = RenderDocumentResponse.newBuilder();
    if (rendered.form() == DocumentForm.ASCIIDOC) {
      response.setAsciidoc(rendered.content());
    } else if (rendered.form() == DocumentForm.HTML) {
      response.setHtml(rendered.content());
    } else {
      response.setMarkdown(rendered.content());
    }
    return response.build();
  }

  private RenderViewResponse renderView(RenderViewRequest request) {
    Model model = connection.model(request.getModelHash());
    RenderViewPorts ports =
        request.getPorts().equals("full") ? RenderViewPorts.FULL : RenderViewPorts.MINIMAL;
    RenderViewRoles roles =
        request.getRoles().equals("shared") ? RenderViewRoles.SHARED : RenderViewRoles.SEPARATE;
    RenderedView rendered =
        model.renderView(
            request.getView(),
            new RenderViewOptions(
                ports, request.getShowList(), request.getDepth(), request.getCompartments(),
                roles, request.getForm(), request.getPalette(), request.getStyle(),
                request.getLines(), request.getDirection(), request.getLink(), request.getUnplaced()));
    return Rendering.renderedView(rendered);
  }

  private CheckBehaviorResponse checkBehavior(CheckBehaviorRequest request) {
    Model model = connection.model(request.getModelHash());
    CheckOptions options =
        new CheckOptions(
            request.getCheckPropertyList(),
            request.getCheckDivergeList(),
            request.getCheckInputList(),
            request.getCheckAssumeList(),
            request.getCheckWitness(),
            request.getCheckDepth(),
            request.getCheckStates(),
            request.getCheckUnroll(),
            request.getCheckTimeout(),
            Optional.of(request.getEngine()).filter(e -> !e.isEmpty()),
            Optional.of(request.getPerformerSymbolId()).filter(p -> !p.isEmpty()));
    try {
      CheckResult result =
          request.getStateMachineSymbolId().isEmpty()
              ? model.checkAction(
                  request.getActionSymbolId(), values(request.getInputsMap()), options)
              : model.checkStateMachine(request.getStateMachineSymbolId(), options);
      return Rendering.checkResult(result);
    } catch (ModelException e) {
      return CheckBehaviorResponse.newBuilder()
          .setVerdict("undecided")
          .setError(e.getMessage())
          .build();
    }
  }

  private ExportGraphsResponse exportGraphs(ExportGraphsRequest request) {
    Model model = connection.model(request.getModelHash());
    Graphs graphs = model.exportGraphs(request.getSubject());
    return ExportGraphsResponse.newBuilder()
        .setContent(graphs.content())
        .setVersion(graphs.version())
        .setSubject(graphs.subject())
        .build();
  }

  private ImportDataResponse importData(ImportDataRequest request) {
    Model model = connection.model(request.getModelHash());
    List<DataImport> imports =
        request.getImportsList().stream()
            .map(
                dataImport ->
                    new DataImport(
                        dataImport.getName(),
                        dataImport.getContent(),
                        Optional.of(dataImport.getImportFormat())
                            .filter(Predicate.not(String::isEmpty)),
                        Optional.of(dataImport.getImportMap()).filter(Predicate.not(String::isEmpty))))
            .toList();
    try {
      return model
          .importData(imports, request.getImportDryRun(), request.getAcceptDocuments())
          .wire();
    } catch (ModelException e) {
      return ImportDataResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private ImportDiagramResponse importDiagram(ImportDiagramRequest request) {
    Model model = connection.model(request.getModelHash());
    DiagramImportOptions options =
        new DiagramImportOptions(
            Optional.of(request.getView()).filter(Predicate.not(String::isEmpty)),
            request.getInline(),
            request.getDryRun(),
            request.getAcceptDocuments(),
            request.getStructure());
    try {
      return model.importDiagram(request.getContent(), options).wire();
    } catch (ModelException e) {
      return ImportDiagramResponse.newBuilder()
          .setError(e.getMessage())
          .addAllDiagnostics(Rendering.diagnostics(e.diagnostics()))
          .build();
    }
  }

  private CompareResultsResponse compareResults(CompareResultsRequest request) {
    Model model = connection.model(request.getModelHash());
    List<CompareOptions.ObservablePair> observe =
        request.getObserveList().stream()
            .map(pair -> new CompareOptions.ObservablePair(pair.getStored(), pair.getFeature()))
            .toList();
    CompareOptions options =
        new CompareOptions(
            request.getActionsList(),
            request.getRuns(),
            request.hasSeed() ? OptionalLong.of(request.getSeed()) : OptionalLong.empty(),
            Optional.of(request.getDraws()).filter(Predicate.not(String::isEmpty)),
            request.hasClockStep()
                ? OptionalDouble.of(request.getClockStep())
                : OptionalDouble.empty(),
            observe,
            Optional.of(request.getEngine()).filter(Predicate.not(String::isEmpty)));
    return model.compareResults(request.getResults(), options).wire();
  }

  private QueryResponse query(QueryRequest request) {
    Model model = connection.model(request.getModelHash());
    if (request.hasQuery() && !request.getOslcQuery().isEmpty()) {
      throw new Unsupported("the public API sends a structured query or an OSLC one, not both");
    }
    List<QueryElement> elements =
        request.getOslcQuery().isEmpty()
            ? model.query(query(request.getQuery()))
            : model.queryOslc(request.getOslcQuery());
    return QueryResponse.newBuilder().addAllElements(Rendering.elements(elements)).build();
  }

  private static Query query(org.openmbee.opensysml.proto.Query query) {
    Query built =
        Query.all()
            .withScope(query.getScopeList())
            .withSelect(query.getSelectList())
            .orderBy(query.getOrderByList());
    return query.hasWhere() ? built.where(condition(query.getWhere())) : built;
  }

  private static Condition condition(Constraint constraint) {
    return switch (constraint.getConstraintCase()) {
      case PRIMITIVE -> {
        PrimitiveConstraint primitive = constraint.getPrimitive();
        Condition.Comparison comparison =
            switch (primitive.getOperator()) {
              case PRIMITIVE_OPERATOR_EQUAL ->
                  Condition.equalTo(primitive.getProperty(), primitive.getValueList());
              case PRIMITIVE_OPERATOR_GREATER ->
                  Condition.greater(primitive.getProperty(), soleValue(primitive));
              case PRIMITIVE_OPERATOR_LESS ->
                  Condition.less(primitive.getProperty(), soleValue(primitive));
              case PRIMITIVE_OPERATOR_GREATER_EQUAL ->
                  Condition.greaterOrEqual(primitive.getProperty(), soleValue(primitive));
              case PRIMITIVE_OPERATOR_LESS_EQUAL ->
                  Condition.lessOrEqual(primitive.getProperty(), soleValue(primitive));
              case PRIMITIVE_OPERATOR_IN ->
                  Condition.in(primitive.getProperty(), primitive.getValueList());
              case PRIMITIVE_OPERATOR_INSTANCE_OF ->
                  Condition.instanceOf(primitive.getValueList());
              case PRIMITIVE_OPERATOR_UNSPECIFIED, UNRECOGNIZED ->
                  throw new Unsupported(
                      "the public API cannot send a comparison with no operator");
            };
        yield primitive.getInverse() ? comparison.negated() : comparison;
      }
      case COMPOSITE -> {
        CompositeConstraint composite = constraint.getComposite();
        List<Condition> conditions = composite.getConstraintList().stream().map(Api::condition).toList();
        yield switch (composite.getOperator()) {
          case COMPOSITE_OPERATOR_AND -> Condition.all(conditions);
          case COMPOSITE_OPERATOR_OR -> Condition.any(conditions);
          case COMPOSITE_OPERATOR_UNSPECIFIED, UNRECOGNIZED ->
              throw new Unsupported("the public API cannot send a combination with no operator");
        };
      }
      case CONSTRAINT_NOT_SET ->
          throw new Unsupported("the public API cannot send an empty condition");
    };
  }

  private static String soleValue(PrimitiveConstraint primitive) {
    if (primitive.getValueCount() != 1) {
      throw new Unsupported("the public API compares an ordering against one value");
    }
    return primitive.getValue(0);
  }

  private static ExecutionOptions execution(ExecuteActionRequest request) {
    ExecutionOptions options = execution(request.getSchedule(), request.getPerformerSymbolId());
    if (request.hasAdvance()) {
      options = options.withAdvance(request.getAdvance());
    }
    if (request.hasSeed()) {
      options = options.withSeed(request.getSeed());
    }
    return runControls(options, request.getDraws(), request.getClockStep());
  }

  private static ExecutionOptions execution(ExecuteStateRequest request) {
    ExecutionOptions options = execution(request.getSchedule(), request.getPerformerSymbolId());
    if (request.hasAdvance()) {
      options = options.withAdvance(request.getAdvance());
    }
    if (request.hasSeed()) {
      options = options.withSeed(request.getSeed());
    }
    return runControls(options, request.getDraws(), request.getClockStep());
  }

  private static ExecutionOptions runControls(
      ExecutionOptions options, String draws, double clockStep) {
    if (!draws.isEmpty()) {
      options = options.withDraws(draws);
    }
    if (clockStep != 0) {
      options = options.withClockStep(clockStep);
    }
    return options;
  }

  private static ExecutionOptions execution(String schedule, String performer) {
    ExecutionOptions options = ExecutionOptions.defaults();
    if (!schedule.isEmpty()) {
      options = options.withSchedule(schedule);
    }
    if (!performer.isEmpty()) {
      options = options.withPerformer(performer);
    }
    return options;
  }

  private static Model engine(Model model, String engine) {
    return engine.isEmpty() ? model : model.withEngine(engine);
  }

  private static Model unitSystem(Model model, String unitSystem) {
    return unitSystem.isEmpty() ? model : model.withUnitSystem(unitSystem);
  }

  private static List<Value> values(List<org.openmbee.opensysml.proto.Value> values) {
    return values.stream().map(Api::value).toList();
  }

  private static Map<String, Value> values(Map<String, org.openmbee.opensysml.proto.Value> values) {
    Map<String, Value> read = new LinkedHashMap<>();
    values.forEach((name, value) -> read.put(name, value(value)));
    return read;
  }

  private static Value value(org.openmbee.opensysml.proto.Value value) {
    Optional<Value> read;
    try {
      read = Protos.value(value);
    } catch (TransportException malformed) {
      throw new Unsupported("the public API cannot send a value the client would refuse to read");
    }
    return read.orElseThrow(
        () -> new Unsupported("the public API cannot send a value of a kind it does not know"));
  }
}
