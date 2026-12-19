"""Tests for the object an action or state machine runs on (``performer=``).

A performer names a part definition or usage to make an object of, or a path
from one into its parts: ``Wire::pair.craft`` makes the pair and runs the
behavior on its craft, inside the assembly, so what the ground station sends
over their connector reaches it. A service that predates ``performer`` would
drop the field and run the behavior outside any object, so the client requires
the capability before sending.
"""

from unittest.mock import Mock, patch

import pytest

from opensysml.capabilities import (
    CAPABILITY_FEATURE_VALUES,
    CAPABILITY_PERFORMER,
    CAPABILITY_SCHEDULE,
    CAPABILITY_SCHEDULE_EXPLORE,
    CAPABILITY_STATE_TRACE,
    CAPABILITY_ACTION_TRACE,
    CAPABILITY_VERIFICATION,
    MissingCapabilityError,
)
from opensysml.connection import Connection
from opensysml.errors import ExecutionError
from opensysml.proto import sysml_pb2
from tests.service_gate import skip_or_fail_without_service


def make_connection(stub, capabilities):
    """Build a Connection over a mock stub reporting ``capabilities``."""
    stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(
        version="test", capabilities=list(capabilities)
    )
    with patch("grpc.insecure_channel"):
        with patch(
            "opensysml.proto.sysml_pb2_grpc.SysMLServiceStub", return_value=stub
        ):
            return Connection(auto_start=False)


EXPLORING = (
    CAPABILITY_FEATURE_VALUES,
    CAPABILITY_VERIFICATION,
    CAPABILITY_SCHEDULE,
    CAPABILITY_SCHEDULE_EXPLORE,
)
CURRENT = EXPLORING + (CAPABILITY_PERFORMER,)
CURRENT_TRACE = CURRENT + (CAPABILITY_STATE_TRACE,)
CURRENT_ACTION_TRACE = CURRENT + (CAPABILITY_ACTION_TRACE,)


def test_a_performer_is_carried_on_every_run_request():
    stub = Mock()
    stub.ExecuteAction.return_value = sysml_pb2.ExecuteActionResponse()
    stub.ExecuteState.return_value = sysml_pb2.ExecuteStateResponse()
    conn = make_connection(stub, CURRENT)

    conn.execute_action("Wire::Craft::look", "hash", performer="Wire::pair.craft")
    assert stub.ExecuteAction.call_args.args[0].performer_symbol_id == "Wire::pair.craft"
    conn.explore_action("Wire::Craft::look", "hash", performer="Wire::pair.spares[1]")
    assert stub.ExecuteAction.call_args.args[0].performer_symbol_id == "Wire::pair.spares[1]"
    conn.execute_state("Wire::Craft::modes", "hash", performer="Wire::Craft")
    assert stub.ExecuteState.call_args.args[0].performer_symbol_id == "Wire::Craft"
    conn.explore_state("Wire::Craft::modes", "hash", performer="Wire::pair.craft")
    assert stub.ExecuteState.call_args.args[0].performer_symbol_id == "Wire::pair.craft"


def test_no_performer_asks_for_nothing():
    """A run outside any object keeps working against a service that predates performer."""
    stub = Mock()
    stub.ExecuteAction.return_value = sysml_pb2.ExecuteActionResponse()
    stub.ExecuteState.return_value = sysml_pb2.ExecuteStateResponse()
    conn = make_connection(stub, EXPLORING)

    conn.execute_action("Wire::Craft::look", "hash")
    assert stub.ExecuteAction.call_args.args[0].performer_symbol_id == ""
    conn.explore_state("Wire::Craft::modes", "hash")
    assert stub.ExecuteState.call_args.args[0].performer_symbol_id == ""


