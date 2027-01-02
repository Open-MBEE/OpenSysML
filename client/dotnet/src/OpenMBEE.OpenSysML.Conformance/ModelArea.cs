using System.Collections.Generic;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using Google.Protobuf.Collections;

namespace OpenMBEE.OpenSysML.Conformance;

/// <summary>
/// Parsing and reading a model: ParseFile and ParseSources through <see cref="Connection"/>, and
/// GetSymbol, GetElementProperties, GetDiagnostics, Evaluate, Instantiate, GetInstance and InstancePaths through the
/// <see cref="Model"/> a hash names. A failure the service reports in its answer reaches the caller as a
/// <see cref="ModelException"/>, which is rendered back into the response's error and diagnostics.
/// </summary>
internal static class ModelArea
{
    /// <summary>The area's adapters.</summary>
    internal static IEnumerable<RpcAdapter> Adapters { get; } =
    [
        RpcAdapter.Of<Wire.ParseFileRequest>("ParseFile", ["file_path", "content", "language", "strict_conformance"], ParseFileAsync),
        RpcAdapter.Of<Wire.ParseSourcesRequest>("ParseSources", ["documents", "strict_conformance", "base_model_hash", "keep"], ParseSourcesAsync),
        RpcAdapter.Of<Wire.GetSymbolRequest>("GetSymbol", ["model_hash", "symbol_id", "include_library_members", "resolve_name", "lookup", "member_of", "properties", "include_implied", "all_supertypes"], GetSymbolAsync),
        RpcAdapter.Of<Wire.GetElementPropertiesRequest>("GetElementProperties", ["model_hash", "element_id", "properties", "lookup", "include_implied"], GetElementPropertiesAsync),
        RpcAdapter.Of<Wire.InvokeElementOperationRequest>("InvokeElementOperation", ["model_hash", "element_id", "lookup", "operation", "arguments"], InvokeElementOperationAsync),
        RpcAdapter.Of<Wire.DiagnosticsRequest>("GetDiagnostics", ["model_hash", "disable_lint", "enable_lint", "user_library", "strict_conformance"], GetDiagnosticsAsync),
        RpcAdapter.Of<Wire.EvaluateRequest>("Evaluate", ["model_hash", "expression", "context_symbol_id", "subject_symbol_id", "unit_system"], EvaluateAsync),
        RpcAdapter.Of<Wire.InstantiateRequest>("Instantiate", ["model_hash", "symbol_id"], InstantiateAsync),
        RpcAdapter.Of<Wire.InstancePathsRequest>("InstancePaths", ["model_hash", "object"], InstancePathsAsync),
        RpcAdapter.Of<Wire.GetInstanceRequest>("GetInstance", ["model_hash", "object"], GetInstanceAsync),
    ];

    /// <summary>The language a request names, as the public API names it; null for none.</summary>
    /// <param name="name">The language as the schema spells it, or empty.</param>
    /// <returns>The language, or null.</returns>
    /// <exception cref="UnexpressibleRequestException">The API has no language of that name.</exception>
    internal static SourceLanguage? Language(string name) => name switch
    {
        "" => null,
        "sysml" => SourceLanguage.SysML,
        "kerml" => SourceLanguage.KerML,
        "api-json" => SourceLanguage.ApiJson,
        "ttl" => SourceLanguage.Turtle,
        _ => throw new UnexpressibleRequestException($"the public API names a language as a SourceLanguage, which has none spelled \"{name}\""),
    };

    // The lookup kind a request states, as the public API names it.
    private static Lookup Lookup(Wire.LookupKind kind) => kind switch
    {
        Wire.LookupKind.Unspecified => OpenSysML.Lookup.Either,
        Wire.LookupKind.QualifiedName => OpenSysML.Lookup.QualifiedName,
        Wire.LookupKind.ElementId => OpenSysML.Lookup.ElementId,
        _ => throw new UnexpressibleRequestException($"the public API names a lookup as a Lookup, which has none for {kind}"),
    };

