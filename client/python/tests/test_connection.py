"""Tests for Connection class."""

import grpc
import io
import os
import pytest
import subprocess
import threading
import time
from unittest.mock import Mock, patch
from opensysml.connection import (
    CHANNEL_OPTIONS,
    STOP_TIMEOUT,
    Connection,
    _private_services,
)
from opensysml.errors import (
    ConnectionError,
    ModelNotFoundError,
    OpenSysMLError,
    ServiceError,
    SymbolNotFoundError,
)
from opensysml.capabilities import MissingCapabilityError
from opensysml.proto import sysml_pb2


def test_connection_init():
    with patch('grpc.insecure_channel') as mock_channel:
        mock_stub = Mock()
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(port=50051, auto_start=False)
            
            assert conn.port == 50051
            mock_channel.assert_called_once_with(
                'localhost:50051', options=CHANNEL_OPTIONS
            )


def test_connection_custom_host():
    with patch('grpc.insecure_channel') as mock_channel:
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub'):
            conn = Connection(host='example.com', port=9000, auto_start=False)
            
            mock_channel.assert_called_once_with(
                'example.com:9000', options=CHANNEL_OPTIONS
            )


def test_connection_load():
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        
        # Mock ParseFile RPC response
        pb_root = sysml_pb2.SymbolInfo(
            id="TestModel",
            name="TestModel",
            kind="Package",
            metadata={},
            child_ids=[],
            attributes=[],
        )
        
        pb_response = sysml_pb2.ParseFileResponse(
            model_hash="abc123",
            root=pb_root,
            diagnostics=[],
        )
        
        mock_stub.ParseFile.return_value = pb_response
        
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(auto_start=False)
            model = conn.load("test.sysml")
            
            # Verify ParseFile was called with file path
            call_args = mock_stub.ParseFile.call_args
            request = call_args[0][0]
            assert request.file_path == "test.sysml"
            
            # Verify Model object returned
            assert model.hash == "abc123"
            assert model.root.name == "TestModel"


def test_connection_load_with_diagnostics():
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        
        pb_root = sysml_pb2.SymbolInfo(
            id="Model",
            name="Model",
            kind="Package",
            metadata={},
            child_ids=[],
            attributes=[],
        )
        
        pb_diag = sysml_pb2.Diagnostic(
            severity="error",
            message="Parse error",
            span=sysml_pb2.Span(file="bad.sysml", start_line=1, start_col=1, end_line=1, end_col=1),
        )
        
        pb_response = sysml_pb2.ParseFileResponse(
            model_hash="hash",
            root=pb_root,
            diagnostics=[pb_diag],
        )
        
        mock_stub.ParseFile.return_value = pb_response
        
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(auto_start=False)
            model = conn.load("bad.sysml")
            
            assert len(model.diagnostics) == 1
            assert model.diagnostics[0].message == "Parse error"


def test_connection_load_grpc_error():
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()

        # A gRPC failure carrying no status still arrives inside the hierarchy,
        # with the original reachable as __cause__.
        original = grpc.RpcError()
        mock_stub.ParseFile.side_effect = original

        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(auto_start=False)

            with pytest.raises(ServiceError) as excinfo:
                conn.load("missing.sysml")
            assert isinstance(excinfo.value, OpenSysMLError)
            assert excinfo.value.__cause__ is original


def test_connection_get_symbol():
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        
        pb_sym = sysml_pb2.SymbolInfo(
            id="Vehicle::Engine",
            name="Engine",
            kind="PartUsage",
            metadata={},
            child_ids=[],
            attributes=[],
        )
        
        pb_response = sysml_pb2.SymbolResponse(
            symbol=pb_sym,
            error="",
        )
        
        mock_stub.GetSymbol.return_value = pb_response
        
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(auto_start=False)
            pb_result = conn.get_symbol("model_hash", "Vehicle::Engine")
            
            # Verify GetSymbol was called correctly
            call_args = mock_stub.GetSymbol.call_args
            request = call_args[0][0]
            assert request.model_hash == "model_hash"
            assert request.symbol_id == "Vehicle::Engine"
            
            # Verify SymbolInfo returned
            assert pb_result.id == "Vehicle::Engine"
            assert pb_result.name == "Engine"