def test_a_performer_is_not_sent_to_a_service_without_the_capability():
    """An older service would run the behavior outside any object, so nothing is sent."""
    stub = Mock()
    conn = make_connection(stub, EXPLORING)

    for call in (
        lambda: conn.execute_action("Wire::Craft::look", "hash", performer="Wire::pair.craft"),
        lambda: conn.explore_action("Wire::Craft::look", "hash", performer="Wire::pair.craft"),
        lambda: conn.execute_state("Wire::Craft::modes", "hash", performer="Wire::pair.craft"),
        lambda: conn.explore_state("Wire::Craft::modes", "hash", performer="Wire::pair.craft"),
    ):
        with pytest.raises(MissingCapabilityError) as excinfo:
            call()
        assert excinfo.value.capability == CAPABILITY_PERFORMER
    stub.ExecuteAction.assert_not_called()
    stub.ExecuteState.assert_not_called()


def test_state_trace_is_requested_and_decoded():
    stub = Mock()
    stub.ExecuteState.return_value = sysml_pb2.ExecuteStateResponse(
        trace=[sysml_pb2.DocumentEvent(kind="entry", time=sysml_pb2.DocumentValue(real_value=1.5), state="active", text="enter: active")],
        trace_dropped=3,
    )
    conn = make_connection(stub, CURRENT_TRACE)

    result = conn.execute_state("Wire::Craft::modes", "hash", trace=True)

    request = stub.ExecuteState.call_args.args[0]
    assert request.trace
    assert [event.kind for event in result["trace"]] == ["entry"]
    assert result["trace"][0].state == "active"
    assert result["trace_dropped"] == 3


def test_failed_state_trace_is_attached_to_execution_error():
    stub = Mock()
    event = sysml_pb2.DocumentEvent(
        kind="entry",
        time=sysml_pb2.DocumentValue(real_value=1.5),
        state="active",
        text="enter: active",
    )
    stub.ExecuteState.return_value = sysml_pb2.ExecuteStateResponse(
        error="state machine failed",
        trace=[event],
        trace_dropped=2,
    )
    conn = make_connection(stub, CURRENT_TRACE)

    with pytest.raises(ExecutionError, match="state machine failed") as excinfo:
        conn.execute_state("Wire::Craft::modes", "hash", trace=True)

    assert isinstance(excinfo.value.trace, tuple)
    assert [record.kind for record in excinfo.value.trace] == ["entry"]
    assert excinfo.value.trace[0].state == "active"
    assert excinfo.value.trace_dropped == 2


def test_state_trace_is_not_sent_without_its_capability():
    stub = Mock()
    conn = make_connection(stub, CURRENT)

    with pytest.raises(MissingCapabilityError) as excinfo:
        conn.execute_state("Wire::Craft::modes", "hash", trace=True)

    assert excinfo.value.capability == CAPABILITY_STATE_TRACE
    stub.ExecuteState.assert_not_called()


PERFORMER_MODEL = """
package Wire {
    private import ScalarValues::*;
    item def Ping;
    port def Link { in item ping : Ping; }
    part def Ground {
        port p : ~Link;
        exhibit state hail { entry; then go; state go { entry send new Ping() via p; } }
    }
    part def Craft {
        port p : Link;
        attribute pinged : Boolean = false;
        exhibit state modes {
            entry; then waiting;
            state waiting;
            transition first waiting accept Ping via p then active;
            state active { entry assign pinged := true; }
        }
        action look { out seen : Boolean; first start; then action read assign seen := pinged; then done; }
    }
    part def Pair {
        part ground : Ground;
        part craft : Craft;
        connect craft.p to ground.p;
    }
    part pair : Pair;
}
"""


