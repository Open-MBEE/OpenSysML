abstract type ConnectionTransport end

mutable struct Connection
    base::String
    private::Bool
    closed::Bool
    process::Union{Base.Process,Nothing}
    stdin::Union{IO,Nothing}
    timeout::Float64
    info::Union{ServerInfo,Nothing}
    origin::String
    expected_version::Union{String,Nothing}
    required_capabilities::Set{String}
    token::Union{String,Nothing}
    transport::Union{ConnectionTransport,Nothing}
    Connection(base, private, process, stdin, timeout; origin="service at $(base)", version=nothing,
               require_capabilities=(), token=nothing, transport=nothing) =
        new(String(base), Bool(private), false, process, stdin, Float64(timeout), nothing,
            String(origin), version === nothing ? nothing : String(version),
            Set(String(c) for c in require_capabilities),
            token === nothing || isempty(String(token)) ? nothing : String(token), transport)
end

"""The environment variable `external` reads a bearer token from when none is given."""
const TOKEN_ENV = "OPENSYSML_GRPC_TOKEN"

function _token_request(token)
    requested = token === nothing || isempty(String(token)) ? get(ENV, TOKEN_ENV, nothing) : String(token)
    (requested === nothing || isempty(requested)) && return nothing
    return requested
end

function _base_url(address::AbstractString)
    a = String(strip(address))
    if !startswith(a, "http://") && !startswith(a, "https://")
        a = "http://" * a
    end
    return rstrip(a, '/')
end

function _version_request(version)
    requested = version === nothing || isempty(String(version)) ?
        get(ENV, "OPENSYSML_GRPC_VERSION", nothing) : String(version)
    (requested === nothing || isempty(requested)) && return nothing
    requested == "latest" || return requested
    try
        resolve_latest_version()
    catch err
        err isa TransportError && return nothing
        rethrow()
    end
end

"""
Connect to a running sysml-grpc service. A service on an address other machines
reach requires a bearer token, sent as `Authorization: Bearer` on every call:
`token`, or `\$OPENSYSML_GRPC_TOKEN` when none is given.
"""
function external(address::AbstractString; timeout::Real=30, version=nothing, require_capabilities=(),
                  token=nothing)
    expected = _version_request(version)
    conn = Connection(_base_url(address), false, nothing, nothing, Float64(timeout);
                      origin="service at $(_base_url(address)) (not started by this client)",
                      version=expected, require_capabilities=require_capabilities,
                      token=_token_request(token))
    if expected !== nothing || !isempty(conn.required_capabilities)
        try
            _validate_connection(conn)
        catch
            close(conn)
            rethrow()
        end
    end
    return conn
end

"""Start and connect to a private sysml-grpc service process."""
function private(; binary::Union{AbstractString,Nothing}=nothing, timeout::Real=30,
                 version=nothing, require_capabilities=(), user_library_path=nothing,
                 serve_external_engines=())
    bin = binary === nothing ? resolve_binary(; version=version) : String(binary)
    _is_executable_file(bin) || throw(TransportError("sysml-grpc binary is not an executable file: $(bin)"))
    # The child serves loopback for this process alone: the token meant for a
    # remote service must not become one the child demands (Windows names it in any case).
    istoken(name) = Sys.iswindows() ? uppercase(name) == TOKEN_ENV : name == TOKEN_ENV
    env = [name * "=" * value for (name, value) in ENV if !istoken(name)]
    args = String[]
    capabilities = String[String(c) for c in require_capabilities]
    if user_library_path !== nothing
        append!(args, ["-user-library-path", String(user_library_path)])
        push!(capabilities, CAPABILITY_USER_LIBRARY)
    end
    engines = serve_external_engines isa AbstractString ? String(serve_external_engines) :
              join(serve_external_engines, ",")
    if !isempty(engines)
        append!(args, ["-serve-external-engines", engines])
        push!(capabilities, CAPABILITY_ENGINES_EXTERNAL)
    end
    cmd = setenv(`$bin -port 0 -health-port 0 -report-address -exit-with-parent $args`, env)
    proc = try
        open(cmd, "r+")
    catch e
        throw(TransportError("could not start $(bin): $(sprint(showerror, e))"))
    end
    task = @async readline(proc.out)
    deadline = time() + Float64(timeout)
    while !istaskdone(task) && time() < deadline
        sleep(0.05)
    end
    if !istaskdone(task)
        _abort_child(proc)
        throw(TransportError("sysml-grpc reported no address within $(timeout)s"))
    end
    address = try
        fetch(task)
    catch
        nothing
    end
    if address === nothing || isempty(address)
        _abort_child(proc)
        throw(TransportError("sysml-grpc exited without reporting an address"))
    end
    expected = _version_request(version)
    conn = Connection(_base_url(address), true, proc, proc.in, Float64(timeout);
                      origin="binary $(bin)", version=expected,
                      require_capabilities=capabilities)
    try
        _validate_connection(conn)
    catch
        close(conn)
        rethrow()
    end
    return conn