    private static async Task<ScenarioAnswer> ParseFileAsync(Connection connection, Wire.ParseFileRequest request, CancellationToken cancellationToken)
    {
        var options = new ParseOptions { StrictConformance = request.StrictConformance };
        Task<Model> parsing = request.SourceCase switch
        {
            Wire.ParseFileRequest.SourceOneofCase.FilePath when request.Language.Length > 0 =>
                throw new UnexpressibleRequestException("the public API reads a file's notation from its extension, so it cannot name a language for one"),
            Wire.ParseFileRequest.SourceOneofCase.FilePath when request.FilePath.Length == 0 =>
                throw new UnexpressibleRequestException("the public API names a file by a path that is not empty"),
            Wire.ParseFileRequest.SourceOneofCase.FilePath => connection.LoadAsync(request.FilePath, options, cancellationToken),
            Wire.ParseFileRequest.SourceOneofCase.Content =>
                connection.LoadContentAsync(request.Content, new ParseOptions { Language = Language(request.Language), StrictConformance = request.StrictConformance }, cancellationToken),
            _ => throw new UnexpressibleRequestException("the public API always names a source, so it cannot send a request naming none"),
        };

        var response = new Wire.ParseFileResponse();
        try
        {
            var model = await parsing.ConfigureAwait(false);
            response.ModelHash = model.Hash;
            if (model.Root is { } root)
            {
                response.Root = Rendering.Symbol(root);
            }

            response.Diagnostics.AddRange(Rendering.Diagnostics(model.ParseDiagnostics));
        }
        catch (ModelException failure)
        {
            response.Error = InBand(failure, response.Diagnostics);
        }

        return new ScenarioAnswer.Answered(response);
    }

    private static async Task<ScenarioAnswer> ParseSourcesAsync(Connection connection, Wire.ParseSourcesRequest request, CancellationToken cancellationToken)
    {
        var documents = new List<SourceDocument>(request.Documents.Count);
        foreach (var document in request.Documents)
        {
            documents.Add(Document(document));
        }

        var options = new SourcesOptions
        {
            StrictConformance = request.StrictConformance,
            BaseModelHash = request.BaseModelHash.Length > 0 ? request.BaseModelHash : null,
            Keep = request.HasKeep ? request.Keep : null,
        };
        var response = new Wire.ParseSourcesResponse();
        try
        {
            var model = await connection.ParseSourcesAsync(documents, options, cancellationToken).ConfigureAwait(false);
            response.ModelHash = model.Hash;
            foreach (var root in model.Roots)
            {
                response.Roots.Add(Rendering.Symbol(root));
            }

            response.Diagnostics.AddRange(Rendering.Diagnostics(model.ParseDiagnostics));
            response.Affected.AddRange(model.Affected);
        }
        catch (ModelException failure)
        {
            response.Error = InBand(failure, response.Diagnostics);
        }

        return new ScenarioAnswer.Answered(response);
    }

    private static SourceDocument Document(Wire.SourceDocument document) => document.SourceCase switch
    {
        Wire.SourceDocument.SourceOneofCase.FilePath when document.Language.Length > 0 || document.Name.Length > 0 =>
            throw new UnexpressibleRequestException("the public API names a file document by its path alone, so it cannot give one a name or a language"),
        Wire.SourceDocument.SourceOneofCase.FilePath when document.FilePath.Length == 0 =>
            throw new UnexpressibleRequestException("the public API names a file document by a path that is not empty"),
        Wire.SourceDocument.SourceOneofCase.FilePath => SourceDocument.FromFile(document.FilePath),
        Wire.SourceDocument.SourceOneofCase.Content =>
            SourceDocument.Inline(document.Content, document.Name.Length > 0 ? document.Name : null, Language(document.Language)),
        _ => throw new UnexpressibleRequestException("the public API always names a document's source, so it cannot send a document naming none"),
    };

