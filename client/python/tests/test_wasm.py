"""The in-process sysml-wasm engine: its host, and connections to the real module."""

import dis
import errno
import gc
import hashlib
import inspect
import io
import itertools
import json
import linecache
import os
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import types

import grpc
import pytest

import opensysml
from opensysml import Connection, connect_wasm
from opensysml.capabilities import MissingCapabilityError
from opensysml.errors import (
    ModelFileNotFoundError,
    OpenSysMLError,
    ServiceTimeoutError,
    StaleServiceError,
    UnsupportedOperationError,
)
from opensysml.proto import sysml_pb2, sysml_pb2_grpc
from opensysml.wasm import MAX_FRAME_BYTES, WASM_ENV, WasmCallError, WasmChannel
from tests.service_gate import service_binary
from tests.wasm_gate import require_wasmtime, wasm_module


def _read_frame(stream):
    length = None
    while True:
        line = stream.readline()
        if not line:
            return None
        line = line.strip()
        if not line:
            break
        name, _, value = line.partition(b":")
        if name.lower() == b"content-length":
            length = int(value)
    return json.loads(stream.read(length))


def _frame(envelope):
    body = json.dumps(envelope).encode()
    return b"Content-Length: %d\r\n\r\n%s" % (len(body), body)


class FakeModule:
    """A module of Python standing in for sysml-wasm on the same pipes.

    ``answer(request)`` returns the envelope to write, bytes to write as they
    are, a tuple of bytes to write before exiting, None to answer nothing, or an
    int to exit with that status. ``exit`` is what the module's run reports.
    Stopping it sets ``stopped``, which an answer still working waits on, and
    its run then ends as Wasmtime's does at an interrupt; each launch has its own.
    """

    def __init__(self, answer=None, exit="exited"):
        self.answer = answer or self.server_info
        self.exit = exit
        self.requests = []
        self.ended_input = threading.Event()
        self.stopped = threading.Event()

    @staticmethod
    def server_info(request):
        return {"jsonrpc": "2.0", "id": request["id"],
                "result": {"version": "fake", "capabilities": ["parse_sources"]}}

    def launch(self, source, stdin_fd, stdout_fd):
        stopped = self.stopped = threading.Event()
        # Its own descriptors, as Wasmtime opens: the caller closes the ones it lent.
        stdin_fd, stdout_fd = os.dup(stdin_fd), os.dup(stdout_fd)

        def run():
            with os.fdopen(stdin_fd, "rb") as calls, os.fdopen(stdout_fd, "wb") as answers:
                while True:
                    request = _read_frame(calls)
                    if request is None:
                        self.ended_input.set()
                        return self.exit
                    self.requests.append(request)
                    answer = self.answer(request)
                    if stopped.is_set():
                        return "trapped: wasm trap: interrupt"
                    if answer is None:
                        continue
                    if isinstance(answer, int):
                        return f"exited with status {answer}"
                    if isinstance(answer, tuple):
                        answers.write(answer[0])
                        return self.exit
                    try:
                        answers.write(answer if isinstance(answer, bytes) else _frame(answer))
                        answers.flush()
                    except BrokenPipeError:
                        return self.exit
        return run, stopped.set


@pytest.fixture
def fake(monkeypatch):
    module = FakeModule()
    monkeypatch.setattr("opensysml.wasm._launch_wasi", module.launch)
    return module


def _in_thread(call):
    """Run call on a thread, keeping what it raised for the test to check."""
    outcome = {}

    def run():
        try:
            outcome["value"] = call()
        except BaseException as exc:  # handed to the test thread
            outcome["error"] = exc

    thread = threading.Thread(target=run)
    thread.start()
    return thread, outcome


def _descriptors():
    """This process's open descriptors but an event poller's, once a stop's null device is open.

    Collected first: a module's memory image goes with the last object holding it.
    """
    opensysml.wasm._null_fd()
    # A closed connection's threads may still be letting go of their pipes.
    for thread in threading.enumerate():
        if thread.name.startswith("sysml-wasm"):
            thread.join(5)
    gc.collect()
    listing = os.open("/proc/self/fd", os.O_RDONLY)
    try:
        return sorted(name for name in os.listdir(listing)
                      if int(name) != listing and not _belongs_to_a_poller(name, listing))
    finally:
        os.close(listing)


def _belongs_to_a_poller(name, listing):
    """Whether a descriptor is an event poller's: grpc closes its own in the background."""
    try:
        target = os.readlink(name, dir_fd=listing)
    except FileNotFoundError:  # closed since it was listed
        return True
    return target in ("anon_inode:[eventpoll]", "anon_inode:[eventfd]")


def _close_quietly(fd):
    try:
        os.close(fd)
    except OSError:
        pass


def _fail_thread_start(monkeypatch, failing):
    """Fail starting the failing-th thread a connection starts; return those that started."""
    start = threading.Thread.start
    started = []

    def start_or_fail(thread):
        if thread.name.startswith("sysml-wasm"):
            if len(started) == failing:
                raise RuntimeError("can't start new thread")
            started.append(thread)
        start(thread)

    monkeypatch.setattr(threading.Thread, "start", start_or_fail)
    return started


def _assert_closed(outcome):
    error = outcome.get("error")
    assert isinstance(error, WasmCallError), outcome
    assert error.code() == grpc.StatusCode.UNAVAILABLE


def _interrupting(code, at, first=0, error=KeyboardInterrupt, withs=False):
    """A trace raising error, KeyboardInterrupt as Ctrl-C does, at the at-th line from first run in code.

    It skips ``with`` lines, whose exit the interpreter does not protect from an interrupt,
    or with withs only their exit, and for any other error ``try:`` lines, which raise nothing
    of themselves.
    """
    lines = []
    skipped = ("with ",) if error is KeyboardInterrupt else ("with ", "try:")
    entered = set()

    def local(frame, event, _arg):
        if event != "line" or frame.f_lineno < first:
            return local
        text = linecache.getline(frame.f_code.co_filename, frame.f_lineno).strip()
        if withs and text.startswith("with ") and frame.f_lineno not in entered:
            entered.add(frame.f_lineno)
        elif text.startswith(skipped):
            return local
        lines.append(frame.f_lineno)
        if len(lines) == at:
            raise error
        return local

    def trace(frame, event, _arg):
        return local if event == "call" and frame.f_code is code else None

    return trace, lines


def _interrupting_calls(code, at, first, last):
    """A trace raising KeyboardInterrupt as the at-th call from offset first to last of code returns.

    The interpreter delivers Ctrl-C as a call returns, before its result is stored, which
    a line trace never reaches: there a resource just made has no name yet to release it by.
    """
    instructions = list(dis.get_instructions(code))
    returns = {after.offset for call, after in itertools.pairwise(instructions)
               if call.opname.startswith("CALL") and first <= call.offset <= last}
    steps = []

    def local(frame, event, _arg):
        if event == "opcode" and frame.f_lasti in returns:
            steps.append(frame.f_lineno)
            if len(steps) == at:
                raise KeyboardInterrupt
        return local

    def trace(frame, event, _arg):
        if event == "call" and frame.f_code is code:
            frame.f_trace_opcodes = True
            sys.settrace(trace)  # 3.12 turns on instruction events only as a trace is set
            return local
        return None

    return trace, steps


def _held_with_one_queued(fake, queued):
    """An answer that holds the call till the module stops, with one more call queued behind it.

    The queued call has no deadline, so only a failure ends it; queued[-1] is
    [channel, what that call raised, its thread].
    """
    def answer(request):
        channel, failed = queued[-1][:2]

        def wait():
            try:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
            except WasmCallError as exc:
                failed.append(exc)

        caller = threading.Thread(target=wait, daemon=True)
        queued[-1].append(caller)
        caller.start()
        while not channel._waiting and caller.is_alive():
            time.sleep(0.005)
        fake.stopped.wait(30)
        return None

    return answer


def _assert_the_queued_call_failed(queued, lines):
    _, failed, caller = queued
    caller.join(5)
    assert not caller.is_alive(), lines
    assert [exc.code() for exc in failed] == [grpc.StatusCode.UNAVAILABLE], lines


def _stub(channel):
    return sysml_pb2_grpc.SysMLServiceStub(channel)


