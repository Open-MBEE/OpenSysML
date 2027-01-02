"""opensysml - Python client library for OpenSysML SysML v2 parser."""


from opensysml._version import VERSION as _declared_version
from opensysml.wasm import resolve_module
from opensysml.connection import (
    Connection,
    DEFAULT_CALL_TIMEOUT,
    DEFAULT_PORT,
    named_service,
    named_target,
    split_target,
)
from opensysml.transport import (
    ENCODING_JSON,
    ENCODING_PROTOBUF,
    PROTOCOL_CONNECT,
    PROTOCOL_GRPC,
    InsecureTokenWarning,
)
from opensysml.model import Model
from opensysml.symbol import Symbol
from opensysml.check import (
    CheckDivergence,
    CheckDivergentValue,
    CheckFinal,
    CheckResult,
    CheckSearch,
    CheckViolation,
    CheckWitness,
)
from opensysml.diagnostic import Diagnostic, DiagnosticEdit, DiagnosticFix
from opensysml.enumeration import EnumLiteral
from opensysml.instance import (
    Instance, InstancePath, InstancePaths, PathStep, population_generation,
)
from opensysml.typed import TypedObject
from opensysml.typefacts import (
    AttributeFacts,
    Multiplicity,
    Specialization,
    SymbolFacts,
    TypeFacts,
    TypeRef,
)
from opensysml.capabilities import (
    CAPABILITY_ELEMENT_PROPERTIES,
    CAPABILITY_INLINE_DOCUMENT_QUERY,
    CAPABILITY_QUERY_RESULT_VIEW,
    CAPABILITY_RECORD_RUN,
    CAPABILITY_RUNS,
    CAPABILITY_SELF_CHECK,
    CAPABILITY_ELEMENT_EDITS,
    CAPABILITY_IMPORT_DATA,
    CAPABILITY_IMPORT_DIAGRAM,
    CAPABILITY_IMPORT_DIAGRAM_STRUCTURE,
    CAPABILITY_COMPARE_RESULTS,
    CAPABILITY_CHECK,
    CAPABILITY_CONSTRAINT_BODY_AUTHORING,
    CAPABILITY_STATE_ACTION_AUTHORING,
    CAPABILITY_BIG_INT_VALUES,
    CAPABILITY_RATIONAL_VALUES,
    CAPABILITY_CONVERT_DOCUMENTS,
    CAPABILITY_CONVERT_COMPACT,
    CAPABILITY_CONVERT_CHECK_DIAGNOSTICS,
    CAPABILITY_CONVERT_PROJECTION,
    CAPABILITY_PARSE_SOURCES_AFFECTED,
    CAPABILITY_PARSE_SOURCES_KEEP,
    CAPABILITY_USER_LIBRARY,
    CAPABILITY_RENDER_DOCUMENT_FILE_NAME,
    CAPABILITY_RENDER_NODE_SHAPE,
    CAPABILITY_RENDER_VIEW_ROLES,
    MissingCapabilityError,
    ServerInfo,
)
from opensysml.values import (
    UNSET, Array, Function, InstanceRef, MeasurementRef, Metaobject, SetValue, TensorQuantity,
    Undetermined, UnsetType,
    AffineTransformation3d, CoordinateFrame, CoordinateTransformation, FramePlacement, FramePose,
    FrameRotation, FrameStep, MeasurementScale,
    Vector, VectorQuantity,
)
from opensysml.importcompare import (
    CaseStatistic, CaseStatistics, ComparedDistribution, Comparison, ConfigurationComparison,
    DiagramEdit, DiagramImportResult,
    ImportResult, ImportedFile, ImportedValue, ObservableComparison, StatisticDifference,
)
from opensysml.verdict import (
    AnalysisResult, CalcResult, CaseEvaluation, SweepRow, SweepTable, ToolDryRun, Validation,
    Verdict, VerificationVerdict,
)
from opensysml.exploration import Coverage, CoverageEntry, Exploration, Outcome
from opensysml.action_run import ActionOutputs
from opensysml.engines import Bound, EngineInfo, Standing
from opensysml.runs import (
    RecordedDocument,
    Recording,
    RunCountedValue,
    RunDistribution,
    RunHistogramBin,
    RunPercentile,
    RunsResult,
    SelfCheckFinding,
    SelfCheckResult,
)
from opensysml.query import QueryElement, QueryElements, QueryError
from opensysml.element_properties import ElementIdentity, ElementProperties, ElementProperty
from opensysml.sources import SourceDocument
from opensysml.document import (
    DocumentEvent, DocumentQueryError, DocumentQueryResult, DocumentRow, DocumentState,
    DocumentVerdict, ElementRef, Graphs, INFINITY, ObjectRef, RenderCanvas, RenderEdge,
    RenderFrame, RenderGeometry, RenderNode, RenderNote, RenderPoint, RenderPort, RenderRow,
    RenderHeaderField, RenderSpan, RenderStyle, RenderedView,
)
from opensysml.conversion import (
    FORMAT_API_JSON, FORMAT_SYSML, FORMAT_TURTLE, ID_FORM_QUALIFIED, ID_FORM_UUID, Conversion,
    ExperimentalFeatureWarning, LibraryReference, Migration, MigrationEntry, MigrationReport,
    Projection, format_of_path, is_experimental, is_v1,
)
from opensysml.edit import AppliedEdit, Body, EditedDocument, EditResult, Editor
from opensysml.elementedit import CreatedElement, CreatedRef, ElementEdit, ElementEditReport, ElementId
from opensysml.errors import (
    OpenSysMLError, AnalysisRunError, AuthenticationError, ChecksumMismatchError, ConnectionError, ConversionError,
    EditError, EditResultError, EditTargetError, ExecutionError, MigrationError,
    FeatureValueError, InvalidEditError, NoEditsError, OverlappingEditsError,
    RenameReferencedError,
    OwnerNotFoundError, OwnerNotNamespaceError, IllegalMemberKindError,
    MemberNameTakenError, DeleteReferencedError, OwnerInsideTargetError, MoveReferencedError,
    ReferencedElsewhereError, Referrer,
    InstanceTypeError, InvalidRequestError, ManifestSignatureError, ModelError, StaleInstanceError,
    ModelFileNotFoundError, ModelNotFoundError, ServiceError,
    ServiceTimeoutError, SigstoreUnavailableError, StaleServiceError, SymbolNotFoundError,
    UnresolvedChildError, ViewNotFoundError,
    TypeMismatchError, UnpinnedReleaseError, UnsignedReleaseError,
    UnsupportedOperationError, UnsupportedValueError, WrongKindError,
)
from opensysml.metamodel import read_json