    private static async Task<ScenarioAnswer> GetSymbolAsync(Connection connection, Wire.GetSymbolRequest request, CancellationToken cancellationToken)
    {
        var model = ApiAdapters.ModelOf(connection, request.ModelHash);
        var options = new SymbolOptions
        {
            IncludeLibraryMembers = request.IncludeLibraryMembers,
            ResolveName = request.ResolveName,
            Lookup = Lookup(request.Lookup),
            MemberOf = request.MemberOf,
            Properties = [.. request.Properties],
            IncludeImplied = request.IncludeImplied,
            AllSupertypes = request.AllSupertypes,
        };
        var response = new Wire.SymbolResponse();
        try
        {
            var symbol = await model.SymbolAsync(request.SymbolId, options, cancellationToken).ConfigureAwait(false);
            response.Symbol = Rendering.Symbol(symbol);
            response.ExcludedDocuments.Add(symbol.ExcludedDocuments.Select(excluded => new Wire.ExcludedDocument { Document = excluded.Document, Error = excluded.Error }));
        }
        catch (ModelException failure)
        {
            response.Error = failure.Message;
        }

        return new ScenarioAnswer.Answered(response);
    }

    private static async Task<ScenarioAnswer> GetElementPropertiesAsync(Connection connection, Wire.GetElementPropertiesRequest request, CancellationToken cancellationToken)
    {
        var model = ApiAdapters.ModelOf(connection, request.ModelHash);
        if (string.IsNullOrWhiteSpace(request.ElementId))
        {
            throw new UnexpressibleRequestException("the public API names an element by an id that is not blank");
        }

        if (request.Properties.Any(string.IsNullOrWhiteSpace))
        {
            throw new UnexpressibleRequestException("the public API names each property by a specification name that is not blank");
        }

        try
        {
            return new ScenarioAnswer.Answered(Rendering.ElementProperties(
                await model.ElementPropertiesAsync(request.ElementId, request.Properties, Lookup(request.Lookup), request.IncludeImplied, cancellationToken).ConfigureAwait(false)));
        }
        catch (ModelException failure)
        {
            // An element the form does not know, or a model with no form, is reported in band, in the service's words.
            return new ScenarioAnswer.Answered(new Wire.GetElementPropertiesResponse { Error = failure.Message });
        }
    }

    private static async Task<ScenarioAnswer> InvokeElementOperationAsync(Connection connection, Wire.InvokeElementOperationRequest request, CancellationToken cancellationToken)
    {
        var model = ApiAdapters.ModelOf(connection, request.ModelHash);
        if (string.IsNullOrWhiteSpace(request.ElementId) || string.IsNullOrWhiteSpace(request.Operation))
        {
            throw new UnexpressibleRequestException("the public API names an element and an operation by names that are not blank");
        }

        var arguments = request.Arguments.Select(OperationArgument).ToList();
        try
        {
            return new ScenarioAnswer.Answered(Rendering.OperationResult(
                await model.InvokeOperationAsync(request.ElementId, request.Operation, arguments, Lookup(request.Lookup), cancellationToken).ConfigureAwait(false)));
        }
        catch (ModelException failure)
        {
            // An element the form does not know, or a model with no form, is reported in band, in the service's words.
            return new ScenarioAnswer.Answered(new Wire.InvokeElementOperationResponse { Error = failure.Message });
        }
    }