@pytest.mark.parametrize(
    "capabilities, sent",
    [(["symbol_name_resolution"], True), ([], False)],
)
def test_connection_get_symbol_resolves_a_name_only_where_advertised(capabilities, sent):
    """A service without symbol_name_resolution is asked by reported id, as it reads every id."""
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        mock_stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(
            version="test", capabilities=capabilities,
        )
        mock_stub.GetSymbol.return_value = sysml_pb2.SymbolResponse(
            symbol=sysml_pb2.SymbolInfo(id="Lib::Pump", name="Pump"), error="",
        )
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(auto_start=False)
            conn.get_symbol("hash", "Lib::PumpAlias", resolve_name=True)
            assert mock_stub.GetSymbol.call_args[0][0].resolve_name is sent
            conn.get_symbol("hash", "Lib::PumpAlias")
            assert mock_stub.GetSymbol.call_args[0][0].resolve_name is False


@pytest.mark.parametrize(
    "capabilities, by_name, by_id",
    [
        (
            ["symbol_lookup_kind", "symbol_name_resolution"],
            (sysml_pb2.LOOKUP_KIND_QUALIFIED_NAME, True), (sysml_pb2.LOOKUP_KIND_ELEMENT_ID, False),
        ),
        (
            ["symbol_name_resolution"],
            (sysml_pb2.LOOKUP_KIND_UNSPECIFIED, True), (sysml_pb2.LOOKUP_KIND_UNSPECIFIED, False),
        ),
        ([], (sysml_pb2.LOOKUP_KIND_UNSPECIFIED, False), (sysml_pb2.LOOKUP_KIND_UNSPECIFIED, False)),
    ],
)
def test_connection_get_symbol_states_its_lookup_kind_where_advertised(capabilities, by_name, by_id):
    """name= and id= go as the lookup; a service without symbol_lookup_kind is asked in the legacy form."""
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        mock_stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(
            version="test", capabilities=capabilities,
        )
        mock_stub.GetSymbol.return_value = sysml_pb2.SymbolResponse(
            symbol=sysml_pb2.SymbolInfo(id="Col__V__c_pend0"), error="",
        )
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(auto_start=False)
            for kwargs, (lookup, resolve_name) in (
                ({"name": "Col__V__c_pend0"}, by_name), ({"id": "Col__V__c_pend0"}, by_id),
            ):
                conn.get_symbol("hash", **kwargs)
                request = mock_stub.GetSymbol.call_args[0][0]
                assert (request.symbol_id, request.lookup, request.resolve_name) == (
                    "Col__V__c_pend0", lookup, resolve_name)
            conn.get_symbol("hash", "Col__V__c_pend0")
            legacy = mock_stub.GetSymbol.call_args[0][0]
            assert (legacy.symbol_id, legacy.lookup) == ("Col__V__c_pend0", sysml_pb2.LOOKUP_KIND_UNSPECIFIED)
            for wrong in ({}, {"name": "A", "id": "A"}, {"symbol_id": "A", "id": "A"}):
                with pytest.raises(ValueError, match="exactly one"):
                    conn.get_symbol("hash", **wrong)


def test_connection_get_symbol_names_the_type_the_symbol_is_a_member_of():
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        mock_stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(
            version="test", capabilities=["symbol_member_direction"],
        )
        mock_stub.GetSymbol.return_value = sysml_pb2.SymbolResponse(
            symbol=sysml_pb2.SymbolInfo(id="Demo::CmdPort::cmd", name="cmd", kind="attributeUsage"),
        )

        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(auto_start=False)
            conn.get_symbol("model_hash", "Demo::CmdPort::cmd", member_of="Demo::Device::pIn")
            assert mock_stub.GetSymbol.call_args[0][0].member_of == "Demo::Device::pIn"

            conn.get_symbol("model_hash", "Demo::CmdPort::cmd")
            assert mock_stub.GetSymbol.call_args[0][0].member_of == ""


