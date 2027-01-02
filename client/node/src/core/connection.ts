// A connection: one Connect client against one service, plus the handshake that
// tells the client what that service can do.

import {
  Code,
  ConnectError,
  createClient,
  type Client,
  type Transport,
} from "@connectrpc/connect";
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  CAPABILITY_APPLY_EDITS,
  CAPABILITY_BIG_INT_VALUES,
  CAPABILITY_RATIONAL_VALUES,
  CAPABILITY_CONVERT,
  CAPABILITY_CONVERT_CHECK_DIAGNOSTICS,
  CAPABILITY_CONVERT_COMPACT,
  CAPABILITY_CONVERT_INHERITED_MEMBERS,
  CAPABILITY_CONVERT_LIBRARY_STUBS,
  CAPABILITY_CONVERT_PROJECTION,
  CAPABILITY_DOCUMENT_QUERY,
  CAPABILITY_ENGINES,
  CAPABILITY_FEATURE_VALUES,
  CAPABILITY_INLINE_LANGUAGE,
  CAPABILITY_PARSE_GRAPH_FORMATS,
  CAPABILITY_MIGRATE,
  CAPABILITY_MIGRATE_PROJECT_ID,
  CAPABILITY_PARSE_SOURCES,
  CAPABILITY_PARSE_SOURCES_AFFECTED,
  CAPABILITY_PARSE_SOURCES_KEEP,
  CAPABILITY_PERFORMER,
  CAPABILITY_STATE_TRACE,
  CAPABILITY_ACTION_TRACE,
  CAPABILITY_QUERY,
  CAPABILITY_QUERY_RESULT_VIEW,
  CAPABILITY_ELEMENT_OPERATIONS,
  CAPABILITY_ELEMENT_PROPERTIES,
  CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
  CAPABILITY_UNIT_SYSTEM,
  CAPABILITY_USER_LIBRARY,
  CAPABILITY_SYMBOL_LOOKUP_KIND,
  CAPABILITY_INLINE_DOCUMENT_QUERY,
  CAPABILITY_QUERY_ORDER_BY,
  CAPABILITY_OSLC_QUERY,
  CAPABILITY_RENDER_DOCUMENT,
  CAPABILITY_RENDER_DOCUMENT_HTML,
  CAPABILITY_RENDER_DOCUMENT_ASCIIDOC,
  CAPABILITY_RENDER_VIEW,
  CAPABILITY_RENDER_VIEW_FORM,
  CAPABILITY_RENDER_VIEW_ROLES,
  CAPABILITY_CHECK,
  CAPABILITY_EXPORT_GRAPHS,
  CAPABILITY_IMPORT_DATA,
  CAPABILITY_IMPORT_DIAGRAM,
  CAPABILITY_IMPORT_DIAGRAM_STRUCTURE,
  CAPABILITY_COMPARE_RESULTS,
  CAPABILITY_INSTANCE_PATHS,
  CAPABILITY_SCHEDULE,
  CAPABILITY_SCHEDULE_EXPLORE,
  CAPABILITY_STRICT_CONFORMANCE,
  CAPABILITY_RUNS,
  CAPABILITY_SELF_CHECK,
  CAPABILITY_RECORD_RUN,
  CAPABILITY_VERIFICATION,
  CAPABILITY_VERIFICATION_QUESTIONS,
  CAPABILITY_VERIFICATION_ARGUMENTS,
  capabilityRefusal,
  mismatchReason,
  requireCapability,
  upgradeRemedy,
  ServerInfo,
} from "./capabilities.js";
import {
  ClosedConnectionError,
  ConversionError,
  EvaluationError,
  SymbolNotFoundError,
  ExecutionError,
  InvalidRequestError,
  OpenSysMLError,
  MigrationError,
  ParseError,
  StaleServiceError,
  UnsupportedValueError,
} from "./errors.js";
import {
  ApplyEditsRequestSchema,
  ExecuteActionRequestSchema,
  ExecuteStateRequestSchema,
  ConvertRequestSchema,
  ConvertProjectionSchema,
  ListEnginesRequestSchema,
  MigrateRequestSchema,
  ParseSourcesRequestSchema,
  QueryRequestSchema,
  GetElementPropertiesRequestSchema,
  InvokeElementOperationRequestSchema,
  InstancePathsRequestSchema,
  RenderDocumentRequestSchema,
  RenderViewRequestSchema,
  CheckBehaviorRequestSchema,
  ExportGraphsRequestSchema,
  ImportDataRequestSchema,
  ImportDiagramRequestSchema,
  CompareResultsRequestSchema,
  RunAnalysisRequestSchema,
  RunDocumentQueryRequestSchema,
  RunSweepRequestSchema,
  RunRunsRequestSchema,
  SelfCheckRequestSchema,
  RecordRunRequestSchema,
  SweepRangeSchema,
  ValidateInstanceRequestSchema,
  EvaluateCalcRequestSchema,
  VerifyConstraintRequestSchema,
  VerifyRequirementRequestSchema,
  VerifySatisfactionRequestSchema,
  FailureReason,
  StabilityStatus,
  SysMLService,
  type Diagnostic as PbDiagnostic,
  type EditOperation,
  type ExecuteActionResponse,
  type ExecuteStateResponse,
  type Instance as PbInstance,
  type Outcome as PbOutcome,
  type Query,
  type RunAnalysisResponse,
  type RenderViewResponse,
  type CheckBehaviorResponse,
  type ExportGraphsResponse,
  type Verdict as PbVerdict,
  type VerificationVerdict as PbVerificationVerdict,
  LookupKind,
} from "../generated/sysml_pb.js";
import { callRpc, fromHandshakeError, fromRpcError } from "./status.js";
import { requireString } from "./arguments.js";
import {
  decodeDiagnostic,
  Instance,
  Model,
  type ParseOptions,
  type ParseSourcesOptions,
} from "./model.js";
import type { ModelDiagnostic } from "./errors.js";
import { sourceDocuments, type Source } from "./sources.js";
import {
  Conversion,
  EXPERIMENTAL_NOTICE,
  isExperimental,
  isV1,
  MIGRATED_NOT_CONVERTED,
  Migration,
  MIGRATION_NOTICE,
  migrationReportOf,
  pathIsV1,
} from "./conversion.js";
import type { ConvertOptions, MigrateOptions } from "./conversion.js";
import { type ElementLookup, type ElementProperties, elementPropertiesOf } from "./element-properties.js";
import {
  type OperationArguments,
  type OperationResult,
  operationArgumentsOf,
  operationResultOf,
} from "./element-operations.js";
import { type InstancePaths, instancePathsOf } from "./instance-paths.js";
import {
  buildQuery,
  elementsOf,
  type QueryElement,
  type QueryAnswer,
  type QueryOptions,
  type QueryForm,
  type QueryPayload,
} from "./query.js";
import {
  bindingHoldsBigInt,
  bindingHoldsRational,
  bindingRationalsAsReals,
  buildBindings,
  documentEventOf,
  documentResult,
  DocumentEvent,
  type BindingValues,
  type DocumentQueryOptions,
  type DocumentQueryResult,
} from "./document.js";
import { renderedViewOf, type RenderedView, type RenderViewOptions } from "./render-view.js";
import { type CheckOptions, type CheckResult, checkResultOf } from "./check.js";
import { type Graphs, graphsOf } from "./graphs.js";
import {
  engineInfoOf,
  standingOf,
  ENGINE_AUTO,
  type EngineInfo,
} from "./engines.js";
import { coverageOf, Exploration, Outcome } from "./exploration.js";
import {
  analysisResultOf,
  decodeVerificationVerdict,
  raiseFailure,
  raiseWrongKind,
  sweepTableOf,
  runsResultOf,
  RunsResult,
  SelfCheckResult,
  Recording,
  validationOf,
  verdictOf,
  valuesMap,
  valueOrError,
  QUESTION_EVALUATE,
  CalcResult,
  type AnalysisResult,
  type SweepTable,
  type Validation,
  type Verdict,
  importResultOf,
  diagramImportResultOf,
  comparisonOf,
  type DiagramImportResult,
  type ImportResult,
  type Comparison,
} from "./verdict.js";
import { toValue, type SysMLValue, type ValueInput } from "./values.js";
import {
  editErrorOf,
  editResultOf,
  EditRequestBuilder,
  Editor,
  type EditOperationData,
  type EditResult,
} from "./edit.js";

/** Wire encoding of the request and response bodies. Protobuf is the default. */
export type Encoding = "protobuf" | "json";

/** Observability hook: called with every response the service returns. */
export type ResponseTap = (event: {
  method: string;
  response: unknown;
}) => void;

/** Options shared by every way of opening a connection. */
export interface TransportOptions {
  /** `host:port`, `http://host:port` or `https://host:port` of a running service. */
  address?: string;
  /** Body encoding. Protobuf by default; JSON costs ~6x the server CPU on large answers. */
  encoding?: Encoding;
  /** Deadline applied to every call this connection makes. */
  timeoutMs?: number;
  /** Extra headers sent with every call. */
  headers?: Record<string, string>;
  /** Bearer token every call carries, for a service that requires one. */
  token?: string;
  /** Called with each response, for logging, metrics or a conformance runner. */
  onResponse?: ResponseTap;
}

/**
 * What a connection talks to, and how it lets go. A private child releases its
 * reference on close; an external service is only disconnected from.
 */
export interface ConnectionBackend {
  /** Human-readable provenance, used to name the service in an error message. */
  readonly origin: string;
  /** Releases this connection's hold. Never stops a service the client did not start. */
  release(): Promise<void>;
  /** Reports a warning the runtime raises: Node emits it, the browser logs it. */
  warn?(message: string, type: string): void;
  /**
   * Makes a path the caller handed this client absolute, so that what a
   * `Migration` remembers as its source outlives a later change of working
   * directory. Absent where paths have no working directory, as in a browser.
   */
  resolvePath?(path: string): string;
}

/** A connection to a sysml-grpc service. Close it, or use `await using`. */
/** Argument bindings for a constraint's or requirement's `in` parameters. */
export interface VerifyArguments {
  /** Positional arguments, bound in declaration order. */
  arguments?: readonly ValueInput[];
  /** Arguments by parameter name. */
  namedArguments?: Readonly<Record<string, ValueInput>>;
}

export interface DiagnosticsOptions {
  disableLint?: readonly string[];
  enableLint?: readonly string[];
}

export interface UserLibraryDiagnosticsOptions extends DiagnosticsOptions {
  strictConformance?: boolean;
}

/** Options of verifyConstraint and verifyRequirement. */
export interface VerifyOptions extends VerifyArguments {
  subject?: string;
  engine?: string;
  question?: string;
}