end

function _abort_child(proc)
    try
        close(proc.in)
    catch
    end
    kill(proc)
    deadline = time() + 2
    while process_running(proc) && time() < deadline
        sleep(0.05)
    end
    process_running(proc) && kill(proc, Base.SIGKILL)
    try
        wait(proc)
    catch
    end
    return nothing
end

"""Connect to the configured service or start a private service."""
function connect(; timeout::Real=30, version=nothing, require_capabilities=(), token=nothing,
                 user_library_path=nothing, serve_external_engines=())
    if haskey(ENV, "OPENSYSML_SERVICE") && !isempty(ENV["OPENSYSML_SERVICE"])
        user_library_path === nothing ||
            throw(ArgumentError("user_library_path configures only a private service"))
        isempty(serve_external_engines) ||
            throw(ArgumentError("serve_external_engines configures only a private service"))
        return external(ENV["OPENSYSML_SERVICE"]; timeout=timeout, version=version,
                        require_capabilities=require_capabilities, token=token)
    end
    return private(; timeout, version, require_capabilities, user_library_path, serve_external_engines)
end

"""Run `f` with a connection that is closed when `f` returns."""
function connect(f::Function; kwargs...)
    conn = connect(; kwargs...)
    try
        return f(conn)
    finally
        close(conn)
    end
end

"""Close a connection and stop its private service process, if any."""
function Base.close(conn::Connection)
    conn.closed && return nothing
    conn.closed = true
    conn.transport === nothing || return close(conn.transport)
    conn.stdin === nothing || close(conn.stdin)
    if conn.process !== nothing
        deadline = time() + 5
        while process_running(conn.process) && time() < deadline
            sleep(0.05)
        end
        process_running(conn.process) && kill(conn.process)
        try
            wait(conn.process)
        catch
        end
    end
    conn.stdin = nothing
    conn.process = nothing
    return nothing
end

Base.isopen(conn::Connection) = !conn.closed && (conn.transport === nothing || isopen(conn.transport))

"""Call a service RPC with a dictionary request."""
function call(conn::Connection, method::AbstractString, request)
    conn.closed && throw(TransportError("the connection is closed; open a new one"))
    if conn.transport !== nothing
        _check_wasm_run_lint_options(conn, method, request)
        return call(conn.transport, method, request, conn.timeout)
    end
    body = JSON.json(request)
    headers = ["Content-Type" => "application/json"]
    conn.token === nothing || push!(headers, "Authorization" => "Bearer $(conn.token)")
    response = try
        HTTP.post("$(conn.base)/sysml.SysMLService/$(method)", headers, body;
                  status_exception=false, request_timeout=max(1, round(Int, conn.timeout)))
    catch e
        root = _transport_root_cause(e)
        message = sprint(showerror, root)
        failure = "$(method) failed: $(typeof(root)): $(message)"
        if root isa HTTP.TimeoutError
            throw(ServiceTimeoutError("deadline_exceeded", failure, 0))
        end
        throw(TransportError(failure))
    end
    content_type = lowercase(String(HTTP.header(response, "Content-Type")))
    is_json = occursin("application/json", content_type)
    if response.status != 200
        if is_json
            out = _parse_json(String(response.body), method, response.status)
            details = ServiceDetail[ServiceDetail(d) for d in get(out, "details", ()) if d isa AbstractDict]
            throw(ConnectError(get(out, "code", "unknown"), get(out, "message", ""), response.status;
                               details))
        end
        throw(TransportError("$(method) answered HTTP $(response.status) with a non-JSON body"))
    end
    is_json || throw(TransportError("$(method) answered HTTP 200 with a non-JSON body"))
    return _parse_json(String(response.body), method, response.status)
