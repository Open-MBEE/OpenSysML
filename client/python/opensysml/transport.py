"""How a connection reaches its service: the address, TLS, and the wire protocol.

A service is named by ``host:port``, which means cleartext ``http``, or by an
``http://`` or ``https://`` URL with no path. Over either the connection speaks
one protocol: gRPC (HTTP/2, protobuf bodies), the default, or the Connect
protocol (one HTTP/1.1 ``POST`` per call, a protobuf or JSON body), which an HTTP
proxy or load balancer that does not carry gRPC forwards like any other request.
``sysml-grpc`` serves both on the one port.

A Connect call failure is raised as a :class:`ConnectCallError`, which is a
``grpc.RpcError`` and a ``grpc.Call`` carrying the status code, details and
error details the service sent, so the rest of the client translates it into
its error hierarchy exactly as it does a gRPC failure.
"""

import base64
import functools
import http.client
import io
import ipaddress
import json
import math
import os
import select
import socket
import ssl
import threading
import time
import unicodedata
import zlib
from typing import NamedTuple, Optional
from urllib.parse import urlsplit

import grpc
from google.protobuf import any_pb2, json_format, message_factory
from google.protobuf.message import DecodeError

from opensysml.proto import sysml_pb2

#: gRPC over HTTP/2: the default protocol.
PROTOCOL_GRPC = "grpc"
#: The Connect protocol: one HTTP/1.1 ``POST`` per call.
PROTOCOL_CONNECT = "connect"
PROTOCOLS = (PROTOCOL_GRPC, PROTOCOL_CONNECT)

#: Protobuf message bodies: the default encoding, and the only one gRPC carries.
ENCODING_PROTOBUF = "protobuf"
#: JSON message bodies, which only the Connect protocol carries.
ENCODING_JSON = "json"
ENCODINGS = (ENCODING_PROTOBUF, ENCODING_JSON)

#: The Connect protocol version this client speaks.
CONNECT_PROTOCOL_VERSION = "1"

#: The longest timeout ``Connect-Timeout-Ms`` can carry: ten digits.
MAX_CONNECT_TIMEOUT_MS = 9_999_999_999

#: Bytes one Connect answer may hold, as sent and once inflated: the Go
#: client's DefaultMaxResponseBytes.
MAX_RESPONSE_BYTES = 128 << 20

#: Characters of an answer that is not a Connect error quoted in the failure.
EXCERPT_LENGTH = 200

_SERVICE = sysml_pb2.DESCRIPTOR.services_by_name["SysMLService"]

_MEDIA_TYPES = {ENCODING_PROTOBUF: "application/proto", ENCODING_JSON: "application/json"}

_CONNECT_CODES = {
    "canceled": grpc.StatusCode.CANCELLED,
    "unknown": grpc.StatusCode.UNKNOWN,
    "invalid_argument": grpc.StatusCode.INVALID_ARGUMENT,
    "deadline_exceeded": grpc.StatusCode.DEADLINE_EXCEEDED,
    "not_found": grpc.StatusCode.NOT_FOUND,
    "already_exists": grpc.StatusCode.ALREADY_EXISTS,
    "permission_denied": grpc.StatusCode.PERMISSION_DENIED,
    "resource_exhausted": grpc.StatusCode.RESOURCE_EXHAUSTED,
    "failed_precondition": grpc.StatusCode.FAILED_PRECONDITION,
    "aborted": grpc.StatusCode.ABORTED,
    "out_of_range": grpc.StatusCode.OUT_OF_RANGE,
    "unimplemented": grpc.StatusCode.UNIMPLEMENTED,
    "internal": grpc.StatusCode.INTERNAL,
    "unavailable": grpc.StatusCode.UNAVAILABLE,
    "data_loss": grpc.StatusCode.DATA_LOSS,
    "unauthenticated": grpc.StatusCode.UNAUTHENTICATED,
}


class InsecureTokenWarning(UserWarning):
    """Warned when a bearer token is sent over cleartext ``http`` to another machine.

    The token crosses the network unencrypted unless the network itself is
    protected; reach the service over ``https`` to keep it private.
    """


