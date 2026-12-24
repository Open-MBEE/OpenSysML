using OpenSysML
using Test

struct RunLintOptionsTransport <: OpenSysML.ConnectionTransport
    capabilities::Vector{String}
    requests::Vector{Any}
end

Base.isopen(::RunLintOptionsTransport) = true

function OpenSysML.call(transport::RunLintOptionsTransport, method::AbstractString, request, timeout)
    push!(transport.requests, (method, request))
    method == "GetServerInfo" && return Dict("version" => "dev", "capabilities" => transport.capabilities)
    return Dict()
end

@testset "WASI run and lint options require the advertised capability" begin
    @testset "advertised=$advertised" for advertised in (false, true)
        transport = RunLintOptionsTransport(advertised ? ["run_lint_options"] : String[], [])
        conn = Connection("test", true, nothing, nothing, 1; transport)
        @test server_info(conn).version == "dev"
        empty!(transport.requests)
        for method in ("ExecuteAction", "ExecuteState", "GetDiagnostics")
            defaults = method == "GetDiagnostics" ?
                (Dict("disableLint" => String[], "enableLint" => String[]),
                 Dict(:disableLint => nothing), Dict("disableLint" => nothing),
                 Dict("enableLint" => nothing),
                 Dict("enableLint" => missing)) :
                (Dict("draws" => "", "clockStep" => 0.0), Dict("seed" => nothing),
                 Dict("draws" => nothing), Dict(:draws => missing), Dict("clockStep" => nothing),
                 Dict(:clockStep => "0"), Dict("clockStep" => "0"),
                 Dict("clockStep" => "0.0"), Dict("clockStep" => "-0.0e0"))
            for request in defaults
                @test OpenSysML.call(conn, method, request) == Dict()
                @test isequal(popfirst!(transport.requests), (method, request))
            end
            options = method == "GetDiagnostics" ?
                ("disableLint" => ["undeclared-signal"], "enableLint" => ["rounded-real-literal"]) :
                ("seed" => "0", "draws" => "min", "clockStep" => 2.0, "clockStep" => "2.0")
            for (key, value) in options,
                request in (Dict(key => value), Dict(Symbol(key) => value), (; Symbol(key) => value))
                if advertised
                    @test OpenSysML.call(conn, method, request) == Dict()
                    @test pop!(transport.requests) == (method, request)
                else
                    @test_throws MissingCapabilityError OpenSysML.call(conn, method, request)
                    @test isempty(transport.requests)
                end
            end
        end
    end
end

function signal_child(cmd, marker; timeout=300, delay=0)
    mktemp() do logpath, log
        start = time_ns()
        proc = run(pipeline(ignorestatus(cmd); stdout=log, stderr=log); wait=false)
        exited = false
        ready = false
        try
            timedwait(() -> process_exited(proc) ||
                marker in readlines(logpath), timeout; pollint=0.05)
            ready = process_running(proc) && marker in readlines(logpath)
            if ready
                delay > 0 && sleep(delay)
                kill(proc, Base.SIGINT)
            end
            remaining = max(0, timeout - (time_ns() - start) / 1e9)
            exited = timedwait(() -> process_exited(proc), remaining; pollint=0.05) === :ok
        finally
            process_running(proc) && kill(proc, Base.SIGKILL)
            wait(proc)
        end
        lines = readlines(logpath)
        clean = ready && exited && success(proc)
        clean || println(stderr, join(lines, '\n'))
        return ready, exited, success(proc), lines
    end
end

@testset "InterruptException delivered to a WASI reply waiter closes its connection" begin
    request, response = Pipe(), Pipe()
    Base.link_pipe!(request; reader_supports_async=true, writer_supports_async=true)
    Base.link_pipe!(response; reader_supports_async=true, writer_supports_async=true)
    stopped = Base.Event()
    runner = @async wait(stopped)
    transport = OpenSysML.WasmTransport(request.in, response.out, runner,
        () -> notify(stopped), ReentrantLock(), 0)
    call = @async try
        OpenSysML.call(transport, "GetServerInfo", Dict(), Inf)
    catch error
        error
    end
    try
        frame = OpenSysML._read_wasm_frame(request.out)
        @test frame["method"] == "GetServerInfo"
        queued = @async try
            OpenSysML.call(transport, "GetServerInfo", Dict(), Inf)
        catch error
            error
        end
        yield()
        schedule(queued, InterruptException(); error=true)
        @test fetch(queued) isa InterruptException
        @test isopen(transport)
        @test transport.next_id == 1
        schedule(call, InterruptException(); error=true)
        @test fetch(call) isa InterruptException
        @test !isopen(transport)
        @test !isopen(request.in)
        @test !isopen(response.out)
        @test stopped.set
        if !isopen(transport)
            @test_throws TransportError OpenSysML.call(transport, "GetServerInfo", Dict(), 0.01)
        end
    finally
        close(transport)
        close(request.out)
        close(response.in)
    end
