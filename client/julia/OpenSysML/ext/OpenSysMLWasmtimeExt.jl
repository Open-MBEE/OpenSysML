module OpenSysMLWasmtimeExt

using OpenSysML: TransportError, WasmTransport
using Wasmtime_jll: libwasmtime

const Handle = Ptr{Cvoid}
const COMMAND = "sysml-wasm"
const MODULE_LIMIT = 128 << 20
const SLOT_LOCK = ReentrantLock()
const SLOT_CHANGED = Threads.Condition(SLOT_LOCK)
const RUNNING = Ref(0)
mutable struct RunnerStops
    @atomic callbacks::Vector{Function}
end

const STOP_RUNNERS = RunnerStops(Function[])
const EXITING = Ref(false)
const WORKER_LIMIT = Ref(0)
const WORK_LOCK = ReentrantLock()

mutable struct WorkerCompletion
    signal::Base.AsyncCondition
    @atomic finished::Bool
end

WorkerCompletion() = WorkerCompletion(Base.AsyncCondition(), false)

const WORK_COMPLETIONS = Union{WorkerCompletion,Nothing}[]

function __init__()
    configured = tryparse(Int, get(ENV, "UV_THREADPOOL_SIZE", "4"))
    WORKER_LIMIT[] = min(Base.max_ccall_threads, max(1, something(configured, 1)))
    resize!(WORK_COMPLETIONS, WORKER_LIMIT[])
    fill!(WORK_COMPLETIONS, nothing)
    atexit(_interrupt_at_exit)
    atexit(_shutdown)
end

function _notify_worker(idx::Cint)
    done = WORK_COMPLETIONS[idx]
    if done !== nothing
        @atomic :release done.finished = true
        # jl_work_notifier runs under Julia's libuv lock. The same lock serializes
        # handle teardown, including Julia's uv_walk and drain at exit.
        handle = @atomic done.signal.handle
        if handle != C_NULL && ccall(:uv_is_closing, Cint, (Handle,), handle) == 0
            ccall(:uv_async_send, Cint, (Handle,), handle)
        end
    end
    return nothing
end

# Run a C call on a libuv worker without unwinding GC roots or native handles on interrupts.
function _queue_worker(fun_ptr::Ptr{Cvoid}, cfptr::Ptr{Cvoid}, rettype::Type,
                       argtypes::Vector, argvals::Vector)
    roots = Any[]
    args_size = isempty(argtypes) ? 0 : sum(Core.sizeof, argtypes)
    args_arr = Vector{UInt8}(undef, args_size)
    ptr = pointer(args_arr)
    for (T, x) in zip(argtypes, argvals)
        isbitstype(T) || throw(ArgumentError("worker call requires isbits argument types"))
        y = Base.cconvert(T, x)
        push!(roots, y)
        unsafe_store!(convert(Ptr{T}, ptr), Base.unsafe_convert(T, y)::T)
        ptr += Core.sizeof(T)
    end
    ret_arr = Vector{UInt8}(undef, Core.sizeof(rettype))
    idx, done = lock(WORK_LOCK) do
        slot = findfirst(isnothing, WORK_COMPLETIONS)
        slot === nothing && throw(TransportError("no worker slot available for sysml-wasm"))
        completion = WorkerCompletion()
        WORK_COMPLETIONS[slot] = completion
        Cint(slot), completion
    end
    notify_cb = @cfunction(_notify_worker, Cvoid, (Cint,))
    caught = nothing
    GC.@preserve args_arr ret_arr roots begin
        ccall(:jl_queue_work, Cvoid,
              (Ptr{Cvoid}, Ptr{Cvoid}, Ptr{UInt8}, Ptr{UInt8}, Ptr{Cvoid}, Cint),
              fun_ptr, cfptr, args_arr, ret_arr, notify_cb, idx)
        # AsyncCondition resets on wait; completion must survive an interrupted wait.
        while !(@atomic :acquire done.finished)
            try
                wait(done.signal)
            catch error
                caught = error
            end
        end
        result = unsafe_load(convert(Ptr{rettype}, pointer(ret_arr)))
    end
    try
        close(done.signal)
    finally
        lock(WORK_LOCK) do
            WORK_COMPLETIONS[idx] = nothing
        end
    end
    return result, caught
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