ROAD_MODEL = """
package Road {
    private import ScalarValues::*;
    part def Vehicle {
        attribute speed : Integer default 0;
        attribute seen : Integer default -1;
        attribute logged : Integer default -1;
    }
    state def Mode {
        in ref vehicle : Vehicle;
        entry; then idle;
        state idle;
        transition first idle if vehicle.speed > 5 then fast;
        transition first idle if vehicle.speed <= 5 then slow;
        state fast { entry assign vehicle.seen := vehicle.speed * 10; }
        state slow { entry assign vehicle.seen := vehicle.speed; }
    }
    part def Car :> Vehicle {
        exhibit state gear {
            entry; then idle;
            state idle;
            transition first idle if speed > 5 then fast;
            transition first idle if speed <= 5 then slow;
            state fast { entry assign seen := speed * 10; }
            state slow { entry assign seen := speed; }
        }
        action rate {
            out rated : Integer;
            first start;
            then action read { assign rated := speed * 2; assign logged := speed + 1; }
            then done;
        }
        action glance {
            out glanced : Integer;
            first start;
            then action read assign glanced := speed * 2;
            then done;
        }
    }
    part slowCar : Car { attribute :>> speed = 2; }
    part fastCar : Car { attribute :>> speed = 9; }
}
"""

@pytest.mark.integration
class TestPerformerAgainstTheService:
    """What a caller actually gets back from the real service for a nested performer."""

    def setup_method(self):
        import grpc

        try:
            self.conn = Connection(auto_start=False)
            self.conn._stub.GetDiagnostics(sysml_pb2.DiagnosticsRequest(model_hash=""))
        except grpc.RpcError as exc:
            if exc.code() != grpc.StatusCode.NOT_FOUND:
                self.conn = None
                skip_or_fail_without_service(
                    f"the sysml-grpc service on localhost:50051 answered {exc.code()}"
                )
        except Exception as exc:
            self.conn = None
            skip_or_fail_without_service(
                f"no sysml-grpc service could be reached on localhost:50051 ({exc})"
            )
        self.model = self.conn.load_from_content(PERFORMER_MODEL)

    def teardown_method(self):
        conn = self.__dict__.get("conn")
        if conn is not None:
            conn.close()

    def test_the_service_advertises_performer(self):
        assert self.conn.server_info().has(CAPABILITY_PERFORMER)

    def test_the_machine_of_a_nested_part_hears_its_sibling(self):
        run = self.model.execute_state("Wire::Craft::modes", performer="Wire::pair.craft")
        assert run["states_visited"][-1] == "active"
        alone = self.model.execute_state("Wire::Craft::modes", performer="Wire::Craft")
        assert alone["states_visited"][-1] == "waiting"

    def test_an_explored_run_makes_the_assembly_anew(self):
        exploration = self.model.explore_state("Wire::Craft::modes", performer="Wire::pair.craft")
        assert [o.final_state for o in exploration] == ["active"]
        assert exploration.status == "complete (1 runs)"

    def test_an_action_reads_what_the_nested_part_holds(self):
        outputs = self.model.execute_action("Wire::Craft::look", performer="Wire::pair.craft")
        assert outputs["seen"] == [True]  # a bare `out seen` is [0..*]: one value, as a sequence

    def test_a_path_to_no_feature_is_refused(self):
        with pytest.raises(ExecutionError, match='Wire::pair has no feature "tug"'):
            self.model.execute_state("Wire::Craft::modes", performer="Wire::pair.tug")

    def test_a_machine_takes_its_guards_against_the_performers_features(self):
        road = self.conn.load_from_content(ROAD_MODEL)
        for machine in ("Road::Car::gear", "Road::Mode"):
            slow = road.execute_state(machine, performer="Road::slowCar")
            fast = road.execute_state(machine, performer="Road::fastCar")
            assert slow["states_visited"][-1] == "slow"
            assert fast["states_visited"][-1] == "fast"
            assert slow["final_context"]["this.seen"] == 2
            assert fast["final_context"]["this.seen"] == 90

    def test_an_action_run_reports_its_performer_beside_its_outputs(self):
        road = self.conn.load_from_content(ROAD_MODEL)
        for performer, rated, logged in (("Road::slowCar", 4, 3), ("Road::fastCar", 18, 10)):
            outputs = road.execute_action("Road::Car::rate", performer=performer)
            assert outputs["rated"] == [rated]  # a bare `out rated` holds its one value as a sequence
            assert not [name for name in outputs if name.startswith("this.")]
            assert outputs.performer["this.logged"] == logged
            (outcome,) = road.explore_action("Road::Car::rate", performer=performer)
            assert outcome.outputs == {**outputs, **outputs.performer}

    def test_an_action_run_alone_reports_no_performer(self):
        road = self.conn.load_from_content(ROAD_MODEL)
        outputs = road.execute_action("Road::Car::glance")
        assert outputs["glanced"] == [0]  # no car: speed is the default a Vehicle declares
        assert outputs.performer == {}
        assert not [name for name in outputs if name.startswith("this.")]

    def test_an_action_writing_its_owners_feature_is_refused_alone(self):
        """``rate`` assigns a car's ``logged``, and a run on behalf of no object has no car to write to."""
        road = self.conn.load_from_content(ROAD_MODEL)
        with pytest.raises(ExecutionError, match="needs an object of Road::Vehicle"):
            road.execute_action("Road::Car::rate")

    def test_an_explored_outcome_reports_the_performer_as_the_run_does(self):
        road = self.conn.load_from_content(ROAD_MODEL)
        run = road.execute_state("Road::Car::gear", performer="Road::fastCar")
        (outcome,) = road.explore_state("Road::Car::gear", performer="Road::fastCar")
        assert outcome.final_state == "fast"
        assert outcome.outputs == run["final_context"]


