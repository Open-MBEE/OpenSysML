"""Tests for element transactions: the request a check and a commit send, the
report built from the answer, and the refusal raised."""

from unittest.mock import Mock, patch

import pytest

from opensysml.capabilities import CAPABILITY_EDIT_DOCUMENTS, CAPABILITY_ELEMENT_EDITS, MissingCapabilityError
from opensysml.connection import Connection
from opensysml.elementedit import CreatedElement, ElementEdit, ElementId
from opensysml.errors import DeleteReferencedError, Referrer
from opensysml.proto import sysml_pb2


def make_connection(stub, capabilities=(CAPABILITY_ELEMENT_EDITS, CAPABILITY_EDIT_DOCUMENTS)):
    stub.GetServerInfo.return_value = sysml_pb2.ServerInfoResponse(
        version="test", capabilities=list(capabilities)
    )
    with patch("grpc.insecure_channel"), \
            patch("opensysml.proto.sysml_pb2_grpc.SysMLServiceStub", return_value=stub):
        return Connection(auto_start=False)


def collected(connection):
    edit = ElementEdit(connection, "h1")
    edit.set("Demo::Vehicle::mass", "value", "2.5")
    seat = edit.create("Demo::Vehicle", "part", name="seat")
    edit.set(seat, "documentation", "where the driver sits")
    edit.remove(ElementId("e-engine"))
    return edit


def test_check_sends_the_changes_in_order_and_keeps_them():
    stub = Mock()
    stub.EditElements.return_value = sysml_pb2.EditElementsResponse(
        created=[sysml_pb2.CreatedElement(element_id="e-seat", qualified_name="Demo::Vehicle::seat")],
        removed=["e-engine"],
    )
    edit = collected(make_connection(stub))

    report = edit.check()

    request = stub.EditElements.call_args.args[0]
    assert request.model_hash == "h1" and request.check and request.accept_documents
    assert [c.WhichOneof("change") for c in request.changes] == ["set", "create", "set", "remove"]
    assert request.changes[0].set.element.qualified_name == "Demo::Vehicle::mass"
    create = request.changes[1].create
    assert create.owner.qualified_name == "Demo::Vehicle" and create.member.kind == "part"
    assert request.changes[2].set.element.created == create.handle
    assert request.changes[3].remove.element.element_id == "e-engine"
    assert report.created == [CreatedElement(id="e-seat", qualified_name="Demo::Vehicle::seat")]
    assert report.removed == ["e-engine"] and report.model_hash == "" and report.documents == []
    assert len(edit) == 4


def test_commit_moves_the_edit_to_the_committed_model_and_empties_it():
    stub = Mock()
    stub.EditElements.return_value = sysml_pb2.EditElementsResponse(
        text_edits=[sysml_pb2.AppliedEdit(operation_index=0, target="Demo::Vehicle::mass", old_text="1.0",
                                          new_text="2.5", document="model.sysml")],
        documents=[sysml_pb2.EditedDocument(name="model.sysml", content="package Demo { }")],
        model_hash="h2",
    )
    edit = collected(make_connection(stub))

    report = edit.commit()

    assert not stub.EditElements.call_args.args[0].check
    assert report.model_hash == "h2" and report.documents[0].content == "package Demo { }"
    assert report.text_edits[0].new_text == "2.5"
    assert edit.model_hash == "h2" and len(edit) == 0


def test_refusal_raises_the_typed_error_and_keeps_the_changes_until_abort():
    stub = Mock()
    stub.EditElements.return_value = sysml_pb2.EditElementsResponse(
        error="Demo::Vehicle is referenced",
        failure=sysml_pb2.EDIT_FAILURE_DELETE_REFERENCED,
        change_index=3,
        referrers=[sysml_pb2.Referrer(name="Demo::car", document="model.sysml")],
    )
    edit = collected(make_connection(stub))

    with pytest.raises(DeleteReferencedError) as refused:
        edit.commit()

    assert refused.value.change_index == 3
    assert refused.value.referrers == [Referrer(name="Demo::car", document="model.sysml")]
    assert edit.model_hash == "h1" and len(edit) == 4
    edit.abort()
    assert len(edit) == 0


def test_a_root_element_names_its_document_and_an_owner_may_choose_one():
    edit = ElementEdit(make_connection(Mock()), "h1")
    edit.create(None, "package", name="Extra", document="")
    edit.create("Demo", "part", name="x", document="a.sysml")
    with pytest.raises(ValueError):
        edit.create(None, "part", name="x")
    with pytest.raises(TypeError):
        edit.remove(7)
    assert len(edit) == 2
    chosen = edit._changes[1].create
    assert (chosen.owner.qualified_name, chosen.document) == ("Demo", "a.sysml")


def test_a_service_without_the_capability_is_not_called():
    stub = Mock()
    edit = collected(make_connection(stub, capabilities=(CAPABILITY_EDIT_DOCUMENTS,)))
    with pytest.raises(MissingCapabilityError):
        edit.check()
    stub.EditElements.assert_not_called()
