"""Tests for writing a model back out through the service.

Two layers. Against a fake service, the client's own behavior: the capability
gate, how a request is shaped, and how a reported failure becomes an exception.
Against the real ``sysml-grpc`` binary, the round trip itself — notation back to
notation, and a trip through RDF Turtle — which is the part a mock cannot tell
you anything about.
"""

import json
import os
import re
import subprocess
import time
import warnings
from concurrent import futures

import grpc
import pytest

import opensysml
from opensysml.capabilities import (
    CAPABILITY_CONVERT,
    CAPABILITY_CONVERT_CHECK_DIAGNOSTICS,
    CAPABILITY_CONVERT_COMPACT,
    CAPABILITY_CONVERT_INHERITED_MEMBERS,
    CAPABILITY_CONVERT_LIBRARY_STUBS,
    CAPABILITY_CONVERT_PROJECTION,
    MissingCapabilityError,
)
from opensysml.connection import Connection
from opensysml.conversion import (
    FORMAT_API_JSON,
    FORMAT_SYSML,
    FORMAT_TURTLE,
    ID_FORM_QUALIFIED,
    ID_FORM_UUID,
    ExperimentalFeatureWarning,
    LibraryReference,
    Projection,
    format_of_path,
    is_experimental,
)
from opensysml.errors import ConversionError, InvalidRequestError, ModelNotFoundError
from opensysml.proto import sysml_pb2, sysml_pb2_grpc

MODEL = """package Demo {
    // a comment, which notation keeps and RDF does not
    part def Engine {
        attribute power : Real = 300.0;
    }
}
"""

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))
# A local build, or the copy opensysml installs; CI publishes the binary as an
# artifact, which does not carry the executable bit into the repo's bin.
GRPC_BINARIES = (
    os.path.join(REPO_ROOT, "bin", "sysml-grpc"),
    os.path.join(os.path.expanduser("~"), ".opensysml", "bin", "sysml-grpc"),
)


class FakeService(sysml_pb2_grpc.SysMLServiceServicer):
    """A sysml-grpc whose Convert records the request and answers as told."""

    def __init__(self, capabilities=(CAPABILITY_CONVERT,), error="", diagnostics=0,
                 experimental_notice="", refuse=False,
                 stability=sysml_pb2.STABILITY_STATUS_UNSPECIFIED):
        self._capabilities = list(capabilities)
        self._error = error
        self._diagnostics = diagnostics
        self._experimental_notice = experimental_notice
        self._refuse = refuse
        self._stability = stability
        self.requests = []

    def GetServerInfo(self, request, context):
        return sysml_pb2.ServerInfoResponse(
            version="fake", capabilities=self._capabilities
        )

    def GetDiagnostics(self, request, context):
        # The client's health probe reads NOT_FOUND for an unknown hash as "up".
        context.abort(grpc.StatusCode.NOT_FOUND, "model not found")

    def ParseFile(self, request, context):
        root = sysml_pb2.SymbolInfo(id="Demo", name="Demo", kind="Package")
        return sysml_pb2.ParseFileResponse(model_hash="fake-hash", root=root)

    def Convert(self, request, context):
        self.requests.append(request)
        if self._refuse:
            context.abort(
                grpc.StatusCode.UNIMPLEMENTED,
                "capability 'convert' is unavailable",
            )
        diagnostics = [
            sysml_pb2.Diagnostic(
                severity="error",
                message=f"syntax error {i}",
                span=sysml_pb2.Span(file="<content>", start_line=1),
            )
            for i in range(self._diagnostics)
        ]
        return sysml_pb2.ConvertResponse(
            content="" if self._error else "converted",
            from_format=request.from_format or "sysml",
            to_format=request.to_format,
            error=self._error,
            diagnostics=diagnostics,
            experimental=bool(self._experimental_notice),
            experimental_notice=self._experimental_notice,
            stability=self._stability,
        )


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


@pytest.fixture
def no_default_connection(monkeypatch):
    """The module-level API starts from no cached connection and leaves none behind."""
    monkeypatch.setattr(opensysml, "_default_connection", None)
    monkeypatch.setattr(opensysml, "_default_connection_params", None)
    yield
    if opensysml._default_connection is not None:
        opensysml._default_connection.close()


def test_format_of_path_infers_and_refuses():
    """A file name names the format, or the caller is told to say it."""
    assert format_of_path("model.sysml") == FORMAT_SYSML
    assert format_of_path("model.KerML") == FORMAT_SYSML
    assert format_of_path("model.ttl") == FORMAT_TURTLE
    assert format_of_path("model.turtle") == FORMAT_TURTLE
    assert format_of_path("model.json") == FORMAT_API_JSON
    with pytest.raises(ValueError, match="cannot tell the format"):
        format_of_path("model.bak")