    // The public API gives an argument as elements or as one literal, which is every argument an operation declares.
    private static OperationArgument OperationArgument(Wire.ElementOperationArgument argument)
    {
        if (string.IsNullOrWhiteSpace(argument.Name))
        {
            throw new UnexpressibleRequestException("the public API names each argument by a parameter name that is not blank");
        }

        if (argument.Values.All(value => value.ValueCase == Wire.ElementPropertyValue.ValueOneofCase.Element && !string.IsNullOrWhiteSpace(value.Element.Id)))
        {
            return OpenSysML.OperationArgument.Elements(argument.Name, [.. argument.Values.Select(value => value.Element.Id)]);
        }

        return argument.Values is [var one]
            ? one.ValueCase switch
            {
                Wire.ElementPropertyValue.ValueOneofCase.BoolValue => OpenSysML.OperationArgument.Boolean(argument.Name, one.BoolValue),
                Wire.ElementPropertyValue.ValueOneofCase.StringValue => OpenSysML.OperationArgument.Text(argument.Name, one.StringValue),
                Wire.ElementPropertyValue.ValueOneofCase.IntValue => OpenSysML.OperationArgument.Whole(argument.Name, one.IntValue),
                Wire.ElementPropertyValue.ValueOneofCase.RealValue => OpenSysML.OperationArgument.Real(argument.Name, one.RealValue),
                _ => throw new UnexpressibleRequestException("the public API gives an argument as elements, a Boolean, a string, an integer or a real"),
            }
            : throw new UnexpressibleRequestException("the public API gives a literal argument as one value");
    }

    private static async Task<ScenarioAnswer> GetDiagnosticsAsync(Connection connection, Wire.DiagnosticsRequest request, CancellationToken cancellationToken)
    {
        var options = new DiagnosticsOptions { DisableLint = [.. request.DisableLint], EnableLint = [.. request.EnableLint] };
        var diagnosing = (request.UserLibrary, request.ModelHash.Length > 0, request.StrictConformance) switch
        {
            (true, true, _) => throw new UnexpressibleRequestException("the public API reads the user library's diagnostics from the connection, so it cannot name a model too"),
            (true, false, var strict) => connection.GetUserLibraryDiagnosticsAsync(options, strict, cancellationToken),
            (false, _, true) => throw new UnexpressibleRequestException("the public API asks for strict conformance only of the user library's diagnostics"),
            (false, _, false) => ApiAdapters.ModelOf(connection, request.ModelHash).GetDiagnosticsAsync(options, cancellationToken),
        };
        var response = new Wire.DiagnosticsResponse();
        try
        {
            response.Diagnostics.AddRange(Rendering.Diagnostics(await diagnosing.ConfigureAwait(false)));
        }
        catch (ModelException failure)
        {
            response.Error = InBand(failure, response.Diagnostics);
        }

        return new ScenarioAnswer.Answered(response);
    }

    private static async Task<ScenarioAnswer> EvaluateAsync(Connection connection, Wire.EvaluateRequest request, CancellationToken cancellationToken)
    {
        var model = ApiAdapters.ModelOf(connection, request.ModelHash);
        var options = new EvalOptions
        {
            ContextSymbolId = request.ContextSymbolId.Length > 0 ? request.ContextSymbolId : null,
            SubjectSymbolId = request.SubjectSymbolId.Length > 0 ? request.SubjectSymbolId : null,
            UnitSystem = request.UnitSystem.Length > 0 ? request.UnitSystem : null,
        };
        var response = new Wire.EvaluateResponse();
        try
        {
            var evaluation = await model.EvaluateAsync(request.Expression, options, cancellationToken).ConfigureAwait(false);
            response.Result = Rendering.Value(evaluation.Result);
            response.Diagnostics.AddRange(Rendering.Diagnostics(evaluation.Diagnostics));
            response.UnitSystem = evaluation.UnitSystem ?? string.Empty;
        }
        catch (ModelException failure)
        {
            response.Error = InBand(failure, response.Diagnostics);
        }

        return new ScenarioAnswer.Answered(response);
    }

