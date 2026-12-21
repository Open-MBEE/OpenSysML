module OpenSysMLWasmtimeExt

using OpenSysML: TransportError, WasmTransport
using Wasmtime_jll: libwasmtime

const Handle = Ptr{Cvoid}
const COMMAND = "sysml-wasm"
const MODULE_LIMIT = 128 << 20
const SLOT_LOCK = ReentrantLock()
const RUNNING = Ref(0)
const WORKER_LIMIT = Ref(0)

function __init__()
    configured = tryparse(Int, get(ENV, "UV_THREADPOOL_SIZE", "4"))
    WORKER_LIMIT[] = min(Base.max_ccall_threads, max(1, something(configured, 1)))
end

# These layouts match the Wasmtime 46 C API in extern.h and wasm.h.
struct WasmFunc
    store_id::UInt64
    private::Handle
end

struct ByteVec
    size::Csize_t
    data::Ptr{UInt8}
end

function _slot(delta)
    lock(SLOT_LOCK) do
        # Leave at least one libuv worker available for Julia's other work.
        if delta > 0 && RUNNING[] >= WORKER_LIMIT[] - 1
            throw(TransportError("no worker available for sysml-wasm; close an engine or increase UV_THREADPOOL_SIZE before starting Julia"))
        end
        RUNNING[] += delta
    end
end

function _message(handle; trap=false)
    msg = Ref{ByteVec}()
    if trap
        ccall((:wasm_trap_message, libwasmtime), Cvoid, (Handle, Ref{ByteVec}), handle, msg)
        ccall((:wasm_trap_delete, libwasmtime), Cvoid, (Handle,), handle)
    else
        ccall((:wasmtime_error_message, libwasmtime), Cvoid, (Handle, Ref{ByteVec}), handle, msg)
        ccall((:wasmtime_error_delete, libwasmtime), Cvoid, (Handle,), handle)
    end
    try
        return rstrip(unsafe_string(msg[].data, msg[].size), '\0')
    finally
        ccall((:wasm_byte_vec_delete, libwasmtime), Cvoid, (Ref{ByteVec},), msg)
    end
end

function _check(error, operation)
    error == C_NULL || throw(TransportError("$(operation): $(_message(error))"))
end

_fd_path(io) = "/dev/fd/$(reinterpret(Cint, Base._fd(io)))"

function _configure_wasi(ctx, input, output, workspace)
    wasi = ccall((:wasi_config_new, libwasmtime), Handle, ())
    try
        argv = [COMMAND]
        ccall((:wasi_config_set_argv, libwasmtime), Bool,
              (Handle, Csize_t, Ptr{Cstring}), wasi, length(argv), argv) ||
            throw(TransportError("could not configure sysml-wasm arguments"))
        if workspace !== nothing
            ccall((:wasi_config_set_env, libwasmtime), Bool,
                  (Handle, Csize_t, Ptr{Cstring}, Ptr{Cstring}), wasi, 1, ["PWD"], [workspace]) ||
                throw(TransportError("could not configure sysml-wasm working directory"))
            ccall((:wasi_config_preopen_dir, libwasmtime), Bool,
                  (Handle, Cstring, Cstring, Csize_t, Csize_t), wasi, workspace, workspace, 1, 1) ||
                throw(TransportError("could not grant sysml-wasm read access to $(workspace)"))
        end
        ccall((:wasi_config_set_stdin_file, libwasmtime), Bool,
              (Handle, Cstring), wasi, _fd_path(input)) ||
            throw(TransportError("Wasmtime could not open the sysml-wasm input pipe"))
        ccall((:wasi_config_set_stdout_file, libwasmtime), Bool,
              (Handle, Cstring), wasi, _fd_path(output)) ||
            throw(TransportError("Wasmtime could not open the sysml-wasm output pipe"))
        ccall((:wasi_config_inherit_stderr, libwasmtime), Cvoid, (Handle,), wasi)
    catch
        ccall((:wasi_config_delete, libwasmtime), Cvoid, (Handle,), wasi)
        rethrow()
    end
    # set_wasi takes ownership even on failure.
    _check(ccall((:wasmtime_context_set_wasi, libwasmtime), Handle, (Handle, Handle), ctx, wasi),
           "could not configure sysml-wasm WASI")
end

function _load(engine, ctx, path)
    bytes = try
        open(path) do io
            info = stat(io)
            isfile(info) || throw(TransportError("sysml-wasm module is not a regular file: $(path)"))
            info.size <= MODULE_LIMIT ||
                throw(TransportError("sysml-wasm module exceeds the $(MODULE_LIMIT)-byte limit: $(path)"))
            data = read(io, info.size + 1)
            length(data) <= info.size ||
                throw(TransportError("sysml-wasm module grew while being read: $(path)"))
            data
        end
    catch error
        (error isa TransportError || error isa InterruptException) && rethrow()
        throw(TransportError("could not read $(path): $(sprint(showerror, error))"))
    end
    module_ptr = Ref{Handle}(C_NULL)
    err = Base.@threadcall((:wasmtime_module_new, libwasmtime), Handle,
        (Handle, Ptr{UInt8}, Csize_t, Ptr{Handle}), engine, bytes, length(bytes), module_ptr)
    _check(err, "could not compile $(path) as wasip1 (use make build-wasm-wasip1)")
    linker = ccall((:wasmtime_linker_new, libwasmtime), Handle, (Handle,), engine)
    try
        _check(ccall((:wasmtime_linker_define_wasi, libwasmtime), Handle, (Handle,), linker),
               "could not link WASI")
        _check(ccall((:wasmtime_linker_module, libwasmtime), Handle,
                     (Handle, Handle, Cstring, Csize_t, Handle),
                     linker, ctx, COMMAND, sizeof(COMMAND), module_ptr[]),
               "could not link $(path) as wasip1 (use make build-wasm-wasip1)")
        start = Ref{WasmFunc}()
        _check(ccall((:wasmtime_linker_get_default, libwasmtime), Handle,
                     (Handle, Handle, Cstring, Csize_t, Ref{WasmFunc}),
                     linker, ctx, COMMAND, sizeof(COMMAND), start),
               "could not find the sysml-wasm entry point")
        return start
    finally
        ccall((:wasmtime_linker_delete, libwasmtime), Cvoid, (Handle,), linker)
        ccall((:wasmtime_module_delete, libwasmtime), Cvoid, (Handle,), module_ptr[])
    end