class TestTheHost:
    def test_an_answer_is_read_as_the_method_s_response_ignoring_fields_it_does_not_know(self, fake):
        fake.answer = lambda r: {"jsonrpc": "2.0", "id": r["id"], "result": {
            "version": "v", "capabilities": ["a"], "futureField": True}}
        channel = WasmChannel(b"module")
        try:
            info = _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
        finally:
            channel.close()
        assert (info.version, list(info.capabilities)) == ("v", ["a"])

    def test_a_call_is_framed_json_rpc_in_the_protojson_field_names(self, fake):
        fake.answer = lambda r: {"jsonrpc": "2.0", "id": r["id"], "result": {"modelHash": "h"}}
        channel = WasmChannel(b"module")
        try:
            answer = _stub(channel).ParseFile(
                sysml_pb2.ParseFileRequest(file_path="a.sysml", strict_conformance=True))
        finally:
            channel.close()
        assert answer.model_hash == "h"
        (request,) = fake.requests
        assert request["jsonrpc"] == "2.0"
        assert request["method"] == "ParseFile"
        assert request["params"] == {"filePath": "a.sysml", "strictConformance": True}

    def test_an_error_carries_the_module_s_code_and_message(self, fake):
        fake.answer = lambda r: {"jsonrpc": "2.0", "id": r["id"],
                                 "error": {"code": 5, "message": "no such model"}}
        channel = WasmChannel(b"module")
        try:
            stub, sent = _stub(channel), sysml_pb2.GetSymbolRequest()
            with pytest.raises(WasmCallError) as caught:
                stub.GetSymbol(sent)
        finally:
            channel.close()
        assert caught.value.code() == grpc.StatusCode.NOT_FOUND
        assert caught.value.details() == "no such model"
        assert isinstance(caught.value, grpc.RpcError)

    def test_concurrent_calls_get_their_own_answers_and_reach_the_module_one_at_a_time(self, fake):
        def answer(request):
            time.sleep(0.02)
            return {"jsonrpc": "2.0", "id": request["id"],
                    "result": {"modelHash": request["params"]["filePath"]}}

        fake.answer = answer
        channel = WasmChannel(b"module")
        results = {}

        def call(name):
            results[name] = _stub(channel).ParseFile(
                sysml_pb2.ParseFileRequest(file_path=name), timeout=30).model_hash

        threads = [threading.Thread(target=call, args=(f"f{i}",)) for i in range(4)]
        try:
            for thread in threads:
                thread.start()
            for thread in threads:
                thread.join(30)
        finally:
            channel.close()
        assert results == {f"f{i}": f"f{i}" for i in range(4)}

    def test_a_call_past_its_deadline_stops_the_module_and_the_next_call_fails_at_once(self, fake):
        def answer(request):
            fake.stopped.wait(30)
            return None

        fake.answer = answer
        channel = WasmChannel(b"module")
        try:
            stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
            with pytest.raises(WasmCallError) as caught:
                stub.GetServerInfo(sent, timeout=0.1)
            assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "it was stopped" in caught.value.details()
            assert fake.stopped.is_set()
            started = time.monotonic()
            stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
            with pytest.raises(WasmCallError) as later:
                stub.GetServerInfo(sent, timeout=30)
            assert time.monotonic() - started < 1
            assert later.value.code() == grpc.StatusCode.UNAVAILABLE
            assert "ran past its deadline" in later.value.details()
            channel._runner.join(5)
            assert not channel._runner.is_alive()
        finally:
            channel.close()

    def test_a_call_past_its_deadline_while_waiting_never_reaches_the_module(self, fake):
        release = threading.Event()

        def answer(request):
            if request["id"] == 1:
                release.wait(30)
            return {"jsonrpc": "2.0", "id": request["id"],
                    "result": {"version": f"call {request['id']}"}}

        fake.answer = answer
        channel = WasmChannel(b"module")
        first = []
        running = threading.Thread(target=lambda: first.append(
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)))
        try:
            running.start()
            while not fake.requests:
                time.sleep(0.01)
            stub, sent = _stub(channel), sysml_pb2.ParseFileRequest(content="x" * (1 << 20))
            with pytest.raises(WasmCallError) as caught:
                stub.ParseFile(sent, timeout=0.1)
            assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "never reached it" in caught.value.details()
            assert (len(channel._waiting), channel._waiting_bytes) == (0, 0)
            release.set()
            running.join(30)
            later = _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
        finally:
            release.set()
            channel.close()
        assert first[0].version == "call 1"
        assert later.version == "call 3"
        assert [r["method"] for r in fake.requests] == ["GetServerInfo", "GetServerInfo"]

    @staticmethod
    def _interrupt_the_next_call(monkeypatch):
        """Make the next call's wait raise KeyboardInterrupt, as Ctrl-C does."""
        class Interrupted(opensysml.wasm._Pending):
            def __init__(self):
                super().__init__()
                wait = self.done.wait

                def interrupted(timeout=None):
                    wait(0.05)
                    raise KeyboardInterrupt

                self.done.wait = interrupted

        monkeypatch.setattr(opensysml.wasm, "_Pending", Interrupted)

    def test_a_waiting_call_whose_caller_has_not_woken_past_its_deadline_is_never_sent(
            self, fake, monkeypatch):
        woke = threading.Event()

        class LateWaking(threading.Event):
            def wait(self, timeout=None):
                if timeout is not None and timeout < 1:
                    woke.wait(30)
                    return self.is_set()
                return super().wait(timeout)

        class Pending(opensysml.wasm._Pending):
            def __init__(self):
                super().__init__()
                self.done = LateWaking()

        monkeypatch.setattr(opensysml.wasm, "_Pending", Pending)
        release = threading.Event()

        def answer(request):
            if len(fake.requests) == 1:
                release.wait(30)
            return FakeModule.server_info(request)

        fake.answer = answer
        channel = WasmChannel(b"module")
        try:
            first, first_outcome = _in_thread(lambda: _stub(channel).GetServerInfo(
                sysml_pb2.ServerInfoRequest(), timeout=30))
            while not fake.requests:
                time.sleep(0.01)
            late, late_outcome = _in_thread(lambda: _stub(channel).GetServerInfo(
                sysml_pb2.ServerInfoRequest(), timeout=0.01))
            while not channel._waiting:
                time.sleep(0.01)
            time.sleep(0.05)
            release.set()
            first.join(30)
            assert "value" in first_outcome, first_outcome
            while channel._waiting or channel._running is not None:
                time.sleep(0.01)
            time.sleep(0.05)
            assert len(fake.requests) == 1
            woke.set()
            late.join(30)
            error = late_outcome.get("error")
            assert isinstance(error, WasmCallError), late_outcome
            assert error.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "never reached it" in error.details()
            assert not fake.stopped.is_set()
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
            assert len(fake.requests) == 2
        finally:
            channel.close()

    def test_a_call_stopped_after_it_is_handed_over_is_never_written(self, fake, monkeypatch):
        next_call = WasmChannel._next_call

        def handed_over_then_stopped(channel):
            call = next_call(channel)
            while call is not None and channel._ended is None:
                time.sleep(0.01)
            return call

        monkeypatch.setattr(WasmChannel, "_next_call", handed_over_then_stopped)
        channel = WasmChannel(b"module")
        try:
            stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
            with pytest.raises(WasmCallError) as caught:
                stub.GetServerInfo(sent, timeout=0.05)
            assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "it was stopped" in caught.value.details()
            channel._runner.join(5)
            assert not channel._runner.is_alive()
            assert fake.requests == []
        finally:
            channel.close()

    @pytest.mark.parametrize("descriptors", ["to spare", "exhausted at the stop"])
    def test_a_call_stopped_while_it_is_being_written_never_reaches_the_module(
            self, fake, monkeypatch, descriptors):
        write = os.write
        opened = {}

        def write_once_stopped(fd, data):
            channel = opened.get("channel")
            if channel is not None and fd == channel._to_module and not fake.requests:
                deadline = time.monotonic() + 5
                while channel._ended is None and time.monotonic() < deadline:
                    time.sleep(0.01)
            return write(fd, data)

        def exhausted(*_args, **_kwargs):
            raise OSError(errno.EMFILE, "Too many open files")

        monkeypatch.setattr(os, "write", write_once_stopped)
        channel = opened["channel"] = WasmChannel(b"module")
        if descriptors == "exhausted at the stop":
            monkeypatch.setattr(os, "open", exhausted)
        try:
            stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
            with pytest.raises(WasmCallError) as caught:
                stub.GetServerInfo(sent, timeout=0.05)
            assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert fake.ended_input.wait(5)
            assert fake.requests == []
        finally:
            channel.close()

    def test_a_call_stopped_past_its_deadline_lets_no_later_call_reach_the_module(
            self, fake, monkeypatch):
        end = WasmChannel._end

        def slow_end(channel, reason):
            time.sleep(0.3)
            end(channel, reason)

        monkeypatch.setattr(WasmChannel, "_end", slow_end)

        def answer(request):
            if len(fake.requests) == 1:
                time.sleep(0.15)
            return FakeModule.server_info(request)

        fake.answer = answer
        channel = WasmChannel(b"module")
        try:
            first, first_outcome = _in_thread(lambda: _stub(channel).GetServerInfo(
                sysml_pb2.ServerInfoRequest(), timeout=0.05))
            while not fake.requests:
                time.sleep(0.01)
            later, later_outcome = _in_thread(lambda: _stub(channel).GetServerInfo(
                sysml_pb2.ServerInfoRequest(), timeout=30))
            first.join(30)
            later.join(30)
            error = first_outcome.get("error")
            assert isinstance(error, WasmCallError), first_outcome
            assert error.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            _assert_closed(later_outcome)
            assert len(fake.requests) == 1
        finally:
            channel.close()

    def test_an_interrupted_call_still_waiting_leaves_the_queue_unsent(self, fake, monkeypatch):
        release = threading.Event()

        def answer(request):
            release.wait(30)
            return {"jsonrpc": "2.0", "id": request["id"], "result": {"version": "first"}}

        fake.answer = answer
        channel = WasmChannel(b"module")
        first = []
        running = threading.Thread(target=lambda: first.append(
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)))
        try:
            running.start()
            while not fake.requests:
                time.sleep(0.01)
            self._interrupt_the_next_call(monkeypatch)
            stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
            with pytest.raises(KeyboardInterrupt):
                stub.GetServerInfo(sent)
            monkeypatch.undo()
            assert (len(channel._waiting), channel._waiting_bytes) == (0, 0)
            release.set()
            running.join(30)
        finally:
            release.set()
            channel.close()
        assert first[0].version == "first"
        assert len(fake.requests) == 1

    def test_an_interrupted_call_the_module_is_running_stops_it(self, fake, monkeypatch):
        def answer(request):
            fake.stopped.wait(30)
            return None

        fake.answer = answer
        channel = WasmChannel(b"module")
        try:
            self._interrupt_the_next_call(monkeypatch)
            stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
            with pytest.raises(KeyboardInterrupt):
                stub.GetServerInfo(sent)
            monkeypatch.undo()
            assert fake.stopped.is_set()
            stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
            with pytest.raises(WasmCallError) as later:
                stub.GetServerInfo(sent, timeout=30)
            assert later.value.code() == grpc.StatusCode.UNAVAILABLE
            assert "was interrupted" in later.value.details()
        finally:
            channel.close()

    @pytest.mark.parametrize("traced", ["_call", "_abandon"])
    def test_a_call_interrupted_at_any_line_is_withdrawn_and_never_sent(self, fake, traced):
        release = threading.Event()

        def answer(request):
            if len(fake.requests) == 1:
                release.wait(30)
            return FakeModule.server_info(request)

        fake.answer = answer
        channel = WasmChannel(b"module")
        running, running_outcome = _in_thread(lambda: _stub(channel).GetServerInfo(
            sysml_pb2.ServerInfoRequest(), timeout=30))
        try:
            while not fake.requests:
                time.sleep(0.01)
            interrupted = 0
            for at in itertools.count(1):
                trace, lines = _interrupting(getattr(WasmChannel, traced).__code__, at)
                sys.settrace(trace)
                try:
                    _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.05)
                except KeyboardInterrupt:
                    interrupted += 1
                except WasmCallError as exc:
                    assert exc.code() == grpc.StatusCode.DEADLINE_EXCEEDED, exc
                finally:
                    sys.settrace(None)
                assert (len(channel._waiting), channel._waiting_bytes) == (0, 0), lines
                assert len(channel._pending) == 1, lines
                if len(lines) < at:
                    break
            assert interrupted > (10 if traced == "_call" else 2)
            release.set()
            running.join(30)
            assert "value" in running_outcome, running_outcome
            assert len(fake.requests) == 1
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
            assert len(fake.requests) == 2
        finally:
            release.set()
            channel.close()

    def test_a_call_past_its_deadline_whose_withdrawal_is_interrupted_still_stops_the_module(
            self, fake):
        queued = []
        fake.answer = _held_with_one_queued(fake, queued)
        interrupted = 0
        for at in itertools.count(1):
            channel = WasmChannel(b"module")
            queued.append([channel, []])
            trace, lines = _interrupting(WasmChannel._abandon.__code__, at)
            try:
                sys.settrace(trace)
                try:
                    _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.05)
                except KeyboardInterrupt:
                    interrupted += 1
                except WasmCallError as exc:
                    assert exc.code() == grpc.StatusCode.DEADLINE_EXCEEDED, exc
                finally:
                    sys.settrace(None)
                assert fake.stopped.wait(5), lines
                stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
                with pytest.raises(WasmCallError) as later:
                    stub.GetServerInfo(sent, timeout=30)
                assert later.value.code() == grpc.StatusCode.UNAVAILABLE
            finally:
                channel.close()
            _assert_the_queued_call_failed(queued[-1], lines)
            if len(lines) < at:
                break
        assert interrupted > 3

    def test_a_caller_that_starts_waiting_past_its_deadline_waits_no_longer(self, fake):
        def answer(request):
            if request["id"] == 1:
                time.sleep(0.4)
            return FakeModule.server_info(request)

        fake.answer = answer
        code = WasmChannel._call.__code__
        waits = [n for n, line in enumerate(inspect.getsource(WasmChannel._call).splitlines())
                 if "slot.done.wait(" in line]
        at_wait = code.co_firstlineno + waits[0]

        resumed = []

        def late(frame, event, _arg):
            if event == "line" and frame.f_lineno == at_wait and not resumed:
                resumed.append(True)
                time.sleep(0.6)  # a caller the scheduler resumes late
            return late

        channel = WasmChannel(b"module")
        try:
            sys.settrace(lambda frame, event, _arg:
                         late if event == "call" and frame.f_code is code else None)
            started = time.monotonic()
            try:
                stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
                with pytest.raises(WasmCallError) as caught:
                    stub.GetServerInfo(sent, timeout=0.3)
            finally:
                sys.settrace(None)
            assert time.monotonic() - started < 0.8
            assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "it was stopped" in caught.value.details()
        finally:
            channel.close()

    def test_an_answer_read_past_its_deadline_before_its_caller_wakes_stops_the_module(
            self, fake, monkeypatch):
        woke = threading.Event()

        class LateWaking(threading.Event):
            def wait(self, timeout=None):
                if timeout is not None and timeout < 1:
                    woke.wait(30)
                    return self.is_set()
                return super().wait(timeout)

        class Pending(opensysml.wasm._Pending):
            def __init__(self):
                super().__init__()
                self.done = LateWaking()

        monkeypatch.setattr(opensysml.wasm, "_Pending", Pending)
        answered = threading.Event()

        def answer(request):
            if len(fake.requests) == 1:
                time.sleep(0.2)
                answered.set()
            return FakeModule.server_info(request)

        fake.answer = answer
        channel = WasmChannel(b"module")
        try:
            late, late_outcome = _in_thread(lambda: _stub(channel).GetServerInfo(
                sysml_pb2.ServerInfoRequest(), timeout=0.05))
            while not fake.requests:
                time.sleep(0.01)
            behind, behind_outcome = _in_thread(lambda: _stub(channel).GetServerInfo(
                sysml_pb2.ServerInfoRequest(), timeout=30))
            assert answered.wait(30)
            time.sleep(0.2)
            woke.set()
            late.join(30)
            behind.join(30)
            error = late_outcome.get("error")
            assert isinstance(error, WasmCallError), late_outcome
            assert error.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "it was stopped" in error.details()
            assert fake.stopped.is_set()
            _assert_closed(behind_outcome)
            assert len(fake.requests) == 1
        finally:
            woke.set()
            channel.close()

    def test_a_connect_interrupted_at_any_line_keeps_nothing(self, fake):
        code = WasmChannel.__init__.__code__
        before = _descriptors()
        interrupted = 0
        for at in itertools.count(1):
            trace, lines = _interrupting(code, at)
            sys.settrace(trace)
            channel = None
            try:
                channel = WasmChannel(b"module")
            except KeyboardInterrupt:
                interrupted += 1
            finally:
                sys.settrace(None)
            if channel is not None:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
                channel.close()
            for thread in threading.enumerate():
                if thread.name.startswith("sysml-wasm"):
                    thread.join(5)
                    assert not thread.is_alive(), (lines, thread.name)
            assert _descriptors() == before, lines[-1:]
            if len(lines) < at:
                break
        assert interrupted > 20

    def test_a_connect_interrupted_as_it_closes_a_lent_pipe_end_closes_nothing_else(
            self, fake, monkeypatch):
        close = opensysml.wasm._close_fd
        reused = []

        def close_then_interrupt(fd):
            close(fd)
            if reused:
                return
            # Another thread's file takes the number just closed.
            other = os.open(os.devnull, os.O_RDONLY)
            if other != fd:
                os.dup2(other, fd)
                os.close(other)
            reused.append(fd)
            raise KeyboardInterrupt

        before = _descriptors()
        monkeypatch.setattr("opensysml.wasm._close_fd", close_then_interrupt)
        with pytest.raises(KeyboardInterrupt):
            WasmChannel(b"module")
        monkeypatch.undo()
        try:
            os.fstat(reused[0])
        finally:
            close(reused[0])
        for thread in threading.enumerate():
            if thread.name.startswith("sysml-wasm"):
                thread.join(5)
                assert not thread.is_alive(), thread.name
        assert _descriptors() == before

    def test_a_forked_child_dropping_its_input_twice_closes_nothing_else(self, monkeypatch):
        close = opensysml.wasm._close_fd
        reader, writer = os.pipe()
        channel = WasmChannel.__new__(WasmChannel)
        channel._to_module = writer
        reused = []

        def close_then_interrupt(fd):
            close(fd)
            if reused or fd < 0:
                return
            other = os.open(os.devnull, os.O_RDONLY)
            if other != fd:
                os.dup2(other, fd)
                os.close(other)
            reused.append(fd)
            raise KeyboardInterrupt

        monkeypatch.setattr("opensysml.wasm._close_fd", close_then_interrupt)
        try:
            with pytest.raises(KeyboardInterrupt):
                channel._drop_in_child()
            channel._drop_in_child()
            os.fstat(reused[0])
        finally:
            monkeypatch.undo()
            for fd in (reader, *reused):
                close(fd)

    def test_a_call_interrupted_at_any_line_while_answered_leaves_the_connection_serving(
            self, fake):
        before = _descriptors()
        interrupted = 0
        for at in itertools.count(1):
            channel = WasmChannel(b"module")
            trace, lines = _interrupting(WasmChannel._call.__code__, at)
            try:
                sys.settrace(trace)
                try:
                    _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
                except KeyboardInterrupt:
                    interrupted += 1
                finally:
                    sys.settrace(None)
                with channel._lock:
                    assert (channel._waiting, channel._waiting_bytes) == ({}, 0), lines
                    assert channel._pending == {}, lines
                if fake.stopped.is_set():
                    stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
                    with pytest.raises(WasmCallError) as later:
                        stub.GetServerInfo(sent, timeout=30)
                    assert later.value.code() == grpc.StatusCode.UNAVAILABLE, lines
                else:
                    _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
            finally:
                channel.close()
            if len(lines) < at:
                break
        assert interrupted > 10
        assert _descriptors() == before

    def test_a_call_past_its_deadline_interrupted_at_any_line_never_leaves_the_module_running_it(
            self, fake):
        queued = []
        fake.answer = _held_with_one_queued(fake, queued)
        interrupted = 0
        for at in itertools.count(1):
            channel = WasmChannel(b"module")
            queued.append([channel, []])
            trace, lines = _interrupting(WasmChannel._call.__code__, at)
            try:
                sys.settrace(trace)
                try:
                    _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.05)
                except KeyboardInterrupt:
                    interrupted += 1
                except WasmCallError as exc:
                    assert exc.code() == grpc.StatusCode.DEADLINE_EXCEEDED, exc
                finally:
                    sys.settrace(None)
                time.sleep(0.1)
                with channel._lock:
                    assert (channel._waiting, channel._waiting_bytes) == ({}, 0), lines
                    assert channel._pending == {}, lines
                if fake.requests:
                    assert fake.stopped.wait(5), lines
            finally:
                channel.close()
            if len(queued[-1]) > 2:
                _assert_the_queued_call_failed(queued[-1], lines)
            if len(lines) < at:
                break
        assert interrupted > 10

    @pytest.mark.parametrize(
        "work", ["_gated", "_run", "_write", "_next_call", "_read", "_read_header"])
    def test_a_connection_whose_thread_fails_at_any_line_fails_its_calls_and_keeps_nothing(
            self, fake, work):
        before = _descriptors()
        failed = 0
        for at in itertools.count(1):
            trace, lines = _interrupting(getattr(WasmChannel, work).__code__, at, error=MemoryError)
            # Kept until the threads end: a thread takes the hook once it runs, not at start().
            threading.settrace(trace)
            try:
                channel = WasmChannel(b"module")
                try:
                    for _ in range(2):
                        started = time.monotonic()
                        try:
                            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
                        except WasmCallError as exc:
                            assert exc.code() == grpc.StatusCode.UNAVAILABLE, (lines, exc)
                        assert time.monotonic() - started < 5, lines
                finally:
                    channel.close()
                for thread in threading.enumerate():
                    if thread.name.startswith("sysml-wasm"):
                        thread.join(5)
                        assert not thread.is_alive(), (lines, thread.name)
            finally:
                threading.settrace(None)
            assert _descriptors() == before, lines
            if len(lines) < at:
                break
            failed += 1
        assert failed >= (1 if work == "_run" else 3)

    def test_the_calls_waiting_are_bounded(self, fake, monkeypatch):
        monkeypatch.setattr(opensysml.wasm, "MAX_WAITING_CALLS", 2)

        def answer(request):
            fake.stopped.wait(30)
            return None

        fake.answer = answer
        channel = WasmChannel(b"module")
        waiting = []
        try:
            waiting.append(_in_thread(lambda: _stub(channel).GetServerInfo(
                sysml_pb2.ServerInfoRequest(), timeout=30)))
            while not fake.requests:
                time.sleep(0.01)
            for _ in range(2):
                waiting.append(_in_thread(lambda: _stub(channel).GetServerInfo(
                    sysml_pb2.ServerInfoRequest(), timeout=30)))
            while len(channel._waiting) < 2:
                time.sleep(0.01)
            stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
            with pytest.raises(WasmCallError) as caught:
                stub.GetServerInfo(sent, timeout=30)
            assert caught.value.code() == grpc.StatusCode.RESOURCE_EXHAUSTED
            assert "already wait" in caught.value.details()
        finally:
            channel.close()
            for thread, outcome in waiting:
                thread.join(30)
                _assert_closed(outcome)

    def test_a_module_that_exits_fails_the_call_waiting_and_every_later_one(self, fake):
        fake.answer = lambda request: 3
        channel = WasmChannel(b"module")
        try:
            for _ in range(2):
                stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
                with pytest.raises(WasmCallError) as caught:
                    stub.GetServerInfo(sent, timeout=30)
                assert caught.value.code() == grpc.StatusCode.UNAVAILABLE
                assert "exited with status 3" in caught.value.details()
        finally:
            channel.close()

    @pytest.mark.parametrize("written, reason", [
        (b"Content-Type: application/json\r\n\r\n{}", "without a Content-Length"),
        (b"Content-Length: %d\r\n\r\n" % (MAX_FRAME_BYTES + 1), "more than"),
        (b"Content-Length: 2\r\n\r\n{x", "not JSON-RPC"),
        ((b"Content-Length: 3\r\n\r\n{",), "in the middle of an answer"),
        ((b"Content-Length: 3\r\n",), "in the middle of a header"),
    ])
    def test_output_that_is_not_a_frame_ends_the_module(self, fake, written, reason):
        fake.answer = lambda request: written
        channel = WasmChannel(b"module")
        try:
            stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
            with pytest.raises(WasmCallError) as caught:
                stub.GetServerInfo(sent, timeout=30)
        finally:
            channel.close()
        assert caught.value.code() == grpc.StatusCode.UNAVAILABLE
        assert reason in caught.value.details()

    def test_close_fails_the_call_waiting_ends_the_module_s_input_and_refuses_later_calls(self, fake):
        fake.answer = lambda request: None
        channel = WasmChannel(b"module")
        failure = []

        def waiting():
            try:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
            except WasmCallError as exc:
                failure.append(exc.code())

        thread = threading.Thread(target=waiting)
        thread.start()
        while not fake.requests:
            time.sleep(0.01)
        channel.close()
        thread.join(30)
        assert failure == [grpc.StatusCode.UNAVAILABLE]
        assert fake.ended_input.wait(30)
        assert not channel._runner.is_alive()
        stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
        with pytest.raises(WasmCallError) as caught:
            stub.GetServerInfo(sent)
        assert caught.value.code() == grpc.StatusCode.UNAVAILABLE
        assert "is closed" in caught.value.details()
        channel.close()

    def test_a_close_interrupted_at_any_line_never_sends_a_call_it_failed(self, fake):
        release = threading.Event()

        def answer(request):
            if len(fake.requests) == 1:
                release.wait(30)
            return FakeModule.server_info(request)

        fake.answer = answer
        interrupted = 0
        reached = set()
        for at in itertools.count(1):
            release.clear()
            fake.requests.clear()
            channel = WasmChannel(b"module")
            try:
                running, _ = _in_thread(lambda channel=channel: _stub(channel).GetServerInfo(
                    sysml_pb2.ServerInfoRequest()))
                while not fake.requests:
                    time.sleep(0.005)
                queued, outcome = _in_thread(lambda channel=channel: _stub(channel).GetServerInfo(
                    sysml_pb2.ServerInfoRequest()))
                while not channel._waiting:
                    time.sleep(0.005)
                trace, lines = _interrupting(WasmChannel.close.__code__, at, withs=True)
                sys.settrace(trace)
                try:
                    channel.close()
                except KeyboardInterrupt:
                    interrupted += 1
                finally:
                    sys.settrace(None)
                release.set()
                queued.join(5)
                assert not queued.is_alive(), lines
                while channel._running is not None and channel._reader.is_alive():
                    time.sleep(0.005)
                time.sleep(0.2)
                if "error" in outcome:
                    assert outcome["error"].code() == grpc.StatusCode.UNAVAILABLE, lines
                    assert len(fake.requests) == 1, lines
                running.join(5)
            finally:
                release.set()
                channel.close()
            reached.update(lines)
            if len(lines) < at:
                break
        assert interrupted > 3
        source, first = inspect.getsourcelines(WasmChannel.close)
        assert {first + i for i, text in enumerate(source) if text.strip().startswith("with ")} <= reached

    def test_a_close_interrupted_at_any_line_and_called_again_stops_the_module(self, fake):
        def answer(request):
            fake.stopped.wait(30)
            return None

        fake.answer = answer
        missed = []
        for at in itertools.count(1):
            fake.requests.clear()
            channel = WasmChannel(b"module")
            running, _ = _in_thread(lambda channel=channel: _stub(channel).GetServerInfo(
                sysml_pb2.ServerInfoRequest(), timeout=30))
            while not fake.requests:
                time.sleep(0.005)
            trace, lines = _interrupting(WasmChannel.close.__code__, at, withs=True)
            sys.settrace(trace)
            try:
                channel.close()
            except KeyboardInterrupt:
                pass
            finally:
                sys.settrace(None)
            channel.close()
            if not (fake.stopped.is_set() and not channel._runner.is_alive()):
                missed.append(lines[-1])
            fake.stopped.set()
            running.join(5)
            if len(lines) < at:
                break
        assert not missed

    def test_close_stops_a_module_in_the_middle_of_a_call(self, fake):
        def answer(request):
            fake.stopped.wait(30)
            return None

        fake.answer = answer
        channel = WasmChannel(b"module")
        waiting, outcome = _in_thread(lambda: _stub(channel).GetServerInfo(
            sysml_pb2.ServerInfoRequest(), timeout=30))
        while not fake.requests:
            time.sleep(0.01)
        started = time.monotonic()
        channel.close()
        assert time.monotonic() - started < 2
        assert fake.stopped.is_set()
        assert not channel._runner.is_alive()
        waiting.join(30)
        _assert_closed(outcome)

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_a_forked_child_neither_calls_the_module_nor_keeps_it_from_ending(self, fake):
        channel = WasmChannel(b"module")
        child = os.fork()
        if child == 0:
            try:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=5)
            except WasmCallError as exc:
                refused = exc.code() == grpc.StatusCode.UNAVAILABLE and "fork()" in exc.details()
                time.sleep(5)
                os._exit(0 if refused else 1)
            os._exit(2)
        try:
            started = time.monotonic()
            channel.close()
            kept_open = "the child's copy of the module's input kept it open"
            assert fake.ended_input.is_set(), kept_open
            assert time.monotonic() - started < 2, kept_open
        finally:
            _, status = os.waitpid(child, 0)
        assert os.waitstatus_to_exitcode(status) == 0

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="lists /proc/self/fd")
    def test_a_launch_that_fails_leaves_no_descriptor_it_was_lent(self):
        lent = []

        def launch(source, stdin_fd, stdout_fd):
            lent.extend((stdin_fd, stdout_fd))
            raise ConnectionError("cannot start")

        before = _descriptors()
        with pytest.raises(ConnectionError, match="cannot start"):
            WasmChannel(b"module", launch=launch)
        assert _descriptors() == before
        assert len(lent) == 2

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="lists /proc/self/fd")
    def test_a_connect_that_cannot_make_its_second_pipe_keeps_no_descriptor(
            self, fake, monkeypatch):
        pipe = os.pipe
        made = []

        def second_fails():
            if made:
                raise OSError(errno.EMFILE, os.strerror(errno.EMFILE))
            made.append(pipe())
            return made[-1]

        before = _descriptors()
        monkeypatch.setattr(os, "pipe", second_fails)
        for _ in range(3):
            made.clear()
            with pytest.raises(OSError) as raised:
                WasmChannel(b"module")
            assert raised.value.errno == errno.EMFILE
        monkeypatch.undo()
        assert _descriptors() == before

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="lists /proc/self/fd")
    @pytest.mark.parametrize("failing", [0, 1, 2])
    def test_a_connect_that_cannot_make_its_threads_stops_the_module_and_keeps_nothing(
            self, fake, monkeypatch, failing):
        before = _descriptors()
        init = threading.Thread.__init__
        made = []

        def make_or_fail(thread, *args, **kwargs):
            if kwargs.get("name", "").startswith("sysml-wasm"):
                if len(made) == failing:
                    raise MemoryError
                made.append(thread)
            init(thread, *args, **kwargs)

        monkeypatch.setattr(threading.Thread, "__init__", make_or_fail)
        with pytest.raises(MemoryError):
            WasmChannel(b"module")
        monkeypatch.undo()
        assert fake.stopped.is_set()
        assert _descriptors() == before

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="lists /proc/self/fd")
    def test_a_connect_that_cannot_track_its_channel_stops_the_module_and_keeps_nothing(
            self, fake, monkeypatch):
        before = _descriptors()
        started = _fail_thread_start(monkeypatch, 3)

        class Untrackable(set):
            def add(self, _channel):
                raise MemoryError

        monkeypatch.setattr("opensysml.wasm._open_channels", Untrackable())
        with pytest.raises(MemoryError):
            WasmChannel(b"module")
        monkeypatch.undo()
        for thread in started:
            thread.join(5)
            assert not thread.is_alive()
        assert fake.stopped.is_set()
        assert _descriptors() == before

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="lists /proc/self/fd")
    def test_a_connect_whose_module_thread_starts_late_runs_the_module_once(
            self, fake, monkeypatch):
        launch = fake.launch
        runs = []

        def counting(source, stdin_fd, stdout_fd):
            run, stop = launch(source, stdin_fd, stdout_fd)
            return (lambda: runs.append(1) or run()), stop

        monkeypatch.setattr("opensysml.wasm._launch_wasi", counting)
        before = _descriptors()
        start = threading.Thread.start
        late = []

        def interrupted_after_spawning(thread):
            # Ctrl+C lands in start() once the thread exists but before it runs.
            if thread.name.startswith("sysml-wasm"):
                late.append(threading.Timer(0.2, start, (thread,)))
                start(late[-1])
                raise KeyboardInterrupt
            start(thread)

        monkeypatch.setattr(threading.Thread, "start", interrupted_after_spawning)
        with pytest.raises(KeyboardInterrupt):
            WasmChannel(b"module")
        monkeypatch.undo()
        late[0].join(5)
        late[0].args[0].join(5)
        assert runs == [1]
        assert _descriptors() == before

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="lists /proc/self/fd")
    def test_a_connect_failing_once_its_answers_own_their_descriptor_closes_it_once(
            self, fake, monkeypatch):
        reused = []

        def failing(raw, *args, **kwargs):
            # As io.open does: it closes what it was handed, which another thread reopens.
            if not isinstance(raw, io.FileIO):
                raw = io.FileIO(raw, "rb")
            raw.close()
            reused.append(os.open(os.devnull, os.O_RDONLY))
            raise MemoryError

        monkeypatch.setattr("opensysml.wasm.io", types.SimpleNamespace(
            open=failing, FileIO=io.FileIO, BufferedReader=failing))
        try:
            with pytest.raises(MemoryError):
                WasmChannel(b"module")
            os.fstat(reused[0])
        finally:
            for fd in reused:
                _close_quietly(fd)

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="lists /proc/self/fd")
    @pytest.mark.parametrize("failing", [0, 1, 2])
    def test_a_connect_whose_threads_cannot_all_start_keeps_nothing(
            self, fake, monkeypatch, failing):
        before = _descriptors()
        started = _fail_thread_start(monkeypatch, failing)
        with pytest.raises(RuntimeError, match="can't start new thread"):
            WasmChannel(b"module")
        monkeypatch.undo()
        for thread in started:
            thread.join(5)
            assert not thread.is_alive(), thread.name
        assert _descriptors() == before

    def test_a_call_larger_than_the_module_reads_is_refused_before_it_is_sent(self, fake):
        channel = WasmChannel(b"module")
        try:
            stub, sent = _stub(channel), sysml_pb2.ParseFileRequest(content="x" * MAX_FRAME_BYTES)
            with pytest.raises(WasmCallError) as caught:
                stub.ParseFile(sent)
        finally:
            channel.close()
        assert caught.value.code() == grpc.StatusCode.RESOURCE_EXHAUSTED
        assert fake.requests == []

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_a_child_forked_while_a_module_compiles_can_compile_one(self):
        with opensysml.wasm._compile_lock:
            child = os.fork()
            if child == 0:
                os._exit(0 if opensysml.wasm._compile_lock.acquire(timeout=5) else 1)
        _, status = os.waitpid(child, 0)
        assert os.waitstatus_to_exitcode(status) == 0