__all__ = [
    "CAPABILITY_RECORD_RUN",
    "CAPABILITY_RUNS",
    "CAPABILITY_SELF_CHECK",
    "RecordedDocument",
    "Recording",
    "RunCountedValue",
    "RunDistribution",
    "RunHistogramBin",
    "RunPercentile",
    "RunsResult",
    "SelfCheckFinding",
    "SelfCheckResult",
    "CAPABILITY_CHECK",
    "CheckDivergence",
    "CheckDivergentValue",
    "CheckFinal",
    "CheckResult",
    "CheckSearch",
    "CheckViolation",
    "CheckWitness",
    "Connection", "Model", "Symbol", "Diagnostic", "DiagnosticEdit", "DiagnosticFix",
    "EnumLiteral", "Instance", "InstancePath", "InstancePaths", "PathStep",
    "population_generation",
    "TypedObject", "TypeFacts", "TypeRef", "Multiplicity", "Specialization", "SymbolFacts",
    "AttributeFacts",
    "ServerInfo",
    "UNSET", "UnsetType", "Undetermined",
    "CoordinateFrame", "CoordinateTransformation", "MeasurementScale", "FramePlacement", "FrameStep",
    "FrameRotation", "AffineTransformation3d", "FramePose",
    "Array", "Vector", "VectorQuantity", "MeasurementRef", "Function", "Metaobject", "SetValue",
    "TensorQuantity", "InstanceRef",
    "Conversion", "FORMAT_API_JSON", "FORMAT_SYSML", "FORMAT_TURTLE", "LibraryReference",
    "ID_FORM_QUALIFIED", "ID_FORM_UUID",
    "format_of_path",
    "ExperimentalFeatureWarning", "is_experimental",
    "Migration", "MigrationEntry", "MigrationReport", "is_v1",
    "ElementEdit", "ElementEditReport", "ElementId", "CreatedElement", "CreatedRef",
    "Editor", "Body", "EditResult", "AppliedEdit", "EditedDocument", "Referrer",
    "Verdict", "CalcResult", "AnalysisResult", "CaseEvaluation", "SweepRow", "SweepTable",
    "ToolDryRun",
    "Validation", "VerificationVerdict",
    "Exploration", "Outcome", "ActionOutputs", "Coverage", "CoverageEntry",
    "Bound", "EngineInfo", "Standing",
    "QueryElement", "QueryError",
    "ElementIdentity", "ElementProperties", "ElementProperty", "CAPABILITY_ELEMENT_PROPERTIES", "CAPABILITY_INLINE_DOCUMENT_QUERY",
    "CAPABILITY_QUERY_RESULT_VIEW", "QueryElements", "RenderHeaderField",
    "SourceDocument",
    "DocumentEvent", "DocumentQueryError", "DocumentQueryResult", "DocumentRow",
    "DocumentState", "DocumentVerdict", "ElementRef", "INFINITY", "ObjectRef",
    "RenderCanvas", "RenderEdge", "RenderFrame", "RenderGeometry", "RenderNode", "RenderNote",
    "RenderPoint", "RenderPort", "RenderRow", "RenderSpan", "RenderStyle", "RenderedView",
    "Graphs",
    "CaseStatistic", "CaseStatistics", "ComparedDistribution", "Comparison", "ConfigurationComparison",
    "ImportResult", "ImportedFile", "ImportedValue", "ObservableComparison", "StatisticDifference",
    "DiagramEdit", "DiagramImportResult",
    "CAPABILITY_ELEMENT_EDITS", "CAPABILITY_IMPORT_DATA", "CAPABILITY_IMPORT_DIAGRAM", "CAPABILITY_IMPORT_DIAGRAM_STRUCTURE",
    "CAPABILITY_COMPARE_RESULTS",
    "OpenSysMLError", "AnalysisRunError", "AuthenticationError", "ChecksumMismatchError", "ConnectionError",
    "ConversionError", "ExecutionError", "FeatureValueError", "MigrationError",
    "EditError", "NoEditsError", "EditTargetError", "InvalidEditError",
    "RenameReferencedError", "OverlappingEditsError", "EditResultError",
    "OwnerNotFoundError", "OwnerNotNamespaceError", "IllegalMemberKindError",
    "MemberNameTakenError", "DeleteReferencedError", "OwnerInsideTargetError",
    "MoveReferencedError", "ReferencedElsewhereError",
    "InstanceTypeError", "InvalidRequestError", "ManifestSignatureError", "StaleInstanceError",
    "MissingCapabilityError",
    "CAPABILITY_CONSTRAINT_BODY_AUTHORING", "CAPABILITY_STATE_ACTION_AUTHORING",
    "CAPABILITY_BIG_INT_VALUES", "CAPABILITY_RATIONAL_VALUES", "CAPABILITY_CONVERT_DOCUMENTS",
    "CAPABILITY_CONVERT_COMPACT", "CAPABILITY_CONVERT_CHECK_DIAGNOSTICS",
    "CAPABILITY_CONVERT_PROJECTION", "Projection",
    "CAPABILITY_PARSE_SOURCES_AFFECTED", "CAPABILITY_PARSE_SOURCES_KEEP",
    "CAPABILITY_USER_LIBRARY",
    "CAPABILITY_RENDER_DOCUMENT_FILE_NAME",
    "CAPABILITY_RENDER_NODE_SHAPE",
    "CAPABILITY_RENDER_VIEW_ROLES",
    "ModelError", "ModelFileNotFoundError", "ModelNotFoundError",
    "ServiceError", "ServiceTimeoutError", "SigstoreUnavailableError", "StaleServiceError",
    "SymbolNotFoundError",
    "UnresolvedChildError", "ViewNotFoundError",
    "TypeMismatchError", "UnpinnedReleaseError", "UnsignedReleaseError",
    "UnsupportedOperationError", "UnsupportedValueError",
    "WrongKindError",
    "load", "loads", "parse_sources", "connect", "connect_wasm", "convert", "migrate", "read_json",
    "evaluate", "instantiate",
    "DEFAULT_PORT", "DEFAULT_CALL_TIMEOUT", "split_target",
    "PROTOCOL_GRPC", "PROTOCOL_CONNECT", "ENCODING_PROTOBUF", "ENCODING_JSON",
    "InsecureTokenWarning",
    "__version__"
]

