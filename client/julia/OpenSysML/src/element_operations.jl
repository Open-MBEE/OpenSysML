"""
    OperationResult

What one metamodel operation returned for an element: the `element` it was invoked on, the
operation's specification `name`, the metaclass declaring it (`defining_class`, empty when the
element's metaclass declares none of that name), whether it returns a collection (`many`), its
`values` in order — an [`ElementIdentity`](@ref), a `String`, a `Bool`, an `Int64`, a `Float64`,
or the decimal text of a number beyond those — `unsupported`, the reason it has no answer when
it cannot be answered (empty when it was), and the `excluded_documents` the model was read
without. `property_elements`, `property_value` and `is_answered` read it as they read an
[`ElementProperty`](@ref).
"""
struct OperationResult
    element::ElementIdentity
    name::String
    defining_class::String
    many::Bool
    values::Vector{Any}
    unsupported::String
    excluded_documents::Vector{ExcludedDocument}
end

property_elements(result::OperationResult) =
    ElementIdentity[v for v in result.values if v isa ElementIdentity]
property_value(result::OperationResult) = isempty(result.values) ? nothing : result.values[1]
is_answered(result::OperationResult) = isempty(result.unsupported)
Base.show(io::IO, result::OperationResult) =
    is_answered(result) ? print(io, "OperationResult(", result.name, " = ", result.values, ")") :
    print(io, "OperationResult(", result.name, ": ", result.unsupported, ")")

_argument_value(value::ElementIdentity) = Dict{String,Any}("element" => Dict{String,Any}("id" => value.id))
_argument_value(value::Bool) = Dict{String,Any}("boolValue" => value)
# int64 travels as a decimal string in protobuf JSON.
_argument_value(value::Integer) = Dict{String,Any}("intValue" => string(Int64(value)))
_argument_value(value::Real) = Dict{String,Any}("realValue" => Float64(value))
_argument_value(value::AbstractString) = Dict{String,Any}("stringValue" => String(value))
_argument_value(value) =
    throw(ArgumentError("an operation argument is an ElementIdentity, a string, a Bool, an integer or a real, not $(typeof(value))"))

_argument_values(::Nothing) = Any[]
_argument_values(values::Union{AbstractVector,Tuple,AbstractSet}) = Any[_argument_value(v) for v in values]
_argument_values(value) = Any[_argument_value(value)]

"""
    invoke_operation(model, element, operation, arguments...; lookup=:either)

Evaluate one operation the KerML or SysML metamodel declares on an element, by its
specification name (`specializes`, `allSupertypes`, `inheritedMemberships`, `resolve`,
`directionOf`, …), by the body the specification gives it, over the model with its implied
relationships included. `element` and `lookup` name the element as `element_properties` takes
them. Each of `arguments` is a pair from a parameter's specification name to its value:
an [`ElementIdentity`](@ref), a string (for an element parameter a qualified name or an id),
a `Bool`, an integer, a real, a collection of those for a collection parameter, or `nothing`
for none:

    invoke_operation(model, "Demo::Pair", "specializes", "supertype" => "Demo::Unit")

An operation that cannot be answered — the element's metaclass declares none of that name, the
arguments do not fit its parameters, or OpenSysML cannot evaluate it for the element — says why
in `unsupported` and does not throw. Requires the `element_operations` capability.
"""
function invoke_operation(model::Model, element::AbstractString, operation::AbstractString,
                          arguments::Pair...; lookup::Symbol=:either)
    isempty(strip(operation)) && throw(ArgumentError("an operation name is required"))
    require_capability(model.connection, CAPABILITY_ELEMENT_OPERATIONS)
    request = Dict{String,Any}("modelHash" => model.hash, "elementId" => String(element),
                               "operation" => String(operation))
    stated = lookup_kind(model, lookup)
    stated === nothing || (request["lookup"] = stated)
    isempty(arguments) ||
        (request["arguments"] = Any[Dict{String,Any}("name" => String(name), "values" => _argument_values(value))
                                    for (name, value) in arguments])
    answer = _translate(; capabilities=(CAPABILITY_ELEMENT_OPERATIONS,), connection=model.connection) do
        call(model.connection, "InvokeElementOperation", request)
    end
    _check_error(answer, "InvokeElementOperation")
    result = get(answer, "result", Dict{String,Any}())
    return OperationResult(ElementIdentity(get(answer, "element", Dict{String,Any}())),
                           String(get(result, "name", "")), String(get(result, "definingClass", "")),
                           Bool(get(result, "many", false)),
                           Any[_property_value(v) for v in get(result, "values", Any[])],
                           String(get(result, "unsupported", "")), _excluded_documents(answer))
end
