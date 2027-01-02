"""Invoking metamodel operations: encoding arguments, decoding results, the
capability gate, the model and symbol entry points, and the real service."""

from unittest.mock import Mock, patch

import pytest

from opensysml import CAPABILITY_ELEMENT_OPERATIONS, Connection, ElementIdentity, OperationResult
from opensysml.capabilities import MissingCapabilityError, ServerInfo
from opensysml.element_operations import Operations, operation_arguments, operation_result_of
from opensysml.errors import ConversionError, SymbolNotFoundError
from opensysml.proto import sysml_pb2

from tests.service_gate import skip_or_fail_without_service


def _response(**result):
    return sysml_pb2.InvokeElementOperationResponse(
        element=sysml_pb2.ElementRef(id="EO__Leaf", qualified_name="EO::Leaf", metaclass="PartDefinition"),
        result=sysml_pb2.ElementOperationResult(**result),
    )


def _connection(stub, capabilities=(CAPABILITY_ELEMENT_OPERATIONS,)):
    with patch("grpc.insecure_channel"), patch(
        "opensysml.proto.sysml_pb2_grpc.SysMLServiceStub", return_value=stub
    ):
        conn = Connection(auto_start=False)
    conn.server_info = Mock(return_value=ServerInfo(
        version="v0.13.0", capabilities=frozenset(capabilities), answered=True, origin="sysml-grpc",
    ))
    return conn


def test_arguments_encode_by_kind_and_leave_none_out():
    encoded = operation_arguments({
        "supertype": ElementIdentity("EO__Base", "EO::Base", "PartDefinition"),
        "excludedTypes": ["EO::Mid", ElementIdentity("EO__Base", "EO::Base", "PartDefinition")],
        "excludeImplied": True,
        "lower": 2,
        "visibility": "public",
        "type": None,
    })
    by_name = {a.name: list(a.values) for a in encoded}
    assert set(by_name) == {"supertype", "excludedTypes", "excludeImplied", "lower", "visibility"}
    assert by_name["supertype"][0].element.id == "EO__Base"
    assert by_name["excludedTypes"][0].string_value == "EO::Mid"
    assert by_name["excludedTypes"][1].element.id == "EO__Base"
    assert by_name["excludeImplied"][0].WhichOneof("value") == "bool_value"
    assert by_name["lower"][0].int_value == 2
    assert by_name["visibility"][0].string_value == "public"
    with pytest.raises(TypeError, match="not object"):
        operation_arguments({"supertype": object()})


def test_a_result_decodes_its_values():
    result = operation_result_of(_response(
        name="allSupertypes", defining_class="Type", many=True,
        values=[sysml_pb2.ElementPropertyValue(element=sysml_pb2.ElementRef(
            id="EO__Base", qualified_name="EO::Base", metaclass="PartDefinition"))],
    ))
    assert isinstance(result, OperationResult)
    assert result.supported and result.many and result.defining_class == "Type"
    assert [str(e) for e in result.elements] == ["EO::Base"]
    assert str(result.element) == "EO::Leaf"
    refused = operation_result_of(_response(name="evaluate", unsupported="not evaluated"))
    assert not refused.supported and refused.value is None


def test_the_connection_sends_the_operation_and_requires_the_capability():
    stub = Mock()
    stub.InvokeElementOperation.return_value = _response(
        name="specializes", defining_class="Type", values=[sysml_pb2.ElementPropertyValue(bool_value=True)])
    conn = _connection(stub)
    result = conn.invoke_element_operation("hash1", "specializes", "EO::Leaf", {"supertype": "EO::Base"})
    request = stub.InvokeElementOperation.call_args[0][0]
    assert (request.model_hash, request.element_id, request.operation) == ("hash1", "EO::Leaf", "specializes")
    assert request.arguments[0].name == "supertype"
    assert result.value is True

    with pytest.raises(MissingCapabilityError):
        _connection(Mock(), capabilities=()).invoke_element_operation("hash1", "specializes", "EO::Leaf")
    with pytest.raises(ValueError, match="exactly one"):
        conn.invoke_element_operation("hash1", "specializes", "EO::Leaf", id="EO__Leaf")