class ServiceAddress(NamedTuple):
    """Where a service is: its scheme, host and port.

    Attributes:
        scheme (str): ``'http'`` for cleartext, ``'https'`` for TLS
        host (str): Hostname or IP address; an IPv6 address keeps its brackets
        port (int): Port
    """

    scheme: str
    host: str
    port: int

    @property
    def target(self):
        """``host:port``, as gRPC and HTTP name the service."""
        return f"{self.host}:{self.port}"

    @property
    def url(self):
        """The service's base URL."""
        return f"{self.scheme}://{self.target}"

    @property
    def secure(self):
        """Whether calls to the service are carried over TLS."""
        return self.scheme == "https"

    @property
    def loopback(self):
        """Whether the host is this machine, so nothing sent to it crosses a network."""
        host = self.host.strip("[]")
        if host.lower() == "localhost":
            return True
        try:
            return ipaddress.ip_address(host.split("%", 1)[0]).is_loopback
        except ValueError:
            return False


def is_service_url(text):
    """Whether ``text`` is written as an ``http://`` or ``https://`` URL."""
    return isinstance(text, str) and text.lower().startswith(("http://", "https://"))


def parse_service_url(text, port=None):
    """Read a service URL: an ``http`` or ``https`` scheme, a host and an optional port.

    Args:
        text (str): The URL
        port (int, optional): Port also given; None is none given, so the URL's
            own port stands and a URL without one takes its scheme's (80 or 443)

    Returns:
        ServiceAddress: The service it names

    Raises:
        ValueError: If the URL is malformed, has a path, query, fragment or
            user information, names no host, or names a port that is unreadable
            or disagrees with port
    """
    # Checked before the URL is split, and never repeated: user information may
    # be a password, and one in a malformed URL can sit outside its authority.
    if "@" in unicodedata.normalize("NFKC", text):
        raise ValueError(
            "a URL carrying user information names more than a service: give its "
            "scheme, host and port alone, as https://host:port, and a token as token="
        )
    try:
        parts = urlsplit(text)
    except ValueError:
        raise ValueError(
            f"{text!r} is not a URL this client can read: give it as https://host:port"
        ) from None
    scheme = parts.scheme.lower()
    if scheme not in ("http", "https"):
        raise ValueError(f"{text!r} is not an http or https URL")
    if parts.path not in ("", "/") or parts.query or parts.fragment:
        raise ValueError(
            f"{text!r} names more than a service: give its scheme, host and port "
            f"alone, as {scheme}://host:port"
        )
    if not parts.hostname:
        raise ValueError(f"{text!r} names no host")
    try:
        written = parts.port
    except ValueError:
        raise ValueError(f"{text!r} names no port this client can read") from None
    host = f"[{parts.hostname}]" if ":" in parts.hostname else parts.hostname
    if written is not None and port is not None and port != written:
        raise ValueError(f"{text!r} and port={port} name different ports; give the port once")
    if written is None and port is not None:
        written = port
    elif written is None:
        written = 443 if scheme == "https" else 80
    return ServiceAddress(scheme, host, written)


def checked_protocol(protocol):
    """The protocol named, refused unless it is one this client speaks."""
    if protocol not in PROTOCOLS:
        raise ValueError(
            f"protocol must be one of {', '.join(repr(p) for p in PROTOCOLS)}, got {protocol!r}"
        )
    return protocol


def checked_encoding(encoding, protocol):
    """The body encoding named, refused unless ``protocol`` carries it."""
    if encoding not in ENCODINGS:
        raise ValueError(
            f"encoding must be one of {', '.join(repr(e) for e in ENCODINGS)}, got {encoding!r}"
        )
    if encoding == ENCODING_JSON and protocol != PROTOCOL_CONNECT:
        raise ValueError(
            "encoding='json' needs protocol='connect': gRPC carries protobuf bodies only"
        )
    return encoding


def read_root_certificates(root_certificates):
    """PEM certificates to trust, read from a path when one is given.

    Args:
        root_certificates (bytes, str or os.PathLike, optional): The PEM
            certificates themselves, or the path of a file holding them; None
            trusts the system's roots

    Returns:
        bytes or None: The certificates, or None for the system's roots

    Raises:
        ValueError: If the value is neither bytes nor a path, or is empty
        OSError: If the file cannot be read
    """
    if root_certificates is None:
        return None
    if isinstance(root_certificates, (bytes, bytearray)):
        pem = bytes(root_certificates)
    elif isinstance(root_certificates, (str, os.PathLike)):
        with open(root_certificates, "rb") as file:
            pem = file.read()
    else:
        raise ValueError(
            "root_certificates must be PEM bytes or the path of a PEM file, "
            f"got {type(root_certificates).__name__}"
        )
    # gRPC and ssl both read empty roots as none given, and trust the system's.
    if not pem.strip():
        raise ValueError(
            "root_certificates holds no PEM certificate; leave it out to trust the system's roots"
        )
    return pem


