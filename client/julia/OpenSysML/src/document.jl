struct DocumentVerdict
    assertion::ElementRef
    kind::String
    text::String
    path::String
    status::String
    condition::String
    reason::String
    verification::Vector{String}
end
Base.show(io::IO, verdict::DocumentVerdict) =
    print(io, "$(verdict.text)$(isempty(verdict.path) ? "" : " on $(verdict.path)"): $(verdict.status)")

struct DocumentState
    object::ObjectRef
    machine::String
    name::String
    path::String
    state::Union{Nothing,ElementRef}
    region::String
    enclosing::Vector{String}
end
Base.show(io::IO, state::DocumentState) =
    print(io, "$(state.object).$(state.machine) in $(state.path)")

"""The states, context, simulation time, and optional trace from one machine run."""
struct StateRun
    states_visited::Vector{String}
    final_context::Dict{String,Any}
    final_time::Float64
    trace::Vector{DocumentEvent}
    trace_dropped::Int
    order_dependent::Dict{String,Int}
    diagnostics::Vector{Diagnostic}
end
StateRun(states, context, time, trace, dropped) =
    StateRun(states, context, time, trace, dropped, Dict{String,Int}(), Diagnostic[])

struct DocumentRow
    element::ElementRef
    cells::Vector{Vector{Any}}
    verdict::Union{Nothing,DocumentVerdict}
    object::Union{Nothing,ObjectRef}
    state::Union{Nothing,DocumentState}
    event::Union{Nothing,DocumentEvent}
end
DocumentRow(element, cells; verdict=nothing, object=nothing, state=nothing, event=nothing) =
    DocumentRow(element, Vector{Any}[Any[cell...] for cell in cells], verdict, object, state, event)
Base.getindex(row::DocumentRow, index::Int) = row.cells[index]

struct DocumentQueryResult
    columns::Vector{String}
    rows::Vector{DocumentRow}
    result_view::String
end
DocumentQueryResult(columns, rows) = DocumentQueryResult(columns, rows, "")
Base.iterate(result::DocumentQueryResult, state...) = iterate(result.rows, state...)
Base.length(result::DocumentQueryResult) = length(result.rows)

struct RenderSpan
    file::String
    start_line::Int
    start_col::Int
    end_line::Int
    end_col::Int
end

struct RenderPort
    id::String
    name::String
    type::String
    direction::String
    """The declared feature's EffectiveID, the id a written form's `{id}` anchor carries."""
    element_id::String
end

struct RenderGeometry
    x::Float64
    y::Float64
    width::Float64
    height::Float64
    has_size::Bool
    collapsed::Bool
    unplaced::Bool
    keyword_hidden::Bool
end

struct RenderStyle
    fill::String
    line::String
    text::String
    font::String
    font_size::Float64
    bold::Bool
    italic::Bool
    line_width::Float64
end

struct RenderPoint
    x::Float64
    y::Float64
end

struct RenderNode
    id::String
    kind::String
    name::String
    name_synthesized::Bool
    type::String
    detail::String
    text::String
    stand_in::Bool
    parent::String
    compartment::String
    ports::Vector{RenderPort}
    origin::Union{Nothing,RenderSpan}
    geometry::Union{Nothing,RenderGeometry}
    style::Union{Nothing,RenderStyle}
    """The declared element's EffectiveID, the id a written form's `{id}` anchor carries."""
    element_id::String
end

struct RenderEdge
    """The connection's EffectiveID, the id a written form's `{id}` anchor carries."""
    element_id::String
    from::String
    to::String
    from_port::String
    to_port::String
    label::String
    name::String
    kind::String
    origin::Union{Nothing,RenderSpan}
    route::Vector{RenderPoint}
    style::Union{Nothing,RenderStyle}
end

struct RenderCanvas
    unit::String
    width::Float64
    height::Float64
    has_size::Bool
end

struct RenderRow
    cells::Vector{String}
    origin::Union{Nothing,RenderSpan}
end

struct RenderNote
    text::String
    anchor::String
    edge_from::String
    edge_to::String
    x::Float64
    y::Float64
    width::Float64
    height::Float64
    has_size::Bool
    origin::Union{Nothing,RenderSpan}