def test_an_in_band_error_raises():
    stub = Mock()
    stub.InvokeElementOperation.return_value = sysml_pb2.InvokeElementOperationResponse(error="element not found: EO::Nope")
    with pytest.raises(SymbolNotFoundError):
        _connection(stub).invoke_element_operation("hash1", "allSupertypes", "EO::Nope")
    stub.InvokeElementOperation.return_value = sysml_pb2.InvokeElementOperationResponse(
        error="argument supertype: element not found: EO::Nope")
    with pytest.raises(ConversionError, match="argument supertype"):
        _connection(stub).invoke_element_operation("hash1", "specializes", "EO::Leaf", {"supertype": "EO::Nope"})


def test_operations_are_callable_under_their_specification_names():
    calls = []
    operations = Operations(
        lambda operation, arguments, /, **keywords: calls.append((operation, arguments, keywords)) or "answer")
    assert operations.inheritedMemberships(excludeImplied=True) == "answer"
    assert operations.resolveVisible({"name": "Leaf"}) == "answer"
    assert operations.namesOf(element="EO::Leaf", arguments=1) == "answer"
    assert calls == [
        ("inheritedMemberships", None, {"excludeImplied": True}),
        ("resolveVisible", {"name": "Leaf"}, {}),
        ("namesOf", None, {"element": "EO::Leaf", "arguments": 1}),
    ]
    with pytest.raises(AttributeError):
        operations._private


#: The operations with a parameter the specification names as a keyword of
#: Model.invoke_operation names the element, each with the element it is invoked on.
COLLIDING_OPERATIONS = [
    ("resolveLocal", "EO", {"name": "Leaf"}),
    ("resolveVisible", "EO", {"name": "Leaf"}),
    ("namesOf", "EO", {"element": "EO::Leaf"}),
    ("includeAsMember", "EO", {"element": "EO::Leaf"}),
    ("includeAsExposed", "EO::overview", {"element": "EO::Leaf"}),
]


def _model(conn):
    from opensysml.model import Model

    return Model(sysml_pb2.ParseFileResponse(model_hash="hash1"), conn)


@pytest.mark.parametrize("operation,element,arguments", COLLIDING_OPERATIONS)
def test_the_model_and_symbol_send_what_the_connection_sends(operation, element, arguments):
    from opensysml.symbol import Symbol

    def sent(invoke):
        stub = Mock()
        stub.InvokeElementOperation.return_value = _response(name=operation)
        invoke(_connection(stub))
        return stub.InvokeElementOperation.call_args[0][0]

    def symbol(conn):
        return Symbol(sysml_pb2.SymbolInfo(id="EO__Leaf"), conn, "hash1")

    direct = sent(lambda conn: conn.invoke_element_operation("hash1", operation, element, arguments))
    assert [a.name for a in direct.arguments] == list(arguments)
    assert sent(lambda conn: _model(conn).invoke_operation(operation, element, arguments)) == direct
    by_name = sent(lambda conn: _model(conn).invoke_operation(operation, arguments=arguments, name=element))
    assert (by_name.element_id, list(by_name.arguments)) == (element, list(direct.arguments))
    for invoke in (
        lambda conn: symbol(conn).invoke(operation, arguments),
        lambda conn: symbol(conn).invoke(operation, **arguments),
        lambda conn: getattr(symbol(conn).operations, operation)(**arguments),
    ):
        request = sent(invoke)
        assert (request.element_id, list(request.arguments)) == ("EO__Leaf", list(direct.arguments))


def test_an_argument_given_twice_is_refused():
    with pytest.raises(TypeError, match="both in arguments and as a keyword: supertype"):
        _model(Mock()).invoke_operation("specializes", "EO::Leaf", {"supertype": "EO::Base"}, supertype="EO::Mid")


OPERATIONS_MODEL = """
package EO {
    part def Base { attribute mass : ScalarValues::Real; }
    part def Mid :> Base { attribute redefines mass; in attribute cmd : ScalarValues::Integer; }
    part def Leaf :> Mid;
    action def Drive { action step1; }
    view overview;
}
"""