def _varint(value):
    """``value`` as a protobuf varint."""
    out = bytearray()
    while True:
        low, value = value & 0x7F, value >> 7
        if value:
            out.append(low | 0x80)
        else:
            out.append(low)
            return bytes(out)


def _length_delimited(number, payload):
    return _varint(number << 3 | 2) + _varint(len(payload)) + payload


def _status_details_bin(code, message, details):
    """A ``google.rpc.Status`` as gRPC carries it in ``grpc-status-details-bin``."""
    status = _varint(1 << 3) + _varint(code.value[0])
    if message:
        status += _length_delimited(2, message.encode("utf-8"))
    for detail in details:
        status += _length_delimited(3, detail.SerializeToString())
    return status


class ConnectCallError(grpc.RpcError, grpc.Call):
    """A Connect call that failed, shaped as the failed gRPC call it stands for.

    Attributes are read through the ``grpc.Call`` methods: :meth:`code`,
    :meth:`details`, and :meth:`trailing_metadata`, which carries the error
    details the service sent as ``grpc-status-details-bin``.
    """

    def __init__(self, code, details, error_details=()):
        super().__init__(details)
        self._code = code
        self._details = details
        self._trailing = (
            (("grpc-status-details-bin", _status_details_bin(code, details, error_details)),)
            if error_details else ()
        )

    def code(self):
        return self._code

    def details(self):
        return self._details

    def initial_metadata(self):
        return ()

    def trailing_metadata(self):
        return self._trailing

    def is_active(self):
        return False

    def time_remaining(self):
        return None

    def cancel(self):
        return False

    def add_callback(self, callback):
        return False

    def __str__(self):
        return f"{self._code.name}: {self._details}"


def _excerpt(body):
    text = body[:EXCERPT_LENGTH * 4].decode("utf-8", errors="replace")
    text = "".join(" " if not c.isprintable() else c for c in text).strip()
    return text if len(text) <= EXCERPT_LENGTH else text[:EXCERPT_LENGTH] + "\u2026"


def _status_of_http(status):
    """The status the Connect protocol infers from an HTTP status that carries no Connect error."""
    return {
        400: grpc.StatusCode.INTERNAL,
        401: grpc.StatusCode.UNAUTHENTICATED,
        403: grpc.StatusCode.PERMISSION_DENIED,
        404: grpc.StatusCode.UNIMPLEMENTED,
        429: grpc.StatusCode.UNAVAILABLE,
        502: grpc.StatusCode.UNAVAILABLE,
        503: grpc.StatusCode.UNAVAILABLE,
        504: grpc.StatusCode.UNAVAILABLE,
    }.get(status, grpc.StatusCode.UNKNOWN)


def _media_type(header):
    """The media type of a Content-Type header and its parameters, lower-cased."""
    if not header:
        return "", {}
    kind, *parameters = header.split(";")
    params = {}
    for parameter in parameters:
        name, _, value = parameter.partition("=")
        params[name.strip().lower()] = value.strip().strip('"').lower()
    return kind.strip().lower(), params


def _is_json(header):
    kind, params = _media_type(header)
    return kind == "application/json" and all(
        name == "charset" and value == "utf-8" for name, value in params.items()
    )


def _connect_error(body, method):
    """The Connect error a refusal's JSON body holds, or None when it holds none."""
    try:
        error = json.loads(body.decode("utf-8"))
    except (ValueError, RecursionError):
        return None
    if not isinstance(error, dict):
        return None
    name = error.get("code")
    code = _CONNECT_CODES.get(name) if isinstance(name, str) else None
    message = error.get("message")
    details = error.get("details")
    if code is None or not isinstance(message, (str, type(None))):
        return None
    if not isinstance(details, (list, type(None))):
        return None
    decoded = []
    for detail in details or ():
        if not isinstance(detail, dict) or not isinstance(detail.get("type"), str):
            return None
        value = detail.get("value", "")
        if not isinstance(value, str):
            return None
        try:
            raw = base64.b64decode(value + "=" * (-len(value) % 4), validate=True)
            decoded.append(any_pb2.Any(type_url="type.googleapis.com/" + detail["type"], value=raw))
        except ValueError:
            return None
    if code == grpc.StatusCode.DEADLINE_EXCEEDED:
        message = f"{method}: the service reports that the call outlived its deadline: {message or ''}"
    try:
        return ConnectCallError(code, message or "", decoded)
    except UnicodeEncodeError:
        return None


