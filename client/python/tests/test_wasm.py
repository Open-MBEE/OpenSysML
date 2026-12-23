"""The in-process sysml-wasm engine: its host, and connections to the real module."""

import errno
import io
import json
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


def _assert_closed(outcome):
    error = outcome.get("error")
    assert isinstance(error, WasmCallError), outcome
    assert error.code() == grpc.StatusCode.UNAVAILABLE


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
        assert request["jsonrpc"] == "2.0" and request["method"] == "ParseFile"
        assert request["params"] == {"filePath": "a.sysml", "strictConformance": True}

    def test_an_error_carries_the_module_s_code_and_message(self, fake):
        fake.answer = lambda r: {"jsonrpc": "2.0", "id": r["id"],
                                 "error": {"code": 5, "message": "no such model"}}
        channel = WasmChannel(b"module")
        try:
            with pytest.raises(WasmCallError) as caught:
                _stub(channel).GetSymbol(sysml_pb2.GetSymbolRequest())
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
            with pytest.raises(WasmCallError) as caught:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.1)
            assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "it was stopped" in caught.value.details()
            assert fake.stopped.is_set()
            started = time.monotonic()
            with pytest.raises(WasmCallError) as later:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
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
            with pytest.raises(WasmCallError) as caught:
                _stub(channel).ParseFile(
                    sysml_pb2.ParseFileRequest(content="x" * (1 << 20)), timeout=0.1)
            assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "never reached it" in caught.value.details()
            assert (len(channel._waiting), channel._waiting_bytes) == (0, 0)
            release.set()
            running.join(30)
            later = _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
        finally:
            release.set()
            channel.close()
        assert first[0].version == "call 1" and later.version == "call 3"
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
            with pytest.raises(WasmCallError) as caught:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.05)
            assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
            assert "it was stopped" in caught.value.details()
            channel._runner.join(5)
            assert not channel._runner.is_alive()
            assert fake.requests == []
        finally:
            channel.close()

    def test_a_call_stopped_while_it_is_being_written_never_reaches_the_module(
            self, fake, monkeypatch):
        write = os.write
        opened = {}

        def write_once_stopped(fd, data):
            channel = opened.get("channel")
            if channel is not None and fd == channel._to_module and not fake.requests:
                deadline = time.monotonic() + 5
                while channel._ended is None and time.monotonic() < deadline:
                    time.sleep(0.01)
            return write(fd, data)

        monkeypatch.setattr(os, "write", write_once_stopped)
        channel = opened["channel"] = WasmChannel(b"module")
        try:
            with pytest.raises(WasmCallError) as caught:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.05)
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
            with pytest.raises(KeyboardInterrupt):
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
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
            with pytest.raises(KeyboardInterrupt):
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
            monkeypatch.undo()
            assert fake.stopped.is_set()
            with pytest.raises(WasmCallError) as later:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
            assert later.value.code() == grpc.StatusCode.UNAVAILABLE
            assert "was interrupted" in later.value.details()
        finally:
            channel.close()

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
            with pytest.raises(WasmCallError) as caught:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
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
                with pytest.raises(WasmCallError) as caught:
                    _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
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
            with pytest.raises(WasmCallError) as caught:
                _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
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
        with pytest.raises(WasmCallError) as caught:
            _stub(channel).GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == grpc.StatusCode.UNAVAILABLE
        assert "is closed" in caught.value.details()
        channel.close()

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
        assert fake.stopped.is_set() and not channel._runner.is_alive()
        waiting.join(30)
        _assert_closed(outcome)

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_a_child_forked_while_a_module_compiles_can_compile_one(self):
        with opensysml.wasm._compile_lock:
            child = os.fork()
            if child == 0:
                os._exit(0 if opensysml.wasm._compile_lock.acquire(timeout=5) else 1)
        _, status = os.waitpid(child, 0)
        assert os.waitstatus_to_exitcode(status) == 0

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
            assert fake.ended_input.is_set() and time.monotonic() - started < 2, (
                "the child's copy of the module's input kept it open")
        finally:
            _, status = os.waitpid(child, 0)
        assert os.waitstatus_to_exitcode(status) == 0

    def test_a_launch_that_fails_closes_only_the_descriptors_it_was_not_handed(self):
        reused = []

        def launch(source, stdin_fd, stdout_fd):
            os.close(stdin_fd)
            os.close(stdout_fd)
            reused.extend(os.open(os.devnull, os.O_RDONLY) for _ in range(2))
            raise ConnectionError("cannot start")

        try:
            with pytest.raises(ConnectionError, match="cannot start"):
                WasmChannel(b"module", launch=launch)
            for fd in reused:
                os.fstat(fd)
        finally:
            for fd in reused:
                os.close(fd)

    def test_a_call_larger_than_the_module_reads_is_refused_before_it_is_sent(self, fake):
        channel = WasmChannel(b"module")
        try:
            with pytest.raises(WasmCallError) as caught:
                _stub(channel).ParseFile(
                    sysml_pb2.ParseFileRequest(content="x" * MAX_FRAME_BYTES))
        finally:
            channel.close()
        assert caught.value.code() == grpc.StatusCode.RESOURCE_EXHAUSTED
        assert fake.requests == []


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

    def test_without_wasmtime_the_error_names_the_extra(self, monkeypatch):
        monkeypatch.setitem(sys.modules, "wasmtime", None)
        with pytest.raises(ConnectionError, match=r"opensysml\[wasm\]"):
            connect_wasm(b"module")


