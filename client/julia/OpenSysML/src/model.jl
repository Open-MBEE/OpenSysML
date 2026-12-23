"""Languages inline content may be declared in: a notation, or a graph of the model."""
const LANGUAGES = ("sysml", "kerml", "api-json", "ttl")

"""The `LANGUAGES` that are a graph of the model, which need `parse_graph_formats`."""
const GRAPH_LANGUAGES = ("api-json", "ttl")

_language_error() = ArgumentError("language must be 'sysml', 'kerml', 'api-json' or 'ttl'")

# Whether the service reads the file at `path` as a Turtle graph. A .json path is a graph
# every service reads, so it needs no capability.
_is_graph_path(path::AbstractString) = lowercase(splitext(path)[2]) in (".ttl", ".turtle")

"""
A path-backed or inline document passed to `parse_sources`. A path's extension says what the
file holds: notation, or a graph of the model (`.json`, `.ttl`, `.turtle`). Inline content is
SysML unless `language` names one of `LANGUAGES`.
"""
struct SourceDocument
    path::Union{Nothing,String}
    content::Union{Nothing,String}
    name::String
    language::Union{Nothing,String}
    function SourceDocument(path, content, name, language)
        (path === nothing) != (content === nothing) ||
            throw(ArgumentError("a source document is either a file path or inline content"))
        if path !== nothing
            isempty(path) && throw(ArgumentError("a file document needs a path"))
            isempty(name) || throw(ArgumentError("a file document is named by its path"))
            language === nothing || throw(ArgumentError("language applies to inline content"))
        else
            isempty(name) && throw(ArgumentError("inline content needs a name"))
            language === nothing || language in LANGUAGES || throw(_language_error())
        end
        new(path, content, name, language)
    end
end

SourceDocument(path::AbstractString) = SourceDocument(String(path), nothing, "", nothing)

# Whether the service reads the document as a graph of the model.
_is_graph(doc::SourceDocument) =
    doc.path !== nothing ? _is_graph_path(doc.path) : doc.language in GRAPH_LANGUAGES
SourceDocument(name::AbstractString, content::AbstractString; language=nothing) =
    SourceDocument(nothing, String(content), String(name),
                   language === nothing ? nothing : String(language))
SourceDocument(; path=nothing, content=nothing, name="", language=nothing) =
    SourceDocument(path === nothing ? nothing : String(path),
                   content === nothing ? nothing : String(content), String(name),
                   language === nothing ? nothing : String(language))
document_name(doc::SourceDocument) = doc.path === nothing ? doc.name : doc.path

function source_documents(documents)
    (documents isa AbstractString || documents isa SourceDocument ||
     documents isa Pair || documents isa Tuple) &&
        throw(ArgumentError("parse_sources takes a sequence of documents; write one document as [document]"))
    result = SourceDocument[]
    for (position, document) in enumerate(documents)
        if document isa SourceDocument
            push!(result, document)
        elseif document isa AbstractString
            push!(result, SourceDocument(document))
        elseif document isa Pair && first(document) isa AbstractString && last(document) isa AbstractString
            push!(result, SourceDocument(first(document), last(document)))
        elseif document isa Tuple && length(document) == 2 &&
               all(part -> part isa AbstractString, document)
            push!(result, SourceDocument(document[1], document[2]))
        else
            throw(ArgumentError("document $(position) is not a path, (name, content) pair, or SourceDocument"))
        end
    end
    isempty(result) && throw(ArgumentError("parse_sources needs at least one document"))
    names = document_name.(result)
    length(unique(names)) == length(names) ||
        throw(ArgumentError("two documents are named $(repr(first(name for name in names if count(==(name), names) > 1)))"))
    result
end

struct Model
    connection::Connection
    hash::String
    diagnostics::Vector{Diagnostic}
    documents::Vector{String}
    roots::Vector{Any}
    source_path::Union{Nothing,String}
    affected::Vector{String}
end
Model(conn::Connection, hash::AbstractString, diags::Vector{Diagnostic}) =
    Model(conn, String(hash), diags, String[], Any[], nothing, String[])
Model(conn::Connection, hash, diagnostics, documents, roots, source_path=nothing, affected=String[]) =
    Model(conn, String(hash), Diagnostic[d for d in diagnostics], String[String(d) for d in documents],
          Any[r for r in roots], source_path === nothing ? nothing : String(source_path),
          String[String(name) for name in affected])

"""Output parameters from an action run, with performer attributes kept separately."""
struct ActionOutputs <: AbstractDict{String,Any}
    outputs::Dict{String,Any}
    performer::Dict{String,Any}
    trace::Vector{DocumentEvent}
    trace_dropped::Int
    final_time::Float64
    order_dependent::Dict{String,Int}
    unit_system::String
    diagnostics::Vector{Diagnostic}