export class Connection {
  /**
   * The generated Connect client. The ergonomic API covers what this version
   * supports; this is the escape hatch to the RPCs it does not.
   */
  readonly rpc: Client<typeof SysMLService>;
  readonly info: ServerInfo;
  readonly encoding: Encoding;

  private readonly backend: ConnectionBackend;
  private readonly timeoutMs: number | undefined;
  private readonly closing = new AbortController();
  private closed = false;

  private constructor(init: {
    rpc: Client<typeof SysMLService>;
    info: ServerInfo;
    encoding: Encoding;
    backend: ConnectionBackend;
    timeoutMs?: number | undefined;
  }) {
    this.rpc = init.rpc;
    this.info = init.info;
    this.encoding = init.encoding;
    this.backend = init.backend;
    this.timeoutMs = init.timeoutMs;
  }

  /**
   * Opens a connection over `transport` and performs the capability handshake.
   * A refused handshake — the service is not the release asked for, or lacks a
   * required capability — releases the backend and is never returned.
   */
  static async open(init: {
    transport: Transport;
    backend: ConnectionBackend;
    encoding: Encoding;
    timeoutMs?: number | undefined;
    /** Release tag the service must report. */
    requiredVersion?: string;
    /** Capabilities the service must report. */
    requiredCapabilities?: readonly string[];
    /** How a stale-service error addresses the service, and its remedy. */
    stale?: { address: string; remedy: string };
  }): Promise<Connection> {
    const rpc = createClient(SysMLService, init.transport);
    let info: ServerInfo;
    try {
      info = await handshake(rpc, init.backend.origin, init.timeoutMs);
      const reason = mismatchReason(info, {
        ...(init.requiredVersion === undefined
          ? {}
          : { version: init.requiredVersion }),
      });
      if (reason !== undefined) {
        throw new StaleServiceError(
          init.stale?.address ?? init.backend.origin,
          reason,
          init.stale?.remedy ??
            "pass a release the service can report, or none",
          { info },
        );
      }
      for (const capability of init.requiredCapabilities ?? []) {
        requireCapability(info, capability, upgradeRemedy(capability));
      }
    } catch (error) {
      // A refused connection is never returned, so nothing else can release
      // the hold the open took on the service.
      await init.backend.release();
      throw error;
    }
    return new Connection({
      rpc,
      info,
      encoding: init.encoding,
      backend: init.backend,
      ...(init.timeoutMs === undefined ? {} : { timeoutMs: init.timeoutMs }),
    });
  }

  /** Whether this connection has been closed. */
  get isClosed(): boolean {
    return this.closed;
  }

  /** Call options every request of this connection carries. */
  callOptions(): { timeoutMs?: number; signal: AbortSignal } {
    if (this.closed) {
      throw new ClosedConnectionError();
    }
    const signal = this.closing.signal;
    return this.timeoutMs === undefined ? { signal } : { timeoutMs: this.timeoutMs, signal };
  }

  /** Parses a file the service can read, and returns the model it loaded. */
  load(path: string, options: ParseOptions = {}): Promise<Model> {
    requireString("path", path);
    return Model.parse(this, { source: { case: "filePath", value: path } }, options);
  }

  /** Parses inline source text, and returns the model it loaded. */
  loads(source: string, options: ParseOptions = {}): Promise<Model> {
    return Model.parse(
      this,
      { source: { case: "content", value: source } },
      options,
    );
  }

  /**
   * Adopts a model the service already holds, by hash. Lets a hash pass between
   * processes, and answers NOT_FOUND once the service has evicted the model.
   */
  model(hash: string): Model {
    return Model.adopt(this, hash);
  }

  /**
   * Parses several documents together as one model, one root per document.
   * Given `baseModelHash`, the model's `affected` names the documents whose
   * results may differ from that model's.
   */
  async parseSources(documents: readonly Source[], options: ParseSourcesOptions = {}): Promise<Model> {
    const sources = sourceDocuments(documents);
    requireCapability(
      this.info,
      CAPABILITY_PARSE_SOURCES,
      upgradeRemedy(CAPABILITY_PARSE_SOURCES),
    );
    const capabilities = [CAPABILITY_PARSE_SOURCES];
    if (sources.some((source) => source.language !== undefined)) {
      requireCapability(
        this.info,
        CAPABILITY_INLINE_LANGUAGE,
        upgradeRemedy(CAPABILITY_INLINE_LANGUAGE),
      );
      capabilities.push(CAPABILITY_INLINE_LANGUAGE);
    }
    if (sources.some((source) => source.isGraph)) {
      requireCapability(
        this.info,
        CAPABILITY_PARSE_GRAPH_FORMATS,
        upgradeRemedy(CAPABILITY_PARSE_GRAPH_FORMATS),
      );
      capabilities.push(CAPABILITY_PARSE_GRAPH_FORMATS);
    }
    const { strictConformance } = options;
    if (strictConformance === true) {
      this.requireStrictConformance();
      capabilities.push(CAPABILITY_STRICT_CONFORMANCE);
    }
    const baseModelHash = options.baseModelHash ?? "";
    if (baseModelHash !== "") {
      requireString("baseModelHash", baseModelHash);
      requireCapability(
        this.info,
        CAPABILITY_PARSE_SOURCES_AFFECTED,
        upgradeRemedy(CAPABILITY_PARSE_SOURCES_AFFECTED),
      );
      capabilities.push(CAPABILITY_PARSE_SOURCES_AFFECTED);
    }
    const { keep } = options;
    if (keep !== undefined) {
      requireCapability(
        this.info,
        CAPABILITY_PARSE_SOURCES_KEEP,
        upgradeRemedy(CAPABILITY_PARSE_SOURCES_KEEP),
      );
      capabilities.push(CAPABILITY_PARSE_SOURCES_KEEP);
    }
    const response = await callRpc(
      this.rpc.parseSources(
        create(ParseSourcesRequestSchema, {
          documents: sources.map((source) => source.toPb()),
          strictConformance: strictConformance === true,
          baseModelHash,
          ...(keep !== undefined ? { keep } : {}),
        }),
        this.callOptions(),
      ),
      "file",
      capabilityRefusal(this.info, capabilities),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      throw new ParseError(response.error, diagnostics);
    }
    return Model.fromRoots(this, response.modelHash, response.roots, diagnostics, {
      affected: response.affected,
      documents: sources.map((source) => source.documentName),
    });
  }

