"""The combined ``sysml-wasm`` engine, run in this process under Wasmtime.

``sysml-wasm`` serves parsing, symbol facts, evaluation, execution and
rendering without a service. Its ``wasip1`` build reads ``Content-Length``
framed JSON-RPC 2.0 calls on stdin and answers them in order on stdout; this
module runs that build in a Wasmtime store on a thread of its own and presents
it to :class:`~opensysml.connection.Connection` as the slice of a gRPC channel
the generated stub uses, so every typed call works over it unchanged. A method
the module does not serve answers Unimplemented, naming ``sysml-grpc``.

Wasmtime is the optional ``wasm`` extra: ``pip install 'opensysml[wasm]'``.
"""

import atexit
import hashlib
import io
import itertools
import json
import os
import queue
import threading
import weakref
from typing import Any, Dict, Optional

import grpc
from google.protobuf import descriptor_pool, json_format, message_factory

#: Names the ``wasip1`` module connect_wasm() runs when none is passed.
WASM_ENV = "OPENSYSML_WASM_WASIP1"

#: The largest frame either side sends, as the module bounds its own
#: (``jsonrpc.MaxBodyBytes``).
MAX_FRAME_BYTES = 128 << 20

#: How long closing waits for a module to finish the call it is running and exit.
CLOSE_WAIT_SECONDS = 5.0

_WASI_IMPORTS = "wasi_snapshot_preview1"

_compile_lock = threading.Lock()
#: The module compiled last, by what it was compiled from: compiling takes
#: seconds, and a process opens one module many times rather than many modules.
_compiled: Dict[str, Any] = {}

_open_channels: "weakref.WeakSet[WasmChannel]" = weakref.WeakSet()


class WasmCallError(grpc.RpcError, grpc.Call):
    """A call the module refused, or could not be made, as a gRPC status.

    It is what a gRPC call raises, so the client's typed error translation
    reads it the same way.
    """

    def __init__(self, code, details):
        super().__init__(details)
        self._code = code
        self._details = details

    def code(self):
        return self._code

    def details(self):
        return self._details

    def initial_metadata(self):
        return ()

    def trailing_metadata(self):
        return ()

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


_STATUS_BY_CODE = {code.value[0]: code for code in grpc.StatusCode}


def _status(code):
    """The gRPC status a JSON-RPC error code names; the module uses gRPC's numbers."""
    return _STATUS_BY_CODE.get(code, grpc.StatusCode.UNKNOWN)


class _Pending:
    """One call awaiting its answer."""

    def __init__(self) -> None:
        self.done = threading.Event()
        self.envelope: Optional[Dict[str, Any]] = None
        self.error: Optional[WasmCallError] = None

    def answer(self, envelope):
        self.envelope = envelope
        self.done.set()

    def fail(self, error):
        self.error = error
        self.done.set()