end
ActionOutputs(outputs::AbstractDict, performer::AbstractDict=Dict{String,Any}(),
              trace::Vector{DocumentEvent}=DocumentEvent[], trace_dropped::Integer=0;
              final_time=0.0, order_dependent=Dict{String,Int}(), unit_system="",
              diagnostics=Diagnostic[]) =
    ActionOutputs(Dict{String,Any}(String(k) => v for (k, v) in outputs),
                  Dict{String,Any}(String(k) => v for (k, v) in performer), trace,
                  Int(trace_dropped), final_time, order_dependent, unit_system, diagnostics)
Base.length(outputs::ActionOutputs) = length(outputs.outputs)
Base.iterate(outputs::ActionOutputs, state...) = iterate(outputs.outputs, state...)
Base.getindex(outputs::ActionOutputs, key::String) = outputs.outputs[key]
Base.haskey(outputs::ActionOutputs, key::String) = haskey(outputs.outputs, key)

struct InstanceReach
    owner_id::Int64
    feature_name::String
    feature_symbol_id::String
    index::Int
    path::String
end
InstanceReach(raw::AbstractDict) = InstanceReach(parse(Int64, string(get(raw, "instanceId", 0))),
    get(raw, "featureName", ""), get(raw, "featureSymbolId", ""), get(raw, "index", 0),
    get(raw, "path", ""))

struct InstanceRoot
    id::Int64
    symbol_id::String
end

struct InstancePathStep
    feature_name::String
    feature_symbol_id::String
    index::Int
    instance_id::Int64
end

struct InstancePath
    root::InstanceRoot
    path::String
    steps::Vector{InstancePathStep}
end

struct InstancePaths
    paths::Vector{InstancePath}
    truncated::Bool
    diagnostics::Vector{Diagnostic}
    # The held population the paths were listed in, as `population_generation` answers it.
    generation::Int64
end
InstancePaths(paths, truncated, diagnostics) = InstancePaths(paths, truncated, diagnostics, 0)

population_generation(paths::InstancePaths) = paths.generation

mutable struct Instance
    id::Int64
    type_symbol_id::String
    feature_values::Dict{String,Any}
    raw_features::Dict{String,Any}
    graph::Dict{Int64,Instance}
    reached_by::Union{Nothing,InstanceReach}
    diagnostics::Vector{Diagnostic}
    generation::Int64
end
Instance(id::Int64, type_symbol_id::String, feature_values::Dict{String,Any},
         raw_features::Dict{String,Any}, graph::Dict{Int64,Instance}) =
    Instance(id, type_symbol_id, feature_values, raw_features, graph, nothing, Diagnostic[], 0)
function Instance(id::Integer, type_symbol_id, feature_values::AbstractDict)
    inst = Instance(Int64(id), String(type_symbol_id), Dict{String,Any}(feature_values),
                    Dict{String,Any}(), Dict{Int64,Instance}())
    inst.graph[inst.id] = inst
    inst
end

const _instance_field_properties = (:id, :type_symbol_id, :raw_features, :graph)
const _instance_feature_properties = (:feature_values, :features)
const _instance_properties = (_instance_field_properties..., _instance_feature_properties...)

function Base.propertynames(inst::Instance, ::Bool=false)
    model_features = (Symbol(key) for key in keys(getfield(inst, :feature_values)))
    (_instance_properties..., (name for name in model_features if !(name in _instance_properties))...)
end

function Base.getproperty(inst::Instance, name::Symbol)
    name in _instance_field_properties && return getfield(inst, name)
    name in _instance_feature_properties && return features(inst)
    haskey(getfield(inst, :feature_values), String(name)) ||
        throw(ArgumentError("instance has no attribute or feature $(repr(String(name)))"))
    value = getfield(inst, :feature_values)[String(name)]
    value isa FeatureValueError && throw(value)
    value
end

"""Return the edge that first reached the instance, or `nothing` for a graph root."""
reached_by(inst::Instance) = getfield(inst, :reached_by)

"""
Return the held population the instance belongs to: nonzero for an object the service holds,
0 for one a request made and dropped. A lookup naming the instance is refused with
`StaleInstanceError` once that population is gone.
"""
population_generation(inst::Instance) = getfield(inst, :generation)

"""Return diagnostics attached to the instance's graph response."""
diagnostics(inst::Instance) = getfield(inst, :diagnostics)

