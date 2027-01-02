using Test
using Base64
using JSON
using Sockets
using HTTP
using OpenSysML

include(joinpath(@__DIR__, "..", "conformance", "compare.jl"))

const FIXTURES = normpath(joinpath(@__DIR__, "..", "..", "..", "..", "conformance", "fixtures"))

@testset "diagnostic quick fixes" begin
    raw = JSON.parse("""{"fixes":[{"title":"Declare a type","preferred":true,"edits":[
        {"span":{"file":"a.sysml","startLine":2,"startCol":5,"endLine":2,"endCol":5},"newText":" : Vehicle"},
        {"newText":";"}]},{"title":"Alternative"}]}""")
    first, second = Diagnostic(raw).fixes
    @test first isa DiagnosticFix
    @test first.title == "Declare a type"
    @test first.preferred
    located, unlocated = first.edits
    @test located isa DiagnosticEdit
    @test located.span.file == "a.sysml"
    @test (located.span.start_line, located.span.start_col, located.span.end_line, located.span.end_col) == (2, 5, 2, 5)
    @test located.new_text == " : Vehicle"
    @test isnothing(unlocated.span)
    @test unlocated.new_text == ";"
    @test second.title == "Alternative"
    @test !second.preferred
    @test isempty(second.edits)
    @test isempty(Diagnostic(Dict()).fixes)
    @test isempty(Diagnostic("warning", "message", "a.sysml", 2, 5, "code").fixes)
    @test isempty(Diagnostic("warning", "message", "a.sysml", 2, 5, "code", String[], false).fixes)
end

@testset "rendered view decoder preserves typed fields and message presence" begin
    raw = Dict{String,Any}(
        "view" => "Demo::view", "kind" => "interconnection", "stated" => "rendered",
        "nodes" => [Dict{String,Any}(
            "id" => "n0", "elementId" => "Demo__root", "kind" => "part", "name" => "root", "nameSynthesized" => true,
            "type" => "Demo::Part", "detail" => "detail", "text" => "text", "standIn" => true,
            "ports" => [Dict("id" => "n0.0", "elementId" => "Demo__API__api", "name" => "api", "type" => "Demo::API", "direction" => "inout")],
            "origin" => Dict("file" => "views.sysml", "startLine" => 4),
            "geometry" => Dict("x" => 1, "y" => 2, "width" => 3, "height" => 4, "hasSize" => true, "collapsed" => true, "unplaced" => true, "keywordHidden" => true),
            "style" => Dict("fill" => "#fff", "fontSize" => 12, "bold" => true, "italic" => true, "lineWidth" => 2.5),
        )],
        "edges" => [Dict("elementId" => "Demo__link", "from" => "n0", "to" => "n1", "fromPort" => "n0.0",
            "toPort" => "n1.0", "label" => "wire", "name" => "wire", "kind" => "connection",
            "route" => [Dict("x" => 2, "y" => 3)], "style" => Dict("line" => "#222"))],
        "columns" => ["a"],
        "rows" => [Dict("cells" => ["x"], "origin" => Dict("file" => "views.sysml"))],
        "canvas" => Dict("unit" => "px", "width" => 800, "height" => 400, "hasSize" => true),
        "notes" => [Dict("text" => "note", "anchor" => "n0", "edgeFrom" => "n0",
            "edgeTo" => "n1", "x" => 1, "y" => 2, "width" => 3, "height" => 4, "hasSize" => true)],
        "notices" => ["notice"],
    )
    rendered = OpenSysML.rendered_view_result(raw)
    @test rendered.view == "Demo::view"
    @test rendered.nodes[1].element_id == "Demo__root"
    @test rendered.nodes[1].ports[1].element_id == "Demo__API__api"
    @test rendered.edges[1].element_id == "Demo__link"
    @test rendered.nodes[1].name_synthesized
    @test rendered.nodes[1].ports[1].direction == "inout"
    @test rendered.nodes[1].origin.start_line == 4
    @test rendered.nodes[1].geometry.collapsed
    @test rendered.nodes[1].geometry.unplaced
    @test rendered.nodes[1].style.font_size == 12
    @test rendered.nodes[1].geometry.keyword_hidden
    @test rendered.nodes[1].style.line_width == 2.5
    @test rendered.edges[1].from_port == "n0.0"
    @test rendered.edges[1].route[1].x == 2
    @test rendered.rows[1].cells == ["x"]
    @test rendered.canvas.has_size
    @test rendered.notes[1].edge_to == "n1"
    @test rendered.notices == ["notice"]
    @test OpenSysML.rendered_view_result(Dict{String,Any}()).canvas === nothing
    sparse = OpenSysML.rendered_view_result(Dict{String,Any}(
        "nodes" => [Dict{String,Any}()], "edges" => [Dict{String,Any}()],
        "rows" => [Dict{String,Any}()], "notes" => [Dict{String,Any}()]))
    @test isnothing(sparse.nodes[1].origin)
    @test isnothing(sparse.nodes[1].geometry)
    @test isnothing(sparse.nodes[1].style)
    @test isnothing(sparse.edges[1].origin)
    @test isnothing(sparse.edges[1].style)
    @test isnothing(sparse.rows[1].origin)
    @test isnothing(sparse.notes[1].origin)
end

@testset "tool dry run decoder reads the preview field by field" begin
    preview = ToolDryRun(Dict{String,Any}(
        "action" => "Demo::compute", "tool" => "octave", "version" => "8.4",
        "manifest" => "/tools/octave.json", "executable" => "/usr/bin/octave",
        "protocol" => "stdio", "args" => Any["--eval", "run"], "env" => Any["HOME=/tmp"],
        "cwd" => "/tmp/run", "stdin" => "data", "stdinData" => "x = 1",
        "inputFile" => Dict{String,Any}("name" => "in.json", "format" => "json", "data" => "{}"),
        "outputDir" => true,
        "inputs" => Any[Dict{String,Any}("variable" => "x", "parameter" => "p",
            "value" => "250.0", "unit" => "m")],
        "outputs" => Any[Dict{String,Any}("variable" => "y", "parameter" => "q")],
        "replySource" => "stdout", "lines" => Any["would run /usr/bin/octave"]))
    @test (preview.action, preview.tool, preview.version) == ("Demo::compute", "octave", "8.4")
    @test preview.args == ["--eval", "run"]
    @test preview.env == ["HOME=/tmp"]
    @test preview.input_file == ToolDryRunFile("in.json", "json", "{}")
    @test preview.output_dir
    @test preview.inputs == [ToolDryRunInput("x", "p", "250.0", "m")]
    @test preview.outputs == [ToolDryRunOutput("y", "q")]
    @test preview.reply_source == "stdout"
    @test preview.lines == ["would run /usr/bin/octave"]
    bare = ToolDryRun(Dict{String,Any}("tool" => "t"))
    @test bare.input_file === nothing && isempty(bare.args) && !bare.output_dir
    @test AnalysisResult(Dict{String,Any}(), []).tool_dry_run === nothing
    @test AnalysisResult(Dict{String,Any}(), []; tool_dry_run=bare).tool_dry_run === bare