  /**
   * Writes a model out in another of the formats OpenSysML writes. Exactly one
   * of `source.path`, `source.content` and `source.modelHash` names the source.
   */
  async convert(
    toFormat: string,
    source: { path: string } | { content: string } | { modelHash: string },
    options: ConvertOptions = {},
  ): Promise<Conversion> {
    const given = ["path", "content", "modelHash"].filter(
      (name) => (source as Record<string, unknown>)[name] !== undefined,
    );
    if (given.length !== 1) {
      throw new RangeError(
        "provide exactly one of path, content or modelHash; got " +
          (given.length > 0 ? given.join(", ") : "none"),
      );
    }
    const fromFormat = options.fromFormat ?? "";
    if (
      isV1(fromFormat) ||
      (fromFormat === "" && "path" in source && pathIsV1(source.path))
    ) {
      const name = "path" in source ? source.path : "the source";
      throw new InvalidRequestError(
        `${name} ${MIGRATED_NOT_CONVERTED}; call migrate() with the same source`,
        {
          code: "INVALID_ARGUMENT",
        },
      );
    }
    requireCapability(
      this.info,
      CAPABILITY_CONVERT,
      upgradeRemedy(CAPABILITY_CONVERT),
    );
    if (options.includeLibraryStubs) {
      requireCapability(this.info, CAPABILITY_CONVERT_LIBRARY_STUBS, upgradeRemedy(CAPABILITY_CONVERT_LIBRARY_STUBS));
    }
    if (options.inheritedMembers) {
      requireCapability(this.info, CAPABILITY_CONVERT_INHERITED_MEMBERS, upgradeRemedy(CAPABILITY_CONVERT_INHERITED_MEMBERS));
    }
    const keepDerived = [...(options.keepDerived ?? [])];
    if (options.compact || options.omitDerived || keepDerived.length > 0) {
      requireCapability(this.info, CAPABILITY_CONVERT_COMPACT, upgradeRemedy(CAPABILITY_CONVERT_COMPACT));
    }
    if (options.includeCheckDiagnostics) {
      requireCapability(
        this.info,
        CAPABILITY_CONVERT_CHECK_DIAGNOSTICS,
        upgradeRemedy(CAPABILITY_CONVERT_CHECK_DIAGNOSTICS),
      );
    }
    const projection = options.projection;
    if (
      projection &&
      ((projection.qualifiedNames?.length ?? 0) > 0 ||
        (projection.metaclasses?.length ?? 0) > 0 ||
        (projection.annotationTypes?.length ?? 0) > 0)
    ) {
      requireCapability(
        this.info,
        CAPABILITY_CONVERT_PROJECTION,
        upgradeRemedy(CAPABILITY_CONVERT_PROJECTION),
      );
    }
    const request = create(ConvertRequestSchema, {
      toFormat,
      fromFormat: options.fromFormat ?? "",
      tolerateSyntaxErrors: options.tolerateSyntaxErrors === true,
      idForm: options.idForm ?? "",
      includeLibraryStubs: options.includeLibraryStubs === true,
      inheritedMembers: options.inheritedMembers === true,
      compact: options.compact === true,
      omitDerived: options.omitDerived === true,
      keepDerived,
      includeCheckDiagnostics: options.includeCheckDiagnostics === true,
      projection: projection
        ? create(ConvertProjectionSchema, {
            qualifiedNames: [...(projection.qualifiedNames ?? [])],
            metaclasses: [...(projection.metaclasses ?? [])],
            annotationTypes: [...(projection.annotationTypes ?? [])],
          })
        : undefined,
    });
    if ("path" in source) {
      request.source = { case: "filePath", value: source.path };
    } else if ("content" in source) {
      request.source = { case: "content", value: source.content };
    } else {
      request.source = { case: "modelHash", value: source.modelHash };
    }
    const response = await callRpc(
      this.rpc.convert(request, this.callOptions()),
      "path" in source ? "file" : "model",
      capabilityRefusal(this.info, [CAPABILITY_CONVERT]),
    );
    // The service's stated status decides. A service too old to state one, or
    // stating one this client does not know, is judged from the mark and formats.
    const experimental =
      response.stability === StabilityStatus.STABLE
        ? false
        : response.stability === StabilityStatus.EXPERIMENTAL ||
          response.experimental ||
          isExperimental(response.fromFormat, response.toFormat);
    let notice = response.experimentalNotice;
    if (notice === "" && experimental) {
      notice = EXPERIMENTAL_NOTICE;
    }
    if (experimental) {
      // Warned before the error is raised: a refusal is the mapping's
      // experimental behavior, not a reason to say nothing about it.
      this.warn(notice, "ExperimentalFeatureWarning");
    }
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      throw new ConversionError(response.error, diagnostics);
    }
    return new Conversion({
      libraryReferences: response.libraryReferences,
      content: response.content,
      fromFormat: response.fromFormat,
      toFormat: response.toFormat,
      diagnostics,
      experimental,
      experimentalNotice: notice,
    });
  }

  /**
   * Migrates a SysML v1 model — a Cameo/MagicDraw `.mdzip`, a UML XMI `.xmi` or
   * an Eclipse UML2 `.uml` export — to one of the formats OpenSysML writes. A
   * migration is ledgered, not lossless: every v1 element lands in the
   * `Migration.report` as mapped, approximated, unmapped or skipped. Exactly one
   * of `source.path` and `source.content` names the source; inline content is
   * the file's bytes and needs `fromFormat` to say which form they are.
   */
  async migrate(
    toFormat: string,
    source: { path: string } | { content: Uint8Array },
    options: MigrateOptions = {},
  ): Promise<Migration> {
    const given = ["path", "content"].filter(
      (name) => (source as Record<string, unknown>)[name] !== undefined,
    );
    if (given.length !== 1) {
      throw new RangeError(
        "provide exactly one of path or content; got " +
          (given.length > 0 ? given.join(", ") : "none"),
      );
    }
    if (
      options.layoutPath !== undefined &&
      options.layoutContent !== undefined
    ) {
      throw new RangeError(
        "provide at most one of layoutPath and layoutContent",
      );
    }
    const fromFormat = options.fromFormat ?? "";
    if (fromFormat !== "" && !isV1(fromFormat)) {
      const name = "path" in source ? source.path : "the source";
      throw new InvalidRequestError(
        `${name} is ${fromFormat} input, which is converted, not migrated: only a SysML v1 model ` +
          "(xmi, uml or mdzip) is migrated; call convert() with the same source",
        { code: "INVALID_ARGUMENT" },
      );
    }
    requireCapability(
      this.info,
      CAPABILITY_MIGRATE,
      upgradeRemedy(CAPABILITY_MIGRATE),
    );
    const projectId = options.projectId ?? "";
    if (projectId !== "") {
      requireCapability(
        this.info,
        CAPABILITY_MIGRATE_PROJECT_ID,
        upgradeRemedy(CAPABILITY_MIGRATE_PROJECT_ID),
      );
    }
    // Remembered absolute before the call, against the working directory of
    // the moment the source was named rather than of the moment it answers.
    const sourcePath =
      "path" in source
        ? (this.backend.resolvePath?.(source.path) ?? source.path)
        : "";
    const request = create(MigrateRequestSchema, {
      toFormat,
      fromFormat,
      report: options.report === true,
      results: options.results === true,
      imageBaseUrl: options.imageBaseUrl ?? "",
      strict: options.strict === true,
      projectId,
    });
    if ("path" in source) {
      request.source = { case: "filePath", value: source.path };
    } else {
      request.source = { case: "content", value: source.content };
    }
    if (options.layoutPath !== undefined) {
      request.layout = { case: "layoutPath", value: options.layoutPath };
    } else if (options.layoutContent !== undefined) {
      request.layout = { case: "layoutContent", value: options.layoutContent };
    }
    const response = await callRpc(
      this.rpc.migrate(request, this.callOptions()),
      "path" in source ? "file" : "model",
      capabilityRefusal(this.info, [CAPABILITY_MIGRATE]),
    );
    // The service's stated status decides. A service too old to state one, or
    // stating one this client does not know, is read as experimental.
    const experimental = response.stability !== StabilityStatus.STABLE;
    const notice =
      response.experimentalNotice !== "" || !experimental
        ? response.experimentalNotice
        : MIGRATION_NOTICE;
    if (experimental) {
      // Warned before the error is raised: a refusal is the mapping's
      // experimental behavior, not a reason to say nothing about it.
      this.warn(notice, "ExperimentalFeatureWarning");
    }
    if (response.error !== "") {
      throw new MigrationError(response.error);
    }
    return new Migration({
      content: response.content,
      fromFormat: response.fromFormat,
      toFormat: response.toFormat,
      report: migrationReportOf(response.report),
      results: response.results,
      files: new Map(response.files.map((file) => [file.path, file.content])),
      sourcePath,
      experimental,
      experimentalNotice: notice,
    });
  }

  /** Runs a SysML v2 API & Services Query over a loaded model. */
  async query(modelHash: string, options: QueryOptions = {}): Promise<QueryElement[]> {
    return (await this.selectElements(modelHash, options, false)).elements;
  }

  /** Runs a query and requests its result as a SysML QueryResult view as well. */
  queryAsView(modelHash: string, options: QueryOptions = {}): Promise<QueryAnswer> {
    return this.selectElements(modelHash, options, true);
  }

  private async selectElements(
    modelHash: string,
    options: QueryOptions,
    asView: boolean,
  ): Promise<QueryAnswer> {
    const query = queryField(options);
    const needed = [CAPABILITY_QUERY];
    if (query.query === undefined) {
      needed.push(CAPABILITY_OSLC_QUERY);
    } else if (query.query.orderBy.length > 0) {
      needed.push(CAPABILITY_QUERY_ORDER_BY);
    }
    if (asView) {
      needed.push(CAPABILITY_QUERY_RESULT_VIEW);
    }
    for (const capability of needed) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
    const response = await callRpc(
      this.rpc.query(
        create(QueryRequestSchema, {
          modelHash,
          oslcQuery: options.oslc ?? "",
          asView,
          ...query,
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, needed),
    );
    return { elements: elementsOf(response), resultView: response.resultView };
  }

  /**
   * Reads the metamodel properties of one element by their specification names
   * (`inheritedFeature`, `connectorEnd`, ...), as the model's API element form
   * spells them; every property the element carries when none is named. The
   * element is `{ name }`, its qualified name, or `{ id }`, an element form id or
   * a symbol's id. One string is the legacy form: an element form id first, then
   * a qualified name, then the positional id of an unnamed member (`Owner::@2`).
   * `{ element }` is that legacy form beside `includeImplied`.
   * `includeImplied` needs `element_properties_implied`, and is refused without it.
   */
  async elementProperties(
    modelHash: string,
    element: string | ElementLookup,
    properties: readonly string[] = [],
  ): Promise<ElementProperties> {
    requireCapability(
      this.info,
      CAPABILITY_ELEMENT_PROPERTIES,
      upgradeRemedy(CAPABILITY_ELEMENT_PROPERTIES),
    );
    const needed = [CAPABILITY_ELEMENT_PROPERTIES];
    const includeImplied = typeof element !== "string" && element.includeImplied === true;
    if (includeImplied) {
      requireCapability(
        this.info,
        CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
        upgradeRemedy(CAPABILITY_ELEMENT_PROPERTIES_IMPLIED),
      );
      needed.push(CAPABILITY_ELEMENT_PROPERTIES_IMPLIED);
    }
    const response = await callRpc(
      this.rpc.getElementProperties(
        create(GetElementPropertiesRequestSchema, {
          modelHash,
          properties: [...properties],
          ...elementLookup(this.info, element),
          includeImplied: includeImplied,
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, needed),
    );
    if (response.error !== "") {
      if (response.error.startsWith("element not found")) {
        throw new SymbolNotFoundError(askedElement(element));
      }
      throw new ConversionError(response.error);
    }
    return elementPropertiesOf(response);
  }

  /**
   * Evaluates one operation the KerML or SysML metamodel declares on an element, by its
   * specification name (`specializes`, `inheritedMemberships`, ...), over the model with its
   * implied relationships included. The element is named as `elementProperties` names one;
   * its `includeImplied` has no meaning here. Arguments are given by parameter name. An
   * operation that cannot be answered says why in `OperationResult.unsupported`.
   */
  async invokeOperation(
    modelHash: string,
    element: string | ElementLookup,
    operation: string,
    operationArguments: OperationArguments = {},
  ): Promise<OperationResult> {
    requireCapability(
      this.info,
      CAPABILITY_ELEMENT_OPERATIONS,
      upgradeRemedy(CAPABILITY_ELEMENT_OPERATIONS),
    );
    const response = await callRpc(
      this.rpc.invokeElementOperation(
        create(InvokeElementOperationRequestSchema, {
          modelHash,
          operation,
          arguments: operationArgumentsOf(operationArguments),
          ...elementLookup(this.info, element),
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, [CAPABILITY_ELEMENT_OPERATIONS]),
    );
    if (response.error !== "") {
      if (response.error.startsWith("element not found")) {
        throw new SymbolNotFoundError(askedElement(element));
      }
      throw new ConversionError(response.error);
    }
    return operationResultOf(response);
  }

  /**
   * Lists every root-relative path that reaches one object the service holds
   * for the model, named by the id `Instantiate` answered or by path (the
   * qualified name it was instantiated as, its id `#2`, or a path through
   * feature values from either, `Garage::car.wheels[2]`).
   */
  async instancePaths(
    modelHash: string,
    object: { instanceId: bigint; generation?: bigint } | { path: string },
  ): Promise<InstancePaths> {
    requireCapability(this.info, CAPABILITY_INSTANCE_PATHS, upgradeRemedy(CAPABILITY_INSTANCE_PATHS));
    const response = await callRpc(
      this.rpc.instancePaths(
        create(InstancePathsRequestSchema, {
          modelHash,
          object: "instanceId" in object ? { instanceId: object.instanceId, generation: object.generation ?? 0n } : { path: object.path },
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, [CAPABILITY_INSTANCE_PATHS]),
    );
    if (response.error !== "") {
      throw new EvaluationError(response.error, "unspecified", response.diagnostics.map(decodeDiagnostic));
    }
    return instancePathsOf(response);
  }

  /** Reads diagnostics for a loaded model. */
  diagnostics(modelHash: string, options: DiagnosticsOptions = {}): Promise<ModelDiagnostic[]> {
    return this.readDiagnostics({ modelHash }, options);
  }

  /** Reads diagnostics for the service's configured user library. */
  async userLibraryDiagnostics(options: UserLibraryDiagnosticsOptions = {}): Promise<ModelDiagnostic[]> {
    requireCapability(this.info, CAPABILITY_USER_LIBRARY, upgradeRemedy(CAPABILITY_USER_LIBRARY));
    if (!this.info.userLibraryConfigured) {
      throw new InvalidRequestError("the connected service has no configured user library");
    }
    return this.readDiagnostics({ userLibrary: true }, options, options.strictConformance ?? false);
  }

  private async readDiagnostics(
    target: { modelHash: string } | { userLibrary: true },
    options: DiagnosticsOptions,
    strictConformance = false,
  ): Promise<ModelDiagnostic[]> {
    const needed = "userLibrary" in target ? [CAPABILITY_USER_LIBRARY] : [];
    if (strictConformance) {
      requireCapability(this.info, CAPABILITY_STRICT_CONFORMANCE, upgradeRemedy(CAPABILITY_STRICT_CONFORMANCE));
      needed.push(CAPABILITY_STRICT_CONFORMANCE);
    }
    const response = await callRpc(
      this.rpc.getDiagnostics({
        ...target,
        strictConformance,
        disableLint: [...(options.disableLint ?? [])],
        enableLint: [...(options.enableLint ?? [])],
      }, this.callOptions()),
      "model",
      needed.length === 0 ? undefined : capabilityRefusal(this.info, needed),
    );
    if (response.error) {
      throw new OpenSysMLError(response.error);
    }
    return response.diagnostics.map(decodeDiagnostic);
  }

  /** Runs a named document query and answers its typed rows. */
  runDocumentQuery(
    modelHash: string,
    queryId: string,
    bindings?: Readonly<Record<string, BindingValues>>,
    options: DocumentQueryOptions = {},
  ): Promise<DocumentQueryResult> {
    return this.documentQuery(modelHash, { queryId }, bindings, options);
  }

  /** Runs a query expression written in place of a named query — the result
   * expression of a `calc def` specializing `DocumentQueries::Query` — as
   * {@link runDocumentQuery} runs a named one; needs `inline_document_query`. */
  async runInlineDocumentQuery(
    modelHash: string,
    expression: string,
    bindings?: Readonly<Record<string, BindingValues>>,
    options: DocumentQueryOptions = {},
  ): Promise<DocumentQueryResult> {
    requireCapability(
      this.info,
      CAPABILITY_INLINE_DOCUMENT_QUERY,
      upgradeRemedy(CAPABILITY_INLINE_DOCUMENT_QUERY),
    );
    return this.documentQuery(modelHash, { inlineQuery: expression }, bindings, options);
  }

  private async documentQuery(
    modelHash: string,
    query: { queryId?: string; inlineQuery?: string },
    bindings?: Readonly<Record<string, BindingValues>>,
    options: DocumentQueryOptions = {},
  ): Promise<DocumentQueryResult> {
    requireCapability(
      this.info,
      CAPABILITY_DOCUMENT_QUERY,
      upgradeRemedy(CAPABILITY_DOCUMENT_QUERY),
    );
    const needed = [CAPABILITY_DOCUMENT_QUERY];
    if (query.inlineQuery !== undefined) {
      needed.push(CAPABILITY_INLINE_DOCUMENT_QUERY);
    }
    if (options.asView === true) {
      requireCapability(this.info, CAPABILITY_QUERY_RESULT_VIEW, upgradeRemedy(CAPABILITY_QUERY_RESULT_VIEW));
      needed.push(CAPABILITY_QUERY_RESULT_VIEW);
    }
    const wire = buildBindings(bindings);
    if (wire.some(bindingHoldsBigInt)) {
      requireCapability(this.info, CAPABILITY_BIG_INT_VALUES, upgradeRemedy(CAPABILITY_BIG_INT_VALUES));
    }
    if (!this.info.has(CAPABILITY_RATIONAL_VALUES)) {
      wire.forEach(bindingRationalsAsReals);
    }
    if (wire.some(bindingHoldsRational)) {
      requireCapability(this.info, CAPABILITY_RATIONAL_VALUES, upgradeRemedy(CAPABILITY_RATIONAL_VALUES));
    }
    const response = await callRpc(
      this.rpc.runDocumentQuery(
        create(RunDocumentQueryRequestSchema, {
          modelHash,
          ...query,
          asView: options.asView ?? false,
          bindings: wire,
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, needed),
    );
    return documentResult(response);
  }

  /** Applies source-preserving edits to a loaded model. Operations are the
   * tuple form the {@link Editor} builds, or wire `EditOperation` messages,
   * which pass through as written. */
  async applyEdits(
    modelHash: string,
    operations: readonly (EditOperationData | EditOperation)[],
    options: { acceptDocuments?: boolean; document?: string } = {},
  ): Promise<EditResult> {
    requireCapability(
      this.info,
      CAPABILITY_APPLY_EDITS,
      upgradeRemedy(CAPABILITY_APPLY_EDITS),
    );
    const { operations: built, capabilities } = new EditRequestBuilder(
      this.info,
    ).build(operations);
    const response = await callRpc(
      this.rpc.applyEdits(
        create(ApplyEditsRequestSchema, {
          modelHash,
          operations: built,
          acceptDocuments: options.acceptDocuments ?? true,
          document: options.document ?? "",
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, capabilities),
    );
    const refusal = editErrorOf(response);
    if (refusal !== undefined) {
      throw refusal;
    }
    return editResultOf(response);
  }

  /** Starts an edit of a loaded model, applied with {@link Editor.apply}. */
  edit(modelHash: string): Editor {
    return new Editor(modelHash, (hash, operations) =>
      this.applyEdits(hash, operations),
    );
  }

  /** Renders a named document to Markdown or HTML. */
  async renderDocument(
    modelHash: string,
    documentId: string,
    options: { form?: string } = {},
  ): Promise<string> {
    const form = options.form ?? "markdown";
    if (form !== "markdown" && form !== "html" && form !== "asciidoc") {
      throw new RangeError("form must be 'markdown', 'html' or 'asciidoc'");
    }
    const capabilities = [CAPABILITY_RENDER_DOCUMENT];
    if (form === "html") {
      capabilities.push(CAPABILITY_RENDER_DOCUMENT_HTML);
    } else if (form === "asciidoc") {
      capabilities.push(CAPABILITY_RENDER_DOCUMENT_ASCIIDOC);
    }
    for (const capability of capabilities) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
    const response = await callRpc(
      this.rpc.renderDocument(
        create(RenderDocumentRequestSchema, {
          modelHash,
          documentId,
          form: form === "markdown" ? "" : form,
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, capabilities),
    );
    if (form === "html") {
      return response.html;
    }
    return form === "asciidoc" ? response.asciidoc : response.markdown;
  }

  /**
   * Renders a named view or targeted pseudo-view as diagram data. `show` names
   * the optional notation elements to draw besides those the view's rendering
   * shows (`"edge-labels"`, `"all"`, ...); the service refuses a name it does
   * not know. `depth`, above 0, bounds how many levels of nested elements are
   * drawn below each exposed element, overriding the view's own depth.
   * `roles` says how the actors and subjects of cases are drawn: `"separate"`
   * (the default) each role of each case a node of its own, `"shared"` those
   * with the same name and type in several cases one node.
   */
  async renderView(
    modelHash: string,
    viewName: string,
    options: RenderViewOptions = {},
  ): Promise<RenderedView> {
    const compartments: string = options.compartments ?? "positioned";
    if (compartments !== "positioned" && compartments !== "most" && compartments !== "ports") {
      throw new RangeError("compartments must be 'positioned', 'most' or 'ports'");
    }
    const roles: string = options.roles ?? "separate";
    if (roles !== "separate" && roles !== "shared") {
      throw new RangeError("roles must be 'separate' or 'shared'");
    }
    const ports: string = options.ports ?? "minimal";
    if (ports !== "minimal" && ports !== "full") {
      throw new RangeError("ports must be 'minimal' or 'full'");
    }
    const depth = options.depth ?? 0;
    if (!Number.isInteger(depth) || depth < 0 || depth > 0x7fffffff) {
      throw new RangeError("depth must be a non-negative 32-bit integer");
    }
    const show = [...(options.show ?? [])];
    const capabilities = [CAPABILITY_RENDER_VIEW];
    if ([options.form, options.palette, options.style, options.lines, options.direction, options.link, options.unplaced].some(Boolean)) {
      capabilities.push(CAPABILITY_RENDER_VIEW_FORM);
    }
    if (options.form === "html" || options.form === "asciidoc") {
      capabilities.push(CAPABILITY_QUERY_RESULT_VIEW);
    }
    if (roles !== "separate") {
      capabilities.push(CAPABILITY_RENDER_VIEW_ROLES);
    }
    for (const capability of capabilities) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
    const response: RenderViewResponse = await callRpc(
      this.rpc.renderView(
        create(RenderViewRequestSchema, {
          modelHash,
          view: viewName,
          ports: ports === "minimal" ? "" : ports,
          show,
          depth,
          compartments: compartments === "positioned" ? "" : compartments,
          roles: roles === "separate" ? "" : roles,
          form: options.form ?? "",
          palette: options.palette ?? "",
          style: options.style ?? "",
          lines: options.lines ?? "",
          direction: options.direction ?? "",
          link: options.link ?? "",
          unplaced: options.unplaced ?? "",
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, capabilities),
    );
    return renderedViewOf(response);
  }

  /** Searches every schedule of an action for a violated property, a deadlock, a failure or a divergent value. */
  async checkAction(
    modelHash: string,
    actionSymbolId: string,
    options: CheckOptions & { inputs?: Readonly<Record<string, ValueInput>> } = {},
  ): Promise<CheckResult> {
    return this.checkBehavior(modelHash, actionSymbolId, "", options);
  }

  /** Searches every schedule of a state machine; see {@link checkAction}. */
  async checkStateMachine(
    modelHash: string,
    stateMachineSymbolId: string,
    options: CheckOptions = {},
  ): Promise<CheckResult> {
    return this.checkBehavior(modelHash, "", stateMachineSymbolId, options);
  }

  private async checkBehavior(
    modelHash: string,
    actionSymbolId: string,
    stateMachineSymbolId: string,
    options: CheckOptions & { inputs?: Readonly<Record<string, ValueInput>> },
  ): Promise<CheckResult> {
    const capabilities = [CAPABILITY_CHECK];
    if (options.performer !== undefined && options.performer !== "") {
      capabilities.push(CAPABILITY_PERFORMER);
    }
    for (const capability of capabilities) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
    const inputs: Record<string, ReturnType<typeof toValue>> = {};
    for (const [name, value] of Object.entries(options.inputs ?? {})) {
      inputs[name] = toValue(value, this.info);
    }
    const response: CheckBehaviorResponse = await callRpc(
      this.rpc.checkBehavior(
        create(CheckBehaviorRequestSchema, {
          modelHash,
          actionSymbolId,
          stateMachineSymbolId,
          inputs,
          performerSymbolId: options.performer ?? "",
          checkProperty: [...(options.properties ?? [])],
          checkDiverge: [...(options.diverge ?? [])],
          checkInput: [...(options.freeInputs ?? [])],
          checkAssume: [...(options.assume ?? [])],
          checkWitness: options.witness ?? false,
          checkDepth: options.depth ?? 0,
          checkStates: options.states ?? 0,
          checkUnroll: options.unroll ?? 0,
          checkTimeout: options.timeout ?? 0,
          engine: options.engine ?? "",
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, capabilities),
    );
    if (response.error !== "") {
      throw new ExecutionError(response.error, "unspecified", []);
    }
    return checkResultOf(response);
  }

  /**
   * Exports the lowered graph of an action or state machine, and of every
   * behavior it performs, as the canonical `graphs:1` JSON an external
   * analysis engine is sent.
   */
  async exportGraphs(modelHash: string, subject: string): Promise<Graphs> {
    const capabilities = [CAPABILITY_EXPORT_GRAPHS];
    for (const capability of capabilities) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
    const response: ExportGraphsResponse = await callRpc(
      this.rpc.exportGraphs(
        create(ExportGraphsRequestSchema, { modelHash, subject }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, capabilities),
    );
    return graphsOf(response);
  }

  /** Executes an action definition. */
  async executeAction(
    modelHash: string,
    actionSymbolId: string,
    options: {
      inputs?: Readonly<Record<string, ValueInput>>;
      schedule?: string;
      performer?: string;
      /** Simulated seconds to run for (`sysml -advance`); unset runs to completion. */
      advance?: number;
      /** Seed of the model's own draws (`sysml -seed`). */
      seed?: bigint;
      /** How RandomFunctions draws resolve (`sysml -draws`): random, min, max or average. */
      draws?: string;
      /** Seconds the run's clock ticks by (`sysml -clock-step`); 0 is continuous. */
      clockStep?: number;
      /** Return the run's typed trace (token steps, waits, accepts, decisions, assignments, completion); needs `action_trace`. */
      trace?: boolean;
      /** Signals to post to the performer in order, each once every token of the run waits, as the REPL's `%send` does; needs `performer`. */
      events?: readonly string[];
      /** The unit system computed quantities are reported in (`sysml -unit-system`): si or us-customary. */
      unitSystem?: string;
    } = {},
  ): Promise<{
    outputs: ReadonlyMap<string, SysMLValue | UnsupportedValueError>;
    performer: ReadonlyMap<string, SysMLValue | UnsupportedValueError>;
    finalTime: number;
    /** The run's records when `trace` was asked for, in order. */
    trace: DocumentEvent[];
    traceDropped: number;
    /** Output name → how many of the run's unresolved choice points touch it; the
     * value then stands only up to the order the run took, and `exploreAction`
     * shows the set. Absent for an output nothing order-dependent wrote. */
    orderDependent: ReadonlyMap<string, number>;
  }> {
    refuseExploring(options.schedule, "exploreAction");
    if ((options.events?.length ?? 0) > 0 && !options.performer) {
      throw new InvalidRequestError(
        "events are posted to the object performing the action: name one with performer",
      );
    }
    const response = await this.sendExecuteAction(
      modelHash,
      actionSymbolId,
      options,
    );
    if (response.error !== "") {
      throw new ExecutionError(
        response.error,
        "unspecified",
        response.diagnostics.map(decodeDiagnostic),
        response.trace.map(documentEventOf),
        response.traceDropped,
      );
    }
    return {
      outputs: valuesMap(Object.entries(response.outputs)),
      performer: valuesMap(Object.entries(response.performerAttributes)),
      finalTime: response.finalTime,
      trace: response.trace.map(documentEventOf),
      traceDropped: response.traceDropped,
      orderDependent: new Map(Object.entries(response.orderDependent)),
    };
  }

  /** Runs an action once per valid order of its choice points, within a budget. */
  async exploreAction(
    modelHash: string,
    actionSymbolId: string,
    options: {
      inputs?: Readonly<Record<string, ValueInput>>;
      schedule?: string;
      performer?: string;
      /** The unit system computed quantities are reported in (`sysml -unit-system`): si or us-customary. */
      unitSystem?: string;
    } = {},
  ): Promise<Exploration> {
    requireExploring(options.schedule ?? "explore");
    const response = await this.sendExecuteAction(modelHash, actionSymbolId, {
      ...options,
      schedule: options.schedule ?? "explore",
    });
    return this.explorationOf(response);
  }

  private async sendExecuteAction(
    modelHash: string,
    actionSymbolId: string,
    options: {
      inputs?: Readonly<Record<string, ValueInput>>;
      schedule?: string;
      performer?: string;
      advance?: number;
      seed?: bigint;
      draws?: string;
      clockStep?: number;
      trace?: boolean;
      events?: readonly string[];
      unitSystem?: string;
    },
  ): Promise<ExecuteActionResponse> {
    const inputs: Record<string, ReturnType<typeof toValue>> = {};
    for (const [name, value] of Object.entries(options.inputs ?? {})) {
      inputs[name] = toValue(value, this.info);
    }
    const capabilities = this.runCapabilities(
      options.schedule,
      options.performer,
      options.trace,
      CAPABILITY_ACTION_TRACE,
    );
    capabilities.push(...this.unitSystemCapabilities(options.unitSystem));
    const response = await callRpc(
      this.rpc.executeAction(
        create(ExecuteActionRequestSchema, {
          modelHash,
          actionSymbolId,
          inputs,
          schedule: options.schedule ?? "",
          performerSymbolId: options.performer ?? "",
          advance: options.advance,
          seed: options.seed,
          draws: options.draws ?? "",
          clockStep: options.clockStep ?? 0,
          trace: options.trace ?? false,
          events: [...(options.events ?? [])],
          unitSystem: options.unitSystem ?? "",
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, capabilities),
    );
    return response;
  }

  /** Executes a state machine; a failed traced run carries its partial trace on ExecutionError. */
  async executeState(
    modelHash: string,
    stateMachineSymbolId: string,
    options: {
      events?: readonly string[];
      schedule?: string;
      performer?: string;
      trace?: boolean;
      /** Simulated seconds to run for (`sysml -advance`); unset runs to completion. */
      advance?: number;
      /** Seed of the model's own draws (`sysml -seed`). */
      seed?: bigint;
      /** How RandomFunctions draws resolve (`sysml -draws`): random, min, max or average. */
      draws?: string;
      /** Seconds the run's clock ticks by (`sysml -clock-step`); 0 is continuous. */
      clockStep?: number;
    } = {},
  ): Promise<{
    statesVisited: string[];
    finalContext: ReadonlyMap<string, SysMLValue | UnsupportedValueError>;
    finalTime: number;
    trace: DocumentEvent[];
    traceDropped: number;
    /** Final-context key → how many of the run's unresolved choice points touch it. */
    orderDependent: ReadonlyMap<string, number>;
  }> {
    refuseExploring(options.schedule, "exploreState");
    const response = await this.sendExecuteState(
      modelHash,
      stateMachineSymbolId,
      options,
    );
    if (response.error !== "") {
      throw new ExecutionError(
        response.error,
        "unspecified",
        response.diagnostics.map(decodeDiagnostic),
        response.trace.map(documentEventOf),
        response.traceDropped,
      );
    }
    return {
      statesVisited: [...response.statesVisited],
      finalContext: valuesMap(Object.entries(response.finalContext)),
      finalTime: response.finalTime,
      trace: response.trace.map(documentEventOf),
      traceDropped: response.traceDropped,
      orderDependent: new Map(Object.entries(response.orderDependent)),
    };
  }

  /** Runs a state machine over the events once per valid order of its choice points. */
  async exploreState(
    modelHash: string,
    stateMachineSymbolId: string,
    options: {
      events?: readonly string[];
      schedule?: string;
      performer?: string;
    } = {},
  ): Promise<Exploration> {
    requireExploring(options.schedule ?? "explore");
    const response = await this.sendExecuteState(
      modelHash,
      stateMachineSymbolId,
      {
        ...options,
        schedule: options.schedule ?? "explore",
      },
    );
    return this.explorationOf(response);
  }

  private async sendExecuteState(
    modelHash: string,
    stateMachineSymbolId: string,
    options: {
      events?: readonly string[];
      schedule?: string;
      performer?: string;
      trace?: boolean;
      advance?: number;
      seed?: bigint;
      draws?: string;
      clockStep?: number;
    },
  ): Promise<ExecuteStateResponse> {
    const capabilities = this.runCapabilities(
      options.schedule,
      options.performer,
      options.trace,
    );
    const response = await callRpc(
      this.rpc.executeState(
        create(ExecuteStateRequestSchema, {
          modelHash,
          stateMachineSymbolId,
          events: [...(options.events ?? [])],
          schedule: options.schedule ?? "",
          performerSymbolId: options.performer ?? "",
          trace: options.trace ?? false,
          advance: options.advance,
          seed: options.seed,
          draws: options.draws ?? "",
          clockStep: options.clockStep ?? 0,
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, capabilities),
    );
    return response;
  }

  private explorationOf(
    response:
      ExecuteActionResponse | ExecuteStateResponse | RunAnalysisResponse,
  ): Exploration {
    if (response.error !== "") {
      const reason =
        "failureReason" in response
          ? response.failureReason
          : FailureReason.UNSPECIFIED;
      raiseFailure(
        response.error,
        reason,
        response.diagnostics.map(decodeDiagnostic),
      );
    }
    const status = response.exploration;
    return new Exploration({
      outcomes: response.outcomes.map((pb) => outcomeOf(pb)),
      complete: status?.complete ?? false,
      runs: status?.runs ?? 0,
      budgetsHit: status?.budgetsHit ?? [],
      runsBudget: status?.runsBudget ?? 0,
      depthBudget: status?.depthBudget ?? 0,
      probabilitiesLowerBound: status?.probabilitiesLowerBound ?? false,
      unenumerated: status?.unenumerated ?? [],
      coverage: coverageOf(status?.coverage),
    });
  }

  /** Lists the analysis engines the service answers with, as `sysml -engines` does. */
  async listEngines(options: { probe?: boolean } = {}): Promise<EngineInfo[]> {
    this.requireEngines();
    const response = await callRpc(
      this.rpc.listEngines(
        create(ListEnginesRequestSchema, { probe: options.probe ?? false }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, [CAPABILITY_ENGINES]),
    );
    return response.engines.map(engineInfoOf);
  }

  /** Asks whether a constraint holds. */
  async verifyConstraint(
    modelHash: string,
    symbolId: string,
    options: VerifyOptions = {},
  ): Promise<Verdict> {
    this.requireVerification();
    this.requireEngine(options.engine);
    this.requireQuestion(options.question);
    this.requireArguments(options);
    const namedArguments: Record<string, ReturnType<typeof toValue>> = {};
    for (const [name, arg] of Object.entries(options.namedArguments ?? {})) {
      namedArguments[name] = toValue(arg, this.info);
    }
    const response = await callRpc(
      this.rpc.verifyConstraint(
        create(VerifyConstraintRequestSchema, {
          modelHash,
          symbolId,
          subjectSymbolId: options.subject ?? "",
          engine: engineField(options.engine),
          question: questionField(options.question),
          arguments: (options.arguments ?? []).map((arg) =>
            toValue(arg, this.info),
          ),
          namedArguments,
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, [
        CAPABILITY_VERIFICATION,
        ...engineCapabilities(options.engine),
        ...questionCapabilities(options.question),
        ...argumentCapabilities(options),
      ]),
    );
    return this.verdictOf(response);
  }

  /** Asks whether a requirement is satisfied. */
  async verifyRequirement(
    modelHash: string,
    symbolId: string,
    options: VerifyOptions = {},
  ): Promise<Verdict> {
    this.requireVerification();
    this.requireEngine(options.engine);
    this.requireQuestion(options.question);
    this.requireArguments(options);
    const namedArguments: Record<string, ReturnType<typeof toValue>> = {};
    for (const [name, arg] of Object.entries(options.namedArguments ?? {})) {
      namedArguments[name] = toValue(arg, this.info);
    }
    const response = await callRpc(
      this.rpc.verifyRequirement(
        create(VerifyRequirementRequestSchema, {
          modelHash,
          symbolId,
          subjectSymbolId: options.subject ?? "",
          engine: engineField(options.engine),
          question: questionField(options.question),
          arguments: (options.arguments ?? []).map((arg) =>
            toValue(arg, this.info),
          ),
          namedArguments,
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, [
        CAPABILITY_VERIFICATION,
        ...engineCapabilities(options.engine),
        ...questionCapabilities(options.question),
        ...argumentCapabilities(options),
      ]),
    );
    return this.verdictOf(response);
  }

  /** Asks whether the model's satisfaction assertions hold. */
  async verifySatisfaction(
    modelHash: string,
    options: { symbolId?: string; engine?: string; question?: string } = {},
  ): Promise<Verdict[]> {
    this.requireVerification();
    this.requireEngine(options.engine);
    this.requireQuestion(options.question);
    const response = await callRpc(
      this.rpc.verifySatisfaction(
        create(VerifySatisfactionRequestSchema, {
          modelHash,
          symbolId: options.symbolId ?? "",
          engine: engineField(options.engine),
          question: questionField(options.question),
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, [
        CAPABILITY_VERIFICATION,
        ...engineCapabilities(options.engine),
        ...questionCapabilities(options.question),
      ]),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      raiseFailure(response.error, response.failureReason, diagnostics);
    }
    for (const pbVerdict of response.verdicts) {
      raiseWrongKind(pbVerdict, diagnostics);
    }
    const instances = this.instancesOf(response.instances);
    const verifications = response.verificationVerdicts.map(
      decodeVerificationVerdict,
    );
    return response.verdicts.map((pbVerdict) =>
      verdictOf(pbVerdict, instances, diagnostics, verifications),
    );
  }

  /** Checks every assertion about an object of one of this model's parts. */
  async validateInstance(
    modelHash: string,
    symbolId: string,
    options: { engine?: string } = {},
  ): Promise<Validation> {
    this.requireVerification();
    this.requireEngine(options.engine);
    const response = await callRpc(
      this.rpc.validateInstance(
        create(ValidateInstanceRequestSchema, {
          modelHash,
          symbolId,
          engine: engineField(options.engine),
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, [
        CAPABILITY_VERIFICATION,
        ...engineCapabilities(options.engine),
      ]),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      raiseFailure(response.error, response.failureReason, diagnostics);
    }
    return validationOf(
      response,
      this.instancesOf(response.instances),
      diagnostics,
    );
  }

  /** Invokes a calculation. */
  async calc(
    modelHash: string,
    symbolId: string,
    options: {
      arguments?: readonly ValueInput[];
      engine?: string;
      /** The unit system computed quantities are reported in (`sysml -unit-system`): si or us-customary. */
      unitSystem?: string;
    } = {},
  ): Promise<CalcResult> {
    this.requireVerification();
    this.requireEngine(options.engine);
    const unitSystem = this.unitSystemCapabilities(options.unitSystem);
    const response = await callRpc(
      this.rpc.evaluateCalc(
        create(EvaluateCalcRequestSchema, {
          modelHash,
          symbolId,
          arguments: (options.arguments ?? []).map((arg) =>
            toValue(arg, this.info),
          ),
          engine: engineField(options.engine),
          unitSystem: options.unitSystem ?? "",
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, [
        CAPABILITY_VERIFICATION,
        ...engineCapabilities(options.engine),
        ...unitSystem,
      ]),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      raiseFailure(response.error, response.failureReason, diagnostics);
    }
    const outputs = new Map<string, SysMLValue | UnsupportedValueError>();
    for (const output of response.outputs) {
      outputs.set(output.name, valueOrError(output.value));
    }
    const result =
      outputs.size === 0 && response.result !== undefined
        ? valueOrError(response.result)
        : undefined;
    return new CalcResult({
      ...(result === undefined ? {} : { value: result }),
      outputs,
      diagnostics,
      standing: standingOf(response),
    });
  }

  /** Runs an analysis case. */
  async runAnalysis(
    modelHash: string,
    symbolId: string,
    options: {
      subject?: string;
      arguments?: readonly ValueInput[];
      namedArguments?: Readonly<Record<string, ValueInput>>;
      schedule?: string;
      engine?: string;
      /** Preview the first external tool call instead of making it (`sysml -tool-dry-run`). */
      toolDryRun?: boolean;
      /** The unit system computed quantities are reported in (`sysml -unit-system`): si or us-customary. */
      unitSystem?: string;
    } = {},
  ): Promise<AnalysisResult> {
    refuseExploring(options.schedule, "exploreAnalysis");
    if (options.engine === "explore") {
      throw new RangeError(
        "engine 'explore' answers with every outcome, not one run's result: use exploreAnalysis",
      );
    }
    const response = await this.sendRunAnalysis(modelHash, symbolId, options);
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    // A request refused before the run, or a failure leaving nothing to
    // report, has no partial result.
    if (
      response.error !== "" &&
      response.outputs.length === 0 &&
      response.verdicts.length === 0 &&
      response.evaluations.length === 0 &&
      response.instances.length === 0
    ) {
      raiseFailure(response.error, response.failureReason, diagnostics);
    }
    return analysisResultOf(
      response,
      this.instancesOf(response.instances),
      diagnostics,
    );
  }

  /** Runs an analysis case once per valid order of its choice points. */
  async exploreAnalysis(
    modelHash: string,
    symbolId: string,
    options: {
      subject?: string;
      arguments?: readonly ValueInput[];
      namedArguments?: Readonly<Record<string, ValueInput>>;
      schedule?: string;
      /** The unit system computed quantities are reported in (`sysml -unit-system`): si or us-customary. */
      unitSystem?: string;
    } = {},
  ): Promise<Exploration> {
    requireExploring(options.schedule ?? "explore");
    const response = await this.sendRunAnalysis(modelHash, symbolId, {
      ...options,
      schedule: options.schedule ?? "explore",
    });
    return this.explorationOf(response);
  }

  private async sendRunAnalysis(
    modelHash: string,
    symbolId: string,
    options: {
      subject?: string;
      arguments?: readonly ValueInput[];
      namedArguments?: Readonly<Record<string, ValueInput>>;
      schedule?: string;
      engine?: string;
      toolDryRun?: boolean;
      unitSystem?: string;
    },
  ): Promise<RunAnalysisResponse> {
    this.requireVerification();
    this.requireSchedule(options.schedule);
    this.requireEngine(options.engine);
    const unitSystem = this.unitSystemCapabilities(options.unitSystem);
    const namedArguments: Record<string, ReturnType<typeof toValue>> = {};
    for (const [name, arg] of Object.entries(options.namedArguments ?? {})) {
      namedArguments[name] = toValue(arg, this.info);
    }
    const response = await callRpc(
      this.rpc.runAnalysis(
        create(RunAnalysisRequestSchema, {
          modelHash,
          symbolId,
          subjectSymbolId: options.subject ?? "",
          arguments: (options.arguments ?? []).map((arg) =>
            toValue(arg, this.info),
          ),
          namedArguments,
          schedule: options.schedule ?? "",
          engine: engineField(options.engine),
          toolDryRun: options.toolDryRun ?? false,
          unitSystem: options.unitSystem ?? "",
        }),
        this.callOptions(),
      ),
      "model",
      capabilityRefusal(this.info, [
        CAPABILITY_VERIFICATION,
        ...scheduleCapabilities(options.schedule),
        ...engineCapabilities(options.engine),
        ...unitSystem,
      ]),
    );
    return response;
  }

  /** Runs an action, or a Simulation::MonteCarlo case, `runs` times, each in
   * a context of its own, and tables what the runs observed. */
  async runRuns(
    modelHash: string,
    options: {
      action?: string;
      analysis?: string;
      runs: bigint | number;
      seed?: bigint | number;
      draws?: string;
      clockStep?: number;
      observe?: readonly string[];
      inputs?: Readonly<Record<string, ValueInput>>;
      performer?: string;
      subject?: string;
      arguments?: readonly ValueInput[];
      namedArguments?: Readonly<Record<string, ValueInput>>;
      engine?: string;
    },
  ): Promise<RunsResult> {
    const capabilities = [CAPABILITY_RUNS];
    if (options.performer !== undefined && options.performer !== "") {
      capabilities.push(CAPABILITY_PERFORMER);
    }
    for (const capability of capabilities) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
    this.requireEngine(options.engine);
    const inputs: Record<string, ReturnType<typeof toValue>> = {};
    for (const [name, arg] of Object.entries(options.inputs ?? {})) {
      inputs[name] = toValue(arg, this.info);
    }
    const namedArguments: Record<string, ReturnType<typeof toValue>> = {};
    for (const [name, arg] of Object.entries(options.namedArguments ?? {})) {
      namedArguments[name] = toValue(arg, this.info);
    }
    const request = create(RunRunsRequestSchema, {
      modelHash,
      actionSymbolId: options.action ?? "",
      analysisSymbolId: options.analysis ?? "",
      inputs,
      performerSymbolId: options.performer ?? "",
      subjectSymbolId: options.subject ?? "",
      arguments: (options.arguments ?? []).map((arg) => toValue(arg, this.info)),
      namedArguments,
      runs: BigInt(options.runs),
      seed: options.seed === undefined ? undefined : BigInt(options.seed),
      draws: options.draws ?? "",
      clockStep: options.clockStep ?? 0,
      observe: [...(options.observe ?? [])],
      engine: engineField(options.engine),
    });
    const response = await callRpc(
      this.rpc.runRuns(request, this.callOptions()),
      "model",
      capabilityRefusal(this.info, [...capabilities, ...engineCapabilities(options.engine)]),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      raiseFailure(response.error, response.failureReason, diagnostics);
    }
    return runsResultOf(response, this.instancesOf(response.instances), diagnostics);
  }

  /** Applies the SysMLValidation constraints, and those of the rule packages
   * named, reflectively to every element of the model. */
  async selfCheck(modelHash: string, packages: readonly string[] = []): Promise<SelfCheckResult> {
    requireCapability(this.info, CAPABILITY_SELF_CHECK, upgradeRemedy(CAPABILITY_SELF_CHECK));
    const request = create(SelfCheckRequestSchema, { modelHash, selfCheckPackage: [...packages] });
    const response = await callRpc(
      this.rpc.selfCheck(request, this.callOptions()),
      "model",
      capabilityRefusal(this.info, [CAPABILITY_SELF_CHECK]),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      raiseFailure(response.error, FailureReason.UNSPECIFIED, diagnostics);
    }
    return new SelfCheckResult(response, diagnostics);
  }

  /** Runs an analysis case once, over the rows of `ranges` or as a Monte
   * Carlo sample of `runs`, and records the runs into the model. */
  async recordRun(
    modelHash: string,
    symbolId: string,
    options: {
      subject?: string;
      arguments?: readonly ValueInput[];
      namedArguments?: Readonly<Record<string, ValueInput>>;
      into?: string;
      ranges?: Readonly<
        Record<string, readonly [ValueInput, ValueInput] | readonly [ValueInput, ValueInput, ValueInput]>
      >;
      runs?: bigint | number;
      seed?: bigint | number;
      engine?: string;
    } = {},
  ): Promise<Recording> {
    requireCapability(this.info, CAPABILITY_RECORD_RUN, upgradeRemedy(CAPABILITY_RECORD_RUN));
    this.requireEngine(options.engine);
    const namedArguments: Record<string, ReturnType<typeof toValue>> = {};
    for (const [name, arg] of Object.entries(options.namedArguments ?? {})) {
      namedArguments[name] = toValue(arg, this.info);
    }
    const request = create(RecordRunRequestSchema, {
      modelHash,
      analysisSymbolId: symbolId,
      subjectSymbolId: options.subject ?? "",
      arguments: (options.arguments ?? []).map((arg) => toValue(arg, this.info)),
      namedArguments,
      engine: engineField(options.engine),
      recordInto: options.into ?? "",
      runs: BigInt(options.runs ?? 0),
      seed: options.seed === undefined ? undefined : BigInt(options.seed),
      acceptDocuments: true,
    });
    for (const [name, bounds] of Object.entries(options.ranges ?? {})) {
      request.ranges.push(this.sweepRange(name, bounds));
    }
    const response = await callRpc(
      this.rpc.recordRun(request, this.callOptions()),
      "model",
      capabilityRefusal(this.info, [CAPABILITY_RECORD_RUN, ...engineCapabilities(options.engine)]),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      raiseFailure(response.error, response.failureReason, diagnostics);
    }
    const run = response.run;
    const sweep = response.sweep;
    const sample = response.sample;
    return new Recording({
      run:
        run === undefined
          ? undefined
          : analysisResultOf(run, this.instancesOf(run.instances), run.diagnostics.map(decodeDiagnostic)),
      sweep:
        sweep === undefined
          ? undefined
          : sweepTableOf(sweep, this.instancesOf(sweep.instances), sweep.diagnostics.map(decodeDiagnostic)),
      sample:
        sample === undefined
          ? undefined
          : runsResultOf(sample, this.instancesOf(sample.instances), sample.diagnostics.map(decodeDiagnostic)),
      response,
      diagnostics,
    });
  }

  /** Runs an analysis case or calc once per row of a parameter sweep. */
  async runSweep(
    modelHash: string,
    symbolId: string,
    ranges: Readonly<
      Record<
        string,
        | readonly [ValueInput, ValueInput]
        | readonly [ValueInput, ValueInput, ValueInput]
      >
    >,
    options: {
      subject?: string;
      arguments?: readonly ValueInput[];
      namedArguments?: Readonly<Record<string, ValueInput>>;
      samples?: bigint | number;
      seed?: bigint | number;
      engine?: string;
    } = {},
  ): Promise<SweepTable> {
    this.requireVerification();
    this.requireEngine(options.engine);
    const namedArguments: Record<string, ReturnType<typeof toValue>> = {};
    for (const [name, arg] of Object.entries(options.namedArguments ?? {})) {
      namedArguments[name] = toValue(arg, this.info);
    }
    const request = create(RunSweepRequestSchema, {
      modelHash,
      symbolId,
      subjectSymbolId: options.subject ?? "",
      arguments: (options.arguments ?? []).map((arg) =>
        toValue(arg, this.info),
      ),
      namedArguments,
      samples: BigInt(options.samples ?? 0),
      seed: BigInt(options.seed ?? 0),
      engine: engineField(options.engine),
    });
    for (const [name, bounds] of Object.entries(ranges)) {
      request.ranges.push(this.sweepRange(name, bounds));
    }
    const response = await callRpc(
      this.rpc.runSweep(request, this.callOptions()),
      "model",
      capabilityRefusal(this.info, [
        CAPABILITY_VERIFICATION,
        ...engineCapabilities(options.engine),
      ]),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      raiseFailure(response.error, response.failureReason, diagnostics);
    }
    return sweepTableOf(
      response,
      this.instancesOf(response.instances),
      diagnostics,
    );
  }

  private sweepRange(
    name: string,
    bounds: readonly ValueInput[],
  ): ReturnType<typeof create<typeof SweepRangeSchema>> {
    if (bounds.length !== 2 && bounds.length !== 3) {
      throw new InvalidRequestError(
        `range of ${name} takes (from, to) or (from, to, step), not ${bounds.length} value(s)`,
      );
    }
    return create(SweepRangeSchema, {
      parameter: name,
      start: toValue(bounds[0], this.info),
      end: toValue(bounds[1], this.info),
      ...(bounds.length === 3 ? { step: toValue(bounds[2], this.info) } : {}),
    });
  }

  private verdictOf(response: {
    verdict?: PbVerdict | undefined;
    instances: PbInstance[];
    diagnostics: PbDiagnostic[];
    error: string;
    verificationVerdicts?: PbVerificationVerdict[] | undefined;
  }): Verdict {
    const diagnostics: readonly ModelDiagnostic[] =
      response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      throw new ExecutionError(response.error, "unspecified", diagnostics);
    }
    const pbVerdict = response.verdict;
    if (pbVerdict === undefined) {
      throw new ExecutionError(
        "the service answered the verification without a verdict",
      );
    }
    raiseWrongKind(pbVerdict, diagnostics);
    return verdictOf(
      pbVerdict,
      this.instancesOf(response.instances),
      diagnostics,
      (response.verificationVerdicts ?? []).map(decodeVerificationVerdict),
      true,
    );
  }

  /** Sets the feature values data files assign, one edit of the model per
   * file, as `sysml -import` does. */
  async importData(
    modelHash: string,
    imports: readonly { name: string; content: string; format?: string; map?: string }[],
    options: { importAs?: string; dryRun?: boolean; acceptDocuments?: boolean } = {},
  ): Promise<ImportResult> {
    requireCapability(this.info, CAPABILITY_IMPORT_DATA, upgradeRemedy(CAPABILITY_IMPORT_DATA));
    const request = create(ImportDataRequestSchema, {
      modelHash,
      imports: imports.map((entry) => ({
        name: entry.name,
        content: entry.content,
        importFormat: entry.format ?? "",
        importMap: entry.map ?? "",
      })),
      importAs: options.importAs ?? "",
      importDryRun: options.dryRun ?? false,
      acceptDocuments: options.acceptDocuments ?? false,
    });
    const response = await callRpc(
      this.rpc.importData(request, this.callOptions()),
      "model",
      capabilityRefusal(this.info, [CAPABILITY_IMPORT_DATA]),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      raiseFailure(response.error, FailureReason.UNSPECIFIED, diagnostics);
    }
    return importResultOf(response, diagnostics);
  }

  /** Imports an edited draw.io file of a view as layout annotations and
   * renames, as `sysml -import-diagram` does; with `structure` the file authors
   * the model too (`-import-structure`), which needs `import_diagram_structure`. */
  async importDiagram(
    modelHash: string,
    drawio: string,
    options: {
      view?: string;
      inline?: boolean;
      dryRun?: boolean;
      acceptDocuments?: boolean;
      structure?: boolean;
    } = {},
  ): Promise<DiagramImportResult> {
    const capabilities = [CAPABILITY_IMPORT_DIAGRAM];
    if (options.structure) {
      capabilities.push(CAPABILITY_IMPORT_DIAGRAM_STRUCTURE);
    }
    for (const capability of capabilities) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
    const request = create(ImportDiagramRequestSchema, {
      modelHash,
      content: drawio,
      view: options.view ?? "",
      inline: options.inline ?? false,
      dryRun: options.dryRun ?? false,
      acceptDocuments: options.acceptDocuments ?? false,
      structure: options.structure ?? false,
    });
    const response = await callRpc(
      this.rpc.importDiagram(request, this.callOptions()),
      "model",
      capabilityRefusal(this.info, capabilities),
    );
    if (response.error !== "") {
      raiseFailure(response.error, FailureReason.UNSPECIFIED, response.diagnostics.map(decodeDiagnostic));
    }
    return diagramImportResultOf(response);
  }

  /** Runs the configurations a SysML v1 tool's results sidecar indexes against
   * the model and tables the tool's distributions beside the runs', as
   * `sysml -compare-results` does. */
  async compareResults(
    modelHash: string,
    results: string,
    options: {
      actions?: readonly string[];
      runs?: bigint | number;
      seed?: bigint | number;
      draws?: string;
      clockStep?: number;
      observe?: readonly (string | readonly [string, string])[];
      engine?: string;
    } = {},
  ): Promise<Comparison> {
    requireCapability(this.info, CAPABILITY_COMPARE_RESULTS, upgradeRemedy(CAPABILITY_COMPARE_RESULTS));
    this.requireEngine(options.engine);
    const request = create(CompareResultsRequestSchema, {
      modelHash,
      results,
      actions: [...(options.actions ?? [])],
      runs: BigInt(options.runs ?? 0),
      draws: options.draws ?? "",
      observe: (options.observe ?? []).map((pair) =>
        typeof pair === "string" ? { stored: pair, feature: "" } : { stored: pair[0], feature: pair[1] },
      ),
      engine: engineField(options.engine),
    });
    if (options.seed !== undefined) {
      request.seed = BigInt(options.seed);
    }
    if (options.clockStep !== undefined) {
      request.clockStep = options.clockStep;
    }
    const response = await callRpc(
      this.rpc.compareResults(request, this.callOptions()),
      "model",
      capabilityRefusal(this.info, [CAPABILITY_COMPARE_RESULTS, ...engineCapabilities(options.engine)]),
    );
    const diagnostics = response.diagnostics.map(decodeDiagnostic);
    if (response.error !== "") {
      raiseFailure(response.error, response.failureReason, diagnostics);
    }
    return comparisonOf(response, (instances) => this.instancesOf(instances), diagnostics);
  }

  private instancesOf(pbInstances: readonly PbInstance[]): Instance[] {
    if (pbInstances.length > 0) {
      requireCapability(
        this.info,
        CAPABILITY_FEATURE_VALUES,
        upgradeRemedy(CAPABILITY_FEATURE_VALUES),
      );
    }
    return pbInstances.map((pb) => new Instance(pb));
  }

  private requireVerification(): void {
    requireCapability(
      this.info,
      CAPABILITY_VERIFICATION,
      upgradeRemedy(CAPABILITY_VERIFICATION),
    );
  }

  private requireEngines(): void {
    requireCapability(
      this.info,
      CAPABILITY_ENGINES,
      upgradeRemedy(CAPABILITY_ENGINES),
    );
  }

  private requireEngine(engine: string | undefined): void {
    for (const capability of engineCapabilities(engine)) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
  }

  private requireArguments(options: VerifyArguments): void {
    for (const capability of argumentCapabilities(options)) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
  }

  private requireQuestion(question: string | undefined): void {
    for (const capability of questionCapabilities(question)) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
  }

  private requireSchedule(schedule: string | undefined): void {
    for (const capability of scheduleCapabilities(schedule)) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
  }

  private requireStrictConformance(): void {
    requireCapability(
      this.info,
      CAPABILITY_STRICT_CONFORMANCE,
      upgradeRemedy(CAPABILITY_STRICT_CONFORMANCE),
    );
  }

  /** The capability a unit system needs, required of the service: a service ignoring the
   * field would answer in the default units, which reads as a result in the system asked for. */
  private unitSystemCapabilities(unitSystem: string | undefined): string[] {
    if (unitSystem === undefined || unitSystem === "") {
      return [];
    }
    requireCapability(
      this.info,
      CAPABILITY_UNIT_SYSTEM,
      upgradeRemedy(CAPABILITY_UNIT_SYSTEM),
    );
    return [CAPABILITY_UNIT_SYSTEM];
  }

  private runCapabilities(
    schedule: string | undefined,
    performer: string | undefined,
    trace = false,
    traceCapability = CAPABILITY_STATE_TRACE,
  ): string[] {
    const capabilities = scheduleCapabilities(schedule);
    if (performer !== undefined && performer !== "") {
      capabilities.push(CAPABILITY_PERFORMER);
    }
    if (trace) {
      capabilities.push(traceCapability);
    }
    for (const capability of capabilities) {
      requireCapability(this.info, capability, upgradeRemedy(capability));
    }
    return capabilities;
  }

  private warn(message: string, type: string): void {
    this.backend.warn?.(message, type);
  }

  /** Asks the service what it is and what it can do, again. */
  async serverInfo(): Promise<ServerInfo> {
    try {
      const response = await this.rpc.getServerInfo({}, this.callOptions());
      return new ServerInfo({
        version: response.version,
        capabilities: response.capabilities,
        userLibraryConfigured: response.userLibraryConfigured,
        answered: true,
        origin: this.backend.origin,
      });
    } catch (error) {
      const connectError = ConnectError.from(error);
      // A service too old to answer is reported the same way the handshake
      // reports it: no version, no capabilities, unanswered.
      if (connectError.code === Code.Unimplemented) {
        return new ServerInfo({ version: "", capabilities: [], answered: false, origin: this.backend.origin });
      }
      throw fromRpcError(error);
    }
  }

  /**
   * Releases this connection. A private child loses a reference and stops when
   * the last one goes; a service this client did not start keeps running. A call
   * still under way is cancelled and fails with ClosedConnectionError.
   */
  async close(): Promise<void> {
    if (this.closed) {
      return;
    }
    this.closed = true;
    this.closing.abort(new ClosedConnectionError());
    await this.backend.release();
  }

  async [Symbol.asyncDispose](): Promise<void> {
    await this.close();
  }
}

async function handshake(
  rpc: Client<typeof SysMLService>,
  origin: string,
  timeoutMs: number | undefined,
): Promise<ServerInfo> {
  const options = timeoutMs === undefined ? {} : { timeoutMs };
  try {
    const info = await rpc.getServerInfo({}, options);
    return new ServerInfo({
      version: info.version,
      capabilities: info.capabilities,
      userLibraryConfigured: info.userLibraryConfigured,
      answered: true,
      origin,
    });
  } catch (error) {
    const connectError = ConnectError.from(error);
    // A service too old to answer the handshake is still usable; anything else is not.
    if (connectError.code === Code.Unimplemented) {
      return new ServerInfo({
        version: "",
        capabilities: [],
        answered: false,
        origin,
      });
    }
    throw fromHandshakeError(connectError, origin);
  }
}

// Whether a schedule spelling names the exploring policy, options or not.
function explores(schedule: string | undefined): boolean {
  return (
    schedule !== undefined &&
    schedule !== "" &&
    (schedule === "explore" || schedule.startsWith("explore:"))
  );
}

// The engine field as sent: empty for auto, which every service reads as such.
function engineField(engine: string | undefined): string {
  return engine === undefined || engine === "" || engine === ENGINE_AUTO
    ? ""
    : engine;
}

// The question field as sent: empty for evaluate, which every service reads as such.
function questionField(question: string | undefined): string {
  return question === undefined ||
    question === "" ||
    question === QUESTION_EVALUATE
    ? ""
    : question;
}

// The capabilities a schedule spelling needs of the service: none for the default.
function scheduleCapabilities(schedule: string | undefined): string[] {
  const capabilities: string[] = [];
  if (schedule !== undefined && schedule !== "") {
    capabilities.push(CAPABILITY_SCHEDULE);
  }
  if (explores(schedule)) {
    capabilities.push(CAPABILITY_SCHEDULE_EXPLORE);
  }
  return capabilities;
}

// The capabilities an engine selection needs of the service: none for auto.
function engineCapabilities(engine: string | undefined): string[] {
  const capabilities: string[] = [];
  if (engineField(engine) !== "") {
    capabilities.push(CAPABILITY_ENGINES);
  }
  if (engine === "explore") {
    capabilities.push(CAPABILITY_SCHEDULE_EXPLORE);
  }
  return capabilities;
}

// The capabilities a question needs of the service: none for evaluate.
function argumentCapabilities(options: VerifyArguments): string[] {
  return (options.arguments?.length ?? 0) > 0 ||
    Object.keys(options.namedArguments ?? {}).length > 0
    ? [CAPABILITY_VERIFICATION_ARGUMENTS]
    : [];
}

function questionCapabilities(question: string | undefined): string[] {
  return questionField(question) !== ""
    ? [CAPABILITY_VERIFICATION_QUESTIONS]
    : [];
}

// Refuse an exploring schedule on a method answering one run's result.
function refuseExploring(schedule: string | undefined, method: string): void {
  if (explores(schedule)) {
    throw new RangeError(
      `schedule ${JSON.stringify(schedule)} answers with every outcome, not one run's ` +
        `result: use ${method}`,
    );
  }
}

// Refuse a schedule that would answer one run's result on a method reading outcomes.
function requireExploring(schedule: string): void {
  if (!explores(schedule)) {
    throw new RangeError(
      `schedule ${JSON.stringify(schedule)} answers one run's result, not every outcome: ` +
        `spell it 'explore' or 'explore:runs=<n>,depth=<d>'`,
    );
  }
}

/** One wire outcome read, an undecodable value kept as its error. */
function outcomeOf(pb: PbOutcome): Outcome {
  const outputs = new Map<string, SysMLValue | UnsupportedValueError>();
  for (const [name, value] of Object.entries(pb.outputs)) {
    outputs.set(name, valueOrError(value));
  }
  return new Outcome({
    outputs,
    finalState: pb.finalState,
    statesVisited: pb.statesVisited,
    error: pb.error,
    linearizations: pb.linearizations,
    probability: pb.probability,
    witness: pb.witness,
    diagnostics: pb.diagnostics.map(decodeDiagnostic),
  });
}

/**
 * The Query a request sends. An OSLC-only request sends just oslcQuery (the
 * two are mutually exclusive); every other request sends a Query, empty when
 * nothing was asked for, which answers every element. An empty oslc is no
 * OSLC at all, so a structured ask beside it still sends its Query.
 */
function queryField(options: { payload?: QueryPayload } & QueryForm): { query?: Query } {
  if (options.query !== undefined) {
    return { query: options.query };
  }
  if (options.oslc === undefined || options.oslc === "") {
    return { query: buildQuery(options) };
  }
  return {};
}

/** The string an element read names its element by. */
function askedElement(element: string | ElementLookup): string {
  if (typeof element === "string") {
    return element;
  }
  if ("element" in element) {
    return element.element;
  }
  return "name" in element ? element.name : element.id;
}

/**
 * The request fields naming the element: the string, and its kind where it is stated and the
 * service reports `symbol_lookup_kind`.
 */
function elementLookup(
  info: ServerInfo,
  element: string | ElementLookup,
): Pick<MessageInitShape<typeof GetElementPropertiesRequestSchema>, "elementId" | "lookup"> {
  if (typeof element === "string" || "element" in element || !info.has(CAPABILITY_SYMBOL_LOOKUP_KIND)) {
    return { elementId: askedElement(element) };
  }
  return {
    elementId: askedElement(element),
    lookup: "name" in element ? LookupKind.QUALIFIED_NAME : LookupKind.ELEMENT_ID,
  };
}