_RUN_LINT_OPTIONS = [
    ("ExecuteAction", sysml_pb2.ExecuteActionRequest(seed=0), "seed"),
    ("ExecuteAction", sysml_pb2.ExecuteActionRequest(draws="min"), "draws"),
    ("ExecuteAction", sysml_pb2.ExecuteActionRequest(clock_step=0.5), "clock_step"),
    ("ExecuteState", sysml_pb2.ExecuteStateRequest(seed=7), "seed"),
    ("ExecuteState", sysml_pb2.ExecuteStateRequest(draws="max"), "draws"),
    ("ExecuteState", sysml_pb2.ExecuteStateRequest(clock_step=1.0), "clock_step"),
    ("GetDiagnostics", sysml_pb2.DiagnosticsRequest(disable_lint=["unused"]), "disable_lint"),
    ("GetDiagnostics", sysml_pb2.DiagnosticsRequest(enable_lint=["unused"]), "enable_lint"),
]


_SUPPORTED_RUN_CAPABILITIES = [
    *((run, supported) for run in ("execute_action", "execute_state")
      for supported in ({"schedule": "reverse"}, {"performer": "P::p"}, {"trace": True})),
    ("execute_action", {"unit_system": "SI"}),
]


def _reporting(capabilities):
    def answer(request):
        if request["method"] == "GetServerInfo":
            return {"jsonrpc": "2.0", "id": request["id"],
                    "result": {"version": "fake", "capabilities": capabilities}}
        return {"jsonrpc": "2.0", "id": request["id"], "result": {}}
    return answer


