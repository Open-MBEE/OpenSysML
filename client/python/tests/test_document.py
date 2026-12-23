"""Tests for named document queries and document rendering.

Two layers, as :mod:`tests.test_query` has. Against a fake service, the
client's own behavior: binding translation, decoding, and the capability
gates. Against the real ``sysml-grpc`` binary, the answers themselves — the
typed rows and the rendered Markdown.
"""

import contextlib
import json
import os
import subprocess
import time
from concurrent import futures

import grpc
import pytest

from opensysml.capabilities import (
    CAPABILITY_INLINE_DOCUMENT_QUERY,
    CAPABILITY_QUERY_RESULT_VIEW,
    CAPABILITY_DOCUMENT_QUERY,
    CAPABILITY_RENDER_DOCUMENT,
    CAPABILITY_RENDER_DOCUMENT_ASCIIDOC,
    CAPABILITY_RENDER_DOCUMENT_HTML,
    CAPABILITY_RENDER_VIEW,
    CAPABILITY_RENDER_VIEW_FORM,
    CAPABILITY_RENDER_VIEW_ROLES,
    CAPABILITY_EXPORT_GRAPHS,
    MissingCapabilityError,
)
from opensysml import population_generation
from opensysml.connection import Connection
from opensysml.document import (
    INFINITY,
    DocumentQueryError,
    DocumentEvent,
    DocumentQueryResult,
    DocumentRow,
    DocumentState,
    DocumentVerdict,
    ElementRef,
    ObjectRef,
    Graphs,
    RenderedView,
    build_bindings,
    render_view_result,
)
from opensysml.errors import (
    InvalidRequestError,
    OpenSysMLError,
    ModelNotFoundError,
    StaleInstanceError,
    SymbolNotFoundError,
    UnsupportedValueError,
    ViewNotFoundError,
)
from opensysml.proto import sysml_pb2, sysml_pb2_grpc
from opensysml.values import Quantity, Unit, UnitFactor

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))
GRPC_BINARIES = (
    os.path.join(REPO_ROOT, "bin", "sysml-grpc"),
    os.path.join(os.path.expanduser("~"), ".opensysml", "bin", "sysml-grpc"),
)

#: The document pipeline's own telescope fixture and its golden Markdown, so
#: the client sees exactly what the renderer's tests lock in.
FIXTURE = os.path.join(
    REPO_ROOT, "internal", "doc", "docrender", "testdata", "telescope_report.sysml"
)
BEHAVIOR_FIXTURE = os.path.join(REPO_ROOT, "conformance", "fixtures", "behavior.sysml")
GOLDEN = os.path.join(
    REPO_ROOT, "internal", "doc", "docrender", "testdata", "telescope_report.golden.md"
)
HTML_GOLDEN = os.path.join(
    REPO_ROOT, "internal", "doc", "docrender", "testdata", "telescope_report.golden.html"
)
#: The renderer's verdict fixture: assertions on a car and queries over them.
VERDICT_FIXTURE = os.path.join(
    REPO_ROOT, "internal", "doc", "docrender", "testdata", "verdict_report.sysml"
)
#: The service's object fixture: a car with wheels, a spare wheel, and
#: queries over the objects the service holds — bound, enumerated, checked.
OBJECT_FIXTURE = os.path.join(
    REPO_ROOT, "tests", "grpc", "testdata", "conformance",
    "document_query_object_by_path.sysml",
)
#: The service's state fixture: a lamp exhibiting a state machine with an
#: orthogonal region, and queries over its states and its trace.
STATE_FIXTURE = os.path.join(
    REPO_ROOT, "tests", "grpc", "testdata", "conformance",
    "document_query_states.sysml",
)
VIEW_FIXTURE = os.path.join(REPO_ROOT, "conformance", "fixtures", "views.sysml")
#: The service's result-view fixture: a probe, queries over it and two
#: ``QVTSView::QueryResult`` views.
RESULT_VIEW_FIXTURE = os.path.join(
    REPO_ROOT, "tests", "grpc", "testdata", "conformance", "query_result_view.sysml",
)

CAPABILITIES = (
    CAPABILITY_DOCUMENT_QUERY, CAPABILITY_INLINE_DOCUMENT_QUERY, CAPABILITY_RENDER_DOCUMENT, CAPABILITY_RENDER_DOCUMENT_HTML,
    CAPABILITY_RENDER_DOCUMENT_ASCIIDOC,
    CAPABILITY_RENDER_VIEW,
    CAPABILITY_QUERY_RESULT_VIEW,
)


class FakeService(sysml_pb2_grpc.SysMLServiceServicer):
    """A sysml-grpc whose document RPCs record requests and answer as told."""

    def __init__(
        self, capabilities=CAPABILITIES, response=None, markdown="", html="", asciidoc=""
    ):
        self._capabilities = list(capabilities)
        self._response = response or sysml_pb2.RunDocumentQueryResponse()
        self._markdown = markdown
        self._html = html
        self._asciidoc = asciidoc
        self.requests = []

    def GetServerInfo(self, request, context):
        return sysml_pb2.ServerInfoResponse(
            version="fake", capabilities=self._capabilities
        )

    def GetDiagnostics(self, request, context):
        context.abort(grpc.StatusCode.NOT_FOUND, "model not found")

    def ParseFile(self, request, context):
        root = sysml_pb2.SymbolInfo(id="Demo", name="Demo", kind="Package")
        return sysml_pb2.ParseFileResponse(model_hash="fake-hash", root=root)

    def RunDocumentQuery(self, request, context):
        self.requests.append(request)
        return self._response

    def RenderDocument(self, request, context):
        self.requests.append(request)
        if request.form == "html":
            return sysml_pb2.RenderDocumentResponse(html=self._html)
        if request.form == "asciidoc":
            return sysml_pb2.RenderDocumentResponse(asciidoc=self._asciidoc)
        return sysml_pb2.RenderDocumentResponse(markdown=self._markdown)

    def RenderView(self, request, context):
        self.requests.append(request)
        return self._response if isinstance(self._response, sysml_pb2.RenderViewResponse) else sysml_pb2.RenderViewResponse()


@pytest.fixture
def fake_service():
    """Start a FakeService on an ephemeral port; yields a factory."""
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


def test_a_result_view_requires_its_own_capability(fake_service):
    """A service that cannot write the view is not asked for one."""
    port, service = fake_service(capabilities=(CAPABILITY_DOCUMENT_QUERY, CAPABILITY_RENDER_VIEW))
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.run_document_query("Demo::Q", as_view=True)
        assert excinfo.value.capability == CAPABILITY_QUERY_RESULT_VIEW
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.render_view("Demo::v", form="markdown")
        assert excinfo.value.capability == CAPABILITY_RENDER_VIEW_FORM
    assert service.requests == []


def test_a_result_view_document_form_requires_both_capabilities(fake_service):
    """Only a QVTSView::QueryResult view is written in html or asciidoc, so those ask for its capability too."""
    port, service = fake_service(capabilities=(CAPABILITY_RENDER_VIEW, CAPABILITY_RENDER_VIEW_FORM))
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        for form in ("html", "asciidoc"):
            with pytest.raises(MissingCapabilityError) as excinfo:
                model.render_view("Demo::v", form=form)
            assert excinfo.value.capability == CAPABILITY_QUERY_RESULT_VIEW
    assert service.requests == []


def test_a_result_view_is_asked_for_and_carried(fake_service):
    port, service = fake_service(
        response=sysml_pb2.RunDocumentQueryResponse(result_view="package QResult {}\n"))
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        assert model.run_document_query("Demo::Q", as_view=True).result_view == "package QResult {}\n"
        model.run_document_query("Demo::Q")
    assert [r.as_view for r in service.requests] == [True, False]