def test_connection_get_symbol_refuses_a_member_direction_the_service_cannot_answer():
    """A service without symbol_member_direction would answer the declared direction unasked."""
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        mock_stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(version="test")
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(auto_start=False)
            with pytest.raises(MissingCapabilityError):
                conn.get_symbol("model_hash", "Demo::CmdPort::cmd", member_of="Demo::Device::pIn")
            mock_stub.GetSymbol.assert_not_called()


def test_connection_get_symbol_not_found():
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        
        pb_response = sysml_pb2.SymbolResponse(
            symbol=None,
            error="Symbol not found: NonExistent",
        )
        
        mock_stub.GetSymbol.return_value = pb_response
        
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(auto_start=False)
            pb_result = conn.get_symbol("hash", "NonExistent")
            
            # Should return None when error is set
            assert pb_result is None


def test_connection_context_manager():
    """Test that context manager returns self and calls close() on exit."""
    with patch('grpc.insecure_channel') as mock_channel:
        mock_chan_instance = Mock()
        mock_channel.return_value = mock_chan_instance
        
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub'):
            with Connection(auto_start=False) as conn:
                # __enter__ should return self
                assert conn is not None
                assert isinstance(conn, Connection)
            
            # __exit__ should have called close() which closes the channel
            mock_chan_instance.close.assert_called_once()

# --- Private service tests, against a child that is only mocked ---


class _OpenPipe:
    """The stdout of a child that wrote its lines and has not exited.

    A running child keeps its end open, so a read past what it wrote waits for
    its exit instead of finding the end of file that only an exit leaves.
    """

    def __init__(self, written):
        self._lines = io.BytesIO(written)
        self.closed = threading.Event()

    def readline(self):
        line = self._lines.readline()
        if not line:
            self.closed.wait()
        return line

    def __iter__(self):
        return iter(self.readline, b"")


class _FakeChild:
    """A Popen stand-in that has bound an address and is still running."""

    def __init__(self, stdout=b"", stderr=b"", code=None):
        self.pid = os.getpid()
        self.stdin = Mock()
        # One that reported an address is serving it, so its stdout stays open.
        self.stdout = _OpenPipe(stdout) if stdout else io.BytesIO(stdout)
        self.stderr = io.BytesIO(stderr)
        self.args = []
        self._code = code
        self.terminated = False
        self.killed = False

    def poll(self):
        return self._code

    def terminate(self):
        self.terminated = True
        self._code = -15
        self._close_stdout()

    def kill(self):
        self.killed = True
        self.terminated = True
        if self._code is None:
            self._code = -9
        self._close_stdout()

    def _close_stdout(self):
        if isinstance(self.stdout, _OpenPipe):
            self.stdout.closed.set()

    def wait(self, timeout=None):
        if self._code is None:
            raise subprocess.TimeoutExpired(self.args, timeout)
        return self._code


class _LateExitChild(_FakeChild):
    """A Popen stand-in whose exit becomes reapable only when waited for."""

    def __init__(self, code):
        super().__init__()
        self._eventual_code = code
        self.waited_with = None

    def wait(self, timeout=None):
        self.waited_with = timeout
        self._code = self._eventual_code
        return self._code


class _ExitsBeforeTheKillChild(_FakeChild):
    """A Popen stand-in that outlives its grace, then exits just before the kill."""

    def __init__(self, code):
        super().__init__()
        self._eventual_code = code

    def wait(self, timeout=None):
        if timeout is not None and self._code is None:
            self._code = self._eventual_code
            raise subprocess.TimeoutExpired(self.args, timeout)
        return self._code


@pytest.fixture
def private_child(monkeypatch):
    """Patch out the binary and the spawn; yields a factory of fake children."""
    monkeypatch.delenv("OPENSYSML_GRPC_VERSION", raising=False)
    monkeypatch.delenv("OPENSYSML_SERVICE", raising=False)
    monkeypatch.setattr(
        "opensysml.connection.ensure_binary", lambda version=None: "/bin/sysml-grpc"
    )
    monkeypatch.setattr(os.path, "exists", lambda path: True)
    stub = Mock()
    stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(
        version="v0.0.7", capabilities=[]
    )
    monkeypatch.setattr(
        "opensysml.proto.sysml_pb2_grpc.SysMLServiceStub", lambda channel: stub
    )
    monkeypatch.setattr(grpc, "insecure_channel", Mock())
    calls = []

    def start(children):
        child_queue = iter(children if isinstance(children, (list, tuple)) else [children])

        def popen(args, **kwargs):
            calls.append((args, kwargs))
            child = next(child_queue)
            child.args = args
            return child

        monkeypatch.setattr(subprocess, "Popen", popen)
        return calls

    yield start
    _private_services.clear()


