@testset "OSLC rows identify distinct held objects" begin
    if !isfile(GRPC_BINARY)
        @test_skip false
    else
        conn = private(binary=GRPC_BINARY)
        try
            model = parse_source(conn, """
                package Garage {
                    part def Wheel;
                    part def Car { part wheels : Wheel[2]; }
                    part car : Car;
                }
                """)
            instantiate(model, "Garage::car")
            rows = query_oslc(model, "rdf:type=elmt:Garage__Wheel").elements
            @test [row.id for row in rows] == fill("Garage::Car::wheels", 2)
            @test sort([row.path for row in rows]) == ["Garage::car.wheels[1]", "Garage::car.wheels[2]"]
            @test length(unique([get_instance(model, row.path).id for row in rows])) == 2
            @test all(row -> isempty(row.path), query(model))
        finally
            close(conn)
        end
    end
end

@testset "instance metadata does not shadow model features" begin
    raw = Dict("id" => 2, "reachedBy" => Dict("instanceId" => 1, "path" => "child"),
        "featureValues" => Dict("reached_by" => Dict("value" => Dict("intValue" => "7")),
                                "diagnostics" => Dict("value" => Dict("intValue" => "9"))))
    instance = OpenSysML._instance_answer(Dict("instance" => raw,
        "diagnostics" => [Dict("code" => "graph-depth-bound")]), "GetInstance")
    @test instance.reached_by == instance["reached_by"] == 7
    @test instance.diagnostics == instance["diagnostics"] == 9
    @test reached_by(instance).path == "child"
    @test only(diagnostics(instance)).code == "graph-depth-bound"
    @test hasproperty(instance, :reached_by) && hasproperty(instance, :diagnostics)

    plain = Instance(3, "", Dict("ordinary" => 1, "id" => 99))
    @test !hasproperty(plain, :reached_by) && !hasproperty(plain, :diagnostics)
    @test propertynames(plain, true) == propertynames(plain)
    @test hasproperty(plain, :ordinary) && plain.ordinary == 1
    @test hasproperty(plain, :features) && plain.features == features(plain)
    @test count(==(:id), propertynames(plain)) == 1
end

@testset "strict user-library diagnostics identify the missing capability" begin
    for advertised in (false, true)
        caps = advertised ? [CAPABILITY_USER_LIBRARY, CAPABILITY_STRICT_CONFORMANCE] :
                           [CAPABILITY_USER_LIBRARY]
        function reply(method, body)
            get(body, "strictConformance", false) || return Dict("diagnostics" => [])
            HTTP.Response(501, ["Content-Type" => "application/json"], JSON.json(Dict(
                "code" => "unimplemented", "message" => "capability \"strict_conformance\" is unavailable")))
        end
        server, requests, address = recording_service(caps; handler=reply, user_library_configured=true)
        conn = external(address)
        try
            @test isempty(diagnostics(conn))
            count_before = count(r -> r.method == "GetDiagnostics", requests)
            failure = try
                diagnostics(conn; strict_conformance=true)
                nothing
            catch error
                error
            end
            @test failure isa MissingCapabilityError
            @test failure.capability == CAPABILITY_STRICT_CONFORMANCE
            @test count(r -> r.method == "GetDiagnostics", requests) == count_before + Int(advertised)
        finally
            close(conn)
            close(server)
        end
    end
end

@testset "Julia parity capability preflight" begin
    server, requests, address = recording_service([CAPABILITY_QUERY, CAPABILITY_DOCUMENT_QUERY,
                                                   CAPABILITY_RENDER_VIEW, CAPABILITY_RENDER_DOCUMENT])
    conn = external(address)
    try
        model = Model(conn, "model", Diagnostic[])
        for operation in (
            () -> get_instance(model, 1),
            () -> instance_paths(model, "P::Root.item"),
            () -> get_symbol(model, "P::Root"; include_library_members=true),
            () -> get_symbol(model, "P::Root"; member_of="P::Child"),
            () -> get_symbol(model, "P::Root"; all_supertypes=true),
            () -> query_oslc(model, "oslc.select=sysml:name"),
            () -> query(model; as_view=true),
            () -> run_document_query(model, "P::Query"; as_view=true),
            () -> render_view(model, "P::View"; form="dot"),
            () -> render_document(model, "P::Document"; with_file_name=true),
            () -> diagnostics(conn),
        )
            @test_throws MissingCapabilityError operation()
        end
        @test all(r.method == "GetServerInfo" for r in requests)
    finally
        close(conn)
        close(server)
    end
end

