struct SymbolMember
    id::String
    name::String
    kind::String
    inherited::Bool
    inherited_from::String
    library::Bool
end
SymbolMember(raw::AbstractDict) = SymbolMember(get(raw, "id", ""), get(raw, "name", ""),
    get(raw, "kind", ""), get(raw, "inherited", false), get(raw, "inheritedFrom", ""),
    get(raw, "library", false))

struct SymbolFeatureValue
    is_default::Bool
    is_initial::Bool
    expression_id::String
end
SymbolFeatureValue(raw::AbstractDict) = SymbolFeatureValue(get(raw, "isDefault", false),
    get(raw, "isInitial", false), get(raw, "expressionId", ""))

struct SymbolAnnotation
    id::String
    body::String
    locale::String
    language::String
end
SymbolAnnotation(raw::AbstractDict) = SymbolAnnotation(get(raw, "id", ""), get(raw, "body", ""),
    get(raw, "locale", ""), get(raw, "language", ""))

mutable struct SymbolInfo
    raw::Dict{String,Any}
    model::Model
    children_cache::Union{Nothing,Vector{SymbolInfo}}
    attributes_cache::Union{Nothing,Vector{SymbolInfo}}
    excluded_documents::Vector{ExcludedDocument}
end
SymbolInfo(raw::AbstractDict, model::Model, excluded_documents=ExcludedDocument[]) =
    SymbolInfo(Dict{String,Any}(String(k) => v for (k, v) in raw), model, nothing, nothing,
               excluded_documents)

const _symbol_text_fields = (short_name="shortName", owner_id="ownerId", metaclass="metaclass")
const _symbol_optional_flags = (is_individual="isIndividual", is_composite="isComposite",
    is_reference="isReference", is_end="isEnd")
const _symbol_id_fields = (child_ids="childIds", annotating_metadata_ids="annotatingMetadataIds",
    annotated_element_ids="annotatedElementIds")
const _symbol_annotation_fields = (documentation="documentation", comments="comments",
    textual_representations="textualRepresentations")
const _symbol_fields = (:id, :name, :kind, :metadata, :type_facts, :multiplicity, :specializations,
    :withheld_library_attributes, :members, :withheld_library_members, :value, :annotating,
    :properties, :all_supertypes, :excluded_documents, keys(_symbol_text_fields)...,
    keys(_symbol_optional_flags)..., keys(_symbol_id_fields)..., keys(_symbol_annotation_fields)...)

Base.propertynames(::SymbolInfo, private::Bool=false) = private ?
    (_symbol_fields..., :raw, :model, :children_cache, :attributes_cache) : _symbol_fields

function Base.getproperty(info::SymbolInfo, name::Symbol)
    name === :raw && return getfield(info, :raw)
    name === :model && return getfield(info, :model)
    name === :children_cache && return getfield(info, :children_cache)
    name === :attributes_cache && return getfield(info, :attributes_cache)
    raw = getfield(info, :raw)
    name === :id && return String(get(raw, "id", ""))
    name === :name && return String(get(raw, "name", ""))
    name === :kind && return String(get(raw, "kind", ""))
    name === :metadata && return Dict{String,String}(String(k) => String(v) for (k, v) in get(raw, "metadata", Dict()))
    name === :type_facts && return haskey(raw, "typeInfo") ? TypeFacts(raw["typeInfo"]) : nothing
    name === :multiplicity && return haskey(raw, "multiplicity") ? Multiplicity(raw["multiplicity"]) : nothing
    name === :specializations && return Specialization[Specialization(s) for s in get(raw, "specializations", Any[])]
    name === :withheld_library_attributes && return Int(get(raw, "withheldLibraryAttributes", 0))
    name === :members && return SymbolMember[SymbolMember(m) for m in get(raw, "members", ())]
    name === :withheld_library_members && return Int(get(raw, "withheldLibraryMembers", 0))
    name in keys(_symbol_text_fields) && return String(get(raw, _symbol_text_fields[name], ""))
    name in keys(_symbol_optional_flags) && return get(raw, _symbol_optional_flags[name], nothing)::Union{Nothing,Bool}
    name in keys(_symbol_id_fields) && return String[get(raw, _symbol_id_fields[name], ())...]
    name in keys(_symbol_annotation_fields) &&
        return SymbolAnnotation[SymbolAnnotation(a) for a in get(raw, _symbol_annotation_fields[name], ())]
    name === :value && return haskey(raw, "value") ? SymbolFeatureValue(raw["value"]) : nothing
    name === :annotating && return Bool(get(raw, "annotating", false))
    name === :properties && return ElementProperty[_element_property(p) for p in get(raw, "properties", ())]
    name === :all_supertypes && return TypeRef[TypeRef(t) for t in get(raw, "allSupertypes", ())]
    return getfield(info, name)
end

function Base.show(io::IO, info::SymbolInfo)
    print(io, "$(info.id) ($(info.kind))")
