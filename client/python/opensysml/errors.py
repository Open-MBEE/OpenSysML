"""Exception hierarchy for opensysml.

Every failure a caller can act on is a :class:`OpenSysMLError`, including the ones
the service reports over gRPC: :func:`from_rpc_error` translates a status code
into the class for it at the client boundary and keeps the original
``grpc.RpcError`` as ``__cause__``. A script therefore never has to ``import
grpc`` and switch on status codes to tell a missing file from a dead service.
"""

import builtins
from contextlib import contextmanager
from typing import TYPE_CHECKING

import grpc

if TYPE_CHECKING:
    from opensysml.document import DocumentEvent


class OpenSysMLError(Exception):
    """Base class for all opensysml errors."""


class ConnectionError(OpenSysMLError, builtins.ConnectionError):
    """Raised when the client cannot connect to or start the sysml-grpc service.

    Also a built-in :class:`ConnectionError`, for the same reason
    :class:`ExecutionError` is a built-in ``RuntimeError``: the name in a
    traceback promises the built-in, and a script reaching a service over a
    socket writes ``except ConnectionError``.

    Attributes:
        message (str): Error description
        code (grpc.StatusCode): Status the call failed with, when the failure
            came from a call rather than from starting the service
    """

    def __init__(self, message, code=None):
        super().__init__(message)
        self.message = message
        self.code = code


class AuthenticationError(ConnectionError):
    """Raised when the service wants a bearer token the call did not carry, or
    carried wrong.

    A service reachable from other machines is served only with a token; give
    this client the same one with ``token=`` or ``$OPENSYSML_GRPC_TOKEN``.
    """


class ChecksumMismatchError(ConnectionError):
    """Raised when a downloaded binary does not match the checksum published for it.

    A :class:`ConnectionError`, since the service cannot be started, but its own
    class so that a possibly tampered download is never handled as a transport
    failure and answered from whatever was cached before.

    Attributes:
        unpinned (bool): False for a real mismatch; see
            :class:`UnpinnedReleaseError`, which is the only one it is True for
    """

    #: A digest contradicts another one, which is what this class means.
    unpinned = False


class UnpinnedReleaseError(ChecksumMismatchError):
    """Raised when this opensysml pins no digest for the release being downloaded.

    Nothing contradicts anything here, so calling it a checksum mismatch named
    the wrong cause: the release is simply not one this opensysml vouches for. A
    :class:`ChecksumMismatchError` still, so an ``except`` clause written before
    this class existed keeps catching it, and a working cached binary may still
    be used because no download is under suspicion.
    """

    #: Told apart from a mismatch by class; the flag is kept for older callers.
    unpinned = True


class UnsignedReleaseError(UnpinnedReleaseError):
    """Raised when a release publishes no signature this opensysml can check.

    An old release published before the pipeline signed its checksum manifest,
    one whose bundle asset is missing or unreadable, or an install without the
    ``sigstore`` dependency: no signature was checked, so the release is one
    this opensysml cannot vouch for, exactly as an unpinned one is.
    """


class SigstoreUnavailableError(UnsignedReleaseError):
    """Raised when the ``sigstore`` package the manifest is verified with is absent.

    Or a package it depends on; the message names which. The release may well
    be signed; this install cannot check. An
    :class:`UnsignedReleaseError`, since nothing was verified either way, but its
    own class so the remedy can name the package to install rather than the
    release. A release of opensysml ships the digests of its own core release, so
    this only arises for another release, or for an opensysml older than the
    release it is asked for.

    Attributes:
        install_command (str): The ``pip install`` that provides the package
    """

    #: The dependency opensysml declares, which brings its own dependencies
    #: with it; a complete install already has them all.
    install_command = "python -m pip install 'sigstore>=4.5.0,<5'"


class ManifestSignatureError(ChecksumMismatchError):
    """Raised when the signature on a release's checksum manifest does not verify.

    A bundle was published and read, and it does not attest that this release
    pipeline produced this manifest — another signer, an expired certificate, or
    a manifest changed after signing. That is evidence, not absence, so it is a
    mismatch: no cached binary answers for it.
    """