class WasmChannel:
    """A running ``sysml-wasm`` module, standing in for a gRPC channel.

    Calls from any thread are written to the module in turn and matched to
    their answers by id. The module runs one call at a time, so a call waits
    behind those before it; its deadline counts that wait. A call whose deadline
    passes raises DEADLINE_EXCEEDED, and its answer is dropped when it comes.

    Args:
        source (str, os.PathLike or bytes): Path of a ``wasip1`` build of
            ``sysml-wasm``, or its bytes
        launch (callable, optional): Starts a module on the given stdin and
            stdout descriptors, taking ownership of both, and returns what runs
            it to its exit; Wasmtime by default

    Raises:
        ConnectionError: If Wasmtime is not installed, the module cannot be
            read or is not a ``wasip1`` build, or it cannot be started
    """

    def __init__(self, source, launch=None) -> None:
        self._lock = threading.Lock()
        self._ids = itertools.count(1)
        self._pending: Dict[int, _Pending] = {}
        self._closed = False
        self._ended: Optional[str] = None
        self._pid = os.getpid()
        self._frames: "queue.Queue[Optional[bytes]]" = queue.Queue()
        self._label = module_label(source)
        to_module, self._to_module = os.pipe()
        from_module, of_module = os.pipe()
        try:
            run = (launch or _launch_wasi)(source, to_module, of_module)
        except BaseException:
            # The launcher owns to_module and of_module, raising or not.
            _close_fd(self._to_module)
            _close_fd(from_module)
            raise
        self._from_module = io.open(from_module, "rb", buffering=1 << 16)
        self._exit: Optional[str] = None
        self._runner = threading.Thread(
            target=self._run, args=(run,), name="sysml-wasm module", daemon=True)
        self._reader = threading.Thread(
            target=self._read, name="sysml-wasm answers", daemon=True)
        self._writer = threading.Thread(
            target=self._write, name="sysml-wasm calls", daemon=True)
        self._runner.start()
        self._reader.start()
        self._writer.start()
        _open_channels.add(self)

    # -- the slice of grpc.Channel the generated stub uses --

    def unary_unary(self, method, request_serializer=None, response_deserializer=None,
                    **_options):
        name = method.rsplit("/", 1)[-1]
        response_type = message_factory.GetMessageClass(
            descriptor_pool.Default().FindMethodByName(method.lstrip("/").replace("/", ".")).output_type)

        def call(request, timeout=None, **_call_options):
            return self._call(name, request, response_type, timeout)

        return call

    def unary_stream(self, method, *_args, **_options):
        return self._streaming(method)

    def stream_unary(self, method, *_args, **_options):
        return self._streaming(method)

    def stream_stream(self, method, *_args, **_options):
        return self._streaming(method)

    def _streaming(self, method):
        name = method.rsplit("/", 1)[-1]

        def call(*_args, **_kwargs):
            raise WasmCallError(
                grpc.StatusCode.UNIMPLEMENTED,
                f"{name} streams, and the sysml-wasm module answers one message per "
                f"call: it is served by sysml-grpc",
            )

        return call

    def close(self):
        """Stop the module once the call it is running ends, failing every call waiting.

        Waits up to CLOSE_WAIT_SECONDS for it to exit; one still running then
        is left to end on its own thread.
        """
        with self._lock:
            if self._closed:
                return
            self._closed = True
            pending, self._pending = self._pending, {}
        _open_channels.discard(self)
        for slot in pending.values():
            slot.fail(self._closed_error())
        self._frames.put(None)
        if os.getpid() == self._pid and threading.current_thread() is not self._runner:
            self._runner.join(CLOSE_WAIT_SECONDS)

    # -- calls --

    def _call(self, method, request, response_type, timeout):
        if os.getpid() != self._pid:
            raise WasmCallError(
                grpc.StatusCode.UNAVAILABLE,
                f"{method}: the sysml-wasm module runs in the process that started it "
                f"and is not inherited across fork(): connect again in this process",
            )
        params = json.dumps(
            json_format.MessageToDict(request), separators=(",", ":"), ensure_ascii=False)
        with self._lock:
            if self._closed:
                raise self._closed_error(method)
            if self._ended is not None:
                raise self._ended_error(method)
            ident = next(self._ids)
            body = (
                f'{{"jsonrpc":"2.0","id":{ident},"method":{json.dumps(method)},'
                f'"params":{params}}}'
            ).encode("utf-8")
            if len(body) > MAX_FRAME_BYTES:
                raise WasmCallError(
                    grpc.StatusCode.RESOURCE_EXHAUSTED,
                    f"{method}: the call is {len(body)} bytes, more than the "
                    f"{MAX_FRAME_BYTES} the sysml-wasm module reads",
                )
            slot = _Pending()
            self._pending[ident] = slot
            self._frames.put(b"Content-Length: %d\r\n\r\n%s" % (len(body), body))
        if not slot.done.wait(timeout):
            with self._lock:
                self._pending.pop(ident, None)
            if not slot.done.is_set():
                raise WasmCallError(
                    grpc.StatusCode.DEADLINE_EXCEEDED,
                    f"{method}: the sysml-wasm module did not answer within {timeout:g}s; "
                    f"it runs one call at a time, so the calls after this one wait "
                    f"until it finishes",
                )
        if slot.error is not None:
            raise slot.error
        envelope = slot.envelope or {}
        error = envelope.get("error")
        if error is not None:
            raise WasmCallError(_status(error.get("code")), str(error.get("message", "")))
        try:
            return json_format.ParseDict(
                envelope.get("result") or {}, response_type(), ignore_unknown_fields=True)
        except json_format.ParseError as exc:
            raise WasmCallError(
                grpc.StatusCode.INTERNAL,
                f"{method}: the sysml-wasm module answered with a "
                f"{response_type.DESCRIPTOR.name} this client cannot read: {exc}",
            ) from exc

    def _closed_error(self, method=None):
        prefix = f"{method}: " if method else ""
        return WasmCallError(
            grpc.StatusCode.UNAVAILABLE, f"{prefix}the connection to {self._label} is closed")

    def _ended_error(self, method=None):
        prefix = f"{method}: " if method else ""
        return WasmCallError(
            grpc.StatusCode.UNAVAILABLE,
            f"{prefix}the sysml-wasm module {self._label} {self._ended}; connect again",
        )

    def _end(self, reason):
        """Fail every waiting call: the module will answer no more."""
        with self._lock:
            if self._ended is None:
                self._ended = reason
            pending, self._pending = self._pending, {}
            closed = self._closed
        for slot in pending.values():
            slot.fail(self._closed_error() if closed else self._ended_error())
        self._frames.put(None)

    # -- the module's threads --

    def _run(self, run):
        try:
            self._exit = run()
        except BaseException as exc:  # reported to the calls, never lost on this thread
            self._exit = f"stopped: {exc}"

    def _write(self):
        fd = self._to_module
        try:
            while True:
                frame = self._frames.get()
                if frame is None or self._closed or self._ended is not None:
                    return
                view = memoryview(frame)
                while view:
                    view = view[os.write(fd, view):]
        except OSError:
            pass
        finally:
            # End of input is what ends the module.
            with self._lock:
                self._to_module = -1
            _close_fd(fd)

    def _drop_in_child(self):
        """Close a forked child's copy of the module's input, which would keep it from ending."""
        self._closed = True
        if self._to_module >= 0:
            _close_fd(self._to_module)
            self._to_module = -1

    def _read(self):
        reason = None
        try:
            while True:
                length = self._read_header()
                if length is None:
                    break
                body = self._from_module.read(length)
                if len(body) < length:
                    reason = "ended in the middle of an answer"
                    break
                envelope = json.loads(body)
                ident = envelope.get("id") if isinstance(envelope, dict) else None
                with self._lock:
                    slot = self._pending.pop(ident, None) if isinstance(ident, int) else None
                if slot is not None:
                    slot.answer(envelope)
        except _Garbled as exc:
            reason = str(exc)
        except (ValueError, OSError) as exc:
            reason = f"answered with something that is not JSON-RPC: {exc}"
        finally:
            self._from_module.close()
        if reason is not None:
            self._end(reason)
            return
        self._runner.join(CLOSE_WAIT_SECONDS)
        self._end(self._exit or "closed its output")

    def _read_header(self):
        """The Content-Length of the next answer, or None at the module's end of output."""
        length = None
        first = True
        while True:
            line = self._from_module.readline(1024)
            if not line:
                if first:
                    return None
                raise _Garbled("ended in the middle of a header")
            first = False
            if not line.endswith(b"\n"):
                raise _Garbled("wrote a header line longer than 1024 bytes")
            line = line.rstrip(b"\r\n")
            if not line:
                break
            name, _, value = line.partition(b":")
            if name.strip().lower() == b"content-length":
                try:
                    length = int(value.strip())
                except ValueError:
                    raise _Garbled(f"wrote an unreadable Content-Length {value!r}") from None
        if length is None or length < 0:
            raise _Garbled("wrote an answer without a Content-Length")
        if length > MAX_FRAME_BYTES:
            raise _Garbled(
                f"wrote an answer of {length} bytes, more than {MAX_FRAME_BYTES}")
        return length