end

function _transport_root_cause(error)
    while true
        if error isa HTTP.ConnectError
            error = error.cause
        elseif error isa TaskFailedException
            stack = Base.current_exceptions(error.task; backtrace=false)
            cause = isempty(stack) ? getfield(error.task, :result) : last(stack).exception
            (cause === nothing || cause === error) && return error
            error = cause
        elseif error isa CompositeException
            isempty(error.exceptions) && return error
            error = first(error.exceptions)
        else
            return error
        end
    end
end

const PROTO_NEGATIVE_DOUBLE_ZERO =
    r"(?<!\\)\"(?:probability|finalTime|realValue|real|imaginary|realMagnitude|scaleNum|scaleDen|exponent)\"(\s*:\s*)-0(?=\s*[,}\]])"

function _normalize_proto_negative_zero(text::AbstractString)
    replace(String(text), PROTO_NEGATIVE_DOUBLE_ZERO => matched ->
        replace(String(matched), r"-0$" => "-0.0"))
end

function _parse_json(text::AbstractString, method::AbstractString, status::Integer)
    return try
        JSON.parse(_normalize_proto_negative_zero(text))
    catch
        throw(TransportError("$(method) answered HTTP $(status) with undecodable JSON"))
    end
end

"""Return cached service version and capability information."""
function server_info(conn::Connection)
    if conn.info === nothing
        try
            out = call(conn, "GetServerInfo", Dict{String,Any}())
            conn.info = ServerInfo(get(out, "version", ""), get(out, "capabilities", Any[]), true,
                                   conn.origin, get(out, "userLibraryConfigured", false))
        catch e
            if e isa UnsupportedOperationError
                conn.info = ServerInfo("", Set{String}(), false, conn.origin)
            else
                rethrow()
            end
        end
    end
    info = conn.info::ServerInfo
    _raise_if_mismatch(conn, info)
    return info
end

"""Return whether the connected service advertises `name`."""
has_capability(conn::Connection, name::AbstractString) = name in server_info(conn)
require_capability(conn::Connection, capability::AbstractString) =
    require_capability(server_info(conn), capability)

function _raise_if_mismatch(conn::Connection, info::ServerInfo)
    reason = mismatch_reason(info; version=conn.expected_version)
    reason === nothing && return nothing
    remedy = conn.transport !== nothing ?
        "pass a sysml-wasm module built for $(conn.expected_version) or pass version=nothing" :
        conn.private ?
        "the binary this client started is not $(conn.expected_version); install that release or pass version=nothing" :
        "stop the service at $(conn.base) and start the requested release"
    throw(StaleServiceError(conn.base, reason, remedy, info))
end

function _validate_connection(conn::Connection)
    info = server_info(conn)
    for capability in sort!(collect(conn.required_capabilities))
        require_capability(info, capability)
    end
    return nothing
end

function _translate(f::Function; not_found=ModelNotFoundError, capabilities=(), connection=nothing)
    try
        return f()
    catch e
        e isa ConnectError || rethrow()
        if e.code == "unimplemented" && !isempty(capabilities)
            capability = findfirst(c -> occursin(String(c), e.message), capabilities)
            name = capability === nothing ? first(capabilities) : capabilities[capability]
            info = connection === nothing ? nothing : server_info(connection)
            throw(MissingCapabilityError(String(name), info, upgrade_remedy(name)))
        elseif e.code == "not_found" && occursin("symbol not found: ", lowercase(e.message))
            name = split(e.message, "symbol not found: "; limit=2)[end]
            throw(SymbolNotFoundError(name))
        elseif e.code == "not_found" &&
               (e isa ModelFileNotFoundError ||
                occursin("model not found", lowercase(e.message)) ||
                occursin("file not found", lowercase(e.message)) ||
                occursin("no such file", lowercase(e.message)))
            rethrow()
        elseif e.code == "not_found" && not_found !== ModelNotFoundError
            not_found === SymbolNotFoundError && begin
                name = split(e.message, "symbol not found: "; limit=2)[end]
                throw(SymbolNotFoundError(name))
            end
            not_found isa Function && applicable(not_found, e.message, e.code) &&
                throw(not_found(e.message, e.code))
            throw(ConnectError(e.code, e.message, e.http_status; not_found=not_found, details=e.details))
        end
        rethrow()
    end
end