class StaleServiceError(ConnectionError):
    """Raised when the service already listening is not the one asked for.

    A service this client did not start is reported rather than stopped, since
    the client cannot assume the process is its own.

    Attributes:
        address (str): Address the mismatched service is listening on
        reason (str): How it differs from the service that was asked for
        remedy (str): What to do about it
        info (ServerInfo): What it reported about itself, or None when it could
            not be asked
    """

    def __init__(self, address, reason, remedy, info=None):
        super().__init__(
            f"the sysml-grpc service already listening on {address} is not the "
            f"one this client asked for: {reason}.\n"
            f"  service: {info.describe() if info is not None else address}\n"
            f"  fix:     {remedy}"
        )
        self.address = address
        self.reason = reason
        self.remedy = remedy
        self.info = info


class UnsupportedValueError(OpenSysMLError):
    """Raised when the service sends a value the wire format cannot represent."""


class FeatureValueError(OpenSysMLError):
    """Raised when a feature value could not be evaluated or was never materialized.

    Attributes:
        feature_name (str): Name of the feature
        message (str): Error description reported by the service
    """

    def __init__(self, feature_name, message):
        super().__init__(f"feature value {feature_name!r}: {message}")
        self.feature_name = feature_name
        self.message = message


class TypeMismatchError(OpenSysMLError):
    """Raised when a feature holds a value of another type than its generated view declares.

    Attributes:
        feature_name (str): Name of the feature
        expected (str): Type the generated class declares
        value: The value actually decoded
    """

    def __init__(self, feature_name, expected, value):
        super().__init__(
            f"feature value {feature_name!r}: expected {expected}, got {value!r}"
        )
        self.feature_name = feature_name
        self.expected = expected
        self.value = value


class InstanceTypeError(OpenSysMLError):
    """Raised when a generated typed view is asked to wrap an instance of another type.

    Attributes:
        expected (str): FQN of the definition the generated class views
        actual (str): FQN the instance reports as its type
    """

    def __init__(self, expected, actual):
        super().__init__(
            f"instance of {actual!r} is not a {expected!r}; call the generated "
            f"class's unchecked(instance) to view it without this check"
        )
        self.expected = expected
        self.actual = actual


class ConversionError(OpenSysMLError):
    """Raised when the service could not write a model in the requested format.

    Attributes:
        message (str): Error description reported by the service
        diagnostics (list): Diagnostic objects behind the failure, when the
            source was notation the parser could not read
        excluded_documents (list): ``(document, error)`` pairs for the documents
            an element read left out of the model, when the requested element's
            own document is one of them
    """

    def __init__(self, message, diagnostics=None, excluded_documents=None):
        super().__init__(message)
        self.message = message
        self.diagnostics = diagnostics or []
        self.excluded_documents = list(excluded_documents or [])


class MigrationError(OpenSysMLError):
    """Raised when the service could not migrate a SysML v1 model at all.

    An element the migration has no v2 form for is not an error — it is left
    unmapped and reported in the :class:`~opensysml.conversion.MigrationReport`;
    this is raised when the source is not a v1 model the migrator can read.

    Attributes:
        message (str): Error description reported by the service
    """

    def __init__(self, message):
        super().__init__(message)
        self.message = message


class ExecutionError(OpenSysMLError, builtins.RuntimeError):
    """Raised when a runtime operation (eval/instantiate/execute/verify) fails.

    Also a built-in :class:`RuntimeError`, so ``except RuntimeError`` catches it
    — which is what the traceback's ``opensysml.errors.RuntimeError`` used to
    promise and not deliver; that old name was an alias of this class until 0.12.0.

    Attributes:
        message (str): Error description
        diagnostics (list): List of Diagnostic objects (if available)
        trace (tuple[DocumentEvent, ...]): Partial ExecuteState trace on failure
        trace_dropped (int): Oldest trace records discarded by the service
    """

    def __init__(
        self,
        message,
        diagnostics=None,
        trace: tuple["DocumentEvent", ...] = (),
        trace_dropped=0,
    ):
        super().__init__(message)
        self.message = message
        self.diagnostics = diagnostics or []
        self.trace = tuple(trace)
        self.trace_dropped = trace_dropped