def test_bindings_translate_to_typed_values():
    """Each Python kind becomes its own wire kind, bool before int."""
    bindings = build_bindings({
        "root": ElementRef("Observatory::telescope"),
        "name": "mount",
        "count": 3,
        "mass": 1.5,
        "heavy": True,
        "several": ["a", "b"],
    })
    by_parameter = {b.parameter: b for b in bindings}
    assert by_parameter["root"].values[0].element_id == "Observatory::telescope"
    assert by_parameter["name"].values[0].string_value == "mount"
    assert by_parameter["count"].values[0].int_value == 3
    assert by_parameter["mass"].values[0].real_value == 1.5
    assert by_parameter["heavy"].values[0].bool_value is True
    assert [v.string_value for v in by_parameter["several"].values] == ["a", "b"]


def test_a_quantity_binding_keeps_its_magnitude_and_unit():
    """A Quantity binds as the wire's Quantity, unit and reduction intact."""
    kg = Unit(text="kg", factors=(UnitFactor("SI::kg", 1),), reduction_given=True)
    bindings = build_bindings({"limit": Quantity(2290000, kg)})
    (value,) = bindings[0].values
    assert value.WhichOneof("kind") == "quantity"
    assert value.quantity.int_magnitude == 2290000
    assert value.quantity.unit == "kg"
    assert value.quantity.unit_term.factors[0].unit_id == "SI::kg"


def test_a_binding_the_wire_cannot_carry_is_refused():
    """An untranslatable value is a caller error, named before anything is sent."""
    with pytest.raises(DocumentQueryError, match="'root'"):
        build_bindings({"root": object()})


def test_a_verdict_binding_is_refused():
    """A verdict is answered by queries; binding one is a caller error."""
    verdict = DocumentVerdict(
        assertion=ElementRef("Garage::Car::massOk"), kind="constraint",
        text="assert constraint massOk", path="Garage::car", status="holds",
    )
    with pytest.raises(DocumentQueryError, match="'root'.*answered by queries"):
        build_bindings({"root": verdict})


def test_a_state_or_event_binding_is_refused():
    """States and events are answered by queries; binding one is a caller error."""
    lamp = ObjectRef(id=1, path="Lamps::lamp")
    state = DocumentState(object=lamp, machine="lp", name="off", path="off")
    event = DocumentEvent(kind="entry", time=0, text="enter: off")
    with pytest.raises(DocumentQueryError, match="'root'.*a state row is answered by queries"):
        build_bindings({"root": state})
    with pytest.raises(DocumentQueryError, match="'root'.*an event row is answered by queries"):
        build_bindings({"root": event})


def test_an_object_binds_by_id_by_path_or_both():
    """An ObjectRef binds the object the service holds, by id, path or both."""
    bindings = build_bindings({
        "by_id": ObjectRef(id=2),
        "by_path": ObjectRef(path="car.wheels[2]"),
        "both": ObjectRef(id=3, path="Garage::car.wheels[2]"),
    })
    by_parameter = {b.parameter: b for b in bindings}
    (by_id,) = by_parameter["by_id"].values
    assert by_id.WhichOneof("kind") == "object"
    assert (by_id.object.instance_id, by_id.object.path) == (2, "")
    (by_path,) = by_parameter["by_path"].values
    assert (by_path.object.instance_id, by_path.object.path) == (0, "car.wheels[2]")
    (both,) = by_parameter["both"].values
    assert (both.object.instance_id, both.object.path) == (3, "Garage::car.wheels[2]")
    assert not both.object.HasField("element")


def test_an_object_naming_nothing_is_refused():
    """An ObjectRef with neither id nor path is a caller error, named early."""
    unnamed = {"root": ObjectRef()}
    with pytest.raises(DocumentQueryError, match="'root'.*neither was given"):
        build_bindings(unnamed)


def test_an_int_binding_beyond_int64_travels_in_full():
    """KerML Integers are unbounded: an int outside int64 binds as its decimal."""
    bindings = build_bindings({"high": 1 << 63, "low": -(1 << 63) - 1, "edge": (1 << 63) - 1})
    by_parameter = {b.parameter: b.values[0] for b in bindings}
    assert by_parameter["high"].big_int_value == str(1 << 63)
    assert by_parameter["low"].big_int_value == str(-(1 << 63) - 1)
    assert by_parameter["edge"].WhichOneof("kind") == "int_value"
    assert by_parameter["edge"].int_value == (1 << 63) - 1


def test_a_quantity_the_wire_cannot_carry_is_refused():
    """An unreduced unit or an oversized magnitude is a DocumentQueryError, not
    the Quantity's own UnsupportedValueError or a protobuf ValueError."""
    kg = Unit(text="kg", factors=(UnitFactor("SI::kg", 1),), reduction_given=True)
    unreduced = {"limit": Quantity(1, Unit(text="furlong"))}
    with pytest.raises(DocumentQueryError, match="'limit'.*no reduction") as caught:
        build_bindings(unreduced)
    assert isinstance(caught.value.__cause__, UnsupportedValueError)
    (big,) = build_bindings({"limit": Quantity(1 << 63, kg)})
    assert big.values[0].quantity.big_int_magnitude == str(1 << 63)
    boolean = {"limit": Quantity(True, kg)}
    with pytest.raises(DocumentQueryError, match="'limit'.*neither an Integer nor a Real"):
        build_bindings(boolean)


def test_no_bindings_is_an_empty_request():
    assert build_bindings(None) == []
    assert build_bindings({}) == []


def test_document_query_requires_the_capability(fake_service):
    """A service that cannot run document queries is named, not asked."""
    port, service = fake_service(capabilities=())
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.run_document_query("Demo::Q")
    assert excinfo.value.capability == CAPABILITY_DOCUMENT_QUERY
    assert service.requests == []


def test_inline_document_query_requires_its_own_capability(fake_service):
    """A service that runs named queries only is not asked for an expression."""
    port, service = fake_service(capabilities=(CAPABILITY_DOCUMENT_QUERY,))
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.run_document_query(inline_query='Named("Demo")')
        assert excinfo.value.capability == CAPABILITY_INLINE_DOCUMENT_QUERY
        with pytest.raises(ValueError, match="not both"):
            model.run_document_query("Demo::Q", inline_query='Named("Demo")')
        with pytest.raises(ValueError, match="not neither"):
            model.run_document_query()
    assert service.requests == []


def test_inline_document_query_is_sent_in_inline_query(fake_service):
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        conn.load_from_content("package Demo;").run_document_query(inline_query='Named("Demo")')
    assert [(r.query_id, r.inline_query) for r in service.requests] == [("", 'Named("Demo")')]


def test_render_document_requires_the_capability(fake_service):
    """A service that cannot render documents is named, not asked."""
    port, service = fake_service(capabilities=())
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.render_document("Demo::Doc")
    assert excinfo.value.capability == CAPABILITY_RENDER_DOCUMENT
    assert service.requests == []


def test_render_document_html_requires_its_own_capability(fake_service):
    """A service that renders Markdown only is not asked for HTML; Markdown still works."""
    port, service = fake_service(
        capabilities=(CAPABILITY_DOCUMENT_QUERY, CAPABILITY_RENDER_DOCUMENT), markdown="# R\n"
    )
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.render_document("Demo::Doc", form="html")
        assert excinfo.value.capability == CAPABILITY_RENDER_DOCUMENT_HTML
        assert service.requests == []
        assert model.render_document("Demo::Doc") == "# R\n"


def test_render_document_refuses_a_form_it_does_not_know(fake_service):
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(ValueError, match="markdown"):
            model.render_document("Demo::Doc", form="pdf")
    assert service.requests == []