end

if VERSION >= v"1.12"
    @eval function _call_start(fn, ctx, start, trap)
        @ccall gc_safe=true $fn(ctx::Handle, start::Ptr{WasmFunc}, C_NULL::Handle,
                              0::Csize_t, C_NULL::Handle, 0::Csize_t, trap::Ptr{Handle})::Handle
    end
else
    function _call_start(fn, ctx, start, trap)
        state = ccall(:jl_gc_safe_enter, Int8, ())
        result = ccall(fn, Handle, (Handle, Ptr{WasmFunc}, Handle, Csize_t, Handle, Csize_t, Ptr{Handle}),
                       ctx, start, C_NULL, 0, C_NULL, 0, trap)
        ccall(:jl_gc_safe_leave, Cvoid, (Int8,), state)
        return result
    end
end

function _run_worker(fn::Handle, args::Handle, out::Handle)
    ptr = Ptr{Handle}(args)
    ctx = unsafe_load(ptr, 1)
    start = Ptr{WasmFunc}(unsafe_load(ptr, 2))
    trap = Ptr{Handle}(unsafe_load(ptr, 3))
    result = _call_start(fn, ctx, start, trap)
    unsafe_store!(Ptr{Handle}(out), result)
    return sizeof(Handle)
end

function _run(ctx, start)
    trap = Ref{Handle}(C_NULL)
    # Unlike @threadcall's wrapper, mark the blocked guest call GC-safe.
    worker = @cfunction(_run_worker, Int, (Handle, Handle, Handle))
    native = cglobal((:wasmtime_func_call, libwasmtime))
    err = Base.do_threadcall(worker, native, Handle,
        Any[Handle, Ptr{WasmFunc}, Ptr{Handle}], Any[ctx, start, trap])
    trap[] != C_NULL && return _message(trap[]; trap=true)
    err == C_NULL && return nothing
    status = Ref{Cint}()
    if ccall((:wasmtime_error_exit_status, libwasmtime), Bool,
             (Handle, Ref{Cint}), err, status) && status[] == 0
        ccall((:wasmtime_error_delete, libwasmtime), Cvoid, (Handle,), err)
        return nothing
    end
    return _message(err)
end

function launch(path, workspace)
    _slot(1)
    engine = Ref{Handle}(C_NULL)
    engine_lock = ReentrantLock()
    store = C_NULL
    input, output = Pipe(), Pipe()
    interrupt() = lock(engine_lock) do
        if engine[] != C_NULL
            ccall((:wasmtime_engine_increment_epoch, libwasmtime), Cvoid, (Handle,), engine[])
        end
    end
    function release()
        if store != C_NULL
            ccall((:wasmtime_store_delete, libwasmtime), Cvoid, (Handle,), store)
        end
        lock(engine_lock) do
            if engine[] != C_NULL
                ccall((:wasm_engine_delete, libwasmtime), Cvoid, (Handle,), engine[])
                engine[] = C_NULL
            end
        end
        _slot(-1)
    end
    try
        Base.link_pipe!(input; writer_supports_async=true)
        Base.link_pipe!(output; reader_supports_async=true)
        config = ccall((:wasm_config_new, libwasmtime), Handle, ())
        ccall((:wasmtime_config_epoch_interruption_set, libwasmtime), Cvoid, (Handle, Bool), config, true)
        engine[] = ccall((:wasm_engine_new_with_config, libwasmtime), Handle, (Handle,), config)
        engine[] != C_NULL || throw(TransportError("could not create the Wasmtime engine"))
        store = ccall((:wasmtime_store_new, libwasmtime), Handle, (Handle, Handle, Handle), engine[], C_NULL, C_NULL)
        ctx = ccall((:wasmtime_store_context, libwasmtime), Handle, (Handle,), store)
        _configure_wasi(ctx, input.out, output.in, workspace)
        close(input.out)
        close(output.in)
        ccall((:wasmtime_context_set_epoch_deadline, libwasmtime), Cvoid, (Handle, UInt64), ctx, 1)
        start = _load(engine[], ctx, path)
        runner = @async try
            _run(ctx, start)
        catch error
            sprint(showerror, error)
        finally
            release()
        end
        return WasmTransport(input.in, output.out, runner, interrupt, ReentrantLock(), 0)
    catch
        release()
        close(input.in)
        close(input.out)
        close(output.in)
        close(output.out)
        rethrow()
    end
end

end
