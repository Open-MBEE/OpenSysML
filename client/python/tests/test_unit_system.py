"""Tests for the capability gate on reporting results in a unit system.

A service that does not understand ``unit_system`` drops it as an unknown field
and answers in the default units, which cannot be told from a result in the
system asked for, so the client requires the capability on each call that
carries it: ``eval``, ``calc``, ``execute_action`` and ``run_analysis``.
"""

from concurrent import futures

import grpc
import pytest

from opensysml.capabilities import (
    CAPABILITY_UNIT_SYSTEM,
    CAPABILITY_VERIFICATION,
    MissingCapabilityError,
)
from opensysml.connection import Connection
from opensysml.proto import sysml_pb2, sysml_pb2_grpc


class FakeService(sysml_pb2_grpc.SysMLServiceServicer):
    """A sysml-grpc whose computing RPCs record the request and answer a fixed value."""

    def __init__(self, capabilities=(CAPABILITY_UNIT_SYSTEM, CAPABILITY_VERIFICATION)):
        self._capabilities = list(capabilities)
        self.requests = []

    def GetServerInfo(self, request, context):
        return sysml_pb2.ServerInfoResponse(
            version="fake", capabilities=self._capabilities
        )

    def GetDiagnostics(self, request, context):
        context.abort(grpc.StatusCode.NOT_FOUND, "model not found")

    def Evaluate(self, request, context):
        self.requests.append(request)
        return sysml_pb2.EvaluateResponse(
            result=sysml_pb2.Value(real_value=2.0), unit_system=request.unit_system
        )

    def EvaluateCalc(self, request, context):
        self.requests.append(request)
        return sysml_pb2.EvaluateCalcResponse(
            result=sysml_pb2.Value(real_value=2.0), unit_system=request.unit_system
        )

    def ExecuteAction(self, request, context):
        self.requests.append(request)
        return sysml_pb2.ExecuteActionResponse(unit_system=request.unit_system)

    def RunAnalysis(self, request, context):
        self.requests.append(request)
        return sysml_pb2.RunAnalysisResponse(unit_system=request.unit_system)


@pytest.fixture
def fake_service():
    """Start a FakeService on an ephemeral port; yields (port, service) factory."""
    servers = []

    def start(**kwargs):
        service = FakeService(**kwargs)
        server = grpc.server(futures.ThreadPoolExecutor(max_workers=2))
        sysml_pb2_grpc.add_SysMLServiceServicer_to_server(service, server)
        port = server.add_insecure_port("localhost:0")
        server.start()
        servers.append(server)
        return port, service

    yield start
    for server in servers:
        server.stop(None)


def test_a_unit_system_requires_the_capability(fake_service):
    """A service without unit systems is named, not asked."""
    port, service = fake_service(capabilities=())
    with Connection(port=port, auto_start=False) as conn:
        with pytest.raises(MissingCapabilityError) as excinfo:
            conn.eval("1 + 1", "fake-hash", unit_system="si")

    assert excinfo.value.capability == CAPABILITY_UNIT_SYSTEM
    assert service.requests == [], "the request was sent to a service that ignores it"


def test_evaluation_without_a_unit_system_asks_for_nothing(fake_service):
    """A plain evaluation keeps working against a service that predates unit systems."""
    port, service = fake_service(capabilities=())
    with Connection(port=port, auto_start=False) as conn:
        assert conn.eval("1 + 1", "fake-hash") == 2.0

    (request,) = service.requests
    assert request.unit_system == ""


def test_a_unit_system_reaches_a_service_that_reports_the_capability(fake_service):
    """The unit system is carried on the request the service receives."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        assert conn.eval("1 + 1", "fake-hash", unit_system="us-customary") == 2.0

    (request,) = service.requests
    assert request.unit_system == "us-customary"


CALLS = {
    "eval": lambda conn, **kw: conn.eval("1 + 1", "fake-hash", **kw),
    "calc": lambda conn, **kw: conn.calc("P::Reach", "fake-hash", **kw),
    "execute_action": lambda conn, **kw: conn.execute_action("P::Stretch", "fake-hash", **kw),
    "explore_action": lambda conn, **kw: conn.explore_action("P::Stretch", "fake-hash", **kw),
    "run_analysis": lambda conn, **kw: conn.run_analysis("P::Span", "fake-hash", **kw),
}


@pytest.mark.parametrize("name", ["eval", "calc", "execute_action", "run_analysis"])
def test_every_computing_call_requires_the_capability(fake_service, name):
    """Each call that carries a unit system names the missing capability and sends nothing."""
    port, service = fake_service(capabilities=(CAPABILITY_VERIFICATION,))
    with Connection(port=port, auto_start=False) as conn:
        with pytest.raises(MissingCapabilityError) as excinfo:
            CALLS[name](conn, unit_system="us-customary")

    assert excinfo.value.capability == CAPABILITY_UNIT_SYSTEM
    assert service.requests == []


@pytest.mark.parametrize("name", ["eval", "calc", "execute_action", "run_analysis"])
def test_every_computing_call_sends_the_unit_system(fake_service, name):
    """The system named crosses on the request; left out, the field is empty."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        CALLS[name](conn, unit_system="us-customary")
        CALLS[name](conn)

    named, plain = service.requests
    assert named.unit_system == "us-customary"
    assert plain.unit_system == ""
