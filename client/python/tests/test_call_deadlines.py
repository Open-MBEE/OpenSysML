"""Tests for the deadline on every call and for a connection outliving its service.

A private service that stops answering must not hold a call forever, and one
that exits must not leave the connection that held it failing forever. These
tests drive both against a real binary: a suspended process stands in for a
service that does not answer, a killed one for a service that is gone.

Run with: pytest tests/test_call_deadlines.py -v
"""

import os
import time

import psutil
import pytest

import opensysml
from opensysml.connection import DEFAULT_CALL_TIMEOUT, Connection, _private_services
from tests.service_gate import service_binary, skip_or_fail_without_service

MODEL = [("a.sysml", "package A { attribute x = 1; }")]


@pytest.fixture
def private_binary(monkeypatch):
    """Make the service this process starts a binary that is actually here."""
    binary = service_binary()
    if binary is None:
        skip_or_fail_without_service("no sysml-grpc binary is available to spawn")
    monkeypatch.delenv("OPENSYSML_SERVICE", raising=False)
    monkeypatch.delenv("OPENSYSML_GRPC_VERSION", raising=False)
    monkeypatch.setattr("opensysml.connection.ensure_binary", lambda **kwargs: binary)
    started = dict(_private_services)
    yield binary
    for key, service in list(_private_services.items()):
        if started.get(key) is not service:
            service.stop()
            del _private_services[key]


@pytest.fixture
def suspended(private_binary):
    """Suspend a connection's private service, resuming it when the test is over."""
    held = []

    def suspend(connection):
        process = psutil.Process(connection._private.process.pid)
        process.suspend()
        held.append(process)
        # The stop is not in effect when the signal is sent: a call made at once can still be answered.
        deadline = time.monotonic() + 10
        while process.status() != psutil.STATUS_STOPPED and time.monotonic() < deadline:
            time.sleep(0.001)
        assert process.status() == psutil.STATUS_STOPPED

    yield suspend
    for process in held:
        if process.is_running():
            process.resume()


def _kill(connection):
    """Kill a connection's private service and wait until it is seen to be gone."""
    service = connection._private
    service.process.kill()
    service.process.wait(timeout=10)
    deadline = time.monotonic() + 10
    while service.alive() and time.monotonic() < deadline:
        time.sleep(0.01)
    assert not service.alive()
    return service


class TestTheTimeoutOption:
    def test_the_default_is_the_go_clients_ten_minutes(self):
        assert DEFAULT_CALL_TIMEOUT == 600.0

    @pytest.mark.parametrize("timeout", [0, -1, float("inf"), float("nan"), "5", True])
    def test_a_timeout_that_is_no_duration_is_refused(self, timeout):
        with pytest.raises(ValueError, match="timeout must be a positive number"):
            Connection(port=1, auto_start=False, timeout=timeout)

    def test_a_block_overrides_the_deadline_and_gives_it_back(self):
        with Connection(port=1, auto_start=False, timeout=30) as connection:
            assert connection._call_deadline() == 30.0
            with connection.call_timeout(5):
                assert connection._call_deadline() == 5.0
                with connection.call_timeout(None):
                    assert connection._call_deadline() is None
                assert connection._call_deadline() == 5.0
            assert connection._call_deadline() == 30.0

    def test_a_block_refuses_a_timeout_that_is_no_duration(self):
        with Connection(port=1, auto_start=False) as connection:
            with pytest.raises(ValueError):
                with connection.call_timeout(0):
                    pass
            assert connection._call_deadline() == DEFAULT_CALL_TIMEOUT

    def test_an_override_is_the_calling_threads_alone(self):
        import threading

        with Connection(port=1, auto_start=False, timeout=30) as connection:
            seen = []
            with connection.call_timeout(5):
                thread = threading.Thread(target=lambda: seen.append(connection._call_deadline()))
                thread.start()
                thread.join()
            assert seen == [30.0]