class WrongKindError(ExecutionError):
    """Raised when a call named an element of another kind than it asks about.

    Verifying ``Wheel`` as a constraint is a wrong request, not an undecided
    verdict about the model, so it raises as naming no element at all does. An
    :class:`ExecutionError`, since that is what such a failure used to be.
    """


class AnalysisRunError(ExecutionError):
    """Raised when an analysis case could not run to its end and left something to inspect.

    An unbound subject, an input with no value, a failing step, or an alternative
    a trade study could not evaluate. What the run established is kept, so the
    evaluations that did succeed and the objectives the failure left undecided
    stay inspectable; a failure leaving nothing — no outputs, evaluations,
    verdicts or objects — is a plain :class:`ExecutionError`, as is a request
    refused before the run. An :class:`ExecutionError` itself, since that is
    what such a failure used to be.

    Attributes:
        message (str): Error description
        result (AnalysisResult): The outputs, verdicts and evaluations the run
            left; each verdict is undecided, the failure its reason
        diagnostics (list): List of Diagnostic objects (if available)
    """

    def __init__(self, message, result, diagnostics=None):
        super().__init__(message, diagnostics=diagnostics)
        self.result = result


class ModelError(OpenSysMLError):
    """Raised when a model the service parsed has errors and the caller wanted none.

    Raised by ``load(..., strict=True)``, and by :meth:`Model.raise_for_errors`.

    Attributes:
        message (str): Error description naming the source and error count
        diagnostics (list): The error-severity Diagnostic objects
        model (Model): The model itself, so it stays inspectable after the raise
    """

    def __init__(self, message, diagnostics=None, model=None):
        super().__init__(message)
        self.message = message
        self.diagnostics = diagnostics or []
        self.model = model


class SymbolNotFoundError(OpenSysMLError, KeyError):
    """Raised when a symbol a lookup required is not in the model.

    Also a :class:`KeyError`, since ``model["Vehicle"]`` is a subscript and is
    expected to raise one.

    Attributes:
        name (str): Name that was looked up
        suggestions (list[str]): Names in the model close enough to be typos of it

    Args:
        message (str, optional): What to say in place of "no symbol named ...",
            for a lookup of something other than a symbol (an object by id or path)
    """

    def __init__(self, name, suggestions=None, message=None):
        self.name = name
        self.suggestions = list(suggestions or [])
        if message is not None:
            # The service's own sentence, for a lookup that names no symbol (an object's).
            super().__init__(message)
            return
        message = f"no symbol named {name!r} in this model"
        if self.suggestions:
            message += "; did you mean " + ", ".join(
                repr(s) for s in self.suggestions
            ) + "?"
        super().__init__(message)

    def __str__(self):
        # KeyError.__str__ reprs its argument, which would quote the whole
        # sentence; the message is already written for a reader.
        return self.args[0]


class UnresolvedChildError(SymbolNotFoundError):
    """Raised when the service lists a child of a symbol under an id it then
    cannot resolve, so :meth:`Symbol.children` would otherwise silently return
    fewer members than the symbol has.

    Attributes:
        owner (str): Id of the symbol whose children were asked for
        child_ids (list[str]): The listed child ids the service did not resolve
    """

    def __init__(self, owner, child_ids):
        self.owner = owner
        self.child_ids = list(child_ids)
        super().__init__(self.child_ids[0] if self.child_ids else owner)
        ids = ", ".join(repr(i) for i in self.child_ids)
        self.args = (
            f"the service lists {ids} among the children of {owner!r} "
            "but does not resolve the id; the symbol's children cannot be read completely",
        )


class ViewNotFoundError(SymbolNotFoundError):
    """Raised when a declared view or pseudo-view target is absent."""

    def __init__(self, view, message, code=None):
        super().__init__(view)
        self.args = (message,)
        self.message = message
        self.code = code