end

@testset "coverage decoders read every run's states and transitions" begin
    entry = Dict{String,Any}("path" => "Cov::sys#1.m.run: viaB",
        "declaration" => "Cov::M::run::viaB", "runs" => 1)
    edge = Dict{String,Any}("path" => "Cov::sys#1.m.run: s0 -> viaB",
        "declaration" => "Cov::M::run::s0 -> viaB", "runs" => 1)
    exploration = Exploration(Dict{String,Any}("outcomes" => Any[],
        "exploration" => Dict{String,Any}("complete" => true, "runs" => 2,
            "failedLinearizations" => 1,
            "coverage" => Dict{String,Any}("states" => Any[entry], "transitions" => Any[edge]))))
    @test exploration.coverage.states == [CoverageEntry("Cov::sys#1.m.run: viaB", "Cov::M::run::viaB", 1)]
    @test exploration.failed_linearizations == 1
    @test exploration.coverage.transitions ==
        [CoverageEntry("Cov::sys#1.m.run: s0 -> viaB", "Cov::M::run::s0 -> viaB", 1)]
    bare = Exploration(Dict{String,Any}("exploration" => Dict{String,Any}("complete" => true)))
    @test isempty(bare.coverage.states) && isempty(bare.coverage.transitions)
    @test bare.failed_linearizations == 0
    search = CheckSearch(Dict{String,Any}("states" => 5,
        "coverage" => Dict{String,Any}("states" => Any[entry])))
    @test search.states == 5
    @test search.coverage.states == [CoverageEntry("Cov::sys#1.m.run: viaB", "Cov::M::run::viaB", 1)]
    @test isempty(search.coverage.transitions)
    @test isempty(CheckSearch(Dict{String,Any}("states" => 1)).coverage.states)
end

@testset "run options are encoded as the service reads them" begin
    request = OpenSysML._run_options!(Dict{String,Any}())
    @test isempty(request)
    request = OpenSysML._run_options!(Dict{String,Any}(); advance=2.5, seed=7, draws="min",
        clock_step=4)
    @test request == Dict{String,Any}("advance" => 2.5, "seed" => "7", "draws" => "min",
        "clockStep" => 4.0)
    @test OpenSysML._run_options!(Dict{String,Any}(); seed=typemax(UInt64))["seed"] ==
        string(typemax(UInt64))
    @test_throws ArgumentError OpenSysML._run_options!(Dict{String,Any}(); advance=-1)
    @test_throws ArgumentError OpenSysML._run_options!(Dict{String,Any}(); seed=-1)
    @test_throws ArgumentError OpenSysML._run_options!(Dict{String,Any}(); draws="most")
    @test_throws ArgumentError OpenSysML._run_options!(Dict{String,Any}(); clock_step=-0.5)
    @test_throws ArgumentError OpenSysML._run_options!(Dict{String,Any}(); advance=Inf)
    @test_throws ArgumentError OpenSysML._run_options!(Dict{String,Any}(); clock_step=Inf)
    @test_throws ArgumentError OpenSysML._run_options!(Dict{String,Any}(); seed=2.0^64)
    @test_throws ArgumentError OpenSysML._run_options!(Dict{String,Any}(); seed=1.5)
    @test_throws ArgumentError OpenSysML._run_options!(Dict{String,Any}(); seed=NaN)
end

@testset "RenderView preserves service not-found messages" begin
    factory = (text, _) -> SymbolNotFoundError("Demo::missing"; service_message=text)
    for (view, message) in (("Demo::missing", "no view named Demo::missing"),
                            ("#interconnection:Nope",
                             "#interconnection:Nope: Nope names nothing in this model"))
        err = try
            OpenSysML._translate(; not_found=(text, _) ->
                SymbolNotFoundError(view; service_message=text)) do
                throw(OpenSysML.ConnectError("not_found", message, 404))
            end
        catch caught
            caught
        end
        @test err isa SymbolNotFoundError
        @test err.name == view
        @test sprint(showerror, err) == message
    end
    model_error = try
        OpenSysML._translate(; not_found=factory) do
            throw(OpenSysML.ConnectError("not_found", "model not found: abc", 404))
        end
    catch caught
        caught
    end
    @test model_error isa ModelNotFoundError
end