@pytest.mark.skipif(not hasattr(psutil.Process, "suspend"), reason="needs process suspension")
class TestAServiceThatDoesNotAnswer:
    def test_a_call_ends_at_the_connections_deadline(self, suspended):
        with opensysml.Connection(timeout=1) as connection:
            model = connection.parse_sources(MODEL)
            suspended(connection)
            started = time.monotonic()
            with pytest.raises(opensysml.ServiceTimeoutError):
                model.eval("1 + 1")
            assert time.monotonic() - started < 10

    def test_a_call_ends_at_the_deadline_of_its_block(self, suspended):
        with opensysml.Connection() as connection:
            suspended(connection)
            started = time.monotonic()
            with connection.call_timeout(0.5):
                with pytest.raises(opensysml.ServiceTimeoutError):
                    connection.parse_sources(MODEL)
            assert time.monotonic() - started < 10

    def test_a_new_connection_ends_its_handshake_at_its_deadline(self, suspended):
        with opensysml.Connection() as connection:
            suspended(connection)
            started = time.monotonic()
            with pytest.raises(opensysml.ServiceTimeoutError):
                opensysml.Connection(timeout=0.5)
            assert time.monotonic() - started < 10
            # The connection refused gave back its hold; the first still has its own.
            assert connection._private.refs == 1

    def test_restart_service_replaces_it_for_every_connection(self, suspended):
        with opensysml.Connection(timeout=1) as first, opensysml.Connection(timeout=1) as second:
            model = first.parse_sources(MODEL)
            stuck = first._private
            suspended(first)
            with pytest.raises(opensysml.ServiceTimeoutError):
                model.eval("1 + 1")

            first.restart_service()

            assert not stuck.alive()
            assert first._private is not stuck
            assert first.parse_sources(MODEL).eval("1 + 1") == 2
            assert second.parse_sources(MODEL).eval("1 + 1") == 2
            assert second._private is first._private
            assert first._private.refs == 2
        assert not _private_services


class TestAServiceThatIsGone:
    def test_the_connection_follows_the_replacement(self, private_binary):
        with opensysml.Connection() as connection:
            model = connection.parse_sources(MODEL)
            dead = _kill(connection)

            again = connection.parse_sources([("b.sysml", "package B { attribute y = 2; }")])

            assert again.eval("1 + 1") == 2
            assert connection._private is not dead
            assert connection._private.alive()
            assert connection.port == int(connection._private.address.rsplit(":", 1)[1])
            # The replacement never loaded the old service's model.
            with pytest.raises(opensysml.ModelNotFoundError):
                model.eval("1 + 1")
            # Loaded again, it is there.
            assert connection.parse_sources(MODEL).eval("1 + 1") == 2
        assert not _private_services

    def test_connections_sharing_it_share_the_replacement(self, private_binary):
        with opensysml.Connection() as first, opensysml.Connection() as second:
            _kill(first)
            first.parse_sources(MODEL)
            second.parse_sources(MODEL)
            assert first._private is second._private
            assert first._private.refs == 2
            process = first._private.process
        assert not _private_services
        assert process.poll() is not None

    def test_a_closed_connection_starts_nothing(self, private_binary):
        connection = opensysml.Connection()
        connection.close()
        with pytest.raises(Exception):
            connection.parse_sources(MODEL)
        assert not _private_services

    def test_restart_service_needs_a_private_service(self):
        with Connection(port=1, auto_start=False) as connection:
            with pytest.raises(opensysml.ConnectionError, match="holds none"):
                connection.restart_service()

    def test_restart_service_needs_an_open_connection(self, private_binary):
        connection = opensysml.Connection()
        connection.close()
        with pytest.raises(opensysml.ConnectionError, match="closed"):
            connection.restart_service()


