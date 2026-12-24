const WASM_ENV = "OPENSYSML_WASM_WASIP1"
const WASM_RUN_LINT_OPTIONS = "run_lint_options"
const WASM_FRAME_LIMIT = 128 << 20
const WASM_CODES = Dict(1 => "canceled", 2 => "unknown", 3 => "invalid_argument",
    4 => "deadline_exceeded", 5 => "not_found", 8 => "resource_exhausted",
    9 => "failed_precondition", 12 => "unimplemented", 13 => "internal")

mutable struct WasmTransport <: ConnectionTransport
    input::Base.PipeEndpoint
    output::Base.PipeEndpoint
    runner::Task
    interrupt::Function
    calls::ReentrantLock
    next_id::Int
end

function _launch_wasm(launch, path, workspace)
    task = @async try
        (transport=launch(path, workspace), error=nothing)
    catch error
        (transport=nothing, error=error)
    end
    outcome = try
        fetch(task)
    catch error
        # Keep the compilation worker's native state alive until it returns.
        errormonitor(@async begin
            while !istaskdone(task)
                try
                    wait(task)
                catch
                end
            end
            if !istaskfailed(task)
                transport = fetch(task).transport
                while transport !== nothing && isopen(transport)
                    try
                        close(transport)
                        break
                    catch err
                        err isa InterruptException || rethrow()
                    end
                end
            end
        end)
        if error isa TaskFailedException && error.task.exception isa InterruptException
            throw(error.task.exception)
        end
        rethrow()
    end
    outcome.error === nothing || throw(outcome.error)
    return outcome.transport
end

"""
    connect_wasm(; wasm=nothing, workspace=pwd(), timeout=30, version=nothing, require_capabilities=())

Run a local wasip1 sysml-wasm module in process using the optional Wasmtime_jll
extension. Load `Wasmtime_jll` before connecting. Pass a module path or set
`OPENSYSML_WASM_WASIP1`. The guest can read files in `workspace` only (or no
files if `workspace=nothing`). Close the connection when finished.
"""
function connect_wasm(; wasm::Union{AbstractString,Nothing}=nothing,
                      workspace::Union{AbstractString,Nothing}=pwd(), timeout::Real=30,
                      version::Union{AbstractString,Nothing}=nothing, require_capabilities=())
    isdir("/dev/fd") || throw(TransportError("the in-process engine requires POSIX /dev/fd pipes"))
    extension = Base.get_extension(@__MODULE__, :OpenSysMLWasmtimeExt)
    extension === nothing && throw(TransportError("install and load Wasmtime_jll to use connect_wasm"))
    timeout = Float64(timeout)
    isfinite(timeout) && timeout > 0 || throw(ArgumentError("timeout must be finite and positive"))
    path = wasm === nothing ? get(ENV, WASM_ENV, "") : String(wasm)
    isempty(path) && throw(TransportError("pass wasm= or set \$$(WASM_ENV) to the output of make build-wasm-wasip1"))
    isfile(path) || throw(TransportError("sysml-wasm module not found: $(path)"))
    path = abspath(path)
    directory = workspace === nothing ? nothing : abspath(workspace)
    directory === nothing || isdir(directory) || throw(ArgumentError("workspace is not a directory: $(directory)"))
    expected = version === nothing || isempty(version) ? nothing : String(version)
    required = Set(String(c) for c in require_capabilities)
    transport = _launch_wasm(extension.launch, path, directory)
    conn = Connection(path, true, nothing, nothing, timeout;
                      origin="in-process sysml-wasm at $(path)", version=expected,
                      require_capabilities=required, transport=transport)
    try
        _validate_connection(conn)
    catch
        close(conn)
        rethrow()
    end
    return conn
end

"""Run `f` with an in-process connection that is closed when `f` returns."""
function connect_wasm(f::Function; kwargs...)
    conn = connect_wasm(; kwargs...)
    try
        return f(conn)
    finally
        close(conn)
    end
end

Base.isopen(transport::WasmTransport) =
    isopen(transport.input) && !istaskdone(transport.runner)

function Base.close(transport::WasmTransport)
    transport.interrupt()
    close(transport.output)
    close(transport.input)
    timedwait(() -> istaskdone(transport.runner), 1)
    return nothing
end

struct WasmDeadline
    start::UInt64
    timeout::Float64
end

struct WasmDeadlineExceeded <: Exception end

_wasm_time_left(deadline::WasmDeadline) = deadline.timeout - (time_ns() - deadline.start) / 1e9

function _wasm_remaining(deadline::WasmDeadline)
    remaining = _wasm_time_left(deadline)
    remaining > 0 || throw(WasmDeadlineExceeded())
    return remaining
end

_wasm_read(fd, ptr, len) = ccall(:read, Cssize_t, (Base.RawFD, Ptr{UInt8}, Csize_t), fd, ptr, len)
_wasm_write(fd, ptr, len) = ccall(:write, Cssize_t, (Base.RawFD, Ptr{UInt8}, Csize_t), fd, ptr, len)

function _wasm_transfer(operation, pipe, data, deadline)
    offset = 0
    GC.@preserve data while offset < sizeof(data)
        _wasm_remaining(deadline)
        # The client ends are nonblocking; libuv still owns their descriptor lifetime.
        count = begin
            Base.iolock_begin()
            try
                Base.check_open(pipe)
                n = operation(Base._fd(pipe), pointer(data) + offset, sizeof(data) - offset)
                n < 0 ? ccall(:uv_translate_sys_error, Cint, (Cint,), Libc.errno()) : n
            finally
                Base.iolock_end()
            end
        end
        if count > 0
            offset += count
        elseif count == Base.UV_EAGAIN
            sleep(min(0.001, _wasm_remaining(deadline)))
        elseif count != Base.UV_EINTR
            count == 0 && throw(EOFError())
            Base.uv_error("sysml-wasm pipe", count)
        end
    end
    return data