function _resolve_instance_value(value, graph)
    value isa InstanceRef && return get(graph, value.id, value)
    value isa VectorValue && return VectorValue(Union{Int64,Float64}[_resolve_instance_value(v, graph) for v in value.components])
    value isa ArrayValue && return ArrayValue(value.dimensions, Any[_resolve_instance_value(v, graph) for v in value.elements])
    value isa AbstractVector && return Any[_resolve_instance_value(v, graph) for v in value]
    value isa Set && return Set(_resolve_instance_value(v, graph) for v in value)
    value
end

function Base.get(inst::Instance, name::AbstractString, default=nothing)
    raw = getfield(inst, :feature_values)
    haskey(raw, name) || return default
    value = raw[String(name)]
    value isa FeatureValueError && throw(value)
    _resolve_instance_value(value, getfield(inst, :graph))
end
function Base.getindex(inst::Instance, name::AbstractString)
    haskey(getfield(inst, :feature_values), name) || throw(KeyError(name))
    get(inst, name)
end
Base.haskey(inst::Instance, name::AbstractString) = haskey(getfield(inst, :feature_values), String(name))
Base.in(name::AbstractString, inst::Instance) = haskey(inst, name)
"""Return raw service metadata for an instance feature."""
get_feature(inst::Instance, name::AbstractString) = get(inst.raw_features, String(name), nothing)
"""Return the number of unresolved ordering choices touching a feature value."""
function feature_order_dependence(inst::Instance, name::AbstractString)
    feature = get_feature(inst, name)
    feature === nothing && throw(KeyError(name))
    Int(get(feature, "orderDependent", 0))
end
"""Return decoded feature values, resolving references to instances in the graph."""
function features(inst::Instance)
    Dict{String,Any}(name => (value isa FeatureValueError ? value :
        _resolve_instance_value(value, getfield(inst, :graph)))
        for (name, value) in getfield(inst, :feature_values))
end

function _check_error(answer, method; trace=DocumentEvent[], trace_dropped=0)
    msg = String(get(answer, "error", ""))
    isempty(msg) && return answer
    diags = Diagnostic[Diagnostic(d) for d in get(answer, "diagnostics", Any[])]
    if method in ("ParseFile", "ParseSources")
        throw(ModelError(msg, diags))
    end
    return _raise_answer_error(answer; diagnostics=diags, trace, trace_dropped)
end

function _model_from_answer(conn, answer; documents=String[], source_path=nothing, strict=false)
    raw_roots = get(answer, "roots", nothing)
    roots = raw_roots === nothing ? (haskey(answer, "root") ? Any[answer["root"]] : Any[]) : Any[r for r in raw_roots]
    model = Model(conn, answer["modelHash"],
                  Diagnostic[Diagnostic(d) for d in get(answer, "diagnostics", Any[])],
                  documents, roots, source_path, get(answer, "affected", Any[]))
    strict && raise_for_errors(model)
    return model
end

"""
Parse a source file through the service. Its extension says what it holds: `.sysml` or `.kerml`
notation, or a graph of the model as `.json` (API JSON), `.ttl` or `.turtle` (Turtle, which
needs the `parse_graph_formats` capability).
"""
function parse_file(conn::Connection, path::AbstractString; language::AbstractString="",
                    strict::Bool=false, strict_conformance::Bool=false)
    request = Dict{String,Any}("filePath" => String(path))
    needed = String[]
    if !isempty(language)
        language in LANGUAGES || throw(_language_error())
        request["language"] = String(language)
    end
    if _is_graph_path(path)
        require_capability(conn, CAPABILITY_PARSE_GRAPH_FORMATS)
        push!(needed, CAPABILITY_PARSE_GRAPH_FORMATS)
    end
    if strict_conformance
        require_capability(conn, CAPABILITY_STRICT_CONFORMANCE)
        request["strictConformance"] = true
        push!(needed, CAPABILITY_STRICT_CONFORMANCE)
    end
    answer = _translate(; not_found=ModelFileNotFoundError, connection=conn,
                        capabilities=Tuple(needed)) do
        call(conn, "ParseFile", request)
    end
    _check_error(answer, "ParseFile")
    _model_from_answer(conn, answer; documents=[String(path)], source_path=String(path), strict=strict)
end