def test_action_trace_and_events_are_requested_and_decoded():
    stub = Mock()
    stub.ExecuteAction.return_value = sysml_pb2.ExecuteActionResponse(
        trace=[
            sysml_pb2.DocumentEvent(kind="step", time=sysml_pb2.DocumentValue(real_value=0), to="burn", token=1, step=1, text="step start -> burn"),
            sysml_pb2.DocumentEvent(kind="assign", time=sysml_pb2.DocumentValue(real_value=0), state="burn", token=1, step=2,
                                    feature="remaining", value=sysml_pb2.Value(int_value=7), text="assign remaining = 7"),
        ],
        trace_dropped=1,
    )
    conn = make_connection(stub, CURRENT_ACTION_TRACE)

    result = conn.execute_action("Wire::Flow", "hash", performer="Wire::craft", trace=True, events=["Go"])

    request = stub.ExecuteAction.call_args.args[0]
    assert request.trace
    assert list(request.events) == ["Go"]
    assert [event.kind for event in result.trace] == ["step", "assign"]
    assert (result.trace[0].token, result.trace[0].step, result.trace[0].to_state) == (1, 1, "burn")
    assert (result.trace[1].feature, result.trace[1].value) == ("remaining", 7)
    assert result.trace[0].value is None
    assert result.trace_dropped == 1


def test_failed_action_trace_is_attached_to_execution_error():
    stub = Mock()
    stub.ExecuteAction.return_value = sysml_pb2.ExecuteActionResponse(
        error="accept deadlock",
        trace=[sysml_pb2.DocumentEvent(kind="wait", time=sysml_pb2.DocumentValue(real_value=0), state="waiting", event="Go", text="wait Go")],
    )
    conn = make_connection(stub, CURRENT_ACTION_TRACE)

    with pytest.raises(ExecutionError, match="accept deadlock") as excinfo:
        conn.execute_action("Wire::Flow", "hash", performer="Wire::craft", trace=True)

    assert [record.kind for record in excinfo.value.trace] == ["wait"]
    assert excinfo.value.trace[0].event == "Go"


def test_action_trace_is_not_sent_without_its_capability():
    stub = Mock()
    conn = make_connection(stub, CURRENT)

    with pytest.raises(MissingCapabilityError) as excinfo:
        conn.execute_action("Wire::Flow", "hash", trace=True)

    assert excinfo.value.capability == CAPABILITY_ACTION_TRACE
    stub.ExecuteAction.assert_not_called()


def test_action_events_need_a_performer():
    stub = Mock()
    conn = make_connection(stub, CURRENT)

    with pytest.raises(ValueError, match="performer"):
        conn.execute_action("Wire::Flow", "hash", events=["Go"])
    stub.ExecuteAction.assert_not_called()