@testset "Julia parity typed replies and request options" begin
    caps = [CAPABILITY_SYMBOL_MEMBERS, CAPABILITY_SYMBOL_MEMBER_DIRECTION,
        CAPABILITY_SYMBOL_DERIVED_READS, CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
        CAPABILITY_QUERY, CAPABILITY_OSLC_QUERY, CAPABILITY_QUERY_RESULT_VIEW,
        CAPABILITY_DOCUMENT_QUERY, CAPABILITY_INLINE_DOCUMENT_QUERY,
        CAPABILITY_RENDER_VIEW, CAPABILITY_RENDER_VIEW_FORM, CAPABILITY_RENDER_DOCUMENT,
        CAPABILITY_RENDER_DOCUMENT_FILE_NAME, CAPABILITY_USER_LIBRARY, CAPABILITY_STRICT_CONFORMANCE,
        CAPABILITY_VERIFICATION,
        CAPABILITY_UNIT_SYSTEM, CAPABILITY_ENGINES, CAPABILITY_ENGINES_EXTERNAL,
        CAPABILITY_INSTANCE_FETCH, CAPABILITY_INSTANCE_PATHS]
    id = "9007199254740993"
    function reply(method, body)
        method == "GetInstance" && return Dict("instance" => Dict("id" => id),
            "instances" => [], "diagnostics" => [Dict("code" => "graph-depth-bound")])
        method == "InstancePaths" && return Dict("truncated" => true, "paths" => [
            Dict("root" => Dict("instanceId" => "1", "symbolId" => "P::Root"),
                "path" => "items[2]", "steps" => [Dict("featureName" => "items",
                "featureSymbolId" => "P::Root::items", "index" => 2, "instanceId" => id)])])
        method == "GetSymbol" && return Dict("symbol" => Dict("id" => "P::Root",
            "shortName" => "r", "ownerId" => "P", "metaclass" => "PartUsage",
            "isIndividual" => false, "isComposite" => true, "isEnd" => false,
            "value" => Dict("isInitial" => true, "expressionId" => "P::Root::value"),
            "documentation" => [Dict("body" => "doc", "locale" => "en")],
            "comments" => [Dict("id" => "P::Root::comment", "body" => "comment")],
            "textualRepresentations" => [Dict("language" => "text")],
            "annotatedElementIds" => ["P"], "annotating" => true,
            "annotatingMetadataIds" => ["P::Root::annotation"], "withheldLibraryMembers" => 2,
            "members" => [Dict("inherited" => true, "inheritedFrom" => "Base", "library" => true)],
            "metadata" => Dict("direction" => "out"),
            "properties" => [Dict("name" => "isEnd", "values" => [Dict("boolValue" => false)])],
            "allSupertypes" => [Dict("id" => "Base", "kind" => "partDef")]),
            "excludedDocuments" => [Dict("document" => "broken.sysml", "error" => "bad syntax")])
        method == "RenderView" && return Dict("text" => "digraph",
            "frame" => Dict("name" => "V", "exposes" => ["P::Root"]),
            "header" => [Dict("name" => "query", "value" => "P::Q")])
        method == "RenderDocument" && return Dict("markdown" => "# Title", "fileName" => "title.md")
        method == "GetDiagnostics" && return Dict("diagnostics" => [Dict("code" => "syntax")])
        method == "RunDocumentQuery" && return Dict("resultView" => "view answer")
        method == "Query" && return Dict("resultView" => "view answer",
            "elements" => [Dict("id" => "P", "type" => "Package")])
        method == "ListEngines" && return Dict("engines" => [Dict("name" => "test",
            "kind" => "engine", "protocol" => "test", "source" => "engine.json", "served" => false)])
        method == "Evaluate" && return Dict("result" => Dict("intValue" => "7"), "unitSystem" => "si")
        method == "EvaluateCalc" && return Dict("unitSystem" => "si")
        method == "RunAnalysis" && return Dict("unitSystem" => "si")
        method in ("ExecuteAction", "ExecuteState") && return Dict("orderDependent" => Dict("x" => 2),
            "unitSystem" => "si", "finalTime" => 3.0, "diagnostics" => [
            Dict("code" => "choice-point", "orderDependent" => ["x"], "independent" => false)])
        error("unexpected method $method")
    end
    server, requests, address = recording_service(caps; handler=reply, user_library_configured=true)
    conn = external(address)
    try
        model = Model(conn, "model", Diagnostic[])
        obj = get_instance(model, id |> x -> parse(Int64, x))
        @test string(obj.id) == id
        @test only(diagnostics(obj)).code == "graph-depth-bound"
        @test last(requests).body["object"]["instanceId"] == id
        paths = instance_paths(model, "P::Root.items[2]")
        @test paths.truncated
        @test only(paths.paths).root.symbol_id == "P::Root"
        @test only(paths.paths).path == "items[2]"
        @test only(only(paths.paths).steps).index == 2
        @test only(only(paths.paths).steps).instance_id == obj.id
        @test last(requests).body["object"]["path"] == "P::Root.items[2]"

        s = get_symbol(model, "P::Root"; include_library_members=true, member_of="P::Child",
                       properties=["isEnd"], include_implied=true, all_supertypes=true)
        @test all(last(requests).body[k] for k in ("includeLibraryMembers", "includeImplied", "allSupertypes"))
        @test last(requests).body["memberOf"] == "P::Child"
        @test last(requests).body["properties"] == ["isEnd"]
        @test s.short_name == "r" && s.owner_id == "P" && s.metaclass == "PartUsage"
        @test s.is_individual === false && s.is_composite === true && s.is_reference === nothing
        @test s.value.is_initial && s.value.expression_id == "P::Root::value"
        @test only(s.documentation).locale == "en"
        @test only(s.comments).body == "comment"
        @test only(s.textual_representations).language == "text"
        @test s.annotating && s.annotated_element_ids == ["P"]
        @test s.annotating_metadata_ids == ["P::Root::annotation"]
        @test only(s.members).library && only(s.members).inherited_from == "Base"
        @test s.withheld_library_members == 2
        @test s.metadata["direction"] == "out"
        @test property_value(only(s.properties)) === false
        @test only(s.all_supertypes).id == "Base"
        @test only(s.excluded_documents).document == "broken.sysml"

        @test only(query(model)).id == "P"
        @test !haskey(last(requests).body, "asView")
        @test query(model; as_view=true).result_view == "view answer"
        @test last(requests).body["asView"]
        @test only(query_oslc(model, "oslc.select=sysml:name").elements).type == "Package"
        @test last(requests).body["oslcQuery"] == "oslc.select=sysml:name"
        @test run_document_query(model, "P::Q"; as_view=true).result_view == "view answer"
        @test last(requests).body["asView"] && last(requests).body["queryId"] == "P::Q"
        @test run_document_query(model; inline_query="Q()", as_view=true).result_view == "view answer"
        @test last(requests).body["asView"] && last(requests).body["inlineQuery"] == "Q()"

        view = render_view(model, "P::V"; form="dot", palette="light", style="cameo",
                           lines="ortho", direction="LR", link="{id}", unplaced="strip")
        @test view.text == "digraph" && view.frame.exposes == ["P::Root"]
        @test only(view.header).value == "P::Q"
        @test [last(requests).body[k] for k in ("form", "palette", "style", "lines", "direction", "link", "unplaced")] ==
              ["dot", "light", "cameo", "ortho", "LR", "{id}", "strip"]
        @test render_document(model, "P::D"; with_file_name=true).file_name == "title.md"
        @test render_document(model, "P::D") == "# Title"
        @test only(diagnostics(conn; strict_conformance=true)).code == "syntax"
        @test all(last(requests).body[k] for k in ("userLibrary", "strictConformance"))
        @test !haskey(last(requests).body, "modelHash")
        @test !only(list_engines(conn; probe=true)).served
        @test last(requests).body["probe"]

        @test evaluate(model, "7"; unit_system="si", with_metadata=true).unit_system == "si"
        @test calc(model, "P::Calc"; unit_system="si").unit_system == "si"
        @test run_analysis(model, "P::Analysis"; unit_system="si").unit_system == "si"
        action = execute_action(model, "P::A"; unit_system="si")
        @test action.unit_system == "si" && action.final_time == 3
        @test action.order_dependent == Dict("x" => 2)
        @test only(action.diagnostics).order_dependent == ["x"]
        @test execute_state(model, "P::S").order_dependent == Dict("x" => 2)
        raw = Dict("id" => 1, "featureValues" => Dict("x" => Dict(
            "materialized" => true, "orderDependent" => 2)))
        @test feature_order_dependence(OpenSysML._decode_instance(raw), "x") == 2
    finally
        close(conn)
        close(server)
    end