def test_is_experimental_names_the_rdf_mapping():
    """Either side being RDF, or v1 XMI input, makes a conversion experimental."""
    assert is_experimental(FORMAT_SYSML, FORMAT_TURTLE)
    assert is_experimental(FORMAT_TURTLE, FORMAT_SYSML)
    assert is_experimental("turtle", "rdf")
    assert is_experimental(FORMAT_API_JSON, FORMAT_SYSML)
    assert is_experimental(FORMAT_SYSML, "json")
    assert is_experimental("xmi", FORMAT_SYSML)
    assert is_experimental("uml", FORMAT_TURTLE)
    assert is_experimental("mdzip", FORMAT_TURTLE)
    assert not is_experimental(FORMAT_SYSML, FORMAT_SYSML)


def test_rdf_conversion_warns_and_says_so_on_the_result(fake_service):
    """An RDF conversion warns, and carries the status a caller can read."""
    port, _ = fake_service(experimental_notice="RDF conversion is experimental: only structure")
    with Connection(port=port, auto_start=False) as conn:
        with pytest.warns(ExperimentalFeatureWarning, match="only structure"):
            result = conn.convert("ttl", content=MODEL, from_format="sysml")
    assert result.experimental is True
    assert result.experimental_notice == "RDF conversion is experimental: only structure"


def test_rdf_conversion_is_experimental_even_against_an_older_service(fake_service):
    """The mapping's status is the mapping's, so a silent service is read from
    the formats it reports rather than taken as stable."""
    port, _ = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        with pytest.warns(ExperimentalFeatureWarning, match="rdf-mapping.md"):
            result = conn.convert("ttl", content=MODEL, from_format="sysml")
    assert result.experimental is True


def test_a_stated_stable_status_overrides_the_formats(fake_service):
    """A service that says the conversion is stable is believed, whatever the
    formats are: the status is the service's to state, not the client's to infer."""
    port, _ = fake_service(stability=sysml_pb2.STABILITY_STATUS_STABLE)
    with warnings.catch_warnings():
        warnings.simplefilter("error", ExperimentalFeatureWarning)
        with Connection(port=port, auto_start=False) as conn:
            result = conn.convert("ttl", content=MODEL, from_format="sysml")
    assert result.experimental is False
    assert result.experimental_notice == ""


def test_a_stated_experimental_status_warns_whatever_the_formats(fake_service):
    """A stated experimental status is warned about even where the formats
    alone would read as stable."""
    port, _ = fake_service(stability=sysml_pb2.STABILITY_STATUS_EXPERIMENTAL)
    with Connection(port=port, auto_start=False) as conn:
        with pytest.warns(ExperimentalFeatureWarning):
            result = conn.convert("sysml", content=MODEL, from_format="sysml")
    assert result.experimental is True


def test_an_unknown_status_falls_back_to_the_formats(fake_service):
    """A status this client does not know is not read as stable."""
    port, _ = fake_service(stability=99)
    with Connection(port=port, auto_start=False) as conn:
        with pytest.warns(ExperimentalFeatureWarning, match="rdf-mapping.md"):
            result = conn.convert("ttl", content=MODEL, from_format="sysml")
    assert result.experimental is True


def test_notation_conversion_does_not_warn(fake_service):
    """Writing notation is stable, so nothing is warned about."""
    port, _ = fake_service()
    with warnings.catch_warnings():
        warnings.simplefilter("error", ExperimentalFeatureWarning)
        with Connection(port=port, auto_start=False) as conn:
            result = conn.convert("sysml", content=MODEL, from_format="sysml")
    assert result.experimental is False
    assert result.experimental_notice == ""


def test_a_refused_rdf_conversion_still_warns(fake_service):
    """A refusal is the experimental behavior, so it is warned about before the
    error is raised."""
    port, _ = fake_service(error="cannot convert the initial node")
    with Connection(port=port, auto_start=False) as conn:
        refused = pytest.raises(ConversionError)
        with pytest.warns(ExperimentalFeatureWarning):
            with refused:
                conn.convert("ttl", content=MODEL, from_format="sysml")


def test_convert_requires_the_capability(fake_service):
    """A service that cannot convert is named, not asked."""
    port, service = fake_service(capabilities=())
    with Connection(port=port, auto_start=False) as conn:
        with pytest.raises(MissingCapabilityError) as excinfo:
            conn.convert("ttl", content=MODEL, from_format="sysml")
    assert excinfo.value.capability == CAPABILITY_CONVERT
    assert service.requests == [], "the request was sent to a service that cannot serve it"