function _slot(delta, stop=nothing)
    lock(SLOT_LOCK) do
        if delta > 0
            _check_not_exiting()
            # Leave at least one libuv worker available for Julia's other work.
            if RUNNING[] >= WORKER_LIMIT[] - 1
                throw(TransportError("no worker available for sysml-wasm; close an engine or increase UV_THREADPOOL_SIZE before starting Julia"))
            end
        end
        RUNNING[] += delta
        if delta < 0
            if stop !== nothing
                @atomic STOP_RUNNERS.callbacks = filter(f -> f !== stop, STOP_RUNNERS.callbacks)
            end
            notify(SLOT_CHANGED)
        end
    end
end

function _check_not_exiting()
    EXITING[] && throw(TransportError("cannot start sysml-wasm while Julia is exiting"))
end

function _interrupt_at_exit(exitcode::Cint)
    exitcode == 128 || return
    # The forced-exit hook can run on a task already waiting; Julia closes pipes and drains libuv.
    for stop in (@atomic STOP_RUNNERS.callbacks)
        stop(true)
    end
    return nothing
end

function _shutdown(exitcode::Cint)
    # Julia's signal trampoline passes 128 to atexit, even during a normal shutdown already in progress.
    exitcode == 128 && return
    Base.disable_sigint() do
        runners = lock(SLOT_LOCK) do
            EXITING[] = true
            @atomic STOP_RUNNERS.callbacks
        end
        for stop in runners
            stop(false)
        end
        # Native compilation cannot be canceled; drain it before libuv closes the worker signals.
        lock(SLOT_CHANGED) do
            while RUNNING[] > 0
                wait(SLOT_CHANGED)
            end
        end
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

if VERSION >= v"1.12"
    @eval function _call_module_new(fn, engine, bytes, len, out_mod)
        @ccall gc_safe=true $fn(engine::Handle, bytes::Ptr{UInt8}, len::Csize_t, out_mod::Ptr{Handle})::Handle
    end
    @eval function _call_start(fn, ctx, start, trap)
        @ccall gc_safe=true $fn(ctx::Handle, start::Ptr{WasmFunc}, C_NULL::Handle,
                              0::Csize_t, C_NULL::Handle, 0::Csize_t, trap::Ptr{Handle})::Handle
    end
else
    function _call_module_new(fn, engine, bytes, len, out_mod)
        state = ccall(:jl_gc_safe_enter, Int8, ())
        result = ccall(fn, Handle, (Handle, Ptr{UInt8}, Csize_t, Ptr{Handle}),
                       engine, bytes, len, out_mod)
        ccall(:jl_gc_safe_leave, Cvoid, (Int8,), state)
        return result
    end
    function _call_start(fn, ctx, start, trap)
        state = ccall(:jl_gc_safe_enter, Int8, ())
        result = ccall(fn, Handle, (Handle, Ptr{WasmFunc}, Handle, Csize_t, Handle, Csize_t, Ptr{Handle}),
                       ctx, start, C_NULL, 0, C_NULL, 0, trap)
        ccall(:jl_gc_safe_leave, Cvoid, (Int8,), state)
        return result
    end
end

function _compile_worker(fn::Handle, args::Handle, out::Handle)
    ptr = Ptr{Handle}(args)
    engine = unsafe_load(ptr, 1)
    bytes = Ptr{UInt8}(unsafe_load(ptr, 2))
    len = unsafe_load(Ptr{Csize_t}(args), 3)
    out_mod = Ptr{Handle}(unsafe_load(ptr, 4))
    result = _call_module_new(fn, engine, bytes, len, out_mod)
    unsafe_store!(Ptr{Handle}(out), result)
    return sizeof(Handle)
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