# The declaration ships beside this module, so this is the version of the code
# being imported: right for an editable install, whose dist-info metadata is
# frozen at install time, and the same value a wheel's metadata is built from.
__version__ = _declared_version

# Module-level default connection (lazy singleton)
_default_connection = None
_default_connection_params = None


def _get_default_connection(host='localhost', port=None):
    """Get or create the default module-level connection.
    
    If called with a different service than last time, creates new connection.
    A ``host:port`` address written as the host names the same service as the
    two given separately, so it reuses the same connection.
    
    Args:
        host (str): Hostname of an externally managed service, or a
            ``host:port`` address naming one; unnamed, the private service this
            interpreter starts is used
        port (int, optional): Port of an externally managed service
    
    Returns:
        Connection: Singleton default connection

    Raises:
        ValueError: If host names a port that is unreadable or disagrees with port
    """
    global _default_connection, _default_connection_params
    # Keyed by the service named, if any, so the unnamed default is one key
    # rather than one per spelling of it.
    params = named_service(host, port)
    
    # Create new connection if params changed or no connection exists
    if _default_connection is None or _default_connection_params != params:
        # Close old connection to avoid holding a service nothing is using
        if _default_connection is not None:
            _default_connection.close()
        _default_connection = Connection(host, port, auto_start=True)
        _default_connection_params = params
    
    return _default_connection


