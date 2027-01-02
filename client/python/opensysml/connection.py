"""Connection class for communicating with sysml-grpc service."""

import atexit
from fractions import Fraction
from contextlib import contextmanager

import grpc
import os
import queue
import secrets
import signal
import subprocess
import threading
import warnings
from collections import deque
from typing import Deque, Dict, Optional
from opensysml.proto import sysml_pb2, sysml_pb2_grpc
from opensysml.model import Model
from opensysml.action_run import ActionOutputs
from opensysml.binary import ensure_binary, resolve_latest_version
from opensysml.capabilities import (
    CAPABILITY_ELEMENT_OPERATIONS,
    CAPABILITY_ELEMENT_PROPERTIES,
    CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
    CAPABILITY_INLINE_DOCUMENT_QUERY,
    CAPABILITY_QUERY_RESULT_VIEW,
    CAPABILITY_CONVERT_CHECK_DIAGNOSTICS,
    CAPABILITY_CONVERT_COMPACT,
    CAPABILITY_CONVERT_INHERITED_MEMBERS,
    CAPABILITY_CONVERT_PROJECTION,
    CAPABILITY_CONVERT_LIBRARY_STUBS,
    CAPABILITY_OSLC_QUERY,
    CAPABILITY_APPLY_EDITS,
    CAPABILITY_AUTHORING,
    CAPABILITY_CONNECTION_AUTHORING,
    CAPABILITY_MEMBER_MODIFIERS,
    CAPABILITY_GRAPH_CUTOFF_WARNINGS,
    CAPABILITY_SYMBOL_LOOKUP_KIND,
    CAPABILITY_SYMBOL_MEMBER_DIRECTION,
    CAPABILITY_SYMBOL_DERIVED_READS,
    CAPABILITY_SYMBOL_NAME_RESOLUTION,
    CAPABILITY_CONSTRAINT_BODY_AUTHORING,
    CAPABILITY_STATE_ACTION_AUTHORING,
    CAPABILITY_REQUIREMENT_CONSTRAINT_AUTHORING,
    CAPABILITY_SATISFY_AUTHORING,
    CAPABILITY_TRANSITION_AUTHORING,
    CAPABILITY_VERIFICATION_OBJECTIVE_AUTHORING,
    CAPABILITY_METADATA_AUTHORING,
    CAPABILITY_METADATA_PREFIX_AUTHORING,
    CAPABILITY_SEQUENCE_AUTHORING,
    CAPABILITY_ACTION_BODY_STATEMENT_AUTHORING,
    CAPABILITY_IMPORT_AUTHORING,
    CAPABILITY_DOCUMENTATION_AUTHORING,
    CAPABILITY_COMMENT_AUTHORING,
    CAPABILITY_INLINE_LANGUAGE,
    CAPABILITY_PARSE_GRAPH_FORMATS,
    CAPABILITY_PARSE_SOURCES,
    CAPABILITY_PARSE_SOURCES_AFFECTED,
    CAPABILITY_PARSE_SOURCES_KEEP,
    CAPABILITY_USER_LIBRARY,
    CAPABILITY_STRICT_CONFORMANCE,
    CAPABILITY_COMPLEX_VALUES,
    CAPABILITY_CONVERT,
    CAPABILITY_MIGRATE,
    CAPABILITY_MIGRATE_PROJECT_ID,
    CAPABILITY_DOCUMENT_QUERY,
    CAPABILITY_ENGINES,
    CAPABILITY_EVALUATE_SUBJECT,
    CAPABILITY_UNIT_SYSTEM,
    CAPABILITY_FEATURE_VALUES,
    CAPABILITY_INSTANCE_FETCH,
    CAPABILITY_INSTANCE_PATHS,
    CAPABILITY_FUNCTION_VALUES,
    CAPABILITY_IMPLICIT_PARAMETERS,
    CAPABILITY_BIG_INT_VALUES,
    CAPABILITY_RATIONAL_VALUES,
    CAPABILITY_INFINITY_VALUE,
    CAPABILITY_MEASUREMENT_REFS,
    CAPABILITY_METAOBJECT_VALUES,
    CAPABILITY_PERFORMER,
    CAPABILITY_RECORD_RUN,
    CAPABILITY_RUNS,
    CAPABILITY_SELF_CHECK,
    CAPABILITY_STATE_TRACE,
    CAPABILITY_ACTION_TRACE,
    CAPABILITY_QUERY,
    CAPABILITY_QUERY_ORDER_BY,
    CAPABILITY_RENDER_DOCUMENT,
    CAPABILITY_RENDER_DOCUMENT_HTML,
    CAPABILITY_RENDER_DOCUMENT_ASCIIDOC,
    CAPABILITY_RENDER_VIEW,
    CAPABILITY_RENDER_VIEW_FORM,
    CAPABILITY_RENDER_VIEW_ROLES,
    CAPABILITY_CHECK,
    CAPABILITY_EXPORT_GRAPHS,
    CAPABILITY_SCHEDULE,
    CAPABILITY_SCHEDULE_EXPLORE,
    CAPABILITY_SET_VALUES,
    CAPABILITY_STRUCTURED_VALUES,
    CAPABILITY_TENSOR_VALUES,
    CAPABILITY_VERIFICATION,
    CAPABILITY_VERIFICATION_QUESTIONS,
    CAPABILITY_VERIFICATION_ARGUMENTS,
    CAPABILITY_IMPORT_DATA,
    CAPABILITY_IMPORT_DIAGRAM,
    CAPABILITY_IMPORT_DIAGRAM_STRUCTURE,
    CAPABILITY_COMPARE_RESULTS,
    MissingCapabilityError,
    ServerInfo,
    mismatch_reason,
    require,
    upgrade_remedy,
)
from opensysml.conversion import (
    Conversion,
    EXPERIMENTAL_NOTICE,
    LibraryReference,
    ExperimentalFeatureWarning,
    MIGRATED_NOT_CONVERTED,
    Migration,
    Projection,
    is_experimental,
    is_v1,
    migration_report_of,
    path_is_v1,
)
from opensysml.diagnostic import Diagnostic
from opensysml.document import (
    binding_holds_big_int,
    binding_holds_rational,
    binding_rationals_as_reals,
    build_bindings,
    document_event_of,
    graphs_result,
    render_view_result,
    result_of as document_result,
)
from opensysml.edit import EditedDocument, error_for_failure, failure_name, referrers_of, result_of
from opensysml.importcompare import comparison_result, diagram_import_result, import_result
from opensysml.wasm import WasmChannel, module_label
from opensysml.enumeration import EnumLiteral
from opensysml.exploration import Coverage, Exploration, Outcome
from opensysml.errors import (
    AnalysisRunError,
    ConnectionError,
    ConversionError,
    ExecutionError,
    InvalidRequestError,
    MigrationError,
    ModelError,
    ModelFileNotFoundError,
    ModelNotFoundError,
    ServiceTimeoutError,
    StaleServiceError,
    SymbolNotFoundError,
    UnsupportedValueError,
    ViewNotFoundError,
    WrongKindError,
    from_rpc_error,
    translate_rpc_errors,
)
from opensysml.element_operations import operation_arguments, operation_result_of
from opensysml.element_properties import ExcludedDocument, element_properties_of
from opensysml.query import QueryError, build_query, elements_of
from opensysml.sources import (
    GRAPH_LANGUAGES,
    LANGUAGES,
    is_graph_path,
    language_error,
    source_documents,
)
from opensysml.values import (
    Array,
    Function,
    InstanceRef,
    MeasurementRef,
    Metaobject,
    Quantity,
    SetValue,
    TensorQuantity,
    Vector,
    VectorQuantity,
    _Infinity,
    integer_to_pb,
    pb_holds_big_int,
    pb_holds_rational,
    rational_value_to_pb,
    rationals_as_reals,
    value_to_python,
)


_SEQUENCE_DETAIL_FIELDS = {
    "condition", "value", "target", "via", "until", "body", "else_body",
    "multiplicity", "parameter",
}
_ACTION_BODY_MEMBER_KINDS = {
    "accept", "send", "assign", "if", "while", "loop", "for", "terminate",
}


def _add_sequence_message(add, operation_data, depth=0):
    if depth > 128:
        raise ValueError("nested action-body items exceed the maximum depth")
    if not isinstance(operation_data, (tuple, list)) or len(operation_data) not in (8, 9):
        raise ValueError("malformed add_sequence operation: expected 8 or 9 fields")
    (
        _, owner, keyword, ref, member_kind, member_name, type_name, after,
    ) = operation_data[:8]
    if not all(isinstance(text, str) for text in (
        owner, keyword, ref, member_kind, member_name, type_name, after
    )):
        raise ValueError("malformed add_sequence operation: fields must be text")
    fields = operation_data[8] if len(operation_data) == 9 else {}
    if not isinstance(fields, dict):
        raise ValueError("malformed add_sequence operation: ninth field must be a dictionary")
    unknown = set(fields) - _SEQUENCE_DETAIL_FIELDS
    if unknown:
        raise ValueError(
            "malformed add_sequence operation: unknown fields " +
            ", ".join(sorted(unknown))
        )
    for key, value in fields.items():
        if key in ("body", "else_body"):
            if not isinstance(value, (tuple, list)):
                raise ValueError(f"malformed add_sequence operation: {key} must be a list")
        elif not isinstance(value, str):
            raise ValueError(f"malformed add_sequence operation: {key} must be text")

    add.owner, add.keyword, add.ref = owner, keyword, ref
    add.member_kind, add.member_name, add.type = member_kind, member_name, type_name
    add.after = after
    for key in ("condition", "value", "target", "via", "until",
                "multiplicity", "parameter"):
        if key in fields:
            setattr(add, key, fields[key])

    extended = (
        keyword in ("if", "else")
        or (keyword == "" and bool(member_kind))
        or member_kind in _ACTION_BODY_MEMBER_KINDS
    )
    extended = extended or any(key in fields for key in _SEQUENCE_DETAIL_FIELDS)
    for child in fields.get("body", ()):
        extended = _add_sequence_message(add.body.add(), child, depth + 1) or extended
    for child in fields.get("else_body", ()):
        extended = _add_sequence_message(add.else_body.add(), child, depth + 1) or extended
    return extended
from opensysml.runs import Recording, RecordedDocument, RunDistribution, RunsResult, self_check_result
from opensysml.check import check_result
from opensysml.engines import ENGINE_AUTO, EngineInfo, Standing
from opensysml.transport import (
    ENCODING_PROTOBUF,
    PROTOCOL_CONNECT,
    PROTOCOL_GRPC,
    ConnectClient,
    ServiceAddress,
    checked_encoding,
    checked_protocol,
    is_service_url,
    parse_service_url,
    read_root_certificates,
    warn_if_token_in_clear,
)
from opensysml.verdict import (
    AnalysisResult, CalcResult, CaseEvaluation, SweepRow, SweepTable, ToolDryRun, Validation,
    Verdict, VerificationVerdict,
    QUESTION_EVALUATE,
)


#: Port the service listens on when a caller names none.
DEFAULT_PORT = 50051

#: A required release not looked up yet, distinct from 'none required'.
_UNRESOLVED = object()

#: Address of an externally managed service to connect to, as ``host:port``.
#: Naming one here is the opt-in for a caller who cannot pass host and port.
SERVICE_ENV = 'OPENSYSML_SERVICE'

#: Bearer token every call carries, for a service that requires one; the same
#: variable names the token on the service's side.
TOKEN_ENV = 'OPENSYSML_GRPC_TOKEN'

#: Options of every channel this client opens: only identity compression, so
#: no service compresses a response, which grpcio can hand to the parser still
#: compressed; and no bound on a message's size, since a migrated project's
#: notation, report and images run to tens of megabytes where grpcio's default
#: stops at four.
CHANNEL_OPTIONS = (
    ('grpc.compression_enabled_algorithms_bitset', 1 << grpc.Compression.NoCompression),
    ('grpc.max_receive_message_length', -1),
    ('grpc.max_send_message_length', -1),
)

#: Seconds a private child is given to report the address it bound.
START_TIMEOUT = 2.5
# A configured child analyzes its library before announcing the listener.
USER_LIBRARY_START_TIMEOUT = 60.0

#: Seconds a private child is given to exit on its own before it is killed,
#: whether asked to stop or on its way out after closing stdout at startup.
STOP_TIMEOUT = 5.0
_PRIVATE_SERVICE_CREATION_FLAGS = getattr(subprocess, "CREATE_NO_WINDOW", 0)
_WINDOWS = os.name == "nt"
# What Popen.kill leaves behind: TerminateProcess ends a Windows child with
# exit code 1; everywhere else the child dies of SIGKILL.
_KILLED_CODE = 1 if _WINDOWS else -signal.SIGKILL
# A Windows child exiting with code 1 as the kill is sent cannot be told apart.
_WINDOWS_KILL_CAVEAT = " (or it exited with code 1 just then, which looks the same)"

#: Lines of a private child's stderr kept, so a failure to start can quote it.
_STDERR_LINES_KEPT = 20

#: Seconds a failed child's log is waited for, so an error can quote all of it.
STDERR_DRAIN_TIMEOUT = 0.5

#: Seconds a call may take when neither the connection nor the call says
#: otherwise: the Go client's default.
DEFAULT_CALL_TIMEOUT = 600.0

#: Stands for the connection's own deadline where None means no deadline.
_CONNECTION_TIMEOUT = object()


def _checked_timeout(timeout):
    """A deadline in seconds, or None for none; anything else is refused."""
    if timeout is None:
        return None
    if isinstance(timeout, bool) or not isinstance(timeout, (int, float)) or not 0 < timeout < float('inf'):
        raise ValueError(f"timeout must be a positive number of seconds or None, got {timeout!r}")
    return float(timeout)


class _DeadlineStub:
    """A service stub whose every call carries its connection's deadline.

    A call that names a timeout of its own keeps it.
    """

    def __init__(self, stub, deadline):
        self._stub = stub
        self._deadline = deadline

    def __getattr__(self, name):
        method = getattr(self._stub, name)
        deadline = self._deadline

        def call(request, timeout=_CONNECTION_TIMEOUT, **options):
            if timeout is _CONNECTION_TIMEOUT:
                timeout = deadline()
            return method(request, timeout=timeout, **options)

        return call


#: Private services this interpreter started, keyed by the release required of
#: them, each counting the connections holding it. One child per interpreter per
#: requirement: its connections share the parse cache they would otherwise each
#: pay for, and no other process can reach it, so none can stop it either.
_private_services: Dict[tuple[Optional[str], Optional[str]], '_PrivateService'] = {}

#: Held to start, join or release a private service, since connections of one
#: interpreter share them and may be opened and closed by different threads.
_private_services_lock = threading.RLock()


class _BearerToken(grpc.UnaryUnaryClientInterceptor,
                   grpc.UnaryStreamClientInterceptor,
                   grpc.StreamUnaryClientInterceptor,
                   grpc.StreamStreamClientInterceptor):
    """Adds ``authorization: Bearer TOKEN`` to every call of a channel."""

    def __init__(self, token):
        self._metadata = ('authorization', f'Bearer {token}')

    def _with_token(self, details):
        metadata = list(details.metadata or ()) + [self._metadata]
        return details._replace(metadata=metadata)

    def intercept_unary_unary(self, continuation, details, request):
        return continuation(self._with_token(details), request)

    def intercept_unary_stream(self, continuation, details, request):
        return continuation(self._with_token(details), request)

    def intercept_stream_unary(self, continuation, details, request_iterator):
        return continuation(self._with_token(details), request_iterator)

    def intercept_stream_stream(self, continuation, details, request_iterator):
        return continuation(self._with_token(details), request_iterator)


def open_channel(address, token=None, tls=False, root_certificates=None):
    """Open a gRPC channel to ``address`` with this client's options.

    Args:
        address (str): The service's ``host:port``
        token (str, optional): Bearer token every call carries
        tls (bool): Whether to speak TLS, verifying the service's certificate;
            otherwise the channel is cleartext
        root_certificates (bytes, optional): PEM certificates to trust in
            place of the system's roots, for a TLS channel

    Returns:
        grpc.Channel: The channel, to be closed by the caller

    Raises:
        ValueError: If root_certificates is empty
    """
    if tls:
        credentials = grpc.ssl_channel_credentials(
            root_certificates=read_root_certificates(root_certificates)
        )
        channel = grpc.secure_channel(address, credentials, options=CHANNEL_OPTIONS)
    else:
        channel = grpc.insecure_channel(address, options=CHANNEL_OPTIONS)
    if token:
        channel = grpc.intercept_channel(channel, _BearerToken(token))
    return channel


def split_target(host, port=None):
    """Split a ``host:port`` string written as the host into host and port.

    ``connect("localhost:50123")`` names an address, not a hostname, so it is
    read as one rather than building ``localhost:50123:50051`` and reporting the
    service unreachable at an address nobody asked for.

    Args:
        host (str): Hostname, or a ``host:port`` address
        port (int, optional): Port; None is no port given, so an address's own
            port stands and a plain hostname gets DEFAULT_PORT

    Returns:
        tuple[str, int]: The host and port to connect to

    Raises:
        ValueError: If the address's port is not a number, or disagrees with a
            port also given
    """
    if not isinstance(host, str) or ':' not in host:
        return host, DEFAULT_PORT if port is None else port

    # A bare IPv6 address has colons of its own; only a bracketed one, or a
    # single colon, names a port.
    if host.startswith('['):
        closing = host.find(']')
        if closing == -1 or not host[closing + 1:].startswith(':'):
            return host, DEFAULT_PORT if port is None else port
        name, written = host[:closing + 1], host[closing + 2:]
    elif host.count(':') > 1:
        return host, DEFAULT_PORT if port is None else port
    else:
        name, written = host.split(':', 1)

    if not written.isdigit():
        raise ValueError(
            f"host={host!r} names no port this client can read; pass "
            f"host and port separately, as connect({name!r}, <port>)"
        )
    embedded = int(written)
    if port is not None and port != embedded:
        raise ValueError(
            f"host={host!r} and port={port} name different ports; give the "
            f"port once"
        )
    return name, embedded


def _failure_of(message, failure_reason, diagnostics):
    """Build the error for a failure the service classified.

    The kind is read from the response's typed reason, so a wrong request and a
    condition that could not be evaluated are told apart without reading the
    message text.
    """
    if failure_reason == sysml_pb2.FAILURE_REASON_WRONG_KIND:
        return WrongKindError(message, diagnostics=diagnostics)
    return ExecutionError(message, diagnostics=diagnostics)


def _value_or_unsupported(pb_value, resolve_instance):
    """Read a wire value, standing an UnsupportedValueError in for one with no form."""
    try:
        return value_to_python(pb_value, resolve_instance)
    except UnsupportedValueError as exc:
        return exc


def _evaluations_of(response, resolve_instance):
    """Read the case evaluations of a response, empty for a service without them.

    An argument or result the wire format cannot represent is reported as an
    UnsupportedValueError in its place, so one such value does not discard the
    evaluation or the run it belongs to.
    """
    evaluations = []
    for pb in getattr(response, "evaluations", ()):
        arguments = [_value_or_unsupported(arg, resolve_instance) for arg in pb.arguments]
        result = None
        if not pb.error and pb.HasField("result"):
            result = _value_or_unsupported(pb.result, resolve_instance)
        evaluations.append(CaseEvaluation(
            pb.function_id, arguments, result=result, error=pb.error,
            selected=pb.selected, tied=pb.tied,
        ))
    return evaluations


def _explores(schedule):
    """Whether a schedule spelling names the exploring policy, options or not."""
    return bool(schedule) and (schedule == "explore" or schedule.startswith("explore:"))


def _explore_engine(engine):
    """Whether an engine selection is the explore engine, a synonym of the exploring schedule."""
    return engine == "explore"


def _engine_field(engine):
    """The engine field as sent: empty for auto, which every service reads as such."""
    if not engine or engine == ENGINE_AUTO:
        return ""
    return engine


def _question_field(question):
    """The question as sent: empty for evaluate, which every service reads as such."""
    if not question or question == QUESTION_EVALUATE:
        return ""
    return question


def _set_run_options(request, advance, seed):
    """Set the optional run fields a request carries only when given: proto3 presence tells
    the service an unset advance from a zero one."""
    if advance is not None:
        request.advance = float(advance)
    if seed is not None:
        request.seed = int(seed)


def _refuse_exploring(schedule, method):
    """Refuse an exploring schedule on a method answering one run's result."""
    if _explores(schedule):
        raise ValueError(
            f"schedule {schedule!r} answers with every outcome, not one run's "
            f"result: use {method}"
        )


def _require_exploring(schedule):
    """Refuse a schedule that would answer one run's result on a method reading outcomes."""
    if not _explores(schedule):
        raise ValueError(
            f"schedule {schedule!r} answers one run's result, not every outcome: "
            f"spell it 'explore' or 'explore:runs=<n>,depth=<d>'"
        )


def _check_search(properties, diverge, free_inputs, assume, witness, depth, states, unroll,
                  timeout, engine):
    """The CheckBehaviorRequest fields the search options of a check set."""
    return {
        "check_property": list(properties),
        "check_diverge": list(diverge),
        "check_input": list(free_inputs),
        "check_assume": list(assume),
        "check_witness": bool(witness),
        "check_depth": int(depth),
        "check_states": int(states),
        "check_unroll": int(unroll),
        "check_timeout": float(timeout),
        "engine": engine or "",
    }


def _verifications_of(response):
    """Read the body verdicts of a response, empty for a service without them."""
    return [
        VerificationVerdict(pb) for pb in getattr(response, "verification_verdicts", ())
    ]


def _verifications_for(verifications, pb_verdict):
    """The body verdicts of the requirement this verdict is about.

    A response answering several assertions carries the cases of every
    requirement it covers, so each verdict takes only its own; naming no
    requirement takes none rather than all of them.
    """
    requirement = getattr(pb_verdict, "requirement_id", "")
    if not requirement:
        return []
    return [v for v in verifications if v.requirement_id == requirement]


def _raise_wrong_kind(pb_verdict, diagnostics):
    """Raise when a verdict reports the named element is of another kind.

    Such a verdict is no answer about the model, so it is raised rather than
    returned as an undecided one; every other failure stays in verdict.error.
    """
    if pb_verdict.failure_reason == sysml_pb2.FAILURE_REASON_WRONG_KIND:
        raise WrongKindError(pb_verdict.error, diagnostics=diagnostics)


def named_target(host, port=None):
    """The externally managed service named by the caller or the environment.

    Naming an address is the opt-in to a service this client does not manage;
    with none named, a connection starts a private child of its own instead.

    Args:
        host (str): Hostname, ``host:port`` address, or ``http://`` or
            ``https://`` URL
        port (int, optional): Port, or None for none given

    Returns:
        tuple[str, int] or None: The host and port named, or None when the
            caller named neither an address nor $OPENSYSML_SERVICE

    Raises:
        ValueError: If the address is unreadable or disagrees with port
    """
    service = named_service(host, port)
    return None if service is None else (service.host, service.port)


def service_address(host, port=None):
    """The service a ``host:port`` address or an ``http``/``https`` URL names.

    Args:
        host (str): Hostname, ``host:port`` address, or ``http://`` or
            ``https://`` URL with no path
        port (int, optional): Port, or None for none given

    Returns:
        ServiceAddress: The service; anything but an ``https`` URL is cleartext

    Raises:
        ValueError: If the address is unreadable or disagrees with port
    """
    if is_service_url(host):
        return parse_service_url(host, port)
    name, number = split_target(host, port)
    if ":" in name and not name.startswith("["):
        name = f"[{name}]"
    return ServiceAddress('http', name, number)


def named_service(host, port=None):
    """The externally managed service named by the caller or the environment.

    Like :func:`named_target`, with the scheme an ``http`` or ``https`` URL names.

    Returns:
        ServiceAddress or None: The service named, or None when the caller
            named neither an address nor $OPENSYSML_SERVICE

    Raises:
        ValueError: If the address is unreadable or disagrees with port
    """
    if port is not None or host != 'localhost':
        return service_address(host, port)
    named = os.environ.get(SERVICE_ENV)
    if named:
        return service_address(named)
    return None