class TestLoadingAModule:
    def test_a_module_that_cannot_be_kept_compiled_still_runs(self, monkeypatch):
        def unwritable(**_kwargs):
            raise PermissionError("no temporary directory")

        source = wasm_module()
        with opensysml.wasm._compile_lock:
            opensysml.wasm._forget_compiled()
        monkeypatch.setattr(opensysml.wasm.tempfile, "TemporaryFile", unwritable)
        with connect_wasm(source) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        assert opensysml.wasm._compiled == {}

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
            opensysml.wasm._forget_compiled()
        monkeypatch.setattr(opensysml.wasm.tempfile, "TemporaryFile", full)
        with connect_wasm(source) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        assert opensysml.wasm._compiled == {}

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="fork() is POSIX")
    def test_a_child_forked_while_the_kept_module_is_replaced_compiles_its_own(self):
        require_wasmtime()
        script = """
import os, sys, wasmtime, opensysml.wasm as wasm
start = wasmtime.wat2wasm('(module (func (export "_start")))')
wasm._compile(wasmtime, start)
wasm._compiled.pop("file").close()  # where _forget_compiled is when the fork lands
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
    def test_a_child_forked_after_a_module_was_only_compiled_runs_it(self):
        require_wasmtime()
        script = """
import os, signal, sys, wasmtime, opensysml, opensysml.wasm as wasm
wasm._compile(wasmtime, sys.argv[1])
child = os.fork()
if child == 0:
    signal.alarm(60)
    with opensysml.connect_wasm(sys.argv[1]) as connection:
        connection.load_from_content("part def A;")
    os._exit(0)
sys.exit(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]))
"""
        finished = subprocess.run(
            [sys.executable, "-c", script, wasm_module()], capture_output=True, timeout=120)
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
kept = wasm._compiled["file"].fileno()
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
                opensysml.wasm._forget_compiled()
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
            opensysml.wasm._forget_compiled()
        monkeypatch.setattr(tempfile, "tempdir", os.fspath(tmp_path))
        with connect_wasm(source) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        assert os.listdir(tmp_path) == []
        assert os.fstat(opensysml.wasm._compiled["file"].fileno()).st_nlink == 0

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
        kept = opensysml.wasm._compiled["file"]
        monkeypatch.setattr(require_wasmtime().Module, "deserialize_file", unreadable)
        with connect_wasm(source) as conn:
            assert conn.load_from_content(VEHICLE).eval("P::car.mass") == 12
        assert kept.closed and opensysml.wasm._compiled["file"] is not kept

    def test_a_missing_module_is_named(self, tmp_path):
        require_wasmtime()
        missing = tmp_path / "sysml-wasm.wasm"
        with pytest.raises(ConnectionError, match="no sysml-wasm module can be read"):
            connect_wasm(missing)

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