end

struct RenderFrame
    name::String
    type::String
    exposes::Vector{String}
    filters::Vector{String}
    annotations::Vector{String}
end

struct RenderHeaderField
    name::String
    value::String
end

struct RenderedView
    view::String
    kind::String
    stated::String
    nodes::Vector{RenderNode}
    edges::Vector{RenderEdge}
    columns::Vector{String}
    rows::Vector{RenderRow}
    canvas::Union{Nothing,RenderCanvas}
    notes::Vector{RenderNote}
    notices::Vector{String}
    shown::Vector{String}
    frame::Union{Nothing,RenderFrame}
    text::String
    header::Vector{RenderHeaderField}
end
RenderedView(view, kind, stated, nodes, edges, columns, rows, canvas, notes, notices, shown) =
    RenderedView(view, kind, stated, nodes, edges, columns, rows, canvas, notes, notices, shown,
                 nothing, "", RenderHeaderField[])

function _document_ref(raw)
    ElementRef(String(get(raw, "elementId", get(raw, "id", ""))),
               String(get(raw, "elementType", get(raw, "type", ""))))
end
function _document_object(raw)
    element_raw = get(raw, "element", nothing)
    ObjectRef(parse(Int64, string(get(raw, "instanceId", 0))), String(get(raw, "path", "")),
        element_raw isa AbstractDict ? _document_ref(element_raw) : nothing,
        parse(Int64, string(get(raw, "generation", 0))))
end

function _document_value(raw)
    haskey(raw, "elementId") && return ElementRef(String(raw["elementId"]), String(get(raw, "elementType", "")))
    haskey(raw, "stringValue") && return String(raw["stringValue"])
    haskey(raw, "intValue") && return parse(Int64, string(raw["intValue"]))
    haskey(raw, "bigIntValue") && return parse_big_integer(string(raw["bigIntValue"]))
    haskey(raw, "rationalValue") && return parse_rational(raw["rationalValue"])
    haskey(raw, "realValue") && return asreal(raw["realValue"])
    haskey(raw, "boolValue") && return Bool(raw["boolValue"])
    haskey(raw, "infinity") && return Infinity()
    haskey(raw, "quantity") && return decode_quantity(raw["quantity"])
    if haskey(raw, "object")
        return _document_object(raw["object"])
    elseif haskey(raw, "verdict")
        v = raw["verdict"]
        a = get(v, "assertion", Dict{String,Any}())
        assertion = ElementRef(String(get(a, "elementId", "")),
                               String(get(a, "elementType", "")))
        return DocumentVerdict(assertion, String(get(v, "kind", "")),
            String(get(v, "text", "")), String(get(v, "path", "")),
            String(get(v, "verdict", "")), String(get(v, "condition", "")),
            String(get(v, "reason", "")), String[String(x) for x in get(v, "verification", Any[])])
    elseif haskey(raw, "state")
        v = raw["state"]
        obj = _document_object(get(v, "object", Dict{String,Any}()))
        state_raw = get(v, "state", nothing)
        return DocumentState(obj, String(get(v, "machine", "")), String(get(v, "name", "")),
            String(get(v, "statePath", "")), state_raw isa AbstractDict ? _document_value(state_raw) : nothing,
            String(get(v, "region", "")), String[String(x) for x in get(v, "enclosing", Any[])])
    elseif haskey(raw, "event")
        v = raw["event"]
        obj_raw = get(v, "object", nothing)
        target_raw = get(v, "target", nothing)
        time_raw = get(v, "time", Dict{String,Any}())
        time = haskey(time_raw, "quantity") ? decode_quantity(time_raw["quantity"]) :
               haskey(time_raw, "realValue") ? asreal(time_raw["realValue"]) :
               haskey(time_raw, "intValue") ? parse(Int64, string(time_raw["intValue"])) : 0.0
        return DocumentEvent(String(get(v, "kind", "")), time, String(get(v, "text", "")),
            obj_raw isa AbstractDict ? _document_object(obj_raw) : nothing,
            String(get(v, "machine", "")), String(get(v, "state", "")),
            String(get(v, "from", "")), String(get(v, "to", "")),
            target_raw isa AbstractDict ? _document_object(target_raw) : nothing,
            String(get(v, "event", "")), String[String(x) for x in get(v, "payload", Any[])],
            String[String(x) for x in get(v, "alternatives", Any[])], String(get(v, "taken", "")),
            parse(Int64, string(get(v, "token", 0))), Int(get(v, "step", 0)),
            String(get(v, "feature", "")),
            haskey(v, "value") ? decode_value(v["value"]) : nothing)
    end
    throw(UnsupportedValueError("unknown document value arm"))