class TestRunAndLintOptions:
    @pytest.mark.parametrize("method,request_,option", _RUN_LINT_OPTIONS)
    def test_an_option_is_refused_before_it_reaches_a_module_not_reporting_run_lint_options(
            self, fake, method, request_, option):
        fake.answer = _reporting(["parse_sources"])
        channel = WasmChannel(b"module")
        try:
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
            call = getattr(_stub(channel), method)
            with pytest.raises(WasmCallError) as refused:
                call(request_)
        finally:
            channel.close()
        assert refused.value.code() == grpc.StatusCode.UNIMPLEMENTED
        assert option in refused.value.details()
        assert "run_lint_options" in refused.value.details()
        assert [r["method"] for r in fake.requests] == ["GetServerInfo"]

    @pytest.mark.parametrize("method,request_,option", _RUN_LINT_OPTIONS)
    def test_an_option_is_refused_before_the_module_has_reported_anything(
            self, fake, method, request_, option):
        channel = WasmChannel(b"module")
        try:
            call = getattr(_stub(channel), method)
            with pytest.raises(WasmCallError, match=option):
                call(request_)
        finally:
            channel.close()
        assert fake.requests == []

    @pytest.mark.parametrize("method,request_,option", _RUN_LINT_OPTIONS)
    def test_an_option_reaches_a_module_reporting_run_lint_options(
            self, fake, method, request_, option):
        fake.answer = _reporting(["parse_sources", "run_lint_options"])
        channel = WasmChannel(b"module")
        try:
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
            getattr(_stub(channel), method)(request_)
        finally:
            channel.close()
        assert [r["method"] for r in fake.requests] == ["GetServerInfo", method]
        assert fake.requests[1]["params"]

    def test_a_module_that_stops_reporting_run_lint_options_is_refused_them_again(self, fake):
        reports = [["run_lint_options"], []]
        fake.answer = lambda r: _reporting(reports[0])(r)
        channel = WasmChannel(b"module")
        try:
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
            _stub(channel).ExecuteAction(sysml_pb2.ExecuteActionRequest(seed=1))
            reports.pop(0)
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
            stub, sent = _stub(channel), sysml_pb2.ExecuteActionRequest(seed=1)
            with pytest.raises(WasmCallError, match="seed"):
                stub.ExecuteAction(sent)
        finally:
            channel.close()

    @pytest.mark.parametrize("method,request_", [
        ("ExecuteAction", sysml_pb2.ExecuteActionRequest(model_hash="h", schedule="reverse")),
        ("ExecuteState", sysml_pb2.ExecuteStateRequest(model_hash="h")),
        ("GetDiagnostics", sysml_pb2.DiagnosticsRequest(model_hash="h")),
    ])
    def test_a_call_setting_none_of_them_needs_no_capability(self, fake, method, request_):
        fake.answer = _reporting(["parse_sources"])
        channel = WasmChannel(b"module")
        try:
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
            getattr(_stub(channel), method)(request_)
        finally:
            channel.close()
        assert [r["method"] for r in fake.requests] == ["GetServerInfo", method]

    def test_a_connection_raises_unsupported_operation_error_naming_the_option(self, fake):
        fake.answer = _reporting(["parse_sources"])
        with connect_wasm(b"module") as conn:
            with pytest.raises(UnsupportedOperationError, match="disable_lint"):
                conn.diagnostics("h", disable_lint=["unused"])
            conn.diagnostics("h")
        assert [r["method"] for r in fake.requests] == ["GetServerInfo", "GetDiagnostics"]

    @pytest.mark.parametrize("run,supported", _SUPPORTED_RUN_CAPABILITIES)
    @pytest.mark.parametrize("option,value", [("seed", 0), ("draws", "max"), ("clock_step", 0.5)])
    def test_a_refused_option_is_named_beside_a_capability_the_module_reports(
            self, fake, run, supported, option, value):
        fake.answer = _reporting(["parse_sources", "schedule", "performer", "action_trace",
                                  "state_trace", "unit_system"])
        with connect_wasm(b"module") as conn:
            with pytest.raises(UnsupportedOperationError, match=option) as refused:
                getattr(conn, run)("A", "h", **supported, **{option: value})
        assert not isinstance(refused.value, MissingCapabilityError)
        assert [r["method"] for r in fake.requests] == ["GetServerInfo"]

    def test_a_closed_channel_is_unavailable_before_an_option_is_refused(self, fake):
        fake.answer = _reporting(["parse_sources"])
        channel = WasmChannel(b"module")
        channel.close()
        stub, sent = _stub(channel), sysml_pb2.ExecuteActionRequest(seed=0)
        with pytest.raises(WasmCallError) as refused:
            stub.ExecuteAction(sent)
        assert refused.value.code() == grpc.StatusCode.UNAVAILABLE

    def test_a_connection_to_a_module_reporting_it_sends_the_lint_selection(self, fake):
        fake.answer = _reporting(["parse_sources", "run_lint_options"])
        with connect_wasm(b"module") as conn:
            conn.diagnostics("h", enable_lint=["unused"])
        assert fake.requests[-1]["params"]["enableLint"] == ["unused"]