class _TooLarge(Exception):
    """An answer outgrew MAX_RESPONSE_BYTES while it was read."""


def _dropped(connection):
    """Whether an idle connection was closed by the service while it waited.

    An idle connection has nothing to read, so a readable one holds the
    service's end of it (or bytes nobody asked for) and must not carry a call.
    """
    sock = connection.sock
    if sock is None:
        return True
    try:
        readable, _, _ = select.select([sock], [], [], 0)
    except (OSError, ValueError):
        return True
    return bool(readable)


class _Deadline:
    """When a call must be over, and what is left of it."""

    def __init__(self, timeout):
        self.at = None if timeout is None else time.monotonic() + timeout

    def remaining(self):
        """Seconds left, None for no deadline; raises once it has passed."""
        if self.at is None:
            return None
        left = self.at - time.monotonic()
        if left <= 0:
            raise socket.timeout("deadline passed")
        return left


class _DeadlineReader(io.RawIOBase):
    """The bytes a socket receives, each receive waiting only for what is left of the call."""

    def __init__(self, raw, sock, deadline):
        self._raw = raw
        self._sock = sock
        self._deadline = deadline

    def readable(self):
        return True

    def readinto(self, buffer):
        self._sock.settimeout(self._deadline.remaining())
        return self._raw.readinto(buffer)

    def close(self):
        self._raw.close()
        super().close()


class _Response(http.client.HTTPResponse):
    """An answer whose status line, headers, body and trailers all meet one deadline."""

    def __init__(self, sock, *args, deadline, **kwargs):
        super().__init__(sock, *args, **kwargs)
        self.fp = io.BufferedReader(_DeadlineReader(self.fp.detach(), sock, deadline))