def loads(content, host='localhost', port=None, language=None, strict=False,
          strict_conformance=False):
    """Parse inline SysML or KerML content using the default connection."""
    connection = (
        _get_default_connection()
        if host == 'localhost' and port is None
        else _get_default_connection(host, port)
    )
    return connection.load_from_content(
        content, strict=strict, language=language,
        strict_conformance=strict_conformance
    )


def parse_sources(documents, host='localhost', port=None, strict=False,
                  strict_conformance=False, base_model_hash='', keep=None):
    """Parse several documents as one model using the default connection.

    Each document is a path, a ``(name, content)`` pair of inline source, or a
    :class:`SourceDocument`; an import from one document into another resolves
    and diagnostics name the document they came from. See
    :meth:`Connection.parse_sources`.

    Args:
        documents (Sequence): The documents, in order
        host (str): Service hostname, or a ``host:port`` address
        port (int, optional): Service port (default: 50051)
        strict (bool): Refuse a model the service reported errors for, rather
            than returning one whose lookups fail later
        strict_conformance (bool): Ask whether the documents are conforming
            SysML v2: notation only OpenSysML accepts is an error, not a warning
        base_model_hash (str): The hash of a model of the same documents the
            caller holds results of; the new model's :attr:`Model.affected`
            then names the documents whose results may differ from it
        keep (bool, optional): ``False`` answers a transient model without
            evicting or promoting one the caller holds; ``None`` keeps it.
            Stating either value needs ``parse_sources_keep``

    Returns:
        Model: The model of all the documents

    Raises:
        ValueError: If there are no documents or two share a name
        MissingCapabilityError: If the service predates ``parse_sources``, or
            ``parse_sources_affected`` when a base is given, or
            ``parse_sources_keep`` when ``keep`` is stated
        ModelFileNotFoundError: If the service cannot read a file
        ModelError: If the documents could not be parsed as a model, or if
            strict and the model has error diagnostics
        ConnectionError: If the service is unreachable
    """
    connection = (
        _get_default_connection()
        if host == 'localhost' and port is None
        else _get_default_connection(host, port)
    )
    return connection.parse_sources(
        documents, strict=strict, strict_conformance=strict_conformance,
        base_model_hash=base_model_hash, keep=keep,
    )