def test_render_view_requires_the_capability(fake_service):
    port, service = fake_service(capabilities=())
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.render_view("Demo::View")
    assert excinfo.value.capability == CAPABILITY_RENDER_VIEW
    assert service.requests == []


def test_export_graphs_requires_the_capability(fake_service):
    port, service = fake_service(capabilities=())
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.export_graphs("Demo::pipeline")
    assert excinfo.value.capability == CAPABILITY_EXPORT_GRAPHS
    assert service.requests == []


def test_export_graphs_answers_the_canonical_form_of_a_behavior(real_service):
    with open(BEHAVIOR_FIXTURE, encoding="utf-8") as f:
        source = f.read()
    with Connection(port=real_service, auto_start=False) as conn:
        model = conn.load_from_content(source)
        graphs = model.export_graphs("Test::race")
        assert isinstance(graphs, Graphs)
        assert (graphs.version, graphs.subject) == (1, "Test::race")
        assert graphs.content.endswith("}\n")
        form = json.loads(graphs.content)
        assert (form["version"], form["subject"]) == (1, "Test::race")
        assert len(form["actions"]) == 1
        assert str(graphs) == graphs.content
        with pytest.raises(SymbolNotFoundError) as missing:
            model.export_graphs("Test::Missing")
        assert missing.value.name == "Test::Missing"
        with pytest.raises(InvalidRequestError, match="no lowered graph"):
            model.export_graphs("Test")


def test_render_view_decodes_all_fields_and_optional_messages():
    response = sysml_pb2.RenderViewResponse(
        view="Demo::view", kind="interconnection", stated="rendered",
        columns=["a"], notices=["notice"], shown=["port-symbols", "typings"],
    )
    response.canvas.unit = "px"
    response.canvas.width = 800
    response.canvas.height = 400
    response.canvas.has_size = True
    node = response.nodes.add(
        id="n0", element_id="Demo__root", kind="part", name="root", name_synthesized=True, type="Demo::Part",
        detail="detail", text="text", stand_in=True, parent="", inherited=True, parallel=True,
        shape="stadium",
    )
    node.ports.add(id="n0.0", element_id="Demo__API__api", name="api", type="Demo::API", direction="inout", inherited=True)
    node.origin.file = "views.sysml"
    node.origin.start_line = 4
    node.geometry.x = 10
    node.geometry.y = 20
    node.geometry.width = 100
    node.geometry.height = 50
    node.geometry.has_size = True
    node.geometry.collapsed = True
    node.geometry.unplaced = True
    node.geometry.keyword_hidden = True
    node.style.fill = "#fff"
    node.style.line = "#000"
    node.style.text = "#111"
    node.style.font = "sans"
    node.style.font_size = 12
    node.style.bold = True
    node.style.italic = True
    node.style.line_width = 2.5
    edge = response.edges.add(
        to="n0", from_port="n0.0", to_port="n1.0", label="wire",
        name="wire", kind="connection", element_id="Demo__link",
    )
    setattr(edge, "from", "n1")
    edge.route.add(x=1, y=2)
    edge.style.line = "#222"
    edge.origin.file = "views.sysml"
    response.rows.add(cells=["x"], origin=sysml_pb2.Span(file="views.sysml"))
    response.notes.add(
        text="note", anchor="n0", edge_from="n0", edge_to="n1",
        x=1, y=2, width=3, height=4, has_size=True,
        origin=sysml_pb2.Span(file="views.sysml"),
    )
    response.frame.name = "Demo::view"
    response.frame.type = "ViewDef"
    response.frame.exposes.append("expose Demo::car")

    rendered = render_view_result(response)
    assert isinstance(rendered, RenderedView)
    assert (rendered.view, rendered.kind, rendered.stated) == (
        "Demo::view", "interconnection", "rendered",
    )
    assert rendered.nodes[0].element_id == "Demo__root"
    assert rendered.nodes[0].ports[0].element_id == "Demo__API__api"
    assert rendered.edges[0].element_id == "Demo__link"
    assert rendered.nodes[0].ports[0].direction == "inout"
    assert rendered.nodes[0].parallel
    assert rendered.nodes[0].shape == "stadium"
    assert rendered.nodes[0].origin.start_line == 4
    assert rendered.nodes[0].geometry.collapsed
    assert rendered.nodes[0].geometry.unplaced
    assert rendered.nodes[0].style.font_size == 12
    assert rendered.nodes[0].geometry.keyword_hidden
    assert rendered.nodes[0].style.line_width == 2.5
    assert (rendered.edges[0].from_id, rendered.edges[0].to_id) == ("n1", "n0")
    assert rendered.edges[0].route[0].x == 1
    assert rendered.rows[0].cells == ("x",)
    assert rendered.canvas.has_size
    assert rendered.notes[0].text == "note"
    assert rendered.notes[0].origin.file == "views.sysml"
    assert rendered.notices == ("notice",)
    assert rendered.shown == ("port-symbols", "typings")
    assert (rendered.frame.name, rendered.frame.type) == ("Demo::view", "ViewDef")
    assert rendered.frame.exposes == ("expose Demo::car",)
    assert rendered.frame.filters == ()

    sparse = render_view_result(sysml_pb2.RenderViewResponse(
        nodes=[sysml_pb2.RenderNode()],
        edges=[sysml_pb2.RenderEdge()],
        rows=[sysml_pb2.RenderRow()],
        notes=[sysml_pb2.RenderNote()],
    ))
    assert (sparse.nodes[0].origin, sparse.nodes[0].geometry, sparse.nodes[0].style) == (
        None, None, None,
    )
    assert (sparse.edges[0].origin, sparse.edges[0].style) == (None, None)
    assert sparse.rows[0].origin is None
    assert sparse.notes[0].origin is None

    assert rendered.text == ""
    assert render_view_result(sysml_pb2.RenderViewResponse(text="graph\n")).text == "graph\n"

    empty = render_view_result(sysml_pb2.RenderViewResponse())
    assert empty.canvas is None
    assert empty.frame is None
    assert empty.nodes == ()


def test_render_view_sends_minimal_and_full_ports(fake_service):
    response = sysml_pb2.RenderViewResponse(view="Demo::View")
    port, service = fake_service(
        capabilities=(CAPABILITY_RENDER_VIEW,), response=response,
    )
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        model.render_view("Demo::View")
        model.render_view("Demo::View", ports="full")
    minimal, full = service.requests
    assert minimal.ports == ""
    assert full.ports == "full"


def test_render_view_sends_the_compartment_folding(fake_service):
    response = sysml_pb2.RenderViewResponse(view="Demo::View")
    port, service = fake_service(
        capabilities=(CAPABILITY_RENDER_VIEW,), response=response,
    )
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        model.render_view("Demo::View")
        model.render_view("Demo::View", compartments="positioned")
        model.render_view("Demo::View", compartments="most")
        model.render_view("Demo::View", compartments="ports")
        with pytest.raises(ValueError, match="compartments"):
            model.render_view("Demo::View", compartments="rows")
    assert [request.compartments for request in service.requests] == ["", "", "most", "ports"]


def test_render_view_sends_shared_roles_and_leaves_separate_ones_unsaid(fake_service):
    response = sysml_pb2.RenderViewResponse(view="Demo::View")
    port, service = fake_service(
        capabilities=(CAPABILITY_RENDER_VIEW, CAPABILITY_RENDER_VIEW_ROLES), response=response,
    )
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        model.render_view("Demo::View")
        model.render_view("Demo::View", roles="separate")
        model.render_view("Demo::View", roles="shared")
        with pytest.raises(ValueError, match="roles"):
            model.render_view("Demo::View", roles="merged")
    assert [request.roles for request in service.requests] == ["", "", "shared"]