def test_a_private_child_is_given_a_port_rather_than_sent_to_one(private_child):
    """The child binds :0 and reports it, so no free port is chosen and raced for."""
    calls = private_child(_FakeChild(stdout=b"127.0.0.1:34567\n"))

    with Connection() as conn:
        assert conn.host == "127.0.0.1"
        assert conn.port == 34567

    args, kwargs = calls[0]
    assert args == [
        "/bin/sysml-grpc", "-port", "0", "-health-port", "0",
        "-report-address", "-exit-with-parent",
    ]
    assert kwargs["stdin"] is subprocess.PIPE
    assert kwargs["start_new_session"] is True


def test_a_private_child_receives_the_user_library_path(private_child, tmp_path):
    calls = private_child(_FakeChild(stdout=b"127.0.0.1:34567\n"))
    library = tmp_path / "library"
    library.mkdir()

    with Connection(user_library_path=library):
        pass

    assert calls[0][0][-2:] == ["--user-library-path", os.fspath(library)]


def test_a_user_library_child_gets_a_private_token_shared_by_its_connections(
    private_child, tmp_path, monkeypatch,
):
    from opensysml.connection import TOKEN_ENV

    monkeypatch.setenv(TOKEN_ENV, "external-token")
    calls = private_child(_reporting_child())
    library = tmp_path / "library"
    library.mkdir()

    with Connection(user_library_path=library) as first, Connection(
        user_library_path=library
    ) as second:
        token = first._private.token
        assert token
        assert len(token) >= 32
        assert token != "external-token"
        assert first._private is second._private
        assert first._token == second._token == token

    args, kwargs = calls[0]
    assert kwargs["env"][TOKEN_ENV] == token
    assert "external-token" not in kwargs["env"].values()
    assert token not in args


def test_distinct_private_library_services_get_distinct_tokens(
    private_child, tmp_path,
):
    calls = private_child([_reporting_child(), _reporting_child()])
    first_library = tmp_path / "first"
    second_library = tmp_path / "second"
    first_library.mkdir()
    second_library.mkdir()

    with Connection(user_library_path=first_library) as first, Connection(
        user_library_path=second_library
    ) as second:
        assert first._private is not second._private
        assert first._private.token != second._private.token

    assert len(calls) == 2


def test_a_restarted_private_child_keeps_its_user_library(private_child, tmp_path):
    from opensysml.connection import TOKEN_ENV

    calls = private_child([_reporting_child(), _reporting_child(b"127.0.0.1:34568\n")])
    library = tmp_path / "library"
    library.mkdir()

    with patch("opensysml.connection.open_channel") as open_channel, Connection(
        user_library_path=library,
    ) as conn:
        old_token = conn._private.token
        conn.restart_service()

        args, kwargs = calls[1]
        assert args[-2:] == ["--user-library-path", os.fspath(library)]
        token = kwargs["env"][TOKEN_ENV]
        assert token != old_token
        open_channel.assert_called_with("127.0.0.1:34568", token)


def test_a_private_child_without_a_user_library_keeps_legacy_token_handling(
    private_child, monkeypatch,
):
    from opensysml.connection import TOKEN_ENV

    monkeypatch.setenv(TOKEN_ENV, "external-token")
    calls = private_child(_reporting_child())

    with Connection() as conn:
        assert conn._token == "external-token"

    args, kwargs = calls[0]
    assert TOKEN_ENV not in kwargs["env"]
    assert "external-token" not in args