class TestTheModelCacheBound:
    def test_the_private_service_takes_its_cache_size_from_the_environment(
        self, private_binary, monkeypatch
    ):
        monkeypatch.setenv("OPENSYSML_GRPC_CACHE_SIZE", "1")
        with opensysml.Connection() as connection:
            first = connection.parse_sources(MODEL)
            second = connection.parse_sources([("b.sysml", "package B { attribute y = 2; }")])
            assert second.eval("1 + 1") == 2
            with pytest.raises(opensysml.ModelNotFoundError):
                first.eval("1 + 1")


def test_connect_passes_its_timeout_on(monkeypatch):
    seen = {}
    monkeypatch.setattr(opensysml, "Connection", lambda *args, **kwargs: seen.update(kwargs))
    opensysml.connect(port=1, auto_start=False, timeout=7)
    assert seen["timeout"] == 7


class TestAReplacementUnderWay:
    def test_one_that_fails_the_handshake_is_asked_again(self, private_binary, monkeypatch):
        with opensysml.Connection() as connection:
            _kill(connection)
            handshake, calls = connection._handshake, []

            def refused_once():
                calls.append(None)
                if len(calls) == 1:
                    raise opensysml.ConnectionError("refused")
                handshake()

            monkeypatch.setattr(connection, "_handshake", refused_once)
            with pytest.raises(opensysml.ConnectionError, match="refused"):
                connection.parse_sources(MODEL)
            # The replacement is alive, and is still not called before it is checked.
            assert connection.parse_sources(MODEL).eval("1 + 1") == 2
            assert len(calls) == 2

    def test_a_close_meanwhile_releases_the_replacement(self, private_binary, monkeypatch):
        import threading
        from opensysml import connection as module

        connection = opensysml.Connection()
        dead = _kill(connection)
        join, closing = module._join_private_service, []

        def join_while_closing(*args):
            closing.append(threading.Thread(target=connection.close))
            closing[0].start()
            time.sleep(0.2)
            return join(*args)

        monkeypatch.setattr(module, "_join_private_service", join_while_closing)
        try:
            connection.server_info()
        except opensysml.OpenSysMLError:
            pass
        closing[0].join(timeout=30)

        assert connection._private is None
        assert dead.refs == 0
        assert not _private_services

    def test_a_close_does_not_wait_for_its_handshake(self, private_binary, monkeypatch):
        import threading

        connection = opensysml.Connection()
        _kill(connection)
        reached, let_go = threading.Event(), threading.Event()

        def stalled():
            reached.set()
            let_go.wait(timeout=30)

        monkeypatch.setattr(connection, "_handshake", stalled)
        caller = threading.Thread(target=connection.server_info)
        caller.start()
        try:
            assert reached.wait(timeout=30)
            closer = threading.Thread(target=connection.close)
            closer.start()
            closer.join(timeout=10)
            assert not closer.is_alive()
            assert connection._private is None
            assert not _private_services
        finally:
            let_go.set()
            caller.join(timeout=30)

    def test_a_call_waits_for_it_no_longer_than_its_deadline(self, private_binary, monkeypatch):
        import threading

        connection = opensysml.Connection()
        _kill(connection)
        reached, let_go = threading.Event(), threading.Event()

        def stalled():
            reached.set()
            let_go.wait(timeout=30)

        monkeypatch.setattr(connection, "_handshake", stalled)
        caller = threading.Thread(target=connection.server_info)
        caller.start()
        try:
            assert reached.wait(timeout=30)
            started = time.monotonic()
            with connection.call_timeout(0.5):
                with pytest.raises(opensysml.ServiceTimeoutError, match="still being replaced"):
                    connection.server_info()
                with pytest.raises(opensysml.ServiceTimeoutError, match="still being replaced"):
                    connection.restart_service()
            assert time.monotonic() - started < 10
        finally:
            let_go.set()
            caller.join(timeout=30)
        monkeypatch.undo()
        assert connection.server_info().answered
        connection.close()

    @pytest.mark.skipif(not hasattr(os, "fork"), reason="needs fork()")
    def test_a_fork_does_not_inherit_the_lock_held(self, private_binary):
        import threading

        with opensysml.Connection() as connection:
            held, let_go = threading.Event(), threading.Event()

            def hold():
                with connection._replacement_lock():
                    held.set()
                    let_go.wait(timeout=30)

            holder = threading.Thread(target=hold)
            holder.start()
            try:
                assert held.wait(timeout=10)
                pid = os.fork()
                if pid == 0:
                    free = connection._replacement_lock().acquire(timeout=5)
                    os._exit(0 if free else 1)
                _, status = os.waitpid(pid, 0)
            finally:
                let_go.set()
                holder.join(timeout=30)
            assert os.waitstatus_to_exitcode(status) == 0

    def test_a_service_inherited_across_fork_is_not_restarted(self, private_binary):
        with opensysml.Connection() as connection:
            service = connection._private
            service.disowned = True
            try:
                with pytest.raises(opensysml.ConnectionError, match="fork"):
                    connection.restart_service()
            finally:
                service.disowned = False
            assert service.alive()