"""
Parse one inline source document: SysML, or the `language` named, one of `LANGUAGES`. A graph
of the model (`"api-json"`, `"ttl"`) needs the `parse_graph_formats` capability.
"""
function parse_source(conn::Connection, content::AbstractString; name::AbstractString="",
                      language::AbstractString="", strict::Bool=false,
                      strict_conformance::Bool=false)
    !isempty(language) && !(language in LANGUAGES) && throw(_language_error())
    needed = String[]
    if !isempty(language)
        require_capability(conn, CAPABILITY_INLINE_LANGUAGE)
        push!(needed, CAPABILITY_INLINE_LANGUAGE)
    end
    if language in GRAPH_LANGUAGES
        require_capability(conn, CAPABILITY_PARSE_GRAPH_FORMATS)
        push!(needed, CAPABILITY_PARSE_GRAPH_FORMATS)
    end
    if strict_conformance
        require_capability(conn, CAPABILITY_STRICT_CONFORMANCE)
        push!(needed, CAPABILITY_STRICT_CONFORMANCE)
    end
    request = Dict{String,Any}("content" => String(content))
    isempty(language) || (request["language"] = String(language))
    strict_conformance && (request["strictConformance"] = true)
    answer = _translate(; capabilities=Tuple(needed), connection=conn) do
        call(conn, "ParseFile", request)
    end
    _check_error(answer, "ParseFile")
    documents = isempty(name) ? String[] : [String(name)]
    _model_from_answer(conn, answer; documents=documents, strict=strict)
end

function _parse_sources(conn::Connection, docs::Vector{SourceDocument};
                        strict::Bool=false, strict_conformance::Bool=false,
                        base_model_hash::AbstractString="",
                        keep::Union{Bool,Nothing}=nothing)
    require_capability(conn, CAPABILITY_PARSE_SOURCES)
    isempty(base_model_hash) || require_capability(conn, CAPABILITY_PARSE_SOURCES_AFFECTED)
    keep === nothing || require_capability(conn, CAPABILITY_PARSE_SOURCES_KEEP)
    any(doc -> doc.language !== nothing, docs) &&
        require_capability(conn, CAPABILITY_INLINE_LANGUAGE)
    graph = any(_is_graph, docs)
    graph && require_capability(conn, CAPABILITY_PARSE_GRAPH_FORMATS)
    if strict_conformance
        require_capability(conn, CAPABILITY_STRICT_CONFORMANCE)
    end
    request_docs = Any[]
    for doc in docs
        entry = Dict{String,Any}()
        if doc.path !== nothing
            entry["filePath"] = doc.path
        else
            entry["name"] = doc.name
            entry["content"] = doc.content
            doc.language === nothing || (entry["language"] = doc.language)
        end
        push!(request_docs, entry)
    end
    request = Dict{String,Any}("documents" => request_docs)
    strict_conformance && (request["strictConformance"] = true)
    isempty(base_model_hash) || (request["baseModelHash"] = String(base_model_hash))
    keep === nothing || (request["keep"] = keep)
    needed = any(doc -> doc.language !== nothing, docs) ?
             (CAPABILITY_PARSE_SOURCES, CAPABILITY_INLINE_LANGUAGE) :
             (CAPABILITY_PARSE_SOURCES,)
    graph && (needed = (needed..., CAPABILITY_PARSE_GRAPH_FORMATS))
    strict_conformance && (needed = (needed..., CAPABILITY_STRICT_CONFORMANCE))
    isempty(base_model_hash) || (needed = (needed..., CAPABILITY_PARSE_SOURCES_AFFECTED))
    keep === nothing || (needed = (needed..., CAPABILITY_PARSE_SOURCES_KEEP))
    answer = _translate(; not_found=ModelFileNotFoundError, capabilities=needed,
                        connection=conn) do
        call(conn, "ParseSources", request)
    end
    _check_error(answer, "ParseSources")
    return _model_from_answer(conn, answer; documents=document_name.(docs), strict=strict)
end

"""
Parse multiple file-backed or inline source documents together. Given `base_model_hash`, the
hash of a model of the same documents the caller holds results of, the new model's
`affected(model)` names the documents whose results may differ from it (needs the
`parse_sources_affected` capability). With `keep=false` the answer is transient: it does not
evict or promote a model the caller holds. Omitted, the model is kept; stating either value
needs the `parse_sources_keep` capability.
"""
function parse_sources(conn::Connection, documents; language::AbstractString="",
                       strict::Bool=false, strict_conformance::Bool=false,
                       base_model_hash::AbstractString="",
                       keep::Union{Bool,Nothing}=nothing)
    docs = source_documents(documents)
    if !isempty(language)
        docs = SourceDocument[doc.path === nothing && doc.language === nothing ?
                              SourceDocument(doc.name, doc.content; language=language) : doc
                              for doc in docs]
    end
    return _parse_sources(conn, docs; strict=strict, strict_conformance=strict_conformance,
                          base_model_hash=base_model_hash, keep=keep)
end