class _PrivateService:
    """A sysml-grpc child this interpreter started and only it can reach.

    It is given its port by the kernel, which it reports on stdout, and it holds
    the read end of a pipe whose write end this process keeps open and never
    writes to: however this process dies, the pipe closes, the child reads end of
    file and exits. Nothing about it is recorded outside this process, because
    nothing outside this process may use or stop it.
    """

    def __init__(self, process, binary_path, key, token=None):
        self.process = process
        self.binary_path = binary_path
        self.key = key
        self.token = token
        self.address = ''
        #: Connections in this process holding it; the last one released stops it.
        self.refs = 0
        #: Set in a child of fork(), which inherits no right to stop it.
        self.disowned = False
        self._stderr: Deque[str] = deque(maxlen=_STDERR_LINES_KEPT)
        #: Held to read or append the log, which one thread does while another reads.
        self._stderr_lock = threading.Lock()
        self._reported: 'queue.Queue[Optional[str]]' = queue.Queue(maxsize=1)
        #: Set at end of file on its stdout, which only its exit closes.
        self._ended = threading.Event()
        self._stderr_reader = self._start_reader(self._read_stderr)
        self._start_reader(self._read_address)

    def alive(self):
        """Whether the child is still there to be used.

        End of file on its stdout is the reliable answer: a wait can still find
        an exited child unreapable for an instant, and report it as running.

        Returns:
            bool: True while it runs
        """
        return not self._ended.is_set() and self.process.poll() is None

    @classmethod
    def start(cls, version, key, user_library_path=None):
        """Start a private child and wait for the address it bound.

        Args:
            version (str, optional): Release to start, as ensure_binary reads it
            key (str, optional): Release requirement it is held under

        Returns:
            _PrivateService: The started child, listening and reachable

        Raises:
            ConnectionError: If it does not report an address it is serving
        """
        binary_path = ensure_binary(version=version)
        if not os.path.exists(binary_path):
            raise ConnectionError(f"Binary not found after download: {binary_path}")
        # The child serves loopback for this process alone: the token meant for a
        # remote service must not become one the child demands.
        environment = os.environ.copy()
        environment.pop(TOKEN_ENV, None)
        # Only the path selected for this child's reuse key may load a library.
        environment.pop("OPENSYSML_USER_LIBRARY_PATH", None)
        token = secrets.token_urlsafe(32) if user_library_path is not None else None
        if token is not None:
            environment[TOKEN_ENV] = token
        command = [binary_path, '-port', '0', '-health-port', '0',
                   '-report-address', '-exit-with-parent']
        if user_library_path is not None:
            command.extend(['--user-library-path', os.fspath(user_library_path)])
        process = subprocess.Popen(
            command,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            start_new_session=True,
            env=environment,
            # Its pipes need no console; a client without one (pythonw, a GUI) would open a window.
            creationflags=_PRIVATE_SERVICE_CREATION_FLAGS,
        )
        service = cls(process, binary_path, key, token)
        try:
            service.address = service._await_address(USER_LIBRARY_START_TIMEOUT if user_library_path else START_TIMEOUT)
        except BaseException:
            service.stop()
            raise
        return service

    def stop(self):
        """Stop the child, unless a fork() left this process no right to.

        Closing the pipe would end it on its own; it is asked to stop as well so
        a connection closed in a long-lived process does not wait on the read.
        Only this Popen's own child is ever signalled, so no pid the operating
        system has since reused can be.
        """
        if self.disowned:
            return
        self._close_pipe()
        if self.process.poll() is None:
            self.process.terminate()
        try:
            self.process.wait(timeout=STOP_TIMEOUT)
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait()

    def disown(self):
        """Give up a service inherited by a child of fork().

        The child closes its copy of the write end, so the service still dies
        with the process that started it, and never signals a process it did not
        start itself.
        """
        self.disowned = True
        self._close_pipe()

    def _close_pipe(self):
        """Close the write end whose end of file ends the child."""
        if self.process.stdin is None:
            return
        try:
            self.process.stdin.close()
        except OSError:
            pass

    def _await_address(self, timeout):
        """The address the child reports once its listener is bound.

        Returns:
            str: The ``host:port`` to dial

        Raises:
            ConnectionError: If it exits, or reports nothing within the startup timeout
        """
        try:
            reported = self._reported.get(timeout=timeout)
        except queue.Empty:
            raise ConnectionError(
                f"{self.binary_path} did not report a listening address within "
                f"{timeout}s{self._stderr_tail()}"
            )
        if reported is None:
            raise ConnectionError(
                f"{self.binary_path} {self._ending()}{self._stderr_tail()}"
            )
        return reported

    def _ending(self):
        """How a child that closed stdout without an address ended.

        Its exit is the evidence of why it failed, so it is waited for: end of
        file arrives before the exit is reapable, and a loaded machine can hold
        the exit back for a while. One still running after STOP_TIMEOUT is
        killed, and reported as killed rather than as having exited.

        Returns:
            str: What became of the child, for the error that quotes it
        """
        try:
            code = self.process.wait(timeout=STOP_TIMEOUT)
        except subprocess.TimeoutExpired:
            code = self._kill()
            if code is None:
                return (
                    f"closed stdout without serving an address and was still "
                    f"running {STOP_TIMEOUT:g}s later, so it was killed"
                    + (_WINDOWS_KILL_CAVEAT if _WINDOWS else "")
                )
        if code < 0:
            return f"ended with signal {-code} without serving an address"
        return f"exited with code {code} without serving an address"

    def _kill(self):
        """Kill the child; None when that ended it, else the exit it chose itself.

        A child that ended between the wait and the kill keeps its own status:
        the kill reaches a zombie and changes nothing.

        Returns:
            Optional[int]: The child's own exit code or signal, None for a kill
        """
        code = self.process.poll()
        if code is not None:
            return code
        self.process.kill()
        code = self.process.wait()
        return None if code == _KILLED_CODE else code

    def _read_address(self):
        """Report the address line, then keep stdout drained.

        A child that exits without reporting closes stdout, which reads as end
        of file: the wait ends on the exit rather than on the timeout.
        """
        line = self.process.stdout.readline().decode('utf-8', 'replace').strip()
        self._reported.put(line or None)
        # Discard the rest of stdout until end of file, keeping nothing.
        deque(self.process.stdout, maxlen=0)
        self._ended.set()

    def _read_stderr(self):
        """Keep the last lines of the child's log, and its stderr drained.

        An undrained pipe fills and blocks the service in a write, so its log is
        read for as long as it runs whether or not anything asks for it.
        """
        for line in self.process.stderr:
            with self._stderr_lock:
                self._stderr.append(line.decode('utf-8', 'replace').rstrip())

    def _start_reader(self, target):
        """Read one of the child's pipes in a thread that cannot outlive exit."""
        thread = threading.Thread(target=target, daemon=True)
        thread.start()
        return thread

    def _stderr_tail(self):
        """What the child last logged, for an error that must explain itself.

        A child that failed has closed stderr, so its reader is given a moment to
        finish: the log is quoted whole rather than as far as it had been read.
        """
        self._stderr_reader.join(timeout=STDERR_DRAIN_TIMEOUT)
        with self._stderr_lock:
            logged = list(self._stderr)
        if not logged:
            return ""
        return "; it logged: " + " | ".join(logged)


def _join_private_service(version, required_release, user_library_path=None):
    """Hold this interpreter's private service for a release requirement.

    One is started when there is none, or when the last one died: a service that
    crashed is replaced rather than reported, since nothing outside this process
    could have been using it.

    Args:
        version (str, optional): Release to start, as ensure_binary reads it
        required_release (str, optional): Release required of it, which services
            are keyed by, so a connection never joins one of another release
        user_library_path (str, optional): User library passed to the child;
            services with different library paths are kept separate

    Returns:
        _PrivateService: A running child with a reference taken on it, which the
            caller releases exactly once
    """
    service_key = (required_release, user_library_path)
    with _private_services_lock:
        service = _private_services.get(service_key)
        if service is None or not service.alive():
            service = _PrivateService.start(version, service_key, user_library_path)
            _private_services[service_key] = service
        service.refs += 1
        return service


def _release_private_service(service):
    """Give back one reference on a private service, stopping it at the last."""
    with _private_services_lock:
        service.refs -= 1
        if service.refs > 0:
            return
        if _private_services.get(service.key) is service:
            del _private_services[service.key]
    service.stop()


def _disown_private_services():
    """Give up, in a child of fork(), the services its parent started.

    The child inherits copies of the pipes but no ownership: it closes them, so
    each service still dies with the process that started it, and starts one of
    its own if it goes on to connect.
    """
    for service in _private_services.values():
        service.disown()
    _private_services.clear()
    _private_services_lock.release()


if hasattr(os, 'register_at_fork'):
    # The lock is taken across the fork, so a child never inherits it held by a
    # thread that does not exist there, mid-change.
    os.register_at_fork(
        before=_private_services_lock.acquire,
        after_in_parent=_private_services_lock.release,
        after_in_child=_disown_private_services,
    )


# The order capabilities are reported in when the service refuses an edit request.
_EDIT_CAPABILITY_ORDER = (
    CAPABILITY_APPLY_EDITS,
    CAPABILITY_AUTHORING,
    CAPABILITY_CONNECTION_AUTHORING,
    CAPABILITY_SATISFY_AUTHORING,
    CAPABILITY_REQUIREMENT_CONSTRAINT_AUTHORING,
    CAPABILITY_TRANSITION_AUTHORING,
    CAPABILITY_VERIFICATION_OBJECTIVE_AUTHORING,
    CAPABILITY_METADATA_AUTHORING,
    CAPABILITY_METADATA_PREFIX_AUTHORING,
    CAPABILITY_SEQUENCE_AUTHORING,
    CAPABILITY_ACTION_BODY_STATEMENT_AUTHORING,
    CAPABILITY_IMPORT_AUTHORING,
    CAPABILITY_DOCUMENTATION_AUTHORING,
    CAPABILITY_COMMENT_AUTHORING,
    CAPABILITY_MEMBER_MODIFIERS,
    CAPABILITY_IMPLICIT_PARAMETERS,
    CAPABILITY_CONSTRAINT_BODY_AUTHORING,
    CAPABILITY_STATE_ACTION_AUTHORING,
)

# Capabilities an edit request needs as a whole, checked once every operation is read.
_EDIT_CAPABILITIES_CHECKED_LAST = (
    CAPABILITY_ACTION_BODY_STATEMENT_AUTHORING,
    CAPABILITY_MEMBER_MODIFIERS,
    CAPABILITY_IMPLICIT_PARAMETERS,
)

_ASSERTED_CONSTRAINT_KINDS = ("assert", "assert not", "assert constraint", "assert not constraint")
_STATE_ACTION_KINDS = ("exhibit state", "exhibit", "entry action", "do action", "exit action")


def _all_text(values):
    return all(isinstance(value, str) for value in values)


class _EditRequestBuilder:
    """Translates the edit tuples :class:`~opensysml.edit.Editor` collects into an
    ``ApplyEditsRequest``, requiring of the service each capability an operation needs
    as it is read and remembering which were requested."""

    def __init__(self, info, request):
        self._info = info
        self._request = request
        self._requested = {CAPABILITY_APPLY_EDITS}

    def add(self, operation_data):
        operation = self._request.operations.add()
        kind = operation_data[0]
        handler = self._HANDLERS.get(kind)
        if handler is None:
            raise ValueError(
                f"unknown edit operation {kind!r}: expected set_value, rename, "
                f"add_member, add_connection, add_satisfy, "
                f"add_requirement_constraint, add_transition, add_verify, add_metadata, "
                f"add_metadata_prefix, add_sequence, add_import, "
                f"add_documentation, add_comment, add_note, delete or move"
            )
        handler(self, operation, operation_data)

    def finish(self):
        """Checks the capabilities judged over the whole request and lists every one requested."""
        for capability in _EDIT_CAPABILITIES_CHECKED_LAST:
            if capability in self._requested:
                self._require(capability)
        return [c for c in _EDIT_CAPABILITY_ORDER if c in self._requested]

    def _require(self, *capabilities):
        for capability in capabilities:
            require(self._info, capability, upgrade_remedy(capability))
            self._requested.add(capability)

    def _note(self, capability, needed=True):
        if needed:
            self._requested.add(capability)

    def _set_value(self, operation, operation_data):
        _, target, text = operation_data
        operation.set_value.target = target
        operation.set_value.value = text

    def _rename(self, operation, operation_data):
        _, target, text = operation_data
        operation.rename.target = target
        operation.rename.new_name = text

    def _add_member(self, operation, operation_data):
        if len(operation_data) not in (8, 12, 13, 14, 15):
            raise ValueError(
                "malformed add_member operation: expected 8, 12, 13, 14 or 15 fields"
            )
        _, owner, member_kind, name, type_name, multiplicity, value, specializes = operation_data[:8]
        modifiers = operation_data[8:12] if len(operation_data) >= 12 else ()
        metadata, body_expression, doc = _member_extras(operation_data[12:])
        self._require(CAPABILITY_AUTHORING)
        self._note(CAPABILITY_IMPLICIT_PARAMETERS, member_kind == "")
        if member_kind == "objective" and not name:
            self._require(CAPABILITY_VERIFICATION_OBJECTIVE_AUTHORING)
        add = operation.add_member
        add.owner, add.kind, add.name = owner, member_kind, name
        add.type, add.multiplicity, add.value = type_name, multiplicity, value
        add.specializes.extend(specializes)
        if doc:
            self._require(CAPABILITY_DOCUMENTATION_AUTHORING)
            add.doc = doc
        if modifiers:
            self._member_modifiers(add, member_kind, modifiers)
        if not isinstance(metadata, (list, tuple)) or not _all_text(metadata):
            raise ValueError(
                "malformed add_member metadata: expected a sequence of notation strings"
            )
        add.metadata_prefixes.extend(metadata)
        if metadata:
            self._require(CAPABILITY_METADATA_AUTHORING)
        add.body_expression = body_expression
        if body_expression or member_kind in _ASSERTED_CONSTRAINT_KINDS:
            self._require(CAPABILITY_CONSTRAINT_BODY_AUTHORING)
        if member_kind in _STATE_ACTION_KINDS:
            self._require(CAPABILITY_STATE_ACTION_AUTHORING)

    def _member_modifiers(self, add, member_kind, modifiers):
        abstract, redefines, default, direction = modifiers[:4]
        if not isinstance(abstract, bool) or not isinstance(default, bool):
            raise ValueError(
                "malformed add_member modifiers: abstract and default must be bool"
            )
        if isinstance(redefines, str) or not _all_text(redefines):
            raise ValueError(
                "malformed add_member modifiers: redefines must be a sequence"
            )
        if not isinstance(direction, str):
            raise ValueError(
                "malformed add_member modifiers: direction must be notation text"
            )
        add.is_abstract = abstract
        add.redefines.extend(redefines)
        add.is_default = default
        add.direction = direction
        self._note(
            CAPABILITY_MEMBER_MODIFIERS,
            abstract or bool(redefines) or default or bool(direction)
            or member_kind in ("ref", "return"),
        )

    def _add_connection(self, operation, operation_data):
        if len(operation_data) != 7:
            raise ValueError(
                "malformed add_connection operation: expected 7 fields"
            )
        _, owner, connection_kind, from_end, to_end, name, type_name = operation_data
        self._require(CAPABILITY_AUTHORING, CAPABILITY_CONNECTION_AUTHORING)
        add = operation.add_connection
        add.owner, add.kind = owner, connection_kind
        add.from_end, add.to_end = from_end, to_end
        add.name, add.type = name, type_name

    def _add_satisfy(self, operation, operation_data):
        if len(operation_data) != 6:
            raise ValueError("malformed add_satisfy operation: expected 6 fields")
        _, owner, requirement, satisfying_feature, asserted, negated = operation_data
        if not isinstance(asserted, bool) or not isinstance(negated, bool):
            raise ValueError("malformed add_satisfy operation: asserted and negated must be bool")
        self._require(CAPABILITY_AUTHORING, CAPABILITY_SATISFY_AUTHORING)
        add = operation.add_satisfy
        add.owner, add.requirement = owner, requirement
        add.satisfying_feature = satisfying_feature
        add.is_asserted, add.is_negated = asserted, negated

    def _add_requirement_constraint(self, operation, operation_data):
        if len(operation_data) != 5:
            raise ValueError(
                "malformed add_requirement_constraint operation: expected 5 fields"
            )
        _, owner, constraint_kind, expression, name = operation_data
        self._require(CAPABILITY_AUTHORING, CAPABILITY_REQUIREMENT_CONSTRAINT_AUTHORING)
        add = operation.add_requirement_constraint
        add.owner, add.kind = owner, constraint_kind
        add.expression, add.name = expression, name

    def _add_transition(self, operation, operation_data):
        if len(operation_data) != 9:
            raise ValueError("malformed add_transition operation: expected 9 fields")
        (
            _, owner, name, source, target, trigger, guard, effect, initial
        ) = operation_data
        if not _all_text((owner, name, source, target, trigger, guard, effect)) \
                or not isinstance(initial, bool):
            raise ValueError("malformed add_transition operation: text fields and initial must be valid")
        self._require(CAPABILITY_AUTHORING, CAPABILITY_TRANSITION_AUTHORING)
        add = operation.add_transition
        add.owner, add.name, add.source, add.target = owner, name, source, target
        add.trigger, add.guard, add.effect = trigger, guard, effect
        add.initial = initial

    def _add_verify(self, operation, operation_data):
        if len(operation_data) != 3:
            raise ValueError("malformed add_verify operation: expected 3 fields")
        _, owner, requirement = operation_data
        if not isinstance(owner, str) or not isinstance(requirement, str):
            raise ValueError("malformed add_verify operation: fields must be notation text")
        self._require(CAPABILITY_AUTHORING, CAPABILITY_VERIFICATION_OBJECTIVE_AUTHORING)
        operation.add_verify.owner = owner
        operation.add_verify.requirement = requirement

    def _add_metadata(self, operation, operation_data):
        if len(operation_data) != 7:
            raise ValueError("malformed add_metadata operation: expected 7 fields")
        _, owner, metadata_type, name, about, values, shorthand = operation_data
        if not _all_text((owner, metadata_type, name)):
            raise ValueError("malformed add_metadata operation: text fields must be strings")
        if not isinstance(shorthand, bool):
            raise ValueError("malformed add_metadata operation: shorthand must be bool")
        if not isinstance(about, (list, tuple)) or not _all_text(about):
            raise ValueError("malformed add_metadata operation: about must be notation strings")
        if isinstance(values, str) or not isinstance(values, (list, tuple)):
            raise ValueError("malformed add_metadata operation: values must be feature-value pairs")
        self._require(CAPABILITY_AUTHORING, CAPABILITY_METADATA_AUTHORING)
        add = operation.add_metadata
        add.owner, add.metadata_type, add.name = owner, metadata_type, name
        add.about.extend(about)
        add.shorthand = shorthand
        for index, pair in enumerate(values):
            if not isinstance(pair, (tuple, list)) or len(pair) != 2 or not _all_text(pair):
                raise ValueError(
                    f"malformed add_metadata operation: values[{index}] must be a pair of strings"
                )
            binding = add.values.add()
            binding.feature, binding.value = pair

    def _add_metadata_prefix(self, operation, operation_data):
        if len(operation_data) != 3:
            raise ValueError(
                "malformed add_metadata_prefix operation: expected 3 fields"
            )
        _, target, metadata_type = operation_data
        if not isinstance(target, str) or not isinstance(metadata_type, str):
            raise ValueError(
                "malformed add_metadata_prefix operation: fields must be notation text"
            )
        self._require(CAPABILITY_AUTHORING, CAPABILITY_METADATA_PREFIX_AUTHORING)
        operation.add_metadata_prefix.target = target
        operation.add_metadata_prefix.metadata_type = metadata_type

    def _add_sequence(self, operation, operation_data):
        if not isinstance(operation_data, (tuple, list)) or len(operation_data) not in (8, 9):
            raise ValueError(
                "malformed add_sequence operation: expected 8 or 9 fields"
            )
        self._require(CAPABILITY_AUTHORING, CAPABILITY_SEQUENCE_AUTHORING)
        self._note(
            CAPABILITY_ACTION_BODY_STATEMENT_AUTHORING,
            _add_sequence_message(operation.add_sequence, operation_data),
        )

    def _add_import(self, operation, operation_data):
        if len(operation_data) != 7:
            raise ValueError("malformed add_import operation: expected 7 fields")
        (
            _, owner, visibility, target, recursive, import_all, filters
        ) = operation_data
        if not _all_text((owner, visibility, target)) or not isinstance(recursive, bool) or \
                not isinstance(import_all, bool) or \
                not isinstance(filters, tuple) or \
                not _all_text(filters):
            raise ValueError("malformed add_import operation: text fields, recursive, import_all and filters must be valid")
        self._require(CAPABILITY_AUTHORING, CAPABILITY_IMPORT_AUTHORING)
        add = operation.add_import
        add.owner, add.visibility, add.target = owner, visibility, target
        add.is_recursive, add.is_import_all = recursive, import_all
        add.filters.extend(filters)

    def _add_documentation(self, operation, operation_data):
        if len(operation_data) != 6:
            raise ValueError("malformed add_documentation operation: expected 6 fields")
        _, target, body, name, locale, replace = operation_data
        if not _all_text((target, body, name, locale)) or not isinstance(replace, bool):
            raise ValueError(
                "malformed add_documentation operation: text fields and replace must be valid"
            )
        self._require(CAPABILITY_AUTHORING, CAPABILITY_DOCUMENTATION_AUTHORING)
        add = operation.add_documentation
        add.target, add.body, add.name, add.locale = target, body, name, locale
        add.replace = replace

    def _add_comment(self, operation, operation_data):
        if len(operation_data) != 6:
            raise ValueError("malformed add_comment operation: expected 6 fields")
        _, owner, body, name, about, locale = operation_data
        about = list(about) if isinstance(about, (list, tuple)) else None
        if not _all_text((owner, body, name, locale)) or about is None or not _all_text(about):
            raise ValueError(
                "malformed add_comment operation: text fields and about must be valid"
            )
        self._require(CAPABILITY_AUTHORING, CAPABILITY_COMMENT_AUTHORING)
        add = operation.add_comment
        add.owner, add.body, add.name, add.locale = owner, body, name, locale
        add.about.extend(about)

    def _add_note(self, operation, operation_data):
        if len(operation_data) != 3 or not _all_text(operation_data[1:]):
            raise ValueError("malformed add_note operation: expected target and text")
        _, target, text = operation_data
        self._require(CAPABILITY_AUTHORING, CAPABILITY_COMMENT_AUTHORING)
        operation.add_note.target, operation.add_note.text = target, text

    def _delete(self, operation, operation_data):
        if len(operation_data) != 3 or not isinstance(operation_data[2], bool):
            raise ValueError(
                "malformed delete operation: expected target and bool cascade"
            )
        _, target, cascade = operation_data
        self._require(CAPABILITY_AUTHORING)
        operation.delete.target, operation.delete.cascade = target, cascade

    def _move(self, operation, operation_data):
        if len(operation_data) != 3:
            raise ValueError(
                "malformed move operation: expected target and owner"
            )
        _, target, owner = operation_data
        self._require(CAPABILITY_AUTHORING)
        operation.move.target, operation.move.owner = target, owner

    _HANDLERS = {
        'set_value': _set_value,
        'rename': _rename,
        'add_member': _add_member,
        'add_connection': _add_connection,
        'add_satisfy': _add_satisfy,
        'add_requirement_constraint': _add_requirement_constraint,
        'add_transition': _add_transition,
        'add_verify': _add_verify,
        'add_metadata': _add_metadata,
        'add_metadata_prefix': _add_metadata_prefix,
        'add_sequence': _add_sequence,
        'add_import': _add_import,
        'add_documentation': _add_documentation,
        'add_comment': _add_comment,
        'add_note': _add_note,
        'delete': _delete,
        'move': _move,
    }


def _member_extras(extra):
    """Reads the fields past an add-member tuple's modifiers: metadata prefixes,
    a constraint body expression and documentation, the first two optional."""
    metadata = ()
    body_expression = ""
    doc = ""
    if extra:
        if isinstance(extra[0], str):
            body_expression = extra[0]
            if len(extra) == 2:
                doc = extra[1]
        else:
            metadata = extra[0]
            if len(extra) > 1:
                body_expression = extra[1]
            if len(extra) > 2:
                doc = extra[2]
    if not isinstance(body_expression, str):
        raise ValueError(
            "malformed add_member operation: expression must be notation text"
        )
    if not isinstance(doc, str):
        raise ValueError("malformed add_member operation: doc must be text")
    return metadata, body_expression, doc