def test_service_side_capability_refusal_is_a_missing_capability_error(fake_service):
    """A refusal stays typed even when a stale handshake claimed support."""
    port, service = fake_service(refuse=True)
    with Connection(port=port, auto_start=False) as conn:
        with pytest.raises(MissingCapabilityError) as excinfo:
            conn.convert("ttl", content=MODEL, from_format="sysml")
    assert excinfo.value.capability == CAPABILITY_CONVERT
    assert isinstance(excinfo.value.__cause__, grpc.RpcError)
    assert excinfo.value.__cause__.code() == grpc.StatusCode.UNIMPLEMENTED
    assert len(service.requests) == 1


def test_convert_sends_the_id_form_and_library_stubs_asked_for(fake_service):
    """The api-json options reach the wire as given."""
    port, service = fake_service(
        capabilities=(CAPABILITY_CONVERT, CAPABILITY_CONVERT_LIBRARY_STUBS)
    )
    with Connection(port=port, auto_start=False) as conn:
        conn.convert(
            FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML,
            id_form=ID_FORM_UUID, include_library_stubs=True,
        )
        conn.convert(FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML)

    asked, defaulted = service.requests
    assert asked.id_form == ID_FORM_UUID
    assert asked.include_library_stubs is True
    assert defaulted.id_form == ""
    assert defaulted.include_library_stubs is False


def test_convert_sends_the_compact_options_asked_for(fake_service):
    """compact, omit_derived, keep_derived and include_check_diagnostics reach the wire."""
    port, service = fake_service(capabilities=(
        CAPABILITY_CONVERT, CAPABILITY_CONVERT_COMPACT, CAPABILITY_CONVERT_CHECK_DIAGNOSTICS,
    ))
    with Connection(port=port, auto_start=False) as conn:
        conn.convert(
            FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML,
            compact=True, omit_derived=True, keep_derived=("qualifiedName", "name"),
            include_check_diagnostics=True,
        )
        conn.convert(FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML)

    asked, defaulted = service.requests
    assert asked.compact is True
    assert asked.omit_derived is True
    assert list(asked.keep_derived) == ["qualifiedName", "name"]
    assert asked.include_check_diagnostics is True
    assert defaulted.compact is False
    assert defaulted.omit_derived is False
    assert list(defaulted.keep_derived) == []
    assert defaulted.include_check_diagnostics is False


def test_convert_sends_the_projection_asked_for(fake_service):
    """All three projection selectors reach the wire, and none is sent by default."""
    port, service = fake_service(capabilities=(
        CAPABILITY_CONVERT, CAPABILITY_CONVERT_PROJECTION,
    ))
    with Connection(port=port, auto_start=False) as conn:
        conn.convert(
            FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML,
            projection=Projection(
                qualified_names=["P::A"], metaclasses=["PartUsage"],
                annotation_types=["P::Facet"],
            ),
        )
        conn.convert(FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML)

    asked, defaulted = service.requests
    assert list(asked.projection.qualified_names) == ["P::A"]
    assert list(asked.projection.metaclasses) == ["PartUsage"]
    assert list(asked.projection.annotation_types) == ["P::Facet"]
    assert not defaulted.HasField("projection")


def test_projection_requires_its_capability(fake_service):
    """A service that would write the whole corpus is not asked for a projection."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn, \
            pytest.raises(MissingCapabilityError) as excinfo:
        conn.convert(
            FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML,
            projection=Projection(qualified_names=["P::A"]),
        )
    assert excinfo.value.capability == CAPABILITY_CONVERT_PROJECTION
    assert service.requests == []


@pytest.mark.parametrize(
    "kwargs",
    [{"compact": True}, {"omit_derived": True}, {"keep_derived": ["name"]}],
    ids=["compact", "omit_derived", "keep_derived"],
)
def test_the_compact_form_requires_its_capability(fake_service, kwargs):
    """A service that would write the element array is not asked for the compact form."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn, \
            pytest.raises(MissingCapabilityError) as excinfo:
        conn.convert(FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML, **kwargs)
    assert excinfo.value.capability == CAPABILITY_CONVERT_COMPACT
    assert service.requests == [], "the request was sent to a service that would ignore it"