"""Return the diagnostics reported while parsing `model`."""
diagnostics(model::Model) = model.diagnostics
"""Return only error-severity diagnostics from `model`."""
errors(model::Model) = Diagnostic[d for d in model.diagnostics if lowercase(d.severity) == "error"]
"""Return whether `model` has no error-severity diagnostics."""
isok(model::Model) = isempty(errors(model))
"""Return the first root symbol, or `nothing` when the model has none."""
root(model::Model) = getproperty(model, :root)
"""Return the root symbols declared by `model`."""
roots(model::Model) = getproperty(model, :roots)
"""Return the source document names associated with `model`."""
documents(model::Model) = model.documents
"""
Return the names of the documents whose analysis, diagnostics or conversion may differ from the
base model's, in document order, when `parse_sources` was given a `base_model_hash`: a caller
keeps what it computed for the others. Every document when the service could not compare the
two, such as for a set it had not seen before; empty for a parse without a base.
"""
affected(model::Model) = model.affected

"""Raise `ModelError` if the model has error diagnostics; otherwise return it."""
function raise_for_errors(model::Model)
    es = errors(model)
    isempty(es) && return model
    location = model.source_path === nothing ? "the model" : model.source_path
    summaries = [string(d) for d in es[1:min(end, 3)]]
    length(es) > 3 && push!(summaries, "... and $(length(es) - 3) more")
    throw(ModelError("$(location) has $(length(es)) error(s): $(join(summaries, "; "))", es; model=model))
end

"""
The `LookupKind` a request states for `lookup` (`:either`, `:qualified_name`,
`:element_id`), or `nothing` where none is stated or the service would ignore it.
"""
function lookup_kind(model::Model, lookup::Symbol)
    lookup in (:either, :qualified_name, :element_id) ||
        throw(ArgumentError("lookup is :either, :qualified_name or :element_id, not $(repr(lookup))"))
    (lookup === :either || !has_capability(model.connection, CAPABILITY_SYMBOL_LOOKUP_KIND)) &&
        return nothing
    return lookup === :qualified_name ? "LOOKUP_KIND_QUALIFIED_NAME" : "LOOKUP_KIND_ELEMENT_ID"
end

"""Return the raw symbol dictionary a qualified name resolves to (see `get_symbol`)."""
function symbol(model::Model, id::AbstractString)
    answer = call(model.connection, "GetSymbol",
                  Dict{String,Any}("modelHash" => model.hash, "symbolId" => String(id),
                                   "resolveName" => has_capability(model.connection,
                                       CAPABILITY_SYMBOL_NAME_RESOLUTION)))
    if !isempty(String(get(answer, "error", "")))
        return nothing
    end
    return get(answer, "symbol", answer)
end

# The unit system a computing request names (`sysml -unit-system`), refused up front by a
# service that would ignore it and answer in the default units.
function _unit_system!(conn::Connection, request::Dict{String,Any}, unit_system)
    (unit_system === nothing || isempty(String(unit_system))) && return request
    require_capability(conn, CAPABILITY_UNIT_SYSTEM)
    request["unitSystem"] = String(unit_system)
    request
end

struct EvaluationResult
    value::Any
    diagnostics::Vector{Diagnostic}
    unit_system::String
end

"""
Evaluate an expression, optionally in a symbol context or subject instance. `unit_system`
(`"si"` or `"us-customary"`) reports computed quantities in that unit system; it requires
`unit_system`. Use `with_metadata=true` to include diagnostics and the reported unit system.
"""
function evaluate(model::Model, expression::AbstractString; context=nothing, subject=nothing,
                  unit_system=nothing, with_metadata::Bool=false)
    subject === nothing || require_capability(model.connection, CAPABILITY_EVALUATE_SUBJECT)
    request = Dict{String,Any}("modelHash" => model.hash, "expression" => String(expression))
    _unit_system!(model.connection, request, unit_system)
    context === nothing || (request["contextSymbolId"] = String(context))
    subject === nothing || (request["subjectSymbolId"] = String(subject))
    answer = _check_error(call(model.connection, "Evaluate", request), "Evaluate")
    value = _decode_or_unsupported(get(answer, "result", nothing))
    value isa UnsupportedValueError && throw(value)
    with_metadata ? EvaluationResult(value, _diagnostics(answer), get(answer, "unitSystem", "")) : value
end