class Connection:
    """Manages connection to sysml-grpc service.

    Unless an address is named, a connection joins this interpreter's private
    service, starting it if there is none: a child on a port the kernel chose,
    which no other process can reach and which dies with this one.

    Attributes:
        host (str): Service hostname
        port (int): Service port
    """
    
    def __init__(self, host='localhost', port=None, auto_start=True,
                 version=None, require_capabilities=None, token=None,
                 timeout=DEFAULT_CALL_TIMEOUT, user_library_path=None,
                 protocol=PROTOCOL_GRPC, encoding=ENCODING_PROTOBUF,
                 root_certificates=None, *, wasm=None):
        """Initialize connection to sysml-grpc service.
        
        Args:
            host (str): Hostname of an externally managed service, a
                ``host:port`` address naming one (cleartext), or an
                ``http://host:port`` or ``https://host:port`` URL with no path;
                ``https`` speaks TLS and verifies the service's certificate.
                Naming any is the opt-in to a service this client does not
                manage; left unnamed, and with $OPENSYSML_SERVICE unset, the
                connection starts a private child instead (default: 'localhost')
            port (int, optional): Port of an externally managed service. None
                names none, so a private child is used unless host names an
                address; auto_start=False without either means the standard port
            auto_start (bool): If True, start a private child when no address is
                named. If False, connect to the address named, or to the
                standard port, and start nothing (default: True)
            version (str, optional): Release tag the service must report, or
                'latest'. Defaults to $OPENSYSML_GRPC_VERSION for service
                compatibility checks; without either, any release is accepted.
                Binary resolution separately defaults to the release this client
                was built against. Private children are held per requirement,
                so a connection never joins one of another release. An externally
                managed service that is not listening yet is checked at the first
                call instead.
            require_capabilities (iterable, optional): Capability names the
                service must report, checked once at connect time rather than
                when the first call needing one is made
            token (str, optional): Bearer token every call carries, for a
                service that requires one (one serving an address other
                machines reach). Defaults to $OPENSYSML_GRPC_TOKEN. A private
                child with a user library uses its own generated token.
            timeout (float, optional): Seconds any one call may take, the
                handshake made here included, before it is cancelled and
                raises ServiceTimeoutError (default: DEFAULT_CALL_TIMEOUT, ten
                minutes). None sets no deadline. call_timeout() overrides it
                for the calls of a block
            user_library_path (str or os.PathLike, optional): Directory passed
                to a private child as ``--user-library-path``; unavailable for
                externally managed services
            protocol (str): ``'grpc'`` (default) for gRPC over HTTP/2, or
                ``'connect'`` for the Connect protocol, one HTTP/1.1 POST per
                call, which HTTP proxies and load balancers that do not carry
                gRPC forward. The connection speaks it alone and never retries
                a failed call over the other
            encoding (str): ``'protobuf'`` (default) or ``'json'`` message
                bodies; JSON needs protocol='connect' and costs the service
                several times the CPU on large answers
            root_certificates (bytes, str or os.PathLike, optional): PEM
                certificates to trust for an ``https`` service, or the path of
                a file holding them, in place of the system's roots (for a
                service whose certificate a private authority issued)
            wasm (str, os.PathLike or bytes, optional): A ``wasip1`` build of
                ``sysml-wasm`` to run in this process instead of reaching a
                service, as :func:`opensysml.connect_wasm` does; it names no
                service, token, user library, protocol, encoding or root
                certificates, and version is checked against what the module
                reports

        Raises:
            ValueError: If host names a port that is unreadable or disagrees
                with port, timeout is not a positive number or None, protocol
                or encoding is unknown, encoding='json' is asked of gRPC,
                root_certificates is empty or is given for a service that is
                not ``https``, or wasm is given with a service, token, user
                library, protocol, encoding or root certificates
            ServiceTimeoutError: If the service does not answer the handshake
                within timeout
            ConnectionError: If a private child cannot be started
            AuthenticationError: If the service wants a token this connection
                does not carry, or carries wrong
            StaleServiceError: If the service reached is another release
            MissingCapabilityError: If the service lacks a required capability
        """
        self._timeout = _checked_timeout(timeout)
        self.protocol = checked_protocol(protocol)
        self.encoding = checked_encoding(encoding, self.protocol)
        self._root_certificates = read_root_certificates(root_certificates)
        #: The deadline call_timeout() set for the calling thread, if it set one.
        self._timeout_override = threading.local()
        #: Held while the connection moves to a replacement private service.
        self._service_lock = threading.RLock()
        self._service_lock_pid = os.getpid()
        self._cleaned_up = False
        #: Set while a replacement has yet to pass the handshake.
        self._handshake_owed = False
        #: Counts the private services replaced; an Instance carries the count it was made at.
        self._service_generation = 0
        #: Marks the thread making that handshake, whose calls go through.
        self._in_handshake = threading.local()
        self._server_info = None
        self._channel = None
        #: The private child this connection holds, or None for one it does not manage.
        self._private = None
        #: The sysml-wasm module run in this process in place of a service, if any.
        self._wasm = wasm
        if wasm is not None and (host != 'localhost' or port is not None or token is not None
                                 or user_library_path is not None
                                 or self.protocol != PROTOCOL_GRPC
                                 or self.encoding != ENCODING_PROTOBUF
                                 or self._root_certificates is not None):
            raise ValueError(
                "wasm= runs the engine in this process, so the connection names no "
                "service, token, user library, protocol, encoding or root certificates"
            )
        # The environment names a service's release, address and library, not a module's.
        in_service = wasm is None
        self._version = version or (
            os.environ.get('OPENSYSML_GRPC_VERSION') if in_service else None) or None
        self._required_capabilities = frozenset(require_capabilities or ())
        named = named_service(host, port) if in_service else None
        configured_library_path = user_library_path
        if configured_library_path is None and in_service and named is None and auto_start:
            configured_library_path = os.environ.get("OPENSYSML_USER_LIBRARY_PATH")
        self._user_library_path = (
            os.path.abspath(os.fspath(configured_library_path))
            if configured_library_path else None
        )
        self._resolved_release = _UNRESOLVED
        self._token = token
        if token is None and in_service:
            self._token = os.environ.get(TOKEN_ENV) or None
        # An externally managed service that was not listening yet is checked at
        # the first handshake, so connecting stays free of eager I/O.
        self._check_release_on_handshake = False

        if self._user_library_path is not None and (named is not None or not auto_start):
            raise ValueError(
                "user_library_path applies only when this connection starts a private service"
            )
        if self._root_certificates is not None and (named is None or not named.secure):
            raise ValueError(
                "root_certificates applies only to an https service; name one as "
                "https://host:port"
            )
        if wasm is not None:
            self.host = self.port = self._service_address = None
            self._address = module_label(wasm)
            self._origin = f"sysml-wasm module {self._address} (run in this process)"
        elif named is None and auto_start:
            self._ensure_service()
        else:
            self._service_address = (
                named if named is not None else ServiceAddress('http', host, DEFAULT_PORT)
            )
            self.host, self.port = self._service_address.host, self._service_address.port
            self._address = self._service_address.target
            # Provenance of the service, so an error can name the binary at fault.
            self._origin = (
                f"service at {self.url} (not started by this client)"
            )
            warn_if_token_in_clear(self._service_address, self._token)

        try:
            self._open()
            if self._private is None and self._wasm is None:
                self._check_managed_service_release()
            self._handshake()
        except BaseException:
            # A refused connection is never returned, so nothing else can
            # release its channel or the reference it took on the service.
            self.close()
            raise
    
    @property
    def url(self):
        """The service's base URL: ``http://host:port`` or ``https://host:port``, or
        None for a module run in this process."""
        return self._service_address.url if self._service_address is not None else None

    def _open_transport(self):
        """A new channel to the service, and the stub calling it over that channel.

        Returns:
            tuple: The channel, to be closed by the caller, and the stub
        """
        if self.protocol == PROTOCOL_CONNECT:
            client = ConnectClient(
                self._service_address, self._token, self.encoding, self._root_certificates
            )
            return client, client
        if self._service_address.secure:
            channel = open_channel(
                self._address, self._token, tls=True,
                root_certificates=self._root_certificates,
            )
        else:
            channel = open_channel(self._address, self._token)
        return channel, sysml_pb2_grpc.SysMLServiceStub(channel)

    def _open(self):
        """Open the channel to the address this connection now has, or start its module."""
        if self._wasm is not None:
            self._channel = WasmChannel(self._wasm)
            stub = sysml_pb2_grpc.SysMLServiceStub(self._channel)
        else:
            self._channel, stub = self._open_transport()
        self._service = _DeadlineStub(stub, self._call_deadline)
        self._server_info = None

    def _handshake(self):
        """Check what the service reports against what this connection requires."""
        if self._private is not None or self._wasm is not None:
            # The handshake is also the child's readiness check: it answers
            # once it serves the address it reported binding.
            self._raise_if_release_mismatch(self.server_info())
        for capability in sorted(self._required_capabilities):
            require(self.server_info(), capability, upgrade_remedy(capability))

    def _call_deadline(self):
        """Seconds the calling thread's next call may take, or None for no deadline."""
        return getattr(self._timeout_override, 'seconds', self._timeout)

    @contextmanager
    def call_timeout(self, timeout):
        """Give the calls of a block a deadline of their own.

        Every call the calling thread makes on this connection inside the
        block, through the connection or through a model or symbol it loaded,
        takes this deadline in place of the connection's; other threads keep
        theirs. A long run on purpose (a sweep, a batch of runs, a check with a
        budget of its own) is given a longer one this way::

            with connection.call_timeout(3600):
                table = connection.run_sweep(...)

        Args:
            timeout (float, optional): Seconds each call may take, or None for
                no deadline

        Raises:
            ValueError: If timeout is not a positive number or None
        """
        override = self._timeout_override
        had, before = hasattr(override, 'seconds'), getattr(override, 'seconds', None)
        override.seconds = _checked_timeout(timeout)
        try:
            yield self
        finally:
            if had:
                override.seconds = before
            else:
                del override.seconds

    def restart_service(self):
        """Stop the private service this connection holds and start a new one.

        The way out of a private service that is alive but does not answer,
        after a call on it timed out. The service is shared by every connection
        of this process that requires the same release and user library: their
        calls in flight fail with ConnectionError, and each moves to the new
        service at its next call. The new service holds none of the models the
        old one had loaded, so a call on one of those raises ModelNotFoundError:
        load it again.

        Raises:
            ConnectionError: If this connection holds no private service (it
                was closed, or names a service it does not manage), or the new
                one cannot be started
            ServiceTimeoutError: If another thread was still replacing the
                service at the calling thread's deadline
        """
        service = self._private
        if service is None:
            raise ConnectionError(
                "restart_service() restarts the private service a connection started, "
                f"and this one holds none: the {self._origin} is not this client's to stop"
                if not self._cleaned_up else
                "restart_service() needs an open connection, and this one is closed"
            )
        if service.disowned:
            raise ConnectionError(
                "restart_service() restarts the private service this process started, "
                f"and the {self._origin} was inherited across fork(): it is the "
                "parent's to stop"
            )
        with self._replacing():
            if self._private is not service:
                # Another thread replaced it while this one waited, or closed the connection.
                return
            with _private_services_lock:
                if _private_services.get(service.key) is service:
                    del _private_services[service.key]
            service.stop()
            self._follow_private_service()

    def _replacement_lock(self):
        """The lock this connection moves to a replacement service under.

        Made anew in a child of fork(), where the thread that held it may not exist.
        """
        with _private_services_lock:
            if self._service_lock_pid != os.getpid():
                self._service_lock, self._service_lock_pid = threading.RLock(), os.getpid()
            return self._service_lock

    @contextmanager
    def _replacing(self):
        """Hold the replacement lock, waiting for it no longer than a call may take.

        Raises:
            ServiceTimeoutError: If another thread held it for the calling thread's deadline
        """
        lock, deadline = self._replacement_lock(), self._call_deadline()
        if not lock.acquire(timeout=-1 if deadline is None else deadline):
            raise ServiceTimeoutError(
                f"the {self._origin} was still being replaced by another thread after "
                f"{deadline:g}s, the deadline of this call",
                grpc.StatusCode.DEADLINE_EXCEEDED,
            )
        try:
            yield
        finally:
            lock.release()

    def _follow_private_service(self):
        """Move to the replacement of a private service that has exited.

        A connection that kept the address of a dead child would fail every
        call from then on. The replacement is the one a new connection would
        join, and it has loaded none of the dead one's models. No call reaches
        it before it has passed the handshake.

        Raises:
            ConnectionError: If a replacement cannot be started
            ServiceTimeoutError: If another thread was still making the move at
                the calling thread's deadline
        """
        if getattr(self._in_handshake, 'now', False):
            return
        if not self._handshake_owed and not self._lost_private_service():
            return
        with self._replacing():
            if self._lost_private_service() and not self._replace_private_service():
                return
            if self._handshake_owed:
                self._in_handshake.now = True
                try:
                    self._handshake()
                finally:
                    del self._in_handshake.now
                self._handshake_owed = False

    def _replace_private_service(self):
        """Swap the dead private service for the one a new connection would join.

        Returns:
            bool: False when the connection was closed meanwhile, and holds nothing
        """
        # Owed from before the swap, so no other thread calls the replacement unchecked.
        self._handshake_owed = True
        replacement = _join_private_service(
            self._version, self._required_release(), self._user_library_path
        )
        # close() gives up the hold under the same lock, so exactly one of the two is held.
        with _private_services_lock:
            service, channel = self._private, self._channel
            if service is not None:
                # Before the channel opens, so no answer of the replacement is stamped as the old one's.
                self._service_generation += 1
                self._adopt(replacement)
                self._open()
        if service is None:
            _release_private_service(replacement)
            return False
        _release_private_service(service)
        if channel:
            channel.close()
        return True

    def _refuse_stale(self, instance):
        """Refuse an Instance made before this connection moved to a replacement service.

        The replacement numbers its objects anew, so the id may be another object's there.

        Raises:
            ValueError: If the service that produced ``instance`` has been replaced
        """
        if instance._connection is not self:
            return
        self._follow_private_service()
        if instance._generation != self._service_generation:
            raise ValueError(
                f"{instance} is an object of a private service this connection has since "
                "replaced: the replacement holds none of its objects, and the id may be "
                "another object's there. Load the model and instantiate again"
            )

    def _lost_private_service(self):
        """Whether the private service this connection holds has exited.

        One inherited across fork() is its parent's, and is never replaced here.
        """
        service = self._private
        return service is not None and not service.disowned and not service.alive()

    def _check_managed_service_release(self):
        """Check the release of a service somebody else manages.

        Nothing is started or stopped in its place, so a mismatch is reported
        rather than acted on. Such a service may not be listening yet, so one
        that cannot be asked is checked at the first handshake instead.
        """
        if self._required_release() is None:
            return
        info = self._running_service_info()
        if info is None:
            self._check_release_on_handshake = True
            return
        self._raise_if_release_mismatch(info)

    def _raise_if_release_mismatch(self, info):
        """Report a service that is not the release asked for.

        Raises:
            StaleServiceError: If what it reports differs from the requirement
        """
        required = self._required_release()
        if required is None:
            return
        reason = mismatch_reason(info, version=required)
        if reason is None:
            return
        if self._wasm is not None:
            remedy = (
                f"{self._address} is not {required}: run the sysml-wasm module of "
                f"that release, or accept this one by passing version=None"
            )
        elif self._private is not None:
            remedy = (
                f"the binary this client started, {self._private.binary_path}, is "
                f"not {required}: make that release available (its download is "
                f"cached under ~/.opensysml/bin), or accept what is installed by "
                f"passing version=None and unsetting $OPENSYSML_GRPC_VERSION"
            )
        else:
            remedy = (
                f"stop the service listening on {self._address} yourself and let "
                f"this client start a {required} one, or accept what is running "
                f"by passing version=None and unsetting $OPENSYSML_GRPC_VERSION"
            )
        raise StaleServiceError(self._address, reason, remedy, info=info)

    def close(self):
        """Close the gRPC channel, or stop the module, and release any hold on a private service."""
        # The hold first: a replacement under way then opens no channel after this one closes.
        self._cleanup_service()
        if self._channel:
            self._channel.close()
    
    def __enter__(self):
        """Context manager entry."""
        return self
    
    def __exit__(self, exc_type, exc_val, exc_tb):
        """Context manager exit."""
        self.close()
    
    @property
    def _stub(self):
        """The service stub, with any release check still owed done first.

        Every call goes through here, so a service that came up after the client
        was built is checked at whichever call reaches it first, and a private
        service that exited is replaced before the call is made.
        """
        self._follow_private_service()
        if self._check_release_on_handshake:
            self.server_info()
        return self._service

    def server_info(self):
        """Ask the service what it is and what it supports.

        The answer is cached for the life of the connection: a service does not
        change build while a channel is open to it.

        Returns:
            ServerInfo: Reported version and capabilities. ``answered`` is False
                when the service predates the GetServerInfo RPC, in which case
                it claims no capabilities.

        Raises:
            StaleServiceError: If a release was asked for and this first answer
                shows the service is another one
            ServiceTimeoutError: If the service does not answer in time
        """
        self._follow_private_service()
        if self._server_info is None:
            request = sysml_pb2.ServerInfoRequest()
            try:
                response = self._service.GetServerInfo(request)
            except grpc.RpcError as e:
                if e.code() != grpc.StatusCode.UNIMPLEMENTED:
                    raise from_rpc_error(e) from e
                self._server_info = ServerInfo(
                    version='',
                    capabilities=frozenset(),
                    answered=False,
                    origin=self._origin,
                    user_library_configured=False,
                )
            else:
                self._server_info = ServerInfo(
                    version=response.version,
                    capabilities=frozenset(response.capabilities),
                    answered=True,
                    origin=self._origin,
                    user_library_configured=response.user_library_configured,
                )
        # Cleared only once the check passes, so a mismatch keeps being reported
        # instead of the connection turning usable after one error.
        if self._check_release_on_handshake:
            self._raise_if_release_mismatch(self._server_info)
            self._check_release_on_handshake = False
        return self._server_info

    def load(self, file_path, strict=False, strict_conformance=False):
        """Load a SysML model from file.
        
        Args:
            file_path (str): Path to a .sysml or .kerml file, or to a graph of
                the model: .json (API JSON), or .ttl/.turtle (Turtle), which
                needs the ``parse_graph_formats`` capability
            strict (bool): Refuse a model the service reported errors for,
                instead of returning one whose lookups fail later. The
                :class:`~opensysml.errors.ModelError` raised carries the model, so
                its diagnostics stay inspectable.
            strict_conformance (bool): Ask whether the file is conforming SysML v2:
                notation only OpenSysML accepts is reported as an error rather than
                a warning.
        
        Returns:
            Model: Parsed model object
        
        Raises:
            ModelFileNotFoundError: If the service cannot read file_path
            ModelError: If strict and the model has error diagnostics
            ServiceError: If the service fails the call for any other reason
        """
        self._require_strict_conformance(strict_conformance)
        request = sysml_pb2.ParseFileRequest(
            file_path=file_path, strict_conformance=strict_conformance)
        capabilities = []
        if is_graph_path(os.fspath(file_path)):
            require(
                self.server_info(),
                CAPABILITY_PARSE_GRAPH_FORMATS,
                upgrade_remedy(CAPABILITY_PARSE_GRAPH_FORMATS),
            )
            capabilities.append(CAPABILITY_PARSE_GRAPH_FORMATS)
        if strict_conformance:
            capabilities.append(CAPABILITY_STRICT_CONFORMANCE)
        with translate_rpc_errors(
            not_found=ModelFileNotFoundError,
            unimplemented=self._capability_refusal(capabilities),
        ):
            response = self._stub.ParseFile(request)
        model = Model(response, self, source_path=file_path)
        if strict:
            model.raise_for_errors()
        return model
    
    def _require_strict_conformance(self, strict_conformance):
        """Refuse a strict-conformance ask a service would silently ignore."""
        if not strict_conformance:
            return
        require(
            self.server_info(),
            CAPABILITY_STRICT_CONFORMANCE,
            upgrade_remedy(CAPABILITY_STRICT_CONFORMANCE),
        )

    def load_from_content(self, content, strict=False, language=None,
                          strict_conformance=False):
        """Load a model from inline SysML content.
        
        Args:
            content (str): SysML source code
            strict (bool): Refuse a model the service reported errors for
            language (str, optional): "sysml", "kerml", "api-json" or "ttl";
                the language the inline content is written in. A graph
                ("api-json", "ttl") needs the ``parse_graph_formats`` capability
            strict_conformance (bool): Ask whether the content is conforming
                SysML v2: notation only OpenSysML accepts is an error, not a
                warning
            
        Returns:
            Model: Parsed model object

        Raises:
            ModelError: If strict and the model has error diagnostics
        """
        if language is not None:
            require(
                self.server_info(),
                CAPABILITY_INLINE_LANGUAGE,
                upgrade_remedy(CAPABILITY_INLINE_LANGUAGE),
            )
            if language not in LANGUAGES:
                raise language_error()
            if language in GRAPH_LANGUAGES:
                require(
                    self.server_info(),
                    CAPABILITY_PARSE_GRAPH_FORMATS,
                    upgrade_remedy(CAPABILITY_PARSE_GRAPH_FORMATS),
                )
        self._require_strict_conformance(strict_conformance)
        request = sysml_pb2.ParseFileRequest(
            content=content, language=language or "", strict_conformance=strict_conformance)
        capabilities = []
        if language is not None:
            capabilities.append(CAPABILITY_INLINE_LANGUAGE)
        if language in GRAPH_LANGUAGES:
            capabilities.append(CAPABILITY_PARSE_GRAPH_FORMATS)
        if strict_conformance:
            capabilities.append(CAPABILITY_STRICT_CONFORMANCE)
        with translate_rpc_errors(
            unimplemented=self._capability_refusal(capabilities)
        ):
            response = self._stub.ParseFile(request)
        model = Model(response, self)
        if strict:
            model.raise_for_errors()
        return model

    def parse_sources(self, documents, strict=False, strict_conformance=False,
                      base_model_hash='', keep=None):
        """Parse several documents together as one model.

        An import from one document into another resolves, and each
        diagnostic names the document it came from, so a model written as
        several files (chapters importing earlier chapters) is loaded as it
        stands rather than concatenated into one string. Files are read on the
        machine the service runs on, as :meth:`load` reads them.

        Args:
            documents (Sequence): The documents, in order. Each is a path
                (``str`` or ``os.PathLike``) to a .sysml or .kerml file, a
                ``(name, content)`` pair of inline source reported under that
                name, or a :class:`~opensysml.sources.SourceDocument`, which is
                also how inline content is declared to be KerML. Two documents
                may not share a name.
            strict (bool): Refuse a model the service reported errors for,
                instead of returning one whose lookups fail later. The
                :class:`~opensysml.errors.ModelError` raised carries the model,
                so its diagnostics stay inspectable.
            strict_conformance (bool): Ask whether the documents are conforming
                SysML v2: notation only OpenSysML accepts is reported as an
                error rather than a warning.
            base_model_hash (str): The :attr:`Model.hash` of a model of the
                same documents the caller holds results of, typically the
                previous ``parse_sources`` answer. The service then compares
                the two document by document and names, in
                :attr:`Model.affected`, the documents whose analysis,
                diagnostics or conversion may differ, so the caller keeps what
                it computed for the others. Every document is named when the
                service cannot compare, such as for a set it has not seen
                before; a base it no longer holds is not an error. Needs the
                ``parse_sources_affected`` capability.
            keep (bool, optional): Whether the service keeps the parsed model
                in its cache; ``None``, the default, keeps it. ``False`` answers
                a transient model, such as a derived union read for its results,
                without evicting or promoting a model the caller holds. Stating
                either value needs the ``parse_sources_keep`` capability.

        Returns:
            Model: The model of all the documents, with one root per document
            in :attr:`Model.roots` (the first as :attr:`Model.root`), their
            names in :attr:`Model.documents` and, given a base, the documents
            that changed in :attr:`Model.affected`

        Raises:
            ValueError: If there are no documents, two share a name, or one is
                of none of the accepted forms
            MissingCapabilityError: If the service predates ``parse_sources``,
                or ``strict_conformance``/``inline_language``/
                ``parse_sources_affected``/``parse_sources_keep`` when asked for
            ModelFileNotFoundError: If the service cannot read a file
            InvalidRequestError: If the service refuses the documents
            ModelError: If the service could not parse the documents as a
                model, or if strict and the model has error diagnostics
            ServiceError: If the service fails the call for any other reason

        Example:
            >>> model = conn.parse_sources([
            ...     ("lib.sysml", "package Lib { part def Engine; }"),
            ...     ("top.sysml", "package Top { import Lib::*; part def Car { part e : Engine; } }"),
            ... ])
            >>> model.ok
            True
            >>> model["Lib::Engine"].name
            'Engine'
            >>> model.documents
            ('lib.sysml', 'top.sysml')
        """
        sources = source_documents(documents)
        info = self.server_info()
        require(
            info, CAPABILITY_PARSE_SOURCES, upgrade_remedy(CAPABILITY_PARSE_SOURCES)
        )
        capabilities = [CAPABILITY_PARSE_SOURCES]
        if any(source.language is not None for source in sources):
            require(
                info,
                CAPABILITY_INLINE_LANGUAGE,
                upgrade_remedy(CAPABILITY_INLINE_LANGUAGE),
            )
            capabilities.append(CAPABILITY_INLINE_LANGUAGE)
        if any(source.is_graph for source in sources):
            require(
                info,
                CAPABILITY_PARSE_GRAPH_FORMATS,
                upgrade_remedy(CAPABILITY_PARSE_GRAPH_FORMATS),
            )
            capabilities.append(CAPABILITY_PARSE_GRAPH_FORMATS)
        self._require_strict_conformance(strict_conformance)
        if strict_conformance:
            capabilities.append(CAPABILITY_STRICT_CONFORMANCE)
        if base_model_hash:
            require(
                info,
                CAPABILITY_PARSE_SOURCES_AFFECTED,
                upgrade_remedy(CAPABILITY_PARSE_SOURCES_AFFECTED),
            )
            capabilities.append(CAPABILITY_PARSE_SOURCES_AFFECTED)
        request = sysml_pb2.ParseSourcesRequest(
            documents=[source.to_pb() for source in sources],
            strict_conformance=strict_conformance,
            base_model_hash=base_model_hash,
        )
        if keep is not None:
            require(
                info,
                CAPABILITY_PARSE_SOURCES_KEEP,
                upgrade_remedy(CAPABILITY_PARSE_SOURCES_KEEP),
            )
            capabilities.append(CAPABILITY_PARSE_SOURCES_KEEP)
            request.keep = bool(keep)
        with translate_rpc_errors(
            not_found=ModelFileNotFoundError,
            unimplemented=self._capability_refusal(capabilities),
        ):
            response = self._stub.ParseSources(request)
        if response.error:
            raise ModelError(
                response.error,
                diagnostics=[Diagnostic(d) for d in response.diagnostics],
            )
        model = Model(
            response,
            self,
            documents=[source.document_name for source in sources],
        )
        if strict:
            model.raise_for_errors()
        return model
    
    def convert(self, to_format, file_path=None, content=None, model_hash=None,
                from_format='', tolerate_syntax_errors=False, id_form='',
                include_library_stubs=False, compact=False, omit_derived=False,
                keep_derived=(), include_check_diagnostics=False,
                inherited_members=False, projection=None):
        """Write a model out in another of the formats OpenSysML writes.

        The source is a loaded model, named by its hash, or one named the way
        :meth:`load` names it: a path the service opens, or content carried
        inline. A hash converts the source the service parsed, so a file edited
        since the load does not change the answer; a path is read afresh.

        Args:
            to_format (str): Format to write: 'sysml', 'kerml', 'text', 'ttl',
                'turtle', 'rdf', 'api-json' or 'json'
            file_path (str, optional): Path the service reads the source from
            content (str, optional): Source carried inline
            model_hash (str, optional): Hash of a loaded model, whose parsed
                source is converted
            from_format (str, optional): Format to read the source as, one of
                the to_format names; inferred from file_path's extension when
                omitted, notation for a model_hash, and required for inline
                content
            tolerate_syntax_errors (bool): Write notation back out even when the
                parser could not read all of it, reporting its syntax errors as
                the result's diagnostics. Notation to notation only: every other
                direction builds a graph, where unreadable declarations would go
                missing silently.
            id_form (str, optional): How derived element ids are spelled when a
                graph ('ttl' or 'api-json') is written: :data:`ID_FORM_QUALIFIED`
                (the default, from each element's qualified name) or
                :data:`ID_FORM_UUID` (name-based uuids under each root package,
                the library convention). Declared ids are unchanged.
            include_library_stubs (bool): For api-json, restore the ownerless
                library stubs written before 0.11.0; by default library
                elements remain bare references, not roots. Needs the
                ``convert_library_stubs`` capability.
            inherited_members (bool): For api-json, also write on every
                Namespace and Type the derived lists that repeat its inherited
                and imported members (``membership``, ``member``,
                ``inheritedMembership``, ``importedMembership``,
                ``featureMembership``, ``feature``, ``inheritedFeature``); by
                default an element carries its owned
                structure. Needs the ``convert_inherited_members`` capability.
            compact (bool): For notation converted to api-json, write the
                compact document (``api-json-compact/1``) in place of the
                element array. Needs the ``convert_compact`` capability.
            omit_derived (bool): With ``compact``, leave out every derived
                property of the metamodel.
            keep_derived (Sequence[str]): With ``omit_derived``, the derived
                properties still written, named as the element array names
                them (``qualifiedName``).
            include_check_diagnostics (bool): Report the semantic check's
                diagnostics in the result's ``diagnostics`` alongside the
                output, each with its own severity, so a conversion of a
                model with errors is told apart from one of a clean model.
                Notation sources only. Needs the ``convert_check_diagnostics``
                capability.
            projection (Projection, optional): For api-json, write only the
                elements named by qualified name, metaclass or annotation
                type; what is written is byte-identical to the whole corpus.
                Needs the ``convert_projection`` capability.

        A SysML v1 model — ``from_format`` of 'xmi', 'uml' or 'mdzip', or a
        file_path with that extension — is refused: it is migrated, not
        converted, and :meth:`migrate` accounts for every element on the way.

        Returns:
            Conversion: The converted model, the formats used and any tolerated
                syntax errors

        Warns:
            ExperimentalFeatureWarning: If either format is RDF, whose mapping is
                experimental (see ``docs/reference/rdf-mapping.md``)

        Raises:
            ValueError: If other than one of file_path, content and model_hash
                is given
            InvalidRequestError: If the source is a SysML v1 model, with the
                help that names :meth:`migrate`; also if a format or id_form
                is unknown, id_form is given for a notation target,
                omit_derived or keep_derived without compact, keep_derived
                without omit_derived or naming a property that is not
                derived, compact for other than notation to api-json, or
                include_check_diagnostics for a graph source
            MissingCapabilityError: If the service cannot convert, or cannot
                write library stubs, the compact form or the check's
                diagnostics and they were asked for
            ConversionError: If the model could not be written in that format
            ModelFileNotFoundError: If the named file cannot be read
            ModelNotFoundError: If the model is no longer cached
        """
        given = [
            name
            for name, value in (
                ('file_path', file_path),
                ('content', content),
                ('model_hash', model_hash),
            )
            if value is not None
        ]
        if len(given) != 1:
            raise ValueError(
                "Provide exactly one of file_path, content or model_hash; got "
                + (", ".join(given) if given else "none")
            )
        if is_v1(from_format) or (
            file_path is not None and not from_format and path_is_v1(file_path)
        ):
            name = file_path if file_path is not None else "the source"
            raise InvalidRequestError(
                f"{name} {MIGRATED_NOT_CONVERTED}; call migrate() with the same source"
            )
        require(
            self.server_info(),
            CAPABILITY_CONVERT,
            upgrade_remedy(CAPABILITY_CONVERT),
        )
        if include_library_stubs:
            require(
                self.server_info(),
                CAPABILITY_CONVERT_LIBRARY_STUBS,
                upgrade_remedy(CAPABILITY_CONVERT_LIBRARY_STUBS),
            )
        if inherited_members:
            require(
                self.server_info(),
                CAPABILITY_CONVERT_INHERITED_MEMBERS,
                upgrade_remedy(CAPABILITY_CONVERT_INHERITED_MEMBERS),
            )
        keep_derived = list(keep_derived)
        if compact or omit_derived or keep_derived:
            require(
                self.server_info(),
                CAPABILITY_CONVERT_COMPACT,
                upgrade_remedy(CAPABILITY_CONVERT_COMPACT),
            )
        if include_check_diagnostics:
            require(
                self.server_info(),
                CAPABILITY_CONVERT_CHECK_DIAGNOSTICS,
                upgrade_remedy(CAPABILITY_CONVERT_CHECK_DIAGNOSTICS),
            )
        if projection is not None and not projection.is_empty():
            require(
                self.server_info(),
                CAPABILITY_CONVERT_PROJECTION,
                upgrade_remedy(CAPABILITY_CONVERT_PROJECTION),
            )

        request = sysml_pb2.ConvertRequest(
            to_format=to_format,
            from_format=from_format,
            tolerate_syntax_errors=tolerate_syntax_errors,
            id_form=id_form,
            include_library_stubs=include_library_stubs,
            inherited_members=inherited_members,
            compact=compact,
            omit_derived=omit_derived,
            keep_derived=keep_derived,
            include_check_diagnostics=include_check_diagnostics,
        )
        if projection is not None:
            request.projection.qualified_names.extend(projection.qualified_names)
            request.projection.metaclasses.extend(projection.metaclasses)
            request.projection.annotation_types.extend(projection.annotation_types)
        if file_path is not None:
            request.file_path = file_path
        elif content is not None:
            request.content = content
        else:
            request.model_hash = model_hash

        not_found = (
            ModelFileNotFoundError if file_path is not None else ModelNotFoundError
        )
        with translate_rpc_errors(
            not_found=not_found,
            unimplemented=self._capability_refusal((CAPABILITY_CONVERT,)),
        ):
            response = self._stub.Convert(request)
        # The service's stated status decides. A service too old to state one, or
        # stating one this client does not know, is judged from the mark and formats.
        if response.stability == sysml_pb2.STABILITY_STATUS_STABLE:
            experimental = False
        elif response.stability == sysml_pb2.STABILITY_STATUS_EXPERIMENTAL:
            experimental = True
        else:
            experimental = response.experimental or is_experimental(
                response.from_format, response.to_format
            )
        notice = response.experimental_notice or (
            EXPERIMENTAL_NOTICE if experimental else ""
        )
        if experimental:
            # Warned before the error is raised: a refusal is the mapping's
            # experimental behavior, not a reason to say nothing about it.
            warnings.warn(notice, ExperimentalFeatureWarning, stacklevel=2)
        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        if response.error:
            raise ConversionError(response.error, diagnostics=diagnostics)
        return Conversion(
            content=response.content,
            from_format=response.from_format,
            to_format=response.to_format,
            diagnostics=diagnostics,
            experimental=experimental,
            experimental_notice=notice,
            library_references=[
                LibraryReference(id=ref.id, qualified_name=ref.qualified_name, type=ref.type,
                                 library_path=ref.library_path)
                for ref in response.library_references
            ],
        )

    def migrate(self, to_format, file_path=None, content=None, from_format='',
                report=False, results=False, layout_path=None, layout_content=None,
                image_base_url='', strict=False, project_id=''):
        """Migrate a SysML v1 model to SysML v2, accounting for every element.

        The source is UML XMI, an Eclipse UML2 ``.uml`` file or a Cameo/MagicDraw
        ``.mdzip`` archive, named by a path the service opens or carried inline
        as bytes. Migration is ledgered, not lossless: every element comes back
        in the :class:`~opensysml.conversion.MigrationReport` as mapped,
        approximated, unmapped or skipped, and the summary and counts come with
        every answer. This is what ``sysml Model.mdzip -migrate sysml`` does.

        Args:
            to_format (str): Format to write: 'sysml', 'kerml', 'text', 'ttl',
                'turtle', 'rdf', 'api-json' or 'json'
            file_path (str, optional): Path the service reads the v1 model from
            content (bytes, optional): The v1 model carried inline — bytes, since
                an ``.mdzip`` archive is binary
            from_format (str, optional): 'xmi', 'uml' or 'mdzip'; inferred from
                file_path's extension when omitted, and required for inline
                content
            report (bool): Ask for every element's verdict and the report text
                ``-migration-report`` writes, not just the summary and counts
            results (bool): Ask for the JSON index of the result snapshots the
                v1 tool stored, as ``-migration-results`` writes it
            layout_path (str, optional): Path to an MTIP export whose diagram
                layouts the migrated views are laid out from, as ``-layout``
            layout_content (str, optional): The MTIP export carried inline
            image_base_url (str): URL the migrated model refers to its image
                files under, instead of the relative ``images/`` paths
            strict (bool): Write only standard notation, leaving an element
                whose only v2 form is an OpenSysML extension unmapped, as
                ``-strict``
            project_id (str): Bind the migrated model to this repository
                project and write each v1 element's ``xmi:id`` as the identity
                of the named declaration written for it, as ``-project-id``, so
                a later migration of the same model writes the same ids.
                ``strict`` writes neither. Needs the ``migrate_project_id``
                capability.

        Returns:
            Migration: The migrated model, its report, and the results and image
                files asked for

        Warns:
            ExperimentalFeatureWarning: Unless the service states the migration stable: it is experimental
                (see ``docs/reference/sysml-v1-migration.md``)

        Raises:
            ValueError: If other than one of file_path and content is given, or
                both layout_path and layout_content
            InvalidRequestError: If the source is not a SysML v1 model — that is
                converted, not migrated — or a format is unknown, or the layout
                is not an MTIP export
            MissingCapabilityError: If the service cannot migrate, or cannot
                take the project_id given
            MigrationError: If the v1 model could not be read
            ModelFileNotFoundError: If the named file cannot be read
        """
        given = [
            name
            for name, value in (('file_path', file_path), ('content', content))
            if value is not None
        ]
        if len(given) != 1:
            raise ValueError(
                "Provide exactly one of file_path or content; got "
                + (", ".join(given) if given else "none")
            )
        if layout_path is not None and layout_content is not None:
            raise ValueError("Provide at most one of layout_path and layout_content")
        if from_format and not is_v1(from_format):
            name = file_path if file_path is not None else "the source"
            raise InvalidRequestError(
                f"{name} is {from_format} input, which is converted, not migrated: "
                "only a SysML v1 model (xmi, uml or mdzip) is migrated; call "
                "convert() with the same source"
            )
        if content is not None and not from_format:
            raise ValueError(
                "from_format is required for inline content: 'xmi', 'uml' or 'mdzip'"
            )
        require(
            self.server_info(),
            CAPABILITY_MIGRATE,
            upgrade_remedy(CAPABILITY_MIGRATE),
        )
        if project_id:
            require(
                self.server_info(),
                CAPABILITY_MIGRATE_PROJECT_ID,
                upgrade_remedy(CAPABILITY_MIGRATE_PROJECT_ID),
            )

        request = sysml_pb2.MigrateRequest(
            to_format=to_format,
            from_format=from_format,
            report=report,
            results=results,
            image_base_url=image_base_url,
            strict=strict,
            project_id=project_id,
        )
        if file_path is not None:
            request.file_path = file_path
        else:
            request.content = content
        if layout_path is not None:
            request.layout_path = layout_path
        elif layout_content is not None:
            request.layout_content = layout_content

        with translate_rpc_errors(
            not_found=ModelFileNotFoundError,
            unimplemented=self._capability_refusal((CAPABILITY_MIGRATE,)),
        ):
            response = self._stub.Migrate(request)
        # The service's stated status decides. A service too old to state one, or
        # stating one this client does not know, is read as experimental.
        experimental = response.stability != sysml_pb2.STABILITY_STATUS_STABLE
        notice = response.experimental_notice or (
            EXPERIMENTAL_NOTICE if experimental else ""
        )
        if experimental:
            # Warned before the error is raised: a refusal is the mapping's
            # experimental behavior, not a reason to say nothing about it.
            warnings.warn(notice, ExperimentalFeatureWarning, stacklevel=2)
        if response.error:
            raise MigrationError(response.error)
        return Migration(
            content=response.content,
            from_format=response.from_format,
            to_format=response.to_format,
            report=migration_report_of(response.report),
            results=response.results,
            files={f.path: bytes(f.content) for f in response.files},
            experimental=experimental,
            experimental_notice=notice,
        )

    def apply_edits(self, model_hash, operations):
        """Apply source-preserving edits to a loaded model.

        The operations are performed on the source the service parsed, so what
        comes back is that notation with the edited spans replaced and every
        other byte — comments, blank lines, indentation — unchanged. The service
        re-parses and re-analyses the result and refuses to return content the
        parser could not read back.

        Args:
            model_hash (str): Hash of the model to edit
            operations (list[tuple]): ``('set_value', target, value)`` and
                ``('rename', target, new_name)`` tuples, as
                :class:`~opensysml.edit.Editor` collects them, along with
                ``('add_connection', owner, kind, from_end, to_end, name, type)`` and
                ``('add_sequence', owner, keyword, ref, member_kind, member_name, type, after)``,
                add-member tuples of 8, 12, 13, 14 or 15 fields; extended tuples
                carry modifiers, metadata prefixes, a constraint
                ``body_expression`` and optional documentation text. It also accepts
                ``('add_import', owner, visibility, target, recursive, import_all, filters)``
                and ``('add_documentation', target, body, name, locale, replace)``,
                ``('add_comment', owner, body, name, about, locale)`` (``about`` a list
                or tuple of names) and ``('add_note', target, text)``

        Returns:
            EditResult: The edited notation and what each operation changed

        Raises:
            ValueError: If an operation names no kind this client knows
            EditError: If the service refused the edit; the subclass names why,
                including :class:`NoEditsError` for no operations at all
            MissingCapabilityError: If the service cannot apply edits
            ModelNotFoundError: If the model is no longer cached
        """
        info = self.server_info()
        require(info, CAPABILITY_APPLY_EDITS, upgrade_remedy(CAPABILITY_APPLY_EDITS))
        # This client reads ``documents``, so a model of several may be edited.
        request = sysml_pb2.ApplyEditsRequest(model_hash=model_hash, accept_documents=True)
        builder = _EditRequestBuilder(info, request)
        for operation_data in operations:
            builder.add(operation_data)
        requested_capabilities = builder.finish()
        with translate_rpc_errors(
            unimplemented=self._capability_refusal(requested_capabilities)
        ):
            response = self._stub.ApplyEdits(request)
        if response.error:
            raise error_for_failure(
                failure_name(response.failure),
                response.error,
                diagnostics=[Diagnostic(d) for d in response.diagnostics],
                referring_elements=list(response.referring_elements),
                referrers=referrers_of(response),
            )
        return result_of(response)

    def query(self, model_hash, payload=None, scope=None, select=None, where=None,
              order_by=None, oslc=None, as_view=False):
        """Run a SysML v2 API & Services Query over a loaded model.

        The query is the standard's JSON object, so a cookbook payload works
        verbatim, or the same thing as keywords. See :mod:`opensysml.query`.
        Alternatively ``oslc`` is OSLC Query 3.0 parameter text, such as
        ``sysml:name="vehicle"``, which the service evaluates in place of the
        standard's object; the two are not combined.

        Args:
            model_hash (str): Hash of the model to query
            payload (dict, optional): The standard's ``Query`` object
            scope (list, optional): Elements to consider; empty is the whole model
            select (list, optional): Properties to report; empty reports every one
            where (dict, optional): Constraint to filter by
            order_by (list, optional): Properties to sort by, in order of
                precedence, each ascending; empty keeps declaration order
            oslc (str, optional): OSLC Query 3.0 parameter text evaluated in
                place of the standard's Query; not combined with the others.
                An empty string is no OSLC at all, so the structured query
                (empty, answering every element) is sent instead
            as_view (bool): Also answer the selection as a ``QVTSView::QueryResult``
                view, the answer's ``result_view``; a query that ends in a
                path error then raises with the view as the error's
                ``result_view``. Needs the ``query_result_view`` capability

        Returns:
            QueryElements: The elements selected, a list in ``order_by`` order,
            or declaration order without one

        Raises:
            QueryError: If the query is not one the standard's model describes,
                or ``oslc`` is given beside a structured query
            MissingCapabilityError: If the service cannot query, cannot sort
                and the query has an ``orderBy``, or cannot evaluate OSLC
                text and ``oslc`` is given
            InvalidRequestError: If a property or scope is unknown to the
                service, or the OSLC text does not parse
            ModelNotFoundError: If the model is no longer cached
        """
        if oslc:
            if any(given is not None for given in (payload, scope, select, where, order_by)):
                raise QueryError(
                    "Provide either oslc or the standard's Query (payload or keywords), not both"
                )
            needed = (CAPABILITY_QUERY, CAPABILITY_OSLC_QUERY)
            if as_view:
                needed += (CAPABILITY_QUERY_RESULT_VIEW,)
            for capability in needed:
                require(self.server_info(), capability, upgrade_remedy(capability))
            request = sysml_pb2.QueryRequest(model_hash=model_hash, oslc_query=oslc, as_view=as_view)
            with translate_rpc_errors(
                unimplemented=self._capability_refusal(needed)
            ):
                response = self._stub.Query(request)
            return elements_of(response)
        query = build_query(payload, scope=scope, select=select, where=where,
                            order_by=order_by)
        needed = (CAPABILITY_QUERY, CAPABILITY_QUERY_ORDER_BY) if query.order_by \
            else (CAPABILITY_QUERY,)
        if as_view:
            needed += (CAPABILITY_QUERY_RESULT_VIEW,)
        for capability in needed:
            require(self.server_info(), capability, upgrade_remedy(capability))
        request = sysml_pb2.QueryRequest(model_hash=model_hash, query=query, as_view=as_view)
        with translate_rpc_errors(
            unimplemented=self._capability_refusal(needed)
        ):
            response = self._stub.Query(request)
        return elements_of(response)

    def get_element_properties(self, model_hash, element=None, properties=(), *, name=None, id=None,
                               include_implied=False):
        """Read the metamodel properties of one element by their specification names.

        See :mod:`opensysml.element_properties`. The answer is what the model's
        API element form (``convert`` to ``api-json``) holds for the element,
        read without converting the whole model.

        Args:
            model_hash (str): Hash of the loaded model
            element (str, optional): Legacy form, one string for either kind:
                read as the element form's ``@id`` first, then as a qualified
                name, then as the positional id of an unnamed member. A name
                declared like a generated id is shadowed by that id's element
            name (str, optional): The element's qualified name, never read as an id
            id (str, optional): The element form's ``@id`` or an id ``get_symbol``
                reports (``Symbol.id``, a child's, a member's), never read as a
                name. A service without ``symbol_lookup_kind`` is sent ``name``
                or ``id`` in the legacy form
            properties (Sequence[str], optional): Specification names to read
                (``"inheritedFeature"``, ``"connectorEnd"``); empty reads every
                property the element form carries for the element

        Returns:
            ElementProperties: The element and one entry per property

        Raises:
            MissingCapabilityError: If the service lacks ``element_properties``
            SymbolNotFoundError: If the model has no such element
            ConversionError: If the model has no element form, because a
                document of it could not be read whole
            ModelNotFoundError: If the model is no longer cached
            ValueError: Unless exactly one of ``element``, ``name`` and ``id`` is given
        """
        asked = _one_lookup("element", element, name, id)
        require(
            self.server_info(),
            CAPABILITY_ELEMENT_PROPERTIES,
            upgrade_remedy(CAPABILITY_ELEMENT_PROPERTIES),
        )
        if include_implied:
            require(
                self.server_info(),
                CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
                upgrade_remedy(CAPABILITY_ELEMENT_PROPERTIES_IMPLIED),
            )
        request = sysml_pb2.GetElementPropertiesRequest(
            model_hash=model_hash, element_id=asked, properties=list(properties),
            include_implied=bool(include_implied),
        )
        if element is None and self.server_info().has(CAPABILITY_SYMBOL_LOOKUP_KIND):
            request.lookup = _lookup_kind(name)
        with translate_rpc_errors(
            unimplemented=self._capability_refusal((CAPABILITY_ELEMENT_PROPERTIES,))
        ):
            response = self._stub.GetElementProperties(request)
        if response.error:
            if response.error.startswith("element not found"):
                raise SymbolNotFoundError(asked)
            raise ConversionError(
                response.error,
                excluded_documents=[(d.document, d.error) for d in response.excluded_documents],
            )
        return element_properties_of(response)

    def invoke_element_operation(self, model_hash, operation, element=None, arguments=None, *,
                                 name=None, id=None):
        """Evaluate an operation the metamodel declares on one element, by its specification name.

        See :mod:`opensysml.element_operations`. The operation is evaluated by
        the body the KerML or SysML specification gives it, over the model with
        its implied relationships included.

        Args:
            model_hash (str): Hash of the loaded model
            operation (str): The operation's specification name
                (``"specializes"``, ``"inheritedMemberships"``)
            element (str, optional): The element, one string for either kind,
                read as :meth:`get_element_properties` reads it
            arguments (Mapping[str, object], optional): Argument values by
                parameter name: an element (an ``ElementIdentity``, a ``Symbol``,
                or a string holding its qualified name or id), a ``bool``, an
                ``int``, a ``str``, or a list of them for a collection; ``None``
                leaves a parameter null
            name (str, optional): The element's qualified name, never read as an id
            id (str, optional): The element's id, never read as a name

        Returns:
            OperationResult: The returned values, or why there are none in
            ``unsupported``

        Raises:
            MissingCapabilityError: If the service lacks ``element_operations``
            SymbolNotFoundError: If the model has no such element
            ConversionError: If the element or an argument's element cannot be read
            ModelNotFoundError: If the model is no longer cached
            ValueError: Unless exactly one of ``element``, ``name`` and ``id`` is given
        """
        asked = _one_lookup("element", element, name, id)
        require(
            self.server_info(),
            CAPABILITY_ELEMENT_OPERATIONS,
            upgrade_remedy(CAPABILITY_ELEMENT_OPERATIONS),
        )
        request = sysml_pb2.InvokeElementOperationRequest(
            model_hash=model_hash, element_id=asked, operation=operation,
            arguments=operation_arguments(arguments or {}),
        )
        if element is None and self.server_info().has(CAPABILITY_SYMBOL_LOOKUP_KIND):
            request.lookup = _lookup_kind(name)
        with translate_rpc_errors(
            unimplemented=self._capability_refusal((CAPABILITY_ELEMENT_OPERATIONS,))
        ):
            response = self._stub.InvokeElementOperation(request)
        if response.error:
            if response.error.startswith("element not found"):
                raise SymbolNotFoundError(asked)
            raise ConversionError(
                response.error,
                excluded_documents=[(d.document, d.error) for d in response.excluded_documents],
            )
        return operation_result_of(response)

    def run_document_query(self, model_hash, query_id=None, bindings=None, inline_query=None,
                           as_view=False):
        """Run a document query, named or written in place, and answer its typed rows.

        The query is the model's own — a calc def specializing
        ``DocumentQueries::Query`` — not the standard's Query object that
        :meth:`query` evaluates. See :mod:`opensysml.document`. Exactly one of
        ``query_id`` and ``inline_query`` is given.

        Args:
            model_hash (str): Hash of the model holding the query
            query_id (str, optional): Qualified name of the document query
            bindings (Mapping, optional): Parameter name to a value or list of
                values; an :class:`~opensysml.document.ElementRef` binds a
                model element, an :class:`~opensysml.document.ObjectRef` an
                object ``instantiate`` built, by id or by path
            inline_query (str, optional): A query expression run in place of
                a named query — the result expression of such a calc def,
                ``Project(WhereType(Descendants(Named("Vehicles")),
                "PartUsage"), ("name", "mass"))`` — with the
                ``DocumentQueries`` library in scope and the model's own names
                reachable; needs the ``inline_document_query`` capability
            as_view (bool): Also answer as a ``QVTSView::QueryResult`` view, the
                result's ``result_view``; a query that ends in a path or model
                error then raises with the view as the error's
                ``result_view``. Needs the ``query_result_view`` capability

        Returns:
            DocumentQueryResult: Projected columns and typed rows, in the
            engine's deterministic order

        Raises:
            MissingCapabilityError: If the service cannot run document queries,
                or inline ones
            InvalidRequestError: If the query is not one, a binding is wrong,
                or the inline expression does not parse or plan (the message
                positions the fault: ``inline query <line>:<column>``)
            SymbolNotFoundError: If the model does not declare the query, or
                an object binding names an object the model does not hold
            ModelNotFoundError: If the model is no longer cached
            ValueError: If both or neither of ``query_id`` and
                ``inline_query`` are given
        """
        if (query_id is None) == (inline_query is None):
            raise ValueError("run_document_query takes query_id or inline_query, not both and not neither")
        require(
            self.server_info(),
            CAPABILITY_DOCUMENT_QUERY,
            upgrade_remedy(CAPABILITY_DOCUMENT_QUERY),
        )
        if inline_query is not None:
            require(
                self.server_info(),
                CAPABILITY_INLINE_DOCUMENT_QUERY,
                upgrade_remedy(CAPABILITY_INLINE_DOCUMENT_QUERY),
            )
        if as_view:
            require(
                self.server_info(),
                CAPABILITY_QUERY_RESULT_VIEW,
                upgrade_remedy(CAPABILITY_QUERY_RESULT_VIEW),
            )
        request = sysml_pb2.RunDocumentQueryRequest(
            model_hash=model_hash,
            query_id=query_id or "",
            inline_query=inline_query or "",
            bindings=build_bindings(bindings),
            as_view=as_view,
        )
        if any(binding_holds_big_int(binding) for binding in request.bindings):
            require(
                self.server_info(),
                CAPABILITY_BIG_INT_VALUES,
                upgrade_remedy(CAPABILITY_BIG_INT_VALUES),
            )
        if any(binding_holds_rational(binding) for binding in request.bindings) and not self.server_info().has(
            CAPABILITY_RATIONAL_VALUES
        ):
            for binding in request.bindings:
                binding_rationals_as_reals(binding)
        if any(binding_holds_rational(binding) for binding in request.bindings):
            require(
                self.server_info(),
                CAPABILITY_RATIONAL_VALUES,
                upgrade_remedy(CAPABILITY_RATIONAL_VALUES),
            )
        with translate_rpc_errors(
            not_found=SymbolNotFoundError,
            unimplemented=self._capability_refusal(
                (CAPABILITY_DOCUMENT_QUERY, CAPABILITY_INLINE_DOCUMENT_QUERY)
            ),
        ):
            response = self._stub.RunDocumentQuery(request)
        return document_result(response)

    def render_document(self, model_hash, document_id, form="markdown"):
        """Render a named document to Markdown or HTML.

        The document is the model's own — a part def specializing
        ``DocumentQueries::Document`` — whose queries are bound in the model.

        Args:
            model_hash (str): Hash of the model holding the document
            document_id (str): Qualified name of the document
            form (str): ``"markdown"`` (the default), ``"html"``, the
                standalone page with the default stylesheet that the CLI's
                ``-doc-form html`` writes, or ``"asciidoc"``, the document
                ``-doc-form asciidoc`` writes

        Returns:
            str: The rendered document in the form asked for

        Raises:
            ValueError: If ``form`` is none of ``"markdown"``, ``"html"`` and
                ``"asciidoc"``
            MissingCapabilityError: If the service cannot render documents, or
                cannot render HTML or AsciiDoc when that form is asked for
            InvalidRequestError: If the symbol named is not a document
            SymbolNotFoundError: If the model does not declare the document
            ModelNotFoundError: If the model is no longer cached
        """
        if form not in ("markdown", "html", "asciidoc"):
            raise ValueError("form must be 'markdown', 'html' or 'asciidoc'")
        capabilities = [CAPABILITY_RENDER_DOCUMENT]
        if form == "html":
            capabilities.append(CAPABILITY_RENDER_DOCUMENT_HTML)
        elif form == "asciidoc":
            capabilities.append(CAPABILITY_RENDER_DOCUMENT_ASCIIDOC)
        for capability in capabilities:
            require(self.server_info(), capability, upgrade_remedy(capability))
        request = sysml_pb2.RenderDocumentRequest(
            model_hash=model_hash,
            document_id=document_id,
            form="" if form == "markdown" else form,
        )
        with translate_rpc_errors(
            not_found=SymbolNotFoundError,
            unimplemented=self._capability_refusal(capabilities),
        ):
            response = self._stub.RenderDocument(request)
        if form == "html":
            return response.html
        if form == "asciidoc":
            return response.asciidoc
        return response.markdown

    def diagnostics(self, model_hash='', disable_lint=(), enable_lint=(),
                    user_library=False, strict_conformance=False):
        """Ask the service for a model's diagnostics now, under a lint selection.

        Args:
            model_hash (str): Hash from the parse response
            disable_lint (Iterable[str]): Lint codes to leave out, as
                ``sysml -disable-lint`` does
            enable_lint (Iterable[str]): Opt-in lint codes to keep, as
                ``sysml -enable-lint`` does
            user_library (bool): Request diagnostics for the configured user library.
            strict_conformance (bool): Check the library against strict conformance.

        Returns:
            list[Diagnostic]: The diagnostics the model has under that selection

        Raises:
            InvalidRequestError: If a code names no lint; the message names the
                lints there are
            ModelNotFoundError: If the service no longer holds the model
        """
        request = sysml_pb2.DiagnosticsRequest(
            model_hash=model_hash,
            disable_lint=list(disable_lint),
            enable_lint=list(enable_lint),
            user_library=user_library,
            strict_conformance=strict_conformance,
        )
        if user_library:
            require(self.server_info(), CAPABILITY_USER_LIBRARY,
                    "connect to a sysml-grpc service with user-library support")
            if not self.server_info().user_library_configured:
                raise ValueError("The connected sysml-grpc service has no configured user library")
        with translate_rpc_errors():
            response = self._stub.GetDiagnostics(request)
        if response.error:
            raise ModelError(response.error)
        return [Diagnostic(d) for d in response.diagnostics]

    def render_view(self, model_hash, view_name, ports="minimal", show=None, depth=0,
                    compartments="positioned", form=None, palette=None, style=None,
                    lines=None, direction=None, link=None, unplaced=None, roles="separate"):
        """Render a named view with minimal or full ports, the optional notation elements named, above 0 a depth bound the compartment folding named and case roles separate or shared; ``form`` also writes it as text with the writer options named."""
        if ports not in ("minimal", "full"):
            raise ValueError("ports must be 'minimal' or 'full'")
        if compartments not in ("positioned", "most", "ports"):
            raise ValueError("compartments must be 'positioned', 'most' or 'ports'")
        if roles not in ("separate", "shared"):
            raise ValueError("roles must be 'separate' or 'shared'")
        if not isinstance(depth, int) or isinstance(depth, bool) or depth < 0:
            raise ValueError("depth must be a non-negative integer")
        written = {
            "form": form, "palette": palette, "style": style, "lines": lines,
            "direction": direction, "link": link, "unplaced": unplaced,
        }
        written = {name: value for name, value in written.items() if value}
        capabilities = [CAPABILITY_RENDER_VIEW]
        if written:
            capabilities.append(CAPABILITY_RENDER_VIEW_FORM)
        if roles != "separate":
            capabilities.append(CAPABILITY_RENDER_VIEW_ROLES)
        if form in ("html", "asciidoc"):
            capabilities.append(CAPABILITY_QUERY_RESULT_VIEW)
        for capability in capabilities:
            require(self.server_info(), capability, upgrade_remedy(capability))
        request = sysml_pb2.RenderViewRequest(
            model_hash=model_hash,
            view=view_name,
            ports="" if ports == "minimal" else ports,
            show=list(show or ()),
            depth=depth,
            compartments="" if compartments == "positioned" else compartments,
            roles="" if roles == "separate" else roles,
            **written,
        )
        with translate_rpc_errors(
            not_found=lambda message, code: ViewNotFoundError(
                view_name, message, code=code
            ),
            unimplemented=self._capability_refusal(tuple(capabilities)),
        ):
            response = self._stub.RenderView(request)
        return render_view_result(response)

    def check_action(self, action_symbol_id, model_hash, inputs=None, performer=None,
                     properties=(), diverge=(), free_inputs=(), assume=(), witness=False,
                     depth=0, states=0, unroll=0, timeout=0.0, engine=None):
        """Search every schedule of an action, as ``sysml -check-property`` does."""
        search = _check_search(properties, diverge, free_inputs, assume, witness,
                               depth, states, unroll, timeout, engine)
        return self._check_behavior(model_hash, inputs, performer,
                                    action_symbol_id=action_symbol_id, **search)

    def check_state_machine(self, state_machine_symbol_id, model_hash, performer=None,
                            properties=(), diverge=(), free_inputs=(), assume=(), witness=False,
                            depth=0, states=0, unroll=0, timeout=0.0, engine=None):
        """Search every schedule of a state machine, as ``sysml -check-property`` does."""
        search = _check_search(properties, diverge, free_inputs, assume, witness,
                               depth, states, unroll, timeout, engine)
        return self._check_behavior(model_hash, None, performer,
                                    state_machine_symbol_id=state_machine_symbol_id, **search)

    def _check_behavior(self, model_hash, inputs, performer, **fields):
        """Send a CheckBehaviorRequest whose ``fields`` name the subject and the search."""
        capabilities = [CAPABILITY_CHECK]
        if performer:
            capabilities.append(CAPABILITY_PERFORMER)
        for capability in capabilities:
            require(self.server_info(), capability, upgrade_remedy(capability))
        request = sysml_pb2.CheckBehaviorRequest(
            model_hash=model_hash,
            inputs={name: self._python_to_value(val) for name, val in (inputs or {}).items()},
            performer_symbol_id=performer or "",
            **fields,
        )
        with translate_rpc_errors(unimplemented=self._capability_refusal(tuple(capabilities))):
            response = self._stub.CheckBehavior(request)
        if response.error:
            raise ExecutionError(response.error)
        return check_result(response)

    def export_graphs(self, model_hash, subject):
        """Export the lowered graph of an action or state machine as graphs:1 JSON."""
        require(self.server_info(), CAPABILITY_EXPORT_GRAPHS, upgrade_remedy(CAPABILITY_EXPORT_GRAPHS))
        request = sysml_pb2.ExportGraphsRequest(model_hash=model_hash, subject=subject)
        with translate_rpc_errors(
            not_found=lambda message, code: SymbolNotFoundError(subject),
            unimplemented=self._capability_refusal((CAPABILITY_EXPORT_GRAPHS,)),
        ):
            response = self._stub.ExportGraphs(request)
        return graphs_result(response)

    def import_data(self, model_hash, imports, import_as="values", dry_run=False, accept_documents=False):
        """Set the feature values data files assign, one edit of the model per
        file, as ``sysml -import`` does.

        Args:
            model_hash (str): Hash from ParseFile response
            imports (list): Each data file as ``(name, content)``, or as a dict
                with ``name``, ``content`` and optionally ``format`` (csv, tsv,
                json or jsonl, as ``-import-format``) and ``map`` (the JSON
                mapping text, as ``-import-map``)
            import_as (str): What each row is made into (``-import-as``);
                only ``values`` is supported
            dry_run (bool): Report the values the imports would set, changing
                nothing (``-import-dry-run``)
            accept_documents (bool): Accept every edited document of a model
                of several

        Returns:
            ImportResult: What each file set, the edited documents and the
            hash of the imported model

        Raises:
            ExecutionError: If a file was refused; the model is then unchanged
            MissingCapabilityError: If the service predates ``import_data``
            ModelNotFoundError: If the service no longer holds the model
        """
        require(self.server_info(), CAPABILITY_IMPORT_DATA, upgrade_remedy(CAPABILITY_IMPORT_DATA))
        request = sysml_pb2.ImportDataRequest(
            model_hash=model_hash, import_as=import_as, import_dry_run=dry_run, accept_documents=accept_documents,
        )
        for entry in imports:
            if isinstance(entry, dict):
                request.imports.add(name=entry["name"], content=entry["content"],
                                    import_format=entry.get("format", ""), import_map=entry.get("map", ""))
            else:
                name, content = entry
                request.imports.add(name=name, content=content)
        with translate_rpc_errors(unimplemented=self._capability_refusal((CAPABILITY_IMPORT_DATA,))):
            response = self._stub.ImportData(request)
        if response.error:
            raise ExecutionError(response.error, diagnostics=[Diagnostic(d) for d in response.diagnostics])
        documents = [EditedDocument(name=d.name, content=d.content) for d in response.documents]
        return import_result(response, documents)

    def import_diagram(self, model_hash, drawio, view="", inline=False, dry_run=False, accept_documents=False,
                       structure=False):
        """Import an edited draw.io file of a view as layout annotations and
        renames, as ``sysml -import-diagram`` does.

        Args:
            model_hash (str): Hash from ParseFile response
            drawio (str): The draw.io file's text, as ``render_view`` wrote it
                and a user then edited it
            view (str): The page to import, by the view's qualified name; the
                file's only page when empty (``-view``)
            inline (bool): Write each annotation beside the element it is
                about rather than in the view's body (``-import-inline``)
            dry_run (bool): Report the edits and the notation they amount to,
                changing nothing (``-import-dry-run``)
            accept_documents (bool): Accept every edited document of a model
                of several
            structure (bool): Let the file author the model as well
                (``-import-structure``): a shape or line drawn in draw.io is
                declared and an element whose cells were deleted is deleted,
                where the default reports them and leaves the model alone

        Returns:
            DiagramImportResult: The edits made, what the file left alone, the
            edited documents and the hash of the imported model

        Raises:
            ExecutionError: If the model refused the edits; it is then unchanged
            MissingCapabilityError: If the service predates ``import_diagram``,
                or ``import_diagram_structure`` when ``structure`` is set
            ModelNotFoundError: If the service no longer holds the model
        """
        needed = (CAPABILITY_IMPORT_DIAGRAM,)
        if structure:
            needed += (CAPABILITY_IMPORT_DIAGRAM_STRUCTURE,)
        for capability in needed:
            require(self.server_info(), capability, upgrade_remedy(capability))
        request = sysml_pb2.ImportDiagramRequest(
            model_hash=model_hash, content=drawio, view=view, inline=inline, dry_run=dry_run,
            accept_documents=accept_documents, structure=structure,
        )
        with translate_rpc_errors(unimplemented=self._capability_refusal(needed)):
            response = self._stub.ImportDiagram(request)
        if response.error:
            raise ExecutionError(response.error, diagnostics=[Diagnostic(d) for d in response.diagnostics])
        documents = [EditedDocument(name=d.name, content=d.content) for d in response.documents]
        return diagram_import_result(response, documents)

    def compare_results(self, model_hash, results, actions=(), runs=0, seed=None, draws=None,
                        clock_step=None, observe=(), engine=None):
        """Run the configurations a SysML v1 tool's results sidecar indexes
        against the migrated model and table the tool's distributions of their
        observables beside the runs', as ``sysml -compare-results`` does.

        Args:
            model_hash (str): Hash from ParseFile response
            results (str): The sidecar JSON ``sysml -migration-results`` wrote
            actions (list[str], optional): The configurations compared, by
                qualified or simple name (``-action``); all when empty
            runs (int, optional): Runs made of every configuration when
                positive (``-runs``); else its own numberOfRuns, or one
            seed (int, optional): The seed the runs derive theirs from
                (``-seed``); without one, runs that draw at random are refused
                unless ``draws`` fixes them
            draws (str, optional): random, min, max or average (``-draws``)
            clock_step (float, optional): Seconds; 0 is a continuous clock
                (``-clock-step``)
            observe (list, optional): Stored observables compared, each a name
                or a ``(stored, feature)`` pair (``-observe``)
            engine (str, optional): Engine selection

        Returns:
            Comparison: One ConfigurationComparison per configuration

        Raises:
            ExecutionError: If nothing could be compared
            MissingCapabilityError: If the service predates ``compare_results``
            ModelNotFoundError: If the service no longer holds the model
        """
        require(self.server_info(), CAPABILITY_COMPARE_RESULTS, upgrade_remedy(CAPABILITY_COMPARE_RESULTS))
        request = sysml_pb2.CompareResultsRequest(
            model_hash=model_hash, results=results, actions=list(actions), runs=runs,
            draws=draws or "", engine=engine or "",
        )
        if seed is not None:
            request.seed = seed
        if clock_step is not None:
            request.clock_step = clock_step
        for pair in observe:
            if isinstance(pair, str):
                request.observe.add(stored=pair)
            else:
                stored, feature = pair
                request.observe.add(stored=stored, feature=feature)
        with translate_rpc_errors(unimplemented=self._capability_refusal((CAPABILITY_COMPARE_RESULTS,))):
            response = self._stub.CompareResults(request)
        if response.error:
            raise ExecutionError(response.error, diagnostics=[Diagnostic(d) for d in response.diagnostics])
        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        return comparison_result(
            response, lambda rows, instances: [self._sweep_row(row, instances, diagnostics) for row in rows],
        )

    def get_symbol(
        self, model_hash, symbol_id=None, include_library_members=False, resolve_name=False, *, name=None, id=None,
        member_of="",
        properties=(), include_implied=False, all_supertypes=False, excluded_documents=None,
    ):
        """Fetch a symbol of a cached model by qualified name or by element id.

        Say which the string is: ``get_symbol(h, name="Demo::Vehicle")`` or
        ``get_symbol(h, id=child_id)``. The two share spellings — a package may
        be declared ``Col__V__c_pend0``, the id generated for an unnamed
        connector end, and a member ``'@3'`` beside the unnamed member listed as
        ``Owner::@3`` — and only the kind tells them apart.

        Args:
            model_hash (str): Model content hash
            symbol_id (str, optional): Legacy form, one string for either kind:
                read as a qualified name first, then as an id, so a declaration
                shadows the element an id of the same spelling was reported for
            include_library_members (bool): List the members inherited from
                standard-library content in ``members`` instead of counting
                them in ``withheld_library_members``
            resolve_name (bool): With ``symbol_id`` only: resolve it from the
                root namespace the way ``name`` is, before reading it as an id
            name (str, optional): A qualified name, resolved from the root
                namespace the way the notation resolves one: through imports,
                an alias answered by the element it names, and no symbol where
                a member on the way is not visible from outside its namespace.
                Never read as an id
            id (str, optional): An id the service reported (``Symbol.id``, a
                child's, a member's, an element reference's), naming that
                element whatever its visibility. Never read as a name. A
                service without ``symbol_lookup_kind`` is sent ``name`` or
                ``id`` in the legacy form, and reads it name first
            member_of (str): Fully-qualified ID of the type the symbol is read
                as a feature of; ``metadata["direction"]`` is then the direction
                relative to that type, which a conjugated port typing reverses.
                Empty reports the feature's own direction

        Returns:
            sysml_pb2.SymbolInfo or None: Symbol protobuf, or None if not found

            properties (iterable of str): Metamodel properties to derive for
                the symbol by specification name (``"sourceFeature"``), answered
                in ``SymbolInfo.properties`` as ``get_element_properties``
                answers them. None is derived unless named.
            include_implied (bool): Derive ``properties`` over the model with
                its implied relationships included.
            all_supertypes (bool): Fill ``SymbolInfo.all_supertypes`` with every
                direct and indirect supertype.
            excluded_documents: A list the documents ``properties`` were derived
                without are appended to, as
                :class:`~opensysml.element_properties.ExcludedDocument`

        Raises:
            ValueError: Unless exactly one of ``symbol_id``, ``name`` and ``id`` is given
            MissingCapabilityError: ``member_of`` is given and the service
                does not report ``symbol_member_direction``; ``properties`` or
                ``all_supertypes`` is given and it does not report
                ``symbol_derived_reads``; ``include_implied`` is given with
                ``properties`` and it does not report ``element_properties_implied``
        """
        properties = list(properties)
        if properties or all_supertypes:
            require(
                self.server_info(),
                CAPABILITY_SYMBOL_DERIVED_READS,
                upgrade_remedy(CAPABILITY_SYMBOL_DERIVED_READS),
            )
        if properties and include_implied:
            require(
                self.server_info(),
                CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
                upgrade_remedy(CAPABILITY_ELEMENT_PROPERTIES_IMPLIED),
            )
        asked = _one_lookup("symbol_id", symbol_id, name, id)
        if member_of:
            require(
                self.server_info(),
                CAPABILITY_SYMBOL_MEMBER_DIRECTION,
                upgrade_remedy(CAPABILITY_SYMBOL_MEMBER_DIRECTION),
            )
        request = sysml_pb2.GetSymbolRequest(
            model_hash=model_hash, symbol_id=asked, include_library_members=include_library_members,
            member_of=member_of, properties=properties, include_implied=include_implied,
            all_supertypes=all_supertypes,
        )
        if symbol_id is None and self.server_info().has(CAPABILITY_SYMBOL_LOOKUP_KIND):
            request.lookup = _lookup_kind(name)
        # The legacy form of the lookup, which a service with the capability ignores under a kind.
        if resolve_name or name is not None:
            request.resolve_name = self.server_info().has(CAPABILITY_SYMBOL_NAME_RESOLUTION)
        with translate_rpc_errors():
            response = self._stub.GetSymbol(request)
        if excluded_documents is not None:
            excluded_documents.extend(
                ExcludedDocument(document=d.document, error=d.error) for d in response.excluded_documents
            )

        if response.error:
            # Symbol not found or other error
            return None
        
        return response.symbol
    
    def eval(
        self,
        expression,
        model_hash,
        context_symbol_id=None,
        subject_symbol_id=None,
        unit_system=None,
    ):
        """Evaluate a SysML expression.
        
        Args:
            expression (str): SysML expression (e.g., "2 + 2")
            model_hash (str): Hash from ParseFile response
            context_symbol_id (str, optional): Symbol FQN for context scope
            subject_symbol_id (str, optional): FQN of a part/usage to
                instantiate and evaluate against, so a feature reads that
                object's value rather than the declared default
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in; unset leaves
                each result in the unit its operation gives
            
        Returns:
            Value from expression (int, float, bool, str, Instance, etc.)
            
        Raises:
            ExecutionError: If evaluation fails
            ModelNotFoundError: If the service no longer holds the model
            UnsupportedValueError: If the result cannot be represented on the wire
        """
        if subject_symbol_id:
            # A service that ignores the subject would answer with the declared
            # default, which is indistinguishable from the object's own value.
            require(
                self.server_info(),
                CAPABILITY_EVALUATE_SUBJECT,
                upgrade_remedy(CAPABILITY_EVALUATE_SUBJECT),
            )

        self._require_unit_system(unit_system)

        req = sysml_pb2.EvaluateRequest(
            model_hash=model_hash,
            expression=expression,
            context_symbol_id=context_symbol_id or "",
            subject_symbol_id=subject_symbol_id or "",
            unit_system=unit_system or "",
        )
        
        capabilities = (
            (CAPABILITY_EVALUATE_SUBJECT,) if subject_symbol_id else ()
        ) + self._unit_system_capabilities(unit_system)
        with translate_rpc_errors(
            unimplemented=self._capability_refusal(capabilities)
        ):
            response = self._stub.Evaluate(req)
        
        if response.error:
            wrapped_diags = [Diagnostic(d) for d in response.diagnostics]
            raise ExecutionError(response.error, diagnostics=wrapped_diags)
        
        # Convert protobuf Value to Python type
        return self._value_to_python(response.result)
    
    def instantiate(self, symbol_id, model_hash):
        """Instantiate a part/usage symbol.
        
        Args:
            symbol_id (str): FQN of part/usage to instantiate
            model_hash (str): Hash from ParseFile response
            
        Returns:
            Instance object. Its ``diagnostics`` are the warnings the service
            answered with, and ``complete`` is False when the graph was cut
            short and a feature value names an object the graph does not hold.
            
        Raises:
            ExecutionError: If instantiation fails
            ModelNotFoundError: If the service no longer holds the model
            MissingCapabilityError: If the service predates ``feature_values``
        """
        from opensysml.instance import Instance

        self._require_feature_values()
        req = sysml_pb2.InstantiateRequest(
            model_hash=model_hash,
            symbol_id=symbol_id
        )
        
        with translate_rpc_errors():
            # The stub is one service's, so the count read after it is that service's or later.
            stub = self._stub
            generation = self._service_generation
            response = stub.Instantiate(req)
        
        if response.error:
            wrapped_diags = [Diagnostic(d) for d in response.diagnostics]
            raise ExecutionError(response.error, diagnostics=wrapped_diags)
        
        graph = {inst.id: inst for inst in response.instances}
        return Instance(
            response.instance, graph, _connection=self, _model_hash=model_hash,
            _generation=generation,
            _diagnostics=[Diagnostic(d) for d in response.diagnostics],
            _cutoffs_reported=self.server_info().has(CAPABILITY_GRAPH_CUTOFF_WARNINGS),
        )

    def get_instance(self, instance, model_hash):
        """Fetch one object the service already holds for the model, with the
        graph below it (the GetInstance RPC). It is how to read on from an
        ``InstanceRef``: an object an instantiated graph names but, cut at the
        service's bound, does not hold. Nothing is instantiated.

        Args:
            instance (int | str | InstanceRef | Instance): the object by id or
                reference, or by path: the qualified name it was instantiated
                as (``Garage::car``), its id (``#2``), or a path through
                feature values from either (``Garage::car.wheels[2]``; indexes
                count from 1)
            model_hash (str): Hash from ParseFile response

        Returns:
            Instance: the object, resolving what is reachable from it within
            the bound of one graph

        Raises:
            SymbolNotFoundError: no object has the id or the name
            ValueError: the path reaches no object, or ``instance`` is an
                Instance the model's population does not hold (a verification's,
                or one of a private service since replaced)
            TypeError: ``instance`` is no id, reference or path
            ModelNotFoundError: If the service no longer holds the model
            MissingCapabilityError: If the service predates ``instance_fetch``
        """
        from opensysml.instance import Instance

        obj = _document_object(instance, self, model_hash)
        self._require_instance_fetch()
        self._require_feature_values()
        req = sysml_pb2.GetInstanceRequest(model_hash=model_hash, object=obj)
        with _object_rpc_errors(obj, model_hash):
            stub = self._stub
            generation = self._service_generation
            response = stub.GetInstance(req)
        if response.error:
            wrapped_diags = [Diagnostic(d) for d in response.diagnostics]
            raise ExecutionError(response.error, diagnostics=wrapped_diags)
        graph = {inst.id: inst for inst in response.instances}
        return Instance(
            response.instance, graph, _connection=self, _model_hash=model_hash,
            _generation=generation,
            _diagnostics=[Diagnostic(d) for d in response.diagnostics],
            _cutoffs_reported=self.server_info().has(CAPABILITY_GRAPH_CUTOFF_WARNINGS),
        )

    def instance_paths(self, instance, model_hash):
        """List every root-relative usage path that reaches one object the
        service holds for the model (the InstancePaths RPC): from each object
        ``instantiate`` created, the features walked to reach it, aliases
        through connector ends and reference usages included.

        Args:
            instance (int | str | InstanceRef | Instance): the object by id or
                reference, or by path: the qualified name it was instantiated
                as (``Garage::car``), its id (``#2``), or a path through
                feature values from either (``Garage::car.wheels[2]``; indexes
                count from 1)
            model_hash (str): Hash from ParseFile response

        Returns:
            InstancePaths: a list of InstancePath in traversal order (the roots
            in id order and, from each, depth-first over features in name order
            and the values of a feature in their order) whose ``truncated``
            says whether the service bounded its search short of every path

        Raises:
            SymbolNotFoundError: no object has the id or the name
            ValueError: neither id nor path is given, the path reaches no object,
                or ``instance`` is an Instance the model's population does not hold
            ModelNotFoundError: If the service no longer holds the model
            MissingCapabilityError: If the service predates ``instance_paths``
        """
        from opensysml.instance import InstancePath, InstancePaths

        obj = _document_object(instance, self, model_hash)
        self._require_instance_paths()
        req = sysml_pb2.InstancePathsRequest(model_hash=model_hash, object=obj)
        with _object_rpc_errors(obj, model_hash):
            response = self._stub.InstancePaths(req)
        if response.error:
            wrapped_diags = [Diagnostic(d) for d in response.diagnostics]
            raise ExecutionError(response.error, diagnostics=wrapped_diags)
        return InstancePaths((InstancePath(path) for path in response.paths), truncated=response.truncated)
    
    def execute_action(self, action_symbol_id, model_hash, inputs=None,
                       schedule=None, performer=None, advance=None, seed=None,
                       draws=None, clock_step=0.0, trace=False, events=None,
                       unit_system=None):
        """Execute an action definition.
        
        Args:
            action_symbol_id (str): FQN of action def
            model_hash (str): Hash from ParseFile response
            inputs (dict, optional): Input parameter name → value
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in, as for
                :meth:`eval`; unset leaves each result in the unit its
                operation gives. No value or verdict depends on it
            trace (bool): Whether to return the run's typed execution trace
                (token steps, waits, accepts, decisions, assignments, completion)
                as :attr:`~opensysml.ActionOutputs.trace`; requires the
                ``action_trace`` capability
            events (list[str], optional): Signals or items to post to the
                performer in order, each once every token of the run waits, as
                the REPL's ``%send`` does; the accept waiting for it takes it
                on the next step. Needs ``performer``
            advance (float, optional): Simulated seconds to run for, as
                ``sysml -advance`` does; the action is started and its clock
                moved by this much, and one not completed by then fails with
                the instant it waits for. ``None`` runs it to completion
            seed (int, optional): Seed of the model's own draws (``sysml
                -seed``); the same seed draws the same run
            draws (str, optional): How RandomFunctions draws resolve (``sysml
                -draws``): ``"random"`` (the default), ``"min"``, ``"max"`` or
                ``"average"``
            clock_step (float): Seconds the run's clock ticks by (``sysml
                -clock-step``); 0 is a continuous clock
            schedule (str, optional): Scheduling policy the run resolves its
                choice points under — ``"declared"``, ``"reverse"`` (the
                default) or ``"seed:<n>"`` — spelled as ``sysml -schedule``
                spells it. ``"explore"`` answers with every outcome rather than
                one run's, so it belongs to :meth:`explore_action`
            performer (str, optional): The object the action runs on, as
                ``sysml -action "<action> <object>"`` names it: a part
                definition or usage to make an object of, or a path from one
                into its parts (``"Mission::mission.vehicle"``) — the mission is
                made and the action performed by its vehicle, inside the
                assembly, so what its siblings send over their connectors
                reaches it. Without one the action runs outside any object
            
        Returns:
            ActionOutputs: Output parameter name → value, a ``dict``; an output
                the wire format cannot represent is reported as an
                UnsupportedValueError in its place, so one such output does not
                discard the rest. Its ``performer`` holds the performer's
                attributes as the run left them under ``this.``
                (``'this.level'``), as an explored outcome's outputs spell them;
                empty without a performer; its ``trace`` the run's records when
                requested
            
        Raises:
            ValueError: If the schedule explores, or events are given without a performer
            ExecutionError: If execution fails; a traced failure carries its
                partial ``trace`` and ``trace_dropped``
            ModelNotFoundError: If the service no longer holds the model
            MissingCapabilityError: If an input holds a ``complex`` and the
                service predates ``complex_values``, an :class:`~opensysml.values.Array`,
                :class:`~opensysml.values.Vector` or :class:`~opensysml.values.VectorQuantity`
                and the service predates ``structured_values``, a
                :class:`~opensysml.values.MeasurementRef` and the service predates
                ``measurement_refs``, a :class:`~opensysml.values.Function`
                and the service predates ``function_values``, a
                :class:`~opensysml.values.SetValue` and the service predates
                ``set_values``, a :class:`~opensysml.values.TensorQuantity`
                and the service predates ``tensor_values``, a
                :class:`~opensysml.values.Metaobject` and the service predates
                ``metaobject_values``, a schedule is given and the service
                predates ``schedule``, a performer is given and the service
                predates ``performer``, or a trace is requested and it predates
                ``action_trace``; nothing is sent
            InvalidRequestError: If the schedule names no policy
        """
        _refuse_exploring(schedule, "explore_action")
        if events and not performer:
            raise ValueError("events are posted to the object performing the action: name one with performer")
        response = self._execute_action(action_symbol_id, model_hash, inputs, schedule, performer,
                                        advance=advance, seed=seed, draws=draws, clock_step=clock_step,
                                        trace=trace, events=events, unit_system=unit_system)
        trace_events = tuple(document_event_of(event) for event in response.trace)
        if response.error:
            wrapped_diags = [Diagnostic(d) for d in response.diagnostics]
            raise ExecutionError(response.error, diagnostics=wrapped_diags,
                                 trace=trace_events, trace_dropped=response.trace_dropped)
        
        return ActionOutputs(
            self._values_to_python(response.outputs),
            self._values_to_python(response.performer_attributes),
            dict(response.order_dependent),
            trace=trace_events,
            trace_dropped=response.trace_dropped,
        )

    def explore_action(self, action_symbol_id, model_hash, inputs=None,
                       schedule="explore", performer=None, unit_system=None):
        """Run an action once per valid order of its choice points, within a budget.

        The service replays the action from the start, taking a different
        alternative at some choice point each time, until every order within
        the budget has run. Runs agreeing on their outputs are one outcome; a
        run that failed is an outcome of its own rather than an error of the
        exploration.

        Args:
            action_symbol_id (str): FQN of action def
            model_hash (str): Hash from ParseFile response
            inputs (dict, optional): Input parameter name → value
            schedule (str, optional): ``"explore"`` or
                ``"explore:runs=<n>,depth=<d>"``, bounding the runs made and the
                choice points one run resolves; the service documents the
                defaults
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in, as for
                :meth:`eval`; unset leaves each result in the unit its
                operation gives. No value or verdict depends on it
            performer (str, optional): The object the action runs on, as for
                :meth:`execute_action`; every explored run makes it anew

        Returns:
            Exploration: Every distinct outcome reached and how the exploration
                ended; incomplete, naming the budget, when a budget was hit

        Raises:
            ValueError: If the schedule does not explore
            ExecutionError: If the action could not be explored at all — an
                unknown action, an input of the wrong kind
            ModelNotFoundError: If the service no longer holds the model
            MissingCapabilityError: If the service predates ``schedule_explore``,
                or ``performer`` when a performer is given, or an input needs a
                value capability it lacks; nothing is sent
            InvalidRequestError: If the schedule's options are malformed
        """
        _require_exploring(schedule)
        response = self._execute_action(action_symbol_id, model_hash, inputs, schedule, performer,
                                        unit_system=unit_system)
        return self._exploration_of(response)

    def _execute_action(self, action_symbol_id, model_hash, inputs, schedule, performer,
                        advance=None, seed=None, draws=None, clock_step=0.0, trace=False, events=None,
                        unit_system=None):
        """Send an ExecuteAction request, the schedule's, performer's and unit system's capabilities checked first."""
        pb_inputs = {name: self._python_to_value(val) for name, val in (inputs or {}).items()}
        capabilities = self._run_capabilities(schedule, performer, trace, CAPABILITY_ACTION_TRACE)
        self._require_unit_system(unit_system)
        capabilities = [*capabilities, *self._unit_system_capabilities(unit_system)]
        req = sysml_pb2.ExecuteActionRequest(
            model_hash=model_hash,
            action_symbol_id=action_symbol_id,
            inputs=pb_inputs,
            schedule=schedule or "",
            performer_symbol_id=performer or "",
            draws=draws or "",
            clock_step=clock_step,
            trace=trace,
            events=events or [],
            unit_system=unit_system or "",
        )
        _set_run_options(req, advance, seed)
        with translate_rpc_errors(unimplemented=self._capability_refusal(capabilities)):
            return self._stub.ExecuteAction(req)
    
    def execute_state(self, state_machine_symbol_id, model_hash, events=None,
                      schedule=None, performer=None, trace=False, advance=None,
                      seed=None, draws=None, clock_step=0.0):
        """Execute a state machine.
        
        Args:
            state_machine_symbol_id (str): FQN of state machine def
            model_hash (str): Hash from ParseFile response
            events (list, optional): Event names to process
            schedule (str, optional): Scheduling policy the run resolves its
                choice points under, as for :meth:`execute_action`;
                ``"explore"`` belongs to :meth:`explore_state`
            performer (str, optional): The object the machine runs on, as for
                :meth:`execute_action`: a part definition or usage, or a path
                from one into its parts. An object exhibiting the machine runs
                the machine it exhibits, so its transitions hear what the
                object's siblings send over their connectors
            trace (bool): Whether to return the run's typed execution trace;
                requires the ``state_trace`` capability
            
        Returns:
            dict: {'states_visited': [...], 'final_context': {...}, 'final_time': float,
                'trace': [DocumentEvent, ...], 'trace_dropped': int};
                a context value the wire format cannot represent is reported as
                an UnsupportedValueError in its place; ``final_time`` is the
                run's simulation clock when it ended, in seconds, the instant
                of its last time-triggered transition — 0.0 from a service
                that predates ``final_time``
            
        Raises:
            ValueError: If the schedule explores
            ExecutionError: If execution fails
            ModelNotFoundError: If the service no longer holds the model
            MissingCapabilityError: If a schedule is given and the service
                predates ``schedule``, a performer is given and the service
                predates ``performer``, or trace is requested and it predates
                ``state_trace``; nothing is sent
            InvalidRequestError: If the schedule names no policy
        """
        _refuse_exploring(schedule, "explore_state")
        response = self._execute_state(state_machine_symbol_id, model_hash, events, schedule, performer, trace,
                                       advance=advance, seed=seed, draws=draws, clock_step=clock_step)
        if response.error:
            wrapped_diags = [Diagnostic(d) for d in response.diagnostics]
            raise ExecutionError(
                response.error,
                diagnostics=wrapped_diags,
                trace=tuple(document_event_of(event) for event in response.trace),
                trace_dropped=response.trace_dropped,
            )
        
        return {
            'states_visited': list(response.states_visited),
            'final_context': self._values_to_python(response.final_context),
            'final_time': response.final_time,
            'trace': [document_event_of(event) for event in response.trace],
            'trace_dropped': response.trace_dropped,
            'order_dependent': dict(response.order_dependent),
        }

    def explore_state(self, state_machine_symbol_id, model_hash, events=None,
                      schedule="explore", performer=None):
        """Run a state machine over the events once per valid order of its choice points.

        Runs agreeing on the state they rest in, the states they entered and
        the values they hold are one outcome; see :meth:`explore_action`.

        Args:
            state_machine_symbol_id (str): FQN of state machine def
            model_hash (str): Hash from ParseFile response
            events (list, optional): Event names to process
            schedule (str, optional): ``"explore"`` or
                ``"explore:runs=<n>,depth=<d>"``
            performer (str, optional): The object the machine runs on, as for
                :meth:`execute_state`; every explored run makes it anew

        Returns:
            Exploration: Every distinct outcome reached and how the exploration
                ended

        Raises:
            ValueError: If the schedule does not explore
            ExecutionError: If the machine could not be explored at all
            ModelNotFoundError: If the service no longer holds the model
            MissingCapabilityError: If the service predates ``schedule_explore``,
                or ``performer`` when a performer is given; nothing is sent
            InvalidRequestError: If the schedule's options are malformed
        """
        _require_exploring(schedule)
        response = self._execute_state(state_machine_symbol_id, model_hash, events, schedule, performer)
        return self._exploration_of(response)

    def _execute_state(self, state_machine_symbol_id, model_hash, events, schedule, performer, trace=False,
                       advance=None, seed=None, draws=None, clock_step=0.0):
        """Send an ExecuteState request, the schedule's and performer's capabilities checked first."""
        capabilities = self._run_capabilities(schedule, performer, trace)
        req = sysml_pb2.ExecuteStateRequest(
            model_hash=model_hash,
            state_machine_symbol_id=state_machine_symbol_id,
            events=events or [],
            schedule=schedule or "",
            performer_symbol_id=performer or "",
            trace=trace,
            draws=draws or "",
            clock_step=clock_step,
        )
        _set_run_options(req, advance, seed)
        with translate_rpc_errors(unimplemented=self._capability_refusal(capabilities)):
            return self._stub.ExecuteState(req)

    def _exploration_of(self, response, failure_reason=None):
        """Read the outcomes and status of an explored run, or raise its failure to run at all."""
        if response.error:
            diagnostics = [Diagnostic(d) for d in response.diagnostics]
            raise _failure_of(response.error, failure_reason, diagnostics)
        status = response.exploration
        return Exploration(
            [self._outcome_of(pb) for pb in response.outcomes],
            complete=status.complete,
            runs=status.runs,
            budgets_hit=status.budgets_hit,
            runs_budget=status.runs_budget,
            depth_budget=status.depth_budget,
            probabilities_lower_bound=status.probabilities_lower_bound,
            failed_linearizations=status.failed_linearizations,
            unenumerated=list(status.unenumerated),
            coverage=Coverage.of(status.coverage),
        )

    def _outcome_of(self, pb):
        """Read one wire outcome, an unsupported value kept as its error."""
        probability_range = None
        probability = None
        if pb.HasField("probability_range"):
            probability_range = (pb.probability_range.min, pb.probability_range.max)
            if pb.probability_range.max - pb.probability_range.min <= 1e-12:
                probability = pb.probability_range.min
        return Outcome(
            self._values_to_python(pb.outputs),
            final_state=pb.final_state,
            states_visited=pb.states_visited,
            error=pb.error,
            linearizations=pb.linearizations,
            probability=probability,
            probability_range=probability_range,
            witness=pb.witness,
            diagnostics=[Diagnostic(d) for d in pb.diagnostics],
        )
    
    def list_engines(self, probe=False):
        """List the analysis engines the service answers with, as ``sysml -engines`` does.

        Args:
            probe (bool): Start each external engine's process once and check
                its handshake against its manifest, reporting the outcome as
                its status, as ``sysml -engines -probe`` does

        Returns:
            list[EngineInfo]: One per engine, in name order, with the strength
                it may claim, the questions it answers and whether it can run

        Raises:
            MissingCapabilityError: If the service predates ``engines``;
                nothing is sent
        """
        self._require_engines()
        with translate_rpc_errors(
            unimplemented=self._capability_refusal((CAPABILITY_ENGINES,))
        ):
            response = self._stub.ListEngines(sysml_pb2.ListEnginesRequest(probe=probe))
        return [EngineInfo.of(pb) for pb in response.engines]

    def verify_constraint(self, symbol_id, model_hash, subject_symbol_id=None, engine=None,
                          question=None, arguments=None, named_arguments=None):
        """Ask whether a constraint holds, as the REPL's ``%constraint`` does.

        Args:
            symbol_id (str): FQN of the constraint definition or usage
            model_hash (str): Hash from ParseFile response
            subject_symbol_id (str, optional): FQN of a part/usage to
                instantiate and evaluate against, so the verdict is about
                concrete values rather than declared defaults
            engine (str, optional): The engine to ask, as ``sysml -engine``
                spells it: ``"auto"`` (the default) for the strongest covering
                engine, ``"all"`` for every covering one composed, or one by
                name, whose refusal is then the answer
            question (str, optional): The question to ask: ``"evaluate"`` (the
                default), ``"holds"`` whether the claim holds for every
                assignment the free features can take, or ``"satisfiable"``
                whether any assignment satisfies it. The verdict's ``status``
                says which answer was proved; ``witness`` carries the free
                features' values when the answer is violated or satisfiable,
                and ``error`` says why nothing was decided otherwise
            arguments (list, optional): Positional arguments, as Python values,
                bound to the element's ``in`` parameters in declaration order
            named_arguments (dict, optional): Arguments by parameter name; a
                parameter with a default may be left unbound, one without must
                be bound, and a name no parameter has is refused
        Returns:
            Verdict: The answer. A condition that evaluated to false is that
                answer, not an exception; a failure to evaluate is reported as
                ``verdict.error``.

        Raises:
            WrongKindError: If symbol_id names an element that is not a
                constraint, which is a wrong request rather than a verdict
            ExecutionError: If the request could not be answered at all — an
                unknown symbol, a subject that could not be instantiated
            MissingCapabilityError: If the service cannot verify, an engine is
                given and the service predates ``engines``, or a question other
                than ``"evaluate"`` is given and the service predates
                ``verification_questions``; nothing is sent
            InvalidRequestError: If the engine names none the service registers
            ModelNotFoundError: If the service no longer holds the model
        """
        self._require_verification()
        self._require_engine(engine)
        self._require_question(question)
        self._require_arguments(arguments, named_arguments)
        request = sysml_pb2.VerifyConstraintRequest(
            model_hash=model_hash,
            symbol_id=symbol_id,
            subject_symbol_id=subject_symbol_id or "",
            engine=_engine_field(engine),
            question=_question_field(question),
            arguments=[self._python_to_value(arg) for arg in (arguments or [])],
        )
        for name, arg in (named_arguments or {}).items():
            request.named_arguments[name].CopyFrom(self._python_to_value(arg))
        with translate_rpc_errors(
            unimplemented=self._capability_refusal(
                (CAPABILITY_VERIFICATION,) + self._engine_capabilities(engine)
                + self._question_capabilities(question)
                + self._argument_capabilities(arguments, named_arguments)
            )
        ):
            response = self._stub.VerifyConstraint(request)
        return self._verdict_of(response)

    def verify_requirement(self, symbol_id, model_hash, subject_symbol_id=None, engine=None,
                           question=None, arguments=None, named_arguments=None):
        """Ask whether a requirement is satisfied, as ``%requirement`` does.

        Args:
            symbol_id (str): FQN of the requirement definition or usage
            model_hash (str): Hash from ParseFile response
            subject_symbol_id (str, optional): FQN of a part/usage to
                instantiate and evaluate against
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`
            question (str, optional): The question to ask, as for
                :meth:`verify_constraint`
            arguments (list, optional): Positional arguments, as Python values,
                bound to the element's ``in`` parameters in declaration order
            named_arguments (dict, optional): Arguments by parameter name; a
                parameter with a default may be left unbound, one without must
                be bound, and a name no parameter has is refused
        Returns:
            Verdict: The answer

        Raises:
            WrongKindError: If symbol_id names an element that is not a
                requirement
            ExecutionError: If the request could not be answered at all
            MissingCapabilityError: If the service cannot verify, an engine is
                given and the service predates ``engines``, or a question other
                than ``"evaluate"`` is given and the service predates
                ``verification_questions``; nothing is sent
            InvalidRequestError: If the engine names none the service registers
            ModelNotFoundError: If the service no longer holds the model
        """
        self._require_verification()
        self._require_engine(engine)
        self._require_question(question)
        self._require_arguments(arguments, named_arguments)
        request = sysml_pb2.VerifyRequirementRequest(
            model_hash=model_hash,
            symbol_id=symbol_id,
            subject_symbol_id=subject_symbol_id or "",
            engine=_engine_field(engine),
            question=_question_field(question),
            arguments=[self._python_to_value(arg) for arg in (arguments or [])],
        )
        for name, arg in (named_arguments or {}).items():
            request.named_arguments[name].CopyFrom(self._python_to_value(arg))
        with translate_rpc_errors(
            unimplemented=self._capability_refusal(
                (CAPABILITY_VERIFICATION,) + self._engine_capabilities(engine)
                + self._question_capabilities(question)
                + self._argument_capabilities(arguments, named_arguments)
            )
        ):
            response = self._stub.VerifyRequirement(request)
        return self._verdict_of(response)

    def verify_satisfaction(self, model_hash, symbol_id=None, engine=None, question=None):
        """Ask whether the model's satisfaction assertions hold, as ``%satisfy`` does.

        Each assertion is evaluated against an object of its subject, built for
        the call, so a verdict is about the values that subject holds.

        Args:
            model_hash (str): Hash from ParseFile response
            symbol_id (str, optional): FQN limiting evaluation to the assertions
                stated within that element, or to that element itself when it is
                a named satisfaction assertion. Omitted evaluates every
                assertion the model states.
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`
            question (str, optional): The question to ask, as for
                :meth:`verify_constraint`

        Returns:
            list[Verdict]: One verdict per assertion, in declaration order. A
                model stating no assertion gives an empty list. Each verdict's
                ``verifications`` are the cases verifying its own requirement,
                so a call covering several requirements does not mix them.

        Raises:
            WrongKindError: If symbol_id names an element that can state no
                satisfaction assertion
            ExecutionError: If the request could not be answered at all
            MissingCapabilityError: If the service cannot verify, an engine is
                given and the service predates ``engines``, or a question other
                than ``"evaluate"`` is given and the service predates
                ``verification_questions``; nothing is sent
            InvalidRequestError: If the engine names none the service registers
            ModelNotFoundError: If the service no longer holds the model
        """
        self._require_verification()
        self._require_engine(engine)
        self._require_question(question)
        request = sysml_pb2.VerifySatisfactionRequest(
            model_hash=model_hash,
            symbol_id=symbol_id or "",
            engine=_engine_field(engine),
            question=_question_field(question),
        )
        with translate_rpc_errors(
            unimplemented=self._capability_refusal(
                (CAPABILITY_VERIFICATION,) + self._engine_capabilities(engine)
                + self._question_capabilities(question)
            )
        ):
            response = self._stub.VerifySatisfaction(request)

        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        if response.error:
            raise _failure_of(
                response.error, response.failure_reason, diagnostics
            )
        for pb_verdict in response.verdicts:
            _raise_wrong_kind(pb_verdict, diagnostics)
        instances = self._instances_of(response)
        verifications = _verifications_of(response)
        return [
            Verdict(
                pb_verdict,
                instances=instances,
                diagnostics=diagnostics,
                verifications=_verifications_for(verifications, pb_verdict),
            )
            for pb_verdict in response.verdicts
        ]

    def validate_instance(self, symbol_id, model_hash, engine=None):
        """Check every assertion about an object and the objects it holds, as ``%validate`` does.

        An object of the part named is built for the call, then each asserted
        constraint, each requirement and each satisfaction assertion whose
        subject lies in the object's tree is evaluated against the object
        carrying it — a wheel's constraint against each wheel, not against the
        car. The objects a ``ref`` usage is bound to are checked too, each
        once under the first path that reaches it.

        Args:
            symbol_id (str): FQN of the part definition or usage an object of
                which is validated
            model_hash (str): Hash from ParseFile response
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`

        Returns:
            Validation: One verdict per assertion, naming the object it is
                about by its path from the root, and the object's own verdict.
                A failing assertion is that answer, not an exception; one that
                could not be evaluated is reported as its ``error``.

        Raises:
            ExecutionError: If the request could not be answered at all — an
                unknown symbol, or one no object can be built of
            MissingCapabilityError: If the service cannot verify, or an engine
                is given and the service predates ``engines``; nothing is sent
            InvalidRequestError: If the engine names none the service registers
            ModelNotFoundError: If the service no longer holds the model
        """
        self._require_verification()
        self._require_engine(engine)
        request = sysml_pb2.ValidateInstanceRequest(
            model_hash=model_hash,
            symbol_id=symbol_id,
            engine=_engine_field(engine),
        )
        with translate_rpc_errors(
            unimplemented=self._capability_refusal(
                (CAPABILITY_VERIFICATION,) + self._engine_capabilities(engine)
            )
        ):
            response = self._stub.ValidateInstance(request)

        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        if response.error:
            raise _failure_of(
                response.error, response.failure_reason, diagnostics
            )
        instances = self._instances_of(response)
        verifications = _verifications_of(response)
        verdicts = [
            Verdict(
                pb_verdict,
                instances=instances,
                diagnostics=diagnostics,
                verifications=_verifications_for(verifications, pb_verdict),
            )
            for pb_verdict in response.verdicts
        ]
        summary = None
        if response.HasField("summary"):
            summary = Verdict(
                response.summary,
                instances=instances,
                diagnostics=diagnostics,
                verifications=verifications,
            )
        return Validation(
            verdicts,
            summary,
            instances=instances,
            diagnostics=diagnostics,
            verifications=verifications,
            bounded=response.bounded,
        )

    def calc(self, symbol_id, model_hash, arguments=None, engine=None, unit_system=None):
        """Invoke a calculation, as the REPL's ``%calc`` does.

        Arguments are bound positionally. A calc usage named with no arguments
        binds its inputs from its own members and reports every output feature
        it computes (SysML 7.17).

        Args:
            symbol_id (str): FQN of the calc definition or usage
            model_hash (str): Hash from ParseFile response
            arguments (list, optional): Positional arguments, as Python values
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in, as for
                :meth:`eval`; unset leaves each result in the unit its
                operation gives. No value or verdict depends on it
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`

        Returns:
            CalcResult: The value an invocation returned, or the output features
                a calc usage computed

        Raises:
            WrongKindError: If symbol_id names an element that is not a calc
            ExecutionError: If the calculation could not be evaluated
            MissingCapabilityError: If the service cannot verify, or an
                argument holds a ``complex`` and the service predates
                ``complex_values``, an array, vector or vector quantity and
                the service predates ``structured_values``, a measurement
                reference and the service predates ``measurement_refs``, a
                function and the service predates ``function_values``, a set
                and the service predates ``set_values``, a tensor quantity
                and the service predates ``tensor_values``, a metaobject and
                the service predates ``metaobject_values``, or an engine is
                given and the service predates ``engines``; nothing is sent
            InvalidRequestError: If the engine names none the service registers
            ModelNotFoundError: If the service no longer holds the model
        """
        self._require_verification()
        self._require_engine(engine)
        self._require_unit_system(unit_system)
        request = sysml_pb2.EvaluateCalcRequest(
            model_hash=model_hash,
            symbol_id=symbol_id,
            arguments=[self._python_to_value(arg) for arg in (arguments or [])],
            engine=_engine_field(engine),
            unit_system=unit_system or "",
        )
        with translate_rpc_errors(
            unimplemented=self._capability_refusal((
                CAPABILITY_VERIFICATION,
                CAPABILITY_COMPLEX_VALUES,
                CAPABILITY_STRUCTURED_VALUES,
                CAPABILITY_MEASUREMENT_REFS,
                CAPABILITY_FUNCTION_VALUES,
                CAPABILITY_SET_VALUES,
                CAPABILITY_TENSOR_VALUES,
                CAPABILITY_METAOBJECT_VALUES,
            ) + self._engine_capabilities(engine) + self._unit_system_capabilities(unit_system))
        ):
            response = self._stub.EvaluateCalc(request)

        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        if response.error:
            raise _failure_of(
                response.error, response.failure_reason, diagnostics
            )

        outputs = {}
        for output in response.outputs:
            try:
                outputs[output.name] = self._value_to_python(output.value)
            except UnsupportedValueError as exc:
                outputs[output.name] = exc
        value = None
        if not outputs and response.HasField('result'):
            value = self._value_to_python(response.result)
        return CalcResult(value, outputs, diagnostics=diagnostics, standing=Standing.of(response))

    def run_analysis(self, symbol_id, model_hash, subject=None, arguments=None,
                     named_arguments=None, schedule=None, engine=None, tool_dry_run=False,
                     unit_system=None):
        """Run an analysis case, as the REPL's ``%analysis`` does.

        The subject named is instantiated and bound as the case's subject; a
        usage that binds its own subject needs none. Positional arguments bind
        the case's ``in`` parameters in declaration order, the subject excluded;
        named arguments bind them by name. Its objective and each ``assert
        constraint`` in its body are then checked against what it computed
        (SysML 7.22).

        Args:
            symbol_id (str): FQN of the analysis case definition or usage
            model_hash (str): Hash from ParseFile response
            subject (str, optional): FQN of a part/usage to instantiate and run
                the case on
            arguments (list, optional): Positional arguments, as Python values
            named_arguments (dict, optional): Arguments by parameter name
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in, as for
                :meth:`eval`; unset leaves each result in the unit its
                operation gives. No value or verdict depends on it
            schedule (str, optional): Scheduling policy the actions the case
                performs resolve their choice points under, as for
                :meth:`execute_action`; ``"explore"`` belongs to
                :meth:`explore_analysis`
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`; ``"explore"`` is the exploring
                schedule by another name and belongs to :meth:`explore_analysis`

        Returns:
            AnalysisResult: The outputs the case computed and the verdict of
                its objective and assertions, with each evaluation a trade
                study made of an alternative

        Raises:
            ValueError: If the schedule or the engine explores
            WrongKindError: If symbol_id names an element that is not an
                analysis case
            AnalysisRunError: If the case could not run to its end and left
                something to inspect — the evaluations made before an
                alternative failed, an objective the failure left undecided;
                carries it as :attr:`~opensysml.errors.AnalysisRunError.result`
            ExecutionError: If the request was refused before the run — an
                unknown symbol — or the failure left nothing to report
            MissingCapabilityError: If the service cannot verify, or an
                argument holds a ``complex`` and the service predates
                ``complex_values``, an array, vector or vector quantity and
                the service predates ``structured_values``, a set and the
                service predates ``set_values``, a tensor quantity and the
                service predates ``tensor_values``, a metaobject and the
                service predates ``metaobject_values``, a schedule is given and
                the service predates ``schedule``, or an engine is given and
                the service predates ``engines``; nothing is sent
            InvalidRequestError: If the schedule names no policy, or the
                engine names none the service registers
            ModelNotFoundError: If the service no longer holds the model
        """
        _refuse_exploring(schedule, "explore_analysis")
        if _explore_engine(engine):
            raise ValueError(
                "engine 'explore' answers with every outcome, not one run's "
                "result: use explore_analysis"
            )
        response = self._run_analysis(
            symbol_id, model_hash, subject, arguments, named_arguments, schedule, engine,
            tool_dry_run=tool_dry_run, unit_system=unit_system,
        )

        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        # A request refused before the run, or a failure leaving nothing to report, has no partial result.
        if response.error and not (
            response.outputs or response.verdicts or response.evaluations or response.instances
        ):
            raise _failure_of(response.error, response.failure_reason, diagnostics)

        result = self._analysis_result(response, diagnostics)
        if response.error:
            raise AnalysisRunError(response.error, result, diagnostics=diagnostics)
        return result

    def _analysis_result(self, response, diagnostics):
        """One case run as Python values, from a RunAnalysisResponse."""
        instances = self._instances_of(response)
        by_id = {inst.id: inst for inst in instances}
        # An object the response carries is read as it; one it does not stays an id.
        resolve = lambda instance_id: by_id.get(instance_id, instance_id)  # noqa: E731
        outputs = {}
        for output in response.outputs:
            try:
                outputs[output.name] = value_to_python(output.value, resolve)
            except UnsupportedValueError as exc:
                outputs[output.name] = exc
        verdicts = [
            Verdict(pb_verdict, instances=instances, diagnostics=diagnostics)
            for pb_verdict in response.verdicts
        ]
        result = AnalysisResult(
            outputs,
            verdicts,
            instances=instances,
            diagnostics=diagnostics,
            verifications=_verifications_of(response),
            evaluations=_evaluations_of(response, resolve),
            standing=Standing.of(response),
            tool_dry_run=(
                ToolDryRun(response.tool_dry_run) if response.HasField("tool_dry_run") else None
            ),
        )
        return result

    def explore_analysis(self, symbol_id, model_hash, subject=None, arguments=None,
                         named_arguments=None, schedule="explore", unit_system=None):
        """Run an analysis case once per valid order of the choice points its actions meet.

        Runs agreeing on the case's outputs and on its objective and assertion
        verdicts are one outcome; a verdict is reported among the outcome's
        outputs as ``objective <name>`` or ``assertion <name>``, and what a
        verification case's body answered as ``verdict <case>``. See
        :meth:`explore_action`.

        Args:
            symbol_id (str): FQN of the analysis case definition or usage
            model_hash (str): Hash from ParseFile response
            subject (str, optional): FQN of a part/usage to instantiate and run
                the case on
            arguments (list, optional): Positional arguments, as Python values
            named_arguments (dict, optional): Arguments by parameter name
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in, as for
                :meth:`eval`; unset leaves each result in the unit its
                operation gives. No value or verdict depends on it
            schedule (str, optional): ``"explore"`` or
                ``"explore:runs=<n>,depth=<d>"``

        Returns:
            Exploration: Every distinct outcome reached and how the exploration
                ended

        Raises:
            ValueError: If the schedule does not explore
            WrongKindError: If symbol_id names an element that is not an
                analysis case
            ExecutionError: If the case could not be explored at all — an
                unbound subject, an argument of the wrong kind
            MissingCapabilityError: If the service cannot verify, predates
                ``schedule_explore`` or lacks a value capability an argument
                needs; nothing is sent
            InvalidRequestError: If the schedule's options are malformed
            ModelNotFoundError: If the service no longer holds the model
        """
        _require_exploring(schedule)
        response = self._run_analysis(
            symbol_id, model_hash, subject, arguments, named_arguments, schedule, None,
            unit_system=unit_system,
        )
        return self._exploration_of(response, response.failure_reason)

    def _run_analysis(self, symbol_id, model_hash, subject, arguments,
                      named_arguments, schedule, engine, tool_dry_run=False, unit_system=None):
        """Send a RunAnalysis request, its capabilities checked first."""
        self._require_verification()
        self._require_schedule(schedule)
        self._require_engine(engine)
        self._require_unit_system(unit_system)
        request = sysml_pb2.RunAnalysisRequest(
            model_hash=model_hash,
            symbol_id=symbol_id,
            subject_symbol_id=subject or "",
            arguments=[self._python_to_value(arg) for arg in (arguments or [])],
            schedule=schedule or "",
            engine=_engine_field(engine),
            tool_dry_run=tool_dry_run,
            unit_system=unit_system or "",
        )
        for name, arg in (named_arguments or {}).items():
            request.named_arguments[name].CopyFrom(self._python_to_value(arg))
        with translate_rpc_errors(
            unimplemented=self._capability_refusal([
                CAPABILITY_VERIFICATION,
                CAPABILITY_COMPLEX_VALUES,
                CAPABILITY_STRUCTURED_VALUES,
                CAPABILITY_MEASUREMENT_REFS,
                CAPABILITY_SET_VALUES,
                CAPABILITY_TENSOR_VALUES,
                CAPABILITY_METAOBJECT_VALUES,
                *self._schedule_capabilities(schedule),
                *self._engine_capabilities(engine),
                *self._unit_system_capabilities(unit_system),
            ])
        ):
            return self._stub.RunAnalysis(request)

    def run_sweep(self, symbol_id, model_hash, ranges, subject=None,
                  arguments=None, named_arguments=None, samples=0, seed=0, engine=None):
        """Run an analysis case or calc once per row of a parameter sweep.

        Every row is an ordinary run of that target with the swept parameters
        bound to the row's values and the other arguments as given, so nothing
        about how one run executes changes. Several ranges make one row per
        point of their cartesian product, the first varying slowest. Passing
        ``samples`` draws that many rows uniformly from each range instead of
        stepping through it, in draw order, from ``seed``: the same seed draws
        the same table. A run that failed is a row carrying its error.

        Args:
            symbol_id (str): FQN of the analysis case or calc
            model_hash (str): Hash from ParseFile response
            ranges (dict): Range per swept parameter, as
                ``{"speed": (0, 10, 2)}`` or ``{"speed": (0.0, 10.0)}`` where
                the rows are drawn; a range between whole numbers steps by one
                where it states no step, one with a fractional endpoint must
                state one; the values are typed by the parameter they bind
            subject (str, optional): FQN of a part/usage to instantiate and run
                an analysis case on
            arguments (list, optional): Positional arguments every row binds
            named_arguments (dict, optional): Arguments by name every row binds
            samples (int, optional): Rows to draw rather than step through
            seed (int, optional): Seed the draws are taken from
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`

        Returns:
            SweepTable: One row per run, in the order the runs were made

        Raises:
            WrongKindError: If symbol_id names neither an analysis case nor a
                calc
            ExecutionError: If no run followed from the request — a parameter
                the target does not declare, a range no values follow from, a
                sample count of none, more runs than the service's budget, an
                engine that does not answer sweeps
            MissingCapabilityError: If the service cannot verify, or an engine
                is given and the service predates ``engines``; nothing is sent
            InvalidRequestError: If the engine names none the service registers
            ModelNotFoundError: If the service no longer holds the model
        """
        self._require_verification()
        self._require_engine(engine)
        request = sysml_pb2.RunSweepRequest(
            model_hash=model_hash,
            symbol_id=symbol_id,
            subject_symbol_id=subject or "",
            arguments=[self._python_to_value(arg) for arg in (arguments or [])],
            samples=samples,
            seed=seed,
            engine=_engine_field(engine),
        )
        for name, arg in (named_arguments or {}).items():
            request.named_arguments[name].CopyFrom(self._python_to_value(arg))
        for name, bounds in (ranges or {}).items():
            request.ranges.append(self._sweep_range(name, bounds))
        with translate_rpc_errors(
            unimplemented=self._capability_refusal(
                (CAPABILITY_VERIFICATION, CAPABILITY_COMPLEX_VALUES, CAPABILITY_STRUCTURED_VALUES)
                + self._engine_capabilities(engine)
            )
        ):
            response = self._stub.RunSweep(request)

        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        if response.error:
            raise _failure_of(
                response.error, response.failure_reason, diagnostics
            )
        return self._sweep_table(response, diagnostics)

    def _sweep_table(self, response, diagnostics):
        """The rows of a RunSweepResponse as Python values."""
        instances = self._instances_of(response)
        rows = [
            self._sweep_row(row, instances, diagnostics)
            for row in response.rows
        ]
        return SweepTable(
            rows, list(response.parameters), sampled=response.sampled,
            seed=response.seed, instances=instances, diagnostics=diagnostics,
            standing=Standing.of(response),
        )

    def run_runs(self, model_hash, action=None, analysis=None, runs=1, seed=None, draws=None,
                 clock_step=0.0, observe=(), inputs=None, performer=None, subject=None,
                 arguments=None, named_arguments=None, engine=None):
        """Run an action, or a Simulation::MonteCarlo case, ``runs`` times.

        Every run is an ordinary run in a context of its own, drawing its
        modeled randomness from a seed derived from ``seed``: the same seed
        makes the same runs. A run that failed is a row carrying its error.

        Args:
            model_hash (str): Hash from ParseFile response
            action (str, optional): FQN of the action to run; give this or
                ``analysis``
            analysis (str, optional): FQN of the Monte Carlo analysis case
            runs (int): How many runs to make
            seed (int, optional): Seed the runs draw from; required unless
                ``draws`` fixes them
            draws (str, optional): ``random`` (the default), ``min``, ``max``
                or ``average``
            clock_step (float, optional): Clock step of each run; 0 keeps the default
            observe (list[str], optional): The action's features each run
                reports, ``clock`` for the time it completed at; none reports
                every feature and the clock
            inputs (dict, optional): The action's input parameters by name
            performer (str, optional): FQN of the part whose object performs
                the action
            subject (str, optional): FQN of a part/usage to instantiate as the
                case's subject
            arguments (list, optional): Positional arguments of the case
            named_arguments (dict, optional): Arguments of the case by name
            engine (str, optional): The engine to ask

        Returns:
            RunsResult: The table, each observable's distribution and a case's
            conclusion over the sample

        Raises:
            ExecutionError: If no run followed from the request
            MissingCapabilityError: If the service predates ``runs``
            InvalidRequestError: If neither or both of action and analysis are
                given, runs is not positive, random draws have no seed, or the
                draw policy names none
            ModelNotFoundError: If the service no longer holds the model
        """
        capabilities = [CAPABILITY_RUNS]
        if performer:
            capabilities.append(CAPABILITY_PERFORMER)
        for capability in capabilities:
            require(self.server_info(), capability, upgrade_remedy(capability))
        self._require_engine(engine)
        request = sysml_pb2.RunRunsRequest(
            model_hash=model_hash,
            action_symbol_id=action or "",
            analysis_symbol_id=analysis or "",
            inputs={name: self._python_to_value(val) for name, val in (inputs or {}).items()},
            performer_symbol_id=performer or "",
            subject_symbol_id=subject or "",
            arguments=[self._python_to_value(arg) for arg in (arguments or [])],
            runs=int(runs),
            draws=draws or "",
            clock_step=float(clock_step),
            observe=list(observe),
            engine=_engine_field(engine),
        )
        if seed is not None:
            request.seed = int(seed)
        for name, arg in (named_arguments or {}).items():
            request.named_arguments[name].CopyFrom(self._python_to_value(arg))
        with translate_rpc_errors(unimplemented=self._capability_refusal(tuple(capabilities))):
            response = self._stub.RunRuns(request)
        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        if response.error:
            raise _failure_of(response.error, response.failure_reason, diagnostics)
        return self._runs_result(response, diagnostics)

    def _runs_result(self, response, diagnostics):
        """The runs of a RunRunsResponse as Python values."""
        instances = self._instances_of(response)
        by_id = {inst.id: inst for inst in instances}
        resolve = lambda instance_id: by_id.get(instance_id, instance_id)  # noqa: E731
        rows = [self._sweep_row(row, instances, diagnostics) for row in response.rows]
        outputs = {}
        for output in response.outputs:
            try:
                outputs[output.name] = value_to_python(output.value, resolve)
            except UnsupportedValueError as exc:
                outputs[output.name] = exc
        verdicts = [
            Verdict(pb_verdict, instances=instances, diagnostics=diagnostics)
            for pb_verdict in response.verdicts
        ]
        return RunsResult(
            rows, response.observables, [RunDistribution.of(d) for d in response.distributions],
            response.lines, outputs, verdicts, response.unconcluded, instances,
            Standing.of(response), response.seed if response.HasField("seed") else None,
            diagnostics,
        )

    def self_check(self, model_hash, packages=()):
        """Apply the SysMLValidation constraints, and those of the rule
        packages named, reflectively to every element of the model, as
        ``sysml -self-check`` does.

        Args:
            model_hash (str): Hash from ParseFile response
            packages (list[str], optional): FQNs of packages whose constraint
                definitions apply after the bundled ones (``-self-check-package``)

        Returns:
            SelfCheckResult: Every finding and the counts over them

        Raises:
            ExecutionError: If a package named is not declared
            MissingCapabilityError: If the service predates ``self_check``
            ModelNotFoundError: If the service no longer holds the model
        """
        require(self.server_info(), CAPABILITY_SELF_CHECK, upgrade_remedy(CAPABILITY_SELF_CHECK))
        request = sysml_pb2.SelfCheckRequest(model_hash=model_hash, self_check_package=list(packages))
        with translate_rpc_errors(unimplemented=self._capability_refusal((CAPABILITY_SELF_CHECK,))):
            response = self._stub.SelfCheck(request)
        if response.error:
            raise ExecutionError(response.error, diagnostics=[Diagnostic(d) for d in response.diagnostics])
        return self_check_result(response)

    def record_run(self, symbol_id, model_hash, subject=None, arguments=None, named_arguments=None,
                   into=None, ranges=None, runs=0, seed=None, engine=None):
        """Run an analysis case and record the runs into the model as
        AnalysisRecords declarations, as ``sysml -record-run`` does.

        With neither ``ranges`` nor ``runs`` the case runs once; ``ranges`` runs
        it once per row as :meth:`run_sweep` does and records each completed
        row; ``runs`` runs it that many times as :meth:`run_runs` does a Monte
        Carlo case and records each completed run and the sample's conclusion.

        Args:
            symbol_id (str): FQN of the analysis case
            model_hash (str): Hash from ParseFile response
            subject (str, optional): FQN of a part/usage to instantiate as the subject
            arguments (list, optional): Positional arguments
            named_arguments (dict, optional): Arguments by name
            into (str, optional): Package the records go into
                (``-record-into``); none is a Records package beside the
                package enclosing the case's own
            ranges (dict, optional): Ranges as :meth:`run_sweep` takes them
            runs (int, optional): Monte Carlo runs to make and record
            seed (int, optional): Seed of the sample's draws; required with runs
            engine (str, optional): The engine to ask

        Returns:
            Recording: The runs' report, what the model gained and the
            notation the records were written into

        Raises:
            ExecutionError: If nothing was recorded: the case could not run,
                no run completed, or the records would not analyze cleanly
            MissingCapabilityError: If the service predates ``record_run``
            ModelNotFoundError: If the service no longer holds the model
        """
        require(self.server_info(), CAPABILITY_RECORD_RUN, upgrade_remedy(CAPABILITY_RECORD_RUN))
        self._require_engine(engine)
        request = sysml_pb2.RecordRunRequest(
            model_hash=model_hash,
            analysis_symbol_id=symbol_id,
            subject_symbol_id=subject or "",
            arguments=[self._python_to_value(arg) for arg in (arguments or [])],
            engine=_engine_field(engine),
            record_into=into or "",
            runs=int(runs),
            accept_documents=True,
        )
        if seed is not None:
            request.seed = int(seed)
        for name, arg in (named_arguments or {}).items():
            request.named_arguments[name].CopyFrom(self._python_to_value(arg))
        for name, bounds in (ranges or {}).items():
            request.ranges.append(self._sweep_range(name, bounds))
        with translate_rpc_errors(unimplemented=self._capability_refusal((CAPABILITY_RECORD_RUN,))):
            response = self._stub.RecordRun(request)
        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        if response.error:
            raise _failure_of(response.error, response.failure_reason, diagnostics)
        run = sweep = sample = None
        if response.HasField("run"):
            run = self._analysis_result(response.run, [Diagnostic(d) for d in response.run.diagnostics])
        if response.HasField("sweep"):
            sweep = self._sweep_table(response.sweep, [Diagnostic(d) for d in response.sweep.diagnostics])
        if response.HasField("sample"):
            sample = self._runs_result(response.sample, [Diagnostic(d) for d in response.sample.diagnostics])
        return Recording(
            run, sweep, sample, response.package, response.definition, response.records,
            response.source, response.content,
            [RecordedDocument(d.name, d.content) for d in response.documents],
            response.skipped, response.reasons, response.model_hash, diagnostics,
        )

    def _sweep_range(self, name, bounds):
        """One parameter's range as the wire states it: two endpoints, or three
        where the range states the step it advances by."""
        if len(bounds) not in (2, 3):
            raise InvalidRequestError(
                f"range of {name} takes (from, to) or (from, to, step), "
                f"not {len(bounds)} value(s)"
            )
        pb_range = sysml_pb2.SweepRange(parameter=name)
        pb_range.start.CopyFrom(self._python_to_value(bounds[0]))
        pb_range.end.CopyFrom(self._python_to_value(bounds[1]))
        if len(bounds) == 3:
            pb_range.step.CopyFrom(self._python_to_value(bounds[2]))
        return pb_range

    def _sweep_row(self, row, instances, diagnostics):
        """One run of a sweep as Python values."""
        by_id = {inst.id: inst for inst in instances}
        resolve = lambda instance_id: by_id.get(instance_id, instance_id)  # noqa: E731
        inputs = {}
        outputs = {}
        for target, source in ((inputs, row.inputs), (outputs, row.outputs)):
            for entry in source:
                try:
                    target[entry.name] = value_to_python(entry.value, resolve)
                except UnsupportedValueError as exc:
                    target[entry.name] = exc
        verdicts = [
            Verdict(pb_verdict, instances=instances, diagnostics=diagnostics)
            for pb_verdict in row.verdicts
        ]
        return SweepRow(
            inputs, outputs, verdicts, row.elapsed_micros / 1e6,
            error=row.error, evaluations=_evaluations_of(row, resolve),
        )

    def _require_verification(self):
        """Refuse a verification the connected service does not implement."""
        require(
            self.server_info(),
            CAPABILITY_VERIFICATION,
            upgrade_remedy(CAPABILITY_VERIFICATION),
        )

    def _require_engines(self):
        """Refuse to ask about engines a service without ``engines`` does not list."""
        require(self.server_info(), CAPABILITY_ENGINES, upgrade_remedy(CAPABILITY_ENGINES))

    def _require_engine(self, engine):
        """Refuse to send an engine selection a service without ``engines`` would run under auto."""
        for capability in self._engine_capabilities(engine):
            require(self.server_info(), capability, upgrade_remedy(capability))

    @staticmethod
    def _engine_capabilities(engine):
        """The capabilities an engine selection needs of the service: none for auto."""
        needed = []
        if _engine_field(engine):
            needed.append(CAPABILITY_ENGINES)
        if _explore_engine(engine):
            needed.append(CAPABILITY_SCHEDULE_EXPLORE)
        return tuple(needed)

    def _require_question(self, question):
        """Refuse to send a question a service without ``verification_questions`` would evaluate."""
        for capability in self._question_capabilities(question):
            require(self.server_info(), capability, upgrade_remedy(capability))

    def _require_arguments(self, arguments, named_arguments):
        """Refuse to send argument bindings a service without ``verification_arguments`` would ignore."""
        for capability in self._argument_capabilities(arguments, named_arguments):
            require(self.server_info(), capability, upgrade_remedy(capability))

    @staticmethod
    def _argument_capabilities(arguments, named_arguments):
        """The capabilities verification arguments need of the service: none when there are none."""
        needed = []
        if arguments or named_arguments:
            needed.append(CAPABILITY_VERIFICATION_ARGUMENTS)
        return tuple(needed)

    @staticmethod
    def _question_capabilities(question):
        """The capabilities a question needs of the service: none for evaluate."""
        needed = []
        if _question_field(question):
            needed.append(CAPABILITY_VERIFICATION_QUESTIONS)
        return tuple(needed)

    def _capability_refusal(self, capabilities):
        """Translate a capability-gated UNIMPLEMENTED into the preflight error."""
        capabilities = tuple(capabilities)
        if not capabilities:
            return None

        def refused(details):
            capability = next(
                (name for name in capabilities if name in details),
                capabilities[0],
            )
            return MissingCapabilityError(
                capability,
                self.server_info(),
                upgrade_remedy(capability),
            )

        return refused

    def _verdict_of(self, response):
        """Wrap a single-verdict verification response, raising its failure."""
        diagnostics = [Diagnostic(d) for d in response.diagnostics]
        if response.error:
            raise ExecutionError(response.error, diagnostics=diagnostics)
        _raise_wrong_kind(response.verdict, diagnostics)
        return Verdict(
            response.verdict,
            instances=self._instances_of(response),
            diagnostics=diagnostics,
            verifications=_verifications_of(response),
        )

    def _require_complex_values(self):
        """Refuse to send a complex a service without ``complex_values`` would read as null."""
        require(
            self.server_info(),
            CAPABILITY_COMPLEX_VALUES,
            upgrade_remedy(CAPABILITY_COMPLEX_VALUES),
        )

    def _require_structured_values(self):
        """Refuse to send an array, vector or vector quantity a service without ``structured_values`` would read as null."""
        require(
            self.server_info(),
            CAPABILITY_STRUCTURED_VALUES,
            upgrade_remedy(CAPABILITY_STRUCTURED_VALUES),
        )

    def _require_measurement_refs(self):
        """Refuse to send a measurement reference a service without ``measurement_refs`` would read as null."""
        require(
            self.server_info(),
            CAPABILITY_MEASUREMENT_REFS,
            upgrade_remedy(CAPABILITY_MEASUREMENT_REFS),
        )

    def _require_function_values(self):
        """Refuse to send a function a service without ``function_values`` would read as null."""
        require(
            self.server_info(),
            CAPABILITY_FUNCTION_VALUES,
            upgrade_remedy(CAPABILITY_FUNCTION_VALUES),
        )

    def _require_metaobject_values(self):
        """Refuse to send a metaobject a service without ``metaobject_values`` would read as null."""
        require(
            self.server_info(),
            CAPABILITY_METAOBJECT_VALUES,
            upgrade_remedy(CAPABILITY_METAOBJECT_VALUES),
        )

    def _require_infinity_value(self):
        """Refuse to send the unbounded value ``*`` a service without ``infinity_value`` would read as null."""
        require(
            self.server_info(),
            CAPABILITY_INFINITY_VALUE,
            upgrade_remedy(CAPABILITY_INFINITY_VALUE),
        )

    def _require_big_int_values(self, value):
        """Refuse to send an Integer beyond int64 a service without ``big_int_values`` would read as null."""
        if pb_holds_big_int(value):
            require(
                self.server_info(),
                CAPABILITY_BIG_INT_VALUES,
                upgrade_remedy(CAPABILITY_BIG_INT_VALUES),
            )
        return value

    def _require_exact_values(self, value):
        """Refuse to send a big Integer or exact Rational a service without its capability would read as null.

        Every exact Rational travels as ``rational_value``; to a service without
        ``rational_values`` one a double holds exactly travels as that double.
        """
        self._require_big_int_values(value)
        if pb_holds_rational(value) and not self.server_info().has(CAPABILITY_RATIONAL_VALUES):
            rationals_as_reals(value)
        if pb_holds_rational(value):
            require(
                self.server_info(),
                CAPABILITY_RATIONAL_VALUES,
                upgrade_remedy(CAPABILITY_RATIONAL_VALUES),
            )
        return value

    def _require_schedule(self, schedule):
        """Refuse to send a schedule a service without ``schedule`` would run under the default."""
        for capability in self._schedule_capabilities(schedule):
            require(self.server_info(), capability, upgrade_remedy(capability))

    def _require_unit_system(self, unit_system):
        """Require ``unit_system`` of the service when a unit system is named.

        A service that ignores the field would answer in the default units,
        which reads as a result in the system asked for.
        """
        if unit_system:
            require(
                self.server_info(),
                CAPABILITY_UNIT_SYSTEM,
                upgrade_remedy(CAPABILITY_UNIT_SYSTEM),
            )

    @staticmethod
    def _unit_system_capabilities(unit_system):
        """The capability a unit system needs of the service: none when unset."""
        return (CAPABILITY_UNIT_SYSTEM,) if unit_system else ()

    def _run_capabilities(self, schedule, performer, trace=False, trace_capability=CAPABILITY_STATE_TRACE):
        """The capabilities a run's schedule, performer and trace need, each required of the service."""
        capabilities = self._schedule_capabilities(schedule)
        if performer:
            capabilities.append(CAPABILITY_PERFORMER)
        if trace:
            capabilities.append(trace_capability)
        for capability in capabilities:
            require(self.server_info(), capability, upgrade_remedy(capability))
        return capabilities

    @staticmethod
    def _schedule_capabilities(schedule):
        """The capabilities a schedule spelling needs of the service: none for the default."""
        capabilities = []
        if schedule:
            capabilities.append(CAPABILITY_SCHEDULE)
        if _explores(schedule):
            capabilities.append(CAPABILITY_SCHEDULE_EXPLORE)
        return capabilities

    def _require_set_values(self):
        """Refuse to send a set a service without ``set_values`` would read as null."""
        require(
            self.server_info(),
            CAPABILITY_SET_VALUES,
            upgrade_remedy(CAPABILITY_SET_VALUES),
        )

    def _require_tensor_values(self):
        """Refuse to send a tensor quantity a service without ``tensor_values`` would read as null."""
        require(
            self.server_info(),
            CAPABILITY_TENSOR_VALUES,
            upgrade_remedy(CAPABILITY_TENSOR_VALUES),
        )

    def _require_feature_values(self):
        """Refuse instances from a service that populates only the removed `slots` field."""
        require(
            self.server_info(),
            CAPABILITY_FEATURE_VALUES,
            upgrade_remedy(CAPABILITY_FEATURE_VALUES),
        )

    def _require_instance_fetch(self):
        """Refuse to fetch an object from a service without the GetInstance RPC."""
        require(
            self.server_info(),
            CAPABILITY_INSTANCE_FETCH,
            upgrade_remedy(CAPABILITY_INSTANCE_FETCH),
        )

    def _require_instance_paths(self):
        """Refuse to list paths from a service without the InstancePaths RPC."""
        require(
            self.server_info(),
            CAPABILITY_INSTANCE_PATHS,
            upgrade_remedy(CAPABILITY_INSTANCE_PATHS),
        )

    def _instances_of(self, response):
        """Wrap the instance graph a verification returned, roots first."""
        from opensysml.instance import Instance

        if response.instances:
            self._require_feature_values()
        graph = {inst.id: inst for inst in response.instances}
        wrappers = {}
        return [
            Instance(pb_inst, graph, _wrappers=wrappers)
            for pb_inst in response.instances
        ]

    def _python_to_value(self, py_value):
        """Convert Python type to protobuf Value."""
        from opensysml.instance import Instance
        
        if isinstance(py_value, bool):
            return sysml_pb2.Value(bool_value=py_value)
        elif isinstance(py_value, InstanceRef):
            return sysml_pb2.Value(instance_id=py_value.id)
        elif isinstance(py_value, int):
            return self._require_big_int_values(integer_to_pb(py_value))
        elif isinstance(py_value, Fraction):
            return self._require_exact_values(rational_value_to_pb(py_value))
        elif isinstance(py_value, float):
            return sysml_pb2.Value(real_value=py_value)
        elif isinstance(py_value, complex):
            self._require_complex_values()
            return sysml_pb2.Value(complex=sysml_pb2.Complex(
                real=py_value.real, imaginary=py_value.imag,
            ))
        elif isinstance(py_value, str):
            return sysml_pb2.Value(string_value=py_value)
        elif py_value is None:
            return sysml_pb2.Value(null="")
        elif isinstance(py_value, Instance):
            self._refuse_stale(py_value)
            return sysml_pb2.Value(instance_id=py_value.id)
        elif isinstance(py_value, Quantity):
            return self._require_exact_values(sysml_pb2.Value(quantity=py_value.to_pb()))
        elif isinstance(py_value, _Infinity):
            self._require_infinity_value()
            return sysml_pb2.Value(infinity=True)
        elif isinstance(py_value, MeasurementRef):
            self._require_measurement_refs()
            return sysml_pb2.Value(measurement_ref=py_value.to_pb())
        elif isinstance(py_value, Function):
            self._require_function_values()
            return sysml_pb2.Value(function=py_value.to_pb())
        elif isinstance(py_value, Metaobject):
            self._require_metaobject_values()
            return sysml_pb2.Value(metaobject=py_value.to_pb())
        elif isinstance(py_value, Array):
            self._require_structured_values()
            return sysml_pb2.Value(array=py_value.to_pb(self._python_to_value))
        elif isinstance(py_value, Vector):
            self._require_structured_values()
            return self._require_exact_values(sysml_pb2.Value(vector=py_value.to_pb()))
        elif isinstance(py_value, VectorQuantity):
            self._require_structured_values()
            return self._require_exact_values(sysml_pb2.Value(vector_quantity=py_value.to_pb()))
        elif isinstance(py_value, (SetValue, set, frozenset)):
            self._require_set_values()
            return sysml_pb2.Value(set=SetValue(py_value).to_pb(self._python_to_value))
        elif isinstance(py_value, TensorQuantity):
            self._require_tensor_values()
            return self._require_exact_values(sysml_pb2.Value(tensor_quantity=py_value.to_pb()))
        elif isinstance(py_value, EnumLiteral):
            literal = sysml_pb2.EnumLiteral(
                literal_id=py_value.literal_id,
                enumeration_id=py_value.enumeration_id,
                name=py_value.name,
            )
            if py_value.value is not None:
                literal.value.CopyFrom(self._python_to_value(py_value.value))
            return sysml_pb2.Value(enum_literal=literal)
        elif isinstance(py_value, list):
            elements = [self._python_to_value(v) for v in py_value]
            return sysml_pb2.Value(sequence=sysml_pb2.ValueSequence(elements=elements))
        else:
            raise ValueError(f"Unsupported Python type: {type(py_value)}")
    
    def _value_to_python(self, pb_value):
        """Convert protobuf Value to Python type.

        Instance references outside an Instantiate response are returned as an
        :class:`InstanceRef`; there is no instance graph to resolve them against.
        """
        return value_to_python(pb_value)

    def _values_to_python(self, pb_values):
        """Convert a name → Value map, keeping an unsupported value as its error.

        Mirrors Instance.feature_values: one value the wire format cannot represent must
        not discard the entries around it.
        """
        result = {}
        for name, pb_value in pb_values.items():
            try:
                result[name] = self._value_to_python(pb_value)
            except UnsupportedValueError as exc:
                result[name] = exc
        return result
    
    def _running_service_info(self, timeout=5.0):
        """Ask the service already listening what it is, over a channel of its own.

        Args:
            timeout (float): RPC timeout in seconds

        Returns:
            ServerInfo or None: What it reported; ``answered`` is False when it
                predates the handshake, which is itself an answer, and None when
                the call failed, so nothing was learned
        """
        channel, stub = self._open_transport()
        try:
            response = stub.GetServerInfo(
                sysml_pb2.ServerInfoRequest(), timeout=timeout
            )
        except grpc.RpcError as e:
            if e.code() != grpc.StatusCode.UNIMPLEMENTED:
                return None
            return ServerInfo(
                version='',
                capabilities=frozenset(),
                answered=False,
                origin=self._origin,
                user_library_configured=False,
            )
        finally:
            channel.close()
        return ServerInfo(
            version=response.version,
            capabilities=frozenset(response.capabilities),
            answered=True,
            origin=self._origin,
            user_library_configured=response.user_library_configured,
        )

    def _required_release(self):
        """Release tag the service must report, or None if none is required.

        An unresolvable 'latest' requires nothing, as for the binary cache. The
        answer is resolved once, so every check of a connection uses the same one.
        """
        if self._resolved_release is _UNRESOLVED:
            if self._version != 'latest':
                self._resolved_release = self._version
            else:
                try:
                    self._resolved_release = resolve_latest_version()
                except ConnectionError:
                    self._resolved_release = None
        return self._resolved_release

    def _ensure_service(self):
        """Join this interpreter's private service, starting it if there is none.

        The child is given its port by the kernel and reports it, so no free port
        is chosen here and then competed for, and there is no fixed port to
        collide on. The last connection to release it stops it; so does the exit
        of this process, however it exits.

        Raises:
            ConnectionError: If a child cannot be started, or does not serve
        """
        self._adopt(_join_private_service(
            self._version, self._required_release(), self._user_library_path
        ))
        atexit.register(self._cleanup_service)

    def _adopt(self, service):
        """Take a private service, already held, as the one this connection calls."""
        self._private = service
        if service.token is not None:
            self._token = service.token
        self.host, self.port = split_target(service.address)
        self._service_address = ServiceAddress('http', self.host, self.port)
        self._address = service.address
        self._origin = f"{service.binary_path}, started by this client"

    def _cleanup_service(self):
        """Release this connection's hold, stopping the child if it was the last.

        The hold is dropped before the child is stopped, so a second call cannot
        stop it twice, and a connection that holds nothing stops nothing.
        """
        # Under the lock a replacement is swapped in under, so the one released is the one held.
        with _private_services_lock:
            if self._cleaned_up or self._private is None:
                return
            self._cleaned_up = True
            service, self._private = self._private, None
        _release_private_service(service)