def load(file_path, host='localhost', port=None, strict=False,
         strict_conformance=False):
    """Load a SysML model from a .sysml, .kerml, or API element-form .json file.
    
    Convenience function that uses a module-level singleton connection.
    
    Args:
        file_path (str): Path to .sysml file
        host (str): Service hostname, or a ``host:port`` address
        port (int, optional): Service port (default: 50051)
        strict (bool): Refuse a model the service reported errors for, rather
            than returning one whose lookups fail later
        strict_conformance (bool): Ask whether the file is conforming SysML v2:
            notation only OpenSysML accepts is an error, not a warning
    
    Returns:
        Model: Parsed model object
    
    Raises:
        ModelFileNotFoundError: If the service cannot read file_path
        ModelError: If strict and the model has error diagnostics
        ConnectionError: If the service is unreachable
        ValueError: If host names a port that is unreadable or disagrees with port
    """
    conn = _get_default_connection(host, port)
    return conn.load(file_path, strict=strict,
                     strict_conformance=strict_conformance)


def connect(host='localhost', port=None, auto_start=True, version=None,
            require_capabilities=None, token=None, timeout=DEFAULT_CALL_TIMEOUT,
            user_library_path=None, protocol=PROTOCOL_GRPC,
            encoding=ENCODING_PROTOBUF, root_certificates=None):
    """Create a new connection to sysml-grpc service.
    
    Convenience function that creates a new Connection instance.
    
    Args:
        host (str): Hostname of an externally managed service, a
            ``host:port`` address naming one (cleartext), or an
            ``http://host:port`` or ``https://host:port`` URL; ``https``
            speaks TLS. Naming any connects to a service this client does not
            manage; unnamed, and with
            $OPENSYSML_SERVICE unset, a private service is used instead
            (default: 'localhost')
        port (int, optional): Port of an externally managed service
        auto_start (bool): If True, start a private service when no address is
            named. If False, start nothing (default: True)
        version (str, optional): Release tag the service must report, or
            'latest'; defaults to $OPENSYSML_GRPC_VERSION. Checked whether the
            service is private or externally managed
        require_capabilities (iterable, optional): Capability names the service
            must report, checked at connect time
        token (str, optional): Bearer token every call carries, for a service
            that requires one; defaults to $OPENSYSML_GRPC_TOKEN
        timeout (float, optional): Seconds any one call may take, the connect
            handshake included, before it raises ServiceTimeoutError (default:
            ten minutes); None sets no deadline
        user_library_path (str or os.PathLike, optional): Directory supplied
            only when this connection starts a private service
        protocol (str): ``'grpc'`` (default), or ``'connect'`` for the Connect
            protocol over HTTP/1.1
        encoding (str): ``'protobuf'`` (default), or ``'json'``, which needs
            protocol='connect'
        root_certificates (bytes, str or os.PathLike, optional): PEM
            certificates, or a path to them, to trust for an ``https`` service
            in place of the system's roots
    
    Returns:
        Connection: New connection instance

    Raises:
        ValueError: If host names a port that is unreadable or disagrees with
            port, or protocol, encoding or root_certificates is refused
        ConnectionError: If a private service cannot be started
        StaleServiceError: If the service reached is another release
        MissingCapabilityError: If the service lacks a required capability

    Example:
        >>> conn = opensysml.connect("localhost:50123")
        >>> conn.port
        50123
    """
    return Connection(
        host, port, auto_start=auto_start, version=version,
        require_capabilities=require_capabilities, token=token, timeout=timeout,
        user_library_path=user_library_path, protocol=protocol,
        encoding=encoding, root_certificates=root_certificates,
    )