class _Garbled(Exception):
    """The module wrote something that is not a frame."""


def _close_fd(fd):
    try:
        os.close(fd)
    except OSError:
        pass


def module_label(source):
    """How a module is named in messages: its path, or its size when given as bytes."""
    if isinstance(source, (bytes, bytearray, memoryview)):
        return f"({len(source)} bytes)"
    return os.fspath(source)


def _wasmtime():
    try:
        import wasmtime
    except ImportError as exc:
        raise ConnectionError(
            "running sysml-wasm in this process needs Wasmtime: "
            "pip install 'opensysml[wasm]'"
        ) from exc
    return wasmtime


def _compile(wasmtime, source) -> Any:
    """The engine and compiled module for source, compiled once per process."""
    data: Optional[bytes] = None
    path: Optional[str] = None
    if isinstance(source, (bytes, bytearray, memoryview)):
        data = bytes(source)
        key = "bytes:" + hashlib.sha256(data).hexdigest()
    else:
        file = os.fspath(source)
        try:
            stat = os.stat(file)
        except OSError as exc:
            raise ConnectionError(f"no sysml-wasm module can be read at {file}: {exc}") from exc
        key = f"file:{os.path.realpath(file)}:{stat.st_size}:{stat.st_mtime_ns}"
        path = file
    with _compile_lock:
        if _compiled.get("key") == key:
            return _compiled["engine"], _compiled["module"]
        engine = wasmtime.Engine()
        try:
            if path is not None:
                module = wasmtime.Module.from_file(engine, path)
            else:
                module = wasmtime.Module(engine, data)
        except (wasmtime.WasmtimeError, OSError) as exc:
            raise ConnectionError(
                f"{module_label(source)} is not a WebAssembly module Wasmtime can run: {exc}"
            ) from exc
        foreign = sorted({item.module for item in module.imports} - {_WASI_IMPORTS})
        if foreign:
            raise ConnectionError(
                f"{module_label(source)} imports {', '.join(foreign)}, so it is not a wasip1 "
                f"build: build sysml-wasm with GOOS=wasip1 GOARCH=wasm (make "
                f"build-wasm-wasip1 writes bin/wasm/wasip1/sysml-wasm.wasm)"
            )
        if not any(
            item.name == "_start" and isinstance(item.type, wasmtime.FuncType)
            for item in module.exports
        ):
            raise ConnectionError(
                f"{module_label(source)} does not export a WASI _start function: "
                f"build sysml-wasm with GOOS=wasip1 GOARCH=wasm (make "
                f"build-wasm-wasip1 writes bin/wasm/wasip1/sysml-wasm.wasm)"
            )
        _compiled.clear()
        _compiled.update(key=key, engine=engine, module=module)
        return engine, module