def test_a_private_child_uses_the_user_library_environment(private_child, tmp_path, monkeypatch):
    library = tmp_path / "environment-library"
    library.mkdir()
    monkeypatch.setenv("OPENSYSML_USER_LIBRARY_PATH", os.fspath(library))
    calls = private_child(_FakeChild(stdout=b"127.0.0.1:34567\n"))

    with Connection():
        pass

    assert calls[0][0][-2:] == ["--user-library-path", os.fspath(library)]


def test_empty_path_does_not_inherit_a_library_without_auth(private_child, monkeypatch):
    monkeypatch.setenv("OPENSYSML_USER_LIBRARY_PATH", "environment-library")
    calls = private_child(_reporting_child())
    with Connection(user_library_path=""):
        pass
    args, kwargs = calls[0]
    assert "--user-library-path" not in args
    assert "OPENSYSML_USER_LIBRARY_PATH" not in kwargs["env"]


def test_a_user_library_path_is_rejected_for_an_external_service():
    with pytest.raises(ValueError, match="private service"):
        Connection("localhost:50123", auto_start=False, user_library_path="library")


def test_a_child_that_serves_nothing_is_reported_not_dialled(private_child):
    """A child that exits without an address is an error naming what it logged."""
    private_child(_FakeChild(stderr=b"bind: address already in use\n", code=1))

    with pytest.raises(ConnectionError) as excinfo:
        Connection()

    assert "exited with code 1 without serving an address" in str(excinfo.value)
    assert "address already in use" in str(excinfo.value)


def test_a_child_that_exits_after_closing_stdout_is_waited_for(private_child):
    """End of file arrives before the exit is reapable: the exit is waited for."""
    child = _LateExitChild(code=3)
    private_child(child)

    with pytest.raises(ConnectionError) as excinfo:
        Connection()

    assert "exited with code 3 without serving an address" in str(excinfo.value)
    assert child.waited_with == STOP_TIMEOUT
    assert not child.terminated


def test_a_child_ended_by_a_signal_is_reported_by_it(private_child):
    """A child a signal ended is reported by that signal, not as an exit."""
    private_child(_LateExitChild(code=-11))

    with pytest.raises(ConnectionError) as excinfo:
        Connection()

    assert "ended with signal 11 without serving an address" in str(excinfo.value)


def test_a_child_that_hangs_after_closing_stdout_is_killed(private_child):
    """One still running at the end of its grace is killed, and said to be."""
    child = _FakeChild()
    private_child(child)

    with pytest.raises(ConnectionError) as excinfo:
        Connection()

    message = str(excinfo.value)
    assert "was still running 5s later, so it was killed" in message
    assert "exited with code" not in message
    assert child.killed


def test_a_child_that_exits_as_its_grace_ends_keeps_its_exit(private_child):
    """An exit that lands between the wait and the kill is not called a kill."""
    child = _ExitsBeforeTheKillChild(code=3)
    private_child(child)

    with pytest.raises(ConnectionError) as excinfo:
        Connection()

    message = str(excinfo.value)
    assert "exited with code 3 without serving an address" in message
    assert "killed" not in message
    assert not child.killed


def test_a_windows_kill_is_told_apart_by_its_exit_code(private_child, monkeypatch):
    """Where the kill is a TerminateProcess, exit code 1 marks a kill, with a caveat."""
    monkeypatch.setattr("opensysml.connection._WINDOWS", True)
    monkeypatch.setattr("opensysml.connection._KILLED_CODE", 1)
    child = _FakeChild()
    child.kill = lambda: setattr(child, "_code", 1)
    private_child(child)

    with pytest.raises(ConnectionError) as excinfo:
        Connection()

    message = str(excinfo.value)
    assert "was still running 5s later, so it was killed" in message
    assert "exited with code 1 just then" in message


def test_a_windows_exit_of_one_before_the_kill_is_an_exit(private_child, monkeypatch):
    """An exit with the kill's own code that lands before the kill is still an exit."""
    monkeypatch.setattr("opensysml.connection._WINDOWS", True)
    monkeypatch.setattr("opensysml.connection._KILLED_CODE", 1)
    child = _ExitsBeforeTheKillChild(code=1)
    private_child(child)

    with pytest.raises(ConnectionError) as excinfo:
        Connection()

    message = str(excinfo.value)
    assert "exited with code 1 without serving an address" in message
    assert "killed" not in message
    assert not child.killed