@pytest.mark.integration
class TestElementOperationsAgainstTheService:
    """What the real service answers for a real model."""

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
        self.model = self.conn.load_from_content(OPERATIONS_MODEL)

    def teardown_method(self):
        conn = self.__dict__.get("conn")
        if conn is not None:
            conn.close()

    def test_the_service_advertises_element_operations(self):
        assert self.conn.server_info().has(CAPABILITY_ELEMENT_OPERATIONS)

    def test_type_operations_answer_by_specification_name(self):
        assert self.model.invoke_operation("specializes", "EO::Leaf", supertype="EO::Base").value is True
        assert self.model.invoke_operation("specializes", "EO::Base", supertype="EO::Leaf").value is False
        supertypes = self.model.invoke_operation("supertypes", name="EO::Leaf", excludeImplied=True)
        assert [str(t) for t in supertypes.elements] == ["EO::Mid"]
        assert self.model.invoke_operation("directionOf", "EO::Leaf", feature="EO::Mid::cmd").value == "in"
        assert self.model.invoke_operation("specializesFromLibrary", "EO::Leaf", libraryTypeName="Parts::Part").value is True

    def test_a_symbol_invokes_its_operations_and_feeds_results_back(self):
        leaf = self.model.get("EO::Leaf")
        everything = leaf.operations.allSupertypes()
        assert [str(t) for t in everything.elements][:3] == ["EO::Leaf", "EO::Mid", "EO::Base"]
        base = everything.elements[2]
        assert leaf.operations.specializes(supertype=base).value is True
        inherited = leaf.invoke("inheritedMemberships", excludedTypes=[base], excludeImplied=True)
        members = [
            str(self.model.element_properties(m.id, "memberElement")["memberElement"].value)
            for m in inherited.elements
        ]
        assert sorted(members) == ["EO::Mid::cmd", "EO::Mid::mass"]
        assert self.model.get("EO::Drive::step1").operations.isSubactionUsage().value is True

    @pytest.mark.parametrize("operation,element,arguments", COLLIDING_OPERATIONS)
    def test_the_model_answers_what_the_connection_answers(self, operation, element, arguments):
        direct = self.conn.invoke_element_operation(self.model.hash, operation, element, arguments)
        assert direct.supported and direct.values
        assert self.model.invoke_operation(operation, element, arguments) == direct
        assert self.model.invoke_operation(operation, arguments=arguments, name=element) == direct
        symbol = self.model.get(element)
        assert symbol.invoke(operation, arguments) == direct
        assert getattr(symbol.operations, operation)(**arguments) == direct

    def test_the_colliding_operations_answer_by_specification_name(self):
        assert str(self.model.invoke_operation("resolveVisible", "EO", {"name": "Leaf"}).value) != ""
        assert self.model.invoke_operation("namesOf", "EO", {"element": "EO::Leaf"}).values == ["Leaf"]
        assert self.model.invoke_operation("includeAsMember", "EO", {"element": "EO::Leaf"}).value is True

    def test_a_missing_element_raises_as_the_connection_does(self):
        for invoke in (
            lambda: self.conn.invoke_element_operation(self.model.hash, "namesOf", "EO::Nope", {"element": "EO::Leaf"}),
            lambda: self.model.invoke_operation("namesOf", "EO::Nope", {"element": "EO::Leaf"}),
        ):
            with pytest.raises(SymbolNotFoundError):
                invoke()

    def test_what_has_no_answer_says_why(self):
        undeclared = self.model.invoke_operation("isSubactionUsage", "EO::Leaf")
        assert not undeclared.supported
        assert "declares no operation isSubactionUsage" in undeclared.unsupported
        missing = self.model.invoke_operation("supertypes", "EO::Leaf")
        assert "excludeImplied (Boolean) is required" in missing.unsupported
        with pytest.raises(SymbolNotFoundError):
            self.model.invoke_operation("allSupertypes", "EO::Nope")