class EditError(OpenSysMLError):
    """Raised when an edit to a model was refused, and nothing was changed.

    The subclasses name the refusals a caller acts on differently. An edit is
    never a silent no-op: every refusal raises one of these.

    Attributes:
        message (str): Why the edit was refused, in the service's wording
        failure (str): Refusal kind, as the wire enum names it, e.g.
            ``'EDIT_FAILURE_UNKNOWN_TARGET'``
        diagnostics (list): Diagnostic objects behind the refusal — the parse
            errors of an unreadable new value, or the errors the edited notation
            was found to have
        referring_elements (list[str]): For a refused rename, delete or move,
            where the references it would have broken are made, each suffixed
            with its document in parentheses when that is not the edited one
        referrers (list[Referrer]): The same referrers, each with the document
            declaring it as a field of its own
        change_index (int): For a refused element transaction, the position of
            the change refused; -1 when the transaction was refused as a whole
            or the edit was not an element transaction
    """

    def __init__(self, message, failure="", diagnostics=None, referring_elements=None,
                 referrers=None, change_index=-1):
        super().__init__(message)
        self.message = message
        self.failure = failure
        self.diagnostics = diagnostics or []
        self.referring_elements = list(referring_elements or [])
        self.referrers = list(referrers or [])
        self.change_index = change_index


class Referrer:
    """One declaration referring to the target of a refused rename, delete or move.

    Attributes:
        name (str): The referring declaration, as the notation names it
        document (str): The document declaring it, as the parse named it
    """

    __slots__ = ("name", "document")

    def __init__(self, name, document):
        self.name = name
        self.document = document

    def __eq__(self, other):
        return (
            isinstance(other, Referrer)
            and (self.name, self.document) == (other.name, other.document)
        )

    def __hash__(self):
        return hash((self.name, self.document))

    def __repr__(self):
        return f"Referrer(name={self.name!r}, document={self.document!r})"


class NoEditsError(EditError, builtins.ValueError):
    """Raised when an editor with no operations was applied.

    Applying nothing is a mistake in the caller, not an empty write: the model
    is not re-parsed and no file is written.
    """


class EditTargetError(EditError, builtins.LookupError):
    """Raised when the element an edit names cannot carry that edit.

    Covers a target the model does not declare, one declared outside this
    model's own source, an ambiguous one, a target with no value to set, and one
    with no declared name to rename.
    """


class InvalidEditError(EditError, builtins.ValueError):
    """Raised when the new value or name itself cannot be read.

    A value that does not parse as one expression, or a name that does not lex as
    an identifier, is refused before the model is touched.
    """


class RenameReferencedError(EditError):
    """Raised when a rename would break references to the renamed element.

    Renaming a declaration rewrites its name token only, so a referenced element
    cannot be renamed this way. ``referring_elements`` says where the references
    are made.
    """


class OverlappingEditsError(EditError, builtins.ValueError):
    """Raised when two operations would edit the same bytes of the source."""


class EditResultError(EditError):
    """Raised when the edited notation could not be read back.

    The service re-parses and re-analyses what it edited and returns no content
    if the edit introduced an error, so an unreadable model is never written.
    ``diagnostics`` says what the edit broke.
    """


class OwnerNotFoundError(EditError):
    """Raised when an add-member owner is not declared in the model."""


class OwnerNotNamespaceError(EditError):
    """Raised when an add-member owner cannot contain members."""


class IllegalMemberKindError(InvalidEditError):
    """Raised when a declaration kind is invalid for the source language."""


class MemberNameTakenError(EditError):
    """Raised when an owner already declares the requested member name."""


class DeleteReferencedError(EditError):
    """Raised when a referenced declaration is deleted without cascade."""


class OwnerInsideTargetError(EditError):
    """Raised when a move's new owner is the moved declaration or inside it."""


class MoveReferencedError(EditError):
    """Raised when a move would leave a reference no spelling can restore."""


class ReferencedElsewhereError(EditError):
    """Raised when a rename, delete or move is referred to from a document the
    edit cannot rewrite, such as a library; ``referrers`` names each one."""


class ServiceError(OpenSysMLError):
    """Raised when the service fails a call, translated from its gRPC status.

    The subclasses below name the statuses a caller acts on differently; this
    class itself is raised for every other status, so no failure escapes the
    hierarchy as a bare ``grpc.RpcError``. The original is always ``__cause__``.

    Attributes:
        message (str): Description the service reported
        code (grpc.StatusCode): Status code it failed the call with
    """

    def __init__(self, message, code=None):
        super().__init__(message)
        self.message = message
        self.code = code