function _load(engine, ctx, path)
    bytes = try
        Base.disable_sigint() do
            open(path; lock=false) do io
                info = stat(io)
                isfile(info) || throw(TransportError("sysml-wasm module is not a regular file: $(path)"))
                info.size <= MODULE_LIMIT ||
                    throw(TransportError("sysml-wasm module exceeds the $(MODULE_LIMIT)-byte limit: $(path)"))
                data = read(io, info.size + 1)
                length(data) <= info.size ||
                    throw(TransportError("sysml-wasm module grew while being read: $(path)"))
                data
            end
        end
    catch error
        (error isa TransportError || error isa InterruptException) && rethrow()
        throw(TransportError("could not read $(path): $(sprint(showerror, error))"))
    end
    module_ptr = Ref{Handle}(C_NULL)
    worker = @cfunction(_compile_worker, Int, (Handle, Handle, Handle))
    native = cglobal((:wasmtime_module_new, libwasmtime))
    err, caught = _queue_worker(worker, native, Handle,
        Any[Handle, Ptr{UInt8}, Csize_t, Ptr{Handle}],
        Any[engine, bytes, Csize_t(length(bytes)), module_ptr])
    if caught !== nothing
        err != C_NULL && ccall((:wasmtime_error_delete, libwasmtime), Cvoid, (Handle,), err)
        module_ptr[] != C_NULL && ccall((:wasmtime_module_delete, libwasmtime), Cvoid, (Handle,), module_ptr[])
        throw(caught)
    end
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

function _run(ctx, start)
    trap = Ref{Handle}(C_NULL)
    # Mark the blocked guest call GC-safe and keep handles pinned until it returns.
    worker = @cfunction(_run_worker, Int, (Handle, Handle, Handle))
    native = cglobal((:wasmtime_func_call, libwasmtime))
    err, _ = _queue_worker(worker, native, Handle,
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
    engine = Ref{Handle}(C_NULL)
    engine_lock = ReentrantLock()
    store = C_NULL
    released = Ref(false)
    runner = nothing
    input, output = Pipe(), Pipe()
    interrupt() = lock(engine_lock) do
        if engine[] != C_NULL
            ccall((:wasmtime_engine_increment_epoch, libwasmtime), Cvoid, (Handle,), engine[])
        end
    end
    function stop(forced)
        if forced
            # A held engine lock means an epoch bump or engine deletion is already in progress.
            if !islocked(engine_lock) && trylock(engine_lock)
                try
                    interrupt()
                finally
                    unlock(engine_lock)
                end
            end
            return nothing
        end
        interrupt()
        close(output.out)
        close(input.in)
    end
    function release()
        released[] && return nothing
        released[] = true
        if store != C_NULL
            ccall((:wasmtime_store_delete, libwasmtime), Cvoid, (Handle,), store)
            store = C_NULL
        end
        lock(engine_lock) do
            if engine[] != C_NULL
                ccall((:wasm_engine_delete, libwasmtime), Cvoid, (Handle,), engine[])
                engine[] = C_NULL
            end
        end
        _slot(-1, stop)
    end
    _slot(1)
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
        lock(SLOT_LOCK) do
            _check_not_exiting()
            @atomic STOP_RUNNERS.callbacks = [STOP_RUNNERS.callbacks; stop]
            runner = @async try
                _run(ctx, start)
            catch error
                sprint(showerror, error)
            finally
                release()
            end
        end
        return WasmTransport(input.in, output.out, runner, interrupt, ReentrantLock(), 0)
    catch
        runner === nothing || interrupt()
        try
            close(input.in)
            close(input.out)
            close(output.in)
            close(output.out)
        finally
            runner === nothing && release()
        end
        rethrow()
    end
end

end