end

@testset "Julia parity live population, result views and user library" begin
    if !isfile(GRPC_BINARY)
        @test_skip false
    else
        mktempdir() do library
            write(joinpath(library, "extra.sysml"), "package Extra { part def Base; }")
            conn = private(binary=GRPC_BINARY, user_library_path=library)
            try
                @test server_info(conn).user_library_configured
                @test isempty(filter(d -> d.severity == "error", diagnostics(conn)))
                model = parse_source(conn, """
                    package Population {
                        part def Box { part child : Extra::Base; }
                        part box : Box;
                    }
                    """)
                root = instantiate(model, "Population::box")
                child = root["child"]
                @test child isa Instance
                @test reached_by(child).owner_id == root.id
                @test reached_by(child).path == "child"
                fetched = get_instance(model, "Population::box.child")
                @test fetched.id == child.id && reached_by(fetched) === nothing
                @test get_instance(model, root)["child"].id == child.id
                paths = instance_paths(model, child)
                @test any(p -> p.root.id == root.id && p.path == "child", paths.paths)
                @test !paths.truncated
                @test_throws ObjectNotFoundError get_instance(model, typemax(Int64))
                @test_throws InvalidRequestError instance_paths(model, "Population::box.missing")

                @test occursin("Outcome::established", query_oslc(model,
                    "oslc.where=sysml:name=\"child\""; as_view=true).result_view)
                err = try
                    query_oslc(model, "oslc.where=sysml:nme=\"child\""; as_view=true)
                    nothing
                catch e
                    e
                end
                @test err isa InvalidRequestError
                @test occursin("Outcome::pathError", query_result_view(err))
            finally
                close(conn)
            end
        end
    end
end