def test_the_wait_for_an_address_is_the_module_constant(private_child, monkeypatch):
    """START_TIMEOUT is the seam: shortening it shortens the wait for an address."""
    read_fd, write_fd = os.pipe()
    silent = _FakeChild()
    silent.stdout = os.fdopen(read_fd, "rb")
    private_child(silent)
    monkeypatch.setattr("opensysml.connection.START_TIMEOUT", 0.2)

    started = time.monotonic()
    with pytest.raises(ConnectionError) as excinfo:
        Connection()
    elapsed = time.monotonic() - started
    os.close(write_fd)

    assert "did not report a listening address" in str(excinfo.value)
    assert 0.2 <= elapsed < 1.0


def test_a_child_that_could_not_start_leaves_no_service_held(private_child):
    """A connection that raised holds nothing, so the next one starts afresh."""
    private_child(_FakeChild(code=1))

    with pytest.raises(ConnectionError):
        Connection()

    assert not _private_services


def test_naming_an_address_starts_nothing(private_child):
    """Naming a service is the opt-in to one this client does not manage."""
    private_child(_FakeChild(stdout=b"127.0.0.1:34567\n"))

    with Connection(port=50099) as conn:
        assert conn._private is None
        assert conn.port == 50099

    assert not _private_services


def test_naming_a_service_in_the_environment_starts_nothing(
    private_child, monkeypatch
):
    """$OPENSYSML_SERVICE names one too, for a caller that passes no arguments."""
    private_child(_FakeChild(stdout=b"127.0.0.1:34567\n"))
    monkeypatch.setenv("OPENSYSML_SERVICE", "example.com:9111")

    with Connection() as conn:
        assert conn._private is None
        assert (conn.host, conn.port) == ("example.com", 9111)

    assert not _private_services


def _reporting_child(address=b"127.0.0.1:34567\n"):
    """A fake child whose stdout stays open after the address, as a pipe does."""
    read_fd, write_fd = os.pipe()
    os.write(write_fd, address)
    child = _FakeChild()
    child.stdout = os.fdopen(read_fd, "rb")
    child.stdin = os.fdopen(write_fd, "wb")
    return child


def test_the_connections_of_one_interpreter_share_one_child(private_child):
    """One child per interpreter, so several connections cost one spawn."""
    calls = private_child(_reporting_child())

    with Connection() as first, Connection() as second:
        assert first.port == second.port == 34567
        assert first._private is second._private
        assert first._private.refs == 2

    assert len(calls) == 1


def test_the_last_connection_released_stops_the_child(private_child):
    """The child is stopped when nothing in this process still holds it."""
    child = _reporting_child()
    private_child(child)

    first = Connection()
    second = Connection()
    first.close()
    assert not child.terminated

    second.close()
    assert child.terminated
    assert not _private_services


def test_auto_start_enabled(private_child):
    """A connection that names no address starts a private child."""
    private_child(_FakeChild(stdout=b"127.0.0.1:34567\n"))

    with Connection(auto_start=True) as conn:
        assert conn._private is not None


def test_auto_start_disabled(private_child):
    """auto_start=False starts nothing and dials the standard port."""
    private_child(_FakeChild(stdout=b"127.0.0.1:34567\n"))

    with Connection(auto_start=False) as conn:
        assert conn._private is None
        assert conn.port == 50051


def test_channel_options_bound_no_message_size():
    """A migrated project's answer runs to tens of megabytes; grpcio's default
    receive bound of four would refuse it."""
    options = dict(CHANNEL_OPTIONS)
    assert options['grpc.max_receive_message_length'] == -1
    assert options['grpc.max_send_message_length'] == -1