@testset "decode_value: the twenty-three arms" begin
    @test decode_value(nothing) === missing
    @test decode_value(JSON.parse("""{"intValue":"9007199254740993"}""")) === Int64(9007199254740993)
    @test decode_value(JSON.parse("""{"intValue":"-9223372036854775808"}""")) === typemin(Int64)
    @test decode_value(JSON.parse("""{"bigIntValue":"1180591620717411303424"}""")) == big(2)^70
    @test decode_value(JSON.parse("""{"bigIntValue":"-9223372036854775809"}""")) isa BigInt
    for wrong in ("", "-", "007", "+5", "9223372036854775807")
        @test_throws ErrorException decode_value(Dict("bigIntValue" => wrong))
    end
    @test decode_value(JSON.parse("""{"quantity":{"bigIntMagnitude":"9223372036854775808","unit":"kg"}}""")).magnitude == big(2)^63
    @test encode_value(big(2)^70) == Dict("bigIntValue" => "1180591620717411303424")
    third = decode_value(JSON.parse("""{"rationalValue":{"numerator":"-1","denominator":"3"}}"""))
    @test third isa Rational{BigInt} && third == -1//3
    @test encode_value(third) == Dict("rationalValue" => Dict("numerator" => "-1", "denominator" => "3"))
    @test encode_value(1//4) == Dict("rationalValue" => Dict("numerator" => "1", "denominator" => "4"))
    @test OpenSysML.rationals_as_reals!(encode_value(1//4)) == Dict("realValue" => 0.25)
    @test same_value(third, -1/3) && same_value(-1/3, third) && !same_value(third, -0.3333)
    @test !same_value(1//3, 6004799503160661//18014398509481984)
    @test same_value(0//1, -0.0) && same_value(-0.0, 0//1) && !same_value(1//3, NaN)
    @test OpenSysML.rationals_as_reals!(encode_value(Any[1//3, 1//2])) ==
          Dict("sequence" => Dict("elements" => Any[
              Dict("rationalValue" => Dict("numerator" => "1", "denominator" => "3")),
              Dict("realValue" => 0.5)]))
    @test encode_value(big(10)^400 // 1)["rationalValue"]["denominator"] == "1"
    for (n, d) in (("2", "6"), ("1", "-3"), ("1", "0"), ("1", "2"), ("3", "1"), ("0", "1"),
                   ("-0", "3"), ("01", "3"), ("+1", "3"), ("1.5", "7"), ("", "3"))
        @test_throws ErrorException decode_value(Dict("rationalValue" => Dict("numerator" => n, "denominator" => d)))
    end
    km = decode_value(JSON.parse("""{"quantity":{"rationalMagnitude":{"numerator":"1","denominator":"3"},"unit":"km","unitTerm":{"scaleNum":1000,"scaleDen":1,"factors":[{"unitId":"SI::m","exponent":1}]}}}"""))
    @test km.magnitude == 1//3
    m = Quantity(1000//3, "m", Dict("scaleNum" => 1, "scaleDen" => 1, "factors" => Any[Dict("unitId" => "SI::m", "exponent" => 1)]))
    @test same_value(km, m)
    @test encode_value(km)["quantity"]["rationalMagnitude"] == Dict("numerator" => "1", "denominator" => "3")
    for value in (1//3, Any[Any[1//10]], Set([1//3]), km, VectorQuantity([km]))
        @test CAPABILITY_RATIONAL_VALUES in value_capabilities(value)
    end
    @test !(CAPABILITY_RATIONAL_VALUES in value_capabilities(1//2))
    @test encode_value(big(7)) == Dict("intValue" => "7")
    @test encode_value(Quantity(big(2)^63, "kg", nothing)) == Dict("quantity" => Dict("bigIntMagnitude" => "9223372036854775808", "unit" => "kg"))
    held = decode_value(Dict("quantity" => Dict("realMagnitude" => 5.0, "unit" => "J", "valueType" => "ISQThermodynamics::EnergyValue")))
    @test held.value_type == "ISQThermodynamics::EnergyValue"
    @test encode_value(held)["quantity"]["valueType"] == "ISQThermodynamics::EnergyValue"
    @test held == Quantity(5.0, "J") && Quantity(5.0, "J").value_type == "" && (held * 2).value_type == ""
    @test !haskey(encode_value(Quantity(5.0, "J"))["quantity"], "valueType")
    @test Quantity(5, "J"; value_type="M::Work").value_type == "M::Work"
    wide = Quantity(big(2)^63, "kg", nothing)
    for value in (big(2)^70, Any[1, Any[big(2)^70]], Set([big(2)^70]), wide,
                  VectorQuantity([wide]), TensorQuantity([1], [wide]))
        @test CAPABILITY_BIG_INT_VALUES in value_capabilities(value)
    end
    for value in (typemax(Int64), big(7), Quantity(5, "kg", nothing), true)
        @test !(CAPABILITY_BIG_INT_VALUES in value_capabilities(value))
    end
    @test decode_value(JSON.parse("""{"realValue":0.3333333333333333}""")) ≈ 1/3
    @test decode_value(JSON.parse("""{"realValue":20}""")) === 20.0
    @test decode_value(JSON.parse("""{"realValue":"NaN"}""")) |> isnan
    @test decode_value(JSON.parse("""{"realValue":"Infinity"}""")) === Inf
    @test decode_value(JSON.parse("""{"realValue":"-Infinity"}""")) === -Inf
    negative_zero = decode_value(OpenSysML._parse_json(
        """{"realValue":-0}""", "ExecuteAction", 200))
    @test negative_zero == 0.0 && signbit(negative_zero)
    negative_zero_complex = decode_value(OpenSysML._parse_json(
        """{"complex":{"real":-0,"imaginary":-0}}""", "Calc", 200))
    @test signbit(real(negative_zero_complex))
    @test signbit(imag(negative_zero_complex))
    negative_zero_quantity = decode_value(OpenSysML._parse_json(
        """{"quantity":{"realMagnitude":-0,"unit":"m"}}""", "Calc", 200))
    @test signbit(negative_zero_quantity.magnitude)
    @test decode_value(JSON.parse("""{"boolValue":true}""")) === true
    @test decode_value(JSON.parse("""{"stringValue":"abc"}""")) == "abc"
    @test decode_value(JSON.parse("""{"instanceId":"2"}""")) == InstanceRef(2)
    @test decode_value(JSON.parse("""{"sequence":{"elements":[{"stringValue":"nav"},{"intValue":"1"}]}}""")) == Any["nav", 1]
    @test decode_value(JSON.parse("""{"sequence":{}}""")) == Any[]
    @test decode_value(JSON.parse("""{"null":""}""")) === nothing
    unsupported = try
        decode_value(JSON.parse("""{"null":"unsupported: function F::f closing over a body's bindings"}"""))
        nothing
    catch error
        error
    end
    @test unsupported isa UnsupportedValueError
    @test unsupported.message == "unsupported: function F::f closing over a body's bindings"
    @test decode_value(JSON.parse("""{"unset":true}""")) isa Unset
    q = decode_value(JSON.parse("""{"quantity":{"realMagnitude":5.4,"unit":"SI::km/SI::h","unitTerm":{"scaleNum":5,"scaleDen":18,"factors":[{"unitId":"SI::metre","exponent":1}]}}}"""))
    @test q isa Quantity && q.magnitude === 5.4 && q.unit == "SI::km/SI::h" && q.unit_term["scaleNum"] == 5
    qi = decode_value(JSON.parse("""{"quantity":{"intMagnitude":"7","unit":"kg"}}"""))
    @test qi.magnitude === Int64(7)
    l = decode_value(JSON.parse("""{"enumLiteral":{"literalId":"Rover::Mode::idle","enumerationId":"Rover::Mode","name":"Mode::idle"}}"""))
    @test l == EnumLiteral("Rover::Mode::idle", "Rover::Mode", "Mode::idle", nothing)
    lv = decode_value(JSON.parse("""{"enumLiteral":{"literalId":"D::Level::high","enumerationId":"D::Level","name":"Level::high","value":{"intValue":"3"}}}"""))
    @test lv.value === Int64(3)
    @test decode_value(JSON.parse("""{"complex":{"real":1.5,"imaginary":-2}}""")) == complex(1.5, -2.0)
    @test decode_value(JSON.parse("""{"complex":{"imaginary":2}}""")) == complex(0.0, 2.0)
    a = decode_value(JSON.parse("""{"array":{"dimensions":["2","3"],"elements":[{"intValue":"1"},{"intValue":"2"},{"intValue":"3"},{"intValue":"4"},{"intValue":"5"},{"intValue":"6"}]}}"""))
    @test a.dimensions == [2, 3] && length(a.elements) == 6
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"array":{"dimensions":["2","3"],"elements":[{"intValue":"1"}]}}"""))
    v = decode_value(JSON.parse("""{"vector":{"components":[{"realValue":3},{"intValue":"4"}]}}"""))
    @test v.components == [3.0, 4]
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"vector":{"components":[{"stringValue":"x"}]}}"""))
    vq = decode_value(JSON.parse("""{"vectorQuantity":{"components":[{"realMagnitude":3,"unit":"m"},{"realMagnitude":4,"unit":"m"}]}}"""))
    @test length(vq.components) == 2 && vq.components[1] isa Quantity
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"vectorQuantity":{"components":[]}}"""))
    m = decode_value(JSON.parse("""{"measurementRef":{"unit":"m","unitTerm":{"scaleNum":1,"scaleDen":1},"unitId":"SI::metre"}}"""))
    @test m.unit == "m" && m.unit_id == "SI::metre"
    mc = decode_value(JSON.parse("""{"measurementRef":{"unit":"m/s","unitTerm":{"scaleNum":1,"scaleDen":1}}}"""))
    @test mc.unit_id === nothing
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"measurementRef":{"unit":"m"}}"""))
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"measurementRef":{}}"""))
    @test decode_value(JSON.parse("""{"infinity":true}""")) isa Infinity
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"infinity":false}"""))
    f = decode_value(JSON.parse("""{"function":{"calcId":"F::Sq"}}"""))
    @test f == FunctionRef("F::Sq", nothing)
    fs = decode_value(JSON.parse("""{"function":{"calcId":"F::Scaler::scale","selfId":"1"}}"""))
    @test fs.self == InstanceRef(1)
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"function":{"calcId":""}}"""))
    s = decode_value(JSON.parse("""{"set":{"elements":[{"intValue":"1"},{"intValue":"2"}]}}"""))
    @test s == Set([1, 2])
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"set":{"elements":[{"intValue":"1"},{"intValue":"1"}]}}"""))
    @test decode_value(JSON.parse("""{"set":{}}""")) == Set()
    t = decode_value(JSON.parse("""{"tensorQuantity":{"dimensions":["2","2"],"components":[{"realMagnitude":1,"unit":"m"},{"realMagnitude":2,"unit":"m"},{"realMagnitude":3,"unit":"m"},{"realMagnitude":4,"unit":"m"}]}}"""))
    @test t.dimensions == [2, 2] && length(t.components) == 4
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"tensorQuantity":{"dimensions":["2","2"],"components":[{"realMagnitude":1,"unit":"m"}]}}"""))
    mo = decode_value(JSON.parse("""{"metaobject":{"elementId":"Meta::seatBelt","metaclassId":"SysML::Systems::PartUsage"}}"""))
    @test mo == Metaobject("Meta::seatBelt", "SysML::Systems::PartUsage")
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"metaobject":{"metaclassId":"X"}}"""))
    u = decode_value(JSON.parse("""{"undetermined":{"reason":"P::Q::d has no value in the model","count":{"lower":"1","upper":"*"}}}"""))
    @test u == Undetermined("P::Q::d has no value in the model", "1", "*")

    mm = """{"unit":"mm","unitId":"SI::millimetre","unitTerm":{"scaleNum":1,"scaleDen":1000,"factors":[{"unitId":"SI::metre","exponent":1}]}}"""
    len(x) = """{"realMagnitude":$x,"unit":"mm","unitTerm":{"scaleNum":1,"scaleDen":1000,"factors":[{"unitId":"SI::metre","exponent":1}]}}"""
    vec(x, y, z) = """{"vectorQuantity":{"components":[$(len(x)),$(len(y)),$(len(z))]}}"""
    datum = """{"name":"datum","frameId":"Frames::datum","typeId":"ISQSpaceTime::CartesianSpatial3dCoordinateFrame","dimensions":["3"],"axes":[$mm,$mm,$mm]}"""
    posed = decode_value(JSON.parse("""{"coordinateFrame":{"name":"lbcf","frameId":"Frames::lbcf","instanceId":"4","dimensions":["3"],"axes":[$mm,$mm,$mm],
        "transformation":{"name":"transformation","source":$datum,
            "sequence":{"steps":[{"translation":$(vec(10.0, 0.0, 0.0)),"instanceId":"7"},
                {"rotation":{"axisDirection":$(vec(0.0, 0.0, 1.0)),"angle":$(len(180.0)),"isIntrinsic":true}}]},
            "pose":{"origin":[10,0,0],"basis":[-1,0,0,0,-1,0,0,0,1]}}}}"""))
    @test posed isa CoordinateFrame
    @test (posed.name, posed.frame_id, posed.type_id, posed.instance_id) == ("lbcf", "Frames::lbcf", nothing, 4)
    @test posed.dimensions == [3] && length(posed.axes) == 3 && posed.axes[1].unit_id == "SI::millimetre"
    @test posed.scale === nothing
    t = posed.transformation
    @test t.source.frame_id == "Frames::datum" && t.target === nothing
    @test t.placement === nothing && t.affine === nothing && length(t.steps) == 2
    @test t.steps[1].translation isa VectorQuantity && t.steps[1].instance_id == 7
    @test t.steps[2].translation === nothing && t.steps[2].rotation.intrinsic
    @test t.steps[2].rotation.angle.magnitude == 180.0 && t.steps[2].instance_id === nothing
    @test t.pose == FramePose([10.0, 0.0, 0.0], [-1.0, 0.0, 0.0, 0.0, -1.0, 0.0, 0.0, 0.0, 1.0])
    @test posed != decode_value(JSON.parse("""{"coordinateFrame":$datum}"""))
    @test_throws ArgumentError encode_value(posed)
    @test CAPABILITY_COORDINATE_FRAME_VALUES in value_capabilities(posed)

    placed = decode_value(JSON.parse("""{"coordinateTransformation":{"name":"placement","source":$datum,"target":$datum,
        "placement":{"origin":$(vec(1.0, 2.0, 3.0)),"basisDirections":[$(vec(1.0, 0.0, 0.0))]}}}"""))
    @test placed isa CoordinateTransformation && placed.target.name == "datum" && placed.pose === nothing
    @test length(placed.placement.basis_directions) == 1
    @test_throws ArgumentError encode_value(placed)
    affine = decode_value(JSON.parse("""{"coordinateTransformation":{"affine":{"rotation":[1,0,0,0,1,0,0,0,1],"translation":[1,2,3]}}}"""))
    @test affine.affine == AffineTransformation3d([1.0, 0, 0, 0, 1, 0, 0, 0, 1], [1.0, 2, 3])
    scale = decode_value(JSON.parse("""{"coordinateFrame":{"name":"celsius","scale":{"unit":$mm,"mapping":{"mapped":$(len(0.0)),"reference":$(len(273.15))}}}}"""))
    @test scale.scale.unit.unit_id == "SI::millimetre" && scale.scale.reference.magnitude == 273.15
    @test_throws OpenSysML.UnsupportedValueError decode_value(JSON.parse("""{"coordinateTransformation":{"sequence":{"steps":[{}]}}}"""))

    # A frame is the object it was read from when it has one, else what it measures.
    cf(fields) = decode_value(JSON.parse("""{"coordinateFrame":{$fields,"dimensions":["3"],"axes":[$mm,$mm,$mm]}}"""))
    ct(fields) = decode_value(JSON.parse("""{"coordinateTransformation":{$fields}}"""))
    cut = cf(""""name":"lbcf","frameId":"Frames::lbcf","instanceId":"4\"""")
    @test posed == cut && cut == posed
    @test cut != cf(""""name":"lbcf","frameId":"Frames::lbcf","instanceId":"5\"""")
    @test cut != cf(""""name":"datum","frameId":"Frames::datum","instanceId":"4\"""")
    composed = cf(""""name":"datum / s\"""")
    @test composed == cf(""""name":"rate","typeId":"Frames::Rate\"""")
    @test composed != cf(""""name":"datum / s","scale":{"unit":$mm}""")
    @test composed != cut
    own = """"instanceId":"9","source":$datum,"placement":{"origin":$(vec(1.0, 0.0, 0.0))}"""
    @test ct(""""name":"placed",$own,"pose":{"origin":[1,0,0],"basis":[1,0,0,0,1,0,0,0,1]}""") ==
          ct(""""name":"trs",$own,"target":$datum""")
    built(name, x) = ct(""""name":"$name","source":$datum,"placement":{"origin":{"realValue":$x}}""")
    @test built("a", 1.0) == built("b", 1.0) && built("a", 1.0) != built("a", 2.0)
    @test ct(""""source":$datum,"instanceId":"4\"""") != ct(""""source":$datum,"instanceId":"5\"""")
    @test FrameStep(1.0, nothing, 7) == FrameStep(1.0, nothing, 8)
    @test hash(posed) == hash(cut) && length(Set([posed, cut])) == 1
    @test hash(FrameStep(1.0, nothing, 7)) == hash(FrameStep(1.0, nothing, 8))
    trs = ct(""""name":"trs",$own,"target":$datum""")
    @test hash(trs) == hash(ct(""""name":"placed",$own""")) && length(Set([trs, ct(""""name":"placed",$own""")])) == 1
    @test_throws UnsupportedValueError decode_value(JSON.parse("""{"fromTheFuture":1}"""))
    @test_throws UnsupportedValueError decode_value(Dict{String,Any}())
