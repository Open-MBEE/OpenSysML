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
import collections
import functools
import hashlib
import io
import itertools
import json
import os
import sys
import tempfile
import threading
import time
import weakref
from typing import Any, Dict, Optional

import grpc
from google.protobuf import descriptor_pool, json_format, message_factory

from opensysml.capabilities import CAPABILITY_RUN_LINT_OPTIONS
from opensysml.errors import ConnectionError, LocalRpcRefusal

#: Names the ``wasip1`` module connect_wasm() runs when none is passed.
WASM_ENV = "OPENSYSML_WASM_WASIP1"

#: The largest frame either side sends, as the module bounds its own
#: (``jsonrpc.MaxBodyBytes``).
MAX_FRAME_BYTES = 128 << 20

#: The largest module file connect_wasm() reads, the bound the other clients' hosts keep.
MAX_MODULE_BYTES = 256 << 20

#: How long closing waits for a stopped module to exit.
CLOSE_WAIT_SECONDS = 5.0

#: The most calls, and bytes of calls, held for the module while it runs another;
#: a call past either is refused RESOURCE_EXHAUSTED.
MAX_WAITING_CALLS = 1024
MAX_WAITING_BYTES = 2 * MAX_FRAME_BYTES

_WASI_IMPORTS = "wasi_snapshot_preview1"

# Wasmtime's compiler threads stay in the process that first compiled a module, and its
# WASI threads in the one that first gave a module input: a fork using either hangs.
_compiled_before_fork = False
_ran = False
_ran_before_fork = False
# Stopping a module points its input here: opened at connect, so a stop needs no new descriptor.
_null_lock = threading.Lock()
_null = -1
_compile_lock = threading.Lock()
# Held while the serialized module is written and across a fork, so no child inherits the writer.
_publish_lock = threading.Lock()
#: The module compiled last (compiling takes seconds), serialized to an unlinked file
#: each connection maps into an engine of its own, so stopping one stops no other.
_kept: Dict[str, Any] = {}
# A file whose ctime is this recent may still be rewritten within the same timestamp tick.
_SETTLED_NS = 2_000_000_000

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


class WasmOptionRefusal(WasmCallError, LocalRpcRefusal):
    """An option the module does not report honoring, refused before it was sent."""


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
        if not self.done.is_set():  # an answer already given stands
            self.error = error
            self.done.set()