def connect_wasm(wasm=None, version=None, require_capabilities=None,
                 timeout=DEFAULT_CALL_TIMEOUT):
    """Run the combined sysml-wasm engine in this process and connect to it.

    No service is started or reached: a ``wasip1`` build of ``sysml-wasm``
    runs under Wasmtime (the ``wasm`` extra, ``pip install 'opensysml[wasm]'``)
    on a thread of this process, and the connection's calls go to it. It serves
    parsing, diagnostics, symbol lookup, evaluation, instantiation, action and
    state execution, and view and document rendering; every other call raises
    UnsupportedOperationError naming sysml-grpc, and capability checks see what
    the module reports. It reads files with this process's access, relative
    paths against the current directory. Closing the connection stops it.

    Args:
        wasm (str, os.PathLike or bytes, optional): The module, as a path or
            its bytes; defaults to $OPENSYSML_WASM_WASIP1.
            ``make build-wasm-wasip1`` writes it to
            ``bin/wasm/wasip1/sysml-wasm.wasm``
        version (str, optional): Release tag the module must report, or 'latest'
        require_capabilities (iterable, optional): Capability names the module
            must report, checked at connect time
        timeout (float, optional): Seconds any one call may take, waiting behind
            the calls before it included, before it raises ServiceTimeoutError
            (default: ten minutes); None sets no deadline

    Returns:
        Connection: A connection to the module

    Raises:
        ConnectionError: If Wasmtime is not installed, no module is named, or
            the module cannot be read, is not a wasip1 build, or cannot start
        StaleServiceError: If the module is another release
        MissingCapabilityError: If the module lacks a required capability

    Example:
        >>> with opensysml.connect_wasm("bin/wasm/wasip1/sysml-wasm.wasm") as conn:
        ...     model = conn.load_from_content("part def Vehicle;")
    """
    return Connection(
        version=version, require_capabilities=require_capabilities, timeout=timeout,
        wasm=resolve_module(wasm),
    )


