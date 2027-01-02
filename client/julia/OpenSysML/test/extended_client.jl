function recording_service(capabilities; user_library_configured=false,
                           handler=(method, body) -> Dict{String,Any}())
    listener = listen(ip"127.0.0.1", 0)
    port = getsockname(listener)[2]
    close(listener)
    requests = Any[]
    server = HTTP.serve!("127.0.0.1", port) do request
        method = last(split(String(request.target), '/'))
        body = isempty(request.body) ? Dict{String,Any}() :
            JSON.parse(String(request.body))
        push!(requests, (method=method, body=body))
        answer = method == "GetServerInfo" ?
            Dict("version" => "test", "capabilities" => capabilities,
                 "userLibraryConfigured" => user_library_configured) :
            handler(method, body)
        answer isa HTTP.Response && return answer
        HTTP.Response(200, ["Content-Type" => "application/json"], JSON.json(answer))
    end
    server, requests, "127.0.0.1:$(port)"
end

@testset "closed connections reject calls" begin
    server, requests, address = recording_service(String[])
    conn = external(address)
    @test isopen(conn)
    close(conn)
    @test !isopen(conn)
    failure = try
        parse_source(conn, "package Closed;")
        nothing
    catch error
        error
    end
    @test failure isa TransportError
    @test failure.message == "the connection is closed; open a new one"
    @test isempty(requests)
    @test close(conn) === nothing
    close(server)

    if isfile(GRPC_BINARY)
        private_conn = private(binary=GRPC_BINARY)
        close(private_conn)
        @test !isopen(private_conn)
        @test_throws TransportError parse_source(private_conn, "package Closed;")
        @test close(private_conn) === nothing
    end
end

@testset "transport failures hide request bodies and classify timeouts" begin
    listener = listen(ip"127.0.0.1", 0)
    port = getsockname(listener)[2]
    disconnected = @async begin
        socket = accept(listener)
        close(socket)
        close(listener)
    end
    source = "package SecretSource;"
    conn = external("127.0.0.1:$(port)"; timeout=2)
    failure = try
        parse_source(conn, source)
        nothing
    catch error
        error
    finally
        close(conn)
    end
    wait(disconnected)
    @test failure isa TransportError
    @test !occursin(source, failure.message)
    @test ncodeunits(failure.message) < 300

    server, _, address = recording_service(String[];
        handler=(method, body) -> begin
            sleep(2)
            Dict("modelHash" => "slow")
        end)
    slow_conn = external(address; timeout=1)
    timeout = try
        parse_source(slow_conn, "package Slow;")
        nothing
    catch error
        error
    finally
        close(slow_conn)
        close(server)
    end
    @test timeout isa ServiceTimeoutError
    @test occursin("ParseFile failed:", timeout.message)
end

@testset "live IEEE-754 values use protobuf JSON spellings and +Inf answers as `*`" begin
    if !isfile(GRPC_BINARY)
        @test_skip false
    else
        conn = private(binary=GRPC_BINARY)
        try
            model = parse_source(conn, """
                package Wire {
                    private import ScalarValues::*;
                    action Echo {
                        attribute data;
                        attribute result;
                        first start;
                        action inner { assign result := data; }
                        done;
                        succession first start then inner;
                        succession first inner then done;
                    }
                }
            """)
            for input in (NaN, Inf, -Inf, -0.0)
                output = execute_action(model, "Wire::Echo"; inputs=Dict("data" => input))["result"]
                # The service reads the real +Inf as `*`, which answers on the infinity arm.
                if input == Inf
                    @test output === Infinity()
                    continue
                end
                @test output isa Float64
                if isnan(input)
                    @test isnan(output)
                elseif isinf(input)
                    @test output == input
                else
                    @test output == input && signbit(output)
                end
            end
        finally
            close(conn)
        end
    end
end

@testset "errors and capabilities" begin
    @test ConnectError("not_found", "model not found: abc", 404) isa ModelNotFoundError
    @test ConnectError("not_found", "file not found: a.sysml", 404) isa ModelFileNotFoundError
    @test ConnectError("invalid_argument", "bad request", 400) isa InvalidRequestError
    @test ConnectError("deadline_exceeded", "timed out", 504) isa ServiceTimeoutError
    @test ConnectError("unimplemented", "unknown method", 501) isa UnsupportedOperationError
    @test ConnectError("unavailable", "offline", 503) isa ServiceUnavailableError
    @test ConnectError("unauthenticated", "no token", 401) isa AuthenticationError
    @test SymbolNotFoundError("Demo::Car", ["Demo::car"]).name == "Demo::Car"

    info = ServerInfo("1.2.3", ["query", "verification"], true, "test service")
    version, capabilities = info
    @test version == "1.2.3"
    @test capabilities == Set(["query", "verification"])
    @test "query" in info
    @test occursin("1.2.3", OpenSysML.describe(info))
    @test mismatch_reason(info; version="1.2.4") !== nothing
    @test_throws MissingCapabilityError require_capability(info, "convert")
end

@testset "migration is told from conversion before anything is sent" begin
    @test is_v1("xmi") && is_v1("UML") && is_v1(" mdzip ")
    @test !is_v1("sysml") && !is_v1("") && !is_v1("xmi2")
    @test path_is_v1("Model.mdzip") && path_is_v1("dir/Model.XMI") && path_is_v1("Model.uml")
    @test !path_is_v1("Model.sysml") && !path_is_v1("xmi")
    server, requests, address = recording_service(["convert", "migrate"])
    conn = external(address)
    try
        for refused in (() -> convert_file(conn, "Model.mdzip", "sysml"),
                        () -> convert_source(conn, "<xmi/>", "sysml"; from_format="XMI"),
                        () -> migrate_file(conn, "Model.sysml", "sysml"; from_format="sysml"),
                        () -> migrate_source(conn, "package P;", "sysml"; from_format="sysml"),
                        () -> migrate_source(conn, "<xmi/>", "sysml"; from_format=""),
                        () -> migrate_file(conn, "Model.mdzip", "sysml"; layout_path="a.xml",
                                           layout_content="<mtip/>"))
            @test_throws ArgumentError refused()
        end
        err = try
            convert_file(conn, "Model.mdzip", "sysml")
        catch exception
            exception
        end
        @test occursin(MIGRATED_NOT_CONVERTED, err.msg)
        @test occursin("migrate_file", err.msg)
        @test isempty(requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "the status the service states decides whether a conversion is experimental" begin
    answer = Dict{String,Any}("content" => "x", "fromFormat" => "sysml", "toFormat" => "ttl")
    server, _, address = recording_service(["convert"]; handler=(method, body) -> answer)
    conn = external(address)
    try
        answer["stability"] = "STABILITY_STATUS_STABLE"
        stable = @test_logs convert_source(conn, "package P;", "ttl"; from_format="sysml")
        @test !stable.experimental && isempty(stable.experimental_notice)
        answer["stability"] = "STABILITY_STATUS_EXPERIMENTAL"
        stated = @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, "package P;", "ttl";
            from_format="sysml")
        @test stated.experimental
        for unstated in ("STABILITY_STATUS_UNSPECIFIED", "STABILITY_STATUS_LATER", 99)
            answer["stability"] = unstated
            older = @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, "package P;", "ttl";
                from_format="sysml")
            @test older.experimental
        end
    finally
        close(conn)
        close(server)
    end
end

