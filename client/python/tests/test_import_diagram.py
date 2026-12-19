"""Tests for the draw.io import: the request sent, the result built from the
answer, and the capability the client requires first."""

from unittest.mock import Mock, patch

import pytest

from opensysml.capabilities import (
    CAPABILITY_IMPORT_DIAGRAM,
    CAPABILITY_IMPORT_DIAGRAM_STRUCTURE,
    MissingCapabilityError,
)
from opensysml.connection import Connection
from opensysml.errors import ExecutionError
from opensysml.importcompare import DiagramImportResult
from opensysml.model import Model
from opensysml.proto import sysml_pb2


def make_connection(stub, capabilities=(CAPABILITY_IMPORT_DIAGRAM,)):
    stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(
        version="test", capabilities=list(capabilities)
    )
    with patch("grpc.insecure_channel"), \
            patch("opensysml.proto.sysml_pb2_grpc.SysMLServiceStub", return_value=stub):
        return Connection(auto_start=False)


def diagram_response():
    return sysml_pb2.ImportDiagramResponse(
        view="PlantViews::loopView",
        edits=[
            sysml_pb2.DiagramEdit(kind="Layout", target="Plant::Loop::pump", cell="n1",
                                  label="metadata DiagramLayout::Layout about Plant::Loop::pump { x = 66; }"),
            sysml_pb2.DiagramEdit(kind="Rename", target="Plant::Loop::tank", new_name="vessel", cell="n2"),
        ],
        unmatched=["Plant::Loop::valve"], unknown=["n9"], deleted=["Plant::Loop::drain"],
        notices=['Plant::Loop::pump: not renamed to "tank"'],
        content="package Plant;\n",
        documents=[sysml_pb2.EditedDocument(name="plant.sysml", content="package Plant;\n")],
        model_hash="h2",
    )


def test_import_diagram_sends_the_file_and_builds_the_result():
    stub = Mock()
    stub.ImportDiagram.return_value = diagram_response()
    conn = make_connection(stub)
    result = conn.import_diagram("h", "<mxfile/>")
    request = stub.ImportDiagram.call_args[0][0]
    assert (request.model_hash, request.content, request.view) == ("h", "<mxfile/>", "")
    assert not request.inline
    assert not request.dry_run
    assert not request.accept_documents
    assert not request.structure
    assert isinstance(result, DiagramImportResult)
    assert result.view == "PlantViews::loopView"
    assert [(e.kind, e.target, e.new_name, e.cell) for e in result.edits] == [
        ("Layout", "Plant::Loop::pump", "", "n1"),
        ("Rename", "Plant::Loop::tank", "vessel", "n2"),
    ]
    assert result.edits[0].label.startswith("metadata DiagramLayout::Layout")
    assert result.unmatched == ["Plant::Loop::valve"]
    assert result.unknown == ["n9"]
    assert result.deleted == ["Plant::Loop::drain"]
    assert result.notices == ['Plant::Loop::pump: not renamed to "tank"']
    assert result.content == "package Plant;\n"
    assert [(d.name, d.content) for d in result.documents] == [("plant.sysml", "package Plant;\n")]
    assert result.model_hash == "h2"


def test_import_diagram_sends_every_option():
    stub = Mock()
    stub.ImportDiagram.return_value = sysml_pb2.ImportDiagramResponse(view="V::v")
    conn = make_connection(stub, (CAPABILITY_IMPORT_DIAGRAM, CAPABILITY_IMPORT_DIAGRAM_STRUCTURE))
    result = conn.import_diagram("h", "<mxfile/>", view="V::v", inline=True, dry_run=True, accept_documents=True,
                                 structure=True)
    request = stub.ImportDiagram.call_args[0][0]
    assert request.view == "V::v"
    assert request.inline
    assert request.dry_run
    assert request.accept_documents
    assert request.structure
    assert result.edits == []
    assert result.model_hash == ""


def test_import_diagram_refusal_raises_with_its_diagnostics():
    stub = Mock()
    stub.ImportDiagram.return_value = sysml_pb2.ImportDiagramResponse(
        error="the edits were refused",
        diagnostics=[sysml_pb2.Diagnostic(message="refused here")],
    )
    conn = make_connection(stub)
    with pytest.raises(ExecutionError, match="the edits were refused") as raised:
        conn.import_diagram("h", "<mxfile/>")
    assert [d.message for d in raised.value.diagnostics] == ["refused here"]


def test_import_diagram_requires_the_capability():
    stub = Mock()
    conn = make_connection(stub, ())
    with pytest.raises(MissingCapabilityError, match=CAPABILITY_IMPORT_DIAGRAM):
        conn.import_diagram("h", "<mxfile/>")
    stub.ImportDiagram.assert_not_called()


def test_import_diagram_structure_requires_its_own_capability():
    stub = Mock()
    conn = make_connection(stub)
    with pytest.raises(MissingCapabilityError, match=CAPABILITY_IMPORT_DIAGRAM_STRUCTURE):
        conn.import_diagram("h", "<mxfile/>", structure=True)
    stub.ImportDiagram.assert_not_called()


def test_import_diagram_builds_the_authoring_edits():
    stub = Mock()
    stub.ImportDiagram.return_value = sysml_pb2.ImportDiagramResponse(
        view="PlantViews::loopView", model_hash="h2",
        edits=[sysml_pb2.DiagramEdit(kind="add", target="add part valve to Plant::Loop", cell="u1"),
               sysml_pb2.DiagramEdit(kind="delete", target="delete Plant::Loop::supply", cell="e0")],
    )
    conn = make_connection(stub, (CAPABILITY_IMPORT_DIAGRAM, CAPABILITY_IMPORT_DIAGRAM_STRUCTURE))
    result = conn.import_diagram("h", "<mxfile/>", structure=True)
    assert [(e.kind, e.target, e.cell) for e in result.edits] == [
        ("add", "add part valve to Plant::Loop", "u1"),
        ("delete", "delete Plant::Loop::supply", "e0"),
    ]


def test_model_import_diagram_passes_its_hash_and_options():
    client = Mock()
    model = Model.__new__(Model)
    model._client = client
    model._hash = "h"
    model.import_diagram("<mxfile/>", view="V::v", dry_run=True)
    client.import_diagram.assert_called_once_with("h", "<mxfile/>", view="V::v", inline=False, dry_run=True,
                                                  accept_documents=False, structure=False)