def test_render_view_sends_the_form_and_decodes_its_text(fake_service):
    response = sysml_pb2.RenderViewResponse(view="Demo::View", text="digraph {}\n")
    port, service = fake_service(
        capabilities=(CAPABILITY_RENDER_VIEW, CAPABILITY_RENDER_VIEW_FORM), response=response,
    )
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        rendered = model.render_view(
            "Demo::View", form="dot", palette="okabe-ito", style="cameo", lines="ortho",
            direction="LR", link="https://example.test/{file}#L{line}", unplaced="strip",
        )
        model.render_view("Demo::View")
    assert rendered.text == "digraph {}\n"
    written, data = service.requests
    assert (
        written.form, written.palette, written.style, written.lines,
        written.direction, written.link, written.unplaced,
    ) == ("dot", "okabe-ito", "cameo", "ortho", "LR", "https://example.test/{file}#L{line}", "strip")
    assert (
        data.form, data.palette, data.style, data.lines, data.direction, data.link, data.unplaced,
    ) == ("", "", "", "", "", "", "")


@pytest.mark.parametrize(
    "option",
    [
        {"form": "dot"}, {"palette": "okabe-ito"}, {"style": "cameo"}, {"lines": "ortho"},
        {"direction": "LR"}, {"link": "{file}"}, {"unplaced": "strip"},
    ],
)
def test_render_view_form_requires_its_own_capability(fake_service, option):
    """A service that would drop the form unanswered is not asked for one; the data still is."""
    response = sysml_pb2.RenderViewResponse(view="Demo::View")
    port, service = fake_service(capabilities=(CAPABILITY_RENDER_VIEW,), response=response)
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.render_view("Demo::View", **option)
        assert excinfo.value.capability == CAPABILITY_RENDER_VIEW_FORM
        assert service.requests == []
        assert model.render_view("Demo::View").text == ""
    assert len(service.requests) == 1


def test_render_view_shared_roles_require_their_own_capability(fake_service):
    """A service that would draw every role separate is not asked for shared ones."""
    response = sysml_pb2.RenderViewResponse(view="Demo::View")
    port, service = fake_service(capabilities=(CAPABILITY_RENDER_VIEW,), response=response)
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.render_view("Demo::View", roles="shared")
        assert excinfo.value.capability == CAPABILITY_RENDER_VIEW_ROLES
        assert service.requests == []
        model.render_view("Demo::View", roles="separate")
    assert [request.roles for request in service.requests] == [""]


VIEW_FORM_SOURCE = """package FormDemo {
    private import Views::*;
    part def Wheel;
    part def Vehicle {
        part wheel : Wheel;
    }
    view structure {
        expose Vehicle;
        expose Wheel;
        render asTreeDiagram;
    }
    view parts {
        expose Vehicle;
        render asElementTable;
    }
}
"""


def test_render_view_writes_every_form_the_service_has(real_service):
    forms = {
        "text": ("FormDemo::structure", "FormDemo::structure - tree rendering (render asTreeDiagram)\n"),
        "mermaid": ("FormDemo::structure", "flowchart TD\n"),
        "dot": ("FormDemo::structure", 'digraph "FormDemo::structure" {\n'),
        "plantuml": ("FormDemo::structure", "@startuml\n"),
        "d2": ("FormDemo::structure", "n0 <- n1: { class: composition }\n"),
        "drawio": ("FormDemo::structure", '<mxfile host="OpenSysML"'),
        "markdown": ("FormDemo::parts", "| wheel | part | Wheel | FormDemo::Vehicle |\n"),
        "csv": ("FormDemo::parts", "wheel,part,Wheel,FormDemo::Vehicle\n"),
        "tsv": ("FormDemo::parts", "wheel\tpart\tWheel\tFormDemo::Vehicle\n"),
    }
    with Connection(port=real_service, auto_start=False) as conn:
        model = conn.load_from_content(VIEW_FORM_SOURCE)
        for form, (view, want) in forms.items():
            rendered = model.render_view(view, form=form)
            assert want in rendered.text, form
            assert rendered.text.endswith("\n"), form
            assert not rendered.text.endswith("\n\n"), form
            assert rendered.view == view, form
            assert rendered.nodes or rendered.rows, form
        assert model.render_view("FormDemo::structure").text == ""
        styled = model.render_view(
            "FormDemo::structure", form="dot", palette="okabe-ito", lines="ortho", direction="LR",
        )
        assert 'rankdir=LR, bgcolor="#F5F8FC", splines=ortho' in styled.text
        assert 'color="#0072B2" bgcolor="#D1E6F1"' in styled.text


def test_render_view_refuses_a_form_the_service_cannot_write(real_service):
    with Connection(port=real_service, auto_start=False) as conn:
        model = conn.load_from_content(VIEW_FORM_SOURCE)
        with pytest.raises(InvalidRequestError, match='unknown rendering form "svg"; the forms are text,'):
            model.render_view("FormDemo::structure", form="svg")
        with pytest.raises(InvalidRequestError, match="a table rendering is not written as dot"):
            model.render_view("FormDemo::parts", form="dot")
        with pytest.raises(InvalidRequestError, match='unknown palette "neon"'):
            model.render_view("FormDemo::structure", palette="neon")


def test_the_request_names_the_model_query_and_bindings(fake_service):
    """The request carries the model's own hash, the query, and the bindings."""
    port, service = fake_service()
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        model.run_document_query(
            "Demo::Q", bindings={"root": ElementRef("Demo::part")}
        )
    (request,) = service.requests
    assert request.model_hash == model.hash
    assert request.query_id == "Demo::Q"
    assert request.bindings[0].parameter == "root"
    assert request.bindings[0].values[0].element_id == "Demo::part"


def test_answered_rows_decode_to_typed_records(fake_service):
    """Every wire kind decodes to its Python value, elements with their type."""
    response = sysml_pb2.RunDocumentQueryResponse(
        columns=[
            sysml_pb2.DocumentQueryColumn(name="name"),
            sysml_pb2.DocumentQueryColumn(name="bound"),
        ],
        rows=[sysml_pb2.DocumentQueryRow(
            element=sysml_pb2.DocumentValue(
                element_id="Demo::part", element_type="PartUsage"
            ),
            cells=[
                sysml_pb2.DocumentQueryCell(values=[
                    sysml_pb2.DocumentValue(string_value="part"),
                ]),
                sysml_pb2.DocumentQueryCell(values=[
                    sysml_pb2.DocumentValue(int_value=0),
                    sysml_pb2.DocumentValue(infinity=True),
                    sysml_pb2.DocumentValue(real_value=1.5),
                    sysml_pb2.DocumentValue(bool_value=True),
                    sysml_pb2.DocumentValue(quantity=sysml_pb2.Quantity(
                        int_magnitude=2290000,
                        unit="kg",
                        unit_term=sysml_pb2.UnitTerm(
                            scale_num=1.0,
                            scale_den=1.0,
                            factors=[sysml_pb2.UnitFactor(unit_id="SI::kg", exponent=1)],
                        ),
                    )),
                ]),
            ],
        )],
    )
    port, _ = fake_service(response=response)
    with Connection(port=port, auto_start=False) as conn:
        result = conn.load_from_content("package Demo;").run_document_query("Demo::Q")

    assert isinstance(result, DocumentQueryResult)
    assert result.columns == ("name", "bound")
    (row,) = result
    assert isinstance(row, DocumentRow)
    assert row.element == ElementRef(id="Demo::part", type="PartUsage")
    assert str(row.element) == "Demo::part (PartUsage)"
    assert row[0] == ("part",)
    kg = Unit(text="kg", factors=(UnitFactor("SI::kg", 1),), reduction_given=True)
    assert row[1] == (0, INFINITY, 1.5, True, Quantity(2290000, kg))
    assert str(row[1][4]) == "2290000 [kg]"
    assert len(result) == 1