class TestConnectingToAModule:
    def test_errors_translate_as_a_service_s_do(self, fake):
        def answer(request):
            if request["method"] == "GetServerInfo":
                return FakeModule.server_info(request)
            return {"jsonrpc": "2.0", "id": request["id"],
                    "error": {"code": 5, "message": "file not found: open a.sysml"}}

        fake.answer = answer
        with connect_wasm(b"module") as conn:
            with pytest.raises(ModelFileNotFoundError):
                conn.load("a.sysml")

    def test_a_deadline_raises_service_timeout_error(self, fake):
        def answer(request):
            if request["method"] == "GetServerInfo":
                return FakeModule.server_info(request)
            return None

        fake.answer = answer
        with connect_wasm(b"module", timeout=0.1) as conn:
            with pytest.raises(ServiceTimeoutError):
                conn.load("a.sysml")

    def test_the_release_and_capabilities_asked_for_are_checked_against_the_module(self, fake):
        with pytest.raises(StaleServiceError):
            connect_wasm(b"module", version="v9.9.9")
        with pytest.raises(MissingCapabilityError):
            connect_wasm(b"module", require_capabilities=["render_view"])
        with connect_wasm(b"module", require_capabilities=["parse_sources"]) as conn:
            assert conn.server_info().version == "fake"
            assert "sysml-wasm module" in conn.server_info().origin

    def test_the_service_environment_is_not_the_module_s(self, fake, monkeypatch):
        monkeypatch.setenv("OPENSYSML_GRPC_VERSION", "v9.9.9")
        monkeypatch.setenv("OPENSYSML_SERVICE", "localhost:1")
        monkeypatch.setenv("OPENSYSML_GRPC_TOKEN", "secret")
        monkeypatch.setenv("OPENSYSML_USER_LIBRARY_PATH", "/nowhere")
        with connect_wasm(b"module") as conn:
            assert conn.server_info().version == "fake"

    @pytest.mark.parametrize("named", [
        {"host": "example.org"}, {"port": 50051}, {"token": "t"}, {"user_library_path": "/lib"},
        {"protocol": "connect"}, {"protocol": "connect", "encoding": "json"},
        {"root_certificates": b"-----BEGIN CERTIFICATE-----\n"},
    ])
    def test_a_module_connection_names_no_service(self, fake, named):
        with pytest.raises(ValueError, match="names no service"):
            Connection(wasm=b"module", **named)

    def test_a_module_connection_has_no_url(self, fake):
        with connect_wasm(b"module") as conn:
            assert conn.url is None

    def test_with_no_module_named_the_error_says_how_to_name_one(self, monkeypatch):
        monkeypatch.delenv(WASM_ENV, raising=False)
        with pytest.raises(ConnectionError, match=WASM_ENV):
            connect_wasm()

    def test_the_environment_names_the_module(self, fake, monkeypatch):
        seen = []
        launch = fake.launch
        monkeypatch.setattr("opensysml.wasm._launch_wasi",
                            lambda source, i, o: seen.append(source) or launch(source, i, o))
        monkeypatch.setenv(WASM_ENV, "/somewhere/sysml-wasm.wasm")
        with connect_wasm():
            pass
        assert seen == ["/somewhere/sysml-wasm.wasm"]

    @pytest.mark.parametrize("failure", [
        "no module named", "a missing module", "no wasmtime", "not webassembly",
        "no null device", "forked after a module started"])
    def test_every_connect_failure_is_the_package_s_connection_error(
            self, failure, monkeypatch, tmp_path):
        module = b"module"
        if failure == "no module named":
            monkeypatch.delenv(WASM_ENV, raising=False)
            module = None
        elif failure == "a missing module":
            require_wasmtime()
            module = str(tmp_path / "missing.wasm")
        elif failure == "no wasmtime":
            monkeypatch.setitem(sys.modules, "wasmtime", None)
        elif failure == "not webassembly":
            require_wasmtime()
            module = b"not a module"
        elif failure == "no null device":
            monkeypatch.setattr(opensysml.wasm, "_null", -1)

            def exhausted(*_args, **_kwargs):
                raise OSError(errno.EMFILE, "Too many open files")

            monkeypatch.setattr(os, "open", exhausted)
        else:
            monkeypatch.setattr(opensysml.wasm, "_ran_before_fork", True)
        with pytest.raises(opensysml.ConnectionError) as caught:
            connect_wasm(module)
        assert isinstance(caught.value, OpenSysMLError)
        assert isinstance(caught.value, ConnectionError)

    def test_without_wasmtime_the_error_names_the_extra(self, monkeypatch):
        monkeypatch.setitem(sys.modules, "wasmtime", None)
        with pytest.raises(ConnectionError, match=r"opensysml\[wasm\]"):
            connect_wasm(b"module")