def test_get_instance_names_the_object_by_id_reference_or_path():
    from opensysml.values import InstanceRef

    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        leaf = sysml_pb2.Instance(id=7, type_symbol_id="Leaf")
        leaf.feature_values["core"].value.instance_id = 8
        mock_stub.GetInstance.return_value = sysml_pb2.GetInstanceResponse(
            instance=leaf, instances=[leaf, sysml_pb2.Instance(id=8, type_symbol_id="Core")],
        )
        mock_stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(version="0.14.0", capabilities=[])
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(port=50051, auto_start=False)
            with patch.object(conn, '_require_instance_fetch'), patch.object(conn, '_require_feature_values'):
                by_id = conn.get_instance(7, "abc")
                assert mock_stub.GetInstance.call_args[0][0].object.instance_id == 7
                conn.get_instance(InstanceRef(7), "abc")
                assert mock_stub.GetInstance.call_args[0][0].object.instance_id == 7
                conn.get_instance(by_id, "abc")
                assert mock_stub.GetInstance.call_args[0][0].object.instance_id == 7
                conn.get_instance("graphRoot.leaves[7]", "abc")
                request = mock_stub.GetInstance.call_args[0][0]
            assert request.model_hash == "abc"
            assert request.object.path == "graphRoot.leaves[7]"
            assert request.object.instance_id == 0
            assert by_id.id == 7
            assert by_id["core"].id == 8
            assert by_id["core"].type_symbol_id == "Core"
            with patch.object(conn, '_require_instance_fetch'), pytest.raises(TypeError):
                conn.get_instance(True, "abc")


def test_get_instance_refuses_an_instance_of_another_population():
    """A verification numbers its objects apart from the ones the model holds,
    so an Instance of one is not sent as the id of the other."""
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        held = sysml_pb2.Instance(id=7, type_symbol_id="Leaf")
        mock_stub.GetInstance.return_value = sysml_pb2.GetInstanceResponse(instance=held, instances=[held])
        mock_stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(capabilities=[])
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(port=50051, auto_start=False)
            other = Connection(port=50052, auto_start=False)
            with patch.object(conn, '_require_instance_fetch'), patch.object(conn, '_require_feature_values'), \
                    patch.object(conn, '_require_instance_paths'), \
                    patch.object(other, '_require_instance_fetch'), patch.object(other, '_require_feature_values'):
                instantiated = conn.get_instance(7, "abc")
                validated = conn._instances_of(sysml_pb2.ValidateInstanceResponse(
                    instances=[sysml_pb2.Instance(id=7, type_symbol_id="Probe")],
                ))[0]
                assert validated.id == instantiated.id
                sent = mock_stub.GetInstance.call_count
                for stray, hash_, via in (
                    (validated, "abc", conn),
                    (instantiated, "other-model", conn),
                    (instantiated, "abc", other),
                ):
                    with pytest.raises(ValueError, match="not an object"):
                        via.get_instance(stray, hash_)
                    with pytest.raises(ValueError, match="not an object"):
                        via.instance_paths(stray, hash_)
                assert mock_stub.GetInstance.call_count == sent
                assert not mock_stub.InstancePaths.called
                assert conn.get_instance(instantiated, "abc").id == 7


def test_an_unknown_object_is_the_same_error_fetched_or_listed():
    """GetInstance and InstancePaths refuse an id no object has alike, and the
    client raises the one typed error for both, in the service's own words."""
    import grpc

    class _NotFound(grpc.RpcError, grpc.Call):
        def code(self):
            return grpc.StatusCode.NOT_FOUND

        def details(self):
            return "binding object: no object #99 for this model: nothing materialized has that identity"

        def trailing_metadata(self):
            return ()

    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        mock_stub.GetInstance.side_effect = _NotFound()
        mock_stub.InstancePaths.side_effect = _NotFound()
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(port=50051, auto_start=False)
            with patch.object(conn, '_require_instance_fetch'), patch.object(conn, '_require_feature_values'), \
                    patch.object(conn, '_require_instance_paths'):
                with pytest.raises(SymbolNotFoundError) as fetched:
                    conn.get_instance(99, "abc")
                with pytest.raises(SymbolNotFoundError) as listed:
                    conn.instance_paths(99, "abc")
                with pytest.raises(SymbolNotFoundError) as by_path:
                    conn.get_instance("spare.hood", "abc")
    for raised in (fetched, listed):
        assert raised.value.name == "#99"
        assert str(raised.value) == _NotFound().details()
    assert by_path.value.name == "spare.hood"
    assert str(by_path.value) == _NotFound().details()