end

struct WasmReply
    pipe::Base.PipeEndpoint
    deadline::WasmDeadline
    byte::Vector{UInt8}
end

Base.read(reply::WasmReply, ::Type{UInt8}) =
    only(_wasm_transfer(_wasm_read, reply.pipe, reply.byte, reply.deadline))
Base.read(reply::WasmReply, len::Integer) =
    _wasm_transfer(_wasm_read, reply.pipe, Vector{UInt8}(undef, len), reply.deadline)

function _read_wasm_frame(io)
    length_header = nothing
    header_bytes = 0
    while true
        line = UInt8[]
        while true
            byte = read(io, UInt8)
            header_bytes += 1
            header_bytes <= 8192 || throw(TransportError("sysml-wasm response header is too large"))
            byte == 0x0a && break
            push!(line, byte)
        end
        header = chomp(String(line) * "\n")
        isempty(header) && break
        fields = split(header, ':'; limit=2)
        length(fields) == 2 || throw(TransportError("invalid sysml-wasm response header"))
        if lowercase(fields[1]) == "content-length"
            length_header === nothing || throw(TransportError("duplicate sysml-wasm Content-Length header"))
            length_header = tryparse(Int, strip(fields[2]))
            length_header !== nothing && 0 <= length_header <= WASM_FRAME_LIMIT ||
                throw(TransportError("invalid sysml-wasm Content-Length header"))
        end
    end
    length_header === nothing && throw(TransportError("missing sysml-wasm Content-Length header"))
    bytes = read(io, length_header)
    length(bytes) == length_header || throw(EOFError())
    return JSON.parse(_normalize_proto_negative_zero(String(bytes)))
end

function _check_wasm_run_lint_options(conn::Connection, method::AbstractString, request)
    run = method == "ExecuteAction" || method == "ExecuteState"
    lint = method == "GetDiagnostics"
    (run || lint) && isopen(conn) || return nothing
    sets_options = any(pairs(request)) do (key, value)
        (value === nothing || ismissing(value)) && return false
        name = string(key)
        if run
            name == "seed" || (name == "draws" && value != "") ||
                (name == "clockStep" &&
                 (value isa AbstractString ? tryparse(Float64, value) : value) != 0)
        else
            name in ("disableLint", "enableLint") && !isempty(value)
        end
    end
    sets_options || return nothing
    info = server_info(conn)
    WASM_RUN_LINT_OPTIONS in info || throw(MissingCapabilityError(WASM_RUN_LINT_OPTIONS, info,
        "use a sysml-wasm module that advertises '$(WASM_RUN_LINT_OPTIONS)', or use sysml-grpc"))
    return nothing
end

function call(transport::WasmTransport, method::AbstractString, request, timeout)
    deadline = WasmDeadline(time_ns(), timeout)
    unsent_timeout() = ServiceTimeoutError(
        "deadline_exceeded", "$(method) timed out after $(timeout)s before sending its request", 0)
    if timeout == Inf
        lock(transport.calls)
    else
        while !trylock(transport.calls)
            remaining = _wasm_time_left(deadline)
            remaining > 0 || throw(unsent_timeout())
            sleep(min(0.001, remaining))
        end
    end
    try
        _wasm_time_left(deadline) > 0 || throw(unsent_timeout())
        isopen(transport.input) || throw(TransportError("the in-process connection is closed; open a new one"))
        id = (transport.next_id += 1)
        body = JSON.json(Dict("jsonrpc" => "2.0", "id" => id, "method" => method, "params" => request))
        sizeof(body) <= WASM_FRAME_LIMIT || throw(InvalidRequestError(
            "resource_exhausted", "sysml-wasm request exceeds the frame size limit", 0))
        _wasm_time_left(deadline) > 0 || throw(unsent_timeout())
        out = try
            _wasm_transfer(_wasm_write, transport.input, "Content-Length: $(sizeof(body))\r\n\r\n", deadline)
            _wasm_transfer(_wasm_write, transport.input, body, deadline)
            reply = _read_wasm_frame(WasmReply(transport.output, deadline, Vector{UInt8}(undef, 1)))
            _wasm_remaining(deadline)
            reply
        catch error
            if error isa InterruptException
                close(transport)
                rethrow()
            elseif error isa WasmDeadlineExceeded
                close(transport)
                throw(ServiceTimeoutError("deadline_exceeded", "$(method) timed out after $(timeout)s; the in-process connection was closed", 0))
            end
            error
        end
        result = out isa AbstractDict ? get(out, "result", nothing) : nothing
        fault = out isa AbstractDict ? get(out, "error", nothing) : nothing
        valid_result = out isa AbstractDict && !haskey(out, "error") && result isa AbstractDict
        valid_fault = out isa AbstractDict && !haskey(out, "result") && fault isa AbstractDict &&
            get(fault, "message", nothing) isa AbstractString && get(fault, "code", nothing) isa Integer
        if !(valid_result || valid_fault) || get(out, "jsonrpc", nothing) != "2.0" ||
            get(out, "id", nothing) !== id
            detail = if istaskdone(transport.runner)
                fetch(transport.runner)
            elseif out isa Exception
                sprint(showerror, out)
            end
            close(transport)
            throw(TransportError("$(method) received no valid sysml-wasm response" *
                                 (detail === nothing ? "" : ": $(detail)")))
        end
        if valid_fault
            throw(ConnectError(get(WASM_CODES, fault["code"], "unknown"), fault["message"], 0))
        end
        return result
    finally
        unlock(transport.calls)
    end
end
