"""Tests for the facts a declaration writes of itself on ``Symbol``, and the
reads the service derives only when the fetch names them."""

from unittest.mock import Mock, patch

import pytest

from opensysml import Connection
from opensysml.capabilities import (
    CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
    CAPABILITY_SYMBOL_DERIVED_READS,
    MissingCapabilityError,
)
from opensysml.proto import sysml_pb2
from opensysml.symbol import Symbol
from opensysml.typefacts import TypeRef


@pytest.fixture
def connect():
    """A connection to a stubbed service announcing the given capabilities, with its stub."""
    with patch('grpc.insecure_channel'):
        stub = Mock()
        stub.GetSymbol.return_value = sysml_pb2.SymbolResponse(symbol=sysml_pb2.SymbolInfo(id="P::A"))

        def connection(capabilities):
            stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(
                version="v1.0.0", capabilities=sorted(capabilities),
            )
            return Connection(auto_start=False), stub

        with patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub', return_value=stub):
            yield connection


class TestWrittenFacts:
    def test_reads_what_the_declaration_writes(self):
        info = sysml_pb2.SymbolInfo(
            id="P::D::mass", name="mass", kind="attributeUsage", short_name="m", owner_id="P::D",
            metaclass="AttributeUsage", is_composite=False, is_reference=True, is_end=False,
            value=sysml_pb2.FeatureValueInfo(is_default=True, expression_id="P__D__mass_pvalue"),
            documentation=[sysml_pb2.AnnotationInfo(id="P::D::mass::@0", body="the mass ", locale="en_US")],
        )
        symbol = Symbol(info, None, "h")

        assert (symbol.short_name, symbol.owner_id, symbol.metaclass) == ("m", "P::D", "AttributeUsage")
        assert symbol.is_individual is None
        assert (symbol.is_composite, symbol.is_reference, symbol.is_end) == (False, True, False)
        assert symbol.value.is_default
        assert symbol.value.expression_id == "P__D__mass_pvalue"
        assert [(d.body, d.locale) for d in symbol.documentation] == [("the mass ", "en_US")]
        assert symbol.comments == []
        assert symbol.textual_representations == []
        assert symbol.annotated_element_ids is None

    def test_tells_an_unwritten_value_and_an_empty_annotation_apart(self):
        plain = Symbol(sysml_pb2.SymbolInfo(id="P::D::x", kind="attributeUsage"), None, "h")
        comment = Symbol(sysml_pb2.SymbolInfo(id="P::c", kind="comment", annotating=True), None, "h")

        assert plain.value is None
        assert comment.annotated_element_ids == []

    def test_decodes_the_derived_reads_of_the_fetch(self):
        info = sysml_pb2.SymbolInfo(
            id="P::Sub",
            properties=[sysml_pb2.ElementProperty(
                name="isAbstract", defining_class="Type",
                values=[sysml_pb2.ElementPropertyValue(bool_value=False)],
            )],
            all_supertypes=[sysml_pb2.TypeRef(id="P::D", kind="partDef")],
        )
        symbol = Symbol(info, None, "h")

        assert [(p.name, p.values) for p in symbol.derived_properties] == [("isAbstract", [False])]
        assert symbol.all_supertypes == [TypeRef(id="P::D", kind="partDef")]


class TestDerivedReadRequests:
    def test_names_the_properties_in_the_request(self, connect):
        connection, stub = connect({CAPABILITY_SYMBOL_DERIVED_READS, CAPABILITY_ELEMENT_PROPERTIES_IMPLIED})

        connection.get_symbol("h", id="P::A", properties=["sourceFeature"], include_implied=True, all_supertypes=True)

        request = stub.GetSymbol.call_args.args[0]
        assert list(request.properties) == ["sourceFeature"]
        assert request.include_implied
        assert request.all_supertypes

    def test_asks_for_nothing_derived_by_default(self, connect):
        connection, stub = connect(set())

        connection.get_symbol("h", id="P::A")

        request = stub.GetSymbol.call_args.args[0]
        assert not request.properties
        assert not request.all_supertypes

    @pytest.mark.parametrize("asked", [{"properties": ["sourceFeature"]}, {"all_supertypes": True}])
    def test_refuses_a_derived_read_the_service_would_ignore(self, connect, asked):
        connection, stub = connect(set())

        with pytest.raises(MissingCapabilityError):
            connection.get_symbol("h", id="P::A", **asked)
        stub.GetSymbol.assert_not_called()

    def test_refuses_implied_properties_without_the_capability(self, connect):
        connection, stub = connect({CAPABILITY_SYMBOL_DERIVED_READS})

        with pytest.raises(MissingCapabilityError):
            connection.get_symbol("h", id="P::A", properties=["owner"], include_implied=True)

    def test_reports_the_documents_the_properties_were_derived_without(self, connect):
        connection, stub = connect({CAPABILITY_SYMBOL_DERIVED_READS})
        stub.GetSymbol.return_value = sysml_pb2.SymbolResponse(
            symbol=sysml_pb2.SymbolInfo(id="P::A"),
            excluded_documents=[sysml_pb2.ExcludedDocument(document="b.sysml", error="unreadable")],
        )
        excluded = []
        connection.get_symbol("h", name="P::A", properties=["ownedMember"], excluded_documents=excluded)
        assert [(d.document, d.error) for d in excluded] == [("b.sysml", "unreadable")]