def test_check_diagnostics_require_their_capability(fake_service):
    """A service that would answer without the check's diagnostics is not asked for them."""
    port, service = fake_service(capabilities=(CAPABILITY_CONVERT, CAPABILITY_CONVERT_COMPACT))
    with Connection(port=port, auto_start=False) as conn, \
            pytest.raises(MissingCapabilityError) as excinfo:
        conn.convert(
            FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML,
            include_check_diagnostics=True,
        )
    assert excinfo.value.capability == CAPABILITY_CONVERT_CHECK_DIAGNOSTICS
    assert service.requests == []


def test_library_stubs_require_their_own_capability(fake_service):
    """A service that would write api-json without the stubs is not asked for them."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        with pytest.raises(MissingCapabilityError) as excinfo:
            conn.convert(
                FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML,
                include_library_stubs=True,
            )
        assert excinfo.value.capability == CAPABILITY_CONVERT_LIBRARY_STUBS
        assert service.requests == [], "the request was sent to a service that would ignore it"
        conn.convert(FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML)
    assert len(service.requests) == 1


@pytest.mark.usefixtures("no_default_connection")
def test_inherited_members_require_their_own_capability_and_reach_the_wire(fake_service):
    """The inherited member lists are asked for only of a service that can leave them out."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        with pytest.raises(MissingCapabilityError) as excinfo:
            conn.convert(
                FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML,
                inherited_members=True,
            )
        assert excinfo.value.capability == CAPABILITY_CONVERT_INHERITED_MEMBERS
        assert service.requests == []

    port, service = fake_service(
        capabilities=(CAPABILITY_CONVERT, CAPABILITY_CONVERT_INHERITED_MEMBERS)
    )
    with Connection(port=port, auto_start=False) as conn:
        conn.convert(
            FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML,
            inherited_members=True,
        )
        conn.convert(FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML)
    opensysml.convert(
        FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML, port=port,
        inherited_members=True,
    )
    asked, defaulted, module_level = service.requests
    assert asked.inherited_members is True
    assert defaulted.inherited_members is False
    assert module_level.inherited_members is True


def test_module_level_convert_sends_the_id_form_and_library_stubs_asked_for(fake_service):
    """opensysml.convert carries the api-json options to the wire as Connection.convert does."""
    port, service = fake_service(
        capabilities=(CAPABILITY_CONVERT, CAPABILITY_CONVERT_LIBRARY_STUBS)
    )
    opensysml.convert(
        FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML, port=port,
        id_form=ID_FORM_UUID, include_library_stubs=True,
    )
    opensysml.convert(FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML, port=port)

    asked, defaulted = service.requests
    assert asked.id_form == ID_FORM_UUID
    assert asked.include_library_stubs is True
    assert defaulted.id_form == ""
    assert defaulted.include_library_stubs is False


@pytest.mark.usefixtures("no_default_connection")
def test_module_level_convert_takes_the_address_positionally(fake_service):
    """The new options come last, so a positional call still binds host and port."""
    port, service = fake_service()
    opensysml.convert(FORMAT_SYSML, None, MODEL, None, FORMAT_SYSML, False, "localhost", port)
    assert len(service.requests) == 1
    assert service.requests[0].id_form == ""
    assert service.requests[0].include_library_stubs is False


@pytest.mark.usefixtures("no_default_connection")
def test_module_level_library_stubs_require_their_own_capability(fake_service):
    """opensysml.convert refuses the stubs before asking a service that would ignore them."""
    port, service = fake_service()
    with pytest.raises(MissingCapabilityError) as excinfo:
        opensysml.convert(
            FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML, port=port,
            include_library_stubs=True,
        )
    assert excinfo.value.capability == CAPABILITY_CONVERT_LIBRARY_STUBS
    assert service.requests == [], "the request was sent to a service that would ignore it"


@pytest.mark.usefixtures("no_default_connection")
def test_module_level_convert_sends_the_compact_options_asked_for(fake_service):
    """opensysml.convert carries the compact options to the wire as Connection.convert does."""
    port, service = fake_service(capabilities=(
        CAPABILITY_CONVERT, CAPABILITY_CONVERT_COMPACT, CAPABILITY_CONVERT_CHECK_DIAGNOSTICS,
    ))
    opensysml.convert(
        FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML, port=port,
        compact=True, omit_derived=True, keep_derived=("qualifiedName",),
        include_check_diagnostics=True,
    )
    opensysml.convert(FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML, port=port)

    asked, defaulted = service.requests
    assert asked.compact is True
    assert asked.omit_derived is True
    assert list(asked.keep_derived) == ["qualifiedName"]
    assert asked.include_check_diagnostics is True
    assert defaulted.compact is False
    assert defaulted.omit_derived is False
    assert list(defaulted.keep_derived) == []
    assert defaulted.include_check_diagnostics is False