end

@testset "WASI deadline expires while waiting for an active call" begin
    request, reply = Pipe(), Pipe()
    Base.link_pipe!(request; reader_supports_async=true, writer_supports_async=true)
    Base.link_pipe!(reply; reader_supports_async=true, writer_supports_async=true)
    stopped = Base.Event()
    runner = @async wait(stopped)
    transport = OpenSysML.WasmTransport(request.in, reply.out, runner,
        () -> notify(stopped), ReentrantLock(), 0)
    active = @async try
        OpenSysML.call(transport, "GetServerInfo", Dict(), 5.0)
    catch error
        error
    end
    try
        frame = OpenSysML._read_wasm_frame(request.out)
        @test frame["id"] == 1
        @test_throws ServiceTimeoutError OpenSysML.call(transport, "GetServerInfo", Dict(), 0.05)
        @test !istaskdone(active)
        @test isopen(transport)
        @test transport.next_id == 1
        write(reply.in, "Content-Length: 36\r\n\r\n{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}")
        @test fetch(active) == Dict()
    finally
        close(transport)
        close(request.out)
        close(reply.in)
    end
end

@testset "WASI request deadline covers writes and incomplete replies" begin
    @testset "$phase" for phase in ("write", "header", "body")
        request, reply = Pipe(), Pipe()
        Base.link_pipe!(request; reader_supports_async=true, writer_supports_async=true)
        Base.link_pipe!(reply; reader_supports_async=true, writer_supports_async=true)
        stopped = Base.Event()
        runner = @async wait(stopped)
        transport = OpenSysML.WasmTransport(request.in, reply.out, runner,
            () -> notify(stopped), ReentrantLock(), 0)
        try
            body = phase == "write" ? repeat("x", 1 << 20) : ""
            params = Dict("content" => body)
            if phase == "write"
                drain = @async OpenSysML._read_wasm_frame(request.out)
                write(reply.in, "Content-Length: 36\r\n\r\n{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}")
                @test OpenSysML.call(transport, "ParseFile", params, 60.0) == Dict()
                fetch(drain)
            else
                write(reply.in, phase == "header" ? "Content-Length: " : "Content-Length: 8\r\n\r\n{")
            end
            timeout = phase == "write" ? 2.0 : 0.1
            @test_throws ServiceTimeoutError OpenSysML.call(transport, "ParseFile", params, timeout)
            @test stopped.set
            @test !isopen(request.in) && !isopen(reply.out)
            @test_throws TransportError OpenSysML.call(transport, "GetServerInfo", Dict(), 1)
            if phase == "write"
                close(request.in)
                @test 0 < length(read(request.out)) < sizeof(body)
            end
        finally
            close(transport)
            close(request.out)
            close(reply.in)
        end
    end
end

@testset "Interrupted WASI launch leaves cleanup to its worker" begin
    started = Base.Event()
    resume = Base.Event()
    transport = IOBuffer()
    launch(path, workspace) = begin
        notify(started)
        wait(resume)
        transport
    end
    caller = @async try
        OpenSysML._launch_wasm(launch, "unused", nothing)
    catch error
        error
    end
    @test timedwait(() -> started.set || istaskdone(caller), 5) === :ok
    if started.set
        schedule(caller, InterruptException(); error=true)
    end
    @test fetch(caller) isa InterruptException
    @test isopen(transport)
    notify(resume)
    @test timedwait(() -> !isopen(transport), 5) === :ok
end