end

function _document_row(raw)
    cells = Vector{Any}[Any[_document_value(v) for v in get(cell, "values", Any[])]
                        for cell in get(raw, "cells", Any[])]
    element_raw = get(raw, "element", Dict{String,Any}())
    element = ElementRef("", String(get(element_raw, "elementType", "")))
    verdict = nothing
    object = nothing
    state = nothing
    event = nothing
    if haskey(element_raw, "verdict")
        verdict = _document_value(element_raw)
        element = verdict.assertion
    elseif haskey(element_raw, "object")
        object = _document_value(element_raw)
        element = something(object.element, ElementRef(""))
    elseif haskey(element_raw, "state")
        state = _document_value(element_raw)
        object = state.object
        element = something(object.element, ElementRef(""))
    elseif haskey(element_raw, "event")
        event = _document_value(element_raw)
        object = event.object
        element = object === nothing ? ElementRef("") : something(object.element, ElementRef(""))
    elseif haskey(element_raw, "elementId")
        element = _document_value(element_raw)
    end
    DocumentRow(element, cells; verdict=verdict, object=object, state=state, event=event)
end

"""Encode element, object, and scalar bindings for a document query."""
function build_document_bindings(bindings=Dict())
    result = Any[]
    for (parameter, bound) in pairs(bindings)
        values = bound isa AbstractVector || bound isa Tuple ? bound : (bound,)
        encoded = Any[]
        for value in values
            wire = if value isa ElementRef
                Dict{String,Any}("elementId" => value.id)
            elseif value isa ObjectRef
                (value.id != 0 || !isempty(value.path)) ||
                    throw(DocumentQueryError("binding $(repr(parameter)) cannot carry $(repr(value)): an object is bound by id or by path; neither was given"))
                Dict{String,Any}("object" => Dict("instanceId" => string(value.id), "path" => value.path,
                                                  "generation" => string(value.generation)))
            elseif value isa Bool
                Dict{String,Any}("boolValue" => value)
            elseif value isa AbstractString
                Dict{String,Any}("stringValue" => String(value))
            elseif value isa Integer
                Dict{String,Any}(integer_arm(value, "intValue", "bigIntValue"))
            elseif value isa Rational
                Dict{String,Any}(rational_arm(value, "rationalValue"))
            elseif value isa AbstractFloat
                Dict{String,Any}("realValue" => Float64(value))
            elseif value isa Quantity
                !isempty(value.unit) && value.unit_term === nothing &&
                    throw(DocumentQueryError("binding $(repr(parameter)) cannot carry $(repr(value)): a named unit needs its unit term"))
                Dict{String,Any}("quantity" => encode_quantity(value))
            elseif value isa DocumentVerdict
                throw(DocumentQueryError("binding $(repr(parameter)) cannot carry $(repr(value)): a verdict is answered by queries, not bound to them"))
            elseif value isa DocumentState || value isa DocumentEvent
                what = value isa DocumentState ? "a state" : "an event"
                throw(DocumentQueryError("binding $(repr(parameter)) cannot carry $(repr(value)): $(what) row is answered by queries, not bound to them"))
            else
                throw(DocumentQueryError("binding $(repr(parameter)) cannot carry $(repr(value)): a binding is a str, int, float, bool, Quantity, ElementRef or ObjectRef"))
            end
            push!(encoded, wire)
        end
        push!(result, Dict{String,Any}("parameter" => String(parameter), "values" => encoded))
    end
    result
end