end

@testset "encode_value" begin
    @test encode_value(Int64(4)) == Dict("intValue" => "4")
    @test encode_value(5.4) == Dict("realValue" => 5.4)
    @test encode_value(NaN) == Dict("realValue" => "NaN")
    @test encode_value(Inf) == Dict("realValue" => "Infinity")
    @test encode_value(-Inf) == Dict("realValue" => "-Infinity")
    @test encode_value(Quantity(NaN, "m", nothing)) ==
          Dict("quantity" => Dict("realMagnitude" => "NaN", "unit" => "m"))
    @test encode_value(complex(NaN, -Inf)) ==
          Dict("complex" => Dict("real" => "NaN", "imaginary" => "-Infinity"))
    @test encode_value(complex(1, 2)) ==
          Dict("complex" => Dict("real" => 1.0, "imaginary" => 2.0))
    @test encode_value(complex(NaN, Inf)) ==
          Dict("complex" => Dict("real" => "NaN", "imaginary" => "Infinity"))
    nonfinite_unit = Unit("u"; scale_num=Inf, scale_den=-Inf,
                          factors=[UnitFactor("U::u", NaN)], reduction_given=true)
    expected_unit_term = Dict("scaleNum" => "Infinity", "scaleDen" => "-Infinity",
                              "factors" => Any[Dict("unitId" => "U::u", "exponent" => "NaN")])
    quantity_json = JSON.parse(JSON.json(encode_value(Quantity(1.0, "u", nonfinite_unit))))
    @test quantity_json == Dict("quantity" => Dict(
        "realMagnitude" => 1.0, "unit" => "u", "unitTerm" => expected_unit_term))
    measurement_json = JSON.parse(JSON.json(
        encode_value(MeasurementRef("u", "U::u", nonfinite_unit))))
    @test measurement_json == Dict("measurementRef" => Dict(
        "unit" => "u", "unitId" => "U::u", "unitTerm" => expected_unit_term))
    decoded_quantity = decode_value(quantity_json)
    @test decoded_quantity.unit_term.scale_num === Inf &&
          decoded_quantity.unit_term.scale_den === -Inf &&
          isnan(decoded_quantity.unit_term.factors[1].exponent)
    decoded_measurement = decode_value(measurement_json)
    @test decoded_measurement.unit_id == "U::u" &&
          decoded_measurement.unit_term.scale_num === Inf &&
          decoded_measurement.unit_term.scale_den === -Inf &&
          isnan(decoded_measurement.unit_term.factors[1].exponent)
    @test encode_value(true) == Dict("boolValue" => true)
    @test encode_value("x") == Dict("stringValue" => "x")
    @test encode_value(nothing) == Dict("null" => "")
    @test encode_value(complex(1.5, -2.0)) == Dict("complex" => Dict("real" => 1.5, "imaginary" => -2.0))
    @test encode_value(Any[1, "a"]) == Dict("sequence" => Dict("elements" => Any[Dict("intValue" => "1"), Dict("stringValue" => "a")]))
    @test encode_value(Set([1, 2]))["set"]["elements"] |> length == 2
    @test encode_value(Quantity(Int64(3), "kg", nothing)) == Dict("quantity" => Dict("intMagnitude" => "3", "unit" => "kg"))
    @test encode_value(InstanceRef(7)) == Dict("instanceId" => "7")
    @test encode_value(FunctionRef("F::Sq", nothing)) == Dict("function" => Dict("calcId" => "F::Sq"))
    @test_throws ArgumentError encode_value(FunctionRef("F::Sq", InstanceRef(1)))
    @test_throws ArgumentError encode_value(Undetermined("r", "1", "1"))
    @test_throws ArgumentError encode_value(Unset())
    @test encode_value(typemin(Int64)) == Dict("intValue" => string(typemin(Int64)))
    @test encode_value(typemax(Int64)) == Dict("intValue" => string(typemax(Int64)))
    for value in (BigInt(typemax(Int64)) + 1, BigInt(typemin(Int64)) - 1)
        @test encode_value(value) == Dict("bigIntValue" => string(value))
        @test decode_value(encode_value(value)) == value
    end
    @test encode_value(EnumLiteral("E::a", "E", "a"))["enumLiteral"]["literalId"] == "E::a"
    for x in (Int64(4), 5.4, true, "x", nothing, complex(1.5, -2.0), Any[1, 2])
        @test decode_value(encode_value(x)) == x
    end