def test_a_verdict_row_decodes_to_its_assertion_and_verdict(fake_service):
    """A row a Verdicts query answered stands for the assertion it checked
    and carries the verdict; a verdict-valued cell decodes the same way."""
    wire = sysml_pb2.DocumentVerdict(
        assertion=sysml_pb2.DocumentValue(
            element_id="Garage::Engine::powerLow", element_type="ConstraintUsage"
        ),
        kind="constraint",
        text="assert constraint powerLow",
        path="Garage::car.engine",
        verdict="violated",
        condition="power < 200.0",
        reason="power < 200.0 is false",
        verification=["pass"],
    )
    response = sysml_pb2.RunDocumentQueryResponse(
        columns=[sysml_pb2.DocumentQueryColumn(name="self")],
        rows=[sysml_pb2.DocumentQueryRow(
            element=sysml_pb2.DocumentValue(verdict=wire),
            cells=[sysml_pb2.DocumentQueryCell(values=[
                sysml_pb2.DocumentValue(verdict=wire),
            ])],
        )],
    )
    port, _ = fake_service(response=response)
    with Connection(port=port, auto_start=False) as conn:
        result = conn.load_from_content("package Demo;").run_document_query("Demo::Q")

    (row,) = result
    expected = DocumentVerdict(
        assertion=ElementRef(id="Garage::Engine::powerLow", type="ConstraintUsage"),
        kind="constraint",
        text="assert constraint powerLow",
        path="Garage::car.engine",
        status="violated",
        condition="power < 200.0",
        reason="power < 200.0 is false",
        verification=("pass",),
    )
    assert row.verdict == expected
    assert row.element == expected.assertion
    assert row[0] == (expected,)
    assert str(row.verdict) == "assert constraint powerLow on Garage::car.engine: violated"


def test_an_object_row_decodes_to_the_object_and_its_usage(fake_service):
    """A row over held objects stands for the usage the object is held under
    and carries the object; an object-valued cell decodes the same way."""
    def wire(instance_id, path, usage):
        return sysml_pb2.DocumentValue(object=sysml_pb2.DocumentObject(
            instance_id=instance_id,
            path=path,
            element=sysml_pb2.DocumentValue(element_id=usage, element_type="PartUsage"),
        ))

    response = sysml_pb2.RunDocumentQueryResponse(
        columns=[sysml_pb2.DocumentQueryColumn(name="wheels")],
        rows=[sysml_pb2.DocumentQueryRow(
            element=wire(1, "Garage::car", "Garage::car"),
            cells=[sysml_pb2.DocumentQueryCell(values=[
                wire(2, "Garage::car.wheels[1]", "Garage::Car::wheels"),
                wire(3, "Garage::car.wheels[2]", "Garage::Car::wheels"),
            ])],
        )],
    )
    port, _ = fake_service(response=response)
    with Connection(port=port, auto_start=False) as conn:
        result = conn.load_from_content("package Demo;").run_document_query("Demo::Q")

    (row,) = result
    car = ObjectRef(id=1, path="Garage::car", element=ElementRef("Garage::car", "PartUsage"))
    assert row.object == car
    assert row.element == car.element
    assert row.verdict is None
    assert row[0] == (
        ObjectRef(2, "Garage::car.wheels[1]", ElementRef("Garage::Car::wheels", "PartUsage")),
        ObjectRef(3, "Garage::car.wheels[2]", ElementRef("Garage::Car::wheels", "PartUsage")),
    )
    assert [str(wheel) for wheel in row[0]] == ["Garage::car.wheels[1]", "Garage::car.wheels[2]"]
    assert str(ObjectRef(id=2)) == "#2"


def _lamp_wire(instance_id=1, path="Lamps::lamp"):
    return sysml_pb2.DocumentObject(
        instance_id=instance_id,
        path=path,
        element=sysml_pb2.DocumentValue(element_id="Lamps::lamp", element_type="PartUsage"),
    )


def test_a_state_row_decodes_to_the_object_and_its_state(fake_service):
    """A row a States query answered stands for the object's usage and
    carries the object and the state; a state-valued cell decodes the same way."""
    wire = sysml_pb2.DocumentState(
        object=_lamp_wire(),
        machine="lp",
        name="run",
        state_path="on.run",
        state=sysml_pb2.DocumentValue(
            element_id="Lamps::LampMachine::on::light::run", element_type="StateUsage"
        ),
        region="light",
        enclosing=["on"],
    )
    response = sysml_pb2.RunDocumentQueryResponse(
        columns=[sysml_pb2.DocumentQueryColumn(name="self")],
        rows=[sysml_pb2.DocumentQueryRow(
            element=sysml_pb2.DocumentValue(state=wire),
            cells=[sysml_pb2.DocumentQueryCell(values=[sysml_pb2.DocumentValue(state=wire)])],
        )],
    )
    port, _ = fake_service(response=response)
    with Connection(port=port, auto_start=False) as conn:
        result = conn.load_from_content("package Demo;").run_document_query("Demo::Q")

    (row,) = result
    lamp = ObjectRef(id=1, path="Lamps::lamp", element=ElementRef("Lamps::lamp", "PartUsage"))
    expected = DocumentState(
        object=lamp,
        machine="lp",
        name="run",
        path="on.run",
        state=ElementRef("Lamps::LampMachine::on::light::run", "StateUsage"),
        region="light",
        enclosing=("on",),
    )
    assert row.state == expected
    assert row.object == lamp
    assert row.element == lamp.element
    assert row.verdict is None
    assert row.event is None
    assert row[0] == (expected,)
    assert str(row.state) == "Lamps::lamp.lp in on.run"


def test_an_event_row_decodes_to_the_trace_record(fake_service):
    """A row an Events query answered carries the record's kind, instant,
    object, machine, states, target, event, payload and choice; an event
    without an object is a record of the run as a whole."""
    at = sysml_pb2.DocumentValue(quantity=sysml_pb2.Quantity(
        real_magnitude=1.5, unit="s",
        unit_term=sysml_pb2.UnitTerm(
            scale_num=1, scale_den=1, factors=[sysml_pb2.UnitFactor(unit_id="SI::second", exponent=1)]
        ),
    ))
    accept = sysml_pb2.DocumentEvent(
        kind="accept", time=at, object=_lamp_wire(), machine="lp",
        event="Toggle", payload=["level = 2"], text="accept Toggle",
    )
    send = sysml_pb2.DocumentEvent(
        kind="send", time=at, object=_lamp_wire(), machine="lp",
        target=_lamp_wire(2, "#2"), event="Toggle", text="send Toggle to #2",
    )
    fired = sysml_pb2.DocumentEvent(
        kind="transition", time=at, object=_lamp_wire(), machine="lp",
        **{"from": "off"}, to="on", event="Toggle", text="off -> on",
    )
    choice = sysml_pb2.DocumentEvent(
        kind="choice", time=at, alternatives=["light", "fan"], taken="fan",
        text="choice: region order [fan, light]",
    )
    response = sysml_pb2.RunDocumentQueryResponse(
        columns=[sysml_pb2.DocumentQueryColumn(name="self")],
        rows=[
            sysml_pb2.DocumentQueryRow(
                element=sysml_pb2.DocumentValue(event=record),
                cells=[sysml_pb2.DocumentQueryCell(values=[sysml_pb2.DocumentValue(event=record)])],
            )
            for record in (accept, send, fired, choice)
        ],
    )
    port, _ = fake_service(response=response)
    with Connection(port=port, auto_start=False) as conn:
        result = conn.load_from_content("package Demo;").run_document_query("Demo::Q")

    lamp = ObjectRef(id=1, path="Lamps::lamp", element=ElementRef("Lamps::lamp", "PartUsage"))
    other = ObjectRef(id=2, path="#2", element=ElementRef("Lamps::lamp", "PartUsage"))
    when = Quantity(1.5, Unit(text="s", factors=(UnitFactor("SI::second", 1),)))
    rows = list(result)
    assert [row.event.kind for row in rows] == ["accept", "send", "transition", "choice"]
    assert rows[0].event == DocumentEvent(
        kind="accept", time=when, text="accept Toggle", object=lamp, machine="lp",
        event="Toggle", payload=("level = 2",),
    )
    assert rows[0].object == lamp
    assert rows[0].element == lamp.element
    assert rows[0].state is None
    assert rows[0].verdict is None
    assert rows[0][0] == (rows[0].event,)
    assert rows[1].event.target == other
    assert (rows[2].event.from_state, rows[2].event.to_state) == ("off", "on")
    assert rows[3].event.object is None
    assert rows[3].object is None
    assert rows[3].element == ElementRef("")
    assert (rows[3].event.alternatives, rows[3].event.taken) == (("light", "fan"), "fan")
    assert str(rows[0].event) == "1.5 [s]: accept Toggle"