function _decode_instance(inst)
    features = Dict{String,Any}()
    for (name, fv) in get(inst, "featureValues", Dict{String,Any}())
        if !isempty(String(get(fv, "error", "")))
            features[name] = FeatureValueError(name, String(fv["error"]))
        elseif haskey(fv, "value")
            features[name] = _feature_value(String(name), fv["value"])
        elseif haskey(fv, "values")
            values = Any[_feature_value(String(name), v) for v in fv["values"]]
            unsupported = findfirst(value -> value isa FeatureValueError, values)
            features[name] = unsupported === nothing ? values : values[unsupported]
        elseif get(fv, "materialized", false)
            features[name] = Any[]
        else
            features[name] = FeatureValueError(String(name), "feature value is not materialized")
        end
    end
    result = Instance(parse(Int64, string(inst["id"])), get(inst, "typeSymbolId", ""), features)
    result.raw_features = Dict{String,Any}(String(k) => v for (k, v) in
                                           get(inst, "featureValues", Dict{String,Any}()))
    haskey(inst, "reachedBy") && setfield!(result, :reached_by, InstanceReach(inst["reachedBy"]))
    setfield!(result, :generation, parse(Int64, string(get(inst, "generation", 0))))
    result
end

function _feature_value(name, raw)
    decoded = _decode_or_unsupported(raw)
    decoded isa UnsupportedValueError &&
        return FeatureValueError(name, decoded.message)
    decoded
end

function _decode_instances(raw_instances)
    instances = Instance[_decode_instance(raw) for raw in raw_instances]
    graph = Dict{Int64,Instance}(inst.id => inst for inst in instances)
    for inst in instances
        empty!(inst.graph)
        merge!(inst.graph, graph)
    end
    return instances
end

"""Instantiate a model type and decode its feature values."""
function instantiate(model::Model, type_id::AbstractString)
    require_capability(model.connection, CAPABILITY_FEATURE_VALUES)
    answer = _check_error(call(model.connection, "Instantiate",
                               Dict{String,Any}("modelHash" => model.hash, "symbolId" => String(type_id))),
                          "Instantiate")
    _instance_answer(answer, "Instantiate")
end

function _instance_answer(answer, method)
    diags = _diagnostics(answer)
    inst = get(answer, "instance", nothing)
    inst === nothing && throw(ExecutionFailure("$method carried no instance", diags))
    raw_instances = get(answer, "instances", Any[inst])
    id = parse(Int64, string(inst["id"]))
    any(i -> parse(Int64, string(i["id"])) == id, raw_instances) ||
        (raw_instances = [Any[inst]; raw_instances])
    instances = _decode_instances(raw_instances)
    root = only(i for i in instances if i.id == id)
    setfield!(root, :diagnostics, diags)
    root
end

_population_ref(ref::ObjectRef) = ref
_population_ref(ref::Union{Instance,InstanceRef}) = ObjectRef(ref.id)
_population_ref(id::Integer) = ObjectRef(id)
_population_ref(path::AbstractString) = ObjectRef(0, path)

# The population an Instance was answered in, so the service refuses it once that population is gone.
_population_generation(inst::Instance) = population_generation(inst)
_population_generation(ref::ObjectRef) = ref.generation
_population_generation(_) = 0

function _population_call(f, model, method, capability, object)
    conn = model.connection
    require_capability(conn, capability)
    ref = _population_ref(object)
    (ref.id != 0 || !isempty(ref.path)) ||
        throw(ArgumentError("an object is addressed by id or by path; neither was given"))
    request = Dict("modelHash" => model.hash,
                   "object" => Dict("instanceId" => string(ref.id), "path" => ref.path,
                                    "generation" => string(_population_generation(object))))
    answer = _translate(; not_found=ObjectNotFoundError, capabilities=(capability,), connection=conn) do
        f(conn, request)
    end
    _check_error(answer, method)
end

"""Fetch a held object by id, path or object reference, including its reachable graph."""
function get_instance(model::Model, object)
    answer = _population_call(model, "GetInstance", CAPABILITY_INSTANCE_FETCH, object) do conn, request
        call(conn, "GetInstance", request)
    end
    _instance_answer(answer, "GetInstance")
end

function _instance_path(raw)
    root = get(raw, "root", Dict())
    InstancePath(InstanceRoot(parse(Int64, string(get(root, "instanceId", 0))),
                              get(root, "symbolId", "")), get(raw, "path", ""),
        InstancePathStep[InstancePathStep(get(s, "featureName", ""), get(s, "featureSymbolId", ""),
                         get(s, "index", 0), parse(Int64, string(get(s, "instanceId", 0))))
                         for s in get(raw, "steps", ())])
end

"""List every root-relative path reaching a held object, with truncation and diagnostics."""
function instance_paths(model::Model, object)
    answer = _population_call(model, "InstancePaths", CAPABILITY_INSTANCE_PATHS, object) do conn, request
        call(conn, "InstancePaths", request)
    end
    InstancePaths(InstancePath[_instance_path(p) for p in get(answer, "paths", ())],
                  get(answer, "truncated", false), _diagnostics(answer),
                  parse(Int64, string(get(answer, "generation", 0))))