class WasmChannel:
    """A running ``sysml-wasm`` module, standing in for a gRPC channel.

    Calls from any thread are handed to the module one at a time, each once
    the one before it is answered, and matched to their answers by id. A call
    waits behind those before it, and its deadline counts that wait. A call
    whose deadline passes, or that is interrupted, raises: one still waiting is
    dropped without reaching the module, and the one the module is running is
    stopped by stopping the module, which fails the calls waiting and every
    later one, as a deadline closes a connection of the Java client's.

    Args:
        source (str, os.PathLike or bytes): Path of a ``wasip1`` build of
            ``sysml-wasm``, or its bytes
        launch (callable, optional): Starts a module on the given stdin and
            stdout descriptors, which stay the caller's to close, and returns what runs
            it to its exit and what stops it from any thread; Wasmtime by default

    Raises:
        ConnectionError: If Wasmtime is not installed, the module cannot be
            read or is not a ``wasip1`` build, or it cannot be started
    """

    def __init__(self, source, launch=None) -> None:
        self._lock = threading.Lock()
        self._turn = threading.Condition(self._lock)
        self._ids = itertools.count(1)
        self._pending: Dict[int, _Pending] = {}
        # Calls not yet handed to the module, in order, with the monotonic time
        # each caller stops waiting, and the one it is running.
        self._waiting: "collections.OrderedDict[int, tuple]" = collections.OrderedDict()
        self._waiting_bytes = 0
        self._running: Optional[int] = None
        # The monotonic time the call the module is running stops being awaited.
        self._running_deadline: Optional[float] = None
        self._closed = False
        self._ended: Optional[str] = None
        # Whether the module last reported run_lint_options: one that does not may ignore them.
        self._run_lint_options = False
        self._pid = os.getpid()
        self._label = module_label(source)
        self._exit: Optional[str] = None
        # A thread whose start raised may still run: none works until the connect
        # decides, once and under the lock, whether all of them go or none does.
        self._go = threading.Event()
        self._fate: Optional[str] = None
        self._null = _null_fd()
        # What the connect holds so far, freed by one handler wherever it is interrupted.
        self._to_module = to_module = from_module = of_module = -1
        answers = self._from_module = run = None
        lent: list = []
        try:
            to_module, self._to_module = os.pipe()
            from_module, of_module = os.pipe()
            # Failing, FileIO leaves from_module to its caller; once made, it owns it.
            answers = io.FileIO(from_module, "rb")
            self._from_module = io.BufferedReader(answers, 1 << 16)
            # The module opens its own ends of the pipes from these.
            run, self._stop = (launch or _launch_wasi)(source, to_module, of_module)
            run = _only_once(run)
            # Each leaves lent before it is closed, so an interrupted close is never repeated.
            lent, to_module, of_module = [to_module, of_module], -1, -1
            while lent:
                _close_fd(lent.pop())
            self._runner = threading.Thread(
                target=self._gated, args=(functools.partial(self._run, run), run),
                name="sysml-wasm module", daemon=True)
            self._reader = threading.Thread(
                target=self._gated, args=(self._read, self._from_module.close),
                name="sysml-wasm answers", daemon=True)
            self._writer = threading.Thread(
                target=self._gated, args=(self._write, self._release_input),
                name="sysml-wasm calls", daemon=True)
            for thread in (self._runner, self._reader, self._writer):
                thread.start()
            _open_channels.add(self)
            with self._lock:
                self._fate = "go"
            self._go.set()
        except BaseException:
            _open_channels.discard(self)
            if answers is not None:
                from_module = -1
            self._undo_connect(run, (to_module, from_module, of_module, *lent), answers)
            raise

    def _gated(self, work, release):
        """Do a thread's work once every thread has started, or none if the connect was undone.

        A thread that fails ends the connection, failing its calls, stops the module and
        releases what its work holds, done or not.
        """
        try:
            self._go.wait()
            if self._fate == "go":
                work()
        except BaseException as exc:  # reported to the calls, never lost on this thread
            self._end(f"was stopped because its {threading.current_thread().name} thread "
                      f"failed: {exc!r}")
            self._stop()
            release()

    def _undo_connect(self, run, fds, answers):
        """Undo a failed connect: close it if its threads were let go, else free what it holds.

        Args:
            run (callable or None): What runs the module, once launched
            fds (tuple): The pipe descriptors the connect still owns, -1 for each it does not
            answers (io.FileIO or None): The module's answers, once opened
        """
        with self._lock:
            went = self._fate == "go"
            if not went:
                self._fate = "undone"
        self._go.set()
        if went:
            self.close()
            return
        if run is not None:
            self._stop()
        self._release_input()
        for fd in fds:
            _close_fd(fd)
        if run is not None:
            run()  # stopped, it ends at once and lets go of the module's descriptors
        if answers is not None:
            (self._from_module or answers).close()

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
        """Stop the module, failing every call waiting, the one it is running too.

        Waits up to CLOSE_WAIT_SECONDS for it to exit.
        """
        with self._lock:
            # Set last, so an interrupted close runs again in full; once it is set, a close
            # again still stops the module and waits for it, as stopping twice is harmless.
            if not self._closed:
                self._fail_pending_locked(closed=True)
                self._forget_waiting()
                self._cut_input_locked()
                self._turn.notify_all()
                self._closed = True
        _open_channels.discard(self)
        if os.getpid() != self._pid:
            return
        self._stop()
        if threading.current_thread() is not self._runner:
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
        ident = None
        try:
            with self._lock:
                if self._closed:
                    raise self._closed_error(method)
                if self._ended is not None:
                    raise self._ended_error(method)
                option = None if self._run_lint_options else _run_lint_option(request)
                if option is not None:
                    raise WasmOptionRefusal(
                        grpc.StatusCode.UNIMPLEMENTED,
                        f"{method}: the sysml-wasm module does not report run_lint_options, so it "
                        f"may ignore {option}: use a newer module or sysml-grpc",
                    )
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
                frame = b"Content-Length: %d\r\n\r\n%s" % (len(body), body)
                if self._waiting and (
                    len(self._waiting) >= MAX_WAITING_CALLS
                    or self._waiting_bytes + len(frame) > MAX_WAITING_BYTES
                ):
                    raise WasmCallError(
                        grpc.StatusCode.RESOURCE_EXHAUSTED,
                        f"{method}: {len(self._waiting)} calls of {self._waiting_bytes} bytes "
                        f"already wait for the sysml-wasm module, which runs one at a time; "
                        f"at most {MAX_WAITING_CALLS} calls of {MAX_WAITING_BYTES} bytes wait",
                    )
                slot = _Pending()
                self._pending[ident] = slot
                deadline = None if timeout is None else time.monotonic() + timeout
                self._waiting[ident] = (frame, deadline)
                self._waiting_bytes += len(frame)
                self._turn.notify_all()
            answered = slot.done.wait(
                None if deadline is None else max(0.0, deadline - time.monotonic()))
            if not answered:
                ran = self._abandon(ident, f"{method} ran past its deadline of {timeout:g}s")
                if not slot.done.is_set():
                    raise WasmCallError(
                        grpc.StatusCode.DEADLINE_EXCEEDED,
                        f"{method}: the sysml-wasm module did not answer within {timeout:g}s"
                        + ("; it was running the call, so it was stopped: connect again"
                           if ran else
                           "; the call waited behind others and never reached it"),
                    )
        except BaseException:
            # Wherever it was interrupted, the call is withdrawn; withdrawing twice does nothing.
            if ident is not None:
                self._abandon(ident, f"{method} was interrupted")
            raise
        if slot.error is not None:
            raise slot.error
        envelope = slot.envelope or {}
        error = envelope.get("error")
        if error is not None:
            raise WasmCallError(_status(error.get("code")), str(error.get("message", "")))
        try:
            response = json_format.ParseDict(
                envelope.get("result") or {}, response_type(), ignore_unknown_fields=True)
        except json_format.ParseError as exc:
            raise WasmCallError(
                grpc.StatusCode.INTERNAL,
                f"{method}: the sysml-wasm module answered with a "
                f"{response_type.DESCRIPTOR.name} this client cannot read: {exc}",
            ) from exc
        if method == "GetServerInfo":
            self._run_lint_options = CAPABILITY_RUN_LINT_OPTIONS in response.capabilities
        return response

    def _abandon(self, ident, why):
        """Withdraw a call its caller no longer waits for.

        One still waiting leaves the queue; the one the module is running stops
        the module, since nothing else stops the work.

        Returns:
            bool: Whether the module was running it
        """
        with self._lock:
            self._waiting.pop(ident, None)
            self._pending.pop(ident, None)
            if self._running != ident:
                # Counted again: an interrupted call may be queued but not yet counted.
                self._waiting_bytes = sum(len(frame) for frame, _ in self._waiting.values())
                return False
            # Still running, or answered past its deadline: stopped even if an interrupted
            # withdrawal got this far. Ended before unlocking, so no later call goes first.
            self._end_locked(f"was stopped because {why}")
        self._stop()
        return True

    def _forget_waiting(self):
        self._waiting.clear()
        self._waiting_bytes = 0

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
            self._end_locked(reason)

    def _end_locked(self, reason):
        if self._ended is None:
            self._ended = reason
        self._fail_pending_locked(self._closed)
        self._forget_waiting()
        self._cut_input_locked()
        self._turn.notify_all()

    def _fail_pending_locked(self, closed):
        """Fail every call awaiting an answer, each leaving only once failed, so none is lost."""
        while self._pending:
            ident = next(iter(self._pending))
            self._pending[ident].fail(self._closed_error() if closed else self._ended_error())
            del self._pending[ident]

    def _cut_input_locked(self):
        """Point the module's input at the null device.

        A call the writer is still handing over then never reaches the module.
        """
        if self._to_module >= 0:
            os.dup2(self._null, self._to_module, inheritable=False)

    # -- the module's threads --

    def _run(self, run):
        self._exit = run()

    def _write(self):
        try:
            while True:
                call = self._next_call()
                if call is None:
                    return
                ident, frame = call
                view = memoryview(frame)
                while view:
                    with self._lock:
                        # Stopped since it was handed over: the module never sees it.
                        if self._closed or self._ended is not None or self._running != ident:
                            return
                    view = view[os.write(self._to_module, view):]
        except OSError:
            pass
        finally:
            self._release_input()

    def _release_input(self):
        """Close the module's input, whose end is what ends the module."""
        with self._lock:
            fd, self._to_module = self._to_module, -1
        _close_fd(fd)

    def _next_call(self):
        """The next call still awaited, once the module answered the last; None once it ends."""
        with self._turn:
            while True:
                if self._closed or self._ended is not None:
                    return None
                if self._running is None and self._waiting:
                    ident, (frame, deadline) = self._waiting.popitem(last=False)
                    self._waiting_bytes -= len(frame)
                    slot = self._pending.get(ident)
                    # Failed already, by a close interrupted before it dropped the queue.
                    if slot is None or slot.done.is_set():
                        continue
                    # Its caller, not yet awake, drops it as never sent.
                    if deadline is not None and time.monotonic() >= deadline:
                        continue
                    self._running = ident
                    self._running_deadline = deadline
                    return ident, frame
                self._turn.wait()

    def _drop_in_child(self):
        """Close a forked child's copy of the module's input, which would keep it from ending."""
        self._closed = True
        fd, self._to_module = self._to_module, -1
        _close_fd(fd)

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
                    running = self._running
                    if ident != running or isinstance(ident, bool):
                        raise _Garbled(
                            f"answered call {ident!r} while running call {running!r}")
                    deadline = self._running_deadline
                    if deadline is not None and time.monotonic() >= deadline:
                        # Ran past its deadline: its caller stops the module, so none is sent.
                        continue
                    # Answered before it leaves the pending calls, which a failure fails.
                    slot = self._pending.get(ident)
                    if slot is not None:
                        slot.answer(envelope)
                    self._pending.pop(ident, None)
                    self._running = None
                    self._turn.notify_all()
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