# Whether a wire binding sends an exact Rational, which needs rational_values.
_binding_holds_rational(binding) = any(binding["values"]) do value
    haskey(value, "rationalValue") ||
        (haskey(value, "quantity") && haskey(value["quantity"], "rationalMagnitude"))
end

# Whether a wire binding sends an Integer beyond int64, which needs big_int_values.
_binding_holds_big_int(binding) = any(binding["values"]) do value
    haskey(value, "bigIntValue") ||
        (haskey(value, "quantity") && haskey(value["quantity"], "bigIntMagnitude"))
end

"""
    run_document_query(model, query_id; bindings=Dict())
    run_document_query(model; inline_query, bindings=Dict())

Run a document query the model declares by name, or a query expression written
in place of a name (`inline_query`, the result expression of a `calc def`
specializing `DocumentQueries::Query`; needs the `inline_document_query`
capability), with optional parameter bindings.
"""
function run_document_query(model::Model, query_id::AbstractString; bindings=Dict(), as_view::Bool=false)
    _run_document_query(model, Dict{String,Any}("queryId" => String(query_id)), bindings,
                        (CAPABILITY_DOCUMENT_QUERY,), as_view)
end

function run_document_query(model::Model; inline_query::AbstractString, bindings=Dict(), as_view::Bool=false)
    _run_document_query(model, Dict{String,Any}("inlineQuery" => String(inline_query)), bindings,
                        (CAPABILITY_INLINE_DOCUMENT_QUERY, CAPABILITY_DOCUMENT_QUERY), as_view)
end

function _run_document_query(model::Model, query::Dict{String,Any}, bindings, capabilities, as_view)
    conn = model.connection
    as_view && (capabilities = (capabilities..., CAPABILITY_QUERY_RESULT_VIEW))
    _require_capabilities(conn, capabilities)
    wire = build_document_bindings(bindings)
    any(_binding_holds_big_int, wire) && require_capability(conn, CAPABILITY_BIG_INT_VALUES)
    has_capability(conn, CAPABILITY_RATIONAL_VALUES) || rationals_as_reals!(wire)
    any(_binding_holds_rational, wire) && require_capability(conn, CAPABILITY_RATIONAL_VALUES)
    request = merge(Dict{String,Any}("modelHash" => model.hash, "bindings" => wire), query)
    as_view && (request["asView"] = true)
    answer = _translate(; not_found=SymbolNotFoundError,
        capabilities, connection=conn) do
        call(conn, "RunDocumentQuery", request)
    end
    DocumentQueryResult(String[String(get(c, "name", "")) for c in get(answer, "columns", Any[])],
        DocumentRow[_document_row(row) for row in get(answer, "rows", Any[])],
        String(get(answer, "resultView", "")))
end

struct RenderedDocument
    content::String
    form::String
    file_name::String
end

"""Render a document as text, or with `with_file_name=true` also return its published file name."""
function render_document(model::Model, document_id::AbstractString; form="markdown",
                         with_file_name::Bool=false)
    form in ("markdown", "html", "asciidoc") ||
        throw(ArgumentError("form must be 'markdown', 'html' or 'asciidoc'"))
    conn = model.connection
    caps = form == "html" ? (CAPABILITY_RENDER_DOCUMENT, CAPABILITY_RENDER_DOCUMENT_HTML) :
        form == "asciidoc" ? (CAPABILITY_RENDER_DOCUMENT, CAPABILITY_RENDER_DOCUMENT_ASCIIDOC) :
        (CAPABILITY_RENDER_DOCUMENT,)
    with_file_name && (caps = (caps..., CAPABILITY_RENDER_DOCUMENT_FILE_NAME))
    foreach(c -> require_capability(conn, c), caps)
    answer = _translate(; not_found=SymbolNotFoundError, capabilities=caps,
        connection=conn) do
        call(conn, "RenderDocument", Dict{String,Any}("modelHash" => model.hash,
            "documentId" => String(document_id), "form" => form == "markdown" ? "" : form))
    end
    content = String(get(answer, form, ""))
    with_file_name ? RenderedDocument(content, form, String(get(answer, "fileName", ""))) : content