end

"""
Return typed symbol metadata for a qualified name, or `nothing`.

The name is resolved from the root namespace the way the notation resolves one:
through imports, an alias answered by the element it names, and a member not
visible from outside its namespace (`private`, `protected`) not found.
`by_reported_id` takes `id` as one the service reported instead (a symbol's id, a
child's, a specialization target's), which names that element whatever its
visibility, and is how a service without `symbol_name_resolution` reads every id.

`lookup` states what `id` names, since a qualified name and an id can be spelled alike
(a package declared `Col__V__c_pend0`, the id generated for an unnamed connector end):
`:qualified_name` reads it only as a name, `:element_id` only as an id the service
reported, and `:either`, the default and the legacy form, a declared name first. A
service without `symbol_lookup_kind` is asked in the legacy form.

`include_library_members` includes inherited library members; `member_of` reads direction
relative to a type. `properties` and `all_supertypes` request additional derived facts.
`include_implied` includes implied relationships when deriving the requested properties.
"""
function get_symbol(model::Model, id::AbstractString; by_reported_id::Bool=false,
                    lookup::Symbol=:either, include_library_members::Bool=false,
                    member_of::AbstractString="", properties=(), include_implied::Bool=false,
                    all_supertypes::Bool=false)
    resolve = lookup === :either ? !by_reported_id : lookup === :qualified_name
    request = Dict{String,Any}("modelHash" => model.hash, "symbolId" => String(id),
                               "resolveName" => resolve &&
                                   has_capability(model.connection,
                                                  CAPABILITY_SYMBOL_NAME_RESOLUTION))
    stated = lookup_kind(model, lookup)
    stated === nothing || (request["lookup"] = stated)
    wanted = properties isa AbstractString ? [String(properties)] : String[properties...]
    capabilities = String[]
    for (enabled, capability, key, value) in (
        (include_library_members, CAPABILITY_SYMBOL_MEMBERS, "includeLibraryMembers", true),
        (!isempty(member_of), CAPABILITY_SYMBOL_MEMBER_DIRECTION, "memberOf", String(member_of)),
        (!isempty(wanted), CAPABILITY_SYMBOL_DERIVED_READS, "properties", wanted),
        (all_supertypes, CAPABILITY_SYMBOL_DERIVED_READS, "allSupertypes", true),
        (include_implied, CAPABILITY_ELEMENT_PROPERTIES_IMPLIED, "includeImplied", true))
        enabled || continue
        push!(capabilities, capability)
        request[key] = value
    end
    unique!(capabilities)
    _require_capabilities(model.connection, capabilities)
    answer = _translate(; capabilities, connection=model.connection) do
        call(model.connection, "GetSymbol", request)
    end
    haskey(answer, "error") && !isempty(answer["error"]) && return nothing
    raw = get(answer, "symbol", nothing)
    raw isa AbstractDict || return nothing
    return SymbolInfo(raw, model, _excluded_documents(answer))
end

"""Return the direct child symbols of `info`."""
function children(info::SymbolInfo)
    info.children_cache !== nothing && return info.children_cache
    result = SymbolInfo[]
    for id in get(info.raw, "childIds", Any[])
        child = get_symbol(info.model, String(id); lookup=:element_id)
        child === nothing || push!(result, child)
    end
    info.children_cache = result
    return result
end

const ATTRIBUTE_KINDS = Set(["attributedef", "attributeusage", "referenceusage"])
const PART_KINDS = Set(["partdef", "partusage"])
_kind_is(info::SymbolInfo, kinds) = lowercase(info.kind) in kinds

"""Return declared and inherited attributes of `info`."""
function attributes(info::SymbolInfo)
    info.attributes_cache !== nothing && return info.attributes_cache
    declared = SymbolInfo[c for c in children(info) if _kind_is(c, ATTRIBUTE_KINDS)]
    by_name = Dict(c.name => c for c in declared)
    for inherited in _inherited_attributes(info, Set{String}())
        get!(by_name, inherited.name, inherited)
    end
    reported = String[String(get(f, "name", "")) for f in get(info.raw, "attributes", Any[])]
    ordered = SymbolInfo[by_name[n] for n in reported if haskey(by_name, n)]
    append!(ordered, SymbolInfo[c for c in declared if !(c.name in reported)])
    info.attributes_cache = ordered
    return ordered
end

function _inherited_attributes(info::SymbolInfo, visited::Set{String})
    (info.model === nothing || info.id in visited) && return SymbolInfo[]
    push!(visited, info.id)
    inherited = SymbolInfo[]
    for specialization in info.specializations
        target = specialization.target_id
        (isempty(target) || target in visited) && continue
        supertype = get_symbol(info.model, target; lookup=:element_id)
        supertype === nothing && continue
        append!(inherited, SymbolInfo[c for c in children(supertype)
                                      if _kind_is(c, ATTRIBUTE_KINDS)])
        append!(inherited, _inherited_attributes(supertype, visited))
    end
    inherited