def _run_lint_option(request):
    """The option a request sets that a module honors only if it reports run_lint_options."""
    name = request.DESCRIPTOR.name
    if name in ("ExecuteActionRequest", "ExecuteStateRequest"):
        if request.HasField("seed"):
            return "seed"
        if request.draws:
            return "draws"
        if request.clock_step:
            return "clock_step"
    elif name == "DiagnosticsRequest":
        if request.disable_lint:
            return "disable_lint"
        if request.enable_lint:
            return "enable_lint"
    return None


class _Garbled(Exception):
    """The module wrote something that is not a frame."""


def _close_fd(fd):
    """Close fd, if open."""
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


def _engine(wasmtime):
    """An engine whose modules another thread can stop, by advancing its epoch."""
    config = wasmtime.Config()
    config.epoch_interruption = True
    if _compiled_before_fork:
        config.parallel_compilation = False
    return wasmtime.Engine(config)


def _compile(wasmtime, source) -> Any:
    """A new engine, and source's module loaded into it, compiled once per process.

    The cache is keyed by a digest of the module's bytes; a file is read and hashed
    again only when its stat changes.
    """
    data: Optional[bytes] = None
    stamp = None
    file = None
    if isinstance(source, (bytes, bytearray, memoryview)):
        data = bytes(source)
    else:
        file = os.fspath(source)
        try:
            stat = os.stat(file)
        except OSError as exc:
            raise ConnectionError(f"no sysml-wasm module can be read at {file}: {exc}") from exc
        # Every write moves the ctime, but one in the same tick may not show: a ctime
        # that recent is not trusted (git's racy-timestamp rule).
        if time.time_ns() - stat.st_ctime_ns >= _SETTLED_NS:
            stamp = (os.path.realpath(file), stat.st_dev, stat.st_ino, stat.st_size,
                     stat.st_mtime_ns, stat.st_ctime_ns)
    with _compile_lock:
        # Read once: a writer still keeping an earlier module replaces it whole.
        kept = _kept
        if stamp is not None and stamp == kept.get("stamp"):
            digest = kept["digest"]
        else:
            if data is None:
                data = _read_module(file)
            digest = hashlib.sha256(data).digest()
        if kept.get("digest") == digest:
            kept["stamp"] = stamp
            engine = _engine(wasmtime)
            try:
                # A descriptor of its own, which a writer cannot close or reuse, held by
                # an object from the start, so no interrupt leaves it a bare number.
                with open(f"/dev/fd/{kept['file'].fileno()}", "rb", buffering=0) as held:
                    # A writer drops a module before closing its file, so a number closed
                    # and reused before the open shows here as a module no longer kept.
                    if _kept is kept:
                        path = f"/dev/fd/{held.fileno()}"
                        return engine, wasmtime.Module.deserialize_file(engine, path)
            except (wasmtime.WasmtimeError, OSError, ValueError):
                _forget_kept(kept)  # unreadable, or replaced since: compile it again
            if data is None:
                data = _read_module(file)
        engine = _engine(wasmtime)
        try:
            module = wasmtime.Module(engine, data)
        except wasmtime.WasmtimeError as exc:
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
        # Written on a thread of its own, which never forks: a fork on this thread,
        # from a signal handler too, then waits for the writer rather than for itself.
        writer = threading.Thread(target=_keep, args=(module.serialize(), digest, stamp),
                                  name="opensysml-wasm-keep", daemon=True)
        try:
            writer.start()
        except RuntimeError:
            return engine, module  # not kept: the next connection compiles again
        writer.join()
        return engine, module