@testset "In-process WebAssembly engine" begin
    wasm = get(ENV, "OPENSYSML_WASM_WASIP1", "")
    runtime = Base.find_package("Wasmtime_jll") !== nothing
    if !isdir("/dev/fd") || !runtime || !isfile(wasm)
        reason = !isdir("/dev/fd") ? "POSIX /dev/fd is unavailable" :
                 !runtime ? "Wasmtime_jll is not installed" : "the wasip1 module is absent"
        if get(ENV, "OPENSYSML_REQUIRE_JULIA_WASM", "") == "1"
            error(reason)
        end
        @info "Skipping in-process engine tests" reason
        @test_skip false
    else
        @eval using Wasmtime_jll
        @testset "Worker completion is delivered without scheduling a Julia task" begin
            ext = Base.get_extension(OpenSysML, :OpenSysMLWasmtimeExt)
            completion = ext.WorkerCompletion()
            ext.WORK_COMPLETIONS[1] = completion
            try
                ext._notify_worker(Cint(1))
                Base.process_events()
                @test @atomic completion.signal.set
                if @atomic completion.signal.set
                    wait(completion.signal)
                    @test @atomic completion.finished
                end
            finally
                ext.WORK_COMPLETIONS[1] = nothing
                close(completion.signal)
            end
        end
        @testset "Worker callback returns while the completion lock is held" begin
            ext = Base.get_extension(OpenSysML, :OpenSysMLWasmtimeExt)
            completion = ext.WorkerCompletion()
            event = completion.signal
            ext.WORK_COMPLETIONS[1] = completion
            try
                lock(event.cond)
                callback = Task(() -> ext._notify_worker(Cint(1)))
                try
                    yield(callback)
                    @test istaskdone(callback)
                finally
                    unlock(event.cond)
                end
                fetch(callback)
                @test timedwait(() -> (@atomic event.set), 5) === :ok
            finally
                ext.WORK_COMPLETIONS[1] = nothing
                close(event)
            end
        end
        @testset "Runtime libuv worker quota" begin
            project = dirname(Base.active_project())
            script = """
                using OpenSysML, Wasmtime_jll, Test
                ext = Base.get_extension(OpenSysML, :OpenSysMLWasmtimeExt)
                ext._slot(1)
                try
                    @test_throws r"no worker available for sysml-wasm" ext._slot(1)
                finally
                    ext._slot(-1)
                end
                """
            cmd = addenv(`$(Base.julia_cmd()) --project=$project -e $script`, "UV_THREADPOOL_SIZE" => "2")
            @test success(cmd)
        end
        @testset "Oversized WASI module" begin
            mktemp() do path, io
                truncate(io, (128 << 20) + 1)
                @test_throws r"sysml-wasm module exceeds the 134217728-byte limit" connect_wasm(; wasm=path)
            end
        end
        @testset "Exit with a WASI worker in flight" begin
            project = dirname(Base.active_project())
            child_timeout = 300
            compile = """
                close(connect_wasm(; workspace=nothing))
                launch = @async connect_wasm(; workspace=nothing)
                """
            idle = "conn = connect_wasm(; workspace=nothing)"
            @testset "$state" for (state, setup) in (("compiling", compile), ("idle", idle))
                script = """
                    using OpenSysML, Wasmtime_jll
                    ext = Base.get_extension(OpenSysML, :OpenSysMLWasmtimeExt)
                    $setup
                    @assert timedwait(30) do
                        any(done -> done !== nothing && !(@atomic done.finished), ext.WORK_COMPLETIONS)
                    end === :ok
                    exit(23)
                    """
                cmd = addenv(`$(Base.julia_cmd()) --threads=1 --project=$project -e $script`,
                             "OPENSYSML_WASM_WASIP1" => wasm)
                mktemp() do _, log
                    proc = run(pipeline(ignorestatus(cmd); stdout=log, stderr=log); wait=false)
                    if timedwait(() -> process_exited(proc), child_timeout; pollint=0.1) !== :ok
                        kill(proc, Base.SIGKILL)
                    end
                    wait(proc)
                    clean_exit = proc.termsignal == 0 && proc.exitcode == 23
                    clean_exit || print(stderr, read(seekstart(log), String))
                    @test clean_exit
                end
            end
        end
        @testset "SIGINT exits a noninteractive script with WASI work in flight" begin
            project = dirname(Base.active_project())
            child_timeout = 300
            @testset "$state" for state in ("idle", "compiling", "draining")
                script = """
                    using OpenSysML, Wasmtime_jll
                    ext = Base.get_extension(OpenSysML, :OpenSysMLWasmtimeExt)
                    state = $(repr(state))
                    if state == "idle"
                        conn = connect_wasm(; workspace=nothing)
                    else
                        close(connect_wasm(; workspace=nothing))
                        launch = @async connect_wasm(; workspace=nothing)
                    end
                    @assert timedwait(30) do
                        any(done -> done !== nothing && !(@atomic done.finished), ext.WORK_COMPLETIONS)
                    end === :ok
                    ready() = (println("SIGINT ready"); flush(stdout))
                    if state == "draining"
                        @async begin
                            while !ext.EXITING[]
                                yield()
                            end
                            ready()
                        end
                        exit(23)
                    else
                        ready()
                        sleep(60)
                    end
                    """
                mktempdir() do dir
                    path = joinpath(dir, "sigint.jl")
                    logpath = joinpath(dir, "sigint.log")
                    write(path, script)
                    cmd = addenv(`$(Base.julia_cmd()) --threads=1 --project=$project $path`,
                                 "OPENSYSML_WASM_WASIP1" => wasm)
                    open(logpath, "w") do log
                        proc = run(pipeline(ignorestatus(cmd); stdout=log, stderr=log); wait=false)
                        marker = "SIGINT ready"
                        timedwait(() -> occursin(marker, read(logpath, String)) ||
                            process_exited(proc), child_timeout; pollint=0.05)
                        ready = occursin(marker, read(logpath, String)) && process_running(proc)
                        sent_all = ready
                        if ready
                            kill(proc, Base.SIGINT)
                            if state == "draining"
                                sleep(0.1)
                                sent_all = process_running(proc)
                                sent_all && kill(proc, Base.SIGINT)
                            end
                        end
                        if timedwait(() -> process_exited(proc), child_timeout; pollint=0.1) !== :ok
                            kill(proc, Base.SIGKILL)
                        end
                        wait(proc)
                        output = read(logpath, String)
                        clean = sent_all && !occursin("Segmentation fault", output) &&
                            (proc.termsignal == Base.SIGINT || proc.exitcode == 130)
                        clean || print(stderr, output)
                        @test clean
                    end
                end
            end
        end
        @testset "SIGINT during startup does not crash" begin
            project = dirname(Base.active_project())
            script = """
                using OpenSysML, Wasmtime_jll
                Base.exit_on_sigint(false)
                ext = Base.get_extension(OpenSysML, :OpenSysMLWasmtimeExt)
                # SIGINT is delivered on thread 1, not to the readiness watcher.
                ready = Threads.@spawn :default begin
                    @assert timedwait(300; pollint=0.01) do
                        lock(ext.WORK_LOCK) do
                            any(done -> done !== nothing && !(@atomic done.finished), ext.WORK_COMPLETIONS)
                        end
                    end === :ok
                    println("READY"); flush(stdout)
                end
                caught = try
                    conn = connect_wasm(; workspace=nothing)
                    close(conn)
                    nothing
                catch err
                    err
                end
                fetch(ready)
                println("CAUGHT=", typeof(caught)); flush(stdout)
                @assert caught isa InterruptException
                GC.gc()
                connect_wasm(; workspace=nothing) do conn
                    @assert !isempty(server_info(conn).version)
                end
                println("RECOVERED"); flush(stdout)
                """
            cmd = addenv(`$(Base.julia_cmd()) --threads=1,1 --project=$project -e $script`,
                         "OPENSYSML_WASM_WASIP1" => wasm)
            ready, exited, clean, lines = signal_child(cmd, "READY")
            @test ready
            @test exited
            @test clean
            @test "CAUGHT=InterruptException" in lines
            @test "RECOVERED" in lines
        end
        @testset "SIGINT during a WASI request" begin
            project = dirname(Base.active_project())
            script = """
                using OpenSysML, Wasmtime_jll
                Base.exit_on_sigint(false)
                function main()
                    conn = connect_wasm(; workspace=nothing)
                    parse_source(conn, "package Warmup { part def A; }")
                    watcher = Threads.@spawn :default begin
                        @assert timedwait(() -> islocked(conn.transport.calls), 300; pollint=0.001) === :ok
                        println("READY"); flush(stdout)
                    end
                    caught = try
                        for i in Iterators.countfrom()
                            parse_source(conn, "package P\$i { part def A; }")
                        end
                    catch error
                        error
                    end
                    fetch(watcher)
                    println("CAUGHT=", typeof(caught))
                    @assert caught isa InterruptException
                    GC.gc()
                    close(conn)
                    connect_wasm(; workspace=nothing) do conn
                        @assert !isempty(server_info(conn).version)
                    end
                    println("RECOVERED")
                end
                main()
                """
            cmd = addenv(`$(Base.julia_cmd()) --threads=1,1 --project=$project -e $script`,
                         "OPENSYSML_WASM_WASIP1" => wasm)
            @testset "trial $trial" for (trial, delay) in enumerate((0.3, 0.5, 1.0, 2.0, 1.0))
                ready, exited, clean, lines = signal_child(cmd, "READY"; delay)
                @test ready
                @test exited
                @test clean
                @test "CAUGHT=InterruptException" in lines
                @test "RECOVERED" in lines
            end
        end
        mktempdir() do workspace
            source = "package Demo { private import ScalarValues::*; part def Car { attribute mass : Integer = 5; } }"
            fixtures = normpath(joinpath(@__DIR__, "../../../../conformance/fixtures"))
            path = joinpath(workspace, "demo.sysml")
            write(path, source)
            conn = connect_wasm(; workspace, require_capabilities=["parse_sources"])
            try
                @test conn.process === nothing
                @test !isempty(server_info(conn).version)
                @test has_capability(conn, "parse_sources")
                @test has_capability(conn, "run_lint_options")
                @test_throws UnsupportedOperationError OpenSysML.call(conn, "Query", Dict())
                @test_throws ModelFileNotFoundError parse_file(conn, "missing.sysml")
                model = parse_file(conn, "demo.sysml")
                @test evaluate(model, "2 + 2") == 4
                @test instantiate(model, "Demo::Car").mass == 5
                @test symbol(model, "Demo::Car")["id"] == "Demo::Car"
                @test isok(parse_sources(conn, [("α.sysml", source)]))
                @test isempty(filter(d -> d.severity == "error", refresh_diagnostics(model)))
                @test isempty(filter(d -> d.severity == "error",
                    refresh_diagnostics(model; disable_lint=("undeclared-signal",))))
                behavior = parse_source(conn, read(joinpath(fixtures, "behavior.sysml"), String))
                @test execute_action(behavior, "Test::addFive"; inputs=Dict("result" => 10))["result"] == 15
                @test execute_action(behavior, "Test::addFive"; inputs=Dict("result" => 10),
                    seed=0, draws="min")["result"] == 15
                @test execute_state(behavior, "Test::Machine").states_visited == ["init", "Running", "done"]
                @test execute_state(behavior, "Test::Machine"; clock_step=1).states_visited == ["init", "Running", "done"]
                views = parse_source(conn, read(joinpath(fixtures, "views.sysml"), String))
                @test render_view(views, "RenderViewDemo::connections").kind == "interconnection"
                report = parse_source(conn, read(joinpath(fixtures, "document.sysml"), String))
                @test !isempty(render_document(report, "Observatory::MassReport"))
                @test_throws DiagnosticError parse_source(conn, "package Broken { part def"; strict=true)
                results = fetch.([@async evaluate(model, "$(i) + 1") for i in 1:4])
                @test results == [2, 3, 4, 5]
                GC.gc()
                connect_wasm(; wasm, workspace=nothing) do other
                    @test_throws ModelFileNotFoundError parse_file(other, path)
                    @test isok(parse_source(other, source))
                end
            finally
                close(conn)
            end
            @test istaskdone(conn.transport.runner)
            @test !isopen(conn)
            @test close(conn) === nothing
            @test_throws TransportError OpenSysML.call(conn, "GetServerInfo", Dict())
            @test_throws StaleServiceError connect_wasm(; wasm, version="v0.0.0")
            @test_throws MissingCapabilityError connect_wasm(; wasm, require_capabilities=["not_advertised"])
            @test_throws ServiceTimeoutError connect_wasm(; wasm, timeout=1e-8)
            @test_throws TransportError connect_wasm(; wasm=path)
        end
    end
end