def _document_object(instance, connection, model_hash):
    """The DocumentObject naming an object of the model by path (a str) or by
    id (an int, an InstanceRef, or an Instance that model's population holds).
    A bare id names whatever the service now holds under it."""
    from opensysml.instance import Instance

    if isinstance(instance, str):
        return sysml_pb2.DocumentObject(path=instance)
    if isinstance(instance, Instance):
        # Other populations number their objects apart, so the id alone would name another object.
        if instance._connection is not connection or instance._model_hash != model_hash:
            raise ValueError(
                f"{instance} is not an object this model holds: it was not instantiated or fetched "
                "from the model over this connection, and its id may be another object's there"
            )
        connection._refuse_stale(instance)
        # The service refuses the reference once the population that answered it is gone.
        return sysml_pb2.DocumentObject(instance_id=instance.id, generation=instance._pb.generation)
    if isinstance(instance, InstanceRef):
        instance = instance.id
    if isinstance(instance, bool) or not isinstance(instance, int):
        raise TypeError(
            f"an object is named by id, InstanceRef, Instance or path, not {type(instance).__name__}"
        )
    return sysml_pb2.DocumentObject(instance_id=instance)


@contextmanager
def _object_rpc_errors(obj, model_hash):
    """translate_rpc_errors for a call naming ``obj`` in a model: a NOT_FOUND
    is the model's when the service says so of this hash, and else a
    SymbolNotFoundError naming the object as asked for, in the service's words."""
    try:
        yield
    except grpc.RpcError as exc:
        if isinstance(exc, grpc.Call) and exc.code() == grpc.StatusCode.NOT_FOUND:
            details = exc.details() or ""
            # The whole sentence, not a search: a quoted name in a path may spell anything.
            if details and details != f"model not found: {model_hash}":
                name = obj.path if obj.path else f"#{obj.instance_id}"
                raise SymbolNotFoundError(name, message=details) from exc
        raise from_rpc_error(exc) from exc


def _lookup_kind(name):
    """The ``LookupKind`` of a lookup by ``name``, or else by id."""
    if name is not None:
        return sysml_pb2.LOOKUP_KIND_QUALIFIED_NAME
    return sysml_pb2.LOOKUP_KIND_ELEMENT_ID


def _one_lookup(legacy, single, name, id):
    """The one string a lookup names its element by, of the legacy form or a stated kind."""
    given = [value for value in (single, name, id) if value is not None]
    if len(given) != 1:
        raise ValueError(f"give exactly one of {legacy}, name and id")
    return given[0]