end

@testset "runner comparison rules" begin
    # relative tolerance, both sides of the boundary
    @test isempty(compare(Dict("response" => 100.0), 100.0 + 1e-10))
    @test !isempty(compare(Dict("response" => 100.0), 100.0 + 1e-6))
    # a named list must have exactly the expected length
    @test !isempty(compare(Dict("response" => Any[1, 2]), Any[1, 2, 3]))
    @test isempty(compare(Dict("response" => Any[1, 2]), Any[1, 2]))
    # an int64 on the wire is a string; an expected integer matches it
    @test isempty(compare(Dict("response" => Dict("n" => 4)), Dict("n" => "4")))
    @test !isempty(compare(Dict("response" => Dict("n" => 5)), Dict("n" => "4")))
    # snake_case expectations find lowerCamel wire keys
    @test isempty(compare(Dict("response" => Dict("model_hash" => "x")), Dict("modelHash" => "x")))
    # absent/non_empty read the default the same way, "0" like 0
    actual = Dict{String,Any}("error" => "", "n" => "0", "elements" => Any[Dict("id" => "1"), Dict("id" => "2")])
    @test isempty(compare(Dict("response" => Dict("error" => ""), "absent" => Any["missing", "error", "n"],
                               "non_empty" => Any["elements"]), actual))
    @test !isempty(compare(Dict("non_empty" => Any["n"]), actual))
    # contains_all collects over *
    @test isempty(compare(Dict("contains_all" => Dict("elements.*.id" => ["1", "2"])), actual))
    @test !isempty(compare(Dict("contains_all" => Dict("elements.*.id" => ["3"])), actual))
    @test lookup(actual, "elements.1.id") == "2"
    # counts and min_counts
    @test isempty(compare(Dict("counts" => Dict("elements" => 2), "min_counts" => Dict("elements" => 1)), actual))
    @test !isempty(compare(Dict("counts" => Dict("elements" => 3)), actual))
    # contains
    @test isempty(compare(Dict("contains" => Dict("error" => "model not found")), Dict("error" => "model not found: abc")))
    @test !isempty(compare(Dict("contains" => Dict("error" => "nope")), Dict("error" => "model not found")))
    # status canonicalization
    @test status_canonical("not_found") == "NOT_FOUND"
    @test status_canonical("invalid_argument") == "INVALID_ARGUMENT"
    @test status_canonical("OK") == "OK"