def convert(to_format, file_path=None, content=None, model_hash=None,
            from_format='', tolerate_syntax_errors=False, host='localhost',
            port=None, id_form='', include_library_stubs=False, compact=False,
            omit_derived=False, keep_derived=(), include_check_diagnostics=False,
            inherited_members=False, projection=None):
    """Write a model out in another format (module-level convenience).

    Args:
        to_format (str): 'sysml', 'kerml', 'text', 'ttl', 'turtle', 'rdf',
            'api-json' or 'json'
        file_path (str, optional): Path the service reads the source from
        content (str, optional): Source carried inline
        model_hash (str, optional): Hash of a loaded model, whose parsed source
            is converted
        from_format (str, optional): Format to read the source as, one of the
            to_format names; inferred from file_path's extension when omitted,
            notation for a model_hash, and required for inline content. A
            SysML v1 model ('xmi', 'uml', 'mdzip') is refused: it is migrated
            by :func:`migrate`, not converted
        tolerate_syntax_errors (bool): Write notation back out even when the
            parser could not read all of it
        host (str): Service hostname, or a ``host:port`` address
        port (int, optional): Service port (default: 50051)
        id_form (str, optional): How derived element ids are spelled when a
            graph ('ttl' or 'api-json') is written: :data:`ID_FORM_QUALIFIED`
            (the default, from each element's qualified name) or
            :data:`ID_FORM_UUID` (name-based uuids under each root package,
            the library convention). Declared ids are unchanged
        include_library_stubs (bool): For api-json, restore the ownerless
            library stubs written before 0.11.0; by default library elements
            remain bare references, not roots. Needs the
            ``convert_library_stubs`` capability
        inherited_members (bool): For api-json, also write the derived lists
            that repeat each Namespace's and Type's inherited and imported
            members; by default an element carries its owned structure. Needs
            the ``convert_inherited_members`` capability
        compact (bool): For notation converted to api-json, write the compact
            document (``api-json-compact/1``) in place of the element array.
            Needs the ``convert_compact`` capability
        omit_derived (bool): With ``compact``, leave out every derived property
            of the metamodel
        keep_derived (Sequence[str]): With ``omit_derived``, the derived
            properties still written, named as the element array names them
            (``qualifiedName``)
        include_check_diagnostics (bool): Report the semantic check's
            diagnostics in the result's ``diagnostics`` alongside the output,
            each with its own severity. Notation sources only. Needs the
            ``convert_check_diagnostics`` capability
        projection (Projection, optional): For api-json, write only the elements
            named by qualified name, metaclass or annotation type; needs the
            ``convert_projection`` capability

    Returns:
        Conversion: The converted model; ``str()`` of it is the text

    Warns:
        ExperimentalFeatureWarning: If either format is RDF, whose mapping is
            experimental (see ``docs/reference/rdf-mapping.md``)

    Raises:
        InvalidRequestError: If the source is a SysML v1 model, a format or
            id_form is unknown, id_form is given for a notation target,
            omit_derived or keep_derived without compact, keep_derived without
            omit_derived or naming a property that is not derived, compact for
            other than notation to api-json, or include_check_diagnostics for
            a graph source
        MissingCapabilityError: If the service cannot convert, or cannot write
            library stubs, the compact form or the check's diagnostics and they
            were asked for

    Example:
        >>> import opensysml
        >>> turtle = opensysml.convert("ttl", file_path="model.sysml")
        >>> turtle.write("model.ttl")
        'model.ttl'
    """
    conn = _get_default_connection(host, port)
    return conn.convert(
        to_format,
        file_path=file_path,
        content=content,
        model_hash=model_hash,
        from_format=from_format,
        tolerate_syntax_errors=tolerate_syntax_errors,
        id_form=id_form,
        include_library_stubs=include_library_stubs,
        inherited_members=inherited_members,
        compact=compact,
        omit_derived=omit_derived,
        keep_derived=keep_derived,
        include_check_diagnostics=include_check_diagnostics,
        projection=projection,
    )


def migrate(to_format, file_path=None, content=None, from_format='', report=False,
            results=False, layout_path=None, layout_content=None, image_base_url='',
            strict=False, host='localhost', port=None, project_id=''):
    """Migrate a SysML v1 model to SysML v2 (module-level convenience).

    Migration is ledgered, not lossless: every element comes back in the
    result's ``report`` as mapped, approximated, unmapped or skipped. This is
    what ``sysml Model.mdzip -migrate sysml -migration-report Model.report.txt``
    does.

    Args:
        to_format (str): 'sysml', 'kerml', 'text', 'ttl', 'turtle', 'rdf',
            'api-json' or 'json'
        file_path (str, optional): Path the service reads the v1 model from
        content (bytes, optional): The v1 model carried inline, as bytes
        from_format (str, optional): 'xmi', 'uml' or 'mdzip'; inferred from
            file_path's extension when omitted, required for inline content
        report (bool): Ask for every element's verdict and the report text
        results (bool): Ask for the JSON index of the v1 tool's stored results
        layout_path (str, optional): MTIP export to lay the migrated views out from
        layout_content (str, optional): The MTIP export carried inline
        image_base_url (str): URL the model refers to its image files under
        strict (bool): Write only standard notation, as ``-strict``
        host (str): Service hostname, or a ``host:port`` address
        port (int, optional): Service port (default: 50051)
        project_id (str): Bind the model to this repository project and write
            each v1 ``xmi:id`` as its declaration's identity, as ``-project-id``;
            needs the ``migrate_project_id`` capability

    Returns:
        Migration: The migrated model and its report; ``str()`` of it is the text

    Warns:
        ExperimentalFeatureWarning: Always; the migration is experimental (see
            ``docs/reference/sysml-v1-migration.md``)

    Example:
        >>> import opensysml
        >>> migrated = opensysml.migrate("sysml", file_path="Vehicle.mdzip", report=True)
        >>> migrated.report.summary
        'migrated 95 element(s): 80 mapped, 14 approximated, 1 unmapped (...)'
        >>> migrated.write("Vehicle.sysml")
        'Vehicle.sysml'
    """
    conn = _get_default_connection(host, port)
    return conn.migrate(
        to_format,
        file_path=file_path,
        content=content,
        from_format=from_format,
        report=report,
        results=results,
        layout_path=layout_path,
        layout_content=layout_content,
        image_base_url=image_base_url,
        strict=strict,
        project_id=project_id,
    )