def _keep(serialized, digest, stamp):
    """Keep a serialized module, read-only, for the next connections to map."""
    global _kept
    with _publish_lock:
        _forget_kept()
        # Unlinked as it is made, so no exit leaves it behind and only this process
        # (and a forked child) reaches it: Wasmtime runs a serialized module as found.
        written = None
        try:
            # Unbuffered, so close() has nothing to flush again on a full disk.
            written = tempfile.TemporaryFile(prefix="opensysml-wasm-", buffering=0)
            view = memoryview(serialized)
            while view:
                view = view[written.write(view):]
            # Read-only, with no writable descriptor left here or in a fork, so nothing
            # writes through /proc/<pid>/fd/<n> to what Wasmtime later maps as code.
            os.fchmod(written.fileno(), 0o400)
            sealed = open(f"/dev/fd/{written.fileno()}", "rb", buffering=0)
        except OSError:
            pass  # the next connection compiles again
        else:
            _kept = {"digest": digest, "stamp": stamp, "file": sealed}
        finally:
            if written is not None:
                written.close()


def _read_module(file) -> bytes:
    try:
        with open(file, "rb") as module:
            # Bounded before it is buffered, and as read: a device's size reads 0.
            size = os.fstat(module.fileno()).st_size
            chunks, read = [], 0
            while size <= MAX_MODULE_BYTES and read <= MAX_MODULE_BYTES:
                # A read allocates all it asks for, so it asks for what the size says.
                asked = size + 1 if not chunks else 1 << 20
                chunk = module.read(min(asked, MAX_MODULE_BYTES + 1 - read))
                if not chunk:
                    break
                chunks.append(chunk)
                read += len(chunk)
    except OSError as exc:
        raise ConnectionError(f"no sysml-wasm module can be read at {file}: {exc}") from exc
    if size > MAX_MODULE_BYTES or read > MAX_MODULE_BYTES:
        raise ConnectionError(
            f"the sysml-wasm module at {file} exceeds the {MAX_MODULE_BYTES}-byte limit")
    return b"".join(chunks)