end

@testset "runner normalization" begin
    actual = JSON.parse("""{
        "instance": {"id": "9", "typeSymbolId": "T", "featureValues": {}},
        "instances": [{"id": "9", "typeSymbolId": "T", "featureValues": {}},
                      {"id": "12", "typeSymbolId": "T", "featureValues": {}}],
        "value": {"instanceId": "12"},
        "function": {"calcId": "T::f", "selfId": "9"},
        "unbound": {"selfId": "0"},
        "version": "1.2.3",
        "capabilities": [],
        "file": "/tmp/x.sysml",
        "hash": "abc123"
    }""")
    normalize_response!(actual, "abc123")
    @test actual["version"] == "\${version}"
    @test actual["hash"] == "\${model_hash}"
    @test actual["file"] == "\${path}"
    @test !haskey(actual["unbound"], "selfId")
    label_instance_ids(actual)
    @test actual["instance"]["id"] == "@1"
    @test actual["instances"][1]["id"] == "@1"
    @test actual["instances"][2]["id"] == "@2"
    @test actual["value"]["instanceId"] == "@2"
    @test actual["function"]["selfId"] == "@1"
end

@testset "private service startup is bounded" begin
    if Sys.isunix()
        script = tempname()
        write(script, "#!/bin/sh\nsleep 60\n")
        chmod(script, 0o755)
        t = @elapsed @test_throws TransportError private(binary=script, timeout=1)
        @test t >= 1 && t < 10
        if Sys.which("pgrep") !== nothing
            @test !success(`pgrep -P $(getpid()) -x sleep`)
        end
        rm(script; force=true)

        # a child that ignores SIGTERM is still reaped, via SIGKILL
        write(script, "#!/bin/sh\ntrap '' TERM\nsleep 60\n")
        chmod(script, 0o755)
        t = @elapsed @test_throws TransportError private(binary=script, timeout=1)
        @test t >= 1 && t < 10
        if Sys.which("pgrep") !== nothing
            @test !success(`pgrep -P $(getpid()) -x sleep`)
        end
        rm(script; force=true)
    end
end