class TestLoadingAModule:
    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_a_child_forked_after_a_module_ran_is_refused_at_once(self):
        script = """
import os, signal, sys, time, opensysml
def refused():
    signal.alarm(60)  # where the module hangs instead
    began = time.monotonic()
    try:
        opensysml.connect_wasm(sys.argv[1])
    except ConnectionError as exc:
        return "forked" in str(exc) and time.monotonic() - began < 5
    return False
def in_child(check):
    child = os.fork()
    if child == 0:
        os._exit(0 if check() else 1)
    return os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]) == 0
def refused_here_and_in_a_grandchild():
    return refused() and in_child(refused)
connection = opensysml.connect_wasm(sys.argv[1])
connection.load_from_content("part def A;")
assert in_child(refused_here_and_in_a_grandchild), "with the connection open"
connection.close()
assert in_child(refused_here_and_in_a_grandchild), "with the connection closed"
"""
        finished = subprocess.run(
            [sys.executable, "-c", script, wasm_module()], capture_output=True, timeout=120)
        assert finished.returncode == 0, finished.stderr.decode()

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_a_child_forked_after_a_module_failed_to_start_is_refused_only_if_it_had_input(self):
        require_wasmtime()
        script = """
import os, signal, sys, time, wasmtime, opensysml, opensysml.wasm as wasm
def child_refused():
    child = os.fork()
    if child == 0:
        signal.alarm(60)
        began = time.monotonic()
        try:
            opensysml.connect_wasm(sys.argv[1])
        except ConnectionError as exc:
            os._exit(0 if "forked" in str(exc) and time.monotonic() - began < 5 else 2)
        os._exit(1)
    return os.waitstatus_to_exitcode(os.waitpid(child, 0)[1])
for refused in ['(module (memory (export "_start") 1))', '(module (import "x" "y" (func)))']:
    try:
        opensysml.connect_wasm(wasmtime.wat2wasm(refused))
    except ConnectionError:
        pass
child = os.fork()
if child == 0:
    os._exit(1 if wasm._ran_before_fork else 0)
assert os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]) == 0, "refused before any input"
unresolved = wasmtime.wat2wasm(
    '(module (import "wasi_snapshot_preview1" "no_such_call" (func)) (func (export "_start")))')
try:
    opensysml.connect_wasm(unresolved)
except ConnectionError as exc:
    assert "could not be started" in str(exc), exc
assert child_refused() == 0, "a module hangs here once one had its input"
"""
        finished = subprocess.run(
            [sys.executable, "-c", script, wasm_module()], capture_output=True, timeout=120)
        assert finished.returncode == 0, finished.stderr.decode()

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_only_a_child_forked_after_a_module_compiled_compiles_on_one_thread(self):
        require_wasmtime()
        script = """
import os, sys, opensysml.wasm as wasm
def forked(check):
    child = os.fork()
    if child == 0:
        os._exit(0 if check() else 1)
    return os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]) == 0
def serial():
    return wasm._compiled_before_fork and forked(lambda: wasm._compiled_before_fork)
assert forked(lambda: not wasm._compiled_before_fork), "serial before Wasmtime is loaded"
import wasmtime
wasmtime.Module(wasmtime.Engine(), wasmtime.wat2wasm('(module (func (export "_start")))'))
assert not wasm._compiled_before_fork, "serial in the process that compiled"
assert forked(serial), "parallel in a child or grandchild after a compile, ours or not"
"""
        finished = subprocess.run([sys.executable, "-c", script], capture_output=True, timeout=60)
        assert finished.returncode == 0, finished.stderr.decode()

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_a_child_forked_after_a_module_was_only_compiled_runs_it(self):
        require_wasmtime()
        script = """
import os, signal, sys, wasmtime, opensysml, opensysml.wasm as wasm
wasm._compile(wasmtime, sys.argv[1])
child = os.fork()
if child == 0:
    signal.alarm(150)  # compiling on one thread takes about 40 s
    with opensysml.connect_wasm(sys.argv[1]) as connection:
        connection.load_from_content("part def A;")
    os._exit(0)
sys.exit(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]))
"""
        finished = subprocess.run(
            [sys.executable, "-c", script, wasm_module()], capture_output=True, timeout=180)
        assert finished.returncode == 0, finished.stderr.decode()

    def test_a_missing_module_is_named(self, tmp_path):
        require_wasmtime()
        missing = tmp_path / "sysml-wasm.wasm"
        with pytest.raises(ConnectionError, match="no sysml-wasm module can be read"):
            connect_wasm(missing)

    def test_a_module_file_over_the_limit_is_refused_unread(self, tmp_path):
        require_wasmtime()
        oversized = tmp_path / "sysml-wasm.wasm"
        with open(oversized, "wb") as file:
            file.truncate(opensysml.wasm.MAX_MODULE_BYTES + 1)  # sparse: nothing is written
        with pytest.raises(ConnectionError, match="exceeds the 268435456-byte limit"):
            connect_wasm(oversized)

    @pytest.mark.skipif(not os.path.exists("/dev/zero"), reason="reads /dev/zero")
    def test_a_module_longer_than_its_size_says_is_refused_once_read_past_the_limit(
            self, monkeypatch):
        require_wasmtime()
        monkeypatch.setattr(opensysml.wasm, "MAX_MODULE_BYTES", 1 << 10)
        with pytest.raises(ConnectionError, match="exceeds the 1024-byte limit"):
            connect_wasm("/dev/zero")

    @pytest.mark.skipif(not os.path.exists("/proc/self/status"), reason="reads /proc")
    def test_a_small_module_file_is_read_without_room_for_the_limit(self, tmp_path):
        module = tmp_path / "sysml-wasm.wasm"
        module.write_bytes(b"\0asm" + bytes(1 << 10))
        script = """
import re, resource, sys, opensysml.wasm as wasm
with open("/proc/self/status") as status:
    mapped = int(re.search(r"VmSize:\\s+(\\d+) kB", status.read()).group(1)) << 10
_, hard = resource.getrlimit(resource.RLIMIT_AS)
resource.setrlimit(resource.RLIMIT_AS, (mapped + (64 << 20), hard))
assert len(wasm._read_module(sys.argv[1])) == 1028
"""
        finished = subprocess.run(
            [sys.executable, "-c", script, str(module)], capture_output=True, timeout=60)
        assert finished.returncode == 0, finished.stderr.decode()

    def test_bytes_that_are_not_webassembly_are_refused(self):
        require_wasmtime()
        with pytest.raises(ConnectionError, match="not a WebAssembly module"):
            connect_wasm(b"not a module")

    def test_a_js_build_is_told_apart_from_a_wasip1_one(self):
        wasmtime = require_wasmtime()
        js_build = wasmtime.wat2wasm('(module (import "gojs" "runtime.wasmExit" (func)))')
        with pytest.raises(ConnectionError, match="not a wasip1 build"):
            connect_wasm(js_build)

    @pytest.mark.parametrize("wat", [
        '(module (import "wasi_snapshot_preview1" "proc_exit" (func (param i32))))',
        '(module (memory (export "_start") 1))',
    ])
    def test_a_module_without_a_wasi_start_function_is_refused(self, wat):
        wasmtime = require_wasmtime()
        without_start = wasmtime.wat2wasm(wat)
        with pytest.raises(ConnectionError, match="_start"):
            connect_wasm(without_start)

    def test_a_module_that_cannot_be_kept_compiled_still_runs(self, monkeypatch):
        def unwritable(**_kwargs):
            raise PermissionError("no temporary directory")

        source = wasm_module()
        with opensysml.wasm._compile_lock:
            opensysml.wasm._forget_kept()
        monkeypatch.setattr(opensysml.wasm.tempfile, "TemporaryFile", unwritable)
        with connect_wasm(source) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        assert opensysml.wasm._kept == {}

    def test_a_module_that_fills_the_disk_as_it_is_kept_still_runs(self, monkeypatch):
        class Full(io.RawIOBase):
            def writable(self):
                return True

            def write(self, _data):
                raise OSError(errno.ENOSPC, "No space left on device")

        def full(*_args, buffering=-1, **_kwargs):
            # The whole module fits the buffer, so the disk fills only as it is flushed.
            return Full() if buffering == 0 else io.BufferedWriter(Full(), 256 << 20)

        source = wasm_module()
        with opensysml.wasm._compile_lock:
            opensysml.wasm._forget_kept()
        monkeypatch.setattr(opensysml.wasm.tempfile, "TemporaryFile", full)
        with connect_wasm(source) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        assert opensysml.wasm._kept == {}

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_a_child_forked_while_the_kept_module_is_replaced_compiles_its_own(self):
        require_wasmtime()
        script = """
import os, sys, wasmtime, opensysml.wasm as wasm
start = wasmtime.wat2wasm('(module (func (export "_start")))')
wasm._compile(wasmtime, start)
wasm._kept.pop("file").close()  # where _forget_kept is when the fork lands
child = os.fork()
if child == 0:
    wasm._compile(wasmtime, start)
    os._exit(0)
sys.exit(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]))
"""
        finished = subprocess.run(
            [sys.executable, "-c", script], capture_output=True, timeout=60)
        assert finished.returncode == 0, finished.stderr.decode()

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_a_fork_on_the_compiling_thread_while_the_module_is_kept_does_not_hang(self):
        require_wasmtime()
        script = """
import os, signal, sys, tempfile, time, wasmtime, opensysml.wasm as wasm
temporary, forked = tempfile.TemporaryFile, []
class Slow:
    def __init__(self, file):
        self.file = file
    def write(self, data):
        signal.setitimer(signal.ITIMER_REAL, 0.1)
        time.sleep(0.5)
        return self.file.write(data)
    def __getattr__(self, name):
        return getattr(self.file, name)
def fork_now(*_args):
    child = os.fork()
    if child == 0:
        os._exit(0)
    forked.append(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]))
signal.signal(signal.SIGALRM, fork_now)
tempfile.TemporaryFile = lambda *args, **kwargs: Slow(temporary(*args, **kwargs))
wasm._compile(wasmtime, wasmtime.wat2wasm('(module (func (export "_start")))'))
time.sleep(0.2)
sys.exit(0 if forked == [0] and "file" in wasm._kept else 1)
"""
        finished = subprocess.run([sys.executable, "-c", script], capture_output=True, timeout=60)
        assert finished.returncode == 0, finished.stderr.decode()

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fdinfo"), reason="/proc/<pid>/fdinfo")
    def test_a_fork_while_the_module_is_kept_inherits_no_writable_descriptor(self):
        require_wasmtime()
        script = """
import os, sys, tempfile, threading, time, wasmtime, opensysml.wasm as wasm
writing, made = threading.Event(), {}
temporary = tempfile.TemporaryFile
class Slow:
    def __init__(self, file):
        self.file = file
    def write(self, data):
        writing.set()
        time.sleep(0.5)
        return self.file.write(data)
    def __getattr__(self, name):
        return getattr(self.file, name)
def slow_temporary(*args, **kwargs):
    file = temporary(*args, **kwargs)
    stat = os.fstat(file.fileno())
    made["inode"] = (stat.st_dev, stat.st_ino)
    return Slow(file)
tempfile.TemporaryFile = slow_temporary
module = wasmtime.wat2wasm('(module (func (export "_start")))')
compiling = threading.Thread(target=wasm._compile, args=(wasmtime, module))
compiling.start()
assert writing.wait(60)
child = os.fork()
if child == 0:
    for name in os.listdir("/proc/self/fd"):
        try:
            stat = os.fstat(int(name))
        except OSError:
            continue
        if (stat.st_dev, stat.st_ino) == made["inode"]:
            with open(f"/proc/self/fdinfo/{name}") as info:
                flags = int(next(l for l in info if l.startswith("flags:")).split()[1], 8)
            if flags & os.O_ACCMODE != os.O_RDONLY:
                os._exit(1)
    os._exit(0)
compiling.join(60)
sys.exit(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]))
"""
        finished = subprocess.run([sys.executable, "-c", script], capture_output=True, timeout=120)
        assert finished.returncode == 0, finished.stderr.decode()

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd") or os.geteuid() == 0,
                        reason="/proc/<pid>/fd, and permissions root does not bypass")
    def test_the_compiled_module_is_kept_where_nothing_can_write_it(self):
        script = """
import errno, os, subprocess, sys, opensysml, opensysml.wasm as wasm
def writable(kept):
    inode = (os.fstat(kept).st_dev, os.fstat(kept).st_ino)
    found = []
    for fd in map(int, os.listdir("/proc/self/fd")):
        try:
            same = (os.fstat(fd).st_dev, os.fstat(fd).st_ino) == inode
        except OSError:
            continue
        with open(f"/proc/self/fdinfo/{fd}") as info:
            flags = int(next(l for l in info if l.startswith("flags:")).split()[1], 8)
        if same and flags & os.O_ACCMODE != os.O_RDONLY:
            found.append(fd)
    return found
def refused(path):
    try:
        open(path, "r+b").close()
    except PermissionError as exc:
        return exc.errno == errno.EACCES
    return False
with opensysml.connect_wasm(sys.argv[1]) as conn:
    conn.load_from_content("part def A;")
kept = wasm._kept["file"].fileno()
path = f"/proc/{os.getpid()}/fd/{kept}"
assert os.fstat(kept).st_mode & 0o777 == 0o400
assert writable(kept) == [], "a writable descriptor in the process"
child = os.fork()
if child == 0:
    os._exit(0 if writable(kept) == [] and refused(path) else 1)
assert os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]) == 0, "a fork could write it"
other = subprocess.run([sys.executable, "-c",
    "import errno, sys\\n"
    "try: open(sys.argv[1], 'r+b')\\n"
    "except PermissionError as exc: sys.exit(0 if exc.errno == errno.EACCES else 2)\\n"
    "sys.exit(1)", path])
assert other.returncode == 0, "another process could write it"
"""
        finished = subprocess.run(
            [sys.executable, "-c", script, wasm_module()], capture_output=True, timeout=120)
        assert finished.returncode == 0, finished.stderr.decode()

    def test_rapid_same_size_replacements_of_a_module_are_never_stale(self, tmp_path):
        wasmtime = require_wasmtime()
        module = tmp_path / "sysml-wasm.wasm"
        module.write_bytes(wasmtime.wat2wasm('(module (func (export "_start")))'))
        mtime = os.stat(module).st_mtime_ns
        stale = []
        try:
            for i in range(50):
                name = f"v{i:02d}"
                module.write_bytes(wasmtime.wat2wasm(
                    f'(module (func (export "_start")) (func (export "{name}")))'))
                os.utime(module, ns=(mtime, mtime))
                _, compiled = opensysml.wasm._compile(wasmtime, module)
                if name not in {item.name for item in compiled.exports}:
                    stale.append(name)
        finally:
            with opensysml.wasm._compile_lock:
                opensysml.wasm._forget_kept()
        assert stale == []

    def test_a_module_rewritten_in_the_same_ctime_tick_is_read_again(
            self, tmp_path, monkeypatch):
        copy = tmp_path / "sysml-wasm.wasm"
        shutil.copyfile(wasm_module(), copy)
        first = os.stat(copy)
        stat = os.stat

        def same_tick(path, *args, **kwargs):
            now = stat(path, *args, **kwargs)
            if os.fspath(path) != os.fspath(copy):
                return now
            return types.SimpleNamespace(
                st_dev=now.st_dev, st_ino=now.st_ino, st_size=now.st_size,
                st_mtime_ns=first.st_mtime_ns, st_ctime_ns=first.st_ctime_ns)

        monkeypatch.setattr(os, "stat", same_tick)
        with connect_wasm(copy) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        copy.write_bytes(bytes(first.st_size))
        with pytest.raises(ConnectionError, match="not a WebAssembly module"):
            connect_wasm(copy)

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() and SIGKILL are POSIX")
    @pytest.mark.parametrize("exit", ["fork worker", "SIGKILL"])
    def test_a_process_that_compiles_and_exits_abruptly_leaves_no_file(self, exit, tmp_path):
        script = """
import os, signal, sys, opensysml
def work():
    opensysml.connect_wasm(sys.argv[1]).load_from_content("part def A;")
if sys.argv[2] == "fork worker":
    child = os.fork()
    if child == 0:
        work()
        os._exit(0)
    sys.exit(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]))
work()
os.kill(os.getpid(), signal.SIGKILL)
"""
        finished = subprocess.run(
            [sys.executable, "-c", script, wasm_module(), exit],
            env=dict(os.environ, TMPDIR=os.fspath(tmp_path)), timeout=120)
        assert finished.returncode == (0 if exit == "fork worker" else -9)
        assert os.listdir(tmp_path) == []

    def test_the_compiled_module_is_kept_where_no_other_process_can_name_it(
            self, tmp_path, monkeypatch):
        source = wasm_module()
        with opensysml.wasm._compile_lock:
            opensysml.wasm._forget_kept()
        monkeypatch.setattr(tempfile, "tempdir", os.fspath(tmp_path))
        with connect_wasm(source) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        assert os.listdir(tmp_path) == []
        assert os.fstat(opensysml.wasm._kept["file"].fileno()).st_nlink == 0

    def test_a_module_rewritten_with_the_same_size_and_mtime_is_read_again(self, tmp_path):
        copy = tmp_path / "sysml-wasm.wasm"
        shutil.copyfile(wasm_module(), copy)
        with connect_wasm(copy) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        before = os.stat(copy)
        copy.write_bytes(bytes(before.st_size))
        os.utime(copy, ns=(before.st_atime_ns, before.st_mtime_ns))
        with pytest.raises(ConnectionError, match="not a WebAssembly module"):
            connect_wasm(copy)

    def test_a_compiled_module_that_cannot_be_read_back_is_compiled_again(self, monkeypatch):
        def unreadable(_engine, _path):
            raise OSError("unreadable")

        source = wasm_module()
        with connect_wasm(source) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        kept = opensysml.wasm._kept["file"]
        monkeypatch.setattr(require_wasmtime().Module, "deserialize_file", unreadable)
        with connect_wasm(source) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        assert kept.closed
        assert opensysml.wasm._kept["file"] is not kept


    def test_a_compile_interrupted_while_its_module_is_kept_leaves_what_is_kept_whole(
            self, monkeypatch):
        wasmtime = require_wasmtime()
        first = wasmtime.wat2wasm('(module (func (export "_start")))')
        second = wasmtime.wat2wasm('(module (func (export "_start") nop))')
        with opensysml.wasm._compile_lock:
            opensysml.wasm._forget_kept()
        opensysml.wasm._compile(wasmtime, first)

        class SlowToClose:
            def __init__(self, file):
                self.file = file

            def fileno(self):
                return self.file.fileno()

            def seek(self, offset):
                return self.file.seek(offset)

            def close(self):
                time.sleep(0.5)
                self.file.close()

        opensysml.wasm._kept["file"] = SlowToClose(opensysml.wasm._kept["file"])
        join = threading.Thread.join

        def interrupted(thread, timeout=None):
            if thread.name == "opensysml-wasm-keep":
                raise KeyboardInterrupt
            return join(thread, timeout)

        monkeypatch.setattr(threading.Thread, "join", interrupted)
        with pytest.raises(KeyboardInterrupt):
            opensysml.wasm._compile(wasmtime, second)
        monkeypatch.undo()
        time.sleep(0.1)  # the writer is dropping the module kept before
        opensysml.wasm._compile(wasmtime, first)
        for thread in threading.enumerate():
            if thread.name == "opensysml-wasm-keep":
                thread.join(30)
        kept = opensysml.wasm._kept
        assert kept["digest"] in (hashlib.sha256(first).digest(), hashlib.sha256(second).digest())
        assert not kept["file"].closed
        opensysml.wasm._compile(wasmtime, first)
        opensysml.wasm._compile(wasmtime, second)

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="reads /proc/self/fd")
    def test_a_kept_module_dropped_while_it_is_read_back_is_not_mistaken_for_the_next(
            self, monkeypatch):
        wasmtime = require_wasmtime()
        first = wasmtime.wat2wasm('(module (func (export "_start")))')
        second = wasmtime.wat2wasm('(module (func (export "_start")) (func (export "mod_b")))')
        with opensysml.wasm._compile_lock:
            opensysml.wasm._forget_kept()
        opensysml.wasm._compile(wasmtime, first)
        next_module = wasmtime.Module(opensysml.wasm._engine(wasmtime), second).serialize()
        read_back = wasmtime.Module.deserialize_file
        fillers = []

        def while_a_writer_keeps_the_next(engine, path):
            # A writer left running drops the kept module and makes the next one's file,
            # which takes the lowest free number: the one just closed, once lower ones are full.
            number = opensysml.wasm._kept["file"].fileno()
            while True:
                filler = os.open(os.devnull, os.O_RDONLY)
                if filler > number:
                    os.close(filler)
                    break
                fillers.append(filler)
            opensysml.wasm._forget_kept()
            with tempfile.TemporaryFile(buffering=0) as written:
                written.write(next_module)
                return read_back(engine, path)

        monkeypatch.setattr(wasmtime.Module, "deserialize_file", while_a_writer_keeps_the_next)
        try:
            _, module = opensysml.wasm._compile(wasmtime, first)
        finally:
            for filler in fillers:
                os.close(filler)
            monkeypatch.undo()
        assert [item.name for item in module.exports] == ["_start"]

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="reads /proc/self/fd")
    def test_a_kept_module_read_back_interrupted_at_any_step_leaves_no_descriptor(self):
        wasmtime = require_wasmtime()
        source = wasmtime.wat2wasm('(module (func (export "_start")))')
        code = opensysml.wasm._compile.__code__
        lines, start = inspect.getsourcelines(opensysml.wasm._compile)
        reused = start + next(i for i, line in enumerate(lines)
                              if 'kept.get("digest") == digest' in line)
        first = min(offset for offset, line in dis.findlinestarts(code)
                    if line is not None and line >= reused)
        # Up to the read itself: past it, the return leaves the lock's with by an exit
        # the interpreter does not protect from an interrupt.
        instructions = list(dis.get_instructions(code))
        read = next(i for i, ins in enumerate(instructions) if ins.argval == "deserialize_file")
        last = next(ins.offset for ins in instructions[read:] if ins.opname.startswith("CALL"))
        with opensysml.wasm._compile_lock:
            opensysml.wasm._forget_kept()
        kept = set()

        def leaked():
            ours = opensysml.wasm._kept.get("file")
            found = []
            for name in os.listdir("/proc/self/fd"):
                fd = int(name)
                if ours is not None and fd == ours.fileno():
                    continue
                try:
                    stat = os.fstat(fd)
                except OSError:
                    continue
                if (stat.st_dev, stat.st_ino) in kept:
                    found.append(fd)
            return found

        at = 0
        while True:
            at += 1
            if not opensysml.wasm._kept:
                opensysml.wasm._compile(wasmtime, source)
            stat = os.fstat(opensysml.wasm._kept["file"].fileno())
            kept.add((stat.st_dev, stat.st_ino))
            trace, steps = _interrupting_calls(code, at, first, last)
            sys.settrace(trace)
            try:
                opensysml.wasm._compile(wasmtime, source)
            except KeyboardInterrupt:
                pass
            else:
                break
            finally:
                sys.settrace(None)
            assert leaked() == [], f"interrupted at line {steps[-1]}"
        assert at > 4
        assert opensysml.wasm._compile_lock.acquire(blocking=False)
        opensysml.wasm._compile_lock.release()

    def test_a_module_whose_keeping_thread_cannot_start_still_compiles(self, monkeypatch):
        wasmtime = require_wasmtime()
        with opensysml.wasm._compile_lock:
            opensysml.wasm._forget_kept()
        start = threading.Thread.start

        def unstartable(thread):
            if thread.name == "opensysml-wasm-keep":
                raise RuntimeError("can't start new thread")
            start(thread)

        monkeypatch.setattr(threading.Thread, "start", unstartable)
        _engine, module = opensysml.wasm._compile(
            wasmtime, wasmtime.wat2wasm('(module (func (export "_start")))'))
        assert any(item.name == "_start" for item in module.exports)
        assert opensysml.wasm._kept == {}