end

_render_string(raw, field) = String(get(raw, field, ""))
_render_float(raw, field) = Float64(get(raw, field, 0))
_render_bool(raw, field) = Bool(get(raw, field, false))

function _render_span(raw)
    raw isa AbstractDict || return nothing
    RenderSpan(_render_string(raw, "file"), Int(get(raw, "startLine", 0)),
        Int(get(raw, "startCol", 0)), Int(get(raw, "endLine", 0)), Int(get(raw, "endCol", 0)))
end

function _render_geometry(raw)
    raw isa AbstractDict || return nothing
    RenderGeometry(_render_float(raw, "x"), _render_float(raw, "y"),
        _render_float(raw, "width"), _render_float(raw, "height"),
        _render_bool(raw, "hasSize"), _render_bool(raw, "collapsed"),
        _render_bool(raw, "unplaced"), _render_bool(raw, "keywordHidden"))
end

function _render_style(raw)
    raw isa AbstractDict || return nothing
    RenderStyle(_render_string(raw, "fill"), _render_string(raw, "line"),
        _render_string(raw, "text"), _render_string(raw, "font"),
        _render_float(raw, "fontSize"), _render_bool(raw, "bold"), _render_bool(raw, "italic"),
        _render_float(raw, "lineWidth"))
end

function rendered_view_result(raw)
    nodes = RenderNode[]
    for node in get(raw, "nodes", Any[])
        ports = RenderPort[RenderPort(_render_string(port, "id"), _render_string(port, "name"),
            _render_string(port, "type"), _render_string(port, "direction"),
            _render_string(port, "elementId"))
            for port in get(node, "ports", Any[])]
        push!(nodes, RenderNode(_render_string(node, "id"), _render_string(node, "kind"),
            _render_string(node, "name"), _render_bool(node, "nameSynthesized"),
            _render_string(node, "type"), _render_string(node, "detail"),
            _render_string(node, "text"), _render_bool(node, "standIn"),
            _render_string(node, "parent"), _render_string(node, "compartment"), ports,
            _render_span(get(node, "origin", nothing)),
            _render_geometry(get(node, "geometry", nothing)),
            _render_style(get(node, "style", nothing)),
            _render_string(node, "elementId")))
    end
    edges = RenderEdge[RenderEdge(_render_string(edge, "elementId"),
        _render_string(edge, "from"), _render_string(edge, "to"),
        _render_string(edge, "fromPort"), _render_string(edge, "toPort"),
        _render_string(edge, "label"), _render_string(edge, "name"),
        _render_string(edge, "kind"), _render_span(get(edge, "origin", nothing)),
        RenderPoint[RenderPoint(_render_float(point, "x"), _render_float(point, "y"))
            for point in get(edge, "route", Any[])],
        _render_style(get(edge, "style", nothing))) for edge in get(raw, "edges", Any[])]
    rows = RenderRow[RenderRow(String[String(cell) for cell in get(row, "cells", Any[])],
        _render_span(get(row, "origin", nothing))) for row in get(raw, "rows", Any[])]
    notes = RenderNote[RenderNote(_render_string(note, "text"), _render_string(note, "anchor"),
        _render_string(note, "edgeFrom"), _render_string(note, "edgeTo"),
        _render_float(note, "x"), _render_float(note, "y"), _render_float(note, "width"),
        _render_float(note, "height"), _render_bool(note, "hasSize"),
        _render_span(get(note, "origin", nothing))) for note in get(raw, "notes", Any[])]
    canvas_raw = get(raw, "canvas", nothing)
    canvas = canvas_raw isa AbstractDict ?
        RenderCanvas(_render_string(canvas_raw, "unit"), _render_float(canvas_raw, "width"),
            _render_float(canvas_raw, "height"), _render_bool(canvas_raw, "hasSize")) : nothing
    frame_raw = get(raw, "frame", nothing)
    frame = frame_raw === nothing ? nothing : RenderFrame(
        _render_string(frame_raw, "name"), _render_string(frame_raw, "type"),
        String[get(frame_raw, "exposes", ())...], String[get(frame_raw, "filters", ())...],
        String[get(frame_raw, "annotations", ())...])
    RenderedView(_render_string(raw, "view"), _render_string(raw, "kind"),
        _render_string(raw, "stated"), nodes, edges,
        String[String(c) for c in get(raw, "columns", Any[])], rows, canvas, notes,
        String[String(n) for n in get(raw, "notices", Any[])],
        String[String(n) for n in get(raw, "shown", Any[])], frame, _render_string(raw, "text"),
        RenderHeaderField[RenderHeaderField(_render_string(h, "name"), _render_string(h, "value"))
                          for h in get(raw, "header", ())])