@testset "canned service" begin
    listener = listen(ip"127.0.0.1", 0)
    port = getsockname(listener)[2]
    close(listener)
    canned = Ref{String}("{}")
    requested = Ref("")
    server = HTTP.serve!("127.0.0.1", port) do req
        requested[] = String(req.body)
        HTTP.Response(200, ["Content-Type" => "application/json"], canned[])
    end
    conn = OpenSysML.external("127.0.0.1:$(port)")
    model = Model(conn, "hash", Diagnostic[])
    try
        canned[] = "{broken"
        @test_throws TransportError call(conn, "X", Dict{String,Any}())
        canned[] = """{"outputs":{"intValue":{"intValue":"7"},"bad":{"null":"unsupported: no representation"}},"performerAttributes":{"this.speed":{"realValue":3}}}"""
        action = execute_action(model, "A")
        @test action isa ActionOutputs
        @test length(action) == 2 && haskey(action, "intValue")
        @test action["intValue"] == 7
        @test action["bad"] isa UnsupportedValueError
        @test action.performer == Dict{String,Any}("this.speed" => 3.0)
        @test action.trace == DocumentEvent[] && action.trace_dropped == 0
        @test_throws ArgumentError execute_action(model, "A"; events=["Go"])
        @test_throws MissingCapabilityError execute_action(model, "A"; trace=true)
        conn.info = ServerInfo("", [CAPABILITY_ACTION_TRACE, CAPABILITY_PERFORMER], true, conn.origin)
        canned[] = """{"outputs":{"landed":{"boolValue":true}},"trace":[{"kind":"wait","time":{"realValue":0},"text":"wait Go","token":"1","step":3,"event":"Go"},{"kind":"assign","time":{"realValue":0},"text":"assign remaining = 7","token":"1","step":5,"feature":"remaining","value":{"intValue":"7"}}],"traceDropped":1}"""
        traced = execute_action(model, "A"; trace=true, events=["Go"], performer="P::p")
        @test traced["landed"] == true
        @test [e.kind for e in traced.trace] == ["wait", "assign"]
        @test traced.trace[1].token == 1 && traced.trace[1].step == 3 && traced.trace[1].event == "Go"
        @test traced.trace[2].feature == "remaining" && traced.trace[2].value == 7
        @test traced.trace_dropped == 1
        @test occursin("\"trace\":true", requested[]) && occursin("\"events\":[\"Go\"]", requested[])
        conn.info = ServerInfo("", String[], true, conn.origin)
        canned[] = """{"finalContext":{"intValue":{"intValue":"3"}},"statesVisited":["s"]}"""
        state_run = execute_state(model, "S")
        @test state_run isa StateRun
        @test state_run.final_context["intValue"] == 3
        @test state_run.states_visited == ["s"]
        @test state_run.final_time == 0.0
        canned[] = "{}"
        empty_state = execute_state(model, "S")
        @test empty_state.states_visited == String[]
        @test empty_state.final_context == Dict{String,Any}()
        @test empty_state.final_time == 0.0

        conn.info = ServerInfo("", [CAPABILITY_STATE_TRACE], true, conn.origin)
        canned[] = """{"trace":[{"kind":"transition","time":{"realValue":2.5},"text":"transition: idle -> active on Go","machine":"Demo::Machine","from":"idle","to":"active","event":"Go"}],"traceDropped":2}"""
        traced = execute_state(model, "S"; trace=true)
        @test traced.trace isa Vector{DocumentEvent}
        @test traced.trace[1].kind == "transition"
        @test traced.trace[1].from_state == "idle"
        @test traced.trace_dropped == 2
        @test occursin("\"trace\":true", requested[])

        canned[] = """{"error":"state machine failed","trace":[{"kind":"entry","time":{"realValue":1.5},"state":"active","text":"enter: active"}],"traceDropped":2}"""
        failure = try
            execute_state(model, "S"; trace=true)
            nothing
        catch err
            err
        end
        @test failure isa ExecutionFailure
        @test length(failure.trace) == 1
        @test failure.trace[1].kind == "entry"
        @test failure.trace[1].state == "active"
        @test failure.trace_dropped == 2

        conn.info = ServerInfo("", String[], true, conn.origin)
        @test_throws MissingCapabilityError execute_state(model, "S"; trace=true)
    finally
        close(server)
    end
end

# Live tests need a service binary; they skip with a message without one.
const GRPC_BINARY = get(ENV, "OPENSYSML_GRPC_BINARY",
                        joinpath(@__DIR__, "..", "..", "..", "..", "bin", "sysml-grpc"))