@pytest.mark.usefixtures("no_default_connection")
def test_module_level_compact_form_requires_its_capability(fake_service):
    """opensysml.convert refuses the compact form before asking a service that would ignore it."""
    port, service = fake_service()
    with pytest.raises(MissingCapabilityError) as excinfo:
        opensysml.convert(
            FORMAT_API_JSON, content=MODEL, from_format=FORMAT_SYSML, port=port,
            omit_derived=True,
        )
    assert excinfo.value.capability == CAPABILITY_CONVERT_COMPACT
    assert service.requests == [], "the request was sent to a service that would ignore it"


def test_convert_sends_the_source_and_formats(fake_service):
    """The request carries what the caller asked for, unchanged."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        result = conn.convert(
            "ttl", content=MODEL, from_format="sysml", tolerate_syntax_errors=True
        )

    (request,) = service.requests
    assert request.content == MODEL
    assert request.WhichOneof("source") == "content"
    assert (request.from_format, request.to_format) == ("sysml", "ttl")
    assert request.tolerate_syntax_errors is True
    assert str(result) == "converted"
    assert (result.from_format, result.to_format) == ("sysml", "ttl")


def test_a_sysml_v1_model_is_migrated_not_converted(fake_service, tmp_path):
    """A v1 model is refused before any request, with the help naming migrate():
    migration is ledgered element by element, not a lossless conversion."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        for kwargs in (
            {"file_path": "Model.mdzip"},
            {"file_path": "Model.XMI"},
            {"file_path": str(tmp_path / "Model.uml")},
            {"file_path": "Model.v1", "from_format": "mdzip"},
            {"content": "<xmi/>", "from_format": "xmi"},
            {"content": "<xmi/>", "from_format": "uml"},
        ):
            with pytest.raises(InvalidRequestError) as excinfo:
                conn.convert("sysml", **kwargs)
            message = str(excinfo.value)
            assert "is a SysML v1 model, which is migrated, not converted" in message
            assert "mapped, approximated or left unmapped" in message
            assert "call migrate()" in message
            if "file_path" in kwargs:
                assert kwargs["file_path"] in message
    assert service.requests == [], "a v1 model was sent to Convert"


def test_convert_needs_exactly_one_source(fake_service):
    """A source that is both or neither is a caller error, not a request."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        with pytest.raises(ValueError):
            conn.convert("ttl", from_format="sysml")
        with pytest.raises(ValueError):
            conn.convert("ttl", file_path="m.sysml", content=MODEL)
        with pytest.raises(ValueError):
            conn.convert("ttl", content=MODEL, model_hash="abc", from_format="sysml")
    assert service.requests == []


def test_convert_raises_with_the_diagnostics_behind_a_failure(fake_service):
    """A reported failure becomes an exception carrying its diagnostics."""
    port, _ = fake_service(error="line 1: unexpected end of input", diagnostics=2)
    with Connection(port=port, auto_start=False) as conn:
        with pytest.raises(ConversionError) as excinfo:
            conn.convert("ttl", content="package P { part def ", from_format="sysml")
    assert "unexpected end of input" in str(excinfo.value)
    assert [d.message for d in excinfo.value.diagnostics] == [
        "syntax error 0",
        "syntax error 1",
    ]


def test_tolerated_syntax_errors_are_reported_on_the_result(fake_service):
    """Output the service tolerated arrives with the errors it tolerated."""
    port, _ = fake_service(diagnostics=1)
    with Connection(port=port, auto_start=False) as conn:
        result = conn.convert(
            "sysml", content=MODEL, from_format="sysml", tolerate_syntax_errors=True
        )
    assert [d.message for d in result.diagnostics] == ["syntax error 0"]


def test_model_is_written_out_by_its_hash(fake_service, tmp_path):
    """A model converts what the service parsed, not the file as it stands now."""
    port, service = fake_service()
    path = tmp_path / "model.sysml"
    path.write_text(MODEL)

    with Connection(port=port, auto_start=False) as conn:
        model = conn.load(str(path))
        path.write_text("package Replaced { part def Other; }\n")
        model.to_turtle()

    (request,) = service.requests
    assert request.WhichOneof("source") == "model_hash"
    assert request.model_hash == model.hash
    assert request.to_format == "ttl"
    # The path is still remembered, for a caller who does want the file as it is.
    assert model.source_path == str(path)


COMPACT_OPTIONS = dict(
    compact=True, omit_derived=True, keep_derived=("qualifiedName",),
    include_check_diagnostics=True,
)


# Each Model shortcut to api-json, called the same way: (model, directory, **options).
SHORTCUTS = {
    "convert": lambda model, _, **options: model.convert(FORMAT_API_JSON, **options),
    "to_api_json": lambda model, _, **options: model.to_api_json(**options),
    "save": lambda model, directory, **options: model.save(str(directory / "out.json"), **options),
}


@pytest.mark.parametrize("shortcut", SHORTCUTS.values(), ids=SHORTCUTS.keys())
def test_model_shortcuts_send_the_compact_options_asked_for(fake_service, tmp_path, shortcut):
    """Model.convert, to_api_json and save carry the compact options by the model's hash."""
    port, service = fake_service(capabilities=(
        CAPABILITY_CONVERT, CAPABILITY_CONVERT_COMPACT, CAPABILITY_CONVERT_CHECK_DIAGNOSTICS,
    ))
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content(MODEL)
        shortcut(model, tmp_path, **COMPACT_OPTIONS)
        shortcut(model, tmp_path)

    asked, defaulted = service.requests
    for request in (asked, defaulted):
        assert request.WhichOneof("source") == "model_hash"
        assert request.model_hash == model.hash
        assert request.to_format == FORMAT_API_JSON
    assert asked.compact is True
    assert asked.omit_derived is True
    assert list(asked.keep_derived) == ["qualifiedName"]
    assert asked.include_check_diagnostics is True
    assert defaulted.compact is False
    assert defaulted.omit_derived is False
    assert list(defaulted.keep_derived) == []
    assert defaulted.include_check_diagnostics is False