class ModelNotFoundError(ServiceError):
    """Raised when the service no longer holds the model a call named.

    Its model cache is bounded, so a model loaded long ago and many models back
    may have been evicted. Load it again.
    """


class ModelFileNotFoundError(ServiceError, builtins.FileNotFoundError):
    """Raised when the service could not read the source file a call named.

    Also a built-in :class:`FileNotFoundError`, because that is what the failure
    is: the path does not name a readable file for the service's own process.
    """


class InvalidRequestError(ServiceError, builtins.ValueError):
    """Raised when the service rejects a request as malformed or unsupported.

    Also a :class:`ValueError`: an argument the service cannot accept is a bad
    argument, whether this client or the service caught it.
    """


class StaleInstanceError(InvalidRequestError):
    """Raised when an Instance names an object of a held population that is gone.

    The model left the service's cache and was loaded again since the object
    was instantiated or fetched (or the object came from another service), so
    its id may be another object's now. Instantiate or fetch it again.
    """


class ServiceTimeoutError(ServiceError, builtins.TimeoutError):
    """Raised when a call exceeded its deadline or was cancelled."""


class UnsupportedOperationError(ServiceError):
    """Raised when the connected service does not implement the call at all.

    Capability-aware client operations surface a service-side capability
    refusal as :class:`~opensysml.capabilities.MissingCapabilityError`; this is
    the fallback for an unclassified method or an older service.
    """


#: Status codes that name a distinct failure, and the class each becomes.
#: Anything else becomes a plain :class:`ServiceError`, so a status this client
#: has never seen still arrives inside the hierarchy.
_CODE_ERRORS = {
    grpc.StatusCode.INVALID_ARGUMENT: InvalidRequestError,
    grpc.StatusCode.FAILED_PRECONDITION: InvalidRequestError,
    grpc.StatusCode.OUT_OF_RANGE: InvalidRequestError,
    grpc.StatusCode.UNAVAILABLE: ConnectionError,
    grpc.StatusCode.UNAUTHENTICATED: AuthenticationError,
    grpc.StatusCode.DEADLINE_EXCEEDED: ServiceTimeoutError,
    grpc.StatusCode.CANCELLED: ServiceTimeoutError,
    grpc.StatusCode.UNIMPLEMENTED: UnsupportedOperationError,
}


def _not_found_error(details, default):
    """Pick the class for a NOT_FOUND status from what the service said.

    The service answers NOT_FOUND both for a source file it could not read and
    for a model hash it no longer holds — different problems with different
    fixes. It says which in its details; ``default`` decides for a message this
    client does not recognize, since the call site knows what it named.
    """
    lowered = details.lower()
    if "file not found" in lowered or "no such file" in lowered:
        return ModelFileNotFoundError
    if "model not found" in lowered:
        return ModelNotFoundError
    if "symbol not found" in lowered:
        return SymbolNotFoundError
    return default


class LocalRpcRefusal(grpc.RpcError):
    """A status the client raised for a call it refused to send.

    No service capability explains it, so an operation's ``unimplemented``
    translation is skipped and it raises :class:`UnsupportedOperationError`.
    """