GARAGE = [("garage.sysml", """package Garage {
    part def Car { attribute seats = 4; }
    part def Bike { attribute seats = 1; }
    part car : Car;
    part bike : Bike;
}""")]


class TestAnObjectOfAServiceThatIsGone:
    """The replacement numbers its objects anew, so an old Instance would name another."""

    def test_it_is_refused_once_the_model_is_loaded_again(self, private_binary):
        with opensysml.Connection() as connection:
            model = connection.parse_sources(GARAGE)
            car = model.instantiate("Garage::car")
            bike = model.instantiate("Garage::bike")
            _kill(connection)

            # The same model, so the same hash, with the objects made the other way round.
            again = connection.parse_sources(GARAGE)
            assert again.hash == model.hash
            new_bike = again.instantiate("Garage::bike")
            new_car = again.instantiate("Garage::car")
            assert (new_bike.id, new_car.id) == (car.id, bike.id)

            for stale in (car, bike):
                with pytest.raises(ValueError, match="since replaced"):
                    again.get_instance(stale)
                with pytest.raises(ValueError, match="since replaced"):
                    again.instance_paths(stale)
                with pytest.raises(ValueError, match="since replaced"):
                    stale.paths()
                with pytest.raises(ValueError, match="since replaced"):
                    connection._python_to_value(stale)

            # A number is looked up in what the service holds now.
            assert again.get_instance(car.id).type_symbol_id == new_bike.type_symbol_id
            assert again.get_instance(f"#{bike.id}").type_symbol_id == new_car.type_symbol_id
            # Objects of the replacement, and those fetched from them, are its own.
            fetched = again.get_instance(new_car)
            assert fetched.id == new_car.id
            assert again.get_instance(fetched).type_symbol_id == new_car.type_symbol_id
            assert [path.path for path in new_bike.paths()] == [path.path for path in fetched.paths()]

    def test_it_is_refused_before_the_model_is_loaded_again(self, private_binary):
        with opensysml.Connection() as connection:
            model = connection.parse_sources(GARAGE)
            car = model.instantiate("Garage::car")
            _kill(connection)
            with pytest.raises(ValueError, match="since replaced"):
                model.get_instance(car)
            # By number the call reaches the replacement, which has not loaded the model.
            with pytest.raises(opensysml.ModelNotFoundError):
                model.get_instance(car.id)

    def test_restart_service_refuses_it_too(self, private_binary):
        with opensysml.Connection() as connection:
            car = connection.parse_sources(GARAGE).instantiate("Garage::car")
            connection.restart_service()
            again = connection.parse_sources(GARAGE)
            assert again.instantiate("Garage::bike").id == car.id
            with pytest.raises(ValueError, match="since replaced"):
                car.paths()