@pytest.mark.parametrize("shortcut", SHORTCUTS.values(), ids=SHORTCUTS.keys())
@pytest.mark.parametrize(
    "options, capability",
    [
        ({"compact": True}, CAPABILITY_CONVERT_COMPACT),
        ({"omit_derived": True}, CAPABILITY_CONVERT_COMPACT),
        ({"keep_derived": ["name"]}, CAPABILITY_CONVERT_COMPACT),
        ({"include_check_diagnostics": True}, CAPABILITY_CONVERT_CHECK_DIAGNOSTICS),
    ],
    ids=["compact", "omit_derived", "keep_derived", "include_check_diagnostics"],
)
def test_model_shortcuts_require_the_options_capabilities(
    fake_service, tmp_path, shortcut, options, capability
):
    """A model shortcut refuses an option its service lacks before anything is sent or written."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content(MODEL)
        with pytest.raises(MissingCapabilityError) as excinfo:
            shortcut(model, tmp_path, **options)
    assert excinfo.value.capability == capability
    assert service.requests == [], "the request was sent to a service that would ignore it"
    assert not (tmp_path / "out.json").exists()


def test_conversion_writes_a_file(fake_service, tmp_path):
    """Saving picks the format from the extension and writes the text."""
    port, service = fake_service()
    out = tmp_path / "out.ttl"
    with Connection(port=port, auto_start=False) as conn:
        conn.load_from_content(MODEL).save(str(out))
    assert out.read_text() == "converted"
    assert service.requests[-1].to_format == "ttl"


def test_saving_an_unknown_extension_is_refused(fake_service, tmp_path):
    """An extension naming no format is refused before anything is written."""
    port, _ = fake_service()
    out = tmp_path / "out.bak"
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content(MODEL)
        with pytest.raises(ValueError, match="cannot tell the format"):
            model.save(str(out))
    assert not out.exists()


@pytest.fixture(scope="module")
def real_service():
    """Run the built sysml-grpc on an ephemeral port, or skip."""
    binary = next((b for b in GRPC_BINARIES if os.access(b, os.X_OK)), None)
    if binary is None:
        pytest.skip(f"no executable sysml-grpc in {GRPC_BINARIES}; run: make build-grpc")

    port = 51151
    process = subprocess.Popen(
        [binary, "-port", str(port)],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    try:
        deadline = time.time() + 10
        while time.time() < deadline:
            with grpc.insecure_channel(f"localhost:{port}") as channel:
                try:
                    grpc.channel_ready_future(channel).result(timeout=0.5)
                    break
                except grpc.FutureTimeoutError:
                    continue
        else:
            pytest.fail("sysml-grpc did not start")
        yield port
    finally:
        process.terminate()
        process.wait(timeout=10)


@pytest.mark.integration
class TestRoundTripAgainstRealService:
    """The round trip itself, through the real converter."""

    def test_notation_round_trip_keeps_the_model_and_its_comments(self, real_service):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(MODEL)
            notation = str(model.to_sysml())

            assert "part def Engine" in notation
            assert "// a comment" in notation
            # The written notation is the same model: it parses to the same
            # symbols and reports the same diagnostics, and formatting is stable.
            again = conn.load_from_content(notation)
            assert again.find("Engine") is not None
            assert [(d.severity, d.message) for d in again.diagnostics] == [
                (d.severity, d.message) for d in model.diagnostics
            ]
            assert str(again.to_sysml()) == notation

    def test_api_json_names_library_references_separately_and_opts_into_legacy_stubs(
        self, real_service
    ):
        source = "package P { private import SI::*; attribute time = 20 [s]; }\n"
        with Connection(port=real_service, auto_start=False) as conn:
            plain = conn.convert(FORMAT_API_JSON, content=source, from_format=FORMAT_SYSML)
            legacy = conn.convert(
                FORMAT_API_JSON, content=source, from_format=FORMAT_SYSML,
                include_library_stubs=True,
            )
            notation = conn.convert(FORMAT_SYSML, content=source, from_format=FORMAT_SYSML)
        second = next(ref for ref in plain.library_references if ref.qualified_name == "SI::second")
        assert second == LibraryReference(
            id="0c539f7c-20a1-520d-bae0-f3f855517aea", qualified_name="SI::second",
            type="AttributeUsage",
        )
        assert not any(element.get("isLibraryElement") for element in json.loads(plain.content))
        stub = next(element for element in json.loads(legacy.content) if element["@id"] == second.id)
        assert stub["qualifiedName"] == "SI::second"
        assert stub["isLibraryElement"] is True
        assert legacy.library_references == plain.library_references
        assert notation.library_references == []

    def test_uuid_id_form_spells_derived_ids_as_uuids(self, real_service):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(MODEL)
            qualified = json.loads(str(model.convert(FORMAT_API_JSON)))
            uuids = json.loads(str(model.convert(FORMAT_API_JSON, id_form=ID_FORM_UUID)))
            explicit = model.convert(FORMAT_API_JSON, id_form=ID_FORM_QUALIFIED).content
            with pytest.raises(InvalidRequestError):
                model.convert(FORMAT_API_JSON, id_form="base64")

        def ids_of(elements):
            return {e["qualifiedName"]: e["@id"] for e in elements if e.get("qualifiedName")}

        assert set(ids_of(qualified)) == set(ids_of(uuids))
        engine = ids_of(uuids)["Demo::Engine"]
        assert engine != ids_of(qualified)["Demo::Engine"]
        assert re.fullmatch(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}", engine)
        assert json.loads(explicit) == qualified

    def test_compact_api_json_from_the_model_shortcuts(self, real_service, tmp_path):
        """Model.to_api_json and save write the compact document, and the service refuses omit_derived alone."""
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(MODEL)
            plain = json.loads(str(model.to_api_json()))
            compact = json.loads(str(model.to_api_json(compact=True)))
            lean = json.loads(str(model.to_api_json(
                compact=True, omit_derived=True, keep_derived=["qualifiedName"],
            )))
            out = tmp_path / "demo.json"
            saved = json.loads(str(model.save(str(out), compact=True)))
            with pytest.raises(InvalidRequestError):
                model.to_api_json(omit_derived=True)
            with pytest.raises(InvalidRequestError):
                model.convert(FORMAT_TURTLE, compact=True)

        assert isinstance(plain, list)
        assert compact["format"] == "api-json-compact/1"
        assert compact["elementCount"] == len(plain)
        assert json.loads(out.read_text()) == saved == compact
        assert lean["format"] == "api-json-compact/1"
        engine = next(e for e in lean["elements"] if e.get("declaredName") == "Engine")
        assert engine["qualifiedName"] == "Demo::Engine"
        assert "owner" not in engine

    def test_turtle_round_trip_returns_an_equivalent_model(self, real_service):
        with Connection(port=real_service, auto_start=False) as conn:
            turtle = str(conn.load_from_content(MODEL).to_turtle())
            assert "Demo::Engine" in turtle

            back = conn.convert("sysml", content=turtle, from_format="ttl")
            assert "part def Engine" in str(back)
            assert back.from_format == "ttl"
            # A model, not just text: it parses and resolves the same element.
            assert conn.load_from_content(str(back)).find("Engine") is not None

    def test_saving_a_loaded_file_writes_both_formats(self, real_service, tmp_path):
        source = tmp_path / "model.sysml"
        source.write_text(MODEL)
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load(str(source))
            assert model.source_path == str(source)
            model.save(str(tmp_path / "out.sysml"))
            model.save(str(tmp_path / "out.ttl"))

        assert "part def Engine" in (tmp_path / "out.sysml").read_text()
        assert "Demo::Engine" in (tmp_path / "out.ttl").read_text()

    def test_duplicate_member_names_export_as_separate_elements(self, real_service):
        """Two members of one name are each their own element in the API JSON."""
        import json

        source = """package P {
    private import ScalarValues::*;
    part def A { attribute x : Real; }
    part def A { attribute y : Real; }
}
"""
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(source)
            conflicts = [d for d in model.diagnostics if d.code == "name-conflict"]
            assert len(conflicts) == 2
            assert all(d.severity == "warning" for d in model.diagnostics)

            elements = json.loads(str(model.to_api_json()))
            defs = [
                el for el in elements
                if el.get("@type") == "PartDefinition" and el.get("declaredName") == "A"
            ]
            assert len(defs) == 2
            assert defs[0]["@id"] != defs[1]["@id"]
            assert defs[0]["qualifiedName"] == "P::A"
            assert "qualifiedName" not in defs[1]

    def test_positional_looking_name_and_position_export_separately(self, real_service):
        """A name spelling a position does not share its element identity."""
        import json

        source = """package P {
    part def A;
    part def '@2';
    part def A;
}
"""
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(source)
            with pytest.warns(ExperimentalFeatureWarning):
                api_json = model.to_api_json()
            elements = json.loads(str(api_json))
            defs = [
                el for el in elements
                if el.get("@type") == "PartDefinition"
                and el.get("declaredName") in {"A", "@2"}
            ]

        assert len(defs) == 3
        assert len({el["@id"] for el in defs}) == 3
        duplicates = [el for el in defs if el["declaredName"] == "A"]
        positional_name = next(el for el in defs if el["declaredName"] == "@2")
        assert duplicates[0]["qualifiedName"] == "P::A"
        assert "qualifiedName" not in duplicates[1]
        assert positional_name["qualifiedName"] == "P::'@2'"

    def test_unreadable_notation_fails_with_spans(self, real_service):
        with Connection(port=real_service, auto_start=False) as conn:
            with pytest.raises(ConversionError) as excinfo:
                conn.convert("ttl", content="package P { part def ", from_format="sysml")
        assert excinfo.value.diagnostics, "a syntax error was reported without diagnostics"
        assert excinfo.value.diagnostics[0].span.start_line >= 1

    def test_tolerating_syntax_errors_writes_notation_anyway(self, real_service):
        with Connection(port=real_service, auto_start=False) as conn:
            result = conn.convert(
                "sysml",
                content="package P { part def }",
                from_format="sysml",
                tolerate_syntax_errors=True,
            )
        assert str(result), "tolerant conversion wrote nothing"
        assert result.diagnostics, "tolerant conversion hid the errors it tolerated"

    def test_a_loaded_model_writes_the_source_it_was_parsed_from(
        self, real_service, tmp_path
    ):
        source = tmp_path / "model.sysml"
        source.write_text(MODEL)
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load(str(source))
            source.write_text("package Replaced { part def Other; }\n")

            assert "part def Engine" in str(model.to_sysml())
            # The path, asked for explicitly, is the file as it stands now.
            current = conn.convert("sysml", file_path=str(source))
            assert "Other" in str(current)

    def test_a_model_the_service_no_longer_holds_names_the_eviction(self, real_service):
        # Translated at the client boundary now: the status the service failed
        # the call with stays reachable through the class and through __cause__.
        with Connection(port=real_service, auto_start=False) as conn:
            with pytest.raises(ModelNotFoundError) as excinfo:
                conn.convert("sysml", model_hash="nosuchmodel")
        assert "no longer cached" in str(excinfo.value)
        assert excinfo.value.code == grpc.StatusCode.NOT_FOUND
        cause = excinfo.value.__cause__
        assert isinstance(cause, grpc.RpcError)
        assert cause.code() == grpc.StatusCode.NOT_FOUND

    def test_an_unknown_format_is_an_invalid_request(self, real_service):
        with Connection(port=real_service, auto_start=False) as conn:
            with pytest.raises(InvalidRequestError) as excinfo:
                conn.convert("xmi", content=MODEL, from_format="sysml")
        assert excinfo.value.code == grpc.StatusCode.INVALID_ARGUMENT
        # Also a ValueError, so a caller checking arguments catches it.
        assert isinstance(excinfo.value, ValueError)
        assert excinfo.value.__cause__.code() == grpc.StatusCode.INVALID_ARGUMENT