def test_a_row_that_is_no_verdict_carries_none(fake_service):
    response = sysml_pb2.RunDocumentQueryResponse(
        rows=[sysml_pb2.DocumentQueryRow(
            element=sysml_pb2.DocumentValue(element_id="Demo::part", element_type="PartUsage"),
        )],
    )
    port, _ = fake_service(response=response)
    with Connection(port=port, auto_start=False) as conn:
        (row,) = conn.load_from_content("package Demo;").run_document_query("Demo::Q")
    assert row.verdict is None


def test_render_document_answers_the_markdown(fake_service):
    port, service = fake_service(markdown="# Report\n")
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        assert model.render_document("Demo::Doc") == "# Report\n"
    (request,) = service.requests
    assert request.model_hash == model.hash
    assert request.document_id == "Demo::Doc"
    assert request.form == ""


def test_render_document_asks_for_and_answers_the_html(fake_service):
    port, service = fake_service(html="<!DOCTYPE html>\n")
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        assert model.render_document("Demo::Doc", form="html") == "<!DOCTYPE html>\n"
    (request,) = service.requests
    assert request.form == "html"


def test_render_document_asks_for_and_answers_the_asciidoc(fake_service):
    port, service = fake_service(asciidoc="= R\n")
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        assert model.render_document("Demo::Doc", form="asciidoc") == "= R\n"
        with pytest.raises(ValueError):
            model.render_document("Demo::Doc", form="pdf")
    (request,) = service.requests
    assert request.form == "asciidoc"


def test_render_document_asciidoc_requires_its_own_capability(fake_service):
    port, service = fake_service(
        capabilities=(CAPABILITY_DOCUMENT_QUERY, CAPABILITY_RENDER_DOCUMENT), markdown="# R\n"
    )
    with Connection(port=port, auto_start=False) as conn:
        model = conn.load_from_content("package Demo;")
        with pytest.raises(MissingCapabilityError) as excinfo:
            model.render_document("Demo::Doc", form="asciidoc")
        assert excinfo.value.capability == CAPABILITY_RENDER_DOCUMENT_ASCIIDOC
        assert service.requests == []


@contextlib.contextmanager
def _service_holding_one_model():
    """A sysml-grpc whose model cache holds one model, so the next parse evicts it."""
    binary = next((b for b in GRPC_BINARIES if os.access(b, os.X_OK)), None)
    if binary is None:
        pytest.skip(f"no executable sysml-grpc in {GRPC_BINARIES}; run: make build-grpc")
    process = subprocess.Popen(
        [binary, "-port", "0", "-cache-size", "1", "-report-address"],
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        text=True,
    )
    try:
        address = process.stdout.readline().strip()
        if not address:
            pytest.fail("sysml-grpc reported no address")
        yield int(address.rsplit(":", 1)[1])
    finally:
        process.terminate()
        process.wait(timeout=10)


@pytest.fixture(scope="module")
def real_service():
    """Run the built sysml-grpc on an ephemeral port, or skip."""
    binary = next((b for b in GRPC_BINARIES if os.access(b, os.X_OK)), None)
    if binary is None:
        pytest.skip(f"no executable sysml-grpc in {GRPC_BINARIES}; run: make build-grpc")

    port = 51157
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


@pytest.fixture(scope="module")
def telescope():
    """The telescope fixture's source, read from the repo it tests."""
    with open(FIXTURE, encoding="utf-8") as f:
        return f.read()


@pytest.fixture(scope="module")
def garage():
    """The verdict fixture's source, read from the repo it tests."""
    with open(VERDICT_FIXTURE, encoding="utf-8") as f:
        return f.read()


@pytest.fixture(scope="module")
def garage_objects():
    """The object fixture's source, stamped so each test gets a model of its
    own: the service holds the objects it instantiates per model, and the
    model is its content's hash."""
    with open(OBJECT_FIXTURE, encoding="utf-8") as f:
        source = f.read()

    def stamped(tag):
        return f"{source}\n// {tag}\n"

    return stamped


@pytest.fixture(scope="module")
def lamps():
    """The state fixture's source, stamped per test as the object fixture is."""
    with open(STATE_FIXTURE, encoding="utf-8") as f:
        source = f.read()

    def stamped(tag):
        return f"{source}\n// {tag}\n"

    return stamped