class ConnectClient:
    """Unary calls of ``SysMLService`` over the Connect protocol.

    Each call is one HTTP/1.1 ``POST`` to ``/sysml.SysMLService/<Method>``, its
    body the request in protobuf or JSON. Its deadline is sent as
    ``Connect-Timeout-Ms`` and also enforced here, since the service does not
    cut a running call short. A gzip answer is accepted; no redirect is
    followed and no proxy is used. Idle HTTP connections are kept for the next
    call, and one the service closed meanwhile is dropped before a call is sent
    on it; no call is ever sent twice, since a call such as ``Instantiate`` is
    not idempotent. An answer is bounded by :data:`MAX_RESPONSE_BYTES`, as
    sent and once inflated.

    Methods are looked up by name, as on a gRPC stub: ``client.GetServerInfo(
    request, timeout=5)`` returns the response or raises
    :class:`ConnectCallError`.
    """

    def __init__(self, address, token=None, encoding=ENCODING_PROTOBUF, root_certificates=None):
        """
        Args:
            address (ServiceAddress): The service
            token (str, optional): Bearer token every call carries
            encoding (str): ``'protobuf'`` or ``'json'``
            root_certificates (bytes, optional): PEM certificates to trust for
                an ``https`` address, or None for the system's roots

        Raises:
            ValueError: If root_certificates is empty
        """
        root_certificates = read_root_certificates(root_certificates)
        self._address = address
        self._encoding = encoding
        self._media_type = _MEDIA_TYPES[encoding]
        self._headers = {
            "Content-Type": self._media_type,
            "Connect-Protocol-Version": CONNECT_PROTOCOL_VERSION,
            "Accept-Encoding": "gzip",
        }
        if token:
            self._headers["Authorization"] = f"Bearer {token}"
        self._tls = None
        if address.secure:
            # Given roots are trusted in place of the system's, as gRPC trusts them.
            self._tls = ssl.create_default_context(
                cadata=None if root_certificates is None else root_certificates.decode("ascii")
            )
            self._tls.set_alpn_protocols(["http/1.1"])
        self._idle = []
        self._lock = threading.Lock()
        self._closed = False

    @property
    def address(self):
        """The service this client calls."""
        return self._address

    @property
    def encoding(self):
        """The body encoding: ``'protobuf'`` or ``'json'``."""
        return self._encoding

    def __getattr__(self, name):
        method = _SERVICE.methods_by_name.get(name)
        if method is None:
            raise AttributeError(name)
        response_class = message_factory.GetMessageClass(method.output_type)
        path = f"/{_SERVICE.full_name}/{method.name}"

        def call(request, timeout=None, **_options):
            return self._unary(path, request, response_class, timeout)

        return call

    def close(self):
        """Close the idle connections; one still carrying a call closes when it ends."""
        with self._lock:
            self._closed = True
            idle, self._idle = self._idle, []
        for connection in idle:
            connection.close()

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()

    def _new_connection(self, timeout):
        host = self._address.host.strip("[]")
        if self._tls is not None:
            return http.client.HTTPSConnection(
                host, self._address.port, timeout=timeout, context=self._tls
            )
        return http.client.HTTPConnection(host, self._address.port, timeout=timeout)

    def _take(self, timeout):
        with self._lock:
            if self._closed:
                raise ConnectCallError(
                    grpc.StatusCode.CANCELLED, f"the connection to {self._address.url} is closed"
                )
            while self._idle:
                connection = self._idle.pop()
                if not _dropped(connection):
                    return connection
                connection.close()
        return self._new_connection(timeout)

    def _give_back(self, connection):
        with self._lock:
            if not self._closed:
                self._idle.append(connection)
                return
        connection.close()

    def _body(self, request):
        if self._encoding == ENCODING_JSON:
            return json_format.MessageToJson(request, indent=None).encode("utf-8")
        return request.SerializeToString()

    def _unary(self, path, request, response_class, timeout):
        method = path.rsplit("/", 1)[1]
        deadline = _Deadline(timeout)
        body = self._body(request)
        try:
            headers = dict(self._headers)
            left = deadline.remaining()
            if left is not None:
                milliseconds = min(max(math.ceil(left * 1000), 1), MAX_CONNECT_TIMEOUT_MS)
                headers["Connect-Timeout-Ms"] = str(milliseconds)
            connection = self._take(deadline.remaining())
            try:
                status, response_headers, answer = self._exchange(
                    connection, path, body, headers, deadline
                )
            except BaseException:
                connection.close()
                raise
            if response_headers.get("connection", "").lower() == "close":
                connection.close()
            else:
                self._give_back(connection)
            return self._read(method, status, response_headers, answer, response_class)
        except _TooLarge:
            raise self._too_large(method) from None
        except socket.timeout:
            raise ConnectCallError(
                grpc.StatusCode.DEADLINE_EXCEEDED,
                f"{method} did not complete before its deadline; the service at "
                f"{self._address.url} may still be running it",
            ) from None
        except ssl.SSLError as exc:
            raise ConnectCallError(
                grpc.StatusCode.UNAVAILABLE,
                f"{method}: TLS with {self._address.url} failed: {exc}",
            ) from exc
        except http.client.RemoteDisconnected as exc:
            raise ConnectCallError(
                grpc.StatusCode.UNAVAILABLE,
                f"{method}: {self._address.url} dropped the connection before answering: "
                f"{exc}; whether the service received the call is unknown",
            ) from exc
        except http.client.HTTPException as exc:
            raise ConnectCallError(
                grpc.StatusCode.INTERNAL,
                f"{method}: {self._address.url} did not answer as an HTTP/1.1 endpoint: "
                f"{exc!r}; whether the service received the call is unknown",
            ) from exc
        except OSError as exc:
            raise ConnectCallError(
                grpc.StatusCode.UNAVAILABLE,
                f"{method}: {self._address.url} could not be reached or dropped the "
                f"connection: {exc}; whether the service received the call is unknown",
            ) from exc

    def _exchange(self, connection, path, body, headers, deadline):
        """Send one request and read its whole answer before the deadline."""
        left = deadline.remaining()
        connection.timeout = left
        if connection.sock is not None:
            connection.sock.settimeout(left)
        connection.response_class = functools.partial(_Response, deadline=deadline)
        connection.request("POST", path, body=body, headers=headers)
        response = connection.getresponse()
        chunks = []
        size = 0
        try:
            deadline.remaining()
            # Every body counts against the bound, a chunked one beside a 204
            # included; a fixed-length one is over at its last byte.
            while response.chunked or response.length != 0:
                chunk = response.read1(1 << 16)
                if not chunk:
                    break
                size += len(chunk)
                if size > MAX_RESPONSE_BYTES:
                    raise _TooLarge()
                chunks.append(chunk)
            if response.length:
                raise http.client.IncompleteRead(b"".join(chunks), response.length)
        finally:
            # Releases a closing answer's socket, and marks a whole answer read,
            # which read1 alone does not on Python 3.10, for the next call.
            response.close()
        answer = b"".join(chunks)
        headers = {name.lower(): value for name, value in response.getheaders()}
        return response.status, headers, answer

    def _too_large(self, method):
        return ConnectCallError(
            grpc.StatusCode.RESOURCE_EXHAUSTED,
            f"{method}: the answer from {self._address.url} is larger than "
            f"{MAX_RESPONSE_BYTES} bytes",
        )

    def _decoded(self, method, headers, answer):
        coding = headers.get("content-encoding", "identity").strip().lower()
        if coding in ("", "identity"):
            return answer
        if coding == "gzip":
            inflater = zlib.decompressobj(wbits=16 + zlib.MAX_WBITS)
            try:
                inflated = inflater.decompress(answer, MAX_RESPONSE_BYTES)
                if inflater.unconsumed_tail:
                    raise self._too_large(method)
                inflated += inflater.flush()
            except zlib.error as exc:
                raise ConnectCallError(
                    grpc.StatusCode.INTERNAL,
                    f"{method}: the gzip answer from {self._address.url} could not be read: {exc}",
                ) from exc
            if not inflater.eof or inflater.unused_data:
                raise ConnectCallError(
                    grpc.StatusCode.INTERNAL,
                    f"{method}: the gzip answer from {self._address.url} could not be read: "
                    f"it is truncated or carries data after its end",
                )
            return inflated
        raise ConnectCallError(
            grpc.StatusCode.INTERNAL,
            f"{method}: {self._address.url} encoded its answer as {coding!r}, where "
            f"this client accepts only gzip",
        )

    def _read(self, method, status, headers, answer, response_class):
        content_type = headers.get("content-type", "")
        if status != 200:
            raise self._refusal(method, status, headers, answer)
        kind, params = _media_type(content_type)
        expected = (
            _is_json(content_type) if self._encoding == ENCODING_JSON
            else kind == self._media_type and not params
        )
        if not expected:
            code = (
                grpc.StatusCode.INTERNAL if kind.startswith("application/")
                else grpc.StatusCode.UNKNOWN
            )
            raise ConnectCallError(
                code,
                f"{method}: {self._address.url} answered {content_type or 'no content type'}, "
                f"where a Connect answer is {self._media_type}",
            )
        body = self._decoded(method, headers, answer)
        response = response_class()
        try:
            if self._encoding == ENCODING_JSON:
                json_format.Parse(body.decode("utf-8"), response, ignore_unknown_fields=True)
            else:
                response.ParseFromString(body)
        except (DecodeError, json_format.ParseError, ValueError) as exc:
            raise ConnectCallError(
                grpc.StatusCode.INTERNAL,
                f"{method}: the answer from {self._address.url} is not the response "
                f"message in {self._encoding}: {exc}",
            ) from exc
        return response

    def _refusal(self, method, status, headers, answer):
        content_type = headers.get("content-type", "")
        try:
            body = self._decoded(method, headers, answer)
        except ConnectCallError:
            body = None
        if body is not None and _is_json(content_type):
            error = _connect_error(body, method)
            if error is not None:
                return error
        if body is None:
            detail = "a body it encoded in a way this client did not ask for"
        elif not body:
            detail = "an empty body"
        else:
            detail = f'"{_excerpt(body)}"'
        code = _status_of_http(status)
        return ConnectCallError(
            code,
            f"{method}: {self._address.url} answered HTTP {status} with "
            f"{content_type or 'no content type'} and {detail}, which is not a Connect "
            f"error, so the status is inferred from the HTTP status",
        )


def warn_if_token_in_clear(address, token, stacklevel=3):
    """Warn when ``token`` would cross a network unencrypted to reach ``address``."""
    if token and not address.secure and not address.loopback:
        import warnings

        warnings.warn(
            f"calls to {address.url} carry a bearer token over cleartext http to "
            f"another machine: it crosses the network unencrypted unless the "
            f"network itself is protected; reach the service over https to keep "
            f"it private",
            InsecureTokenWarning,
            stacklevel=stacklevel,
        )


__all__ = [
    "PROTOCOL_GRPC", "PROTOCOL_CONNECT", "PROTOCOLS",
    "ENCODING_PROTOBUF", "ENCODING_JSON", "ENCODINGS",
    "ConnectCallError", "ConnectClient", "InsecureTokenWarning", "ServiceAddress",
    "parse_service_url", "is_service_url",
]