def from_rpc_error(exc, not_found=ModelNotFoundError, unimplemented=None):
    """Translate a ``grpc.RpcError`` into the :class:`OpenSysMLError` for it.

    Args:
        exc (grpc.RpcError): The failure as gRPC reported it.
        not_found (type or callable): Class for a NOT_FOUND whose details name
            neither a file nor a model, or a callable accepting ``(message,
            code)`` and returning the operation-specific error.
        unimplemented (callable): Optional function accepting the service
            details and returning a more specific error for this operation.

    Returns:
        ServiceError: The translated error. Raise it ``from exc`` so the status
        code and the gRPC debug string stay reachable as ``__cause__``.
    """
    # A failed call is a grpc.Call as well as a grpc.RpcError, which is where
    # the status lives; an RpcError raised for anything else carries none.
    if isinstance(exc, grpc.Call):
        code = exc.code()
        details = exc.details() or ""
    else:
        code = None
        details = ""

    if (code == grpc.StatusCode.UNIMPLEMENTED and unimplemented is not None
            and not isinstance(exc, LocalRpcRefusal)):
        return unimplemented(details)
    if code == grpc.StatusCode.NOT_FOUND:
        cls = _not_found_error(details, not_found)
    else:
        cls = _CODE_ERRORS.get(code, ServiceError)

    name = code.name if code is not None else "UNKNOWN"
    message = details or f"the sysml-grpc service failed the call with {name}"
    if cls is SymbolNotFoundError:
        # Its constructor takes the name, which the details end with.
        return SymbolNotFoundError(message.rpartition("symbol not found: ")[2])
    if code == grpc.StatusCode.FAILED_PRECONDITION and "stale object reference" in details:
        return StaleInstanceError(message, code=code)
    if code == grpc.StatusCode.NOT_FOUND and not isinstance(cls, type):
        return cls(message, code)
    if cls is ConnectionError:
        # ConnectionError is also raised for a service that would not start, so
        # a translated one says the service was reached for and was not there.
        return ConnectionError(
            f"sysml-grpc service unavailable: {message}", code=code
        )
    return cls(message, code=code)


_RESULT_VIEW_TYPE = "type.googleapis.com/sysml.QueryResultView"


def result_view_of(exc):
    """The ``QVTSView::QueryResult`` view a refused query carries, or ``""``.

    The service attaches it as a ``QueryResultView`` status detail when the
    call asked for the view and the query ended in a path or model error.
    """
    from google.protobuf import any_pb2
    from google.protobuf.internal.decoder import _DecodeVarint

    from opensysml.proto import sysml_pb2

    if not isinstance(exc, grpc.Call):
        return ""
    status = next(
        (value for key, value in exc.trailing_metadata() or () if key == "grpc-status-details-bin"), b""
    )
    # google.rpc.Status: details are field 3, each a length-delimited Any.
    position = 0
    while position < len(status):
        tag, position = _DecodeVarint(status, position)
        if tag & 7 == 0:
            _, position = _DecodeVarint(status, position)
            continue
        if tag & 7 != 2:
            return ""
        size, position = _DecodeVarint(status, position)
        if tag >> 3 == 3:
            detail = any_pb2.Any.FromString(status[position:position + size])
            if detail.type_url == _RESULT_VIEW_TYPE:
                return sysml_pb2.QueryResultView.FromString(detail.value).text
        position += size
    return ""


@contextmanager
def translate_rpc_errors(not_found=ModelNotFoundError, unimplemented=None):
    """Re-raise any ``grpc.RpcError`` raised in the block as a OpenSysMLError.

    Wraps a stub call at the client boundary, so gRPC's status codes stop at the
    boundary and callers see this package's hierarchy.

    Args:
        not_found (type or callable): Class for a NOT_FOUND the details do not
            identify, or a callable accepting ``(message, code)`` and returning
            the operation-specific error; pass :class:`ModelFileNotFoundError`
            where the call named a path.
        unimplemented (callable): Optional function accepting the service
            details and returning a more specific error for this operation.
    """
    try:
        yield
    except grpc.RpcError as exc:
        error = from_rpc_error(exc, not_found=not_found, unimplemented=unimplemented)
        view = result_view_of(exc)
        if view:
            # A query that ended in a path or model error, asked for as a view.
            error.result_view = view
        raise error from exc


__all__ = [
    "OpenSysMLError",
    "ChecksumMismatchError",
    "ConnectionError",
    "ConversionError",
    "ExecutionError",
    "InstanceTypeError",
    "InvalidRequestError",
    "ModelError",
    "ModelFileNotFoundError",
    "ModelNotFoundError",
    "ManifestSignatureError",
    "ServiceError",
    "FeatureValueError",
    "ServiceTimeoutError",
    "StaleServiceError",
    "SymbolNotFoundError",
    "ViewNotFoundError",
    "TypeMismatchError",
    "UnpinnedReleaseError",
    "UnsignedReleaseError",
    "UnsupportedOperationError",
    "UnsupportedValueError",
    "WrongKindError",
    "from_rpc_error",
    "translate_rpc_errors",
]