end

function _encoded_inputs(model::Model, inputs)
    encoded = Dict{String,Any}()
    for (key, value) in pairs(inputs)
        for capability in sort!(collect(value_capabilities(value)))
            require_capability(model.connection, capability)
        end
        wire = encode_value(value)
        has_capability(model.connection, CAPABILITY_RATIONAL_VALUES) || rationals_as_reals!(wire)
        encoded[String(key)] = wire
    end
    return encoded
end

function _check_schedule(schedule)
    (schedule == "explore" || startswith(schedule, "explore:")) &&
        throw(ArgumentError("schedule=\"explore\" uses explore_action or explore_state; call those exploration APIs instead"))
end

"""Execute an action with encoded inputs and optional scheduling or performer."""
const DRAWS = ("random", "min", "max", "average")

# The run options of the sysml command, as ExecuteAction and ExecuteState carry them:
# advance (simulated seconds), seed (the model's own draws), draws and clock_step.
function _run_options!(request::Dict{String,Any}; advance=nothing, seed=nothing, draws=nothing,
                       clock_step::Real=0.0)
    if advance !== nothing
        (isfinite(advance) && advance >= 0) ||
            throw(ArgumentError("advance must be a finite non-negative number of seconds"))
        request["advance"] = Float64(advance)
    end
    if seed !== nothing
        (isinteger(seed) && 0 <= seed <= typemax(UInt64)) ||
            throw(ArgumentError("seed must be a non-negative integer no larger than a UInt64"))
        request["seed"] = string(UInt64(seed))
    end
    if draws !== nothing
        String(draws) in DRAWS ||
            throw(ArgumentError("draws must be one of $(join(repr.(DRAWS), ", "))"))
        request["draws"] = String(draws)
    end
    (isfinite(clock_step) && clock_step >= 0) ||
        throw(ArgumentError("clock_step must be a finite non-negative number of seconds"))
    clock_step == 0 || (request["clockStep"] = Float64(clock_step))
    request
end

"""
    refresh_diagnostics(model; disable_lint=(), enable_lint=())

Ask the service for the model's diagnostics now, under a lint selection: `model.diagnostics`
is what the parse answered under the default selection; this leaves out the lints
`disable_lint` names and keeps the opt-in ones `enable_lint` names, as
`sysml -disable-lint`/`-enable-lint` select them. A code naming no lint is an
`InvalidRequestError` naming the lints there are.
"""
function refresh_diagnostics(model::Model; disable_lint=(), enable_lint=())
    conn = model.connection
    request = Dict{String,Any}("modelHash" => model.hash,
        "disableLint" => String[String(c) for c in disable_lint],
        "enableLint" => String[String(c) for c in enable_lint])
    _refresh_diagnostics(conn, request, ())
end

"""Read load and analysis diagnostics from the library configured on the service."""
function diagnostics(conn::Connection; user_library::Bool=true, strict_conformance::Bool=false,
                     disable_lint=(), enable_lint=())
    user_library || throw(ArgumentError("use refresh_diagnostics(model) to read model diagnostics"))
    require_capability(conn, CAPABILITY_USER_LIBRARY)
    server_info(conn).user_library_configured || throw(ModelError("no user library is configured"))
    capabilities = (CAPABILITY_USER_LIBRARY,)
    if strict_conformance
        require_capability(conn, CAPABILITY_STRICT_CONFORMANCE)
        capabilities = (capabilities..., CAPABILITY_STRICT_CONFORMANCE)
    end
    request = Dict{String,Any}("userLibrary" => true, "strictConformance" => strict_conformance,
        "disableLint" => String[disable_lint...], "enableLint" => String[enable_lint...])
    _refresh_diagnostics(conn, request, capabilities)
end

function _refresh_diagnostics(conn, request, capabilities)
    answer = _translate(; capabilities, connection=conn) do
        call(conn, "GetDiagnostics", request)
    end
    message = String(get(answer, "error", ""))
    isempty(message) || throw(ModelError(message))
    _diagnostics(answer)
end