def _forget_kept(kept=None):
    """Release the serialized module, or only kept if it is still the one kept."""
    global _kept
    current = _kept
    if kept is not None and kept is not current:
        return  # replaced, and closed by whoever replaced it
    _kept = {}
    file = current.get("file")
    if file is not None:
        file.close()


def _only_once(run):
    """run, doing nothing when called again: a connection that fails may call it twice."""
    once = threading.Lock()

    def run_once():
        if once.acquire(blocking=False):
            return run()
        return None

    return run_once


def _null_fd():
    """A descriptor on the null device, opened once per process."""
    global _null
    with _null_lock:
        if _null < 0:
            try:
                _null = os.open(os.devnull, os.O_WRONLY)
            except OSError as exc:
                raise ConnectionError(f"{os.devnull} cannot be opened: {exc}") from exc
        return _null


def _launch_wasi(source, stdin_fd, stdout_fd) -> Any:
    """Instantiate a wasip1 module on these descriptors, returning what runs it and what stops it.

    Wasmtime opens descriptors of its own from them: they stay the caller's.
    """
    global _ran
    if os.name == "nt":
        raise ConnectionError(
            "running sysml-wasm in this process needs a POSIX system: Wasmtime is "
            "handed the module's stdin and stdout as /dev/fd paths"
        )
    if _ran_before_fork:
        raise ConnectionError(
            "this process was forked after its connect_wasm() began starting a "
            "sysml-wasm module, even one that failed to start, and Wasmtime's "
            "threads stayed in the parent, so a module here would hang: "
            "fork before the first connect_wasm(), or start workers with the "
            "'spawn' or 'forkserver' multiprocessing method"
        )
    wasmtime = _wasmtime()
    engine, module = _compile(wasmtime, source)
    store = wasi = None
    try:
        linker = wasmtime.Linker(engine)
        linker.define_wasi()
        store = wasmtime.Store(engine)
        # Traps once the engine's epoch advances: the engine is this module's alone.
        store.set_epoch_deadline(1)
        wasi = wasmtime.WasiConfig()
        wasi.argv = ["sysml-wasm"]
        # The module resolves relative paths against PWD, as the service does
        # against the directory it is started in.
        wasi.env = [("PWD", os.getcwd())]
        wasi.preopen_dir("/", "/")
        # Handing a module its input starts the WASI threads a fork does not copy.
        _ran = True
        wasi.stdin_file = f"/dev/fd/{stdin_fd}"
        wasi.stdout_file = f"/dev/fd/{stdout_fd}"
        wasi.inherit_stderr()
        store.set_wasi(wasi)
        try:
            instance = linker.instantiate(store, module)
        except (wasmtime.WasmtimeError, wasmtime.Trap) as exc:
            raise ConnectionError(f"{module_label(source)} could not be started: {exc}") from exc
        start = instance.exports(store).get("_start")
        if not isinstance(start, wasmtime.Func):
            raise ConnectionError(
                f"{module_label(source)} does not export a WASI _start function: "
                f"build sysml-wasm with GOOS=wasip1 GOARCH=wasm (make "
                f"build-wasm-wasip1 writes bin/wasm/wasip1/sysml-wasm.wasm)"
            )
    except BaseException:
        # The store or the WASI configuration it was not yet handed, and a kept module,
        # hold descriptors as long as a traceback holds them.
        if store is not None:
            store.close()
        if wasi is not None:
            wasi.close()
        module.close()
        raise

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

    return run, engine.increment_epoch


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


def _hold_publication():
    _publish_lock.acquire()


def _release_publication():
    _publish_lock.release()


def _drop_channels_in_child():
    global _compiled_before_fork, _ran_before_fork, _null_lock, _compile_lock, _publish_lock
    # Compiled in the parent, by this module or any other caller, once Wasmtime is loaded.
    _compiled_before_fork = "wasmtime" in sys.modules
    _ran_before_fork = _ran
    # The threads that held them, opening the null device or compiling, are not in the child.
    _null_lock = threading.Lock()
    _compile_lock = threading.Lock()
    _publish_lock = threading.Lock()
    if "file" not in _kept:  # forked between dropping one module and keeping the next
        _kept.clear()
    for channel in list(_open_channels):
        channel._drop_in_child()
    _open_channels.clear()


if hasattr(os, "register_at_fork"):
    os.register_at_fork(before=_hold_publication, after_in_parent=_release_publication,
                        after_in_child=_drop_channels_in_child)


@atexit.register
def _close_open_channels():
    """Let every module still open end at its end of input before the interpreter does.

    The serialized module is released here too.
    """
    for channel in list(_open_channels):
        channel.close()
    with _compile_lock:
        _forget_kept()