end

"""Return the part definitions and usages directly contained by `info`."""
parts(info::SymbolInfo) = SymbolInfo[c for c in children(info) if _kind_is(c, PART_KINDS)]
"""Return a named attribute symbol, or `nothing` when it is absent."""
get_attr(info::SymbolInfo, name::AbstractString) =
    begin
        for attr in attributes(info)
            attr.name == name && return attr
        end
        nothing
    end

"""Return typed facts for the attributes reported on `info`."""
function attribute_facts(info::SymbolInfo)
    require_capability(info.model.connection, CAPABILITY_SYMBOL_ATTRIBUTES)
    return AttributeFacts[AttributeFacts(a) for a in get(info.raw, "attributes", Any[])]
end

"""Return typed semantic facts for `info`."""
function facts(info::SymbolInfo)
    require_capability(info.model.connection, CAPABILITY_TYPE_FACTS)
    raw_attrs = AttributeFacts[AttributeFacts(a) for a in get(info.raw, "attributes", Any[])]
    SymbolFacts(info.id, info.name, info.kind, info.type_facts, info.multiplicity,
                info.specializations, raw_attrs, info.withheld_library_attributes)
end

function Base.getproperty(model::Model, name::Symbol)
    name === :roots && return SymbolInfo[SymbolInfo(raw, model) for raw in getfield(model, :roots)]
    name === :root && return isempty(getfield(model, :roots)) ? nothing :
        SymbolInfo(first(getfield(model, :roots)), model)
    return getfield(model, name)
end

"""
Return the symbol the qualified name `fqn` resolves to (see `get_symbol`), which
may carry another id, or `default`.
"""
function Base.get(model::Model, fqn::AbstractString, default=nothing)
    for r in model.roots
        r.id == fqn && return r
    end
    info = get_symbol(model, fqn)
    info === nothing ? default : info
end

function _walk_symbols(model::Model)
    found = SymbolInfo[]
    queue = copy(model.roots)
    while !isempty(queue)
        current = popfirst!(queue)
        append!(found, children(current))
        append!(queue, children(current))
    end
    found
end

function _edit_distance(left::String, right::String)
    previous = collect(0:length(right))
    for (i, a) in enumerate(left)
        current = Vector{Int}(undef, length(right) + 1)
        current[1] = i
        for (j, b) in enumerate(right)
            current[j + 1] = min(current[j] + 1, previous[j + 1] + 1,
                                 previous[j] + (a == b ? 0 : 1))
        end
        previous = current
    end
    previous[end]
end

function _near_names(model::Model, name::String)
    candidates = String[]
    for info in Iterators.flatten((model.roots, _walk_symbols(model)))
        isempty(info.name) || push!(candidates, info.name)
        isempty(info.id) || info.id == info.name || push!(candidates, info.id)
    end
    unique!(candidates)
    scored = Tuple{Float64,String}[]
    for candidate in candidates
        width = max(length(name), length(candidate))
        width == 0 && continue
        score = 1 - _edit_distance(name, candidate) / width
        score >= 0.6 && push!(scored, (score, candidate))
    end
    sort!(scored; by=entry -> (-entry[1], entry[2]))
    String[entry[2] for entry in Iterators.take(scored, 3)]
end

"""
Find a model symbol by short name or by the id it reports; an alias is found as the
alias, where `get` resolves the name to the element it names.
"""
function find(model::Model, name::AbstractString)
    for r in model.roots
        (r.name == name || r.id == name) && return r
    end
    if occursin("::", name)
        exact = get_symbol(model, name; lookup=:element_id)
        exact === nothing || return exact
    end
    if has_capability(model.connection, CAPABILITY_QUERY)
        elements = query(model; select=["owner"],
                         where=Dict("@type" => "PrimitiveConstraint", "operator" => "=",
                                    "property" => "name", "value" => String(name)))
        for element in elements
            info = get_symbol(model, String(element.id); lookup=:element_id)
            info === nothing || return info
        end
    end
    candidates = _walk_symbols(model)
    for candidate in candidates
        candidate.name == name && return candidate
    end
    if occursin("::", name)
        elements = query(model; select=[], where=Dict("@type" => "PrimitiveConstraint",
            "operator" => "=", "property" => "qualifiedName", "value" => String(name)))
        for element in elements
            info = get_symbol(model, String(element.id); lookup=:element_id)
            info === nothing || return info
        end
    end
    return nothing
end

function Base.getindex(model::Model, name::AbstractString)
    found = find(model, name)
    found === nothing && throw(SymbolNotFoundError(name, _near_names(model, String(name))))
    found
end
"""Return whether a short name or qualified identifier resolves in `model`."""
Base.haskey(model::Model, name::AbstractString) = find(model, name) !== nothing
Base.in(name::AbstractString, model::Model) = haskey(model, name)