    private static async Task<ScenarioAnswer> InstantiateAsync(Connection connection, Wire.InstantiateRequest request, CancellationToken cancellationToken)
    {
        var model = ApiAdapters.ModelOf(connection, request.ModelHash);
        var response = new Wire.InstantiateResponse();
        try
        {
            var instantiation = await model.InstantiateAsync(request.SymbolId, cancellationToken).ConfigureAwait(false);
            response.Instance = Rendering.Instance(instantiation.Root);
            foreach (var reachable in instantiation.Reachable)
            {
                response.Instances.Add(Rendering.Instance(reachable));
            }

            response.Diagnostics.AddRange(Rendering.Diagnostics(instantiation.Diagnostics));
        }
        catch (ModelException failure)
        {
            response.Error = InBand(failure, response.Diagnostics);
        }

        return new ScenarioAnswer.Answered(response);
    }

    private static async Task<ScenarioAnswer> GetInstanceAsync(Connection connection, Wire.GetInstanceRequest request, CancellationToken cancellationToken)
    {
        var model = ApiAdapters.ModelOf(connection, request.ModelHash);
        var fetching = request.Object switch
        {
            null => throw new UnexpressibleRequestException("the public API always names the object, by id or by path, so it cannot send a request naming none"),
            { Element: not null } => throw new UnexpressibleRequestException("the public API names an object by id or by path alone, so it cannot send the element it is held under"),
            { Path.Length: > 0, InstanceId: not 0 } => throw new UnexpressibleRequestException("the public API names an object by id or by path, so it cannot send both"),
            { Path.Length: > 0 } target => model.GetInstanceAtAsync(target.Path, cancellationToken),
            { InstanceId: > 0 } target => model.GetInstanceAsync(target.InstanceId, cancellationToken),
            _ => throw new UnexpressibleRequestException("the public API names an object by a positive id or by a path, which object does neither"),
        };
        var response = new Wire.GetInstanceResponse();
        try
        {
            var instantiation = await fetching.ConfigureAwait(false);
            response.Instance = Rendering.Instance(instantiation.Root);
            foreach (var reachable in instantiation.Reachable)
            {
                response.Instances.Add(Rendering.Instance(reachable));
            }

            response.Diagnostics.AddRange(Rendering.Diagnostics(instantiation.Diagnostics));
        }
        catch (ModelException failure)
        {
            response.Error = InBand(failure, response.Diagnostics);
        }

        return new ScenarioAnswer.Answered(response);
    }

    private static async Task<ScenarioAnswer> InstancePathsAsync(Connection connection, Wire.InstancePathsRequest request, CancellationToken cancellationToken)
    {
        var model = ApiAdapters.ModelOf(connection, request.ModelHash);
        var paths = request.Object switch
        {
            null => throw new UnexpressibleRequestException("the public API always names the object, by id or by path, so it cannot send a request naming none"),
            { Element: not null } => throw new UnexpressibleRequestException("the public API names an object by id or by path alone, so it cannot send the element it is held under"),
            { Path.Length: > 0, InstanceId: not 0 } => throw new UnexpressibleRequestException("the public API names an object by id or by path, so it cannot send both"),
            { Path.Length: > 0 } target => model.InstancePathsAtAsync(target.Path, cancellationToken),
            { InstanceId: > 0 } target => model.InstancePathsAsync(target.InstanceId, cancellationToken),
            _ => throw new UnexpressibleRequestException("the public API names an object by a positive id or by a path, which object does neither"),
        };
        var response = new Wire.InstancePathsResponse();
        try
        {
            response = Rendering.InstancePaths(await paths.ConfigureAwait(false));
        }
        catch (ModelException failure)
        {
            response.Error = InBand(failure, response.Diagnostics);
        }

        return new ScenarioAnswer.Answered(response);
    }

    // A failure the answer reported: its text is the response's error, its diagnostics the response's.
    private static string InBand(ModelException failure, RepeatedField<Wire.Diagnostic> diagnostics)
    {
        foreach (var diagnostic in Rendering.Diagnostics(failure.Diagnostics))
        {
            diagnostics.Add(diagnostic);
        }

        return failure.Message;
    }
}