def _launch_wasi(source, stdin_fd, stdout_fd) -> Any:
    """Instantiate a wasip1 module on these descriptors, returning what runs it."""
    try:
        if os.name == "nt":
            raise ConnectionError(
                "running sysml-wasm in this process needs a POSIX system: Wasmtime is "
                "handed the module's stdin and stdout as /dev/fd paths"
            )
        wasmtime = _wasmtime()
        engine, module = _compile(wasmtime, source)
        linker = wasmtime.Linker(engine)
        linker.define_wasi()
        store = wasmtime.Store(engine)
        wasi = wasmtime.WasiConfig()
        wasi.argv = ["sysml-wasm"]
        # The module resolves relative paths against PWD, as the service does
        # against the directory it is started in.
        wasi.env = [("PWD", os.getcwd())]
        wasi.preopen_dir("/", "/")
        wasi.stdin_file = f"/dev/fd/{stdin_fd}"
        wasi.stdout_file = f"/dev/fd/{stdout_fd}"
        wasi.inherit_stderr()
        store.set_wasi(wasi)
        try:
            instance = linker.instantiate(store, module)
        except (wasmtime.WasmtimeError, wasmtime.Trap) as exc:
            store.close()
            raise ConnectionError(f"{module_label(source)} could not be started: {exc}") from exc
        start = instance.exports(store).get("_start")
        if not isinstance(start, wasmtime.Func):
            store.close()
            raise ConnectionError(
                f"{module_label(source)} does not export a WASI _start function: "
                f"build sysml-wasm with GOOS=wasip1 GOARCH=wasm (make "
                f"build-wasm-wasip1 writes bin/wasm/wasip1/sysml-wasm.wasm)"
            )
    finally:
        # Wasmtime holds descriptors of its own on both pipes now.
        _close_fd(stdin_fd)
        _close_fd(stdout_fd)

    def run():
        try:
            start(store)
            return "exited"
        except wasmtime.ExitTrap as exc:
            return "exited" if exc.code == 0 else f"exited with status {exc.code}"
        except wasmtime.Trap as exc:
            return f"trapped: {exc.message}"
        except wasmtime.WasmtimeError as exc:
            return f"failed: {exc}"
        finally:
            # Releases its stdout, which the reader sees as the end of the answers.
            store.close()

    return run


def resolve_module(wasm=None):
    """The module connect_wasm() runs: the one passed, or the one $OPENSYSML_WASM_WASIP1 names.

    Raises:
        ConnectionError: If neither names one
    """
    if wasm is not None:
        return wasm
    named = os.environ.get(WASM_ENV)
    if named:
        return named
    raise ConnectionError(
        f"no sysml-wasm module was named: pass wasm= or set ${WASM_ENV} to a wasip1 "
        f"build (make build-wasm-wasip1 writes bin/wasm/wasip1/sysml-wasm.wasm)"
    )


def _drop_channels_in_child():
    for channel in list(_open_channels):
        channel._drop_in_child()
    _open_channels.clear()


if hasattr(os, "register_at_fork"):
    os.register_at_fork(after_in_child=_drop_channels_in_child)


@atexit.register
def _close_open_channels():
    """Let every module still open end at its end of input before the interpreter does.

    The compiled module is released here too, while Wasmtime can still free it.
    """
    for channel in list(_open_channels):
        channel.close()
    with _compile_lock:
        _compiled.clear()