"""
Execute an action once. `trace` answers its token steps, waits, accepts, decisions and
assignments; `events` are signals posted to `performer` in order, each once every token waits.
`unit_system` (`"si"` or `"us-customary"`) reports computed quantities in that unit system.
"""
function execute_action(model::Model, action_id::AbstractString; inputs=Dict(),
                        schedule::AbstractString="", performer=nothing, advance=nothing,
                        seed=nothing, draws=nothing, clock_step::Real=0.0, trace::Bool=false,
                        events=(), unit_system=nothing)
    _check_schedule(schedule)
    events = String[string(e) for e in events]
    isempty(events) || performer !== nothing ||
        throw(ArgumentError("events are posted to the object performing the action: name a performer"))
    encoded = _encoded_inputs(model, inputs)
    _schedule_preflight(model.connection, schedule)
    performer !== nothing && require_capability(model.connection, CAPABILITY_PERFORMER)
    trace && require_capability(model.connection, CAPABILITY_ACTION_TRACE)
    needed = String[_schedule_capabilities(schedule)...]
    performer !== nothing && push!(needed, CAPABILITY_PERFORMER)
    trace && push!(needed, CAPABILITY_ACTION_TRACE)
    request = Dict{String,Any}("modelHash" => model.hash, "actionSymbolId" => String(action_id),
                               "inputs" => encoded)
    _run_options!(request; advance=advance, seed=seed, draws=draws, clock_step=clock_step)
    if !isempty(schedule)
        request["schedule"] = String(schedule)
    end
    if performer !== nothing
        request["performerSymbolId"] = String(performer)
    end
    trace && (request["trace"] = true)
    isempty(events) || (request["events"] = events)
    _unit_system!(model.connection, request, unit_system)
    answer = _translate(; capabilities=Tuple(unique(needed)), connection=model.connection) do
        call(model.connection, "ExecuteAction", request)
    end
    trace_events = DocumentEvent[
        _document_value(Dict{String,Any}("event" => event))
        for event in get(answer, "trace", Any[])
    ]
    trace_dropped = Int(get(answer, "traceDropped", 0))
    _check_error(answer, "ExecuteAction"; trace=trace_events, trace_dropped=trace_dropped)
    decoded = decode_values(answer)
    return ActionOutputs(get(decoded, "outputs", Dict{String,Any}()),
                         get(decoded, "performerAttributes", Dict{String,Any}()),
                         trace_events, trace_dropped; final_time=get(answer, "finalTime", 0.0),
                         order_dependent=_order_dependent(answer), unit_system=get(answer, "unitSystem", ""),
                         diagnostics=_diagnostics(answer))
end

_order_dependent(answer) = Dict{String,Int}(get(answer, "orderDependent", Dict()))

"""Execute a state machine with optional events, scheduling, performer, or trace."""
function execute_state(model::Model, state_id::AbstractString; events=Any[],
                       schedule::AbstractString="", performer=nothing, trace::Bool=false,
                       advance=nothing, seed=nothing, draws=nothing, clock_step::Real=0.0)
    _check_schedule(schedule)
    _schedule_preflight(model.connection, schedule)
    performer !== nothing && require_capability(model.connection, CAPABILITY_PERFORMER)
    trace && require_capability(model.connection, CAPABILITY_STATE_TRACE)
    needed = String[_schedule_capabilities(schedule)...]
    performer !== nothing && push!(needed, CAPABILITY_PERFORMER)
    trace && push!(needed, CAPABILITY_STATE_TRACE)
    request = Dict{String,Any}("modelHash" => model.hash, "stateMachineSymbolId" => String(state_id),
                               "events" => Any[String(e) for e in events])
    _run_options!(request; advance=advance, seed=seed, draws=draws, clock_step=clock_step)
    if !isempty(schedule)
        request["schedule"] = String(schedule)
    end
    if performer !== nothing
        request["performerSymbolId"] = String(performer)
    end
    trace && (request["trace"] = true)
    answer = _translate(; capabilities=Tuple(unique(needed)), connection=model.connection) do
        call(model.connection, "ExecuteState", request)
    end
    trace_events = DocumentEvent[
        _document_value(Dict{String,Any}("event" => event))
        for event in get(answer, "trace", Any[])
    ]
    _check_error(answer, "ExecuteState"; trace=trace_events,
                 trace_dropped=Int(get(answer, "traceDropped", 0)))
    decoded = decode_values(answer)
    return StateRun(String[String(state) for state in get(decoded, "statesVisited", Any[])],
                    Dict{String,Any}(get(decoded, "finalContext", Dict{String,Any}())),
                    Float64(get(decoded, "finalTime", 0.0)), trace_events,
                    Int(get(answer, "traceDropped", 0)), _order_dependent(answer), _diagnostics(answer))
end

"""Run a legacy OSLC query and return its decoded response dictionary."""
function query(model::Model, query_text::AbstractString)
    return decode_values(_query_answer(model, "oslcQuery", String(query_text),
                                        (CAPABILITY_QUERY, CAPABILITY_OSLC_QUERY), false))
end