@testset "convert sends the id form and library stubs asked for" begin
    answer = Dict{String,Any}("content" => "[]", "fromFormat" => "sysml", "toFormat" => "api-json",
        "libraryReferences" => [Dict("id" => "0c53", "qualifiedName" => "SI::second",
                                     "type" => "AttributeUsage")])
    server, requests, address = recording_service(["convert", "convert_library_stubs"];
                                                  handler=(method, body) -> answer)
    conn = external(address)
    try
        asked = @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, "package P;", "api-json";
            from_format="sysml", id_form=ID_FORM_UUID, include_library_stubs=true)
        @test requests[end].method == "Convert"
        @test requests[end].body["idForm"] == "uuid"
        @test requests[end].body["includeLibraryStubs"] === true
        @test asked.library_references == [LibraryReference("0c53", "SI::second", "AttributeUsage")]
        @test hash(asked.library_references[1]) == hash(LibraryReference("0c53", "SI::second", "AttributeUsage"))
        @test LibraryReference("0c53", "SI::second", "AttributeUsage") != LibraryReference("0c53", "SI::s", "AttributeUsage")
        @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, "package P;", "api-json";
                                                               from_format="sysml")
        @test !haskey(requests[end].body, "idForm")
        @test !haskey(requests[end].body, "includeLibraryStubs")
    finally
        close(conn)
        close(server)
    end
    server, requests, address = recording_service(["convert"])
    conn = external(address)
    try
        @test_throws MissingCapabilityError convert_source(conn, "package P;", "api-json";
            from_format="sysml", include_library_stubs=true)
        @test all(request -> request.method != "Convert", requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "convert sends the inherited members asked for" begin
    answer = Dict{String,Any}("content" => "[]", "fromFormat" => "sysml", "toFormat" => "api-json")
    server, requests, address = recording_service(["convert", "convert_inherited_members"];
                                                  handler=(method, body) -> answer)
    conn = external(address)
    try
        @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, "package P;", "api-json";
            from_format="sysml", inherited_members=true)
        @test requests[end].body["inheritedMembers"] === true
        @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, "package P;", "api-json";
                                                               from_format="sysml")
        @test !haskey(requests[end].body, "inheritedMembers")
    finally
        close(conn)
        close(server)
    end
    server, requests, address = recording_service(["convert"])
    conn = external(address)
    try
        @test_throws MissingCapabilityError convert_source(conn, "package P;", "api-json";
            from_format="sysml", inherited_members=true)
        @test all(request -> request.method != "Convert", requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "convert sends the compact and check-diagnostics options asked for" begin
    answer = Dict{String,Any}("content" => "{}", "fromFormat" => "sysml", "toFormat" => "api-json",
        "diagnostics" => [Dict("severity" => "warning", "message" => "unused import"),
                          Dict("severity" => "error", "message" => "unresolved name")])
    server, requests, address = recording_service(
        ["convert", "convert_compact", "convert_check_diagnostics"]; handler=(method, body) -> answer)
    conn = external(address)
    try
        asked = @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, "package P;", "api-json";
            from_format="sysml", compact=true, omit_derived=true, keep_derived=["qualifiedName", "owner"],
            include_check_diagnostics=true)
        @test requests[end].method == "Convert"
        @test requests[end].body["compact"] === true
        @test requests[end].body["omitDerived"] === true
        @test requests[end].body["keepDerived"] == ["qualifiedName", "owner"]
        @test requests[end].body["includeCheckDiagnostics"] === true
        @test [d.severity for d in asked.diagnostics] == ["warning", "error"]
        @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, "package P;", "api-json";
                                                               from_format="sysml")
        for key in ("compact", "omitDerived", "keepDerived", "includeCheckDiagnostics")
            @test !haskey(requests[end].body, key)
        end
    finally
        close(conn)
        close(server)
    end
    server, requests, address = recording_service(["convert", "convert_check_diagnostics"])
    conn = external(address)
    try
        for kwargs in ((; compact=true), (; omit_derived=true), (; keep_derived=["owner"]))
            @test_throws MissingCapabilityError convert_source(conn, "package P;", "api-json";
                from_format="sysml", kwargs...)
        end
        @test all(request -> request.method != "Convert", requests)
    finally
        close(conn)
        close(server)
    end
    server, requests, address = recording_service(["convert", "convert_compact"])
    conn = external(address)
    try
        @test_throws MissingCapabilityError convert_source(conn, "package P;", "api-json";
            from_format="sysml", include_check_diagnostics=true)
        @test all(request -> request.method != "Convert", requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "parse_sources sends the base model hash and reads the affected documents" begin
    handler = (method, body) -> Dict{String,Any}("modelHash" => "fake",
        "roots" => [Dict("id" => doc["name"], "name" => "", "kind" => "Namespace") for doc in body["documents"]],
        "affected" => haskey(body, "baseModelHash") ? ["top.sysml"] : Any[])
    server, requests, address = recording_service(["parse_sources", "parse_sources_affected"]; handler=handler)
    conn = external(address)
    try
        related = parse_sources(conn, [("lib.sysml", "package Lib;"), ("top.sysml", "package Top;")];
                                base_model_hash="base-hash")
        fresh = parse_sources(conn, [("lib.sysml", "package Lib;"), ("top.sysml", "package Top;")])
        parses = [request for request in requests if request.method == "ParseSources"]
        @test [get(request.body, "baseModelHash", nothing) for request in parses] == ["base-hash", nothing]
        @test affected(related) == ["top.sysml"]
        @test affected(fresh) == String[]
    finally
        close(conn)
        close(server)
    end
    server, requests, address = recording_service(["parse_sources"]; handler=handler)
    conn = external(address)
    try
        @test_throws MissingCapabilityError parse_sources(conn, [("a.sysml", "package A;")];
                                                          base_model_hash="base-hash")
        @test all(request -> request.method != "ParseSources", requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "parse_sources sends keep only when asked and requires its capability" begin
    handler = (method, body) -> Dict{String,Any}("modelHash" => "fake",
        "roots" => [Dict("id" => doc["name"], "name" => "", "kind" => "Namespace") for doc in body["documents"]])
    server, requests, address = recording_service(["parse_sources", "parse_sources_keep"]; handler=handler)
    conn = external(address)
    try
        parse_sources(conn, [("a.sysml", "package A;")]; keep=false)
        parse_sources(conn, [("a.sysml", "package A;")]; keep=true)
        parse_sources(conn, [("a.sysml", "package A;")])
        parses = [request for request in requests if request.method == "ParseSources"]
        @test [get(request.body, "keep", nothing) for request in parses] == [false, true, nothing]
    finally
        close(conn)
        close(server)
    end
    server, requests, address = recording_service(["parse_sources"]; handler=handler)
    conn = external(address)
    try
        for keep in (false, true)
            @test_throws MissingCapabilityError parse_sources(conn, [("a.sysml", "package A;")];
                                                              keep=keep)
        end
        @test all(request -> request.method != "ParseSources", requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "render_view and import_data send their folding and row forms" begin
    server, requests, address = recording_service(["render_view"])
    conn = external(address)
    try
        @test_throws MissingCapabilityError render_view(Model(conn, "hash", Diagnostic[]), "V"; roles="shared")
        @test all(request -> request.method != "RenderView", requests)
    finally
        close(conn)
        close(server)
    end
    server, requests, address = recording_service(["render_view", "render_view_roles", "import_data"];
        handler=(method, body) -> method == "RenderView" ?
            Dict{String,Any}("view" => "V", "kind" => "tree", "stated" => "rendered",
                "nodes" => [Dict("id" => "n0", "name" => "sender", "compartment" => "parts")]) :
            Dict{String,Any}("files" => Any[]))
    conn = external(address)
    model = Model(conn, "hash", Diagnostic[])
    try
        folded = render_view(model, "V"; compartments="most")
        @test requests[end].body["compartments"] == "most"
        @test folded.nodes[1].compartment == "parts"
        render_view(model, "V")
        @test requests[end].body["compartments"] == ""
        @test requests[end].body["roles"] == ""
        render_view(model, "V"; roles="shared")
        @test requests[end].body["roles"] == "shared"
        @test_throws ArgumentError render_view(model, "V"; roles="merged")
        import_data(model, ["fleet.csv" => "element,count\n"]; import_as="values", dry_run=true)
        @test requests[end].body["importAs"] == "values"
        import_data(model, ["fleet.csv" => "element,count\n"])
        @test requests[end].body["importAs"] == "values"
    finally
        close(conn)
        close(server)
    end
end

@testset "import_diagram sends its options and reads the answer" begin
    answer = Dict{String,Any}("view" => "V::loop", "modelHash" => "made",
        "edits" => [Dict("kind" => "Rename", "target" => "V::pump", "newName" => "feed",
            "label" => "feed", "cell" => "c1")],
        "unmatched" => ["V::valve"], "unknown" => ["c9"], "deleted" => ["V::drain"],
        "notices" => ["declined"], "content" => "package V;",
        "documents" => [Dict("name" => "v.sysml", "content" => "package V;")])
    server, requests, address = recording_service(["import_diagram"];
        handler=(method, body) -> get(body, "content", "") == "refused" ?
            Dict{String,Any}("error" => "the edits make the model invalid") :
            get(body, "dryRun", false) ? Dict{String,Any}("view" => "V::loop", "content" => "package V;") : answer)
    conn = external(address)
    model = Model(conn, "hash", Diagnostic[])
    try
        made = import_diagram(model, "<mxfile/>"; view="V::loop", inline=true, accept_documents=true)
        @test requests[end].method == "ImportDiagram"
        @test requests[end].body == Dict{String,Any}("modelHash" => "hash", "content" => "<mxfile/>",
            "view" => "V::loop", "inline" => true, "dryRun" => false, "acceptDocuments" => true)
        @test made isa DiagramImportResult && applied(made) && made.model_hash == "made"
        @test made.edits == [DiagramEdit("Rename", "V::pump", "feed", "feed", "c1")]
        @test (made.view, made.unmatched, made.unknown, made.deleted, made.notices) ==
              ("V::loop", ["V::valve"], ["c9"], ["V::drain"], ["declined"])
        @test made.content == "package V;" && made.documents[1].name == "v.sysml"
        dry = import_diagram(model, "<mxfile/>"; dry_run=true)
        @test requests[end].body["dryRun"] == true && requests[end].body["view"] == ""
        @test !applied(dry) && isempty(dry.model_hash) && dry.content == "package V;"
        @test_throws ExecutionError import_diagram(model, "refused")
        sent = length(requests)
        @test_throws MissingCapabilityError import_diagram(model, "<mxfile/>"; structure=true)
        @test length(requests) == sent
    finally
        close(conn)
        close(server)
    end
    server, requests, address = recording_service(["import_diagram", "import_diagram_structure"];
        handler=(method, body) -> Dict{String,Any}("view" => "V::loop", "modelHash" => "made",
            "edits" => [Dict("kind" => "add", "target" => "add part valve to V::Loop", "cell" => "u1")]))
    conn = external(address)
    try
        authored = import_diagram(Model(conn, "hash", Diagnostic[]), "<mxfile/>"; structure=true)
        @test requests[end].body["structure"] == true
        @test authored.edits == [DiagramEdit("add", "add part valve to V::Loop", "", "", "u1")]
    finally
        close(conn)
        close(server)
    end
    server, requests, address = recording_service(String[])
    conn = external(address)
    try
        @test_throws MissingCapabilityError import_diagram(Model(conn, "hash", Diagnostic[]), "<mxfile/>")
        @test all(r -> r.method != "ImportDiagram", requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "migrate sends the Migrate request and reads the answer" begin
    answer = Dict{String,Any}("content" => "package Vehicle;", "fromFormat" => "xmi",
        "toFormat" => "sysml", "experimental" => true,
        "report" => Dict("source" => "Vehicle.xmi", "exporter" => "Cameo", "summary" => "s",
            "mapped" => 2, "approximated" => 1, "unmapped" => 0, "skipped" => 1,
            "entries" => [Dict("id" => "a", "kind" => "Class", "name" => "A", "target" => "part def A",
                               "verdict" => "mapped", "note" => ""),
                          Dict("id" => "d", "kind" => "Diagram", "name" => "D", "target" => "",
                               "verdict" => "skipped", "note" => "diagram")],
            "text" => "report"),
        "results" => "{}",
        "files" => [Dict("path" => "images/a.png", "content" => base64encode(UInt8[0x89, 0x50]))])
    server, requests, address = recording_service(["migrate"]; handler=(method, body) -> answer)
    conn = external(address)
    try
        migrated = @test_logs (:warn, MIGRATION_NOTICE) migrate_source(conn, UInt8[0x3c, 0x78],
            "sysml"; from_format="xmi", report=true, results=true, layout_content="<mtip/>",
            image_base_url="https://img.example/", strict=true)
        request = requests[end]
        @test request.method == "Migrate"
        @test request.body["content"] == base64encode(UInt8[0x3c, 0x78])
        @test request.body["fromFormat"] == "xmi" && request.body["toFormat"] == "sysml"
        @test request.body["report"] && request.body["results"] && request.body["strict"]
        @test request.body["layoutContent"] == "<mtip/>" && !haskey(request.body, "layoutPath")
        @test request.body["imageBaseUrl"] == "https://img.example/"
        @test migrated.content == "package Vehicle;"
        @test migrated.experimental && migrated.experimental_notice == MIGRATION_NOTICE
        @test migrated.source_path === nothing
        @test migrated.report.mapped == 2 && migrated.report.skipped == 1
        @test length(migrated.report.entries) == 2
        @test [e.id for e in by_verdict(migrated.report, VERDICT_SKIPPED)] == ["d"]
        @test migrated.results == "{}"
        @test migrated.files["images/a.png"] == UInt8[0x89, 0x50]
        @test occursin("2 mapped", sprint(show, migrated))

        # The stated status decides: stable ends the warning, any other is experimental.
        answer["stability"] = "STABILITY_STATUS_STABLE"
        stable = @test_logs migrate_source(conn, UInt8[0x3c, 0x78], "sysml"; from_format="xmi")
        @test !stable.experimental && stable.experimental_notice == ""
        for stated in ("STABILITY_STATUS_EXPERIMENTAL", "STABILITY_STATUS_UNSPECIFIED", "STABILITY_STATUS_LATER")
            answer["stability"] = stated
            read = @test_logs (:warn, MIGRATION_NOTICE) migrate_source(conn, UInt8[0x3c, 0x78], "sysml"; from_format="xmi")
            @test read.experimental && read.experimental_notice == MIGRATION_NOTICE
        end
        delete!(answer, "stability")

        # A project id is refused before sending by a service that would ignore it.
        @test !haskey(requests[end].body, "projectId")
        sent = length(requests)
        @test_throws MissingCapabilityError migrate_file(conn, "Model.mdzip", "sysml"; project_id="proj-1")
        @test length(requests) == sent
        able, asked, able_address = recording_service(["migrate", "migrate_project_id"];
            handler=(method, body) -> answer)
        able_conn = external(able_address)
        try
            @test_logs (:warn, MIGRATION_NOTICE) migrate_file(able_conn, "Model.mdzip", "sysml"; project_id="proj-1")
            @test asked[end].body["projectId"] == "proj-1"
        finally
            close(able_conn)
            close(able)
        end

        answer["error"] = "cannot read the archive"
        @test_throws MigrationError migrate_file(conn, "Model.mdzip", "sysml")
        @test requests[end].body["filePath"] == "Model.mdzip"
        delete!(answer, "error")

        mktempdir() do directory
            path = joinpath(directory, "Vehicle.sysml")
            @test save(migrated, path) === migrated
            @test read(path, String) == "package Vehicle;"
            @test read(joinpath(directory, "images", "a.png")) == UInt8[0x89, 0x50]
            for escaping in ("../escaped.png", "images/../../escaped.png", "/tmp/escaped.png",
                             "images//x.png", "images\\x.png", "Other.sysml")
                bad = Migration(migrated.content, "xmi", "sysml", migrated.report, "",
                    Dict(escaping => UInt8[1]), nothing, true, MIGRATION_NOTICE)
                other = joinpath(directory, "Other.sysml")
                @test_throws ArgumentError save(bad, other)
                @test !isfile(other)
            end
            @test !isfile(joinpath(dirname(directory), "escaped.png"))
            source = joinpath(directory, "Vehicle.xmi")
            write(source, "<xmi/>")
            from_source = Migration(migrated.content, "xmi", "sysml", migrated.report, "",
                Dict{String,Vector{UInt8}}(), source, true, MIGRATION_NOTICE)
            @test_throws ArgumentError save(from_source, source)
            @test read(source, String) == "<xmi/>"
            if Sys.isunix()
                outside = mktempdir()
                symlink(outside, joinpath(directory, "linked"))
                linked = Migration(migrated.content, "xmi", "sysml", migrated.report, "",
                    Dict("linked/escaped.png" => UInt8[1]), nothing, true, MIGRATION_NOTICE)
                @test_throws ArgumentError save(linked, joinpath(directory, "Linked.sysml"))
                @test isempty(readdir(outside))
                mkdir(joinpath(directory, "alias"))
                symlink(joinpath(directory, "alias", "real.png"),
                        joinpath(directory, "alias", "alias.png"))
                aliased = Migration(migrated.content, "xmi", "sysml", migrated.report, "",
                    Dict("alias/alias.png" => UInt8[1]), nothing, true, MIGRATION_NOTICE)
                @test_throws ArgumentError save(aliased, joinpath(directory, "Aliased.sysml"))
                @test !isfile(joinpath(directory, "alias", "real.png"))
                @test !isfile(joinpath(directory, "Aliased.sysml"))
            end
        end
    finally
        close(conn)
        close(server)
    end
end

@testset "empty service version requests" begin
    withenv("OPENSYSML_GRPC_VERSION" => "") do
        @test OpenSysML._version_request(nothing) === nothing
        @test OpenSysML._version_request("") === nothing
    end
    withenv("OPENSYSML_GRPC_VERSION" => "v1.2.3") do
        @test OpenSysML._version_request("") == "v1.2.3"
    end
end

@testset "verification argument capability preflight" begin
    server, requests, address = recording_service(["verification"])
    conn = external(address)
    try
        model = Model(conn, "hash", Diagnostic[])
        err = try
            verify_requirement(model, "R"; named_arguments=Dict("limit" => 5))
            nothing
        catch exception
            exception
        end
        @test err isa MissingCapabilityError
        @test err.capability == CAPABILITY_VERIFICATION_ARGUMENTS
        err = try
            verify_constraint(model, "C"; arguments=[3])
            nothing
        catch exception
            exception
        end
        @test err isa MissingCapabilityError
        @test err.capability == CAPABILITY_VERIFICATION_ARGUMENTS
        @test [request.method for request in requests] == ["GetServerInfo"]
    finally
        close(conn)
        close(server)
    end
end

@testset "OSLC query capability preflight" begin
    server, requests, address = recording_service(["query"])
    conn = external(address)
    try
        err = try
            query(Model(conn, "hash", Diagnostic[]), "name = 'car'")
            nothing
        catch exception
            exception
        end
        @test err isa MissingCapabilityError
        @test err.capability == CAPABILITY_OSLC_QUERY
        @test [request.method for request in requests] == ["GetServerInfo"]
    finally
        close(conn)
        close(server)
    end
end

@testset "a graph of the model requires parse_graph_formats" begin
    server, requests, address = recording_service(
        [CAPABILITY_INLINE_LANGUAGE, CAPABILITY_PARSE_SOURCES];
        handler=(method, body) -> Dict("modelHash" => "graph-hash"))
    conn = external(address)
    try
        for attempt in (
            () -> parse_source(conn, "[]"; language="api-json"),
            () -> parse_source(conn, ""; language="ttl"),
            () -> parse_file(conn, "model.ttl"),
            () -> parse_file(conn, "MODEL.Turtle"),
            () -> parse_sources(conn, [SourceDocument("lib", "[]"; language="api-json")]),
            () -> parse_sources(conn, [SourceDocument("lib.sysml"), SourceDocument("model.ttl")]),
        )
            err = try
                attempt()
                nothing
            catch caught
                caught
            end
            @test err isa MissingCapabilityError
            @test err.capability == CAPABILITY_PARSE_GRAPH_FORMATS
        end
        @test_throws ArgumentError parse_source(conn, "[]"; language="json")
        @test_throws ArgumentError SourceDocument("lib", "[]"; language="turtle")
        @test [request.method for request in requests] == ["GetServerInfo"]
        # A .json path was read as a graph before the capability, and needs none.
        @test parse_file(conn, "model.json").hash == "graph-hash"
    finally
        close(conn)
        close(server)
    end
end

@testset "a graph of the model is sent in its language" begin
    server, requests, address = recording_service(
        [CAPABILITY_INLINE_LANGUAGE, CAPABILITY_PARSE_SOURCES, CAPABILITY_PARSE_GRAPH_FORMATS];
        handler=(method, body) -> Dict("modelHash" => "graph-hash"))
    conn = external(address)
    try
        parse_source(conn, "[]"; language="api-json")
        parse_sources(conn, [SourceDocument("more", ""; language="ttl"), SourceDocument("model.ttl")])
        one = only(request for request in requests if request.method == "ParseFile")
        @test one.body["language"] == "api-json"
        several = only(request for request in requests if request.method == "ParseSources")
        @test several.body["documents"][1]["language"] == "ttl"
        @test several.body["documents"][2]["filePath"] == "model.ttl"
    finally
        close(conn)
        close(server)
    end
end

@testset "file parsing does not require inline language capability" begin
    server, requests, address = recording_service(String[];
        handler=(method, body) -> Dict("modelHash" => "file-hash"))
    conn = external(address)
    try
        info = server_info(conn)
        @test CAPABILITY_INLINE_LANGUAGE ∉ info
        model = parse_file(conn, "model.sysml"; language="sysml")
        @test model.hash == "file-hash"
        parse_request = only(request for request in requests if request.method == "ParseFile")
        @test parse_request.body["filePath"] == "model.sysml"
        @test parse_request.body["language"] == "sysml"
    finally
        close(conn)
        close(server)
    end
end

@testset "document verdict and event decoding" begin
    verdict = OpenSysML._document_value(JSON.parse(
        """{"verdict":{"assertion":{"elementType":"SysML::RequirementUsage"},
        "kind":"requirement","verdict":"pass"}}"""))
    @test verdict.assertion == ElementRef("", "SysML::RequirementUsage")

    event = OpenSysML._document_value(JSON.parse(
        """{"event":{"kind":"transition","from":"Idle","to":"Running"}}"""))
    @test event.from_state == "Idle"
    @test event.to_state == "Running"

    @test OpenSysML._document_value(JSON.parse("""{"intValue":"7"}""")) === Int64(7)
    @test OpenSysML._document_value(JSON.parse(
        """{"bigIntValue":"1180591620717411303424"}""")) == big(2)^70
end

@testset "sweep seeds use uint64" begin
    seed = typemax(UInt64)
    server, requests, address = recording_service([
        CAPABILITY_VERIFICATION, CAPABILITY_COMPLEX_VALUES, CAPABILITY_STRUCTURED_VALUES
    ]; handler=(method, body) -> Dict("seed" => string(seed)))
    conn = external(address)
    try
        table = run_sweep(Model(conn, "hash", Diagnostic[]), "Demo::Sweep",
            "x" => (1, 2); seed=seed)
        @test table.seed === seed
        request = only(request for request in requests if request.method == "RunSweep")
        @test request.body["seed"] == string(seed)
    finally
        close(conn)
        close(server)
    end
end

@testset "protected RPCs are preflighted" begin
    listener = listen(ip"127.0.0.1", 0)
    port = getsockname(listener)[2]
    close(listener)
    requests = String[]
    legacy = Ref(false)
    server = HTTP.serve!("127.0.0.1", port) do req
        method = last(split(String(req.target), '/'))
        push!(requests, method)
        if method == "GetServerInfo" && legacy[]
            return HTTP.Response(501, ["Content-Type" => "application/json"],
                JSON.json(Dict("code" => "unimplemented", "message" => "unknown method")))
        end
        body = method == "GetServerInfo" ?
            JSON.json(Dict("version" => "old", "capabilities" => ["query"])) : "{}"
        HTTP.Response(200, ["Content-Type" => "application/json"], body)
    end
    conn = external("127.0.0.1:$(port)")
    try
        info = server_info(conn)
        @test info.answered
        @test info.version == "old"
        @test_throws MissingCapabilityError execute_action(
            Model(conn, "hash", Diagnostic[]), "Demo::action"; schedule="linear")
        @test requests == ["GetServerInfo"]
        @test !has_capability(conn, "run_lint_options")
        model = Model(conn, "hash", Diagnostic[])
        execute_action(model, "Demo::action"; seed=0, draws="min", clock_step=1)
        execute_state(model, "Demo::state"; seed=0, draws="min", clock_step=1)
        refresh_diagnostics(model; disable_lint=("undeclared-signal",),
            enable_lint=("rounded-real-literal",))
        @test requests == ["GetServerInfo", "ExecuteAction", "ExecuteState", "GetDiagnostics"]
        @test_throws StaleServiceError external("127.0.0.1:$(port)"; version="new")
        @test_throws MissingCapabilityError external(
            "127.0.0.1:$(port)"; require_capabilities=["verification"])
        legacy[] = true
        older = external("127.0.0.1:$(port)")
        old_info = server_info(older)
        @test !old_info.answered
        @test isempty(old_info.capabilities)
        close(older)
    finally
        close(conn)
        close(server)
    end
end

@testset "value round trips and quantity semantics" begin
    metre = Unit("m"; factors=[UnitFactor("SI::metre", 1)])
    kilometre = Unit("km"; scale_num=1000, factors=[UnitFactor("SI::metre", 1)])
    quantity = Quantity(2, "km", kilometre)
    @test in_unit(quantity, metre) == 2000.0
    @test to_unit(quantity, metre).magnitude == 2000.0
    @test quantity + Quantity(500, "m", metre) == Quantity(2.5, "km", kilometre)
    @test_throws IncommensurableUnitsError quantity + Quantity(1, "s", Unit("s"; factors=[UnitFactor("SI::second", 1)]))
    @test in_unit(Quantity(5, "m"), Unit("m")) == 5
    @test_throws IncommensurableUnitsError in_unit(Quantity(5, "m"), Unit("s"))
    @test_throws IncommensurableUnitsError Quantity(5, "m") + Quantity(1, "s")
    @test_throws IncommensurableUnitsError Quantity(5, "m") < Quantity(1, "s")
    huge = Unit("u"; scale_num=1, factors=[UnitFactor("SI::u", 1)])
    @test Quantity(9007199254740992, "u", huge) != Quantity(9007199254740993, "u", huge)
    @test Quantity(1, "km", kilometre) == Quantity(1000, "m", metre)
    @test hash(Quantity(1, "km", kilometre)) == hash(Quantity(1000, "m", metre))
    @test MeasurementRef("m", "SI::metre", metre) ==
          MeasurementRef("SI::m", "SI::metre", Unit("SI::m"; factors=[UnitFactor("SI::metre", 1)]))
    @test !same_value(MeasurementRef("rad", "SI::rad", Unit("rad"; reduction_given=true)),
                      MeasurementRef("sr", "SI::sr", Unit("sr"; reduction_given=true)))
    @test Set([true]) == Set([1])
    @test same_value(Set([true]), Set([1]))
    @test same_value(Set(), nothing)
    @test same_value(Set([ArrayValue([1], Any[1])]), Set([ArrayValue([1], Any[1])]))
    @test_throws UnsupportedValueError decode_value(Dict("set" => Dict("elements" => [
        Dict("array" => Dict("dimensions" => ["1"], "elements" => [Dict("intValue" => "1")])),
        Dict("array" => Dict("dimensions" => ["1"], "elements" => [Dict("intValue" => "1")])),
    ])))
    @test OpenSysML.nested(ArrayValue([2, 2], Any[1, 2, 3, 4])) == Any[Any[1, 2], Any[3, 4]]

    values = Any[
        Quantity(3, "m", metre),
        EnumLiteral("Demo::Mode::on", "Demo::Mode", "Mode::on", 1),
        FunctionRef("Demo::square", nothing),
        InstanceRef(4),
        Metaobject("Demo::wheel", "SysML::PartUsage"),
        MeasurementRef("m", "SI::metre", metre),
        ArrayValue([2], Any[1, "two"]),
        VectorValue(Union{Int64,Float64}[1, 2.5]),
        VectorQuantity([Quantity(1, "m", metre), Quantity(2, "m", metre)]),
        TensorQuantity([2], [Quantity(1, "m", metre), Quantity(2, "m", metre)]),
        complex(2.0, -1.0),
        Set([1, 2]),
        Infinity(),
    ]
    for value in values
        @test same_value(decode_value(encode_value(value)), value)
    end
    @test same_value(nothing, Any[])
    @test CAPABILITY_STRUCTURED_VALUES in value_capabilities(values[7])
    @test CAPABILITY_MEASUREMENT_REFS in value_capabilities(values[6])
    @test CAPABILITY_FUNCTION_VALUES in value_capabilities(values[3])
    @test CAPABILITY_SET_VALUES in value_capabilities(values[12])
    @test CAPABILITY_TENSOR_VALUES in value_capabilities(values[10])
    @test OpenSysML.unit(values[9]) == metre
    @test collect(OpenSysML.magnitudes(values[9])) == [1, 2]
    @test_throws ArgumentError VectorValue([true])
    @test OpenSysML.decode_values(Dict("outputs" => Dict(
        "intValue" => Dict("intValue" => "7"))))["outputs"]["intValue"] == 7

    bad_feature = OpenSysML._decode_instance(Dict(
        "id" => "1",
        "typeSymbolId" => "Demo::Thing",
        "featureValues" => Dict("items" => Dict("values" => [
            Dict("stringValue" => "supported"),
            Dict("null" => "unsupported: value"),
        ])),
    ))
    @test bad_feature.feature_values["items"] isa FeatureValueError
    @test bad_feature.feature_values["items"].message == "unsupported: value"
    @test_throws FeatureValueError bad_feature.items

    coordinate_error = OpenSysML._decode_instance(Dict(
        "id" => "1",
        "typeSymbolId" => "Demo::Context",
        "featureValues" => Dict("accelarationCF" => Dict("value" =>
            Dict("null" => "unsupported: coordinate frame accelarationCF [m/s**2, m/s**2, m/s**2]"))),
    )).feature_values["accelarationCF"]
    @test coordinate_error isa FeatureValueError
    @test coordinate_error.message ==
          "unsupported: coordinate frame accelarationCF [m/s**2, m/s**2, m/s**2]"
end

@testset "query and document binding builders" begin
    query = build_query(scope=["Demo::Vehicle"], select=["name"],
        var"where"=Dict("property" => "name", "operator" => "=", "value" => "car"))
    @test query["scope"] == ["Demo::Vehicle"]
    @test query["select"] == ["name"]
    @test query["where"]["primitive"]["operator"] == "PRIMITIVE_OPERATOR_EQUAL"
    @test_throws QueryError build_query(scope=["Demo::Vehicle"], select=["name"],
        var"where"=Dict("property" => "name", "operator" => "!=", "value" => "car"))
    for (operator, value, wire, values) in [
            ("<=", 2, "PRIMITIVE_OPERATOR_LESS_EQUAL", ["2"]),
            (">=", 4, "PRIMITIVE_OPERATOR_GREATER_EQUAL", ["4"]),
            ("<", "*", "PRIMITIVE_OPERATOR_LESS", ["*"]),
            ("<", ["3"], "PRIMITIVE_OPERATOR_LESS", ["3"]),
            (">", 1.5, "PRIMITIVE_OPERATOR_GREATER", ["1.5"]),
            ("in", ["PartUsage", "AttributeUsage"], "PRIMITIVE_OPERATOR_IN", ["PartUsage", "AttributeUsage"]),
            ("instanceOf", "Usage", "PRIMITIVE_OPERATOR_INSTANCE_OF", ["Usage"]),
            ("instanceOf", ["Usage", "Definition"], "PRIMITIVE_OPERATOR_INSTANCE_OF", ["Usage", "Definition"])]
        property = operator in ("in", "instanceOf") ? "@type" : "multiplicityLower"
        primitive = build_query(var"where"=Dict("operator" => operator, "property" => property, "value" => value))["where"]["primitive"]
        @test primitive["operator"] == wire
        @test primitive["value"] == values
    end
    @test build_query(Dict("@type" => "Query", "orderBy" => ["@type", "name"]))["orderBy"] == ["@type", "name"]
    @test build_query(order_by=["@type", "name"])["orderBy"] == ["@type", "name"]
    @test build_query(scope=["Demo"])["orderBy"] == String[]

    cases = [
        (() -> build_query(; payload=Dict("@type" => "Query"), scope=["Demo::Vehicle"]),
         "pass a query payload or scope/select/where/order_by keywords, not both"),
        (() -> build_query(["not a mapping"]), "a query is an object, not Vector{String}"),
        (() -> build_query(Dict("@type" => "Other")),
         "expected a 'Query' payload, got \"Other\""),
        (() -> build_query(Dict("@type" => "Query", "unexpected" => true)),
         "a query has no unexpected; the standard's query is scope, select, where and orderBy"),
        (() -> build_query(scope=1), "scope is a list, not Int64"),
        (() -> build_query(scope=[1]),
         "a scope entry is an element's qualified name or a {'@id': ...} reference, not 1"),
        (() -> build_query(select=[1]), "a selected property is a name, not 1"),
        (() -> build_query(var"where"=1), "a constraint is an object, not Int64"),
        (() -> build_query(var"where"=Dict("@type" => "Other")),
         "unknown constraint type \"Other\"; the standard's constraints are PrimitiveConstraint and CompositeConstraint"),
        (() -> build_query(var"where"=Dict("@type" => "PrimitiveConstraint", "extra" => true)),
         "a PrimitiveConstraint has no extra"),
        (() -> build_query(var"where"=Dict("operator" => "!=", "property" => "x")),
         "unknown primitive operator \"!=\"; expected one of <, <=, =, >, >=, in, instanceOf"),
        (() -> build_query(var"where"=Dict("operator" => "<=", "property" => "multiplicityLower", "value" => [1, 2])),
         "<= on \"multiplicityLower\" compares against one value, not a list of 2"),
        (() -> build_query(var"where"=Dict("operator" => ">=", "property" => "multiplicityLower")),
         ">= on \"multiplicityLower\" has no value to compare against"),
        (() -> build_query(var"where"=Dict("operator" => "in", "property" => "@type", "value" => "PartUsage")),
         "in on \"@type\" compares against a list of values, not \"PartUsage\""),
        (() -> build_query(var"where"=Dict("operator" => "in", "property" => "@type", "value" => [])),
         "in on \"@type\" has no values to be a member of"),
        (() -> build_query(var"where"=Dict("operator" => "instanceOf", "property" => "@type", "value" => 7)),
         "instanceOf on \"@type\" compares against a metaclass name, not 7"),
        (() -> build_query(var"where"=Dict("operator" => "and", "constraint" => [Dict("operator" => "=", "property" => "name", "value" => "x")])),
         "a composite constraint combines at least two constraints, got one; write the constraint on its own"),
        (() -> build_query(order_by=7), "orderBy is a list, not Int64"),
        (() -> build_query(order_by=[42]), "a selected property is a name, not 42"),
        (() -> build_query(var"where"=Dict("operator" => "=", "property" => "")),
         "a primitive constraint names one property, not \"\""),
        (() -> build_query(var"where"=Dict("operator" => "=", "property" => "x", "value" => Dict("x" => 1))),
         "cannot compare against Dict(\"x\" => 1)"),
        (() -> build_query(var"where"=Dict("operator" => "=", "property" => "x", "value" => Set([1]))),
         "cannot compare against Set([1])"),
        (() -> build_query(var"where"=Dict("@type" => "CompositeConstraint", "extra" => true)),
         "a CompositeConstraint has no extra"),
        (() -> build_query(var"where"=Dict("@type" => "CompositeConstraint", "operator" => "xor")),
         "unknown composite operator \"xor\"; expected one of and, or"),
        (() -> build_query(var"where"=Dict("@type" => "CompositeConstraint", "operator" => "and", "constraint" => [])),
         "a composite constraint combines a non-empty list of constraints, not Any[]"),
    ]
    for (build, expected) in cases
        failure = try
            build()
            nothing
        catch error
            error
        end
        @test failure isa QueryError
        @test failure.message == expected
    end

    bindings = build_document_bindings(Dict(
        "root" => ElementRef("Demo::car"),
        "object" => ObjectRef(0, "car"),
        "values" => [1, true, "x"],
    ))
    binding_by_parameter = Dict(binding["parameter"] => binding for binding in bindings)
    @test binding_by_parameter["root"]["values"][1] == Dict("elementId" => "Demo::car")
    @test binding_by_parameter["object"]["values"][1]["object"]["path"] == "car"
    @test binding_by_parameter["values"]["values"] == [
        Dict("intValue" => "1"), Dict("boolValue" => true), Dict("stringValue" => "x")]
    @test_throws DocumentQueryError build_document_bindings(Dict("empty" => ObjectRef()))
    wide = build_document_bindings(Dict("wide" => [big(2)^70, -big(2)^63 - 1, typemax(Int64)]))
    @test wide[1]["values"] == [
        Dict("bigIntValue" => "1180591620717411303424"),
        Dict("bigIntValue" => "-9223372036854775809"),
        Dict("intValue" => "9223372036854775807")]
    @test OpenSysML._binding_holds_big_int(wide[1])
    @test OpenSysML._binding_holds_big_int(build_document_bindings(
        Dict("m" => Quantity(big(2)^70, "", nothing)))[1])
    @test !OpenSysML._binding_holds_big_int(build_document_bindings(Dict("n" => typemax(Int64)))[1])
    @test format_of_path("model.ttl") == "ttl"
    @test_throws ArgumentError format_of_path("model.unknown")
end

@testset "live RPC wrappers" begin
    if !isfile(GRPC_BINARY)
        @test_skip false
    else
        conn = private(binary=GRPC_BINARY)
        try
            @testset "model, symbols, and source parsing" begin
                simple = parse_file(conn, joinpath(FIXTURES, "simple_part.sysml"))
                @test !isempty(simple.hash)
                @test !isempty(simple.documents)
                raw_symbol = symbol(simple, "Test::SimplePart")
                @test raw_symbol isa AbstractDict
                typed_symbol = get_symbol(simple, "Test::SimplePart")
                @test typed_symbol isa SymbolInfo
                @test typed_symbol.id == "Test::SimplePart"
                collision = parse_source(conn, "package Col__V__c_pend0 { part marker; } package Col { port def P; part def V { port q : P; port r : P; connection c connect q to r; } }"; name="collision.sysml")
                @test get_symbol(collision, "Col__V__c_pend0"; lookup=:qualified_name).kind == "package"
                by_id = get_symbol(collision, "Col__V__c_pend0"; lookup=:element_id)
                @test by_id.kind == "connectorEnd"
                @test by_id.id == "Col__V__c_pend0"
                @test_throws ArgumentError get_symbol(collision, "Col"; lookup=:name)
                instance = instantiate(simple, "Test::SimplePart")
                @test instance.type_symbol_id == "Test::SimplePart"
                @test instance.graph[instance.id] === instance

                coordinate_model = parse_source(conn, """
                    package CoordinateFrameExample {
                        private import ISQ::*;
                        private import SI::*;
                        private import ISQSpaceTime::*;
                        private import MeasurementReferences::*;
                        part def Context {
                            attribute spatialCF : CartesianSpatial3dCoordinateFrame[1] {
                                :>> mRefs = (m, m, m);
                            }
                            attribute velocityCF : CartesianVelocity3dCoordinateFrame[1] =
                                spatialCF / s;
                            attribute accelarationCF : CartesianAcceleration3dCoordinateFrame[1] =
                                velocityCF / s;
                        }
                    }
                """)
                coordinate_instance = instantiate(coordinate_model,
                    "CoordinateFrameExample::Context")
                coordinate_value = features(coordinate_instance)["accelarationCF"]
                @test coordinate_value isa CoordinateFrame
                @test coordinate_value.name == "accelarationCF"
                @test [axis.unit for axis in coordinate_value.axes] == fill("m/s**2", 3)

                sources = parse_sources(conn, [
                    SourceDocument("a.sysml", "package A {}"),
                    SourceDocument("b.sysml", "package B {}"),
                ])
                @test sources.documents == ["a.sysml", "b.sysml"]
                @test isok(sources)
            end

            @testset "find answers an alias, get the element it names" begin
                aliased = parse_source(conn, """
                    package Vis {
                        package Lib {
                            part def Pump;
                            alias PumpAlias for Pump;
                        }
                    }
                """)
                @test get(aliased, "Vis::Lib::PumpAlias").id == "Vis::Lib::Pump"
                @test find(aliased, "Vis::Lib::PumpAlias").id == "Vis::Lib::PumpAlias"
                @test find(aliased, "PumpAlias").id == "Vis::Lib::PumpAlias"
                @test find(aliased, "Pump").id == "Vis::Lib::Pump"
            end

            @testset "verification, calculation, analysis, and sweep" begin
                verification = parse_file(conn, joinpath(FIXTURES, "verification.sysml"))
                @test verify_constraint(verification, "Demo::Vehicle::massPositive").holds
                @test verify_requirement(verification, "Demo::Vehicle::lightEnough";
                    subject="Demo::sedan").holds
                bound = parse_source(conn, """
                    package Bound {
                        private import ScalarValues::*;
                        part def Thing { attribute v : Integer = 2; }
                        part t : Thing;
                        requirement def Under {
                            subject s : Thing;
                            in limit : Integer;
                            in slack : Integer = 0;
                            require constraint { s.v + slack < limit }
                        }
                        constraint def Between {
                            in low : Integer;
                            in high : Integer = 10;
                            low < high
                        }
                    }
                """)
                @test verify_requirement(bound, "Bound::Under"; subject="Bound::t",
                    named_arguments=Dict("limit" => 5)).holds
                @test !verify_requirement(bound, "Bound::Under"; subject="Bound::t",
                    arguments=[5, 4]).holds
                @test verify_constraint(bound, "Bound::Between"; arguments=[3]).holds
                @test !verify_constraint(bound, "Bound::Between";
                    named_arguments=Dict("low" => 3, "high" => 1)).holds
                @test !isempty(verify_satisfaction(verification))
                @test !isempty(verify_satisfaction(verification; symbol="Demo::analysis"))
                @test !satisfied(verification; symbol="Demo::analysis")
                validation = validate_instance(verification, "Demo::sedan")
                @test !valid(validation)
                @test validation.summary.kind == "object"
                @test !validation.summary.holds
                @test evaluate(verification, "mass"; subject="Demo::sedan") == 1200.0
                @test calc(verification, "Demo::add"; arguments=[2, 3]).value == [5]

                analysis = parse_file(conn, joinpath(FIXTURES, "analysis.sysml"))
                result = run_analysis(analysis, "An::plain")
                @test result.outputs["x"] == [3.0]
                @test explore_analysis(analysis, "An::plain").complete

                sweep_model = parse_file(conn, joinpath(FIXTURES, "sweep.sysml"))
                table = run_sweep(sweep_model, "Sw::Ratio", Dict("b" => (1, 2));
                    named_arguments=Dict("a" => 4.0))
                @test length(table) == 2
                @test [row.outputs["result"] for row in table] == [[4.0], [2.0]]
                @test isempty(failures(table))
                @test Bool(table)
                @test !isempty(list_engines(conn))
                @test !isempty(list_engines(conn; probe=true))

                linted = parse_source(conn, """
                    package test {
                        private import ScalarValues::*;
                        attribute x : Real = 0.1;
                        state def M { entry; then a; state a; state b; transition first a when Pnig then b; }
                    }
                """)
                codes(diags) = Set(d.code for d in diags)
                @test "undeclared-signal" in codes(linted.diagnostics)
                @test "undeclared-signal" in codes(refresh_diagnostics(linted))
                @test "undeclared-signal" ∉ codes(refresh_diagnostics(linted;
                    disable_lint=["undeclared-signal"]))
                @test "rounded-real-literal" ∉ codes(linted.diagnostics)
                @test "rounded-real-literal" in codes(refresh_diagnostics(linted;
                    enable_lint=("rounded-real-literal",)))
                @test_throws InvalidRequestError refresh_diagnostics(linted;
                    enable_lint=["no-such-lint"])

                drawing = parse_source(conn, """
                    package test {
                        private import ScalarValues::*;
                        private import RandomFunctions::*;
                        action draw {
                            out d : Real[1] = uniform(0.0, 1.0);
                            out n : Integer[1] = uniformInteger(1, 6);
                        }
                    }
                """)
                drawn = execute_action(drawing, "test::draw"; draws="min", seed=7)
                @test drawn["d"] == 0.0
                @test drawn["n"] == 1
                @test execute_action(drawing, "test::draw"; draws="max")["n"] == 6
                seeded = execute_action(drawing, "test::draw"; seed=7)
                @test execute_action(drawing, "test::draw"; seed=7)["d"] == seeded["d"]
                delayed = parse_source(conn, """
                    package test {
                        private import ScalarValues::*;
                        action delayed {
                            attribute count : Integer = 0;
                            first start;
                            then action wait accept after 5 [SI::s];
                            then action tick assign count := count + 1;
                            then done;
                        }
                    }
                """)
                @test execute_action(delayed, "test::delayed"; clock_step=4)["count"] == 1
                @test execute_action(delayed, "test::delayed"; advance=10)["count"] == 1
                @test_throws ArgumentError execute_action(delayed, "test::delayed"; draws="most")
            end

            @testset "query, documents, and conversion" begin
                query_model = parse_file(conn, joinpath(FIXTURES, "simple_part.sysml"))
                elements = query(query_model; scope=["Test::SimplePart"], select=["name"])
                @test !isempty(elements)
                err = try
                    query_model["SimplePartt"]
                    nothing
                catch error
                    error
                end
                @test err isa SymbolNotFoundError
                @test "SimplePart" in err.suggestions

                document_model = parse_file(conn, joinpath(FIXTURES, "document.sysml"))
                rows = run_document_query(document_model, "Observatory::SubsystemTable";
                    bindings=Dict("root" => ElementRef("Observatory::telescope")))
                @test rows.columns == ["name", "mass"]
                @test length(rows) == 4
                inline_rows = run_document_query(document_model;
                    inline_query="Project(WhereType(Descendants(Observatory::telescope), \"PartUsage\"), (\"name\", \"mass\"))")
                @test inline_rows.columns == ["name", "mass"]
                @test length(inline_rows) == 4
                inline_fault = try
                    run_document_query(document_model; inline_query="Project(Named(\"Observatory\") (\"name\"))")
                    nothing
                catch error
                    error
                end
                @test inline_fault isa InvalidRequestError
                @test occursin("inline query 1:", sprint(showerror, inline_fault))
                @test !isempty(render_document(document_model, "Observatory::MassReport"))
                @test !isempty(render_document(document_model, "Observatory::MassReport"; form="html"))
                @test startswith(render_document(document_model, "Observatory::MassReport"; form="asciidoc"), "= ")
                views_model = parse_file(conn, joinpath(FIXTURES, "views.sysml"))
                rendered_view = render_view(views_model, "RenderViewDemo::connections")
                @test rendered_view.kind == "interconnection"
                @test length(rendered_view.edges) == 1
                @test !isempty(rendered_view.edges[1].from_port)
                @test !isempty(rendered_view.edges[1].to_port)
                @test all(node -> node.origin !== nothing, rendered_view.nodes)
                @test "port-symbols" in rendered_view.shown
                shown_view = render_view(views_model, "RenderViewDemo::connections"; show=["edge-labels"])
                @test "edge-labels" in shown_view.shown
                full_view = render_view(views_model, "RenderViewDemo::connections"; ports="full")
                @test any(port.name == "spare" for node in full_view.nodes for port in node.ports)
                boxes = render_view(views_model, "#tree:RenderViewDemo::Assembly")
                @test all(node -> isempty(node.compartment), boxes.nodes)
                folded = render_view(views_model, "#tree:RenderViewDemo::Assembly"; compartments="most")
                @test only(filter(node -> node.name == "sender", folded.nodes)).compartment == "parts"
                @test length(folded.nodes) < length(boxes.nodes)
                @test_throws InvalidRequestError render_view(views_model, "#tree:RenderViewDemo::Assembly";
                                                             compartments="rows")
                deep_model = parse_source(conn, """
                    package Deep {
                        private import Views::*;
                        part vehicle {
                            part wheel { part hub { part bearing; } }
                            part engine { part piston; }
                        }
                        view structure { expose vehicle; render asTreeDiagram; }
                    }
                """)
                @test length(render_view(deep_model, "Deep::structure").nodes) == 6
                bounded_view = render_view(deep_model, "Deep::structure"; depth=1)
                @test length(bounded_view.nodes) == 3
                @test any(occursin("nested deeper than 1 level", n) for n in bounded_view.notices)
                @test_throws ArgumentError render_view(deep_model, "Deep::structure"; depth=-1)
                behavior_model = parse_file(conn, joinpath(FIXTURES, "behavior.sysml"))
                graphs = export_graphs(behavior_model, "Test::race")
                @test graphs isa Graphs
                @test graphs.version == 1
                @test graphs.subject == "Test::race"
                @test startswith(graphs.content, "{\"version\":1,\"subject\":\"Test::race\"")
                @test endswith(graphs.content, "}\n")
                @test occursin("\"actions\"", graphs.content)
                @test_throws SymbolNotFoundError export_graphs(behavior_model, "Test::Missing")
                @test_throws OpenSysMLError export_graphs(behavior_model, "Test")
                runs_model = parse_source(conn, """
                    package MC {
                        private import ScalarValues::*;
                        private import RandomFunctions::*;
                        action def Settle { out t : Real; first start; then assign t := uniform(1.0, 5.0); then done; }
                        part def Probe { attribute t : Real; action settle { first start; then assign t := uniform(1.0, 5.0); then done; } }
                        individual def probe :> Probe;
                        analysis def Mc :> Simulation::MonteCarlo {
                            subject analysed : Probe;
                            perform action run ::> analysed.settle;
                            attribute :>> observed : Real = analysed.t;
                            return Mean : Real = mean;
                        }
                        part def P { attribute m : Real = 2.0; }
                        part p : P;
                        analysis def Cost { subject s : P; return total : Real = s.m * 3.0; }
                    }
                    """)
                settled = run_runs(runs_model; action="MC::Settle", runs=4, seed=7, observe=["t"])
                @test settled isa RunsResult && length(settled) == 4 && completed(settled)
                @test settled.observables == ["t"]
                @test distribution(settled, "t").numeric && distribution(settled, "t").count == 4
                @test settled.seed == UInt64(7)
                sampled = run_runs(runs_model; analysis="MC::Mc", subject="MC::probe", runs=3, seed=1)
                @test length(sampled) == 3 && isempty(sampled.unconcluded) && haskey(sampled.outputs, "Mean")
                @test_throws OpenSysMLError run_runs(runs_model; action="MC::Settle", runs=1)
                @test_throws ExecutionError run_runs(runs_model; action="MC::Nope", runs=1, draws="min")
                checked_self = self_check(runs_model)
                @test checked_self isa SelfCheckResult && checked_self.elements > 0 && checked_self.checks > 0
                @test startswith(checked_self.summary, "Self-model check: ") && !isempty(checked_self.applications)
                @test_throws ExecutionError self_check(runs_model; packages=["Nope"])
                recorded = record_run(runs_model, "MC::Cost"; subject="MC::p")
                @test recorded isa Recording && recorded.run !== nothing
                @test recorded.package == "Records" && recorded.records == ["Records::Cost_run1"]
                @test length(recorded.documents) == 1 && !isempty(recorded.model_hash)
                sampled_record = record_run(runs_model, "MC::Mc"; subject="MC::probe", runs=2, seed=3)
                @test sampled_record.sample !== nothing && length(sampled_record.records) == 3
                @test_throws ExecutionError record_run(runs_model, "MC::Nope")
                import_model = parse_source(conn, """
                    package V {
                        private import ScalarValues::*;
                        part def Vehicle {
                            attribute count : Integer default 1;
                            attribute label : String default "plain";
                        }
                        part vehicle : Vehicle;
                        part car : Vehicle {
                            attribute :>> count = 2;
                        }
                    }
                    """)
                imported = import_data(import_model, [
                    "fleet.csv" => "element,count,label\nV::vehicle,7,fast\nV::car,9,\n",
                    DataImport("labels.txt", "[{\"element\":\"V::car\",\"label\":\"slow\"}]"; format="json")])
                @test imported isa ImportResult && applied(imported)
                @test [f.name for f in imported.files] == ["fleet.csv", "labels.txt"]
                @test (imported.files[1].values, imported.files[1].elements) == (3, 2)
                @test [a.description for f in imported.files for a in f.assignments] == [
                    "V::vehicle::count = 7 (redefines V::Vehicle::count)",
                    "V::vehicle::label = \"fast\" (redefines V::Vehicle::label)",
                    "V::car::count = 9",
                    "V::car::label = \"slow\" (redefines V::Vehicle::label)"]
                @test imported.files[1].assignments[1].redefines == "V::Vehicle::count"
                @test !isempty(imported.files[1].assignments[1].location)
                @test occursin("attribute :>> count = 7;", imported.content)
                @test length(imported.documents) == 1 && imported.model_hash != import_model.hash
                dry = import_data(import_model, ["fleet.tsv" => "element\tcount\nV::vehicle\t7\n"]; dry_run=true)
                @test !applied(dry) && isempty(dry.content) && isempty(dry.documents)
                @test length(dry.files[1].assignments) == 1
                as_values = import_data(import_model, ["fleet.tsv" => "element\tcount\nV::vehicle\t7\n"];
                                        import_as="values", dry_run=true)
                @test length(as_values.files[1].assignments) == 1
                @test_throws InvalidRequestError import_data(import_model,
                    ["fleet.tsv" => "element\tcount\nV::vehicle\t7\n"]; import_as="rows", dry_run=true)
                unchanged = import_data(import_model, ["fleet.csv" => "element,count\n"])
                @test !applied(unchanged) && unchanged.model_hash == import_model.hash
                @test isempty(unchanged.documents) && unchanged.files[1].values == 0
                same = import_data(import_model, ["fleet.csv" => "element,count\nV::car,2\n"])
                @test !applied(same) && same.model_hash == import_model.hash
                @test isempty(same.documents) && same.files[1].values == 1
                @test_throws ExecutionError import_data(import_model,
                    ["fleet.csv" => "element,count\nV::car,9\nV::Nowhere,1\n"])
                @test_throws OpenSysMLError import_data(import_model, [])
                fixtures = joinpath(@__DIR__, "..", "..", "..", "..", "conformance", "fixtures")
                plant = parse_source(conn, read(joinpath(fixtures, "import_diagram.sysml"), String))
                drawn = read(joinpath(fixtures, "import_diagram.drawio"), String)
                untouched = import_diagram(plant, drawn)
                @test untouched.view == "PlantViews::loopView" && isempty(untouched.edits)
                @test !applied(untouched) && untouched.model_hash == plant.hash
                pump_label = "label=\"«part»&#xA;pump\""
                @test occursin(pump_label, drawn)
                renamed = replace(drawn, pump_label => "label=\"«part»&#xA;feedPump\"")
                dry_rename = import_diagram(plant, renamed; view="PlantViews::loopView", dry_run=true)
                @test [(e.kind, e.target, e.new_name) for e in dry_rename.edits] ==
                      [("Rename", "Plant::Loop::pump", "feedPump")]
                @test !applied(dry_rename) && isempty(dry_rename.model_hash)
                @test occursin("part feedPump : Pump;", dry_rename.content)
                made_rename = import_diagram(plant, renamed)
                @test applied(made_rename) && made_rename.content == dry_rename.content
                @test length(made_rename.documents) == 1
                taken = import_diagram(plant, replace(drawn, pump_label => "label=\"«part»&#xA;tank\""); inline=true)
                @test isempty(taken.edits) && occursin("not renamed to \"tank\"", only(taken.notices))
                @test_throws InvalidRequestError import_diagram(plant, drawn; view="PlantViews::other")
                @test_throws InvalidRequestError import_diagram(plant, "")
                @test occursin("<object id=\"n0\" label=\"«part def»&#xA;Loop\"", drawn)
                valve = replace(drawn, "</root>" => "<mxCell id=\"u1\" value=\"«part» valve\" style=\"rounded=1;html=1;\" vertex=\"1\" parent=\"n0\">" *
                    "<mxGeometry x=\"300\" y=\"90\" width=\"80\" height=\"40\" as=\"geometry\"/></mxCell></root>")
                reported = import_diagram(plant, valve)
                @test isempty(reported.edits) && reported.unknown == ["u1"]
                authored = import_diagram(plant, valve; structure=true)
                @test (authored.edits[1].kind, authored.edits[1].target, authored.edits[1].cell) ==
                      ("add", "add part valve to Plant::Loop", "u1")
                @test applied(authored) && occursin("part valve;", authored.content)
                probe_model = parse_source(conn, """
                    package Cfg {
                        private import ScalarValues::*;
                        part def Probe {
                            attribute total : Real = 1.0;
                            action steady { first start; then assign total := 4.0; then done; }
                        }
                        action def 'Group 1' { part target : Probe; perform action run ::> target.steady; }
                    }
                    """)
                probe_results = """{"source":"probe.xmi","configurations":[
                    {"id":"_c1","name":"Cfg::'Group 1'","runs":2,"target":"target","behavior":"run","observables":["total"],
                     "snapshots":[{"id":"_r1","values":{"total":4.0}},{"id":"_r2","values":{"total":6.0}}]},
                    {"id":"_cn","name":"Cfg::Nothing","observables":[],"snapshots":[]}]}"""
                compared = compare_results(probe_model, probe_results; seed=7)
                @test compared isa Comparison && compared.source == "probe.xmi"
                @test length(compared.configurations) == 2
                group = compared.configurations[1]
                @test group.name == "Cfg::'Group 1'" && group.status == "holds"
                @test (group.runs, group.completed, group.stored_runs) == (2, 2, 2)
                @test group.seed == UInt64(7) && length(group.rows) == 2
                @test length(group.observables) == 1
                total = group.observables[1]
                @test (total.stored, total.feature, total.compared) == ("total", "target.total", true)
                @test total.tool.count == 2 && total.tool.mean == 5.0 && total.run.mean == 4.0
                @test total.difference.mean == "-20.0%"
                @test !isempty(group.lines)
                @test compared.configurations[2].status == "unresolved"
                @test !isempty(compared.configurations[2].unresolved)
                selected = compare_results(probe_model, probe_results; actions=["Group 1"], runs=1, seed=3)
                @test length(selected.configurations) == 1 && selected.configurations[1].runs == 1
                @test_throws ArgumentError compare_results(probe_model, probe_results; runs=-1)
                @test_throws OpenSysMLError compare_results(probe_model, "not json")

                tank_model = parse_file(conn, joinpath(FIXTURES, "tank.sysml"))
                checked = check_action(tank_model, "Plant::Tank::fill"; performer="Plant::tank",
                    properties=["Plant::Tank::low"], diverge=["this.level"], witness=true)
                @test checked isa CheckResult
                @test checked.verdict == "fails"
                @test !holds(checked)
                @test !isempty(checked.lines)
                @test checked.search !== nothing
                @test (checked.search.states, checked.search.moves, checked.search.max_depth) == (11, 10, 6)
                @test length(checked.violations) == 1
                @test checked.violations[1].kind == "property"
                @test checked.violations[1].property == "Plant::Tank::low"
                @test checked.violations[1].depth == 3
                @test checked.violations[1].witness !== nothing
                @test startswith(checked.violations[1].witness.schedule, "replay")
                @test !isempty(checked.violations[1].witness.file_name)
                @test length(checked.divergences) == 1
                @test checked.divergences[1].feature == "this.level"
                @test [v.value for v in checked.divergences[1].values] == ["1", "2"]
                @test checked.standing.engine == "check"
                held = check_action(tank_model, "Plant::Tank::fill"; performer="Plant::tank",
                    properties=["Plant::Tank::capped"], diverge=["this.capacity"])
                @test holds(held) && isempty(held.violations) && isempty(held.divergences)
                @test_throws ExecutionError check_action(tank_model, "Plant::Tank::drain")
                @test_throws OpenSysMLError check_action(tank_model, "Plant::Tank::fill"; depth=-1)
                for (view, message) in (
                    ("RenderViewDemo::Missing", "no view named RenderViewDemo::Missing"),
                    ("#interconnection:Nope",
                     "#interconnection:Nope: Nope names nothing in this model"),
                )
                    missing_view = try
                        render_view(views_model, view)
                        nothing
                    catch error
                        error
                    end
                    @test missing_view isa SymbolNotFoundError
                    @test missing_view.name == view
                    @test sprint(showerror, missing_view) == message
                end
                @test !isempty(convert_model(document_model, "sysml").content)
                @test !isempty(to_turtle(document_model).content)
                @test !isempty(to_api_json(document_model).content)
                library_source = "package P { private import SI::*; attribute time = 20 [s]; }"
                plain = @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, library_source,
                    "api-json"; from_format="sysml")
                second = only(filter(ref -> ref.qualified_name == "SI::second", plain.library_references))
                @test second == LibraryReference("0c539f7c-20a1-520d-bae0-f3f855517aea", "SI::second",
                                                 "AttributeUsage")
                @test !any(element -> get(element, "isLibraryElement", false) === true,
                           JSON.parse(plain.content))
                legacy = @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn, library_source,
                    "api-json"; from_format="sysml", include_library_stubs=true)
                stub = only(filter(element -> element["@id"] == second.id, JSON.parse(legacy.content)))
                @test stub["qualifiedName"] == "SI::second" && stub["isLibraryElement"] === true
                @test legacy.library_references == plain.library_references
                @test isempty(convert_source(conn, library_source, "sysml"; from_format="sysml").library_references)
                qualified_ids = @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn,
                    "package P { part def A; part a : A; }", "api-json"; from_format="sysml")
                uuid_ids = @test_logs (:warn, OpenSysML.EXPERIMENTAL_NOTICE) convert_source(conn,
                    "package P { part def A; part a : A; }", "api-json"; from_format="sysml",
                    id_form=ID_FORM_UUID)
                @test occursin("\"P__a\"", qualified_ids.content) && !occursin("\"P__a\"", uuid_ids.content)
                @test_throws InvalidRequestError convert_source(conn, "package P;", "api-json";
                    from_format="sysml", id_form="short")
                @test !isempty(convert_file(conn, joinpath(FIXTURES, "simple_part.sysml"), "sysml").content)
                @test !isempty(convert_source(conn, "package Inline {}", "sysml";
                    from_format="sysml").content)
                vehicle = joinpath(FIXTURES, "vehicle.xmi")
                @test_throws ArgumentError convert_file(conn, vehicle, "sysml")
                migrated = migrate_file(conn, vehicle, "sysml"; report=true)
                @test occursin("part def Vehicle", migrated.content)
                @test migrated.from_format == "xmi"
                @test (migrated.report.mapped, migrated.report.approximated,
                       migrated.report.unmapped, migrated.report.skipped) == (80, 14, 1, 2)
                @test length(migrated.report.entries) == 97
                @test length(by_verdict(migrated.report, VERDICT_UNMAPPED)) == 1
                @test migrated.source_path == abspath(vehicle)
                inline = migrate_source(conn, read(vehicle), "ttl"; from_format=" XMI ")
                @test inline.to_format == "ttl" && inline.report.mapped == 80
                @test isempty(inline.report.entries) && inline.source_path === nothing
                mktempdir() do directory
                    output = joinpath(directory, "Vehicle.sysml")
                    save(migrated, output)
                    @test read(output, String) == migrated.content
                end
                mktempdir() do directory
                    output = joinpath(directory, "roundtrip.sysml")
                    @test !isempty(save(document_model, output).content)
                    @test isfile(output)
                end
            end

            @testset "exploration and performer" begin
                behavior = parse_file(conn, joinpath(FIXTURES, "behavior.sysml"))
                exploration = explore_state(behavior, "Test::Machine")
                @test exploration.complete
                @test length(exploration) == 1
                @test explore_action(behavior, "Test::addFive";
                    inputs=Dict("result" => 10)).complete

                performer_source = """
                package Wire {
                    private import ScalarValues::*;
                    item def Ping;
                    port def Link { in item ping : Ping; }
                    part def Ground {
                        port p : ~Link;
                        exhibit state hail { entry; then go; state go { entry send new Ping() via p; } }
                    }
                    part def Craft {
                        port p : Link;
                        attribute pinged : Boolean = false;
                        exhibit state modes {
                            entry; then waiting;
                            state waiting;
                            transition first waiting accept Ping via p then active;
                            state active { entry assign pinged := true; }
                        }
                        action look { out seen : Boolean; first start; then action read assign seen := pinged; then done; }
                    }
                    part def Pair {
                        part ground : Ground;
                        part craft : Craft;
                        connect craft.p to ground.p;
                    }
                    part pair : Pair;
                }
                """
                performer_model = parse_source(conn, performer_source; name="performer.sysml")
                run = execute_action(performer_model, "Wire::Craft::look";
                    performer="Wire::pair.craft")
                @test run["seen"] == [true]
                @test run.performer["this.pinged"] === true
                state_run = execute_state(performer_model, "Wire::Craft::modes";
                    performer="Wire::pair.craft")
                @test state_run.states_visited[end] == "active"
                @test state_run.final_context["this.pinged"] === true
                @test state_run.final_time isa Float64
                explored = explore_state(performer_model, "Wire::Craft::modes";
                    performer="Wire::pair.craft")
                @test explored.complete
                @test only(explored).final_state == "active"
            end
        finally
            close(conn)
        end
    end
end

@testset "capability selection" begin
    @test OpenSysML._engine_capabilities(nothing) == ()
    @test OpenSysML._engine_capabilities("auto") == ()
    @test OpenSysML._engine_capabilities("solver") ==
          (OpenSysML.CAPABILITY_ENGINES,)
    @test OpenSysML._engine_capabilities("explore") ==
          (OpenSysML.CAPABILITY_ENGINES, OpenSysML.CAPABILITY_SCHEDULE_EXPLORE)
    @test OpenSysML._question_capabilities("evaluate") == ()
    @test OpenSysML._question_capabilities("why") ==
          (OpenSysML.CAPABILITY_VERIFICATION_QUESTIONS,)
    @test OpenSysML._schedule_capabilities(nothing) == ()
    @test OpenSysML._schedule_capabilities("default") ==
          (OpenSysML.CAPABILITY_SCHEDULE,)
    @test OpenSysML._schedule_capabilities("explore:runs=2") ==
          (OpenSysML.CAPABILITY_SCHEDULE, OpenSysML.CAPABILITY_SCHEDULE_EXPLORE)
end

@testset "ordered sweep range inputs" begin
    normalize = OpenSysML._ordered_sweep_ranges
    one = "x" => (1, 3)
    ordered = ["second" => (1, 2), "first" => (4, 5)]
    @test normalize(one) == [one]
    @test normalize(ordered) == ordered
    @test normalize(Dict("x" => (1, 3))) == [one]
    error = try
        normalize(Dict("x" => (1, 3), "y" => (2, 4)))
        nothing
    catch exception
        exception
    end
    @test error isa ArgumentError
    @test occursin("vector of pairs", sprint(showerror, error))
end

@testset "verdict notes" begin
    assumed = Dict("kind" => "assumed_one", "subject" => "Tanks::Tank::level",
        "text" => "Assuming Tanks::Tank::level holds one value: it declares no multiplicity, so the default [0..*] governs it")
    uncovered = Dict("kind" => "uncovered", "subject" => "gear",
        "text" => "Not in the query: what gear asserts about its own objects, as it may hold more than one object; instantiate and validate an object to check it")
    notes = Ref(Any[])
    server, requests, address = recording_service(
        ["verification", "verification_questions", "verdict_notes"];
        handler=(method, body) -> Dict("verdict" => Dict("kind" => "constraint",
            "elementId" => "Tanks::nonNegative", "question" => "holds",
            "status" => "violated", "notes" => notes[])))
    conn = external(address)
    try
        model = Model(conn, "hash", Diagnostic[])
        notes[] = Any[assumed]
        verdict = verify_constraint(model, "Tanks::nonNegative"; question="holds")
        @test verdict.notes == [VerdictNote("assumed_one", "Tanks::Tank::level", assumed["text"])]
        @test requests[end].body["question"] == "holds"
        notes[] = Any[uncovered]
        verdict = verify_constraint(model, "Tanks::nonNegative"; question="holds")
        @test length(verdict.notes) == 1
        @test verdict.notes[1].kind == "uncovered" && verdict.notes[1].subject == "gear"
        notes[] = Any[]
        @test isempty(verify_constraint(model, "Tanks::nonNegative"; question="holds").notes)
    finally
        close(conn)
        close(server)
    end
end

@testset "element_properties reads an element's properties by specification name" begin
    answer = Dict{String,Any}(
        "element" => Dict("id" => "Demo__Pair", "qualifiedName" => "Demo::Pair", "metaclass" => "PartDefinition"),
        "properties" => Any[
            Dict("name" => "inheritedFeature", "definingClass" => "Type", "many" => true, "derived" => true,
                 "values" => Any[Dict("element" => Dict("id" => "Demo__Unit__p", "qualifiedName" => "Demo::Unit::p",
                                                        "metaclass" => "PortUsage")),
                                 Dict("element" => Dict("id" => "0c53", "metaclass" => "Feature"))]),
            Dict("name" => "isAbstract", "definingClass" => "Type", "values" => Any[Dict("boolValue" => false)]),
            Dict("name" => "declaredName", "definingClass" => "Element", "values" => Any[Dict("stringValue" => "Pair")]),
            Dict("name" => "lowerBound", "values" => Any[Dict("intValue" => "3")]),
            Dict("name" => "mass", "values" => Any[Dict("realValue" => 1.5)]),
            Dict("name" => "huge", "values" => Any[Dict("number" => "18446744073709551616")]),
            Dict("name" => "connectorEnd", "unsupported" => "PartDefinition declares no property connectorEnd")],
        "excludedDocuments" => Any[Dict("document" => "c.sysml", "error" => "c.sysml: 1 syntax error(s)")])
    server, requests, address = recording_service(["element_properties"]; handler=(method, body) -> answer)
    conn = external(address)
    try
        model = Model(conn, "a"^64, Diagnostic[])
        read = element_properties(model, "Demo::Pair", "inheritedFeature", "isAbstract")
        @test requests[end].method == "GetElementProperties"
        @test requests[end].body["modelHash"] == "a"^64
        @test requests[end].body["elementId"] == "Demo::Pair"
        @test requests[end].body["properties"] == ["inheritedFeature", "isAbstract"]
        @test read.element == ElementIdentity("Demo__Pair", "Demo::Pair", "PartDefinition")
        @test length(read) == 7 && haskey(read, "isAbstract") && !haskey(read, "owner")
        @test [(d.document, d.error) for d in read.excluded_documents] == [("c.sysml", "c.sysml: 1 syntax error(s)")]
        inherited = read["inheritedFeature"]
        @test inherited.defining_class == "Type" && inherited.many && inherited.derived && is_answered(inherited)
        @test property_elements(inherited) == [ElementIdentity("Demo__Unit__p", "Demo::Unit::p", "PortUsage"),
                                               ElementIdentity("0c53", "", "Feature")]
        @test string(property_elements(inherited)[2]) == "0c53"
        @test property_value(read["isAbstract"]) === false
        @test property_value(read["declaredName"]) == "Pair"
        @test property_value(read["lowerBound"]) === Int64(3)
        @test property_value(read["mass"]) === 1.5
        @test property_value(read["huge"]) == "18446744073709551616"
        @test !is_answered(read["connectorEnd"]) && property_value(read["connectorEnd"]) === nothing
        @test occursin("declares no property", read["connectorEnd"].unsupported)
        @test [p.name for p in read] == ["inheritedFeature", "isAbstract", "declaredName", "lowerBound", "mass", "huge", "connectorEnd"]
        element_properties(model, "Demo::Pair")
        @test !haskey(requests[end].body, "properties")
    finally
        close(conn)
        close(server)
    end
end

@testset "invoke_operation sends an operation by specification name with its arguments" begin
    answer = Dict{String,Any}(
        "element" => Dict("id" => "Demo__Pair", "qualifiedName" => "Demo::Pair", "metaclass" => "PartDefinition"),
        "result" => Dict("name" => "allSupertypes", "definingClass" => "Type", "many" => true,
                         "values" => Any[Dict("element" => Dict("id" => "Demo__Unit", "qualifiedName" => "Demo::Unit",
                                                                "metaclass" => "PartDefinition")),
                                         Dict("boolValue" => true)]),
        "excludedDocuments" => Any[Dict("document" => "c.sysml", "error" => "c.sysml: 1 syntax error(s)")])
    server, requests, address = recording_service(["element_operations"]; handler=(method, body) -> answer)
    conn = external(address)
    try
        model = Model(conn, "a"^64, Diagnostic[])
        result = invoke_operation(model, "Demo::Pair", "allSupertypes",
                                  "excludedTypes" => ["Demo::Unit", ElementIdentity("e-7", "", "Type")],
                                  "excludeImplied" => true, "upper" => -1, "ratio" => 2.5, "none" => nothing)
        @test requests[end].method == "InvokeElementOperation"
        @test requests[end].body["modelHash"] == "a"^64
        @test requests[end].body["elementId"] == "Demo::Pair"
        @test requests[end].body["operation"] == "allSupertypes"
        @test requests[end].body["arguments"] == Any[
            Dict("name" => "excludedTypes", "values" => Any[Dict("stringValue" => "Demo::Unit"),
                                                           Dict("element" => Dict("id" => "e-7"))]),
            Dict("name" => "excludeImplied", "values" => Any[Dict("boolValue" => true)]),
            Dict("name" => "upper", "values" => Any[Dict("intValue" => "-1")]),
            Dict("name" => "ratio", "values" => Any[Dict("realValue" => 2.5)]),
            Dict("name" => "none", "values" => Any[])]
        @test result.element == ElementIdentity("Demo__Pair", "Demo::Pair", "PartDefinition")
        @test result.name == "allSupertypes" && result.defining_class == "Type" && result.many
        @test is_answered(result)
        @test property_elements(result) == [ElementIdentity("Demo__Unit", "Demo::Unit", "PartDefinition")]
        @test property_value(result) == ElementIdentity("Demo__Unit", "Demo::Unit", "PartDefinition")
        @test result.values[2] === true
        @test [(d.document, d.error) for d in result.excluded_documents] == [("c.sysml", "c.sysml: 1 syntax error(s)")]
        @test occursin("allSupertypes", sprint(show, result))
        invoke_operation(model, "Demo::Pair", "allSupertypes")
        @test !haskey(requests[end].body, "arguments")
        @test_throws ArgumentError invoke_operation(model, "Demo::Pair", " ")
        @test_throws ArgumentError invoke_operation(model, "Demo::Pair", "specializes", "supertype" => :unit)
    finally
        close(conn)
        close(server)
    end
end

@testset "invoke_operation reports an unanswered operation and raises the service's in-band error" begin
    server, _, address = recording_service(["element_operations"]; handler=(method, body) ->
        body["elementId"] == "Demo::Missing" ? Dict("error" => "element not found: Demo::Missing") :
        Dict("element" => Dict("id" => "x"),
             "result" => Dict("name" => "isSubactionUsage", "unsupported" => "PartDefinition declares no operation isSubactionUsage")))
    conn = external(address)
    try
        model = Model(conn, "a"^64, Diagnostic[])
        result = invoke_operation(model, "Demo::Pair", "isSubactionUsage")
        @test !is_answered(result) && property_value(result) === nothing && isempty(property_elements(result))
        @test occursin("declares no operation", sprint(show, result))
        err = try
            invoke_operation(model, "Demo::Missing", "allSupertypes")
            nothing
        catch exception
            exception
        end
        @test err !== nothing && occursin("element not found: Demo::Missing", sprint(showerror, err))
    finally
        close(conn)
        close(server)
    end
end

@testset "invoke_operation is refused before the call without its capability" begin
    server, requests, address = recording_service(["query"])
    conn = external(address)
    try
        @test_throws MissingCapabilityError invoke_operation(Model(conn, "a"^64, Diagnostic[]), "Demo::Pair", "allSupertypes")
        @test all(request -> request.method == "GetServerInfo", requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "element_properties is refused before the call without its capability" begin
    server, requests, address = recording_service(["query"])
    conn = external(address)
    try
        @test_throws MissingCapabilityError element_properties(Model(conn, "a"^64, Diagnostic[]), "Demo::Pair")
        @test all(request -> request.method == "GetServerInfo", requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "a unit system is asked only of a service that reports in one" begin
    calls = (
        ("Evaluate", (model; options...) -> evaluate(model, "1 + 1"; options...)),
        ("EvaluateCalc", (model; options...) -> calc(model, "U::Total"; options...)),
        ("ExecuteAction", (model; options...) -> execute_action(model, "U::Sum"; options...)),
        ("ExecuteAction", (model; options...) -> explore_action(model, "U::Sum"; options...)),
        ("RunAnalysis", (model; options...) -> run_analysis(model, "U::Reach"; options...)),
        ("RunAnalysis", (model; options...) -> explore_analysis(model, "U::Reach"; options...)),
    )
    answer = Dict{String,Any}("result" => Dict("intValue" => "2"))
    base = ["verification", "schedule", "schedule_explore"]
    for (capabilities, refused) in ((base, true), ([base; "unit_system"], false))
        server, requests, address = recording_service(capabilities; handler=(method, body) -> answer)
        conn = external(address)
        try
            model = Model(conn, "a"^64, Diagnostic[])
            for (method, request) in calls
                request(model)
                @test requests[end].method == method
                @test !haskey(requests[end].body, "unitSystem")
                request(model; unit_system="")
                @test !haskey(requests[end].body, "unitSystem")
                asked = count(r -> r.method != "GetServerInfo", requests)
                failure = try
                    request(model; unit_system="us-customary")
                    nothing
                catch error
                    error
                end
                if refused
                    @test failure isa MissingCapabilityError
                    @test failure.capability == CAPABILITY_UNIT_SYSTEM
                    @test count(r -> r.method != "GetServerInfo", requests) == asked
                else
                    @test failure === nothing
                    @test requests[end].method == method
                    @test requests[end].body["unitSystem"] == "us-customary"
                end
            end
        finally
            close(conn)
            close(server)
        end
    end
end

@testset "element_properties asks for implied relationships only of a service that reads them" begin
    answer = Dict{String,Any}("element" => Dict("id" => "P", "qualifiedName" => "P", "metaclass" => "Package"))
    for (capabilities, refused) in ((["element_properties"], true),
                                    (["element_properties", "element_properties_implied"], false))
        server, requests, address = recording_service(capabilities; handler=(method, body) -> answer)
        conn = external(address)
        try
            model = Model(conn, "a"^64, Diagnostic[])
            element_properties(model, "P")
            @test !haskey(requests[end].body, "includeImplied")
            if refused
                asked = length(requests)
                failure = try
                    element_properties(model, "P"; include_implied=true)
                catch error
                    error
                end
                @test failure isa MissingCapabilityError
                @test failure.capability == CAPABILITY_ELEMENT_PROPERTIES_IMPLIED
                @test length(requests) == asked
            else
                element_properties(model, "P"; include_implied=true)
                @test requests[end].body["includeImplied"] === true
            end
        finally
            close(conn)
            close(server)
        end
    end
end

@testset "element_properties raises the service's in-band error" begin
    server, _, address = recording_service(["element_properties"];
                                           handler=(method, body) -> Dict("error" => "element not found: Demo::Missing"))
    conn = external(address)
    try
        err = try
            element_properties(Model(conn, "a"^64, Diagnostic[]), "Demo::Missing")
            nothing
        catch exception
            exception
        end
        @test err !== nothing && occursin("element not found: Demo::Missing", sprint(showerror, err))
    finally
        close(conn)
        close(server)
    end
end