def evaluate(expression, file_path=None, model_hash=None, context_symbol_id=None,
             host='localhost', port=None, subject=None):
    """Evaluate a SysML expression (module-level convenience).

    A model in hand has :meth:`Model.eval`, which needs neither the hash nor the
    connection; this form is for an expression evaluated against a file.
    
    Args:
        expression (str): SysML expression
        file_path (str, optional): Parse this file first, get model_hash
        model_hash (str, optional): Use existing model hash
        context_symbol_id (str, optional): Context for evaluation
        host (str): Service hostname, or a ``host:port`` address
        port (int, optional): Service port (default: 50051)
        subject (str, optional): FQN of a part/usage to instantiate and evaluate
            against, so a feature reads that object's value rather than the
            declared default. Last, so a positional call written before it
            still binds the address it meant
        
    Returns:
        Evaluated value
        
    Raises:
        ValueError: If neither file_path nor model_hash provided, if both are,
            or if host names a port that is unreadable or disagrees with port
        ExecutionError: If evaluation fails
        
    Example:
        >>> import opensysml
        >>> result = opensysml.evaluate("2 + 2", file_path="test.sysml")
        >>> print(result)  # 4
    """
    conn = _get_default_connection(host, port)
    
    # Validate params: exactly one of file_path or model_hash required
    if file_path and model_hash:
        raise ValueError("Provide either file_path or model_hash, not both")
    
    if not file_path and not model_hash:
        raise ValueError("Must provide either file_path or model_hash")
    
    if file_path:
        model = conn.load(file_path)
        model_hash = model.hash
    
    return conn.eval(
        expression,
        model_hash,
        context_symbol_id=context_symbol_id,
        subject_symbol_id=subject,
    )


def instantiate(symbol_id, file_path=None, model_hash=None, host='localhost',
                port=None):
    """Instantiate a part/usage (module-level convenience).

    A model in hand has :meth:`Model.instantiate`, which needs neither the hash
    nor the connection; this form is for instantiating out of a file.

    Args:
        symbol_id (str): FQN of symbol to instantiate
        file_path (str, optional): Parse this file first
        model_hash (str, optional): Use existing model hash
        host (str): Service hostname, or a ``host:port`` address
        port (int, optional): Service port (default: 50051)
        
    Returns:
        Instance: Instance object
        
    Raises:
        ValueError: If neither file_path nor model_hash provided, if both are,
            or if host names a port that is unreadable or disagrees with port
        ExecutionError: If instantiation fails
        
    Example:
        >>> import opensysml
        >>> instance = opensysml.instantiate("SPACECRAFT_WET", file_path="A1.sysml")
        >>> print(instance.id)
    """
    conn = _get_default_connection(host, port)
    
    # Validate params: exactly one of file_path or model_hash required
    if file_path and model_hash:
        raise ValueError("Provide either file_path or model_hash, not both")
    
    if not file_path and not model_hash:
        raise ValueError("Must provide either file_path or model_hash")
    
    if file_path:
        model = conn.load(file_path)
        model_hash = model.hash
    
    return conn.instantiate(symbol_id, model_hash)