end

"""
Render a named view with minimal or full ports. `show` names the optional
notation elements to draw besides those the view's rendering shows
(`"edge-labels"`, `"all"`, ...); the service refuses a name it does not know.
`compartments` says how a tree rendering folds owned members into compartment
rows: `"positioned"` (the default: only the layout-less members of a tree some
Layout positions), `"most"` or `"ports"`; a folded node names its `compartment`.
`roles` says how the actors and subjects of cases are drawn: `"separate"` (the
default: each role of each case a node of its own) or `"shared"` (those with the
same name and type in several cases one node associated with each of them).
"""
function render_view(model::Model, view_name::AbstractString; ports="minimal", show=String[],
                     depth::Integer=0, compartments::AbstractString="",
                     roles::AbstractString="separate", form::AbstractString="",
                     palette::AbstractString="", style::AbstractString="", lines::AbstractString="",
                     direction::AbstractString="", link::AbstractString="", unplaced::AbstractString="")
    ports in ("minimal", "full") || throw(ArgumentError("ports must be 'minimal' or 'full'"))
    roles in ("separate", "shared") || throw(ArgumentError("roles must be 'separate' or 'shared'"))
    depth >= 0 || throw(ArgumentError("depth must be a non-negative integer"))
    conn = model.connection
    capabilities = roles == "separate" ? (CAPABILITY_RENDER_VIEW,) :
        (CAPABILITY_RENDER_VIEW, CAPABILITY_RENDER_VIEW_ROLES)
    options = (form=form, palette=palette, style=style, lines=lines, direction=direction,
               link=link, unplaced=unplaced)
    any(x -> !isempty(x), options) && (capabilities = (capabilities..., CAPABILITY_RENDER_VIEW_FORM))
    form in ("html", "asciidoc") && (capabilities = (capabilities..., CAPABILITY_QUERY_RESULT_VIEW))
    foreach(capability -> require_capability(conn, capability), capabilities)
    request = Dict{String,Any}("modelHash" => model.hash, "view" => String(view_name),
        "ports" => ports == "minimal" ? "" : ports, "show" => String[String(s) for s in show],
        "depth" => Int(depth), "compartments" => String(compartments),
        "roles" => roles == "separate" ? "" : String(roles))
    for (key, value) in pairs(options)
        isempty(value) || (request[String(key)] = String(value))
    end
    answer = _translate(; not_found=(message, _) ->
        SymbolNotFoundError(view_name; service_message=message),
        capabilities=capabilities, connection=conn) do
        call(conn, "RenderView", request)
    end
    rendered_view_result(answer)
end

"""
The lowered graph of an action or state machine and of every behavior it
performs, in the canonical `graphs:<version>` JSON form an external analysis
engine is sent.
"""
struct Graphs
    content::String
    version::Int
    subject::String
end

"""Export the lowered graph of an action or state machine as `graphs:1` JSON."""
function export_graphs(model::Model, subject::AbstractString)
    conn = model.connection
    require_capability(conn, CAPABILITY_EXPORT_GRAPHS)
    answer = _translate(; not_found=(message, _) ->
        SymbolNotFoundError(subject; service_message=message),
        capabilities=(CAPABILITY_EXPORT_GRAPHS,), connection=conn) do
        call(conn, "ExportGraphs", Dict{String,Any}("modelHash" => model.hash,
            "subject" => String(subject)))
    end
    Graphs(_render_string(answer, "content"), Int(get(answer, "version", 0)),
        _render_string(answer, "subject"))
end