@pytest.fixture(scope="module")
def engine():
    require_wasmtime()
    with connect_wasm(wasm_module()) as conn:
        yield conn


VEHICLE = """
package P {
    part def Vehicle { attribute mass = 3 * 4; }
    part car : Vehicle;
}
"""


class TestTheRealModule:
    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="lists /proc/self/fd")
    def test_a_connect_whose_module_thread_cannot_start_stops_it_and_keeps_nothing(
            self, monkeypatch):
        require_wasmtime()
        module = wasm_module()
        # Wasmtime keeps descriptors of its own once a module first runs.
        connect_wasm(module).close()
        before = _descriptors()
        _fail_thread_start(monkeypatch, 0)
        with pytest.raises(RuntimeError, match="can't start new thread"):
            WasmChannel(module)
        monkeypatch.undo()
        assert _descriptors() == before

    @pytest.mark.skipif(not os.path.isdir("/proc/self/fd"), reason="lists /proc/self/fd")
    def test_a_module_thread_that_fails_before_running_it_frees_it_and_fails_the_calls(self):
        require_wasmtime()
        module = wasm_module()
        connect_wasm(module).close()
        before = _descriptors()
        trace, lines = _interrupting(WasmChannel._run.__code__, 1, error=MemoryError)
        threading.settrace(trace)
        try:
            channel = WasmChannel(module)
            try:
                stub, sent = _stub(channel), sysml_pb2.ServerInfoRequest()
                with pytest.raises(WasmCallError) as caught:
                    stub.GetServerInfo(sent, timeout=60)
                assert caught.value.code() == grpc.StatusCode.UNAVAILABLE
                assert "MemoryError" in caught.value.details()
            finally:
                channel.close()
            for thread in threading.enumerate():
                if thread.name.startswith("sysml-wasm"):
                    thread.join(10)
                    assert not thread.is_alive(), thread.name
        finally:
            threading.settrace(None)
        assert lines
        assert _descriptors() == before

    @pytest.mark.parametrize("where", [("Linker", "instantiate"), ("Store", "set_wasi"),
                                       ("Store", "__init__")])
    def test_a_connect_interrupted_while_starting_its_module_keeps_nothing(
            self, monkeypatch, where):
        require_wasmtime()
        import wasmtime
        module = wasm_module()
        connect_wasm(module).close()
        before = _descriptors()

        def interrupted(*_args):
            raise KeyboardInterrupt

        monkeypatch.setattr(getattr(wasmtime, where[0]), where[1], interrupted)
        with pytest.raises(KeyboardInterrupt) as raised:
            WasmChannel(module)
        monkeypatch.undo()
        # Its traceback, still held, holds every frame of the connect.
        assert raised.value is not None
        assert _descriptors() == before

    def test_it_reports_its_release_and_the_capabilities_it_serves(self, engine):
        info = engine.server_info()
        assert info.version
        assert {"parse_sources", "render_view", "state_trace"} <= info.capabilities

    def test_a_model_loads_and_evaluates(self, engine):
        model = engine.load_from_content(VEHICLE)
        assert model.diagnostics == []
        assert model.eval("P::car.mass") == 12
        assert model.get("P::Vehicle").name == "Vehicle"

    def test_symbols_are_looked_up(self, engine):
        model = engine.load_from_content(VEHICLE)
        vehicle = model["P::Vehicle"]
        assert vehicle.name == "Vehicle"
        assert model["P::car"].name == "car"

    def test_diagnostics_are_typed(self, engine):
        model = engine.load_from_content("package P { part def A { }")
        assert model.diagnostics
        assert all(d.severity for d in model.diagnostics)

    def test_a_file_loads_by_absolute_and_relative_path(self, engine, tmp_path):
        source = tmp_path / "vehicle.sysml"
        source.write_text(VEHICLE)
        by_absolute = engine.load(str(source))
        by_relative = engine.load(os.path.relpath(source))
        assert by_absolute.eval("P::car.mass") == by_relative.eval("P::car.mass") == 12

    def test_a_missing_file_raises_model_file_not_found(self, engine, tmp_path):
        with pytest.raises(ModelFileNotFoundError):
            engine.load(str(tmp_path / "absent.sysml"))

    def test_a_failed_evaluation_raises_and_the_module_serves_on(self, engine):
        model = engine.load_from_content(VEHICLE)
        with pytest.raises(OpenSysMLError):
            model.eval("P::nothing")
        assert model.eval("P::car.mass") == 12

    def test_a_method_only_the_service_serves_is_refused_naming_it(self, engine):
        with pytest.raises(MissingCapabilityError):
            engine.convert("ttl", content="part def A;", from_format="sysml")
        with pytest.raises(WasmCallError) as caught:
            engine._stub.ListEngines(sysml_pb2.ListEnginesRequest())
        assert caught.value.code() == grpc.StatusCode.UNIMPLEMENTED
        assert "served by sysml-grpc" in caught.value.details()

    def test_it_parses_as_the_native_service_does(self, engine):
        if service_binary() is None:
            pytest.skip("no sysml-grpc to compare against")
        with opensysml.connect() as native:
            expected = native.load_from_content(VEHICLE)
            assert engine.load_from_content(VEHICLE).hash == expected.hash

    def test_a_call_past_its_deadline_stops_the_module_and_the_next_answers_at_once(self):
        big = "package Big {\n" + "".join(
            f"    part def D{i} {{ attribute a{i} = {i} * 2; }}\n" for i in range(4000)) + "}\n"
        conn = connect_wasm(wasm_module())
        channel = conn._channel
        try:
            with pytest.raises(WasmCallError) as caught:
                conn._stub.ParseFile(sysml_pb2.ParseFileRequest(content=big), timeout=0.005)
            assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "it was stopped" in caught.value.details()
            started = time.monotonic()
            with pytest.raises(WasmCallError) as later:
                conn._stub.GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.005)
            assert time.monotonic() - started < 0.5
            assert later.value.code() == grpc.StatusCode.UNAVAILABLE
            channel._runner.join(5)
            assert not channel._runner.is_alive()
        finally:
            conn.close()

    def test_closing_stops_the_module_in_the_middle_of_a_call(self):
        big = "package Big {\n" + "".join(
            f"    part def D{i} {{ attribute a{i} = {i} * 2; }}\n" for i in range(20000)) + "}\n"
        conn = connect_wasm(wasm_module())
        channel = conn._channel
        parsing, outcome = _in_thread(lambda: conn._stub.ParseFile(
            sysml_pb2.ParseFileRequest(content=big), timeout=120))
        while channel._running is None:
            time.sleep(0.001)
        time.sleep(0.05)
        started = time.monotonic()
        conn.close()
        assert time.monotonic() - started < 2
        assert not channel._runner.is_alive()
        parsing.join(30)
        _assert_closed(outcome)

    def test_closing_stops_the_module(self):
        conn = connect_wasm(wasm_module())
        channel = conn._channel
        assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        conn.close()
        assert not channel._runner.is_alive()
        with pytest.raises(ConnectionError, match="is closed"):
            conn.load_from_content(VEHICLE)