@testset "live service" begin
    if !isfile(GRPC_BINARY)
        @test_skip false
        @info "skipping live tests: no sysml-grpc binary ($(GRPC_BINARY))"
    else
        conn = OpenSysML.private(binary=GRPC_BINARY)
        try
            version, caps = server_info(conn)
            @test !isempty(version) && "evaluate_subject" in caps
            @test has_capability(conn, "query")

            # A private child is this process's own, on loopback: it serves without the
            # token meant for a remote service, even when the environment names one.
            withenv(TOKEN_ENV => "not-for-the-child") do
                child = OpenSysML.private(binary=GRPC_BINARY)
                try
                    @test child.token === nothing
                    @test !isempty(server_info(child).version)
                finally
                    close(child)
                end
            end

            # A service holding one model, so the next parse evicts the last one: an object
            # a query answered before is refused once the model is loaded again.
            withenv("OPENSYSML_GRPC_CACHE_SIZE" => "1") do
                holding_one = OpenSysML.private(binary=GRPC_BINARY)
                try
                    source = read(joinpath(@__DIR__, "..", "..", "..", "..", "tests", "grpc", "testdata",
                                           "conformance", "document_query_object_by_path.sysml"), String)
                    garage = parse_source(holding_one, source)
                    car = instantiate(garage, "Garage::car")
                    kept = run_document_query(garage, "Garage::Drive";
                                              bindings=Dict("root" => ObjectRef(0, "car"))).rows[1].object
                    @test kept.generation != 0
                    @test kept.generation == population_generation(car)
                    parse_source(holding_one, "package Other;")
                    garage = parse_source(holding_one, source)
                    instantiate(garage, "Garage::spare")
                    @test_throws StaleInstanceError run_document_query(garage, "Garage::Drive";
                                                                       bindings=Dict("root" => kept))
                    @test_throws StaleInstanceError get_instance(garage, kept)
                finally
                    close(holding_one)
                end
            end

            model = parse_source(conn, read(joinpath(FIXTURES, "simple_part.sysml"), String);
                                 name="simple_part.sysml")
            @test !isempty(model.hash)
            @test all(d -> d.severity != "error", diagnostics(model))

            bmodel = parse_source(conn, read(joinpath(FIXTURES, "behavior.sysml"), String);
                                  name="behavior.sysml")
            qmodel = parse_source(conn, read(joinpath(FIXTURES, "query.sysml"), String);
                                  name="query.sysml")
            unnamed = parse_source(conn, "package Inline {}")
            named = parse_source(conn, "package Inline {}", name="inline.sysml")
            @test documents(unnamed) == String[]
            @test documents(named) == ["inline.sysml"]

            sym = symbol(model, "Test::SimplePart")
            @test get(sym, "id", "") == "Test::SimplePart"

            @test evaluate(model, "2 + 2") == 4
            inst = instantiate(model, "Test::SimplePart")
            @test inst.type_symbol_id == "Test::SimplePart"
            @test !isempty(inst.feature_values)

            ran = execute_action(bmodel, "Test::addFive"; inputs=Dict("result" => 10))
            @test ran["result"] == 15
            @test ran.performer == Dict{String,Any}()
            states = execute_state(bmodel, "Test::Machine")
            @test states.states_visited == ["init", "Running", "done"]
            @test states.final_context == Dict{String,Any}()
            @test states.final_time == 0.0
            traced_states = execute_state(bmodel, "Test::Machine"; trace=true)
            @test !isempty(traced_states.trace)
            @test first(traced_states.trace) isa DocumentEvent

            strict_failure = try
                parse_source(conn, "package Broken { part def"; strict=true)
                nothing
            catch error
                error
            end
            @test strict_failure isa ModelError
            @test strict_failure.message ==
                "the model has 2 error(s): <content>:1:23: error: missing ';' at end of declaration; <content>:1:26: error: expected '}'"

            rows = query(qmodel, "oslc.where=rdf:type=\"PartUsage\"&oslc.select=sysml:name")
            @test length(get(rows, "elements", Any[])) == 3

            @test has_capability(conn, CAPABILITY_ELEMENT_PROPERTIES)
            pmodel = parse_source(conn, read(joinpath(FIXTURES, "element_properties.sysml"), String);
                                  name="element_properties.sysml")
            pair = element_properties(pmodel, "Demo::Pair", "inheritedFeature", "isAbstract")
            @test pair.element.metaclass == "PartDefinition"
            @test "Demo::Unit::p" in [e.qualified_name for e in property_elements(pair["inheritedFeature"])]
            @test property_value(pair["isAbstract"]) === false
            walked = element_properties(pmodel, property_elements(pair["inheritedFeature"])[1].id, "owner")
            @test property_value(walked["owner"]) isa ElementIdentity
            @test !is_answered(element_properties(pmodel, "Demo::Pair", "connectorEnd")["connectorEnd"])

            @test has_capability(conn, CAPABILITY_ELEMENT_OPERATIONS)
            @test property_value(invoke_operation(pmodel, "Demo::Pair", "specializes", "supertype" => "Demo::Unit")) === true
            supertypes = invoke_operation(pmodel, "Demo::Pair", "allSupertypes")
            @test supertypes.defining_class == "Type" && supertypes.many
            unit = only(e for e in property_elements(supertypes) if e.qualified_name == "Demo::Unit")
            @test property_value(invoke_operation(pmodel, "Demo::Pair", "specializes", "supertype" => unit)) === true
            @test property_value(invoke_operation(pmodel, "Demo::CmdPort", "directionOf", "feature" => "Demo::CmdPort::cmd")) == "out"
            @test !isempty(property_elements(invoke_operation(pmodel, "Demo::Pair", "inheritedMemberships",
                                                              "excludedTypes" => [], "excludeImplied" => false)))
            @test !is_answered(invoke_operation(pmodel, "Demo::Pair", "isSubactionUsage"))

            @test has_capability(conn, CAPABILITY_ELEMENT_PROPERTIES_IMPLIED)
            smodel = parse_source(conn, "package P { action def Shorthand { action a1; action a2; first a1; then a2; } }")
            members = property_elements(element_properties(smodel, "P::Shorthand", "ownedMember")["ownedMember"])
            succession = only(filter(e -> e.metaclass == "SuccessionAsUsage", members))
            ends = property_elements(element_properties(smodel, succession.id, "connectorEnd"; lookup=:element_id)["connectorEnd"])
            @test length(ends) == 2
            subsetting = "ownedReferenceSubsetting"
            @test isempty(property_elements(element_properties(smodel, ends[1].id, subsetting; lookup=:element_id)[subsetting]))
            implied = property_elements(element_properties(smodel, ends[1].id, subsetting;
                                                           lookup=:element_id, include_implied=true)[subsetting])
            @test length(implied) == 1
            referenced = element_properties(smodel, implied[1].id, "referencedFeature"; lookup=:element_id, include_implied=true)
            @test [e.qualified_name for e in property_elements(referenced["referencedFeature"])] == ["P::Shorthand::a1"]

            @test has_capability(conn, CAPABILITY_UNIT_SYSTEM)
            umodel = parse_source(conn, """package U {
                private import SI::*;
                private import ISQ::*;
                calc def Total { return : LengthValue = 1 [m] + 1 [m]; }
                action def Sum { out total : LengthValue = 1 [m] + 1 [m]; }
                analysis def Reach { out reach : LengthValue = 1 [m] + 1 [m]; }
            }""")
            unit_of(value) = value isa AbstractVector ? unit_of(only(value)) : last(split(value.unit, "::"))
            for (system, unit) in ((nothing, "m"), ("", "m"), ("si", "m"), ("us-customary", "ft"))
                @test unit_of(evaluate(umodel, "1 [m] + 1 [m]"; context="U::Total", unit_system=system)) == unit
                @test unit_of(calc(umodel, "U::Total"; unit_system=system).value) == unit
                @test unit_of(execute_action(umodel, "U::Sum"; unit_system=system).outputs["total"]) == unit
                @test unit_of(run_analysis(umodel, "U::Reach"; unit_system=system).outputs["reach"]) == unit
            end
            @test_throws InvalidRequestError calc(umodel, "U::Total"; unit_system="imperial")

            @test_throws DiagnosticError evaluate(model, "1 +")
            @test_throws ConnectError symbol(Model(conn, "0"^64, Diagnostic[]), "X")
            @test_throws TransportError call(conn, "NoSuchMethod", Dict{String,Any}())

            dup = parse_sources(conn, [("a.sysml", "package A {}"), ("b.sysml", "package B {}")])
            @test !isempty(dup.hash)
        finally
            close(conn)
        end
    end
end

@testset "type and specialization facts still construct without a qualified name" begin
    type = TypeFacts("T", "P::'@2'", "partDef", "", "", false, "", OpenSysML.TypeRef[])
    @test type.resolved_id == "P::'@2'"
    @test type.resolved_qualified_name == ""
    @test Specialization("typing", "T", "P::T", "partDef").target_qualified_name == ""
end

include("extended_client.jl")
include("parity.jl")
include("authoring.jl")
include("binary.jl")
include("auth.jl")
include("typed_generation.jl")
include("wasm.jl")
