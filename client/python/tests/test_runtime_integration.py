"""Integration tests for runtime operations against real service.

Without a service they skip, as a developer with no binary wants; with
$OPENSYSML_REQUIRE_SERVICE set, as CI sets it, an absent service fails instead.
"""
import pytest
from opensysml import Connection, population_generation
from opensysml.errors import ExecutionError, SymbolNotFoundError
from tests.service_gate import skip_or_fail_without_service

@pytest.mark.integration
class TestRuntimeIntegration:
    """Integration tests requiring live sysml-grpc service."""
    
    def setup_method(self):
        """Check if service is running."""
        import grpc
        try:
            self.conn = Connection(auto_start=False)
            # Probe health
            from opensysml.proto import sysml_pb2
            req = sysml_pb2.DiagnosticsRequest(model_hash="")
            self.conn._stub.GetDiagnostics(req)
        except grpc.RpcError as e:
            # NOT_FOUND is expected for invalid hash - means server is working
            if e.code() == grpc.StatusCode.NOT_FOUND:
                return  # Service is healthy, self.conn already set
            self.conn = None  # Failed, clear for teardown safety
            skip_or_fail_without_service(
                f"the sysml-grpc service on localhost:50051 answered {e.code()}"
            )
        except Exception as e:
            self.conn = None  # Failed, clear for teardown safety
            skip_or_fail_without_service(
                f"no sysml-grpc service could be reached on localhost:50051 ({e})"
            )
    
    def teardown_method(self):
        """Clean up connection after each test."""
        if hasattr(self, 'conn'):
            self.conn.close()
    
    def test_eval_arithmetic(self):
        """Test evaluating simple arithmetic expression."""
        # Parse a model with a calc
        src = 'package Test { calc result { 2 + 2 } }'
        model = self.conn.load_from_content(src)
        
        # Evaluate expression
        result = self.conn.eval("2 + 2", model.hash)
        assert result == 4
    
    def test_eval_boolean(self):
        """Test evaluating boolean expression."""
        src = 'package Test { }'
        model = self.conn.load_from_content(src)
        
        result = self.conn.eval("true and false", model.hash)
        assert result is False
    
    def test_instantiate_simple_part(self):
        """Test instantiating a part definition."""
        src = '''
        package Test {
            part def SimplePart {
                attribute mass : Integer = 100;
            }
        }
        '''
        model = self.conn.load_from_content(src)
        
        # Instantiate
        instance = self.conn.instantiate("Test::SimplePart", model.hash)
        
        assert instance is not None
        assert instance.type_symbol_id == "Test::SimplePart"
        assert instance.id > 0
    
    def test_get_instance_fetches_what_a_cut_graph_omits(self):
        """An object the Instantiate graph names but does not hold is fetched
        by reference, id or path, with the graph below it."""
        from opensysml.values import InstanceRef

        src = """
        part def Core { attribute mass : ScalarValues::Integer = 7; }
        part def Leaf { part core : Core; }
        part graphRoot { part leaves : Leaf [600]; }
        """
        model = self.conn.load_from_content(src)
        root = model.instantiate("graphRoot")
        leaves = root["leaves"]
        omitted = [(i + 1, leaf) for i, leaf in enumerate(leaves) if isinstance(leaf, InstanceRef)]
        assert omitted, "the graph omits no leaf"
        position, ref = omitted[-1]

        by_ref = model.get_instance(ref)
        assert by_ref.id == ref.id
        assert by_ref.type_symbol_id == "Leaf"
        assert by_ref.core.mass == 7
        assert by_ref.complete is True
        assert by_ref.cutoffs == []
        again = model.get_instance(root)
        assert again.complete is False
        assert [d.code for d in again.cutoffs] == ["graph-object-bound"]
        assert again.cutoffs[0].message == root.cutoffs[0].message
        assert model.get_instance(ref.id).core.id == by_ref.core.id
        by_path = model.get_instance(f"graphRoot.leaves[{position}]")
        assert by_path.id == ref.id
        assert by_path.core.id == by_ref.core.id
        assert [str(path) for path in model.instance_paths(ref)] == [f"graphRoot.leaves[{position}]"]
        with pytest.raises(SymbolNotFoundError):
            model.get_instance(10 ** 9)

    def test_get_instance_refuses_a_verification_instance(self):
        """A verification numbers its objects from 1 as the held population
        does, so its Instance is refused, not read as the held object."""
        src = """
        part def Probe { attribute v = 1; assert constraint positive { v > 0 } }
        part def Held { attribute mass = 7; }
        part held : Held;
        """
        model = self.conn.load_from_content(src)
        held = model.instantiate("held")
        validated = self.conn.validate_instance("Probe", model.hash).instances[0]
        # The population holds another object under the verification's id.
        assert model.get_instance(validated.id).type_symbol_id != validated.type_symbol_id

        with pytest.raises(ValueError, match="not an object this model holds"):
            model.get_instance(validated)
        with pytest.raises(ValueError, match="not an object this model holds"):
            model.instance_paths(validated)
        assert model.get_instance(held).mass == 7

    def test_held_instances_carry_their_population_generation(self):
        """Held objects answer the population's generation and a request's own
        objects none, so a reference to a held one names its population."""
        src = """
        part def Probe { attribute v = 1; assert constraint positive { v > 0 } }
        part def Wheel;
        part def Car { part wheels : Wheel [2]; }
        part car : Car;
        """
        model = self.conn.load_from_content(src)
        car = model.instantiate("car")
        assert population_generation(car) != 0
        assert {population_generation(wheel) for wheel in car.wheels} == {population_generation(car)}
        assert population_generation(model.get_instance(car)) == population_generation(car)
        assert population_generation(self.conn.validate_instance("Probe", model.hash).instances[0]) == 0

    def test_a_feature_named_population_generation_stays_reachable(self):
        model = self.conn.load_from_content(
            "part def Tally { attribute population_generation = 7; } part tally : Tally;"
        )
        tally = model.instantiate("tally")
        assert tally.population_generation == 7
        assert population_generation(tally) not in (0, 7)

    def test_instantiate_reports_a_graph_cut_short(self):
        """A recursive type stops the graph, and the instance says where."""
        from opensysml.values import InstanceRef

        src = '''
        package Demo {
            part def Leaf { attribute v = 1; }
            part def Node { attribute v = 1; part next : Node; part leaf : Leaf; }
        }
        '''
        model = self.conn.load_from_content(src)

        node = self.conn.instantiate("Demo::Node", model.hash)
        assert isinstance(node.next, InstanceRef)
        assert node.complete is False
        assert node.leaf.complete is False
        assert [d.code for d in node.cutoffs] == ["graph-recursive-type"]
        assert node.cutoffs[0].severity == "warning"
        assert node.cutoffs[0].message == (
            "graph stops at a recursive type: 1 object not expanded: "
            f"next -> #{node.next.id} (a Node within a Node)"
        )

        leaf = self.conn.instantiate("Demo::Leaf", model.hash)
        assert leaf.complete is True
        assert leaf.cutoffs == []

    def test_verification_graph_does_not_claim_to_be_whole(self):
        """A verification's graph is bounded as an instantiation's is but
        carries no cutoff warning, so its completeness is unknown."""
        from opensysml.values import InstanceRef

        src = '''
        package Demo {
            part def Node {
                attribute v = 1;
                part next : Node;
                assert constraint positive { v > 0 }
            }
        }
        '''
        model = self.conn.load_from_content(src)

        validation = self.conn.validate_instance("Demo::Node", model.hash)
        node = validation.instances[0]
        assert isinstance(node.next, InstanceRef)
        assert node.complete is None
        assert node.cutoffs == []

    def test_instantiate_returns_pythonic_values(self):
        """Slot values arrive as Python scalars, not protobuf messages."""
        src = '''
        package Demo {
            part def Engine {
                attribute power = 300.0;
            }
            part def Vehicle {
                attribute mass = 1500.0;
                part engine : Engine;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        vehicle = self.conn.instantiate("Demo::Vehicle", model.hash)

        assert vehicle.mass == 1500.0
        assert vehicle["mass"] == 1500.0
        # Raw protobuf stays reachable.
        assert vehicle.get_feature("mass").materialized is True

    def test_instantiate_resolves_nested_instances(self):
        """A part slot resolves to a nested Instance, not a bare id."""
        from opensysml.instance import Instance

        src = '''
        package Demo {
            part def Engine {
                attribute power = 300.0;
            }
            part def Vehicle {
                attribute mass = 1500.0;
                part engine : Engine;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        vehicle = self.conn.instantiate("Demo::Vehicle", model.hash)

        assert isinstance(vehicle.engine, Instance)
        assert vehicle.engine.type_symbol_id == "Demo::Engine"
        assert vehicle.engine.power == 300.0

    def test_exhibited_state_values_read_through_the_occurrence(self):
        """Machine-owned values are readable through the exhibited state usage."""
        src = '''
        package Demo {
            state def Counting {
                attribute count : Integer = 0;
                entry; then active;
                state active {
                    entry action increment { assign count := count + 1; }
                }
            }
            part def Counter {
                attribute count : Integer = 10;
                exhibit state modes : Counting;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        counter = self.conn.instantiate("Demo::Counter", model.hash)

        assert counter.count == 10
        assert counter.modes.count == 1

    def test_performed_action_values_read_through_the_occurrence(self):
        """Action-owned values are readable through the perform usage."""
        src = '''
        package Demo {
            action def Bump {
                attribute count : Integer = 0;
                out attribute n : Integer;
                action step {
                    assign count := count + 1;
                    assign n := 42;
                }
                first step;
            }
            part def Host {
                attribute count : Integer = 10;
                perform action work : Bump;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        host = self.conn.instantiate("Demo::Host", model.hash)

        assert host.count == 10
        assert host.work.count == 1
        assert host.work.n == 42

    def test_instantiate_cyclic_attribute_reports_error(self):
        """A cyclic derived attribute surfaces as FeatureValueError, never as None."""
        from opensysml.errors import FeatureValueError

        src = '''
        package Demo {
            part def Cyclic {
                attribute a = b + 1.0;
                attribute b = a + 1.0;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        inst = self.conn.instantiate("Demo::Cyclic", model.hash)

        with pytest.raises(FeatureValueError, match="cyclic"):
            inst.a
        assert isinstance(inst.features["a"], FeatureValueError)

    def test_enum_typed_slot_and_eval_return_the_literal(self):
        """An enumeration literal reaches the client as the literal it is."""
        from opensysml import EnumLiteral

        src = '''
        package D {
            enum def Color { red; green; blue; }
            part def Car {
                attribute c : Color = Color::red;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        car = self.conn.instantiate("D::Car", model.hash)
        red = EnumLiteral("D::Color::red", "D::Color", "Color::red")
        assert car.c == red
        assert self.conn.eval("D::Color::red", model.hash) == red
        assert self.conn.eval("D::Color::green", model.hash) != red

    def test_service_reports_the_diagnostic_codes_capability(self):
        """The service says it populates Diagnostic.code, and does."""
        from opensysml.capabilities import CAPABILITY_DIAGNOSTIC_CODES

        assert self.conn.server_info().has(CAPABILITY_DIAGNOSTIC_CODES)
        model = self.conn.load_from_content("package P { part def W { part hub : Missing; } }")
        assert "unresolved" in {d.code for d in model.diagnostics}

    def test_service_reports_the_final_time_capability(self):
        """The service says it reports the clock a run ended at, and does."""
        from opensysml.capabilities import CAPABILITY_FINAL_TIME

        assert self.conn.server_info().has(CAPABILITY_FINAL_TIME)
        src = '''
        package Test {
            private import ScalarValues::*;
            state Timer {
                attribute fired : Integer = 0;
                entry; then armed;
                state armed;
                transition armed then done accept after 3 [SI::s] do assign fired := fired + 1;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        result = self.conn.execute_state("Test::Timer", model.hash)
        assert result["final_context"]["fired"] == 1
        assert result["final_time"] == 3.0

    def test_service_reports_the_enum_values_capability(self):
        """The wire form is a contract, so the service says it honours it."""
        from opensysml.capabilities import CAPABILITY_ENUM_VALUES

        assert self.conn.server_info().has(CAPABILITY_ENUM_VALUES)

    def test_a_valueless_feature_of_a_value_type_crosses_as_unset(self):
        """The service says it sends the unset arm, and does."""
        from opensysml.capabilities import CAPABILITY_UNSET_VALUE
        from opensysml.values import UNSET

        assert self.conn.server_info().has(CAPABILITY_UNSET_VALUE)

        src = '''
        package P {
            private import ScalarValues::*;
            part def Q {
                attribute d : Real;
                attribute k : Real = 2.0;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        q = self.conn.instantiate("P::Q", model.hash)
        assert q.d is UNSET
        assert q.k == 2.0

    def test_a_posed_frame_evaluates_to_its_frame_and_transformation(self):
        """The service says it sends the coordinate arms, and does."""
        from opensysml.capabilities import CAPABILITY_COORDINATE_FRAME_VALUES
        from opensysml.values import CoordinateFrame, CoordinateTransformation

        assert self.conn.server_info().has(CAPABILITY_COORDINATE_FRAME_VALUES)

        src = '''
        package Frames {
            private import ISQ::*;
            private import SI::*;
            private import MeasurementReferences::*;
            attribute datum : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
            attribute lbcf : CartesianSpatial3dCoordinateFrame {
                :>> mRefs = (mm, mm, mm);
                :>> transformation : TranslationRotationSequence {
                    :>> source = datum;
                    :>> elements = (new Translation((10.0, 0.0, 0.0) [datum]),
                        new Rotation((0.0, 0.0, 1.0) [datum], 180 ['°']));
                }
            }
        }
        '''
        model = self.conn.load_from_content(src)
        datum = self.conn.eval("Frames::datum", model.hash)
        assert isinstance(datum, CoordinateFrame)
        assert datum.frame_id == "Frames::datum"
        assert [axis.unit_id for axis in datum.axes] == ["SI::millimetre"] * 3

        lbcf = self.conn.eval("Frames::lbcf", model.hash)
        posed = lbcf.transformation
        assert posed.source.frame_id == "Frames::datum"
        assert posed.target is None
        assert len(posed.steps) == 2
        assert posed.steps[1].rotation.angle.magnitude == 180
        assert posed.pose.origin == (10.0, 0.0, 0.0)
        assert posed.pose.basis[0] == pytest.approx(-1.0)

        own = self.conn.eval("Frames::lbcf.transformation", model.hash)
        assert isinstance(own, CoordinateTransformation)
        assert own.target.frame_id == "Frames::lbcf"
        assert own.target.transformation is None

    def test_an_unbound_feature_evaluates_undetermined_not_as_an_error(self):
        """The service says it sends the undetermined arm, and does."""
        from opensysml.capabilities import CAPABILITY_UNDETERMINED_VALUE
        from opensysml.values import UNSET, Undetermined

        assert self.conn.server_info().has(CAPABILITY_UNDETERMINED_VALUE)

        src = '''
        package P {
            private import ScalarValues::*;
            part def D;
            attribute u;
            part gear[1..*] : D;
        }
        '''
        model = self.conn.load_from_content(src)

        got = self.conn.eval("P::u + 5", model.hash)
        assert isinstance(got, Undetermined)
        assert got is not UNSET
        assert got.reason == "P::u has no value in the model"
        assert (got.count_lower, got.count_upper) == ("1", "1")
        assert str(got) == "<undetermined>"

        open_count = self.conn.eval("P::gear", model.hash)
        assert isinstance(open_count, Undetermined)
        assert (open_count.count_lower, open_count.count_upper) == ("1", "*")

        assert self.conn.eval("(P::u > 3) and false", model.hash) is False

    def test_symbol_attributes_and_parts(self):
        """Symbol filtering works against the kinds the service really emits."""
        src = '''
        package Demo {
            part def Engine {
                attribute power = 300.0;
            }
            part def Vehicle {
                attribute mass = 1500.0;
                part engine : Engine;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        vehicle = model.find("Vehicle")
        assert vehicle is not None
        assert [a.name for a in vehicle.attributes()] == ["mass"]
        assert [p.name for p in vehicle.parts()] == ["engine"]
        assert vehicle.get_attr("mass").name == "mass"

    def test_eval_invalid_expression_raises(self):
        """Test that invalid expression raises ExecutionError."""
        src = 'package Test { }'
        model = self.conn.load_from_content(src)
        
        with pytest.raises(ExecutionError):
            self.conn.eval("invalid syntax (((", model.hash)
    
    def test_instantiate_nonexistent_symbol_raises(self):
        """Test that instantiating missing symbol raises ExecutionError."""
        src = 'package Test { }'
        model = self.conn.load_from_content(src)
        
        with pytest.raises(ExecutionError, match="not found"):
            self.conn.instantiate("Test::DoesNotExist", model.hash)
    
    def test_load_from_content_with_syntax_error(self):
        """Test that load_from_content returns diagnostics for invalid syntax."""
        src = 'package Test { invalid syntax ((( }'
        model = self.conn.load_from_content(src)
        assert len(model.diagnostics) > 0

    def test_execute_action_binds_inputs(self):
        """Supplied inputs must flow into the action and affect its outputs.

        The action seeds attribute `result` (default 0) then adds 5. Passing
        result=10 must yield 15, proving inputs are not discarded server-side.
        """
        src = '''
        package Test {
            action addFive {
                attribute result : Integer = 0;
                first start;
                action inner {
                    assign result := result + 5;
                }
                done;
                succession first start then inner;
                succession first inner then done;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        # Baseline: default 0 + 5 = 5.
        base = self.conn.execute_action("Test::addFive", model.hash)
        assert base.get("result") == 5

        # With input result=10 -> 10 + 5 = 15.
        out = self.conn.execute_action(
            "Test::addFive", model.hash, inputs={"result": 10}
        )
        assert out.get("result") == 15

    def test_execute_state_returns_real_trace(self):
        """states_visited must reflect the actual states, not a placeholder."""
        src = '''
        package Test {
            state Machine {
                entry; then init;
                state init;
                state Running;

                succession first init then Running;
                succession first Running then done;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        result = self.conn.execute_state("Test::Machine", model.hash)
        assert result["states_visited"] == ["init", "Running", "done"]

    def test_execute_state_returns_requested_event_trace(self):
        source = '''
        package Test {
            state Machine {
                entry; then init;
                state init;
                succession first init then done;
            }
        }
        '''
        model = self.conn.load_from_content(source)

        result = model.execute_state("Test::Machine", trace=True)

        assert [event.kind for event in result["trace"]]
        assert result["trace"][0].kind == "entry"
        assert result["trace"][0].state == "init"
        assert result["trace_dropped"] == 0

    def test_the_model_answers_the_hash_taking_calls_itself(self):
        """Every call taking a model_hash is reachable on the model it is about.

        A script that loaded a model has no reason to carry its hash back to the
        connection, so the model-level call must answer the same.
        """
        src = '''
        package Test {
            part def SimplePart {
                attribute mass : Integer = 100;
            }
            action addFive {
                attribute result : Integer = 0;
                first start;
                action inner {
                    assign result := result + 5;
                }
                done;
                succession first start then inner;
                succession first inner then done;
            }
            state Machine {
                entry; then init;
                state init;
                state Running;

                succession first init then Running;
                succession first Running then done;
            }
        }
        '''
        model = self.conn.load_from_content(src)

        assert model.instantiate("Test::SimplePart").mass == 100
        assert model.execute_action("Test::addFive") == self.conn.execute_action(
            "Test::addFive", model.hash
        )
        assert model.execute_action("Test::addFive", inputs={"result": 10})[
            "result"
        ] == 15
        assert model.execute_state("Test::Machine") == self.conn.execute_state(
            "Test::Machine", model.hash
        )