@pytest.mark.integration
class TestDocumentsAgainstRealService:
    """The answers themselves, from the real engine."""

    def test_states_and_events_over_the_object_instantiate_built(self, real_service, lamps):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(lamps("states"))
            held = model.instantiate("Lamps::lamp")
            lamp = {"root": ObjectRef(path="Lamps::lamp")}
            states = model.run_document_query("Lamps::CurrentStates", bindings=lamp)
            off = model.run_document_query("Lamps::Off")
            steps = model.run_document_query("Lamps::Steps", bindings=lamp)
        assert states.columns == ("machine", "statePath", "region")
        (state,) = states
        assert state.state == DocumentState(
            object=ObjectRef(
                1, "Lamps::lamp", ElementRef("Lamps::lamp", "PartUsage"),
                population_generation(held),
            ),
            machine="lp", name="off", path="off",
            state=ElementRef("Lamps::LampMachine::off", "StateUsage"),
        )
        assert str(state.object) == "Lamps::lamp"
        assert (state[0], state[1], state[2]) == (("lp",), ("off",), ("",))
        assert [str(row.object) for row in off] == ["Lamps::lamp"]
        (entered,) = steps
        assert entered.event.kind == "entry"
        assert entered.event.state == "off"
        assert entered.event.object == state.state.object
        assert entered.event.time == Quantity(0.0, Unit(text="s", factors=(UnitFactor("SI::second", 1),)))
        assert entered[0] == (entered.event.time,)
        assert entered[1] == ("off",)

    def test_a_verdicts_query_checks_the_element_as_declared(self, real_service, garage):
        with Connection(port=real_service, auto_start=False) as conn:
            result = conn.load_from_content(garage).run_document_query(
                "Garage::Checks", bindings={"root": ElementRef("Garage::car")}
            )
        assert result.columns == ("path", "name", "verdict", "reason")
        by_text = {f"{row.verdict.text} on {row.verdict.path}": row for row in result}
        mass_ok = by_text["assert constraint massOk on Garage::car"]
        assert mass_ok.verdict.status == "holds"
        assert mass_ok.verdict.kind == "constraint"
        assert mass_ok.verdict.reason == ""
        assert mass_ok.element == ElementRef("Garage::Car::massOk", "AssertConstraintUsage")
        assert mass_ok[0] == ("Garage::car",)
        assert mass_ok[2] == ("holds",)
        power_low = by_text["assert constraint powerLow on Garage::car.engine"].verdict
        assert power_low.status == "violated"
        assert power_low.condition
        assert power_low.reason
        fits = by_text["assert constraint fits on Garage::car"].verdict
        assert fits.status == "undecided"
        assert "capacity" in fits.reason
        satisfied = by_text["satisfy strongEngine by car.engine on Garage::car.engine"]
        assert satisfied.verdict.kind == "satisfaction"
        assert satisfied.verdict.status == "holds"
        assert satisfied.verdict.verification == ("pass",)
        assert satisfied.element == ElementRef("", "SatisfyRequirementUsage")

    def test_a_query_binds_the_object_instantiate_built_by_id(
        self, real_service, garage_objects
    ):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(garage_objects("by id"))
            car = model.instantiate("Garage::car")
            result = model.run_document_query(
                "Garage::Parts", bindings={"root": ObjectRef(id=car.id)}
            )
        assert result.columns == ("name", "pressure")
        # Bound by id, the wheels are reached from "#<id>"; each is an object
        # of its own, standing for the usage it is held under.
        assert [str(row.object) for row in result] == [
            f"#{car.id}.wheels[1]", f"#{car.id}.wheels[2]",
        ]
        assert [row.element for row in result] == [
            ElementRef("Garage::Car::wheels", "PartUsage"),
            ElementRef("Garage::Car::wheels", "PartUsage"),
        ]
        assert len({row.object.id for row in result} | {car.id}) == 3
        assert [(row[0], row[1]) for row in result] == [
            (("wheels[1]",), (30,)), (("wheels[2]",), (30,)),
        ]
        assert result.rows[0].object.element == ElementRef("Garage::Car::wheels", "PartUsage")

    def test_a_query_binds_the_object_instantiate_built_by_path(
        self, real_service, garage_objects
    ):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(garage_objects("by path"))
            car = model.instantiate("Garage::car")
            whole = model.run_document_query(
                "Garage::Drive", bindings={"root": ObjectRef(path="car")}
            )
            wheel = model.run_document_query(
                "Garage::Pressure", bindings={"root": ObjectRef(path="car.wheels[2]")}
            )
            both = model.run_document_query(
                "Garage::Drive", bindings={"root": ObjectRef(id=car.id, path="Garage::car")}
            )
        (row,) = whole
        assert row.object == ObjectRef(
            car.id, "Garage::car", ElementRef("Garage::car", "PartUsage"), population_generation(car)
        )
        assert row.element == row.object.element
        assert row[0] == (1200,)
        assert [str(w) for w in row[1]] == ["Garage::car.wheels[1]", "Garage::car.wheels[2]"]
        assert {type(value) for value in row[1]} == {ObjectRef}
        assert {w.element for w in row[1]} == {ElementRef("Garage::Car::wheels", "PartUsage")}
        (row,) = wheel
        assert str(row.object) == "Garage::car.wheels[2]"
        assert row.object.id == whole.rows[0][1][1].id
        assert row.element == ElementRef("Garage::Car::wheels", "PartUsage")
        assert (row[0], row[1]) == (("wheels[2]",), (30,))
        assert both.rows == whole.rows

    def test_an_object_kept_across_an_eviction_and_reload_is_refused(self, garage_objects):
        with _service_holding_one_model() as port, Connection(port=port, auto_start=False) as conn:
            source = garage_objects("evicted")
            model = conn.load_from_content(source)
            car = model.instantiate("Garage::car")
            (row,) = model.run_document_query("Garage::Drive", bindings={"root": ObjectRef(path="car")})
            kept = row.object
            assert kept.generation == population_generation(car) != 0
            assert {wheel.generation for wheel in row[1]} == {kept.generation}

            conn.load_from_content("package Other;")
            model = conn.load_from_content(source)
            model.instantiate("Garage::spare")
            with pytest.raises(StaleInstanceError):
                model.run_document_query("Garage::Drive", bindings={"root": kept})

    def test_objects_enumerates_what_the_model_holds(self, real_service, garage_objects):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(garage_objects("objects"))
            before = model.run_document_query("Garage::Wheels")
            model.instantiate("Garage::car")
            model.instantiate("Garage::spare")
            after = model.run_document_query("Garage::Wheels")
        assert before.columns == ("pressure",)
        assert len(before) == 0
        assert [(str(row.object), row[0]) for row in after] == [
            ("Garage::spare", (20,)),
            ("Garage::car.wheels[1]", (30,)),
            ("Garage::car.wheels[2]", (30,)),
        ]

    def test_verdicts_over_the_object_instantiate_built(self, real_service, garage_objects):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(garage_objects("verdicts"))
            model.instantiate("Garage::car")
            model.instantiate("Garage::spare")
            car = model.run_document_query(
                "Garage::Checks", bindings={"root": ObjectRef(path="car")}
            )
            spare = model.run_document_query(
                "Garage::Checks", bindings={"root": ObjectRef(path="spare")}
            )
        assert car.columns == ("path", "verdict")
        assert [(row.verdict.text, row[0], row[1]) for row in car] == [
            ("assert constraint light", ("Garage::car",), ("holds",)),
            ("assert constraint inflated", ("Garage::car.wheels[1]",), ("holds",)),
            ("assert constraint inflated", ("Garage::car.wheels[2]",), ("holds",)),
        ]
        assert car.rows[0].element == ElementRef("Garage::Car::light", "AssertConstraintUsage")
        (row,) = spare
        assert row.verdict.status == "violated"
        assert row.verdict.path == "Garage::spare"
        assert row.verdict.reason

    def test_an_object_binding_the_model_cannot_reach_is_refused(
        self, real_service, garage_objects
    ):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(garage_objects("refused"))
            unpopulated = {"root": ObjectRef(id=1)}
            with pytest.raises(SymbolNotFoundError, match="holds no objects"):
                model.run_document_query("Garage::Parts", bindings=unpopulated)
            model.instantiate("Garage::car")
            unknown_id = {"root": ObjectRef(id=99)}
            with pytest.raises(SymbolNotFoundError, match="no object #99"):
                model.run_document_query("Garage::Parts", bindings=unknown_id)
            unknown_path = {"root": ObjectRef(path="spare")}
            with pytest.raises(SymbolNotFoundError, match="no instance of"):
                model.run_document_query("Garage::Parts", bindings=unknown_path)
            unknown_feature = {"root": ObjectRef(path="car.hood")}
            with pytest.raises(InvalidRequestError, match="hood"):
                model.run_document_query("Garage::Parts", bindings=unknown_feature)
            value_path = {"root": ObjectRef(path="car.mass")}
            with pytest.raises(InvalidRequestError, match="not an object"):
                model.run_document_query("Garage::Parts", bindings=value_path)
            malformed_path = {"root": ObjectRef(path="car..wheels")}
            with pytest.raises(InvalidRequestError, match="not an object reference"):
                model.run_document_query("Garage::Parts", bindings=malformed_path)
            disagreeing = {"root": ObjectRef(id=99, path="car")}
            with pytest.raises(InvalidRequestError, match="is object #"):
                model.run_document_query("Garage::Parts", bindings=disagreeing)

    def test_a_document_query_answers_typed_ordered_rows(self, real_service, telescope):
        with Connection(port=real_service, auto_start=False) as conn:
            result = conn.load_from_content(telescope).run_document_query(
                "Observatory::SubsystemTable",
                bindings={"root": ElementRef("Observatory::telescope")},
            )
        assert result.columns == ("name", "mass")
        assert [row.element.id for row in result] == [
            "Observatory::telescope::baffle|shroud *tricky*",
            "Observatory::telescope::mount",
            "Observatory::telescope::optics",
            "Observatory::telescope::segmentControl",
        ]
        assert [row[0] for row in result] == [
            ("baffle|shroud *tricky*",), ("mount",), ("optics",), ("segmentControl",),
        ]
        assert [row[1] for row in result] == [(1.5,), (15.0,), (8.5,), (20.0,)]
        assert {row.element.type for row in result} == {"PartUsage"}

    def test_queries_answer_as_result_views(self, real_service):
        with open(RESULT_VIEW_FIXTURE, encoding="utf-8") as f:
            source = f.read()
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(source)
            named = model.run_document_query(
                "Probe::Self", bindings={"root": ElementRef("Probe::probe::antenna")}, as_view=True)
            assert "view self : QueryResult" in named.result_view
            assert "expose Probe::probe::antenna;" in named.result_view
            assert 'attribute :>> query = "Probe::Self root=Probe::probe::antenna";' in named.result_view
            assert model.run_document_query("Probe::NoStates").result_view == ""

            selected = model.query(oslc='sysml:name="camera"', as_view=True)
            assert [e.id for e in selected] == ["Probe::probe::camera"]
            assert "expose Probe::probe::camera;" in selected.result_view
            assert model.query(oslc='sysml:name="camera"').result_view == ""

            # A path or model error is an outcome: its view rides the error.
            with pytest.raises(InvalidRequestError) as unknown:
                model.query(oslc='sysml:nme="camera"', as_view=True)
            assert "Outcome::pathError" in unknown.value.result_view
            with pytest.raises(OpenSysMLError) as twin:
                model.run_document_query("Probe::Twin", as_view=True)
            assert "Outcome::modelError" in twin.value.result_view
            with pytest.raises(OpenSysMLError) as unasked:
                model.run_document_query("Probe::Twin")
            assert not hasattr(unasked.value, "result_view")

    def test_a_result_view_renders_as_a_document(self, real_service):
        with open(RESULT_VIEW_FIXTURE, encoding="utf-8") as f:
            source = f.read()
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(source)
            rendered = model.render_view("Probe::heavy", form="markdown")
            assert [(f.name, f.value) for f in rendered.header] == [
                ("query", "Probe::Self root=Probe::probe::antenna"),
                ("source", "probe.sysml"),
                ("outcome", "established"),
                ("provenance", "urn:prov:bundle:heavy"),
            ]
            assert rendered.rows[0].cells[0] == "Probe::probe::antenna"
            assert "| Probe::probe::antenna | part | Payload | Probe::probe |" in rendered.text
            assert model.render_view("Probe::heavy").text == ""
            with pytest.raises(InvalidRequestError, match='unknown rendering form "html"'):
                model.render_view("Probe::plain", form="html")

    def test_a_query_expression_runs_in_place_of_a_name(self, real_service, telescope):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(telescope)
            result = model.run_document_query(
                inline_query='Project(WhereType(Descendants(Observatory::telescope), "PartUsage"), ("name", "mass"))'
            )
            assert result.columns == ("name", "mass")
            assert len(result) == 4
            with pytest.raises(InvalidRequestError, match=r"inline query 1:\d+"):
                model.run_document_query(inline_query='Project(Named("Observatory") ("name"))')

    def test_a_query_matching_nothing_answers_columns_and_no_rows(
        self, real_service, telescope
    ):
        with Connection(port=real_service, auto_start=False) as conn:
            result = conn.load_from_content(telescope).run_document_query(
                "Observatory::MissingSubsystems",
                bindings={"root": ElementRef("Observatory::telescope")},
            )
        assert result.columns == ("name", "mass")
        assert len(result) == 0

    def test_a_rendered_document_is_the_renderer_s_golden(self, real_service, telescope):
        with open(GOLDEN, encoding="utf-8") as f:
            golden = f.read()
        with Connection(port=real_service, auto_start=False) as conn:
            markdown = conn.load_from_content(telescope).render_document(
                "Observatory::MassReport"
            )
        assert markdown == golden

    def test_a_rendered_html_document_is_the_renderer_s_golden(self, real_service, telescope):
        with open(HTML_GOLDEN, encoding="utf-8") as f:
            golden = f.read()
        with Connection(port=real_service, auto_start=False) as conn:
            html = conn.load_from_content(telescope).render_document(
                "Observatory::MassReport", form="html"
            )
        assert html == golden

    def test_a_rendered_view_carries_ports_edges_and_origins(self, real_service):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load(VIEW_FIXTURE)
            rendered = model.render_view("RenderViewDemo::connections")
        assert rendered.kind == "interconnection"
        assert len(rendered.edges) == 1
        assert rendered.edges[0].from_port
        assert rendered.edges[0].to_port
        assert all(node.origin is not None for node in rendered.nodes)

    @pytest.mark.parametrize(
        ("view_name", "service_message"),
        [
            ("RenderViewDemo::Missing", "no view named RenderViewDemo::Missing"),
            (
                "#interconnection:Nope",
                "#interconnection:Nope: Nope names nothing in this model",
            ),
        ],
    )
    def test_a_missing_view_preserves_its_name_and_service_message(
        self, real_service, view_name, service_message
    ):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load(VIEW_FIXTURE)
            with pytest.raises(ViewNotFoundError) as excinfo:
                model.render_view(view_name)
        error = excinfo.value
        assert error.name == view_name
        assert str(error) == service_message
        assert error.suggestions == []
        assert error.code == grpc.StatusCode.NOT_FOUND
        assert isinstance(error, SymbolNotFoundError)
        assert isinstance(error, KeyError)

    def test_a_render_view_with_an_unknown_model_hash_is_model_not_found(self, real_service):
        with Connection(port=real_service, auto_start=False) as conn:
            with pytest.raises(ModelNotFoundError) as excinfo:
                conn.render_view("unknown-render-view-model-hash", "Demo::View")
        assert excinfo.value.code == grpc.StatusCode.NOT_FOUND

    def test_an_unknown_query_raises_symbol_not_found(self, real_service, telescope):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(telescope)
            with pytest.raises(SymbolNotFoundError):
                model.run_document_query("Observatory::NoSuchQuery")

    def test_a_symbol_that_is_not_a_query_is_refused(self, real_service, telescope):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(telescope)
            with pytest.raises(InvalidRequestError, match="not a document query"):
                model.run_document_query("Observatory::Subsystem")

    def test_a_symbol_that_is_not_a_document_is_refused(self, real_service, telescope):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(telescope)
            with pytest.raises(InvalidRequestError, match="not a document"):
                model.render_document("Observatory::SubsystemTable")

    def test_a_wrong_binding_is_refused_with_the_engine_s_message(
        self, real_service, telescope
    ):
        with Connection(port=real_service, auto_start=False) as conn:
            model = conn.load_from_content(telescope)
            bindings = {"depth": 3, "root": ElementRef("Observatory::telescope")}
            with pytest.raises(InvalidRequestError):
                model.run_document_query("Observatory::SubsystemTable", bindings=bindings)

    def test_an_evicted_model_raises_this_library_s_error(self, real_service):
        with Connection(port=real_service, auto_start=False) as conn:
            with pytest.raises(ModelNotFoundError):
                conn.run_document_query("deadbeef", "Observatory::SubsystemTable")
            with pytest.raises(ModelNotFoundError):
                conn.render_document("deadbeef", "Observatory::MassReport")