def test_get_instance_keeps_the_cutoff_warnings_of_its_graph():
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        leaf = sysml_pb2.Instance(id=7, type_symbol_id="Leaf")
        leaf.feature_values["core"].value.instance_id = 8
        warning = sysml_pb2.Diagnostic(severity="warning", code="graph-depth-bound", message="graph cut at depth 8")
        mock_stub.GetInstance.return_value = sysml_pb2.GetInstanceResponse(instance=leaf, instances=[leaf], diagnostics=[warning])
        capabilities = ["feature_values", "instance_fetch", "graph_cutoff_warnings"]
        mock_stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(version="0.14.0", capabilities=capabilities)
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(port=50051, auto_start=False)
            cut = conn.get_instance(7, "abc")
            assert cut.complete is False
            assert [d.code for d in cut.cutoffs] == ["graph-depth-bound"]
            mock_stub.GetInstance.return_value = sysml_pb2.GetInstanceResponse(instance=leaf, instances=[leaf])
            assert conn.get_instance(7, "abc").complete is True
            mock_stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(version="0.13.0", capabilities=capabilities[:2])
            conn = Connection(port=50051, auto_start=False)
            assert conn.get_instance(7, "abc").complete is None


def test_get_instance_is_refused_without_the_capability():
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        mock_stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(version="0.13.0", capabilities=["feature_values"])
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(port=50051, auto_start=False)
            with pytest.raises(MissingCapabilityError):
                conn.get_instance(7, "abc")
            mock_stub.GetInstance.assert_not_called()


def test_instance_paths_keep_the_truncation_flag():
    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        mock_stub.InstancePaths.return_value = sysml_pb2.InstancePathsResponse(
            paths=[sysml_pb2.InstancePath(root=sysml_pb2.InstanceRoot(instance_id=1, symbol_id="Demo::vehicle"), path="engine")],
            truncated=True,
        )
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(port=50051, auto_start=False)
            with patch.object(conn, '_require_instance_paths'):
                paths = conn.instance_paths(4, "abc")
            assert [str(path) for path in paths] == ["Demo::vehicle.engine"]
            assert paths.truncated is True
            request = mock_stub.InstancePaths.call_args[0][0]
            assert request.model_hash == "abc"
            assert request.object.instance_id == 4


@pytest.mark.parametrize("path, details, wanted", [
    ("ghost.hood", "binding object: symbol not found: ghost", SymbolNotFoundError),
    ("'no such file'.hood", "binding object: symbol not found: 'no such file'", SymbolNotFoundError),
    ("'model not found'.hood", "binding object: symbol not found: 'model not found'", SymbolNotFoundError),
    ("spare.hood", "model not found: abc", ModelNotFoundError),
])
def test_an_unknown_path_root_keeps_the_path_and_the_services_words(path, details, wanted):
    """A path whose root names nothing is the object's error under the path asked
    for, whatever its names spell; only the model's own NOT_FOUND is the model's."""
    import grpc

    class _NotFound(grpc.RpcError, grpc.Call):
        def code(self):
            return grpc.StatusCode.NOT_FOUND

        def details(self):
            return details

        def trailing_metadata(self):
            return ()

    with patch('grpc.insecure_channel'):
        mock_stub = Mock()
        mock_stub.GetInstance.side_effect = _NotFound()
        mock_stub.InstancePaths.side_effect = _NotFound()
        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=mock_stub):
            conn = Connection(port=50051, auto_start=False)
            with patch.object(conn, '_require_instance_fetch'), patch.object(conn, '_require_feature_values'), \
                    patch.object(conn, '_require_instance_paths'):
                for call in (conn.get_instance, conn.instance_paths):
                    with pytest.raises(wanted) as raised:
                        call(path, "abc")
                    assert type(raised.value) is wanted
                    assert str(raised.value) == details
                    if wanted is SymbolNotFoundError:
                        assert raised.value.name == path
